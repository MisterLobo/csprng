import { Metadata } from '@grpc/grpc-js';
import { of, throwError } from 'rxjs';
import type { ConsumerPaymentServiceClient } from './booking-payment-grpc-tokens';
import type { BookingJourneyServiceClient } from './booking-grpc-tokens';
import { BookingPaymentController } from './booking-payment.controller';

/**
 * TKT-307c AC16 — the C-side routes forward to Core's consumer payment RPCs
 * with the caller's bearer verbatim as gRPC authorization metadata. A client
 * supplied x-consumer-id is never read: Core derives identity from the
 * validated bearer sub and tenant claim.
 */

function reqWith(headers: Record<string, string>): {
  headers: Record<string, string>;
} {
  return { headers };
}

describe('BookingPaymentController (TKT-307c)', () => {
  const bearer = 'Bearer consumer-jwt-token';

  it('forwards setup-intent with the bearer and returns the client secret', async () => {
    let seen: Metadata | undefined;
    const client = {
      createPaymentSetupIntent: (request: unknown, metadata?: Metadata) => {
        seen = metadata;
        expect(request).toEqual({
          bookingId: 'bk-1',
          idempotencyKey: 'setup-key-1',
        });
        return of({ clientSecret: 'seti_test_secret_value' });
      },
      savePaymentMethod: () => of({ saved: true }),
    } as unknown as ConsumerPaymentServiceClient;
    const controller = new BookingPaymentController(client);

    const result = await controller.setupIntent(
      'bk-1',
      reqWith({
        authorization: bearer,
        'idempotency-key': 'setup-key-1',
        'x-consumer-id': 'attacker-supplied-id',
      }),
    );

    expect(result.clientSecret).toBe('seti_test_secret_value');
    expect(seen?.get('authorization')).toEqual([bearer]);
    expect(seen?.get('x-consumer-id')).toEqual([]);
  });

  it('forwards a mask-only pm_ ref to save-method', async () => {
    let seen: Metadata | undefined;
    const client = {
      createPaymentSetupIntent: () => of({ clientSecret: 'x' }),
      savePaymentMethod: (request: unknown, metadata?: Metadata) => {
        seen = metadata;
        expect(request).toEqual({
          bookingId: 'bk-1',
          paymentMethodRef: 'pm_1AbcXYZ',
          idempotencyKey: 'save-key-1',
        });
        return of({ saved: true });
      },
    } as unknown as ConsumerPaymentServiceClient;
    const controller = new BookingPaymentController(client);

    const result = await controller.saveMethod(
      'bk-1',
      { payment_method_ref: 'pm_1AbcXYZ' },
      reqWith({ authorization: bearer, 'idempotency-key': 'save-key-1' }),
    );

    expect(result).toEqual({ saved: true });
    expect(seen?.get('authorization')).toEqual([bearer]);
  });

  /**
   * TKT-307c reopen — CROSS-BOUNDARY CONTRACT TEST. This is the exact body the
   * REAL web adapter sends: `body: { payment_method_id: pmRef }` at
   * apps/web/src/lib/booking/checkout.ts:274. Both earlier grade-A suites
   * mocked the opposite boundary, so neither caught the field-name mismatch
   * that made every production save-method return 400 invalid_payment_request.
   * Feeding this literal shape through the real controller locks the seam: a
   * future rename on either side now fails CI.
   */
  it('accepts the exact save-method body the real web adapter sends (payment_method_id)', async () => {
    let forwarded: unknown;
    const client = {
      createPaymentSetupIntent: () => of({ clientSecret: 'x' }),
      savePaymentMethod: (request: unknown) => {
        forwarded = request;
        return of({ saved: true });
      },
    } as unknown as ConsumerPaymentServiceClient;
    const controller = new BookingPaymentController(client);

    // Literal shape copied from the real adapter's fetch body (checkout.ts:274).
    const webBody = { payment_method_id: 'pm_1WebAdapterRef' };
    const result = await controller.saveMethod(
      'bk-1',
      webBody,
      reqWith({ authorization: bearer, 'idempotency-key': 'save-key-web' }),
    );

    // No 400 thrown, and the pm_ ref is forwarded to Core under the RPC key.
    expect(result).toEqual({ saved: true });
    expect(forwarded).toEqual({
      bookingId: 'bk-1',
      paymentMethodRef: 'pm_1WebAdapterRef',
      idempotencyKey: 'save-key-web',
    });
  });

  it('refuses with a generic envelope and never echoes the token on a downstream failure', async () => {
    const client = {
      createPaymentSetupIntent: () =>
        throwError(() => new Error('upstream ' + bearer)),
      savePaymentMethod: () => of({ saved: true }),
    } as unknown as ConsumerPaymentServiceClient;
    const controller = new BookingPaymentController(client);

    await expect(
      controller.setupIntent(
        'bk-1',
        reqWith({ authorization: bearer, 'idempotency-key': 'k' }),
      ),
    ).rejects.toMatchObject({
      status: 403,
      response: {
        code: 'payment_unavailable',
        message: 'Payment is not available for this booking',
      },
    });
  });

  it('refuses malformed requests before any downstream call', async () => {
    const client = {
      createPaymentSetupIntent: jest.fn(),
      savePaymentMethod: jest.fn(),
    } as unknown as ConsumerPaymentServiceClient;
    const controller = new BookingPaymentController(client);

    await expect(
      controller.setupIntent('bk-1', reqWith({ authorization: bearer })),
    ).rejects.toMatchObject({ status: 400 });
    await expect(
      controller.saveMethod(
        'bk-1',
        {},
        reqWith({ authorization: bearer, 'idempotency-key': 'k' }),
      ),
    ).rejects.toMatchObject({ status: 400 });
    expect(client.createPaymentSetupIntent).not.toHaveBeenCalled();
    expect(client.savePaymentMethod).not.toHaveBeenCalled();
  });

  /**
   * TKT-156g — the dev-only simulation route. Named with a distinctive prefix
   * so the AC pass bars select exactly one case each (Jest 30 exits 0 on a
   * zero-match filter, so the bars also assert numPassedTests === 1).
   */
  describe('Simulate Payment (TKT-156g)', () => {
    const DEV_KEYS = [
      'CSPRNG_BOOKING_PAYMENT_NOOP',
      'APP_ENV',
      'CSPRNG_ENV',
      'ENV',
    ] as const;
    let savedEnv: Record<string, string | undefined>;

    beforeEach(() => {
      savedEnv = {};
      for (const key of DEV_KEYS) {
        savedEnv[key] = process.env[key];
        delete process.env[key];
      }
    });

    afterEach(() => {
      for (const key of DEV_KEYS) {
        const value = savedEnv[key];
        if (value === undefined) delete process.env[key];
        else process.env[key] = value;
      }
    });

    function noopPaymentClient(): ConsumerPaymentServiceClient {
      return {
        createPaymentSetupIntent: jest.fn(),
        savePaymentMethod: jest.fn(),
      } as unknown as ConsumerPaymentServiceClient;
    }

    it('Simulate Payment dev enabled forwards bearer', async () => {
      process.env['CSPRNG_BOOKING_PAYMENT_NOOP'] = '1';
      let seen: Metadata | undefined;
      let forwarded: unknown;
      const journey = {
        simulateBookingPayment: (request: unknown, metadata?: Metadata) => {
          forwarded = request;
          seen = metadata;
          return of({ booking: undefined });
        },
      } as unknown as BookingJourneyServiceClient;
      const controller = new BookingPaymentController(
        noopPaymentClient(),
        journey,
      );

      const result = await controller.simulatePayment(
        'bk-sim-1',
        reqWith({ authorization: bearer, 'x-consumer-id': 'fabricated' }),
      );

      // Only the opaque path id and the one validated bearer cross the seam.
      expect(forwarded).toEqual({ bookingId: 'bk-sim-1' });
      expect(seen?.get('authorization')).toEqual([bearer]);
      expect(result).toEqual({ booking: undefined });
    });

    it('Simulate Payment disabled returns 404', async () => {
      process.env['CSPRNG_BOOKING_PAYMENT_NOOP'] = '0';
      const simulate = jest.fn();
      const journey = {
        simulateBookingPayment: simulate,
      } as unknown as BookingJourneyServiceClient;
      const controller = new BookingPaymentController(
        noopPaymentClient(),
        journey,
      );

      await expect(
        controller.simulatePayment(
          'bk-sim-1',
          reqWith({ authorization: bearer }),
        ),
      ).rejects.toMatchObject({ status: 404 });
      expect(simulate).not.toHaveBeenCalled();
    });

    it('Simulate Payment prod env returns 404', async () => {
      process.env['CSPRNG_BOOKING_PAYMENT_NOOP'] = '1';
      process.env['APP_ENV'] = ' Production ';
      const simulate = jest.fn();
      const journey = {
        simulateBookingPayment: simulate,
      } as unknown as BookingJourneyServiceClient;
      const controller = new BookingPaymentController(
        noopPaymentClient(),
        journey,
      );

      await expect(
        controller.simulatePayment(
          'bk-sim-1',
          reqWith({ authorization: bearer }),
        ),
      ).rejects.toMatchObject({ status: 404 });
      expect(simulate).not.toHaveBeenCalled();
    });
  });
});
