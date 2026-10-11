/**
 * TKT-125l — C-side post-join ceremony + wrapped-key store wiring.
 *
 * Drives the dashboard — the first authenticated surface, and the
 * login-success target every enrollee reaches — through the REAL ceremony
 * (`runPostEnrollmentCeremony` over a stub WASM backend), the REAL
 * `authApi` (global `fetch` mocked, so the assertions below are about the
 * actual HTTP request the browser would send — not a mock of the client),
 * and the REAL handoff staging module. Only `next/navigation`'s router is
 * mocked, because a router does not exist outside the App Router.
 *
 * The ceremony is NOT mocked. What it consumed is observed at the crypto
 * boundary instead: `deriveRootKekWrapKek` calls
 * `backend.hkdfSha256(salt, exportKey, info)`, so the stub records every
 * HKDF call and the FIRST call's `salt` / `ikm` arguments are exactly the
 * salt and the export key the ceremony consumed. That is the AC5 and AC8
 * evidence, measured on the real ceremony rather than a mock of it.
 * `mockFailHkdf` turns that same step into a ceremony failure for case (c).
 *
 * Cases (ticket Plan step 7):
 *  (a) happy path — read-before-write, ceremony with the login-echoed
 *      context, `user_id` = `LoginFinishResponse.subject`, POST with the
 *      right `kind`/bearer/shape/salt;
 *  (b) missing staged export key → no ceremony, no POST, flow continues;
 *  (c) ceremony failure → no POST, flow continues;
 *  (d) store failure → POST attempted, flow continues;
 *  (e) blobs already present (sealed) → no birth, no POST;
 *  (f) no bearer/token → no POST.
 *
 * The AC8 persistence bar (`grep -rn "sessionStorage\.\|localStorage\."
 * apps/web/src/lib/crk/` returns nothing) is the ticket's own grep, run
 * outside jest — this suite asserts the in-memory handoff instead.
 */
import { render, screen, waitFor, fireEvent } from '@testing-library/react';

import DashboardPage from './page';
import AuthLoginPage from '../auth/login/page';
import {
  __resetStagedCrkHandoffForTests,
  __resetStagedEnrollmentExportKeyForTests,
  isWrappedBlobHandoff,
  stageEnrollmentExportKey,
  takeStagedCrkHandoff,
} from '@/lib/crk/handoff';
import {
  __resetCryptoBackendForTests,
  __setCryptoWasmImporterForTests,
  type CryptoWasmPkg,
} from '@/lib/crk/wasm-crypto';
import { bytesToBase64 } from '@/lib/crk/ceremony';
import { runPostJoinCeremonyAndStore } from '@/lib/auth/post-join-ceremony';
import { setCachedToken } from '@/lib/token-store';

// ---------------------------------------------------------------------------
// OPAQUE client mock (TKT-261) — the login page must run its REAL
// post-`authLoginFinish` staging path, so `finishOpaqueLogin` returns a
// deterministic export key: the SAME bytes `stageRegistrationExportKey()`
// stages at register, making the login re-stage a same-bytes rebind of
// `sub` only. The factory is self-contained (hoisting-safe — a jest.mock
// factory runs at import time and cannot reference module consts that
// initialise after the imports).
// ---------------------------------------------------------------------------

jest.mock('@/lib/opaque-client', () => {
  const bytes = new Uint8Array(64);
  for (let i = 0; i < bytes.length; i++) bytes[i] = (i * 7 + 3) & 0xff;
  return {
    initOpaque: jest.fn().mockResolvedValue(undefined),
    startOpaqueLogin: jest.fn().mockReturnValue({
      clientLoginState: 'client-login-state',
      startLoginRequest: 'start-login-request',
    }),
    finishOpaqueLogin: jest.fn().mockReturnValue({
      finishLoginRequest: 'finish-login-request',
      exportKey: Buffer.from(bytes).toString('base64'),
    }),
  };
});

// ---------------------------------------------------------------------------
// Router mock — a router does not exist outside the App Router.
// ---------------------------------------------------------------------------

const mockRouterPush = jest.fn();
jest.mock('next/navigation', () => ({
  useRouter: () => ({
    push: mockRouterPush,
    replace: jest.fn(),
    back: jest.fn(),
    forward: jest.fn(),
    refresh: jest.fn(),
    prefetch: jest.fn(),
  }),
}));

// ---------------------------------------------------------------------------
// Stub WASM crypto backend — deterministic, no real WASM, no network.
//
// Every HKDF call is recorded: `deriveRootKekWrapKek` is the FIRST HKDF of
// the ceremony, so `hkdfCalls[0].salt` / `.ikm` are the exact salt and
// export key the ceremony consumed. `mockFailHkdf` turns that step into a
// ceremony failure for case (c).
// ---------------------------------------------------------------------------

interface RecordedHkdf {
  salt: Uint8Array;
  ikm: Uint8Array;
  info: Uint8Array;
}

const mockHkdfCalls: RecordedHkdf[] = [];
let mockFailHkdf = false;

function stubPkg(): CryptoWasmPkg {
  let counter = 0;
  const fresh = (): Uint8Array => {
    counter += 1;
    const out = new Uint8Array(32);
    out[0] = counter & 0xff;
    return out;
  };
  return {
    default: async () => undefined,
    crypto_random_32: () => fresh(),
    crypto_x25519_public_from_private: (priv) => new Uint8Array(priv),
    crypto_x25519_agree: (priv) => new Uint8Array(priv),
    crypto_hkdf_sha256: (salt, ikm, info) => {
      mockHkdfCalls.push({
        salt: new Uint8Array(salt),
        ikm: new Uint8Array(ikm),
        info: new Uint8Array(info),
      });
      if (mockFailHkdf) throw new Error('stub: hkdf unavailable');
      return new Uint8Array(ikm.slice(0, 32));
    },
    crypto_aead_seal: (_key, _nonce, plaintext) => {
      const out = new Uint8Array(plaintext.length + 16);
      out.set(plaintext, 0);
      return out;
    },
    crypto_aead_open: (_k, _n, ct) =>
      new Uint8Array(ct.slice(0, ct.length - 16)),
    crypto_ed25519_public_from_seed: (seed) => new Uint8Array(seed),
    crypto_ed25519_sign: (_seed, message) => new Uint8Array(message),
    crypto_ed25519_verify: () => undefined,
  };
}

// ---------------------------------------------------------------------------
// HTTP fixtures — the REAL authApi hits this fetch, so the assertions below
// describe the actual request the browser would send.
// ---------------------------------------------------------------------------

/** The post-login Core JWT: bearer on the read AND on the store. */
const LOGIN_JWT = 'core-jwt-login-token';
/**
 * `LoginFinishResponse.subject` — the tenant users-row id the JWT carries
 * (minted at login, cross-checked equal to the JWT subject by the landed
 * TKT-125k store leg). A DISTINCT mocked UUID, never a placeholder.
 */
const MOCK_LOGIN_SUBJECT = '9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d';
/** The tenant id echoed by login — the ceremony's AAD/kid HINT only. */
const MOCK_TENANT_ID = '3f2504e0-4f89-11d3-9a0c-0305e82c3301';

interface CapturedRequest {
  url: string;
  method: string;
  headers: Record<string, string>;
  body: Record<string, unknown>;
}

const mockReadRequests: CapturedRequest[] = [];
const mockStoreRequests: CapturedRequest[] = [];
/** What the read leg returns (`wrapped_*` blobs, `''` when absent). */
let mockReadBlobs: Record<string, string> = emptyWrappedKeys();
/** Set to make the store leg fail (any non-2xx). */
let mockStoreStatus = 200;
/** Set to make the read leg fail (any non-2xx). */
let mockReadStatus = 200;

function emptyWrappedKeys(): Record<string, string> {
  return {
    wrapped_crk: '',
    wrapped_crk_nonce: '',
    wrapped_rootkek: '',
    wrapped_rootkek_nonce: '',
    rootkek_wrap_salt: '',
    wrapped_privkey: '',
    wrapped_privkey_nonce: '',
    kek_salt: '',
  };
}

function sealedWrappedKeys(): Record<string, string> {
  return {
    ...emptyWrappedKeys(),
    wrapped_crk: 'c3RvcmVkLWNyaw==',
    wrapped_crk_nonce: 'c3RvcmVkLWNyay1ub25jZQ==',
    wrapped_rootkek: 'c3RvcmVkLXJvb3RrZWs=',
    wrapped_rootkek_nonce: 'c3RvcmVkLXJvb3RrZWstbm9uY2U=',
    rootkek_wrap_salt: 'c3RvcmVkLXNhbHQ=',
  };
}

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

function captured(url: string, init?: RequestInit): CapturedRequest {
  return {
    url: String(url),
    method: init?.method ?? 'GET',
    headers: (init?.headers ?? {}) as Record<string, string>,
    body:
      typeof init?.body === 'string'
        ? (JSON.parse(init.body) as Record<string, unknown>)
        : {},
  };
}

const mockFetch = jest.fn(
  async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    if (url.includes('/api/v1/auth/validate')) {
      // The validated JWT echoes the login response: same subject, same
      // tenant id (the login-echoed tenant, here only a hint).
      return jsonResponse(200, {
        token: LOGIN_JWT,
        token_type: 'Bearer',
        expires_in: 3600,
        subject: MOCK_LOGIN_SUBJECT,
        tenant_id: MOCK_TENANT_ID,
        roles: ['member'],
      });
    }
    if (url.includes('/api/v1/auth/login')) {
      // The login legs (start + finish) share the route; the body
      // discriminates. Finish mints the Core JWT — the subject is the
      // login-minted UUID the re-stage binds (TKT-261).
      const body = captured(url, init).body;
      if (body['attempt_id'] !== undefined) {
        return jsonResponse(200, {
          token: LOGIN_JWT,
          token_type: 'Bearer',
          expires_in: 3600,
          subject: MOCK_LOGIN_SUBJECT,
          tenant_id: MOCK_TENANT_ID,
          roles: ['member'],
        });
      }
      return jsonResponse(200, {
        attempt_id: 'attempt-1',
        credential_response: 'credential-response',
      });
    }
    if (url.includes('/api/auth/session')) {
      // establishServerSession (login) / session rehydration (dashboard).
      return jsonResponse(200, { ok: true });
    }
    if (url.includes('/auth/wrapped-keys')) {
      const kind = captured(url, init).body['kind'];
      if (kind === 'store') {
        mockStoreRequests.push(captured(url, init));
        return jsonResponse(mockStoreStatus, { stored: true });
      }
      mockReadRequests.push(captured(url, init));
      return jsonResponse(mockReadStatus, mockReadBlobs);
    }
    throw new Error(`unmocked fetch: ${url}`);
  },
);

// ---------------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------------

/** The OPAQUE export key is 64 B (the ceremony's HKDF IKM requires it). */
function exportKeyBytes(): Uint8Array {
  const out = new Uint8Array(64);
  for (let i = 0; i < out.length; i++) out[i] = (i * 7 + 3) & 0xff;
  return out;
}

/** The `sub` enroll-finish echoed — the ceremony AAD input. */
const ENROLL_SUB = 'enrollee@acme.test';

/** Text only the authenticated render of the dashboard contains. */
const AUTHENTICATED_MARKER =
  'Protected workspace — authenticated via OPAQUE PAKE';

beforeEach(() => {
  mockRouterPush.mockClear();
  mockHkdfCalls.length = 0;
  mockReadRequests.length = 0;
  mockStoreRequests.length = 0;
  mockFailHkdf = false;
  mockReadBlobs = emptyWrappedKeys();
  mockReadStatus = 200;
  mockStoreStatus = 200;
  __resetStagedCrkHandoffForTests();
  __resetStagedEnrollmentExportKeyForTests();
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(async () => stubPkg());
  setCachedToken(LOGIN_JWT);
  global.fetch = mockFetch as unknown as typeof fetch;
});

afterEach(() => {
  __setCryptoWasmImporterForTests(null);
  __resetCryptoBackendForTests();
  setCachedToken(null);
});

/** Stage what the register page stages at enroll-finish (the AC8 source). */
function stageRegistrationExportKey(): Uint8Array {
  const exportKey = exportKeyBytes();
  stageEnrollmentExportKey(exportKey, ENROLL_SUB);
  return exportKey;
}

/**
 * TKT-261 (AC1/AC2): drive the REAL login page through its
 * post-`authLoginFinish` staging path — the email-bound export key staged
 * as register does is re-staged with the login-minted UUID subject
 * (`login/page.tsx:138`), the production order being register → login →
 * dashboard. This is the only bar that catches removal of that re-stage:
 * deleting `login/page.tsx:138` leaves the email-bound staging in place and
 * the inverted AC1 assertion fails red.
 *
 * Harness cost, acknowledged: this suite previously imported nothing from
 * `auth/login/page` and no login-page spec exists under `src/app`, so the
 * opaque-client / authApi / router mocks above stand up the harness here.
 */
async function driveLoginThroughRealPage(): Promise<void> {
  render(<AuthLoginPage />);
  // The mocked OPAQUE module resolves `initOpaque` → the form unlocks.
  await waitFor(() => {
    const button = screen.getByRole('button', { name: /Sign In/ });
    expect((button as HTMLButtonElement).disabled).toBe(false);
  });
  fireEvent.change(screen.getByLabelText('Email'), {
    target: { value: ENROLL_SUB },
  });
  fireEvent.change(screen.getByLabelText('Password'), {
    target: { value: 'correct-horse-battery' },
  });
  fireEvent.click(screen.getByRole('button', { name: /Sign In/ }));
  await waitFor(() =>
    expect(screen.getByText('Sign in successful!')).toBeTruthy(),
  );
}

function storeRequest(): CapturedRequest | undefined {
  return mockStoreRequests[0];
}

/** Render the dashboard and wait for the authenticated shell. */
async function renderDashboardAuthenticated(): Promise<void> {
  render(<DashboardPage />);
  await waitFor(() =>
    expect(screen.getByText(AUTHENTICATED_MARKER)).toBeTruthy(),
  );
}

// ---------------------------------------------------------------------------
// (a) Happy path
// ---------------------------------------------------------------------------

describe('dashboard — C-side post-join ceremony + store (TKT-125l)', () => {
  it('(a) runs the ceremony with the login-echoed context and posts the wrapped bundle', async () => {
    const stagedExportKey = stageRegistrationExportKey();

    // TKT-261: the production order is register → login → dashboard. Drive
    // the REAL login page so its post-`authLoginFinish` re-stage
    // (login/page.tsx:138) rebinds the staged `sub` to the login-minted
    // UUID before the dashboard wrap ever runs. Deleting that re-stage
    // fails the inverted AC1 assertion below (AC2's mutation check).
    await driveLoginThroughRealPage();

    // The login leg's own unwrap attempt is incidental to this case (it
    // defers on the absent blobs); the assertions below are about the
    // dashboard leg, so that phase starts from a clean request record.
    mockReadRequests.length = 0;
    mockHkdfCalls.length = 0;

    await renderDashboardAuthenticated();

    // The store leg fired (read-before-write first, then the POST).
    await waitFor(() => expect(mockStoreRequests).toHaveLength(1));

    // The surface is fully rendered — the write never blocks rendering.
    expect(screen.getByText(AUTHENTICATED_MARKER)).toBeTruthy();

    // Read-before-write happened first, on the same login JWT.
    expect(mockReadRequests).toHaveLength(1);
    expect(mockReadRequests[0]?.method).toBe('POST');
    expect(mockReadRequests[0]?.url).toContain('/api/v1/auth/wrapped-keys');
    expect(mockReadRequests[0]?.body['kind']).toBe('fetch');
    expect(mockReadRequests[0]?.headers['Authorization']).toBe(
      `Bearer ${LOGIN_JWT}`,
    );

    // The ceremony ran: its first HKDF is the rootKEK-wrap derivation.
    expect(mockHkdfCalls.length).toBeGreaterThanOrEqual(1);

    // AC8: the ceremony consumed the export key staged at registration.
    expect(mockHkdfCalls[0]?.ikm).toEqual(stagedExportKey);

    // AC1: the staged handoff is consumed by production code, and it
    // carries the REAL context the ceremony ran with — the tenantId
    // echoed by login (hint only) and the `sub` RE-STAGED at login
    // (TKT-261: login/page.tsx:138 binds the minted JWT subject), never
    // the email-bound staging from register that the re-stage overwrites.
    const handoff = takeStagedCrkHandoff();
    expect(handoff).not.toBeNull();
    expect(handoff?.tenantId).toBe(MOCK_TENANT_ID);
    expect(handoff?.sub).toBe(MOCK_LOGIN_SUBJECT);
    expect(handoff?.sub).not.toBe(ENROLL_SUB);

    // AC6: user_id is the login response subject — server-assigned, never
    // a literal, never the empty string.
    const body = storeRequest()?.body as Record<string, unknown>;
    expect(body['user_id']).toBe(MOCK_LOGIN_SUBJECT);
    expect(body['user_id']).not.toBe('');

    // AC4: the store POST carries kind 'store', the login JWT as bearer,
    // and the ceremony's blobs.
    const req = storeRequest();
    expect(req?.method).toBe('POST');
    expect(req?.url).toContain('/api/v1/auth/wrapped-keys');
    expect(req?.headers['Authorization']).toBe(`Bearer ${LOGIN_JWT}`);
    expect(body['kind']).toBe('store');

    // The store only fires on a produced blob (the call site guards the
    // pending-pin union), so narrow before reading the base64 fields.
    if (!handoff || !isWrappedBlobHandoff(handoff.wrappedCrk)) return;
    expect(isWrappedBlobHandoff(handoff.wrappedCrk)).toBe(true);
    expect(body['wrapped_crk']).toBe(handoff.wrappedCrk.ctB64);
    expect(body['wrapped_crk_nonce']).toBe(handoff.wrappedCrk.nonceB64);
    expect(body['wrapped_rootkek']).toBe(handoff.wrappedRootKek.ctB64);
    expect(body['wrapped_rootkek_nonce']).toBe(handoff.wrappedRootKek.nonceB64);
    // AC5: the POST salt IS the salt the ceremony consumed — byte-for-byte
    // — and the re-staged handoff carries that same value.
    const consumedSalt = mockHkdfCalls[0]?.salt as Uint8Array;
    expect(body['rootkek_wrap_salt']).toBe(bytesToBase64(consumedSalt));
    expect(handoff.rootKekWrapSalt).toBe(body['rootkek_wrap_salt']);
  });

  // -------------------------------------------------------------------------
  // (b) Missing staged export key
  // -------------------------------------------------------------------------

  it('(b) skips the ceremony and the POST when no export key is staged, and still renders', async () => {
    // Nothing staged — simulates a reload between registration and login.

    await renderDashboardAuthenticated();

    await waitFor(() => expect(mockReadRequests).toHaveLength(0));
    expect(mockHkdfCalls).toHaveLength(0);
    expect(mockStoreRequests).toHaveLength(0);
  });

  // -------------------------------------------------------------------------
  // (c) Ceremony failure
  // -------------------------------------------------------------------------

  it('(c) skips the POST when the ceremony fails, and still renders', async () => {
    stageRegistrationExportKey();
    mockFailHkdf = true;

    await renderDashboardAuthenticated();

    // The ceremony was attempted (its HKDF step failed)…
    await waitFor(() => expect(mockHkdfCalls.length).toBeGreaterThanOrEqual(1));
    // …and nothing was posted.
    expect(mockStoreRequests).toHaveLength(0);
  });

  // -------------------------------------------------------------------------
  // (d) Store failure
  // -------------------------------------------------------------------------

  it('(d) still renders when the store request fails', async () => {
    stageRegistrationExportKey();
    mockStoreStatus = 500;

    await renderDashboardAuthenticated();

    // The POST was attempted…
    await waitFor(() => expect(mockStoreRequests).toHaveLength(1));
    // …and the surface rendered anyway (the flow continues).
    expect(screen.getByText(AUTHENTICATED_MARKER)).toBeTruthy();
  });

  // -------------------------------------------------------------------------
  // (e) Read-before-write: already sealed
  // -------------------------------------------------------------------------

  it('(e) does not re-birth when the row already carries blobs', async () => {
    stageRegistrationExportKey();
    mockReadBlobs = sealedWrappedKeys();

    await renderDashboardAuthenticated();

    // The read happened, found blobs, and stopped: no birth, no POST.
    await waitFor(() => expect(mockReadRequests).toHaveLength(1));
    expect(mockHkdfCalls).toHaveLength(0);
    expect(mockStoreRequests).toHaveLength(0);
    expect(screen.getByText(AUTHENTICATED_MARKER)).toBeTruthy();
  });

  // -------------------------------------------------------------------------
  // (f) No bearer / token
  // -------------------------------------------------------------------------

  it('(f) posts nothing when no bearer token is available', async () => {
    stageRegistrationExportKey();

    // Driven directly: the surface cannot authenticate AT ALL without the
    // token (a hard refresh wipes it, TKT-070), so the guard is what
    // stands between an unauthenticated flow and a store POST.
    await expect(
      runPostJoinCeremonyAndStore({
        token: '',
        subject: MOCK_LOGIN_SUBJECT,
        tenantId: MOCK_TENANT_ID,
      }),
    ).resolves.toBeUndefined();

    expect(mockReadRequests).toHaveLength(0);
    expect(mockHkdfCalls).toHaveLength(0);
    expect(mockStoreRequests).toHaveLength(0);
  });

  // -------------------------------------------------------------------------
  // A failed read is an unknown state — never birth into it
  // -------------------------------------------------------------------------

  it('defers when the read-before-write leg fails', async () => {
    stageRegistrationExportKey();
    mockReadStatus = 500;

    await expect(
      runPostJoinCeremonyAndStore({
        token: LOGIN_JWT,
        subject: MOCK_LOGIN_SUBJECT,
        tenantId: MOCK_TENANT_ID,
      }),
    ).resolves.toBeUndefined();

    expect(mockReadRequests).toHaveLength(1);
    expect(mockHkdfCalls).toHaveLength(0);
    expect(mockStoreRequests).toHaveLength(0);
  });
});
