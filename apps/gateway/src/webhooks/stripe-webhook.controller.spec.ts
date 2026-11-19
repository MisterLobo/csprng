import { Test } from '@nestjs/testing';
import type { INestApplication } from '@nestjs/common';
import { AddressInfo } from 'net';
import { ConsoleLogger } from '@nestjs/common';
import {
  StripeWebhookController,
  UNIFORM_WEBHOOK_REFUSAL_BODY,
  UNIFORM_WEBHOOK_REFUSAL_CONTENT_TYPE,
  UNIFORM_WEBHOOK_REFUSAL_STATUS,
  WEBHOOK_LANE_TENANT,
  WEBHOOK_MAX_BODY_BYTES,
  CORE_WEBHOOK_UPSTREAM_URL,
} from './stripe-webhook.controller';
import { SourceAddressRateLimiter } from './source-address-rate-limiter';

/**
 * TKT-316i (S3) — the Stripe Webhooks edge-ingress slice.
 *
 * Harness: real nested application on an ephemeral port (rawBody enabled,
 * the exact production posture), with global fetch stubbed — upstream
 * bytes in, verbatim out; refusal classes byte-identical everywhere.
 */

const realFetch = global.fetch.bind(globalThis);

const HINT = 'whp_11111111-2222-4333-8444-555555555555';
const EVENT_BODY = Buffer.from(
  '{"id":"evt_test_316i_gateway_1","type":"invoice.payment_succeeded"}',
);

function jsonResponse(
  status: number,
  body: Buffer,
  contentType = 'application/json',
): Response {
  return new Response(body, {
    status,
    headers: { 'Content-Type': contentType },
  });
}

describe('StripeWebhookController (TKT-316i S3)', () => {
  let app: INestApplication | undefined;
  let baseUrl: string;
  let fetchMock: jest.Mock;

  async function startApp(limiter?: SourceAddressRateLimiter): Promise<void> {
    const builder = Test.createTestingModule({
      controllers: [StripeWebhookController],
      providers: [
        {
          provide: SourceAddressRateLimiter,
          useValue: limiter ?? new SourceAddressRateLimiter(60_000, 10_000),
        },
        {
          provide: CORE_WEBHOOK_UPSTREAM_URL,
          useValue: 'http://upstream.invalid',
        },
      ],
    });
    builder.setLogger(
      new ConsoleLogger({ json: false, colors: false, logLevels: ['error'] }),
    );
    const moduleRef = await builder.compile();
    app = moduleRef.createNestApplication({ rawBody: true });
    app.setGlobalPrefix('api', { exclude: ['healthz', 'readyz', 'metrics'] });
    await app.listen(0);
    const address = app.getHttpServer().address() as AddressInfo;
    baseUrl = `http://127.0.0.1:${address.port}`;
  }

  beforeEach(() => {
    fetchMock = jest.fn();
    global.fetch = fetchMock as unknown as typeof fetch;
  });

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
    realFetch(`${baseUrl}${path}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', ...headers },
      body,
    }).then(async (res) => ({
      status: res.status,
      body: Buffer.from(await res.arrayBuffer()),
      contentType: res.headers.get('content-type'),
    }));

  it('forwards raw bytes verbatim with the edge-set lane pin and the signature header', async () => {
    await startApp();
    fetchMock.mockResolvedValue(jsonResponse(200, Buffer.from('{"ok":true}')));
    const sig = 't=1700000000,v1=deadbeef';
    const res = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': sig,
    });
    expect(res.status).toBe(200);
    expect(res.body.toString()).toBe('{"ok":true}');
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as unknown as [
      string,
      { method: string; headers: Record<string, string>; body: Buffer },
    ];
    expect(url).toBe(`http://upstream.invalid/api/v1/webhooks/stripe/${HINT}`);
    expect(init.method).toBe('POST');
    expect(init.headers['X-Webhook-Lane']).toBe(WEBHOOK_LANE_TENANT);
    expect(init.headers['Stripe-Signature']).toBe(sig);
    expect(Buffer.compare(init.body, EVENT_BODY)).toBe(0); // byte-verbatim
  });

  it('passes core refusal bytes through verbatim (uniform class, never 404)', async () => {
    await startApp();
    fetchMock.mockResolvedValue(
      jsonResponse(403, UNIFORM_WEBHOOK_REFUSAL_BODY),
    );
    const res = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': 't=1,v1=deadbeef',
    });
    expect(res.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
    expect(res.body).toEqual(UNIFORM_WEBHOOK_REFUSAL_BODY);
    expect(res.contentType).toContain(UNIFORM_WEBHOOK_REFUSAL_CONTENT_TYPE);
  });

  it('refuses an oversized body pre-parse — upstream never called, byte-identical class', async () => {
    await startApp();
    fetchMock.mockResolvedValue(jsonResponse(200, Buffer.from('{"ok":true}')));
    // 64 KiB + 1 byte of VALID JSON — reaches the handler (Nest's global
    // 100 KB body-parser admits it), where the 64 KiB bound refuses it.
    const pad = 'A'.repeat(WEBHOOK_MAX_BODY_BYTES);
    const big = Buffer.from(
      `{"id":"evt_test_316i_gateway_big","type":"invoice.payment_succeeded","pad":"${pad}"}`,
    );
    expect(big.length).toBeGreaterThan(WEBHOOK_MAX_BODY_BYTES);
    const res = await post(`/api/v1/webhooks/stripe/${HINT}`, big, {
      'Stripe-Signature': 't=1,v1=deadbeef',
    });
    expect(res.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
    expect(res.body).toEqual(UNIFORM_WEBHOOK_REFUSAL_BODY);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('refuses a missing Stripe-Signature header upstream-ward — core answers; class bytes passthrough', async () => {
    await startApp();
    fetchMock.mockResolvedValue(
      jsonResponse(
        UNIFORM_WEBHOOK_REFUSAL_STATUS,
        UNIFORM_WEBHOOK_REFUSAL_BODY,
      ),
    );
    const res = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY);
    expect(res.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
    expect(res.body).toEqual(UNIFORM_WEBHOOK_REFUSAL_BODY);
  });

  it('refuses a malformed hint — byte-identical class, upstream never called', async () => {
    await startApp();
    fetchMock.mockResolvedValue(jsonResponse(200, Buffer.from('{"ok":true}')));
    for (const bad of [
      'whp_NOT-A-UUID',
      'whp_',
      '../escape',
      'whp_11111111-2222-4333-8444-555555555555/extra',
    ]) {
      const res = await realFetch(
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
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('non-POST methods on the route answer the uniform class, never 404/405', async () => {
    await startApp();
    for (const method of ['GET', 'PUT', 'PATCH', 'DELETE', 'OPTIONS']) {
      const res = await realFetch(`${baseUrl}/api/v1/webhooks/stripe/${HINT}`, {
        method,
      });
      expect(res.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
      expect(Buffer.from(await res.arrayBuffer())).toEqual(
        UNIFORM_WEBHOOK_REFUSAL_BODY,
      );
    }
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('any shape under the family answers the uniform class, never 404', async () => {
    await startApp();
    const res = await realFetch(
      `${baseUrl}/api/v1/webhooks/stripe/${HINT}/deeper`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: EVENT_BODY,
      },
    );
    expect(res.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
    expect(Buffer.from(await res.arrayBuffer())).toEqual(
      UNIFORM_WEBHOOK_REFUSAL_BODY,
    );
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('limiter tripped (burst exceeded) ⇒ identical refusal bytes; upstream called only within the window bound', async () => {
    await startApp(new SourceAddressRateLimiter(60_000, 2));
    fetchMock.mockImplementation(() =>
      Promise.resolve(jsonResponse(200, Buffer.from('{"ok":true}'))),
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
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it('limiter error ⇒ refusal byte-identical to invalid-signature class; upstream never called', async () => {
    const boom = () => {
      throw new Error('injected limiter fault');
    };
    await startApp(new SourceAddressRateLimiter(60_000, 100, boom));
    fetchMock.mockResolvedValue(jsonResponse(200, Buffer.from('{"ok":true}')));
    const res = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': 't=1,v1=deadbeef',
    });
    expect(res.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
    expect(res.body).toEqual(UNIFORM_WEBHOOK_REFUSAL_BODY);
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('upstream unreachable/timeout ⇒ uniform class, never 502/504/404', async () => {
    await startApp();
    fetchMock.mockRejectedValue(new Error('connect ECONNREFUSED'));
    const res = await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': 't=1,v1=deadbeef',
    });
    expect(res.status).toBe(UNIFORM_WEBHOOK_REFUSAL_STATUS);
    expect(res.body).toEqual(UNIFORM_WEBHOOK_REFUSAL_BODY);
    expect(res.contentType).toContain(UNIFORM_WEBHOOK_REFUSAL_CONTENT_TYPE);
  });

  it('lane pin never comes from client input: forged X-Webhook-Lane from the client is ignored — the edge sets tenant', async () => {
    await startApp();
    fetchMock.mockResolvedValue(jsonResponse(200, Buffer.from('{"ok":true}')));
    await post(`/api/v1/webhooks/stripe/${HINT}`, EVENT_BODY, {
      'Stripe-Signature': 't=1,v1=aa',
      'X-Webhook-Lane': 'platform',
    });
    const [, init] = fetchMock.mock.calls[0] as unknown as [
      string,
      { headers: Record<string, string> },
    ];
    expect(init.headers['X-Webhook-Lane']).toBe(WEBHOOK_LANE_TENANT);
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
