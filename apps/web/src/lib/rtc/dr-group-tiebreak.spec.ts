/**
 * AC3 — R2 tie-break recorded and decisive (TKT-248b, 2026-10-08).
 *
 * Two simultaneous rotation initiations resolve to ONE chain under the
 * recorded rule (lexicographically smallest initiator peer id wins),
 * with no split-brain frames accepted at any fixture.
 */
import type { CryptoBackend } from '../crk/wasm-crypto';
import {
  FIX_SESSION,
  loadTestBackend,
  releaseTestBackend,
} from './dr-test-kit';
import { FRAME_REJECTED, openFrame, sealFrame } from './frame';
import {
  deriveGroupKeys,
  GroupChain,
  resolveConcurrentRotation,
  type PairwiseSecret,
  type RotationInitiation,
} from './group';
import { bytesEqual } from './types';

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

function mesh(fills: number[]): PairwiseSecret[] {
  const privs = fills.map((f) => new Uint8Array(32).fill(f));
  const pubs = privs.map((p) => backend.x25519PublicFromPrivate(p));
  const ids = [PEER_A, PEER_B, PEER_C];
  const out: PairwiseSecret[] = [];
  for (let i = 0; i < 3; i++) {
    for (let j = i + 1; j < 3; j++) {
      const secret = backend.x25519Agree(
        privs[i] as Uint8Array,
        pubs[j] as Uint8Array,
      );
      out.push({ a: ids[i] as Uint8Array, b: ids[j] as Uint8Array, secret });
    }
  }
  return out;
}

describe('AC3 R2 tie-break recorded and decisive', () => {
  it('two simultaneous initiations resolve to one chain under the recorded rule', () => {
    // Initiation X by A (fills → distinct mesh) and initiation Y by B.
    const initX: RotationInitiation = {
      initiatorId: PEER_A,
      secrets: mesh([0xe9, 0xea, 0xeb]),
    };
    const initY: RotationInitiation = {
      initiatorId: PEER_B,
      secrets: mesh([0xf9, 0xfa, 0xfb]),
    };

    // Both resolvers see both initiations, in different arrival orders.
    const w1 = resolveConcurrentRotation([initX, initY]);
    const w2 = resolveConcurrentRotation([initY, initX]);
    expect(w1).toBe(initX); // A < B bytewise
    expect(w2).toBe(initX);

    // Every fixture derives the winner's chain → one chain, byte-identical.
    const c1 = new GroupChain(
      backend,
      deriveGroupKeys(backend, mesh([0xe9, 0xea, 0xeb]), FIX_SESSION).chainKey,
      FIX_SESSION,
    );
    const c2 = new GroupChain(
      backend,
      deriveGroupKeys(backend, mesh([0xe9, 0xea, 0xeb]), FIX_SESSION).chainKey,
      FIX_SESSION,
    );
    expect(bytesEqual(c1.chainKey, c2.chainKey)).toBe(true);

    // The loser's prospective chain produces frames NO fixture accepts.
    const loser = new GroupChain(
      backend,
      deriveGroupKeys(backend, mesh([0xf9, 0xfa, 0xfb]), FIX_SESSION).chainKey,
      FIX_SESSION,
    );
    const splitBrain = sealFrame(
      backend,
      loser.currentMediaKey,
      PEER_B,
      0,
      1,
      new Uint8Array([1]),
    );
    expect(() =>
      openFrame(backend, c1.currentMediaKey, splitBrain.wire),
    ).toThrow(FRAME_REJECTED);
    expect(() =>
      openFrame(backend, c2.currentMediaKey, splitBrain.wire),
    ).toThrow(FRAME_REJECTED);
  });
});
