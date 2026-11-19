/**
 * TKT-316z — plan-catalog pure-function suite: the render model for
 * the billing rail. Deterministic, no network, no clock.
 */
import {
  classForPlanKey,
  formatMinor,
  planKeyForClass,
  priceFor,
  verifiedRows,
  type PlanPriceRow,
} from './plan-catalog';

const row = (over: Partial<PlanPriceRow>): PlanPriceRow => ({
  plan_key: 'pro',
  verdict: 'verified',
  price_id: 'price_1',
  unit_amount_minor: 4900,
  currency: 'usd',
  interval: 'month',
  created_at: '2026-11-19T00:00:00Z',
  ...over,
});

describe('planKeyForClass / classForPlanKey', () => {
  it('maps the three classes to the four wire keys', () => {
    expect(planKeyForClass('Pro', 'monthly')).toBe('pro');
    expect(planKeyForClass('Scale', 'monthly')).toBe('scale');
    expect(planKeyForClass('Enterprise', 'monthly')).toBe('enterprise-monthly');
    expect(planKeyForClass('Enterprise', 'annual')).toBe('enterprise-annual');
  });

  it('round-trips every wire key back to its class', () => {
    expect(classForPlanKey('pro')).toEqual({
      planClass: 'Pro',
      cadence: 'monthly',
    });
    expect(classForPlanKey('scale')).toEqual({
      planClass: 'Scale',
      cadence: 'monthly',
    });
    expect(classForPlanKey('enterprise-monthly')).toEqual({
      planClass: 'Enterprise',
      cadence: 'monthly',
    });
    expect(classForPlanKey('enterprise-annual')).toEqual({
      planClass: 'Enterprise',
      cadence: 'annual',
    });
  });

  it('refuses unknown keys instead of guessing', () => {
    expect(classForPlanKey('enterprise')).toBeNull();
    expect(classForPlanKey('starter')).toBeNull();
    expect(classForPlanKey('free')).toBeNull();
  });
});

describe('verifiedRows', () => {
  it('keeps only verdict=verified rows with a complete envelope', () => {
    const rows = [
      row({ plan_key: 'pro' }),
      row({ plan_key: 'scale', verdict: 'unverified' }),
      row({
        plan_key: 'enterprise-monthly',
        unit_amount_minor: null,
        currency: null,
        interval: null,
      }),
      row({
        plan_key: 'enterprise-annual',
        unit_amount_minor: 499000,
        currency: 'usd',
        interval: 'year',
      }),
    ];
    const kept = verifiedRows(rows);
    expect(kept.map((r) => r.plan_key)).toEqual([
      'pro',
      'enterprise-monthly', // amount NULL ⇒ envelope NULL — legal verdict-only shape
      'enterprise-annual',
    ]);
  });

  it('discards partial envelopes (mirrors the DDL biconditional)', () => {
    const rows = [
      row({ plan_key: 'pro', currency: null }), // amount present, currency missing
      row({ plan_key: 'scale', interval: null }), // amount present, interval missing
      row({
        plan_key: 'enterprise-monthly',
        unit_amount_minor: null,
        currency: 'usd',
        interval: 'month',
      }), // amount absent, envelope present
      row({
        plan_key: 'enterprise-annual',
        unit_amount_minor: null,
        currency: null,
        interval: 'month',
      }), // amount absent, interval present
    ];
    expect(verifiedRows(rows)).toEqual([]);
  });
});

describe('priceFor', () => {
  const rows = [
    row({ plan_key: 'pro' }),
    row({ plan_key: 'enterprise-annual', interval: 'year' }),
  ];

  it('returns the verified row for the key', () => {
    expect(priceFor(rows, 'pro')?.unit_amount_minor).toBe(4900);
    expect(priceFor(rows, 'enterprise-annual')?.interval).toBe('year');
  });

  it('returns null for keys with no verified row — never a substitute', () => {
    expect(priceFor(rows, 'scale')).toBeNull();
    expect(priceFor([], 'pro')).toBeNull();
  });
});

describe('formatMinor', () => {
  it('formats USD minor units', () => {
    expect(formatMinor(4900, 'usd')).toBe('$49.00');
    expect(formatMinor(499000, 'usd')).toBe('$4,990.00');
  });

  it('falls back to a plain rendering for unknown currencies', () => {
    expect(formatMinor(100, 'xbt')).toContain('1.00');
  });
});
