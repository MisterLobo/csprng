// eslint-disable-next-line @typescript-eslint/ban-ts-comment -- deliberate: admin tsconfig excludes only `src/**/*.spec.ts`, not `.spec.tsx`; remove when the exclude covers spec.tsx (TKT-316a decision log).
// @ts-nocheck — spec files are excluded from the app tsconfig via
// `src/**/*.spec.ts`, which does not match `.spec.tsx`; jest globals
// are provided at runtime.
/**
 * TKT-352c — `admin-surface-never-calls-gateway` (ADR-041 D13).
 *
 * One named spec, four assertions:
 * (i)   every client-side fetch call under `src/**` targets the page
 *       origin — no absolute-URL fetch literal exists; the two fetch
 *       bases (`opsBase()`, and the former gateway base) resolve to ''.
 * (ii)  configuration-in-code: `src/**`, `next.config.js`,
 *       `package.json` scripts, and every `.env*` file at the app root
 *       carry zero occurrences of the retired gateway needles.
 * (iii) `next.config.js` emits exactly one rewrite entry, targeting
 *       `/v1/:path*`.
 * (iv)  the accept page with a failing relay (503 / network error /
 *       non-JSON 200) renders the one generic denial — one test per
 *       failure mode, no fallback call issued.
 *
 * The needle literals are fragment-joined so this spec file itself stays
 * needle-free under the same (ii) scan it performs.
 */
import fs from 'fs';
import path from 'path';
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

import AcceptInvitePage from '@/app/accept/invite/page';
import { GENERIC_ACCEPT_DENIAL } from '@/lib/admin-accept/api';
import { opsBase, CSRF_COOKIE_NAME } from '@/lib/tenant-journey/api';

const APP_ROOT = path.join(__dirname, '..', '..', '..');
const SRC_ROOT = path.join(APP_ROOT, 'src');

// Needles, fragment-joined (see header).
const NEEDLES = [
  ['NEXT_PUBLIC', '_GATEWAY_URL'].join(''),
  ['gateway', 'Base'].join(''),
  ['gateway', 'Hostname'].join(''),
  ['/api/v1/auth', '/enroll'].join(''),
  ['x-tenant-', 'assertion'].join(''),
];

function walk(dir: string): string[] {
  const out: string[] = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name === 'node_modules' || entry.name === '.next') continue;
      out.push(...walk(full));
    } else if (/\.(ts|tsx|js|jsx)$/.test(entry.name)) {
      out.push(full);
    }
  }
  return out;
}

function clientSourceFiles(): string[] {
  return walk(SRC_ROOT).filter((f) => !/\.spec\.(ts|tsx)$/.test(f));
}

function configFiles(): string[] {
  const files = [
    path.join(APP_ROOT, 'next.config.js'),
    path.join(APP_ROOT, 'package.json'),
  ];
  for (const entry of fs.readdirSync(APP_ROOT)) {
    if (entry.startsWith('.env')) files.push(path.join(APP_ROOT, entry));
  }
  files.push(...walk(SRC_ROOT));
  return files;
}

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

const realFetch = global.fetch;

afterEach(() => {
  global.fetch = realFetch;
  jest.restoreAllMocks();
  document.cookie = `${CSRF_COOKIE_NAME}=; Max-Age=0; Path=/`;
});

describe('admin-surface-never-calls-gateway', () => {
  it('(i) client-side fetch calls under src/ target the page origin', () => {
    // Absolute-scheme fetch literal: no such call exists in shipped sources.
    const absoluteFetchLiteral = /fetch\s*\(\s*[`'"]https?:/;
    for (const file of clientSourceFiles()) {
      const text = fs.readFileSync(file, 'utf8');
      expect({ file, match: absoluteFetchLiteral.test(text) }).toEqual({
        file,
        match: false,
      });
    }
    // Both fetch bases resolve to same-origin ''.
    expect(opsBase()).toBe('');
  });

  it('(ii) src, next.config.js, package.json and .env* carry zero gateway needles', () => {
    for (const file of configFiles()) {
      const text = fs.readFileSync(file, 'utf8');
      for (const needle of NEEDLES) {
        expect({ file, needle, found: text.includes(needle) }).toEqual({
          file,
          needle,
          found: false,
        });
      }
    }
  });

  it('(iii) next.config.js emits exactly one rewrite entry targeting /v1/:path*', async () => {
    const prior = process.env.NEXT_PUBLIC_OPS_URL;
    process.env.NEXT_PUBLIC_OPS_URL = 'http://ops.example';
    jest.resetModules();
    try {
      const cfg = require(path.join(APP_ROOT, 'next.config.js'));
      const rewrites = await cfg.rewrites();
      expect(rewrites).toHaveLength(1);
      expect(rewrites[0].source).toBe('/v1/:path*');
      expect(rewrites[0].destination).toBe('http://ops.example/v1/:path*');
    } finally {
      if (prior === undefined) delete process.env.NEXT_PUBLIC_OPS_URL;
      else process.env.NEXT_PUBLIC_OPS_URL = prior;
      jest.resetModules();
    }
  });

  function installRelayFailure(mode: '503' | 'network-error' | 'non-json') {
    const calls: Array<[string, RequestInit | undefined]> = [];
    const fetchMock = jest.fn(async (url: string, init?: RequestInit) => {
      calls.push([url, init]);
      if (url.startsWith('/v1/invitations/tok-123/enroll/start')) {
        if (mode === 'network-error') throw new TypeError('fetch failed');
        if (mode === '503') {
          return jsonResponse(503, {
            code: 'upstream_unavailable',
            message: 'ops down',
          });
        }
        // non-JSON body (e.g. an HTML error page from the edge)
        return {
          ok: true,
          status: 200,
          json: async () => {
            throw new SyntaxError('Unexpected token < in JSON');
          },
        } as Response;
      }
      if (url.startsWith('/v1/invitations/tok-123/accept')) {
        return jsonResponse(200, { tenant_slug: 'acme' });
      }
      if (url.startsWith('/v1/invitations/')) {
        return jsonResponse(200, {
          tenant_name: 'Acme',
          role: 'b2.org_admin',
          audience: 'b2.org_admin',
        });
      }
      return jsonResponse(404, {});
    });
    global.fetch = fetchMock as unknown as typeof fetch;
    return calls;
  }

  for (const mode of ['503', 'network-error', 'non-json'] as const) {
    it(`(iv/${mode}) accept page with a failing relay renders the one generic denial`, async () => {
      document.cookie = `${CSRF_COOKIE_NAME}=csrf-test-token; Path=/`;
      const calls = installRelayFailure(mode);
      render(<AcceptInvitePage />);

      // Drive the form to the submit point: context load → email + password.
      await screen.findByLabelText('Email');
      const email = screen.getByLabelText('Email') as HTMLInputElement;
      fireEvent.change(email, { target: { value: 'dev@acme.example' } });
      const pw = screen.getByLabelText('Password') as HTMLInputElement;
      fireEvent.change(pw, { target: { value: 'long-enough-1' } });
      const confirm = screen.getByLabelText(
        'Confirm password',
      ) as HTMLInputElement;
      fireEvent.change(confirm, { target: { value: 'long-enough-1' } });

      const acceptBtn = screen.getByRole('button', {
        name: 'Accept invitation',
      }) as HTMLButtonElement;
      fireEvent.click(acceptBtn);

      await waitFor(() =>
        expect(screen.getByRole('alert').textContent).toContain(
          GENERIC_ACCEPT_DENIAL,
        ),
      );
      // The failing relay was attempted; no gateway-relative fallback was issued.
      expect(
        calls.some(([url]) =>
          url.startsWith('/v1/invitations/tok-123/enroll/start'),
        ),
      ).toBe(true);
      expect(calls.every(([url]) => url.startsWith('/'))).toBe(true);
    });
  }
});
