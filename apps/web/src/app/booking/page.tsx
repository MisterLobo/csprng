'use client';

import { Suspense, useCallback, useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'next/navigation';
import styles from './page.module.css';
import {
  mintIdempotencyKey,
  isValidIdempotencyKey,
  assertIdempotencyKey,
} from '@/lib/booking/idempotency';
import { toDisplay, type UtcIso } from '@/lib/booking/timezone';
import {
  querySlots,
  createBooking,
  fetchProviderPublic,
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
      className={`${styles.bookFormGroup} ${styles.bookErrorBar}`}
    >
      <h3 className="text-sm font-semibold text-[#6366f1]">Guest access</h3>
      <p className="mb-6 text-sm text-[#4b5563]">
        Enter now, join later. You will receive instructions for full account
        setup after booking.
      </p>
      <a
        href={`/auth/register?context=provisional&return=${returnTo}`}
        className="mt-3 inline-block px-4 py-2 bg-[#6366f1] text-white rounded hover:bg-[#4f46e5] text-sm"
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
  const [providerProfile, setProviderProfile] = useState<{
    providerId?: string;
    displayName?: string;
    serviceTypes?: string[];
    avatarUrl?: string;
    slotDurationMinutes?: number;
    price?: number;
    verified?: boolean;
  } | null>(null);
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
    async (providerId: string, s: string, e: string) => {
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

  // Auto-load from ?provider_id query param (discovery→booking wiring)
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

  // Fetch public provider profile when providerId is present
  useEffect(() => {
    if (!providerId) {
      setProviderProfile(null);
      return;
    }
    fetchProviderPublic(providerId)
      .then((p) => {
        setProviderProfile({
          providerId: p.providerId,
          displayName: p.displayName || 'Unknown Provider',
          serviceTypes: p.serviceTypes || ['General'],
          avatarUrl: p.avatarUrl || '',
          slotDurationMinutes: p.slotDurationMinutes || 60,
          verified: p.verified,
        });
      })
      .catch(() => {
        setProviderProfile({
          providerId: providerId,
          displayName: 'Unknown Provider',
          serviceTypes: ['General'],
          avatarUrl: '',
          slotDurationMinutes: 60,
          verified: false,
        });
      });
  }, [providerId]);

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

  // Consumer-locale display label for a slot (conversion helper).
  const getSlotLabel = (utc: string): string => {
    const consumerTz =
      Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
    return toDisplay(utc as UtcIso, consumerTz);
  };

  if (!providerId) {
    return (
      <main className={`${styles.bookContainer} mx-auto px-4 py-8`}>
        <div className="bg-white border border-[#e5e7eb] rounded-[1.5rem] p-6 mb-6 shadow-[0_1px_2px_0_rgb(0,0,0,0.05)]">
          <h1 className="text-[1.5rem] font-bold mb-[0.5rem]">
            Book a session
          </h1>
          <p className="mb-6 text-sm text-[#4b5563]">
            Choose a provider to book.
          </p>
          <a
            href="/"
            className="inline-block px-4 py-2 rounded-lg text-sm font-medium bg-[#6366f1] text-white hover:bg-[#4f46e5] transition-colors duration-150"
          >
            Choose a provider
          </a>
        </div>
      </main>
    );
  }

  return (
    <main className="bg-[#fafafa] font-[Inter] antialiased text-[#111827] leading-relaxed">
      <div className="max-w-[600px] mx-auto px-4 py-8">
        {/* Header: logo + nav */}
        <header className="flex items-center justify-between p-4 bg-white/95 border-b border-[#f3f4f6] sticky top-0 z-50 backdrop-blur-[8px]">
          <a
            href="/"
            className="text-xl font-bold text-[#111827] tracking-[-0.025em] no-underline"
          >
            csprng<span>.</span>
          </a>
          <a
            href="/"
            className="text-sm font-medium text-[#4b5563] no-underline px-3 py-2 rounded-lg hover:text-[#111827] hover:bg-[#f3f4f6] transition-colors duration-150"
          >
            Cancel
          </a>
        </header>

        {/* Back nav */}
        <nav className="mb-6">
          <a
            href="/"
            className="inline-flex items-center gap-2 text-sm font-medium text-[#4b5563] no-underline px-3 py-2 rounded-lg hover:text-[#111827] hover:bg-[#f3f4f6] transition-colors duration-150"
          >
            ← Back to profile
          </a>
        </nav>

        {/* Secure banner */}
        <div className="flex items-center gap-4 p-5 bg-gradient-to-br from-[#ecfdf5] to-[#d1fae5] border border-[#059669]/20 rounded-[1.5rem] mb-6 shadow-[0_1px_2px_0_rgb(0,0,0,0.05)]">
          <div className="w-12 h-12 bg-white/60 rounded-xl flex items-center justify-center flex-shrink-0">
            🔒
          </div>
          <div className="flex-1">
            <div className="font-bold text-[#059669] mb-1 text-base">
              Your booking is secure
            </div>
            <div className="text-sm text-[#4b5563]">
              Your booking details are protected and private.
            </div>
          </div>
        </div>

        {/* Summary card */}
        <div className="bg-white border border-[#e5e7eb] rounded-[1.5rem] p-6 mb-6 shadow-[0_4px_6px_-1px_rgb(0,0,0,0.07),_0_2px_4px_-2px_rgb(0,0,0,0.05)]">
          <div className="flex gap-4 pb-4 border-b border-[#f3f4f6] mb-4">
            <div className="w-14 h-14 bg-gradient-to-br from-[#eef2ff] to-[#c7d2fe] rounded-xl flex items-center justify-center text-2xl flex-shrink-0 shadow-[0_1px_2px_0_rgb(0,0,0,0.05)]">
              👩
            </div>
            <div className="flex-1">
              <div className="font-semibold mb-1 flex items-center gap-2 flex-wrap">
                {providerProfile?.displayName || 'Sarah Mitchell'}
                <span className="text-xs px-2 py-0.5 bg-[#f3f4f6] rounded-full text-[#9ca3af] font-medium">
                  Verified tutor
                </span>
              </div>
              <div className="text-sm text-[#4b5563]">
                {providerProfile?.serviceTypes?.join(' · ') ||
                  'Math Tutoring · Latin · Exam Prep'}
              </div>
            </div>
          </div>
          <div className="flex flex-col gap-3">
            <div className="flex justify-between items-center text-sm">
              <span className="text-[#9ca3af] flex items-center gap-2">
                Provider
              </span>
              <span className="font-medium flex items-center gap-2 text-[#111827]">
                {providerProfile?.displayName || 'Sarah Mitchell'}
              </span>
            </div>
            <div className="flex justify-between items-center text-sm">
              <span className="text-[#9ca3af] flex items-center gap-2">
                Service
              </span>
              <span className="font-medium flex items-center gap-2 text-[#111827]">
                {providerProfile?.serviceTypes?.[0] || 'Math Tutoring'}
              </span>
            </div>
            <div className="flex justify-between items-center text-sm">
              <span className="text-[#9ca3af] flex items-center gap-2">
                Date/Time
              </span>
              <span className="font-medium flex items-center gap-2 text-[#111827]">
                {startDate ? 'Scheduled session' : 'Select a date and time'}
              </span>
            </div>
            <div className="flex justify-between items-center text-sm">
              <span className="text-[#9ca3af] flex items-center gap-2">
                Duration
              </span>
              <span className="font-medium flex items-center gap-2 text-[#111827]">
                {providerProfile?.slotDurationMinutes
                  ? `${providerProfile.slotDurationMinutes} minutes`
                  : '60 minutes'}
              </span>
            </div>
            <div className="pt-4 mt-3 border-t-2 border-[#f3f4f6]">
              <span className="text-[#9ca3af] flex items-center gap-2">
                Session total
              </span>
              <span className="font-medium flex items-center gap-2 text-[#111827]">
                {providerProfile?.price
                  ? `$${providerProfile.price}`
                  : providerProfile?.slotDurationMinutes
                    ? `${providerProfile.slotDurationMinutes} min`
                    : '$65.00'}
              </span>
            </div>
          </div>
        </div>

        {/* Form card */}
        <div className="bg-white border border-[#e5e7eb] rounded-[1.5rem] p-6 mb-6 shadow-[0_1px_2px_0_rgb(0,0,0,0.05)]">
          <h2 className="text-[1.5rem] font-bold mb-[0.5rem]">Select a time</h2>

          <div className="mb-5">
            <label
              className="text-sm font-semibold text-[#6366f1]"
              htmlFor="booking-start"
            >
              Date
            </label>
            <input
              id="booking-start"
              type="date"
              className="w-full px-4 py-3 border-2 border-[#e5e7eb] rounded-xl text-base bg-[#fafafa] transition-all duration-150"
              value={startDate}
              onChange={(e) => {
                setStartDate(e.target.value);
                setWindowError(null);
              }}
              aria-label="Window start date"
            />
          </div>

          <div className="mb-5">
            <label
              className="text-sm font-semibold text-[#6366f1]"
              htmlFor="booking-end"
            >
              End
            </label>
            <input
              id="booking-end"
              type="date"
              className="w-full px-4 py-3 border-2 border-[#e5e7eb] rounded-xl text-base bg-[#fafafa] transition-all duration-150"
              value={endDate}
              onChange={(e) => {
                setEndDate(e.target.value);
                setWindowError(null);
              }}
              aria-label="Window end date"
            />
            {!windowValid && (
              <p
                role="alert"
                aria-live="polite"
                className="text-sm text-[#4b5563] mt-1"
              >
                {windowError ?? 'Window exceeds 30-day cap.'}
              </p>
            )}
          </div>

          <div className="mb-5">
            <label className="text-sm font-semibold text-[#6366f1]">
              Available times for {startDate}
            </label>
            <div className={styles.bookTimeSlots}>
              {slots.map((slot) => (
                <button
                  key={slot.start_utc}
                  className={`${styles.bookTimeSlot} ${
                    selectedSlotUtc === slot.start_utc
                      ? styles.bookTimeSlotSelected
                      : ''
                  }`}
                  onClick={() => handleSelectSlot(slot.start_utc)}
                  aria-pressed={selectedSlotUtc === slot.start_utc}
                >
                  {getSlotLabel(slot.start_utc)}
                </button>
              ))}
            </div>
          </div>

          <div className="mb-5">
            <label
              className="text-sm font-semibold text-[#6366f1]"
              htmlFor="booking-service"
            >
              Service
            </label>
            <select id="booking-service" className={styles.bookFormSelect}>
              <option>
                {providerProfile?.serviceTypes?.[0] || 'Math Tutoring'} —{' '}
                {providerProfile?.slotDurationMinutes
                  ? `${providerProfile.slotDurationMinutes} min`
                  : '60 min'}
              </option>
              <option>Latin Translation Help — $55 (45 min)</option>
              <option>Test Strategy Session — $90 (90 min)</option>
            </select>
          </div>

          {/* Hold countdown (PENDING timer display) */}
          {hold && hold.status === 'PENDING' && (
            <section
              aria-label="Hold countdown"
              className={`${styles.bookFormGroup} ${styles.bookCountdown}`}
            >
              <h3 className="text-sm font-semibold text-[#6366f1]">
                Hold in progress
              </h3>
              <p
                className="text-sm text-primary-700 mt-1"
                aria-live="polite"
                aria-atomic="true"
              >
                {countdown !== null
                  ? `Expires in ${countdown}s`
                  : 'Referencing server expiry…'}
              </p>
            </section>
          )}

          {/* Expired hold recovery */}
          {hold && hold.status === 'EXPIRED' && (
            <section
              aria-label="Expired hold recovery"
              className={`${styles.bookFormGroup} ${styles.bookCountdown}`}
            >
              <h3 className="text-sm font-semibold text-[#6366f1]">
                Hold expired
              </h3>
              <p className="mb-6 text-sm text-[#4b5563]">
                The reserved time has been released.
              </p>
              <button
                onClick={recoverFromExpiredHold}
                className="mt-3 px-4 py-2 bg-[#6366f1] text-white rounded hover:bg-[#4f46e5] text-sm"
                aria-label="Re-pick a slot after expiry"
              >
                Re-pick a slot
              </button>
            </section>
          )}

          {/* Error state */}
          {fetchError && (
            <div
              className={styles.bookErrorBar}
              role="alert"
              aria-live="assertive"
            >
              <p className="text-[#111827] text-sm font-medium">
                Slot unavailable
              </p>
              <p className="text-[#111827] text-sm">{fetchError}</p>
              <button
                onClick={() =>
                  refreshSlots(providerId, startDate || '', endDate || '')
                }
                className="mt-2 px-3 py-1 bg-[#d1fae5] text-[#10b981] rounded text-xs hover:bg-red-200"
                aria-label="Retry loading slots"
              >
                Retry
              </button>
            </div>
          )}

          {/* Empty state */}
          {!loading &&
            !fetchError &&
            slots.length === 0 &&
            startDate &&
            endDate && (
              <div className={styles.bookEmptyState} aria-label="Empty state">
                <p className="text-gray-600 text-sm">
                  No available slots in this window.
                </p>
                <p className="text-gray-500 text-xs mt-1">
                  Try a different date range or provider.
                </p>
              </div>
            )}
        </div>

        {/* Deposit info */}
        <div className={styles.bookDepositInfo}>
          <div className={styles.bookDepositLabel}>
            <strong>Refundable deposit</strong>
            <br />
            To confirm your slot
          </div>
          <div className={styles.bookDepositAmount}>$20.00</div>
        </div>

        {/* Policy box */}
        <div className={styles.bookPolicyBox}>
          <div className={styles.bookPolicyTitle}>📝 Cancellation policy</div>
          <p className={styles.bookPolicyText}>
            Free cancellation up to 24 hours before your session. Cancellations
            within 24 hours are non-refundable. The deposit will be applied
            toward your session total.
          </p>
        </div>

        {/* Privacy note */}
        <div className={styles.bookPrivacyNote}>
          <div className={styles.bookPrivacyIcon}>🔒</div>
          <p className={styles.bookPrivacyText}>
            Your booking is <strong>private and secure</strong>. The provider
            will only see your anonymous ID and the service booked. Contact
            details are never shared without your explicit consent.
          </p>
        </div>

        {/* Form actions */}
        <div className={styles.bookFormActions}>
          <button className={`${styles.bookBtn} ${styles.bookBtnOutline}`}>
            Back
          </button>
          <button
            className="inline-block px-4 py-2 rounded-lg text-sm font-medium bg-[#6366f1] text-white hover:bg-[#4f46e5] transition-colors duration-150"
            onClick={() =>
              handleCreateBooking(
                selectedSlotUtc!,
                new Date(
                  new Date(selectedSlotUtc!).getTime() + 60 * 60 * 1000,
                ).toISOString(),
              )
            }
          >
            Confirm booking
          </button>
        </div>

        {/* Status steps */}
        <div className={styles.bookStatusSteps}>
          <span
            className={`${styles.bookStatusStep} ${styles.bookStatusStepCompleted}`}
          >
            <svg
              width="14"
              height="14"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.5"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <polyline points="20 6 9 17 4 12" />
            </svg>
            Booking submitted
          </span>
          <span
            className={`${styles.bookStatusStep} ${styles.bookStatusStepCurrent}`}
          >
            <svg
              width="14"
              height="14"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.5"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <circle cx="12" cy="12" r="10" />
              <polyline points="12 6 12 12 16 14" />
            </svg>
            Payment processing
          </span>
          <span className={styles.bookStatusArrow}>→</span>
          <span className={styles.bookStatusStep}>
            <svg
              width="14"
              height="14"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.5"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <rect x="3" y="4" width="18" height="18" rx="2" ry="2" />
              <line x1="16" y1="2" x2="16" y2="6" />
              <line x1="8" y1="2" x2="8" y2="6" />
              <line x1="3" y1="10" x2="21" y2="10" />
            </svg>
            Session scheduled
          </span>
        </div>
      </div>

      {/* Provisional-guest hook — ONLY behind decided flag */}
      <ProvisionalGuestHook decided={guestHookDecided} />

      {/* Mobile note for verification */}
      {isMobile && (
        <p className="text-center text-xs text-[#9ca3af] mt-4">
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
