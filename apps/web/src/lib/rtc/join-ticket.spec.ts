/**
 * Join-ticket contract specs (TKT-207j).
 *
 * Hermetic: the `/mint` request is mocked — no server, no venue, no
 * network. Two tests cover the contract the primary pages depend on: a
 * FRESH ticket per call, and a locally refused room id that never mints.
 *
 * Each test PRINTS its marker with `console.log` AFTER its assertions:
 * jest's default reporter prints no test names, so the printed literal is
 * the only thing the AC bars can bite on.
 */

import {
  createJoinTicketAuth,
  fetchJoinTicket,
  isValidJoinRoom,
  JOIN_TICKET_INVALID_ROOM,
  JOIN_TICKET_ROOM_PATTERN,
} from './join-ticket';

const SIGNAL_URL = 'http://signal.test';
const ROOM_ID = 'room-1';
const OUT_OF_CHARSET_ROOM_ID = 'room/../other';

const originalFetch = globalThis.fetch;

afterEach(() => {
  globalThis.fetch = originalFetch;
});

/** Minimal `Response` stand-in — no global Response in the jsdom env. */
function stubResponse(body: unknown, status = 200): Response {
  return {
    status,
    ok: status >= 200 && status < 300,
    json: async () => body,
  } as unknown as Response;
}

describe('join ticket contract (TKT-207j)', () => {
  it('fetches a fresh ticket per call (JOIN_TICKET_FETCHED)', async () => {
    const requested: string[] = [];
    const fetchMock = jest.fn(async (input: unknown) => {
      requested.push(String(input));
      return stubResponse({ ticket: `ticket-${requested.length}` });
    });
    globalThis.fetch = fetchMock as unknown as typeof fetch;

    const first = await fetchJoinTicket(ROOM_ID, SIGNAL_URL);
    const second = await fetchJoinTicket(ROOM_ID, SIGNAL_URL);

    // Two calls, two requests, two DISTINCT tickets.
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(first.ticket).toBe('ticket-1');
    expect(second.ticket).toBe('ticket-2');
    expect(first.ticket).not.toBe(second.ticket);
    // The room id travels RAW — the server parses the query undecoded.
    expect(requested).toEqual([
      `${SIGNAL_URL}/mint?room=${ROOM_ID}`,
      `${SIGNAL_URL}/mint?room=${ROOM_ID}`,
    ]);

    console.log('JOIN_TICKET_FETCHED');
  });

  it('rejects a room id outside the accepted charset without minting (JOIN_TICKET_ROOM_REJECTED)', async () => {
    const fetchMock = jest.fn(async () => stubResponse({ ticket: 'unused' }));
    globalThis.fetch = fetchMock as unknown as typeof fetch;

    // The accepted charset is the ticket's own pattern.
    expect(JOIN_TICKET_ROOM_PATTERN.test(OUT_OF_CHARSET_ROOM_ID)).toBe(false);
    expect(isValidJoinRoom(OUT_OF_CHARSET_ROOM_ID)).toBe(false);

    await expect(
      fetchJoinTicket(OUT_OF_CHARSET_ROOM_ID, SIGNAL_URL),
    ).rejects.toThrow(JOIN_TICKET_INVALID_ROOM);
    // The refusal is LOCAL: no request reaches the mint.
    expect(fetchMock).not.toHaveBeenCalled();

    // The auth callback refuses the same way and hands socket.io an empty
    // object, so the connect lifecycle stays deterministic.
    const auth = createJoinTicketAuth(OUT_OF_CHARSET_ROOM_ID, SIGNAL_URL);
    const handed = await new Promise<{ ticket?: string }>((resolve) => {
      auth(resolve);
    });
    expect(handed).toEqual({});
    expect(fetchMock).not.toHaveBeenCalled();

    console.log('JOIN_TICKET_ROOM_REJECTED');
  });
});
