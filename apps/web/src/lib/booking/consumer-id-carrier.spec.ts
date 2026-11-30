/**
 * TKT-410e — the web booking read's response-side ConsumerID carrier.
 *
 * Hermetic: a fake `fetch` stands in for the same-origin booking BFF. No
 * venue, gateway, credential or network is touched. The one top-level case
 * prints exactly one marker after its assertions; Jest's default reporter
 * indents `console.log` output by four spaces, which is the AC guard.
 */

import { getBooking } from './api';

const BOOKING_ID = 'booking-410e-web';
const AUTHORITATIVE_CONSUMER_ID = 'cons-410e-aUtHoRiTaTiVe-01';

function jsonResponse(body: unknown): Response {
  return {
    ok: true,
    status: 200,
    json: async () => body,
  } as Response;
}

function baseBody(
  extra: Record<string, unknown> = {},
): Record<string, unknown> {
  return {
    id: BOOKING_ID,
    provider_id: 'prov-410e-web',
    slot_start: '2026-11-28T10:00:00Z',
    slot_end: '2026-11-28T11:00:00Z',
    status: 'CONFIRMED',
    created_at: '2026-11-27T00:00:00Z',
    slot_occupied: true,
    ...extra,
  };
}

const realFetch = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = realFetch;
});

it('web booking read forwards the consumer id verbatim', async () => {
  const carriedBody = baseBody({ consumer_id: AUTHORITATIVE_CONSUMER_ID });
  const carriedFetch = jest.fn(async () => jsonResponse(carriedBody));
  globalThis.fetch = carriedFetch as unknown as typeof fetch;

  const carried = await getBooking(BOOKING_ID);
  // Byte-exact pass-through: the web fabricates no id of its own.
  expect(carried.consumer_id).toBe(AUTHORITATIVE_CONSUMER_ID);
  expect(carried).toEqual(carriedBody);
  const [url, init] = carriedFetch.mock.calls[0] ?? [];
  expect(String(url)).toBe(
    `/api/booking/bookings/${encodeURIComponent(BOOKING_ID)}`,
  );
  expect((init as { method?: unknown } | undefined)?.method).toBe('GET');

  // No carrier on the read ⇒ no carrier in the view, never `""` or a made-up
  // participant id. The same assertions hold for an explicitly empty value.
  for (const extra of [{}, { consumer_id: '' }]) {
    const body = baseBody(extra);
    const fetchMock = jest.fn(async () => jsonResponse(body));
    globalThis.fetch = fetchMock as unknown as typeof fetch;
    const view = await getBooking(BOOKING_ID);
    expect(Object.prototype.hasOwnProperty.call(view, 'consumer_id')).toBe(
      false,
    );
    expect(view.consumer_id).toBeUndefined();
    expect(view.consumer_id).not.toBe(AUTHORITATIVE_CONSUMER_ID);
    // Every other read field is forwarded unchanged.
    expect(view.id).toBe(body.id);
    expect(view.provider_id).toBe(body.provider_id);
    expect(view.status).toBe(body.status);
  }

  console.log('AC410E_WEB_FORWARD_OK');
});
