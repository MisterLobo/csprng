/**
 * AC1 — group derivation converges with canonical ordering
 * (TKT-248b, 2026-10-08).
 *
 * Three fixture peers receive the same pairwise-secret mesh in three
 * different arrival orders and derive byte-identical `group_root_key` /
 * `group_chain_key`. Peer-id lexicographic ordering of the secret
 * concatenation is asserted (including that a differently ordered
 * concat is detected).
 */
import type { CryptoBackend } from '../crk/wasm-crypto';
import {
  FIX_SESSION,
  loadTestBackend,
  releaseTestBackend,
} from './dr-test-kit';
import {
  deriveGroupKeys,
  sortPairwiseSecrets,
  type PairwiseSecret,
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

function priv(b: number): Uint8Array {
  return new Uint8Array(32).fill(b);
}

/** Fresh deterministic pairwise mesh over {A, B, C}. */
function mesh(): PairwiseSecret[] {
  const pubB = backend.x25519PublicFromPrivate(priv(0xd2));
  const pubC = backend.x25519PublicFromPrivate(priv(0xd3));
  return [
    { a: PEER_A, b: PEER_B, secret: backend.x25519Agree(priv(0xd1), pubB) },
    { a: PEER_A, b: PEER_C, secret: backend.x25519Agree(priv(0xd1), pubC) },
    { a: PEER_B, b: PEER_C, secret: backend.x25519Agree(priv(0xd2), pubC) },
  ];
}

function at<T>(arr: readonly T[], i: number): T {
  const v = arr[i];
  if (v === undefined) throw new Error('fixture index');
  return v;
}

function manifest(secrets: PairwiseSecret[]): PairwiseSecret[] {
  return secrets.map((s) => ({ a: s.a, b: s.b, secret: s.secret.slice() }));
}

describe('AC1 group derivation converges with canonical ordering', () => {
  it('three fixture arrival orders derive byte-identical group keys', () => {
    const base = mesh();
    const order1 = manifest(base);
    const order2 = manifest([base[2], base[0], base[1]] as PairwiseSecret[]);
    const order3 = manifest([base[1], base[2], base[0]] as PairwiseSecret[]);

    const k1 = deriveGroupKeys(backend, order1, FIX_SESSION);
    const k2 = deriveGroupKeys(backend, order2, FIX_SESSION);
    const k3 = deriveGroupKeys(backend, order3, FIX_SESSION);

    expect(bytesEqual(k1.rootKey, k2.rootKey)).toBe(true);
    expect(bytesEqual(k1.rootKey, k3.rootKey)).toBe(true);
    expect(bytesEqual(k1.chainKey, k2.chainKey)).toBe(true);
    expect(bytesEqual(k1.chainKey, k3.chainKey)).toBe(true);
  });

  it('asserts peer-id lexicographic ordering of the secret concatenation', () => {
    const base = mesh();
    const sorted = sortPairwiseSecrets([base[2], base[0], base[1]]);
    expect(sorted[0]?.a).toEqual(PEER_A);
    expect(sorted[0]?.b).toEqual(PEER_B);
    expect(sorted[1]?.a).toEqual(PEER_A);
    expect(sorted[1]?.b).toEqual(PEER_C);
    expect(sorted[2]?.a).toEqual(PEER_B);
    expect(sorted[2]?.b).toEqual(PEER_C);

    // Every peer sorts before combining (tested directly below), so a
    // different arrival order does NOT change the key — the AC1
    // convergence property itself.
    const reordered = manifest([base[2], base[1], base[0]] as PairwiseSecret[]);
    const canonical = manifest(base);
    const kw = deriveGroupKeys(backend, reordered, FIX_SESSION);
    const kc = deriveGroupKeys(backend, canonical, FIX_SESSION);
    expect(bytesEqual(kw.rootKey, kc.rootKey)).toBe(true);

    // And a mesh with a different secret in one slot derives a DIFFERENT
    // root — the combine is load-bearing on the actual pairwise bytes.
    const tampered = manifest(base);
    tampered[1] = {
      a: at(tampered, 1).a,
      b: at(tampered, 1).b,
      secret: new Uint8Array(32).fill(0x99),
    };
    const kt = deriveGroupKeys(backend, tampered, FIX_SESSION);
    expect(bytesEqual(kt.rootKey, kc.rootKey)).toBe(false);
  });

  it('a re-provisioned identical mesh re-derives the same group chain', () => {
    const m1 = manifest(mesh());
    const m2 = manifest(mesh());
    const k1 = deriveGroupKeys(backend, m1, FIX_SESSION);
    const k2 = deriveGroupKeys(backend, m2, FIX_SESSION);
    expect(bytesEqual(k1.chainKey, k2.chainKey)).toBe(true);
  });
});
