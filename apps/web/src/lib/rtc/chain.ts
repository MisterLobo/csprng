/**
 * Pinned HKDF-SHA256 derivation map (TKT-248a, 2026-10-08 — ADR-033
 * Revised D1 arg map, byte-exact).
 *
 * All derivations output 32 bytes through the `CryptoBackend` (real WASM
 * `crypto_hkdf_sha256`; no JS fallback per the loader discipline).
 * `session_id` is the salt/info domain separator: UTF-8 bytes of the
 * agreed session string, so chains never cross sessions. The CRK enters
 * this map ONLY as the IKM of the signing-seed derivation (auth-only);
 * the shared media chain derives from DH shared secrets alone, which is
 * why two peers converge on identical roots.
 */

import type { CryptoBackend } from '../crk/wasm-crypto';
import {
  DR_INFO_CHAIN,
  DR_INFO_CHAIN_ADVANCE,
  DR_INFO_DH_AUTH,
  DR_INFO_EPOCH,
  DR_INFO_MEDIA,
  DR_INFO_ROOT,
  DR_INFO_ROOT_UPDATE,
} from './constants';

/** UTF-8 encode (constructed per call — this jsdom lacks a module-scope global; browsers provide it). */
function utf8(s: string): Uint8Array {
  return new TextEncoder().encode(s);
}

/** `session_id` domain bytes: UTF-8 of the agreed session string (pinned wire row). */
export function sessionIdBytes(sessionId: string): Uint8Array {
  return utf8(sessionId);
}

/**
 * u64 wire encoding: 8-byte big-endian. Host counters live in the safe
 * integer range (guarded) — provisioned far beyond any session lifetime
 * (2^53 frames at 30 fps is ~9 500 years).
 */
export function u64be(v: number): Uint8Array {
  if (!Number.isSafeInteger(v) || v < 0 || v >= 2 ** 53) {
    throw new Error('rtc: counter out of safe-integer range');
  }
  const out = new Uint8Array(8);
  new DataView(out.buffer).setBigUint64(0, BigInt(v));
  return out;
}

/** Decode 8-byte big-endian u64 (rejects values outside the safe range). */
export function u64beDecode(b: Uint8Array): number {
  if (b.length !== 8) throw new Error('rtc: frame rejected');
  const v = new DataView(b.buffer, b.byteOffset, b.length).getBigUint64(0);
  if (v > BigInt(Number.MAX_SAFE_INTEGER))
    throw new Error('rtc: frame rejected');
  return Number(v);
}

/** Concat helper (fresh buffer; inputs are never mutated). */
export function concat(...parts: Uint8Array[]): Uint8Array {
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let off = 0;
  for (const p of parts) {
    out.set(p, off);
    off += p.length;
  }
  return out;
}

function info(label: string, ...suffix: Uint8Array[]): Uint8Array {
  return concat(utf8(label), ...suffix);
}

/**
 * Per-session Ed25519 signing seed (Revised D1 step 2):
 * `HKDF(ikm = CRK, salt = session_id, info = "csprng-dh-auth-v1")`.
 * Deterministic — the same CRK + session_id re-derives identical bytes
 * (R1 reconnect), so rotation under a live session_id is detectable.
 */
export function deriveSigningSeed(
  backend: CryptoBackend,
  crk: Uint8Array,
  sessionId: string,
): Uint8Array {
  return backend.hkdfSha256(
    sessionIdBytes(sessionId),
    crk,
    info(DR_INFO_DH_AUTH),
  );
}

/**
 * Initial root key (Revised D1 step 7):
 * `HKDF(ikm = shared_secret_0, salt = session_id,
 *        info = "csprng-root-v1" || session_id)`.
 */
export function deriveRootKey0(
  backend: CryptoBackend,
  sharedSecret: Uint8Array,
  sessionId: string,
): Uint8Array {
  const sid = sessionIdBytes(sessionId);
  return backend.hkdfSha256(sid, sharedSecret, info(DR_INFO_ROOT, sid));
}

/** Chain key from a root key: `HKDF(ikm = root, salt = session_id, info = "csprng-chain-v1")`. */
export function deriveChainKey(
  backend: CryptoBackend,
  rootKey: Uint8Array,
  sessionId: string,
): Uint8Array {
  return backend.hkdfSha256(
    sessionIdBytes(sessionId),
    rootKey,
    info(DR_INFO_CHAIN),
  );
}

/** Epoch key: `HKDF(ikm = chain, salt = session_id, info = "csprng-epoch-v1" || epoch_u64be)`. */
export function deriveEpochKey(
  backend: CryptoBackend,
  chainKey: Uint8Array,
  sessionId: string,
  epoch: number,
): Uint8Array {
  return backend.hkdfSha256(
    sessionIdBytes(sessionId),
    chainKey,
    info(DR_INFO_EPOCH, u64be(epoch)),
  );
}

/** Media key: `HKDF(ikm = epoch_key, salt = session_id, info = "csprng-media-v1")`. */
export function deriveMediaKey(
  backend: CryptoBackend,
  epochKey: Uint8Array,
  sessionId: string,
): Uint8Array {
  return backend.hkdfSha256(
    sessionIdBytes(sessionId),
    epochKey,
    info(DR_INFO_MEDIA),
  );
}

/** Symmetric chain advance: `HKDF(ikm = chain, salt = session_id, info = "csprng-chain-advance")`. */
export function advanceChainKey(
  backend: CryptoBackend,
  chainKey: Uint8Array,
  sessionId: string,
): Uint8Array {
  return backend.hkdfSha256(
    sessionIdBytes(sessionId),
    chainKey,
    info(DR_INFO_CHAIN_ADVANCE),
  );
}

/**
 * Rotated root key (DH ratchet step 6):
 * `HKDF(ikm = new_shared_secret, salt = old_root_key,
 *        info = "csprng-root-update-v1" || session_id)`.
 */
export function ratchetRootKey(
  backend: CryptoBackend,
  newSharedSecret: Uint8Array,
  oldRootKey: Uint8Array,
  sessionId: string,
): Uint8Array {
  return backend.hkdfSha256(
    oldRootKey,
    newSharedSecret,
    info(DR_INFO_ROOT_UPDATE, sessionIdBytes(sessionId)),
  );
}
