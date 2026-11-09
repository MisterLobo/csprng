'use client';

import { Suspense, useEffect, useState } from 'react';
import { useRouter, useSearchParams } from 'next/navigation';
import { JourneyApiError, providerApi } from '@/lib/provider-journey/api';
import {
  AuthCard,
  AuthFooterLink,
  authPrimaryBtnClass,
  authSecondaryBtnClass,
} from '../AuthCard';

function P1Inner() {
  const router = useRouter();
  const searchParams = useSearchParams();
  const token = searchParams.get('token') ?? '';
  const [tenantName, setTenantName] = useState('');
  const [role, setRole] = useState('');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    let active = true;
    async function load() {
      setLoading(true);
      setError(null);
      try {
        const ctx = await providerApi.getInviteContext(token);
        if (!active) return;
        setTenantName(ctx.tenant_name);
        setRole(ctx.role);
      } catch (err) {
        if (!active) return;
        setError(
          err instanceof JourneyApiError
            ? err.message
            : 'Unable to load invite.',
        );
      } finally {
        if (active) setLoading(false);
      }
    }
    load();
    return () => {
      active = false;
    };
  }, [token]);

  async function onAccept() {
    setSubmitting(true);
    setError(null);
    try {
      await providerApi.acceptInvite(token);
      // URL posture (ADR-040 D7 Step 1): strip the token from the
      // address bar after redemption so it never lingers in history
      // or is re-emitted on the post-redemption navigation.
      window.history.replaceState(null, '', window.location.pathname);
      // Wizard amendment (TKT-331i): the provider-join wizard at
      // /provider/join is the single flow — this page is a caller into
      // it, never a parallel profile redirect.
      router.push('/provider/join');
    } catch {
      setError('Unable to accept invite.');
    } finally {
      setSubmitting(false);
    }
  }

  async function onDecline() {
    setSubmitting(true);
    setError(null);
    try {
      await providerApi.declineInvite(token);
      router.push('/auth/login');
    } catch {
      setError('Unable to decline invite.');
    } finally {
      setSubmitting(false);
    }
  }

  if (loading) {
    return (
      <AuthCard
        icon={<span className="h-8 w-8" />}
        title="Provider Invite"
        subtitle="Loading invite details"
      >
        <div
          role="status"
          aria-live="polite"
          className="py-8 text-center text-sm text-slate-500"
        >
          Loading
        </div>
      </AuthCard>
    );
  }

  return (
    <AuthCard
      icon={<span className="h-8 w-8" />}
      title="Provider Invite"
      subtitle="You've been invited to join an organization"
    >
      {error ? (
        <div role="alert" className="mb-4 text-sm text-red-600">
          {error}
        </div>
      ) : null}
      <div
        className="mb-4 flex items-center justify-between gap-3 rounded-xl border border-violet-200/60 bg-violet-50/80 px-4 py-3 dark:border-violet-500/30 dark:bg-violet-950/40"
        aria-label="Organization context"
      >
        <div className="text-sm font-semibold text-violet-900 dark:text-violet-100">
          {tenantName}
        </div>
        <span className="rounded-full bg-violet-100 px-2.5 py-0.5 text-[11px] font-bold uppercase tracking-wide text-violet-700 dark:bg-violet-500/20 dark:text-violet-200">
          {role}
        </span>
      </div>
      <div
        className="mb-6 rounded-xl border border-slate-200/70 bg-slate-50 px-4 py-3 text-sm text-slate-600 dark:border-slate-700 dark:bg-slate-800/60 dark:text-slate-300"
        role="note"
      >
        This invite is scoped to this organization. Accepting grants access only
        to this tenant.
      </div>
      <div className="flex flex-col gap-3">
        <button
          className={authPrimaryBtnClass}
          aria-label="Accept provider invite"
          type="button"
          disabled={submitting}
          onClick={onAccept}
        >
          Accept Invite
        </button>
        <button
          className={authSecondaryBtnClass}
          aria-label="Decline provider invite"
          type="button"
          disabled={submitting}
          onClick={onDecline}
        >
          Decline
        </button>
      </div>
      <AuthFooterLink
        prompt="Already have an account?"
        href="/auth/login"
        linkText="Sign in"
      />
    </AuthCard>
  );
}

export default function AuthProviderInviteAcceptPage() {
  return (
    <Suspense fallback={<div role="status">Loading</div>}>
      <P1Inner />
    </Suspense>
  );
}
