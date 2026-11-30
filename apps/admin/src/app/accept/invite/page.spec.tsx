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
 *
 * TKT-316o adds the landing-route pins: fresh first-admin (b2.org_admin)
 * accept pushes `/tenant-onboard/welcome` (never payment); any other role
 * is unchanged (`/settings/tenant`); a consumed-and-valid invite whose
 * context carries a server-authoritative `resume_route` pushes exactly
 * that route (never re-derived); and the whole failure class renders one
 * byte-identical generic denial (no oracle).
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';

const mockNavigation = { push: jest.fn() };
const mockRouter = { push: mockNavigation.push };
jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams('token=tok-123'),
  useRouter: () => mockRouter,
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
import { GENERIC_ACCEPT_DENIAL } from '@/lib/admin-accept/api';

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

function acceptHandler(contextStatus = 200, role = 'b2.org_admin') {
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
        role,
        audience: role,
      });
    }
    return jsonResponse(404, {});
  };
}

/** Context body carrying an explicit payload (resume-route pinning). */
function contextHandler(body: unknown, status = 200) {
  return (url: string) => {
    if (url.startsWith('/v1/invitations/tok-123/accept')) {
      return jsonResponse(200, { tenant_slug: 'acme' });
    }
    if (url.startsWith('/v1/invitations/tok-123/enroll/start')) {
      return jsonResponse(200, { registration_response: 'resp' });
    }
    if (url.startsWith('/v1/invitations/')) {
      return jsonResponse(status, body);
    }
    return jsonResponse(404, {});
  };
}

/** Accept response carrying an explicit resume_route. */
function resumeOnAcceptHandler(resumeRoute: unknown) {
  return (url: string) => {
    if (url.startsWith('/v1/invitations/tok-123/accept')) {
      return jsonResponse(200, {
        tenant_slug: 'acme',
        resume_route: resumeRoute,
      });
    }
    if (url.startsWith('/v1/invitations/tok-123/enroll/start')) {
      return jsonResponse(200, { registration_response: 'resp' });
    }
    if (url.startsWith('/v1/invitations/')) {
      return jsonResponse(200, {
        tenant_name: 'Acme',
        role: 'b2.org_admin',
        audience: 'b2.org_admin',
      });
    }
    return jsonResponse(404, {});
  };
}

/** Accept POST fails — the failure class renders one denial. */
function acceptFailsHandler() {
  return (url: string) => {
    if (url.startsWith('/v1/invitations/tok-123/accept')) {
      return jsonResponse(500, {});
    }
    if (url.startsWith('/v1/invitations/tok-123/enroll/start')) {
      return jsonResponse(200, { registration_response: 'resp' });
    }
    if (url.startsWith('/v1/invitations/')) {
      return jsonResponse(200, {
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
  mockNavigation.push.mockClear();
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

describe('accept invite page landing pins (TKT-316o)', () => {
  it('fresh first-admin accept pushes /tenant-onboard/welcome — never payment', async () => {
    installFetch(acceptHandler(200, 'b2.org_admin'));
    render(<AcceptInvitePage />);
    await screen.findByLabelText('Email');

    await fillEmailAndPassword('long-enough-1', 'long-enough-1');
    fireEvent.click(screen.getByRole('button', { name: 'Accept invitation' }));

    await waitFor(() =>
      expect(mockNavigation.push).toHaveBeenCalledWith(
        '/tenant-onboard/welcome?slug=acme',
      ),
    );
    expect(mockNavigation.push).not.toHaveBeenCalledWith(
      expect.stringContaining('/tenant-onboard/payment'),
    );
  });

  it('non-first-admin accept pushes /settings/tenant unchanged', async () => {
    installFetch(acceptHandler(200, 'b2.org_member'));
    render(<AcceptInvitePage />);
    await screen.findByLabelText('Email');

    await fillEmailAndPassword('long-enough-1', 'long-enough-1');
    fireEvent.click(screen.getByRole('button', { name: 'Accept invitation' }));

    await waitFor(() =>
      expect(mockNavigation.push).toHaveBeenCalledWith(
        '/settings/tenant?slug=acme',
      ),
    );
  });

  it('resumed-valid invite pushes the resume route verbatim on load and never mints', async () => {
    const calls = installFetch(
      contextHandler({
        role: 'b2.org_admin',
        status: 'consumed',
        expires_at: '2026-11-25T00:00:00.000Z',
        resume_route: '/tenant-onboard/organization?slug=acme',
      }),
    );
    render(<AcceptInvitePage />);

    await waitFor(() =>
      expect(mockNavigation.push).toHaveBeenCalledWith(
        '/tenant-onboard/organization?slug=acme',
      ),
    );
    // Resume never mints: no accept POST and no password step rendered.
    const acceptPosts = calls.filter(([url]) => url.includes('/accept'));
    expect(acceptPosts).toHaveLength(0);
    expect(screen.queryByLabelText('Email')).toBeNull();
  });

  it('resume route pushed verbatim — not re-derived or rewritten', async () => {
    installFetch(
      contextHandler({
        role: 'b2.org_admin',
        status: 'consumed',
        expires_at: '2026-11-25T00:00:00.000Z',
        resume_route: '/tenant-onboard/fees?slug=acme&from=resume',
      }),
    );
    render(<AcceptInvitePage />);

    await waitFor(() =>
      expect(mockNavigation.push).toHaveBeenCalledWith(
        '/tenant-onboard/fees?slug=acme&from=resume',
      ),
    );
    expect(mockNavigation.push).toHaveBeenCalledTimes(1);
  });

  it('present-but-unusable resume route (external URL) renders the generic denial and never pushes', async () => {
    installFetch(
      contextHandler({
        role: 'b2.org_admin',
        status: 'consumed',
        resume_route: 'https://evil.example/collect',
      }),
    );
    render(<AcceptInvitePage />);

    expect(await screen.findByText(GENERIC_ACCEPT_DENIAL)).toBeTruthy();
    expect(mockNavigation.push).not.toHaveBeenCalled();
  });

  it('present-but-unusable resume route (protocol-relative) renders the generic denial and never pushes', async () => {
    installFetch(
      contextHandler({
        role: 'b2.org_admin',
        status: 'consumed',
        resume_route: '//evil.example/collect',
      }),
    );
    render(<AcceptInvitePage />);

    expect(await screen.findByText(GENERIC_ACCEPT_DENIAL)).toBeTruthy();
    expect(mockNavigation.push).not.toHaveBeenCalled();
  });

  it('non-string resume_route renders the generic denial and never pushes', async () => {
    installFetch(
      contextHandler({
        role: 'b2.org_admin',
        status: 'consumed',
        resume_route: 42,
      }),
    );
    render(<AcceptInvitePage />);

    expect(await screen.findByText(GENERIC_ACCEPT_DENIAL)).toBeTruthy();
    expect(mockNavigation.push).not.toHaveBeenCalled();
  });

  it('a server-authoritative resume route on the accept response is pushed verbatim', async () => {
    installFetch(
      resumeOnAcceptHandler('/tenant-onboard/team?slug=acme&resume=1'),
    );
    render(<AcceptInvitePage />);
    await screen.findByLabelText('Email');

    await fillEmailAndPassword('long-enough-1', 'long-enough-1');
    fireEvent.click(screen.getByRole('button', { name: 'Accept invitation' }));

    await waitFor(() =>
      expect(mockNavigation.push).toHaveBeenCalledWith(
        '/tenant-onboard/team?slug=acme&resume=1',
      ),
    );
  });

  it('a malformed resume route on the accept response renders the generic denial and never pushes', async () => {
    installFetch(resumeOnAcceptHandler('https://evil.example/collect'));
    render(<AcceptInvitePage />);
    await screen.findByLabelText('Email');

    await fillEmailAndPassword('long-enough-1', 'long-enough-1');
    fireEvent.click(screen.getByRole('button', { name: 'Accept invitation' }));

    expect(await screen.findByText(GENERIC_ACCEPT_DENIAL)).toBeTruthy();
    expect(mockNavigation.push).not.toHaveBeenCalled();
  });

  it('the whole failure class renders the byte-identical generic denial (no oracle)', async () => {
    const failureBodies: Array<[string, ReturnType<typeof contextHandler>]> = [
      ['404 unknown', contextHandler({}, 404)],
      ['410 expired', contextHandler({}, 410)],
      ['500 error', contextHandler({}, 500)],
      [
        'non-issuable role claim',
        contextHandler({ role: 'b2.super_admin', status: 'pending' }, 200),
      ],
    ];
    const rendered: string[] = [];
    for (const [, handler] of failureBodies) {
      installFetch(handler);
      const view = render(<AcceptInvitePage />);
      const alert = await screen.findByText(GENERIC_ACCEPT_DENIAL);
      rendered.push(alert.textContent ?? '');
      expect(mockNavigation.push).not.toHaveBeenCalled();
      view.unmount();
    }
    // Byte-identical across the class — one denial, zero per-member signal.
    expect(new Set(rendered).size).toBe(1);
  });

  it('unparseable context JSON renders the byte-identical generic denial', async () => {
    const handler = (url: string) => {
      if (url.startsWith('/v1/invitations/')) {
        return {
          ok: true,
          status: 200,
          json: async () => {
            throw new Error('not json');
          },
        } as unknown as Response;
      }
      return jsonResponse(404, {});
    };
    installFetch(handler);
    render(<AcceptInvitePage />);

    expect(await screen.findByText(GENERIC_ACCEPT_DENIAL)).toBeTruthy();
    expect(mockNavigation.push).not.toHaveBeenCalled();
  });

  it('accept POST failure renders the byte-identical generic denial', async () => {
    installFetch(acceptFailsHandler());
    render(<AcceptInvitePage />);
    await screen.findByLabelText('Email');

    await fillEmailAndPassword('long-enough-1', 'long-enough-1');
    fireEvent.click(screen.getByRole('button', { name: 'Accept invitation' }));

    expect(await screen.findByText(GENERIC_ACCEPT_DENIAL)).toBeTruthy();
    expect(mockNavigation.push).not.toHaveBeenCalled();
  });
});
