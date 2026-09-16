'use client';
import { Building2 } from 'lucide-react';
import {
  AuthCard,
  authPrimaryBtnClass,
  authSecondaryBtnClass,
} from '../AuthCard';

export default function AuthSSOLoginPage() {
  return (
    <AuthCard
      icon={<Building2 className="h-8 w-8 text-white" />}
      title="Enterprise Login"
      subtitle="Sign in with your organization's identity provider"
    >
      <div
        className="mb-4 rounded-xl border border-violet-200/60 bg-violet-50/80 px-4 py-3 dark:border-violet-500/30 dark:bg-violet-950/40"
        aria-label="Tenant context"
      >
        <div className="text-sm font-semibold text-violet-900 dark:text-violet-100">
          Enterprise Tenant
        </div>
      </div>
      <div
        className="mb-6 rounded-xl border border-slate-200/70 bg-slate-50 px-4 py-3 text-sm text-slate-600 dark:border-slate-700 dark:bg-slate-800/60 dark:text-slate-300"
        role="note"
      >
        You will be redirected to your organization&apos;s identity provider for
        authentication.
      </div>
      <a
        href="#"
        className={authPrimaryBtnClass}
        aria-label="Continue with Enterprise SSO"
      >
        Continue with Enterprise SSO
      </a>
      <div
        className="my-6 flex items-center gap-4"
        role="separator"
        aria-hidden="true"
      >
        <span className="h-px flex-1 bg-slate-200 dark:bg-slate-700" />
        <span className="text-xs uppercase text-slate-500 dark:text-slate-400">
          or
        </span>
        <span className="h-px flex-1 bg-slate-200 dark:bg-slate-700" />
      </div>
      <a
        href="/auth/login"
        className={authSecondaryBtnClass}
        aria-label="Use standard login instead"
      >
        Standard Login
      </a>
    </AuthCard>
  );
}
