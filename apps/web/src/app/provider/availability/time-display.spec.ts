import gapFixture from '@/lib/booking/__fixtures__/dst-gap.json';
import overlapFixture from '@/lib/booking/__fixtures__/dst-overlap.json';
import type { UtcIso } from '@/lib/booking/timezone';

import {
  displayBlockWindow,
  displayOverrideWindow,
  providerTimezone,
} from './time-display';

/**
 * TKT-155a AC3 — the console's time-discipline helpers.
 *
 * The fixtures record the instant through `toDisplay` (`MM/DD/YYYY, HH:mm:ss`);
 * `displayOverrideWindow` renders its own pattern (`MM/dd/yyyy, HH:mm`). Same
 * instant, same zone — assert both agree by dropping the seconds field the
 * helper omits.
 *
 * This file is a `.spec.ts`, which `apps/web/tsconfig.json` excludes. That is
 * load-bearing: the app tsconfig's `include` matches no `.json`, so a JSON
 * import from a file the program does contain (a `.spec.tsx`) is a TS6307
 * project-structure error. Keep fixture imports in `.spec.ts` files only.
 */

/** Drop the `:ss` field `toDisplay` emits so it compares to the helper's pattern. */
function minutePattern(display: string): string {
  return display.replace(/, (\d{2}):(\d{2}):\d{2}$/, ', $1:$2');
}

describe('provider availability time-display helpers (TKT-155a AC3)', () => {
  it('AC3: the spring-forward gap fixture renders provider-local for every row', () => {
    for (const fixtureRow of gapFixture) {
      const rendered = displayOverrideWindow(
        {
          startUtc: fixtureRow.utc as UtcIso,
          endUtc: fixtureRow.utc as UtcIso,
        },
        fixtureRow.providerTz,
      );
      expect(rendered?.range).toBe(
        `${minutePattern(fixtureRow.expectedProviderDisplay)} – ${minutePattern(
          fixtureRow.expectedProviderDisplay,
        )}`,
      );
      expect(rendered?.timezone).toBe(fixtureRow.providerTz);
    }
  });

  it('AC3: the fall-back overlap fixture renders provider-local without ambiguity', () => {
    for (const fixtureRow of overlapFixture) {
      const rendered = displayOverrideWindow(
        {
          startUtc: fixtureRow.utc as UtcIso,
          endUtc: fixtureRow.utc as UtcIso,
        },
        fixtureRow.providerTz,
      );
      expect(rendered?.range).toBe(
        `${minutePattern(fixtureRow.expectedProviderDisplay)} – ${minutePattern(
          fixtureRow.expectedProviderDisplay,
        )}`,
      );
      expect(rendered?.timezone).toBe(fixtureRow.providerTz);
    }
  });

  it('AC3: weekly block windows render provider-local and reject a malformed wall clock', () => {
    expect(displayBlockWindow('09:00', '17:00')).toBe('09:00 – 17:00');
    expect(displayBlockWindow('25:00', '17:00')).toBeNull();
    expect(providerTimezone(undefined, null, 'Europe/London')).toBe(
      'Europe/London',
    );
    expect(providerTimezone(null, undefined)).toBe('America/New_York');
  });
});
