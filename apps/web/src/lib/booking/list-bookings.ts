/**
 * Bookings-list adapter seam (TKT-307, wired by TKT-307b).
 *
 * The page at `apps/web/src/app/bookings/page.tsx` consumes ONLY
 * `listBookings` below; the function is the seam. Since TKT-307b the
 * production body performs the real cursor-paginated fetch against the
 * unified `GET /api/v1/bookings` route (TKT-307a, widened to all C-side
 * actors). ONE page serves `c.consumer`, `c.provider` and `c.independent`:
 * row scope is resolved server-side from the bearer JWT, so the client
 * sends no role field and no second page exists.
 *
 * Transport discipline mirrors the booking lane's `bookingRequest`: the
 * gateway is the only origin, `JourneyApiError` is the shared class, and
 * every failure (network, non-OK, malformed body, unruled status) fails
 * closed rather than fabricating a partial list.
 */
import { JourneyApiError, type BookingStatus } from './api';
import { gatewayBase, type ErrorEnvelope } from '../tenant-journey/api';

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

/** Wire row returned by `GET /v1/bookings` (snake_case, TKT-307a). */
interface BookingListWireRow {
  booking_id: string;
  provider_id: string;
  status: string;
  slot_start_utc: string;
  slot_end_utc: string;
  created_at?: string;
}

/** Wire body returned by `GET /v1/bookings` (TKT-307a). */
interface BookingListWireResponse {
  bookings: BookingListWireRow[];
  next_cursor: string;
}

/** The gateway's clamp maximum (TKT-307a); the server defaults/clamps. */
const BOOKINGS_LIST_PAGE_SIZE = 100;

/** Every required string field of a wire row, checked before mapping. */
const WIRE_ROW_KEYS = [
  'booking_id',
  'provider_id',
  'status',
  'slot_start_utc',
  'slot_end_utc',
] as const;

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

/** The pinned fail-closed error for a malformed 200 body. */
function invalidListResponse(): JourneyApiError {
  return new JourneyApiError(
    'invalid_bookings_list_response',
    'Bookings list is unavailable.',
    502,
  );
}

/** True only for a wire row carrying every required string field. */
function isWireRow(value: unknown): value is BookingListWireRow {
  if (!value || typeof value !== 'object') return false;
  const row = value as Record<string, unknown>;
  return WIRE_ROW_KEYS.every((key) => typeof row[key] === 'string');
}

/**
 * Fetch one page through the shared gateway origin. Error mapping mirrors
 * the booking lane's `bookingRequest`: network failure is unreachable, a
 * non-OK status surfaces the envelope (or a generic fallback), and a 200
 * whose body is not the pinned shape fails closed — never a partial list.
 */
async function fetchBookingsPage(
  cursor: string,
  bearer: string | null,
): Promise<BookingListWireResponse> {
  const params = new URLSearchParams();
  if (cursor) params.set('cursor', cursor);
  params.set('page_size', String(BOOKINGS_LIST_PAGE_SIZE));

  const headers: Record<string, string> = {};
  if (bearer) headers['Authorization'] = `Bearer ${bearer}`;

  let res: Response;
  try {
    res = await fetch(`${gatewayBase()}/api/v1/bookings?${params.toString()}`, {
      method: 'GET',
      headers,
    });
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') throw err;
    throw new JourneyApiError(
      'gateway_unreachable',
      'Could not reach the server. Check your connection and try again.',
      0,
    );
  }

  let data: unknown = null;
  try {
    data = await res.json();
  } catch {
    data = null;
  }

  if (!res.ok) {
    const envelope = data as Partial<ErrorEnvelope> | null;
    const code =
      typeof envelope?.code === 'string' ? envelope.code : 'unexpected_error';
    const message =
      typeof envelope?.message === 'string' && envelope.message.length > 0
        ? envelope.message
        : `Request failed (${res.status})`;
    throw new JourneyApiError(
      code,
      message,
      res.status,
      typeof envelope?.request_id === 'string'
        ? envelope.request_id
        : undefined,
    );
  }

  if (!data || typeof data !== 'object') throw invalidListResponse();
  const body = data as Record<string, unknown>;
  if (!Array.isArray(body['bookings']) || !body['bookings'].every(isWireRow)) {
    throw invalidListResponse();
  }
  // An absent next_cursor means "no more pages"; a wrong-typed one is a
  // malformed body and fails closed.
  const next = body['next_cursor'];
  if (next !== undefined && next !== null && typeof next !== 'string') {
    throw invalidListResponse();
  }
  return {
    bookings: body['bookings'] as BookingListWireRow[],
    next_cursor: typeof next === 'string' ? next : '',
  };
}

/** Wire row → pinned BookingListEntry, validating status at map time. */
function mapWireRow(row: BookingListWireRow): BookingListEntry {
  const status = row.status as BookingStatus;
  // statusLabel throws `unmapped_booking_status` for any unruled state:
  // one bad row fails the whole load rather than drawing a half-labeled list.
  statusLabel(status);
  return {
    id: row.booking_id,
    providerDisplayName: row.provider_id,
    serviceLabel: '',
    slotStartUtc: row.slot_start_utc,
    slotEndUtc: row.slot_end_utc,
    status,
  };
}

/**
 * Read the signed-in C-side actor's bookings through the seam.
 *
 * Follows the cursor to exhaustion and returns the full history in wire
 * order (the server orders `slot_start_utc DESC, id ASC`; the client does
 * not re-sort). `bearer` is sent verbatim; a null bearer omits the header
 * so the gateway's 401 envelope surfaces as the page's error state.
 */
export async function listBookings(
  bearer: string | null,
): Promise<BookingListEntry[]> {
  const entries: BookingListEntry[] = [];
  // `cursor` is the cursor just used; `nextCursor` is the server's answer.
  // The `initial` sentinel forces the first fetch (which sends no cursor).
  // A repeated cursor ends pagination instead of looping forever.
  let cursor = '';
  let nextCursor = 'initial';
  while (nextCursor !== '' && nextCursor !== cursor) {
    const requested = nextCursor === 'initial' ? '' : nextCursor;
    const page = await fetchBookingsPage(requested, bearer);
    for (const row of page.bookings) {
      entries.push(mapWireRow(row));
    }
    cursor = requested;
    nextCursor = page.next_cursor;
  }
  return entries;
}
