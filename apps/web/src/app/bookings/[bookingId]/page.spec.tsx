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

import BookingDetailPage, { joinWindowVisible } from './page';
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
      name: 'Join live session',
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
      name: 'Join live session',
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
      screen.queryByRole('link', { name: 'Join live session' }),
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
      screen.queryByRole('link', { name: 'Join live session' }),
    ).toBeNull();
  });
});

describe('TKT-207ad — join-only near-slot UI', () => {
  it('Join-only affordance', async () => {
    render(<BookingDetailPage />);

    const link = await screen.findByRole('link', { name: 'Join live session' });
    expect(link.tagName).toBe('A');
    expect(link.textContent).toBe('Join live session');
    expect(link.getAttribute('href')).toBe(
      `/session/${encodeURIComponent(BOOKING_WIRE.id)}`,
    );
    expect(screen.queryByRole('link', { name: /Start/ })).toBeNull();
  });

  it('near-slot visibility 5m production injected clock', () => {
    const start = new Date(BOOKING_WIRE.slot_start).getTime();
    const end = new Date(BOOKING_WIRE.slot_end).getTime();
    // Product pin: 5 minutes, closed interval [slot_start - 5m, slot_end].
    const lead = 5 * 60 * 1000;
    const visibleAt = (iso: string, nowIso: string): boolean =>
      joinWindowVisible(iso, BOOKING_WIRE.slot_end, new Date(nowIso), true);

    expect(
      visibleAt(BOOKING_WIRE.slot_start, new Date(start - lead).toISOString()),
    ).toBe(true);
    expect(
      visibleAt(
        BOOKING_WIRE.slot_start,
        new Date(start - lead - 1).toISOString(),
      ),
    ).toBe(false);
    expect(
      visibleAt(BOOKING_WIRE.slot_start, new Date(start).toISOString()),
    ).toBe(true);
    expect(
      visibleAt(BOOKING_WIRE.slot_start, new Date(end).toISOString()),
    ).toBe(true);
    expect(
      visibleAt(BOOKING_WIRE.slot_start, new Date(end + 1).toISOString()),
    ).toBe(false);
  });

  it('Join-only label no Start wording cited', async () => {
    render(<BookingDetailPage />);

    const link = await screen.findByRole('link', { name: 'Join live session' });
    expect(link.textContent).toEqual('Join live session');
    expect(screen.queryByText(/Start \/ Join/)).toBeNull();
    expect(screen.queryByRole('link', { name: /Start/ })).toBeNull();
  });

  it('no admission control fetch added cited', async () => {
    const originalFetch = globalThis.fetch;
    const fetchSpy = jest.fn();
    globalThis.fetch = fetchSpy;
    try {
      render(<BookingDetailPage />);

      const link = await screen.findByRole('link', {
        name: 'Join live session',
      });
      expect(link.getAttribute('href')).toBe(
        `/session/${encodeURIComponent(BOOKING_WIRE.id)}`,
      );
      expect(mockGetBooking).toHaveBeenCalledTimes(1);
      expect(mockFetchProviderPublic).toHaveBeenCalledTimes(1);
      expect(fetchSpy).not.toHaveBeenCalled();
    } finally {
      globalThis.fetch = originalFetch;
    }
  });

  it('no full consumer id in DOM cited', async () => {
    mockGetBooking.mockResolvedValue({
      ...BOOKING_WIRE,
      consumer_id: ABSENT_CONSUMER_ID,
    });
    render(<BookingDetailPage />);

    expect(await screen.findByText('Sunrise Tutoring')).toBeDefined();
    const text = document.body.textContent ?? '';
    expect(text).toContain(ABSENT_CONSUMER_ID.slice(0, 8));
    expect(text).not.toContain(ABSENT_CONSUMER_ID);
    expect(text).not.toContain('opaque-consumer-tail');
  });

  it('Join affordance dev always rendered production gate off', async () => {
    const farSlot = new Date(
      new Date(BOOKING_WIRE.slot_end).getTime() + 24 * 60 * 60 * 1000,
    ).toISOString();
    mockGetBooking.mockResolvedValue({
      ...BOOKING_WIRE,
      slot_start: farSlot,
      slot_end: farSlot,
    });
    // The same slot is outside the production window: the always-render
    // behavior below can only come from the non-production gate.
    expect(
      joinWindowVisible(
        farSlot,
        farSlot,
        new Date(new Date(farSlot).getTime() + 24 * 60 * 60 * 1000),
        true,
      ),
    ).toBe(false);
    expect(process.env.NODE_ENV).not.toBe('production');

    render(<BookingDetailPage />);
    const link = await screen.findByRole('link', { name: 'Join live session' });
    expect(link.getAttribute('href')).toBe(
      `/session/${encodeURIComponent(BOOKING_WIRE.id)}`,
    );
  });

  it('no admission control change', async () => {
    mockGetBooking.mockResolvedValue({
      ...BOOKING_WIRE,
      id: 'room with spaces',
    });
    render(<BookingDetailPage />);

    const link = await screen.findByRole('link', { name: 'Join live session' });
    // Server-derived booking id remains the room id; no mint/session-row
    // seam exists on this surface, so the two read helpers stay the only calls.
    expect(link.getAttribute('href')).toBe('/session/room%20with%20spaces');
    expect(link.hasAttribute('disabled')).toBe(false);
    expect(mockGetBooking).toHaveBeenCalledTimes(1);
    expect(mockFetchProviderPublic).toHaveBeenCalledTimes(1);
  });

  it('masked consumer id', async () => {
    render(<BookingDetailPage />);

    expect(await screen.findByText('Sunrise Tutoring')).toBeDefined();
    expect(screen.getByText('You')).toBeDefined();
    // The read projection carries no consumer_id: no fabricated suffix.
    const text = document.body.textContent ?? '';
    expect(text).not.toContain(ABSENT_CONSUMER_ID);
    expect(text).not.toContain('opaque-consumer-tail');
  });
});
