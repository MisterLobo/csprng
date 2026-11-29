'use client';

import { useState, useEffect, useCallback } from 'react';
import { useRouter } from 'next/navigation';
import { authApi, fetchProtectedSession } from '@/lib/auth/api';
import { getCachedToken } from '@/lib/token-store';
import { VerificationInbox } from '@/components/verification/VerificationInbox';

// Organization-admin role codes. The internal membership-role vocabulary is
// abbreviated (docs/design/glossary.md — roles stay internal identifiers);
// this mirrors the glossary's `org_admin` / `b2.org_admin` row. The display
// label is always "Organization admin", never bare "Admin".
const ORG_ADMIN_ROLE_CODES = ['b2.org_admin', 'org_admin'] as const;

function hasOrgAdminRole(roles: readonly string[]): boolean {
  return roles.some((role) =>
    (ORG_ADMIN_ROLE_CODES as readonly string[]).includes(role),
  );
}

function VerificationShell({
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

export default function VerificationPage() {
  const router = useRouter();
  const [username, setUsername] = useState<string | null>(null);
  const [roles, setRoles] = useState<string[]>([]);
  const [tenantId, setTenantId] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [authenticated, setAuthenticated] = useState(false);
  const [actionNotice, setActionNotice] = useState<string | null>(null);

  // Same auth path as the dashboard: in-memory token → authValidate, else
  // rehydrate via GET /api/auth/session (which exposes no token and no
  // tenant id). When the tenant id is unavailable the inbox fails closed.
  const checkAuth = useCallback(async () => {
    setLoading(true);
    try {
      const token = getCachedToken();
      if (token) {
        const result = await authApi.authValidate(token);
        setUsername(result.subject);
        setRoles(result.roles);
        setTenantId(result.tenant_id);
        setAuthenticated(true);
        return;
      }
      // TKT-416d: the shared session read triggers the expiry-only,
      // single-flight rotation through the BFF and rehydrates this page.
      const session = await fetchProtectedSession();
      if (session === null) {
        setAuthenticated(false);
        setError('Session expired or invalid. Please sign in again.');
        return;
      }
      setUsername(session.subject);
      setRoles(session.roles);
      // The session endpoint deliberately exposes no tenant id; the inbox
      // fails closed on a missing organization context.
      setTenantId(null);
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

  // The verification service is not connected yet (TKT-103a landed a pure
  // Go policy core with no transport surface). Decisions cannot be
  // submitted; the handlers fail closed with a notice rather than
  // pretending to persist anything.
  const handleUnavailableAction = useCallback(() => {
    setActionNotice(
      'The verification service is not connected yet — decisions cannot be recorded.',
    );
  }, []);

  if (loading) {
    return (
      <VerificationShell title="Verification" subtitle="Loading…">
        <p>Verifying authentication…</p>
      </VerificationShell>
    );
  }

  if (!authenticated || error) {
    return (
      <VerificationShell
        title="Verification"
        subtitle="Authentication required"
      >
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
      </VerificationShell>
    );
  }

  if (!hasOrgAdminRole(roles)) {
    return (
      <VerificationShell
        title="Verification"
        subtitle="Organization admin only"
      >
        <p
          className="rounded-input border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-900 dark:border-amber-500/40 dark:bg-amber-950/40 dark:text-amber-200"
          role="status"
        >
          Organization admin only. The verification queue lists submitted
          evidence for review by your organization’s admins; ask one of them if
          you need access.
        </p>
      </VerificationShell>
    );
  }

  return (
    <VerificationShell
      title="Verification"
      subtitle="Evidence submitted for your organization’s review"
    >
      <div
        role="alert"
        aria-live="polite"
        className="mb-6 rounded-input border border-amber-300 bg-amber-50 px-4 py-3 text-sm text-amber-900 dark:border-amber-500/50 dark:bg-amber-950/50 dark:text-amber-200"
      >
        The verification service is not connected yet — TKT-103a&apos;s
        read/query and override endpoints have not landed. This screen will list
        submitted evidence once they do.
      </div>

      {actionNotice ? (
        <p
          role="status"
          className="mb-4 rounded-input border border-slate-200 bg-slate-50 px-4 py-2 text-sm text-slate-700 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-200"
        >
          {actionNotice}
        </p>
      ) : null}

      <VerificationInbox
        tenantId={tenantId}
        items={[]}
        onApprove={handleUnavailableAction}
        onReject={handleUnavailableAction}
      />

      <p className="mt-6 text-xs text-slate-500 dark:text-slate-400">
        Signed in as {username ?? 'unknown'}. Evidence shown here is declared
        metadata only; documents are never previewed on this screen.
      </p>
    </VerificationShell>
  );
}
