/**
 * Small-group DR chain (TKT-248b, 2026-10-08 — ADR-033 Revised D8 +
 * R2/R3/BL-3 pins recorded in this ticket's decision log).
 *
 * Group derivation: pairwise DH per peer; the group ikm is the
 * concatenation of ALL pairwise shared secrets in lexicographic peer-id
 * order (the O(N²) agreement the ADR accepts at N ≤ 8; fixtures model
 * every peer as provisioned with the same mesh — shuffled DH-payload
 * arrival changes each fixture's accumulation order, never the key).
 * R3 parity: every derivation is `HKDF-SHA256(ikm, salt = session_id,
 * info = label, 32 bytes out)`, byte-matching the 1-1 map's salt
 * discipline; epoch/media steps reuse the 1-1 rows unchanged.
 *
 * Rotation: simultaneous every M epochs, on join, on leave — each
 * rotation derives a fresh group root/chain from a fresh pairwise mesh
 * and zeroizes the old chain and the consumed secret buffers in place
 * (Revised D9, reusing 248a's zeroize list discipline).
 *
 * R2: concurrent initiations resolve to the lexicographically smallest
 * initiator peer id (see ticket decision log). BL-3: resync first,
 * rotate second over the resulting roster.
 */

import type { CryptoBackend } from '../crk/wasm-crypto';
import {
  DR_EPOCH_FRAMES,
  DR_GROUP_INFO_CHAIN,
  DR_GROUP_INFO_ROOT,
} from './constants';
import {
  advanceChainKey,
  concat,
  deriveEpochKey,
  deriveMediaKey,
  sessionIdBytes,
} from './chain';
import { bytesEqual, zeroize } from './types';

/** One pairwise shared secret, keyed by the two peers of the pair. */
export interface PairwiseSecret {
  /** 16-byte peer id of the pair's canonically smaller endpoint. */
  a: Uint8Array;
  /** 16-byte peer id of the pair's canonically larger endpoint. */
  b: Uint8Array;
  /** 32-byte X25519 shared secret (zeroized after key derivation). */
  secret: Uint8Array;
}

function peerIdLess(a: Uint8Array, b: Uint8Array): boolean {
  const n = Math.min(a.length, b.length);
  for (let i = 0; i < n; i++) {
    if (a[i] !== b[i]) return (a[i] as number) < (b[i] as number);
  }
  return a.length < b.length;
}

function utf8(s: string): Uint8Array {
  return new TextEncoder().encode(s);
}

/**
 * Total order over pairwise secrets: first by the smaller endpoint's
 * peer id (bytewise lexicographic), then by the larger. Deterministic,
 * computable locally at every peer from the authenticated peer ids.
 */
export function comparePairwise(a: PairwiseSecret, b: PairwiseSecret): number {
  if (bytesEqual(a.a, b.a)) {
    const lb = peerIdLess(a.b, b.b);
    const eb = bytesEqual(a.b, b.b);
    return eb ? 0 : lb ? -1 : 1;
  }
  return peerIdLess(a.a, b.a) ? -1 : 1;
}

/** Sort a copy of the secret list into canonical order (input untouched). */
export function sortPairwiseSecrets(
  secrets: readonly PairwiseSecret[],
): PairwiseSecret[] {
  return secrets.slice().sort(comparePairwise);
}

/**
 * Group root key (R3 parity pin):
 * `HKDF(ikm = secrets concatenated in canonical peer-id order,
 *       salt = session_id, info = "csprng-group-root-v1", 32 B out)`.
 * The secret buffers are zeroized in place after the ikm is built.
 */
export function deriveGroupRootKey(
  backend: CryptoBackend,
  secrets: readonly PairwiseSecret[],
  sessionId: string,
): Uint8Array {
  if (secrets.length === 0) throw new Error('rtc: empty pairwise mesh');
  const ordered = sortPairwiseSecrets(secrets);
  const ikm = concat(...ordered.map((s) => s.secret));
  const sid = sessionIdBytes(sessionId);
  const root = backend.hkdfSha256(
    sid,
    ikm,
    concat(utf8(DR_GROUP_INFO_ROOT), sid),
  ); // info = "csprng-group-root-v1" || session_id (mirrors 1-1 root row)
  zeroize(ikm);
  for (const s of ordered) zeroize(s.secret);
  return root;
}

/**
 * Group chain key (R3 parity pin):
 * `HKDF(ikm = group_root_key, salt = session_id,
 *       info = "csprng-group-chain-v1", 32 B out)`.
 */
export function deriveGroupChainKey(
  backend: CryptoBackend,
  rootKey: Uint8Array,
  sessionId: string,
): Uint8Array {
  const sid = sessionIdBytes(sessionId);
  return backend.hkdfSha256(sid, rootKey, utf8(DR_GROUP_INFO_CHAIN));
}

/** Convenience: root + chain in one step. */
export function deriveGroupKeys(
  backend: CryptoBackend,
  secrets: readonly PairwiseSecret[],
  sessionId: string,
): { rootKey: Uint8Array; chainKey: Uint8Array } {
  const rootKey = deriveGroupRootKey(backend, secrets, sessionId);
  const chainKey = deriveGroupChainKey(backend, rootKey, sessionId);
  return { rootKey, chainKey };
}

/**
 * Group symmetric ratchet + rotation holder. Mirrors the 1-1
 * `SymmetricRatchet`: per-epoch seam advance, 1-epoch snapshot for
 * late frames, zeroization of retired buffers in place. Epoch/media
 * keys reuse the 1-1 HKDF rows.
 */
export class GroupChain {
  private framesInEpoch = 0;
  private dead = false;
  epoch = 0;
  private chain: Uint8Array;
  private epochKey: Uint8Array;
  private mediaKey: Uint8Array;

  constructor(
    private backend: CryptoBackend,
    chainKey: Uint8Array,
    private sessionId: string,
    private framesPerEpoch: number = DR_EPOCH_FRAMES,
  ) {
    if (!Number.isInteger(framesPerEpoch) || framesPerEpoch < 1) {
      throw new Error('rtc: invalid frames-per-epoch');
    }
    if (!(chainKey instanceof Uint8Array) || chainKey.length !== 32) {
      throw new Error('rtc: invalid chain key');
    }
    this.chain = chainKey;
    this.epochKey = deriveEpochKey(backend, chainKey, sessionId, 0);
    this.mediaKey = deriveMediaKey(backend, this.epochKey, sessionId);
  }

  get chainKey(): Uint8Array {
    this.assertLive();
    return this.chain;
  }

  get currentEpochKey(): Uint8Array {
    this.assertLive();
    return this.epochKey;
  }

  get currentMediaKey(): Uint8Array {
    this.assertLive();
    return this.mediaKey;
  }

  beginFrame(): { epoch: number; mediaKey: Uint8Array } {
    this.assertLive();
    if (this.framesInEpoch >= this.framesPerEpoch) this.advance();
    this.framesInEpoch += 1;
    return { epoch: this.epoch, mediaKey: this.mediaKey };
  }

  snapshotKeys(): {
    epoch: number;
    epochKey: Uint8Array;
    mediaKey: Uint8Array;
  } {
    this.assertLive();
    return {
      epoch: this.epoch,
      epochKey: this.epochKey.slice(),
      mediaKey: this.mediaKey.slice(),
    };
  }

  /**
   * Rotate the group chain from a fresh pairwise mesh (simultaneous
   * M-epoch rotation, join, leave — one derivation, epoch resets to 0,
   * old chain zeroized, mesh zeroized by `deriveGroupRootKey`).
   */
  rotate(secrets: readonly PairwiseSecret[]): void {
    this.assertLive();
    const { rootKey, chainKey } = deriveGroupKeys(
      this.backend,
      secrets,
      this.sessionId,
    );
    const newEpochKey = deriveEpochKey(
      this.backend,
      chainKey,
      this.sessionId,
      0,
    );
    const newMediaKey = deriveMediaKey(
      this.backend,
      newEpochKey,
      this.sessionId,
    );
    zeroize(this.chain, this.epochKey, this.mediaKey);
    this.chain = chainKey;
    this.epochKey = newEpochKey;
    this.mediaKey = newMediaKey;
    zeroize(rootKey);
    this.epoch = 0;
    this.framesInEpoch = 0;
  }

  destroy(): void {
    if (this.dead) return;
    this.dead = true;
    zeroize(this.chain, this.epochKey, this.mediaKey);
  }

  private advance(): void {
    const next = this.epoch + 1;
    const nextEpochKey = deriveEpochKey(
      this.backend,
      this.chain,
      this.sessionId,
      next,
    );
    const nextMediaKey = deriveMediaKey(
      this.backend,
      nextEpochKey,
      this.sessionId,
    );
    const nextChain = advanceChainKey(this.backend, this.chain, this.sessionId);
    zeroize(this.chain, this.epochKey, this.mediaKey);
    this.chain = nextChain;
    this.epochKey = nextEpochKey;
    this.mediaKey = nextMediaKey;
    this.epoch = next;
    this.framesInEpoch = 0;
  }

  private assertLive(): void {
    if (this.dead) throw new Error('rtc: group chain destroyed');
  }
}

/** R2: winner = the initiation with the lexicographically smallest initiator peer id. */
export interface RotationInitiation {
  /** 16-byte authenticated initiator peer id. */
  initiatorId: Uint8Array;
  /** Fresh pairwise mesh proposed by this initiation. */
  secrets: PairwiseSecret[];
}

export function resolveConcurrentRotation(
  initiations: readonly RotationInitiation[],
): RotationInitiation {
  if (initiations.length === 0) throw new Error('rtc: no initiation');
  let winner = initiations[0] as RotationInitiation;
  for (const cand of initiations.slice(1)) {
    if (peerIdLess(cand.initiatorId, winner.initiatorId)) winner = cand;
  }
  return winner;
}
