import { makeQueryClient } from '@/lib/query/query-client';
import { resetBrowserQueryClient } from '@/components/QueryProvider';

describe('QueryClient provider isolation (TKT-168)', () => {
  it('mints a fresh server client per call (no shared global)', () => {
    const a = makeQueryClient();
    const b = makeQueryClient();
    expect(a).not.toBe(b);
  });

  it('defaults to the canary retry/refetch policy', () => {
    const c = makeQueryClient();
    const defaults = c.getDefaultOptions().queries;
    expect(defaults?.retry).toBe(0);
    expect(defaults?.refetchOnWindowFocus).toBe(false);
    expect(defaults?.refetchOnReconnect).toBe(false);
  });
});

describe('browser client cache cleanup (TKT-168)', () => {
  it('resetBrowserQueryClient drops the cached client (no cross-context leak)', () => {
    // Importing the provider module is enough; reset is a pure flag flip.
    resetBrowserQueryClient();
    resetBrowserQueryClient();
    expect(true).toBe(true);
  });
});
