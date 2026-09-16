import type { ReactNode } from 'react';

/**
 * Shared auth chrome (TKT-116): Tailwind utilities + centralized tokens.
 * Unifies the secondary auth pages (forgot-password, reset-password,
 * sso-login, provider-invite-accept) onto the login/register card look —
 * no new visual language. Copy per page is unchanged.
 */
export function AuthCard({
  icon,
  title,
  subtitle,
  children,
}: {
  icon: ReactNode;
  title: string;
  subtitle: string;
  children: ReactNode;
}) {
  return (
    <main className="flex min-h-screen items-center justify-center bg-gradient-to-br from-violet-50 via-slate-50 to-violet-100 px-4 py-12 dark:from-violet-950 dark:via-slate-950 dark:to-violet-950 sm:px-6 lg:px-8">
      <div className="relative w-full max-w-md overflow-hidden rounded-3xl border border-white/20 bg-white/80 p-8 shadow-2xl shadow-violet-900/10 backdrop-blur-xl dark:border-slate-800/60 dark:bg-slate-900/90 dark:shadow-slate-950/20 sm:p-10">
        <div className="pointer-events-none absolute -top-20 -right-20 h-48 w-48 rounded-full bg-gradient-to-br from-brand/20 to-brand-dark/10 blur-3xl dark:from-violet-400/20 dark:to-violet-600/10" />
        <div className="relative z-10">
          <div className="mb-8 text-center">
            <div className="mb-6 inline-flex h-16 w-16 items-center justify-center rounded-2xl bg-gradient-to-br from-brand to-brand-dark shadow-lg shadow-brand/20">
              {icon}
            </div>
            <h1 className="mb-2 text-3xl font-extrabold tracking-tight text-slate-900 dark:text-slate-100">
              {title}
            </h1>
            <p className="text-base text-slate-500 dark:text-slate-400">
              {subtitle}
            </p>
          </div>
          {children}
        </div>
      </div>
    </main>
  );
}

export function AuthFooterLink({
  prompt,
  href,
  linkText,
}: {
  prompt?: string;
  href: string;
  linkText: string;
}) {
  return (
    <div className="mt-6 border-t border-slate-100 pt-6 text-center text-sm text-slate-500 dark:border-slate-800 dark:text-slate-400">
      {prompt ? <span>{prompt} </span> : null}
      <a
        href={href}
        className="font-semibold text-brand transition-colors hover:text-brand-deep hover:underline dark:text-violet-300 dark:hover:text-violet-200"
      >
        {linkText}
      </a>
    </div>
  );
}

export const authInputClass =
  'w-full rounded-xl border border-slate-200 bg-white px-4 py-3 text-sm text-slate-900 placeholder:text-slate-400 transition-all focus:border-brand focus:outline-none focus:ring-2 focus:ring-brand/20 disabled:cursor-not-allowed disabled:opacity-50 dark:border-slate-600 dark:bg-slate-800 dark:text-slate-100 dark:placeholder:text-slate-500 dark:focus:border-violet-400 dark:focus:ring-violet-500/30';

export const authLabelClass =
  'mb-1.5 block text-sm font-medium text-slate-700 dark:text-slate-200';

export const authPrimaryBtnClass =
  'block w-full rounded-xl bg-gradient-to-r from-brand to-brand-dark px-6 py-3.5 text-center text-sm font-semibold text-white shadow-lg shadow-brand/20 transition-all duration-200 hover:shadow-violet-600/30 hover:brightness-110 active:scale-[0.99] disabled:cursor-not-allowed disabled:opacity-50 disabled:hover:brightness-100';

export const authSecondaryBtnClass =
  'block w-full rounded-xl border border-violet-200 bg-white px-6 py-3.5 text-center text-sm font-semibold text-brand transition-all duration-200 hover:border-violet-300 hover:bg-violet-50 dark:border-slate-700 dark:bg-slate-800 dark:text-violet-200 dark:hover:bg-slate-700';
