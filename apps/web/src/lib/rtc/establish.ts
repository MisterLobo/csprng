/**
 * Session establishment per Revised D1 steps 1-9 (TKT-248a, 2026-10-08).
 *
 * Step 1 consumes the TKT-125e `loginUnwrap` ceremony API by TYPE only:
 * the CRK enters here as `LoginUnwrapResult['crk']` (in-memory hierarchy
 * the ceremony unwrapped from the OPAQUE export key). This lane never
 * reimplements the ceremony — API drift is a handoff to backend-auth.
 *
 * Failure discipline: every establishment failure throws the SAME generic
 * message. A distinct "bad signature" vs "stale timestamp" vs "replayed
 * nonce" oracle would let a prober map the pin store, so there is exactly
 * one rejection string.
 */

import type { CryptoBackend } from '../crk/wasm-crypto';
import type { LoginUnwrapResult } from '../crk/ceremony';
import {
  DR_DH_NONCE_LEN,
  DR_DH_TIMESTAMP_WINDOW_MS,
  DR_ED_PUBLIC_LEN,
  DR_ED_SEED_LEN,
  DR_ED_SIG_LEN,
  DR_NONCE_CACHE_CAP,
  DR_SENDER_ID_LEN,
} from './constants';
import {
  concat,
  deriveChainKey,
  deriveRootKey0,
  deriveSigningSeed,
  u64be,
} from './chain';
import { bytesEqual, toHex, zeroize, type DhExchangePayload } from './types';

/** The CRK as unwrapped by the TKT-125e ceremony (consumed, never rebuilt). */
export type CrkBytes = LoginUnwrapResult['crk'];

/** Single generic establishment rejection (no oracle — see module note). */
export const EXCHANGE_REJECTED = 'rtc: exchange rejected';

function reject(): never {
  throw new Error(EXCHANGE_REJECTED);
}

/** Signed bytes: `dh_pub || sign_pub || nonce || timestamp_u64be` (pinned wire row). */
export function exchangeSignedBytes(
  dhPub: Uint8Array,
  signPub: Uint8Array,
  nonce: Uint8Array,
  timestampMs: number,
): Uint8Array {
  return concat(dhPub, signPub, nonce, u64be(timestampMs));
}

function assertLen(b: Uint8Array, n: number): void {
  if (!(b instanceof Uint8Array) || b.length !== n) reject();
}

export interface BuildExchangePayloadInput {
  /** 32 B X25519 DH public key to publish. */
  dhPub: Uint8Array;
  /** 32 B per-session Ed25519 signing seed (CRK-derived, session-bound). */
  signSeed: Uint8Array;
  /** 16 B nonce; defaults to fresh CSPRNG (first 16 B of `random32`). */
  nonce?: Uint8Array;
  /** Unix-ms timestamp; defaults to `Date.now()`. */
  timestampMs?: number;
}

/** Build a signed DH-exchange payload (Revised D1 step 4). */
export function buildExchangePayload(
  backend: CryptoBackend,
  input: BuildExchangePayloadInput,
): DhExchangePayload {
  assertLen(input.dhPub, 32);
  assertLen(input.signSeed, DR_ED_SEED_LEN);
  const nonce = input.nonce ?? backend.random32().slice(0, DR_DH_NONCE_LEN);
  assertLen(nonce, DR_DH_NONCE_LEN);
  const timestampMs = input.timestampMs ?? Date.now();
  if (!Number.isSafeInteger(timestampMs) || timestampMs < 0) reject();
  const signPub = backend.ed25519PublicFromSeed(input.signSeed);
  const signature = backend.ed25519Sign(
    input.signSeed,
    exchangeSignedBytes(input.dhPub, signPub, nonce, timestampMs),
  );
  return {
    dhPub: input.dhPub.slice(),
    signPub,
    nonce: nonce.slice(),
    timestampMs,
    signature,
  };
}

/**
 * TOFU pin store + freshness gate (Revised D1 step 5).
 *
 * The first-seen `sign_pub` per `(session_id, sender)` is pinned as that
 * sender's session verify key — but ONLY after the payload's own signature
 * verifies under the presented key, so garbage never poisons the pin.
 * Timestamp must sit inside the symmetric ±window; nonces are unique per
 * sender and evicted on window expiry under a bounded LRU cap.
 */
export class ExchangeVerifier {
  private pins = new Map<string, Uint8Array>();
  private nonces = new Map<string, number>();
  constructor(
    private backend: CryptoBackend,
    private nonceCap: number = DR_NONCE_CACHE_CAP,
  ) {
    if (!Number.isInteger(nonceCap) || nonceCap < 1) reject();
  }

  /**
   * Verify a payload and return a COPY of the sender's DH public.
   * Throws `EXCHANGE_REJECTED` on any failure (pin mismatch, bad
   * signature, stale timestamp, replayed nonce, malformed lengths).
   */
  verifyAndPin(
    sessionId: string,
    senderId: Uint8Array,
    payload: DhExchangePayload,
    nowMs: number,
  ): Uint8Array {
    assertLen(senderId, DR_SENDER_ID_LEN);
    assertLen(payload.dhPub, 32);
    assertLen(payload.signPub, DR_ED_PUBLIC_LEN);
    assertLen(payload.nonce, DR_DH_NONCE_LEN);
    assertLen(payload.signature, DR_ED_SIG_LEN);
    if (!Number.isSafeInteger(payload.timestampMs) || payload.timestampMs < 0)
      reject();

    // Freshness window (symmetric — covers clock skew both ways).
    if (Math.abs(nowMs - payload.timestampMs) > DR_DH_TIMESTAMP_WINDOW_MS)
      reject();

    // Nonce uniqueness (checked before signature so replays die cheaply;
    // the nonce is consumed only after every check below passes).
    const senderHex = toHex(senderId);
    const nonceKey = `${sessionId}::${senderHex}::${toHex(payload.nonce)}`;
    if (this.nonces.has(nonceKey)) reject();

    // Signature must verify under the PRESENTED key (anti-poisoning).
    try {
      this.backend.ed25519Verify(
        payload.signPub,
        exchangeSignedBytes(
          payload.dhPub,
          payload.signPub,
          payload.nonce,
          payload.timestampMs,
        ),
        payload.signature,
      );
    } catch {
      reject();
    }

    // TOFU pin: match the pinned key, or pin this first-seen key.
    const pinKey = `${sessionId}::${senderHex}`;
    const pinned = this.pins.get(pinKey);
    if (pinned !== undefined) {
      if (!bytesEqual(pinned, payload.signPub)) reject();
    } else {
      this.pins.set(pinKey, payload.signPub.slice());
    }

    // Consume the nonce (sweep expired entries, then LRU-evict past the cap).
    this.sweepExpired(nowMs);
    this.nonces.set(nonceKey, payload.timestampMs);
    while (this.nonces.size > this.nonceCap) {
      const oldest = this.nonces.keys().next();
      if (oldest.done) break;
      this.nonces.delete(oldest.value);
    }
    return payload.dhPub.slice();
  }

  /** Test/session-end visibility: pinned-key count (non-key-material shape). */
  pinCount(): number {
    return this.pins.size;
  }

  /** Test visibility: live nonce entries. */
  nonceCount(): number {
    return this.nonces.size;
  }

  /** Session end: drop all pins and nonces (Revised D9 full eviction). */
  clearAll(): void {
    this.pins.clear();
    this.nonces.clear();
  }

  private sweepExpired(nowMs: number): void {
    for (const [k, ts] of this.nonces) {
      if (nowMs - ts > DR_DH_TIMESTAMP_WINDOW_MS) this.nonces.delete(k);
    }
  }
}

export interface EstablishedChain {
  rootKey: Uint8Array;
  chainKey: Uint8Array;
  epoch: 0;
}

/**
 * Converge a 1-1 chain from a verified peer DH public (Revised D1 steps
 * 6-9): shared secret → root_key_0 → chain_key, epoch 0. The raw shared
 * secret is zeroized before return (never a key — ADR-033 map).
 */
export function establishSession(
  backend: CryptoBackend,
  crk: CrkBytes,
  sessionId: string,
  myDhPriv: Uint8Array,
  peerDhPub: Uint8Array,
): EstablishedChain {
  void crk;
  let shared: Uint8Array;
  try {
    shared = backend.x25519Agree(myDhPriv, peerDhPub);
  } catch {
    throw new Error(EXCHANGE_REJECTED);
  }
  const rootKey = deriveRootKey0(backend, shared, sessionId);
  zeroize(shared);
  const chainKey = deriveChainKey(backend, rootKey, sessionId);
  return { rootKey, chainKey, epoch: 0 };
}

/**
 * Session signing keypair from the ceremony CRK (Revised D1 step 2):
 * deterministic seed → Ed25519 keypair. The seed (and only the seed) is
 * what reconnect re-derives under R1.
 */
export function deriveSessionSigningKeypair(
  backend: CryptoBackend,
  crk: CrkBytes,
  sessionId: string,
): { seed: Uint8Array; publicKey: Uint8Array } {
  const seed = deriveSigningSeed(backend, crk, sessionId);
  const publicKey = backend.ed25519PublicFromSeed(seed);
  return { seed, publicKey };
}
