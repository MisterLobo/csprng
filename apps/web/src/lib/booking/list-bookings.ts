/**
 * Bookings-list adapter seam (TKT-307).
 *
 * The page at `apps/web/src/app/bookings/page.tsx` consumes ONLY
 * `listBookings` below; the function is the seam. No consumer-scoped
 * bookings-list RPC exists yet (the read surface in the tree is the
 * single-booking `GET /api/v1/bookings/:id` via TKT-051i), so the
 * production implementation is deliberately NOT written: this function
 * fails closed with an honest `JourneyApiError` instead of calling an
 * invented endpoint. The backend ticket that rules the listing RPC
 * replaces this body with the real fetch; until then tests stub this
 * module at the seam (the ticket's permitted pattern) and the page
 * renders its loading/error/empty states honestly.
 */
import { JourneyApiError, type BookingStatus } from './api';

export type { BookingStatus };

/** One booking entry as pinned by TKT-307 Implementation details. */
export interface BookingListEntry {
  id: string;
  providerDisplayName: string;
  serviceLabel: string;
  slotStartUtc: string;
  slotEndUtc: string;
  status: BookingStatus;
}

export type BookingFilter = 'All' | 'Upcoming' | 'Past' | 'Cancelled';

export type BookingView = 'List' | 'Week' | 'Month';

/**
 * Consumer-facing status chip vocabulary (TKT-307): saga states map to
 * exactly Confirmed / Pending / Cancelled. Any other saga state has no
 * ruled consumer label and fails closed rather than inventing a chip.
 */
export function statusLabel(status: BookingStatus): string {
  switch (status) {
    case 'CONFIRMED':
      return 'Confirmed';
    case 'PENDING':
    case 'HELD':
      return 'Pending';
    case 'CANCELLED':
    case 'EXPIRED':
      return 'Cancelled';
    default:
      throw new JourneyApiError(
        'unmapped_booking_status',
        'Booking status is not available yet.',
        501,
      );
  }
}

/**
 * Client-side filter predicate (TKT-307): Upcoming = slot start
 * strictly in the future (`startMs > nowMs`) and status not
 * Cancelled-like; Past = slot start at or before now
 * (`startMs <= nowMs`) and status not Cancelled-like; Cancelled =
 * status CANCELLED or EXPIRED regardless of date (matches the
 * `statusLabel` chip mapping); All = union. The boundary is pinned:
 * a booking starting exactly now has already started, so it is Past,
 * never Upcoming — every non-cancelled entry lands in exactly one of
 * Upcoming/Past with no gap or overlap. Pure — no per-tab network call.
 */
export function filterBookings(
  entries: BookingListEntry[],
  filter: BookingFilter,
  now: Date = new Date(),
): BookingListEntry[] {
  const nowMs = now.getTime();
  return entries.filter((entry) => {
    const startMs = new Date(entry.slotStartUtc).getTime();
    const isCancelled =
      entry.status === 'CANCELLED' || entry.status === 'EXPIRED';
    switch (filter) {
      case 'All':
        return true;
      case 'Cancelled':
        return isCancelled;
      case 'Upcoming':
        return !isCancelled && startMs > nowMs;
      case 'Past':
        return !isCancelled && startMs <= nowMs;
      default:
        return false;
    }
  });
}

/**
 * Read the consumer's booking entries through the seam.
 *
 * Fails closed (501) until the backend listing RPC is ruled — see the
 * module header. `bearer` is accepted so the future real implementation
 * (and its tests) keep the pinned signature without an env-branch in
 * page logic.
 */
export async function listBookings(
  _bearer: string | null,
): Promise<BookingListEntry[]> {
  throw new JourneyApiError(
    'bookings_list_not_ruled',
    'Bookings list is not available yet.',
    501,
  );
}
