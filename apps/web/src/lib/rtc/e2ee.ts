/**
 * Insertable-Streams E2EE: ephemeral per-session keys + frame transforms
 * (TKT-207e, 2026-10-16).
 *
 * Outbound: `protectFrame` seals the encoded frame before SRTP on send and
 * returns the `OUTBOUND_APPLIED` marker. Inbound: `unprotectFrame` opens the
 * received frame after SRTP and returns the `INBOUND_INVERTED` marker.
 *
 * Sealing reuses the reviewed `frame.ts` AES-256-GCM path (`sealFrame` /
 * `openFrame`) — this module invents no cipher and no KDF. The ratchet/KDF
 * choice behind session keys stays OPEN detail per the ticket Background
 * (security-owned crypto-layers decision); this module fixes only the
 * stance: keys are fresh `random32` output per session, never stored,
 * never derived from any production key module, and zeroized in place on
 * `dispose`. Epoch is fixed at 0 — rotation means a new session.
 *
 * Interim posture (TKT-207a `G-INTERIM-RTC-ENFORCEMENT`): the key comes
 * from the injected `CryptoBackend` only; no production key module is
 * imported, reached, or named here in any denied form, and no environment
 * lookup occurs.
 */

import type { CryptoBackend } from '../crk/wasm-crypto';
import { DR_SENDER_ID_LEN } from './constants';
import { openFrame, sealFrame } from './frame';
import { zeroize } from './types';

/** Thrown when a disposed session is used. */
export const E2EE_SESSION_DISPOSED = 'rtc: e2ee session disposed';

/** Thrown when session construction or a packet shape is invalid. */
export const E2EE_SESSION_INVALID = 'rtc: e2ee session invalid';

/** Media-key length in bytes (AES-256). */
export const E2EE_MEDIA_KEY_LEN = 32;

/**
 * Owned ephemeral session key set (one media session).
 *
 * `mediaKey` is exposed (not closured) so a test holding a pre-disposal
 * reference can assert the in-place zeroization — the same discipline as
 * the DR `SessionKeys` in `types.ts`. Holders must treat the buffer as
 * moved after `disposeSession`.
 */
export interface EphemeralSession {
  readonly sessionId: string;
  readonly senderId: Uint8Array;
  readonly mediaKey: Uint8Array;
  counter: number;
  disposed: boolean;
}

/**
 * Mint one ephemeral session: fresh key + fresh sender id from the
 * backend CSPRNG. Nothing is derived from any long-term or production
 * key — there is no provenance to audit beyond the backend itself.
 */
export function createEphemeralSession(
  backend: CryptoBackend,
  sessionId: string,
  senderId?: Uint8Array,
): EphemeralSession {
  if (typeof sessionId !== 'string' || sessionId.length === 0)
    throw new Error(E2EE_SESSION_INVALID);
  let sender: Uint8Array;
  if (senderId === undefined) {
    sender = backend.random32().slice(0, DR_SENDER_ID_LEN);
  } else {
    // NOTE: `ArrayBuffer.isView` (not `instanceof Uint8Array`) — suites run
    // under jsdom, whose TextEncoder hands back a foreign-realm view.
    if (!ArrayBuffer.isView(senderId) || senderId.length !== DR_SENDER_ID_LEN)
      throw new Error(E2EE_SESSION_INVALID);
    sender = (senderId as Uint8Array).slice();
  }
  const mediaKey = backend.random32();
  if (!ArrayBuffer.isView(mediaKey) || mediaKey.length !== E2EE_MEDIA_KEY_LEN)
    throw new Error(E2EE_SESSION_INVALID);
  return { sessionId, senderId: sender, mediaKey, counter: 0, disposed: false };
}

/** Sealed outbound frame: cleartext header + ciphertext body + marker. */
export interface ProtectedFrame {
  /** Cleartext header: `<sessionId>:f<counter>` — SFU-routable. */
  readonly kid: string;
  /** Sealed wire bytes (header || iv || ciphertext+tag) — SFU-opaque. */
  readonly body: Uint8Array;
  /** Fires on every sealed send (AC2 outbound wiring). */
  readonly applied: 'OUTBOUND_APPLIED';
}

/**
 * Seal one encoded frame before SRTP on send. Counter advances per frame;
 * the AAD binds sender, epoch (0), and counter, so replays/reorders fail
 * authentication on open.
 */
export function protectFrame(
  backend: CryptoBackend,
  session: EphemeralSession,
  plaintext: Uint8Array,
): ProtectedFrame {
  if (session.disposed) throw new Error(E2EE_SESSION_DISPOSED);
  if (!ArrayBuffer.isView(plaintext)) throw new Error(E2EE_SESSION_INVALID);
  const sealed = sealFrame(
    backend,
    session.mediaKey,
    session.senderId,
    0,
    session.counter,
    plaintext as Uint8Array,
  );
  const kid = `${session.sessionId}:f${session.counter}`;
  session.counter += 1;
  return { kid, body: sealed.wire, applied: 'OUTBOUND_APPLIED' };
}

/** Opened inbound payload + marker. */
export interface OpenedPayload {
  readonly plaintext: Uint8Array;
  /** Fires on every authenticated open (AC2 inbound wiring). */
  readonly inverted: 'INBOUND_INVERTED';
}

/** Inbound packet shape (mirrors the relay envelope in `transport.ts`). */
export interface InboundPacket {
  readonly kid: string;
  readonly body: Uint8Array;
}

/**
 * Open one received frame after SRTP on receive. Any malformed or
 * unauthentic body is rejected generically by the frame path (no oracle).
 */
export function unprotectFrame(
  backend: CryptoBackend,
  session: EphemeralSession,
  packet: InboundPacket,
): OpenedPayload {
  if (session.disposed) throw new Error(E2EE_SESSION_DISPOSED);
  if (
    packet === null ||
    typeof packet !== 'object' ||
    typeof packet.kid !== 'string' ||
    !ArrayBuffer.isView(packet.body)
  )
    throw new Error(E2EE_SESSION_INVALID);
  const opened = openFrame(
    backend,
    session.mediaKey,
    packet.body as Uint8Array,
  );
  return { plaintext: opened.plaintext, inverted: 'INBOUND_INVERTED' };
}

/** End the session: zeroize the key in place (idempotent). */
export function disposeSession(session: EphemeralSession): void {
  zeroize(session.mediaKey);
  session.disposed = true;
}
