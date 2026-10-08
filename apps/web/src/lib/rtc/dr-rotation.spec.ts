/**
 * AC4 — DH rotation heals and fails closed (TKT-248a, 2026-10-08).
 *
 * Event-driven rotation on a verified peer payload converges both peers
 * on a fresh chain; the periodic fallback fires every M(fixture) epochs;
 * five consecutive exchange failures terminate the session after the
 * pinned backoff — with the dead session's key material zeroized.
 */
import type { CryptoBackend } from '../crk/wasm-crypto';
import {
  buildExchangePayload,
  deriveSessionSigningKeypair,
  establishSession,
  ExchangeVerifier,
} from './establish';
import { DhRatchet } from './ratchet';
import { bytesEqual, isZeroed, toHex } from './types';
import {
  FIX_CRK_A,
  FIX_CRK_B,
  FIX_DH_PRIV_A,
  FIX_DH_PRIV_B,
  FIX_NOW_MS,
  FIX_SENDER_A,
  FIX_SENDER_B,
  FIX_SESSION,
  fixNonce,
  loadTestBackend,
  releaseTestBackend,
} from './dr-test-kit';

let backend: CryptoBackend;

beforeAll(async () => {
  backend = await loadTestBackend();
});

afterAll(() => {
  releaseTestBackend();
});

const FIXTURE_M = 4;

interface Peer {
  dhPriv: Uint8Array;
  signSeed: Uint8Array;
  ratchet: DhRatchet;
  verifier: ExchangeVerifier;
}

/** Two peers with established chains, DH-ratchet holders, and TOFU verifiers. */
function freshPeers(): { a: Peer; b: Peer } {
  const aPub = backend.x25519PublicFromPrivate(FIX_DH_PRIV_A);
  const bPub = backend.x25519PublicFromPrivate(FIX_DH_PRIV_B);
  const aEst = establishSession(
    backend,
    FIX_CRK_A,
    FIX_SESSION,
    FIX_DH_PRIV_A,
    bPub,
  );
  const bEst = establishSession(
    backend,
    FIX_CRK_B,
    FIX_SESSION,
    FIX_DH_PRIV_B,
    aPub,
  );
  const aKeys = deriveSessionSigningKeypair(backend, FIX_CRK_A, FIX_SESSION);
  const bKeys = deriveSessionSigningKeypair(backend, FIX_CRK_B, FIX_SESSION);
  const build = (
    dhPriv: Uint8Array,
    dhPub: Uint8Array,
    est: { rootKey: Uint8Array; chainKey: Uint8Array },
    seed: Uint8Array,
  ): Peer => {
    const verifier = new ExchangeVerifier(backend);
    const ratchet = new DhRatchet(
      backend,
      verifier,
      dhPriv.slice(),
      dhPub.slice(),
      est.rootKey.slice(),
      est.chainKey.slice(),
      FIX_SESSION,
      FIXTURE_M,
    );
    return {
      dhPriv: dhPriv.slice(),
      signSeed: seed.slice(),
      ratchet,
      verifier,
    };
  };
  return {
    a: build(FIX_DH_PRIV_A, aPub, aEst, aKeys.seed),
    b: build(FIX_DH_PRIV_B, bPub, bEst, bKeys.seed),
  };
}

describe('AC4 DH rotation heals and fails closed', () => {
  it('event-driven rotation converges both peers on a fresh chain', () => {
    const { a, b } = freshPeers();
    const aKeys = deriveSessionSigningKeypair(backend, FIX_CRK_A, FIX_SESSION);
    const bKeys = deriveSessionSigningKeypair(backend, FIX_CRK_B, FIX_SESSION);
    const preChain = a.ratchet.chainKeyCurrent.slice();

    // B solicits (publishes fresh, no step yet) and A answers the solicit:
    // A steps with its fresh key against B's solicit and publishes back.
    const bSolicit = b.ratchet.solicitRotation();
    const bPayload = buildExchangePayload(backend, {
      dhPub: bSolicit.dhPubNew,
      signSeed: bKeys.seed,
      nonce: fixNonce(0x70),
      timestampMs: FIX_NOW_MS,
    });
    const aRot = a.ratchet.rotateOnPeerPayload(
      FIX_SESSION,
      FIX_SENDER_B,
      bPayload,
      FIX_NOW_MS,
    );
    expect(aRot.completedSolicit).toBe(false);
    expect(aRot.dhPubNew).not.toBeNull();
    // B completes on its advertised key: NOTHING new to publish.
    const aPayload = buildExchangePayload(backend, {
      dhPub: aRot.dhPubNew as Uint8Array,
      signSeed: aKeys.seed,
      nonce: fixNonce(0x71),
      timestampMs: FIX_NOW_MS + 1000,
    });
    const bRot = b.ratchet.rotateOnPeerPayload(
      FIX_SESSION,
      FIX_SENDER_A,
      aPayload,
      FIX_NOW_MS + 1000,
    );
    expect(bRot.completedSolicit).toBe(true);
    expect(bRot.dhPubNew).toBeNull();

    // Both peers converged on the same FRESH chain (healed off the old one).
    expect(bytesEqual(a.ratchet.rootKeyCurrent, b.ratchet.rootKeyCurrent)).toBe(
      true,
    );
    expect(
      bytesEqual(a.ratchet.chainKeyCurrent, b.ratchet.chainKeyCurrent),
    ).toBe(true);
    expect(bytesEqual(a.ratchet.chainKeyCurrent, preChain)).toBe(false);

    console.info(
      `rotation convergence (fixture, test-only): chain=${toHex(a.ratchet.chainKeyCurrent).slice(0, 16)}…`,
    );
    a.ratchet.destroy();
    b.ratchet.destroy();
  });

  it('periodic fallback fires every M(fixture) epochs', () => {
    const { a, b } = freshPeers();
    expect(a.ratchet.needsPeriodicRotation(0)).toBe(false);
    expect(a.ratchet.needsPeriodicRotation(FIXTURE_M - 1)).toBe(false);
    expect(a.ratchet.needsPeriodicRotation(FIXTURE_M)).toBe(true);
    expect(a.ratchet.needsPeriodicRotation(2 * FIXTURE_M)).toBe(true);
    a.ratchet.destroy();
    b.ratchet.destroy();
  });

  it('rejects reflected and twice-consumed DH publics without stepping', () => {
    const { a, b } = freshPeers();
    const bKeys = deriveSessionSigningKeypair(backend, FIX_CRK_B, FIX_SESSION);
    const bSolicit = b.ratchet.solicitRotation();
    const legit = buildExchangePayload(backend, {
      dhPub: bSolicit.dhPubNew,
      signSeed: bKeys.seed,
      nonce: fixNonce(0x72),
      timestampMs: FIX_NOW_MS,
    });
    a.ratchet.rotateOnPeerPayload(FIX_SESSION, FIX_SENDER_B, legit, FIX_NOW_MS);
    const chainAfterOne = a.ratchet.chainKeyCurrent.slice();
    // Retransmit of the consumed public (fresh nonce+sig, same key): rejected.
    const replay = buildExchangePayload(backend, {
      dhPub: bSolicit.dhPubNew,
      signSeed: bKeys.seed,
      nonce: fixNonce(0x73),
      timestampMs: FIX_NOW_MS + 1000,
    });
    expect(() =>
      a.ratchet.rotateOnPeerPayload(
        FIX_SESSION,
        FIX_SENDER_B,
        replay,
        FIX_NOW_MS + 1000,
      ),
    ).toThrow('rtc: exchange rejected');
    expect(bytesEqual(a.ratchet.chainKeyCurrent, chainAfterOne)).toBe(true);
    // Reflection of A's own advertised public back at A, re-signed by the
    // pinned peer key (passes verification, must die at the reflection guard).
    const reflected = buildExchangePayload(backend, {
      dhPub: a.ratchet.dhPubCurrent,
      signSeed: bKeys.seed,
      nonce: fixNonce(0x74),
      timestampMs: FIX_NOW_MS + 2000,
    });
    expect(() =>
      a.ratchet.rotateOnPeerPayload(
        FIX_SESSION,
        FIX_SENDER_B,
        reflected,
        FIX_NOW_MS + 2000,
      ),
    ).toThrow('rtc: exchange rejected');
    a.ratchet.destroy();
    b.ratchet.destroy();
  });

  it('coalesces a second solicit while one is outstanding', () => {
    const { a, b } = freshPeers();
    const first = a.ratchet.solicitRotation();
    const second = a.ratchet.solicitRotation();
    // Same advertised public — no superseding key strands the peer's reply.
    expect(bytesEqual(first.dhPubNew, second.dhPubNew)).toBe(true);
    a.ratchet.destroy();
    b.ratchet.destroy();
  });

  it('five consecutive exchange failures terminate the session after backoff', () => {
    const { a, b } = freshPeers();
    const seen: Array<{ outcome: string; backoffMs?: number }> = [];
    for (let i = 0; i < 4; i++) {
      const o = a.ratchet.recordFailure();
      expect(o.outcome).toBe('retry');
      if (o.outcome === 'retry')
        seen.push({ outcome: o.outcome, backoffMs: o.backoffMs });
    }
    expect(seen.map((s) => s.backoffMs)).toEqual([1000, 2000, 4000, 8000]);
    const root = a.ratchet.rootKeyCurrent;
    const chain = a.ratchet.chainKeyCurrent;
    const terminal = a.ratchet.recordFailure();
    expect(terminal).toEqual({ outcome: 'terminate' });
    // Fail closed: the terminated session holds no key material.
    expect(isZeroed(root)).toBe(true);
    expect(isZeroed(chain)).toBe(true);
    expect(() => a.ratchet.recordFailure()).toThrow(
      'rtc: dh ratchet destroyed',
    );
    b.ratchet.destroy();
  });

  it('a successful exchange resets the consecutive-failure count', () => {
    const { a, b } = freshPeers();
    a.ratchet.recordFailure();
    a.ratchet.recordFailure();
    expect(a.ratchet.failureCount).toBe(2);
    a.ratchet.recordSuccess();
    expect(a.ratchet.failureCount).toBe(0);
    const o = a.ratchet.recordFailure();
    expect(o).toEqual({ outcome: 'retry', backoffMs: 1000 });
    a.ratchet.destroy();
    b.ratchet.destroy();
  });
});
