/**
 * Join-ticket contract for the primary call surfaces (TKT-207j).
 *
 * The client obtains a FRESH join ticket from the signal runtime's
 * on-demand mint on EVERY connection attempt. The server consumes the
 * ticket's `jti` at first success, so a frozen value replayed on an
 * auto-reconnect is refused with the generic `unauthorized`. The
 * socket.io `auth` CALLBACK form is what makes the per-attempt fetch
 * possible: `socket.io-client` re-invokes it on every transport open
 * (`node_modules/socket.io-client/build/esm/socket.js:405-412`).
 *
 * The signaling origin arrives as a CALL ARGUMENT — this module performs
 * NO environment lookup of its own; the pages import `SIGNAL_URL` from
 * `@/lib/rtc/config`.
 *
 * The room id is appended RAW to the `/mint` query: the server parses the
 * value raw (`parse_room_param`,
 * `apps/signal/src/rtc/signaling/auth.rs:428-436` — split on `&`, the
 * first `room=` wins, no percent-decoding), so a percent-encoded form
 * would bind a DIFFERENT room than the one the user asked for.
 */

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
 * Mint one join ticket for `roomId` from `${signalUrl}/mint`.
 *
 * A GET, no cache, no retry: every call is a fresh attempt, and the
 * server consumes the previous ticket's `jti` at first success. Rejects
 * when the room id is outside the accepted charset (BEFORE any request)
 * and when the mint refuses (the dev issuer answers 403 while its gate
 * is off) or answers without a ticket string.
 */
export async function fetchJoinTicket(
  roomId: string,
  signalUrl: string,
): Promise<{ ticket: string }> {
  if (!isValidJoinRoom(roomId)) {
    throw new Error(JOIN_TICKET_INVALID_ROOM);
  }
  const response = await fetch(`${signalUrl}/mint?room=${roomId}`, {
    cache: 'no-store',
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
 * The socket.io `auth` FUNCTION form: one fresh ticket per invocation.
 *
 * `socket.io-client` calls it on EVERY connection attempt (auto-reconnect
 * included), so each attempt presents a never-consumed `jti`. On a
 * refusal the callback receives an empty object, which the server denies
 * deterministically — the pages' existing error copy reports it.
 */
export function createJoinTicketAuth(
  roomId: string,
  signalUrl: string,
): (cb: (data: { ticket?: string }) => void) => void {
  return (cb) => {
    void fetchJoinTicket(roomId, signalUrl)
      .then((minted) => {
        cb({ ticket: minted.ticket });
      })
      .catch(() => {
        cb({});
      });
  };
}
