import { BookingStatus } from '../proto/csprng/booking/v1/booking';
import {
  BROWSER_BOOKING_STATUSES,
  BookingStatusTranslationError,
  projectBookingStatus,
  translateBookingStatus,
} from './booking-status';

/**
 * Booking status translation (TKT-051a AC24, ADR-039 D6f).
 *
 * The browser sees the bare union the UI already switches on — never a
 * `BOOKING_STATUS_` prefixed proto member. An unset/unknown status is
 * UNKNOWABLE: it REFUSES rather than guessing.
 */
describe('Booking status translation (TKT-051a AC24)', () => {
  it('translates every defined proto status to the browser’s bare union', () => {
    const pairs: Array<[BookingStatus, string]> = [
      [BookingStatus.BOOKING_STATUS_PENDING, 'PENDING'],
      [BookingStatus.BOOKING_STATUS_HELD, 'HELD'],
      [BookingStatus.BOOKING_STATUS_CONFIRMED, 'CONFIRMED'],
      [BookingStatus.BOOKING_STATUS_EXPIRED, 'EXPIRED'],
      [BookingStatus.BOOKING_STATUS_CANCELLED, 'CANCELLED'],
      [BookingStatus.BOOKING_STATUS_RELEASED, 'RELEASED'],
      [BookingStatus.BOOKING_STATUS_COMPLETED, 'COMPLETED'],
      [BookingStatus.BOOKING_STATUS_NO_SHOW, 'NO_SHOW'],
    ];

    for (const [proto, browser] of pairs) {
      expect(translateBookingStatus(proto)).toBe(browser);
      expect(BROWSER_BOOKING_STATUSES).toContain(browser);
      // The proto's member name never leaks to the browser.
      expect(translateBookingStatus(proto)).not.toContain('BOOKING_STATUS_');
    }
  });

  it('TestBookingStatusTranslationRefusesUnset refuses an unset status instead of defaulting', () => {
    expect(() =>
      translateBookingStatus(BookingStatus.BOOKING_STATUS_UNSPECIFIED),
    ).toThrow(BookingStatusTranslationError);
    expect(() => translateBookingStatus(BookingStatus.UNRECOGNIZED)).toThrow(
      BookingStatusTranslationError,
    );
    expect(() => translateBookingStatus(999)).toThrow(
      BookingStatusTranslationError,
    );
    expect(() => translateBookingStatus(undefined)).toThrow(
      BookingStatusTranslationError,
    );
    expect(() => translateBookingStatus(null)).toThrow(
      BookingStatusTranslationError,
    );
    // The unset/unknown NAMES are refused too, never normalised to a neighbour.
    expect(() =>
      translateBookingStatus('BOOKING_STATUS_UNSPECIFIED' as any),
    ).toThrow(BookingStatusTranslationError);
    expect(() => translateBookingStatus('UNRECOGNIZED' as any)).toThrow(
      BookingStatusTranslationError,
    );
  });

  it('projectBookingStatus rejects an absent view and translates otherwise', () => {
    expect(() => projectBookingStatus(undefined)).toThrow(
      BookingStatusTranslationError,
    );
    expect(
      projectBookingStatus({ status: BookingStatus.BOOKING_STATUS_HELD }),
    ).toEqual({ status: 'HELD' });
    // A malformed row REFUSES: it never becomes a guess.
    expect(() =>
      projectBookingStatus({
        status: BookingStatus.BOOKING_STATUS_UNSPECIFIED,
      }),
    ).toThrow(BookingStatusTranslationError);
  });
});
