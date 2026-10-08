/**
 * AC1 — establishment converges and authenticates (TKT-248a, 2026-10-08).
 *
 * Fixtures A/B (fixed test-only DH privs + CRKs, one shared session_id):
 * derive session signing keypairs from the ceremony CRK shape, exchange
 * signed DH payloads, and converge on byte-identical root + chain keys —
 * while TOFU pin, signature, timestamp-window, and nonce-uniqueness gates
 * all hold against tampered fixtures.
 */
import type { CryptoBackend } from '../crk/wasm-crypto';
import {
  buildExchangePayload,
  deriveSessionSigningKeypair,
  establishSession,
  EXCHANGE_REJECTED,
  ExchangeVerifier,
} from './establish';
import { bytesEqual, toHex } from './types';
import {
  FIX_CRK_A,
  FIX_CRK_B,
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

describe('AC1 establishment converges and authenticates', () => {
  it('two fixtures derive byte-identical root and chain keys from the fixture DH exchange', () => {
    const aPub = backend.x25519PublicFromPrivate(FIX_DH_PRIV_A);
    const bPub = backend.x25519PublicFromPrivate(FIX_DH_PRIV_B);
    const a = establishSession(
      backend,
      FIX_CRK_A,
      FIX_SESSION,
      FIX_DH_PRIV_A,
      bPub,
    );
    const b = establishSession(
      backend,
      FIX_CRK_B,
      FIX_SESSION,
      FIX_DH_PRIV_B,
      aPub,
    );
    expect(bytesEqual(a.rootKey, b.rootKey)).toBe(true);
    expect(bytesEqual(a.chainKey, b.chainKey)).toBe(true);
    expect(a.epoch).toBe(0);

    console.info(
      `establish convergence (fixture, test-only): root=${toHex(a.rootKey).slice(0, 16)}… chain=${toHex(a.chainKey).slice(0, 16)}…`,
    );
  });

  it('TOFU pins the first-seen key and verifies the second payload against it', () => {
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
      nonce: fixNonce(0x10),
      timestampMs: FIX_NOW_MS,
    });
    const returned = verifier.verifyAndPin(
      FIX_SESSION,
      FIX_SENDER_A,
      first,
      FIX_NOW_MS,
    );
    expect(bytesEqual(returned, dhPub)).toBe(true);
    expect(verifier.pinCount()).toBe(1);
    const second = buildExchangePayload(backend, {
      dhPub,
      signSeed: seed,
      nonce: fixNonce(0x20),
      timestampMs: FIX_NOW_MS + 1000,
    });
    expect(() =>
      verifier.verifyAndPin(
        FIX_SESSION,
        FIX_SENDER_A,
        second,
        FIX_NOW_MS + 1000,
      ),
    ).not.toThrow();
    expect(verifier.pinCount()).toBe(1);
  });

  it('rejects a tampered signature with the single generic error', () => {
    const verifier = new ExchangeVerifier(backend);
    const { seed } = deriveSessionSigningKeypair(
      backend,
      FIX_CRK_A,
      FIX_SESSION,
    );
    const payload = buildExchangePayload(backend, {
      dhPub: backend.x25519PublicFromPrivate(FIX_DH_PRIV_A),
      signSeed: seed,
      nonce: fixNonce(0x30),
      timestampMs: FIX_NOW_MS,
    });
    const bad = { ...payload, signature: payload.signature.slice() };
    bad.signature[0] ^= 1;
    expect(() =>
      verifier.verifyAndPin(FIX_SESSION, FIX_SENDER_A, bad, FIX_NOW_MS),
    ).toThrow(EXCHANGE_REJECTED);
    // A tampered payload never poisons the pin store.
    expect(verifier.pinCount()).toBe(0);
  });

  it('rejects a stale timestamp outside the freshness window', () => {
    const verifier = new ExchangeVerifier(backend);
    const { seed } = deriveSessionSigningKeypair(
      backend,
      FIX_CRK_A,
      FIX_SESSION,
    );
    const payload = buildExchangePayload(backend, {
      dhPub: backend.x25519PublicFromPrivate(FIX_DH_PRIV_A),
      signSeed: seed,
      nonce: fixNonce(0x40),
      timestampMs: FIX_NOW_MS - 10 * 60 * 1000,
    });
    expect(() =>
      verifier.verifyAndPin(FIX_SESSION, FIX_SENDER_A, payload, FIX_NOW_MS),
    ).toThrow(EXCHANGE_REJECTED);
  });

  it('rejects a replayed nonce, then accepts a fresh nonce from the same sender', () => {
    const verifier = new ExchangeVerifier(backend);
    const { seed } = deriveSessionSigningKeypair(
      backend,
      FIX_CRK_A,
      FIX_SESSION,
    );
    const first = buildExchangePayload(backend, {
      dhPub: backend.x25519PublicFromPrivate(FIX_DH_PRIV_A),
      signSeed: seed,
      nonce: fixNonce(0x50),
      timestampMs: FIX_NOW_MS,
    });
    verifier.verifyAndPin(FIX_SESSION, FIX_SENDER_A, first, FIX_NOW_MS);
    const replay = buildExchangePayload(backend, {
      dhPub: backend.x25519PublicFromPrivate(FIX_DH_PRIV_A),
      signSeed: seed,
      nonce: fixNonce(0x50),
      timestampMs: FIX_NOW_MS + 500,
    });
    expect(() =>
      verifier.verifyAndPin(
        FIX_SESSION,
        FIX_SENDER_A,
        replay,
        FIX_NOW_MS + 500,
      ),
    ).toThrow(EXCHANGE_REJECTED);
    const fresh = buildExchangePayload(backend, {
      dhPub: backend.x25519PublicFromPrivate(FIX_DH_PRIV_A),
      signSeed: seed,
      nonce: fixNonce(0x51),
      timestampMs: FIX_NOW_MS + 500,
    });
    expect(() =>
      verifier.verifyAndPin(FIX_SESSION, FIX_SENDER_A, fresh, FIX_NOW_MS + 500),
    ).not.toThrow();
  });

  it('evicts all pins and nonces on session end, then re-pins fresh', () => {
    const verifier = new ExchangeVerifier(backend);
    const { seed } = deriveSessionSigningKeypair(
      backend,
      FIX_CRK_A,
      FIX_SESSION,
    );
    const payload = buildExchangePayload(backend, {
      dhPub: backend.x25519PublicFromPrivate(FIX_DH_PRIV_A),
      signSeed: seed,
      nonce: fixNonce(0x90),
      timestampMs: FIX_NOW_MS,
    });
    verifier.verifyAndPin(FIX_SESSION, FIX_SENDER_A, payload, FIX_NOW_MS);
    expect(verifier.pinCount()).toBe(1);
    expect(verifier.nonceCount()).toBe(1);
    verifier.clearAll();
    expect(verifier.pinCount()).toBe(0);
    expect(verifier.nonceCount()).toBe(0);
    // Post-eviction the same payload is first-seen TOFU again (fresh scope).
    expect(() =>
      verifier.verifyAndPin(FIX_SESSION, FIX_SENDER_A, payload, FIX_NOW_MS),
    ).not.toThrow();
  });
  it('rejects a rotated verify key under the same session (TOFU mismatch)', () => {
    const verifier = new ExchangeVerifier(backend);
    const aKeys = deriveSessionSigningKeypair(backend, FIX_CRK_A, FIX_SESSION);
    const first = buildExchangePayload(backend, {
      dhPub: backend.x25519PublicFromPrivate(FIX_DH_PRIV_A),
      signSeed: aKeys.seed,
      nonce: fixNonce(0x60),
      timestampMs: FIX_NOW_MS,
    });
    verifier.verifyAndPin(FIX_SESSION, FIX_SENDER_A, first, FIX_NOW_MS);
    // Attacker (or a misbehaving peer) presents a different verify key for
    // the same (session, sender) — self-signed, but not the pinned key.
    const rogueSeed = hex('f0'.repeat(32));
    const rogue = buildExchangePayload(backend, {
      dhPub: backend.x25519PublicFromPrivate(FIX_DH_PRIV_B),
      signSeed: rogueSeed,
      nonce: fixNonce(0x61),
      timestampMs: FIX_NOW_MS + 1000,
    });
    expect(() =>
      verifier.verifyAndPin(
        FIX_SESSION,
        FIX_SENDER_A,
        rogue,
        FIX_NOW_MS + 1000,
      ),
    ).toThrow(EXCHANGE_REJECTED);
  });
});
