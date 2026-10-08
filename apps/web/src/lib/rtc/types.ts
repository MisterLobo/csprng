/**
 * Shared 1-1 Double Ratchet types and byte helpers (TKT-248a, 2026-10-08).
 *
 * Server-first, allocation-explicit key handling per Revised D9: every
 * module in this directory zeroizes retired key buffers IN PLACE
 * (`zeroize`), so a test holding a pre-retirement reference can assert the
 * zeroization instead of inferring it. `bytesEqual` is constant-time so pin
 * comparisons do not leak match position.
 */

/** Overwrite every byte of each buffer with zeros (Revised D9). */
export function zeroize(...bufs: Uint8Array[]): void {
  for (const b of bufs) b.fill(0);
}

/** Constant-time byte equality (lengths must match first — lengths are not secret). */
export function bytesEqual(a: Uint8Array, b: Uint8Array): boolean {
  if (a.length !== b.length) return false;
  let acc = 0;
  for (let i = 0; i < a.length; i++) acc |= (a[i] as number) ^ (b[i] as number);
  return acc === 0;
}

/** Lowercase hex encoding (tracker keys, fixture fingerprints). */
export function toHex(b: Uint8Array): string {
  return Array.from(b)
    .map((x) => (x as number).toString(16).padStart(2, '0'))
    .join('');
}

/** True when every byte is zero (zeroization asserts, never key inference). */
export function isZeroed(b: Uint8Array): boolean {
  for (let i = 0; i < b.length; i++) if (b[i] !== 0) return false;
  return true;
}

/**
 * Authenticated DH-exchange payload (Revised D1 step 4): the sender's
 * initial DH public, per-session verify key, freshness pair, and the
 * Ed25519 signature over their concat. Travels via R signaling over the
 * authenticated room-ticket channel — never the SCTP data channel.
 */
export interface DhExchangePayload {
  /** 32 B X25519 DH public key. */
  dhPub: Uint8Array;
  /** 32 B per-session Ed25519 verify key (pinned per session+sender). */
  signPub: Uint8Array;
  /** 16 B random nonce (uniqueness per sender). */
  nonce: Uint8Array;
  /** Unix-ms timestamp (freshness window). */
  timestampMs: number;
  /** 64 B Ed25519 signature over dhPub || signPub || nonce || timestamp_u64be. */
  signature: Uint8Array;
}

/**
 * Owned session key set (one 1-1 chain). Every buffer is zeroized in place
 * on advance/rotation/disconnect/session-end; holders must treat the
 * buffers as moved after handing them to a ratchet.
 */
export interface SessionKeys {
  dhPriv: Uint8Array;
  signSeed: Uint8Array;
  rootKey: Uint8Array;
  chainKey: Uint8Array;
  epochKey: Uint8Array;
  mediaKey: Uint8Array;
  epoch: number;
}
