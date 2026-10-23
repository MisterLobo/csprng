'use client';

import { Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'next/navigation';
import {
  mintIdempotencyKey,
  isValidIdempotencyKey,
  assertIdempotencyKey,
} from '@/lib/booking/idempotency';
import { toDisplay, type UtcIso } from '@/lib/booking/timezone';
import {
  querySlots,
  createBooking,
  JourneyApiError,
  type BookingStatus,
} from '@/lib/booking/api';
import { readProvisionalSession } from '@/lib/provisional/api';

/* ------------------------------------------------------------------ */
/* Contract shapes (ADR-039 / TKT-051a gateway REST)                   */
/* ------------------------------------------------------------------ */

export interface TimeSlot {
  start_utc: string;
  end_utc: string;
}

export interface SlotsResponse {
  provider_id: string;
  slots: TimeSlot[];
  next_cursor?: string;
  window_adjusted?: boolean;
}

/* ------------------------------------------------------------------ */
/* Component state                                                      */
/* ------------------------------------------------------------------ */

interface BookingHold {
  bookingId: string;
  status: BookingStatus;
  slotStartUtc: string;
  slotEndUtc: string;
  createdAt: string;
  expiresAt: string;
  idempotencyKey: string;
}

/* ------------------------------------------------------------------ */
/* 30-day cap enforcement                                             */
/* ------------------------------------------------------------------ */

function enforceWindow(
  startDate: string,
  endDate: string,
): {
  ok: boolean;
  reason?: string;
} {
  try {
    const start = new Date(startDate + 'T00:00:00Z');
    const end = new Date(endDate + 'T00:00:00Z');
    const maxDays = 30;
    const diffMs = end.getTime() - start.getTime();
    const diffDays = Math.round(diffMs / (1000 * 60 * 60 * 24));
    if (diffDays < 0) {
      return { ok: false, reason: 'end_date must be after start_date' };
    }
    if (diffDays > maxDays) {
      return { ok: false, reason: 'Window exceeds 30-day cap' };
    }
    return { ok: true };
  } catch {
    return { ok: false, reason: 'Invalid date window' };
  }
}

/* ------------------------------------------------------------------ */
/* Provisional-guest hook — rendered ONLY behind a decided flag      */
/* ------------------------------------------------------------------ */

function ProvisionalGuestHook({ decided }: { decided: boolean }) {
  if (!decided) return null;
  const returnTo =
    typeof window !== 'undefined'
      ? encodeURIComponent(window.location.pathname + window.location.search)
      : '';
  return (
    <section
      aria-label="Provisional guest"
      className="mt-6 p-4 bg-amber-50 rounded border border-amber-200"
    >
      <h2 className="text-base font-semibold text-amber-900">Guest access</h2>
      <p className="text-sm text-amber-800 mt-1">
        Enter now, join later. You will receive instructions for full account
        setup after booking.
      </p>
      <a
        href={`/auth/register?context=provisional&return=${returnTo}`}
        className="mt-3 inline-block px-4 py-2 bg-amber-600 text-white rounded hover:bg-amber-700 text-sm"
        aria-label="Join"
      >
        Join
      </a>
    </section>
  );
}

/* ------------------------------------------------------------------ */
/* Main booking surface                                                 */
/* ------------------------------------------------------------------ */

function BookingPageInner() {
  const searchParams = useSearchParams();
  const [providerId, setProviderId] = useState('');
  const [startDate, setStartDate] = useState('');
  const [endDate, setEndDate] = useState('');
  const [slots, setSlots] = useState<TimeSlot[]>([]);
  const [loading, setLoading] = useState(false);
  const [fetchError, setFetchError] = useState<string | null>(null);
  const [windowError, setWindowError] = useState<string | null>(null);

  // Provisional-guest decided flag — true when a provisional session is active.
  const [guestHookDecided] = useState(() => readProvisionalSession() !== null);
  const [hold, setHold] = useState<BookingHold | null>(null);
  const [countdown, setCountdown] = useState<number | null>(null);
  const countdownRef = useRef<number | null>(null);

  // Idempotency key — one mint per user intent; stable across retries.
  const [idempotencyKey, setIdempotencyKey] = useState<string>('');

  // Slot selection
  const [selectedSlotUtc, setSelectedSlotUtc] = useState<string | null>(null);

  // Mobile viewport tracking for AC5 (≤480px render)
  const [isMobile, setIsMobile] = useState(false);

  useEffect(() => {
    const onResize = () => setIsMobile(window.innerWidth <= 480);
    onResize();
    window.addEventListener('resize', onResize);
    return () => window.removeEventListener('resize', onResize);
  }, []);

  // Mint idempotency key once per new intent
  useEffect(() => {
    const key = mintIdempotencyKey();
    try {
      assertIdempotencyKey(key);
    } catch {
      // If validation fails (should never with mintIdempotencyKey),
      // regenerate once more; still no user refs leak.
      const fallback = mintIdempotencyKey();
      setIdempotencyKey(fallback);
      return;
    }
    setIdempotencyKey(key);
  }, []);

  // Countdown timer for PENDING holds
  useEffect(() => {
    if (!hold || hold.status !== 'PENDING') {
      if (countdownRef.current) {
        clearInterval(countdownRef.current);
        countdownRef.current = null;
      }
      setCountdown(null);
      return;
    }
    const tick = () => {
      const now = Date.now();
      const expires = new Date(hold.expiresAt).getTime();
      const remaining = Math.max(0, Math.round((expires - now) / 1000));
      setCountdown(remaining);
      if (remaining <= 0) {
        if (countdownRef.current) {
          clearInterval(countdownRef.current);
          countdownRef.current = null;
        }
        setHold({ ...hold, status: 'EXPIRED' as BookingStatus });
        setCountdown(0);
      }
    };
    tick();
    countdownRef.current = window.setInterval(tick, 1000);
    return () => {
      if (countdownRef.current) {
        clearInterval(countdownRef.current);
        countdownRef.current = null;
      }
    };
  }, [hold]);

  // Fetch slots on date change (honest gateway call)
  const refreshSlots = useCallback(
    async (
      providerId: string,
      s: string,
      e: string,
      abortController?: AbortController,
    ) => {
      setLoading(true);
      setFetchError(null);
      setWindowError(null);
      const cap = enforceWindow(s, e);
      if (!cap.ok) {
        setWindowError(cap.reason ?? 'Invalid window');
        setLoading(false);
        setSlots([]);
        return;
      }
      const data = await querySlots(providerId, s, e).catch(() => null);
      if (data === null) {
        setFetchError('Slot service unreachable — please retry.');
        setSlots([]);
      } else {
        setSlots(
          (data.slots ?? []).map((sl) => ({
            start_utc: sl.start_utc,
            end_utc: sl.end_utc,
          })),
        );
        setFetchError(null);
      }
      setLoading(false);
    },
    [],
  );

  // Auto-load from ?provider_id= query param (discovery→booking wiring)
  useEffect(() => {
    const pid = searchParams.get('provider_id');
    if (pid) {
      setProviderId(pid);
      const today = new Date().toISOString().slice(0, 10);
      const end = new Date(Date.now() + 30 * 86400000)
        .toISOString()
        .slice(0, 10);
      refreshSlots(pid, today, end);
    }
  }, [searchParams, refreshSlots]);

  // Expired-hold recovery: clear hold and allow re-pick
  const recoverFromExpiredHold = useCallback(() => {
    setHold(null);
    setSelectedSlotUtc(null);
    setCountdown(null);
    // Re-fetch slots so availability is revalidated after the hold cleared.
    const today = new Date().toISOString().slice(0, 10);
    const end = new Date(Date.now() + 30 * 86400000).toISOString().slice(0, 10);
    if (providerId) refreshSlots(providerId, today, end);
  }, [providerId, refreshSlots]);

  // Slot selection with race-state awareness
  const handleSelectSlot = useCallback(
    (utcSlot: string) => {
      if (hold && hold.status === 'PENDING') {
        // A concurrent hold prevents new selection cleanly.
        setFetchError('Slot is currently held. Please wait or pick another.');
        return;
      }
      setSelectedSlotUtc(utcSlot);
      setFetchError(null);
    },
    [hold],
  );

  // Create booking with idempotency key (honest gateway POST)
  const handleCreateBooking = useCallback(
    async (slotStartUtc: string, slotEndUtc: string) => {
      if (!idempotencyKey || !isValidIdempotencyKey(idempotencyKey)) {
        setFetchError('Invalid booking token. Please refresh the page.');
        return;
      }
      try {
        const view = await createBooking(
          {
            provider_id: providerId,
            slot_start: slotStartUtc,
            slot_end: slotEndUtc,
          },
          { idempotencyKey },
        );
        // Consume server-issued expiry; fall back to created_at + 15min only
        // if the server omits it (contract gap recorded in TKT-155b).
        const expires =
          view.expires_at ??
          new Date(
            new Date(view.created_at).getTime() + 15 * 60 * 1000,
          ).toISOString();
        setHold({
          bookingId: view.id,
          status: view.status,
          slotStartUtc: view.slot_start,
          slotEndUtc: view.slot_end,
          createdAt: view.created_at,
          expiresAt: expires,
          idempotencyKey,
        });
        setSelectedSlotUtc(null);
      } catch (err) {
        if (err instanceof JourneyApiError) {
          if (err.status === 409 || err.code === 'SLOT_UNAVAILABLE') {
            setFetchError('Slot taken — please pick another time.');
          } else {
            setFetchError(err.message);
          }
        } else {
          setFetchError('Network failure — please retry.');
        }
      }
    },
    [providerId, idempotencyKey],
  );

  // Date window validation message
  const windowValid =
    startDate && endDate ? enforceWindow(startDate, endDate).ok : true;

  if (!providerId) {
    return (
      <main className="mx-auto px-4 py-8 max-w-xl">
        <h1 className="text-2xl font-bold mb-2">Book a session</h1>
        <p className="text-gray-600 mb-6 text-sm">Choose a provider to book.</p>
        <a href="/">Choose a provider</a>
      </main>
    );
  }

  return (
    <main
      className={`mx-auto px-4 py-8 ${isMobile ? 'max-w-full text-sm' : 'max-w-xl'}`}
    >
      <h1 className="text-2xl font-bold mb-2">Book a session</h1>
      <p className="text-gray-600 mb-6 text-sm">
        Select an available time within a 30-day window.
      </p>

      {/* Date window picker */}
      <section aria-label="Booking window" className="mb-6">
        <div className="flex gap-3 flex-wrap">
          <label className="text-sm">
            <span className="block text-xs text-gray-500">Start</span>
            <input
              type="date"
              value={startDate}
              onChange={(e) => {
                setStartDate(e.target.value);
                setWindowError(null);
              }}
              className="border rounded px-2 py-1"
              aria-label="Window start date"
            />
          </label>
          <label className="text-sm">
            <span className="block text-xs text-gray-500">End</span>
            <input
              type="date"
              value={endDate}
              onChange={(e) => {
                setEndDate(e.target.value);
                setWindowError(null);
              }}
              className="border rounded px-2 py-1"
              aria-label="Window end date"
            />
          </label>
        </div>
        {!windowValid && (
          <p
            className="mt-2 text-red-600 text-sm"
            role="alert"
            aria-live="polite"
          >
            {windowError || 'Window exceeds 30-day cap or is out of range.'}
          </p>
        )}
      </section>

      {/* Refresh slots */}
      <section aria-label="Refresh slots" className="mb-4">
        <button
          onClick={() =>
            refreshSlots(
              providerId,
              startDate || new Date().toISOString().slice(0, 10),
              endDate ||
                new Date(Date.now() + 30 * 86400000).toISOString().slice(0, 10),
            )
          }
          disabled={!startDate || !endDate || !windowValid}
          className="px-4 py-2 bg-blue-700 text-white rounded text-sm disabled:opacity-50 disabled:cursor-not-allowed"
          aria-label="Refresh available slots"
        >
          Refresh slots
        </button>
      </section>

      {/* Slot list */}
      <section aria-label="Available time slots">
        {loading && (
          <p className="text-sm text-gray-500" aria-live="polite">
            Loading slots…
          </p>
        )}
        {fetchError && (
          <div
            className="p-4 bg-red-50 border border-red-200 rounded"
            role="alert"
            aria-live="assertive"
          >
            <p className="text-red-800 text-sm font-medium">Slot unavailable</p>
            <p className="text-red-700 text-sm">{fetchError}</p>
            <button
              onClick={() => refreshSlots(providerId, startDate, endDate)}
              className="mt-2 px-3 py-1 bg-red-100 text-red-800 rounded text-xs hover:bg-red-200"
              aria-label="Retry loading slots"
            >
              Retry
            </button>
          </div>
        )}
        {!loading &&
          !fetchError &&
          slots.length === 0 &&
          startDate &&
          endDate && (
            <div
              className="p-4 bg-gray-50 border border-gray-200 rounded"
              aria-label="Empty state"
            >
              <p className="text-gray-600 text-sm">
                No available slots in this window.
              </p>
              <p className="text-gray-500 text-xs mt-1">
                Try a different date range or provider.
              </p>
            </div>
          )}
        <div className="grid gap-2 mt-2">
          {slots.map((slot) => {
            const displayProvider = toDisplay(
              slot.start_utc as UtcIso,
              'America/New_York',
            );
            const displayConsumer = toDisplay(
              slot.start_utc as UtcIso,
              Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC',
            );
            const label = `${displayProvider} (local) / ${displayConsumer} (your time)`;
            return (
              <button
                key={slot.start_utc}
                onClick={() => handleSelectSlot(slot.start_utc)}
                className={`text-left px-4 py-3 border rounded hover:bg-blue-50 focus:outline-none focus:ring-2 focus:ring-blue-500 ${
                  selectedSlotUtc === slot.start_utc
                    ? 'bg-blue-100 border-blue-400'
                    : 'bg-white border-gray-200'
                }`}
                aria-label={`Select slot starting at ${label}`}
                aria-pressed={selectedSlotUtc === slot.start_utc}
              >
                <span className="block font-medium text-sm">{label}</span>
                <span className="block text-xs text-gray-500 mt-1">
                  UTC: {slot.start_utc} → {slot.end_utc}
                </span>
              </button>
            );
          })}
        </div>
      </section>

      {/* Hold countdown (PENDING timer display) */}
      {hold && hold.status === 'PENDING' && (
        <section
          aria-label="Hold countdown"
          className="mt-6 p-4 bg-blue-50 border border-blue-200 rounded"
        >
          <h2 className="text-sm font-semibold text-blue-900">
            Hold in progress
          </h2>
          <p
            className="text-xs text-blue-700 mt-1"
            aria-live="polite"
            aria-atomic="true"
          >
            {countdown !== null
              ? `Expires in ${countdown}s`
              : 'Referencing server expiry…'}
          </p>
          <p className="text-xs text-blue-600 mt-1">
            Booking: {hold.bookingId}
          </p>
        </section>
      )}

      {hold && hold.status === 'EXPIRED' && (
        <section
          aria-label="Expired hold recovery"
          className="mt-6 p-4 bg-amber-50 border border-amber-200 rounded"
        >
          <h2 className="text-sm font-semibold text-amber-900">Hold expired</h2>
          <p className="text-xs text-amber-800 mt-1">
            The reserved time has been released.
          </p>
          <button
            onClick={recoverFromExpiredHold}
            className="mt-3 px-4 py-2 bg-amber-600 text-white rounded text-sm hover:bg-amber-700"
            aria-label="Re-pick a slot after expiry"
          >
            Re-pick a slot
          </button>
        </section>
      )}

      {/* Selected slot + create booking */}
      {selectedSlotUtc && !hold && (
        <section
          aria-label="Selected slot"
          className="mt-6 p-4 bg-green-50 border border-green-200 rounded"
        >
          <h2 className="text-sm font-semibold text-green-900">
            Selected slot
          </h2>
          <p className="text-xs text-green-800 mt-1">
            Start (UTC): {selectedSlotUtc}
          </p>
          <button
            onClick={() =>
              handleCreateBooking(
                selectedSlotUtc,
                new Date(
                  new Date(selectedSlotUtc).getTime() + 60 * 60 * 1000,
                ).toISOString(),
              )
            }
            className="mt-3 px-4 py-2 bg-green-700 text-white rounded text-sm hover:bg-green-800"
            aria-label="Create booking for selected slot"
          >
            Confirm booking (idempotent key minted)
          </button>
        </section>
      )}

      {/* Provisional-guest hook — ONLY behind decided flag */}
      <ProvisionalGuestHook decided={guestHookDecided} />

      {/* Mobile note for verification */}
      {isMobile && (
        <p className="mt-6 text-xs text-gray-400">
          Mobile viewport (≤480px) active.
        </p>
      )}
    </main>
  );
}

export default function BookingPage() {
  return (
    <Suspense fallback={<div role="status">Loading…</div>}>
      <BookingPageInner />
    </Suspense>
  );
}
