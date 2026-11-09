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
import { authApi } from '@/lib/auth/api';
import {
  startOpaqueRegistration,
  finishOpaqueRegistration,
  startOpaqueLogin,
  finishOpaqueLogin,
} from '@/lib/opaque-client';
import { setCachedToken, getCachedToken } from '@/lib/token-store';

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

jest.mock('@/lib/auth/api', () => ({
  authApi: {
    authEnrollStart: jest.fn(),
    authEnrollFinish: jest.fn(),
    authLoginStart: jest.fn(),
    authLoginFinish: jest.fn(),
  },
}));

const mockPush = jest.fn();
const mockFetch = fetchIntakeRequirements as jest.Mock;
const mockSubmit = submitIntakeEvidence as jest.Mock;
const mockAcceptInvite = providerApi.acceptInvite as jest.Mock;
const mockGetProfile = providerApi.getProfile as jest.Mock;
const mockListAvailability = providerApi.listAvailability as jest.Mock;
const mockSaveProfile = providerApi.saveProfile as jest.Mock;
const mockEnrollStart = authApi.authEnrollStart as jest.Mock;
const mockEnrollFinish = authApi.authEnrollFinish as jest.Mock;
const mockLoginStart = authApi.authLoginStart as jest.Mock;
const mockLoginFinish = authApi.authLoginFinish as jest.Mock;
const mockStartOpaque = startOpaqueRegistration as jest.Mock;
const mockFinishOpaque = finishOpaqueRegistration as jest.Mock;
const mockStartLogin = startOpaqueLogin as jest.Mock;
const mockFinishLogin = finishOpaqueLogin as jest.Mock;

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
  mockFetch.mockReset();
  mockSubmit.mockReset();
  mockAcceptInvite.mockReset();
  mockGetProfile.mockReset();
  mockListAvailability.mockReset();
  mockSaveProfile.mockReset();
  mockEnrollStart.mockReset();
  mockEnrollFinish.mockReset();
  mockLoginStart.mockReset();
  mockLoginFinish.mockReset();
  mockStartOpaque.mockReset();
  mockFinishOpaque.mockReset();
  mockStartLogin.mockReset();
  mockFinishLogin.mockReset();
  setCachedToken(null);
  mockFetch.mockResolvedValue(intakeResponse());
  mockGetProfile.mockResolvedValue(profile);
  mockListAvailability.mockResolvedValue({ blocks: [], overrides: [] });
  global.fetch = jest
    .fn()
    .mockResolvedValue({ ok: true }) as unknown as typeof fetch;
  mockStartOpaque.mockReturnValue({
    clientRegistrationState: 'crs',
    registrationRequest: 'req',
  });
  mockEnrollStart.mockResolvedValue({ registration_response: 'resp' });
  mockFinishOpaque.mockReturnValue({ registrationRecord: 'record' });
  mockEnrollFinish.mockResolvedValue({
    enrolled: true,
    sub: 'sub-1',
    tenant_id: '',
    bootstrap_credential: 'boot-cred',
    expires_in: 3600,
  });
  mockStartLogin.mockReturnValue({
    clientLoginState: 'cls',
    startLoginRequest: 'lreq',
  });
  mockLoginStart.mockResolvedValue({
    attempt_id: 'att-1',
    credential_response: 'lresp',
  });
  mockFinishLogin.mockReturnValue({
    finishLoginRequest: 'lfin',
    exportKey: 'a2V5',
  });
  mockLoginFinish.mockResolvedValue({
    token: 'core-jwt-1',
    subject: 'sub-1',
    tenant_id: 'tenant-1',
    expires_in: 3600,
  });
  mockAcceptInvite.mockResolvedValue({ accepted: true });
});

afterEach(() => {
  jest.resetAllMocks();
  setCachedToken(null);
});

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

  await waitFor(() => expect(mockEnrollFinish).toHaveBeenCalled());
  expect(mockEnrollStart).toHaveBeenCalledWith(
    'provider@example.com',
    'req',
    'independent',
  );
  expect(mockEnrollFinish).toHaveBeenCalledWith(
    'provider@example.com',
    'record',
    'independent',
  );
  await waitFor(() => expect(mockAcceptInvite).toHaveBeenCalled());
  expect(mockAcceptInvite).toHaveBeenCalledWith(
    'redemption-tok-1',
    'record',
    'core-jwt-1',
  );
  // Ceremony order: enroll completes before redemption is attempted.
  expect(mockEnrollFinish.mock.invocationCallOrder[0]).toBeLessThan(
    mockAcceptInvite.mock.invocationCallOrder[0],
  );
});

test('does not call acceptInvite when enroll fails', async () => {
  mockSubmit.mockResolvedValue(
    intakeResponse({ redemption_token: 'redemption-tok-1' }),
  );
  mockEnrollStart.mockRejectedValueOnce(new Error('enroll unavailable'));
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

  const alert = await screen.findByRole('alert');
  expect(alert.textContent).toContain('enroll unavailable');
  expect(mockAcceptInvite).not.toHaveBeenCalled();
  // Still on the password step.
  expect(screen.getByLabelText(/password/i)).toBeTruthy();
});

test('enroll finish establishes cached JWT before acceptInvite', async () => {
  mockSubmit.mockResolvedValue(
    intakeResponse({ redemption_token: 'redemption-tok-1' }),
  );
  const tokenBeforeAccept: string[] = [];
  mockAcceptInvite.mockImplementation(async () => {
    tokenBeforeAccept.push(getCachedToken() ?? '');
    return { accepted: true };
  });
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

  // The OPAQUE login seam mints the JWT after the enroll finish and
  // before the accept leg.
  await waitFor(() => expect(mockLoginFinish).toHaveBeenCalled());
  expect(mockEnrollFinish).toHaveBeenCalled();
  expect(mockLoginStart).toHaveBeenCalledWith('provider@example.com', 'lreq');
  expect(mockLoginFinish).toHaveBeenCalledWith('att-1', 'lfin');
  expect(getCachedToken()).toBe('core-jwt-1');
  await waitFor(() => expect(mockAcceptInvite).toHaveBeenCalled());
  expect(mockAcceptInvite).toHaveBeenCalledWith(
    'redemption-tok-1',
    'record',
    'core-jwt-1',
  );
  expect(tokenBeforeAccept).toEqual(['core-jwt-1']);
  expect(mockEnrollFinish.mock.invocationCallOrder[0]).toBeLessThan(
    mockLoginFinish.mock.invocationCallOrder[0],
  );
  expect(mockLoginFinish.mock.invocationCallOrder[0]).toBeLessThan(
    mockAcceptInvite.mock.invocationCallOrder[0],
  );
  // On success the wizard advances in-page to the profile stage and
  // does not push to the unified login page.
  await waitFor(() => expect(screen.getByDisplayValue('Maya')).toBeTruthy());
  expect(mockPush).not.toHaveBeenCalled();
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
