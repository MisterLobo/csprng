import { BookingStatus } from '../proto/csprng/booking/v1/booking';

/**
 * Booking-status translation (TKT-051a AC24, ADR-039 D6f).
 *
 * The proto enum is PREFIXED (`BOOKING_STATUS_PENDING`) because buf's
 * `ENUM_VALUE_PREFIX` requires it, while the browser's closed union is BARE
 * (`'PENDING' | ...`). The gateway is the ONLY place the two vocabularies
 * meet.
 *
 * `BOOKING_STATUS_UNSPECIFIED` (and an unknown/`UNRECOGNIZED` value) has NO
 * browser counterpart, so the gateway REFUSES the row instead of guessing a
 * neighbouring state (D6f/D24).
 */

/** The browser's closed status union (`apps/web/src/lib/booking/api.ts`). */
export const BROWSER_BOOKING_STATUSES = [
  'PENDING',
  'HELD',
  'CONFIRMED',
  'EXPIRED',
  'CANCELLED',
  'RELEASED',
  'COMPLETED',
  'NO_SHOW',
] as const;

export type BrowserBookingStatus = (typeof BROWSER_BOOKING_STATUSES)[number];

const BROWSER_STATUS_SET: ReadonlySet<string> = new Set(
  BROWSER_BOOKING_STATUSES,
);

/** Raised instead of rendering a status the browser has no vocabulary for. */
export class BookingStatusTranslationError extends Error {
  constructor(readonly rawStatus: unknown) {
    super('booking status has no browser-visible counterpart');
    this.name = 'BookingStatusTranslationError';
  }
}

/**
 * Translate the proto's prefixed enum to the browser's bare union.
 *
 * Accepts the numeric enum (the wire shape), the enum's numeric name, or an
 * already-bare browser value (handy for both the transport and unit tests).
 * Anything unset/unknown is REFUSED — never mapped to PENDING/HELD or any
 * other neighbour.
 */
export function translateBookingStatus(
  status: BookingStatus | string | number | undefined | null,
): BrowserBookingStatus {
  let bare: string | undefined;

  if (typeof status === 'number') {
    if (status === BookingStatus.BOOKING_STATUS_UNSPECIFIED) {
      throw new BookingStatusTranslationError(status);
    }
    bare = BookingStatus[status];
  } else if (typeof status === 'string') {
    bare = status;
  } else {
    throw new BookingStatusTranslationError(status);
  }

  if (!bare) throw new BookingStatusTranslationError(status);

  const normalized = bare.startsWith('BOOKING_STATUS_')
    ? bare.slice('BOOKING_STATUS_'.length)
    : bare;

  if (normalized === 'UNSPECIFIED' || normalized === 'UNRECOGNIZED') {
    throw new BookingStatusTranslationError(status);
  }
  if (!BROWSER_STATUS_SET.has(normalized)) {
    throw new BookingStatusTranslationError(status);
  }

  return normalized as BrowserBookingStatus;
}

/**
 * Project a booking view's status for the browser. Refusing the row means the
 * caller maps the thrown `BookingStatusTranslationError` to the leg's generic
 * browser envelope (never a guessed status).
 */
export function projectBookingStatus(view: { status?: unknown } | undefined): {
  status: BrowserBookingStatus;
} {
  if (!view) throw new BookingStatusTranslationError(undefined);
  return { status: translateBookingStatus(view.status as BookingStatus) };
}
