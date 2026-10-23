import { HttpStatus } from '@nestjs/common';
import {
  BOOKING_ALLOWLIST,
  BOOKING_FORBIDDEN_CODES,
  BOOKING_GENERIC_ERROR,
  COLLAPSED_FORBIDDEN,
  PAYMENT_COLLAPSED_REFUSAL,
  PAYMENT_TIMESTAMP_REFUSAL,
  collapsePaymentFailure,
  mapBookingMachineCode,
  mapPaymentRefusal,
} from './booking-error-allowlist';

/**
 * Booking-leg error allowlist (TKT-051a AC14, ADR-039 D11/D12/D12a/D12b).
 *
 * These are BEHAVIORAL assertions over the production mapper — not vacuous
 * shape checks. The bar is that a downstream refusal becomes a closed,
 * non-oracle browser envelope and that no two forbidden reasons are
 * distinguishable.
 */
describe('Booking error allowlist (TKT-051a AC14)', () => {
  it('collapses all five FORBIDDEN_* machine codes to ONE browser-visible code', () => {
    expect(BOOKING_FORBIDDEN_CODES).toHaveLength(5);
    const mapped = BOOKING_FORBIDDEN_CODES.map((code) =>
      mapBookingMachineCode(code),
    );
    for (const result of mapped) {
      expect(result).toEqual(COLLAPSED_FORBIDDEN);
      expect(result.status).toBe(HttpStatus.FORBIDDEN);
      expect(result.body.code).toBe('forbidden');
    }
    // No forbidden reason is distinguishable from another.
    expect(new Set(mapped.map((r) => JSON.stringify(r))).size).toBe(1);
    // The machine codes never leak into the browser body.
    const serialized = JSON.stringify(mapped);
    for (const code of BOOKING_FORBIDDEN_CODES) {
      expect(serialized).not.toContain(code);
    }
  });

  it('maps a prefixed gRPC message ("<CODE>: <message>") by its machine code', () => {
    expect(mapBookingMachineCode('SLOT_UNAVAILABLE: window taken')).toEqual(
      BOOKING_ALLOWLIST['SLOT_UNAVAILABLE'],
    );
    expect(
      mapBookingMachineCode('FORBIDDEN_ROLE: resolver unavailable'),
    ).toEqual(COLLAPSED_FORBIDDEN);
  });

  it('preserves the codes the browser branches on', () => {
    expect(mapBookingMachineCode('SLOT_UNAVAILABLE').body.code).toBe(
      'slot_unavailable',
    );
    expect(mapBookingMachineCode('IDEMPOTENCY_KEY_CONFLICT').body.code).toBe(
      'idempotency_key_conflict',
    );
    expect(mapBookingMachineCode('IDEMPOTENCY_KEY_NOT_OPAQUE').body.code).toBe(
      'idempotency_key_not_opaque',
    );
    expect(mapBookingMachineCode('BOOKING_NOT_FOUND').body.code).toBe(
      'booking_not_found',
    );
    expect(mapBookingMachineCode('BOOKING_ENVELOPE_UNSUPPORTED').status).toBe(
      HttpStatus.UNPROCESSABLE_ENTITY,
    );
    expect(mapBookingMachineCode('BOOKING_READ_AUDIT_UNAVAILABLE').status).toBe(
      HttpStatus.SERVICE_UNAVAILABLE,
    );
  });

  it('maps an unlisted downstream code to the generic upstream_error / 502', () => {
    expect(mapBookingMachineCode('SOMETHING_NOT_IN_THE_TABLE')).toEqual(
      BOOKING_GENERIC_ERROR,
    );
    expect(mapBookingMachineCode(undefined)).toEqual(BOOKING_GENERIC_ERROR);
    expect(mapBookingMachineCode('')).toEqual(BOOKING_GENERIC_ERROR);
    expect(
      mapBookingMachineCode('SOMETHING_NOT_IN_THE_TABLE: raw detail'),
    ).toEqual(BOOKING_GENERIC_ERROR);
  });

  it('collapses the FOUR attacker-reachable payment cases to ONE refusal', () => {
    const attackerReachable = [
      'resolver_miss',
      'unconfigured_verifier',
      'bad_signature',
      'malformed_tenant_hint',
    ] as const;

    const mapped = attackerReachable.map((reason) => mapPaymentRefusal(reason));
    for (const result of mapped) {
      expect(result).toEqual(PAYMENT_COLLAPSED_REFUSAL);
      expect(result.status).toBe(HttpStatus.FORBIDDEN);
      expect(result.body.code).toBe('payment_signature_invalid');
      expect(result.body.message).toBe('payment signal signature is not valid');
    }
    // All four are indistinguishable.
    expect(new Set(mapped.map((r) => JSON.stringify(r))).size).toBe(1);
  });

  it('keeps the timestamp refusal DISTINCT (reachable only after a valid signature)', () => {
    expect(mapPaymentRefusal('timestamp_out_of_tolerance')).toEqual(
      PAYMENT_TIMESTAMP_REFUSAL,
    );
    expect(
      collapsePaymentFailure(
        new Error('PAYMENT_TIMESTAMP_OUT_OF_TOLERANCE: outside the window'),
      ),
    ).toEqual(PAYMENT_TIMESTAMP_REFUSAL);
    expect(PAYMENT_TIMESTAMP_REFUSAL.body.code).not.toBe(
      PAYMENT_COLLAPSED_REFUSAL.body.code,
    );
    // A bad signature stays in the collapsed set, never the timestamp one.
    expect(
      collapsePaymentFailure(
        new Error(
          'PAYMENT_SIGNATURE_INVALID: payment signal signature is not valid',
        ),
      ),
    ).toEqual(PAYMENT_COLLAPSED_REFUSAL);
  });
});
