'use client';

/**
 * TKT-155g — per-booking detail surface.
 *
 * A consumer opens one booking and sees both participants, the canonical
 * status label and the UTC slot window. The live-session control is a
 * disabled affordance: no writer for the session relation exists yet, so the
 * control never acts. Every read goes through the booking client seam; this
 * module holds no credential and authors no transport of its own.
 */
import { useCallback, useEffect, useState } from 'react';
import { useParams } from 'next/navigation';
import Link from 'next/link';
import {
  fetchProviderPublic,
  getBooking,
  type BookingView,
  type ProviderPublicView,
} from '@/lib/booking/api';
import { statusLabel } from '@/lib/booking/list-bookings';

type Phase = 'loading' | 'ready' | 'error';

interface Detail {
  view: BookingView;
  provider: ProviderPublicView;
  status: string;
}

const LOAD_FAILURE =
  'Booking details are not available right now. Please try again.';

/** UTC-only rendering: the list page's local-time range is deliberately not reused. */
function formatUtcSlot(utc: string): string {
  return new Intl.DateTimeFormat('en-US', {
    hour: 'numeric',
    minute: '2-digit',
    timeZone: 'UTC',
  }).format(new Date(utc));
}

/**
 * Opaque consumer handle: only the first eight characters are ever shown.
 * The read projection deliberately omits consumer_id, so an absent handle
 * renders no suffix rather than crashing the whole detail surface.
 */
function maskConsumerId(consumerId: string | undefined): string {
  return typeof consumerId === 'string' ? consumerId.slice(0, 8) : '';
}

export default function BookingDetailPage() {
  const params = useParams();
  const rawBookingId = params?.bookingId;
  const bookingId = typeof rawBookingId === 'string' ? rawBookingId : '';

  const [phase, setPhase] = useState<Phase>('loading');
  const [error, setError] = useState<string | null>(null);
  const [detail, setDetail] = useState<Detail | null>(null);

  const load = useCallback(async () => {
    if (!bookingId) {
      setError(LOAD_FAILURE);
      setPhase('error');
      return;
    }
    setPhase('loading');
    setError(null);
    try {
      const view = await getBooking(bookingId);
      const providerId = view?.provider_id;
      // Fail closed on a read response without a provider id: no provider
      // lookup with `undefined`, and no partial participant card.
      if (typeof providerId !== 'string' || providerId.length === 0) {
        setDetail(null);
        setError(LOAD_FAILURE);
        setPhase('error');
        return;
      }
      const provider = await fetchProviderPublic(providerId);
      // statusLabel throws on an unruled state; resolving it inside the try
      // keeps an unmapped status in the error state instead of a partial card.
      const status = statusLabel(view.status);
      setDetail({ view, provider, status });
      setPhase('ready');
    } catch {
      setDetail(null);
      setError(LOAD_FAILURE);
      setPhase('error');
    }
  }, [bookingId]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <main className="bg-bg font-sans text-text leading-relaxed antialiased dark:bg-slate-950 dark:text-slate-100">
      <div className="mx-auto max-w-[640px] px-6 py-6">
        <header className="mb-6">
          <Link
            href="/bookings"
            className="mb-2 inline-block text-sm text-primary no-underline dark:text-violet-300"
          >
            ← Bookings
          </Link>
          <h1 className="text-display-lg font-bold">Booking details</h1>
        </header>

        {phase === 'loading' ? (
          <div
            role="status"
            aria-live="polite"
            className="rounded-[12px] border border-border bg-surface p-4 text-sm text-text-muted dark:border-slate-800 dark:bg-slate-900 dark:text-slate-400"
          >
            Loading booking details…
          </div>
        ) : null}

        {phase === 'error' ? (
          <div
            role="alert"
            className="mb-4 rounded-[12px] border border-border bg-surface p-4 dark:border-slate-800 dark:bg-slate-900"
          >
            <p className="text-sm font-medium">{error}</p>
            {bookingId ? (
              <button
                type="button"
                onClick={() => {
                  void load();
                }}
                className="mt-2 rounded-btn bg-primary px-3 py-1 text-xs font-medium text-white"
              >
                Try again
              </button>
            ) : null}
          </div>
        ) : null}

        {phase === 'ready' && detail ? (
          <section className="flex flex-col gap-4">
            <div
              aria-label="Participants"
              className="rounded-[12px] border border-border bg-surface p-4 dark:border-slate-800 dark:bg-slate-900"
            >
              <h2 className="mb-3 text-base font-semibold">Participants</h2>
              <p className="text-sm text-text-muted dark:text-slate-400">
                Provider
              </p>
              <p className="text-base font-semibold">
                {detail.provider.displayName}
              </p>
              <p className="mt-3 text-sm text-text-muted dark:text-slate-400">
                Consumer
              </p>
              <p className="text-sm">
                <span className="font-medium">You</span>{' '}
                <span className="text-text-muted dark:text-slate-400">
                  {maskConsumerId(detail.view.consumer_id)}
                </span>
              </p>
            </div>

            <div
              aria-label="Booking status and slot"
              className="rounded-[12px] border border-border bg-surface p-4 dark:border-slate-800 dark:bg-slate-900"
            >
              <p className="text-sm">
                <span className="text-text-muted dark:text-slate-400">
                  Status
                </span>{' '}
                <span className="font-medium">{detail.status}</span>
              </p>
              <p className="mt-2 text-sm">
                <span className="text-text-muted dark:text-slate-400">
                  Slot
                </span>{' '}
                <span>
                  {formatUtcSlot(detail.view.slot_start)} –{' '}
                  {formatUtcSlot(detail.view.slot_end)} UTC
                </span>
              </p>
            </div>

            <div className="rounded-[12px] border border-border bg-surface p-4 dark:border-slate-800 dark:bg-slate-900">
              <button
                type="button"
                disabled
                aria-describedby="live-session-unavailable"
                className="rounded-[8px] bg-primary px-5 py-2.5 text-sm font-medium text-white opacity-60"
              >
                Start / Join live session
              </button>
              <p
                id="live-session-unavailable"
                className="mt-2 text-sm text-text-muted dark:text-slate-400"
              >
                Live sessions are not available yet.
              </p>
            </div>
          </section>
        ) : null}
      </div>
    </main>
  );
}
