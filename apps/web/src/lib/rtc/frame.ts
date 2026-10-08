/**
 * Frame transform + replay + grace (TKT-248a, 2026-10-08 — ADR-033
 * Revised D2 frame format, AAD, replay, late-frame handling).
 *
 * Wire: `[sender(16) | epoch_u64be(8) | counter_u64be(8) | IV(12) |
 * ciphertext + GCM tag]`. The first 32 bytes double as the header and the
 * AES-256-GCM AAD (fixed concat order — pinned wire row), so any header
 * rewrite fails authentication. IVs are fresh CSPRNG per frame (first 12 B
 * of `random32` — pinned wire row).
 *
 * Replay: strict monotonic increase per (sender, epoch); equal-or-below
 * counters are rejected. Grace: the previous epoch's key set is cached
 * for exactly 1 epoch, then zeroized and late frames dropped.
 */

import type { CryptoBackend } from '../crk/wasm-crypto';
import {
  DR_AAD_LEN,
  DR_COUNTER_WIRE_LEN,
  DR_EPOCH_WIRE_LEN,
  DR_GCM_TAG_LEN,
  DR_IV_LEN,
  DR_SENDER_ID_LEN,
} from './constants';
import { concat, u64be, u64beDecode } from './chain';
import { toHex, zeroize } from './types';

/** Single generic frame rejection (no oracle — mirrors the exchange discipline). */
export const FRAME_REJECTED = 'rtc: frame rejected';

function reject(): never {
  throw new Error(FRAME_REJECTED);
}

/**
 * Build the 32-byte AAD: `sender(16) || epoch_u64be(8) || counter_u64be(8)`
 * in that order (ambiguity-free concat — pinned wire row).
 */
export function buildAad(
  senderId: Uint8Array,
  epoch: number,
  counter: number,
): Uint8Array {
  if (!(senderId instanceof Uint8Array) || senderId.length !== DR_SENDER_ID_LEN)
    reject();
  return concat(senderId, u64be(epoch), u64be(counter));
}

export interface SealedFrame {
  epoch: number;
  counter: number;
  iv: Uint8Array;
  ciphertextAndTag: Uint8Array;
  /** Full wire bytes: header(32) || iv(12) || ciphertext+tag. */
  wire: Uint8Array;
}

/** Seal one frame under the epoch media key (random 12 B IV per frame). */
export function sealFrame(
  backend: CryptoBackend,
  mediaKey: Uint8Array,
  senderId: Uint8Array,
  epoch: number,
  counter: number,
  plaintext: Uint8Array,
): SealedFrame {
  const aad = buildAad(senderId, epoch, counter);
  const iv = backend.random32().slice(0, DR_IV_LEN);
  let ciphertextAndTag: Uint8Array;
  try {
    ciphertextAndTag = backend.aeadSeal(mediaKey, iv, plaintext, aad);
  } catch {
    reject();
  }
  return {
    epoch,
    counter,
    iv,
    ciphertextAndTag,
    wire: concat(aad, iv, ciphertextAndTag),
  };
}

export interface OpenedFrame {
  senderId: Uint8Array;
  epoch: number;
  counter: number;
  plaintext: Uint8Array;
}

/**
 * Open one wire frame under the CALLER-selected epoch media key (key
 * selection — current vs grace — is the `GraceCache`'s job; replay is the
 * `ReplayTracker`'s). Any malformed or unauthentic frame is rejected
 * generically.
 */
export function openFrame(
  backend: CryptoBackend,
  mediaKey: Uint8Array,
  wire: Uint8Array,
): OpenedFrame {
  const minLen = DR_AAD_LEN + DR_IV_LEN + DR_GCM_TAG_LEN;
  if (!(wire instanceof Uint8Array) || wire.length < minLen) reject();
  const aad = wire.slice(0, DR_AAD_LEN);
  const iv = wire.slice(DR_AAD_LEN, DR_AAD_LEN + DR_IV_LEN);
  const ciphertextAndTag = wire.slice(DR_AAD_LEN + DR_IV_LEN);
  const senderId = aad.slice(0, DR_SENDER_ID_LEN);
  let epoch = 0;
  let counter = 0;
  try {
    epoch = u64beDecode(
      aad.slice(DR_SENDER_ID_LEN, DR_SENDER_ID_LEN + DR_EPOCH_WIRE_LEN),
    );
    counter = u64beDecode(
      aad.slice(
        DR_SENDER_ID_LEN + DR_EPOCH_WIRE_LEN,
        DR_SENDER_ID_LEN + DR_EPOCH_WIRE_LEN + DR_COUNTER_WIRE_LEN,
      ),
    );
  } catch {
    reject();
  }
  let plaintext: Uint8Array;
  try {
    plaintext = backend.aeadOpen(mediaKey, iv, ciphertextAndTag, aad);
  } catch {
    reject();
  }
  return { senderId, epoch, counter, plaintext };
}

/**
 * Replay tracker: last-seen counter per (sender, epoch). A frame is
 * accepted only when its counter is STRICTLY above the last seen
 * (equal-or-below is a replay) and recorded on accept.
 */
export class ReplayTracker {
  private last = new Map<string, number>();

  /** Returns true when accepted (recorded), false when replayed. */
  check(senderId: Uint8Array, epoch: number, counter: number): boolean {
    if (
      !(senderId instanceof Uint8Array) ||
      senderId.length !== DR_SENDER_ID_LEN
    ) {
      throw new Error(FRAME_REJECTED);
    }
    const k = `${toHex(senderId)}:${epoch}`;
    const prev = this.last.get(k);
    if (prev !== undefined && counter <= prev) return false;
    this.last.set(k, counter);
    return true;
  }
}

export interface EpochKeySet {
  epoch: number;
  epochKey: Uint8Array;
  mediaKey: Uint8Array;
}

/**
 * 1-epoch grace cache (late-frame handling): holds the current epoch key
 * set plus the previous one. Installing a third set zeroizes the evicted
 * previous set IN PLACE; epochs beyond grace return `undefined` (drop).
 * Takes OWNERSHIP of installed buffers (pass ratchet snapshot copies).
 */
export class GraceCache {
  private current: EpochKeySet | null = null;
  private previous: EpochKeySet | null = null;
  private dead = false;

  /** Install the next epoch's key set (must be exactly current + 1). */
  install(next: EpochKeySet): void {
    this.assertLive();
    if (this.current !== null && next.epoch !== this.current.epoch + 1) {
      throw new Error('rtc: non-sequential epoch install');
    }
    if (this.previous !== null)
      zeroize(this.previous.epochKey, this.previous.mediaKey);
    this.previous = this.current;
    this.current = next;
  }

  /** Media key for an epoch: current, previous-in-grace, else undefined (drop). */
  keyFor(epoch: number): Uint8Array | undefined {
    this.assertLive();
    if (this.current !== null && this.current.epoch === epoch)
      return this.current.mediaKey;
    if (this.previous !== null && this.previous.epoch === epoch)
      return this.previous.mediaKey;
    return undefined;
  }

  destroy(): void {
    if (this.dead) return;
    this.dead = true;
    if (this.current !== null)
      zeroize(this.current.epochKey, this.current.mediaKey);
    if (this.previous !== null)
      zeroize(this.previous.epochKey, this.previous.mediaKey);
    this.current = null;
    this.previous = null;
  }

  private assertLive(): void {
    if (this.dead) throw new Error('rtc: grace cache destroyed');
  }
}
