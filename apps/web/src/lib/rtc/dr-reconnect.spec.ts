/**
 * AC7 — R1 recorded and reconnect re-derives (TKT-248a, 2026-10-08).
 *
 * The R1 decision-log row dated 2026-10-08 in TKT-248a IS the cited row:
 * deterministic re-derivation only within a session lifetime; rotation
 * needs a new `session_id`. This suite proves it: disconnect zeroizes
 * every key buffer; reconnect under the SAME session_id re-derives the
 * byte-identical signing seed + verify key and a FRESH epoch-0 chain; a
 * rotated verify key under that session scope is rejected, while the same
 * key is pinnable as first-seen under a NEW session_id (TOFU scoping).
 */
import type { CryptoBackend } from '../crk/wasm-crypto';
import {
  buildExchangePayload,
  deriveSessionSigningKeypair,
  establishSession,
  ExchangeVerifier,
} from './establish';
import {
  reconnectSession,
  verifyReconnectPayload,
  zeroizeOnDisconnect,
} from './reconnect';
import { SymmetricRatchet } from './ratchet';
import type { SessionKeys } from './types';
import { bytesEqual, isZeroed, toHex } from './types';
import {
  FIX_CRK_A,
  FIX_DH_PRIV_A,
  FIX_DH_PRIV_B,
  FIX_NOW_MS,
  FIX_SENDER_A,
  FIX_SESSION,
  fixNonce,
  hex,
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

const NEW_SESSION = 'dr-fixture-session-02';

function liveSession(): SessionKeys {
  const bPub = backend.x25519PublicFromPrivate(FIX_DH_PRIV_B);
  const { seed } = deriveSessionSigningKeypair(backend, FIX_CRK_A, FIX_SESSION);
  const est = establishSession(
    backend,
    FIX_CRK_A,
    FIX_SESSION,
    FIX_DH_PRIV_A,
    bPub,
  );
  const ratchet = new SymmetricRatchet(
    backend,
    est.chainKey.slice(),
    FIX_SESSION,
    8,
  );
  const snap = ratchet.snapshotKeys();
  ratchet.destroy();
  return {
    dhPriv: FIX_DH_PRIV_A.slice(),
    signSeed: seed,
    rootKey: est.rootKey,
    chainKey: est.chainKey,
    epochKey: snap.epochKey,
    mediaKey: snap.mediaKey,
    epoch: 0,
  };
}

describe('AC7 R1 reconnect re-derives under the same session', () => {
  it('disconnect zeroizes every key buffer in place', () => {
    const s = liveSession();
    const refs = [
      s.dhPriv,
      s.signSeed,
      s.rootKey,
      s.chainKey,
      s.epochKey,
      s.mediaKey,
    ];
    expect(refs.every((b) => !isZeroed(b))).toBe(true);
    zeroizeOnDisconnect(s);
    expect(refs.every(isZeroed)).toBe(true);
  });

  it('reconnect re-derives the identical signing key and a fresh epoch-0 chain', () => {
    const before = deriveSessionSigningKeypair(backend, FIX_CRK_A, FIX_SESSION);
    const peerPub = backend.x25519PublicFromPrivate(backend.random32());
    const re = reconnectSession(backend, FIX_CRK_A, FIX_SESSION, peerPub);
    expect(re.epoch).toBe(0);
    // R1 deterministic re-derivation: identical auth bytes, same scope.
    expect(bytesEqual(re.signSeed, before.seed)).toBe(true);
    expect(bytesEqual(re.signPub, before.publicKey)).toBe(true);
    // Fresh media leg: the reconnected chain differs from the old chain.
    const bPub = backend.x25519PublicFromPrivate(FIX_DH_PRIV_B);
    const old = establishSession(
      backend,
      FIX_CRK_A,
      FIX_SESSION,
      FIX_DH_PRIV_A,
      bPub,
    );
    expect(bytesEqual(re.chainKey, old.chainKey)).toBe(false);

    console.info(
      `reconnect re-derive (fixture, test-only): sign_pub=${toHex(re.signPub).slice(0, 16)}… chain=${toHex(re.chainKey).slice(0, 16)}…`,
    );
  });

  it('rejects a rotated verify key under the same session, accepts it as first-seen under a new one', () => {
    const verifier = new ExchangeVerifier(backend);
    const { seed } = deriveSessionSigningKeypair(
      backend,
      FIX_CRK_A,
      FIX_SESSION,
    );
    const dhPub = backend.x25519PublicFromPrivate(FIX_DH_PRIV_A);
    const first = buildExchangePayload(backend, {
      dhPub,
      signSeed: seed,
      nonce: fixNonce(0x80),
      timestampMs: FIX_NOW_MS,
    });
    verifier.verifyAndPin(FIX_SESSION, FIX_SENDER_A, first, FIX_NOW_MS);

    // Rotation attempt under the SAME session: self-signed but not pinned.
    const rogueSeed = hex('f1'.repeat(32));
    const roguePub = backend.ed25519PublicFromSeed(rogueSeed);
    expect(bytesEqual(roguePub, first.signPub)).toBe(false);
    const rogue = buildExchangePayload(backend, {
      dhPub: backend.x25519PublicFromPrivate(FIX_DH_PRIV_B),
      signSeed: rogueSeed,
      nonce: fixNonce(0x81),
      timestampMs: FIX_NOW_MS + 1000,
    });
    expect(() =>
      verifyReconnectPayload(
        verifier,
        FIX_SESSION,
        FIX_SENDER_A,
        rogue,
        FIX_NOW_MS + 1000,
      ),
    ).toThrow('rtc: exchange rejected');

    // The same key under a NEW session_id is first-seen TOFU, not rotation.
    const fresh = buildExchangePayload(backend, {
      dhPub: backend.x25519PublicFromPrivate(FIX_DH_PRIV_B),
      signSeed: rogueSeed,
      nonce: fixNonce(0x82),
      timestampMs: FIX_NOW_MS + 2000,
    });
    expect(() =>
      verifyReconnectPayload(
        verifier,
        NEW_SESSION,
        FIX_SENDER_A,
        fresh,
        FIX_NOW_MS + 2000,
      ),
    ).not.toThrow();
  });
});
