/**
 * Join-ticket contract for the primary call surfaces (TKT-207j; BFF switch TKT-155g).
 *
 * The client obtains a FRESH join ticket on EVERY connection attempt. The
 * server consumes the ticket's `jti` at first success, so a frozen value
 * replayed on an auto-reconnect is refused with the generic `unauthorized`.
 * The socket.io `auth` CALLBACK form is what makes the per-attempt fetch
 * possible: `socket.io-client` re-invokes it on every transport open
 * (`node_modules/socket.io-client/build/esm/socket.js:405-412`).
 *
 * The mint hop is the web app's REGISTERED BFF route
 * `POST /api/rtc/join-ticket` (TKT-207y): it bridges the durable HttpOnly
 * session cookie to the gateway mint server-side and sends the exact
 * `{ room_id, peer_id }` body. The Signal `/mint` GET used previously is a
 * DEV-ONLY route — it is registered only when `CSPRNG_DEV_ISSUER=1`
 * (`apps/signal/src/initializers/initialize_socketio.rs`), so a browser that
 * calls it in a non-dev venue gets no route at all.
 *
 * The `signalUrl` argument stays in the public signature so the existing
 * session pages and their injected deps keep working unchanged; the BFF
 * resolves the signaling origin server-side and does not need it.
 *
 * The room id is still checked against the accepted charset BEFORE any
 * request: the signal room map would otherwise bind a different room than
 * the one the user asked for.
 */

/**
 * The registered app-side mint route. Same-origin: the browser sends no
 * bearer here — the BFF reads the `csprng_auth_token` cookie server-side.
 */
export const JOIN_TICKET_BFF_PATH = '/api/rtc/join-ticket';

/**
 * The accepted room-id charset. A strict subset of the server's own
 * validity predicates (`build_dev_mint_claims`, `auth.rs:448`): at most
 * 64 characters, ASCII only, and none of them outside `[A-Za-z0-9._-]`.
 */
export const JOIN_TICKET_ROOM_PATTERN = /^[A-Za-z0-9._-]{1,64}$/;

/** The deterministic copy for a locally refused room id. */
export const JOIN_TICKET_INVALID_ROOM = 'Invalid room id';

/** The mint refusal (non-200, or a body without a ticket string). */
const JOIN_TICKET_MINT_FAILED = 'Join ticket mint failed';

/**
 * True when the room id is inside the accepted charset. The server would
 * silently bind `dev-room` for anything else, so the client refuses
 * locally instead of joining the wrong room.
 */
export function isValidJoinRoom(roomId: string): boolean {
  return JOIN_TICKET_ROOM_PATTERN.test(roomId);
}

/**
 * The NON-PARTICIPANT default handle. A live-session participant MUST NOT
 * use it: the presence bridge compares the minted `peer_id` byte-exactly to
 * the booking-authoritative participant id (TKT-410 R5), which a random
 * UUID can never match. Participant callers supply that id explicitly;
 * this random default exists only for non-participant uses.
 *
 * There is no weak fallback: without a CSPRNG the caller refuses the join
 * rather than presenting a predictable handle.
 */
function newPeerHandle(): string {
  const cryptoObj = globalThis.crypto;
  if (cryptoObj && typeof cryptoObj.randomUUID === 'function') {
    return cryptoObj.randomUUID();
  }
  throw new Error(JOIN_TICKET_MINT_FAILED);
}

/**
 * Mint one join ticket for `roomId` from the registered web BFF.
 *
 * A POST with `cache: 'no-store'` and no retry: every call is a fresh
 * attempt with a fresh peer handle, and the server consumes the previous
 * ticket's `jti` at first success. Rejects when the room id is outside the
 * accepted charset (BEFORE any request), when the BFF refuses (401/403/4xx
 * with its generic error envelope) or answers without a ticket string.
 *
 * `peerId` is the supplied-value seam (TKT-410): a participant caller passes
 * its own booking-authoritative id; a non-participant caller leaves it unset
 * and gets the random `newPeerHandle()` default. It is NEVER reused across
 * attempts.
 */
export async function fetchJoinTicket(
  roomId: string,
  signalUrl: string,
  peerId: string = newPeerHandle(),
): Promise<{ ticket: string }> {
  // `signalUrl` is intentionally unused: it stays in the signature for
  // call-site compatibility, and the BFF owns the signaling origin.
  if (!isValidJoinRoom(roomId)) {
    throw new Error(JOIN_TICKET_INVALID_ROOM);
  }
  const response = await fetch(JOIN_TICKET_BFF_PATH, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    cache: 'no-store',
    body: JSON.stringify({ room_id: roomId, peer_id: peerId }),
  });
  if (response.status !== 200) {
    throw new Error(JOIN_TICKET_MINT_FAILED);
  }
  const body = (await response.json()) as { ticket?: unknown };
  if (typeof body.ticket !== 'string' || body.ticket.length === 0) {
    throw new Error(JOIN_TICKET_MINT_FAILED);
  }
  return { ticket: body.ticket };
}

/**
 * Supplies the caller's OWN participant id for one mint attempt (TKT-410).
 * `undefined` (or an empty string) is a REFUSAL: no mint request is issued
 * at all. There is deliberately no ConsumerID carrier here — with no
 * authoritative id the Consumer role fails closed (TKT-410 AC24).
 */
export type PeerIdSupplier = () => string | undefined;

/**
 * The socket.io `auth` FUNCTION form: one fresh ticket per invocation.
 *
 * `socket.io-client` calls it on EVERY connection attempt (auto-reconnect
 * included), so each attempt presents a never-consumed `jti`. On a refusal
 * the callback receives an empty object, which the server denies
 * deterministically — the pages' existing error copy reports it.
 *
 * When a `peerIdSupplier` is supplied, its value is the `peer_id` operand;
 * an absent operand stops the mint before any request. Callers without a
 * participant id (non-participant uses only) leave it unset and keep the
 * random-handle default.
 */
export function createJoinTicketAuth(
  roomId: string,
  signalUrl: string,
  peerIdSupplier?: PeerIdSupplier,
): (cb: (data: { ticket?: string }) => void) => void {
  return (cb) => {
    let peerId: string | undefined;
    if (peerIdSupplier !== undefined) {
      peerId = peerIdSupplier();
      if (typeof peerId !== 'string' || peerId.length === 0) {
        cb({});
        return;
      }
    }
    void fetchJoinTicket(roomId, signalUrl, peerId)
      .then((minted) => {
        cb({ ticket: minted.ticket });
      })
      .catch(() => {
        cb({});
      });
  };
}
