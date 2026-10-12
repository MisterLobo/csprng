/**
 * TKT-125q Slice A (AC1 + AC2) — consumer login ceremony: read-before-write
 * gate semantics + consumer-leg arrival at the web client.
 *
 * SCOPE: this spec proves the CLIENT side of the ceremony contract only.
 * The gateway hop (HTTP route → gRPC → Core) is proven by TKT-125o AC6's
 * gateway specs; a web jest spec cannot reach live Core without a venue,
 * so AC1's "real gateway path" is covered here at the HTTP/fetch boundary:
 * the REAL `authApi.fetchWrappedKeys` (real `request()` mapping —
 * `POST /api/v1/auth/wrapped-keys`, `{ kind: 'fetch' }` body, bearer) is
 * driven over a stubbed `fetch` carrying a Core-shaped 11-position payload,
 * and the 11-position mapping is asserted field-by-field at the web client
 * (decision log 2026-10-11: mock-at-fetch-boundary interpretation).
 *
 * Fail-closed regression guard: the TKT-125g temp stub threw at the gateway
 * on the consumer leg (old 8 fields, `stubBytesField` fail-closed) before
 * the web client saw the response. Any regression to those semantics — a
 * client-side completeness gate that throws on empty 6-8, or a client type
 * that drops positions 9-11 — fails this suite: the consumer-leg payloads
 * below MUST arrive whole and WITHOUT throw.
 */

import { authApi, JourneyApiError, type WrappedKeysResponse } from './api';
import {
  hasStoredBlobs,
  runPostJoinCeremonyAndStore,
} from './post-join-ceremony';
import {
  CRK_HANDOFF_ALG,
  CRK_HANDOFF_VERSION,
  __resetStagedCrkHandoffForTests,
  __resetStagedEnrollmentExportKeyForTests,
  stageCrkHandoff,
  stageEnrollmentExportKey,
  takeStagedCrkHandoff,
  type CrkEnrollmentHandoff,
  type WrappedBlobHandoff,
} from '../crk/handoff';
import {
  runPostEnrollmentCeremony,
  type CrkCeremonyContext,
  type CrkCeremonyResult,
} from '../crk/ceremony';
import { loadCryptoBackend, type CryptoBackend } from '../crk/wasm-crypto';

/**
 * TKT-255: the WASM-backed birth path is stubbed at the module boundary.
 * Bare factories (no `requireActual`): the `ceremony ⇄ provider-kek`
 * import cycle only resolves in the normal evaluation order, so spreading
 * the real namespace inside a factory re-enters it mid-cycle (TDZ on
 * `CRK_WRAP_PURPOSE`). The module under test needs exactly
 * `bytesToBase64` (re-implemented here over the platform canonical
 * encoder — equivalent standard-alphabet base64) plus
 * `runPostEnrollmentCeremony` (per-test configured), and
 * `loadCryptoBackend`, so the bare shape is complete. No other suite in
 * this file reaches any of these functions, so existing tests are
 * unaffected.
 */
jest.mock('../crk/wasm-crypto', () => ({ loadCryptoBackend: jest.fn() }));
jest.mock('../crk/ceremony', () => ({
  bytesToBase64: (bytes: Uint8Array): string =>
    Buffer.from(bytes).toString('base64'),
  runPostEnrollmentCeremony: jest.fn(),
}));

/**
 * TKT-261: the staged `sub` and the login subject are DISTINCT literals —
 * an email-shaped staged `sub` (what register stages at enroll-finish) and
 * a UUID-shaped login subject (what the login mint carries). The file
 * previously shared one value ('tenant-sub-123') between the staging
 * fixture and the ceremony run, so a swap of the ceremony ctx source at
 * `post-join-ceremony.ts:163` could not surface: now the ceremony handoff
 * carries the email-shaped staged sub while the store carries the UUID,
 * and the AC1 assertion below pins which one the ceremony consumed.
 */
const ENROLL_EMAIL_SUB = 'enrollee@acme.test';
const LOGIN_SUBJECT_UUID = 'e4f1c2a0-3f6b-4c9e-8a1d-7b2c5d0e9f4a';

/** Non-empty base64 placeholders standing in for real sealed blobs. */
const BLOB_1_5 = {
  wrapped_crk: 'Y3JrLWJsb2Itc2VhbGVk',
  wrapped_crk_nonce: 'Y3JrLW5vbmNlLXNlYWxlZA==',
  wrapped_rootkek: 'cm9vdGtleS1ibG9iLXNlYWxlZA==',
  wrapped_rootkek_nonce: 'cm9vdGtleS1ub25jZS1zZWFsZWQ=',
  rootkek_wrap_salt: 'cm9vdGtleS13cmFwLXNhbHQ=',
} as const;

/** Consumer-leg provider positions: `''` is the LEGAL pre-wrap/absent state. */
const PROVIDER_EMPTY = {
  wrapped_privkey: '',
  wrapped_privkey_nonce: '',
  kek_salt: '',
} as const;

/** Own-data bundle (positions 9-11): present once wrapped. */
const OWN_DATA_SEALED = {
  wrapped_own_data_key: 'b3duLWRhdGEta2V5LWJsb2I=',
  wrapped_own_data_key_nonce: 'b3duLWRhdGEta2V5LW5vbmNl',
  own_data_kek_salt: 'b3duLWRhdGEta2VrLXNhbHQ=',
} as const;

/** Own-data bundle pre-wrap: `''` is legal ("enrolled, not yet wrapped"). */
const OWN_DATA_EMPTY = {
  wrapped_own_data_key: '',
  wrapped_own_data_key_nonce: '',
  own_data_kek_salt: '',
} as const;

/** Sealed row: 1-5 + 6-8 + 9-11 all populated (provider-sealed shape). */
const SEALED_FIXTURE: WrappedKeysResponse = {
  ...BLOB_1_5,
  wrapped_privkey: 'cHJpdmJsb2Itc2VhbGVk',
  wrapped_privkey_nonce: 'cHJpdm5vbmNlLXNlYWxlZA==',
  kek_salt: 'cHJpdi1rZWtzYWx0',
  ...OWN_DATA_SEALED,
};

/** Consumer-sealed row: 1-5 + 9-11 populated, 6-8 empty (legal). */
const CONSUMER_SEALED_FIXTURE: WrappedKeysResponse = {
  ...BLOB_1_5,
  ...PROVIDER_EMPTY,
  ...OWN_DATA_SEALED,
};

/**
 * Consumer row whose own-data key is not yet wrapped: 1-5 populated, 6-8
 * AND 9-11 empty (both legal). The AC1 "9-11 empty-and-legal" shape.
 */
const CONSUMER_OWN_DATA_PENDING_FIXTURE: WrappedKeysResponse = {
  ...BLOB_1_5,
  ...PROVIDER_EMPTY,
  ...OWN_DATA_EMPTY,
};

/**
 * Enrolled-but-unwrapped row: the identity row exists but NO wrap has ever
 * run, so `wrapped_crk` + `wrapped_rootkek` themselves are empty (the gate's
 * two positions) alongside empty 6-8 AND empty 9-11. "1-5 only" in the
 * ticket Background means the identity columns exist as keys — the wrap
 * blobs are absent, which is exactly why the gate yields false and the
 * birth proceeds (ruling recorded in the TKT-125q decision log).
 */
const ENROLLED_UNWRAPPED_FIXTURE: WrappedKeysResponse = {
  wrapped_crk: '',
  wrapped_crk_nonce: '',
  wrapped_rootkek: '',
  wrapped_rootkek_nonce: '',
  rootkek_wrap_salt: '',
  ...PROVIDER_EMPTY,
  ...OWN_DATA_EMPTY,
};

/**
 * Drive the REAL `authApi.fetchWrappedKeys` over a stubbed `fetch`
 * carrying a Core-shaped payload, and return what the web client received.
 * The stub asserts the real request mapping (route, method, kind, bearer).
 */
async function fetchThroughStubbedHttp(
  payload: WrappedKeysResponse,
): Promise<{ received: WrappedKeysResponse; rawBody: unknown }> {
  // jsdom provides no `fetch` — install (and restore) it by assignment.
  // The stub carries only the surface `request()` consumes
  // (`ok` / `status` / `json()`); no real `Response` exists in jsdom.
  const holder = globalThis as { fetch?: typeof fetch };
  const originalFetch = holder.fetch;
  const fetchMock = jest.fn().mockResolvedValue({
    ok: true,
    status: 200,
    json: () => Promise.resolve(payload),
  });
  holder.fetch = fetchMock as unknown as typeof fetch;
  try {
    const received = await authApi.fetchWrappedKeys('consumer-jwt');
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('/api/v1/auth/wrapped-keys');
    expect(init.method).toBe('POST');
    expect(init.headers).toMatchObject({
      Authorization: 'Bearer consumer-jwt',
      'Content-Type': 'application/json',
    });
    const rawBody: unknown = JSON.parse(init.body as string);
    expect(rawBody).toEqual({ kind: 'fetch' });
    return { received, rawBody };
  } finally {
    if (originalFetch === undefined) {
      delete holder.fetch;
    } else {
      holder.fetch = originalFetch;
    }
  }
}

describe('hasStoredBlobs read-before-write gate (AC2a)', () => {
  it('sealed bundle (1-5 + 6-8 + 9-11 populated) → true, birth skipped', () => {
    expect(hasStoredBlobs(SEALED_FIXTURE)).toBe(true);
  });

  it('consumer-sealed bundle (6-8 empty, 9-11 populated) → true, birth skipped', () => {
    expect(hasStoredBlobs(CONSUMER_SEALED_FIXTURE)).toBe(true);
  });

  it('enrolled-unwrapped bundle (6-8 AND 9-11 empty) → false, birth proceeds', () => {
    expect(hasStoredBlobs(ENROLLED_UNWRAPPED_FIXTURE)).toBe(false);
  });

  it('own-data keys absent entirely (pre-125o 8-field shape) → false, never misread as stored', () => {
    const { ...withoutOwnData } = ENROLLED_UNWRAPPED_FIXTURE;
    delete (withoutOwnData as Partial<WrappedKeysResponse>)
      .wrapped_own_data_key;
    delete (withoutOwnData as Partial<WrappedKeysResponse>)
      .wrapped_own_data_key_nonce;
    delete (withoutOwnData as Partial<WrappedKeysResponse>).own_data_kek_salt;
    expect(hasStoredBlobs(withoutOwnData)).toBe(false);
  });
});

describe('failed-read deferral (AC2b)', () => {
  afterEach(() => {
    jest.restoreAllMocks();
    __resetStagedCrkHandoffForTests();
    __resetStagedEnrollmentExportKeyForTests();
  });

  it('fetchWrappedKeys rejects → birth does NOT run, nothing stored, flow continues', async () => {
    // Reach the read leg: staged export key + login token/subject present.
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockRejectedValue(new Error('gateway_unreachable'));
    const storeSpy = jest
      .spyOn(authApi, 'storeWrappedKeys')
      .mockResolvedValue({ stored: true });

    // Must resolve (outer catch defers) — never throw into the login flow.
    await expect(
      runPostJoinCeremonyAndStore({
        token: 'login-jwt',
        subject: LOGIN_SUBJECT_UUID,
        tenantId: 'tenant-abc',
      }),
    ).resolves.toBeUndefined();

    // The gate never saw a partial object: no ceremony staged a handoff…
    expect(takeStagedCrkHandoff()).toBeNull();
    // …and nothing was stored.
    expect(storeSpy).not.toHaveBeenCalled();
  });
});

describe('fetch-404 absence proceeds to birth (TKT-255)', () => {
  afterEach(() => {
    jest.restoreAllMocks();
    (loadCryptoBackend as jest.Mock).mockReset();
    (runPostEnrollmentCeremony as jest.Mock).mockReset();
    __resetStagedCrkHandoffForTests();
    __resetStagedEnrollmentExportKeyForTests();
  });

  const FAKE_BLOB: WrappedBlobHandoff = {
    alg: CRK_HANDOFF_ALG,
    version: CRK_HANDOFF_VERSION,
    wrapKid: 'tenant/test-tenant/crk/test-wrap/v1',
    nonceB64: 'bm9uY2UtYmxvYi0xMg==',
    ctB64: 'Y2lwaGVydGV4dC1ibG9iLXRlc3Q=',
  };

  /**
   * TKT-125r (AC4): the birth handoff's KEK_identity wrap — a DISTINCT
   * blob from FAKE_BLOB (distinct ct AND nonce), so the store assertion
   * below proves the store body carries the handoff's identity position
   * specifically and cannot pass on a re-send of the crk/rootkek values.
   */
  const FAKE_KEK_IDENTITY_BLOB: WrappedBlobHandoff = {
    alg: CRK_HANDOFF_ALG,
    version: CRK_HANDOFF_VERSION,
    wrapKid: 'tenant/test-tenant/kek/identity/v1',
    nonceB64: 'aWRlbnRpdHktbm9uY2UtMTI=',
    ctB64: 'aWRlbnRpdHktYmxvYi1zZWFsZWQ=',
  };

  /** 32 B salt the fake backend deals; the store must carry its base64. */
  const SALT_9 = new Uint8Array(32).fill(9);
  /** `base64(32 × 0x09)` — pinned wire literal, independent of any encoder. */
  const SALT_9_B64 = 'CQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQkJCQk=';
  /**
   * TKT-125s: the backend-drawn rootKEK genesis — the FIRST `random32`
   * draw on the birth path. Deliberately distinct from `SALT_9` (the
   * SECOND draw) so the rootKEK-vs-salt distinction is provable: the
   * pre-125s fake returned a CONSTANT `new Uint8Array(SALT_9)` on every
   * draw, which would make both draws byte-identical.
   */
  const ROOTKEK_5 = new Uint8Array(32).fill(5);

  /**
   * Stand up the birth path behind the read: a fake backend plus a
   * ceremony stub that stages a sealed handoff exactly as the real
   * ceremony would (via the REAL `stageCrkHandoff`).
   */
  function mockBirthPath(): void {
    mockBirthPathWithIdentityBlob(FAKE_KEK_IDENTITY_BLOB);
  }

  /**
   * TKT-125r (AC4): stand up the birth path with an ARBITRARY identity
   * wrap in the staged handoff, so a test can pin that the store
   * transports the handoff's own blob rather than a hardcoded constant.
   */
  function mockBirthPathWithIdentityBlob(
    identityBlob: WrappedBlobHandoff,
  ): void {
    // TKT-125s: SEQUENCED draws — the birth path consumes one `random32`
    // per value (rootKEK first, salt second), so the fake deals a distinct
    // value per call. A constant fake would make both draws byte-identical
    // and the rootKEK-consumption assertion below unprovable.
    const draws = [new Uint8Array(ROOTKEK_5), new Uint8Array(SALT_9)];
    let drawCount = 0;
    (loadCryptoBackend as jest.Mock).mockResolvedValue({
      random32: () => new Uint8Array(draws[Math.min(drawCount++, 1)]),
    } as unknown as CryptoBackend);
    (runPostEnrollmentCeremony as jest.Mock).mockImplementation(
      async (
        _backend: CryptoBackend,
        _exportKey: Uint8Array,
        _rootKEK: Uint8Array,
        ctx: CrkCeremonyContext,
      ): Promise<CrkCeremonyResult> => {
        const staged: CrkEnrollmentHandoff = {
          tenantId: ctx.tenantId,
          sub: ctx.sub,
          // TKT-125r: the handoff's identity wrap is its OWN distinct blob
          // — the store must carry THESE ct/nonce, not another position's.
          wrappedKekIdentity: identityBlob,
          wrappedCrk: FAKE_BLOB,
          wrappedRootKek: FAKE_BLOB,
        };
        stageCrkHandoff(staged);
        return {
          handoff: staged,
          keys: { crk: new Uint8Array(32), kekIdentity: new Uint8Array(32) },
        };
      },
    );
  }

  function runCeremony() {
    return runPostJoinCeremonyAndStore({
      token: 'login-jwt',
      subject: LOGIN_SUBJECT_UUID,
      tenantId: 'tenant-abc',
    });
  }

  it('fetchWrappedKeys 404 keys_not_found → birth runs and store called once (AC1)', async () => {
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockRejectedValue(
        new JourneyApiError('keys_not_found', 'No wrapped keys for user', 404),
      );
    mockBirthPath();
    const storeSpy = jest
      .spyOn(authApi, 'storeWrappedKeys')
      .mockResolvedValue({ stored: true });

    await expect(runCeremony()).resolves.toBeUndefined();

    // The birth ran (ceremony sealed) and the sealed handoff was stored
    // exactly once — the 404 absence is the birth trigger, not a defer.
    expect(runPostEnrollmentCeremony as jest.Mock).toHaveBeenCalledTimes(1);
    expect(storeSpy).toHaveBeenCalledTimes(1);
    expect(storeSpy).toHaveBeenCalledWith(
      {
        user_id: LOGIN_SUBJECT_UUID,
        wrapped_crk: FAKE_BLOB.ctB64,
        wrapped_crk_nonce: FAKE_BLOB.nonceB64,
        // TKT-125r (AC4): the store body carries the handoff's OWN
        // KEK_identity wrap (positions 12-13) VERBATIM — distinct
        // constants from the crk/rootkek blob above, so the assertion
        // cannot pass on a re-send of another position's values.
        wrapped_kek_identity: FAKE_KEK_IDENTITY_BLOB.ctB64,
        wrapped_kek_identity_nonce: FAKE_KEK_IDENTITY_BLOB.nonceB64,
        wrapped_rootkek: FAKE_BLOB.ctB64,
        wrapped_rootkek_nonce: FAKE_BLOB.nonceB64,
        rootkek_wrap_salt: SALT_9_B64,
      },
      'login-jwt',
    );

    // TKT-261: the ceremony ctx consumed the STAGED sub (email-shaped at
    // register; re-bound to the login UUID by the login re-stage in
    // production), never `input.subject` — a swap of the ctx source at
    // post-join-ceremony.ts:163 fails this assertion.
    expect(takeStagedCrkHandoff()?.sub).toBe(ENROLL_EMAIL_SUB);
  });

  it('birth draws a fresh random rootKEK from the backend and passes THAT to the ceremony — never zeros, never the salt draw (TKT-125s AC1)', async () => {
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockRejectedValue(
        new JourneyApiError('keys_not_found', 'No wrapped keys for user', 404),
      );
    mockBirthPath();
    jest.spyOn(authApi, 'storeWrappedKeys').mockResolvedValue({ stored: true });

    await expect(runCeremony()).resolves.toBeUndefined();

    const ceremonyMock = runPostEnrollmentCeremony as jest.Mock;
    expect(ceremonyMock).toHaveBeenCalledTimes(1);
    const ceremonyArgs = ceremonyMock.mock.calls[0] as unknown[];
    const rootKekArg = ceremonyArgs[2] as Uint8Array;
    const saltArg = ceremonyArgs[4] as Uint8Array;
    // The ceremony received the backend's rootKEK draw byte-equal…
    expect(rootKekArg).toEqual(ROOTKEK_5);
    // …distinguished from the salt draw (both go through `random32`)…
    expect(saltArg).toEqual(SALT_9);
    expect(rootKekArg).not.toEqual(saltArg);
    // …and never the pre-TKT-125s zeros placeholder.
    expect(rootKekArg.some((b) => b !== 0)).toBe(true);
    expect(rootKekArg).not.toEqual(new Uint8Array(32));
  });

  it('the store carries the handoff identity wrap VERBATIM — a second, distinct identity blob is transported unchanged (AC4)', async () => {
    // Mutation resistance: the assertion above pins one blob's constants;
    // this case stages a DIFFERENT identity wrap and pins that the store
    // reads the HANDOFF, not a hardcoded value.
    const SECOND_KEK_IDENTITY_BLOB: WrappedBlobHandoff = {
      alg: CRK_HANDOFF_ALG,
      version: CRK_HANDOFF_VERSION,
      wrapKid: 'tenant/test-tenant/kek/identity/v1',
      nonceB64: 'c2Vjb25kLWlkZW50aXR5LW5vbmNl',
      ctB64: 'c2Vjb25kLWlkZW50aXR5LWJsb2I=',
    };
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockRejectedValue(
        new JourneyApiError('keys_not_found', 'No wrapped keys for user', 404),
      );
    mockBirthPathWithIdentityBlob(SECOND_KEK_IDENTITY_BLOB);
    const storeSpy = jest
      .spyOn(authApi, 'storeWrappedKeys')
      .mockResolvedValue({ stored: true });

    await expect(runCeremony()).resolves.toBeUndefined();

    const stored = storeSpy.mock.calls[0]?.[0] as Record<string, unknown>;
    expect(stored['wrapped_kek_identity']).toBe(SECOND_KEK_IDENTITY_BLOB.ctB64);
    expect(stored['wrapped_kek_identity_nonce']).toBe(
      SECOND_KEK_IDENTITY_BLOB.nonceB64,
    );
  });

  const NON_404_CASES: Array<[string, JourneyApiError]> = [
    [
      '502 upstream_error',
      new JourneyApiError('upstream_error', 'Bad gateway', 502),
    ],
    [
      '503 upstream_unavailable',
      new JourneyApiError('upstream_unavailable', 'Service unavailable', 503),
    ],
    [
      '401 unauthorized',
      new JourneyApiError('unauthorized', 'Unauthorized', 401),
    ],
  ];

  it.each(NON_404_CASES)(
    'fetchWrappedKeys %s → still defers: no birth, no store (AC3)',
    async (_label, err) => {
      stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
      jest.spyOn(authApi, 'fetchWrappedKeys').mockRejectedValue(err);
      const storeSpy = jest
        .spyOn(authApi, 'storeWrappedKeys')
        .mockResolvedValue({ stored: true });

      // Must resolve (outer catch defers) — never throw into the login flow.
      await expect(runCeremony()).resolves.toBeUndefined();

      // Unknown state, not absence: the birth never started…
      expect(loadCryptoBackend as jest.Mock).not.toHaveBeenCalled();
      expect(runPostEnrollmentCeremony as jest.Mock).not.toHaveBeenCalled();
      expect(takeStagedCrkHandoff()).toBeNull();
      // …and nothing was stored.
      expect(storeSpy).not.toHaveBeenCalled();
    },
  );
});

describe('consumer-leg fetch arrival at the web client (AC1)', () => {
  afterEach(() => {
    jest.restoreAllMocks();
  });

  it('consumer-sealed payload (6-8 empty, 9-11 present) arrives whole — no throw', async () => {
    const { received } = await fetchThroughStubbedHttp(CONSUMER_SEALED_FIXTURE);

    // Positions 1-5 present.
    expect(received.wrapped_crk).toBe(BLOB_1_5.wrapped_crk);
    expect(received.wrapped_crk_nonce).toBe(BLOB_1_5.wrapped_crk_nonce);
    expect(received.wrapped_rootkek).toBe(BLOB_1_5.wrapped_rootkek);
    expect(received.wrapped_rootkek_nonce).toBe(BLOB_1_5.wrapped_rootkek_nonce);
    expect(received.rootkek_wrap_salt).toBe(BLOB_1_5.rootkek_wrap_salt);
    // Positions 6-8 empty AND legal — arrival without throw is the
    // fail-closed regression guard (the old stub threw here).
    expect(received.wrapped_privkey).toBe('');
    expect(received.wrapped_privkey_nonce).toBe('');
    expect(received.kek_salt).toBe('');
    // Positions 9-11 ARRIVE at the web client (the gap AC1 owns —
    // TKT-125o AC6 proved them only to the gateway edge DTO).
    expect(received.wrapped_own_data_key).toBe(
      OWN_DATA_SEALED.wrapped_own_data_key,
    );
    expect(received.wrapped_own_data_key_nonce).toBe(
      OWN_DATA_SEALED.wrapped_own_data_key_nonce,
    );
    expect(received.own_data_kek_salt).toBe(OWN_DATA_SEALED.own_data_kek_salt);
  });

  it('consumer own-data-pending payload (1-5 present, 9-11 empty-and-legal) arrives whole — no throw', async () => {
    const { received } = await fetchThroughStubbedHttp(
      CONSUMER_OWN_DATA_PENDING_FIXTURE,
    );

    expect(received.wrapped_crk).toBe(BLOB_1_5.wrapped_crk);
    expect(received.wrapped_rootkek).toBe(BLOB_1_5.wrapped_rootkek);
    expect(received.wrapped_privkey).toBe('');
    // Positions 9-11 empty is the legal pre-wrap state, NOT an error and
    // NOT the generic miss — the client must carry the empties, not throw.
    expect(received.wrapped_own_data_key).toBe('');
    expect(received.wrapped_own_data_key_nonce).toBe('');
    expect(received.own_data_kek_salt).toBe('');
  });
});

/**
 * TKT-125r (AC5d): the read-before-write gate pins the sealed-but-legless
 * rule. A row sealed BEFORE this ticket carries positions 1-5 (crk +
 * rootkek) sealed and the identity positions (12-13) empty — the identity
 * leg had no column then. The gate MUST read only crk + rootkek, so such a
 * row does NOT re-birth: a second birth would overwrite the stored wraps
 * with a fresh random hierarchy and orphan the keys the user already has.
 */
describe('hasStoredBlobs — sealed-but-legless rows do NOT re-birth (AC5d)', () => {
  /** A row sealed before TKT-125r: 1-5 sealed, identity positions empty. */
  const SEALED_BUT_LEGLESS_FIXTURE: WrappedKeysResponse = {
    ...BLOB_1_5,
    ...PROVIDER_EMPTY,
    ...OWN_DATA_EMPTY,
    wrapped_kek_identity: '',
    wrapped_kek_identity_nonce: '',
  };

  afterEach(() => {
    jest.restoreAllMocks();
    (loadCryptoBackend as jest.Mock).mockReset();
    (runPostEnrollmentCeremony as jest.Mock).mockReset();
    __resetStagedCrkHandoffForTests();
    __resetStagedEnrollmentExportKeyForTests();
  });

  it('crk + rootkek sealed with the identity positions empty → true, birth skipped', () => {
    expect(hasStoredBlobs(SEALED_BUT_LEGLESS_FIXTURE)).toBe(true);
  });

  it('identity positions sealed but crk + rootkek empty → false — the gate never reads the identity positions', () => {
    const identityOnly: WrappedKeysResponse = {
      ...ENROLLED_UNWRAPPED_FIXTURE,
      wrapped_kek_identity: 'aWRlbnRpdHktYmxvYi1zZWFsZWQ=',
      wrapped_kek_identity_nonce: 'aWRlbnRpdHktbm9uY2UtMTI=',
    };
    expect(hasStoredBlobs(identityOnly)).toBe(false);
  });

  it('a fetch returning sealed-but-legless runs NO birth and stores nothing', async () => {
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockResolvedValue(SEALED_BUT_LEGLESS_FIXTURE);
    const storeSpy = jest
      .spyOn(authApi, 'storeWrappedKeys')
      .mockResolvedValue({ stored: true });

    await expect(
      runPostJoinCeremonyAndStore({
        token: 'login-jwt',
        subject: LOGIN_SUBJECT_UUID,
        tenantId: 'tenant-abc',
      }),
    ).resolves.toBeUndefined();

    // The gate found blobs and stopped: no ceremony, no store — a
    // sealed-but-legless row must never be re-birthed.
    expect(loadCryptoBackend as jest.Mock).not.toHaveBeenCalled();
    expect(runPostEnrollmentCeremony as jest.Mock).not.toHaveBeenCalled();
    expect(takeStagedCrkHandoff()).toBeNull();
    expect(storeSpy).not.toHaveBeenCalled();
  });
});
