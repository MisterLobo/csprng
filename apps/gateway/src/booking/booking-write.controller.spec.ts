import { BookingController } from './booking.controller';
import type { BookingJourneyServiceClient } from './booking-grpc-tokens';
import type { AvailabilityServiceClient } from '../proto/csprng/availability/v1/availability';
import { of } from 'rxjs';

/**
 * TKT-051y AC8 — the gateway consumes a core-returned TransitionResponse on
 * all three write legs. These cases are CREATED BY TKT-051y (the pre-existing
 * booking.controller.spec.ts has no confirm/reject case and pins `{}` on
 * cancel). The fake gRPC client stands in for core; no production substitute
 * is used.
 */

type CancelRequest = Parameters<BookingController['cancelBooking']>[1];

function reqWith(headers: Record<string, string>): CancelRequest {
  return { headers } as unknown as CancelRequest;
}

const availabilityStub = {} as unknown as AvailabilityServiceClient;

function bookingClientFake(
  method: 'confirmBooking' | 'rejectBooking' | 'cancelBooking',
  response: unknown,
  calls: Array<unknown>,
) {
  const fn = (request: unknown) => {
    calls.push(request);
    return of(response);
  };
  return { [method]: fn } as unknown as BookingJourneyServiceClient;
}

function transition(status: string, slotReleased: boolean, refunded: boolean) {
  return {
    transition: {
      booking: {
        id: 'bk-1',
        status,
        createdAt: '2026-11-01T08:00:00Z',
      },
      transitioned: true,
      slotReleased,
      refunded,
    },
  };
}

describe('BookingController write legs (TKT-051y AC8)', () => {
  it('confirmBooking renders the confirm TransitionResponse', async () => {
    const calls: unknown[] = [];
    const client = bookingClientFake(
      'confirmBooking',
      transition('CONFIRMED', false, false),
      calls,
    );
    const handler = new BookingController(client, availabilityStub);

    const result = await handler.confirmBooking('bk-1');

    expect(calls).toEqual([{ bookingId: 'bk-1' }]);
    expect(result).toEqual({
      booking_id: 'bk-1',
      status: 'CONFIRMED',
      transitioned: true,
      slot_released: false,
      refunded: false,
    });
  });

  it('rejectBooking renders the reject TransitionResponse', async () => {
    const calls: unknown[] = [];
    const client = bookingClientFake(
      'rejectBooking',
      transition('RELEASED', true, true),
      calls,
    );
    const handler = new BookingController(client, availabilityStub);

    const result = await handler.rejectBooking('bk-1');

    expect(calls).toEqual([{ bookingId: 'bk-1' }]);
    expect(result).toEqual({
      booking_id: 'bk-1',
      status: 'RELEASED',
      transitioned: true,
      slot_released: true,
      refunded: true,
    });
  });

  it('cancelBooking consumes the TransitionResponse and returns 200', async () => {
    const calls: unknown[] = [];
    const client = bookingClientFake(
      'cancelBooking',
      transition('CANCELLED', true, false),
      calls,
    );
    const handler = new BookingController(client, availabilityStub);

    const result = await handler.cancelBooking(
      'bk-1',
      reqWith({ 'x-consumer-id': 'c-1' }),
    );

    expect(calls).toEqual([{ bookingId: 'bk-1' }]);
    // The cancel leg consumes the transition on the wire but still answers
    // {} today; rendering a cancel transition body is the gateway owner's
    // handoff, out of scope for TKT-051y.
    expect(result).toEqual({});
  });
});
