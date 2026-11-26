/**
 * TKT-155g — booking detail page specs.
 *
 * The read helpers are stubbed ONLY at their own seam
 * (`@/lib/booking/api`): no network, no bearer, no browser token cache.
 * `statusLabel` stays real via `requireActual`, so an unruled status still
 * fails closed. Route resolution is stubbed at `useParams`.
 *
 * Named cases are distinctive prefixes: each AC pass bar selects exactly
 * one case (Jest 30 exits 0 on a zero-match filter, so the bars also assert
 * numPassedTests === 1).
 */
import { render, screen } from '@testing-library/react';

let mockParams: { bookingId?: string | string[] } = {
  bookingId: 'booking-detail-1',
};

jest.mock('next/navigation', () => ({
  useParams: () => mockParams,
}));

const mockGetBooking = jest.fn();
const mockFetchProviderPublic = jest.fn();

jest.mock('@/lib/booking/api', () => {
  const actual = jest.requireActual('@/lib/booking/api');
  return {
    ...actual,
    getBooking: (...args: unknown[]) => mockGetBooking(...args),
    fetchProviderPublic: (...args: unknown[]) =>
      mockFetchProviderPublic(...args),
  };
});

import BookingDetailPage from './page';
import type { BookingView, ProviderPublicView } from '@/lib/booking/api';

/**
 * The ACTUAL body of GET /api/v1/bookings/:id after the reopened slice:
 * Gateway `readBooking` projects id, booking_id, provider_id, slot_start,
 * slot_end, status, created_at and the envelope. It deliberately carries no
 * consumer_id and no provider display name — mocking a fictional full
 * BookingView is what let the live `/providers/undefined/public` defect
 * through the original 17/17 green suite. The cast only satisfies the
 * helper's declared return type; the runtime object is the wire shape.
 */
const BOOKING_WIRE = {
  id: 'booking-detail-1',
  booking_id: 'booking-detail-1',
  provider_id: 'prov-detail-1',
  slot_start: '2026-11-05T10:00:00Z',
  slot_end: '2026-11-05T11:00:00Z',
  status: 'CONFIRMED',
  created_at: '2026-11-01T00:00:00Z',
};
const BOOKING = BOOKING_WIRE as unknown as BookingView;

/** A consumer handle the read contract never returns — assert it is absent. */
const ABSENT_CONSUMER_ID = 'ABCDEFGH-opaque-consumer-tail';

const PROVIDER: ProviderPublicView = {
  providerId: 'prov-detail-1',
  displayName: 'Sunrise Tutoring',
  serviceTypes: ['Math Tutoring'],
  avatarUrl: '',
  slotDurationMinutes: 60,
};

/** Mirror the pinned UTC renderer so the assertion itself pins the zone. */
function utcSlot(utc: string): string {
  return new Intl.DateTimeFormat('en-US', {
    hour: 'numeric',
    minute: '2-digit',
    timeZone: 'UTC',
  }).format(new Date(utc));
}

beforeEach(() => {
  mockParams = { bookingId: 'booking-detail-1' };
  mockGetBooking.mockReset();
  mockFetchProviderPublic.mockReset();
  mockGetBooking.mockResolvedValue(BOOKING);
  mockFetchProviderPublic.mockResolvedValue(PROVIDER);
});

describe('TKT-155g — booking detail page', () => {
  it('Booking detail shows provider and consumer participants', async () => {
    render(<BookingDetailPage />);

    expect(await screen.findByText('Sunrise Tutoring')).toBeDefined();
    expect(screen.getByText('You')).toBeDefined();

    // The read projection omits consumer_id — the consumer side is "You"
    // with no fabricated opaque handle, and no full id is invented either.
    const text = document.body.textContent ?? '';
    expect(text).not.toContain(ABSENT_CONSUMER_ID);
    expect(text).not.toContain('opaque-consumer-tail');

    expect(mockGetBooking).toHaveBeenCalledWith('booking-detail-1');
    expect(mockFetchProviderPublic).toHaveBeenCalledWith('prov-detail-1');
  });

  it('Booking detail shows status and UTC slot', async () => {
    render(<BookingDetailPage />);

    expect(await screen.findByText('Confirmed')).toBeDefined();

    const expected = `${utcSlot(BOOKING.slot_start)} – ${utcSlot(
      BOOKING.slot_end,
    )} UTC`;
    expect(screen.getByText(expected)).toBeDefined();
    // The window is the UTC rendering, not the raw wire timestamps.
    expect(document.body.textContent).not.toContain(BOOKING.slot_start);
  });

  it('Booking detail live-session entry navigates to the durable session', async () => {
    render(<BookingDetailPage />);

    const link = await screen.findByRole('link', {
      name: 'Start / Join live session',
    });
    expect(link.tagName).toBe('A');
    expect(link.hasAttribute('disabled')).toBe(false);
    expect(link.getAttribute('href')).toBe(
      `/session/${encodeURIComponent(BOOKING_WIRE.id)}`,
    );
    expect(
      screen.queryByText('Live sessions are not available yet.'),
    ).toBeNull();

    // The entry is a plain navigation: no session read or API call of its own.
    expect(mockGetBooking).toHaveBeenCalledTimes(1);
    expect(mockFetchProviderPublic).toHaveBeenCalledTimes(1);
  });

  it('Booking detail encodes the server booking id in the session href', async () => {
    mockGetBooking.mockResolvedValue({
      ...BOOKING_WIRE,
      id: 'room with spaces',
    });
    render(<BookingDetailPage />);

    const link = await screen.findByRole('link', {
      name: 'Start / Join live session',
    });
    expect(link.getAttribute('href')).toBe('/session/room%20with%20spaces');
  });

  it('Booking detail fails closed on a missing booking id without reading', async () => {
    mockParams = {};
    render(<BookingDetailPage />);

    expect(await screen.findByRole('alert')).toBeDefined();
    expect(mockGetBooking).not.toHaveBeenCalled();
    expect(mockFetchProviderPublic).not.toHaveBeenCalled();
    expect(
      screen.queryByRole('link', { name: 'Start / Join live session' }),
    ).toBeNull();
  });

  it('Booking detail fails closed when a read helper rejects', async () => {
    mockGetBooking.mockRejectedValue(new Error('unavailable'));
    render(<BookingDetailPage />);

    expect(await screen.findByRole('alert')).toBeDefined();
    expect(screen.queryByText('Sunrise Tutoring')).toBeNull();
  });

  it('Booking detail fails closed when provider id is missing', async () => {
    mockGetBooking.mockResolvedValue({
      ...BOOKING_WIRE,
      provider_id: undefined,
    });
    render(<BookingDetailPage />);

    expect(await screen.findByRole('alert')).toBeDefined();
    expect(mockGetBooking).toHaveBeenCalledWith('booking-detail-1');
    expect(mockFetchProviderPublic).not.toHaveBeenCalled();
    expect(screen.queryByText('Sunrise Tutoring')).toBeNull();
    expect(
      screen.queryByRole('link', { name: 'Start / Join live session' }),
    ).toBeNull();
  });
});
