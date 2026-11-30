'use client';
import { useEffect, useState } from 'react';

/**
 * Render children only after hydration on the client, returning null on the
 * server. Useful as a guard around client-heavy surfaces that should never
 * produce a hydration mismatch; the whole subtree commits client-only.
 */
export function ClientOnly({ children }: { children: React.ReactNode }) {
  const [mounted, setMounted] = useState(false);
  useEffect(() => setMounted(true), []);
  if (!mounted) return null;
  return children;
}
