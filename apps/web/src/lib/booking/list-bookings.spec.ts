/**
 * TKT-307b — bookings-list adapter spec (fetch-mocked, six pinned cases).
 *
 * The REAL `listBookings` runs unmocked; only `global.fetch` is replaced,
 * so the URL, headers, cursor loop, wire→entry mapping and fail-closed
 * validation are all exercised. Every case sends a bearer so server-side
 * C-side scoping is driven through the pinned seam; no client role field
 * exists to assert. No gateway, no DB — deterministic in jsdom.
 */
import { JourneyApiError } from './api';
import { listBookings } from './list-bookings';

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

/** One wire row with pinned defaults; override per case. */
function wireRow(
  overrides: Record<string, unknown> = {},
): Record<string, unknown> {
  return {
    booking_id: 'bkg-307b-1',
    provider_id: 'prov-307b-1',
    status: 'CONFIRMED',
    slot_start_utc: '2099-01-01T10:00:00Z',
    slot_end_utc: '2099-01-01T11:00:00Z',
    created_at: '2099-01-01T09:00:00Z',
    ...overrides,
  };
}

const realFetch = global.fetch;
afterEach(() => {
  global.fetch = realFetch;
});

describe('TKT-307b — listBookings against GET /api/v1/bookings', () => {
  it('1. single page: maps the wire row and sends page_size=100 with the bearer', async () => {
    const spy = jest.fn(async () =>
      jsonResponse(200, {
        bookings: [
          wireRow({
            booking_id: 'bkg-single',
            provider_id: 'prov-307b-abc',
            status: 'PENDING',
          }),
        ],
        next_cursor: '',
      }),
    );
    global.fetch = spy as unknown as typeof fetch;

    const entries = await listBookings('bearer-token-307b');

    expect(entries).toHaveLength(1);
    expect(entries[0]).toEqual({
      id: 'bkg-single',
      providerDisplayName: 'prov-307b-abc',
      serviceLabel: '',
      slotStartUtc: '2099-01-01T10:00:00Z',
      slotEndUtc: '2099-01-01T11:00:00Z',
      status: 'PENDING',
    });
    const [url, init] = spy.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toContain('/api/v1/bookings');
    expect(url).toContain('page_size=100');
    expect(url).not.toContain('cursor=');
    expect(init.method).toBe('GET');
    expect((init.headers as Record<string, string>)['Authorization']).toBe(
      'Bearer bearer-token-307b',
    );
    expect(spy).toHaveBeenCalledTimes(1);
  });

  it('2. two pages: concatenates in wire order and follows next_cursor', async () => {
    const spy = jest
      .fn()
      .mockResolvedValueOnce(
        jsonResponse(200, {
          bookings: [wireRow({ booking_id: 'b1', provider_id: 'p1' })],
          next_cursor: 'c1',
        }),
      )
      .mockResolvedValueOnce(
        jsonResponse(200, {
          bookings: [
            wireRow({
              booking_id: 'b2',
              provider_id: 'p2',
              slot_start_utc: '2099-01-02T10:00:00Z',
              slot_end_utc: '2099-01-02T11:00:00Z',
            }),
          ],
          next_cursor: '',
        }),
      );
    global.fetch = spy as unknown as typeof fetch;

    const entries = await listBookings('tok');

    expect(entries.map((entry) => entry.id)).toEqual(['b1', 'b2']);
    expect(entries.map((entry) => entry.providerDisplayName)).toEqual([
      'p1',
      'p2',
    ]);
    expect(spy).toHaveBeenCalledTimes(2);
    expect((spy.mock.calls[1] as unknown as [string])[0]).toContain(
      'cursor=c1',
    );
  });

  it('3. repeated cursor guard: stops without a third fetch', async () => {
    const spy = jest
      .fn()
      .mockResolvedValueOnce(
        jsonResponse(200, {
          bookings: [wireRow({ booking_id: 'b1' })],
          next_cursor: 'c1',
        }),
      )
      .mockResolvedValueOnce(
        jsonResponse(200, {
          bookings: [wireRow({ booking_id: 'b2' })],
          next_cursor: 'c1',
        }),
      );
    global.fetch = spy as unknown as typeof fetch;

    const entries = await listBookings('tok');

    expect(entries.map((entry) => entry.id)).toEqual(['b1', 'b2']);
    expect(spy).toHaveBeenCalledTimes(2);
  });

  it('4. malformed body: non-array bookings fails closed', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(200, { bookings: 'not-an-array', next_cursor: '' }),
    ) as unknown as typeof fetch;

    const err = await listBookings('tok').catch((e: unknown) => e);

    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).code).toBe(
      'invalid_bookings_list_response',
    );
    expect((err as JourneyApiError).status).toBe(502);
  });

  it('5. unknown status: fails closed via statusLabel at map time', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(200, {
        bookings: [wireRow({ booking_id: 'b1', status: 'MYSTERY_STATE' })],
        next_cursor: '',
      }),
    ) as unknown as typeof fetch;

    const err = await listBookings('tok').catch((e: unknown) => e);

    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).code).toBe('unmapped_booking_status');
  });

  it('6. empty list: resolves an empty array', async () => {
    global.fetch = jest.fn(async () =>
      jsonResponse(200, { bookings: [], next_cursor: '' }),
    ) as unknown as typeof fetch;

    await expect(listBookings('tok')).resolves.toEqual([]);
  });
});
