'use client';

/**
 * TKT-308 — Tenant-local audience picker (`/start`).
 *
 * Three segments — Consumer, Provider, Org — with exactly one
 * `aria-pressed="true"` at a time (default: Consumer). Switching the
 * segment swaps the visible per-audience card and its CTAs:
 *
 *   Consumer: Find a Provider (`/`), Sign Up (`/auth/register`)
 *   Provider: Become a Provider (`/provider/join`),
 *             Accept invitation (`/auth/provider-invite-accept`)
 *   Org:      Start Free Trial (`/onboarding/organization`),
 *             Book a Demo (sales placeholder, `href="#"`)
 *
 * The tenant arrives from Host/tenant resolution in the parent
 * (`./page`), never from a client param; this component receives no
 * tenant and reads none.
 */

import { useState } from 'react';
import Link from 'next/link';

const SEGMENTS = ['Consumer', 'Provider', 'Org'] as const;

export function TenantPicker() {
  const [segment, setSegment] = useState('Consumer');

  return (
    <section
      aria-labelledby="picker-h"
      className="mx-auto max-w-[1020px] px-6 pb-16"
    >
      <h1
        id="picker-h"
        className="text-center text-3xl font-bold tracking-tight text-white md:text-[2.5rem]"
      >
        One front door. Three ways in.
      </h1>
      <p className="mx-auto mt-3 max-w-[640px] text-center text-base leading-relaxed text-white/90">
        Run your organization, offer your expertise, or book a session — pick
        the path that fits you and we will route you to the right journey.
      </p>

      <div
        role="group"
        aria-label="Choose your audience"
        className="mt-8 flex flex-col justify-center gap-2 min-[641px]:flex-row min-[641px]:flex-wrap"
      >
        {SEGMENTS.map((name) => {
          const active = segment === name;
          return (
            <button
              key={name}
              type="button"
              aria-pressed={active}
              onClick={() => setSegment(name)}
              className={
                active
                  ? 'rounded-full border-2 border-white bg-white px-6 py-2.5 text-sm font-semibold text-brand-dark'
                  : 'rounded-full border-2 border-white/50 bg-white/15 px-6 py-2.5 text-sm font-semibold text-white'
              }
            >
              {name}
            </button>
          );
        })}
      </div>

      {segment === 'Consumer' && (
        <div className="mt-10">
          <div className="mb-7 text-center">
            <span className="mb-2.5 inline-block rounded-full bg-indigo-50 px-2.5 py-1 text-[11px] font-bold uppercase tracking-wide text-brand-dark dark:bg-slate-800 dark:text-violet-300">
              Client · no invite needed
            </span>
            <h2 className="text-[22px] font-semibold text-white">
              For Clients
            </h2>
            <p className="mx-auto mt-2 max-w-[620px] text-sm leading-relaxed text-white/85">
              Browse first with no account, or create one to book.
              Discovery-first keeps the door open; signup-first unlocks booking.
            </p>
          </div>
          <div className="grid grid-cols-1 gap-6 min-[641px]:grid-cols-2">
            <article className="rounded-2xl border-2 border-slate-200 bg-white p-8 text-center dark:border-slate-800 dark:bg-slate-900">
              <div
                className="mx-auto mb-4 flex h-14 w-14 items-center justify-center rounded-2xl bg-gradient-to-br from-brand to-brand-dark text-2xl"
                aria-hidden="true"
              >
                🔍
              </div>
              <h3 className="text-lg font-semibold text-slate-800 dark:text-slate-100">
                Browse First
              </h3>
              <p className="mb-5 mt-2 text-sm leading-relaxed text-slate-500 dark:text-slate-400">
                Explore verified providers, compare ratings and availability —
                no account required.
              </p>
              <Link
                href="/"
                className="inline-block rounded-lg border-2 border-brand px-6 py-3 text-sm font-semibold text-brand dark:text-violet-300"
              >
                Find a Provider
              </Link>
            </article>
            <article className="rounded-2xl border-2 border-slate-200 bg-white p-8 text-center dark:border-slate-800 dark:bg-slate-900">
              <div
                className="mx-auto mb-4 flex h-14 w-14 items-center justify-center rounded-2xl bg-gradient-to-br from-brand to-brand-dark text-2xl"
                aria-hidden="true"
              >
                👤
              </div>
              <h3 className="text-lg font-semibold text-slate-800 dark:text-slate-100">
                Create Account
              </h3>
              <p className="mb-5 mt-2 text-sm leading-relaxed text-slate-500 dark:text-slate-400">
                Ready to book? Sign up with Google or email, then jump straight
                into discovery.
              </p>
              <Link
                href="/auth/register"
                className="inline-block rounded-lg bg-gradient-to-br from-brand to-brand-dark px-6 py-3 text-sm font-semibold text-white"
              >
                Sign Up
              </Link>
            </article>
          </div>
        </div>
      )}

      {segment === 'Provider' && (
        <div className="mt-10">
          <div className="mb-7 text-center">
            <span className="mb-2.5 inline-block rounded-full bg-indigo-50 px-2.5 py-1 text-[11px] font-bold uppercase tracking-wide text-brand-dark dark:bg-slate-800 dark:text-violet-300">
              Provider · invite-only
            </span>
            <h2 className="text-[22px] font-semibold text-white">
              For Providers
            </h2>
            <p className="mx-auto mt-2 max-w-[620px] text-sm leading-relaxed text-white/85">
              Providers join by invitation from their organization — open signup
              is turned off by design (each organization’s data stays separate).
              Choose your provider type to see the right setup path.
            </p>
          </div>
          <div className="grid grid-cols-1 gap-6 min-[641px]:grid-cols-2">
            <article className="rounded-2xl border-2 border-slate-200 bg-white p-8 text-center dark:border-slate-800 dark:bg-slate-900">
              <div
                className="mx-auto mb-4 flex h-14 w-14 items-center justify-center rounded-2xl bg-gradient-to-br from-brand to-brand-dark text-2xl"
                aria-hidden="true"
              >
                🏫
              </div>
              <h3 className="text-lg font-semibold text-slate-800 dark:text-slate-100">
                Organization Provider
              </h3>
              <p className="mb-5 mt-2 text-sm leading-relaxed text-slate-500 dark:text-slate-400">
                Manage multiple tutors under one brand — team invites, central
                billing, brand profile.
              </p>
              <Link
                href="/provider/join"
                className="inline-block rounded-lg bg-gradient-to-br from-brand to-brand-dark px-6 py-3 text-sm font-semibold text-white"
              >
                Become a Provider
              </Link>
            </article>
            <article className="rounded-2xl border-2 border-slate-200 bg-white p-8 text-center dark:border-slate-800 dark:bg-slate-900">
              <div
                className="mx-auto mb-4 flex h-14 w-14 items-center justify-center rounded-2xl bg-gradient-to-br from-brand to-brand-dark text-2xl"
                aria-hidden="true"
              >
                🎓
              </div>
              <h3 className="text-lg font-semibold text-slate-800 dark:text-slate-100">
                Independent Provider
              </h3>
              <p className="mb-5 mt-2 text-sm leading-relaxed text-slate-500 dark:text-slate-400">
                Solo tutor or practitioner — personal profile, direct bookings,
                your own availability blocks.
              </p>
              <Link
                href="/provider/join"
                className="inline-block rounded-lg bg-gradient-to-br from-brand to-brand-dark px-6 py-3 text-sm font-semibold text-white"
              >
                Become a Provider
              </Link>
            </article>
          </div>
          <div className="mt-6 rounded-lg border-l-4 border-amber-400 bg-amber-50 px-5 py-4 text-left dark:bg-slate-900">
            <strong className="text-[13px] text-amber-800 dark:text-amber-300">
              Have an invite link from an organization admin?
            </strong>
            <p className="mt-1 text-[13px] leading-relaxed text-amber-900 dark:text-amber-100">
              Skip the type picker — your invite already knows your organization
              and role.{' '}
              <Link
                href="/auth/provider-invite-accept"
                className="font-semibold text-amber-800 underline dark:text-amber-300"
              >
                Accept invitation
              </Link>
            </p>
          </div>
        </div>
      )}

      {segment === 'Org' && (
        <div className="mt-10">
          <div className="mb-7 text-center">
            <span className="mb-2.5 inline-block rounded-full bg-indigo-50 px-2.5 py-1 text-[11px] font-bold uppercase tracking-wide text-brand-dark dark:bg-slate-800 dark:text-violet-300">
              Organization admin
            </span>
            <h2 className="text-[22px] font-semibold text-white">
              For Organizations
            </h2>
            <p className="mx-auto mt-2 max-w-[620px] text-sm leading-relaxed text-white/85">
              Two ways to bring CSPRNG to your team or school. We set up your
              space first (automatic, behind the scenes) — then you configure
              your organization with the guided 4-step wizard.
            </p>
          </div>
          <div className="grid grid-cols-1 gap-6 min-[641px]:grid-cols-2">
            <article className="rounded-2xl border-2 border-emerald-500 bg-white p-8 text-center dark:bg-slate-900">
              <div
                className="mx-auto mb-4 flex h-14 w-14 items-center justify-center rounded-2xl bg-gradient-to-br from-brand to-brand-dark text-2xl"
                aria-hidden="true"
              >
                🚀
              </div>
              <h3 className="text-lg font-semibold text-slate-800 dark:text-slate-100">
                SMB / Self-Service
              </h3>
              <p className="mb-5 mt-2 text-sm leading-relaxed text-slate-500 dark:text-slate-400">
                Ready to get started? Setup takes a moment behind the scenes,
                then you configure your organization with our guided 4-step
                wizard.
              </p>
              <Link
                href="/onboarding/organization"
                className="inline-block rounded-lg bg-gradient-to-br from-emerald-500 to-emerald-600 px-6 py-3 text-sm font-semibold text-white"
              >
                Start Free Trial
              </Link>
            </article>
            <article className="rounded-2xl border-2 border-slate-200 bg-white p-8 text-center dark:border-slate-800 dark:bg-slate-900">
              <div
                className="mx-auto mb-4 flex h-14 w-14 items-center justify-center rounded-2xl bg-gradient-to-br from-brand to-brand-dark text-2xl"
                aria-hidden="true"
              >
                🏢
              </div>
              <h3 className="text-lg font-semibold text-slate-800 dark:text-slate-100">
                Enterprise
              </h3>
              <p className="mb-5 mt-2 text-sm leading-relaxed text-slate-500 dark:text-slate-400">
                Need a tailored solution? A sales visit sets this up for you —
                sales provisioned, then you configure your organization with the
                same guided wizard.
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
        </div>
      )}
    </section>
  );
}
