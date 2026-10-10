/**
 * TKT-125l — post-`CreateTenant` ceremony + wrapped-key store wiring.
 *
 * Drives the organization step's submit through the REAL ceremony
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
 * `failHkdf` turns that same step into a ceremony failure for case (c).
 *
 * Cases (ticket Plan step 7):
 *  (a) happy path — ceremony with the real context, identity-read
 *      `user_id`, POST with the right `kind`/bearer/shape/salt;
 *  (b) missing staged export key → no ceremony, no POST, wizard continues;
 *  (c) ceremony failure → no POST, wizard continues;
 *  (d) store failure → wizard continues;
 *  (e) no credential → no POST.
 *
 * The AC8 persistence bar (`grep -rn "sessionStorage\.\|localStorage\."
 * apps/web/src/lib/crk/` returns nothing) is the ticket's own grep, run
 * outside jest — this suite asserts the in-memory handoff instead.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';

import OrganizationStep from './page';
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
// export key the ceremony consumed. `failHkdf` turns that step into a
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
// HTTP fixtures — the REAL authApi/tenantJourneyApi hit this fetch, so the
// assertions below describe the actual request the browser would send.
// ---------------------------------------------------------------------------

const MOCK_TENANT_ID = '3f2504e0-4f89-11d3-9a0c-0305e82c3301';
const MOCK_USER_ID = '9b1deb4d-3b7d-4bad-9bdd-2b0d7b3dcb6d';
const MOCK_BOOTSTRAP_CREDENTIAL = 'bootstrap-credential-opaque-bytes';
const BOOTSTRAP_STORAGE_KEY = 'csprng.bootstrap_credential';
const TEAM_URL = '/onboarding/team?slug=acme-tutoring';

interface CapturedRequest {
  url: string;
  method: string;
  headers: Record<string, string>;
  body: unknown;
}

const mockStoreRequests: CapturedRequest[] = [];
const mockIdentityRequests: CapturedRequest[] = [];
/** Set to make the store leg fail (any non-2xx). */
let mockStoreStatus = 200;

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
    body: typeof init?.body === 'string' ? JSON.parse(init.body) : undefined,
  };
}

const mockFetch = jest.fn(
  async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    if (url.includes('/auth/identity')) {
      mockIdentityRequests.push(captured(url, init));
      return jsonResponse(200, { user_id: MOCK_USER_ID });
    }
    if (url.includes('/auth/wrapped-keys')) {
      mockStoreRequests.push(captured(url, init));
      return jsonResponse(mockStoreStatus, { stored: true });
    }
    if (url.includes('/slugs/')) {
      return jsonResponse(200, {
        slug: 'acme-tutoring',
        available: true,
        reservation_ttl: '24h',
      });
    }
    if (url.includes('/tenants')) {
      return jsonResponse(201, {
        id: MOCK_TENANT_ID,
        slug: 'acme-tutoring',
        name: 'Acme Tutoring',
        status: 'wizard_in_progress',
      });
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

const ENROLL_SUB = 'founder@acme.test';

beforeEach(() => {
  mockRouterPush.mockClear();
  mockHkdfCalls.length = 0;
  mockStoreRequests.length = 0;
  mockIdentityRequests.length = 0;
  mockFailHkdf = false;
  mockStoreStatus = 200;
  __resetStagedCrkHandoffForTests();
  __resetStagedEnrollmentExportKeyForTests();
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(async () => stubPkg());
  window.sessionStorage.clear();
  global.fetch = mockFetch as unknown as typeof fetch;
});

afterEach(() => {
  __setCryptoWasmImporterForTests(null);
  __resetCryptoBackendForTests();
});

/** Fill + submit the organization form (slug auto-derives from the name). */
async function submitOrgForm(): Promise<void> {
  render(<OrganizationStep />);
  fireEvent.change(screen.getByLabelText('Organization Name'), {
    target: { value: 'Acme Tutoring' },
  });
  fireEvent.change(screen.getByLabelText('Admin Email'), {
    target: { value: 'admin@acme.test' },
  });
  // Flush the debounced slug-availability check so no timer outlives the test.
  await waitFor(() =>
    expect(mockFetch).toHaveBeenCalledWith(
      expect.stringContaining('/slugs/'),
      expect.anything(),
    ),
  );
  fireEvent.click(
    screen.getByRole('button', { name: /Continue to Team Setup/ }),
  );
}

/** Stage what the register page stages at enroll-finish (the AC8 source). */
function stageRegistrationExportKey(): Uint8Array {
  const exportKey = exportKeyBytes();
  stageEnrollmentExportKey(exportKey, ENROLL_SUB);
  return exportKey;
}

function storeRequest(): CapturedRequest | undefined {
  return mockStoreRequests[0];
}

// ---------------------------------------------------------------------------
// (a) Happy path
// ---------------------------------------------------------------------------

describe('organization step — post-CreateTenant ceremony + store (TKT-125l)', () => {
  it('(a) runs the ceremony with the real context and posts the wrapped bundle', async () => {
    const stagedExportKey = stageRegistrationExportKey();
    window.sessionStorage.setItem(
      BOOTSTRAP_STORAGE_KEY,
      MOCK_BOOTSTRAP_CREDENTIAL,
    );

    await submitOrgForm();

    // The wizard advances to the team step.
    await waitFor(() => expect(mockRouterPush).toHaveBeenCalledWith(TEAM_URL));

    // The ceremony ran: its first HKDF is the rootKEK-wrap derivation.
    expect(mockHkdfCalls.length).toBeGreaterThanOrEqual(1);

    // AC8: the ceremony consumed the export key staged at registration.
    expect(mockHkdfCalls[0]?.ikm).toEqual(stagedExportKey);

    // AC1: the staged handoff is consumed by production code, and it
    // carries the REAL context the ceremony ran with — the tenantId from
    // `CreateTenant` and the `sub` staged at registration, never the
    // empty placeholder context.
    const handoff = takeStagedCrkHandoff();
    expect(handoff).not.toBeNull();
    expect(handoff?.tenantId).toBe(MOCK_TENANT_ID);
    expect(handoff?.sub).toBe(ENROLL_SUB);

    // AC6: user_id comes from the identity-read surface, never a literal.
    expect(mockIdentityRequests).toHaveLength(1);
    expect(mockIdentityRequests[0]?.headers['Authorization']).toBe(
      `Bearer ${MOCK_BOOTSTRAP_CREDENTIAL}`,
    );

    // AC4/AC5: the store POST carries kind 'store', the bootstrap
    // credential as bearer, the ceremony's blobs, and the exact salt the
    // ceremony consumed.
    const req = storeRequest();
    expect(req).toBeDefined();
    expect(req?.method).toBe('POST');
    expect(req?.url).toContain('/api/v1/auth/wrapped-keys');
    expect(req?.headers['Authorization']).toBe(
      `Bearer ${MOCK_BOOTSTRAP_CREDENTIAL}`,
    );
    const body = req?.body as Record<string, unknown>;
    expect(body['kind']).toBe('store');
    expect(body['user_id']).toBe(MOCK_USER_ID);
    expect(body['user_id']).not.toBe('');
    // The store only fires on a produced blob (the call site guards the
    // pending-pin union), so narrow before reading the base64 fields.
    if (!handoff) return;
    expect(isWrappedBlobHandoff(handoff.wrappedCrk)).toBe(true);
    if (!isWrappedBlobHandoff(handoff.wrappedCrk)) return;
    expect(body['wrapped_crk']).toBe(handoff.wrappedCrk.ctB64);
    expect(body['wrapped_crk_nonce']).toBe(handoff.wrappedCrk.nonceB64);
    expect(body['wrapped_rootkek']).toBe(handoff.wrappedRootKek.ctB64);
    expect(body['wrapped_rootkek_nonce']).toBe(handoff.wrappedRootKek.nonceB64);
    // The POST salt IS the salt the ceremony consumed — byte-for-byte —
    // and the re-staged handoff carries that same value.
    const consumedSalt = mockHkdfCalls[0]?.salt as Uint8Array;
    expect(body['rootkek_wrap_salt']).toBe(bytesToBase64(consumedSalt));
    expect(handoff.rootKekWrapSalt).toBe(body['rootkek_wrap_salt']);
  });

  // -------------------------------------------------------------------------
  // (b) Missing staged export key
  // -------------------------------------------------------------------------

  it('(b) skips the ceremony and the POST when no export key is staged, and still advances', async () => {
    window.sessionStorage.setItem(
      BOOTSTRAP_STORAGE_KEY,
      MOCK_BOOTSTRAP_CREDENTIAL,
    );
    // Nothing staged — simulates a reload between registration and T1.

    await submitOrgForm();

    await waitFor(() => expect(mockRouterPush).toHaveBeenCalledWith(TEAM_URL));
    expect(mockHkdfCalls).toHaveLength(0);
    expect(mockIdentityRequests).toHaveLength(0);
    expect(mockStoreRequests).toHaveLength(0);
  });

  // -------------------------------------------------------------------------
  // (c) Ceremony failure
  // -------------------------------------------------------------------------

  it('(c) skips the POST when the ceremony fails, and still advances', async () => {
    stageRegistrationExportKey();
    window.sessionStorage.setItem(
      BOOTSTRAP_STORAGE_KEY,
      MOCK_BOOTSTRAP_CREDENTIAL,
    );
    mockFailHkdf = true;

    await submitOrgForm();

    await waitFor(() => expect(mockRouterPush).toHaveBeenCalledWith(TEAM_URL));
    // The ceremony was attempted (its HKDF step failed)…
    expect(mockHkdfCalls.length).toBeGreaterThanOrEqual(1);
    // …and nothing was posted.
    expect(mockStoreRequests).toHaveLength(0);
  });

  // -------------------------------------------------------------------------
  // (d) Store failure
  // -------------------------------------------------------------------------

  it('(d) advances to the team step when the store request fails', async () => {
    stageRegistrationExportKey();
    window.sessionStorage.setItem(
      BOOTSTRAP_STORAGE_KEY,
      MOCK_BOOTSTRAP_CREDENTIAL,
    );
    mockStoreStatus = 500;

    await submitOrgForm();

    // AC7: a store failure leaves the wizard flow intact.
    await waitFor(() => expect(mockRouterPush).toHaveBeenCalledWith(TEAM_URL));
    expect(storeRequest()).toBeDefined();
  });

  // -------------------------------------------------------------------------
  // (e) No credential
  // -------------------------------------------------------------------------

  it('(e) posts nothing when no bootstrap credential is present', async () => {
    stageRegistrationExportKey();
    // No credential in sessionStorage.

    await submitOrgForm();

    await waitFor(() => expect(mockRouterPush).toHaveBeenCalledWith(TEAM_URL));
    expect(mockIdentityRequests).toHaveLength(0);
    expect(mockStoreRequests).toHaveLength(0);
  });
});
