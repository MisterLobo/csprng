/**
 * AC2 — rotation converges and membership changes cut cleanly
 * (TKT-248b, 2026-10-08).
 *
 * Simultaneous rotation every M epochs converges on all remaining
 * fixtures; a departed fixture cannot decrypt post-rotation frames;
 * a joined fixture cannot decrypt pre-join frames.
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
const PRV_A = new Uint8Array(32).fill(0xe1);
const PRV_B = new Uint8Array(32).fill(0xe2);
const PRV_C = new Uint8Array(32).fill(0xe3);
const PRV_D = new Uint8Array(32).fill(0xe4);

const FIXTURE_N = 4;

function privLess(a: Uint8Array, b: Uint8Array): boolean {
  for (let i = 0; i < 16; i++) {
    if (a[i] !== b[i]) return (a[i] as number) < (b[i] as number);
  }
  return false;
}

/** Fresh pairwise mesh over a roster of (peerId, dhPriv) pairs. */
function mesh(roster: Array<[Uint8Array, Uint8Array]>): PairwiseSecret[] {
  const pubs = roster.map(([, p]) => backend.x25519PublicFromPrivate(p));
  const out: PairwiseSecret[] = [];
  for (let i = 0; i < roster.length; i++) {
    for (let j = i + 1; j < roster.length; j++) {
      const [idA] = roster[i] as [Uint8Array, Uint8Array];
      const [idB] = roster[j] as [Uint8Array, Uint8Array];
      const privA = (roster[i] as [Uint8Array, Uint8Array])[1];
      const secret = backend.x25519Agree(privA, pubs[j] as Uint8Array);
      out.push(
        privLess(idA, idB)
          ? { a: idA, b: idB, secret }
          : { a: idB, b: idA, secret },
      );
    }
  }
  return out;
}

function groupChainFor(roster: Array<[Uint8Array, Uint8Array]>): GroupChain {
  return new GroupChain(
    backend,
    deriveGroupKeys(backend, mesh(roster), FIX_SESSION).chainKey,
    FIX_SESSION,
    FIXTURE_N,
  );
}

function at<T>(arr: readonly T[], i: number): T {
  const v = arr[i];
  if (v === undefined) throw new Error('fixture index');
  return v;
}

describe('AC2 rotation converges and membership changes cut cleanly', () => {
  it('simultaneous rotation every M epochs converges on all remaining fixtures', () => {
    const roster: Array<[Uint8Array, Uint8Array]> = [
      [PEER_A, PRV_A],
      [PEER_B, PRV_B],
      [PEER_C, PRV_C],
    ];
    const chains = roster.map(() => groupChainFor(roster));

    // Post-rotation M-epoch rotation: every fixture rotates on the same
    // fresh mesh and converges (byte-identical chain keys, frames open
    // at every fixture).
    const freshRoster: Array<[Uint8Array, Uint8Array]> = [
      [PEER_A, new Uint8Array(32).fill(0xe9)],
      [PEER_B, new Uint8Array(32).fill(0xea)],
      [PEER_C, new Uint8Array(32).fill(0xeb)],
    ];
    for (const c of chains) c.rotate(mesh(freshRoster));

    expect(bytesEqual(at(chains, 0).chainKey, at(chains, 1).chainKey)).toBe(
      true,
    );
    expect(bytesEqual(at(chains, 1).chainKey, at(chains, 2).chainKey)).toBe(
      true,
    );

    const frame = sealFrame(
      backend,
      at(chains, 0).currentMediaKey,
      PEER_A,
      0,
      1,
      new Uint8Array([1, 2, 3]),
    );
    for (const c of chains) {
      const opened = openFrame(backend, c.currentMediaKey, frame.wire);
      expect(opened.plaintext).toEqual(new Uint8Array([1, 2, 3]));
    }
  });

  it('a departed fixture cannot decrypt post-rotation frames', () => {
    const oldRoster: Array<[Uint8Array, Uint8Array]> = [
      [PEER_A, PRV_A],
      [PEER_B, PRV_B],
      [PEER_C, PRV_C],
    ];
    const departed = groupChainFor(oldRoster);
    const stay = groupChainFor(oldRoster);

    // C departs; A and B rotate on the post-departure mesh.
    stay.rotate(
      mesh([
        [PEER_A, new Uint8Array(32).fill(0xe9)],
        [PEER_B, new Uint8Array(32).fill(0xea)],
      ]),
    );
    const post = sealFrame(
      backend,
      stay.currentMediaKey,
      PEER_A,
      0,
      1,
      new Uint8Array([9]),
    );
    expect(() =>
      openFrame(backend, departed.currentMediaKey, post.wire),
    ).toThrow(FRAME_REJECTED);
  });

  it('a joined fixture cannot decrypt pre-join frames', () => {
    const oldRoster: Array<[Uint8Array, Uint8Array]> = [
      [PEER_A, PRV_A],
      [PEER_B, PRV_B],
      [PEER_C, PRV_C],
    ];
    const preChain = groupChainFor(oldRoster);
    const preFrame = sealFrame(
      backend,
      preChain.currentMediaKey,
      PEER_A,
      0,
      1,
      new Uint8Array([7]),
    );

    // D joins: the roster rotates over {A,B,C,D}; D only holds the new chain.
    const joined = groupChainFor([
      [PEER_A, new Uint8Array(32).fill(0xe9)],
      [PEER_B, new Uint8Array(32).fill(0xea)],
      [PEER_C, new Uint8Array(32).fill(0xeb)],
      [PEER_D, PRV_D],
    ]);
    expect(() =>
      openFrame(backend, joined.currentMediaKey, preFrame.wire),
    ).toThrow(FRAME_REJECTED);
  });

  it('beginFrame advances the epoch per fixture N and destroy zeroizes', () => {
    const roster: Array<[Uint8Array, Uint8Array]> = [
      [PEER_A, PRV_A],
      [PEER_B, PRV_B],
    ];
    const c = groupChainFor(roster);
    let last = c.beginFrame();
    for (let i = 0; i < FIXTURE_N; i++) last = c.beginFrame();
    expect(last.epoch).toBe(1);
    const snap = c.snapshotKeys();
    expect(bytesEqual(snap.epochKey, c.currentEpochKey)).toBe(true);
    expect(snap.epochKey !== c.currentEpochKey).toBe(true); // copy, not a live ref
    const chainRef = c.chainKey;
    c.destroy();
    expect(isZeroed(chainRef)).toBe(true);
    expect(() => c.chainKey).toThrow();
  });

  it('rotation zeroizes the retired chain and the consumed mesh', () => {
    const roster: Array<[Uint8Array, Uint8Array]> = [
      [PEER_A, PRV_A],
      [PEER_B, PRV_B],
      [PEER_C, PRV_C],
    ];
    const c = groupChainFor(roster);
    const oldChain = c.chainKey;
    const fresh = mesh([
      [PEER_A, new Uint8Array(32).fill(0xe9)],
      [PEER_B, new Uint8Array(32).fill(0xea)],
      [PEER_C, new Uint8Array(32).fill(0xeb)],
    ]);
    const secretRefs = fresh.map((s) => s.secret);
    c.rotate(fresh);
    expect(isZeroed(oldChain)).toBe(true);
    for (const s of secretRefs) expect(isZeroed(s)).toBe(true);
  });
});
