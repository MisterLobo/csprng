'use client';

/**
 * TKT-308 — `/choose` acquisition CTA block (platform surface).
 *
 * Acquisition CTAs only, per the ticket's acquisition-only contract:
 * Find a Provider, Become a Provider, Start Free Trial, Book a Demo.
 * There is no audience picker and no audience-bearing enrollment CTA
 * here — Sign Up and Accept invitation live on the tenant-local
 * `/start` picker, where the entry resolves `Audience` from the
 * tenant channel and invite token.
 *
 * The header below renders the two header states pinned by the
 * ticket (signed-out / signed-in) from `GET /api/auth/session` —
 * the same endpoint `NavMenu` and the dashboard page read.
 * The endpoint returns session state only (`authenticated` /
 * `subject` / `roles`); no token is ever read client-side.
 */

import { useEffect, useState } from 'react';
import Link from 'next/link';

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

export function AcquisitionCtas() {
  const [session, setSession] = useState<SessionState>(SIGNED_OUT);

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

  const consoleLink = consoleTarget(session.roles);

  return (
    <>
      {/* Header — signed-out vs signed-in variants (mockup header states). */}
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

      {/* Acquisition CTAs — hero + CTA cards from the marketing landing. */}
      <main id="main">
        <section
          id="get-started"
          aria-labelledby="choose-h"
          className="mx-auto max-w-[1100px] px-6 py-16"
        >
          <h1
            id="choose-h"
            className="text-center text-3xl font-bold tracking-tight text-slate-900 dark:text-white md:text-[2.5rem]"
          >
            Book sessions with top providers
          </h1>
          <p className="mx-auto mt-3 max-w-[600px] text-center text-base leading-relaxed text-slate-600 dark:text-slate-300">
            Connect with verified tutors, coaches, and experts. Schedule
            sessions, collaborate securely, and achieve your goals.
          </p>

          <h2 className="mt-14 text-center text-2xl font-semibold text-slate-800 dark:text-slate-100">
            Choose Your Path
          </h2>

          <div className="mt-8 grid grid-cols-1 gap-6 min-[641px]:grid-cols-2 min-[901px]:grid-cols-4">
            <article className="rounded-2xl bg-white p-8 text-center shadow-sm dark:bg-slate-900">
              <div
                className="mx-auto mb-5 flex h-16 w-16 items-center justify-center rounded-2xl bg-gradient-to-br from-brand to-brand-dark text-2xl"
                aria-hidden="true"
              >
                👤
              </div>
              <h3 className="text-lg font-semibold text-slate-800 dark:text-slate-100">
                Find a Provider
              </h3>
              <p className="mb-5 mt-2 text-sm leading-relaxed text-slate-500 dark:text-slate-400">
                Browse verified providers, read reviews, and book sessions that
                fit your schedule.
              </p>
              <Link
                href="/"
                className="inline-block rounded-lg bg-gradient-to-br from-brand to-brand-dark px-6 py-3 text-sm font-semibold text-white"
              >
                Find a Provider
              </Link>
            </article>

            <article className="rounded-2xl bg-white p-8 text-center shadow-sm dark:bg-slate-900">
              <div
                className="mx-auto mb-5 flex h-16 w-16 items-center justify-center rounded-2xl bg-gradient-to-br from-brand to-brand-dark text-2xl"
                aria-hidden="true"
              >
                💼
              </div>
              <h3 className="text-lg font-semibold text-slate-800 dark:text-slate-100">
                Become a Provider
              </h3>
              <p className="mb-5 mt-2 text-sm leading-relaxed text-slate-500 dark:text-slate-400">
                Share your expertise, set your own schedule, and grow your
                client base.
              </p>
              <Link
                href="/provider/join"
                className="inline-block rounded-lg bg-gradient-to-br from-brand to-brand-dark px-6 py-3 text-sm font-semibold text-white"
              >
                Become a Provider
              </Link>
            </article>

            <article className="rounded-2xl bg-white p-8 text-center shadow-sm dark:bg-slate-900">
              <div
                className="mx-auto mb-5 flex h-16 w-16 items-center justify-center rounded-2xl bg-gradient-to-br from-brand to-brand-dark text-2xl"
                aria-hidden="true"
              >
                🚀
              </div>
              <h3 className="text-lg font-semibold text-slate-800 dark:text-slate-100">
                For Organizations
              </h3>
              <p className="mb-5 mt-2 text-sm leading-relaxed text-slate-500 dark:text-slate-400">
                Ready to get started? Provisioning takes a moment, then you
                configure your org with our guided 4-step wizard.
              </p>
              <Link
                href="/onboarding/organization"
                className="inline-block rounded-lg bg-gradient-to-br from-emerald-500 to-emerald-600 px-6 py-3 text-sm font-semibold text-white"
              >
                Start Free Trial
              </Link>
            </article>

            <article className="rounded-2xl bg-white p-8 text-center shadow-sm dark:bg-slate-900">
              <div
                className="mx-auto mb-5 flex h-16 w-16 items-center justify-center rounded-2xl bg-gradient-to-br from-brand to-brand-dark text-2xl"
                aria-hidden="true"
              >
                🏢
              </div>
              <h3 className="text-lg font-semibold text-slate-800 dark:text-slate-100">
                Enterprise
              </h3>
              <p className="mb-5 mt-2 text-sm leading-relaxed text-slate-500 dark:text-slate-400">
                Need a tailored solution for your organization? A sales visit
                sets this up for you — sales provisioned, then you configure
                your org with the same guided wizard.
              </p>
              <a
                href="#"
                data-placeholder="t1-sales-demo"
                className="inline-block rounded-lg border-2 border-brand px-6 py-3 text-sm font-semibold text-brand dark:text-violet-300"
              >
                Book a Demo
              </a>
            </article>
          </div>
        </section>
      </main>
    </>
  );
}
