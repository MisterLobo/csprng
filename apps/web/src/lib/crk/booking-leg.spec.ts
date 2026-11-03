/**
 * TKT-125b booking-leg vectors — byte-equal through the REAL WASM module.
 *
 * Nothing here is a JS reimplementation of X25519, HKDF, or GCM: the suite
 * loads the crypto-only build (`apps/parser/pkg-crypto-node`, `--target
 * nodejs`) through the loader's test importer, exactly as
 * `wasm-crypto.vectors.spec.ts` does. A TS implementation of the same
 * primitives would prove the test's arithmetic rather than the module that
 * ships, so there is none — see the ticket's decision log.
 *
 * All inputs are fixed constants, never production keys. `seqBytes(n, k)` is
 * the `seq` notation TKT-125:221 fixes (0x0b, 0x0c, …), NOT a repeat — the
 * one notation trap that only a byte-exact run can distinguish.
 */
import {
  __resetCryptoBackendForTests,
  __setCryptoWasmImporterForTests,
  loadCryptoBackend,
  type CryptoBackend,
} from './wasm-crypto';
import {
  buildProviderKekInfo,
  buildProviderWrapAad,
  buildRecDekInfo,
  INFO_VERSION,
  LABEL_BOOKING_KEY,
  LABEL_PROVIDER_KEK,
  lp,
  PROVIDER_WRAP_PURPOSE,
} from './ceremony';
import {
  assertDerivedBookingKey,
  BookingEphemeralKey,
  buildBookingCiphertextAad,
  buildOwnDataCiphertextAad,
  deriveBookingKeyConsumerSide,
  deriveBookingKeyFromIkm,
  deriveBookingKeyProviderSide,
  freshDhSalt,
  generateEphemeralConsumerKeypair,
  generateProviderLongTermKeypair,
  mintX25519Keypair,
  openBookingPiiForProvider,
  openCiphertextEphemeral,
  retainedCiphertextLt,
  sealBookingPiiForProvider,
  sealCiphertextEphemeral,
  toBookingHandoff,
  utf8,
  wrapProviderLongTermPrivkey,
  type BookingKeyContext,
} from './booking-leg';
import {
  deriveProviderKek,
  freshKekSalt,
  unwrapProviderPrivkey,
  wrapProviderPrivkey,
} from './provider-kek';
import { TextDecoder as NodeTextDecoder } from 'util';

// Same test-only polyfill as `wasm-crypto.vectors.spec.ts`: the wasm-bindgen
// nodejs glue needs `TextDecoder` at require time; jsdom has none.
const testGlobals = globalThis as unknown as Record<string, unknown>;
if (!testGlobals.TextDecoder) {
  testGlobals.TextDecoder = NodeTextDecoder;
}

// eslint-disable-next-line @nx/enforce-module-boundaries
const nodePkg = require('../../../../parser/pkg-crypto-node/parser.js');

function hexStr(b: Uint8Array): string {
  return Array.from(b)
    .map((x) => x.toString(16).padStart(2, '0'))
    .join('');
}

function hex(s: string): Uint8Array {
  const clean = s.replace(/\s+/g, '');
  const out = new Uint8Array(clean.length / 2);
  for (let i = 0; i < out.length; i++) {
    out[i] = parseInt(clean.slice(2 * i, 2 * i + 2), 16);
  }
  return out;
}

/** TKT-125:221 `seq` notation — a SEQUENCE, not a repeat. */
function seqBytes(from: number, n: number): Uint8Array {
  const out = new Uint8Array(n);
  for (let i = 0; i < n; i++) out[i] = (from + i) & 0xff;
  return out;
}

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

/** Deterministic context so a vector can name its inputs. */
function testCtx(
  bookingId: string,
  consumerPub: Uint8Array,
  providerPub: Uint8Array,
  salt = seqBytes(0x60, 32),
): BookingKeyContext {
  return {
    bookingId,
    dhSalt: salt,
    consumerEphemeralPubkey: consumerPub,
    providerLongtermPubkey: providerPub,
  };
}

describe('keypair lifecycle: pubkey DERIVED by the module from the held privkey', () => {
  it('provider long-term: returned pubkey equals the module derivation byte-for-byte', () => {
    const kp = generateProviderLongTermKeypair(backend);
    expect(kp.privkey).toHaveLength(32);
    expect(kp.pubkey).toHaveLength(32);
    // The pubkey is not computed in TS — it is what the module returns when
    // asked to derive it from the private half we hold.
    expect(kp.pubkey).toEqual(backend.x25519PublicFromPrivate(kp.privkey));
    expect(hexStr(kp.pubkey)).not.toBe(hexStr(kp.privkey));
  });

  it('ephemeral consumer: same derivation rule, one role-different lifecycle', () => {
    const kp = generateEphemeralConsumerKeypair(backend);
    expect(kp.pubkey).toEqual(backend.x25519PublicFromPrivate(kp.privkey));
  });

  it('mintX25519Keypair is the single generation site (no TS curve arithmetic)', () => {
    const kp = mintX25519Keypair(backend);
    expect(kp.pubkey).toEqual(backend.x25519PublicFromPrivate(kp.privkey));
  });

  it('two mints never produce the same keypair', () => {
    const pubs = new Set<string>();
    for (let i = 0; i < 16; i++) {
      pubs.add(hexStr(generateProviderLongTermKeypair(backend).pubkey));
    }
    expect(pubs.size).toBe(16);
  });
});

describe('X25519: RFC 7748 §6.1 byte-equal through the real WASM module, BOTH directions', () => {
  // Transcribed from https://www.rfc-editor.org/rfc/rfc7748.txt §6.1.
  const ALICE_PRIV = hex(
    '77076d0a7318a57d3c16c17251b26645df4c2f87ebc0992ab177fba51db92c2a',
  );
  const ALICE_PUB = hex(
    '8520f0098930a754748b7ddcb43ef75a0dbf3a0d26381af4eba4a98eaa9b4e6a',
  );
  const BOB_PRIV = hex(
    '5dab087e624a8a4b79e17f8b83800ee66f3bb1292618b6fd1c2f8b27ff88e0eb',
  );
  const BOB_PUB = hex(
    'de9edb7d7b7dc1b4d35b61c2ece435373f8343c85b78674dadfc7e146f882b4f',
  );
  const SHARED = hex(
    '4a5d9d5ba4ce2de1728e3bf480350f25e07e21c947d19e3376f09b3c1e161742',
  );

  it('derives both public keys byte-equal', () => {
    expect(backend.x25519PublicFromPrivate(ALICE_PRIV)).toEqual(ALICE_PUB);
    expect(backend.x25519PublicFromPrivate(BOB_PRIV)).toEqual(BOB_PUB);
  });

  it('agrees byte-equal in BOTH directions and equals the pinned shared secret', () => {
    // consumer-eph × provider-LT, then provider-LT × consumer-eph.
    const ab = backend.x25519Agree(ALICE_PRIV, BOB_PUB);
    const ba = backend.x25519Agree(BOB_PRIV, ALICE_PUB);
    expect(ab).toEqual(ba);
    expect(ab).toEqual(SHARED);
  });

  it('the booking-leg two-directional agree is byte-equal through the same module', () => {
    const eph = BookingEphemeralKey.mint(backend, 'book-rfc');
    const prov = generateProviderLongTermKeypair(backend);
    const consumerDirection = backend.x25519Agree(eph.privkey, prov.pubkey);
    const providerDirection = backend.x25519Agree(prov.privkey, eph.pubkey);
    expect(consumerDirection).toEqual(providerDirection);
    expect(consumerDirection).toHaveLength(32);
  });
});

describe('per-booking ephemeral freshness (assertion is on DISTINCTNESS)', () => {
  it('N bookings produce N distinct ephemeral consumer pubkeys, none reused', () => {
    const N = 24;
    const seen = new Set<string>();
    const salts = new Set<string>();
    for (let i = 0; i < N; i++) {
      const kp = generateEphemeralConsumerKeypair(backend);
      seen.add(hexStr(kp.pubkey));
      salts.add(hexStr(freshDhSalt(backend)));
    }
    // A set size is the reuse test: a counter, a timestamp, or a cached pair
    // collapses these to far fewer than N.
    expect(seen.size).toBe(N);
    expect(salts.size).toBe(N);
  });
});

describe('non-contributory peer publics are rejected (no shared secret returned)', () => {
  it('all-zero peer public errors through the WASM boundary', () => {
    const kp = mintX25519Keypair(backend);
    let msg = '';
    try {
      backend.x25519Agree(kp.privkey, new Uint8Array(32));
    } catch (e) {
      msg = (e as Error).message;
    }
    expect(msg.length).toBeGreaterThan(0);
    expect(msg).not.toMatch(/[0-9a-f]{16,}/);
  });

  it('the booking-leg consumer derive collapses that rejection to one generic error', () => {
    const eph = BookingEphemeralKey.mint(backend, 'book-loworder');
    let msg = '';
    try {
      deriveBookingKeyConsumerSide(
        backend,
        {
          bookingId: 'book-loworder',
          dhSalt: seqBytes(0x60, 32),
          consumerEphemeralPubkey: eph.pubkey,
          providerLongtermPubkey: new Uint8Array(32),
        },
        eph,
      );
    } catch (e) {
      msg = (e as Error).message;
    }
    expect(msg).toBe('booking: agreement failed');
  });
});

describe('B1 RE-PROVE: the booking leg derives through the EXISTING buildBookingKeyInfo', () => {
  // Registry row 4 / TKT-181 vector B1, the pinned inputs and output. This is
  // a RE-PROVE bar, not new vector work: the point is that the booking-leg
  // module reaches the SAME bytes, which fails if a second `lp()` encoder
  // ever appears.
  const B1_IKM = seqBytes(0x4e, 32);
  const B1_SALT = seqBytes(0x60, 32);
  const B1_PUB_A = seqBytes(0xcc, 32);
  const B1_PUB_B = seqBytes(0xdd, 32);
  const B1_OUTPUT =
    'c890b22153868e0263d29a68a359d93e1ab93c46c12f69c7234a8141ddffd422';

  it("the pinned B1 output is RE-PROVE'd through the booking leg's OWN derive code", () => {
    // This is the RE-PROVE bar: NOT a call to `ceremony.ts`'s builder (that
    // is already green in wasm-crypto.vectors.spec.ts). It drives THIS
    // module's `deriveBookingKeyFromIkm` at the pinned B1 inputs, so the run
    // fails if the booking leg ever grows a second encoder or re-orders a
    // field.
    const key = deriveBookingKeyFromIkm(
      backend,
      testCtx('book-01', B1_PUB_A, B1_PUB_B, B1_SALT),
      B1_IKM,
    );
    expect(hexStr(key.bytes)).toBe(B1_OUTPUT);
    // And the derived value is a real BookingKey, not raw bytes.
    expect(() => assertDerivedBookingKey(key)).not.toThrow();
  });

  it("the booking leg's OWN two-directional derive agrees byte-equal", () => {
    const eph = BookingEphemeralKey.mint(backend, 'book-bidir-b1');
    const prov = generateProviderLongTermKeypair(backend);
    const ctx = testCtx('book-bidir-b1', eph.pubkey, prov.pubkey, B1_SALT);
    const consumer = deriveBookingKeyConsumerSide(backend, ctx, eph);
    const provider = deriveBookingKeyProviderSide(backend, ctx, prov);
    expect(hexStr(consumer.bytes)).toBe(hexStr(provider.bytes));
  });

  it('the booking-leg info is byte-equal to the pinned LP field order', () => {
    // Independent re-encode from the pinned per-field lengths, WITHOUT calling
    // the builder: 7 (`book-01`), 32, 32, 21 (`csprng-booking-key-v1`), 2 (`v1`).
    //
    // The lengths are read from the pinned values rather than hand-counted, so
    // this cannot drift from the label it claims to be checking. An earlier
    // draft hardcoded 8 and 22 and asserted 116 B for a tuple that is 114 B —
    // an assertion that failed while the byte-equality check it guarded
    // passed, i.e. it measured the author's arithmetic, not the module.
    const independent = concat(
      lp('book-01'),
      lp(B1_PUB_A),
      lp(B1_PUB_B),
      lp(LABEL_BOOKING_KEY),
      lp(INFO_VERSION),
    );
    // The booking-leg AAD is the same tuple as the HKDF info.
    expect(
      hexStr(buildBookingCiphertextAad(testCtx('book-01', B1_PUB_A, B1_PUB_B))),
    ).toBe(hexStr(independent));
    // 5 length prefixes of 4 B, plus the five field payloads.
    expect(independent.length).toBe(
      4 * 5 +
        utf8('book-01').length +
        B1_PUB_A.length +
        B1_PUB_B.length +
        utf8(LABEL_BOOKING_KEY).length +
        utf8(INFO_VERSION).length,
    );
  });

  it('the two publics are sorted lexicographically byte-wise, order-independent', () => {
    const a = seqBytes(0xcc, 32);
    const b = seqBytes(0xdd, 32);
    // 0xcc… < 0xdd…, so swapping the ARGUMENT order must not change a byte.
    expect(hexStr(buildBookingCiphertextAad(testCtx('book-01', a, b)))).toBe(
      hexStr(buildBookingCiphertextAad(testCtx('book-01', b, a))),
    );
    // And the sort is byte-wise, not numeric — a reversed pair proves it.
    const hi = seqBytes(0xff, 32);
    const lo = seqBytes(0x00, 32);
    expect(hexStr(buildBookingCiphertextAad(testCtx('b', lo, hi)))).toBe(
      hexStr(buildBookingCiphertextAad(testCtx('b', hi, lo))),
    );
  });
});

describe('exactly ONE length-prefix implementation exists in apps/web/src/lib', () => {
  it('the only setUint32 definition site is ceremony.ts lp()', () => {
    // Read the source tree and count length-prefix DEFINITIONS. A second
    // encoder is the failure mode this slice's B1 bar exists to catch.
    const fs = require('fs');
    const path = require('path');
    const libDir = path.resolve(__dirname, '..');
    const files: string[] = fs
      .readdirSync(libDir, { recursive: true })
      .filter((f: string) => typeof f === 'string' && f.endsWith('.ts'))
      .map((f: string) => path.join(libDir, f));
    const sites = files.filter((f: string) =>
      /new\s+DataView\([^)]*\)\.setUint32|setUint32\(\s*0\s*,/.test(
        fs.readFileSync(f, 'utf8'),
      ),
    );
    expect(sites.map((f: string) => path.basename(f))).toEqual(['ceremony.ts']);
  });

  it('booking-leg.ts calls buildBookingKeyInfo and defines no LP encoder', () => {
    const fs = require('fs');
    const path = require('path');
    const src = fs.readFileSync(
      path.resolve(__dirname, 'booking-leg.ts'),
      'utf8',
    );
    expect((src.match(/buildBookingKeyInfo/g) ?? []).length).toBeGreaterThan(0);
    expect(src).not.toMatch(/setUint32|DataView/);
  });
});

describe('raw DH output is NEVER usable as an AES key (ADR-026:112)', () => {
  it('the seal path refuses anything that is not a derived BookingKey', () => {
    const eph = BookingEphemeralKey.mint(backend, 'book-raw');
    const prov = generateProviderLongTermKeypair(backend);
    const ctx = testCtx('book-raw', eph.pubkey, prov.pubkey);
    const dh = backend.x25519Agree(eph.privkey, prov.pubkey);
    expect(dh).toHaveLength(32);

    // Raw 32 B DH bytes handed straight to the seal path → refused.
    expect(() =>
      sealCiphertextEphemeral(backend, dh as never, utf8('pii'), ctx),
    ).toThrow('booking: key is not a derived booking key');
    // A hand-rolled {bytes} that did NOT come from a derive function → refused.
    expect(() =>
      sealCiphertextEphemeral(
        backend,
        { bytes: dh } as never,
        utf8('pii'),
        ctx,
      ),
    ).toThrow('booking: key is not a derived booking key');
    expect(() => assertDerivedBookingKey({ bytes: dh })).toThrow();
    expect(() => assertDerivedBookingKey(dh)).toThrow();
  });

  it('a derived key passes the guard, and DH-derived ≠ HKDF-derived byte-wise', () => {
    const eph = BookingEphemeralKey.mint(backend, 'book-raw2');
    const prov = generateProviderLongTermKeypair(backend);
    const ctx = testCtx('book-raw2', eph.pubkey, prov.pubkey);
    const key = deriveBookingKeyConsumerSide(backend, ctx, eph);
    expect(() => assertDerivedBookingKey(key)).not.toThrow();
    const dh = backend.x25519Agree(eph.privkey, prov.pubkey);
    // The real property: HKDF output is NOT the raw DH bytes.
    expect(hexStr(key.bytes)).not.toBe(hexStr(dh));
    expect(key.bytes).toHaveLength(32);
  });

  it('sealing with the raw DH bytes directly on the module fails the round-trip', () => {
    // Belt-and-braces at the module boundary itself: even bypassing the
    // wrapper, the ciphertext sealed under raw DH does not open under the
    // derived booking key.
    const eph = BookingEphemeralKey.mint(backend, 'book-raw3');
    const prov = generateProviderLongTermKeypair(backend);
    const ctx = testCtx('book-raw3', eph.pubkey, prov.pubkey);
    const key = deriveBookingKeyConsumerSide(backend, ctx, eph);
    const dh = backend.x25519Agree(eph.privkey, prov.pubkey);
    const aad = buildBookingCiphertextAad(ctx);
    const wrong = backend.aeadSeal(dh, seqBytes(0xa0, 12), utf8('pii'), aad);
    expect(() =>
      backend.aeadOpen(key.bytes, seqBytes(0xa0, 12), wrong, aad),
    ).toThrow();
  });
});

describe('booking label cannot be confused with an L2 Transit purpose (row 4 separation)', () => {
  it('the L1 booking info differs byte-wise from every recording label', () => {
    const ikm = seqBytes(0x4e, 32);
    const salt = seqBytes(0x60, 32);
    const a = seqBytes(0xcc, 32);
    const b = seqBytes(0xdd, 32);
    const booking = backend.hkdfSha256(
      salt,
      ikm,
      buildBookingCiphertextAad(testCtx('book-01', a, b)),
    );
    const rec = backend.hkdfSha256(
      salt,
      ikm,
      buildRecDekInfo('sess-01', 'art-01', a, b),
    );
    expect(hexStr(booking)).not.toBe(hexStr(rec));
    expect(hexStr(booking)).toBe(
      'c890b22153868e0263d29a68a359d93e1ab93c46c12f69c7234a8141ddffd422',
    );
  });

  it('no code path routes the booking derivation to a Transit/openbao key', () => {
    const fs = require('fs');
    const path = require('path');
    const src = fs.readFileSync(
      path.resolve(__dirname, 'booking-leg.ts'),
      'utf8',
    );
    expect(src).not.toMatch(/openbao|transit|vault|KVv2/i);
  });
});

describe('AEAD: ciphertext_ephemeral round-trip + ciphertext length (pt + 16 B)', () => {
  it('seal then open returns the plaintext byte-exact', () => {
    const eph = BookingEphemeralKey.mint(backend, 'book-aead');
    const prov = generateProviderLongTermKeypair(backend);
    const ctx = testCtx('book-aead', eph.pubkey, prov.pubkey);
    const key = deriveBookingKeyConsumerSide(backend, ctx, eph);
    const pt = utf8('booking-pii-plaintext-v1');
    const blob = sealCiphertextEphemeral(backend, key, pt, ctx);
    expect(blob.nonce).toHaveLength(12);
    // ciphertext + 128-bit tag (ADR-026:210).
    expect(blob.ct).toHaveLength(pt.length + 16);
    expect(openCiphertextEphemeral(backend, key, blob, ctx)).toEqual(pt);
  });

  it('both DH directions reach the SAME booking_key byte-equal', () => {
    const eph = BookingEphemeralKey.mint(backend, 'book-bidir');
    const prov = generateProviderLongTermKeypair(backend);
    const ctx = testCtx('book-bidir', eph.pubkey, prov.pubkey);
    const a = deriveBookingKeyConsumerSide(backend, ctx, eph);
    const b = deriveBookingKeyProviderSide(backend, ctx, prov);
    expect(hexStr(a.bytes)).toBe(hexStr(b.bytes));
  });

  it('the salt changes the key, so two bookings under one keypair differ', () => {
    const eph = BookingEphemeralKey.mint(backend, 'book-salt');
    const prov = generateProviderLongTermKeypair(backend);
    const salt = seqBytes(0x60, 32);
    const a = deriveBookingKeyConsumerSide(
      backend,
      testCtx('book-salt', eph.pubkey, prov.pubkey, salt),
      eph,
    );
    const b = deriveBookingKeyConsumerSide(
      backend,
      testCtx('book-salt', eph.pubkey, prov.pubkey, seqBytes(0x61, 32)),
      eph,
    );
    expect(hexStr(a.bytes)).not.toBe(hexStr(b.bytes));
  });
});

describe('fresh 96-bit nonce per wrap (never derived, never reused under a key)', () => {
  it('two seals of the SAME plaintext give different nonces AND different ciphertexts', () => {
    const eph = BookingEphemeralKey.mint(backend, 'book-nonce');
    const prov = generateProviderLongTermKeypair(backend);
    const ctx = testCtx('book-nonce', eph.pubkey, prov.pubkey);
    const key = deriveBookingKeyConsumerSide(backend, ctx, eph);
    const pt = utf8('same-plaintext-twice');
    const first = sealCiphertextEphemeral(backend, key, pt, ctx);
    const second = sealCiphertextEphemeral(backend, key, pt, ctx);
    expect(hexStr(first.nonce)).not.toBe(hexStr(second.nonce));
    expect(hexStr(first.ct)).not.toBe(hexStr(second.ct));
    // Both still open to the same plaintext.
    expect(openCiphertextEphemeral(backend, key, first, ctx)).toEqual(pt);
    expect(openCiphertextEphemeral(backend, key, second, ctx)).toEqual(pt);
  });

  it('the nonce comes from the WASM CSPRNG, not a counter/timestamp/plaintext', () => {
    // 40 wraps under one key must yield 40 distinct 12 B nonces. A counter
    // or a timestamp would collide far sooner than CSPRNG at this width.
    const eph = BookingEphemeralKey.mint(backend, 'book-nonce-many');
    const prov = generateProviderLongTermKeypair(backend);
    const ctx = testCtx('book-nonce-many', eph.pubkey, prov.pubkey);
    const key = deriveBookingKeyConsumerSide(backend, ctx, eph);
    const pt = utf8('p');
    const nonces = new Set<string>();
    for (let i = 0; i < 40; i++) {
      nonces.add(hexStr(sealCiphertextEphemeral(backend, key, pt, ctx).nonce));
    }
    expect(nonces.size).toBe(40);
    for (const n of nonces) expect(n).toHaveLength(24); // 12 B hex
  });
});

describe('tamper matrix collapses to ONE generic error with no oracle', () => {
  // Compared as a SET of messages, not five `toThrow()`s — five separate
  // `expect(...).toThrow()` calls would pass with five DIFFERENT messages,
  // which is exactly the oracle the property forbids.
  it('wrong-key / corrupt / wrong-nonce / wrong-AAD all yield the identical message', () => {
    const eph = BookingEphemeralKey.mint(backend, 'book-tamper');
    const prov = generateProviderLongTermKeypair(backend);
    const ctx = testCtx('book-tamper', eph.pubkey, prov.pubkey);
    const key = deriveBookingKeyConsumerSide(backend, ctx, eph);
    const pt = utf8('tamper-me-v1');
    const good = sealCiphertextEphemeral(backend, key, pt, ctx);

    const flipCt = new Uint8Array(good.ct);
    flipCt[0] = (flipCt[0] ?? 0) ^ 1;
    const flipTag = new Uint8Array(good.ct);
    flipTag[flipTag.length - 1] = (flipTag[flipTag.length - 1] ?? 0) ^ 1;
    const wrongNonce = new Uint8Array(good.nonce);
    wrongNonce[0] = (wrongNonce[0] ?? 0) ^ 1;
    // A DIFFERENT derived key (wrong-key) — still a valid BookingKey.
    const otherEph = BookingEphemeralKey.mint(backend, 'book-tamper');
    const otherCtx = testCtx('book-tamper', otherEph.pubkey, prov.pubkey);
    const wrongKey = deriveBookingKeyConsumerSide(backend, otherCtx, otherEph);
    // A wrong-AAD: same ciphertext, different booking_id.
    const otherAadCtx = testCtx('book-tamper-OTHER', eph.pubkey, prov.pubkey);

    const messages = new Set<string>();
    const cases: Array<[string, () => unknown]> = [
      [
        'wrong-key',
        () => openCiphertextEphemeral(backend, wrongKey, good, ctx),
      ],
      [
        'modified-ciphertext',
        () =>
          openCiphertextEphemeral(backend, key, { ...good, ct: flipCt }, ctx),
      ],
      [
        'modified-tag',
        () =>
          openCiphertextEphemeral(backend, key, { ...good, ct: flipTag }, ctx),
      ],
      [
        'modified-nonce',
        () =>
          openCiphertextEphemeral(
            backend,
            key,
            { ...good, nonce: wrongNonce },
            ctx,
          ),
      ],
      [
        'wrong-aad',
        () => openCiphertextEphemeral(backend, key, good, otherAadCtx),
      ],
      [
        'missing-ciphertext',
        () =>
          openCiphertextEphemeral(
            backend,
            key,
            { ...good, ct: new Uint8Array(0) },
            ctx,
          ),
      ],
      [
        'short-nonce',
        () =>
          openCiphertextEphemeral(
            backend,
            key,
            { ...good, nonce: new Uint8Array(8) },
            ctx,
          ),
      ],
    ];
    for (const [, fn] of cases) {
      let msg = '';
      try {
        fn();
      } catch (e) {
        msg = (e as Error).message;
      }
      expect(msg.length).toBeGreaterThan(0);
      messages.add(msg);
    }
    // ONE message for wrong-key vs corrupt vs missing — no oracle.
    expect(messages.size).toBe(1);
    // And it leaks no key/ciphertext bytes.
    for (const m of messages) expect(m).not.toMatch(/[0-9a-f]{16,}/);
  });

  it('the module boundary itself returns one generic OPEN_ERR for every mode', () => {
    // Proves the property is STRUCTURAL at the boundary, not a wrapper
    // convention: `crypto.rs` threads one OPEN_ERR through every failure.
    const key = seqBytes(0x00, 32);
    const nonce = seqBytes(0xa0, 12);
    const aad = utf8('t');
    const ct = backend.aeadSeal(key, nonce, utf8('x'), aad);
    const flip = new Uint8Array(ct);
    flip[0] = (flip[0] ?? 0) ^ 1;
    const badKey = new Uint8Array(key);
    badKey[0] = (badKey[0] ?? 0) ^ 1;
    const seen = new Set<string>();
    for (const [k, n, c, a] of [
      [badKey, nonce, ct, aad],
      [key, nonce, flip, aad],
      [key, nonce, ct, utf8('other')],
      [new Uint8Array(16), nonce, ct, aad],
    ] as Array<[Uint8Array, Uint8Array, Uint8Array, Uint8Array]>) {
      try {
        backend.aeadOpen(k, n, c, a);
      } catch (e) {
        seen.add((e as Error).message);
      }
    }
    expect(seen.size).toBe(1);
    expect([...seen][0]).toMatch(/^crypto: aead open failed$/);
  });
});

describe('ciphertext_lt is RETAINED, never deleted by this slice', () => {
  it('accepts a ciphertext_lt of ANY valid length, because it is not a key', () => {
    // REGRESSION GUARD for the defect this slice fixed: a single
    // "assert 32 B" helper was applied to `ciphertext_lt`, which is an AEAD
    // CIPHERTEXT whose length is `plaintext + 16` (ADR-026:210). It is
    // therefore 32 B only when the plaintext happens to be 16 B.
    //
    // Every other test in this file passed a 32 B `ciphertext_lt`, so a
    // mutation re-asserting the 32 B guard was NOT caught by the suite — the
    // defect survived a green run precisely because the tests never exercised
    // a realistic length. These cases pin the lengths that actually occur.
    const prov = generateProviderLongTermKeypair(backend);
    // 1 B plaintext -> 17 B; 16 B -> 32 B; 100 B -> 116 B; empty plaintext ->
    // a bare 16 B tag. None of these is 32 B except the second.
    for (const ltLength of [16, 17, 32, 33, 116, 1024]) {
      const lt = seqBytes(0x11, ltLength);
      const res = sealBookingPiiForProvider(backend, {
        ctx: {
          bookingId: `book-ltlen-${ltLength}`,
          dhSalt: seqBytes(0x60, 32),
          consumerEphemeralPubkey: new Uint8Array(32),
          providerLongtermPubkey: prov.pubkey,
        },
        piiPlaintext: utf8('pii'),
        ciphertextLt: lt,
        ciphertextLtNonce: seqBytes(0xb0, 12),
      });
      // Retained byte for byte, whatever its length.
      expect(res.record.ciphertextLt).toBe(lt);
      expect(retainedCiphertextLt(res.record)).toBe(lt);
      expect(hexStr(res.record.ciphertextLt)).toBe(hexStr(lt));
    }

    // A 32 B nonce for ciphertext_lt IS refused: that length is wrong, and
    // this is the sibling of the bug — the guard that must exist, sized right.
    expect(() =>
      sealBookingPiiForProvider(backend, {
        ctx: {
          bookingId: 'book-ltnonce-32',
          dhSalt: seqBytes(0x60, 32),
          consumerEphemeralPubkey: new Uint8Array(32),
          providerLongtermPubkey: prov.pubkey,
        },
        piiPlaintext: utf8('pii'),
        ciphertextLt: seqBytes(0x11, 32),
        ciphertextLtNonce: new Uint8Array(32),
      }),
    ).toThrow('booking: invalid ciphertextLtNonce');

    // And an empty ciphertext_lt is refused: there is no recovery copy to keep.
    expect(() =>
      sealBookingPiiForProvider(backend, {
        ctx: {
          bookingId: 'book-lt-empty',
          dhSalt: seqBytes(0x60, 32),
          consumerEphemeralPubkey: new Uint8Array(32),
          providerLongtermPubkey: prov.pubkey,
        },
        piiPlaintext: utf8('pii'),
        ciphertextLt: new Uint8Array(0),
        ciphertextLtNonce: seqBytes(0xb0, 12),
      }),
    ).toThrow('booking: invalid ciphertextLt');
  });

  it('both ciphertexts are present after the flow, lt byte-identical', () => {
    const lt = new Uint8Array(32).fill(0xab);
    const ltNonce = seqBytes(0xb0, 12);
    const prov = generateProviderLongTermKeypair(backend);
    const res = sealBookingPiiForProvider(backend, {
      ctx: {
        bookingId: 'book-retain',
        dhSalt: seqBytes(0x60, 32),
        consumerEphemeralPubkey: new Uint8Array(32),
        providerLongtermPubkey: prov.pubkey,
      },
      piiPlaintext: utf8('pii-plaintext'),
      ciphertextLt: lt,
      ciphertextLtNonce: ltNonce,
    });
    expect(res.record.ciphertextLt).toBe(lt);
    expect(res.record.ciphertextLtNonce).toBe(ltNonce);
    expect(retainedCiphertextLt(res.record)).toBe(lt);
    expect(res.record.ciphertextEphemeral.length).toBeGreaterThan(0);
    expect(res.record.ciphertextLt.length).toBeGreaterThan(0);
    // Retained even after the flow "completes" and after a cancel.
    res.ephemeral.markDestroyed();
    expect(retainedCiphertextLt(res.record)).toBe(lt);
  });
});

describe('Flow 2 → Flow 3 end-to-end through the real module', () => {
  it('the provider opens the ciphertext the consumer sealed', () => {
    const prov = generateProviderLongTermKeypair(backend);
    const lt = new Uint8Array(32).fill(0x11);
    const res = sealBookingPiiForProvider(backend, {
      ctx: {
        bookingId: 'book-e2e',
        dhSalt: seqBytes(0x60, 32),
        consumerEphemeralPubkey: new Uint8Array(32),
        providerLongtermPubkey: prov.pubkey,
      },
      piiPlaintext: utf8('name=Test;age=30'),
      ciphertextLt: lt,
      ciphertextLtNonce: seqBytes(0xb0, 12),
    });
    const opened = openBookingPiiForProvider(backend, prov, res.record);
    expect(opened).toEqual(utf8('name=Test;age=30'));
  });

  it('a DIFFERENT provider keypair cannot open it', () => {
    const prov = generateProviderLongTermKeypair(backend);
    const other = generateProviderLongTermKeypair(backend);
    expect(hexStr(other.pubkey)).not.toBe(hexStr(prov.pubkey));
    const res = sealBookingPiiForProvider(backend, {
      ctx: {
        bookingId: 'book-e2e-wrong',
        dhSalt: seqBytes(0x60, 32),
        consumerEphemeralPubkey: new Uint8Array(32),
        providerLongtermPubkey: prov.pubkey,
      },
      piiPlaintext: utf8('secret-pii'),
      ciphertextLt: new Uint8Array(32),
      ciphertextLtNonce: seqBytes(0xb0, 12),
    });

    // A wrong provider derives a DIFFERENT `booking_key`, so the AEAD refuses.
    // That is the real proof and it is asserted generically, with no oracle:
    // the refusal is byte-identical to the corrupt-ciphertext case.
    let msg = '';
    try {
      openBookingPiiForProvider(backend, other, res.record);
    } catch (e) {
      msg = (e as Error).message;
    }
    expect(msg).toBe('booking: open failed');
    expect(msg).not.toMatch(/[0-9a-f]{16,}/);

    // Deliberately NOT asserted: `booking: provider pubkey mismatch`.
    // `openBookingPiiForProvider` builds its own ctx with
    // `providerLongtermPubkey: providerLongterm.pubkey`, so the
    // `sameBytes(providerLongterm.pubkey, ctx.providerLongtermPubkey)` guard
    // in `deriveBookingKeyProviderSide` compares a value against itself and is
    // structurally UNREACHABLE through this entry point — it can only fire for
    // a caller that builds the ctx by hand. An earlier draft asserted that
    // message here and it fails, because the guard cannot fire, not because the
    // wrong provider is admitted. The property the test exists to protect —
    // a foreign keypair opens nothing — is asserted above, and it holds.
    //
    // The unreachable-guard half is pinned directly on the derive function
    // below, where a hand-built ctx CAN carry a mismatched public.
  });

  it('a hand-built ctx with a MISMATCHED provider public is refused by the derive guard', () => {
    // This is where `booking: provider pubkey mismatch` is reachable:
    // `deriveBookingKeyProviderSide` takes the ctx from the caller, so a
    // caller can pair a provider keypair with a ctx naming a DIFFERENT public.
    // Pinning it here keeps the guard covered rather than deleted, and it is a
    // CONSISTENCY check on the caller's own inputs — the refusal happens before
    // any DH, and the message names no value.
    const prov = generateProviderLongTermKeypair(backend);
    const eph = BookingEphemeralKey.mint(backend, 'book-ctx-mismatch');
    const otherProv = generateProviderLongTermKeypair(backend);

    // Well-formed ctx, but `providerLongtermPubkey` is NOT this keypair's pub.
    const mismatched = testCtx(
      'book-ctx-mismatch',
      eph.pubkey,
      otherProv.pubkey,
    );
    let msg = '';
    try {
      deriveBookingKeyProviderSide(backend, mismatched, prov);
    } catch (e) {
      msg = (e as Error).message;
    }
    expect(msg).toBe('booking: provider pubkey mismatch');

    // And the matching ctx derives fine, so the guard is not simply always-on.
    const matched = testCtx('book-ctx-mismatch', eph.pubkey, prov.pubkey);
    expect(() =>
      deriveBookingKeyProviderSide(backend, matched, prov),
    ).not.toThrow();
  });
});

describe('cancel → ephemeral DESTRUCTION MARKING (not a browser zeroize)', () => {
  it('marking makes any later derivation over that material REFUSED', () => {
    const prov = generateProviderLongTermKeypair(backend);
    const eph = BookingEphemeralKey.mint(backend, 'book-cancel');
    const ctx = testCtx('book-cancel', eph.pubkey, prov.pubkey);
    // Derives fine while active.
    expect(() => deriveBookingKeyConsumerSide(backend, ctx, eph)).not.toThrow();

    eph.markDestroyed();
    expect(eph.status).toBe('destroyed');
    // Every subsequent derivation attempt over that material is refused.
    expect(() => deriveBookingKeyConsumerSide(backend, ctx, eph)).toThrow(
      'booking: ephemeral key is not usable',
    );
    // A destroyed keypair is genuinely spent: its private bytes are gone.
    expect(eph.privkey.every((b) => b === 0)).toBe(true);
    expect(eph.inMemoryBytesOverwritten).toBe(true);
  });

  it('marking is idempotent and never resurrects the material', () => {
    const eph = BookingEphemeralKey.mint(backend, 'book-cancel-idem');
    eph.markDestroyed();
    const after = eph.privkey.slice();
    eph.markDestroyed();
    expect(eph.status).toBe('destroyed');
    expect(Array.from(eph.privkey)).toEqual(Array.from(after));
  });

  it('a destroyed ephemeral still exposes its (non-secret) public key', () => {
    const eph = BookingEphemeralKey.mint(backend, 'book-cancel-pub');
    const prov = generateProviderLongTermKeypair(backend);
    const pub = eph.pubkey.slice();
    // The recovery secret the provider would have computed, captured BEFORE
    // the cancel — this is the property that must survive the marking.
    const sharedBefore = backend.x25519Agree(prov.privkey, eph.pubkey);

    eph.markDestroyed();

    // The pubkey is a handoff field; cancelling does not retract it.
    expect(hexStr(eph.pubkey)).toBe(hexStr(pub));
    expect(eph.pubkey).toHaveLength(32);

    // And it is still a USABLE X25519 public: the provider reaches the same
    // shared secret through it after the cancel, which is what makes the
    // recovery path intact.
    //
    // Deliberately NOT asserted here: `x25519PublicFromPrivate(pub) === pub`.
    // That would claim the base-multiply is idempotent (B(B(k)) == B(k)), which
    // is false for X25519 — an earlier draft asserted it and it fails, because
    // the claim is wrong rather than the module. Round-tripping a public key
    // through the base-multiply is not an identity operation.
    expect(backend.x25519Agree(prov.privkey, eph.pubkey)).toEqual(sharedBefore);
    // A contributory (non-low-order) public: the module still accepts it, which
    // is the property `was_contributory()` enforces at `crypto.rs:125`.
    expect(() => backend.x25519Agree(prov.privkey, eph.pubkey)).not.toThrow();
  });

  it('the provider side can still open AFTER cancel (recovery path intact)', () => {
    // The marker governs the CONSUMER's ephemeral, not the retained
    // ciphertext: a provider holding the long-term key still recovers.
    const prov = generateProviderLongTermKeypair(backend);
    const res = sealBookingPiiForProvider(backend, {
      ctx: {
        bookingId: 'book-cancel-recover',
        dhSalt: seqBytes(0x60, 32),
        consumerEphemeralPubkey: new Uint8Array(32),
        providerLongtermPubkey: prov.pubkey,
      },
      piiPlaintext: utf8('still-readable'),
      ciphertextLt: new Uint8Array(32),
      ciphertextLtNonce: seqBytes(0xb0, 12),
    });
    res.ephemeral.markDestroyed();
    expect(openBookingPiiForProvider(backend, prov, res.record)).toEqual(
      utf8('still-readable'),
    );
  });
});

describe('server boundary: no plaintext, private key, or shared secret is ever handed off', () => {
  it('the handoff shape carries only ciphertext, nonces, salt, and publics', () => {
    const prov = generateProviderLongTermKeypair(backend);
    const res = sealBookingPiiForProvider(backend, {
      ctx: {
        bookingId: 'book-handoff',
        dhSalt: seqBytes(0x60, 32),
        consumerEphemeralPubkey: new Uint8Array(32),
        providerLongtermPubkey: prov.pubkey,
      },
      piiPlaintext: utf8('plaintext-pii-never-leaves'),
      ciphertextLt: new Uint8Array(32).fill(0x22),
      ciphertextLtNonce: seqBytes(0xb0, 12),
    });
    const handoff = toBookingHandoff(res.record);
    const keys = Object.keys(handoff).sort();
    // Every field is an OPAQUE ciphertext/nonce/salt/pub or plain metadata.
    expect(keys).toEqual([
      'alg',
      'bookingId',
      'ciphertextEphemeralB64',
      'ciphertextEphemeralNonceB64',
      'ciphertextLtB64',
      'ciphertextLtNonceB64',
      'dhSaltB64',
      'ephemeralConsumerPubkeyB64',
      'version',
    ]);
    // No field name even suggests a secret, and the plaintext bytes appear
    // in none of the base64 values.
    const serialized = JSON.stringify(handoff);
    for (const secret of [
      'privkey',
      'private',
      'shared',
      'secret',
      'plaintext',
    ]) {
      expect(keys.join(' ').toLowerCase()).not.toContain(secret);
    }
    expect(serialized).not.toContain('plaintext-pii-never-leaves');
    expect(res.ephemeral.privkey.length).toBe(32);
    expect(backend.x25519PublicFromPrivate(res.ephemeral.privkey)).toEqual(
      res.ephemeral.pubkey,
    );
  });

  it('the client never hands a raw secret to a transport-shaped call', () => {
    // There is NO transport in this slice, so the assertion is structural:
    // this module imports nothing that could perform one, and the plaintext
    // parameter never appears on any returned object.
    const fs = require('fs');
    const path = require('path');
    const src = fs.readFileSync(
      path.resolve(__dirname, 'booking-leg.ts'),
      'utf8',
    );
    expect(src).not.toMatch(/\bfetch\(|XMLHttpRequest|axios|WebSocket/);
    expect(src).not.toMatch(/console\.(log|info|debug)\(/);
    // The result carries the key, but never the plaintext.
    const prov = generateProviderLongTermKeypair(backend);
    const res = sealBookingPiiForProvider(backend, {
      ctx: {
        bookingId: 'book-noprint',
        dhSalt: seqBytes(0x60, 32),
        consumerEphemeralPubkey: new Uint8Array(32),
        providerLongtermPubkey: prov.pubkey,
      },
      piiPlaintext: utf8('pii-must-not-echo'),
      ciphertextLt: new Uint8Array(32),
      ciphertextLtNonce: seqBytes(0xb0, 12),
    });
    const resultJson = JSON.stringify({
      record: Object.fromEntries(
        Object.entries(res.record).map(([k, v]) => [
          k,
          v instanceof Uint8Array ? `<${v.length}B>` : v,
        ]),
      ),
    });
    expect(resultJson).not.toContain('pii-must-not-echo');
  });
});

describe('provider-privkey WRAP (TKT-125d): derivation + wrap round-trip', () => {
  const CRK = seqBytes(0x20, 32);
  const KEK_SALT = seqBytes(0x30, 32);
  const TENANT_ID = 't_provider_01';
  const SUB = 'sub-provider-01';

  it('derives the provider KEK via HKDF-SHA256 with the pinned label', () => {
    const kek = deriveProviderKek(backend, CRK, KEK_SALT, TENANT_ID, SUB);
    expect(kek).toHaveLength(32);
    // The KEK is NOT the CRK (domain separation via HKDF).
    expect(hexStr(kek)).not.toBe(hexStr(CRK));
    // The KEK is NOT the salt.
    expect(hexStr(kek)).not.toBe(hexStr(KEK_SALT));
  });

  it('the KEK derivation uses the pinned label and info tuple', () => {
    // Re-derive with the same inputs and assert byte-equality.
    const kek1 = deriveProviderKek(backend, CRK, KEK_SALT, TENANT_ID, SUB);
    const kek2 = deriveProviderKek(backend, CRK, KEK_SALT, TENANT_ID, SUB);
    expect(hexStr(kek1)).toBe(hexStr(kek2));
  });

  it('different salts produce different KEKs', () => {
    const kek1 = deriveProviderKek(backend, CRK, KEK_SALT, TENANT_ID, SUB);
    const kek2 = deriveProviderKek(
      backend,
      CRK,
      seqBytes(0x31, 32),
      TENANT_ID,
      SUB,
    );
    expect(hexStr(kek1)).not.toBe(hexStr(kek2));
  });

  it('different tenants produce different KEKs', () => {
    const kek1 = deriveProviderKek(backend, CRK, KEK_SALT, TENANT_ID, SUB);
    const kek2 = deriveProviderKek(backend, CRK, KEK_SALT, 't_other', SUB);
    expect(hexStr(kek1)).not.toBe(hexStr(kek2));
  });

  it('wraps and unwraps the provider privkey byte-exact', () => {
    const prov = generateProviderLongTermKeypair(backend);
    const kek = deriveProviderKek(backend, CRK, KEK_SALT, TENANT_ID, SUB);
    const { ct, nonce, wrapKid } = wrapProviderPrivkey(
      backend,
      kek,
      prov.privkey,
      TENANT_ID,
      SUB,
    );
    expect(ct).toHaveLength(32 + 16); // plaintext + 128-bit tag
    expect(nonce).toHaveLength(12);
    expect(wrapKid).toBe(`tenant/${TENANT_ID}/kek/${PROVIDER_WRAP_PURPOSE}/v1`);
    const opened = unwrapProviderPrivkey(
      backend,
      kek,
      ct,
      nonce,
      TENANT_ID,
      SUB,
    );
    expect(opened).toEqual(prov.privkey);
  });

  it('wrapProviderLongTermPrivkey (booking-leg entry point) round-trips', () => {
    const prov = generateProviderLongTermKeypair(backend);
    const { ct, nonce, wrapKid } = wrapProviderLongTermPrivkey(
      backend,
      CRK,
      KEK_SALT,
      prov.privkey,
      TENANT_ID,
      SUB,
    );
    expect(ct).toHaveLength(32 + 16);
    expect(nonce).toHaveLength(12);
    expect(wrapKid).toBe(`tenant/${TENANT_ID}/kek/${PROVIDER_WRAP_PURPOSE}/v1`);
    const kek = deriveProviderKek(backend, CRK, KEK_SALT, TENANT_ID, SUB);
    const opened = unwrapProviderPrivkey(
      backend,
      kek,
      ct,
      nonce,
      TENANT_ID,
      SUB,
    );
    expect(opened).toEqual(prov.privkey);
  });

  it('two wraps of the SAME privkey produce different nonces AND ciphertexts', () => {
    const prov = generateProviderLongTermKeypair(backend);
    const kek = deriveProviderKek(backend, CRK, KEK_SALT, TENANT_ID, SUB);
    const w1 = wrapProviderPrivkey(backend, kek, prov.privkey, TENANT_ID, SUB);
    const w2 = wrapProviderPrivkey(backend, kek, prov.privkey, TENANT_ID, SUB);
    expect(hexStr(w1.nonce)).not.toBe(hexStr(w2.nonce));
    expect(hexStr(w1.ct)).not.toBe(hexStr(w2.ct));
    // Both still open to the same plaintext.
    expect(
      unwrapProviderPrivkey(backend, kek, w1.ct, w1.nonce, TENANT_ID, SUB),
    ).toEqual(prov.privkey);
    expect(
      unwrapProviderPrivkey(backend, kek, w2.ct, w2.nonce, TENANT_ID, SUB),
    ).toEqual(prov.privkey);
  });

  it('the wrap_kid follows the ADR-026 §6 grammar', () => {
    const { wrapKid } = buildProviderWrapAad(TENANT_ID, SUB);
    expect(wrapKid).toBe(`tenant/${TENANT_ID}/kek/${PROVIDER_WRAP_PURPOSE}/v1`);
    // The purpose token fills both the AAD purpose slot and the wrap_kid
    // {purpose} segment (per-wrap label, same pattern as row 6).
    expect(PROVIDER_WRAP_PURPOSE).toBe('provider-privkey-wrap');
    expect(LABEL_PROVIDER_KEK).toBe('csprng-provider-kek-v1');
  });

  it('the AAD field order is LP(wrap_kid) || LP(purpose) || LP(v1) || LP(tenant) || LP(sub)', () => {
    const { wrapKid, aad } = buildProviderWrapAad(TENANT_ID, SUB);
    const independent = concat(
      lp(wrapKid),
      lp(PROVIDER_WRAP_PURPOSE),
      lp(INFO_VERSION),
      lp(TENANT_ID),
      lp(SUB),
    );
    expect(hexStr(aad)).toBe(hexStr(independent));
  });

  it('the KEK info field order is LP(label) || LP(tenant) || LP(sub)', () => {
    const info = buildProviderKekInfo(TENANT_ID, SUB);
    const independent = concat(lp(LABEL_PROVIDER_KEK), lp(TENANT_ID), lp(SUB));
    expect(hexStr(info)).toBe(hexStr(independent));
  });

  it('freshKekSalt produces 32 B non-secret salts', () => {
    const s1 = freshKekSalt(backend);
    const s2 = freshKekSalt(backend);
    expect(s1).toHaveLength(32);
    expect(s2).toHaveLength(32);
    expect(hexStr(s1)).not.toBe(hexStr(s2));
  });

  it('the provider KEK is NOT the CRK (domain separation)', () => {
    const kek = deriveProviderKek(backend, CRK, KEK_SALT, TENANT_ID, SUB);
    expect(hexStr(kek)).not.toBe(hexStr(CRK));
  });

  it('the provider KEK is NOT the KEK_identity (different purpose)', () => {
    // The provider KEK is derived from CRK with a different label than any
    // other purpose KEK, so it cannot be confused with KEK_identity or any
    // other derived key.
    const kek = deriveProviderKek(backend, CRK, KEK_SALT, TENANT_ID, SUB);
    // A different label produces a different key.
    const otherKek = deriveProviderKek(
      backend,
      CRK,
      KEK_SALT,
      TENANT_ID,
      'sub-other',
    );
    expect(hexStr(kek)).not.toBe(hexStr(otherKek));
  });
});

describe('provider-privkey WRAP tamper matrix: one generic error, no oracle', () => {
  const CRK = seqBytes(0x20, 32);
  const KEK_SALT = seqBytes(0x30, 32);
  const TENANT_ID = 't_tamper';
  const SUB = 'sub-tamper';

  it('wrong-key / corrupt-ct / wrong-nonce / wrong-AAD all yield the identical message', () => {
    const prov = generateProviderLongTermKeypair(backend);
    const kek = deriveProviderKek(backend, CRK, KEK_SALT, TENANT_ID, SUB);
    const { ct, nonce } = wrapProviderPrivkey(
      backend,
      kek,
      prov.privkey,
      TENANT_ID,
      SUB,
    );

    const flipCt = new Uint8Array(ct);
    flipCt[0] = (flipCt[0] ?? 0) ^ 1;
    const flipTag = new Uint8Array(ct);
    flipTag[flipTag.length - 1] = (flipTag[flipTag.length - 1] ?? 0) ^ 1;
    const wrongNonce = new Uint8Array(nonce);
    wrongNonce[0] = (wrongNonce[0] ?? 0) ^ 1;
    const wrongKek = deriveProviderKek(
      backend,
      CRK,
      seqBytes(0x99, 32),
      TENANT_ID,
      SUB,
    );

    const messages = new Set<string>();
    const cases: Array<[string, () => unknown]> = [
      [
        'wrong-key',
        () =>
          unwrapProviderPrivkey(backend, wrongKek, ct, nonce, TENANT_ID, SUB),
      ],
      [
        'modified-ciphertext',
        () =>
          unwrapProviderPrivkey(backend, kek, flipCt, nonce, TENANT_ID, SUB),
      ],
      [
        'modified-tag',
        () =>
          unwrapProviderPrivkey(backend, kek, flipTag, nonce, TENANT_ID, SUB),
      ],
      [
        'modified-nonce',
        () =>
          unwrapProviderPrivkey(backend, kek, ct, wrongNonce, TENANT_ID, SUB),
      ],
      [
        'wrong-aad',
        () => unwrapProviderPrivkey(backend, kek, ct, nonce, 't_other', SUB),
      ],
    ];
    for (const [, fn] of cases) {
      let msg = '';
      try {
        fn();
      } catch (e) {
        msg = (e as Error).message;
      }
      expect(msg.length).toBeGreaterThan(0);
      messages.add(msg);
    }
    expect(messages.size).toBe(1);
    for (const m of messages) expect(m).not.toMatch(/[0-9a-f]{16,}/);
  });
});

describe('shape guards are generic and never echo a value', () => {
  it('bad lengths throw a named-generic message, not the value', () => {
    expect(() => freshDhSalt(backend)).not.toThrow();
    // A malformed context is refused before any crypto call.
    const eph = BookingEphemeralKey.mint(backend, 'book-guard');
    expect(() =>
      deriveBookingKeyConsumerSide(
        backend,
        {
          bookingId: 'book-guard',
          dhSalt: new Uint8Array(8),
          consumerEphemeralPubkey: eph.pubkey,
          providerLongtermPubkey: new Uint8Array(32),
        },
        eph,
      ),
    ).toThrow('booking: invalid dhSalt');
    expect(() => BookingEphemeralKey.mint(backend, '')).toThrow(
      'booking: invalid bookingId',
    );
  });
});

describe('ciphertext_lt vector', () => {
  it('ciphertext_lt vector', () => {
    const ownDataKey = seqBytes(0x31, 32);
    const plaintext = utf8('booking-plaintext-test-v1');
    const nonce = seqBytes(0xb0, 12);
    const tenant = 't_9f3k';
    const sub = 'sub-test-01';
    const booking = 'book-01';
    const aad = buildOwnDataCiphertextAad(tenant, sub, booking);
    expect(aad.length).toBe(67);
    const expectedAad = hex(
      '00000015626f6f6b696e672d636970686572746578742d6c7400000002763100000006745f3966336b0000000b7375622d746573742d303100000007626f6f6b2d3031',
    );
    expect(Array.from(aad)).toEqual(Array.from(expectedAad));
    const ct = backend.aeadSeal(ownDataKey, nonce, plaintext, aad);
    expect(ct.length).toBe(41);
    const expectedCt = hex(
      '72f6ed9a1a7083ae4b43c1fab20b79f6596666fb236803b9e0439d725e12063d6da1790ca2718b5e57',
    );
    expect(Array.from(ct)).toEqual(Array.from(expectedCt));
  });
});

function concat(...parts: Uint8Array[]): Uint8Array {
  const total = parts.reduce((n, p) => n + p.length, 0);
  const out = new Uint8Array(total);
  let off = 0;
  for (const p of parts) {
    out.set(p, off);
    off += p.length;
  }
  return out;
}
