'use client';
import { MailPlus } from 'lucide-react';
import {
  AuthCard,
  AuthFooterLink,
  authPrimaryBtnClass,
  authSecondaryBtnClass,
} from '../AuthCard';

export default function AuthProviderInviteAcceptPage() {
  return (
    <AuthCard
      icon={<MailPlus className="h-8 w-8 text-white" />}
      title="Provider Invite"
      subtitle="You've been invited to join a tenant"
    >
      <div
        className="mb-4 flex items-center justify-between gap-3 rounded-xl border border-violet-200/60 bg-violet-50/80 px-4 py-3 dark:border-violet-500/30 dark:bg-violet-950/40"
        aria-label="Organization context"
      >
        <div className="text-sm font-semibold text-violet-900 dark:text-violet-100">
          Acme Corp
        </div>
        <span className="rounded-full bg-violet-100 px-2.5 py-0.5 text-[11px] font-bold uppercase tracking-wide text-violet-700 dark:bg-violet-500/20 dark:text-violet-200">
          Provider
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
        >
          Accept Invite
        </button>
        <button
          className={authSecondaryBtnClass}
          aria-label="Decline provider invite"
          type="button"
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
