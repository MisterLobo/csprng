// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-277k accept-page specs. The real admin-accept client (§api.ts)
 * is exercised through a stubbed fetch + mocked OPAQUE WASM client:
 * no network, no wall clock. Assertions cover the password-step gate
 * (AC5), the verification-failure path (AC6), and local
 * strength/confirm validation (AC7).
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams('token=tok-123'),
  useRouter: () => ({ push: jest.fn() }),
}));

jest.mock('@serenity-kit/opaque', () => ({
  ready: Promise.resolve(),
  client: {
    startRegistration: () => ({
      clientRegistrationState: 'state',
      registrationRequest: 'registration-request-bytes',
    }),
    finishRegistration: () => ({
      registrationRecord: 'opaque-record-envelope',
      exportKey: 'export-key',
      serverStaticPublicKey: 'server-key',
    }),
  },
}));

import AcceptInvitePage from './page';
import { CSRF_COOKIE_NAME } from '@/lib/tenant-journey/api';

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

type Handler = (
  url: string,
  init?: RequestInit,
) => Response | Promise<Response>;

function installFetch(handler: Handler) {
  const calls: Array<[string, RequestInit | undefined]> = [];
  const fetchMock = jest.fn(async (url: string, init?: RequestInit) => {
    calls.push([url, init]);
    return handler(url, init);
  });
  global.fetch = fetchMock as unknown as typeof fetch;
  return calls;
}

function acceptHandler(contextStatus = 200) {
  return (url: string) => {
    if (url.startsWith('/v1/invitations/tok-123/accept')) {
      return jsonResponse(200, { tenant_slug: 'acme' });
    }
    if (url.startsWith('/v1/invitations/tok-123/enroll/start')) {
      return jsonResponse(200, { registration_response: 'resp' });
    }
    if (url.startsWith('/v1/invitations/')) {
      return jsonResponse(contextStatus, {
        tenant_name: 'Acme',
        role: 'b2.org_admin',
        audience: 'b2.org_admin',
      });
    }
    return jsonResponse(404, {});
  };
}

const realFetch = global.fetch;

beforeEach(() => {
  document.cookie = `${CSRF_COOKIE_NAME}=csrf-test-token; Path=/`;
});

afterEach(() => {
  global.fetch = realFetch;
  jest.restoreAllMocks();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0; Path=/`;
});

async function fillEmailAndPassword(password: string, confirm: string) {
  const email = screen.getByLabelText('Email') as HTMLInputElement;
  fireEvent.change(email, { target: { value: 'dev@acme.example' } });
  const pw = screen.getByLabelText('Password') as HTMLInputElement;
  fireEvent.change(pw, { target: { value: password } });
  const confirmInput = screen.getByLabelText(
    'Confirm password',
  ) as HTMLInputElement;
  fireEvent.change(confirmInput, { target: { value: confirm } });
}

describe('accept invite page password step (TKT-277k)', () => {
  it('renders the password step only after email verification passes', async () => {
    installFetch(acceptHandler());
    render(<AcceptInvitePage />);

    // Before the context loads: no password step.
    expect(screen.queryByLabelText('Password')).toBeNull();

    // After the context loads but before a well-formed email: still none.
    await screen.findByLabelText('Email');
    expect(screen.queryByLabelText('Password')).toBeNull();

    const email = screen.getByLabelText('Email') as HTMLInputElement;
    fireEvent.change(email, { target: { value: 'dev@acme.example' } });

    // A well-formed email after a loaded context: password + confirm appear.
    expect(screen.getByLabelText('Password')).toBeTruthy();
    expect(screen.getByLabelText('Confirm password')).toBeTruthy();
  });

  it('renders no password step and sends no Record when email verification fails', async () => {
    const calls = installFetch(acceptHandler(404));
    render(<AcceptInvitePage />);

    await waitFor(() => expect(screen.queryByLabelText('Password')).toBeNull());
    // Generic denial shown; nothing to submit, no accept POST exists.
    expect(
      screen.queryByRole('button', { name: /Accept invitation/ }),
    ).toBeNull();
    const acceptPosts = calls.filter(([url]) => url.includes('/accept'));
    expect(acceptPosts).toHaveLength(0);
    const recordsSent = calls.filter(
      ([, init]) =>
        typeof init?.body === 'string' && init.body.includes('record'),
    );
    expect(recordsSent).toHaveLength(0);
  });

  it('validates password strength and confirmation locally', async () => {
    const calls = installFetch(acceptHandler());
    render(<AcceptInvitePage />);
    await screen.findByLabelText('Email');

    // Weak password + mismatched confirm: submit blocked, no network.
    await fillEmailAndPassword('short', 'different');
    const acceptBtn = screen.getByRole('button', {
      name: 'Accept invitation',
    }) as HTMLButtonElement;
    expect(acceptBtn.disabled).toBe(true);
    const before = calls.length;
    fireEvent.click(acceptBtn);
    expect(calls.length).toBe(before);

    // A strong password with a matching confirm unblocks the submit and
    // the accept POST carries the produced Record.
    await fillEmailAndPassword('long-enough-1', 'long-enough-1');
    expect(acceptBtn.disabled).toBe(false);
    fireEvent.click(acceptBtn);
    await waitFor(() =>
      expect(
        calls.some(
          ([url, init]) =>
            url.includes('/accept') &&
            typeof init?.body === 'string' &&
            init.body.includes('"record":"opaque-record-envelope"'),
        ),
      ).toBe(true),
    );
  });
});
