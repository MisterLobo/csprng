/**
 * Reconnect re-auth spec (TKT-207j; BFF switch TKT-155g).
 *
 * The reported defect: a frozen `auth: { ticket }` object is replayed on
 * every auto-reconnect, but the server consumes the ticket's `jti` at
 * first success — so the second attempt is refused with the generic
 * `unauthorized`. The socket.io `auth` CALLBACK form re-mints on every
 * connection attempt, which is what this suite proves.
 *
 * Hermetic: the BFF request is mocked — no server, no venue, no network.
 * The test PRINTS its marker with `console.log` AFTER its assertions:
 * jest's default reporter prints no test names, so the printed literal is
 * the only thing the AC bar can bite on.
 */

import { createJoinTicketAuth, JOIN_TICKET_BFF_PATH } from './join-ticket';

const SIGNAL_URL = 'http://signal.test';
const ROOM_ID = 'room-1';

const originalFetch = globalThis.fetch;

afterEach(() => {
  globalThis.fetch = originalFetch;
  jest.restoreAllMocks();
});

/** Minimal `Response` stand-in — no global Response in the jsdom env. */
function stubResponse(body: unknown, status = 200): Response {
  return {
    status,
    ok: status >= 200 && status < 300,
    json: async () => body,
  } as unknown as Response;
}

/**
 * One socket.io connection attempt: the client invokes the `auth`
 * callback and waits for the payload it hands back.
 */
function attemptConnect(auth: unknown): Promise<{ ticket?: string }> {
  return new Promise((resolve) => {
    if (typeof auth !== 'function') {
      resolve({});
      return;
    }
    (auth as (cb: (data: { ticket?: string }) => void) => void)(resolve);
  });
}

describe('join ticket reconnect re-auth (TKT-207j)', () => {
  it('mints a fresh ticket on every connection attempt (JOIN_TICKET_FRESH_PER_ATTEMPT)', async () => {
    const requested: string[] = [];
    const bodies: Record<string, unknown>[] = [];
    const fetchMock = jest.fn(async (input: unknown, init?: unknown) => {
      requested.push(String(input));
      bodies.push(
        JSON.parse(String((init as { body?: unknown })?.body)) as Record<
          string,
          unknown
        >,
      );
      return stubResponse({ ticket: `ticket-${requested.length}` });
    });
    globalThis.fetch = fetchMock as unknown as typeof fetch;

    // Deterministic peer handles: production uses crypto.randomUUID via the
    // default argument, here the CSPRNG is stubbed so the per-attempt fresh
    // handle is asserted by value and not by luck.
    jest
      .spyOn(globalThis.crypto, 'randomUUID')
      .mockReturnValueOnce('peer-attempt-1')
      .mockReturnValueOnce('peer-attempt-2');

    // ONE connector and ONE auth callback — the socket.io client
    // re-invokes the callback on every transport open.
    const auth = createJoinTicketAuth(ROOM_ID, SIGNAL_URL);

    const first = await attemptConnect(auth);
    const second = await attemptConnect(auth);

    // Two attempts, two mints, two DISTINCT tickets: the consumed `jti`
    // of the first attempt is never replayed.
    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(requested).toEqual([JOIN_TICKET_BFF_PATH, JOIN_TICKET_BFF_PATH]);
    // Each attempt carries the BFF's exact request shape and a fresh handle.
    expect(bodies).toEqual([
      { room_id: ROOM_ID, peer_id: 'peer-attempt-1' },
      { room_id: ROOM_ID, peer_id: 'peer-attempt-2' },
    ]);
    expect(first.ticket).toBe('ticket-1');
    expect(second.ticket).toBe('ticket-2');
    expect(first.ticket).not.toBe(second.ticket);

    console.log('JOIN_TICKET_FRESH_PER_ATTEMPT');
  });
});
