/**
 * TKT-051q — web read projection (AC4b).
 *
 * Round-trip: a gateway-shaped body (snake_case `booking_envelope` with
 * snake_case inner keys, verbatim with the proto field names) flows through
 * `getBooking()` into `BookingView` unchanged — no case conversion on the
 * read path. The mocked fetch body below IS the gateway JSON shape; the
 * assertion pins that `BookingView` carries it typed as `BookingEnvelopeView`.
 */

import { getBooking } from './api';

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

const realFetch = global.fetch;
afterEach(() => {
  global.fetch = realFetch;
});

describe('getBooking', () => {
  it('returns the booking with its envelope', async () => {
    const gatewayBody = {
      id: 'booking-1',
      provider_id: 'prov-1',
      consumer_id: 'consumer-1',
      slot_start: '2026-11-05T10:00:00Z',
      slot_end: '2026-11-05T11:00:00Z',
      status: 'CONFIRMED',
      created_at: '2026-11-04T00:00:00Z',
      slot_occupied: true,
      booking_envelope: {
        alg: 'AES-256-GCM',
        version: 1,
        booking_id: 'booking-1',
        ciphertext_ephemeral_b64: 'ZXBoZW1lcmFsLWNpcGhlcg==',
        ciphertext_ephemeral_nonce_b64: 'ZXBoZW1lcmFsLW5vbmNl',
        ciphertext_lt_b64: 'bHQtY2lwaGVy',
        ciphertext_lt_nonce_b64: 'bHQtbm9uY2U=',
        dh_salt_b64: 'c2FsdA==',
        ephemeral_consumer_pubkey_b64: 'cHVia2V5',
        ephemeral_consumer_wrapped_privkey_b64: 'd3JhcHBlZA==',
        ephemeral_consumer_wrapped_privkey_nonce_b64: 'd3JhcHBlZC1ub25jZQ==',
      },
    };
    const spy = jest.fn(async () => jsonResponse(200, gatewayBody));
    global.fetch = spy as unknown as typeof fetch;

    const result = await getBooking('booking-1');

    expect(result).toEqual(gatewayBody);
    expect(result.booking_envelope).toEqual(gatewayBody.booking_envelope);
    expect(result.booking_envelope?.ciphertext_ephemeral_b64).toBe(
      'ZXBoZW1lcmFsLWNpcGhlcg==',
    );
    expect(result.booking_envelope?.booking_id).toBe('booking-1');

    const call = spy.mock.calls[0] as unknown as [string, RequestInit];
    expect(call[0]).toBe(
      `/api/booking/bookings/${encodeURIComponent('booking-1')}`,
    );
    expect(call[1].method).toBe('GET');
  });
});
