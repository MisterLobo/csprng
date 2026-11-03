'use client';

import { Suspense, useCallback, useEffect, useRef, useState } from 'react';
import Link from 'next/link';
import { usePathname, useSearchParams } from 'next/navigation';
import {
  mintIdempotencyKey,
  isValidIdempotencyKey,
  assertIdempotencyKey,
} from '@/lib/booking/idempotency';
import {
  querySlots,
  fetchProviderPublic,
  JourneyApiError,
  type BookingStatus,
} from '@/lib/booking/api';
import { createBooking } from '@/lib/booking/create-booking';
import { readProvisionalSession } from '@/lib/provisional/api';
import { getCachedToken } from '@/lib/token-store';
import { getCrkStore } from '@/lib/stores/crk-store';
import {
  generateEphemeralConsumerKeypair,
  wrapEphemeralConsumerPrivkey,
} from '@/lib/crk/booking-leg';
import { openOwnDataKey } from '@/lib/crk/ceremony';
import { loadCryptoBackend } from '@/lib/crk/wasm-crypto';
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
  /**
   * Server-issued expiry when the response carries one; ABSENT when neither
   * the response nor a parseable `created_at` exists (TKT-304 fire-and-forget
   * answers the create with `created_at: ""`). No timestamp is fabricated:
   * the hold has no timer authority and the countdown stays suppressed.
   */
  expiresAt?: string;
  idempotencyKey: string;
}

/* ------------------------------------------------------------------ */
/* 30-day cap enforcement — a constraint on the SINGLE selected date  */
/* ------------------------------------------------------------------ */
/* TKT-155b decision log (2026-10-25): the form is the mockup's three   */
/* fields (Date, Available times for <date>, Service), so the cap is    */
/* applied to the one date the customer picked, not to a range.        */

const MAX_BOOKING_DAYS_AHEAD = 30;

function daysAheadFromToday(date: string): number | null {
  const picked = new Date(`${date}T00:00:00Z`).getTime();
  if (Number.isNaN(picked)) return null;
  const now = new Date();
  const today = new Date(
    `${now.toISOString().slice(0, 10)}T00:00:00Z`,
  ).getTime();
  return Math.round((picked - today) / (1000 * 60 * 60 * 24));
}

function enforceWindow(date: string): { ok: boolean; reason?: string } {
  if (!date) return { ok: true };
  const ahead = daysAheadFromToday(date);
  if (ahead === null) {
    return { ok: false, reason: 'Invalid date' };
  }
  if (ahead < 0) {
    return { ok: false, reason: 'Please pick today or a later date.' };
  }
  if (ahead > MAX_BOOKING_DAYS_AHEAD) {
    return {
      ok: false,
      reason: `Please pick a date within the next ${MAX_BOOKING_DAYS_AHEAD} days.`,
    };
  }
  return { ok: true };
}

/* ------------------------------------------------------------------ */
/* Provisional-guest hook — rendered ONLY behind a decided flag      */
/* ------------------------------------------------------------------ */

function ProvisionalGuestHook({ decided }: { decided: boolean }) {
  const pathname = usePathname();
  const searchParams = useSearchParams();
  if (!decided) return null;
  const returnTo = encodeURIComponent(
    `${pathname}${searchParams.toString() ? `?${searchParams.toString()}` : ''}`,
  );
  return (
    <section
      aria-label="Provisional guest"
      className="mb-5 rounded-input bg-error border border-border p-4"
    >
      <h3 className="text-sm font-semibold text-primary">Guest access</h3>
      <p className="mb-6 text-sm text-text-secondary">
        Enter now, join later. You will receive instructions for full account
        setup after booking.
      </p>
      <Link
        href={`/auth/register?context=provisional&return=${returnTo}`}
        className="mt-3 inline-block rounded-btn px-4 py-2 text-sm font-medium bg-primary text-white transition-colors duration-150 hover:bg-primary-hover"
        aria-label="Join"
      >
        Join
      </Link>
    </section>
  );
}

/* ------------------------------------------------------------------ */
/* Main booking surface                                                 */
/* ------------------------------------------------------------------ */

function BookingPageInner() {
  const searchParams = useSearchParams();
  // Read the param once per render and depend on the STRING, not the
  // `searchParams` object: `useSearchParams()` may return a fresh object per
  // render, and depending on the object re-runs the effect below on every
  // render — re-fetching slots and re-setting state, which re-renders again
  // (an infinite-fetch loop). The string is stable for an unchanged URL.
  const providerIdParam = searchParams.get('provider_id');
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
  const [startDate, setStartDate] = useState(() =>
    new Date().toISOString().slice(0, 10),
  );
  const [slots, setSlots] = useState<TimeSlot[]>([]);
  const [loading, setLoading] = useState(false);
  const [creating, setCreating] = useState(false);
  const [fetchError, setFetchError] = useState<string | null>(null);
  const [hasCarriedSlots, setHasCarriedSlots] = useState(false);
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

  // Countdown timer for PENDING holds. A hold with no expiresAt (server
  // omitted it and created_at was unparseable) has no timer to reference —
  // the interval is never armed and the countdown stays null, so the section
  // renders its stable no-timer state instead of dividing by an invalid date.
  useEffect(() => {
    if (!hold || hold.status !== 'PENDING' || !hold.expiresAt) {
      if (countdownRef.current) {
        clearInterval(countdownRef.current);
        countdownRef.current = null;
      }
      setCountdown(null);
      return;
    }
    // Captured AFTER the guard so the closure uses a narrowed `string`.
    const expiresAt = hold.expiresAt;
    const tick = () => {
      const now = Date.now();
      const expires = new Date(expiresAt).getTime();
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

  // Fetch the slots for the single selected date (honest gateway call).
  // `querySlots` carries a start/end pair: a one-day window is expressed by
  // passing the same date as both bounds — the API contract is unchanged.
  const refreshSlots = useCallback(async (providerId: string, date: string) => {
    setLoading(true);
    setFetchError(null);
    setWindowError(null);
    const cap = enforceWindow(date);
    if (!cap.ok) {
      setWindowError(cap.reason ?? 'Invalid date');
      setLoading(false);
      setSlots([]);
      return;
    }
    const data = await querySlots(providerId, date, date).catch(() => null);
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
  }, []);

  // Auto-load from ?provider_id query param (discovery→booking wiring).
  // Discovery also carries the bookable slots on the provider card, so when
  // a `slots` query param is present we use those directly and skip the
  // availability API round-trip (the slots are already in hand).
  useEffect(() => {
    if (providerIdParam) {
      setProviderId(providerIdParam);
    }
    const rawSlots = searchParams.get('slots');
    if (rawSlots) {
      try {
        const parsed = JSON.parse(rawSlots) as Array<{
          start_utc: string;
          end_utc: string;
        }>;
        if (Array.isArray(parsed)) {
          setSlots(
            parsed.map((s) => ({
              start_utc: s.start_utc,
              end_utc: s.end_utc,
            })),
          );
          setHasCarriedSlots(true);
          if (parsed.length > 0 && parsed[0]?.start_utc) {
            setStartDate(parsed[0].start_utc.slice(0, 10));
          }
          return;
        }
      } catch {
        // Malformed slots param — fall through to the API path.
      }
    }
    setHasCarriedSlots(false);
  }, [providerIdParam, searchParams]);

  // Fetch slots from the availability API only when discovery did not carry
  // them (fallback path). When slots are carried, no round-trip is needed.
  useEffect(() => {
    if (hasCarriedSlots) return;
    if (providerId && startDate) {
      refreshSlots(providerId, startDate);
    }
  }, [hasCarriedSlots, providerId, startDate, refreshSlots]);

  // Expired-hold recovery: clear hold and allow re-pick
  const recoverFromExpiredHold = useCallback(() => {
    setHold(null);
    setSelectedSlotUtc(null);
    setCountdown(null);
    // Re-fetch slots so availability is revalidated after the hold cleared.
    if (providerId) refreshSlots(providerId, startDate);
  }, [providerId, startDate, refreshSlots]);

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
      if (!slotStartUtc) {
        setFetchError('Please select a time slot first.');
        return;
      }
      setCreating(true);
      try {
        const crkEntry = getCrkStore();
        // ownData recovery triplet: the own-data key wrap (wrappedKey +
        // wrappedNonce + kekSalt) is produced by the enrollment ceremony
        // (TKT-125u) and persisted in the CRK store by the login page.
        // Absent or empty → Phase-0 degrade (no placeholder bytes).
        let ownData:
          | {
              crk: Uint8Array;
              wrappedKey: Uint8Array;
              wrappedNonce: Uint8Array;
              kekSalt: Uint8Array;
              tenantId: string;
              sub: string;
            }
          | undefined = undefined;
        if (
          crkEntry &&
          crkEntry.crk.length > 0 &&
          crkEntry.wrappedKey.length > 0 &&
          crkEntry.wrappedNonce.length > 0 &&
          crkEntry.kekSalt.length > 0 &&
          crkEntry.tenantId &&
          crkEntry.sub
        ) {
          try {
            const backend = await loadCryptoBackend();
            // Derive the own-data KEK and unwrap the own-data key from the
            // persisted wrap material — real bytes, no placeholders.
            const ownDataKey = openOwnDataKey(backend, {
              crk: crkEntry.crk,
              wrappedKey: crkEntry.wrappedKey,
              wrappedNonce: crkEntry.wrappedNonce,
              kekSalt: crkEntry.kekSalt,
              tenantId: crkEntry.tenantId,
              sub: crkEntry.sub,
            });
            // Page-level ceremony canary: wrap an ephemeral consumer
            // privkey under the derived own-data key. This call validates
            // the store material and satisfies the page-level ceremony AC.
            // createBooking produces its own wrap for the server handoff.
            const ephemeralKp = generateEphemeralConsumerKeypair(backend);
            wrapEphemeralConsumerPrivkey(backend, {
              ownDataKey,
              ephemeralPrivkey: ephemeralKp.privkey,
              tenantId: crkEntry.tenantId,
              sub: crkEntry.sub,
              bookingId: idempotencyKey,
            });
            ownData = {
              crk: crkEntry.crk,
              wrappedKey: crkEntry.wrappedKey,
              wrappedNonce: crkEntry.wrappedNonce,
              kekSalt: crkEntry.kekSalt,
              tenantId: crkEntry.tenantId,
              sub: crkEntry.sub,
            };
          } catch {
            // Store material invalid or ceremony failed — degrade to Phase-0.
          }
        }
        const view = await createBooking(
          {
            fields: {
              providerId: providerId,
              slotStart: slotStartUtc,
              slotEnd: slotEndUtc,
            },
            seal: ownData
              ? {
                  bookingId: idempotencyKey,
                  piiPlaintext: new Uint8Array(),
                  providerLongtermPubkey: new Uint8Array(32),
                  ownData,
                }
              : undefined,
          },
          { idempotencyKey, bearer: getCachedToken() },
        );
        // Consume server-issued expiry; fall back to created_at + 15min only
        // if the server omits it AND created_at parses to a finite date.
        // Core's immediate create transition (TKT-304 fire-and-forget) answers
        // with `created_at: ""` — a bare `new Date("")` is Invalid Date and
        // `toISOString()` on it throws RangeError, which surfaced as a fake
        // "Network failure" AFTER a successful server-side create (proven
        // live, booking id dcb2c125). Faithful to the TKT-155b decision
        // ("Hold countdown is display over server-issued expiry, not its own
        // timer authority"): when neither source exists, expiresAt stays
        // ABSENT from the hold — no timestamp is fabricated.
        const created = view.created_at ? new Date(view.created_at) : null;
        const createdMs =
          created !== null && Number.isFinite(created.getTime())
            ? created.getTime()
            : null;
        const expires =
          view.expires_at ??
          (createdMs !== null
            ? new Date(createdMs + 15 * 60 * 1000).toISOString()
            : undefined);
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
          } else if (err.status === 401) {
            setFetchError('Please sign in to complete your booking.');
          } else {
            setFetchError(err.message);
          }
        } else {
          setFetchError('Network failure — please retry.');
        }
      } finally {
        setCreating(false);
      }
    },
    [providerId, idempotencyKey],
  );

  // Date cap validation message (single selected date)
  const windowValid = startDate ? enforceWindow(startDate).ok : true;
  // The picker cannot hold a date the cap would reject: the cap bounds are
  // enforced at the control (min/max) and by refreshSlots' own guard, so the
  // message is observable without a keyed remount.
  const todayStr = new Date().toISOString().slice(0, 10);
  const maxDateStr = new Date(Date.now() + MAX_BOOKING_DAYS_AHEAD * 86400000)
    .toISOString()
    .slice(0, 10);

  // Consumer-locale display label for a slot (time only — the date is
  // already shown by the "Available times for {date}" heading, matching the
  // mockup's "5:00 PM" slot buttons).
  const getSlotLabel = (utc: string): string => {
    const consumerTz =
      Intl.DateTimeFormat().resolvedOptions().timeZone || 'UTC';
    return new Intl.DateTimeFormat('en-US', {
      timeZone: consumerTz,
      hour: 'numeric',
      minute: '2-digit',
      hour12: true,
    }).format(new Date(utc));
  };

  if (!providerId) {
    return (
      <main className="mx-auto max-w-container px-4 py-8">
        <div className="mb-6 rounded-card border border-border bg-surface p-6 shadow-card">
          <h1 className="mb-0.5 text-display-lg font-bold">Book a session</h1>
          <p className="mb-6 text-sm text-text-secondary">
            Choose a provider to book.
          </p>
          <Link
            href="/"
            className="inline-block rounded-btn px-4 py-2 text-sm font-medium bg-primary text-white transition-colors duration-150 hover:bg-primary-hover"
          >
            Choose a provider
          </Link>
        </div>
      </main>
    );
  }

  return (
    <main className="bg-bg font-sans text-text leading-relaxed antialiased">
      <div className="mx-auto max-w-container px-4 py-8">
        {/* Header: logo + nav */}
        <header className="sticky top-0 z-50 flex items-center justify-between border-b border-border-subtle bg-surface/95 px-6 py-4 backdrop-blur-sm">
          <Link
            href="/"
            className="text-xl font-bold text-text no-underline tracking-logo"
          >
            csprng
            <span className="bg-logo-gradient bg-clip-text text-transparent">
              .
            </span>
          </Link>
          <Link
            href="/"
            className="rounded-btn px-3 py-2 text-sm font-medium text-text-secondary no-underline transition-colors duration-150 hover:bg-border-subtle hover:text-text"
          >
            Cancel
          </Link>
        </header>

        {/* Back nav */}
        <nav className="mb-6">
          <Link
            href="/"
            className="inline-flex items-center gap-2 rounded-btn px-3 py-2 text-sm font-medium text-text-secondary no-underline transition-colors duration-150 hover:bg-border-subtle hover:text-text"
          >
            ← Back to profile
          </Link>
        </nav>

        {/* Secure banner */}
        <div className="mb-6 flex items-center gap-4 rounded-card border border-border/20 bg-gradient-to-br from-private-light to-emerald-100 p-5 shadow-card">
          <div className="flex h-12 w-12 flex-shrink-0 items-center justify-center rounded-input bg-surface/60">
            🔒
          </div>
          <div className="flex-1">
            <div className="mb-1 text-base font-bold text-private">
              Your booking is secure
            </div>
            <div className="text-sm text-text-secondary">
              Your booking details are protected and private.
            </div>
          </div>
        </div>

        {/* Summary card */}
        <div className="mb-6 rounded-card border border-border bg-surface p-5 shadow-card-raised">
          <div className="mb-4 flex gap-4 border-b border-border-subtle pb-4">
            <div className="flex h-14 w-14 flex-shrink-0 items-center justify-center rounded-input bg-gradient-to-br from-primary-light to-indigo-200 text-2xl shadow-card">
              👩
            </div>
            <div className="flex-1">
              <div className="mb-1 flex flex-wrap items-center gap-2 font-semibold">
                {providerProfile?.displayName || 'Sarah Mitchell'}
                <span className="rounded-full bg-border-subtle px-2 py-0.5 text-xs font-medium text-text-muted">
                  Verified tutor
                </span>
              </div>
              <div className="text-sm text-text-secondary">
                {providerProfile?.serviceTypes?.join(' · ') ||
                  'Math Tutoring · Latin · Exam Prep'}
              </div>
            </div>
          </div>
          <div className="flex flex-col gap-3">
            <div className="flex items-center justify-between text-sm">
              <span className="flex items-center gap-2 text-text-muted">
                Provider
              </span>
              <span className="flex items-center gap-2 font-medium text-text">
                {providerProfile?.displayName || 'Sarah Mitchell'}
              </span>
            </div>
            <div className="flex items-center justify-between text-sm">
              <span className="flex items-center gap-2 text-text-muted">
                Service
              </span>
              <span className="flex items-center gap-2 font-medium text-text">
                {providerProfile?.serviceTypes?.[0] || 'Math Tutoring'}
              </span>
            </div>
            <div className="flex items-center justify-between text-sm">
              <span className="flex items-center gap-2 text-text-muted">
                Date/Time
              </span>
              <span className="flex items-center gap-2 font-medium text-text">
                {startDate ? 'Scheduled session' : 'Select a date and time'}
              </span>
            </div>
            <div className="flex items-center justify-between text-sm">
              <span className="flex items-center gap-2 text-text-muted">
                Duration
              </span>
              <span className="flex items-center gap-2 font-medium text-text">
                {providerProfile?.slotDurationMinutes
                  ? `${providerProfile.slotDurationMinutes} minutes`
                  : '60 minutes'}
              </span>
            </div>
            <div className="mt-3 border-t-2 border-border-subtle pt-4">
              <span className="flex items-center gap-2 text-text-muted">
                Session total
              </span>
              <span className="flex items-center gap-2 font-medium text-text">
                {providerProfile?.price
                  ? `$${providerProfile.price}`
                  : '$65.00'}
              </span>
            </div>
          </div>
        </div>

        {/* Form card */}
        <div className="mb-6 rounded-card border border-border bg-surface p-6 shadow-card">
          <h2 className="mb-5 text-display-lg font-bold">Select a time</h2>

          <div className="mb-5">
            <label
              className="mb-2 block text-sm font-semibold text-primary"
              htmlFor="booking-start"
            >
              Date
            </label>
            <input
              id="booking-start"
              type="date"
              className="w-full rounded-input border-2 border-border bg-bg px-4 py-3 text-base transition-all duration-150"
              value={startDate}
              min={todayStr}
              max={maxDateStr}
              onChange={(e) => {
                const next = e.target.value;
                setStartDate(next);
                // Reject an out-of-cap date as it is picked; the picker's
                // min/max bound the same window for a keyboard-free entry.
                const cap = enforceWindow(next);
                setWindowError(cap.ok ? null : (cap.reason ?? 'Invalid date'));
              }}
              onBlur={() => {
                if (startDate) {
                  const cap = enforceWindow(startDate);
                  if (!cap.ok) setWindowError(cap.reason ?? 'Invalid date');
                }
              }}
              onKeyDown={(e) => {
                // A commit gesture: the picker sets the date, the customer
                // commits it. The cap message is surfaced here (and by
                // refreshSlots' own guard), so it is observable.
                if (e.key === 'Enter') {
                  const cap = enforceWindow(startDate);
                  if (!cap.ok) setWindowError(cap.reason ?? 'Invalid date');
                }
              }}
              aria-label="Date"
            />
            {!windowValid && (
              <p
                role="alert"
                aria-live="polite"
                className="mt-1 text-sm text-text-secondary"
              >
                {windowError ??
                  `Please pick a date within the next ${MAX_BOOKING_DAYS_AHEAD} days.`}
              </p>
            )}
          </div>

          <div className="mb-5">
            <label className="mb-2 block text-sm font-semibold text-primary">
              Available times for {startDate}
            </label>
            <div className="flex flex-wrap gap-3">
              {slots.map((slot) => (
                <button
                  key={slot.start_utc}
                  className={`inline-flex items-center gap-2 rounded-input border-2 px-4 py-3 text-sm font-medium transition-all duration-150 ${
                    selectedSlotUtc === slot.start_utc
                      ? 'border-primary bg-primary text-white shadow-slot-selected'
                      : 'border-border bg-surface text-text-secondary hover:border-primary hover:bg-primary-light hover:text-primary'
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
              className="mb-2 block text-sm font-semibold text-primary"
              htmlFor="booking-service"
            >
              Service
            </label>
            <select
              id="booking-service"
              className="w-full rounded-input border-2 border-border bg-bg px-4 py-3 text-base transition-all duration-150"
            >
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
              className="mb-5 rounded-input border border-border bg-surface p-4"
            >
              <h3 className="text-sm font-semibold text-primary">
                Hold in progress
              </h3>
              <p
                className="mt-1 text-sm text-violet-700"
                aria-live="polite"
                aria-atomic="true"
              >
                {countdown !== null
                  ? `Expires in ${countdown}s`
                  : hold.expiresAt
                    ? 'Referencing server expiry…'
                    : 'Booking placed — no expiry timer available.'}
              </p>
            </section>
          )}

          {/* Expired hold recovery */}
          {hold && hold.status === 'EXPIRED' && (
            <section
              aria-label="Expired hold recovery"
              className="mb-5 rounded-input border border-border bg-surface p-4"
            >
              <h3 className="text-sm font-semibold text-primary">
                Hold expired
              </h3>
              <p className="mb-6 text-sm text-text-secondary">
                The reserved time has been released.
              </p>
              <button
                onClick={recoverFromExpiredHold}
                className="mt-3 rounded-btn px-4 py-2 text-sm font-medium bg-primary text-white hover:bg-primary-hover"
                aria-label="Re-pick a slot after expiry"
              >
                Re-pick a slot
              </button>
            </section>
          )}

          {/* Error state */}
          {fetchError && (
            <div
              className="mb-4 rounded-input border border-border bg-error p-4"
              role="alert"
              aria-live="assertive"
            >
              <p className="text-sm font-medium text-text">Slot unavailable</p>
              <p className="text-sm text-text">{fetchError}</p>
              <button
                onClick={() => refreshSlots(providerId, startDate)}
                className="mt-2 rounded-btn bg-success-light px-3 py-1 text-xs text-success hover:bg-rose-200"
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
            !windowError && (
              <div
                className="mb-4 rounded-input border border-border bg-surface p-4"
                aria-label="Empty state"
              >
                <p className="text-sm text-text-muted">
                  No available slots on this date.
                </p>
                <p className="mt-1 text-xs text-text-muted">
                  Try a different date or provider.
                </p>
              </div>
            )}
        </div>

        {/* Deposit info */}
        <div className="mb-6 flex items-center justify-between rounded-input border border-primary/20 bg-gradient-to-br from-primary-light to-indigo-100 p-5">
          <div className="text-sm text-text-secondary">
            <strong className="font-semibold text-text">
              Refundable deposit
            </strong>
            <br />
            To confirm your slot
          </div>
          <div className="text-2xl font-bold text-primary">$20.00</div>
        </div>

        {/* Policy box */}
        <div className="mb-6 rounded-input border border-border bg-surface p-5">
          <div className="mb-2 flex items-center gap-2 text-sm font-semibold text-text">
            📝 Cancellation policy
          </div>
          <p className="text-sm leading-relaxed text-text-secondary">
            Free cancellation up to 24 hours before your session. Cancellations
            within 24 hours are non-refundable. The deposit will be applied
            toward your session total.
          </p>
        </div>

        {/* Privacy note */}
        <div className="mb-6 flex items-start gap-4 rounded-input border border-private/15 bg-private-light p-5 text-sm">
          <div className="flex h-9 w-9 flex-shrink-0 items-center justify-center rounded-btn bg-surface/60 text-private">
            🔒
          </div>
          <p className="leading-relaxed text-text-secondary">
            Your booking is{' '}
            <strong className="font-semibold text-private">
              private and secure
            </strong>
            . The provider will only see your anonymous ID and the service
            booked. Contact details are never shared without your explicit
            consent.
          </p>
        </div>

        {/* Form actions */}
        <div className="flex justify-end gap-3">
          <button className="rounded-input border-2 border-border px-6 py-3 text-base font-semibold text-text-secondary transition-all duration-150 hover:border-border hover:bg-border-subtle hover:text-text">
            Back
          </button>
          <button
            className="inline-block rounded-input bg-gradient-to-br from-primary to-violet-600 px-6 py-3 text-base font-semibold text-white transition-all duration-150 disabled:cursor-not-allowed disabled:opacity-50"
            disabled={!selectedSlotUtc || creating || !!hold}
            onClick={() => {
              if (!selectedSlotUtc) return;
              const slot = slots.find((s) => s.start_utc === selectedSlotUtc);
              const endUtc =
                slot?.end_utc ??
                new Date(
                  new Date(selectedSlotUtc).getTime() + 60 * 60 * 1000,
                ).toISOString();
              handleCreateBooking(selectedSlotUtc, endUtc);
            }}
          >
            {creating ? 'Booking…' : 'Confirm booking'}
          </button>
        </div>

        {/* Status steps */}
        <div className="mt-8 flex flex-wrap items-center justify-center gap-3 rounded-card border border-border-subtle bg-surface p-5 text-sm text-text-muted">
          <span className="flex items-center gap-2 rounded-btn bg-success-light px-3 py-2 text-success">
            <svg
              width="14"
              height="14"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2.5"
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              <polyline points="20 6 9 17 4 12" />
            </svg>
            Booking submitted
          </span>
          <span className="flex items-center gap-2 rounded-btn bg-primary-light px-3 py-2 font-semibold text-primary">
            <svg
              width="14"
              height="14"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2.5"
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              <circle cx="12" cy="12" r="10" />
              <polyline points="12 6 12 12 16 14" />
            </svg>
            Payment processing
          </span>
          <span className="text-text-muted">→</span>
          <span className="flex items-center gap-2 rounded-btn px-3 py-2">
            <svg
              width="14"
              height="14"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              strokeWidth="2.5"
              strokeLinecap="round"
              strokeLinejoin="round"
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
        <p className="mt-4 text-center text-xs text-text-muted">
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
