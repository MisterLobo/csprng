/**
 * Time-window resolution contract (TKT-106a time-window slice, 2026-10-19).
 *
 * Fully offline and fully deterministic: `now` and `timeZone` are INJECTED, so
 * no case here depends on the ambient clock or the machine's zone.
 *
 * The bounds every case is measured against come from landed code, not
 * preference:
 * - `apps/core/internal/availability/slots.go:34-38` returns `[]` — silently,
 *   no error — when the two `calendarDateUTC` truncations land on the SAME
 *   calendar date. `calendarDateUTC` (`validation.go:371-373`) reads the
 *   bound's OWN local `Year/Month/Day`, so a local-day crossing is a crossing;
 *   see `slotsCalendarDate` below and the divergence test under TW3.
 * - `apps/core/internal/schedule/engine.go:126` parses both bounds with
 *   `time.Parse(time.RFC3339, …)`, so both must be offset-qualified;
 *   `toISOString()` forces UTC and would shift a Manila client by a day.
 * - `proto/csprng/search/v1/search.proto:88` — `TimeWindow{start, end}`, the
 *   shape the resolved window mirrors.
 */
import {
  extractDateTime,
  resolveTimeZoneId,
  resolveTimeWindow,
  HF_INTENT_PARSER_EMBEDDING_DIM,
  HfExtractorFn,
  HfTransformersModule,
  __setHfIntentParserImporterForTests,
  __resetHfIntentParserCacheForTests,
} from './hf-intent-parser';
import type { HfIntentConfidence } from './hf-intent-parser';
import {
  ENVELOPE_FIELD_DISPOSITIONS,
  LEXICAL_FALLBACK_MODEL_VERSION,
  formatEnvelopeWithConfidence,
  runClientPipeline,
} from './client-pipeline';
import type { PipelinePayload } from './client-pipeline';

/** Wednesday 2026-10-14, 17:00 in Asia/Manila (05:00 in America/New_York). */
const NOW = new Date('2026-10-14T09:00:00.000Z');
const MANILA = 'Asia/Manila';
const NEW_YORK = 'America/New_York';

/** Stub extractor: constant unit-ish vector, so no model is ever loaded. */
function stubExtractor(): HfExtractorFn {
  return async () => ({
    data: new Float32Array(HF_INTENT_PARSER_EMBEDDING_DIM).fill(0.5),
    dims: [1, HF_INTENT_PARSER_EMBEDDING_DIM],
  });
}

function stubModule(extractor: HfExtractorFn): HfTransformersModule {
  return { pipeline: async () => extractor };
}

/**
 * The calendar unit `availability.GenerateSlots` actually compares —
 * a faithful JS mirror of `calendarDateUTC`
 * (`apps/core/internal/availability/validation.go:371-373`):
 *
 * ```go
 * func calendarDateUTC(value time.Time) time.Time {
 *     return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
 * }
 * ```
 *
 * Go reads `Year/Month/Day` in the location the bound CARRIES and discards the
 * clock, so the unit is the bound's own LOCAL calendar date re-anchored to UTC
 * midnight — not the UTC day of the instant. For an offset-qualified bound that
 * is the `YYYY-MM-DD` prefix. It is validated (not sliced) so a malformed bound
 * fails loudly here instead of silently passing.
 */
function slotsCalendarDate(bound: string): string {
  const match =
    /^(\d{4})-(\d{2})-(\d{2})T\d{2}:\d{2}:\d{2}(?:Z|[+-]\d{2}:\d{2})$/.exec(
      bound,
    );
  if (match === null) {
    throw new Error(`bound is not offset-qualified RFC 3339: ${bound}`);
  }
  const [, year, month, day] = match;
  return new Date(Date.UTC(Number(year), Number(month) - 1, Number(day)))
    .toISOString()
    .slice(0, 10);
}

/** Unwrap a window that must have resolved, with a typed failure instead of `!`. */
function resolved(
  anchor: string | undefined,
  zone: string | undefined,
  now: Date,
): { start: string; end: string } {
  const window = resolveTimeWindow(anchor, zone, now);
  if (window === undefined) {
    throw new Error(`expected ${String(anchor)} to resolve in ${String(zone)}`);
  }
  return window;
}

beforeEach(() => {
  __resetHfIntentParserCacheForTests();
  __setHfIntentParserImporterForTests(null);
});

afterAll(() => {
  __resetHfIntentParserCacheForTests();
  __setHfIntentParserImporterForTests(null);
});

describe('TW1 — a named weekday keeps its stated clock time', () => {
  it("carries '18:00' into start instead of flattening to 00:00", () => {
    // 2026-10-16 is a Friday; the stated 18:00 survives into the bound.
    expect(resolved('Friday 18:00', MANILA, NOW)).toEqual({
      start: '2026-10-16T18:00:00+08:00',
      end: '2026-10-17T00:00:00+08:00',
    });
  });

  it("keeps an explicit 'today' clock on today", () => {
    expect(resolved('today 16:00', MANILA, NOW)).toEqual({
      start: '2026-10-14T16:00:00+08:00',
      end: '2026-10-15T00:00:00+08:00',
    });
  });

  it('the weekday roll-forward is inclusive of today and skips a passed clock', () => {
    // 2026-10-16 is a Friday: at 17:00 Manila the 18:00 clock has NOT passed,
    // so the window is today.
    expect(
      resolved('Friday 18:00', MANILA, new Date('2026-10-16T09:00:00.000Z')),
    ).toEqual({
      start: '2026-10-16T18:00:00+08:00',
      end: '2026-10-17T00:00:00+08:00',
    });

    // At 19:00 Manila the 18:00 clock HAS passed → next Friday.
    expect(
      resolved('Friday 18:00', MANILA, new Date('2026-10-16T11:00:00.000Z')),
    ).toEqual({
      start: '2026-10-23T18:00:00+08:00',
      end: '2026-10-24T00:00:00+08:00',
    });
  });

  it('a weekday inside a period is that day of that period, clock intact', () => {
    // Rule 6: "Friday next week" is Friday OF next week (2026-10-23), not the
    // next Friday after the next Monday. The anchor names a DAY, not a span,
    // so it opens at the query's own clock rather than flattening to midnight.
    expect(resolved('Friday next week', MANILA, NOW)).toEqual({
      start: '2026-10-23T17:00:00+08:00',
      end: '2026-10-24T00:00:00+08:00',
    });
    // With a stated clock, that clock wins over the query's own.
    expect(resolved('Friday 06:00 next week', MANILA, NOW)).toEqual({
      start: '2026-10-23T06:00:00+08:00',
      end: '2026-10-24T00:00:00+08:00',
    });
  });
});

describe('TW2 — an anchor with no clock inherits the time the query ran', () => {
  it("'tomorrow' is now+1d at the query's own clock, not 00:00", () => {
    // NOW is 17:00 in Manila — that clock is what the consumer's own query
    // carried, so it is what the bound carries.
    expect(resolved('tomorrow', MANILA, NOW)).toEqual({
      start: '2026-10-15T17:00:00+08:00',
      end: '2026-10-16T00:00:00+08:00',
    });
  });

  it("'today' is the same rule, one day earlier", () => {
    expect(resolved('today', MANILA, NOW)).toEqual({
      start: '2026-10-14T17:00:00+08:00',
      end: '2026-10-15T00:00:00+08:00',
    });
  });

  it("'tomorrow' at 23:50 is a 10-minute window that still crosses the date", () => {
    // The documented edge case: the span is tiny but it still lands on two
    // UTC calendar dates, which is what `slots.go:34-38` requires.
    const late = new Date('2026-10-14T15:50:00.000Z'); // 23:50 in Manila
    expect(resolved('tomorrow', MANILA, late)).toEqual({
      start: '2026-10-15T23:50:00+08:00',
      end: '2026-10-16T00:00:00+08:00',
    });
    const window = resolved('tomorrow', MANILA, late);
    expect(slotsCalendarDate(window.end)).not.toBe(
      slotsCalendarDate(window.start),
    );
    expect(
      new Date(window.end).getTime() - new Date(window.start).getTime(),
    ).toBe(10 * 60 * 1000);
  });

  it('a bare clock with no day anchor opens today, or tomorrow once passed', () => {
    // 17:00 Manila now: 18:00 is still ahead → today.
    expect(resolved('18:00', MANILA, NOW)).toEqual({
      start: '2026-10-14T18:00:00+08:00',
      end: '2026-10-15T00:00:00+08:00',
    });
    // At 19:00 Manila the 18:00 clock has passed → tomorrow, never in the past.
    expect(
      resolved('18:00', MANILA, new Date('2026-10-14T11:00:00.000Z')),
    ).toEqual({
      start: '2026-10-15T18:00:00+08:00',
      end: '2026-10-16T00:00:00+08:00',
    });
  });

  it('a period anchor is the one case that opens at 00:00', () => {
    expect(resolved('next week', MANILA, NOW)).toEqual({
      start: '2026-10-19T00:00:00+08:00',
      end: '2026-10-26T00:00:00+08:00',
    });
    expect(resolved('weekend', MANILA, NOW)).toEqual({
      start: '2026-10-17T00:00:00+08:00',
      end: '2026-10-19T00:00:00+08:00',
    });
  });
});

describe('TW3 — every resolution-table window crosses a calendar date', () => {
  const TABLE: Array<{
    anchor: string;
    zone: string;
    now: Date;
    start: string;
    end: string;
  }> = [
    {
      anchor: 'Friday 18:00',
      zone: MANILA,
      now: NOW,
      start: '2026-10-16T18:00:00+08:00',
      end: '2026-10-17T00:00:00+08:00',
    },
    {
      anchor: 'today 16:00',
      zone: MANILA,
      now: NOW,
      start: '2026-10-14T16:00:00+08:00',
      end: '2026-10-15T00:00:00+08:00',
    },
    {
      anchor: '18:00',
      zone: MANILA,
      now: NOW,
      start: '2026-10-14T18:00:00+08:00',
      end: '2026-10-15T00:00:00+08:00',
    },
    {
      anchor: 'tomorrow',
      zone: MANILA,
      now: NOW,
      start: '2026-10-15T17:00:00+08:00',
      end: '2026-10-16T00:00:00+08:00',
    },
    {
      anchor: 'today',
      zone: MANILA,
      now: NOW,
      start: '2026-10-14T17:00:00+08:00',
      end: '2026-10-15T00:00:00+08:00',
    },
    {
      anchor: 'next week',
      zone: MANILA,
      now: NOW,
      start: '2026-10-19T00:00:00+08:00',
      end: '2026-10-26T00:00:00+08:00',
    },
    {
      anchor: 'weekend',
      zone: MANILA,
      now: NOW,
      start: '2026-10-17T00:00:00+08:00',
      end: '2026-10-19T00:00:00+08:00',
    },
    {
      anchor: 'Friday 18:00',
      zone: NEW_YORK,
      now: NOW,
      start: '2026-10-16T18:00:00-04:00',
      end: '2026-10-17T00:00:00-04:00',
    },
    {
      anchor: 'today 16:00',
      zone: NEW_YORK,
      now: NOW,
      start: '2026-10-14T16:00:00-04:00',
      end: '2026-10-15T00:00:00-04:00',
    },
    {
      anchor: '18:00',
      zone: NEW_YORK,
      now: NOW,
      // NOW is 05:00 in New York, so 18:00 is still ahead → today.
      start: '2026-10-14T18:00:00-04:00',
      end: '2026-10-15T00:00:00-04:00',
    },
    {
      anchor: 'tomorrow',
      zone: NEW_YORK,
      now: NOW,
      start: '2026-10-15T05:00:00-04:00',
      end: '2026-10-16T00:00:00-04:00',
    },
    {
      anchor: 'today',
      zone: NEW_YORK,
      now: NOW,
      start: '2026-10-14T05:00:00-04:00',
      end: '2026-10-15T00:00:00-04:00',
    },
    {
      anchor: 'next week',
      zone: NEW_YORK,
      now: NOW,
      start: '2026-10-19T00:00:00-04:00',
      end: '2026-10-26T00:00:00-04:00',
    },
    {
      anchor: 'weekend',
      zone: NEW_YORK,
      now: NOW,
      start: '2026-10-17T00:00:00-04:00',
      end: '2026-10-19T00:00:00-04:00',
    },
    {
      anchor: 'tomorrow',
      zone: MANILA,
      now: new Date('2026-10-14T15:50:00.000Z'),
      start: '2026-10-15T23:50:00+08:00',
      end: '2026-10-16T00:00:00+08:00',
    },
  ];

  it.each(TABLE)(
    '$anchor in $zone resolves to the expected bounds',
    ({ anchor, zone, now, start, end }) => {
      expect(resolved(anchor, zone, now)).toEqual({ start, end });
    },
  );

  it.each(TABLE)(
    '$anchor in $zone never lands start and end on one calendar date (slots.go:34-38)',
    ({ anchor, zone, now }) => {
      const window = resolved(anchor, zone, now);
      // A same-day window yields ZERO slots with no error — assert the
      // precondition mechanically for every table case, using the exact unit
      // `calendarDateUTC` (validation.go:371-373) compares.
      expect(slotsCalendarDate(window.end)).not.toBe(
        slotsCalendarDate(window.start),
      );
    },
  );

  it('pins where the literal-UTC reading of the rule diverges from the code', () => {
    // The ticket words TW3 as "different UTC calendar dates", but the landed
    // comparator is `calendarDateUTC`, which reads the bound's OWN local date.
    // For an east-of-UTC offset the two readings differ, and the code's
    // reading is the correct one — TW1 (Manila Friday 18:00 → Saturday
    // 00:00+08:00) would be self-contradictory under a literal-UTC test, and
    // slots for Friday WOULD still be generated.
    const manila = resolved('Friday 18:00', MANILA, NOW);
    // Same local date pair — distinct, so `endDay.After(startDay)` is true.
    expect(slotsCalendarDate(manila.start)).toBe('2026-10-16');
    expect(slotsCalendarDate(manila.end)).toBe('2026-10-17');
    // Same UTC day — which the code never compares.
    expect(new Date(manila.start).toISOString().slice(0, 10)).toBe(
      new Date(manila.end).toISOString().slice(0, 10),
    );
  });

  it('every table case is also valid for schedule.ParseTimeWindow (engine.go:126)', () => {
    for (const { anchor, zone, now } of TABLE) {
      const window = resolved(anchor, zone, now);
      // `time.Parse(time.RFC3339, …)` accepts exactly this shape.
      for (const bound of [window.start, window.end]) {
        expect(bound).toMatch(
          /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(Z|[+-]\d{2}:\d{2})$/,
        );
      }
      expect(
        new Date(window.end).getTime() > new Date(window.start).getTime(),
      ).toBe(true);
    }
  });

  it('a window spanning a DST change offsets each bound independently', () => {
    // Europe/London leaves GMT at 2026-03-29 01:00Z. A weekend window from
    // Friday 2026-03-27 therefore opens at +00:00 and closes at +01:00 — the
    // offset is read per instant, never cached from the start bound.
    const window = resolved(
      'weekend',
      'Europe/London',
      new Date('2026-03-27T12:00:00.000Z'),
    );
    expect(window).toEqual({
      start: '2026-03-28T00:00:00+00:00',
      end: '2026-03-30T00:00:00+01:00',
    });
    expect(slotsCalendarDate(window.end)).not.toBe(
      slotsCalendarDate(window.start),
    );
    // Two LOCAL days (48h of wall clock) that are 47 REAL hours once the
    // spring-forward hour is removed — the span stays day-granular.
    expect(
      new Date(window.end).getTime() - new Date(window.start).getTime(),
    ).toBe(47 * 60 * 60 * 1000);
  });
});

describe('TW4 — bounds are offset-qualified RFC 3339, never UTC-coerced', () => {
  it('every non-UTC bound round-trips through Date and keeps its offset', () => {
    for (const anchor of ['Friday 18:00', 'tomorrow', 'weekend', 'next week']) {
      for (const zone of [MANILA, NEW_YORK]) {
        const window = resolved(anchor, zone, NOW);
        for (const bound of [window.start, window.end]) {
          expect(bound).toMatch(/[+-]\d{2}:\d{2}$/);
          expect(bound).not.toMatch(/Z$/);
          expect(Number.isFinite(new Date(bound).getTime())).toBe(true);
        }
      }
    }
  });

  it('keeps the day a UTC-coerced bound would lose', () => {
    const window = resolved('tomorrow', MANILA, NOW);
    // 2026-10-15T17:00+08:00 is 2026-10-15T09:00Z — the instant and the local
    // day agree, but `toISOString()` on the local-midnight variant would have
    // reported the PREVIOUS calendar day, which is the defect.
    expect(window.start).toBe('2026-10-15T17:00:00+08:00');
    expect(new Date(window.start).toISOString()).toBe(
      '2026-10-15T09:00:00.000Z',
    );
    // The midnight bound is the one a `toISOString()` coercion would shift.
    const weekend = resolved('weekend', MANILA, NOW);
    expect(weekend.start).toBe('2026-10-17T00:00:00+08:00');
    expect(new Date(weekend.start).toISOString()).toBe(
      '2026-10-16T16:00:00.000Z',
    );
  });

  it('falls back to UTC for an absent or invalid zone without throwing', () => {
    expect(resolveTimeZoneId(undefined)).toBe('UTC');
    expect(resolveTimeZoneId('')).toBe('UTC');
    expect(resolveTimeZoneId('Not/AZone')).toBe('UTC');
    // NOW is 2026-10-14T09:00Z, so in UTC "tomorrow" opens 2026-10-15 at the
    // query's own UTC clock — and the UTC fallback keeps the offset form
    // (`+00:00`), never `Z`.
    expect(resolved('tomorrow', undefined, NOW)).toEqual({
      start: '2026-10-15T09:00:00+00:00',
      end: '2026-10-16T00:00:00+00:00',
    });
    expect(resolved('tomorrow', 'Not/AZone', NOW)).toEqual({
      start: '2026-10-15T09:00:00+00:00',
      end: '2026-10-16T00:00:00+00:00',
    });
  });
});

describe('TW5 — pre-existing anchors and UI strings are untouched', () => {
  it('keeps every raw anchor value the parser already emitted', () => {
    expect(extractDateTime('Friday 6PM')).toBe('Friday 18:00');
    expect(extractDateTime('tomorrow')).toBe('tomorrow');
    expect(extractDateTime('next week')).toBe('next week');
    expect(extractDateTime('today 4PM')).toBe('today 16:00');
    expect(extractDateTime('6PM')).toBe('18:00');
    expect(extractDateTime('weekend')).toBe('weekend');
    expect(extractDateTime('math tutor')).toBeUndefined();
  });

  it('still renders the anchor as the UI display string', () => {
    const envelope = {
      serviceType: 'tutoring',
      subject: 'math',
      dateTime: 'Friday 18:00',
    };
    const confidence: HfIntentConfidence = {
      serviceType: { value: 'tutoring', confidence: 0.71 },
      subject: { value: 'math', confidence: 0.71 },
      time: { value: 'evening', confidence: 1 },
      language: { value: 'en', confidence: 0.5 },
      audience: { value: undefined, confidence: 0 },
      urgency: { value: undefined, confidence: 0 },
      timezone: { value: undefined, confidence: 0 },
      dateTime: { value: 'Friday 18:00', confidence: 1 },
      currency: { value: 'USD', confidence: 0.5 },
      price: { value: undefined, confidence: 0 },
      priceAmount: { value: 5, confidence: 0.5 },
      country: { value: undefined, confidence: 0 },
      intentConfidence: 0.71,
    };
    expect(formatEnvelopeWithConfidence(envelope, confidence)).toContain(
      'dt Friday 18:00 (1.00)',
    );
  });
});

describe('TW6 — an unresolvable anchor degrades, never throws', () => {
  it.each([
    ['undefined', undefined],
    ['empty', ''],
    ['whitespace', '   '],
    ['gibberish', 'gibberish'],
  ])('%s returns undefined', (_label, anchor) => {
    expect(() => resolveTimeWindow(anchor, MANILA, NOW)).not.toThrow();
    expect(resolveTimeWindow(anchor, MANILA, NOW)).toBeUndefined();
  });

  it('an invalid clock returns undefined rather than an unusable window', () => {
    expect(
      resolveTimeWindow('Friday 18:00', MANILA, new Date('nope')),
    ).toBeUndefined();
  });
});

describe('TW7 — runClientPipeline emits a populated window and zone', () => {
  it('default lexical path carries timeZone + timeWindow', async () => {
    const payload = await runClientPipeline('find math tutor Friday 6pm', {
      timeZone: MANILA,
      now: NOW,
    });
    expect(payload.modelVersion).toBe(LEXICAL_FALLBACK_MODEL_VERSION);
    expect(payload.structuredEnvelope.timeZone).toBe(MANILA);
    expect(payload.structuredEnvelope.timeWindow).toEqual({
      start: '2026-10-16T18:00:00+08:00',
      end: '2026-10-17T00:00:00+08:00',
    });
    // Additive only: the pre-existing envelope fields are unchanged.
    expect(payload.structuredEnvelope.serviceType).toBe('tutoring');
    expect(payload.structuredEnvelope.abuseDetected).toBe(false);
  });

  it('HF path carries the window alongside the raw anchor', async () => {
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    const payload = await runClientPipeline('find math tutor Friday 6pm', {
      useHfParser: true,
      timeZone: MANILA,
      now: NOW,
    });
    // The raw anchor survives untouched as the display string; the machine
    // range travels alongside it rather than replacing it.
    expect(payload.structuredEnvelope.dateTime).toBe('Friday 18:00');
    expect(payload.structuredEnvelope.timeZone).toBe(MANILA);
    expect(payload.structuredEnvelope.timeWindow).toEqual({
      start: '2026-10-16T18:00:00+08:00',
      end: '2026-10-17T00:00:00+08:00',
    });
  });

  it('HF lexical-fallback path still carries the window', async () => {
    __setHfIntentParserImporterForTests(async () => {
      throw new Error('model CDN unreachable');
    });
    const payload = await runClientPipeline('find math tutor Friday 6pm', {
      useHfParser: true,
      timeZone: MANILA,
      now: NOW,
    });
    __setHfIntentParserImporterForTests(null);
    expect(payload.structuredEnvelope.timeWindow?.start).toBe(
      '2026-10-16T18:00:00+08:00',
    );
  });

  it('emits the zone without a window when the query states no day anchor', async () => {
    const payload = await runClientPipeline('find math tutor', {
      timeZone: MANILA,
      now: NOW,
    });
    expect(payload.structuredEnvelope.timeZone).toBe(MANILA);
    expect(payload.structuredEnvelope).not.toHaveProperty('timeWindow');
  });

  it('falls back to UTC for an invalid zone instead of throwing', async () => {
    const payload = await runClientPipeline('find math tutor Friday 6pm', {
      timeZone: 'Not/AZone',
      now: NOW,
    });
    expect(payload.structuredEnvelope.timeZone).toBe('UTC');
    expect(payload.structuredEnvelope.timeWindow?.start).toMatch(/\+00:00$/);
  });
});

describe('TW8/TW9 — envelope field dispositions', () => {
  /**
   * Compile-time half of TW8: an envelope field with NO disposition row makes
   * this line unassignable, so the suite cannot even build. The runtime half
   * is the `expect` below plus the emitted-key sweep.
   */
  const NO_ORPHAN_ENVELOPE_FIELDS: Record<
    Exclude<
      keyof PipelinePayload['structuredEnvelope'],
      keyof typeof ENVELOPE_FIELD_DISPOSITIONS
    >,
    never
  > = {};

  it('every field the client can emit has a declared disposition', () => {
    expect(Object.keys(NO_ORPHAN_ENVELOPE_FIELDS)).toEqual([]);
  });

  it('no emitted envelope key is undeclared, across every pipeline path', async () => {
    const withWindow = await runClientPipeline('find math tutor Friday 6pm', {
      timeZone: MANILA,
      now: NOW,
    });
    const withoutWindow = await runClientPipeline('zebra quantum unrelated', {
      timeZone: MANILA,
      now: NOW,
    });
    __setHfIntentParserImporterForTests(async () =>
      stubModule(stubExtractor()),
    );
    const hf = await runClientPipeline('Math tutor for Friday exams, 6PM', {
      useHfParser: true,
      timeZone: MANILA,
      now: NOW,
    });
    __setHfIntentParserImporterForTests(async () => {
      throw new Error('model CDN unreachable');
    });
    const hfFallback = await runClientPipeline(
      'Math tutor for Friday exams, 6PM',
      {
        useHfParser: true,
        timeZone: MANILA,
        now: NOW,
      },
    );
    __setHfIntentParserImporterForTests(null);

    const emitted = new Set<string>([
      ...Object.keys(withWindow.structuredEnvelope),
      ...Object.keys(withoutWindow.structuredEnvelope),
      ...Object.keys(hf.structuredEnvelope),
      ...Object.keys(hfFallback.structuredEnvelope),
    ]);
    // The sweep must actually have seen keys — an empty set would pass
    // vacuously and stop proving anything.
    expect(emitted.size).toBeGreaterThan(0);
    const undeclared = [...emitted].filter(
      (field) =>
        !Object.prototype.hasOwnProperty.call(
          ENVELOPE_FIELD_DISPOSITIONS,
          field,
        ),
    );
    expect(undeclared).toEqual([]);
  });

  it('the search disposition set is exactly the agreed contract', () => {
    const search = Object.entries(ENVELOPE_FIELD_DISPOSITIONS)
      .filter(([, disposition]) => disposition === 'search')
      .map(([field]) => field)
      .sort();
    expect(search).toEqual([
      'audience',
      'language',
      'serviceType',
      'subject',
      'timeWindow',
      'timeZone',
      'urgency',
    ]);
  });

  it('every field carries one of the two declared states', () => {
    const fields = Object.keys(ENVELOPE_FIELD_DISPOSITIONS);
    expect(fields.length).toBeGreaterThan(0);
    for (const [field, disposition] of Object.entries(
      ENVELOPE_FIELD_DISPOSITIONS,
    )) {
      expect(typeof field).toBe('string');
      expect(['search', 'display-only']).toContain(disposition);
    }
  });
});
