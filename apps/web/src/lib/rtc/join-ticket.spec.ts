/**
 * Join-ticket contract specs (TKT-207j).
 *
 * Hermetic: the `/mint` request is mocked — no server, no venue, no
 * network. Three tests cover the contract the primary pages depend on: a
 * FRESH ticket per call, a locally refused room id that never mints, and
 * the dev mint's own refusal (the 403 it answers while its gate is off,
 * and a 200 without a `ticket` field) degrading to an EMPTY auth payload
 * rather than a made-up ticket.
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

  it('refuses the join when the mint denies the ticket (JOIN_TICKET_MINT_REFUSED)', async () => {
    // The dev issuer answers 403 while `CSPRNG_DEV_ISSUER` is off.
    const fetchMock = jest.fn(async () =>
      stubResponse({ error: 'forbidden' }, 403),
    );
    globalThis.fetch = fetchMock as unknown as typeof fetch;

    // The helper REJECTS. No message coupling: the contract pins the
    // rejection, not the refusal's wording.
    await expect(fetchJoinTicket(ROOM_ID, SIGNAL_URL)).rejects.toThrow();

    // The auth callback hands socket.io EXACTLY {} — the deterministic
    // denial, never a made-up ticket.
    const auth = createJoinTicketAuth(ROOM_ID, SIGNAL_URL);
    const handed = await new Promise<{ ticket?: string }>((resolve) => {
      auth(resolve);
    });
    expect(handed).toEqual({});

    // One request per attempt, and no retry: the helper call and the
    // callback call are two requests, not three and not one.
    expect(fetchMock).toHaveBeenCalledTimes(2);
    // The request shape: the raw room id, and no cache.
    expect(fetchMock).toHaveBeenCalledWith(
      `${SIGNAL_URL}/mint?room=${ROOM_ID}`,
      { cache: 'no-store' },
    );

    // The other refusal branch: a 200 without a `ticket` field is a
    // refusal too, not a success with an empty credential.
    const noTicketMock = jest.fn(async () =>
      stubResponse({ error: 'no ticket' }),
    );
    globalThis.fetch = noTicketMock as unknown as typeof fetch;

    await expect(fetchJoinTicket(ROOM_ID, SIGNAL_URL)).rejects.toThrow();
    const noTicketHanded = await new Promise<{ ticket?: string }>((resolve) => {
      createJoinTicketAuth(ROOM_ID, SIGNAL_URL)(resolve);
    });
    expect(noTicketHanded).toEqual({});

    console.log('JOIN_TICKET_MINT_REFUSED');
  });
});
