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
  buildWrapKid,
  crkCeremonyBlockers,
  CrkBlockedError,
  deriveRootKekFromOpaqueExport,
  freshNonce12,
  CRK_WRAP_PURPOSE,
  IDENTITY_WRAP_PURPOSE,
  keyMaterialBase64ToBytes,
  lp,
  runCrkCeremony,
  runPostEnrollmentCeremony,
  sortPubs,
  utf8Bytes,
  wrapCrkUnderKekIdentity,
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
      const out = new Uint8Array(32).fill(counter & 0xff);
      out[0] = counter & 0xff;
      return out;
    },
    crypto_x25519_public_from_private: (priv) => new Uint8Array(priv),
    crypto_x25519_agree: (priv) => new Uint8Array(priv),
    crypto_hkdf_sha256: (_s, ikm) => new Uint8Array(ikm.slice(0, 32)),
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

  it('post-enrollment hook defers with ZERO seal calls (no partial writes)', async () => {
    let err: unknown;
    try {
      await runPostEnrollmentCeremony(backend, new Uint8Array(32).fill(7), {
        tenantId: 't_9f3k',
        sub: 'sub-test-01',
      });
    } catch (e) {
      err = e;
    }
    expect(err).toBeInstanceOf(CrkBlockedError);
    // Still fail-closed on the rootKEK leg: the wrap-purpose pin (TKT-204)
    // must not move the hook past the remaining blocker.
    expect((err as CrkBlockedError).code).toBe('CRK_ROOTKEK_UNPINNED');
    expect(calls.seals).toHaveLength(0);
    expect(takeStagedCrkHandoff()).toBeNull();
  });

  it('names EVERY unpinned step so the hook fails closed on all of them', () => {
    // One pin gates the production hook. The wrap-purpose entry was deleted
    // by TKT-225 when TKT-204 landed; the rootKEK entry stays until its own
    // pin lands (each pin deletes its own entry). Enumerating the full list
    // (rather than checking only the first) is what stops a half-pinned
    // state from minting a key the ceremony could neither wrap nor recover.
    expect(crkCeremonyBlockers().map((b) => b.code)).toEqual([
      'CRK_ROOTKEK_UNPINNED',
    ]);
    // The exact-list assertion above IS the wrap-purpose absence assertion:
    // re-adding the deleted wrap-purpose entry fails it, and naming the
    // stale code here would break AC2's no-marker rg bar.
    for (const b of crkCeremonyBlockers()) {
      expect(b).toBeInstanceOf(CrkBlockedError);
      expect(b.owner.length).toBeGreaterThan(0);
      expect(b.via.length).toBeGreaterThan(0);
    }
  });

  it('rejects a missing export key before consulting any pin', async () => {
    await expect(
      runPostEnrollmentCeremony(backend, new Uint8Array(0), {
        tenantId: 't_9f3k',
        sub: 'sub-test-01',
      }),
    ).rejects.toThrow('crk: invalid exportKey');
    expect(calls.seals).toHaveLength(0);
  });
});

describe('runCrkCeremony (rootKEK down)', () => {
  it('wraps KEK_identity per row 5 and CRK per pinned row 6, stages handoff', async () => {
    const rootKEK = new Uint8Array(32).fill(0xc0);
    const { handoff, keys } = await runCrkCeremony(
      backend,
      { tenantId: 't_9f3k', sub: 'sub-test-01' },
      rootKEK,
    );
    // Two seals: KEK_identity under rootKEK (row 5), then CRK under
    // KEK_identity (row 6, pinned `wrapped-crk` token, own fresh nonce).
    expect(calls.seals).toHaveLength(2);
    const seal = calls.seals[0];
    if (!seal) throw new Error('no seal recorded');
    expect(seal.key).toEqual(rootKEK);
    expect(seal.nonce.length).toBe(12);
    const { aad } = buildIdentityWrapAad('t_9f3k', 'sub-test-01');
    expect(seal.aad).toEqual(aad);
    expect(seal.plaintext).toEqual(keys.kekIdentity);

    const crkSeal = calls.seals[1];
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
    // The row-6 slot now stages real bytes; only the rootKEK slot stages
    // a marker (its pin is still unpinned, owners TKT-070 / ADR-017).
    expect(isWrappedBlobHandoff(handoff.wrappedCrk)).toBe(true);
    const crkBlob = handoff.wrappedCrk;
    if (!isWrappedBlobHandoff(crkBlob)) throw new Error('unreachable');
    expect(crkBlob.alg).toBe('AES-256-GCM');
    expect(crkBlob.version).toBe(1);
    expect(crkBlob.wrapKid).toBe('tenant/t_9f3k/kek/wrapped-crk/v1');
    expect(base64ToBytes(crkBlob.nonceB64).length).toBe(12);
    expect(base64ToBytes(crkBlob.ctB64).length).toBe(32 + 16);
    expect(handoff.wrappedRootKek).toMatchObject({ status: 'pending-pin' });
    // Staged for TKT-141 S2 (no network).
    expect(takeStagedCrkHandoff()).toEqual(handoff);
    // Plaintext keys stay 32B in-memory handles, distinct per run.
    expect(keys.crk.length).toBe(32);
    expect(keys.kekIdentity.length).toBe(32);
    expect(keys.crk).not.toEqual(keys.kekIdentity);
  });

  it('rejects bad inputs with generic errors (no key material echoed)', async () => {
    await expect(
      runCrkCeremony(
        backend,
        { tenantId: 't_9f3k', sub: 'sub-test-01' },
        new Uint8Array(31),
      ),
    ).rejects.toThrow('crk: invalid rootKEK');
    await expect(
      runCrkCeremony(
        backend,
        { tenantId: '', sub: 'sub-test-01' },
        new Uint8Array(32),
      ),
    ).rejects.toThrow('crk: invalid ceremony context');
    expect(calls.seals).toHaveLength(0);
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
