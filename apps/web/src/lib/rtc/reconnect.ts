/**
 * Reconnect under R1 (TKT-248a, 2026-10-08 — ADR-033 Revised D7).
 *
 * R1 (ticket decision row, 2026-10-08): deterministic re-derivation ONLY
 * within a session lifetime; any signing-key rotation requires a NEW
 * `session_id`. Concretely:
 *
 * - Same `session_id` → the per-session Ed25519 signing seed re-derives
 *   BYTE-IDENTICAL from CRK + session_id (no new key material is minted
 *   for authentication), while the media chain is FRESH (new DH keypair,
 *   new shared secret, new root/chain, epoch reset to 0).
 * - A payload presenting a DIFFERENT `sign_pub` under the SAME session_id
 *   is rejected by the TOFU pin (it can only be pinned under a new
 *   session_id, where it is a first-seen key, not a rotation).
 *
 * Disconnect zeroes every key buffer in place (Revised D9); pinned verify
 * keys and the nonce cache survive only as non-key-material routing state
 * inside the caller's `ExchangeVerifier` until session end.
 */

import type { CryptoBackend } from '../crk/wasm-crypto';
import { deriveChainKey, deriveRootKey0, deriveSigningSeed } from './chain';
import { zeroize, type DhExchangePayload, type SessionKeys } from './types';
import type { CrkBytes, ExchangeVerifier } from './establish';

/** Disconnect: zeroize every key buffer in place (callers keep no copies). */
export function zeroizeOnDisconnect(session: SessionKeys): void {
  zeroize(
    session.dhPriv,
    session.signSeed,
    session.rootKey,
    session.chainKey,
    session.epochKey,
    session.mediaKey,
  );
}

export interface ReconnectResult {
  /** Re-derived signing seed — byte-identical under the same session_id (R1). */
  signSeed: Uint8Array;
  signPub: Uint8Array;
  dhPriv: Uint8Array;
  dhPub: Uint8Array;
  rootKey: Uint8Array;
  chainKey: Uint8Array;
  epoch: 0;
}

/**
 * Reconnect a 1-1 chain under the SAME session_id (Revised D7 steps 1-9,
 * shared-secrets-only: no CRK-derived value enters the new chain — the
 * CRK only re-derives the authentication seed, exactly as at
 * establishment).
 */
export function reconnectSession(
  backend: CryptoBackend,
  crk: CrkBytes,
  sessionId: string,
  peerDhPub: Uint8Array,
): ReconnectResult {
  const signSeed = deriveSigningSeed(backend, crk, sessionId);
  const signPub = backend.ed25519PublicFromSeed(signSeed);
  const dhPriv = backend.random32();
  let shared: Uint8Array;
  try {
    shared = backend.x25519Agree(dhPriv, peerDhPub);
  } catch {
    zeroize(signSeed, dhPriv);
    throw new Error('rtc: exchange rejected');
  }
  const dhPub = backend.x25519PublicFromPrivate(dhPriv);
  const rootKey = deriveRootKey0(backend, shared, sessionId);
  zeroize(shared);
  const chainKey = deriveChainKey(backend, rootKey, sessionId);
  return { signSeed, signPub, dhPriv, dhPub, rootKey, chainKey, epoch: 0 };
}

/**
 * Verify a reconnection payload against the session's TOFU scope. A
 * rotated `sign_pub` under this session_id is REJECTED (R1); the same key
 * is pinnable only under a NEW session_id (fresh verifier scope), where
 * it is establishment, not rotation.
 */
export function verifyReconnectPayload(
  verifier: ExchangeVerifier,
  sessionId: string,
  senderId: Uint8Array,
  payload: DhExchangePayload,
  nowMs: number,
): Uint8Array {
  return verifier.verifyAndPin(sessionId, senderId, payload, nowMs);
}
