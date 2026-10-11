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

import { authApi, type WrappedKeysResponse } from './api';
import {
  hasStoredBlobs,
  runPostJoinCeremonyAndStore,
} from './post-join-ceremony';
import {
  __resetStagedCrkHandoffForTests,
  __resetStagedEnrollmentExportKeyForTests,
  stageEnrollmentExportKey,
  takeStagedCrkHandoff,
} from '../crk/handoff';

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
    stageEnrollmentExportKey(new Uint8Array(32).fill(7), 'tenant-sub-123');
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
        subject: 'tenant-sub-123',
        tenantId: 'tenant-abc',
      }),
    ).resolves.toBeUndefined();

    // The gate never saw a partial object: no ceremony staged a handoff…
    expect(takeStagedCrkHandoff()).toBeNull();
    // …and nothing was stored.
    expect(storeSpy).not.toHaveBeenCalled();
  });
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
