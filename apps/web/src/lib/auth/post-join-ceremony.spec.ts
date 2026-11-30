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
  loginUnwrap,
  runPostEnrollmentCeremony,
  type CrkCeremonyContext,
  type CrkCeremonyResult,
  type LoginUnwrapResult,
} from '../crk/ceremony';
import { loadCryptoBackend, type CryptoBackend } from '../crk/wasm-crypto';
import { provisionProviderKeys } from '../crk/provision-provider-keys';

/**
 * TKT-255: the WASM-backed birth path is stubbed at the module boundary.
 * Bare factories (no `requireActual`): the `ceremony ⇄ provider-kek`
 * import cycle only resolves in the normal evaluation order, so spreading
 * the real namespace inside a factory re-enters it mid-cycle (TDZ on
 * `CRK_WRAP_PURPOSE`). The module under test needs exactly
 * `bytesToBase64` (re-implemented here over the platform canonical
 * encoder — equivalent standard-alphabet base64),
 * `base64ToBytes` (its inverse, for the sealed-path unwrap input),
 * `runPostEnrollmentCeremony` (per-test configured), and `loginUnwrap`
 * (per-test configured on the sealed path), plus `loadCryptoBackend`, so
 * the bare shape is complete. No other suite in this file reaches any of
 * these functions, so existing tests are unaffected.
 */
jest.mock('../crk/wasm-crypto', () => ({ loadCryptoBackend: jest.fn() }));
jest.mock('../crk/ceremony', () => ({
  bytesToBase64: (bytes: Uint8Array): string =>
    Buffer.from(bytes).toString('base64'),
  base64ToBytes: (b64: string): Uint8Array => Buffer.from(b64, 'base64'),
  runPostEnrollmentCeremony: jest.fn(),
  loginUnwrap: jest.fn(),
}));
/**
 * TKT-343: the provider-leg helper is stubbed at the module boundary
 * (bare factory, same cycle discipline as above). The module under
 * test needs only its call signature; the helper's own contract
 * (four blobs, no private-key leak) is pinned by
 * `provision-provider-keys.spec.ts`, not re-proven here.
 */
jest.mock('../crk/provision-provider-keys', () => ({
  provisionProviderKeys: jest.fn(),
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

/**
 * Non-empty base64 placeholders standing in for real sealed blobs.
 */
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

/**
 * TKT-125u: the birth-path fixtures and stubs below are shared by BOTH the
 * `fetch-404 absence proceeds to birth` suite (TKT-255 + TKT-125r + TKT-125s)
 * and the `own-data store body` suite (TKT-125u), so they live at module
 * scope. Hoisting them changed no existing assertion — every use is
 * identical.
 */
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
 * TKT-125s: SEQUENCED draws — the birth path consumes one `random32`
 * per value (rootKEK first, salt second), so the fake deals a distinct
 * value per call. A constant fake would make both draws byte-identical
 * and the rootKEK-consumption assertion unprovable.
 */
function mockSequencedDraws(): void {
  const draws = [new Uint8Array(ROOTKEK_5), new Uint8Array(SALT_9)];
  let drawCount = 0;
  (loadCryptoBackend as jest.Mock).mockResolvedValue({
    random32: () => new Uint8Array(draws[Math.min(drawCount++, 1)]),
  } as unknown as CryptoBackend);
}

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
function mockBirthPathWithIdentityBlob(identityBlob: WrappedBlobHandoff): void {
  mockSequencedDraws();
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
        // TKT-125u: the pre-own-data birth path stages no own-data leg, so
        // the result carries none. Kept structurally complete so the store
        // body's optional-spread sees `undefined`, not a crash.
        ownData: undefined,
      };
    },
  );
}

/**
 * TKT-125u (AC6): stand up the birth path with ARBITRARY own-data
 * positions in the staged handoff, so a test can pin that the store
 * transports the handoff's OWN wrap/nonce/salt rather than hardcoded
 * constants. The same distinct-blob discipline as the TKT-125r identity
 * case above.
 */
function mockBirthPathWithOwnData(
  ownDataWrap: WrappedBlobHandoff,
  ownDataSaltB64: string,
): void {
  mockSequencedDraws();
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
        wrappedKekIdentity: FAKE_KEK_IDENTITY_BLOB,
        wrappedCrk: FAKE_BLOB,
        wrappedRootKek: FAKE_BLOB,
        // TKT-125u: the birth handoff's own-data leg — its OWN distinct
        // wrap and its OWN salt, so the store assertion proves the store
        // carries THESE values and cannot pass on another position's.
        wrappedOwnDataKey: ownDataWrap,
        ownDataKEKSaltB64: ownDataSaltB64,
      };
      stageCrkHandoff(staged);
      return {
        handoff: staged,
        keys: { crk: new Uint8Array(32), kekIdentity: new Uint8Array(32) },
        // The plaintext KEK is deliberately NOT returned by the store
        // path — `runOwnDataLeg` dropped it at derivation time.
        ownData: {
          wrappedOwnDataKey: ownDataWrap,
          ownDataKekSalt: new Uint8Array(Buffer.from(ownDataSaltB64, 'base64')),
        },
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

describe('fetch-404 absence proceeds to birth (TKT-255)', () => {
  afterEach(() => {
    jest.restoreAllMocks();
    (loadCryptoBackend as jest.Mock).mockReset();
    (runPostEnrollmentCeremony as jest.Mock).mockReset();
    __resetStagedCrkHandoffForTests();
    __resetStagedEnrollmentExportKeyForTests();
  });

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

/**
 * TKT-125u (AC10) — the re-birth ruling pinned.
 *
 * The 2026-10-12 decision-log row rules the own-data positions stay OUTSIDE
 * `hasStoredBlobs`. This suite pins the consequence: a row sealed on
 * crk+rootkek but NULL on the own-data columns — i.e. a row sealed BEFORE
 * this ticket — must read as STORED, so it is never re-birthed. Gating on
 * the own-data positions too would re-birth every pre-ticket sealed row,
 * replacing the user's whole random hierarchy and orphaning every key they
 * hold. The ruling and its reasoning live in the ticket's decision log;
 * these cases are the machine-checkable half.
 */
describe('hasStoredBlobs — the own-data positions stay OUTSIDE the re-birth gate (TKT-125u AC10)', () => {
  /** A row sealed before TKT-125u: 1-5 sealed, own-data 9-11 NULL. */
  const SEALED_BUT_OWN_DATA_LEGLESS: WrappedKeysResponse = {
    ...BLOB_1_5,
    ...PROVIDER_EMPTY,
    ...OWN_DATA_EMPTY,
    wrapped_kek_identity: 'aWRlbnRpdHktYmxvYi1zZWFsZWQ=',
    wrapped_kek_identity_nonce: 'aWRlbnRpdHktbm9uY2UtMTI=',
  };

  afterEach(() => {
    jest.restoreAllMocks();
    (loadCryptoBackend as jest.Mock).mockReset();
    (runPostEnrollmentCeremony as jest.Mock).mockReset();
    __resetStagedCrkHandoffForTests();
    __resetStagedEnrollmentExportKeyForTests();
  });

  it('crk + rootkek sealed with the own-data positions empty → true: NOT re-birthed', () => {
    expect(hasStoredBlobs(SEALED_BUT_OWN_DATA_LEGLESS)).toBe(true);
  });

  it('the own-data positions SEALED but crk + rootkek empty → false: the gate never reads them', () => {
    const ownDataOnly: WrappedKeysResponse = {
      ...ENROLLED_UNWRAPPED_FIXTURE,
      ...OWN_DATA_SEALED,
    };
    // A row whose only non-empty positions are the own-data triplet is NOT
    // a stored row by this gate's definition — it is an enrolled,
    // never-birthed identity, so the birth proceeds. Naming the own-data
    // positions here would break the ruling.
    expect(hasStoredBlobs(ownDataOnly)).toBe(false);
  });

  it('a fetch returning a sealed-but-own-data-legless row runs NO birth and stores nothing', async () => {
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockResolvedValue(SEALED_BUT_OWN_DATA_LEGLESS);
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

    // No ceremony, no store: the pre-ticket row is read as STORED. A
    // re-birth here would replace the user's wraps with a fresh random
    // hierarchy and orphan their keys — the exact failure the ruling
    // prevents, and the reason the gate reads crk+rootkek only.
    expect(loadCryptoBackend as jest.Mock).not.toHaveBeenCalled();
    expect(runPostEnrollmentCeremony as jest.Mock).not.toHaveBeenCalled();
    expect(takeStagedCrkHandoff()).toBeNull();
    expect(storeSpy).not.toHaveBeenCalled();
  });
});

/**
 * TKT-125u (AC6 + AC7 + AC8): the own-data store body.
 *
 * The birth handoff's own-data leg (positions 9-11 — wrap, nonce, salt)
 * must reach the gateway VERBATIM, byte-for-byte equal to the values the
 * ceremony staged, alongside positions 1-5 and the identity pair. The salt
 * is non-secret and MUST travel (the derivation is HKDF over the CRK with
 * that salt); the plaintext KEK must NOT.
 *
 * AC7 is the torn-store half: a handoff carrying only the wrap (no salt) or
 * only the salt (no wrap) must store the surviving positions and OMIT the
 * missing one — never fabricate, never default to `''`, never crash.
 */
describe('own-data store body — verbatim transport (TKT-125u AC6/AC7/AC8)', () => {
  /**
   * A DISTINCT own-data wrap: different ct AND nonce from every other blob
   * in this file, so no assertion can pass on a re-send of another
   * position's value.
   */
  const OWN_DATA_WRAP: WrappedBlobHandoff = {
    alg: CRK_HANDOFF_ALG,
    version: CRK_HANDOFF_VERSION,
    wrapKid: 'tenant/test-tenant/kek/wrapped-own-data-key/v1',
    nonceB64: 'b3duZGF0YS1ub25jZS0xMg==',
    ctB64: 'b3duZGF0YS1jaXBoZXJ0ZXh0',
  };

  /**
   * 32 B of 0x2a, base64 — the handoff's own salt, distinct from SALT_9.
   * The wire literal is PINNED (computed once, independently of any
   * encoder) so the byte-equality assertion cannot pass on a broken
   * encoder. NOTE: `Uint8Array#toString('base64')` is NOT a thing — it
   * silently degrades to `String(x)`, which is why this is a literal.
   */
  const OWN_DATA_SALT = new Uint8Array(32).fill(0x2a);
  const OWN_DATA_SALT_B64 = 'KioqKioqKioqKioqKioqKioqKioqKioqKioqKioqKio=';

  afterEach(() => {
    jest.restoreAllMocks();
    (loadCryptoBackend as jest.Mock).mockReset();
    (runPostEnrollmentCeremony as jest.Mock).mockReset();
    __resetStagedCrkHandoffForTests();
    __resetStagedEnrollmentExportKeyForTests();
  });

  it('the store body carries the handoff own-data wrap + nonce + salt VERBATIM (AC6)', async () => {
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockRejectedValue(
        new JourneyApiError('keys_not_found', 'No wrapped keys for user', 404),
      );
    mockBirthPathWithOwnData(OWN_DATA_WRAP, OWN_DATA_SALT_B64);
    const storeSpy = jest
      .spyOn(authApi, 'storeWrappedKeys')
      .mockResolvedValue({ stored: true });

    await expect(runCeremony()).resolves.toBeUndefined();

    const stored = storeSpy.mock.calls[0]?.[0] as Record<string, unknown>;
    // AC6's verbatim bar, measured BYTE-EQUAL after base64 decode — not
    // string equality alone, which could pass on two encodings of
    // different bytes.
    expect(
      Buffer.from(stored['wrapped_own_data_key'] as string, 'base64'),
    ).toEqual(Buffer.from(OWN_DATA_WRAP.ctB64, 'base64'));
    expect(
      Buffer.from(stored['wrapped_own_data_key_nonce'] as string, 'base64'),
    ).toEqual(Buffer.from(OWN_DATA_WRAP.nonceB64, 'base64'));
    expect(
      Buffer.from(stored['own_data_kek_salt'] as string, 'base64'),
    ).toEqual(OWN_DATA_SALT);
    // String form too, so a base64 canonicalisation change is caught.
    expect(stored['wrapped_own_data_key']).toBe(OWN_DATA_WRAP.ctB64);
    expect(stored['wrapped_own_data_key_nonce']).toBe(OWN_DATA_WRAP.nonceB64);
    expect(stored['own_data_kek_salt']).toBe(OWN_DATA_SALT_B64);
  });

  it('the own-data positions ride ALONGSIDE positions 1-5 and the identity pair — never in place of them (AC6)', async () => {
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockRejectedValue(
        new JourneyApiError('keys_not_found', 'No wrapped keys for user', 404),
      );
    mockBirthPathWithOwnData(OWN_DATA_WRAP, OWN_DATA_SALT_B64);
    const storeSpy = jest
      .spyOn(authApi, 'storeWrappedKeys')
      .mockResolvedValue({ stored: true });

    await expect(runCeremony()).resolves.toBeUndefined();

    // The whole 11-field body, pinned exactly: positions 1-5, the identity
    // pair, and the own-data triplet all present, none clobbered.
    expect(storeSpy.mock.calls[0]?.[0]).toEqual({
      user_id: LOGIN_SUBJECT_UUID,
      wrapped_crk: FAKE_BLOB.ctB64,
      wrapped_crk_nonce: FAKE_BLOB.nonceB64,
      wrapped_kek_identity: FAKE_KEK_IDENTITY_BLOB.ctB64,
      wrapped_kek_identity_nonce: FAKE_KEK_IDENTITY_BLOB.nonceB64,
      wrapped_rootkek: FAKE_BLOB.ctB64,
      wrapped_rootkek_nonce: FAKE_BLOB.nonceB64,
      rootkek_wrap_salt: SALT_9_B64,
      wrapped_own_data_key: OWN_DATA_WRAP.ctB64,
      wrapped_own_data_key_nonce: OWN_DATA_WRAP.nonceB64,
      own_data_kek_salt: OWN_DATA_SALT_B64,
    });
  });

  it('the salt is byte-equal to the one the derivation consumed — never re-drawn (AC6, the load-bearing half)', async () => {
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockRejectedValue(
        new JourneyApiError('keys_not_found', 'No wrapped keys for user', 404),
      );
    mockBirthPathWithOwnData(OWN_DATA_WRAP, OWN_DATA_SALT_B64);
    const storeSpy = jest
      .spyOn(authApi, 'storeWrappedKeys')
      .mockResolvedValue({ stored: true });

    await expect(runCeremony()).resolves.toBeUndefined();

    // The backend's salt draw (SALT_9) is a DIFFERENT value from the
    // own-data salt (0x2a) on purpose: if the store body ever carried the
    // wrong draw, this catches it.
    const stored = storeSpy.mock.calls[0]?.[0] as Record<string, unknown>;
    expect(stored['own_data_kek_salt']).not.toBe(SALT_9_B64);
    expect(
      Buffer.from(stored['own_data_kek_salt'] as string, 'base64'),
    ).toEqual(OWN_DATA_SALT);
  });

  /**
   * AC7's frontend half — the S4 one-presence-predicate ruling applied at
   * the store body: the three own-data positions travel together or not at
   * all. A HALF-staged handoff (wrap without salt, or salt without wrap)
   * must post NONE of the three, because a torn row is non-NULL and
   * therefore reads as a sealed wrap that can never be opened — the
   * decision log's 2026-10-12 S4 row calls that out as the sharpest clobber
   * the triplet can take, and the backend writer implements the same
   * all-or-none predicate in SQL. The store body is where the client half
   * of that predicate lives.
   */
  it('a handoff with the wrap but NO salt posts NONE of the three — never a torn row (AC7/S4)', async () => {
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockRejectedValue(
        new JourneyApiError('keys_not_found', 'No wrapped keys for user', 404),
      );
    mockSequencedDraws();
    (runPostEnrollmentCeremony as jest.Mock).mockImplementation(
      async (ctx: CrkCeremonyContext): Promise<CrkCeremonyResult> => {
        const staged: CrkEnrollmentHandoff = {
          tenantId: ctx.tenantId,
          sub: ctx.sub,
          wrappedKekIdentity: FAKE_KEK_IDENTITY_BLOB,
          wrappedCrk: FAKE_BLOB,
          wrappedRootKek: FAKE_BLOB,
          wrappedOwnDataKey: OWN_DATA_WRAP,
          // ownDataKEKSaltB64 deliberately absent — the torn shape.
        };
        stageCrkHandoff(staged);
        return {
          handoff: staged,
          keys: { crk: new Uint8Array(32), kekIdentity: new Uint8Array(32) },
          ownData: undefined,
        };
      },
    );
    const storeSpy = jest
      .spyOn(authApi, 'storeWrappedKeys')
      .mockResolvedValue({ stored: true });

    await expect(runCeremony()).resolves.toBeUndefined();

    const stored = storeSpy.mock.calls[0]?.[0] as Record<string, unknown>;
    // ALL THREE omitted — the backend's COALESCE then leaves the sealed
    // columns untouched rather than minting a torn row.
    expect('wrapped_own_data_key' in stored).toBe(false);
    expect('wrapped_own_data_key_nonce' in stored).toBe(false);
    expect('own_data_kek_salt' in stored).toBe(false);
    // Positions 1-5 and the identity pair still carried: the birth itself
    // succeeded, only the own-data leg is withheld.
    expect(stored['wrapped_crk']).toBe(FAKE_BLOB.ctB64);
    expect(stored['wrapped_rootkek']).toBe(FAKE_BLOB.ctB64);
    expect(stored['rootkek_wrap_salt']).toBe(SALT_9_B64);
    expect(stored['wrapped_kek_identity']).toBe(FAKE_KEK_IDENTITY_BLOB.ctB64);
  });

  it('a handoff with the salt but NO wrap posts NONE of the three — never a torn row (AC7/S4)', async () => {
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockRejectedValue(
        new JourneyApiError('keys_not_found', 'No wrapped keys for user', 404),
      );
    mockSequencedDraws();
    (runPostEnrollmentCeremony as jest.Mock).mockImplementation(
      async (ctx: CrkCeremonyContext): Promise<CrkCeremonyResult> => {
        const staged: CrkEnrollmentHandoff = {
          tenantId: ctx.tenantId,
          sub: ctx.sub,
          wrappedKekIdentity: FAKE_KEK_IDENTITY_BLOB,
          wrappedCrk: FAKE_BLOB,
          wrappedRootKek: FAKE_BLOB,
          ownDataKEKSaltB64: OWN_DATA_SALT_B64,
          // wrappedOwnDataKey deliberately absent — the torn shape.
        };
        stageCrkHandoff(staged);
        return {
          handoff: staged,
          keys: { crk: new Uint8Array(32), kekIdentity: new Uint8Array(32) },
          ownData: undefined,
        };
      },
    );
    const storeSpy = jest
      .spyOn(authApi, 'storeWrappedKeys')
      .mockResolvedValue({ stored: true });

    await expect(runCeremony()).resolves.toBeUndefined();

    const stored = storeSpy.mock.calls[0]?.[0] as Record<string, unknown>;
    expect('wrapped_own_data_key' in stored).toBe(false);
    expect('wrapped_own_data_key_nonce' in stored).toBe(false);
    expect('own_data_kek_salt' in stored).toBe(false);
    expect(stored['wrapped_crk']).toBe(FAKE_BLOB.ctB64);
    expect(stored['rootkek_wrap_salt']).toBe(SALT_9_B64);
  });

  it('a pre-ticket handoff with NO own-data positions at all stores cleanly, omitting all three (AC6 optional-store)', async () => {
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

    const stored = storeSpy.mock.calls[0]?.[0] as Record<string, unknown>;
    // A client built before this ticket posts only positions 1-5 and is
    // never refused; the gateway skips the own-data columns.
    expect('wrapped_own_data_key' in stored).toBe(false);
    expect('wrapped_own_data_key_nonce' in stored).toBe(false);
    expect('own_data_kek_salt' in stored).toBe(false);
    // Positions 1-5 still carried.
    expect(stored['wrapped_crk']).toBe(FAKE_BLOB.ctB64);
    expect(stored['wrapped_rootkek']).toBe(FAKE_BLOB.ctB64);
    expect(stored['rootkek_wrap_salt']).toBe(SALT_9_B64);
  });

  it('the posted body names NO field that carries the plaintext KEK (AC8)', async () => {
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockRejectedValue(
        new JourneyApiError('keys_not_found', 'No wrapped keys for user', 404),
      );
    mockBirthPathWithOwnData(OWN_DATA_WRAP, OWN_DATA_SALT_B64);
    const storeSpy = jest
      .spyOn(authApi, 'storeWrappedKeys')
      .mockResolvedValue({ stored: true });

    await expect(runCeremony()).resolves.toBeUndefined();

    const stored = storeSpy.mock.calls[0]?.[0] as Record<string, unknown>;
    const fields = Object.keys(stored).sort();
    // The ONLY own-data KEK-adjacent field is the non-secret SALT. There
    // is no `own_data_kek`, no `ownDataKek`, no plaintext key field. Every
    // other kek-named field is a WRAP (a blob, never the key).
    expect(fields.filter((f) => /kek/i.test(f))).toEqual([
      'own_data_kek_salt',
      'rootkek_wrap_salt',
      'wrapped_kek_identity',
      'wrapped_kek_identity_nonce',
      'wrapped_rootkek',
      'wrapped_rootkek_nonce',
    ]);
    expect(fields).not.toContain('own_data_kek');
    expect(fields).not.toContain('ownDataKek');
    // No field name is a bare (unwrapped) key name.
    expect(fields).not.toContain('kek');
    expect(fields).not.toContain('own_data_key');
  });
});

/**
 * TKT-343: the provider leg inside `runPostJoinCeremonyAndStore`.
 * The ceremony mock here returns a DISTINCT CRK fill (0xAB) so the
 * provisioning assertion proves the helper received the
 * ceremony-returned CRK, not a re-drawn or zero value.
 *
 * The leg is INDEPENDENT of the consumer birth branch: the sealed-row
 * cases below prove a already-sealed `users` bundle does not gate it —
 * the CRK is then recovered by unwrapping the stored bundle (a DISTINCT
 * 0xCD fill), never by re-birthing.
 */
describe('provider LT keypair provisioning leg (TKT-343)', () => {
  const PROVIDER_CRK = new Uint8Array(32).fill(0xab);
  let seenBackend: unknown;

  function mockBirthPathWithProviderCrk(): void {
    mockSequencedDraws();
    (runPostEnrollmentCeremony as jest.Mock).mockImplementation(
      async (
        backend: CryptoBackend,
        _exportKey: Uint8Array,
        _rootKEK: Uint8Array,
        ctx: CrkCeremonyContext,
      ): Promise<CrkCeremonyResult> => {
        seenBackend = backend;
        const staged: CrkEnrollmentHandoff = {
          tenantId: ctx.tenantId,
          sub: ctx.sub,
          wrappedKekIdentity: FAKE_KEK_IDENTITY_BLOB,
          wrappedCrk: FAKE_BLOB,
          wrappedRootKek: FAKE_BLOB,
        };
        stageCrkHandoff(staged);
        return {
          handoff: staged,
          keys: { crk: PROVIDER_CRK, kekIdentity: new Uint8Array(32) },
          ownData: undefined,
        };
      },
    );
  }

  function stageBirthPreconditions(): void {
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockRejectedValue(
        new JourneyApiError('keys_not_found', 'No wrapped keys for user', 404),
      );
    mockBirthPathWithProviderCrk();
    jest.spyOn(authApi, 'storeWrappedKeys').mockResolvedValue({ stored: true });
  }

  afterEach(() => {
    jest.restoreAllMocks();
    (loadCryptoBackend as jest.Mock).mockReset();
    (runPostEnrollmentCeremony as jest.Mock).mockReset();
    (loginUnwrap as jest.Mock).mockReset();
    (provisionProviderKeys as jest.Mock).mockReset();
    __resetStagedCrkHandoffForTests();
    __resetStagedEnrollmentExportKeyForTests();
  });

  it('provider LT keypair provisions from the ceremony CRK when the flag is set', async () => {
    stageBirthPreconditions();
    (provisionProviderKeys as jest.Mock).mockResolvedValue({
      pubkey_len: 32,
      wrapped_privkey_len: 48,
      wrapped_privkey_nonce_len: 12,
      kek_salt_len: 32,
    });

    await expect(
      runPostJoinCeremonyAndStore({
        token: 'login-jwt',
        subject: LOGIN_SUBJECT_UUID,
        tenantId: 'tenant-abc',
        provisionProviderKeys: true,
      }),
    ).resolves.toBeUndefined();

    // Consumer store first (landed), provider leg second.
    expect(authApi.storeWrappedKeys).toHaveBeenCalledTimes(1);
    expect(provisionProviderKeys).toHaveBeenCalledTimes(1);
    expect(
      (authApi.storeWrappedKeys as jest.Mock).mock.invocationCallOrder[0],
    ).toBeLessThan(
      (provisionProviderKeys as jest.Mock).mock.invocationCallOrder[0],
    );
    // (backend, ceremony CRK, tenantId hint, STAGED sub — never the
    // users-row subject).
    expect(provisionProviderKeys).toHaveBeenCalledWith(
      seenBackend,
      PROVIDER_CRK,
      'tenant-abc',
      ENROLL_EMAIL_SUB,
    );
  });

  it('provider leg skipped when flag absent — consumer birth unchanged', async () => {
    stageBirthPreconditions();
    (provisionProviderKeys as jest.Mock).mockResolvedValue({
      pubkey_len: 32,
      wrapped_privkey_len: 48,
      wrapped_privkey_nonce_len: 12,
      kek_salt_len: 32,
    });

    await expect(runCeremony()).resolves.toBeUndefined();

    expect(authApi.storeWrappedKeys).toHaveBeenCalledTimes(1);
    expect(provisionProviderKeys).not.toHaveBeenCalled();
  });

  it('provider provisioning failure defers — helper resolves, consumer store landed', async () => {
    stageBirthPreconditions();
    (provisionProviderKeys as jest.Mock).mockRejectedValue(
      new Error('provider store unavailable'),
    );

    await expect(
      runPostJoinCeremonyAndStore({
        token: 'login-jwt',
        subject: LOGIN_SUBJECT_UUID,
        tenantId: 'tenant-abc',
        provisionProviderKeys: true,
      }),
    ).resolves.toBeUndefined();

    // The consumer bundle was already stored before the provider leg
    // ran; its failure is swallowed by the shared defer.
    expect(authApi.storeWrappedKeys).toHaveBeenCalledTimes(1);
    expect(provisionProviderKeys).toHaveBeenCalledTimes(1);
  });

  it('sealed row — birth skipped but provider provisioning STILL runs from the unwrap-recovered CRK', async () => {
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockResolvedValue(CONSUMER_SEALED_FIXTURE);
    const storeSpy = jest
      .spyOn(authApi, 'storeWrappedKeys')
      .mockResolvedValue({ stored: true });
    const backend = { random32: jest.fn() } as unknown as CryptoBackend;
    (loadCryptoBackend as jest.Mock).mockResolvedValue(backend);
    // A DISTINCT fill (0xCD) from the birth path's PROVIDER_CRK (0xAB), so
    // the assertion proves the leg consumed the UNWRAP-returned CRK.
    const UNWRAPPED_CRK = new Uint8Array(32).fill(0xcd);
    (loginUnwrap as jest.Mock).mockResolvedValue({
      rootKEK: new Uint8Array(32),
      kekIdentity: new Uint8Array(32),
      crk: UNWRAPPED_CRK,
    } satisfies LoginUnwrapResult);
    (provisionProviderKeys as jest.Mock).mockResolvedValue({
      pubkey_len: 32,
      wrapped_privkey_len: 48,
      wrapped_privkey_nonce_len: 12,
      kek_salt_len: 32,
    });

    await expect(
      runPostJoinCeremonyAndStore({
        token: 'login-jwt',
        subject: LOGIN_SUBJECT_UUID,
        tenantId: 'tenant-abc',
        provisionProviderKeys: true,
      }),
    ).resolves.toBeUndefined();

    // The consumer read-before-write is unchanged: a sealed row is never
    // re-birthed and never re-stored.
    expect(runPostEnrollmentCeremony as jest.Mock).not.toHaveBeenCalled();
    expect(storeSpy).not.toHaveBeenCalled();
    // The provider leg ran ANYWAY — the sealed consumer row does not gate
    // it — from the CRK the unwrap recovered, with the staged sub (never
    // the users-row subject) and the login-echoed tenant hint.
    expect(loginUnwrap).toHaveBeenCalledTimes(1);
    expect(loginUnwrap).toHaveBeenCalledWith(
      backend,
      { tenantId: 'tenant-abc', sub: ENROLL_EMAIL_SUB },
      expect.objectContaining({
        exportKey: new Uint8Array(32).fill(7),
        rootKekWrapSalt: Buffer.from(
          CONSUMER_SEALED_FIXTURE.rootkek_wrap_salt,
          'base64',
        ),
      }),
    );
    expect(provisionProviderKeys).toHaveBeenCalledTimes(1);
    expect(provisionProviderKeys).toHaveBeenCalledWith(
      backend,
      UNWRAPPED_CRK,
      'tenant-abc',
      ENROLL_EMAIL_SUB,
    );
  });

  it('sealed row, flag absent → no unwrap, no provisioning (consumer path unchanged)', async () => {
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockResolvedValue(CONSUMER_SEALED_FIXTURE);
    const storeSpy = jest
      .spyOn(authApi, 'storeWrappedKeys')
      .mockResolvedValue({ stored: true });

    await expect(runCeremony()).resolves.toBeUndefined();

    expect(loginUnwrap).not.toHaveBeenCalled();
    expect(provisionProviderKeys).not.toHaveBeenCalled();
    expect(runPostEnrollmentCeremony as jest.Mock).not.toHaveBeenCalled();
    expect(storeSpy).not.toHaveBeenCalled();
  });

  it('sealed row unwrap failure → provider leg defers, helper resolves', async () => {
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), ENROLL_EMAIL_SUB);
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockResolvedValue(CONSUMER_SEALED_FIXTURE);
    (loadCryptoBackend as jest.Mock).mockResolvedValue({
      random32: jest.fn(),
    } as unknown as CryptoBackend);
    (loginUnwrap as jest.Mock).mockRejectedValue(
      new Error('crk: unwrap failed'),
    );
    const storeSpy = jest
      .spyOn(authApi, 'storeWrappedKeys')
      .mockResolvedValue({ stored: true });

    await expect(
      runPostJoinCeremonyAndStore({
        token: 'login-jwt',
        subject: LOGIN_SUBJECT_UUID,
        tenantId: 'tenant-abc',
        provisionProviderKeys: true,
      }),
    ).resolves.toBeUndefined();

    // The unwrap is best-effort: a sealed row whose export key cannot open
    // it (pre-TKT-125r legless seal, mismatched key) defers the provider
    // leg exactly like every other leg — never a throw, never a re-birth.
    expect(loginUnwrap).toHaveBeenCalledTimes(1);
    expect(provisionProviderKeys).not.toHaveBeenCalled();
    expect(storeSpy).not.toHaveBeenCalled();
  });

  it('staged export key absent → neither birth nor provider provisioning runs', async () => {
    // No stageEnrollmentExportKey: the gate at (1) defers before any read.
    jest
      .spyOn(authApi, 'fetchWrappedKeys')
      .mockResolvedValue(CONSUMER_SEALED_FIXTURE);
    const storeSpy = jest
      .spyOn(authApi, 'storeWrappedKeys')
      .mockResolvedValue({ stored: true });

    await expect(
      runPostJoinCeremonyAndStore({
        token: 'login-jwt',
        subject: LOGIN_SUBJECT_UUID,
        tenantId: 'tenant-abc',
        provisionProviderKeys: true,
      }),
    ).resolves.toBeUndefined();

    expect(authApi.fetchWrappedKeys).not.toHaveBeenCalled();
    expect(runPostEnrollmentCeremony as jest.Mock).not.toHaveBeenCalled();
    expect(loginUnwrap).not.toHaveBeenCalled();
    expect(provisionProviderKeys).not.toHaveBeenCalled();
    expect(storeSpy).not.toHaveBeenCalled();
  });
});
