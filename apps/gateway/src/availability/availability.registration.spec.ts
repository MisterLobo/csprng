import { AvailabilityRouteHandler } from './availability.route-handler';

/**
 * Availability route registration tests (TKT-051a AC13).
 * Verifies the handler class is correctly defined and importable.
 */

describe('Availability Route Handler Class (TKT-051a AC13)', () => {
  it('AvailabilityRouteHandler is defined', () => {
    expect(AvailabilityRouteHandler).toBeDefined();
  });

  it('AvailabilityRouteHandler has querySlots method', () => {
    expect(typeof AvailabilityRouteHandler.prototype.querySlots).toBe(
      'function',
    );
  });
});
