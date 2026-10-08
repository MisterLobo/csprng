/**
 * AC6 — vectors committed and cross-checked (TKT-248a, 2026-10-08).
 *
 * The committed `dr-kdf-vectors.json` fixture (test-only seeds, generated
 * by the INDEPENDENT pure-python HKDF in `fixtures/`, itself anchored on
 * RFC 5869 TC1) is reproduced byte-exact by the TS chain over the real
 * WASM ring backend: signing seed, root, chain, per-epoch keys, and the
 * rotated chain. The dated security ACCEPT on these vectors is recorded in
 * the ticket (requested, not self-accepted).
 */
import type { CryptoBackend } from '../crk/wasm-crypto';
import {
  advanceChainKey,
  deriveChainKey,
  deriveEpochKey,
  deriveMediaKey,
  deriveRootKey0,
  deriveSigningSeed,
  ratchetRootKey,
} from './chain';
import { bytesEqual } from './types';
import { hex, loadTestBackend, releaseTestBackend } from './dr-test-kit';

// Test-only read of the committed JSON fixture (same-dir require keeps the
// spec tsconfig free of resolveJsonModule coupling).

const vectors = require('./fixtures/dr-kdf-vectors.json') as {
  meta: { rfc5869_tc1_okm42_hex: string };
  chains: Array<{
    session_id: string;
    crk_hex: string;
    shared_secret_0_hex: string;
    signing_seed_hex: string;
    root_key_0_hex: string;
    chain_key_hex: string;
    epochs: Array<{ epoch: number; epoch_key: string; media_key: string }>;
    rotation: {
      new_shared_secret_hex: string;
      new_root_key_hex: string;
      new_chain_key_hex: string;
      new_epoch_0: { epoch_key: string; media_key: string };
    };
  }>;
};

let backend: CryptoBackend;

beforeAll(async () => {
  backend = await loadTestBackend();
});

afterAll(() => {
  releaseTestBackend();
});

describe('AC6 committed KDF vectors reproduced by the TS chain', () => {
  it('the WASM backend reproduces the RFC 5869 TC1 prefix-32 anchor', () => {
    const ikm = new Uint8Array(22).fill(0x0b);
    const salt = hex('000102030405060708090a0b0c');
    const info = hex('f0f1f2f3f4f5f6f7f8f9');
    const full42 = hex(vectors.meta.rfc5869_tc1_okm42_hex);
    const out = backend.hkdfSha256(salt, ikm, info);
    expect(bytesEqual(out, full42.slice(0, 32))).toBe(true);
  });

  it.each([0, 1])('chain %i reproduces every committed vector byte', (i) => {
    const v = vectors.chains[i] as (typeof vectors.chains)[number];
    const crk = hex(v.crk_hex);
    const shared0 = hex(v.shared_secret_0_hex);
    expect(
      bytesEqual(
        deriveSigningSeed(backend, crk, v.session_id),
        hex(v.signing_seed_hex),
      ),
    ).toBe(true);
    const root0 = deriveRootKey0(backend, shared0, v.session_id);
    expect(bytesEqual(root0, hex(v.root_key_0_hex))).toBe(true);
    const chain = deriveChainKey(backend, root0, v.session_id);
    expect(bytesEqual(chain, hex(v.chain_key_hex))).toBe(true);

    let cur = chain;
    for (const e of v.epochs) {
      const ek = deriveEpochKey(backend, cur, v.session_id, e.epoch);
      expect(bytesEqual(ek, hex(e.epoch_key))).toBe(true);
      const mk = deriveMediaKey(backend, ek, v.session_id);
      expect(bytesEqual(mk, hex(e.media_key))).toBe(true);
      cur = advanceChainKey(backend, cur, v.session_id);
    }

    const newRoot = ratchetRootKey(
      backend,
      hex(v.rotation.new_shared_secret_hex),
      root0,
      v.session_id,
    );
    expect(bytesEqual(newRoot, hex(v.rotation.new_root_key_hex))).toBe(true);
    const newChain = deriveChainKey(backend, newRoot, v.session_id);
    expect(bytesEqual(newChain, hex(v.rotation.new_chain_key_hex))).toBe(true);
    const newEk = deriveEpochKey(backend, newChain, v.session_id, 0);
    expect(bytesEqual(newEk, hex(v.rotation.new_epoch_0.epoch_key))).toBe(true);
    const newMk = deriveMediaKey(backend, newEk, v.session_id);
    expect(bytesEqual(newMk, hex(v.rotation.new_epoch_0.media_key))).toBe(true);
  });
});
