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
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react';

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

/**
 * Canonical display names asserted INDEPENDENTLY of the implementation —
 * transcribed from the ratified TKT-316n product-row tables (`:170-180`,
 * `:207-211`). The raw kebab key is never the human-facing row label.
 */
const CANONICAL_DISPLAY_NAME: Record<string, string> = {
  free: 'Free',
  'consumer-basic': 'Basic',
  'consumer-pro': 'Pro',
  'consumer-premium': 'Premium',
  'provider-basic': 'Basic',
  'provider-pro': 'Pro',
  'provider-premium': 'Premium',
  'guardian-solo': 'Solo',
  'guardian-family': 'Family',
  'org-starter': 'Starter',
  'org-team': 'Team',
  'org-scale': 'Scale',
};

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
  await screen.findByText('Save catalog snapshot');
  return calls;
}

/**
 * Fill the three default-included paid rows with a valid USD-dollar draft —
 * "5.00" = 500 minor units (the consumer-basic floor).
 */
function fillDefaultPaidAmounts() {
  for (const key of ['consumer-basic', 'provider-pro', 'org-starter']) {
    fireEvent.change(screen.getByLabelText(new RegExp(`Amount for ${key}`)), {
      target: { value: '5.00' },
    });
  }
}

test('Skip — continue to Add-ons renders pinned, push-only, never fires fetch', async () => {
  const calls = installFetch((url, init) => {
    if (url.includes('/tenants/')) return jsonResponse(200, TENANT);
    return jsonResponse(404, {
      code: 'not_found',
      message: 'not found',
      request_id: 'req-1',
    });
  });
  render(<MarketCatalogPage />);

  const skip = await screen.findByRole('button', {
    name: 'Skip — continue to Add-ons',
  });
  expect(skip.className).toContain('rounded-btn');
  expect((skip as HTMLButtonElement).type).toBe('button');

  fireEvent.click(skip);

  expect(mockRouter.push).toHaveBeenCalledWith(
    '/tenant-onboard/add-ons?slug=demo-org',
  );
  expect(
    calls.filter(([url]) => url.endsWith('/market-catalog/save')),
  ).toHaveLength(0);
});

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

test('each rung renders its canonical TKT-316n display name as the primary row label', async () => {
  await renderAndLoad(() =>
    jsonResponse(200, { accepted: true, snapshot_id: SNAPSHOT_ID }),
  );
  const bodyRows = screen
    .getAllByRole('row')
    .filter((row) => row.querySelector('code') != null);
  expect(bodyRows).toHaveLength(12);
  PINNED_ROW_ORDER.forEach((key, index) => {
    const row = bodyRows[index];
    // The proper name is the primary label, not the raw kebab-case key.
    expect(within(row).getByText(CANONICAL_DISPLAY_NAME[key])).toBeDefined();
    // The sr-only include label names the display name AND the exact key.
    expect(
      within(row).getByLabelText(
        `Include ${CANONICAL_DISPLAY_NAME[key]} (${key})`,
      ),
    ).toBeDefined();
  });
});

test('the raw rung key stays inspectable as a sub-label beside the display name', async () => {
  await renderAndLoad(() =>
    jsonResponse(200, { accepted: true, snapshot_id: SNAPSHOT_ID }),
  );
  const row = screen
    .getAllByRole('row')
    .find(
      (candidate) =>
        candidate.querySelector('code')?.textContent === 'consumer-basic',
    );
  expect(row).toBeDefined();
  const keyCode = row.querySelector('code');
  expect(keyCode?.textContent).toBe('consumer-basic');
  // The key sits on a distinct sub-label under the proper name; the name
  // element carries the key as a title inspection affordance.
  expect(within(row).getByText('Basic')).toBeDefined();
  expect(keyCode?.previousElementSibling?.getAttribute('title')).toBe(
    'consumer-basic',
  );
});

test('zero included rows disables Save and fires no server call', async () => {
  const calls = await renderAndLoad(() =>
    jsonResponse(200, { accepted: true, snapshot_id: SNAPSHOT_ID }),
  );
  for (const key of ['free', 'consumer-basic', 'provider-pro', 'org-starter']) {
    fireEvent.click(
      screen.getByLabelText(`Include ${CANONICAL_DISPLAY_NAME[key]} (${key})`),
    );
  }
  const save = screen.getByRole('button', { name: 'Save catalog snapshot' });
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
    screen.getByRole('button', { name: 'Save catalog snapshot' }),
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
    screen.getByRole('button', { name: 'Save catalog snapshot' }),
  );
  const hero = await screen.findByRole('alert');
  expect(hero.textContent).toBe(
    'Not saved — floor_escalation. Row: consumer-basic. Fix and save again — nothing was changed.',
  );
  expect(screen.getByRole('table')).toBeDefined();
  expect(screen.getAllByText('floor_escalation').length).toBeGreaterThan(0);
});

// ---------------------------------------------------------------------------
// E-pins demanded by the QA-stage review (frontend-lead verdict 2026-11-17,
// criterion E — session ses_e16e8e84fffeyj9E9A34at3tYZ). TKT-316q.
// ---------------------------------------------------------------------------

describe('B1 — guardian/org Free inline marker (byte-string pin)', () => {
  const MARKER =
    'Free is refused for guardian and org server-side — this row will not be saved.';

  test('renders for guardian and org; disappears for consumer and universal', async () => {
    await renderAndLoad(() =>
      jsonResponse(200, { accepted: true, snapshot_id: SNAPSHOT_ID }),
    );
    const persona = screen.getByLabelText(/Persona for free/);
    // Default persona is consumer — marker absent.
    expect(screen.queryByText(MARKER)).toBeNull();
    for (const value of ['guardian', 'org']) {
      fireEvent.change(persona, { target: { value } });
      const marker = screen.getByText(MARKER);
      expect(marker.id).toBe('market-free-marker');
    }
    for (const value of ['consumer', 'universal']) {
      fireEvent.change(persona, { target: { value } });
      expect(screen.queryByText(MARKER)).toBeNull();
    }
    // Selection back to guardian — renders again (re-armed pin).
    fireEvent.change(persona, { target: { value: 'guardian' } });
    expect(screen.getByText(MARKER)).toBeDefined();
  });
});

describe('B2 — AC3 determinism: identical state renders byte-identical output', () => {
  async function renderRefusalFlow() {
    const calls = installJourneyFetch(() =>
      jsonResponse(200, {
        accepted: false,
        snapshot_id: SNAPSHOT_ID,
        refusal_class: 'floor_escalation',
        failed_rung: 'consumer-basic',
      }),
    );
    const utils = render(<MarketCatalogPage />);
    await screen.findByText('Save catalog snapshot');
    fillDefaultPaidAmounts();
    fireEvent.click(
      screen.getByRole('button', { name: 'Save catalog snapshot' }),
    );
    await screen.findByRole('alert');
    const snapshot = {
      table: screen.getByRole('table').innerHTML,
      hero: document.getElementById('market-catalog-refusal-hero')?.textContent,
      posts: saveCalls(calls).length,
    };
    utils.unmount();
    return snapshot;
  }

  test('byte-identical row contents and identical refusal hero across two runs', async () => {
    const first = await renderRefusalFlow();
    const second = await renderRefusalFlow();
    expect(first.table).toBe(second.table);
    expect(first.hero).toBe(second.hero);
    expect(first.posts).toBe(1);
    expect(second.posts).toBe(1);
  });
});

describe('B3 — below-floor submits and is server-refused (floor_escalation pin)', () => {
  test('below-floor marker renders (token + sentence), one POST fires, refusal hero renders and takes focus', async () => {
    const calls = await renderAndLoad(() =>
      jsonResponse(200, {
        accepted: false,
        snapshot_id: SNAPSHOT_ID,
        refusal_class: 'floor_escalation',
        failed_rung: 'consumer-basic',
      }),
    );
    // consumer-basic floor is $5.00; 1.00 (= 100 minor units) is below it.
    // The client never revalidates in lieu of the server — the POST goes out (AC2).
    fireEvent.change(screen.getByLabelText(/Amount for consumer-basic/), {
      target: { value: '1.00' },
    });
    for (const [key, value] of [
      ['provider-pro', '15.00'],
      ['org-starter', '49.00'],
    ]) {
      fireEvent.change(screen.getByLabelText(new RegExp(`Amount for ${key}`)), {
        target: { value },
      });
    }
    const belowFloor = document.getElementById('below-floor-consumer-basic');
    expect(belowFloor).not.toBeNull();
    expect(belowFloor?.textContent).toContain('floor_escalation');
    expect(belowFloor?.textContent).toContain('100 is below the floor');
    expect(belowFloor?.textContent).toContain(
      'the server will refuse this row on save',
    );
    fireEvent.click(
      screen.getByRole('button', { name: 'Save catalog snapshot' }),
    );
    // handleSubmit validates asynchronously — wait for the refusal hero first.
    const hero = await screen.findByRole('alert');
    const posts = saveCalls(calls);
    expect(posts).toHaveLength(1);
    const body = JSON.parse(String(posts[0][1]?.body));
    expect(
      body.items.find(
        (item: { rung_key: string }) => item.rung_key === 'consumer-basic',
      ),
    ).toEqual({
      rung_key: 'consumer-basic',
      interval: 'month',
      unit_amount_minor: 100,
      currency: 'USD',
    });
    expect(hero.id).toBe('market-catalog-refusal-hero');
    expect(hero.textContent).toBe(
      'Not saved — floor_escalation. Row: consumer-basic. Fix and save again — nothing was changed.',
    );
    // Scroll-defensive: focus lands on the hero note (tabIndex={-1}); the
    // failed row scrollIntoView call stays feature-detected for jsdom.
    expect(hero.getAttribute('tabindex')).toBe('-1');
    expect(document.activeElement).toBe(hero);
  });
});

describe('Save-time gate — empty paid amount (not yet entered)', () => {
  test('empty included paid rows block the POST, render the existing inline note, and clear it on a passing blur', async () => {
    const calls = await renderAndLoad(() =>
      jsonResponse(200, { accepted: true, snapshot_id: SNAPSHOT_ID }),
    );
    fireEvent.click(
      screen.getByRole('button', { name: 'Save catalog snapshot' }),
    );
    await waitFor(() =>
      expect(
        document.getElementById('amount-invalid-consumer-basic'),
      ).not.toBeNull(),
    );
    expect(saveCalls(calls)).toHaveLength(0);
    const note = document.getElementById('amount-invalid-consumer-basic');
    expect(note).not.toBeNull();
    expect(note?.textContent).toContain('Enter an amount in USD');
    expect(document.activeElement).toBe(
      document.getElementById('amount-consumer-basic'),
    );
    // NOTE (TKT-316q, user ruling 2026-11-17 — both RHF triggers 'onBlur'):
    // the clearing assertion below rides a blur, not the keystroke — a typed
    // valid draft does not re-validate until focus leaves the field.
    fireEvent.change(screen.getByLabelText(/Amount for consumer-basic/), {
      target: { value: '5.00' },
    });
    fireEvent.blur(screen.getByLabelText(/Amount for consumer-basic/));
    await waitFor(() =>
      expect(
        document.getElementById('amount-invalid-consumer-basic'),
      ).toBeNull(),
    );
  });
});

describe('RHF validation triggers — onBlur only (TKT-316q)', () => {
  test('after an invalid blur sets the error, typing does not re-validate; a passing blur clears it', async () => {
    await renderAndLoad(() =>
      jsonResponse(200, { accepted: true, snapshot_id: SNAPSHOT_ID }),
    );
    const input = screen.getByLabelText(/Amount for consumer-basic/);
    // 99999999.00 dollars is out of the [0, 2147483647] minor-units bound —
    // the one shape the draft filter admits that fails `validate`. It is
    // already blur-normalized (two decimals): an unnormalized draft would be
    // rewritten by the blur-normalize onChange mid-flight and RHF discards
    // that stale validation (verified empirically — marker never renders).
    fireEvent.change(input, { target: { value: '99999999.00' } });
    fireEvent.blur(input);
    await waitFor(() =>
      expect(
        document.getElementById('amount-invalid-consumer-basic'),
      ).not.toBeNull(),
    );
    // Typing a now-valid draft does NOT re-validate — reValidateMode is
    // 'onBlur', not RHF's default 'onChange'. The error marker persists.
    fireEvent.change(input, { target: { value: '5.00' } });
    expect(
      document.getElementById('amount-invalid-consumer-basic'),
    ).not.toBeNull();
    // A passing blur re-validates and clears the error.
    fireEvent.blur(input);
    await waitFor(() =>
      expect(
        document.getElementById('amount-invalid-consumer-basic'),
      ).toBeNull(),
    );
  });
});

describe('dollar-format amount input (inputMode=decimal pin)', () => {
  test('type=text + decimal inputMode; the character filter refuses free text; paste flows through the same filter', async () => {
    await renderAndLoad(() =>
      jsonResponse(200, { accepted: true, snapshot_id: SNAPSHOT_ID }),
    );
    const input = screen.getByLabelText(/Amount for consumer-basic/);
    expect(input).toHaveProperty('type', 'text');
    expect(input).toHaveProperty('inputMode', 'decimal');
    // Letters/symbols are refused in onChange…
    fireEvent.change(input, { target: { value: 'a1b2$' } });
    expect(input).toHaveProperty('value', '12');
    // …the second decimal point is refused…
    fireEvent.change(input, { target: { value: '12.9.8' } });
    expect(input).toHaveProperty('value', '12.98');
    // …and a third decimal digit is refused (never rounded mid-typing).
    fireEvent.change(input, { target: { value: '12.987' } });
    expect(input).toHaveProperty('value', '12.98');
    // Paste payloads flow through the same filter.
    fireEvent.change(input, { target: { value: '9x9.9.9' } });
    expect(input).toHaveProperty('value', '99.99');
    // Negatives remain untypeable.
    fireEvent.change(input, { target: { value: '-5.00' } });
    expect(input).toHaveProperty('value', '5.00');
  });

  test('on blur the display normalizes to exactly two decimals', async () => {
    await renderAndLoad(() =>
      jsonResponse(200, { accepted: true, snapshot_id: SNAPSHOT_ID }),
    );
    const input = screen.getByLabelText(/Amount for consumer-basic/);
    const cases = [
      ['44', '44.00'],
      ['44.5', '44.50'],
      ['44.', '44.00'],
      ['.5', '0.50'],
      ['4.25', '4.25'],
    ];
    for (const [typed, expected] of cases) {
      fireEvent.change(input, { target: { value: typed } });
      fireEvent.blur(input);
      expect(input).toHaveProperty('value', expected);
    }
  });

  test.each([
    ['44', 4400],
    ['44.5', 4450],
    ['0.50', 50],
    ['5.00', 500],
    ['.5', 50],
  ])(
    'submit converts "%s" to %i integer minor units on the wire',
    async (typed, minor) => {
      const calls = await renderAndLoad(() =>
        jsonResponse(200, { accepted: true, snapshot_id: SNAPSHOT_ID }),
      );
      fireEvent.change(screen.getByLabelText(/Amount for consumer-basic/), {
        target: { value: typed },
      });
      // Leave other default-included paid rows at their 5.00 default.
      fireEvent.change(screen.getByLabelText(/Amount for provider-pro/), {
        target: { value: '5.00' },
      });
      fireEvent.change(screen.getByLabelText(/Amount for org-starter/), {
        target: { value: '5.00' },
      });
      fireEvent.click(
        screen.getByRole('button', { name: 'Save catalog snapshot' }),
      );
      await screen.findByRole('status');
      const posts = saveCalls(calls);
      expect(posts).toHaveLength(1);
      const body = JSON.parse(String(posts[0][1]?.body));
      expect(
        body.items.find(
          (item: { rung_key: string }) => item.rung_key === 'consumer-basic',
        ),
      ).toEqual({
        rung_key: 'consumer-basic',
        interval: 'month',
        unit_amount_minor: minor,
        currency: 'USD',
      });
    },
  );
});
