'use client';

/**
 * TKT-308 — Tenant-local audience picker entry (`/start`).
 *
 * The picker renders only after Host/tenant resolution: the tenant
 * identity comes from the request Host (`window.location.hostname`),
 * never from a client-supplied param, and the page returns before
 * rendering anything while the tenant is unresolved
 * (`if (!tenant) return null;`). This surface also carries the
 * signed-out / signed-in header variants from `GET
 * /api/auth/session` — the same endpoint `NavMenu` reads.
 */

import { useEffect, useState } from 'react';
import Link from 'next/link';

import { TenantPicker } from './tenant-picker';

interface SessionState {
  authenticated: boolean;
  subject: string | null;
  roles: string[];
}

const SIGNED_OUT: SessionState = {
  authenticated: false,
  subject: null,
  roles: [],
};

/** Signed-in console target per the mockup's per-audience mapping. */
function consoleTarget(roles: readonly string[]): {
  href: string;
  label: string;
  who: string;
} {
  if (roles.includes('b2.org_admin') || roles.includes('org_admin')) {
    return {
      href: '/dashboard',
      label: 'Open workspace',
      who: 'Organization admin',
    };
  }
  if (roles.includes('c.provider')) {
    return {
      href: '/provider/availability',
      label: 'Go to Dashboard',
      who: 'Provider',
    };
  }
  return { href: '/', label: 'Find Providers', who: 'Client' };
}

export default function StartPage() {
  // Host-resolved tenant — null until the Host is read client-side.
  const [tenant, setTenant] = useState<string | null>(null);
  const [session, setSession] = useState<SessionState>(SIGNED_OUT);

  useEffect(() => {
    setTenant(window.location.hostname);
  }, []);

  useEffect(() => {
    let cancelled = false;

    async function loadSession() {
      try {
        const res = await fetch('/api/auth/session', { method: 'GET' });
        if (!res.ok) return;
        const body = (await res.json()) as {
          authenticated?: unknown;
          subject?: unknown;
          roles?: unknown;
        };
        if (cancelled || body?.authenticated !== true) return;
        setSession({
          authenticated: true,
          subject: typeof body.subject === 'string' ? body.subject : null,
          roles: Array.isArray(body.roles)
            ? body.roles.filter((r): r is string => typeof r === 'string')
            : [],
        });
      } catch {
        // Best-effort: stay on the signed-out header variant.
      }
    }

    void loadSession();
    return () => {
      cancelled = true;
    };
  }, []);

  if (!tenant) return null;

  const consoleLink = consoleTarget(session.roles);

  return (
    <div className="min-h-screen bg-slate-100 dark:bg-slate-950">
      <header className="flex items-center justify-between gap-4 border-b border-slate-200 bg-white px-4 py-4 dark:border-slate-800 dark:bg-slate-950 sm:px-6">
        <Link
          href="/"
          className="text-xl font-bold tracking-tight text-slate-900 dark:text-white"
          aria-label="CSPRNG home"
        >
          csprng
          <span className="bg-gradient-to-r from-brand to-brand-dark bg-clip-text text-transparent">
            .
          </span>
        </Link>
        {session.authenticated ? (
          <nav aria-label="Account" className="flex items-center gap-3 text-sm">
            <span className="text-slate-600 dark:text-slate-300">
              Signed in as <strong>{consoleLink.who}</strong>
            </span>
            <Link
              href={consoleLink.href}
              className="rounded-lg bg-gradient-to-r from-brand to-brand-dark px-4 py-2 font-semibold text-white"
            >
              {consoleLink.label}
            </Link>
          </nav>
        ) : (
          <nav aria-label="Account" className="flex items-center gap-3 text-sm">
            <Link
              href="/auth/login"
              className="font-medium text-slate-600 hover:text-slate-900 dark:text-slate-300 dark:hover:text-white"
            >
              Sign in
            </Link>
            <a
              href="#get-started"
              className="rounded-lg bg-gradient-to-r from-brand to-brand-dark px-4 py-2 font-semibold text-white"
            >
              Get Started
            </a>
          </nav>
        )}
      </header>

      <main id="main">
        <div
          id="get-started"
          className="bg-gradient-to-br from-brand to-brand-dark py-12"
        >
          <TenantPicker />
        </div>
      </main>

      <footer className="bg-slate-900 px-6 py-10 text-center text-white dark:bg-slate-950">
        <p className="text-sm text-slate-400">
          © 2026 CSPRNG. All rights reserved.
        </p>
      </footer>
    </div>
  );
}
