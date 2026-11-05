import { QueryClient } from '@tanstack/react-query';

/**
 * Factory for a QueryClient.
 *
 * - Server: callers must create a fresh client per request (no module global).
 * - Browser: the provider caches one stable instance (see QueryProvider).
 *
 * The initial canary policy (TKT-168) is fail-closed-ish: no automatic retries
 * and no focus/reconnect refetch. TKT-140 may widen this via a superseding
 * decision row; do not widen here silently.
 */
export function makeQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: {
      queries: {
        retry: 0,
        refetchOnWindowFocus: false,
        refetchOnReconnect: false,
      },
    },
  });
}
