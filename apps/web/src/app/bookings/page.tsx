'use client';

import { useCallback, useEffect, useState } from 'react';
import Link from 'next/link';
import {
  filterBookings,
  listBookings,
  statusLabel,
  type BookingFilter,
  type BookingListEntry,
  type BookingView,
} from '@/lib/booking/list-bookings';
import { simulateBookingPayment } from '@/lib/booking/api';

const FILTERS: BookingFilter[] = ['All', 'Upcoming', 'Past', 'Cancelled'];
const VIEWS: BookingView[] = ['List', 'Week', 'Month'];

function formatDayParts(utc: string): {
  month: string;
  day: string;
  dow: string;
} {
  const date = new Date(utc);
  return {
    month: new Intl.DateTimeFormat('en-US', { month: 'short' }).format(date),
    day: String(date.getDate()),
    dow: new Intl.DateTimeFormat('en-US', { weekday: 'short' }).format(date),
  };
}

function formatTimeRange(entry: BookingListEntry): string {
  const fmt = (utc: string) =>
    new Intl.DateTimeFormat('en-US', {
      hour: 'numeric',
      minute: '2-digit',
      hour12: true,
    }).format(new Date(utc));
  return `${fmt(entry.slotStartUtc)} – ${fmt(entry.slotEndUtc)}`;
}

/**
 * Mockup chip palette (docs/design/calendar-bookings-list/index.html):
 * emerald-50/emerald-700 = mockup success-50/success-700 (#ecfdf5 /
 * #047857); amber-50/amber-700 = warning-50/warning-700 (#fffbeb /
 * #b45309); red-50/red-600 = danger-50/danger-600 (#fef2f2 / #dc2626).
 * All six shades already exist in the web palette (precedent:
 * apps/web/src/app/auth/login/page.tsx). Pending is amber per the
 * mockup (the prior violet chip was wrong). Dark-mode variants follow
 * the app's class-based theme mechanism (next-themes `.dark` +
 * Tailwind `dark:` overrides, same slate/chip pattern as NavMenu /
 * VerificationInbox / dashboard) — TKT-307.
 */
const STATUS_STYLES: Record<string, string> = {
  Confirmed:
    'bg-emerald-50 text-emerald-700 dark:bg-emerald-950/60 dark:text-emerald-300',
  Pending:
    'bg-amber-50 text-amber-700 dark:bg-violet-950/60 dark:text-violet-200',
  Cancelled: 'bg-red-50 text-red-600 dark:bg-rose-950/60 dark:text-rose-300',
};

/**
 * Card left-accent border per the mockup (.booking-card.confirmed /
 * .pending / .cancelled): emerald-600 (#059669), amber-700 (#b45309),
 * red-600 (#dc2626). Cancelled also dims to 0.75 opacity (mockup).
 */
const STATUS_ACCENT: Record<string, string> = {
  Confirmed: 'border-l-4 border-l-emerald-600',
  Pending: 'border-l-4 border-l-amber-700',
  Cancelled: 'border-l-4 border-l-red-600 opacity-75',
};

/** 40px gradient avatar initials derived from the provider name (mockup .avatar). */
function providerInitials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean);
  const first = parts[0] ?? '';
  const second = parts[1] ?? '';
  return `${first.charAt(0)}${second.charAt(0)}`.toUpperCase() || '?';
}

/** Full month grid (placeholder layout, no calendar engine — TKT-307). */
function CalendarGrid({ entries }: { entries: BookingListEntry[] }) {
  const now = new Date();
  const year = now.getFullYear();
  const month = now.getMonth();
  const firstDay = new Date(year, month, 1).getDay();
  const daysInMonth = new Date(year, month + 1, 0).getDate();
  const bookedDays = new Set(
    entries.map((e) => new Date(e.slotStartUtc).getDate()),
  );
  const cells: (number | null)[] = [
    ...Array.from({ length: firstDay }, () => null),
    ...Array.from({ length: daysInMonth }, (_, i) => i + 1),
  ];
  return (
    <section
      aria-label="Calendar preview"
      className="mb-6 rounded-[12px] border border-border bg-surface p-4 dark:border-slate-800 dark:bg-slate-900"
    >
      <h2 className="mb-3 text-sm font-semibold">
        {new Intl.DateTimeFormat('en-US', {
          month: 'long',
          year: 'numeric',
        }).format(now)}
      </h2>
      <div className="grid grid-cols-7 gap-1.5 text-center text-xs">
        {['Su', 'Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa'].map((dow) => (
          <div
            key={dow}
            className="py-1 font-semibold text-text-muted dark:text-slate-400"
          >
            {dow}
          </div>
        ))}
        {cells.map((day, i) => (
          <div
            key={i}
            className={
              day === null
                ? 'py-2'
                : bookedDays.has(day)
                  ? 'rounded-[8px] border border-primary bg-primary-light py-2 font-semibold text-primary dark:border-violet-400 dark:bg-violet-950/60 dark:text-violet-200'
                  : 'rounded-[8px] bg-slate-100 py-2 text-text-secondary dark:bg-slate-800 dark:text-slate-300'
            }
          >
            {day ?? ''}
          </div>
        ))}
      </div>
    </section>
  );
}

export default function BookingsPage() {
  const [filter, setFilter] = useState<BookingFilter>('All');
  const [view, setView] = useState<BookingView>('List');
  const [entries, setEntries] = useState<BookingListEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [simulatingId, setSimulatingId] = useState<string | null>(null);
  const [simulateError, setSimulateError] = useState<string | null>(null);

  // Public build-time affordance, read at render time so a dev bundle gated
  // off in production never renders the control. No signing material here.
  const devPaymentEnabled =
    process.env['NEXT_PUBLIC_CSPRNG_DEV_PAYMENT'] === '1';

  const load = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      setEntries(await listBookings());
    } catch {
      setError('Bookings list is not available yet. Please try again later.');
      setEntries([]);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const handleSimulate = useCallback(
    async (id: string) => {
      setSimulatingId(id);
      setSimulateError(null);
      try {
        await simulateBookingPayment(id);
        await load();
      } catch {
        setSimulateError(
          'Payment simulation is not available. Please try again later.',
        );
      } finally {
        setSimulatingId(null);
      }
    },
    [load],
  );

  const visible = filterBookings(entries, filter);

  return (
    <main className="bg-bg font-sans text-text leading-relaxed antialiased dark:bg-slate-950 dark:text-slate-100">
      <div className="mx-auto max-w-[800px] px-6 py-6">
        <header className="mb-6">
          <Link
            href="/"
            className="mb-2 inline-block text-sm text-primary no-underline dark:text-violet-300"
          >
            ← Dashboard
          </Link>
          <div className="flex flex-wrap items-center justify-between gap-4">
            <h1 className="text-display-lg font-bold">
              Calendar &amp; Bookings
            </h1>
            <Link
              href="/booking"
              className="inline-flex items-center gap-2 rounded-[8px] bg-primary px-5 py-2.5 text-sm font-medium text-white no-underline transition-colors duration-150 hover:bg-primary-hover"
            >
              + New Booking
            </Link>
          </div>
        </header>

        <div
          role="tablist"
          aria-label="Booking filter"
          className="mb-4 flex gap-1 border-b border-border dark:border-slate-800"
        >
          {FILTERS.map((tab) => (
            <button
              key={tab}
              role="tab"
              aria-selected={filter === tab}
              onClick={() => setFilter(tab)}
              className={
                filter === tab
                  ? 'mb-[-1px] border-b-2 border-primary px-4 py-2.5 text-sm font-medium text-primary dark:text-violet-300'
                  : 'mb-[-1px] border-b-2 border-transparent px-4 py-2.5 text-sm font-medium text-text-muted hover:text-text dark:text-slate-400 dark:hover:text-slate-100'
              }
            >
              {tab}
            </button>
          ))}
        </div>

        <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
          <h2 className="text-base font-semibold">
            Bookings{' '}
            <span className="text-sm font-normal text-text-muted dark:text-slate-400">
              {visible.length} entries
            </span>
          </h2>
          <div
            role="tablist"
            aria-label="Calendar view"
            className="inline-flex rounded-[8px] border border-border bg-surface p-[2px] dark:border-slate-800 dark:bg-slate-900"
          >
            {VIEWS.map((v) => (
              <button
                key={v}
                role="tab"
                aria-selected={view === v}
                onClick={() => setView(v)}
                className={
                  view === v
                    ? 'rounded-[6px] bg-primary-light px-3.5 py-1.5 text-[13px] font-medium text-primary dark:bg-violet-950/60 dark:text-violet-200'
                    : 'rounded-[6px] px-3.5 py-1.5 text-[13px] font-medium text-text-muted dark:text-slate-400'
                }
              >
                {v}
              </button>
            ))}
          </div>
        </div>

        {view !== 'List' && <CalendarGrid entries={visible} />}

        {simulateError ? (
          <p
            role="alert"
            className="mb-4 rounded-[12px] border border-border bg-surface p-3 text-sm text-text dark:border-slate-800 dark:bg-slate-900"
          >
            {simulateError}
          </p>
        ) : null}

        {loading ? (
          <p
            role="status"
            className="py-8 text-center text-sm text-text-muted dark:text-slate-400"
          >
            Loading bookings…
          </p>
        ) : error ? (
          <div
            role="alert"
            className="mb-4 rounded-[12px] border border-border bg-surface p-4 dark:border-slate-800 dark:bg-slate-900"
          >
            <p className="text-sm font-medium">{error}</p>
            <button
              onClick={() => void load()}
              className="mt-2 rounded-btn bg-primary px-3 py-1 text-xs font-medium text-white"
            >
              Retry
            </button>
          </div>
        ) : visible.length === 0 ? (
          <div
            aria-label="Empty state"
            className="mb-8 rounded-[12px] border border-dashed border-slate-300 bg-surface px-6 py-12 text-center dark:border-slate-700 dark:bg-slate-900"
          >
            <div className="mb-4 text-5xl opacity-50" aria-hidden="true">
              📅
            </div>
            <h3 className="mb-2 text-base font-semibold">
              No bookings in this view
            </h3>
            <p className="mb-4 text-sm text-text-muted dark:text-slate-400">
              You have no bookings in the {filter} filter.
            </p>
            <Link
              href="/booking"
              className="inline-flex items-center gap-2 rounded-[8px] bg-primary px-5 py-2.5 text-sm font-medium text-white no-underline transition-colors duration-150 hover:bg-primary-hover"
            >
              + New Booking
            </Link>
          </div>
        ) : (
          <div className="mb-8 flex flex-col gap-3">
            {visible.map((entry) => {
              const label = statusLabel(entry.status);
              const parts = formatDayParts(entry.slotStartUtc);
              return (
                <article
                  key={entry.id}
                  className={`flex items-center gap-4 rounded-[12px] border-y border-r border-border bg-surface p-4 transition-shadow duration-200 hover:border-slate-300 hover:shadow-[0_4px_12px_rgba(0,0,0,0.08)] ${STATUS_ACCENT[label] ?? ''} dark:border-slate-800 dark:bg-slate-900`}
                >
                  <div className="w-14 flex-shrink-0 rounded-[8px] bg-slate-100 px-1 py-2 text-center dark:bg-slate-800">
                    <div className="text-[11px] font-semibold uppercase text-text-muted dark:text-slate-400">
                      {parts.month}
                    </div>
                    <div className="text-xl font-bold">{parts.day}</div>
                    <div className="text-[11px] text-text-muted dark:text-slate-400">
                      {parts.dow}
                    </div>
                  </div>
                  <div
                    aria-hidden="true"
                    className="flex h-10 w-10 flex-shrink-0 items-center justify-center rounded-full bg-logo-gradient text-sm font-semibold text-white"
                  >
                    {providerInitials(entry.providerDisplayName)}
                  </div>
                  <div className="min-w-0 flex-1">
                    <div className="mb-0.5 text-base font-semibold">
                      {/* TKT-155g: native link to the per-booking detail page.
                          The bare id path is distinct from the checkout path. */}
                      <Link
                        href={`/bookings/${encodeURIComponent(entry.id)}`}
                        className="no-underline hover:underline"
                      >
                        {entry.providerDisplayName}
                      </Link>
                    </div>
                    <div className="flex flex-wrap items-center gap-2 text-[13px] text-text-secondary dark:text-slate-400">
                      {entry.serviceLabel && (
                        <span className="inline-flex rounded bg-violet-50 px-2 py-0.5 text-[11px] font-medium text-violet-600 dark:bg-violet-950/60 dark:text-violet-200">
                          {entry.serviceLabel}
                        </span>
                      )}
                    </div>
                  </div>
                  <div className="flex flex-col items-end gap-1">
                    <span
                      className={`inline-flex rounded-full px-2.5 py-1 text-xs font-medium ${STATUS_STYLES[label] ?? 'bg-bg text-text-secondary'}`}
                    >
                      {label}
                    </span>
                    <span className="text-xs text-text-muted dark:text-slate-400">
                      {formatTimeRange(entry)}
                    </span>
                    {/* TKT-307c: pay-to-advance action. Rendered ONLY for the
                        raw PENDING wire status — HELD/CONFIRMED/CANCELLED/
                        EXPIRED/unmapped never see it. Native Link keeps it
                        keyboard reachable with an accessible name from text. */}
                    {entry.status === 'PENDING' ? (
                      <Link
                        href={`/bookings/${encodeURIComponent(entry.id)}/checkout`}
                        className="mt-1 rounded-[8px] bg-primary px-3 py-1.5 text-xs font-medium text-white no-underline transition-colors duration-150 hover:bg-primary-hover"
                      >
                        Continue to payment
                      </Link>
                    ) : null}
                    {/* TKT-156g: dev-only sibling action. The flag is public;
                        the security boundary lives in the Gateway/Core gate. */}
                    {devPaymentEnabled && entry.status === 'PENDING' ? (
                      <button
                        type="button"
                        onClick={() => void handleSimulate(entry.id)}
                        disabled={simulatingId === entry.id}
                        aria-busy={simulatingId === entry.id}
                        className="mt-1 rounded-[8px] border border-primary px-3 py-1.5 text-xs font-medium text-primary transition-colors duration-150 hover:bg-primary-light disabled:opacity-60"
                      >
                        {simulatingId === entry.id
                          ? 'Simulating…'
                          : 'Simulate Payment'}
                      </button>
                    ) : null}
                  </div>
                </article>
              );
            })}
          </div>
        )}
      </div>
    </main>
  );
}
