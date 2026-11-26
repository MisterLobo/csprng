/**
 * Join-ticket contract specs (TKT-207j; BFF switch TKT-155g).
 *
 * Hermetic: the app-side BFF request is mocked — no server, no venue, no
 * network. Three tests cover the contract the primary pages depend on: a
 * FRESH ticket per call, a locally refused room id that never mints, and
 * a mint refusal (a non-200 BFF answer, or a 200 without a `ticket` field)
 * degrading to an EMPTY auth payload rather than a made-up ticket.
 *
 * The request shape is pinned too: POST to the registered same-origin BFF
 * with `{ room_id, peer_id }`, no cache and one request per attempt — never
 * the dev-only Signal `/mint` query.
 *
 * Each test PRINTS its marker with `console.log` AFTER its assertions:
 * jest's default reporter prints no test names, so the printed literal is
 * the only thing the AC bars can bite on.
 */

import {
  createJoinTicketAuth,
  fetchJoinTicket,
  isValidJoinRoom,
  JOIN_TICKET_BFF_PATH,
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

/** Decode the JSON body of the n-th captured fetch call. */
function requestBody(call: unknown[]): Record<string, unknown> {
  const init = call[1] as { body?: unknown };
  return JSON.parse(String(init.body)) as Record<string, unknown>;
}

describe('join ticket contract (TKT-207j)', () => {
  it('fetches a fresh ticket per call (JOIN_TICKET_FETCHED)', async () => {
    const requested: string[] = [];
    const fetchMock = jest.fn(async (input: unknown) => {
      requested.push(String(input));
      return stubResponse({ ticket: `ticket-${requested.length}` });
    });
    globalThis.fetch = fetchMock as unknown as typeof fetch;

    // Explicit peer ids keep the shape assertion deterministic; production
    // callers leave the third argument unset and get a fresh handle per call.
    const first = await fetchJoinTicket(ROOM_ID, SIGNAL_URL, 'peer-1');
    const second = await fetchJoinTicket(ROOM_ID, SIGNAL_URL, 'peer-2');

    // Two calls, two requests, two DISTINCT tickets.
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(first.ticket).toBe('ticket-1');
    expect(second.ticket).toBe('ticket-2');
    expect(first.ticket).not.toBe(second.ticket);
    // The registered BFF, not the dev-only Signal mint.
    expect(requested).toEqual([JOIN_TICKET_BFF_PATH, JOIN_TICKET_BFF_PATH]);
    expect(requestBody(fetchMock.mock.calls[0] ?? [])).toEqual({
      room_id: ROOM_ID,
      peer_id: 'peer-1',
    });
    expect(requestBody(fetchMock.mock.calls[1] ?? [])).toEqual({
      room_id: ROOM_ID,
      peer_id: 'peer-2',
    });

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
    // The BFF relays the gateway's 401/403/502 envelope; no ticket field.
    const fetchMock = jest.fn(async () =>
      stubResponse({ code: 'unauthenticated', message: 'sign in again' }, 401),
    );
    globalThis.fetch = fetchMock as unknown as typeof fetch;

    // The helper REJECTS. No message coupling: the contract pins the
    // rejection, not the refusal's wording.
    await expect(
      fetchJoinTicket(ROOM_ID, SIGNAL_URL, 'peer-refused'),
    ).rejects.toThrow();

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
    expect(fetchMock).toHaveBeenCalledWith(
      JOIN_TICKET_BFF_PATH,
      expect.objectContaining({
        method: 'POST',
        cache: 'no-store',
        headers: { 'Content-Type': 'application/json' },
      }),
    );
    expect(requestBody(fetchMock.mock.calls[0] ?? [])).toEqual({
      room_id: ROOM_ID,
      peer_id: 'peer-refused',
    });

    // The other refusal branch: a 200 without a `ticket` field is a
    // refusal too, not a success with an empty credential.
    const noTicketMock = jest.fn(async () =>
      stubResponse({ error: 'no ticket' }),
    );
    globalThis.fetch = noTicketMock as unknown as typeof fetch;

    await expect(
      fetchJoinTicket(ROOM_ID, SIGNAL_URL, 'peer-no-ticket'),
    ).rejects.toThrow();
    const noTicketHanded = await new Promise<{ ticket?: string }>((resolve) => {
      createJoinTicketAuth(ROOM_ID, SIGNAL_URL)(resolve);
    });
    expect(noTicketHanded).toEqual({});

    console.log('JOIN_TICKET_MINT_REFUSED');
  });
});
