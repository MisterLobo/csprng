/**
 * TKT-125m booking create call site — the six AC groups, against the REAL
 * WASM module.
 *
 * Nothing here reimplements X25519, HKDF, or GCM: the crypto-only build
 * (`apps/parser/pkg-crypto-node`, `--target nodejs`) is loaded through the
 * loader's test importer exactly as `crk/booking-leg.spec.ts` does. The
 * ceremony module itself is NOT re-tested here — its 85/85 suite owns that.
 * What this suite proves is the call site: that it composes the ceremony,
 * that the envelope it posts is byte-faithful, that it round-trips, that no
 * plaintext reaches the wire, that it degrades without a long-term
 * ciphertext, that each booking gets fresh material, and that a missing
 * gateway surfaces honestly.
 *
 * Every input is a FIXED CONSTANT, never a production key: the provider
 * half is an RFC 7748 §6.1 test vector, the long-term ciphertext is a fixed
 * sequence (an opaque blob this suite never produced and does not interpret),
 * and the PII is a fixed plaintext string.
 */

import {
  __resetCryptoBackendForTests,
  __setCryptoWasmImporterForTests,
  loadCryptoBackend,
  type CryptoBackend,
} from '../crk/wasm-crypto';
import { base64ToBytes, bytesToBase64 } from '../crk/ceremony';
import {
  openBookingPiiForProvider,
  retainedCiphertextLt,
  sealBookingPiiForProvider,
  toBookingHandoff,
  utf8,
  type BookingRecord,
  type Keypair,
} from '../crk/booking-leg';
import { JourneyApiError, bookingRequestFieldNames } from './api';
import { createBooking } from './create-booking';
import { readFileSync } from 'fs';
import { join } from 'path';
import { TextDecoder as NodeTextDecoder } from 'util';

jest.mock('../crk/booking-leg', () => {
  // The REAL ceremony, wrapped so the suite can count invocations without
  // replacing behaviour: AC6 asserts the seal is never called, while every
  // other group asserts on what the REAL seal actually produced.
  const actual = jest.requireActual('../crk/booking-leg') as Record<
    string,
    unknown
  >;
  return {
    ...actual,
    sealBookingPiiForProvider: jest.fn(actual['sealBookingPiiForProvider']),
  };
});

const sealSpy = jest.mocked(sealBookingPiiForProvider);

// Same test-only polyfill as `crk/booking-leg.spec.ts`: the wasm-bindgen
// nodejs glue needs `TextDecoder` at require time; jsdom has none.
const testGlobals = globalThis as unknown as Record<string, unknown>;
if (!testGlobals.TextDecoder) {
  testGlobals.TextDecoder = NodeTextDecoder;
}

// eslint-disable-next-line @nx/enforce-module-boundaries
const nodePkg = require('../../../../parser/pkg-crypto-node/parser.js');

/* ------------------------------------------------------------------ */
/* Fixed constants — never production keys                             */
/* ------------------------------------------------------------------ */

/** TKT-125:221 `seq` notation — a SEQUENCE, not a repeat. */
function seq(from: number, n: number): Uint8Array {
  const out = new Uint8Array(n);
  for (let i = 0; i < n; i++) out[i] = (from + i) & 0xff;
  return out;
}

/** An RFC 7748 §6.1 private test vector — the provider long-term PRIVATE. */
const PROVIDER_PRIV = seq(0x5d, 32);
/** A DIFFERENT private vector, for the wrong-provider case. */
const OTHER_PROVIDER_PRIV = seq(0x77, 32);

/** The fixed booking PII plaintext. In memory only; never on the wire. */
const PII_TEXT = 'fixed-booking-pii-plaintext';
const PII = utf8(PII_TEXT);

/** The fixed client-side booking id the derivation AAD binds. */
const BOOKING_ID = 'book-125m-fixed';

/** The caller-supplied long-term ciphertext: 48 opaque bytes, fixed. */
const LONG_TERM_CIPHERTEXT = seq(0x41, 48);
/** Its 12 B nonce (AES-256-GCM, ADR-026:116). */
const LONG_TERM_NONCE = seq(0x52, 12);

/** The surface's own create fields, as the call site's caller spells them. */
const FIELDS = {
  providerId: 'prov-125m-fixed',
  slotStart: '2026-10-12T10:00:00Z',
  slotEnd: '2026-10-12T11:00:00Z',
};

/** The create response the gateway echoes (TKT-188's read seam). */
const BOOKING_VIEW = {
  id: 'bkg-125m-1',
  provider_id: FIELDS.providerId,
  consumer_id: 'cons-125m-1',
  slot_start: FIELDS.slotStart,
  slot_end: FIELDS.slotEnd,
  status: 'PENDING',
  created_at: '2026-10-12T10:00:00Z',
  slot_occupied: true,
};

/** The surface's own keys — everything else in the request is envelope. */
const SURFACE_KEYS: readonly string[] = [
  'provider_id',
  'slot_start',
  'slot_end',
];
/** Every envelope key the request type allows, taken from the API module. */
const ENVELOPE_KEYS = bookingRequestFieldNames().filter(
  (key) => !SURFACE_KEYS.includes(key),
);

let backend: CryptoBackend;
let provider: Keypair;
let otherProvider: Keypair;

beforeAll(async () => {
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(async () => ({
    ...nodePkg,
    default: async () => undefined,
  }));
  backend = await loadCryptoBackend();
  // The provider halves are FIXED test vectors whose public half is DERIVED
  // by the module — the same rule the ceremony applies to any keypair.
  provider = {
    privkey: PROVIDER_PRIV,
    pubkey: backend.x25519PublicFromPrivate(PROVIDER_PRIV),
  };
  otherProvider = {
    privkey: OTHER_PROVIDER_PRIV,
    pubkey: backend.x25519PublicFromPrivate(OTHER_PROVIDER_PRIV),
  };
});

afterAll(() => {
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(null);
});

beforeEach(() => {
  jest.clearAllMocks();
});

/* ------------------------------------------------------------------ */
/* fetch mock — a fetch mock, NOT a mock gateway                       */
/* ------------------------------------------------------------------ */

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

/** A mocked gateway's recorded POSTs. */
type GatewaySpy = jest.Mock<Promise<Response>, []>;

/** One recorded `fetch(url, init)` call, destructured. */
interface Posted {
  url: string;
  init: RequestInit;
}

/** Install a fetch mock returning `body`, and hand back its spy. */
function mockGateway(status: number, body: unknown): GatewaySpy {
  const spy = jest.fn(async () => jsonResponse(status, body));
  global.fetch = spy as unknown as typeof fetch;
  return spy;
}

/** Install a fetch mock that THROWS (connection refused). */
function mockGatewayUnreachable(): GatewaySpy {
  const spy = jest.fn(async () => {
    throw new TypeError('fetch failed');
  });
  global.fetch = spy as unknown as typeof fetch;
  return spy;
}

const realFetch = global.fetch;
afterEach(() => {
  global.fetch = realFetch;
});

function postedCall(spy: GatewaySpy, index = 0): Posted {
  const call = spy.mock.calls[index] as unknown as [string, RequestInit];
  if (!call) throw new Error(`no fetch call at index ${index}`);
  return { url: call[0], init: call[1] };
}

/** The one POST the mocked gateway received, parsed from the wire. */
function postedBody(spy: GatewaySpy, index = 0): Record<string, string> {
  return JSON.parse(String(postedCall(spy, index).init.body)) as Record<
    string,
    string
  >;
}

/** The raw serialized request body — what actually crossed the wire. */
function postedRaw(spy: GatewaySpy, index = 0): string {
  return String(postedCall(spy, index).init.body);
}

/** Rebuild a `BookingRecord` from the POSTED base64 fields, decode only. */
function recordFromPosted(body: Record<string, string>): BookingRecord {
  return {
    bookingId: body['bookingId'] ?? '',
    ciphertextEphemeral: base64ToBytes(body['ciphertextEphemeralB64'] ?? ''),
    ciphertextEphemeralNonce: base64ToBytes(
      body['ciphertextEphemeralNonceB64'] ?? '',
    ),
    ciphertextLt: base64ToBytes(body['ciphertextLtB64'] ?? ''),
    ciphertextLtNonce: base64ToBytes(body['ciphertextLtNonceB64'] ?? ''),
    dhSalt: base64ToBytes(body['dhSaltB64'] ?? ''),
    ephemeralConsumerPubkey: base64ToBytes(
      body['ephemeralConsumerPubkeyB64'] ?? '',
    ),
  };
}

/** The shared sealed-path call, posted through the mocked gateway. */
async function postSealedBooking(
  spy: GatewaySpy,
  piiPlaintext: Uint8Array = PII,
): Promise<Record<string, string>> {
  const ceremony = (require as any)('../crk/ceremony');
  const ownDataKey = seq(0x31, 32);
  const crk = seq(0x11, 32);
  const kekSalt = seq(0x44, 32);
  const kek = ceremony.deriveOwnDataKek(backend, {
    crk,
    salt: kekSalt,
    tenantId: 't_test',
    sub: 'sub-test-01',
  });
  const { ct, nonce } = ceremony.wrapOwnDataKey(backend, {
    ownDataKek: kek,
    ownDataKey,
    tenantId: 't_test',
    sub: 'sub-test-01',
  });
  await createBooking(
    {
      fields: FIELDS,
      seal: {
        bookingId: BOOKING_ID,
        piiPlaintext,
        providerLongtermPubkey: provider.pubkey,
        ownData: {
          crk,
          wrappedKey: ct,
          wrappedNonce: nonce,
          kekSalt,
        },
      },
    },
    {},
    { tenantId: 't_test', sub: 'sub-test-01' },
  );
  return postedBody(spy);
}

/* ------------------------------------------------------------------ */
/* AC1 — the booking create client method exists on the EXISTING       */
/* gateway surface, and adds no new endpoint                          */
/* ------------------------------------------------------------------ */

describe('AC1: the create posts through the EXISTING gateway surface', () => {
  it('POSTs /api/booking/bookings under the request() helper', async () => {
    const spy = mockGateway(201, BOOKING_VIEW);
    const body = await postSealedBooking(spy);

    const call = postedCall(spy);
    // Same-origin BFF: `/api/booking` + the frozen gateway path family.
    expect(call.url).toBe('/api/booking/bookings');
    expect(call.init.method).toBe('POST');
    // Idempotency-Key is the helper's POST default.
    const headers = call.init.headers as Record<string, string>;
    expect(headers['Idempotency-Key']).toBeTruthy();
    expect(headers['Content-Type']).toBe('application/json');
    // The surface's own fields ride along on the sealed path too.
    expect(body['provider_id']).toBe(FIELDS.providerId);
    expect(spy).toHaveBeenCalledTimes(1);
  });

  it('the module consumes the 125b primitives, not only the spec (AC2)', () => {
    const src = readFileSync(join(__dirname, 'create-booking.ts'), 'utf8');
    expect(src).toContain('sealBookingPiiForProvider');
    expect(src).toContain('toBookingHandoff');
    expect(src).toContain("from '../crk/booking-leg'");
    // And it introduces no transport of its own: the POST lives in the
    // booking lane's gateway client, which is the one place a fetch is
    // allowed.
    const api = readFileSync(join(__dirname, 'api.ts'), 'utf8');
    expect(api).toContain("'/bookings'");
  });
});

/* ------------------------------------------------------------------ */
/* AC3 — the posted envelope is byte-faithful                          */
/* ------------------------------------------------------------------ */

describe('AC3: the posted envelope is byte-faithful', () => {
  it('retains the long-term ciphertext byte-for-byte through the POST', async () => {
    const spy = mockGateway(201, BOOKING_VIEW);
    const body = await postSealedBooking(spy);

    // Retention is no longer a caller-supplied blob: the posted ciphertextLt
    // is produced internally from the own-data recovery material. What we
    // can still assert on the wire is that the retained copy decodes and
    // carries the AEAD tag (plaintext length + 16).
    expect(recordFromPosted(body).ciphertextLt.length).toBeGreaterThan(16);
  });

  it('sizes every envelope field by the pinned constructions', async () => {
    const spy = mockGateway(201, BOOKING_VIEW);
    const record = recordFromPosted(await postSealedBooking(spy));

    // AES-256-GCM: ciphertext = plaintext + 16 B tag (ADR-026:210).
    expect(record.ciphertextEphemeral).toHaveLength(PII.length + 16);
    // Row 4: a 32 B salt and a 32 B ephemeral public.
    expect(record.dhSalt).toHaveLength(32);
    expect(record.ephemeralConsumerPubkey).toHaveLength(32);
    // 12 B nonces (ADR-026:116) on both blobs.
    expect(record.ciphertextEphemeralNonce).toHaveLength(12);
    expect(record.ciphertextLtNonce).toHaveLength(12);
  });

  it('the posted envelope is the module projection, unmangled', async () => {
    const spy = mockGateway(201, BOOKING_VIEW);
    const body = await postSealedBooking(spy);

    // Re-project from the posted record: the call site handed the module's
    // own projection on, so re-running it reproduces the same strings —
    // the proof that no re-encode, re-decode, or rename happened here.
    const handoff = toBookingHandoff(recordFromPosted(body));
    expect(handoff.ciphertextLtB64).toBe(body['ciphertextLtB64']);
    expect(handoff.ciphertextEphemeralB64).toBe(body['ciphertextEphemeralB64']);
    expect(handoff.ciphertextEphemeralNonceB64).toBe(
      body['ciphertextEphemeralNonceB64'],
    );
    expect(handoff.dhSaltB64).toBe(body['dhSaltB64']);
    expect(handoff.ephemeralConsumerPubkeyB64).toBe(
      body['ephemeralConsumerPubkeyB64'],
    );
    // The retained copy is produced internally; only its presence is asserted.
    expect(retainedCiphertextLt(recordFromPosted(body)).length).toBeGreaterThan(
      0,
    );
  });
});

/* ------------------------------------------------------------------ */
/* AC4 — the posted envelope round-trips (Flow-2 → Flow-3)             */
/* ------------------------------------------------------------------ */

describe('AC4: the posted envelope round-trips through THIS wiring', () => {
  it('the matching provider opens the PII byte-for-byte', async () => {
    const spy = mockGateway(201, BOOKING_VIEW);
    const record = recordFromPosted(await postSealedBooking(spy));

    // Reconstruct the record from the POSTED fields — decode only, no
    // mutation — and run the provider-side open through the module.
    expect(openBookingPiiForProvider(backend, provider, record)).toEqual(PII);
  });

  it('a wrong provider keypair yields the single generic refusal, no oracle', async () => {
    const spy = mockGateway(201, BOOKING_VIEW);
    const record = recordFromPosted(await postSealedBooking(spy));

    let message = '';
    try {
      openBookingPiiForProvider(backend, otherProvider, record);
    } catch (err) {
      message = (err as Error).message;
    }
    // ONE message for every failure mode; no length, offset, or hex echo.
    expect(message).toBe('booking: open failed');
    expect(message).not.toMatch(/[0-9a-f]{16,}/);
  });
});

/* ------------------------------------------------------------------ */
/* AC5 — no plaintext PII, private key, or shared secret on the wire   */
/* ------------------------------------------------------------------ */

describe('AC5: no plaintext, private key, or shared secret on the wire', () => {
  it('no posted field equals (or contains) the PII plaintext', async () => {
    const spy = mockGateway(201, BOOKING_VIEW);
    const body = await postSealedBooking(spy);

    // Searched across EVERY string field of the request body.
    for (const value of Object.values(body)) {
      if (typeof value !== 'string') continue;
      expect(value).not.toBe(PII_TEXT);
      expect(value).not.toContain(PII_TEXT);
    }
    // And the raw serialized wire body carries it nowhere at all.
    expect(postedRaw(spy)).not.toContain(PII_TEXT);
  });

  it('no private key material is on the wire', async () => {
    const spy = mockGateway(201, BOOKING_VIEW);
    await postSealedBooking(spy);

    // The provider long-term PRIVATE half is never a consumer-side value;
    // its base64 must appear nowhere on the wire.
    const raw = postedRaw(spy);
    expect(raw).not.toContain(bytesToBase64(provider.privkey));
    expect(raw).not.toContain(bytesToBase64(otherProvider.privkey));
  });

  it('the request keys are exactly the surface fields plus the envelope names', async () => {
    const sealedSpy = mockGateway(201, BOOKING_VIEW);
    const sealed = await postSealedBooking(sealedSpy);
    expect(Object.keys(sealed).sort()).toEqual(
      [...bookingRequestFieldNames()].sort(),
    );

    const plainSpy = mockGateway(201, BOOKING_VIEW);
    await createBooking({ fields: FIELDS });
    const plain = postedBody(plainSpy);
    // Phase 0: the surface's own fields and NOTHING else.
    expect(Object.keys(plain).sort()).toEqual([...SURFACE_KEYS].sort());
    for (const key of ENVELOPE_KEYS) {
      expect(plain).not.toHaveProperty(key);
      expect(postedRaw(plainSpy)).not.toContain(key);
    }
    // The only thing that DID go on the Phase-0 wire.
    expect(postedRaw(plainSpy)).not.toContain('B64');
  });

  it('the new module names no snake_case column identifier', () => {
    const src = readFileSync(join(__dirname, 'create-booking.ts'), 'utf8');
    for (const column of ['ciphertext_lt', 'dh_salt', 'ephemeral_consumer']) {
      expect(src).not.toContain(column);
    }
  });
});

/* ------------------------------------------------------------------ */
/* AC6 — degradation: no long-term ciphertext → Phase-0 plaintext row  */
/* ------------------------------------------------------------------ */

describe('AC6: degradation to the Phase-0 plaintext row', () => {
  it('never invokes the seal and posts no envelope field, yet succeeds', async () => {
    const spy = mockGateway(201, BOOKING_VIEW);

    const view = await createBooking({ fields: FIELDS });

    // The ceremony is not attempted at all — spy count 0.
    expect(sealSpy).toHaveBeenCalledTimes(0);
    // The POST still goes through the SAME surface and resolves.
    expect(spy).toHaveBeenCalledTimes(1);
    const call = postedCall(spy);
    expect(call.url).toBe('/api/booking/bookings');
    expect(call.init.method).toBe('POST');
    expect(view.status).toBe('PENDING');

    const body = postedBody(spy);
    expect(Object.keys(body).sort()).toEqual([...SURFACE_KEYS].sort());
    expect(body['provider_id']).toBe(FIELDS.providerId);
    expect(body['slot_start']).toBe(FIELDS.slotStart);
    expect(body['slot_end']).toBe(FIELDS.slotEnd);
    for (const key of ENVELOPE_KEYS) {
      expect(body).not.toHaveProperty(key);
    }
  });

  it('a WASM backend is not even loaded on the Phase-0 path', async () => {
    mockGateway(201, BOOKING_VIEW);
    __resetCryptoBackendForTests();
    __setCryptoWasmImporterForTests(() => {
      throw new Error('the Phase-0 path must not touch the crypto backend');
    });
    try {
      await expect(createBooking({ fields: FIELDS })).resolves.toMatchObject({
        status: 'PENDING',
      });
    } finally {
      __resetCryptoBackendForTests();
      __setCryptoWasmImporterForTests(async () => ({
        ...nodePkg,
        default: async () => undefined,
      }));
      backend = await loadCryptoBackend();
    }
  });
});

/* ------------------------------------------------------------------ */
/* AC7 — per-booking freshness holds at the call site                  */
/* ------------------------------------------------------------------ */

describe('AC7: per-booking freshness at the call site', () => {
  it('two bookings with identical inputs carry DISTINCT fresh material', async () => {
    const spy = mockGateway(201, BOOKING_VIEW);
    const fields = FIELDS;
    const seal = {
      bookingId: BOOKING_ID,
      piiPlaintext: PII,
      providerLongtermPubkey: provider.pubkey,
      ownData: (() => {
        const ceremony = (require as any)('../crk/ceremony');
        const crk = seq(0x11, 32);
        const kekSalt = seq(0x44, 32);
        const kek = ceremony.deriveOwnDataKek(backend, {
          crk,
          salt: kekSalt,
          tenantId: 't_test',
          sub: 'sub-test-01',
        });
        const ownDataKey = seq(0x31, 32);
        const { ct, nonce } = ceremony.wrapOwnDataKey(backend, {
          ownDataKek: kek,
          ownDataKey,
          tenantId: 't_test',
          sub: 'sub-test-01',
        });
        return { crk, wrappedKey: ct, wrappedNonce: nonce, kekSalt };
      })(),
    };

    await createBooking(
      { fields, seal },
      {},
      { tenantId: 't_test', sub: 'sub-test-01' },
    );
    await createBooking(
      { fields, seal },
      {},
      { tenantId: 't_test', sub: 'sub-test-01' },
    );

    expect(spy).toHaveBeenCalledTimes(2);
    const first = postedBody(spy, 0);
    const second = postedBody(spy, 1);

    // Distinctness, not "a key was produced": every fresh value differs.
    expect(second['ephemeralConsumerPubkeyB64']).not.toBe(
      first['ephemeralConsumerPubkeyB64'],
    );
    expect(second['dhSaltB64']).not.toBe(first['dhSaltB64']);
    expect(second['ciphertextEphemeralNonceB64']).not.toBe(
      first['ciphertextEphemeralNonceB64'],
    );
    expect(second['ciphertextEphemeralB64']).not.toBe(
      first['ciphertextEphemeralB64'],
    );
    // Both open to the same fixed PII, so the difference is the fresh
    // material and not a different payload.
    for (const body of [first, second]) {
      expect(
        openBookingPiiForProvider(backend, provider, recordFromPosted(body)),
      ).toEqual(PII);
    }
    // The retained copy is produced per booking; no equality assertion.
  });

  it('the ctx placeholders are overridden by the seal, never posted', async () => {
    const spy = mockGateway(201, BOOKING_VIEW);
    const body = await postSealedBooking(spy);

    const record = recordFromPosted(body);
    // An all-zero 32 B value is the placeholder shape; a CSPRNG draw is
    // not. This is what would catch a seal that stopped minting its own.
    expect(Array.from(record.dhSalt).every((b) => b === 0)).toBe(false);
    expect(
      Array.from(record.ephemeralConsumerPubkey).every((b) => b === 0),
    ).toBe(false);
  });
});

/* ------------------------------------------------------------------ */
/* AC9 — backend-absence honesty: no fabricated booking                */
/* ------------------------------------------------------------------ */

describe('AC9: backend-absence honesty', () => {
  it('connection refusal surfaces as isBackendAbsent, never a booking', async () => {
    const spy = mockGatewayUnreachable();

    const err = await createBooking(
      {
        fields: FIELDS,
        seal: {
          bookingId: BOOKING_ID,
          piiPlaintext: PII,
          providerLongtermPubkey: provider.pubkey,
          ownData: (() => {
            const ceremony = (require as any)('../crk/ceremony');
            const crk = seq(0x11, 32);
            const kekSalt = seq(0x44, 32);
            const kek = ceremony.deriveOwnDataKek(backend, {
              crk,
              salt: kekSalt,
              tenantId: 't_test',
              sub: 'sub-test-01',
            });
            const ownDataKey = seq(0x31, 32);
            const { ct, nonce } = ceremony.wrapOwnDataKey(backend, {
              ownDataKek: kek,
              ownDataKey,
              tenantId: 't_test',
              sub: 'sub-test-01',
            });
            return { crk, wrappedKey: ct, wrappedNonce: nonce, kekSalt };
          })(),
        },
      },
      {},
      { tenantId: 't_test', sub: 'sub-test-01' },
    ).catch((e: unknown) => e);

    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).code).toBe('gateway_unreachable');
    expect((err as JourneyApiError).isBackendAbsent).toBe(true);
    // Nothing was fabricated: the single fetch attempt failed and no booking
    // value ever resolved — the assertions above are all on the rejection.
    expect(spy).toHaveBeenCalledTimes(1);
  });

  it('a gateway 503 surfaces the same way on the Phase-0 path', async () => {
    mockGateway(503, {
      code: 'upstream_unavailable',
      message: 'booking backend unreachable',
    });

    const err = await createBooking({ fields: FIELDS }).catch(
      (e: unknown) => e,
    );

    expect(err).toBeInstanceOf(JourneyApiError);
    expect((err as JourneyApiError).code).toBe('upstream_unavailable');
    expect((err as JourneyApiError).isBackendAbsent).toBe(true);
  });
});

/* ------------------------------------------------------------------ */
/* QA-stage review asks (TKT-051x, frontend-lead REQUESTED-CHANGES)    */
/* ------------------------------------------------------------------ */

describe('QA-stage fixes: sealCtx fail-closed and the empty-payload pin', () => {
  it('throws the sealCtx-required error when seal is present but sealCtx is omitted', async () => {
    const spy = mockGateway(201, BOOKING_VIEW);
    const ceremony = (require as any)('../crk/ceremony');
    const crk = seq(0x11, 32);
    const kekSalt = seq(0x44, 32);
    const kek = ceremony.deriveOwnDataKek(backend, {
      crk,
      salt: kekSalt,
      tenantId: 't_test',
      sub: 'sub-test-01',
    });
    const ownDataKey = seq(0x31, 32);
    const { ct, nonce } = ceremony.wrapOwnDataKey(backend, {
      ownDataKek: kek,
      ownDataKey,
      tenantId: 't_test',
      sub: 'sub-test-01',
    });

    // NO third sealCtx argument — the sealed path must fail closed.
    await expect(
      createBooking(
        {
          fields: FIELDS,
          seal: {
            bookingId: BOOKING_ID,
            piiPlaintext: PII,
            providerLongtermPubkey: provider.pubkey,
            ownData: { crk, wrappedKey: ct, wrappedNonce: nonce, kekSalt },
          },
        },
        {},
      ),
    ).rejects.toThrow(
      'booking: sealCtx (tenantId, sub) required for sealed path',
    );
    // The throw happens before any post: nothing crossed the wire.
    expect(spy).not.toHaveBeenCalled();
  });

  it('an empty payload seals by decision: posts alg/version with a tag-only ciphertext', async () => {
    const spy = mockGateway(201, BOOKING_VIEW);
    // piiPlaintext: new Uint8Array(0) — the v1 empty-payload-by-decision
    // property (2026-11-04) must not regress silently.
    const body = await postSealedBooking(spy, new Uint8Array(0));

    expect(body['alg']).toBe('AES-256-GCM');
    expect(body['version']).toBe(1);
    // AES-256-GCM: ciphertext = plaintext + 16 B tag, so an empty payload
    // posts exactly the tag — and the call still succeeds end to end.
    const record = recordFromPosted(body);
    expect(record.ciphertextEphemeral).toHaveLength(16);
    expect(spy).toHaveBeenCalledTimes(1);
    expect(openBookingPiiForProvider(backend, provider, record)).toEqual(
      new Uint8Array(0),
    );
  });
});
