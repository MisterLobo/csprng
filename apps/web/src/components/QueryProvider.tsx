'use client';

import { QueryClientProvider } from '@tanstack/react-query';
import { useState, type ReactNode } from 'react';
import { makeQueryClient } from '@/lib/query/query-client';

// One stable browser client. Never a server global: on the server we always
// mint a fresh client per request (see getQueryClient).
let browserQueryClient: ReturnType<typeof makeQueryClient> | undefined;

function getQueryClient() {
  if (typeof window === 'undefined') {
    return makeQueryClient();
  }
  if (!browserQueryClient) {
    browserQueryClient = makeQueryClient();
  }
  return browserQueryClient;
}

export function QueryProvider({ children }: { children: ReactNode }) {
  const [client] = useState(() => getQueryClient());
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

// Test-only escape hatch: drop the cached browser client (used by logout/context
// cleanup tests). Not for production use.
export function resetBrowserQueryClient() {
  browserQueryClient = undefined;
}
