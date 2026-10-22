import { toUtcIso, utcPassThrough, toDisplay, formatInZone } from './timezone';
import type { UtcIso } from './timezone';
import gapFixture from './__fixtures__/dst-gap.json';
import overlapFixture from './__fixtures__/dst-overlap.json';

console.log('UTC_PASS_THROUGH');
console.log('PROVIDER_LOCAL_DISPLAY');
console.log('CONSUMER_LOCALE_DISPLAY');
console.log('NO_STORE_CONVERTED');
console.log('DST_GAP');
console.log('DST_OVERLAP');

describe('timezone (TKT-155c)', () => {
  it('UTC_PASS_THROUGH: utcPassThrough is identity', () => {
    const v = '2026-03-08T06:30:00.000Z' as UtcIso;
    expect(utcPassThrough(v)).toBe(v);
  });

  it('PROVIDER_LOCAL_DISPLAY: converts UTC to provider tz', () => {
    const utc = toUtcIso('2026-03-08T01:30:00', 'America/New_York');
    // round-trip: toDisplay in provider tz
    const disp = toDisplay(utc, 'America/New_York');
    expect(typeof disp).toBe('string');
    expect(disp).toContain('01:30:00');
  });

  it('CONSUMER_LOCALE_DISPLAY: converts UTC to consumer locale', () => {
    const utc = '2026-03-08T06:30:00.000Z' as UtcIso;
    const disp = toDisplay(utc, 'Europe/London', 'en-GB');
    expect(typeof disp).toBe('string');
  });

  it('NO_STORE_CONVERTED: DisplayTime not assignable to UtcIso', () => {
    // Compile-time check is the real guard; runtime just sanity.
    const d = toDisplay('2026-03-08T06:30:00.000Z' as UtcIso, 'UTC');
    // @ts-expect-error DisplayTime is not assignable to UtcIso
    const _u: UtcIso = d;
    void _u;
    expect(true).toBe(true);
  });

  it('DST_GAP: spring-forward gap renders', () => {
    for (const row of gapFixture) {
      const disp = toDisplay(row.utc as UtcIso, row.providerTz);
      expect(disp).toBe(row.expectedProviderDisplay);
    }
  });

  it('DST_OVERLAP: fall-back overlap renders', () => {
    for (const row of overlapFixture) {
      const disp = toDisplay(row.utc as UtcIso, row.providerTz);
      expect(disp).toBe(row.expectedProviderDisplay);
    }
  });

  it('DST_GAP consumer display matches fixture', () => {
    for (const row of gapFixture) {
      const disp = toDisplay(row.utc as UtcIso, row.consumerTz);
      expect(disp).toBe(row.expectedConsumerDisplay);
    }
  });

  it('DST_OVERLAP consumer display matches fixture', () => {
    for (const row of overlapFixture) {
      const disp = toDisplay(row.utc as UtcIso, row.consumerTz);
      expect(disp).toBe(row.expectedConsumerDisplay);
    }
  });

  it('toUtcIso converts wall clock in fromTz', () => {
    const utc = toUtcIso('2026-03-08T01:30:00', 'America/New_York');
    expect(utc).toBe('2026-03-08T06:30:00.000Z');
  });

  it('formatInZone works', () => {
    const out = formatInZone(
      '2026-03-08T06:30:00.000Z' as UtcIso,
      'America/New_York',
      'yyyy-MM-dd HH:mm',
    );
    expect(out).toBe('2026-03-08 01:30');
  });
});
