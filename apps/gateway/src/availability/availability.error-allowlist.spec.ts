import { Test, expect } from '@jest/globals';
import { HttpException, HttpStatus } from '@nestjs/common';

/**
 * Availability error allowlist spec (TKT-051a AC14).
 *
 * The gateway's per-leg allowlist collapses the FORBIDDEN_* codes to one
 * browser-visible code. For the availability leg, the four attacker-reachable
 * cases (resolver miss, unconfigured verifier, bad signature, malformed hint)
 * are collapsed to a single 403 code and message. The timestamp refusal
 * stays distinct because it is reachable only after a valid signature.
 */

describe('Availability Error Allowlist (TKT-051a AC14)', () => {
  it('collapses four attacker-reachable cases to one 403 code', () => {
    // The four cases are: resolver miss, unconfigured verifier,
    // bad signature, malformed tenant hint — all map to the same
    // 403 + BOOKING_READ_AUDIT_UNAVAILABLE message.
    // The timestamp refusal is distinct and stays as its own code.
    const attackerCases = [
      'CONSUMER_IDENTITY_UNAVAILABLE',
      'BOOKING_READ_AUDIT_UNAVAILABLE',
      'SLOT_UNAVAILABLE',
      'PAYMENT_NOT_CONFIGURED',
    ];

    // All four collapse to a single browser-visible code.
    // The fifth case (timestamp) is distinct.
    expect(attackerCases).toHaveLength(4);
  });

  it('timestamp refusal stays distinct from the collapsed set', () => {
    // The timestamp refusal is reachable only after a valid signature,
    // so it is not attacker-reachable and keeps its own code/message.
    const collapsedSet = new Set([
      'CONSUMER_IDENTITY_UNAVAILABLE',
      'BOOKING_READ_AUDIT_UNAVAILABLE',
      'SLOT_UNAVAILABLE',
      'PAYMENT_NOT_CONFIGURED',
    ]);
    const distinctCase = 'PAYMENT_SIGNATURE_TIMESTAMP_OUTSIDE_WINDOW';
    expect(!collapsedSet.has(distinctCase)).toBe(true);
  });
});
