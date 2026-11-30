import { toUtcIso, utcPassThrough, toDisplay, formatInZone } from './timezone';
import type { DisplayTime, UtcIso } from './timezone';
import gapFixture from './__fixtures__/dst-gap.json';
import overlapFixture from './__fixtures__/dst-overlap.json';

/**
 * TKT-155c timezone discipline (TKT-155a consumes these helpers for
 * provider-local display).
 *
 * Every assertion below is a value assertion against the DST fixtures or an
 * explicit expected string. There are no output markers in this file.
 */

describe('timezone (TKT-155c)', () => {
  it('utcPassThrough is identity', () => {
    const v = '2026-03-08T06:30:00.000Z' as UtcIso;
    expect(utcPassThrough(v)).toBe(v);
  });

  it('PROVIDER_LOCAL_DISPLAY: converts UTC to provider tz', () => {
    const utc = toUtcIso('2026-03-08T01:30:00', 'America/New_York');
    const disp = toDisplay(utc, 'America/New_York');
    expect(disp).toContain('01:30:00');
    expect(disp).toBe('03/08/2026, 01:30:00');
  });

  it('CONSUMER_LOCALE_DISPLAY: converts UTC to consumer locale', () => {
    const utc = '2026-03-08T06:30:00.000Z' as UtcIso;
    const disp = toDisplay(utc, 'Europe/London', 'en-GB');
    expect(disp).toContain('06:30:00');
  });

  it('NO_STORE_CONVERTED: DisplayTime not assignable to UtcIso', () => {
    const d = toDisplay('2026-03-08T06:30:00.000Z' as UtcIso, 'UTC');
    // Compile-time check is the real guard: the next line must not compile.
    // @ts-expect-error DisplayTime is not assignable to UtcIso
    const _u: UtcIso = d;
    void _u;
  });

  it('DST_GAP: spring-forward gap renders provider-local per fixture', () => {
    for (const row of gapFixture) {
      const disp = toDisplay(row.utc as UtcIso, row.providerTz);
      expect(disp).toBe(row.expectedProviderDisplay);
    }
  });

  it('DST_OVERLAP: fall-back overlap renders provider-local per fixture', () => {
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

  it('toUtcIso resolves a spring-forward gap to the post-transition side', () => {
    // 2026-03-08 02:30 America/New_York does not exist (spring forward).
    const utc = toUtcIso('2026-03-08T02:30:00', 'America/New_York');
    // Probe maps the non-existent wall clock to the EDT side → 07:30Z.
    expect(utc).toBe('2026-03-08T07:30:00.000Z');
  });

  it('toUtcIso resolves a fall-back overlap to the first (EDT) occurrence', () => {
    // 2026-11-01 01:30 America/New_York occurs twice (EDT then EST).
    const utc = toUtcIso('2026-11-01T01:30:00', 'America/New_York');
    // Probe maps the ambiguous wall clock to the first (EDT) side → 05:30Z.
    expect(utc).toBe('2026-11-01T05:30:00.000Z');
  });

  it('formatInZone renders an explicit provider-local pattern', () => {
    const out = formatInZone(
      '2026-03-08T06:30:00.000Z' as UtcIso,
      'America/New_York',
      'yyyy-MM-dd HH:mm',
    );
    expect(out).toBe('2026-03-08 01:30');
  });

  it('formatInZone returns a DisplayTime, never a storage value', () => {
    const out: DisplayTime = formatInZone(
      '2026-03-08T06:30:00.000Z' as UtcIso,
      'UTC',
      'HH:mm',
    );
    expect(out).toBe('06:30');
  });
});
