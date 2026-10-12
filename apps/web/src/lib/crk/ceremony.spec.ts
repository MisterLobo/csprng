/**
 * Ceremony plumbing tests (TKT-125 Phase 1) — stub backend only.
 *
 * Crypto correctness lives in `wasm-crypto.vectors.spec.ts` (real WASM).
 * Here the stub records its inputs so these tests prove the TS-side
 * construction: `LP` bytes, field order, `wrap_kid` grammar, the blocked
 * export→`rootKEK` gate (hook defers with zero seal calls — the OPAQUE
 * flow is untouched, no partial writes), pending-pin markers, and generic
 * errors that never echo key material.
 */
import {
  __resetCryptoBackendForTests,
  __setCryptoWasmImporterForTests,
  loadCryptoBackend,
  type CryptoBackend,
  type CryptoWasmPkg,
} from './wasm-crypto';
import {
  base64ToBytes,
  bytesToBase64,
  buildCrkWrapAad,
  buildIdentityWrapAad,
  buildOwnDataWrapAad,
  buildRootKekWrapAad,
  buildRootKekWrapKekInfo,
  buildWrapKid,
  crkCeremonyBlockers,
  CrkBlockedError,
  deriveRootKekFromOpaqueExport,
  deriveRootKekWrapKek,
  freshNonce12,
  CRK_WRAP_PURPOSE,
  IDENTITY_WRAP_PURPOSE,
  keyMaterialBase64ToBytes,
  LABEL_ROOTKEK_WRAP_KEK,
  lp,
  ROOTKEK_WRAP_PURPOSE,
  runCrkCeremony,
  runPostEnrollmentCeremony,
  sortPubs,
  utf8Bytes,
  wrapCrkUnderKekIdentity,
  wrapRootKek,
} from './ceremony';
import {
  __resetStagedCrkHandoffForTests,
  isWrappedBlobHandoff,
  takeStagedCrkHandoff,
} from './handoff';

interface RecordedSeal {
  key: Uint8Array;
  nonce: Uint8Array;
  plaintext: Uint8Array;
  aad: Uint8Array;
}

function stubBackend(calls: { seals: RecordedSeal[] }): CryptoBackend {
  let counter = 0;
  const pkg: CryptoWasmPkg = {
    default: async () => undefined,
    crypto_random_32: () => {
      counter += 1;
      // Per-draw AND per-position deterministic fill: the counter varies
      // the draw, the index varies the byte. A constant fill per draw let
      // a derivation that mixes two draws (HKDF salt ⊕ IKM) collapse onto
      // a third draw — crk(3) ⊕ salt(7) aliased kekIdentity(4). Position
      // variance makes every draw, and every salt⊕IKM combination, a
      // distinct byte pattern, so 'derived ≠ any raw draw' is testable.
      const out = new Uint8Array(32);
      for (let i = 0; i < 32; i += 1) out[i] = (counter + i) & 0xff;
      return out;
    },
    crypto_x25519_public_from_private: (priv) => new Uint8Array(priv),
    crypto_x25519_agree: (priv) => new Uint8Array(priv),
    // Deterministic fake HKDF: first 32 B of the IKM XOR the salt. The
    // salt is a fresh draw per call, so every derivation is distinct from
    // its IKM — a pass-through stub made `deriveOwnDataKek` return the CRK
    // itself (the constant-fill hazard). A zero salt degenerates to the
    // identity, which keeps the pinned `deriveRootKekWrapKek` expectation
    // byte-identical.
    crypto_hkdf_sha256: (salt, ikm) => {
      const out = new Uint8Array(ikm.slice(0, 32));
      for (let i = 0; i < out.length; i += 1) out[i] ^= salt[i];
      return out;
    },
    crypto_aead_seal: (key, nonce, plaintext, aad) => {
      calls.seals.push({
        key: new Uint8Array(key),
        nonce: new Uint8Array(nonce),
        plaintext: new Uint8Array(plaintext),
        aad: new Uint8Array(aad),
      });
      // Deterministic fake: plaintext || 16 zero tag bytes (shape only).
      const out = new Uint8Array(plaintext.length + 16);
      out.set(plaintext, 0);
      return out;
    },
    crypto_aead_open: (_k, _n, ct) =>
      new Uint8Array(ct.slice(0, ct.length - 16)),
  };
  return {
    random32: () => pkg.crypto_random_32(),
    x25519PublicFromPrivate: (p) => pkg.crypto_x25519_public_from_private(p),
    x25519Agree: (a, b) => pkg.crypto_x25519_agree(a, b),
    hkdfSha256: (s, i, n) => pkg.crypto_hkdf_sha256(s, i, n),
    aeadSeal: (k, n, p, a) => pkg.crypto_aead_seal(k, n, p, a),
    aeadOpen: (k, n, c, a) => pkg.crypto_aead_open(k, n, c, a),
  };
}

let backend: CryptoBackend;
let calls: { seals: RecordedSeal[] };

beforeEach(async () => {
  calls = { seals: [] };
  const captured = calls;
  __resetCryptoBackendForTests();
  __resetStagedCrkHandoffForTests();
  __setCryptoWasmImporterForTests(async () => {
    const b = stubBackend(captured);
    return {
      default: async () => undefined,
      crypto_random_32: () => b.random32(),
      crypto_x25519_public_from_private: (p: Uint8Array) =>
        b.x25519PublicFromPrivate(p),
      crypto_x25519_agree: (a: Uint8Array, p: Uint8Array) =>
        b.x25519Agree(a, p),
      crypto_hkdf_sha256: (s: Uint8Array, i: Uint8Array, n: Uint8Array) =>
        b.hkdfSha256(s, i, n),
      crypto_aead_seal: (
        k: Uint8Array,
        n: Uint8Array,
        p: Uint8Array,
        a: Uint8Array,
      ) => b.aeadSeal(k, n, p, a),
      crypto_aead_open: (
        k: Uint8Array,
        n: Uint8Array,
        c: Uint8Array,
        a: Uint8Array,
      ) => b.aeadOpen(k, n, c, a),
    };
  });
  backend = await loadCryptoBackend();
});

afterEach(() => {
  __resetCryptoBackendForTests();
  __resetStagedCrkHandoffForTests();
  __setCryptoWasmImporterForTests(null);
});

describe('LP encoding (TKT-181 P2)', () => {
  it('prefixes u32be length', () => {
    expect(Array.from(lp('ab'))).toEqual([0, 0, 0, 2, 0x61, 0x62]);
    expect(Array.from(lp(new Uint8Array(0)))).toEqual([0, 0, 0, 0]);
  });

  it('utf8Bytes encodes multi-byte sequences (no TextEncoder dep)', () => {
    expect(Array.from(utf8Bytes('é'))).toEqual([0xc3, 0xa9]);
    expect(Array.from(utf8Bytes('𝄞'))).toEqual([0xf0, 0x9d, 0x84, 0x9e]);
  });
});

describe('registry builders', () => {
  it('buildWrapKid follows tenant/{tid}/kek/{purpose}/v1', () => {
    expect(buildWrapKid('t_9f3k', 'identity')).toBe(
      'tenant/t_9f3k/kek/identity/v1',
    );
  });

  it('identity AAD pins field order (row 5)', () => {
    const { wrapKid, aad } = buildIdentityWrapAad('t_9f3k', 'sub-test-01');
    expect(wrapKid).toBe('tenant/t_9f3k/kek/identity/v1');
    // Rebuilt inline from primitives: order is the assertion.
    const parts = [
      lp(wrapKid),
      lp(IDENTITY_WRAP_PURPOSE),
      lp('v1'),
      lp('t_9f3k'),
      lp('sub-test-01'),
    ];
    const total = parts.reduce((n, p) => n + p.length, 0);
    const manual = new Uint8Array(total);
    let off = 0;
    for (const p of parts) {
      manual.set(p, off);
      off += p.length;
    }
    expect(aad).toEqual(manual);
  });

  it('CRK-wrap AAD refuses the row-5 token and empty/bad purposes', () => {
    expect(() =>
      buildCrkWrapAad('t_9f3k', 'sub', IDENTITY_WRAP_PURPOSE),
    ).toThrow('crk: invalid wrap purpose');
    expect(() => buildCrkWrapAad('t_9f3k', 'sub', '')).toThrow(
      'crk: invalid wrap purpose',
    );
    expect(() => buildCrkWrapAad('t_9f3k', 'sub', 'Bad Purpose!')).toThrow(
      'crk: invalid wrap purpose',
    );
  });

  it('CRK-wrap kid and AAD come from the caller token, never the row-5 label', () => {
    const { wrapKid, aad } = buildCrkWrapAad(
      't_9f3k',
      'sub-test-01',
      'test-only-crkwrap',
    );
    // §6: wrap_kid names the WRAPPING key. Row 5's `identity` segment labels
    // the KEK_identity wrap (wrapping key rootKEK); the wrapped_crk wrap is
    // under KEK_identity and must not share that label or the client cannot
    // select the derivation (§6) / bump the version (TKT-181 P5 REUSE).
    expect(wrapKid).toBe('tenant/t_9f3k/kek/test-only-crkwrap/v1');
    expect(wrapKid).not.toBe(
      buildIdentityWrapAad('t_9f3k', 'sub-test-01').wrapKid,
    );
    // Field order still §6: wrap_kid || purpose || version || tenant || sub.
    const parts = [
      lp(wrapKid),
      lp('test-only-crkwrap'),
      lp('v1'),
      lp('t_9f3k'),
      lp('sub-test-01'),
    ];
    const total = parts.reduce((n, p) => n + p.length, 0);
    const manual = new Uint8Array(total);
    let off = 0;
    for (const p of parts) {
      manual.set(p, off);
      off += p.length;
    }
    expect(aad).toEqual(manual);
  });

  it('sortPubs orders lexicographically, rejects bad lengths', () => {
    const a = new Uint8Array(32).fill(0x02);
    const b = new Uint8Array(32).fill(0x01);
    const [p0, p1] = sortPubs(a, b);
    expect(p0).toEqual(b);
    expect(p1).toEqual(a);
    expect(() => sortPubs(new Uint8Array(31), b)).toThrow(
      'crk: invalid key material',
    );
  });
});

describe('R5a rootKEK wrap builders (parent decision log line 251)', () => {
  it('label and purpose are pinned exactly', () => {
    expect(LABEL_ROOTKEK_WRAP_KEK).toBe('csprng-rootkek-wrap-kek-v1');
    expect(ROOTKEK_WRAP_PURPOSE).toBe('rootkek-wrap');
  });

  it('buildRootKekWrapKekInfo encodes LP(label) || LP(tenant) || LP(sub)', () => {
    const info = buildRootKekWrapKekInfo('t_9f3k', 'sub-test-01');
    const parts = [lp(LABEL_ROOTKEK_WRAP_KEK), lp('t_9f3k'), lp('sub-test-01')];
    const total = parts.reduce((n, p) => n + p.length, 0);
    const manual = new Uint8Array(total);
    let off = 0;
    for (const p of parts) {
      manual.set(p, off);
      off += p.length;
    }
    expect(info).toEqual(manual);
    // 4+26 (label) + 4+6 (tenant) + 4+11 (sub) = 55
    expect(info.length).toBe(55);
  });

  it('buildRootKekWrapAad pins wrap_kid and AAD field order', () => {
    const { wrapKid, aad } = buildRootKekWrapAad('t_9f3k', 'sub-test-01');
    expect(wrapKid).toBe('tenant/t_9f3k/kek/rootkek-wrap/v1');
    const parts = [
      lp(wrapKid),
      lp(ROOTKEK_WRAP_PURPOSE),
      lp('v1'),
      lp('t_9f3k'),
      lp('sub-test-01'),
    ];
    const total = parts.reduce((n, p) => n + p.length, 0);
    const manual = new Uint8Array(total);
    let off = 0;
    for (const p of parts) {
      manual.set(p, off);
      off += p.length;
    }
    expect(aad).toEqual(manual);
  });

  it('rootKEK wrap kid differs from row-5 and row-6 kids', () => {
    const { wrapKid } = buildRootKekWrapAad('t_9f3k', 'sub-test-01');
    expect(wrapKid).not.toBe('tenant/t_9f3k/kek/identity/v1');
    expect(wrapKid).not.toBe('tenant/t_9f3k/kek/wrapped-crk/v1');
  });
});

describe('blocked export→rootKEK gate', () => {
  it('throws a named blocker (never invents a KDF)', () => {
    let err: unknown;
    try {
      deriveRootKekFromOpaqueExport(new Uint8Array(32).fill(7));
    } catch (e) {
      err = e;
    }
    expect(err).toBeInstanceOf(CrkBlockedError);
    const blocked = err as CrkBlockedError;
    expect(blocked.code).toBe('CRK_ROOTKEK_UNPINNED');
    expect(blocked.owner).toMatch('TKT-070');
  });

  it('crkCeremonyBlockers returns empty (R5a pin consumed)', () => {
    // The R5a pin (parent decision log line 251) unblocked the rootKEK
    // wrapping-key derivation. The export→rootKEK step is still UNPINNED
    // (TKT-070 / ADR-017), but the ceremony now takes rootKEK as a
    // parameter — the caller is responsible for obtaining it.
    expect(crkCeremonyBlockers()).toEqual([]);
  });

  it('post-enrollment hook succeeds with valid inputs (R5a pin consumed)', async () => {
    // The OPAQUE export key is 64 B (RFC 9807 Nn over SHA-512) — the R5a
    // gate at deriveRootKekWrapKek is the single length authority.
    const exportKey = new Uint8Array(64).fill(7);
    const rootKEK = new Uint8Array(32).fill(0xc0);
    const salt = new Uint8Array(32).fill(0x00);
    const result = await runPostEnrollmentCeremony(
      backend,
      exportKey,
      rootKEK,
      { tenantId: 't_9f3k', sub: 'sub-test-01' },
      salt,
    );
    // Four seals since TKT-125u: rootKEK wrap + KEK_identity wrap + CRK
    // wrap + the own-data key wrap under the own-data KEK (registry row 8).
    // The 4th seal is the own-data leg — it derives from the CRK, below
    // `rootKEK`, so the `CRK_ROOTKEK_UNPINNED` stub is never crossed.
    expect(calls.seals).toHaveLength(4);
    expect(result.handoff.wrappedRootKek).toBeDefined();
    expect(isWrappedBlobHandoff(result.handoff.wrappedRootKek)).toBe(true);
    // TKT-125u: the own-data leg's wrap and salt ride the same handoff.
    expect(isWrappedBlobHandoff(result.handoff.wrappedOwnDataKey)).toBe(true);
    expect(result.handoff.ownDataKEKSaltB64).toBeDefined();
  });

  it('rejects a missing export key before consulting any pin', async () => {
    await expect(
      runPostEnrollmentCeremony(
        backend,
        new Uint8Array(0),
        new Uint8Array(32),
        { tenantId: 't_9f3k', sub: 'sub-test-01' },
        new Uint8Array(32),
      ),
    ).rejects.toThrow('crk: invalid exportKey');
    expect(calls.seals).toHaveLength(0);
  });
});

describe('runCrkCeremony (rootKEK down)', () => {
  it('wraps KEK_identity per row 5 and CRK per pinned row 6, stages handoff', async () => {
    const rootKEK = new Uint8Array(32).fill(0xc0);
    const wrappedRootKek = wrapRootKek(
      backend,
      new Uint8Array(32).fill(0xb0),
      rootKEK,
      { tenantId: 't_9f3k', sub: 'sub-test-01' },
    );
    const { handoff, keys } = await runCrkCeremony(
      backend,
      { tenantId: 't_9f3k', sub: 'sub-test-01' },
      rootKEK,
      wrappedRootKek,
    );
    // FOUR seals since TKT-125u: rootKEK wrap (done above) + KEK_identity
    // under rootKEK (row 5) + CRK under KEK_identity (row 6) + the own-data
    // key under the own-data KEK (row 8). Indices 0-2 are unchanged, so
    // every assertion below still reads the same seal it did pre-125u; the
    // 4th seal is the new own-data leg, asserted further down.
    expect(calls.seals).toHaveLength(4);
    const seal = calls.seals[1]; // row 5 seal (index 0 is the rootKEK wrap)
    if (!seal) throw new Error('no seal recorded');
    expect(seal.key).toEqual(rootKEK);
    expect(seal.nonce.length).toBe(12);
    const { aad } = buildIdentityWrapAad('t_9f3k', 'sub-test-01');
    expect(seal.aad).toEqual(aad);
    expect(seal.plaintext).toEqual(keys.kekIdentity);

    const crkSeal = calls.seals[2];
    if (!crkSeal) throw new Error('no CRK seal recorded');
    expect(crkSeal.key).toEqual(keys.kekIdentity);
    expect(crkSeal.plaintext).toEqual(keys.crk);
    expect(crkSeal.nonce.length).toBe(12);
    // Fresh nonce per wrap (ADR-026:116-118): the two wraps never share one.
    expect(Array.from(crkSeal.nonce)).not.toEqual(Array.from(seal.nonce));
    const { wrapKid: crkKid, aad: crkAad } = buildCrkWrapAad(
      't_9f3k',
      'sub-test-01',
      CRK_WRAP_PURPOSE,
    );
    expect(crkKid).toBe('tenant/t_9f3k/kek/wrapped-crk/v1');
    expect(crkSeal.aad).toEqual(crkAad);
    // Cross-construction negative: row-6 bytes can never alias row 5.
    expect(crkSeal.aad).not.toEqual(aad);
    expect(crkKid).not.toBe(
      buildIdentityWrapAad('t_9f3k', 'sub-test-01').wrapKid,
    );

    // TKT-125u: the 4th seal is the own-data leg (registry row 8). Its key
    // is the own-data KEK — derived from the CRK, so it is NEITHER
    // `rootKEK` nor `kekIdentity`, which is the structural proof that the
    // derivation consumed the CRK (S5.1) rather than either of them.
    const ownDataSeal = calls.seals[3];
    if (!ownDataSeal) throw new Error('no own-data seal recorded');
    expect(ownDataSeal.key).not.toEqual(rootKEK);
    expect(ownDataSeal.key).not.toEqual(keys.kekIdentity);
    expect(ownDataSeal.key).not.toEqual(keys.crk);
    expect(ownDataSeal.key.length).toBe(32);
    expect(ownDataSeal.nonce.length).toBe(12);
    // A fresh nonce for the 4th wrap too.
    expect(Array.from(ownDataSeal.nonce)).not.toEqual(
      Array.from(crkSeal.nonce),
    );
    const { wrapKid: ownDataKid, aad: ownDataAad } = buildOwnDataWrapAad(
      't_9f3k',
      'sub-test-01',
    );
    expect(ownDataSeal.aad).toEqual(ownDataAad);
    expect(ownDataKid).toBe('tenant/t_9f3k/kek/wrapped-own-data-key/v1');
    // Cross-construction negative: row-8 bytes never alias rows 5 or 6.
    expect(ownDataSeal.aad).not.toEqual(aad);
    expect(ownDataSeal.aad).not.toEqual(crkAad);

    expect(handoff.tenantId).toBe('t_9f3k');
    expect(handoff.sub).toBe('sub-test-01');
    expect(isWrappedBlobHandoff(handoff.wrappedKekIdentity)).toBe(true);
    const blob = handoff.wrappedKekIdentity;
    if (!isWrappedBlobHandoff(blob)) throw new Error('unreachable');
    expect(blob.alg).toBe('AES-256-GCM');
    expect(blob.version).toBe(1);
    expect(blob.wrapKid).toBe('tenant/t_9f3k/kek/identity/v1');
    expect(base64ToBytes(blob.nonceB64).length).toBe(12);
    expect(base64ToBytes(blob.ctB64).length).toBe(32 + 16);
    // The row-6 slot stages real bytes; the rootKEK slot carries the
    // R5a-pinned wrap.
    expect(isWrappedBlobHandoff(handoff.wrappedCrk)).toBe(true);
    const crkBlob = handoff.wrappedCrk;
    if (!isWrappedBlobHandoff(crkBlob)) throw new Error('unreachable');
    expect(crkBlob.alg).toBe('AES-256-GCM');
    expect(crkBlob.version).toBe(1);
    expect(crkBlob.wrapKid).toBe('tenant/t_9f3k/kek/wrapped-crk/v1');
    expect(base64ToBytes(crkBlob.nonceB64).length).toBe(12);
    expect(base64ToBytes(crkBlob.ctB64).length).toBe(32 + 16);
    expect(isWrappedBlobHandoff(handoff.wrappedRootKek)).toBe(true);
    const rootKekBlob = handoff.wrappedRootKek;
    if (!isWrappedBlobHandoff(rootKekBlob)) throw new Error('unreachable');
    expect(rootKekBlob.alg).toBe('AES-256-GCM');
    expect(rootKekBlob.version).toBe(1);
    expect(rootKekBlob.wrapKid).toBe('tenant/t_9f3k/kek/rootkek-wrap/v1');
    expect(base64ToBytes(rootKekBlob.nonceB64).length).toBe(12);
    expect(base64ToBytes(rootKekBlob.ctB64).length).toBe(32 + 16);
    // Staged for TKT-141 S2 (no network).
    expect(takeStagedCrkHandoff()).toEqual(handoff);
    // Plaintext keys stay 32B in-memory handles, distinct per run.
    expect(keys.crk.length).toBe(32);
    expect(keys.kekIdentity.length).toBe(32);
    expect(keys.crk).not.toEqual(keys.kekIdentity);
  });

  it('rejects bad inputs with generic errors (no key material echoed)', async () => {
    const wrappedRootKek = wrapRootKek(
      backend,
      new Uint8Array(32).fill(0xb0),
      new Uint8Array(32).fill(0xc0),
      { tenantId: 't_9f3k', sub: 'sub-test-01' },
    );
    await expect(
      runCrkCeremony(
        backend,
        { tenantId: 't_9f3k', sub: 'sub-test-01' },
        new Uint8Array(31),
        wrappedRootKek,
      ),
    ).rejects.toThrow('crk: invalid rootKEK');
    await expect(
      runCrkCeremony(
        backend,
        { tenantId: '', sub: 'sub-test-01' },
        new Uint8Array(32),
        wrappedRootKek,
      ),
    ).rejects.toThrow('crk: invalid ceremony context');
    expect(calls.seals).toHaveLength(1); // only the wrapRootKek call
  });
});

describe('wrapRootKek (R5a mechanism)', () => {
  it('seals under the derived wrapping key with pinned AAD', () => {
    const wrappingKey = new Uint8Array(32).fill(0xb0);
    const rootKEK = new Uint8Array(32).fill(0xc0);
    const blob = wrapRootKek(backend, wrappingKey, rootKEK, {
      tenantId: 't_9f3k',
      sub: 'sub-test-01',
    });
    expect(blob.wrapKid).toBe('tenant/t_9f3k/kek/rootkek-wrap/v1');
    expect(calls.seals).toHaveLength(1);
    const seal = calls.seals[0];
    if (!seal) throw new Error('no seal recorded');
    expect(seal.key).toEqual(wrappingKey);
    expect(seal.plaintext).toEqual(rootKEK);
    const { aad } = buildRootKekWrapAad('t_9f3k', 'sub-test-01');
    expect(seal.aad).toEqual(aad);
  });

  it('uses a fresh 96-bit nonce per wrap', () => {
    const wrappingKey = new Uint8Array(32).fill(0xb0);
    const rootKEK = new Uint8Array(32).fill(0xc0);
    const ctx = { tenantId: 't_9f3k', sub: 'sub-test-01' };
    const blob1 = wrapRootKek(backend, wrappingKey, rootKEK, ctx);
    const blob2 = wrapRootKek(backend, wrappingKey, rootKEK, ctx);
    const nonce1 = base64ToBytes(blob1.nonceB64);
    const nonce2 = base64ToBytes(blob2.nonceB64);
    expect(nonce1.length).toBe(12);
    expect(nonce2.length).toBe(12);
    expect(Array.from(nonce1)).not.toEqual(Array.from(nonce2));
  });

  it('rejects a non-12B nonce before sealing', () => {
    const wrappingKey = new Uint8Array(32).fill(0xb0);
    const rootKEK = new Uint8Array(32).fill(0xc0);
    expect(() =>
      wrapRootKek(
        backend,
        wrappingKey,
        rootKEK,
        { tenantId: 't_9f3k', sub: 'sub-test-01' },
        new Uint8Array(8),
      ),
    ).toThrow('crk: invalid key material');
    expect(calls.seals).toHaveLength(0);
  });
});

describe('deriveRootKekWrapKek (R5a mechanism)', () => {
  it('derives via HKDF-SHA256 with pinned info', () => {
    const exportKey = new Uint8Array(64).fill(0x0b);
    const salt = new Uint8Array(32).fill(0x00);
    const out = deriveRootKekWrapKek(
      backend,
      exportKey,
      salt,
      't_9f3k',
      'sub-test-01',
    );
    // The stub returns ikm.slice(0, 32), so the output is the first 32 B
    // of the (64 B) export key.
    expect(out).toEqual(exportKey.slice(0, 32));
  });

  it('rejects bad export key or salt', () => {
    expect(() =>
      deriveRootKekWrapKek(
        backend,
        new Uint8Array(31),
        new Uint8Array(32),
        't_9f3k',
        'sub-test-01',
      ),
    ).toThrow('crk: invalid exportKey');
    // A real 64 B export key with a bad salt reaches the salt gate — proof
    // the two gates are independent and 64 B is the accepted length.
    expect(() =>
      deriveRootKekWrapKek(
        backend,
        new Uint8Array(64),
        new Uint8Array(31),
        't_9f3k',
        'sub-test-01',
      ),
    ).toThrow('crk: invalid rootKEK_wrap_salt');
  });

  it('rejects a 32-byte export key (64 B is the only accepted length)', () => {
    expect(() =>
      deriveRootKekWrapKek(
        backend,
        new Uint8Array(32).fill(0x0b),
        new Uint8Array(32),
        't_9f3k',
        'sub-test-01',
      ),
    ).toThrow('crk: invalid exportKey');
  });
});

describe('wrapCrkUnderKekIdentity (mechanism, explicit purpose)', () => {
  it('seals under KEK_identity with caller-supplied test-only purpose', () => {
    const kek = new Uint8Array(32).fill(0x01);
    const crk = new Uint8Array(32).fill(0x02);
    const blob = wrapCrkUnderKekIdentity(
      backend,
      kek,
      crk,
      { tenantId: 't_9f3k', sub: 'sub-test-01' },
      'test-only-crkwrap',
      new Uint8Array(12).fill(0xe0),
    );
    // The blob's kid is derived from the caller's token, so it can never
    // collide with the row-5 KEK_identity-wrap kid.
    expect(blob.wrapKid).toBe('tenant/t_9f3k/kek/test-only-crkwrap/v1');
    expect(blob.wrapKid).not.toBe(
      buildIdentityWrapAad('t_9f3k', 'sub-test-01').wrapKid,
    );
    expect(calls.seals).toHaveLength(1);
    const seal = calls.seals[0];
    if (!seal) throw new Error('no seal recorded');
    expect(seal.key).toEqual(kek);
    expect(seal.plaintext).toEqual(crk);
    const { aad } = buildCrkWrapAad(
      't_9f3k',
      'sub-test-01',
      'test-only-crkwrap',
    );
    expect(seal.aad).toEqual(aad);
  });

  it('defaults to the pinned wrapped-crk token (TKT-204 row 6)', () => {
    expect(CRK_WRAP_PURPOSE).toBe('wrapped-crk');
    const kek = new Uint8Array(32).fill(0x01);
    const crk = new Uint8Array(32).fill(0x02);
    const ctx = { tenantId: 't_9f3k', sub: 'sub-test-01' };
    // Omitted purpose pins the kid and the AAD to the accepted token.
    const blob = wrapCrkUnderKekIdentity(backend, kek, crk, ctx);
    expect(blob.wrapKid).toBe('tenant/t_9f3k/kek/wrapped-crk/v1');
    const { aad } = buildCrkWrapAad('t_9f3k', 'sub-test-01', CRK_WRAP_PURPOSE);
    const seal = calls.seals[0];
    if (!seal) throw new Error('no seal recorded');
    expect(seal.aad).toEqual(aad);
    // N2 cross-construction negatives: the pinned row-6 bytes differ from
    // row 5 in both differing fields for every (tid, sub), so no
    // verify-across-rows and no slot transplant; the row-5 token stays
    // refused even with the default in place.
    const row5 = buildIdentityWrapAad('t_9f3k', 'sub-test-01');
    expect(aad).not.toEqual(row5.aad);
    expect(blob.wrapKid).not.toBe(row5.wrapKid);
    expect(() =>
      wrapCrkUnderKekIdentity(backend, kek, crk, ctx, IDENTITY_WRAP_PURPOSE),
    ).toThrow('crk: invalid wrap purpose');
    expect(() =>
      buildCrkWrapAad('t_9f3k', 'sub-test-01', 'wrapped-crk'),
    ).not.toThrow();
  });

  it('rejects a non-12B nonce and a bad purpose before sealing', () => {
    const kek = new Uint8Array(32).fill(0x01);
    const crk = new Uint8Array(32).fill(0x02);
    const ctx = { tenantId: 't_9f3k', sub: 'sub-test-01' };
    expect(() =>
      wrapCrkUnderKekIdentity(
        backend,
        kek,
        crk,
        ctx,
        'test-only-crkwrap',
        new Uint8Array(8),
      ),
    ).toThrow('crk: invalid key material');
    expect(() =>
      wrapCrkUnderKekIdentity(backend, kek, crk, ctx, IDENTITY_WRAP_PURPOSE),
    ).toThrow('crk: invalid wrap purpose');
    expect(calls.seals).toHaveLength(0);
  });
});

describe('freshNonce12 (P1 CSPRNG, 96-bit per wrap)', () => {
  it('truncates 32 fresh CSPRNG bytes to 12 and never repeats', () => {
    const n1 = freshNonce12(backend);
    const n2 = freshNonce12(backend);
    expect(n1).toBeInstanceOf(Uint8Array);
    expect(n1.length).toBe(12);
    expect(Array.from(n1)).not.toEqual(Array.from(n2));
  });

  it('fails closed when the RNG does not deliver 32 fresh bytes', () => {
    expect(() => freshNonce12({ random32: () => new Uint8Array(8) })).toThrow(
      'crk: invalid key material',
    );
    expect(() =>
      freshNonce12({ random32: () => 'not-bytes' as unknown as Uint8Array }),
    ).toThrow('crk: invalid key material');
  });
});

describe('base64 helpers', () => {
  it('round-trips bytes, rejects malformed input generically', () => {
    const bytes = utf8Bytes('crk-handoff-probe');
    expect(base64ToBytes(bytesToBase64(bytes))).toEqual(bytes);
    expect(() => base64ToBytes('!!!not-base64!!!')).toThrow(
      'crk: invalid key material',
    );
  });

  it('key-material decoder takes the OPAQUE boundary (url-safe, unpadded)', () => {
    const bytes = new Uint8Array(32).fill(0xfb);
    const standard = bytesToBase64(bytes); // 44 chars, padded
    const urlSafe = standard.replace(/\+/g, '-').replace(/\//g, '_');
    expect(urlSafe).toHaveLength(44);
    expect(keyMaterialBase64ToBytes(standard)).toEqual(bytes);
    // URL-safe alphabet and a stripped '=' pad must both decode, or the
    // post-enrollment hook would defer forever on a well-formed key.
    expect(keyMaterialBase64ToBytes(urlSafe)).toEqual(bytes);
    expect(keyMaterialBase64ToBytes(urlSafe.replace(/=+$/, ''))).toEqual(bytes);
    // 4n+1 is not producible from any byte string.
    expect(() => keyMaterialBase64ToBytes('AAAAA')).toThrow(
      'crk: invalid key material',
    );
    expect(() => keyMaterialBase64ToBytes('!!!')).toThrow(
      'crk: invalid key material',
    );
    expect(() => keyMaterialBase64ToBytes('')).toThrow(
      'crk: invalid key material',
    );
  });
});
