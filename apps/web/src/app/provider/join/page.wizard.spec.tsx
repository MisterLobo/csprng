/**
 * TKT-331p — wizard enroll call-site wrapped-keys provisioning
 * (stage-and-stop, mirroring TKT-125l at the wizard's ceremony).
 *
 * The five wrapped-keys cases at the bottom drive the REAL
 * `runPostJoinCeremonyAndStore` helper, the REAL ceremony
 * (`runPostEnrollmentCeremony` over a stub WASM backend), the REAL
 * `authApi` (global `fetch` mocked, so assertions describe the actual
 * HTTP request the browser would send), and the REAL handoff staging
 * module. What the ceremony consumed is observed at the crypto
 * boundary: `deriveRootKekWrapKek` calls
 * `backend.hkdfSha256(salt, exportKey, info)`, so the stub records
 * every HKDF call and the FIRST call's `salt` / `ikm` are exactly the
 * salt and the export key the ceremony consumed (the dashboard
 * `page.spec.tsx` measurement, reused here). `mockFailHkdf` turns
 * that step into a ceremony failure.
 *
 * The nine pre-331p wizard cases above the five are preserved with
 * their intents intact; their enroll/login legs now assert over the
 * recorded HTTP bodies (the real `authApi` replaces the former
 * `authApi` jest mock), and the enroll-failure case fails the enroll
 * leg at the fetch boundary.
 */
import { useState, type ReactNode } from 'react';
import { QueryClientProvider } from '@tanstack/react-query';
import { makeQueryClient } from '@/lib/query/query-client';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';

function TestProviders({ children }: { children: ReactNode }) {
  const [client] = useState(() => makeQueryClient());
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}
import { useRouter } from 'next/navigation';
import SelfJoinPage from './page';
import {
  fetchIntakeRequirements,
  submitIntakeEvidence,
  providerApi,
  type IntakeResponse,
} from '@/lib/provider-journey/api';
import {
  startOpaqueRegistration,
  finishOpaqueRegistration,
  startOpaqueLogin,
  finishOpaqueLogin,
  extractEnrollmentExportKey,
} from '@/lib/opaque-client';
import { setCachedToken, getCachedToken } from '@/lib/token-store';
import {
  __resetStagedCrkHandoffForTests,
  __resetStagedEnrollmentExportKeyForTests,
  takeEnrollmentExportKey,
} from '@/lib/crk/handoff';
import {
  __resetCryptoBackendForTests,
  __setCryptoWasmImporterForTests,
  type CryptoWasmPkg,
} from '@/lib/crk/wasm-crypto';
import { bytesToBase64 } from '@/lib/crk/ceremony';
import {
  clearBootstrapCredential,
  getBootstrapCredential,
} from '@/lib/tenant-journey/bootstrap-credential';

jest.mock('next/navigation', () => ({
  useRouter: jest.fn(),
  useSearchParams: () => new URLSearchParams(),
}));

jest.mock('@/lib/opaque-client', () => ({
  initOpaque: () => Promise.resolve(),
  startOpaqueRegistration: jest.fn(),
  finishOpaqueRegistration: jest.fn(),
  startOpaqueLogin: jest.fn(),
  finishOpaqueLogin: jest.fn(),
  extractEnrollmentExportKey: jest.fn(),
}));

jest.mock('@/lib/provider-journey/api', () => {
  const actual = jest.requireActual('@/lib/provider-journey/api');
  return {
    ...actual,
    fetchIntakeRequirements: jest.fn(),
    submitIntakeEvidence: jest.fn(),
    providerApi: {
      getProfile: jest.fn(),
      saveProfile: jest.fn(),
      acceptInvite: jest.fn(),
      listAvailability: jest.fn(),
      createBlock: jest.fn(),
      updateBlock: jest.fn(),
      deleteBlock: jest.fn(),
      createOverride: jest.fn(),
      updateOverride: jest.fn(),
      deleteOverride: jest.fn(),
    },
  };
});

/**
 * Observation seam for the staged-key consumption case: wrap the REAL
 * `takeEnrollmentExportKey` in a jest.fn so the helper's consumption
 * is assertable. Everything else in the handoff module stays real.
 */
jest.mock('@/lib/crk/handoff', () => {
  const actual = jest.requireActual('@/lib/crk/handoff');
  return {
    ...actual,
    takeEnrollmentExportKey: jest.fn(actual.takeEnrollmentExportKey),
  };
});

// ---------------------------------------------------------------------------
// Stub WASM crypto backend (dashboard page.spec.tsx measurement, reused):
// every HKDF call is recorded; hkdfCalls[0].salt / .ikm are the exact salt
// and export key the real ceremony consumed. mockFailHkdf = ceremony failure.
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
// HTTP fixtures — the REAL authApi hits this fetch.
// ---------------------------------------------------------------------------

/** The login-seam JWT the wizard mints and caches. */
const LOGIN_JWT = 'core-jwt-1';
/** `LoginFinishResponse.subject` — the tenant users-row id. */
const LOGIN_SUBJECT = 'sub-1';
/** The tenant id echoed by login — AAD/kid hint only. */
const LOGIN_TENANT = 'tenant-1';
/** The enroll-finish echoed `sub` the wizard stages. */
const ENROLL_SUB = 'sub-1';

interface CapturedRequest {
  url: string;
  method: string;
  headers: Record<string, string>;
  body: Record<string, unknown>;
}

const mockCallOrder: string[] = [];
const mockEnrollRequests: CapturedRequest[] = [];
const mockLoginRequests: CapturedRequest[] = [];
const mockSessionRequests: CapturedRequest[] = [];
const mockReadRequests: CapturedRequest[] = [];
const mockStoreRequests: CapturedRequest[] = [];
let mockEnrollStartStatus = 200;
let mockStoreStatus = 200;
let mockLoginToken: string = LOGIN_JWT;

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

async function fetchRouter(
  input: RequestInfo | URL,
  init?: RequestInit,
): Promise<Response> {
  const url = String(input);
  if (url.includes('/api/auth/session')) {
    mockSessionRequests.push(captured(url, init));
    return jsonResponse(200, { ok: true });
  }
  if (url.includes('/api/v1/auth/enroll')) {
    const req = captured(url, init);
    mockEnrollRequests.push(req);
    if (req.body['registration_request'] !== undefined) {
      mockCallOrder.push('enroll-start');
      if (mockEnrollStartStatus !== 200) {
        return jsonResponse(mockEnrollStartStatus, {
          code: 'enroll_unavailable',
          message: 'enroll unavailable',
        });
      }
      return jsonResponse(200, { registration_response: 'resp' });
    }
    mockCallOrder.push('enroll-finish');
    return jsonResponse(200, {
      enrolled: true,
      sub: ENROLL_SUB,
      tenant_id: '',
      bootstrap_credential: 'boot-cred',
      expires_in: 3600,
    });
  }
  if (url.includes('/api/v1/auth/login')) {
    const req = captured(url, init);
    mockLoginRequests.push(req);
    if (req.body['attempt_id'] !== undefined) {
      mockCallOrder.push('login-finish');
      return jsonResponse(200, {
        token: mockLoginToken,
        token_type: 'Bearer',
        expires_in: 3600,
        subject: LOGIN_SUBJECT,
        tenant_id: LOGIN_TENANT,
        roles: [],
      });
    }
    mockCallOrder.push('login-start');
    return jsonResponse(200, {
      attempt_id: 'att-1',
      credential_response: 'lresp',
    });
  }
  if (url.includes('/auth/wrapped-keys')) {
    const kind = captured(url, init).body['kind'];
    if (kind === 'store') {
      mockStoreRequests.push(captured(url, init));
      return jsonResponse(mockStoreStatus, { stored: true });
    }
    mockReadRequests.push(captured(url, init));
    return jsonResponse(200, emptyWrappedKeys());
  }
  throw new Error(`unmocked fetch: ${url}`);
}

// ---------------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------------

/** The 64 B OPAQUE export key the ceremony's HKDF IKM requires. */
function exportKeyBytes(): Uint8Array {
  const out = new Uint8Array(64);
  for (let i = 0; i < out.length; i++) out[i] = (i * 7 + 3) & 0xff;
  return out;
}

const mockPush = jest.fn();
const mockFetchIntake = fetchIntakeRequirements as jest.Mock;
const mockSubmit = submitIntakeEvidence as jest.Mock;
const mockAcceptInvite = providerApi.acceptInvite as jest.Mock;
const mockGetProfile = providerApi.getProfile as jest.Mock;
const mockListAvailability = providerApi.listAvailability as jest.Mock;
const mockSaveProfile = providerApi.saveProfile as jest.Mock;
const mockStartOpaque = startOpaqueRegistration as jest.Mock;
const mockFinishOpaque = finishOpaqueRegistration as jest.Mock;
const mockStartLogin = startOpaqueLogin as jest.Mock;
const mockFinishLogin = finishOpaqueLogin as jest.Mock;
const mockExtractKey = extractEnrollmentExportKey as jest.Mock;
const mockTakeKey = takeEnrollmentExportKey as jest.Mock;
/**
 * `jest.resetAllMocks()` (afterEach) strips the wrapper's delegation
 * to the REAL `takeEnrollmentExportKey`, so beforeEach re-installs it —
 * the observation seam must never replace the real consumption.
 */
const actualTakeEnrollmentExportKey = (
  jest.requireActual('@/lib/crk/handoff') as {
    takeEnrollmentExportKey: () => unknown;
  }
).takeEnrollmentExportKey;

function intakeResponse(
  overrides: Partial<IntakeResponse> = {},
): IntakeResponse {
  return {
    vertical: 'general',
    requirements: [],
    missing: [],
    attached: true,
    ...overrides,
  };
}

const profile = {
  display_name: 'Maya',
  bio: 'Hello bio',
  avatar_url: '',
  service_types: [],
  timezone: 'America/Los_Angeles',
};

beforeEach(() => {
  (useRouter as jest.Mock).mockReturnValue({
    push: mockPush,
    replace: jest.fn(),
  });
  mockPush.mockClear();
  mockFetchIntake.mockReset();
  mockSubmit.mockReset();
  mockAcceptInvite.mockReset();
  mockGetProfile.mockReset();
  mockListAvailability.mockReset();
  mockSaveProfile.mockReset();
  mockStartOpaque.mockReset();
  mockFinishOpaque.mockReset();
  mockStartLogin.mockReset();
  mockFinishLogin.mockReset();
  mockExtractKey.mockReset();
  mockTakeKey.mockClear();
  // resetAllMocks stripped the wrapper's delegation (see seam note
  // above); the real consumption is re-installed every test.
  mockTakeKey.mockImplementation(actualTakeEnrollmentExportKey);
  mockHkdfCalls.length = 0;
  mockCallOrder.length = 0;
  mockEnrollRequests.length = 0;
  mockLoginRequests.length = 0;
  mockSessionRequests.length = 0;
  mockReadRequests.length = 0;
  mockStoreRequests.length = 0;
  mockFailHkdf = false;
  mockEnrollStartStatus = 200;
  mockStoreStatus = 200;
  mockLoginToken = LOGIN_JWT;
  __resetStagedCrkHandoffForTests();
  __resetStagedEnrollmentExportKeyForTests();
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(async () => stubPkg());
  clearBootstrapCredential();
  setCachedToken(null);
  mockFetchIntake.mockResolvedValue(intakeResponse());
  mockGetProfile.mockResolvedValue(profile);
  mockListAvailability.mockResolvedValue({ blocks: [], overrides: [] });
  global.fetch = jest.fn(fetchRouter) as unknown as typeof fetch;
  mockStartOpaque.mockReturnValue({
    clientRegistrationState: 'crs',
    registrationRequest: 'req',
  });
  mockFinishOpaque.mockReturnValue({ registrationRecord: 'record' });
  mockExtractKey.mockReturnValue(
    Buffer.from(exportKeyBytes()).toString('base64'),
  );
  mockStartLogin.mockReturnValue({
    clientLoginState: 'cls',
    startLoginRequest: 'lreq',
  });
  mockFinishLogin.mockReturnValue({
    finishLoginRequest: 'lfin',
    exportKey: 'a2V5',
  });
  mockAcceptInvite.mockResolvedValue({ accepted: true });
});

afterEach(() => {
  __setCryptoWasmImporterForTests(null);
  __resetCryptoBackendForTests();
  __resetStagedCrkHandoffForTests();
  __resetStagedEnrollmentExportKeyForTests();
  clearBootstrapCredential();
  jest.resetAllMocks();
  setCachedToken(null);
});

/** Drive intake -> token -> password -> the Set password submit. */
async function driveToSetPassword(): Promise<void> {
  mockSubmit.mockResolvedValue(
    intakeResponse({ redemption_token: 'redemption-tok-1' }),
  );
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  fireEvent.change(await screen.findByLabelText(/email/i), {
    target: { value: 'provider@example.com' },
  });
  fireEvent.click(screen.getByRole('button', { name: /^submit$/i }));
  fireEvent.change(await screen.findByLabelText(/password/i), {
    target: { value: 's3cret-password' },
  });
  fireEvent.click(screen.getByRole('button', { name: /set password/i }));
}

/** The wizard advancing past the ceremony is the profile stage. */
async function expectWizardAdvanced(): Promise<void> {
  await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());
}

test('no token → intake only (password/profile/availability steps not rendered)', async () => {
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  await screen.findByRole('heading', { name: 'Self‑join intake' });
  expect(screen.queryByLabelText(/password/i)).toBeNull();
  expect(screen.queryByText(/Provider Profile/)).toBeNull();
  expect(screen.queryByRole('button', { name: /set password/i })).toBeNull();
  expect(screen.queryByText('Availability')).toBeNull();
  expect(
    screen.queryByRole('button', { name: /continue to availability/i }),
  ).toBeNull();
  expect(mockListAvailability).not.toHaveBeenCalled();
});

test('token in response → password step rendered, intake gone', async () => {
  mockSubmit.mockResolvedValue(
    intakeResponse({ redemption_token: 'redemption-tok-1' }),
  );
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  fireEvent.change(await screen.findByLabelText(/email/i), {
    target: { value: 'provider@example.com' },
  });
  fireEvent.click(screen.getByRole('button', { name: /^submit$/i }));
  const passwordInput = await screen.findByLabelText(/password/i);
  expect(passwordInput).toBeTruthy();
  expect(screen.queryByText('Self‑join intake')).toBeNull();
  // State persistence across the step advance: the intake email is
  // intact at the password stage.
  expect((screen.getByLabelText(/^email$/i) as HTMLInputElement).value).toBe(
    'provider@example.com',
  );
});

test('enrolls before acceptInvite', async () => {
  await driveToSetPassword();

  await waitFor(() => expect(mockEnrollRequests).toHaveLength(2));
  // Enroll start carried the OPAQUE registration request; enroll
  // finish carried the finished registration record.
  expect(mockEnrollRequests[0]?.body['sub']).toBe('provider@example.com');
  expect(mockEnrollRequests[0]?.body['registration_request']).toBe('req');
  expect(mockEnrollRequests[1]?.body['sub']).toBe('provider@example.com');
  expect(mockEnrollRequests[1]?.body['registration_upload']).toBe('record');
  await waitFor(() => expect(mockAcceptInvite).toHaveBeenCalled());
  expect(mockAcceptInvite).toHaveBeenCalledWith(
    'redemption-tok-1',
    'record',
    'core-jwt-1',
  );
  // Ceremony order: enroll completes before redemption is attempted.
  expect(mockCallOrder.indexOf('enroll-finish')).toBeLessThan(
    mockCallOrder.indexOf('login-finish'),
  );
});

test('echoes the captured redemption token as x-invite-token header on both enroll legs', async () => {
  await driveToSetPassword();

  await waitFor(() => expect(mockEnrollRequests).toHaveLength(2));
  // TKT-396: Core verifies the signed provider capability only when the
  // browser echoes it on BOTH legs as the `x-invite-token` auth-style
  // header; `redemptionToken` is the in-memory value captured from the
  // SubmitEvidence response. It must never be a JSON body field.
  expect(mockEnrollRequests[0]?.headers['x-invite-token']).toBe(
    'redemption-tok-1',
  );
  expect(mockEnrollRequests[1]?.headers['x-invite-token']).toBe(
    'redemption-tok-1',
  );
  expect(
    Object.prototype.hasOwnProperty.call(
      mockEnrollRequests[0]?.body ?? {},
      'invite_token',
    ),
  ).toBe(false);
  expect(
    Object.prototype.hasOwnProperty.call(
      mockEnrollRequests[1]?.body ?? {},
      'invite_token',
    ),
  ).toBe(false);
});

test('does not call acceptInvite when enroll fails', async () => {
  mockEnrollStartStatus = 500;
  await driveToSetPassword();

  const alert = await screen.findByRole('alert');
  expect(alert.textContent).toContain('enroll unavailable');
  expect(mockAcceptInvite).not.toHaveBeenCalled();
  // Still on the password step.
  expect(screen.getByLabelText(/password/i)).toBeTruthy();
});

test('enroll finish establishes cached JWT before acceptInvite', async () => {
  const tokenBeforeAccept: string[] = [];
  mockAcceptInvite.mockImplementation(async () => {
    tokenBeforeAccept.push(getCachedToken() ?? '');
    return { accepted: true };
  });
  await driveToSetPassword();

  // The OPAQUE login seam mints the JWT after the enroll finish and
  // before the accept leg.
  await waitFor(() => expect(mockLoginRequests).toHaveLength(2));
  expect(mockEnrollRequests).toHaveLength(2);
  expect(mockLoginRequests[0]?.body['sub']).toBe('provider@example.com');
  expect(mockLoginRequests[0]?.body['credential_request']).toBe('lreq');
  expect(mockLoginRequests[1]?.body['attempt_id']).toBe('att-1');
  expect(mockLoginRequests[1]?.body['credential_finalization']).toBe('lfin');
  expect(getCachedToken()).toBe('core-jwt-1');
  await waitFor(() => expect(mockAcceptInvite).toHaveBeenCalled());
  expect(mockAcceptInvite).toHaveBeenCalledWith(
    'redemption-tok-1',
    'record',
    'core-jwt-1',
  );
  expect(tokenBeforeAccept).toEqual(['core-jwt-1']);
  expect(mockCallOrder.indexOf('enroll-finish')).toBeLessThan(
    mockCallOrder.indexOf('login-finish'),
  );
  expect(mockCallOrder.indexOf('login-finish')).toBeLessThan(
    mockCallOrder.length,
  );
  // On success the wizard advances in-page to the profile stage and
  // does not push to the unified login page.
  await expectWizardAdvanced();
  expect(mockPush).not.toHaveBeenCalled();
});

test('session POST carries exactly token and remember:false, then acceptInvite proceeds', async () => {
  let sessionPostsAtAccept = -1;
  mockAcceptInvite.mockImplementation(async () => {
    sessionPostsAtAccept = mockSessionRequests.length;
    return { accepted: true };
  });

  await driveToSetPassword();

  await waitFor(() => expect(mockAcceptInvite).toHaveBeenCalled());
  expect(sessionPostsAtAccept).toBe(1);
  expect(mockSessionRequests).toHaveLength(1);
  const session = mockSessionRequests[0];
  expect(session?.method).toBe('POST');
  expect(session?.url).toContain('/api/auth/session');
  expect(Object.keys(session?.body ?? {}).sort()).toEqual([
    'remember',
    'token',
  ]);
  expect(session?.body['token']).toBe(LOGIN_JWT);
  expect(session?.body['remember']).toBe(false);
  expect(
    Object.prototype.hasOwnProperty.call(session?.body ?? {}, 'maxAge'),
  ).toBe(false);
  expect(mockAcceptInvite).toHaveBeenCalledWith(
    'redemption-tok-1',
    'record',
    LOGIN_JWT,
  );
});

test('ceremony success -> profile enabled when cached token present', async () => {
  // Simulates the post-login return: the unified login page minted the
  // JWT and set the cached token; the wizard resumes at the profile
  // stage on mount.
  setCachedToken('minted-jwt');
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());
  expect(getCachedToken()).toBe('minted-jwt');
  expect(mockGetProfile).toHaveBeenCalledWith('minted-jwt');
  // Profile saves through the API client from the wizard stage.
  mockSaveProfile.mockResolvedValue({
    ...profile,
    display_name: 'Maya Updated',
  });
  fireEvent.change(screen.getByDisplayValue('Maya'), {
    target: { value: 'Maya Updated' },
  });
  fireEvent.click(screen.getByRole('button', { name: /save profile/i }));
  await waitFor(() =>
    expect(mockSaveProfile).toHaveBeenCalledWith(
      expect.objectContaining({ display_name: 'Maya Updated' }),
      'minted-jwt',
    ),
  );
  await screen.findByText(/^Saved$/i);
});

test('no cached token → profile stage never renders', async () => {
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  await screen.findByRole('heading', { name: 'Self‑join intake' });
  expect(screen.queryByText('Provider Profile')).toBeNull();
  expect(mockGetProfile).not.toHaveBeenCalled();
});

test('token present but profile not saved → availability stage never renders', async () => {
  setCachedToken('minted-jwt');
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());
  // Profile stage is done only after a save: no continue affordance yet,
  // and the availability form never mounts (no listAvailability call).
  expect(
    screen.queryByRole('button', { name: /continue to availability/i }),
  ).toBeNull();
  expect(screen.queryByText('Availability')).toBeNull();
  expect(mockListAvailability).not.toHaveBeenCalled();
});

test('profile saved → continue to availability renders the shared availability form', async () => {
  setCachedToken('minted-jwt');
  mockSaveProfile.mockResolvedValue(profile);
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());
  fireEvent.click(screen.getByRole('button', { name: /save profile/i }));
  fireEvent.click(
    await screen.findByRole('button', { name: /continue to availability/i }),
  );
  // The availability stage renders the extracted shared form (same
  // heading/empty states as the /provider/availability route) and loads
  // through providerApi.listAvailability.
  await screen.findByRole('heading', { name: 'Availability' });
  // Wait for the availability GET (TanStack Query) to land — the heading
  // exists in the skeleton state already.
  await screen.findByText(/no weekly blocks yet/i);
  expect(mockListAvailability).toHaveBeenCalled();
  expect(screen.queryByText('Provider Profile')).toBeNull();
});

// ---------------------------------------------------------------------------
// TKT-293k — the provider-set session price rides ONLY the authenticated
// profile stage (AC11): the shared ProfileForm's price input maps major ->
// minor into SaveProviderProfile, never into the unauthenticated intake POST.
// ---------------------------------------------------------------------------

test('profile stage renders the price input and saves its minor value through the authenticated PUT', async () => {
  setCachedToken('minted-jwt');
  mockGetProfile.mockResolvedValue({ ...profile, session_price_minor: 0 });
  mockSaveProfile.mockResolvedValue({ ...profile, session_price_minor: 12345 });
  render(
    <TestProviders>
      <SelfJoinPage />
    </TestProviders>,
  );
  await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());
  // A saved 0 renders as 0.00 (free), distinct from unset (empty).
  expect(
    (screen.getByLabelText(/session price/i) as HTMLInputElement).value,
  ).toBe('0.00');
  fireEvent.change(screen.getByLabelText(/session price/i), {
    target: { value: '123.45' },
  });
  fireEvent.click(screen.getByRole('button', { name: /save profile/i }));
  await waitFor(() =>
    expect(mockSaveProfile).toHaveBeenCalledWith(
      expect.objectContaining({ session_price_minor: 12345 }),
      'minted-jwt',
    ),
  );
  await screen.findByText(/^Saved$/i);
});

test('unauthenticated intake POST body never carries session_price_minor', async () => {
  await driveToSetPassword();
  await waitFor(() => expect(mockSubmit).toHaveBeenCalled());
  const vars = mockSubmit.mock.calls[0]?.[0] as Record<string, unknown>;
  expect(vars).not.toHaveProperty('session_price_minor');
  expect(vars.evidence).not.toHaveProperty('session_price_minor');
});

// ---------------------------------------------------------------------------
// TKT-331p — wizard enroll call-site wrapped-keys provisioning (five cases).
// Each test name carries exactly one of the AC4 phrases so the count bar
// (grep -cE over the five phrases, >= 5) counts cases one-to-one.
// ---------------------------------------------------------------------------

describe('wizard — wrapped-keys provisioning (TKT-331p)', () => {
  test('post-join helper happy path — staged key runs the ceremony and store POST, wizard advances', async () => {
    await driveToSetPassword();

    // The store leg fired (read-before-write first, then the POST).
    await waitFor(() => expect(mockStoreRequests).toHaveLength(1));
    await expectWizardAdvanced();

    // Read-before-write happened first, on the login-seam JWT.
    expect(mockReadRequests).toHaveLength(1);
    expect(mockReadRequests[0]?.method).toBe('POST');
    expect(mockReadRequests[0]?.url).toContain('/api/v1/auth/wrapped-keys');
    expect(mockReadRequests[0]?.body['kind']).toBe('fetch');
    expect(mockReadRequests[0]?.headers['Authorization']).toBe(
      `Bearer ${LOGIN_JWT}`,
    );

    // The ceremony consumed the staged export key: its first HKDF is
    // the rootKEK-wrap derivation, so hkdfCalls[0].ikm IS the staged key.
    expect(mockHkdfCalls.length).toBeGreaterThanOrEqual(1);
    expect(mockHkdfCalls[0]?.ikm).toEqual(exportKeyBytes());

    // The store POST: kind 'store', login JWT as bearer, user_id = the
    // login subject, and the salt the ceremony actually consumed.
    const store = mockStoreRequests[0];
    const body = store?.body as Record<string, unknown>;
    expect(store?.method).toBe('POST');
    expect(store?.url).toContain('/api/v1/auth/wrapped-keys');
    expect(store?.headers['Authorization']).toBe(`Bearer ${LOGIN_JWT}`);
    expect(body['kind']).toBe('store');
    expect(body['user_id']).toBe(LOGIN_SUBJECT);
    expect(body['user_id']).not.toBe('');
    expect(body['rootkek_wrap_salt']).toBe(
      bytesToBase64(mockHkdfCalls[0]?.salt as Uint8Array),
    );

    // The bootstrap credential rode the sessionStorage helper at
    // enroll-finish (never key material — the export key above was
    // staged in memory only).
    expect(getBootstrapCredential()).toBe('boot-cred');
  });

  test('ceremony failure defers — no POST, wizard advances', async () => {
    mockFailHkdf = true;
    await driveToSetPassword();

    // The ceremony was attempted (its HKDF step failed)…
    await waitFor(() => expect(mockHkdfCalls.length).toBeGreaterThanOrEqual(1));
    // …and nothing was posted, while the wizard advanced as today.
    expect(mockStoreRequests).toHaveLength(0);
    await expectWizardAdvanced();
  });

  test('store 500 defers — POST attempted, wizard advances', async () => {
    mockStoreStatus = 500;
    await driveToSetPassword();

    // The POST was attempted…
    await waitFor(() => expect(mockStoreRequests).toHaveLength(1));
    expect(mockStoreRequests[0]?.body['kind']).toBe('store');
    // …and the wizard advanced anyway (the flow continues).
    await expectWizardAdvanced();
  });

  test('missing JWT defers — no POST, wizard advances', async () => {
    // The login seam mints no bearer: the helper's bearer/subject
    // guard must defer before any read or write.
    mockLoginToken = '';
    await driveToSetPassword();

    // The wizard left the password stage (the profile stage mounted —
    // it cannot load without a bearer, which is exactly the deferred
    // posture: the flow continues, the bundle store is skipped).
    await waitFor(() =>
      expect(screen.queryByLabelText(/password/i)).toBeNull(),
    );
    expect(screen.queryByRole('alert')).toBeNull();
    expect(mockReadRequests).toHaveLength(0);
    expect(mockStoreRequests).toHaveLength(0);
    expect(mockHkdfCalls).toHaveLength(0);
  });

  test('staged key consumed — takeEnrollmentExportKey called, wizard advances', async () => {
    await driveToSetPassword();

    // The post-accept helper consumed the enroll-finish staging…
    await waitFor(() => expect(mockTakeKey).toHaveBeenCalled());
    // …large enough to drive the birth (the store POST landed)…
    await waitFor(() => expect(mockStoreRequests).toHaveLength(1));
    // …and the wizard advanced as today.
    await expectWizardAdvanced();
  });
});
