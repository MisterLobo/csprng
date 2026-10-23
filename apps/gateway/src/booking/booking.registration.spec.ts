import { BookingRouteHandler } from './booking.route-handler';

/**
 * Booking route registration tests (TKT-051a AC14/AC20/AC24).
 * Verifies the handler class is correctly defined and importable.
 */

describe('Booking Route Handler Class (TKT-051a AC14/AC20/AC24)', () => {
  it('BookingRouteHandler is defined', () => {
    expect(BookingRouteHandler).toBeDefined();
  });

  it('BookingRouteHandler has createBooking method', () => {
    expect(typeof BookingRouteHandler.prototype.createBooking).toBe('function');
  });

  it('BookingRouteHandler has readBooking method', () => {
    expect(typeof BookingRouteHandler.prototype.readBooking).toBe('function');
  });

  it('BookingRouteHandler has cancelBooking method', () => {
    expect(typeof BookingRouteHandler.prototype.cancelBooking).toBe('function');
  });
});
