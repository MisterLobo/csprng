import { Metadata } from '@grpc/grpc-js';
import { of, throwError } from 'rxjs';
import type { ConsumerPaymentServiceClient } from './booking-payment-grpc-tokens';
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
});
