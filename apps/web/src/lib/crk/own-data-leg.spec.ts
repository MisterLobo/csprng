/**
 * TKT-125u — own-data leg: S5.1 derivation + S5.2 wrap (registry row 8),
 * through the REAL WASM backend, plus the key-material discipline and the
 * fail-closed guards.
 *
 * WHY this file and not the vectors spec: `wasm-crypto.vectors.spec.ts`
 * carries the R5/W3 bytes as raw `backend.hkdfSha256` / `backend.aeadSeal`
 * calls with a local info encoder, because at the time it was written no
 * builder owned the S5.1/S5.2 shape (its own comment says so at
 * `:487-491`). TKT-125u lands those builders, so the byte-equality bar
 * moves here: the SAME pinned bytes must come out of `deriveOwnDataKek`
 * and `wrapOwnDataKey` — the production entry points — rather than out of
 * a test-local re-implementation. A spec that only proved the raw backend
 * would leave the builders' LP field order unproven.
 *
 * The vector values are REUSED, never re-derived or transcribed: R5's OKM
 * and W3's CT+tag are the generator-produced constants from TKT-226
 * (`wasm-crypto.vectors.spec.ts:479-485`), produced by node:crypto and
 * cross-checked byte-exact against Go stdlib. Nothing here invents a new
 * vector.
 *
 * All inputs are fixed constants — never production keys.
 *
 * Cases (ticket ACs 2, 3, 8, 9):
 *  - R5: `deriveOwnDataKek` over R5's inputs returns the R5 OKM byte-equal
 *    through the real WASM backend (AC2).
 *  - W3: `wrapOwnDataKey` over W3's inputs returns the W3 CT+tag
 *    byte-equal, with the 100 B AAD and the pinned `wrap_kid` (AC3).
 *  - Guards: the derivation label never enters a `kid`; the wrap token
 *    appears only in the `{purpose}` segment and the AAD purpose field;
 *    `CRK_ROOTKEK_UNPINNED` still throws (AC9a-c).
 *  - Discipline: the plaintext KEK and the plaintext own-data key appear
 *    nowhere in what the birth stages or the store posts (AC8b-c).
 *  - Re-birth: `hasStoredBlobs` reads crk+rootkek only (AC10) — pinned in
 *    `post-join-ceremony.spec.ts`, cross-referenced here.
 */
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import {
  __resetCryptoBackendForTests,
  __setCryptoWasmImporterForTests,
  loadCryptoBackend,
  type CryptoBackend,
} from './wasm-crypto';
import {
  buildOwnDataKekInfo,
  buildOwnDataWrapAad,
  buildOwnDataWrapKid,
  buildWrapKid,
  crkCeremonyBlockers,
  CrkBlockedError,
  deriveOwnDataKek,
  deriveRootKekFromOpaqueExport,
  freshOwnDataKey,
  freshOwnDataKekSalt,
  LABEL_OWN_DATA_KEK,
  lp,
  OWN_DATA_WRAP_PURPOSE,
  runOwnDataLeg,
  runPostEnrollmentCeremony,
  unwrapOwnDataKey,
  wrapOwnDataKey,
  type CrkCeremonyContext,
} from './ceremony';
import {
  __resetStagedCrkHandoffForTests,
  isWrappedBlobHandoff,
  takeStagedCrkHandoff,
  type WrappedBlobHandoff,
} from './handoff';
import { TextDecoder as NodeTextDecoder } from 'util';

// The wasm-bindgen `--target nodejs` glue uses `TextDecoder` at require
// time; this jsdom version has no such global. Test-only polyfill from
// Node's `util` (never ships to the browser).
const testGlobals = globalThis as unknown as Record<string, unknown>;
if (!testGlobals.TextDecoder) {
  testGlobals.TextDecoder = NodeTextDecoder;
}

// Test-only load of the gitignored `--target nodejs` build output (the
// same artifact class `next.config.js` aliases for the browser).
// eslint-disable-next-line @nx/enforce-module-boundaries
const nodePkg = require('../../../../parser/pkg-crypto-node/parser.js');

function hex(s: string): Uint8Array {
  const clean = s.replace(/\s+/g, '');
  const out = new Uint8Array(clean.length / 2);
  for (let i = 0; i < out.length; i++) {
    out[i] = parseInt(clean.slice(2 * i, 2 * i + 2), 16);
  }
  return out;
}

function hexStr(b: Uint8Array): string {
  return Array.from(b)
    .map((x) => x.toString(16).padStart(2, '0'))
    .join('');
}

/** TKT-125:221 `seq` reading — a run starting at `from`, not a repeat. */
function seqBytes(from: number, n: number): Uint8Array {
  const out = new Uint8Array(n);
  for (let i = 0; i < n; i++) out[i] = (from + i) & 0xff;
  return out;
}

/** Standard-alphabet base64 over raw bytes (isomorphic, no Buffer). */
function toB64(bytes: Uint8Array): string {
  const ALPHABET =
    'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';
  let s = '';
  for (let i = 0; i < bytes.length; i += 3) {
    const b0 = bytes[i] ?? 0;
    const b1 = i + 1 < bytes.length ? (bytes[i + 1] ?? 0) : 0;
    const b2 = i + 2 < bytes.length ? (bytes[i + 2] ?? 0) : 0;
    const n = (b0 << 16) | (b1 << 8) | b2;
    s += ALPHABET[(n >> 18) & 63];
    s += ALPHABET[(n >> 12) & 63];
    s += i + 1 < bytes.length ? ALPHABET[(n >> 6) & 63] : '=';
    s += i + 2 < bytes.length ? ALPHABET[n & 63] : '=';
  }
  return s;
}

/**
 * Independent LP re-encode of the OWN-DATA info, built by CONCATENATING
 * `ceremony.ts`'s own `lp` output rather than re-implementing the prefix.
 *
 * This is deliberate. `booking-leg.spec.ts:329-346` pins an invariant that
 * exactly ONE length-prefix implementation exists in `apps/web/src/lib` —
 * `ceremony.ts`'s `lp()`. The TKT-226 vectors spec honours it by delegating
 * every `concatLp` to `lp` (`wasm-crypto.vectors.spec.ts:250-260`), and so
 * does this one: the independence comes from the FIELD ORDER and the
 * per-field LENGTH assertions read off the AAD headers below, not from a
 * second encoder. A second encoder would fail the invariant, not strengthen
 * the proof.
 */
function concatLp(...fields: string[]): Uint8Array {
  const parts = fields.map((f) => lp(f));
  const total = parts.reduce((n, p) => n + p.length, 0);
  const out = new Uint8Array(total);
  let off = 0;
  for (const p of parts) {
    out.set(p, off);
    off += p.length;
  }
  return out;
}

/** The pinned TKT-226 vector constants, reused verbatim. */
const R5_OKM =
  '7ef7677466f83ecd6520ab34e7cc2d209b1ac0fa8985a8514d5d2d861a5c3682';
const R5_INFO_HEX =
  '00000016637370726e672d6f776e2d646174612d6b656b2d763100000006745f3966336b0000000b7375622d746573742d3031';
const W3_CT =
  '24066a05e50fc7948c3a4a49902d11ac29430cdbbec6e91e5500590d1922f29adc78ac889ac990d6f69bd2038b2e1ac7';

const CTX: CrkCeremonyContext = { tenantId: 't_9f3k', sub: 'sub-test-01' };

let backend: CryptoBackend;

beforeAll(async () => {
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(async () => ({
    ...nodePkg,
    default: async () => undefined,
  }));
  backend = await loadCryptoBackend();
});

afterAll(() => {
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(null);
});

/* ------------------------------------------------------------------ */
/* AC2 — R5 through deriveOwnDataKek                                   */
/* ------------------------------------------------------------------ */

describe('deriveOwnDataKek (S5.1, AC2 — R5 byte-equal via the REAL WASM backend)', () => {
  it('returns the R5 OKM byte-equal for R5 inputs (IKM seq(0x90,32), salt seq(0x80,32))', () => {
    const out = deriveOwnDataKek(backend, {
      crk: seqBytes(0x90, 32),
      salt: seqBytes(0x80, 32),
      tenantId: CTX.tenantId,
      sub: CTX.sub,
    });
    expect(hexStr(out)).toBe(R5_OKM);
    expect(out.length).toBe(32);
  });

  it('info is 51 B and matches the generator encoding byte-for-byte', () => {
    const info = buildOwnDataKekInfo(CTX.tenantId, CTX.sub);
    expect(info.length).toBe(51);
    expect(hexStr(info)).toBe(R5_INFO_HEX);
    // Independent re-encode agrees with the builder's own output.
    expect(concatLp(LABEL_OWN_DATA_KEK, CTX.tenantId, CTX.sub)).toEqual(info);
  });

  it('the derivation consumes the CRK, never a different IKM — same salt/info under a swapped IKM differs', () => {
    const crk = seqBytes(0x90, 32);
    const notCrk = seqBytes(0x91, 32);
    const fromCrk = deriveOwnDataKek(backend, {
      crk,
      salt: seqBytes(0x80, 32),
      tenantId: CTX.tenantId,
      sub: CTX.sub,
    });
    const fromOther = deriveOwnDataKek(backend, {
      crk: notCrk,
      salt: seqBytes(0x80, 32),
      tenantId: CTX.tenantId,
      sub: CTX.sub,
    });
    expect(hexStr(fromCrk)).toBe(R5_OKM);
    expect(hexStr(fromOther)).not.toBe(R5_OKM);
  });

  it('cross-label negatives: srkKEK and provider info under the same IKM+salt differ, and R5 differs from R1', () => {
    const ikm = seqBytes(0x90, 32);
    const salt = seqBytes(0x80, 32);
    const own = deriveOwnDataKek(backend, {
      crk: ikm,
      salt,
      tenantId: CTX.tenantId,
      sub: CTX.sub,
    });
    const srk = backend.hkdfSha256(
      salt,
      ikm,
      concatLp('csprng-srk-kek-v1', CTX.tenantId, CTX.sub, 'sess-01'),
    );
    const provider = backend.hkdfSha256(
      salt,
      ikm,
      concatLp('csprng-provider-kek-v1', CTX.tenantId, CTX.sub),
    );
    expect(hexStr(own)).toBe(R5_OKM);
    expect(hexStr(own)).not.toBe(hexStr(srk));
    expect(hexStr(own)).not.toBe(hexStr(provider));
    // R1's pinned output (different label AND different salt) cannot alias.
    expect(hexStr(own)).not.toBe(
      '85f6a2e78ae8ee367055f0564a746e382619e2cf31b68e72ec3e8db80079af5d',
    );
  });

  it('a fresh salt changes the OKM — the salt is load-bearing, not decorative', () => {
    const a = deriveOwnDataKek(backend, {
      crk: seqBytes(0x90, 32),
      salt: seqBytes(0x80, 32),
      tenantId: CTX.tenantId,
      sub: CTX.sub,
    });
    const b = deriveOwnDataKek(backend, {
      crk: seqBytes(0x90, 32),
      salt: seqBytes(0x81, 32),
      tenantId: CTX.tenantId,
      sub: CTX.sub,
    });
    expect(hexStr(a)).toBe(R5_OKM);
    expect(hexStr(b)).not.toBe(R5_OKM);
  });

  it('rejects a non-32B CRK or salt with a generic error, never echoing bytes', () => {
    for (const bad of [new Uint8Array(31), new Uint8Array(33)]) {
      expect(() =>
        deriveOwnDataKek(backend, {
          crk: bad,
          salt: seqBytes(0x80, 32),
          tenantId: CTX.tenantId,
          sub: CTX.sub,
        }),
      ).toThrow('crk: invalid crk');
      expect(() =>
        deriveOwnDataKek(backend, {
          crk: seqBytes(0x90, 32),
          salt: bad,
          tenantId: CTX.tenantId,
          sub: CTX.sub,
        }),
      ).toThrow('crk: invalid ownDataKekSalt');
    }
  });
});

/* ------------------------------------------------------------------ */
/* AC3 — W3 through wrapOwnDataKey                                     */
/* ------------------------------------------------------------------ */

describe('wrapOwnDataKey (S5.2 / registry row 8, AC3 — W3 byte-equal)', () => {
  it('seals W3 inputs to the W3 CT+tag byte-equal', () => {
    const out = wrapOwnDataKey(
      backend,
      {
        ownDataKek: seqBytes(0xd0, 32),
        ownDataKey: seqBytes(0x98, 32),
        tenantId: CTX.tenantId,
        sub: CTX.sub,
      },
      seqBytes(0xc8, 12),
    );
    expect(hexStr(out.ct)).toBe(W3_CT);
    // 32 B plaintext + 16 B GCM tag.
    expect(out.ct.length).toBe(48);
  });

  it('the wrap_kid pins the S5.2 token and differs from every other construction kid', () => {
    expect(buildOwnDataWrapKid(CTX.tenantId)).toBe(
      'tenant/t_9f3k/kek/wrapped-own-data-key/v1',
    );
    expect(buildWrapKid(CTX.tenantId, OWN_DATA_WRAP_PURPOSE)).toBe(
      'tenant/t_9f3k/kek/wrapped-own-data-key/v1',
    );
    expect(OWN_DATA_WRAP_PURPOSE.length).toBe(20);
    expect(buildOwnDataWrapKid(CTX.tenantId).length).toBe(41);
    for (const other of ['identity', 'wrapped-crk', 'rootkek-wrap']) {
      expect(buildWrapKid(CTX.tenantId, other)).not.toBe(
        buildOwnDataWrapKid(CTX.tenantId),
      );
    }
  });

  it('the AAD is 100 B with per-field lengths 41/20/2/6/11 and an independent re-encode agrees', () => {
    const { aad } = buildOwnDataWrapAad(CTX.tenantId, CTX.sub);
    expect(aad.length).toBe(100);
    const reEncoded = concatLp(
      'tenant/t_9f3k/kek/wrapped-own-data-key/v1',
      'wrapped-own-data-key',
      'v1',
      't_9f3k',
      'sub-test-01',
    );
    expect(reEncoded.length).toBe(100);
    expect(reEncoded).toEqual(aad);
    // Per-field lengths, read off the LP headers themselves.
    const lens: number[] = [];
    for (let off = 0; off < aad.length; ) {
      const len = new DataView(aad.buffer, aad.byteOffset).getUint32(
        off,
        false,
      );
      lens.push(len);
      off += 4 + len;
    }
    expect(lens).toEqual([41, 20, 2, 6, 11]);
  });

  it('aeadOpen round-trips the wrapped own-data key back to the plaintext key', () => {
    const wrapped = wrapOwnDataKey(
      backend,
      {
        ownDataKek: seqBytes(0xd0, 32),
        ownDataKey: seqBytes(0x98, 32),
        tenantId: CTX.tenantId,
        sub: CTX.sub,
      },
      seqBytes(0xc8, 12),
    );
    // The W3 ciphertext is byte-equal above, so this round-trip proves the
    // W3 bytes are OPENABLE, not just reproducible.
    const opened = unwrapOwnDataKey(
      backend,
      seqBytes(0xd0, 32),
      wrapped.ct,
      wrapped.nonce,
      CTX.tenantId,
      CTX.sub,
    );
    expect(opened).toEqual(seqBytes(0x98, 32));
    expect(opened.length).toBe(32);
  });

  it('bit-flip in the ciphertext or the tag is rejected', () => {
    const wrapped = wrapOwnDataKey(
      backend,
      {
        ownDataKek: seqBytes(0xd0, 32),
        ownDataKey: seqBytes(0x98, 32),
        tenantId: CTX.tenantId,
        sub: CTX.sub,
      },
      seqBytes(0xc8, 12),
    );
    const flipCt = new Uint8Array(wrapped.ct);
    flipCt[0] = (flipCt[0] ?? 0) ^ 1;
    const flipTag = new Uint8Array(wrapped.ct);
    flipTag[flipTag.length - 1] = (flipTag[flipTag.length - 1] ?? 0) ^ 1;
    for (const bad of [flipCt, flipTag]) {
      expect(() =>
        unwrapOwnDataKey(
          backend,
          seqBytes(0xd0, 32),
          bad,
          wrapped.nonce,
          CTX.tenantId,
          CTX.sub,
        ),
      ).toThrow('crk: own-data key unwrap failed');
    }
  });

  it('tamper matrix collapses to ONE generic message — no oracle (AC9d load-bearing half)', () => {
    const kek = seqBytes(0xd0, 32);
    const nonce = seqBytes(0xc8, 12);
    const ct = hex(W3_CT);
    const wrongKey = new Uint8Array(kek);
    wrongKey[0] = (wrongKey[0] ?? 0) ^ 1;
    const flipCt = new Uint8Array(ct);
    flipCt[0] = (flipCt[0] ?? 0) ^ 1;
    const flipTag = new Uint8Array(ct);
    flipTag[flipTag.length - 1] = (flipTag[flipTag.length - 1] ?? 0) ^ 1;
    const wrongNonce = new Uint8Array(nonce);
    wrongNonce[0] = (wrongNonce[0] ?? 0) ^ 1;
    type Case = () => void;
    const cases: Array<[string, Case]> = [
      [
        'wrong-key',
        () =>
          unwrapOwnDataKey(backend, wrongKey, ct, nonce, CTX.tenantId, CTX.sub),
      ],
      [
        'flip-ct',
        () =>
          unwrapOwnDataKey(backend, kek, flipCt, nonce, CTX.tenantId, CTX.sub),
      ],
      [
        'flip-tag',
        () =>
          unwrapOwnDataKey(backend, kek, flipTag, nonce, CTX.tenantId, CTX.sub),
      ],
      [
        'wrong-nonce',
        () =>
          unwrapOwnDataKey(backend, kek, ct, wrongNonce, CTX.tenantId, CTX.sub),
      ],
      [
        'wrong-sub',
        () =>
          unwrapOwnDataKey(
            backend,
            kek,
            ct,
            nonce,
            CTX.tenantId,
            'sub-test-02',
          ),
      ],
      [
        'wrong-tenant',
        () => unwrapOwnDataKey(backend, kek, ct, nonce, 't_9f3l', CTX.sub),
      ],
      [
        'truncated',
        () =>
          unwrapOwnDataKey(
            backend,
            kek,
            ct.slice(0, 31),
            nonce,
            CTX.tenantId,
            CTX.sub,
          ),
      ],
    ];
    const messages = new Set<string>();
    for (const [name, run] of cases) {
      try {
        run();
        throw new Error(`unreachable: ${name} unwrap succeeded`);
      } catch (err) {
        // Every failure must be the SAME generic string.
        messages.add((err as Error).message);
      }
    }
    expect([...messages]).toEqual(['crk: own-data key unwrap failed']);
  });

  it('a fresh 96-bit nonce per wrap — two wraps of the same key never share one', () => {
    const kek = seqBytes(0xd0, 32);
    const key = seqBytes(0x98, 32);
    const a = wrapOwnDataKey(backend, {
      ownDataKek: kek,
      ownDataKey: key,
      ...CTX,
    });
    const b = wrapOwnDataKey(backend, {
      ownDataKek: kek,
      ownDataKey: key,
      ...CTX,
    });
    expect(a.nonce.length).toBe(12);
    expect(b.nonce.length).toBe(12);
    expect(Array.from(a.nonce)).not.toEqual(Array.from(b.nonce));
  });

  it('rejects a non-12B nonce before sealing, and non-32B key material', () => {
    expect(() =>
      wrapOwnDataKey(
        backend,
        {
          ownDataKek: seqBytes(0xd0, 32),
          ownDataKey: seqBytes(0x98, 32),
          ...CTX,
        },
        new Uint8Array(8),
      ),
    ).toThrow('crk: invalid key material');
    expect(() =>
      wrapOwnDataKey(backend, {
        ownDataKek: new Uint8Array(31),
        ownDataKey: seqBytes(0x98, 32),
        ...CTX,
      }),
    ).toThrow('crk: invalid ownDataKek');
    expect(() =>
      wrapOwnDataKey(backend, {
        ownDataKek: seqBytes(0xd0, 32),
        ownDataKey: new Uint8Array(33),
        ...CTX,
      }),
    ).toThrow('crk: invalid ownDataKey');
  });
});

/* ------------------------------------------------------------------ */
/* AC9 — the fail-closed guards                                        */
/* ------------------------------------------------------------------ */

describe('own-data guards (AC9)', () => {
  const CEREMONY_SRC = readFileSync(join(__dirname, 'ceremony.ts'), 'utf8');

  it('(a) the derivation label appears ONLY at the constant and the info builder — never in a kid', () => {
    const lines = CEREMONY_SRC.split('\n');
    // CODE lines only: a docblock `{@link LABEL_OWN_DATA_KEK}` reference is
    // prose about the constant, not a use of it.
    const code = lines
      .map((l, i) => [i + 1, l] as const)
      .filter(([, l]) => !l.trimStart().startsWith('*'));
    const hits = code.filter(([, l]) => l.includes('LABEL_OWN_DATA_KEK'));
    // The constant's own declaration, plus the `lp(LABEL_OWN_DATA_KEK)`
    // inside `buildOwnDataKekInfo`. Nothing else may name it — in
    // particular no `buildWrapKid` / `buildCrkWrapAad` / kid literal.
    expect(hits.map(([n]) => n)).toHaveLength(2);
    for (const [, line] of hits) {
      expect(line.trimStart()).toMatch(
        /^(export const LABEL_OWN_DATA_KEK = |.*\blp\(LABEL_OWN_DATA_KEK\))/,
      );
    }
    // The string value itself appears exactly once — at the constant.
    const literalHits = code.filter(([, l]) => l.includes(LABEL_OWN_DATA_KEK));
    expect(literalHits).toHaveLength(1);
    // Structural proof: the label is not the `{purpose}` segment of any
    // kid this module can build, and no kid contains it.
    expect(buildOwnDataWrapKid(CTX.tenantId)).not.toContain(LABEL_OWN_DATA_KEK);
    expect(buildWrapKid(CTX.tenantId, OWN_DATA_WRAP_PURPOSE)).not.toContain(
      LABEL_OWN_DATA_KEK,
    );
  });

  it('(b) the wrap token appears only at the constant, the AAD builder, and the kid builder — never in an identifier slot other than {purpose}', () => {
    const lines = CEREMONY_SRC.split('\n');
    // CODE lines only — see the comment in (a).
    const code = lines
      .map((l, i) => [i + 1, l] as const)
      .filter(([, l]) => !l.trimStart().startsWith('*'));
    const hits = code.filter(([, l]) => l.includes('OWN_DATA_WRAP_PURPOSE'));
    // Every hit must be the constant declaration, the AAD builder's
    // argument, or the kid builder's argument. A hit inside a `wrap_kid`
    // TEMPLATE literal (a hand-written `tenant/.../kek/wrapped-own-data-key/v1`
    // string) would be a second source of truth and fails here.
    for (const [, line] of hits) {
      expect(line.trimStart()).toMatch(
        /^(export const OWN_DATA_WRAP_PURPOSE =|return buildCrkWrapAad\(tenantId, sub, OWN_DATA_WRAP_PURPOSE\);|return buildWrapKid\(tenantId, OWN_DATA_WRAP_PURPOSE\);)/,
      );
    }
    expect(hits.length).toBeGreaterThanOrEqual(3);
    // The string value itself appears exactly once — at the constant.
    const literalHits = code.filter(([, l]) =>
      l.includes(OWN_DATA_WRAP_PURPOSE),
    );
    expect(literalHits).toHaveLength(1);
    // The token's ONLY identifier-slot use is the `{purpose}` segment.
    const kid = buildOwnDataWrapKid(CTX.tenantId);
    const segments = kid.split('/');
    expect(segments[segments.length - 2]).toBe(OWN_DATA_WRAP_PURPOSE);
    expect(segments[0]).toBe('tenant');
    expect(segments[segments.length - 1]).toBe('v1');
  });

  it('(c) CRK_ROOTKEK_UNPINNED is not suppressed: deriveRootKekFromOpaqueExport still throws and blockers are unchanged', () => {
    expect(CEREMONY_SRC).toContain('CRK_ROOTKEK_UNPINNED');
    let caught: unknown;
    try {
      deriveRootKekFromOpaqueExport(new Uint8Array(64));
    } catch (err) {
      caught = err;
    }
    expect(caught).toBeInstanceOf(CrkBlockedError);
    expect((caught as CrkBlockedError).code).toBe('CRK_ROOTKEK_UNPINNED');
    // The own-data leg added no blocker: it derives from the CRK, below
    // the stub, so the production hook's list is untouched.
    expect(crkCeremonyBlockers()).toEqual([]);
  });

  it('(c) the own-data leg never crosses the stub — a full birth succeeds without touching it', async () => {
    __resetStagedCrkHandoffForTests();
    // A full birth through the real WASM backend. If the own-data leg had
    // been wired above `rootKEK` this would throw CRK_ROOTKEK_UNPINNED.
    const exportKey = seqBytes(0x31, 64);
    const rootKEK = backend.random32();
    await expect(
      runPostEnrollmentCeremony(
        backend,
        exportKey,
        rootKEK,
        CTX,
        backend.random32(),
      ),
    ).resolves.toBeDefined();
    __resetStagedCrkHandoffForTests();
  });
});

/* ------------------------------------------------------------------ */
/* AC8 — key-material discipline                                       */
/* ------------------------------------------------------------------ */

describe('key-material discipline (AC8)', () => {
  /**
   * A recording decorator over the REAL backend. It captures every HKDF
   * output and every seal plaintext so the test can name the values that
   * must NOT travel, without predicting the RNG.
   *
   * Order inside one birth is fixed and asserted: HKDF #0 is the R5a
   * rootKEK-wrap KEK, HKDF #1 is the own-data KEK; the LAST seal plaintext
   * is the own-data key (the rootKEK wrap, the identity wrap, and the CRK
   * wrap all precede it).
   */
  function recordingBackend(): {
    inner: CryptoBackend;
    hkdfOutputs: Uint8Array[];
    sealPlaintexts: Uint8Array[];
  } {
    const hkdfOutputs: Uint8Array[] = [];
    const sealPlaintexts: Uint8Array[] = [];
    const inner: CryptoBackend = {
      random32: () => backend.random32(),
      x25519PublicFromPrivate: (p) => backend.x25519PublicFromPrivate(p),
      x25519Agree: (a, p) => backend.x25519Agree(a, p),
      hkdfSha256: (salt, ikm, info) => {
        const out = backend.hkdfSha256(salt, ikm, info);
        hkdfOutputs.push(new Uint8Array(out));
        return out;
      },
      aeadSeal: (key, nonce, plaintext, aad) => {
        sealPlaintexts.push(new Uint8Array(plaintext));
        return backend.aeadSeal(key, nonce, plaintext, aad);
      },
      aeadOpen: (key, nonce, ctAndTag, aad) =>
        backend.aeadOpen(key, nonce, ctAndTag, aad),
    };
    return { inner, hkdfOutputs, sealPlaintexts };
  }

  /** Every string field on the staged handoff, base64-decoded to bytes. */
  function stagedHandoffStrings(
    h: NonNullable<ReturnType<typeof takeStagedCrkHandoff>>,
  ) {
    const strings: Array<[string, string]> = [];
    for (const [name, blob] of [
      ['wrappedKekIdentity', h.wrappedKekIdentity],
      ['wrappedCrk', h.wrappedCrk],
      ['wrappedRootKek', h.wrappedRootKek],
      ['wrappedOwnDataKey', h.wrappedOwnDataKey],
    ] as Array<[string, WrappedBlobHandoff | undefined]>) {
      if (blob) {
        strings.push([`${name}.ctB64`, blob.ctB64]);
        strings.push([`${name}.nonceB64`, blob.nonceB64]);
        strings.push([`${name}.wrapKid`, blob.wrapKid]);
      }
    }
    if (h.rootKekWrapSalt) strings.push(['rootKekWrapSalt', h.rootKekWrapSalt]);
    if (h.ownDataKEKSaltB64)
      strings.push(['ownDataKEKSaltB64', h.ownDataKEKSaltB64]);
    return strings;
  }

  function fromB64(b64: string): Uint8Array {
    const clean = b64.replace(/=+$/, '');
    const ALPHABET =
      'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';
    const table = new Map<string, number>();
    for (let i = 0; i < 64; i++) table.set(ALPHABET[i] ?? '', i);
    const out: number[] = [];
    for (let i = 0; i < clean.length; i += 4) {
      const c = [clean[i], clean[i + 1], clean[i + 2], clean[i + 3]].map(
        (ch) => (ch === undefined ? 0 : (table.get(ch) ?? -1)),
      );
      if (c.some((v) => v < 0)) throw new Error('bad base64');
      const n =
        ((c[0] ?? 0) << 18) |
        ((c[1] ?? 0) << 12) |
        ((c[2] ?? 0) << 6) |
        (c[3] ?? 0);
      out.push((n >> 16) & 255);
      if (clean[i + 2] !== undefined) out.push((n >> 8) & 255);
      if (clean[i + 3] !== undefined) out.push(n & 255);
    }
    return new Uint8Array(out);
  }

  it('(b) a full birth stages the own-data wrap + salt, and NEITHER the plaintext KEK nor the plaintext own-data key appears anywhere in it', async () => {
    __resetStagedCrkHandoffForTests();
    const { inner, hkdfOutputs, sealPlaintexts } = recordingBackend();

    await runPostEnrollmentCeremony(
      inner,
      seqBytes(0x31, 64),
      inner.random32(),
      CTX,
      inner.random32(),
    );

    // Name the two barred values from the recorded calls.
    expect(hkdfOutputs.length).toBe(2); // R5a wrap KEK, then the own-data KEK
    const ownDataKek = hkdfOutputs[1];
    expect(ownDataKek).toBeDefined();
    // Four seals: rootKEK wrap, identity wrap, CRK wrap, own-data wrap.
    expect(sealPlaintexts.length).toBe(4);
    const ownDataKey = sealPlaintexts[sealPlaintexts.length - 1];
    expect(ownDataKey).toBeDefined();

    const staged = takeStagedCrkHandoff();
    expect(staged).not.toBeNull();
    if (!staged) throw new Error('test setup: no staged handoff');

    // The own-data positions ARE staged (the salt is non-secret and must
    // travel; the wrap is the storable artifact).
    expect(isWrappedBlobHandoff(staged.wrappedOwnDataKey)).toBe(true);
    expect(staged.ownDataKEKSaltB64).toBeDefined();

    // AC8(b): no staged field's bytes equal either barred plaintext, and
    // neither appears as a base64 string anywhere on the handoff.
    const kekB64 = toB64(ownDataKek as Uint8Array);
    const keyB64 = toB64(ownDataKey as Uint8Array);
    const isB64 = (s: string): boolean => /^[A-Za-z0-9+/]+={0,2}$/.test(s);
    for (const [name, value] of stagedHandoffStrings(staged)) {
      expect(value).not.toBe(kekB64);
      expect(value).not.toBe(keyB64);
      expect(name).not.toMatch(/ownDataKek(?![Ss]alt)/);
      // `wrapKid` is an identifier string, not base64; only decode the
      // fields that are.
      if (isB64(value)) {
        expect(fromB64(value)).not.toEqual(ownDataKek);
        expect(fromB64(value)).not.toEqual(ownDataKey);
      }
    }
    // And neither is anywhere in the staged object's serialised form.
    const serialised = JSON.stringify(staged);
    expect(serialised).not.toContain(kekB64);
    expect(serialised).not.toContain(keyB64);
    __resetStagedCrkHandoffForTests();
  });

  it('(c) ceremony.ts names the salt only at the salt-generation and derivation sites — the KEK is never transported', () => {
    const src = readFileSync(join(__dirname, 'ceremony.ts'), 'utf8');
    const hits = src
      .split('\n')
      .map((l, i) => [i + 1, l] as const)
      .filter(([, l]) => /ownDataKekSalt|own_data_kek_salt/.test(l));
    // Every hit must be a salt site: the generator, the derivation's input
    // validation, or the handoff/DTO field that carries it. A hit inside
    // `wrapOwnDataKey` (the wrap takes no salt) or inside a store body
    // would mean the KEK itself was being transported.
    expect(hits.length).toBeGreaterThanOrEqual(2);
    for (const [, line] of hits) {
      expect(line).not.toMatch(/aeadSeal|aeadOpen/);
    }
    // The wrap function's own body names no salt at all.
    const wrapStart = src.indexOf('export function wrapOwnDataKey');
    const wrapEnd = src.indexOf('export function unwrapOwnDataKey');
    expect(wrapStart).toBeGreaterThan(-1);
    expect(wrapEnd).toBeGreaterThan(wrapStart);
    expect(src.slice(wrapStart, wrapEnd)).not.toMatch(
      /ownDataKekSalt|own_data_kek_salt/,
    );
  });

  it('runOwnDataLeg returns the wrap + salt only, and drops both plaintext values', () => {
    const out = runOwnDataLeg(backend, seqBytes(0x90, 32), CTX);
    expect(Object.keys(out).sort()).toEqual([
      'ownDataKekSalt',
      'wrappedOwnDataKey',
    ]);
    expect(out.ownDataKekSalt.length).toBe(32);
    expect(isWrappedBlobHandoff(out.wrappedOwnDataKey)).toBe(true);
    expect(fromB64(out.wrappedOwnDataKey.ctB64).length).toBe(48);
    expect(fromB64(out.wrappedOwnDataKey.nonceB64).length).toBe(12);
  });
});

/* ------------------------------------------------------------------ */
/* Generators — the birth draws them fresh                             */
/* ------------------------------------------------------------------ */

describe('fresh own-data salt and key', () => {
  it('draws 32 B each, distinct across draws, from the WASM backend', () => {
    const saltA = freshOwnDataKekSalt(backend);
    const saltB = freshOwnDataKekSalt(backend);
    const keyA = freshOwnDataKey(backend);
    expect(saltA.length).toBe(32);
    expect(saltB.length).toBe(32);
    expect(keyA.length).toBe(32);
    expect(hexStr(saltA)).not.toBe(hexStr(saltB));
    expect(hexStr(saltA)).not.toBe(hexStr(keyA));
  });
});
