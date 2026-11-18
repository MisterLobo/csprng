// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; jest globals are provided at runtime.
// @ts-nocheck — see precedent pages.spec.tsx (market-catalog, TKT-316q).
/**
 * TKT-316r page spec — the paste/wrap flow, pinned end-to-end at the
 * fetch seam (no network, no wall clock). Pins:
 *
 * - the sk_* full-access refusal fires BEFORE any fetch (loud, code-only);
 * - the paste wraps AUTOMATICALLY on change (no button; the button
 *   no longer exists) — happy path: pubkey GET (octet-stream, byte-exact
 *   base64 render — AC1) → local wrap → exactly {ct, wrap_kid} POST; 200
 *   {wrapped: true} renders the pinned receipt line and replaces the
 *   paste input;
 * - kid grammar `tenant/<uuid>/kek/market/v1` on the POST body;
 * - ct decodes to one rsa-4096 modulus (512 bytes, RSA-OAEP-SHA256);
 * - the pasted plaintext never appears in the DOM after the flow;
 * - console output carries ZERO lines matching /kid|kek\/market\/v|ct/
 *   (AC1 zero-log pin), across the whole spec run;
 * - pubkey non-octet-stream / non-OK → code-only error line, POST never
 *   fires; POST 400 → validation_failed code only, never `message`;
 * - POST {wrapped: false} → generic refusal; never fabricated success.
 *
 * The fetched pubkey is a fresh RSA-4096 SPKI DER minted per run — never
 * a committed key fixture.
 */
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { webcrypto } from 'node:crypto';
import { TextEncoder as NodeTextEncoder } from 'node:util';

Object.defineProperty(globalThis, 'crypto', {
  configurable: true,
  value: webcrypto,
});
if (typeof globalThis.TextEncoder === 'undefined') {
  Object.defineProperty(globalThis, 'TextEncoder', {
    configurable: true,
    value: NodeTextEncoder,
  });
}

const mockSearch = 'slug=demo-org';

const mockRouterPush = jest.fn();

jest.mock('next/navigation', () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
  useRouter: () => ({ push: mockRouterPush }),
}));

import StripePage from './page';

const TENANT_ID = '123e4567-e89b-42d3-a456-426655440000';
const TENANT = {
  id: TENANT_ID,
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

// The pubkey DER is minted fresh per run (RSA-4096 SPKI, never a real
// or committed key) — octet-stream pass-through pin.
let DER_FIXTURE: Uint8Array;

const PASTE_KEY = `rk_test_${'h'.repeat(40)}`;
const KID_PATTERN =
  /^tenant\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\/kek\/market\/v[1-9][0-9]{0,6}$/;

function derToBase64(bytes: Uint8Array): string {
  return Buffer.from(bytes).toString('base64');
}

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    headers: { get: () => 'application/json' },
    json: async () => body,
  } as unknown as Response;
}

function octetStreamResponse(bytes: Uint8Array): Response {
  return {
    ok: true,
    status: 200,
    headers: {
      get: (name: string) =>
        name === 'Content-Type' ? 'application/octet-stream' : null,
    },
    arrayBuffer: async () =>
      bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength),
  } as unknown as Response;
}

function notOctetStreamResponse(): Response {
  return {
    ok: true,
    status: 200,
    headers: { get: () => 'application/json' },
    json: async () => ({}),
  } as unknown as Response;
}

function pubkeyUnavailableResponse(): Response {
  return jsonResponse(503, {
    code: 'upstream_unavailable',
    message: 'should never be rendered',
    request_id: 'req-pubkey-1',
  });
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

/** Assert `haystack` (defaults to the alert's text) includes `needle`. */
function expectText(el: Element | null, needle: string) {
  expect(el).not.toBeNull();
  expect(el!.textContent ?? '').toContain(needle);
}

beforeAll(async () => {
  const pair = await crypto.subtle.generateKey(
    {
      name: 'RSA-OAEP',
      modulusLength: 4096,
      publicExponent: new Uint8Array([1, 0, 1]),
      hash: 'SHA-256',
    },
    true,
    ['encrypt', 'decrypt'],
  );
  DER_FIXTURE = new Uint8Array(
    await crypto.subtle.exportKey('spki', pair.publicKey),
  );
}, 30000);

const consoleCapture: string[] = [];
const consoleMethods = [
  'log',
  'info',
  'warn',
  'error',
  'debug',
  'trace',
] as const;
let consoleSpies: Array<{ mockRestore: () => void }> = [];

beforeEach(() => {
  for (const method of consoleMethods) {
    consoleSpies.push(
      jest.spyOn(console, method).mockImplementation((...args: unknown[]) => {
        consoleCapture.push(args.map(String).join(' '));
      }),
    );
  }
});

afterEach(() => {
  for (const spy of consoleSpies) spy.mockRestore();
  consoleSpies = [];
  global.fetch = realFetch;
});

function installDefaultFetch(
  opts: { onPost?: (init?: RequestInit) => Response } = {},
) {
  return installFetch((url, init) => {
    if (url.endsWith('/stripe/market-wrap-pubkey'))
      return octetStreamResponse(DER_FIXTURE);
    if (url.endsWith('/stripe/market-wrap')) {
      return opts.onPost
        ? opts.onPost(init)
        : jsonResponse(200, { wrapped: true });
    }
    if (url.includes('/tenants/')) return jsonResponse(200, TENANT);
    return jsonResponse(404, {
      code: 'not_found',
      message: 'not found',
      request_id: 'req-1',
    });
  });
}

function postCalls(calls: Array<[string, RequestInit | undefined]>) {
  return calls.filter(([url]) => url.endsWith('/stripe/market-wrap'));
}

async function renderAndLoad() {
  render(<StripePage />);
  await screen.findByLabelText('Market restricted key');
}

test('full-access paste is refused loudly before any network call', async () => {
  const calls = installDefaultFetch();
  await renderAndLoad();

  fireEvent.change(screen.getByLabelText('Market restricted key'), {
    target: { value: `sk_live_${'s'.repeat(40)}` },
  });

  expectText(await screen.findByRole('alert'), 'full_access_refused');
  expect(calls).toHaveLength(0);
});

test('happy path: byte-exact base64 render, kid grammar, exact POST body', async () => {
  const calls = installDefaultFetch();
  await renderAndLoad();

  fireEvent.change(screen.getByLabelText('Market restricted key'), {
    target: { value: PASTE_KEY },
  });
  const saveCta = await screen.findByTestId('save-step');
  await waitFor(() =>
    expect((saveCta as HTMLButtonElement).disabled).toBe(false),
  );
  fireEvent.click(saveCta);

  expect(
    await screen.findByText(
      'Stored — blob ready for mint (masked prefix/suffix only)',
    ),
  ).toBeTruthy();

  // AC1 — the DER half renders byte-exact base64, never a placeholder.
  const derBlock = screen.getByTestId('market-wrap-pubkey-der');
  expectText(derBlock, derToBase64(DER_FIXTURE));

  // AC4 — the paste input is replaced by the locked receipt line.
  expect(screen.queryByLabelText('Market restricted key')).toBeNull();

  const posts = postCalls(calls);
  expect(posts).toHaveLength(1);
  const [url, init] = posts[0];
  expect(url).toBe('/v1/tenants/demo-org/stripe/market-wrap');
  expect(init?.method).toBe('POST');

  const body = JSON.parse(String(init?.body));
  expect(Object.keys(body).sort()).toEqual(['ct', 'wrap_kid']);
  expect(body.wrap_kid).toMatch(KID_PATTERN);
  expect(body.wrap_kid).toBe(`tenant/${TENANT_ID}/kek/market/v1`);

  const ctBytes = Buffer.from(body.ct, 'base64');
  expect(ctBytes.length).toBe(512); // one rsa-4096 modulus — RSA-OAEP-SHA256

  // The plaintext never rides the body (or anywhere in it).
  expect(String(init?.body)).not.toContain(PASTE_KEY);
  expect(String(init?.body)).not.toContain('rk_');

  // AC1 zero-log pin — no kid/kek/ct token in any captured line.
  for (const line of consoleCapture) {
    expect(line).not.toMatch(/\b(kid|ct)\b|kek\/market\/v/i);
  }
});

test('plaintext never appears in the DOM after a successful wrap', async () => {
  installDefaultFetch();
  await renderAndLoad();

  fireEvent.change(screen.getByLabelText('Market restricted key'), {
    target: { value: PASTE_KEY },
  });
  const saveCta = await screen.findByTestId('save-step');
  await waitFor(() =>
    expect((saveCta as HTMLButtonElement).disabled).toBe(false),
  );
  fireEvent.click(saveCta);

  await screen.findByText(
    'Stored — blob ready for mint (masked prefix/suffix only)',
  );
  expect(document.body.innerHTML).not.toContain(PASTE_KEY);
});

test('Save commits post-wrap and Back pushes to integrations — push-only sibling', async () => {
  const calls = installDefaultFetch();
  render(<StripePage />);
  await screen.findByLabelText('Market restricted key');

  // Save is disabled before any local wrap completes.
  const saveButton = screen.getByTestId('save-step') as HTMLButtonElement;
  expect(saveButton.disabled).toBe(true);

  fireEvent.change(screen.getByLabelText('Market restricted key'), {
    target: { value: PASTE_KEY },
  });
  const saveCta = await screen.findByTestId('save-step');
  await waitFor(() =>
    expect((saveCta as HTMLButtonElement).disabled).toBe(false),
  );
  expect(
    calls.filter(([url]) => url.endsWith('/stripe/market-wrap')),
  ).toHaveLength(0);
  fireEvent.click(saveCta);

  await screen.findByText(
    'Stored — blob ready for mint (masked prefix/suffix only)',
  );
  expect(
    calls.filter(([url]) => url.endsWith('/stripe/market-wrap')),
  ).toHaveLength(1);

  mockRouterPush.mockClear();
  fireEvent.click(screen.getByTestId('back-step'));
  expect(mockRouterPush).toHaveBeenCalledWith(
    '/tenant-onboard/integrations?slug=demo-org',
  );
});

test('POST body never sets an authorization header (session cookie + CSRF only)', async () => {
  const calls = installDefaultFetch();
  await renderAndLoad();

  fireEvent.change(screen.getByLabelText('Market restricted key'), {
    target: { value: PASTE_KEY },
  });
  const saveCta = await screen.findByTestId('save-step');
  await waitFor(() =>
    expect((saveCta as HTMLButtonElement).disabled).toBe(false),
  );
  fireEvent.click(saveCta);

  await screen.findByText(
    'Stored — blob ready for mint (masked prefix/suffix only)',
  );

  const posts = postCalls(calls);
  const headers = (posts[0][1]?.headers ?? {}) as Record<string, string>;
  for (const name of Object.keys(headers)) {
    expect(name.toLowerCase()).not.toBe('authorization'); // never sets an authorization — negative pin
    expect(name.toLowerCase()).not.toBe('idempotency-key'); // pin: the wrap wire carries none
  }
});

test('pubkey non-octet-stream response fails closed; POST never fires', async () => {
  const calls = installFetch((url, init) => {
    if (url.endsWith('/stripe/market-wrap-pubkey'))
      return notOctetStreamResponse();
    if (url.endsWith('/stripe/market-wrap'))
      return jsonResponse(200, { wrapped: true });
    if (url.includes('/tenants/')) return jsonResponse(200, TENANT);
    return jsonResponse(404, { code: 'not_found', message: 'not found' });
  });
  await renderAndLoad();

  fireEvent.change(screen.getByLabelText('Market restricted key'), {
    target: { value: PASTE_KEY },
  });

  expectText(await screen.findByRole('alert'), 'unexpected_error');
  expect(postCalls(calls)).toHaveLength(0);
});

test('pubkey 503 renders code-only refusal and never fires the POST', async () => {
  const calls = installFetch((url) => {
    if (url.endsWith('/stripe/market-wrap-pubkey'))
      return pubkeyUnavailableResponse();
    if (url.endsWith('/stripe/market-wrap'))
      return jsonResponse(200, { wrapped: true });
    if (url.includes('/tenants/')) return jsonResponse(200, TENANT);
    return jsonResponse(404, { code: 'not_found', message: 'not found' });
  });
  await renderAndLoad();

  fireEvent.change(screen.getByLabelText('Market restricted key'), {
    target: { value: PASTE_KEY },
  });

  const alert = await screen.findByRole('alert');
  expectText(alert, 'upstream_unavailable');
  expectText(alert, 'req-pubkey-1');
  expect(alert.textContent ?? '').not.toContain('should never be rendered');
  expect(postCalls(calls)).toHaveLength(0);
});

test('POST 400 renders validation_failed code only; never message', async () => {
  installDefaultFetch({
    onPost: () =>
      jsonResponse(400, {
        code: 'validation_failed',
        message: 'validation failed',
        request_id: 'req-400',
      }),
  });
  await renderAndLoad();

  fireEvent.change(screen.getByLabelText('Market restricted key'), {
    target: { value: PASTE_KEY },
  });
  const saveCta = await screen.findByTestId('save-step');
  await waitFor(() =>
    expect((saveCta as HTMLButtonElement).disabled).toBe(false),
  );
  fireEvent.click(saveCta);

  const alert = await screen.findByRole('alert');
  expectText(alert, 'validation_failed');
  expectText(alert, 'req-400');
  // The boundary message ("validation failed") is never rendered.
  expect(alert.textContent ?? '').not.toMatch(/validation failed/);
});

test('POST {wrapped: false} never renders the receipt', async () => {
  installDefaultFetch({ onPost: () => jsonResponse(200, { wrapped: false }) });
  await renderAndLoad();

  fireEvent.change(screen.getByLabelText('Market restricted key'), {
    target: { value: PASTE_KEY },
  });
  const saveCta = await screen.findByTestId('save-step');
  await waitFor(() =>
    expect((saveCta as HTMLButtonElement).disabled).toBe(false),
  );
  fireEvent.click(saveCta);

  expectText(await screen.findByRole('alert'), 'unexpected_error');
  expect(
    screen.queryByText(
      'Stored — blob ready for mint (masked prefix/suffix only)',
    ),
  ).toBeNull();
});

test('console capture across the suite carries zero kid/kek/ct hits', () => {
  // Runs after prior tests in this file; pins the zero-log bar for the spec.
  for (const line of consoleCapture) {
    expect(line).not.toMatch(/\b(kid|ct)\b|kek\/market\/v/i);
  }
});
