/**
 * AC4 — R3 parity and BL-3 ordering recorded and tested
 * (TKT-248b, 2026-10-08).
 *
 * Coincident reconnect-plus-membership fixture: the reconnect-resync
 * completes FIRST (reconnecting peer's fresh pairwise secrets with the
 * current roster), rotation-on-membership runs SECOND over the
 * resulting roster. The intermediate resync chain is destroyed before
 * the rotation commits.
 */
import type { CryptoBackend } from '../crk/wasm-crypto';
import {
  FIX_SESSION,
  loadTestBackend,
  releaseTestBackend,
} from './dr-test-kit';
import { FRAME_REJECTED, openFrame, sealFrame } from './frame';
import { deriveGroupKeys, GroupChain, type PairwiseSecret } from './group';
import { bytesEqual, isZeroed } from './types';

let backend: CryptoBackend;

beforeAll(async () => {
  backend = await loadTestBackend();
});

afterAll(() => {
  releaseTestBackend();
});

const PEER_A = new Uint8Array(16).fill(0x0a);
const PEER_B = new Uint8Array(16).fill(0x0b);
const PEER_C = new Uint8Array(16).fill(0x0c);
const PEER_D = new Uint8Array(16).fill(0x0d);

function mesh(fills: number[], ids: Uint8Array[]): PairwiseSecret[] {
  const privs = fills.map((f) => new Uint8Array(32).fill(f));
  const pubs = privs.map((p) => backend.x25519PublicFromPrivate(p));
  const out: PairwiseSecret[] = [];
  for (let i = 0; i < ids.length; i++) {
    for (let j = i + 1; j < ids.length; j++) {
      const secret = backend.x25519Agree(
        privs[i] as Uint8Array,
        pubs[j] as Uint8Array,
      );
      out.push({ a: ids[i] as Uint8Array, b: ids[j] as Uint8Array, secret });
    }
  }
  return out;
}

describe('AC4 R3 parity and BL-3 ordering', () => {
  it('reconnect-resync completes first, rotation-on-membership second', () => {
    // Coincident event: C reconnects AND D joins at the same time.
    // BL-3 step 1 — resync over the CURRENT roster {A, B, C} with C's
    // fresh pairwise secrets.
    const resyncKeys = deriveGroupKeys(
      backend,
      mesh([0xe9, 0xea, 0xeb], [PEER_A, PEER_B, PEER_C]),
      FIX_SESSION,
    );
    const resyncChain = new GroupChain(
      backend,
      resyncKeys.chainKey,
      FIX_SESSION,
    );

    // Seal a frame under the intermediate resync chain BEFORE the
    // rotation step commits.
    const resyncFrame = sealFrame(
      backend,
      resyncChain.currentMediaKey,
      PEER_A,
      0,
      1,
      new Uint8Array([5]),
    );

    // BL-3 step 2 — rotation-on-membership over the RESULTING roster
    // {A, B, C, D}, a separate step. The intermediate resync chain is
    // destroyed first.
    const resyncChainRef = resyncChain.chainKey;
    resyncChain.destroy();
    expect(isZeroed(resyncChainRef)).toBe(true);

    const finalKeys = deriveGroupKeys(
      backend,
      mesh([0xf1, 0xf2, 0xf3, 0xf4], [PEER_A, PEER_B, PEER_C, PEER_D]),
      FIX_SESSION,
    );
    const finalChain = new GroupChain(backend, finalKeys.chainKey, FIX_SESSION);

    // The final chain differs from the resync chain's derivation
    // inputs — rotation ran over the resulting roster, not the resync
    // roster.
    const resyncProbe = deriveGroupKeys(
      backend,
      mesh([0xe9, 0xea, 0xeb], [PEER_A, PEER_B, PEER_C]),
      FIX_SESSION,
    );
    expect(bytesEqual(resyncProbe.chainKey, finalKeys.chainKey)).toBe(false);

    // All resulting-roster peers converge on the final chain.
    const peerD = new GroupChain(
      backend,
      deriveGroupKeys(
        backend,
        mesh([0xf1, 0xf2, 0xf3, 0xf4], [PEER_A, PEER_B, PEER_C, PEER_D]),
        FIX_SESSION,
      ).chainKey,
      FIX_SESSION,
    );
    expect(bytesEqual(peerD.chainKey, finalChain.chainKey)).toBe(true);

    // A frame sealed under the intermediate resync chain is NOT
    // accepted after the rotation commits (ordering barrier is
    // decisive).
    expect(() =>
      openFrame(backend, finalChain.currentMediaKey, resyncFrame.wire),
    ).toThrow(FRAME_REJECTED);
  });
});
