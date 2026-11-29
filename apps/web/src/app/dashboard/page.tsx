'use client';

import { useState, useEffect, useCallback } from 'react';
import { useRouter } from 'next/navigation';
import {
  authApi,
  fetchProtectedSession,
  JourneyApiError,
} from '@/lib/auth/api';
import { getCachedToken, setCachedToken } from '@/lib/token-store';
import { runPostJoinCeremonyAndStore } from '@/lib/auth/post-join-ceremony';
import WorkspaceSwitcher from '../../components/WorkspaceSwitcher';

function DashboardShell({
  title,
  subtitle,
  children,
}: {
  title: string;
  subtitle: string;
  children: React.ReactNode;
}) {
  return (
    <div
      role="main"
      className="min-h-screen bg-slate-100 px-5 py-10 font-sans dark:bg-slate-950 max-sm:p-0"
    >
      <div className="mx-auto w-full max-w-3xl overflow-hidden rounded-card bg-white shadow-card dark:bg-slate-900 dark:shadow-slate-950/40 max-sm:min-h-screen max-sm:rounded-none">
        <div className="bg-gradient-to-br from-brand to-brand-dark px-8 py-8 text-center text-white">
          <h1 className="mb-2 text-[28px] font-semibold">{title}</h1>
          <p className="text-[15px] opacity-90">{subtitle}</p>
        </div>
        <div className="px-8 py-8">{children}</div>
      </div>
    </div>
  );
}

export default function DashboardPage() {
  const router = useRouter();
  const [username, setUsername] = useState<string | null>(null);
  const [roles, setRoles] = useState<string[]>([]);
  const [tenantId, setTenantId] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [authenticated, setAuthenticated] = useState(false);

  const checkAuth = useCallback(async () => {
    setLoading(true);
    try {
      const token = getCachedToken();
      if (token) {
        try {
          const result = await authApi.authValidate(token);

          setUsername(result.subject);
          setRoles(result.roles);
          // The tenant id echoed by login (the JWT's tenant claim) — the
          // ceremony's AAD/kid HINT only (authority is the claim itself,
          // enforced server-side).
          setTenantId(result.tenant_id);
          setAuthenticated(true);
          return;
        } catch (err) {
          // TKT-416d: an access JWT can expire while its token is still
          // cached. On a protected 401, rehydrate through the BFF session
          // read — it triggers the single-flight rotation ONLY when the
          // BFF's expiry discriminator is present. The failed validation
          // is never replayed and no new token is written to the cache.
          if (!(err instanceof JourneyApiError) || err.status !== 401)
            throw err;
          const session = await fetchProtectedSession();
          if (session === null) throw err;
          setUsername(session.subject);
          setRoles(session.roles);
          setAuthenticated(true);
          return;
        }
      }

      // Memory cache is empty (e.g. hard refresh wipes the TKT-070
      // in-memory token, and JS cannot read the HttpOnly cookie). Rehydrate
      // through the BFF session read, which triggers the expiry-only
      // rotation and echoes no token (TKT-115 / TKT-416d).
      const session = await fetchProtectedSession();
      if (session === null) {
        setAuthenticated(false);
        setError('Session expired or invalid. Please sign in again.');
        return;
      }
      setUsername(session.subject);
      setRoles(session.roles);
      setAuthenticated(true);
    } catch {
      setAuthenticated(false);
      setError('Session expired or invalid. Please sign in again.');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    checkAuth();
  }, [checkAuth]);

  // TKT-125l: the C-side CRK ceremony + wrapped-key store run ONCE, on
  // this first authenticated surface, after the login JWT is validated.
  //
  // This is the login-success target every enrollee reaches, and it is the
  // first point where all three preconditions coincide: the staged export
  // key (staged at registration finish, in memory only), the login JWT
  // (bearer + `user_id` = `LoginFinishResponse.subject`), and an empty
  // FetchBundle (no wrapped blobs yet — the helper read-before-writes).
  //
  // Best-effort BY CONSTRUCTION: every failure is swallowed inside the
  // helper, so the write is never awaited into the render path, never
  // blocks rendering, and never breaks this page. A hard refresh wipes the
  // in-memory token (TKT-070), the rehydrated session route exposes no
  // token and no tenant id, and nothing is staged — so the trigger simply
  // does not fire and the store stays deferred.
  useEffect(() => {
    if (!authenticated) return;
    const token = getCachedToken();
    if (!token || !username || !tenantId) return;
    void runPostJoinCeremonyAndStore({
      token,
      subject: username,
      tenantId,
    });
  }, [authenticated, username, tenantId]);

  const handleSignOut = useCallback(async () => {
    try {
      await authApi.authLogout();
    } catch {
      // Best-effort logout
    } finally {
      setCachedToken(null);
      // HttpOnly session cookie can only be cleared server-side (TKT-112).
      try {
        await fetch('/api/auth/session', { method: 'DELETE' });
      } catch {
        // Best-effort logout
      }
      router.push('/auth/login');
    }
  }, [router]);

  if (loading) {
    return (
      <DashboardShell title="Dashboard" subtitle="Loading…">
        <p>Verifying authentication…</p>
      </DashboardShell>
    );
  }

  if (!authenticated || error) {
    return (
      <DashboardShell title="Dashboard" subtitle="Authentication required">
        <div
          className="mb-4 block rounded-input border border-rose-200 bg-rose-50 px-4 py-3 text-rose-600 dark:border-rose-500/40 dark:bg-rose-950/60 dark:text-rose-300"
          role="alert"
          aria-live="polite"
        >
          {error || 'You are not authenticated. Please sign in.'}
        </div>
        <button
          type="button"
          onClick={() => router.push('/auth/login')}
          className="block w-full rounded-btn bg-gradient-to-br from-brand to-brand-dark px-5 py-3 text-center text-sm font-semibold text-white transition-opacity hover:opacity-95 focus-visible:outline-2"
        >
          Sign In
        </button>
      </DashboardShell>
    );
  }

  return (
    <DashboardShell
      title="Dashboard"
      subtitle="Protected workspace — authenticated via OPAQUE PAKE"
    >
      <div
        className="mb-6 flex items-center gap-3 rounded-xl bg-gradient-to-br from-brand to-brand-dark px-5 py-4 text-white"
        aria-label="Protected route status"
        role="region"
      >
        <span aria-hidden="true">🔒</span>
        <div>
          <strong className="text-base">Protected Route Active</strong>
          <br />
          <span className="text-[13px] opacity-95">
            JWT validated via Gateway `/api/v1/auth/validate`. Signed in as{' '}
            {username}.
          </span>
        </div>
      </div>

      <h2 className="mb-4 border-b-2 border-slate-100 pb-2 text-lg font-semibold text-slate-800 dark:border-slate-800 dark:text-slate-100">
        Tenant Workspace
      </h2>
      <div
        className="mb-8 grid grid-cols-[repeat(auto-fit,minmax(200px,1fr))] gap-4 max-sm:grid-cols-1"
        aria-label="Workspace information"
      >
        <div
          className="rounded-xl border border-slate-100 bg-slate-50 px-5 py-5 dark:border-slate-800 dark:bg-slate-800/60"
          aria-label="User identity"
        >
          <h3 className="mb-2 text-sm font-semibold text-brand">Username</h3>
          <p className="text-[13px] leading-relaxed text-slate-600 dark:text-slate-300">
            {username}
          </p>
        </div>
        <div
          className="rounded-xl border border-slate-100 bg-slate-50 px-5 py-5 dark:border-slate-800 dark:bg-slate-800/60"
          aria-label="User roles"
        >
          <h3 className="mb-2 text-sm font-semibold text-brand">Roles</h3>
          <p className="text-[13px] leading-relaxed text-slate-600 dark:text-slate-300">
            {roles.join(', ') || 'No roles assigned'}
          </p>
        </div>
        <div
          className="rounded-xl border border-slate-100 bg-slate-50 px-5 py-5 dark:border-slate-800 dark:bg-slate-800/60"
          aria-label="Auth source"
        >
          <h3 className="mb-2 text-sm font-semibold text-brand">Auth Source</h3>
          <p className="text-[13px] leading-relaxed text-slate-600 dark:text-slate-300">
            WASM OPAQUE → Gateway proxy → Core JWT
          </p>
        </div>
      </div>

      <div
        className="flex flex-wrap items-center justify-between gap-3 max-sm:flex-col max-sm:items-stretch"
        aria-label="Dashboard actions"
      >
        <a
          href="/"
          className="inline-block rounded-btn bg-gradient-to-br from-brand to-brand-dark px-5 py-3 text-sm font-semibold text-white no-underline max-sm:w-full max-sm:text-center"
          aria-label="Back to homepage"
        >
          Back to Home
        </a>
        <button
          type="button"
          onClick={handleSignOut}
          className="inline-block rounded-btn border border-brand bg-white px-5 py-3 text-sm font-semibold text-brand transition-colors hover:bg-violet-50 dark:border-violet-400 dark:bg-slate-900 dark:text-violet-300 dark:hover:bg-slate-800 max-sm:w-full max-sm:text-center"
          aria-label="Sign out"
        >
          Sign Out
        </button>
      </div>

      <div
        className="mt-6 border-t border-slate-100 pt-6 dark:border-slate-800"
        aria-label="Workspace switcher"
      >
        <p className="mb-2 text-xs text-slate-500 dark:text-slate-400">
          Switch workspace (multi-tenant)
        </p>
        <WorkspaceSwitcher />
      </div>
    </DashboardShell>
  );
}
