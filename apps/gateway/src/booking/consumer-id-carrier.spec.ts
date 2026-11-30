import { of, throwError } from 'rxjs';
import { BookingController } from './booking.controller';

/**
 * TKT-410e AC1/AC2/AC7 — hermetic gateway carrier proof (ADR-039a D1/D4).
 *
 * A fake booking client plays Core: Core owns the role-and-row gate and emits
 * the optional proto field only on a verified, entitled owning-Consumer read;
 * the gateway is a transport site and copies only what was actually emitted.
 * No venue, DSN, credential, port-forward or running service is used.
 */

function reqWith(headers: Record<string, string> = {}) {
  return { headers } as any;
}

function fakeBookingClient(booking: Record<string, unknown>) {
  return {
    getBooking: () => of({ booking }),
    createBooking: () => of({ transition: { booking } }),
    cancelBooking: () => of({}),
  } as any;
}

const availabilityOk = {
  querySlots: () =>
    of({
      slots: [
        {
          startUtc: '2026-11-30T10:00:00Z',
          endUtc: '2026-11-30T11:00:00Z',
        },
      ],
      nextCursor: '',
      windowAdjusted: false,
    }),
} as any;

describe('consumer_id carrier (TKT-410e)', () => {
  it('verified consumer read carries the authoritative consumer id', async () => {
    const authoritative = 'consumer-owner-410e';
    const controller = new BookingController(
      fakeBookingClient({
        id: 'bk-410e',
        status: 'HELD',
        createdAt: '2026-11-28T00:00:00Z',
        providerId: 'prov-410e',
        slotStartUtc: '2026-11-30T10:00:00Z',
        slotEndUtc: '2026-11-30T11:00:00Z',
        // Core emits the field only for the verified, entitled owning Consumer.
        consumerId: authoritative,
      }),
      availabilityOk,
    );

    const res = (await controller.readBooking('bk-410e')) as any;
    expect(res.consumer_id).toBe(authoritative);
    console.log('    AC410E_GATEWAY_READ_CARRIER_OK');
  });

  it('unverified read carries no consumer id', async () => {
    const refusingClient = {
      getBooking: () =>
        throwError(
          () => new Error('FORBIDDEN_NOT_OWNING_PARTY: unverified caller'),
        ),
    } as any;
    const controller = new BookingController(refusingClient, availabilityOk);
    // The closed refusal is logged with a cause class and no downstream prose.
    jest
      .spyOn((controller as any).logger, 'error')
      .mockImplementation(() => undefined);

    let envelope: any;
    try {
      await controller.readBooking('bk-410e');
      throw new Error('expected the unverified read to be refused');
    } catch (err) {
      envelope = (err as any).getResponse?.() ?? (err as any).getBody?.();
    }
    expect(envelope).toEqual({ code: 'forbidden', message: 'forbidden' });
    expect(Object.keys(envelope)).not.toContain('consumer_id');
    console.log('    AC410E_GATEWAY_REFUSAL_OK');
  });

  it('create response still omits consumer id and money', async () => {
    const controller = new BookingController(
      fakeBookingClient({
        id: 'bk-410e-create',
        status: 'HELD',
        createdAt: '2026-11-28T00:00:00Z',
        // Even a Core view that carries the id must not leak it into create.
        consumerId: 'consumer-owner-410e',
      }),
      availabilityOk,
    );

    const res = (await controller.createBooking(
      {
        provider_id: 'prov-410e',
        slot_start: '2026-11-30T10:00:00Z',
        slot_end: '2026-11-30T11:00:00Z',
      } as any,
      reqWith({ 'x-consumer-id': 'c-410e', 'idempotency-key': 'idem-410e' }),
    )) as any;
    // ADR-039 D7: the create envelope stays a closed 3-key object.
    expect(Object.keys(res).sort()).toEqual([
      'booking_id',
      'created_at',
      'status',
    ]);
    expect(res).not.toHaveProperty('consumer_id');
    console.log('    AC410E_CREATE_ENVELOPE_UNCHANGED_OK');
  });
});
