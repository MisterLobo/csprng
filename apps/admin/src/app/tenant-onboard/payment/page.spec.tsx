// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: spec files carry no app typings (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-316g — payment gate page specs. Stripe is mocked end to end: no
 * network, no Stripe SDK, no wall clock. The fetch stub is the real ops
 * client driven through `global.fetch`. Asserts the pinned save chain
 * (setup-intent → confirm → save-method → activation PATCH) runs in
 * order with ONE stable idempotency key per attempt, that a PATCH
 * refusal fails visibly and never advances, and that the out-of-window
 * render mounts no payment chrome.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { createElement } from 'react';

const mockRouter = { push: jest.fn(), replace: jest.fn() };
let mockSearch = '';

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

const mockConfirmSetup = jest.fn();
const mockCreateConfirmationToken = jest.fn();
const mockSubmit = jest.fn();
const mockLoadStripe = jest.fn(() => Promise.resolve({}));

const mockElements = { submit: (...args) => mockSubmit(...args) };

jest.mock('@stripe/stripe-js', () => ({
  loadStripe: (...args) => mockLoadStripe(...args),
}));

jest.mock('@stripe/react-stripe-js', () => ({
  Elements: ({ children }) => createElement('div', null, children),
  PaymentElement: () => null,
  useStripe: () => ({
    confirmSetup: mockConfirmSetup,
    createConfirmationToken: mockCreateConfirmationToken,
  }),
  useElements: () => mockElements,
}));

import PaymentPage from './page';

const TENANT = {
  id: 'tenant-1',
  slug: 'demo-org',
  name: 'Demo Org',
  status: 'wizard_in_progress',
  plan: 'Pro',
  industry: 'Education',
  timezone: 'America/New_York',
  currency: 'USD',
  website: '',
  schema_name: 'tenant_demo',
  created_at: '2026-11-05T00:00:00Z',
  updated_at: '2026-11-05T00:00:00Z',
  subscription_present: false,
  payment_method_present: false,
};

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

const realFetch = global.fetch;

function installFetch(tenant: unknown = TENANT) {
  const calls: Array<[string, RequestInit | undefined]> = [];
  const fetchMock = jest.fn(async (url: string, init?: RequestInit) => {
    calls.push([url, init]);
    const method = (init?.method ?? 'GET').toUpperCase();
    if (url.endsWith('/payment/setup-intent') && method === 'POST') {
      return jsonResponse(200, {
        client_secret: 'seti_test_secret_synthetic',
      });
    }
    if (url.endsWith('/payment/customer-details') && method === 'POST') {
      return jsonResponse(200, { updated: true });
    }
    if (url.endsWith('/payment/save-method') && method === 'POST') {
      return jsonResponse(200, { saved: true });
    }
    if (method === 'PATCH') return jsonResponse(200, tenant);
    return jsonResponse(200, tenant);
  });
  global.fetch = fetchMock as unknown as typeof fetch;
  return calls;
}

function mutationKey(init?: RequestInit): string | undefined {
  return (init?.headers as Record<string, string> | undefined)?.[
    'Idempotency-Key'
  ];
}

beforeEach(() => {
  process.env.NEXT_PUBLIC_STRIPE_PUBLISHABLE_KEY = 'pk_test_synthetic';
  mockLoadStripe.mockClear();
  mockConfirmSetup.mockReset();
  mockCreateConfirmationToken.mockReset();
  mockSubmit.mockReset();
  mockRouter.push.mockClear();
  mockRouter.replace.mockClear();
  mockSubmit.mockResolvedValue({ selectedPaymentMethod: 'card' });
  mockCreateConfirmationToken.mockResolvedValue({
    confirmationToken: { id: 'ctoken_synthetic' },
  });
});

afterEach(() => {
  global.fetch = realFetch;
  jest.restoreAllMocks();
  mockSearch = '';
  delete process.env.NEXT_PUBLIC_STRIPE_PUBLISHABLE_KEY;
});

describe('tenant-onboard payment gate', () => {
  it('redirects out-of-window tenants to settings and renders no payment chrome', async () => {
    installFetch({ ...TENANT, status: 'suspended' });
    mockSearch = 'slug=demo-org';
    const { container } = render(<PaymentPage />);
    expect(await screen.findByTestId('out-of-window')).toBeTruthy();
    expect(mockRouter.push).toHaveBeenCalledWith(
      '/settings/tenant?slug=demo-org',
    );
    expect(container.querySelector('#card-element')).toBeNull();
    expect(screen.queryByTestId('payment-element')).toBeNull();
  });

  it('redirects a failed org phase the same way, with no payment chrome', async () => {
    installFetch({ ...TENANT, status: 'provisioning_failed' });
    mockSearch = 'slug=demo-org';
    render(<PaymentPage />);
    expect(await screen.findByTestId('out-of-window')).toBeTruthy();
    expect(screen.queryByTestId('payment-element')).toBeNull();
  });

  it('renders the h1 exactly once and the Payment Element inside the pinned mount target', async () => {
    installFetch();
    mockSearch = 'slug=demo-org';
    const { container } = render(<PaymentPage />);
    await screen.findByRole('button', {
      name: /Save card and start your plan/,
    });
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1);
    const mount = container.querySelector('#card-element');
    expect(mount).not.toBeNull();
    expect(mount?.getAttribute('data-testid')).toBe('payment-element');
    expect(mockLoadStripe).toHaveBeenCalledWith('pk_test_synthetic');
  });

  it('runs the pinned chain in order with ONE stable idempotency key, then pushes organization with the slug', async () => {
    const calls = installFetch();
    mockSearch = 'slug=demo-org';
    mockConfirmSetup.mockResolvedValue({
      setupIntent: { payment_method: 'pm_synthetic_card' },
    });
    render(<PaymentPage />);
    const save = await screen.findByRole('button', {
      name: /Save card and start your plan/,
    });
    fireEvent.click(save);
    await waitFor(() => {
      expect(mockRouter.push).toHaveBeenCalledWith(
        '/tenant-onboard/organization?slug=demo-org',
      );
    });

    const seq = calls.map(([url, init]) => ({
      url,
      method: (init?.method ?? 'GET').toUpperCase(),
    }));
    const setupIdx = seq.findIndex((c) =>
      c.url.endsWith('/payment/setup-intent'),
    );
    const saveIdx = seq.findIndex((c) =>
      c.url.endsWith('/payment/save-method'),
    );
    const patchIdx = seq.findIndex((c) => c.method === 'PATCH');
    expect(setupIdx).toBeGreaterThanOrEqual(0);
    expect(saveIdx).toBeGreaterThan(setupIdx);
    expect(patchIdx).toBeGreaterThan(saveIdx);

    const keys = [setupIdx, saveIdx, patchIdx].map((i) =>
      mutationKey(calls[i][1]),
    );
    for (const key of keys) {
      expect(typeof key).toBe('string');
      expect((key as string).length).toBeGreaterThan(0);
    }
    // One stable key per save intent — never per click, never per retry.
    expect(new Set(keys).size).toBe(1);

    const patchCall = calls[patchIdx][1];
    expect(JSON.parse(patchCall?.body as string)).toEqual({ plan: 'Pro' });

    // AC8: the confirm is the two-step confirmation_token path — the
    // options objects are asserted exactly.
    expect(mockSubmit).toHaveBeenCalledTimes(1);
    expect(mockCreateConfirmationToken).toHaveBeenCalledWith({
      elements: mockElements,
    });
    expect(mockConfirmSetup).toHaveBeenCalledWith({
      clientSecret: 'seti_test_secret_synthetic',
      confirmParams: {
        confirmation_token: 'ctoken_synthetic',
        return_url: `${window.location.origin}/tenant-onboard/organization?slug=demo-org`,
      },
      redirect: 'if_required',
    });
  });

  it('passes an absolute return_url to confirmSetup (Stripe rejects relative URLs)', async () => {
    installFetch();
    mockSearch = 'slug=demo-org';
    mockConfirmSetup.mockResolvedValue({
      setupIntent: { payment_method: 'pm_synthetic_card' },
    });
    render(<PaymentPage />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    );
    await waitFor(() => {
      expect(mockConfirmSetup).toHaveBeenCalledTimes(1);
    });
    const returnUrl = mockConfirmSetup.mock.calls[0][0].confirmParams
      .return_url as string;
    // Stripe requires an absolute return_url — a relative path is rejected
    // with url_invalid / Not a valid URL (TKT-316g P0 fix).
    expect(returnUrl).toMatch(/^https?:\/\//);
    expect(returnUrl).toContain('/tenant-onboard/organization');
    expect(returnUrl).toContain('slug=demo-org');
    expect(returnUrl).toBe(
      `${window.location.origin}/tenant-onboard/organization?slug=demo-org`,
    );
  });

  it('reuses the one stable key across retries of the same save attempt', async () => {
    const calls = installFetch();
    mockSearch = 'slug=demo-org';
    // First save attempt: save-method fails.
    mockConfirmSetup.mockResolvedValue({
      setupIntent: { payment_method: 'pm_synthetic_card' },
    });
    const { unmount } = render(<PaymentPage />);
    await screen.findByRole('button', {
      name: /Save card and start your plan/,
    });
    const saveKeys = () =>
      calls
        .filter(([url]) => url.endsWith('/payment/save-method'))
        .map(([, init]) => mutationKey(init));
    // Force save-method failure on the first attempt only.
    const baseFetch = global.fetch;
    global.fetch = jest.fn(async (url: string, init?: RequestInit) => {
      calls.push([url, init]);
      if (url.endsWith('/payment/save-method')) {
        return jsonResponse(500, {
          code: 'unexpected_error',
          message: 'boom',
        });
      }
      const method = (init?.method ?? 'GET').toUpperCase();
      if (url.endsWith('/payment/setup-intent')) {
        return jsonResponse(200, {
          client_secret: 'seti_test_secret_synthetic',
        });
      }
      if (method === 'PATCH') return jsonResponse(200, TENANT);
      return jsonResponse(200, TENANT);
    }) as unknown as typeof fetch;

    fireEvent.click(
      screen.getByRole('button', { name: /Save card and start your plan/ }),
    );
    expect(await screen.findByRole('alert')).toBeTruthy();
    // Retry the same attempt: same key again.
    fireEvent.click(
      screen.getByRole('button', { name: /Save card and start your plan/ }),
    );
    await waitFor(() => {
      expect(saveKeys().length).toBe(2);
    });
    expect(saveKeys()[0]).toBe(saveKeys()[1]);
    unmount();
    void baseFetch;
  });

  it('renders role=alert when the save-method call fails and never advances', async () => {
    const calls = installFetch();
    const baseFetch = global.fetch;
    global.fetch = jest.fn(async (url: string, init?: RequestInit) => {
      calls.push([url, init]);
      if (url.endsWith('/payment/save-method')) {
        return jsonResponse(500, {
          code: 'unexpected_error',
          message: 'boom',
        });
      }
      if (url.endsWith('/payment/setup-intent')) {
        return jsonResponse(200, {
          client_secret: 'seti_test_secret_synthetic',
        });
      }
      return jsonResponse(200, TENANT);
    }) as unknown as typeof fetch;
    mockSearch = 'slug=demo-org';
    mockConfirmSetup.mockResolvedValue({
      setupIntent: { payment_method: 'pm_synthetic_card' },
    });
    render(<PaymentPage />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    );
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(mockRouter.push).not.toHaveBeenCalledWith(
      expect.stringContaining('/tenant-onboard/organization'),
    );
    expect(
      calls.some(
        ([, init]) => (init?.method ?? 'GET').toUpperCase() === 'PATCH',
      ),
    ).toBe(false);
    void baseFetch;
  });

  it('on PATCH refusal (4xx) shows a visible failure, does NOT push, stays resumable', async () => {
    const calls = installFetch();
    global.fetch = jest.fn(async (url: string, init?: RequestInit) => {
      calls.push([url, init]);
      const method = (init?.method ?? 'GET').toUpperCase();
      if (url.endsWith('/payment/setup-intent')) {
        return jsonResponse(200, {
          client_secret: 'seti_test_secret_synthetic',
        });
      }
      if (url.endsWith('/payment/save-method')) {
        return jsonResponse(200, { saved: true });
      }
      if (method === 'PATCH') {
        return jsonResponse(422, {
          code: 'sanity_undecidable',
          message: 'seam refused',
        });
      }
      return jsonResponse(200, TENANT);
    }) as unknown as typeof fetch;
    mockSearch = 'slug=demo-org';
    mockConfirmSetup.mockResolvedValue({
      setupIntent: { payment_method: 'pm_synthetic_card' },
    });
    render(<PaymentPage />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    );
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(mockRouter.push).not.toHaveBeenCalledWith(
      expect.stringContaining('/tenant-onboard/organization'),
    );
    // The page remains on the payment surface, resumable.
    expect(screen.getByRole('button', { name: /Resume later/ })).toBeTruthy();
  });

  it('on PATCH 503 shows a visible failure and does NOT push', async () => {
    const calls = installFetch();
    global.fetch = jest.fn(async (url: string, init?: RequestInit) => {
      calls.push([url, init]);
      const method = (init?.method ?? 'GET').toUpperCase();
      if (url.endsWith('/payment/setup-intent')) {
        return jsonResponse(200, {
          client_secret: 'seti_test_secret_synthetic',
        });
      }
      if (url.endsWith('/payment/save-method')) {
        return jsonResponse(200, { saved: true });
      }
      if (method === 'PATCH') {
        return jsonResponse(503, {
          code: 'upstream_unavailable',
          message: 'Ops backend unreachable',
        });
      }
      return jsonResponse(200, TENANT);
    }) as unknown as typeof fetch;
    mockSearch = 'slug=demo-org';
    mockConfirmSetup.mockResolvedValue({
      setupIntent: { payment_method: 'pm_synthetic_card' },
    });
    render(<PaymentPage />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    );
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(mockRouter.push).not.toHaveBeenCalledWith(
      expect.stringContaining('/tenant-onboard/organization'),
    );
  });

  it('on card confirmation failure renders role=alert and never calls save-method', async () => {
    const calls = installFetch();
    mockSearch = 'slug=demo-org';
    mockConfirmSetup.mockResolvedValue({
      error: { message: 'card declined (synthetic)' },
    });
    render(<PaymentPage />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    );
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(calls.some(([url]) => url.endsWith('/payment/save-method'))).toBe(
      false,
    );
    expect(mockRouter.push).not.toHaveBeenCalledWith(
      expect.stringContaining('/tenant-onboard/organization'),
    );
  });

  it('shows the honest failure when the setup-intent call fails on mount', async () => {
    global.fetch = jest.fn(async (url: string, init?: RequestInit) => {
      if (url.endsWith('/payment/setup-intent')) {
        return jsonResponse(503, {
          code: 'upstream_unavailable',
          message: 'Ops backend unreachable',
        });
      }
      return jsonResponse(200, TENANT);
    }) as unknown as typeof fetch;
    mockSearch = 'slug=demo-org';
    const { container } = render(<PaymentPage />);
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(container.querySelector('#card-element')).toBeNull();
    expect(mockRouter.push).not.toHaveBeenCalledWith(
      expect.stringContaining('/tenant-onboard/organization'),
    );
  });

  it('fails closed with a visible alert when the publishable key is absent', async () => {
    delete process.env.NEXT_PUBLIC_STRIPE_PUBLISHABLE_KEY;
    installFetch();
    mockSearch = 'slug=demo-org';
    const { container } = render(<PaymentPage />);
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(container.querySelector('#card-element')).toBeNull();
  });

  it('encodes the slug in the post-save destination', async () => {
    installFetch({ ...TENANT, slug: 'demo org' });
    mockSearch = 'slug=demo%20org';
    mockConfirmSetup.mockResolvedValue({
      setupIntent: { payment_method: 'pm_synthetic_card' },
    });
    render(<PaymentPage />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    );
    await waitFor(() => {
      expect(mockRouter.push).toHaveBeenCalledWith(
        '/tenant-onboard/organization?slug=demo%20org',
      );
    });
  });

  it('mentions an already-on-file payment method from the mask-only projection', async () => {
    installFetch({ ...TENANT, payment_method_present: true });
    mockSearch = 'slug=demo-org';
    render(<PaymentPage />);
    expect(await screen.findByText(/already on file/i)).toBeTruthy();
  });

  it('never writes the pm reference to the console', async () => {
    const spyLog = jest
      .spyOn(console, 'log')
      .mockImplementation(() => undefined);
    const spyError = jest
      .spyOn(console, 'error')
      .mockImplementation(() => undefined);
    const spyWarn = jest
      .spyOn(console, 'warn')
      .mockImplementation(() => undefined);
    installFetch();
    mockSearch = 'slug=demo-org';
    mockConfirmSetup.mockResolvedValue({
      setupIntent: { payment_method: 'pm_synthetic_console_check' },
    });
    render(<PaymentPage />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    );
    await waitFor(() => {
      expect(mockRouter.push).toHaveBeenCalledWith(
        '/tenant-onboard/organization?slug=demo-org',
      );
    });
    for (const spy of [spyLog, spyError, spyWarn]) {
      for (const call of spy.mock.calls) {
        expect(call.join(' ')).not.toContain('pm_synthetic_console_check');
        expect(call.join(' ')).not.toContain('seti_test_secret_synthetic');
      }
    }
  });

  it('completes idempotently when the confirm resolves the already-succeeded Stripe body (AC1/AC5)', async () => {
    const calls = installFetch();
    mockSearch = 'slug=demo-org';
    // AC5 fixture — the user-pasted live body 2026-11-16T09:45:44Z, reduced
    // to the class members the fix reads; client_secret excluded (live
    // credential, never asserted).
    mockConfirmSetup.mockResolvedValue({
      error: {
        code: 'setup_intent_unexpected_state',
        type: 'invalid_request_error',
        message:
          'You cannot confirm this SetupIntent because it has already succeeded.',
        setup_intent: {
          id: 'seti_1UcMTsHMAa8GfovOclQCkXQi',
          object: 'setup_intent',
          status: 'succeeded',
          payment_method: 'pm_1UcMUVHMAa8GfovOwgrlUYKy',
        },
      },
    });
    render(<PaymentPage />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    );
    await waitFor(() => {
      expect(mockRouter.push).toHaveBeenCalledWith(
        '/tenant-onboard/organization?slug=demo-org',
      );
    });
    const saveCall = calls.find(([url]) =>
      url.endsWith('/payment/save-method'),
    );
    expect(saveCall).toBeTruthy();
    expect(JSON.parse(saveCall[1]?.body as string)).toEqual({
      payment_method_id: 'pm_1UcMUVHMAa8GfovOwgrlUYKy',
    });
    // The save rides the same mint-stable key recorded at intent creation…
    const setupCall = calls.find(([url]) =>
      url.endsWith('/payment/setup-intent'),
    );
    expect(mutationKey(saveCall[1])).toBe(mutationKey(setupCall[1]));
    // …and the activation PATCH follows, riding the same key.
    const patchIdx = calls.findIndex(
      ([, init]) => (init?.method ?? 'GET').toUpperCase() === 'PATCH',
    );
    expect(patchIdx).toBeGreaterThanOrEqual(0);
    expect(mutationKey(calls[patchIdx][1])).toBe(mutationKey(setupCall[1]));
    expect(screen.getByText(/Card saved/i)).toBeTruthy();
  });

  it('keeps the HEAD refusal when no setup_intent echo is present (AC2)', async () => {
    const calls = installFetch();
    mockSearch = 'slug=demo-org';
    mockConfirmSetup.mockResolvedValue({
      error: {
        code: 'setup_intent_unexpected_state',
        type: 'invalid_request_error',
        message:
          'You cannot confirm this SetupIntent because it has already succeeded.',
      },
    });
    render(<PaymentPage />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    );
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(calls.some(([url]) => url.endsWith('/payment/save-method'))).toBe(
      false,
    );
    expect(mockRouter.push).not.toHaveBeenCalledWith(
      expect.stringContaining('/tenant-onboard/organization'),
    );
  });

  it('keeps the refusal when the echo status is not succeeded (AC2)', async () => {
    const calls = installFetch();
    mockSearch = 'slug=demo-org';
    mockConfirmSetup.mockResolvedValue({
      error: {
        code: 'setup_intent_unexpected_state',
        type: 'invalid_request_error',
        message:
          'You cannot confirm this SetupIntent because it has already succeeded.',
        setup_intent: {
          id: 'seti_synthetic_not_succeeded',
          object: 'setup_intent',
          status: 'requires_payment_method',
          payment_method: 'pm_synthetic_not_succeeded',
        },
      },
    });
    render(<PaymentPage />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    );
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(calls.some(([url]) => url.endsWith('/payment/save-method'))).toBe(
      false,
    );
    expect(mockRouter.push).not.toHaveBeenCalledWith(
      expect.stringContaining('/tenant-onboard/organization'),
    );
  });

  it('keeps the refusal when the echo payment_method is unusable (AC2)', async () => {
    const calls = installFetch();
    mockSearch = 'slug=demo-org';
    mockConfirmSetup.mockResolvedValue({
      error: {
        code: 'setup_intent_unexpected_state',
        type: 'invalid_request_error',
        message:
          'You cannot confirm this SetupIntent because it has already succeeded.',
        setup_intent: {
          id: 'seti_synthetic_bad_pm',
          object: 'setup_intent',
          status: 'succeeded',
          payment_method: 'not_a_pm_reference',
        },
      },
    });
    render(<PaymentPage />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    );
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(calls.some(([url]) => url.endsWith('/payment/save-method'))).toBe(
      false,
    );
    expect(mockRouter.push).not.toHaveBeenCalledWith(
      expect.stringContaining('/tenant-onboard/organization'),
    );
  });

  it('refuses honestly when elements.submit() resolves an error (AC10)', async () => {
    const calls = installFetch();
    mockSearch = 'slug=demo-org';
    mockSubmit.mockResolvedValue({
      error: { message: 'element not ready (synthetic)' },
    });
    render(<PaymentPage />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    );
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(mockCreateConfirmationToken).not.toHaveBeenCalled();
    expect(mockConfirmSetup).not.toHaveBeenCalled();
    expect(calls.some(([url]) => url.endsWith('/payment/save-method'))).toBe(
      false,
    );
    expect(mockRouter.push).not.toHaveBeenCalledWith(
      expect.stringContaining('/tenant-onboard/organization'),
    );
  });

  it('refuses honestly when createConfirmationToken resolves an error (AC10)', async () => {
    const calls = installFetch();
    mockSearch = 'slug=demo-org';
    mockCreateConfirmationToken.mockResolvedValue({
      error: { message: 'token refused (synthetic)' },
    });
    render(<PaymentPage />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    );
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(mockConfirmSetup).not.toHaveBeenCalled();
    expect(calls.some(([url]) => url.endsWith('/payment/save-method'))).toBe(
      false,
    );
    expect(mockRouter.push).not.toHaveBeenCalledWith(
      expect.stringContaining('/tenant-onboard/organization'),
    );
  });

  // Deliberately narrowed: this skip is the genuinely-active case (status is
  // not waiting_for_payment). The ADR-027b unactivated shell also sets
  // subscription_present=true but still owes payment — see the next case,
  // which supersedes the blanket "presence always skips" reading for that
  // status.
  it('skips to organization via replace for an active subscription (status not waiting_for_payment) (AC9)', async () => {
    const calls = installFetch({ ...TENANT, subscription_present: true });
    mockSearch = 'slug=demo-org';
    const { container } = render(<PaymentPage />);
    await waitFor(() => {
      expect(mockRouter.replace).toHaveBeenCalledWith(
        '/tenant-onboard/organization?slug=demo-org',
      );
    });
    expect(mockRouter.push).not.toHaveBeenCalledWith(
      expect.stringContaining('/tenant-onboard/organization'),
    );
    // Zero POSTs to setup-intent; zero renders of the card chrome.
    expect(
      calls.some(
        ([url, init]) =>
          url.endsWith('/payment/setup-intent') &&
          (init?.method ?? 'GET').toUpperCase() === 'POST',
      ),
    ).toBe(false);
    expect(container.querySelector('#card-element')).toBeNull();
    expect(screen.queryByTestId('payment-element')).toBeNull();
  });

  it('renders the Elements form for the unactivated subscription shell at waiting_for_payment (subscription_present=true)', async () => {
    // The SaaS shell (ADR-027b) sets subscription_present=true with an
    // unactivated subscription and an unpaid first invoice. Presence is not
    // the paid discriminant: this tenant must still see the Elements form and
    // mint a SetupIntent, not be redirected to organization.
    const calls = installFetch({
      ...TENANT,
      status: 'waiting_for_payment',
      subscription_present: true,
    });
    mockSearch = 'slug=demo-org';
    const { container } = render(<PaymentPage />);
    expect(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    ).toBeTruthy();
    const mount = container.querySelector('#card-element');
    expect(mount).not.toBeNull();
    expect(mount?.getAttribute('data-testid')).toBe('payment-element');
    await waitFor(() => {
      expect(
        calls.some(
          ([url, init]) =>
            url.endsWith('/payment/setup-intent') &&
            (init?.method ?? 'GET').toUpperCase() === 'POST',
        ),
      ).toBe(true);
    });
    expect(mockRouter.replace).not.toHaveBeenCalled();
    expect(mockRouter.push).not.toHaveBeenCalledWith(
      expect.stringContaining('/tenant-onboard/organization'),
    );
  });

  it('continues to the card form when a payment method is on file but no subscription exists (AC9)', async () => {
    const calls = installFetch({
      ...TENANT,
      payment_method_present: true,
      subscription_present: false,
    });
    mockSearch = 'slug=demo-org';
    render(<PaymentPage />);
    expect(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    ).toBeTruthy();
    expect(
      calls.some(
        ([url, init]) =>
          url.endsWith('/payment/setup-intent') &&
          (init?.method ?? 'GET').toUpperCase() === 'POST',
      ),
    ).toBe(true);
    expect(mockRouter.replace).not.toHaveBeenCalled();
  });

  it('updates the Customer from the live token BEFORE confirmSetup and never sends the token id to save-method (AC-316g D15/D16)', async () => {
    const calls = installFetch();
    mockSearch = 'slug=demo-org';
    mockConfirmSetup.mockResolvedValue({
      setupIntent: { id: 'seti_done', payment_method: 'pm_card_ordered' },
    });
    mockCreateConfirmationToken.mockResolvedValue({
      confirmationToken: { id: 'ctoken_live_order_001' },
    });
    render(<PaymentPage />);
    fireEvent.click(
      await screen.findByRole('button', {
        name: /Save card and start your plan/,
      }),
    );
    await waitFor(() => {
      expect(mockRouter.push).toHaveBeenCalledWith(
        '/tenant-onboard/organization?slug=demo-org',
      );
    });

    const detailsCall = calls.find(([url]) =>
      url.endsWith('/payment/customer-details'),
    );
    const saveCall = calls.find(([url]) =>
      url.endsWith('/payment/save-method'),
    );
    expect(detailsCall).toBeTruthy();
    expect(saveCall).toBeTruthy();
    // The opaque ctoken ref goes only to customer-details...
    expect(JSON.parse(detailsCall[1]?.body as string)).toEqual({
      confirmation_token_id: 'ctoken_live_order_001',
    });
    // ...never to save-method, whose body is unchanged.
    const saveBody = JSON.parse(saveCall[1]?.body as string);
    expect(saveBody).toEqual({ payment_method_id: 'pm_card_ordered' });
    expect(JSON.stringify(saveBody)).not.toContain('ctoken_live_order_001');

    // Order: customer-details POST precedes the client confirmSetup call,
    // which precedes the save-method POST (client confirm stays 3DS-safe).
    const detailIdx = calls.indexOf(detailsCall);
    const saveIdx = calls.indexOf(saveCall);
    expect(detailIdx).toBeLessThan(saveIdx);
    expect(mockConfirmSetup).toHaveBeenCalledTimes(1);
    const confirmArg = mockConfirmSetup.mock.calls[0][0];
    expect(confirmArg.confirmParams.confirmation_token).toBe(
      'ctoken_live_order_001',
    );
    expect(confirmArg.redirect).toBe('if_required');
    // Same stable idempotency key across the pre-confirm and save legs.
    expect(mutationKey(detailsCall[1])).toBe(mutationKey(saveCall[1]));
  });
});
