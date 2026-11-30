import { HttpStatus } from '@nestjs/common';
import {
  AVAILABILITY_ALLOWLIST,
  AVAILABILITY_FORBIDDEN,
  AVAILABILITY_GENERIC_ERROR,
  AVAILABILITY_RETRY_AFTER_SECONDS,
  mapAvailabilityMachineCode,
} from './availability-error-allowlist';
import { mapBookingMachineCode } from '../booking/booking-error-allowlist';

/**
 * Availability-leg error allowlist (TKT-051a AC14, ADR-039 D11/D12a).
 *
 * The slots leg has its OWN closed vocabulary: every ordinary slots refusal
 * keeps a browser-visible code, the fail-closed 429 keeps its `Retry-After`,
 * and a booking-leg code can never become browser-visible through this leg.
 */
describe('Availability error allowlist (TKT-051a AC14)', () => {
  it('maps every availability machine code to its own browser-visible envelope', () => {
    expect(mapAvailabilityMachineCode('INVALID_WINDOW')).toEqual(
      AVAILABILITY_ALLOWLIST['INVALID_WINDOW'],
    );
    expect(mapAvailabilityMachineCode('INVALID_DATE').body.code).toBe(
      'invalid_date',
    );
    expect(mapAvailabilityMachineCode('INVALID_PAGE_SIZE').body.code).toBe(
      'invalid_page_size',
    );
    expect(mapAvailabilityMachineCode('PAGE_TOO_LARGE').body.code).toBe(
      'page_too_large',
    );
    expect(mapAvailabilityMachineCode('PROVIDER_REQUIRED').body.code).toBe(
      'provider_required',
    );
    expect(
      mapAvailabilityMachineCode('PROVIDER_TIMEZONE_INVALID').body.code,
    ).toBe('provider_timezone_invalid');
    expect(mapAvailabilityMachineCode('UNKNOWN_PARAM').body.code).toBe(
      'unknown_param',
    );
    expect(mapAvailabilityMachineCode('WINDOW_TOO_WIDE').body.code).toBe(
      'window_too_wide',
    );
    expect(mapAvailabilityMachineCode('INVALID_CURSOR').body.code).toBe(
      'invalid_cursor',
    );
    expect(mapAvailabilityMachineCode('AVAILABILITY_UNAVAILABLE').status).toBe(
      HttpStatus.SERVICE_UNAVAILABLE,
    );
  });

  it('keeps the fail-closed 429s as 429 with the domain Retry-After', () => {
    const limited = mapAvailabilityMachineCode('RATE_LIMITED');
    expect(limited.status).toBe(HttpStatus.TOO_MANY_REQUESTS);
    expect(limited.body.code).toBe('rate_limited');
    expect(limited.retryAfterSeconds).toBe(AVAILABILITY_RETRY_AFTER_SECONDS);

    const unavailable = mapAvailabilityMachineCode('RATE_LIMIT_UNAVAILABLE');
    expect(unavailable.status).toBe(HttpStatus.TOO_MANY_REQUESTS);
    expect(unavailable.body.code).toBe('rate_limit_unavailable');
    expect(unavailable.retryAfterSeconds).toBe(
      AVAILABILITY_RETRY_AFTER_SECONDS,
    );
    // A fail-closed limiter must never collapse to the generic 502.
    expect(unavailable).not.toEqual(AVAILABILITY_GENERIC_ERROR);
  });

  it('collapses the availability package’s single generic FORBIDDEN code', () => {
    expect(mapAvailabilityMachineCode('FORBIDDEN')).toEqual(
      AVAILABILITY_FORBIDDEN,
    );
  });

  it('is PER LEG: a booking-leg code is not browser-visible through the slots leg', () => {
    // The booking leg knows SLOT_UNAVAILABLE; the availability leg does not.
    expect(mapAvailabilityMachineCode('SLOT_UNAVAILABLE')).toEqual(
      AVAILABILITY_GENERIC_ERROR,
    );
    expect(mapBookingMachineCode('SLOT_UNAVAILABLE').body.code).toBe(
      'slot_unavailable',
    );
    // And an arbitrary/unknown code is generic, never echoed.
    expect(mapAvailabilityMachineCode('BOOKING_NOT_FOUND')).toEqual(
      AVAILABILITY_GENERIC_ERROR,
    );
    expect(mapAvailabilityMachineCode(undefined)).toEqual(
      AVAILABILITY_GENERIC_ERROR,
    );
    const serialized = JSON.stringify(
      mapAvailabilityMachineCode('SLOT_UNAVAILABLE: taken'),
    );
    expect(serialized).not.toContain('SLOT_UNAVAILABLE');
  });

  it('parses a prefixed gRPC message by its leading machine code', () => {
    expect(
      mapAvailabilityMachineCode('INVALID_CURSOR: cursor is not valid'),
    ).toEqual(AVAILABILITY_ALLOWLIST['INVALID_CURSOR']);
  });
});
