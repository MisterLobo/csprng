/**
 * Symmetric + DH ratchets (TKT-248a, 2026-10-08 — ADR-033 Revised D2).
 *
 * Symmetric ratchet: every N frames the epoch advances — new epoch/media
 * keys from the current chain, chain advance, then the old triple is
 * zeroized IN PLACE (forward secrecy asserted on the retired buffers,
 * never inferred). `framesPerEpoch` defaults to the `DR_EPOCH_FRAMES`
 * production pin; suites pass a small fixture N through the identical
 * code path.
 *
 * DH ratchet: event-driven on a verified peer DH public, plus periodic
 * fallback every M epochs. Exchange failures back off per the pinned
 * schedule and terminate the session (zeroizing everything) after
 * `DR_DH_MAX_FAILURES` consecutive failures — fail closed.
 */

import type { CryptoBackend } from '../crk/wasm-crypto';
import {
  DR_DH_BACKOFF_MAX_MS,
  DR_DH_BACKOFF_MS,
  DR_DH_MAX_FAILURES,
  DR_EPOCH_FRAMES,
  DR_ROTATE_EVERY_EPOCHS,
} from './constants';
import {
  advanceChainKey,
  deriveChainKey,
  deriveEpochKey,
  deriveMediaKey,
  ratchetRootKey,
} from './chain';
import { bytesEqual, zeroize, type DhExchangePayload } from './types';
import { EXCHANGE_REJECTED, type ExchangeVerifier } from './establish';

export class SymmetricRatchet {
  private framesInEpoch = 0;
  private dead = false;
  epoch = 0;
  private chain: Uint8Array;
  private epochKey: Uint8Array;
  private mediaKey: Uint8Array;

  /**
   * Take ownership of `chainKey` (zeroized in place on advance/destroy).
   * Epoch-0 keys are derived immediately.
   */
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

  /** Live chain buffer (assert zeroization on the retired reference). */
  get chainKey(): Uint8Array {
    this.assertLive();
    return this.chain;
  }

  /** Live current-epoch buffer. */
  get currentEpochKey(): Uint8Array {
    this.assertLive();
    return this.epochKey;
  }

  /** Live current-media-key buffer. */
  get currentMediaKey(): Uint8Array {
    this.assertLive();
    return this.mediaKey;
  }

  /**
   * Called once per outbound frame. Advances the epoch when N frames of
   * the current epoch have been sealed, then returns the epoch + media
   * key the frame must use.
   */
  beginFrame(): { epoch: number; mediaKey: Uint8Array } {
    this.assertLive();
    if (this.framesInEpoch >= this.framesPerEpoch) this.advance();
    this.framesInEpoch += 1;
    return { epoch: this.epoch, mediaKey: this.mediaKey };
  }

  /**
   * Copy the current epoch key set (feeds the receiver's 1-epoch grace
   * cache — Revised D2 late-frame handling). Copies, never live refs.
   */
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

  /** Zeroize chain + current epoch/media keys (session end / rotation). */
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
    if (this.dead) throw new Error('rtc: ratchet destroyed');
  }
}

export type DhFailureOutcome =
  | { outcome: 'retry'; backoffMs: number }
  | { outcome: 'terminate' };

/**
 * Pure backoff step: failures 1..MAX-1 schedule a retry, the MAXth
 * consecutive failure terminates. Steps clamp to the 32 s max.
 */
export function dhBackoffForFailure(failureCount: number): DhFailureOutcome {
  if (!Number.isInteger(failureCount) || failureCount < 1) {
    throw new Error('rtc: invalid failure count');
  }
  if (failureCount >= DR_DH_MAX_FAILURES) return { outcome: 'terminate' };
  const step = DR_DH_BACKOFF_MS[failureCount - 1] ?? DR_DH_BACKOFF_MAX_MS;
  return { outcome: 'retry', backoffMs: Math.min(step, DR_DH_BACKOFF_MAX_MS) };
}

export interface DhRotationResult {
  /**
   * DH public to publish to the peer — non-null when this step minted a
   * fresh keypair (responder path), null when it completed on the
   * advertised keypair (initiator-completion path: nothing new to send).
   */
  dhPubNew: Uint8Array | null;
  /** True when this step consumed our outstanding solicit (initiator-completion). */
  completedSolicit: boolean;
}

/**
 * DH-ratchet holder (event-driven + periodic). Owns dhPriv/root/chain;
 * zeroizes them in place on rotation (after re-derivation), on
 * termination, and on destroy. Hand a COPY of `chainKey` to the next
 * `SymmetricRatchet`, then destroy this holder.
 *
 * Convergence rule (sequential choreography — see the ticket's deferred
 * concurrency row): a solicit PUBLISHES a fresh keypair without stepping;
 * every verified peer public is consumed EXACTLY ONCE with the priv that
 * matches what the peer has seen — the advertised priv when completing
 * our solicit, a fresh priv (published alongside) when answering an
 * unsolicited key. Reflection (our own pub) and duplicate consumption
 * are rejected: both would step a meaningless or divergent chain.
 */
export class DhRatchet {
  private dead = false;
  private solicitPending = false;
  private lastPeerPub: Uint8Array | null = null;
  failureCount = 0;

  constructor(
    private backend: CryptoBackend,
    private verifier: ExchangeVerifier,
    private dhPriv: Uint8Array,
    private dhPub: Uint8Array,
    private rootKey: Uint8Array,
    private chainKey: Uint8Array,
    private sessionId: string,
    private epochsPerRotation: number = DR_ROTATE_EVERY_EPOCHS,
  ) {
    if (!Number.isInteger(epochsPerRotation) || epochsPerRotation < 1) {
      throw new Error('rtc: invalid epochs-per-rotation');
    }
  }

  get dhPubCurrent(): Uint8Array {
    this.assertLive();
    return this.dhPub;
  }

  get rootKeyCurrent(): Uint8Array {
    this.assertLive();
    return this.rootKey;
  }

  get chainKeyCurrent(): Uint8Array {
    this.assertLive();
    return this.chainKey;
  }

  /** Periodic fallback: rotate when the epoch is a positive multiple of M. */
  needsPeriodicRotation(currentEpoch: number): boolean {
    return currentEpoch > 0 && currentEpoch % this.epochsPerRotation === 0;
  }

  /**
   * Solicit a rotation: publish a fresh DH public WITHOUT stepping the
   * chain (the step lands when the peer's reply arrives). Coalesces while
   * a solicit is outstanding (republishes the advertised key — a second
   * fresh key would supersede the first and strand the peer's reply).
   */
  solicitRotation(): { dhPubNew: Uint8Array } {
    this.assertLive();
    if (!this.solicitPending) {
      const fresh = this.backend.random32();
      const freshPub = this.backend.x25519PublicFromPrivate(fresh);
      zeroize(this.dhPriv);
      this.dhPriv = fresh;
      this.dhPub = freshPub;
      this.solicitPending = true;
    }
    return { dhPubNew: this.dhPub.slice() };
  }

  /**
   * Event-driven rotation on a peer payload (Revised D2 steps 1-8):
   * verify-against-pin, single shared secret with the priv the peer has
   * seen, root ratchet, chain re-derivation, old secrets zeroized.
   *
   * Throws `EXCHANGE_REJECTED` on any failure WITHOUT mutating the live
   * chain (the caller records the failure via `recordFailure`, which
   * owns the backoff/terminate decision).
   */
  rotateOnPeerPayload(
    sessionId: string,
    senderId: Uint8Array,
    payload: DhExchangePayload,
    nowMs: number,
  ): DhRotationResult {
    this.assertLive();
    const peerDhPub = this.verifier.verifyAndPin(
      sessionId,
      senderId,
      payload,
      nowMs,
    );
    if (bytesEqual(peerDhPub, this.dhPub)) {
      zeroize(peerDhPub);
      throw new Error(EXCHANGE_REJECTED);
    }
    if (this.lastPeerPub !== null && bytesEqual(peerDhPub, this.lastPeerPub)) {
      zeroize(peerDhPub);
      throw new Error(EXCHANGE_REJECTED);
    }
    const completing = this.solicitPending;
    // Responder path mints the fresh keypair BEFORE stepping so the step
    // uses the priv being published; the completion path steps on the
    // advertised priv (already published at solicit time).
    const stepPriv = completing ? this.dhPriv : this.backend.random32();
    let stepPub: Uint8Array = this.dhPub;
    try {
      if (!completing) stepPub = this.backend.x25519PublicFromPrivate(stepPriv);
      const shared = this.backend.x25519Agree(stepPriv, peerDhPub);
      const newRoot = ratchetRootKey(
        this.backend,
        shared,
        this.rootKey,
        this.sessionId,
      );
      const newChain = deriveChainKey(this.backend, newRoot, this.sessionId);
      zeroize(this.rootKey, this.chainKey, shared);
      if (!completing) {
        zeroize(this.dhPriv);
        this.dhPriv = stepPriv;
        this.dhPub = stepPub;
      }
      this.rootKey = newRoot;
      this.chainKey = newChain;
    } catch {
      if (!completing) zeroize(stepPriv);
      zeroize(peerDhPub);
      throw new Error(EXCHANGE_REJECTED);
    }
    if (this.lastPeerPub !== null) zeroize(this.lastPeerPub);
    this.lastPeerPub = peerDhPub;
    this.solicitPending = false;
    this.failureCount = 0;
    return {
      dhPubNew: completing ? null : stepPub.slice(),
      completedSolicit: completing,
    };
  }

  /**
   * Record one exchange failure. Retry outcomes use the pinned backoff;
   * `terminate` ALSO zeroizes everything (fail closed — a dead session
   * holds no key material).
   */
  recordFailure(): DhFailureOutcome {
    this.assertLive();
    this.failureCount += 1;
    const outcome = dhBackoffForFailure(this.failureCount);
    if (outcome.outcome === 'terminate') this.destroy();
    return outcome;
  }

  /** A successful exchange resets the consecutive-failure count. */
  recordSuccess(): void {
    this.assertLive();
    this.failureCount = 0;
  }

  destroy(): void {
    if (this.dead) return;
    this.dead = true;
    zeroize(this.dhPriv, this.rootKey, this.chainKey);
  }

  private assertLive(): void {
    if (this.dead) throw new Error('rtc: dh ratchet destroyed');
  }
}
