// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; jest globals are provided at runtime.
// @ts-nocheck — see precedent pages.spec.tsx (TKT-316a decision log).
/**
 * TKT-316q page spec. The real frozen client is exercised through a stubbed
 * fetch: no network, no wall clock. Assertions pin the machine-checkable
 * pins of the ruled M-WorkflowOrder shape (2026-11-17, user: 'ok adopt'):
 * pinned row order, Save disabled at zero included rows (and zero server
 * calls), the accepted-save receipt (mask-only), and the refusal hero note
 * with the per-row failed_rung marker. Enforcement lives at the server;
 * nothing here re-implements it.
 */
import { fireEvent, render, screen } from '@testing-library/react';

const mockSearch = 'slug=demo-org';
const mockRouter = { push: jest.fn() };

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => mockRouter,
}));

import { useJourneyStore } from '@/lib/journey-store';

import MarketCatalogPage from './page';

const TENANT = {
  id: 'tenant-1',
  slug: 'demo-org',
  name: 'Demo Org',
  status: 'provisioning',
  plan: 'Pro',
  industry: 'Education',
  timezone: 'America/New_York',
  currency: 'USD',
  website: 'https://demo.example.test',
  schema_name: 'tenant_demo_org',
  created_at: '2026-11-05T00:00:00Z',
  updated_at: '2026-11-05T00:00:00Z',
};

const SNAPSHOT_ID = '12345678abcdef90abcdef12';

const PINNED_ROW_ORDER = [
  'free',
  'consumer-basic',
  'consumer-pro',
  'consumer-premium',
  'provider-basic',
  'provider-pro',
  'provider-premium',
  'guardian-solo',
  'guardian-family',
  'org-starter',
  'org-team',
  'org-scale',
];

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

const realFetch = global.fetch;

function installJourneyFetch(saveHandler: () => Response) {
  return installFetch((url, init) => {
    if (url.endsWith('/market-catalog/save')) return saveHandler();
    if (url.includes('/tenants/')) return jsonResponse(200, TENANT);
    return jsonResponse(404, {
      code: 'not_found',
      message: 'not found',
      request_id: 'req-1',
    });
  });
}

function saveCalls(calls: Array<[string, RequestInit | undefined]>) {
  return calls.filter(([url]) => url.endsWith('/market-catalog/save'));
}

async function renderAndLoad(saveHandler: () => Response) {
  const calls = installJourneyFetch(saveHandler);
  render(<MarketCatalogPage />);
  await screen.findByText('Save catalogue snapshot');
  return calls;
}

/** Fill the three default-included paid rows with a valid minor-unit int. */
function fillDefaultPaidAmounts() {
  for (const key of ['consumer-basic', 'provider-pro', 'org-starter']) {
    fireEvent.change(screen.getByLabelText(new RegExp(`Amount for ${key}`)), {
      target: { value: '500' },
    });
  }
}

beforeEach(() => {
  useJourneyStore.getState().resetWorkspace();
  mockRouter.push.mockClear();
});

afterEach(() => {
  global.fetch = realFetch;
  jest.clearAllMocks();
});

test('renders the twelve rungs in pinned packet order with the free row locked', async () => {
  await renderAndLoad(() =>
    jsonResponse(200, { accepted: true, snapshot_id: SNAPSHOT_ID }),
  );
  const keys = screen
    .getAllByRole('row')
    .map((row) => row.querySelector('code')?.textContent)
    .filter(Boolean); // the thead row contributes no <code>
  expect(keys).toEqual(PINNED_ROW_ORDER);
  const freeAmount = screen.getByLabelText(
    /Amount for free/,
  ) as HTMLInputElement;
  expect(freeAmount.disabled).toBe(true);
  expect(freeAmount.value).toBe('0');
  const freeInterval = screen.getByLabelText(
    /Interval for free/,
  ) as HTMLSelectElement;
  expect(freeInterval.disabled).toBe(true);
});

test('zero included rows disables Save and fires no server call', async () => {
  const calls = await renderAndLoad(() =>
    jsonResponse(200, { accepted: true, snapshot_id: SNAPSHOT_ID }),
  );
  for (const key of ['free', 'consumer-basic', 'provider-pro', 'org-starter']) {
    fireEvent.click(screen.getByLabelText(`Include ${key}`));
  }
  const save = screen.getByRole('button', { name: 'Save catalogue snapshot' });
  expect(save).toHaveProperty('disabled', true);
  expect(screen.getByText('No rows included — nothing to save.')).toBeDefined();
  fireEvent.click(save);
  expect(saveCalls(calls)).toHaveLength(0);
});

test('accepted save renders the mask-only receipt and removes the table', async () => {
  const calls = await renderAndLoad(() =>
    jsonResponse(200, { accepted: true, snapshot_id: SNAPSHOT_ID }),
  );
  fillDefaultPaidAmounts();
  fireEvent.click(
    screen.getByRole('button', { name: 'Save catalogue snapshot' }),
  );
  const receipt = await screen.findByRole('status');
  expect(receipt.textContent).toContain('Snapshot saved — 12345678…ef12.');
  expect(receipt.textContent).toContain(
    'Overrides are pending mint; nothing is sellable yet.',
  );
  expect(screen.queryByRole('table')).toBeNull();
  const posts = saveCalls(calls);
  expect(posts).toHaveLength(1);
  const [, init] = posts[0];
  const body = JSON.parse(String(init?.body));
  expect(body.snapshot_id).toMatch(
    /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i,
  );
  expect(body.items.map((item) => item.rung_key)).toEqual([
    'free',
    'consumer-basic',
    'provider-pro',
    'org-starter',
  ]);
  expect(Object.keys(body)).toEqual(['snapshot_id', 'items']);
  expect(Object.keys(body.items[0])).toEqual([
    'rung_key',
    'interval',
    'unit_amount_minor',
    'currency',
  ]);
});

test('in-band refusal renders the hero note and the per-row failed_rung marker; table stays', async () => {
  await renderAndLoad(() =>
    jsonResponse(200, {
      accepted: false,
      snapshot_id: SNAPSHOT_ID,
      refusal_class: 'floor_escalation',
      failed_rung: 'consumer-basic',
    }),
  );
  fillDefaultPaidAmounts();
  fireEvent.click(
    screen.getByRole('button', { name: 'Save catalogue snapshot' }),
  );
  const hero = await screen.findByRole('alert');
  expect(hero.textContent).toBe(
    'Not saved — floor_escalation. Row: consumer-basic. Fix and save again — nothing was changed.',
  );
  expect(screen.getByRole('table')).toBeDefined();
  expect(screen.getAllByText('floor_escalation').length).toBeGreaterThan(0);
});
