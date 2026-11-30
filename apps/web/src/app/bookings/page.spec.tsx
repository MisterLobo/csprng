/**
 * TKT-307 — bookings list page spec.
 *
 * The data source is stubbed ONLY at the adapter seam
 * (`listBookings` in `@/lib/booking/list-bookings`): the real filter /
 * status-label helpers run unmocked (via `requireActual`), and the page
 * renders from the seam's pinned `BookingListEntry` shape. No backend
 * listing RPC exists yet, so the seam's production body fails closed;
 * that body is not exercised here beyond the error-state case.
 */
import { render, screen, fireEvent } from '@testing-library/react';

const mockListBookings = jest.fn();
const mockSimulateBookingPayment = jest.fn();

jest.mock('@/lib/booking/list-bookings', () => {
  const actual = jest.requireActual('@/lib/booking/list-bookings');
  return {
    ...actual,
    listBookings: (...args: unknown[]) => mockListBookings(...args),
  };
});

// The dev affordance is stubbed at the helper seam: no fetch, no bearer, no
// network in this suite. Everything else in the module stays real.
jest.mock('@/lib/booking/api', () => {
  const actual = jest.requireActual('@/lib/booking/api');
  return {
    ...actual,
    simulateBookingPayment: (...args: unknown[]) =>
      mockSimulateBookingPayment(...args),
  };
});

import BookingsPage from './page';
import {
  filterBookings,
  type BookingListEntry,
} from '@/lib/booking/list-bookings';

const PAST: BookingListEntry = {
  id: 'past-1',
  providerDisplayName: 'Past Provider',
  serviceLabel: 'Math Tutoring',
  slotStartUtc: '2020-01-01T10:00:00Z',
  slotEndUtc: '2020-01-01T11:00:00Z',
  status: 'CONFIRMED',
};

const FUTURE: BookingListEntry = {
  id: 'future-1',
  providerDisplayName: 'Future Provider',
  serviceLabel: 'Career Coaching',
  slotStartUtc: '2099-01-01T10:00:00Z',
  slotEndUtc: '2099-01-01T11:00:00Z',
  status: 'CONFIRMED',
};

const CANCELLED: BookingListEntry = {
  id: 'cancelled-1',
  providerDisplayName: 'Cancelled Provider',
  serviceLabel: 'Test Strategy',
  slotStartUtc: '2099-02-01T10:00:00Z',
  slotEndUtc: '2099-02-01T11:00:00Z',
  status: 'CANCELLED',
};

const EXPIRED: BookingListEntry = {
  id: 'expired-1',
  providerDisplayName: 'Expired Provider',
  serviceLabel: 'Test Strategy',
  slotStartUtc: '2099-02-01T10:00:00Z',
  slotEndUtc: '2099-02-01T11:00:00Z',
  status: 'EXPIRED',
};

const PENDING: BookingListEntry = {
  id: 'pending-1',
  providerDisplayName: 'Pending Provider',
  serviceLabel: 'Math Tutoring',
  slotStartUtc: '2099-03-01T10:00:00Z',
  slotEndUtc: '2099-03-01T11:00:00Z',
  status: 'PENDING',
};

const HELD: BookingListEntry = {
  ...FUTURE,
  id: 'held-1',
  providerDisplayName: 'Held Provider',
  status: 'HELD',
};

const DEV_PAYMENT_KEY = 'NEXT_PUBLIC_CSPRNG_DEV_PAYMENT';
let savedDevPayment: string | undefined;

beforeEach(() => {
  mockListBookings.mockReset();
  mockSimulateBookingPayment.mockReset();
  mockSimulateBookingPayment.mockResolvedValue({});
  savedDevPayment = process.env[DEV_PAYMENT_KEY];
  delete process.env[DEV_PAYMENT_KEY];
});

afterEach(() => {
  if (savedDevPayment === undefined) delete process.env[DEV_PAYMENT_KEY];
  else process.env[DEV_PAYMENT_KEY] = savedDevPayment;
});

describe('TKT-307 — bookings list page', () => {
  it('renders filter tabs, view toggle, empty state and New Booking link on an empty list', async () => {
    mockListBookings.mockResolvedValue([]);
    render(<BookingsPage />);

    for (const tab of ['All', 'Upcoming', 'Past', 'Cancelled']) {
      expect(screen.getByRole('tab', { name: tab })).toBeDefined();
    }
    for (const view of ['List', 'Week', 'Month']) {
      expect(screen.getByRole('tab', { name: view })).toBeDefined();
    }
    expect(await screen.findByText('No bookings in this view')).toBeDefined();
    const newBookings = screen.getAllByRole('link', { name: '+ New Booking' });
    expect(newBookings.length).toBeGreaterThanOrEqual(1);
    expect(newBookings[0]?.getAttribute('href')).toBe('/booking');
  });

  it('renders booking cards and filters client-side by tab', async () => {
    mockListBookings.mockResolvedValue([PAST, FUTURE, CANCELLED, EXPIRED]);
    render(<BookingsPage />);

    expect(await screen.findByText('Past Provider')).toBeDefined();
    expect(screen.getByText('Future Provider')).toBeDefined();
    expect(screen.getByText('Cancelled Provider')).toBeDefined();
    expect(screen.getByText('Expired Provider')).toBeDefined();
    expect(screen.getAllByText('Confirmed')).toHaveLength(2);
    expect(screen.getAllByText('Cancelled').length).toBeGreaterThanOrEqual(1);

    fireEvent.click(screen.getByRole('tab', { name: 'Upcoming' }));
    expect(screen.getByText('Future Provider')).toBeDefined();
    expect(screen.queryByText('Past Provider')).toBeNull();
    expect(screen.queryByText('Cancelled Provider')).toBeNull();
    expect(screen.queryByText('Expired Provider')).toBeNull();

    fireEvent.click(screen.getByRole('tab', { name: 'Past' }));
    expect(screen.getByText('Past Provider')).toBeDefined();
    expect(screen.queryByText('Future Provider')).toBeNull();
    expect(screen.queryByText('Expired Provider')).toBeNull();

    fireEvent.click(screen.getByRole('tab', { name: 'Cancelled' }));
    expect(screen.getByText('Cancelled Provider')).toBeDefined();
    expect(screen.getByText('Expired Provider')).toBeDefined();
    expect(screen.queryByText('Future Provider')).toBeNull();
  });

  it('filterBookings treats EXPIRED as Cancelled and pins the now boundary', () => {
    const now = new Date('2026-01-01T00:00:00Z');
    const atNow: BookingListEntry = {
      ...FUTURE,
      id: 'at-now',
      slotStartUtc: '2026-01-01T00:00:00Z',
    };

    // EXPIRED is cancelled-like under every date filter (matches statusLabel).
    expect(
      filterBookings([EXPIRED], 'Cancelled', now).map((e) => e.id),
    ).toEqual(['expired-1']);
    expect(filterBookings([EXPIRED], 'Upcoming', now)).toEqual([]);
    expect(filterBookings([EXPIRED], 'Past', now)).toEqual([]);

    // Boundary: starting exactly now has already started — Past, never Upcoming.
    expect(filterBookings([atNow], 'Upcoming', now)).toEqual([]);
    expect(filterBookings([atNow], 'Past', now).map((e) => e.id)).toEqual([
      'at-now',
    ]);
  });

  it('renders the error state with retry when the seam fails', async () => {
    mockListBookings.mockRejectedValue(new Error('unavailable'));
    render(<BookingsPage />);

    expect(await screen.findByRole('alert')).toBeDefined();
    expect(screen.getByRole('button', { name: 'Retry' })).toBeDefined();
    expect(screen.queryByText('No bookings in this view')).toBeNull();
  });

  it('renders the service badge only when serviceLabel is non-empty', async () => {
    const noLabel: BookingListEntry = {
      ...PAST,
      id: 'no-label',
      serviceLabel: '',
    };
    mockListBookings.mockResolvedValue([noLabel, FUTURE]);
    const { container } = render(<BookingsPage />);

    expect(await screen.findByText('Future Provider')).toBeDefined();
    // The violet pill belongs only to the entry carrying a label.
    const badges = container.querySelectorAll('.bg-violet-50');
    expect(badges).toHaveLength(1);
    expect(badges[0]?.textContent).toBe('Career Coaching');
  });

  it('renders the Continue to payment button only for PENDING entries', async () => {
    mockListBookings.mockResolvedValue([
      PENDING,
      HELD,
      FUTURE,
      CANCELLED,
      EXPIRED,
    ]);
    render(<BookingsPage />);

    const buttons = await screen.findAllByRole('link', {
      name: 'Continue to payment',
    });
    // HELD maps to the same "Pending" chip but is payment-in-flight, so it
    // must NEVER render the action; neither may any terminal status.
    expect(buttons).toHaveLength(1);
    expect(buttons[0]?.getAttribute('href')).toBe(
      '/bookings/pending-1/checkout',
    );
  });

  it('Continue to payment is keyboard reachable with its name from visible text', async () => {
    mockListBookings.mockResolvedValue([PENDING, HELD]);
    render(<BookingsPage />);

    const link = await screen.findByRole('link', {
      name: 'Continue to payment',
    });
    expect(link.tagName).toBe('A');
    expect(link.getAttribute('href')).toBe('/bookings/pending-1/checkout');
    expect(link.textContent).toBe('Continue to payment');
    // Native control: no tabIndex=-1, no drifting aria-label.
    expect(link.getAttribute('tabindex')).toBeNull();
    expect(link.getAttribute('aria-label')).toBeNull();
    // Both entries show the Pending chip; only the PENDING one has the link.
    expect(screen.getAllByText('Pending')).toHaveLength(2);
    expect(
      screen.getAllByRole('link', { name: 'Continue to payment' }),
    ).toHaveLength(1);
  });

  /**
   * TKT-156g — distinctive prefixes so each AC pass bar selects exactly one
   * case (Jest 30 exits 0 on a zero-match filter; the bars also assert that
   * numPassedTests === 1).
   */
  it('Simulate Payment button dev pending visible', async () => {
    process.env[DEV_PAYMENT_KEY] = '1';
    mockListBookings.mockResolvedValue([PENDING, HELD]);
    render(<BookingsPage />);

    const button = await screen.findByRole('button', {
      name: 'Simulate Payment',
    });
    expect(button).toBeDefined();
  });

  it('Simulate Payment button prod absent', async () => {
    delete process.env[DEV_PAYMENT_KEY];
    mockListBookings.mockResolvedValue([PENDING]);
    render(<BookingsPage />);

    await screen.findByText('Pending Provider');
    expect(
      screen.queryByRole('button', { name: 'Simulate Payment' }),
    ).toBeNull();
  });

  it('Simulate Payment button held absent', async () => {
    process.env[DEV_PAYMENT_KEY] = '1';
    mockListBookings.mockResolvedValue([HELD]);
    render(<BookingsPage />);

    await screen.findByText('Held Provider');
    expect(
      screen.queryByRole('button', { name: 'Simulate Payment' }),
    ).toBeNull();
  });

  it('Simulate Payment button confirmed absent', async () => {
    process.env[DEV_PAYMENT_KEY] = '1';
    mockListBookings.mockResolvedValue([FUTURE]);
    render(<BookingsPage />);

    await screen.findByText('Future Provider');
    expect(
      screen.queryByRole('button', { name: 'Simulate Payment' }),
    ).toBeNull();
  });

  /** TKT-155g: the row's detail link is the bare id path, never checkout. */
  it('Booking list links to detail', async () => {
    mockListBookings.mockResolvedValue([PENDING, FUTURE]);
    render(<BookingsPage />);

    const detailLink = await screen.findByRole('link', {
      name: 'Pending Provider',
    });
    expect(detailLink.tagName).toBe('A');
    expect(detailLink.getAttribute('href')).toBe('/bookings/pending-1');
    expect(detailLink.getAttribute('href')).not.toContain('/checkout');

    const checkoutLink = screen.getByRole('link', {
      name: 'Continue to payment',
    });
    expect(checkoutLink.getAttribute('href')).toBe(
      '/bookings/pending-1/checkout',
    );
  });
});
