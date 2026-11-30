/**
 * TKT-125r — the login page's post-login unwrap, driven through the REAL
 * page (`app/auth/login/page.tsx`), the REAL page mapping
 * (`lib/auth/login-blobs.ts`), the REAL `loginUnwrap`, and the REAL WASM
 * crypto backend. Only OPAQUE, the router, and the HTTP edge are mocked —
 * the same harness shape `dashboard/page.spec.tsx` established, with the
 * real nodejs WASM artifact standing in for the browser's. TKT-416f AC7
 * adds a hermetic pass-through case: the Gateway's distinct refresh
 * credential is forwarded to the BFF in the same POST body and never
 * stored in a JS-readable surface.
 *
 * Cases (ticket AC5c's page half + AC6a's page-level shape):
 *   (a) absent identity leg — a row sealed before this ticket serves `''`
 *       for positions 12-13. The mapped blob is empty, the unwrap dies at
 *       the identity leg, the page's catch sets `deferred`, and login
 *       STILL succeeds and navigates. Never fabricated, never blocking.
 *   (b) served identity leg — the same row WITH the real identity wrap:
 *       the unwrap completes past the identity leg, no deferred banner,
 *       and login navigates. The only difference from (a) is the identity
 *       positions, so (a)'s deferral is AT the identity leg.
 *
 * All constants are DISTINCT from `login-blobs.spec.ts` and
 * `dashboard/page.spec.tsx` — a shared value would make a wiring swap
 * pass vacuously.
 */

import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { render, screen, waitFor, fireEvent } from '@testing-library/react';
import { TextDecoder as NodeTextDecoder } from 'util';

import AuthLoginPage from './page';
import {
  __resetCryptoBackendForTests,
  __setCryptoWasmImporterForTests,
  loadCryptoBackend,
  type CryptoBackend,
} from '@/lib/crk/wasm-crypto';
import {
  buildIdentityWrapAad,
  deriveRootKekWrapKek,
  wrapCrkUnderKekIdentity,
  wrapRootKek,
  type CrkCeremonyContext,
} from '@/lib/crk/ceremony';
import {
  CRK_HANDOFF_ALG,
  CRK_HANDOFF_VERSION,
  type WrappedBlobHandoff,
} from '@/lib/crk/handoff';
import { getCachedToken } from '@/lib/token-store';

// The wasm-bindgen `--target nodejs` glue uses `TextDecoder` at require
// time; this jsdom version has no such global. Test-only polyfill from
// Node's `util` (never ships to the browser — the real client path runs
// where Web APIs exist).
const testGlobals = globalThis as unknown as Record<string, unknown>;
if (!testGlobals.TextDecoder) {
  testGlobals.TextDecoder = NodeTextDecoder;
}

// Test-only load of the gitignored `--target nodejs` build output (the
// same artifact class `next.config.js` aliases for the browser).
// eslint-disable-next-line @nx/enforce-module-boundaries
const nodePkg = require('../../../../../parser/pkg-crypto-node/parser.js');

// ---------------------------------------------------------------------------
// OPAQUE client mock — the page must run its REAL post-`authLoginFinish`
// staging path, so `finishOpaqueLogin` returns a deterministic 64 B export
// key (the R5a HKDF IKM's exact length authority).
// ---------------------------------------------------------------------------

jest.mock('@/lib/opaque-client', () => {
  const bytes = new Uint8Array(64);
  for (let i = 0; i < bytes.length; i++) bytes[i] = (i * 11 + 5) & 0xff;
  return {
    initOpaque: jest.fn().mockResolvedValue(undefined),
    startOpaqueLogin: jest.fn().mockReturnValue({
      clientLoginState: 'client-login-state',
      startLoginRequest: 'start-login-request',
    }),
    finishOpaqueLogin: jest.fn().mockReturnValue({
      finishLoginRequest: 'finish-login-request',
      exportKey: Buffer.from(bytes).toString('base64'),
    }),
  };
});

// ---------------------------------------------------------------------------
// Router mock — a router does not exist outside the App Router.
// ---------------------------------------------------------------------------

const mockRouterReplace = jest.fn();
jest.mock('next/navigation', () => ({
  useRouter: () => ({
    push: jest.fn(),
    replace: mockRouterReplace,
    back: jest.fn(),
    forward: jest.fn(),
    refresh: jest.fn(),
    prefetch: jest.fn(),
  }),
}));

// ---------------------------------------------------------------------------
// Fixtures
// ---------------------------------------------------------------------------

const MOCK_LOGIN_SUBJECT = 'sub-125r-page-01';
const MOCK_TENANT_ID = 't_125r_page';
const LOGIN_JWT = 'core-jwt-125r-page';

/** The login ceremony ctx the page passes to loginUnwrap. */
const CTX: CrkCeremonyContext = {
  tenantId: MOCK_TENANT_ID,
  sub: MOCK_LOGIN_SUBJECT,
};

const EXPORT_KEY = (() => {
  const out = new Uint8Array(64);
  for (let i = 0; i < out.length; i++) out[i] = (i * 11 + 5) & 0xff;
  return out;
})();
const ROOT_KEK_WRAP_SALT = new Uint8Array(32).fill(0x1a);
const ROOT_KEK = new Uint8Array(32).fill(0x2b);
const KEK_IDENTITY = new Uint8Array(32).fill(0x3c);
const CRK = new Uint8Array(32).fill(0x4d);

function bytesToBase64(bytes: Uint8Array): string {
  return Buffer.from(bytes).toString('base64');
}

/**
 * Seal the KEK_identity wrap exactly as `runCrkCeremony` does (row 5):
 * `AES-256-GCM(rootKEK, KEK_identity, nonce, buildIdentityWrapAad AAD)`.
 */
function sealIdentityWrap(
  backend: CryptoBackend,
  ctx: CrkCeremonyContext,
): WrappedBlobHandoff {
  const { wrapKid, aad } = buildIdentityWrapAad(ctx.tenantId, ctx.sub);
  const nonce = new Uint8Array(12).fill(0x91);
  const ct = backend.aeadSeal(ROOT_KEK, nonce, KEK_IDENTITY, aad);
  return {
    alg: CRK_HANDOFF_ALG,
    version: CRK_HANDOFF_VERSION,
    wrapKid,
    nonceB64: bytesToBase64(nonce),
    ctB64: bytesToBase64(ct),
  };
}

/**
 * Build the served wrapped-keys payload: a REAL sealed hierarchy (rootKEK
 * under the export-key-derived wrapping key, CRK under the real
 * KEK_identity) with the identity wrap served or absent per `identity`.
 */
function servedWrappedKeys(
  backend: CryptoBackend,
  identity: boolean,
): Record<string, string> {
  const wrappingKey = deriveRootKekWrapKek(
    backend,
    EXPORT_KEY,
    ROOT_KEK_WRAP_SALT,
    CTX.tenantId,
    CTX.sub,
  );
  const wrappedRootKek = wrapRootKek(backend, wrappingKey, ROOT_KEK, CTX);
  const wrappedCrk = wrapCrkUnderKekIdentity(backend, KEK_IDENTITY, CRK, CTX);
  const identityWrap = identity ? sealIdentityWrap(backend, CTX) : null;
  return {
    wrapped_crk: wrappedCrk.ctB64,
    wrapped_crk_nonce: wrappedCrk.nonceB64,
    wrapped_rootkek: wrappedRootKek.ctB64,
    wrapped_rootkek_nonce: wrappedRootKek.nonceB64,
    rootkek_wrap_salt: bytesToBase64(ROOT_KEK_WRAP_SALT),
    // A row sealed before this ticket: `''`, the Gateway's absent encoding.
    wrapped_kek_identity: identityWrap?.ctB64 ?? '',
    wrapped_kek_identity_nonce: identityWrap?.nonceB64 ?? '',
  };
}

// ---------------------------------------------------------------------------
// HTTP mock — the REAL authApi hits this fetch, so the assertions describe
// the actual request the browser would send.
// ---------------------------------------------------------------------------

function jsonResponse(status: number, body: unknown): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as Response;
}

let servedBlobs: Record<string, string> = {};
let sessionPostBodies: Array<Record<string, unknown>> = [];
let servedRefreshToken: string | undefined;
const mockFetch = jest.fn(
  async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    const body =
      typeof init?.body === 'string'
        ? (JSON.parse(init.body) as Record<string, unknown>)
        : {};
    if (url.includes('/api/v1/auth/login')) {
      if (body['attempt_id'] !== undefined) {
        return jsonResponse(200, {
          token: LOGIN_JWT,
          token_type: 'Bearer',
          expires_in: 3600,
          subject: MOCK_LOGIN_SUBJECT,
          tenant_id: MOCK_TENANT_ID,
          roles: ['member'],
          ...(servedRefreshToken ? { refresh_token: servedRefreshToken } : {}),
        });
      }
      return jsonResponse(200, {
        attempt_id: 'attempt-125r',
        credential_response: 'credential-response',
      });
    }
    if (url.includes('/api/auth/session')) {
      if (init?.method === 'POST') sessionPostBodies.push(body);
      return jsonResponse(200, { ok: true });
    }
    if (url.includes('/api/v1/auth/wrapped-keys')) {
      return jsonResponse(200, servedBlobs);
    }
    throw new Error(`unmocked fetch: ${url}`);
  },
);

let backend: CryptoBackend;

beforeAll(async () => {
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(async () => ({
    ...nodePkg,
    default: async () => undefined,
  }));
  backend = await loadCryptoBackend();
});

afterAll(() => {
  __resetCryptoBackendForTests();
  __setCryptoWasmImporterForTests(null);
});

beforeEach(() => {
  mockRouterReplace.mockClear();
  servedBlobs = {};
  sessionPostBodies = [];
  servedRefreshToken = undefined;
  global.fetch = mockFetch as unknown as typeof fetch;
});

/** Drive the real login page end-to-end through its OPAQUE + unwrap path. */
async function driveLogin(): Promise<void> {
  render(<AuthLoginPage />);
  await waitFor(() => {
    const button = screen.getByRole('button', { name: /Sign In/ });
    expect((button as HTMLButtonElement).disabled).toBe(false);
  });
  fireEvent.change(screen.getByLabelText('Email'), {
    target: { value: 'enrollee@acme.test' },
  });
  fireEvent.change(screen.getByLabelText('Password'), {
    target: { value: 'correct-horse-battery' },
  });
  fireEvent.click(screen.getByRole('button', { name: /Sign In/ }));
  await waitFor(() =>
    expect(screen.getByText('Sign in successful!')).toBeTruthy(),
  );
}

// ---------------------------------------------------------------------------
// (a) Absent identity leg → deferred (AC5c, page half)
// ---------------------------------------------------------------------------

describe('login page — absent identity leg defers, never blocks (AC5c)', () => {
  it('a sealed-but-legless row serves an empty identity wrap: the ceremony defers and login still succeeds', async () => {
    servedBlobs = servedWrappedKeys(backend, false);

    await driveLogin();

    // The identity leg died at the AEAD; the page's catch set `deferred`.
    await waitFor(() =>
      expect(screen.getByText(/Secure key setup is deferred/)).toBeTruthy(),
    );
    // Login itself was untouched: success banner + navigation.
    expect(mockRouterReplace).toHaveBeenCalledWith('/dashboard');
  });
});

// ---------------------------------------------------------------------------
// (b) Served identity leg → past the identity leg (AC6a, page shape)
// ---------------------------------------------------------------------------

describe('login page — served identity leg completes the unwrap (AC6a shape)', () => {
  it('the same row WITH the real identity wrap: no deferred banner, login navigates', async () => {
    servedBlobs = servedWrappedKeys(backend, true);

    await driveLogin();

    // The unwrap completed past the identity leg (rootKEK, KEK_identity
    // and CRK all unwrapped), so no deferral banner ever renders.
    await waitFor(() =>
      expect(screen.queryByText(/Secure key setup is deferred/)).toBeNull(),
    );
    expect(mockRouterReplace).toHaveBeenCalledWith('/dashboard');
  });
});

// ---------------------------------------------------------------------------
// (c) TKT-416c fold-in: the session POST must carry exactly { token, remember }
// with a boolean flag from the "Remember me" checkbox — never `maxAge`.
// ---------------------------------------------------------------------------

describe('login page — session POST uses the boolean remember contract (TKT-416c)', () => {
  it('posts exactly { token, remember } with a boolean flag and no maxAge', async () => {
    servedBlobs = servedWrappedKeys(backend, false);

    await driveLogin();

    expect(sessionPostBodies).toHaveLength(1);
    const body = sessionPostBodies[0];
    expect(Object.keys(body).sort()).toEqual(['remember', 'token']);
    expect(typeof body['remember']).toBe('boolean');
    expect(body['remember']).toBe(false);
    expect(body['maxAge']).toBeUndefined();
  });

  it('a checked Remember me posts remember: true', async () => {
    servedBlobs = servedWrappedKeys(backend, false);

    render(<AuthLoginPage />);
    await waitFor(() => {
      const button = screen.getByRole('button', { name: /Sign In/ });
      expect((button as HTMLButtonElement).disabled).toBe(false);
    });
    fireEvent.change(screen.getByLabelText('Email'), {
      target: { value: 'enrollee@acme.test' },
    });
    fireEvent.change(screen.getByLabelText('Password'), {
      target: { value: 'correct-horse-battery' },
    });
    fireEvent.click(screen.getByLabelText('Remember me'));
    fireEvent.click(screen.getByRole('button', { name: /Sign In/ }));
    await waitFor(() =>
      expect(screen.getByText('Sign in successful!')).toBeTruthy(),
    );

    expect(sessionPostBodies).toHaveLength(1);
    expect(Object.keys(sessionPostBodies[0]).sort()).toEqual([
      'remember',
      'token',
    ]);
    expect(sessionPostBodies[0]['remember']).toBe(true);
    expect(sessionPostBodies[0]['maxAge']).toBeUndefined();
  });
});

// ---------------------------------------------------------------------------
// (d) TKT-416f AC7: the Gateway refresh credential crosses the login frame
//     transiently; it is never cached, logged or placed in JS storage.
// ---------------------------------------------------------------------------

describe('login page — transient refresh pass-through (TKT-416f AC7)', () => {
  it('forwards_refresh_token_transiently', async () => {
    const refreshCredential = 'refresh.jwt.416f.distinct';
    servedRefreshToken = refreshCredential;
    servedBlobs = servedWrappedKeys(backend, false);

    render(<AuthLoginPage />);
    await waitFor(() => {
      const button = screen.getByRole('button', { name: /Sign In/ });
      expect((button as HTMLButtonElement).disabled).toBe(false);
    });
    fireEvent.change(screen.getByLabelText('Email'), {
      target: { value: 'enrollee@acme.test' },
    });
    fireEvent.change(screen.getByLabelText('Password'), {
      target: { value: 'correct-horse-battery' },
    });
    fireEvent.click(screen.getByLabelText('Remember me'));
    fireEvent.click(screen.getByRole('button', { name: /Sign In/ }));
    await waitFor(() =>
      expect(screen.getByText('Sign in successful!')).toBeTruthy(),
    );

    expect(sessionPostBodies).toHaveLength(1);
    const body = sessionPostBodies[0];
    expect(Object.keys(body).sort()).toEqual([
      'refresh_token',
      'remember',
      'token',
    ]);
    expect(body['refresh_token']).toBe(refreshCredential);
    expect(body['token']).toBe(LOGIN_JWT);
    expect(body['remember']).toBe(true);
    expect(body['maxAge']).toBeUndefined();

    // The JS token cache keeps ONLY the access credential.
    expect(getCachedToken()).toBe(LOGIN_JWT);
    expect(getCachedToken()).not.toBe(refreshCredential);
  });

  it('refresh_credential_never_lands_in_js_storage', () => {
    for (const file of [
      'src/app/auth/login/page.tsx',
      'src/app/api/auth/session/route.ts',
    ]) {
      const source = readFileSync(resolve(process.cwd(), file), 'utf8');
      const code = source
        .split('\n')
        .filter((line) => !/^\s*(\*|\/\*|\*\/|\/\/)/.test(line))
        .join('\n');
      expect(code).not.toMatch(/setCachedToken\([^)]*refresh/);
      expect(code).not.toMatch(/localStorage|sessionStorage|document\.cookie/);
    }
  });
});
