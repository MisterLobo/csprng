/**
 * TKT-416d — sign-out clears both cookies, reaches Core via the BFF
 * revoke route, and keeps disclosure narrow (ADR-017b D5).
 *
 * Hermetic: `fetch` is a fake that records every call; no Gateway, Core
 * or browser storage is touched. The labels are the ticket's pinned case
 * names and are matched verbatim by the acceptance bars.
 */
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

import { setCachedToken } from '@/lib/token-store';

import { signOut, SIGNOUT_COPY, type SignoutResult } from './signout';

interface FetchCall {
  url: string;
  method: string;
}

function okResponse(): Response {
  return {
    ok: true,
    status: 200,
    json: async () => ({ cleared: true, revoked: true }),
  } as Response;
}

const holder = globalThis as { fetch?: typeof fetch };
let originalFetch: typeof fetch | undefined;
let calls: FetchCall[];
let revokeFails: boolean;
let deleteFails: boolean;

beforeEach(() => {
  originalFetch = holder.fetch;
  calls = [];
  revokeFails = false;
  deleteFails = false;
  setCachedToken('opaque-in-memory-jwt');
  holder.fetch = jest.fn(
    async (input: RequestInfo | URL, init?: RequestInit): Promise<Response> => {
      const url = String(input);
      const method = (init?.method ?? 'GET').toUpperCase();
      calls.push({ url, method });
      if (url === '/api/auth/revoke' && method === 'POST') {
        if (revokeFails) throw new Error('upstream refused');
        return okResponse();
      }
      if (url === '/api/auth/session' && method === 'DELETE') {
        if (deleteFails) throw new Error('upstream refused');
        return okResponse();
      }
      throw new Error(`unexpected fetch: ${method} ${url}`);
    },
  ) as unknown as typeof fetch;
});

afterEach(() => {
  if (originalFetch === undefined) {
    delete holder.fetch;
  } else {
    holder.fetch = originalFetch;
  }
  setCachedToken(null);
});

describe('sign-out (TKT-416d)', () => {
  it('signout_clears_both_and_revokes', async () => {
    const result = await signOut();
    const expected: SignoutResult = { signedOut: true };
    expect(result).toEqual(expected);

    // Both cookie-clear and revoke legs are reached, revoke through the
    // same-origin BFF route only — never the Gateway-only client or path.
    expect(calls).toHaveLength(2);
    expect(calls[0]).toEqual({ url: '/api/auth/revoke', method: 'POST' });
    expect(calls[1]).toEqual({ url: '/api/auth/session', method: 'DELETE' });
    expect(calls.map((call) => call.url)).not.toContain('/api/v1/auth/revoke');
  });

  it('disclosure_signed_out_only', () => {
    expect(SIGNOUT_COPY).toBe('You have been signed out.');
    expect(SIGNOUT_COPY).not.toMatch(/safe|device|account|access/i);

    const source = readFileSync(resolve(__dirname, 'signout.ts'), 'utf8');
    expect(source).toContain('/api/auth/revoke');
    expect(source).toContain('SIGNOUT_COPY');
    expect(source).not.toMatch(/authRevoke|\/api\/v1\/auth\/revoke/);
  });

  it('generic_outcome_when_a_leg_fails', async () => {
    revokeFails = true;
    deleteFails = true;

    const result = await signOut();

    expect(result).toEqual({ signedOut: true });
    expect(calls).toHaveLength(2);
  });
});
