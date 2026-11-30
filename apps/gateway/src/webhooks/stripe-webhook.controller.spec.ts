import { Test } from '@nestjs/testing';
import type { INestApplication } from '@nestjs/common';
import { AddressInfo } from 'net';
import { ConsoleLogger } from '@nestjs/common';
import { of, throwError } from 'rxjs';

import { installAppBodyParser } from '../body-parser.util';
import {
  StripeWebhookController,
  UNIFORM_WEBHOOK_REFUSAL_BODY,
  UNIFORM_WEBHOOK_REFUSAL_CONTENT_TYPE,
  UNIFORM_WEBHOOK_REFUSAL_STATUS,
  WEBHOOK_LANE_TENANT,
  WEBHOOK_MAX_BODY_BYTES,
} from './stripe-webhook.controller';
import { WEBHOOK_INGRESS_GRPC_CLIENT } from './webhook-ingress-tokens';
import { SourceAddressRateLimiter } from './source-address-rate-limiter';

/**
 * TKT-316i (S3) — the Stripe Webhooks edge-ingress slice.
 *
 * Harness: real nested application on an ephemeral port (rawBody enabled,
 * the exact production posture), with the webhook ingress gRPC service
 * stubbed — upstream bytes in, verbatim out; refusal classes
 * byte-identical everywhere.
 */

const HINT = 'whp_11111111-2222-4333-8444-555555555555';
const EVENT_BODY = Buffer.from(
  '{"id":"evt_test_316i_gateway_1","type":"invoice.payment_succeeded"}',
);

const rpcOk = (body: Buffer) =>
  of({
    statusCode: 200,
    contentType: 'application/json',
    body,
  });
const rpcRefusal = () =>
  of({
    statusCode: UNIFORM_WEBHOOK_REFUSAL_STATUS,
    contentType: UNIFORM_WEBHOOK_REFUSAL_CONTENT_TYPE,
    body: UNIFORM_WEBHOOK_REFUSAL_BODY,
  });

describe('StripeWebhookController (TKT-316i S3)', () => {
  let app: INestApplication | undefined;
  let baseUrl: string;
  let ingress: {
    handleStripeWebhookIngress: jest.Mock;
  };

  async function startApp(limiter?: SourceAddressRateLimiter): Promise<void> {
    ingress = { handleStripeWebhookIngress: jest.fn() };
    const builder = Test.createTestingModule({
      controllers: [StripeWebhookController],
      providers: [
        {
          provide: SourceAddressRateLimiter,
          useValue: limiter ?? new SourceAddressRateLimiter(60_000, 10_000),
        },
        {
          provide: WEBHOOK_INGRESS_GRPC_CLIENT,
          useValue: ingress,
        },
      ],
    });
    builder.setLogger(
      new ConsoleLogger({ json: false, colors: false, logLevels: ['error'] }),
    );
    const moduleRef = await builder.compile();
    // rawBody is captured onto req.rawBody by the shared rawBody-aware
    // parser (apps/gateway/src/body-parser.util.ts); the same helper runs
    // in production bootstrap and the spec harness so both share one config.
    app = moduleRef.createNestApplication({ bodyParser: false });
    installAppBodyParser(
      app as unknown as Parameters<typeof installAppBodyParser>[0],
    );
    app.setGlobalPrefix('api', { exclude: ['healthz', 'readyz', 'metrics'] });
    await app.listen(0);
    const address = app.getHttpServer().address() as AddressInfo;
    baseUrl = `http://127.0.0.1:${address.port}`;
  }

  afterEach(async () => {
    if (app) {
      await app.close();
      app = undefined;
    }
    jest.restoreAllMocks();
  });

  const post = (
    path: string,
    body: Buffer | string,
    headers: Record<string, string> = {},
  ) =>
    fetch(`${baseUrl}${path}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...headers },
      body,
    }).then(async (res) => ({
      status: res.status,
      body: Buffer.from(await res.arrayBuffer()),
      contentType: res.headers.get('content-type'),
    }));

  it('POST is the only admitted method (standard webhook endpoint: every other verb refuses through Nest, never ingested)', async () => {
    await startApp();
    ingress.handleStripeWebhookIngress.mockReturnValue(
      rpcOk(Buffer.from('{"ok":true}')),
    );
    for (const method of ['GET', 'PUT', 'PATCH', 'DELETE', 'OPTIONS']) {
      const res = await fetch(`${baseUrl}/api/v1/webhooks/stripe/${HINT}`, {
        method,
      });
      // Standard webhook posture: unrecognised verbs → 404, never the 403 class;
      // never reach the ingress; bytes never compared against the uniform class.
      expect(res.status).toBe(404);
    }
    expect(ingress.handleStripeWebhookIngress).not.toHaveBeenCalled();
  });

  it('@Public() is on the POST handler — stripe delivers without tenant JWT', () => {
    const handler = StripeWebhookController.prototype.handle;
    expect(Reflect.getMetadata('public', handler)).toBe(true);
  });

  it('forwards raw bytes verbatim with the edge-set lane pin and the signature header over gRPC', async () => {
    await startApp();
    ingress.handleStripeWebhookIngress.mockReturnValue(
      rpcOk(Buffer.from('{"ok":true}')),
    );
    const sig = 't=1700000000,v1=deadbeef';
    const res = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': sig,
    });
    expect(res.status).toBe(200);
    expect(res.body.toString()).toBe('{"ok":true}');
    expect(ingress.handleStripeWebhookIngress).toHaveBeenCalledTimes(1);
    const envelope = ingress.handleStripeWebhookIngress.mock.calls[0][0] as {
      lane: string;
      hint: string;
      rawBody: Buffer;
      stripeSignatureHeader: string;
    };
    expect(envelope.lane).toBe(WEBHOOK_LANE_TENANT);
    expect(envelope.hint).toBe(HINT);
    expect(envelope.stripeSignatureHeader).toBe(sig);
    expect(Buffer.compare(envelope.rawBody, EVENT_BODY)).toBe(0);
  });

  it('passes core refusal bytes through verbatim (uniform class, never 404)', async () => {
    await startApp();
    ingress.handleStripeWebhookIngress.mockReturnValue(rpcRefusal());
    const res = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': 't=1,v1=deadbeef',
    });
    expect(res.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
    expect(res.body).toEqual(UNIFORM_WEBHOOK_REFUSAL_BODY);
    expect(res.contentType).toContain(UNIFORM_WEBHOOK_REFUSAL_CONTENT_TYPE);
  });

  it('refuses an oversized body at the parser boundary — ingress never called; 413 is the boundary-refusal class at this cut (256 KiB body parser; matching WEBHOOK_MAX_BODY_BYTES; handler-uniform-class applies below the boundary)', async () => {
    await startApp();
    ingress.handleStripeWebhookIngress.mockReturnValue(
      rpcOk(Buffer.from('{"ok":true}')),
    );
    const pad = 'A'.repeat(WEBHOOK_MAX_BODY_BYTES);
    const big = Buffer.from(
      `{"id":"evt_test_316i_gateway_big","type":"invoice.payment_succeeded","pad":"${pad}"}`,
    );
    expect(big.length).toBeGreaterThan(WEBHOOK_MAX_BODY_BYTES);
    const res = await post(`/api/v1/webhooks/stripe/${HINT}`, big, {
      'Stripe-Signature': 't=1,v1=deadbeef',
    });
    // The Express JSON parser (apps/gateway/src/body-parser.util.ts) refuses
    // >256 KiB at 413 — the byteClass boundary sits in the parser, above the
    // controller; the 403 uniform class (R2) is reached for any body the
    // parser admits but the handler refuses.
    expect(res.status).toBe(413);
    expect(ingress.handleStripeWebhookIngress).not.toHaveBeenCalled();
  });

  it('!signature — any falsy signature fails fast at the edge (missing, empty, null-shaped)', async () => {
    await startApp();
    ingress.handleStripeWebhookIngress.mockReturnValue(
      rpcOk(Buffer.from('{"ok":true}')),
    );
    const res1 = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY);
    expect(res1.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
    expect(res1.body).toEqual(UNIFORM_WEBHOOK_REFUSAL_BODY);
    const res2 = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': '',
    });
    expect(res2.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
    expect(res2.body).toEqual(UNIFORM_WEBHOOK_REFUSAL_BODY);
    expect(ingress.handleStripeWebhookIngress).not.toHaveBeenCalled();
  });

  it('refuses a malformed hint — byte-identical class, ingress never called', async () => {
    await startApp();
    ingress.handleStripeWebhookIngress.mockReturnValue(
      rpcOk(Buffer.from('{"ok":true}')),
    );
    for (const bad of [
      'whp_NOT-A-UUID',
      'whp_',
      '../escape',
      'whp_11111111-2222-4333-8444-555555555555/extra',
    ]) {
      const res = await fetch(
        `${baseUrl}/api/v1/webhooks/stripe/${encodeURIComponent(bad)}`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: EVENT_BODY,
        },
      ).then(async (r) => ({
        status: r.status,
        body: Buffer.from(await r.arrayBuffer()),
      }));
      expect(res.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
      expect(res.body).toEqual(UNIFORM_WEBHOOK_REFUSAL_BODY);
    }
    expect(ingress.handleStripeWebhookIngress).not.toHaveBeenCalled();
  });

  it('any shape under the family (extra segments) → 404, never the 403 class', async () => {
    await startApp();
    const res = await fetch(
      `${baseUrl}/api/v1/webhooks/stripe/${HINT}/deeper`,
      {
        method: 'POST',
        body: EVENT_BODY,
        headers: { 'Content-Type': 'application/json' },
      },
    );
    expect(res.status).toBe(404);
    expect(ingress.handleStripeWebhookIngress).not.toHaveBeenCalled();
  });

  it('limiter tripped (burst exceeded) ⇒ identical refusal bytes; ingress called only within the window bound', async () => {
    await startApp(new SourceAddressRateLimiter(60_000, 2));
    ingress.handleStripeWebhookIngress.mockReturnValue(
      rpcOk(Buffer.from('{"ok":true}')),
    );
    const res1 = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': 't=1,v1=aa',
    });
    const res2 = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': 't=1,v1=bb',
    });
    const res3 = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': 't=1,v1=cc',
    });
    expect(res1.status).toBe(200);
    expect(res2.status).toBe(200);
    expect(res3.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
    expect(res3.body).toEqual(UNIFORM_WEBHOOK_REFUSAL_BODY);
    expect(ingress.handleStripeWebhookIngress).toHaveBeenCalledTimes(2);
  });

  it('limiter error ⇒ refusal byte-identical to invalid-signature class; ingress never called', async () => {
    const boom = () => {
      throw new Error('injected limiter fault');
    };
    await startApp(new SourceAddressRateLimiter(60_000, 100, boom));
    ingress.handleStripeWebhookIngress.mockReturnValue(
      rpcOk(Buffer.from('{"ok":true}')),
    );
    const res = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': 't=1,v1=deadbeef',
    });
    expect(res.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
    expect(res.body).toEqual(UNIFORM_WEBHOOK_REFUSAL_BODY);
    expect(ingress.handleStripeWebhookIngress).not.toHaveBeenCalled();
  });

  it('ingress rejection/timeout ⇒ uniform class, never 5xx/404', async () => {
    await startApp();
    ingress.handleStripeWebhookIngress.mockReturnValue(
      throwError(() => new Error('grpc timeout')),
    );
    const res = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': 't=1,v1=deadbeef',
    });
    expect(res.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
    expect(res.body).toEqual(UNIFORM_WEBHOOK_REFUSAL_BODY);
    expect(res.contentType).toContain(UNIFORM_WEBHOOK_REFUSAL_CONTENT_TYPE);
  });

  it('ingress answers an out-of-band status code ⇒ uniform class (defense at this seam)', async () => {
    await startApp();
    ingress.handleStripeWebhookIngress.mockReturnValue(
      of({
        statusCode: 500,
        contentType: 'application/json',
        body: Buffer.from('{"oops":true}'),
      }),
    );
    const res = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': 't=1,v1=deadbeef',
    });
    expect(res.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
    expect(res.body).toEqual(UNIFORM_WEBHOOK_REFUSAL_BODY);
  });

  it('lane pin never comes from client input: forged X-Webhook-Lane from the client is ignored — the edge sets tenant', async () => {
    await startApp();
    ingress.handleStripeWebhookIngress.mockReturnValue(
      rpcOk(Buffer.from('{"ok":true}')),
    );
    await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': 't=1,v1=aa',
      'X-Webhook-Lane': 'platform',
    });
    const envelope = ingress.handleStripeWebhookIngress.mock.calls[0][0] as {
      lane: string;
    };
    expect(envelope.lane).toBe(WEBHOOK_LANE_TENANT);
  });

  it('256 KiB raw-body bound is pinned — WEBHOOK_MAX_BODY_BYTES', () => {
    expect(WEBHOOK_MAX_BODY_BYTES).toBe(256 * 1024);
  });

  it('limiter construction refuses a mis-pin (positive finite window/bound required) in every posture', () => {
    expect(() => new SourceAddressRateLimiter(0, 100)).toThrow(
      /refusing to build/,
    );
    expect(() => new SourceAddressRateLimiter(60_000, 0)).toThrow(
      /refusing to build/,
    );
    expect(() => new SourceAddressRateLimiter(Number.NaN, 100)).toThrow(
      /refusing to build/,
    );
    expect(
      () => new SourceAddressRateLimiter(Number.POSITIVE_INFINITY, 100),
    ).toThrow(/refusing to build/);
    expect(() => new SourceAddressRateLimiter(-1, -1)).toThrow(
      /refusing to build/,
    );
  });
});
