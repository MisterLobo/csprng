import { BadRequestException } from '@nestjs/common';
import { BookingRouteHandler } from './booking.route-handler';

/**
 * AC14 / AC20 / AC24 — the booking leg fails closed.
 *
 * The consumer-identity seam and the tri-state slot checker are PORTs
 * whose production wiring is unpopulated; tests inject DOUBLES
 * (ADR-039 D19c/D20a/D32a). A double is the sanctioned way to exercise
 * the refused path — a production substitute is forbidden.
 */

function reqWith(headers: Record<string, string> = {}) {
  return { headers } as any;
}

function rejectingClient(message: string) {
  return {
    querySlots: () => ({ toPromise: () => Promise.reject(new Error(message)) }),
  } as any;
}

describe('BookingRouteHandler (TKT-051a AC14/AC20/AC24)', () => {
  const availabilityOk = {
    querySlots: () => ({
      toPromise: () =>
        Promise.resolve({
          providerId: 'prov-1',
          slots: [
            {
              startUtc: '2026-11-01T09:00:00Z',
              endUtc: '2026-11-01T09:30:00Z',
            },
          ],
          nextCursor: '',
          windowAdjusted: false,
        }),
    }),
  } as any;

  const availabilityEmpty = {
    querySlots: () => ({
      toPromise: () =>
        Promise.resolve({
          providerId: 'prov-1',
          slots: [],
          nextCursor: '',
          windowAdjusted: false,
        }),
    }),
  } as any;

  const bookingOk = {
    createBooking: () => ({
      toPromise: () =>
        Promise.resolve({
          transition: {
            booking: {
              id: 'bk-1',
              status: 'HELD',
              createdAt: '2026-11-01T08:00:00Z',
            },
          },
        }),
    }),
    cancelBooking: () => ({ toPromise: () => Promise.resolve({}) }),
  } as any;

  describe('POST /v1/bookings (AC14)', () => {
    it('refuses with CONSUMER_IDENTITY_UNAVAILABLE when x-consumer-id is absent', async () => {
      const handler = new BookingRouteHandler(bookingOk, availabilityOk);
      await expect(
        handler.createBooking({}, reqWith({ 'idempotency-key': 'k1' })),
      ).rejects.toThrow('CONSUMER_IDENTITY_UNAVAILABLE');
    });

    it('refuses with IDEMPOTENCY_KEY_REQUIRED when the key is absent', async () => {
      const handler = new BookingRouteHandler(bookingOk, availabilityOk);
      await expect(
        handler.createBooking({}, reqWith({ 'x-consumer-id': 'c-1' })),
      ).rejects.toThrow('IDEMPOTENCY_KEY_REQUIRED');
    });

    it('returns the 422 off-schedule class when no bookable slot exists in the window', async () => {
      const handler = new BookingRouteHandler(bookingOk, availabilityEmpty);
      await expect(
        handler.createBooking(
          { providerId: 'prov-1', slotStartUtc: 'x', slotEndUtc: 'y' },
          reqWith({ 'x-consumer-id': 'c-1', 'idempotency-key': 'k1' }),
        ),
      ).rejects.toThrow('SLOT_UNAVAILABLE');
    });

    it('returns the 409 occupied class when the saga answers occupied', async () => {
      const occupied = {
        createBooking: () => ({
          toPromise: () => Promise.reject(new Error('SLOT_OCCUPIED')),
        }),
        cancelBooking: () => ({ toPromise: () => Promise.resolve({}) }),
      } as any;
      const handler = new BookingRouteHandler(occupied, availabilityOk);
      await expect(
        handler.createBooking(
          { providerId: 'prov-1', slotStartUtc: 'x', slotEndUtc: 'y' },
          reqWith({ 'x-consumer-id': 'c-1', 'idempotency-key': 'k1' }),
        ),
      ).rejects.toBeInstanceOf(BadRequestException);
    });

    it('returns only booking_id / status / created_at on success (no consumer_id / tenant_id / money)', async () => {
      const handler = new BookingRouteHandler(bookingOk, availabilityOk);
      const out = await handler.createBooking(
        { providerId: 'prov-1', slotStartUtc: 'x', slotEndUtc: 'y' },
        reqWith({ 'x-consumer-id': 'c-1', 'idempotency-key': 'k1' }),
      );
      expect(Object.keys(out as any).sort()).toEqual([
        'booking_id',
        'created_at',
        'status',
      ]);
    });
  });

  describe('GET /v1/bookings/:id (AC20)', () => {
    it('refuses with BOOKING_READ_AUDIT_UNAVAILABLE when x-tenant-id is present', async () => {
      const handler = new BookingRouteHandler(bookingOk, availabilityOk);
      await expect(
        handler.readBooking('bk-1', reqWith({ 'x-tenant-id': 'tenant-x' })),
      ).rejects.toThrow('BOOKING_READ_AUDIT_UNAVAILABLE');
    });

    it('refuses with BOOKING_NOT_LIVE when the booking leg is not live', async () => {
      const handler = new BookingRouteHandler(bookingOk, availabilityOk);
      await expect(handler.readBooking('bk-1', reqWith({}))).rejects.toThrow(
        'BOOKING_NOT_LIVE',
      );
    });
  });

  describe('POST /v1/bookings/:id/cancel (AC24)', () => {
    it('refuses with CONSUMER_IDENTITY_UNAVAILABLE when x-consumer-id is absent', async () => {
      const handler = new BookingRouteHandler(bookingOk, availabilityOk);
      await expect(handler.cancelBooking('bk-1', reqWith({}))).rejects.toThrow(
        'CONSUMER_IDENTITY_UNAVAILABLE',
      );
    });

    it('returns {} on a successful cancel', async () => {
      const handler = new BookingRouteHandler(bookingOk, availabilityOk);
      await expect(
        handler.cancelBooking('bk-1', reqWith({ 'x-consumer-id': 'c-1' })),
      ).resolves.toEqual({});
    });
  });
});
