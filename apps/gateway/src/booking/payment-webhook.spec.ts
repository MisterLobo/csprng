import { HttpException, HttpStatus } from '@nestjs/common';
import { Metadata } from '@grpc/grpc-js';
import {
  MAX_PAYMENT_WEBHOOK_BYTES,
  PAYMENT_SIGNATURE_HEADER,
  PAYMENT_TENANT_HEADER,
  PaymentWebhookController,
  parsePaymentTenantHint,
} from './payment-webhook.controller';
import { WebhookRateLimiter } from './webhook-rate-limiter';
import {
  BOOKING_FORBIDDEN_CODES,
  COLLAPSED_FORBIDDEN,
  PAYMENT_COLLAPSED_REFUSAL,
  PAYMENT_TIMESTAMP_REFUSAL,
  mapBookingMachineCode,
  mapPaymentRefusal,
} from './booking-error-allowlist';
import { BookingStatus } from '../proto/csprng/booking/v1/booking';

/**
 * Payment webhook hardening (TKT-051a AC20, ADR-039
 * D16b/D16c/D10d/D9d/D12b).
 *
 * The names in the `it(...)` descriptions are the AC's literal grep targets,
 * so `npx jest --ci --verbose` prints them.
 */

const TENANT_UUID = '11111111-1111-4111-8111-111111111111';

interface CapturedCall {
  rawBody: Uint8Array;
  signature: string;
  metadata: Metadata;
}

function fakeClient(options?: { reject?: Error }) {
  const calls: CapturedCall[] = [];
  const client = {
    applyPaymentSignal: (request: any, metadata: Metadata) => ({
      toPromise: () => {
        calls.push({
          rawBody: request.rawBody,
          signature: request.signature,
          metadata,
        });
        if (options?.reject) return Promise.reject(options.reject);
        return Promise.resolve({
          booking: {
            id: 'bk-1',
            status: BookingStatus.BOOKING_STATUS_HELD,
          },
          applied: true,
          duplicate: false,
        });
      },
    }),
  };
  return { client: client as any, calls };
}

function webhookRequest(overrides: Record<string, any> = {}): any {
  return {
    rawBody: Buffer.from('{"event":"charge.succeeded","amount":100}'),
    body: {},
    headers: {
      [PAYMENT_TENANT_HEADER]: TENANT_UUID,
      [PAYMENT_SIGNATURE_HEADER]: 'sig-abc',
    },
    ip: '203.0.113.9',
    socket: { remoteAddress: '203.0.113.9' },
    ...overrides,
  };
}

async function captureRefusal(
  controller: PaymentWebhookController,
  req: any,
): Promise<HttpException> {
  try {
    await controller.handlePaymentWebhook(req);
  } catch (err) {
    if (err instanceof HttpException) return err;
    throw err;
  }
  throw new Error('expected the webhook to refuse');
}

describe('Payment webhook hardening (TKT-051a AC20)', () => {
  it('TestWebhookRawBodyForwarded forwards the exact signed bytes, unparsed', async () => {
    // Deliberately unusual spacing/newline: a parser would normalise it.
    const raw = Buffer.from(
      '{"event": "charge.succeeded",\n  "amount": 100}\n',
    );
    const { client, calls } = fakeClient();
    const controller = new PaymentWebhookController(
      client,
      new WebhookRateLimiter(),
    );

    const result = await controller.handlePaymentWebhook(
      webhookRequest({
        rawBody: raw,
        headers: {
          [PAYMENT_TENANT_HEADER]: TENANT_UUID,
          [PAYMENT_SIGNATURE_HEADER]: 'sig-abc',
        },
      }),
    );

    expect(calls).toHaveLength(1);
    // BYTE-FOR-BYTE: nothing was parsed or re-encoded.
    expect(Buffer.from(calls[0].rawBody).equals(raw)).toBe(true);
    expect(calls[0].signature).toBe('sig-abc');
    expect(result.status).toBe('HELD');
  });

  it('TestWebhookRateLimiterFailClosed denies when the limiter cannot decide', async () => {
    // 1. A broken clock is a limiter error and MUST deny.
    const brokenClock = new WebhookRateLimiter({
      now: () => {
        throw new Error('clock unavailable');
      },
    });
    const decision = brokenClock.consume('203.0.113.9');
    expect(decision.allowed).toBe(false);
    expect(decision.reason).toBe('limiter_error');

    // 2. Exhausting the fixed window denies too.
    const tiny = new WebhookRateLimiter({ max: 1, windowMs: 60_000 });
    expect(tiny.consume('a').allowed).toBe(true);
    expect(tiny.consume('a').allowed).toBe(false);

    // 3. A limiter that THROWS collapses through the controller's refusal.
    const throwingLimiter = {
      consume: () => {
        throw new Error('limiter exploded');
      },
    } as unknown as WebhookRateLimiter;
    const { client } = fakeClient();
    const controller = new PaymentWebhookController(client, throwingLimiter);
    const refusal = await captureRefusal(controller, webhookRequest());
    expect(refusal.getStatus()).toBe(HttpStatus.FORBIDDEN);
    expect(refusal.getResponse()).toEqual(PAYMENT_COLLAPSED_REFUSAL.body);
  });

  it('TestWebhookFailureCollapse collapses every failure mode to one refusal', async () => {
    const makeController = (limiter?: WebhookRateLimiter) => {
      const { client } = fakeClient({ reject: new Error('bad signature') });
      return new PaymentWebhookController(
        client,
        limiter ?? new WebhookRateLimiter(),
      );
    };

    const cases: Array<{ name: string; run: () => Promise<HttpException> }> = [
      {
        name: 'rate limited',
        run: () =>
          captureRefusal(
            makeController({
              consume: () =>
                ({
                  allowed: false,
                  retryAfterSeconds: 30,
                  reason: 'window_exhausted',
                }) as any,
            } as unknown as WebhookRateLimiter),
            webhookRequest(),
          ),
      },
      {
        name: 'limiter error',
        run: () =>
          captureRefusal(
            makeController({
              consume: () => {
                throw new Error('limiter down');
              },
            } as unknown as WebhookRateLimiter),
            webhookRequest(),
          ),
      },
      {
        name: 'malformed tenant hint',
        run: () =>
          captureRefusal(
            makeController(),
            webhookRequest({
              headers: {
                [PAYMENT_TENANT_HEADER]: 'tenant-a',
                [PAYMENT_SIGNATURE_HEADER]: 'sig-abc',
              },
            }),
          ),
      },
      {
        name: 'unknown tenant (valid uuid) still refuses via the backend',
        run: () => captureRefusal(makeController(), webhookRequest()),
      },
      {
        name: 'missing raw body',
        run: () =>
          captureRefusal(
            makeController(),
            webhookRequest({ rawBody: undefined, body: {} }),
          ),
      },
      {
        name: 'oversized raw body',
        run: () =>
          captureRefusal(
            makeController(),
            webhookRequest({
              rawBody: Buffer.alloc(MAX_PAYMENT_WEBHOOK_BYTES + 1),
            }),
          ),
      },
      {
        name: 'missing signature',
        run: () =>
          captureRefusal(
            makeController(),
            webhookRequest({
              headers: { [PAYMENT_TENANT_HEADER]: TENANT_UUID },
            }),
          ),
      },
    ];

    const bodies: unknown[] = [];
    for (const testCase of cases) {
      const refusal = await testCase.run();
      expect({ name: testCase.name, status: refusal.getStatus() }).toEqual({
        name: testCase.name,
        status: HttpStatus.FORBIDDEN,
      });
      bodies.push(refusal.getResponse());
    }

    // EVERY failure mode is the SAME browser-visible body: no oracle.
    expect(bodies).toHaveLength(cases.length);
    for (const body of bodies) {
      expect(body).toEqual(PAYMENT_COLLAPSED_REFUSAL.body);
    }
    expect(new Set(bodies.map((b) => JSON.stringify(b))).size).toBe(1);
  });

  it('TestForbiddenCodesCollapse collapses all four attacker-reachable cases and keeps the timestamp distinct', () => {
    // The five FORBIDDEN_* codes collapse to ONE browser-visible code.
    expect(BOOKING_FORBIDDEN_CODES).toHaveLength(5);
    const forbidden = BOOKING_FORBIDDEN_CODES.map((code) =>
      mapBookingMachineCode(code),
    );
    for (const result of forbidden) expect(result).toEqual(COLLAPSED_FORBIDDEN);
    expect(new Set(forbidden.map((r) => JSON.stringify(r))).size).toBe(1);

    // The FOUR attacker-reachable payment causes are indistinguishable.
    const attackerReachable = [
      'resolver_miss',
      'unconfigured_verifier',
      'bad_signature',
      'malformed_tenant_hint',
    ] as const;
    const collapsed = attackerReachable.map((reason) =>
      mapPaymentRefusal(reason),
    );
    expect(collapsed).toHaveLength(4);
    for (const result of collapsed) {
      expect(result).toEqual(PAYMENT_COLLAPSED_REFUSAL);
    }
    expect(new Set(collapsed.map((r) => JSON.stringify(r))).size).toBe(1);

    // The timestamp refusal is reachable only after a valid signature.
    expect(mapPaymentRefusal('timestamp_out_of_tolerance')).toEqual(
      PAYMENT_TIMESTAMP_REFUSAL,
    );
    expect(PAYMENT_TIMESTAMP_REFUSAL.body.code).not.toBe(
      PAYMENT_COLLAPSED_REFUSAL.body.code,
    );
  });

  it('TestNoHostDerivedTenantHeader forwards only x-payment-tenant, never the Host-derived tenant', async () => {
    const { client, calls } = fakeClient();
    const controller = new PaymentWebhookController(
      client,
      new WebhookRateLimiter(),
    );

    await controller.handlePaymentWebhook(
      webhookRequest({
        headers: {
          host: 'evil-tenant.example.com',
          'x-tenant-id': 'host-derived-tenant-must-not-ride',
          authorization: 'Bearer client-token-must-not-ride',
          [PAYMENT_TENANT_HEADER]: TENANT_UUID,
          [PAYMENT_SIGNATURE_HEADER]: 'sig-abc',
        },
      }),
    );

    expect(calls).toHaveLength(1);
    const metadata = calls[0].metadata;
    // The ONE tenant source the signature authenticates.
    expect(metadata.get(PAYMENT_TENANT_HEADER)).toEqual([TENANT_UUID]);
    // None of the forbidden second sources ride the hop (D9d/D16d).
    expect(metadata.get('x-tenant-id')).toEqual([]);
    expect(metadata.get('authorization')).toEqual([]);
    expect(metadata.get('host')).toEqual([]);
  });

  it('refuses a non-UUID tenant hint BEFORE any lookup', async () => {
    expect(parsePaymentTenantHint('tenant-a')).toBeUndefined();
    expect(parsePaymentTenantHint('../../../etc/passwd')).toBeUndefined();
    expect(parsePaymentTenantHint(undefined)).toBeUndefined();
    expect(parsePaymentTenantHint(TENANT_UUID)).toBe(TENANT_UUID);

    const { client, calls } = fakeClient();
    const controller = new PaymentWebhookController(
      client,
      new WebhookRateLimiter(),
    );
    const refusal = await captureRefusal(
      controller,
      webhookRequest({
        headers: {
          [PAYMENT_TENANT_HEADER]: 'not-a-uuid',
          [PAYMENT_SIGNATURE_HEADER]: 'sig-abc',
        },
      }),
    );
    expect(refusal.getStatus()).toBe(HttpStatus.FORBIDDEN);
    expect(refusal.getResponse()).toEqual(PAYMENT_COLLAPSED_REFUSAL.body);
    // No lookup: the backend was never called.
    expect(calls).toHaveLength(0);
  });
});
