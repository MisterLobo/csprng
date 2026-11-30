/**
 * TKT-051e — provisional entry route (apps/web/src/app/provisional/page.tsx).
 *
 * The file's location (app/provisional/page.tsx) IS the /provisional route
 * (App Router); the unit-level bar below proves the default export renders
 * the entry flow at that route. ACs covered: AC1 (route renders at
 * /provisional), AC2 (OTP issue/verify flow drives the ephemeral
 * sessionStorage write under 'csprng_provisional_session'), AC5 (zero-residue
 * cleanup nulls the key after expiry), AC6 (generic copy — no 'account
 * exists' enumeration leak in any rendered state).
 */
import React, { act } from 'react';
import { render, screen, fireEvent, waitFor } from '@testing-library/react';

jest.mock('next/navigation', () => ({
  useRouter: () => ({ push: jest.fn(), replace: jest.fn(), back: jest.fn() }),
}));

const mockIssueOtp = jest.fn();
const mockVerifyOtp = jest.fn();
jest.mock('@/lib/provisional/api', () => ({
  issueOtp: (...args: unknown[]) => mockIssueOtp(...args),
  verifyOtp: (...args: unknown[]) => mockVerifyOtp(...args),
  // Faithful to the real writeProvisionalSession: the ephemeral storage write
  // the AC2 bar asserts on (sessionStorage under the storage key).
  writeProvisionalSession: (s: { token: string; expiresAt: number }) =>
    window.sessionStorage.setItem(
      'csprng_provisional_session',
      JSON.stringify(s),
    ),
}));

import ProvisionalPage from './page';

const STORAGE_KEY = 'csprng_provisional_session';
const FUTURE = '2030-01-01T00:00:00.000Z';

beforeEach(() => {
  jest.clearAllMocks();
  window.sessionStorage.clear();
  mockIssueOtp.mockResolvedValue({ challenge_id: 'ch-1', expires_in: 600 });
  mockVerifyOtp.mockResolvedValue({
    session_token: 'tok-1',
    expires_at: FUTURE,
  });
});

afterEach(() => {
  jest.useRealTimers();
  window.sessionStorage.clear();
});

async function driveToOtpForm() {
  fireEvent.change(screen.getByLabelText('Email'), {
    target: { value: 'guest@example.com' },
  });
  fireEvent.click(screen.getByRole('button', { name: 'Send code' }));
  await screen.findByLabelText('OTP code');
}

describe('TKT-051e — /provisional route (AC1)', () => {
  it('renders the provisional entry at /provisional: heading, email field, Send code', () => {
    render(<ProvisionalPage />);

    expect(
      screen.getByRole('heading', { name: 'Provisional guest' }),
    ).toBeTruthy();
    expect(screen.getByLabelText('Email')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Send code' })).toBeTruthy();
    expect(screen.queryByLabelText('OTP code')).toBeNull();
  });
});

describe('TKT-051e — OTP issue/verify flow (AC2)', () => {
  it('issues an OTP for the entered email, then verifies and stores the ephemeral session', async () => {
    render(<ProvisionalPage />);
    await driveToOtpForm();

    expect(mockIssueOtp).toHaveBeenCalledWith('guest@example.com');

    fireEvent.change(screen.getByLabelText('OTP code'), {
      target: { value: '123456' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Verify' }));

    await waitFor(() =>
      expect(window.sessionStorage.getItem(STORAGE_KEY)).not.toBeNull(),
    );
    expect(mockVerifyOtp).toHaveBeenCalledWith('ch-1', '123456');
    expect(JSON.parse(window.sessionStorage.getItem(STORAGE_KEY)!)).toEqual({
      token: 'tok-1',
      expiresAt: new Date(FUTURE).getTime(),
    });
  });

  it('surfaces generic errors without leaking account state on issue/verify failure', async () => {
    mockIssueOtp.mockRejectedValueOnce(new Error('boom'));
    render(<ProvisionalPage />);

    fireEvent.change(screen.getByLabelText('Email'), {
      target: { value: 'guest@example.com' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Send code' }));

    expect((await screen.findByRole('alert')).textContent).toBe(
      'Could not send code. Please try again.',
    );
    expect(window.sessionStorage.getItem(STORAGE_KEY)).toBeNull();
  });
});

describe('TKT-051e — zero-residue cleanup (AC5)', () => {
  it('nulls sessionStorage after the session expires', async () => {
    jest.useFakeTimers();
    // Session already expired at verify time: the page arms
    // setTimeout(max(0, expiresAt - now)) = 0, which removes the key.
    mockVerifyOtp.mockResolvedValue({
      session_token: 'tok-1',
      expires_at: new Date(Date.now() - 1000).toISOString(),
    });

    render(<ProvisionalPage />);
    await driveToOtpForm();
    fireEvent.change(screen.getByLabelText('OTP code'), {
      target: { value: '123456' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Verify' }));

    await waitFor(() =>
      expect(window.sessionStorage.getItem(STORAGE_KEY)).not.toBeNull(),
    );

    await act(async () => {
      await jest.runAllTimersAsync();
    });

    expect(window.sessionStorage.getItem(STORAGE_KEY)).toBeNull();
  });

  it('clears the OTP challenge when the code expires (600s)', async () => {
    jest.useFakeTimers();
    render(<ProvisionalPage />);
    fireEvent.change(screen.getByLabelText('Email'), {
      target: { value: 'guest@example.com' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Send code' }));
    await screen.findByLabelText('OTP code');

    await act(async () => {
      await jest.advanceTimersByTimeAsync(600 * 1000 + 1);
    });

    expect(screen.queryByLabelText('OTP code')).toBeNull();
    expect(screen.getByLabelText('Email')).toBeTruthy();
  });
});

describe('TKT-051e — generic copy, no enumeration leak (AC6)', () => {
  it('no rendered state contains "account exists"', async () => {
    const { container } = render(<ProvisionalPage />);
    expect(container.textContent).not.toMatch(/account exists/i);

    await driveToOtpForm();
    expect(container.textContent).not.toMatch(/account exists/i);

    mockVerifyOtp.mockRejectedValueOnce(new Error('boom'));
    fireEvent.change(screen.getByLabelText('OTP code'), {
      target: { value: '000000' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Verify' }));

    expect((await screen.findByRole('alert')).textContent).toBe(
      'Invalid or expired code. Please try again.',
    );
    expect(container.textContent).not.toMatch(/account exists/i);
  });
});
