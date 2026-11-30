import {
  toSearchRequest,
  isClientTimeWindowValid,
  validateRankedPayload,
  RankedPayload,
  DEFAULT_WINDOW_DAYS,
} from './dto';
import type { TimeWindow } from '../proto/csprng/search/v1/search';

const VALID_START = '2026-12-01T00:00:00Z';
const VALID_END = '2026-12-08T00:00:00Z';

const RFC3339_RE =
  /^\d{4}-\d{2}-\d{2}[Tt]\d{2}:\d{2}:\d{2}(\.\d{1,9})?(Z|[+-]\d{2}:\d{2})$/;

function basePayload(overrides: Partial<RankedPayload> = {}): RankedPayload {
  return {
    serviceType: 'math_tutoring',
    subject: 'algebra',
    language: 'en',
    audience: 'adults',
    urgency: 'immediate',
    modelVersion: 'parser-wasm-qwen3-hash-384-v1',
    ...overrides,
  };
}

function assertComposedFallback(window: TimeWindow | undefined): void {
  expect(window).toBeDefined();
  if (!window) return;
  expect(typeof window.start).toBe('string');
  expect(typeof window.end).toBe('string');
  expect(window.start.length).toBeGreaterThan(0);
  expect(window.end.length).toBeGreaterThan(0);
  // RFC 3339 shape.
  expect(RFC3339_RE.test(window.start)).toBe(true);
  expect(RFC3339_RE.test(window.end)).toBe(true);
  expect(Number.isNaN(Date.parse(window.start))).toBe(false);
  expect(Number.isNaN(Date.parse(window.end))).toBe(false);
  // end.After(start).
  expect(Date.parse(window.end)).toBeGreaterThan(Date.parse(window.start));
  // spans more than one UTC calendar date.
  const startDay = new Date(window.start).toISOString().slice(0, 10);
  const endDay = new Date(window.end).toISOString().slice(0, 10);
  expect(endDay > startDay).toBe(true);
}

describe('dto TKT-305 client timeWindow', () => {
  describe('AC1: valid client timeWindow is forwarded verbatim', () => {
    it('toSearchRequest emits envelope.time_window.start/end === input', () => {
      const payload = basePayload({
        timeWindow: { start: VALID_START, end: VALID_END },
      });
      const request = toSearchRequest(payload);
      expect(request.envelope.timeWindow?.start).toBe(VALID_START);
      expect(request.envelope.timeWindow?.end).toBe(VALID_END);
    });

    it('validateRankedPayload carries a shape-valid timeWindow into RankedPayload', () => {
      const body = {
        PIIFilteredText: 'x',
        structuredEnvelope: {
          serviceType: 'math_tutoring',
          subject: 'algebra',
          language: 'en',
          audience: 'adults',
          urgency: 'immediate',
          timeWindow: { start: VALID_START, end: VALID_END },
        },
        modelVersion: 'parser-wasm-qwen3-hash-384-v1',
      };
      const parsed = validateRankedPayload(body);
      expect('input' in parsed).toBe(true);
      if (!('input' in parsed)) return;
      expect(parsed.input.timeWindow).toEqual({
        start: VALID_START,
        end: VALID_END,
      });
      const request = toSearchRequest(parsed.input);
      expect(request.envelope.timeWindow?.start).toBe(VALID_START);
      expect(request.envelope.timeWindow?.end).toBe(VALID_END);
    });
  });

  describe('AC2: absent or malformed timeWindow falls back to composed default', () => {
    it('absent timeWindow falls back', () => {
      const payload = basePayload();
      const window = toSearchRequest(payload).envelope.timeWindow;
      assertComposedFallback(window);
    });

    it('undefined timeWindow falls back', () => {
      const payload = basePayload({ timeWindow: undefined });
      const window = toSearchRequest(payload).envelope.timeWindow;
      assertComposedFallback(window);
    });

    it('bad RFC3339 (invalid strings) falls back', () => {
      const payload = basePayload({
        timeWindow: { start: 'not-a-date', end: 'also-bad' } as TimeWindow,
      });
      const window = toSearchRequest(payload).envelope.timeWindow;
      assertComposedFallback(window);
    });

    it('end <= start falls back', () => {
      const payload = basePayload({
        timeWindow: { start: VALID_END, end: VALID_START } as TimeWindow,
      });
      const window = toSearchRequest(payload).envelope.timeWindow;
      assertComposedFallback(window);
    });

    it('equal bounds fall back', () => {
      const payload = basePayload({
        timeWindow: { start: VALID_START, end: VALID_START } as TimeWindow,
      });
      const window = toSearchRequest(payload).envelope.timeWindow;
      assertComposedFallback(window);
    });

    it('invalid but RFC3339-shaped date (out of range) falls back', () => {
      const payload = basePayload({
        timeWindow: {
          start: '2026-13-40T25:99:99Z',
          end: '2026-12-08T00:00:00Z',
        } as TimeWindow,
      });
      const window = toSearchRequest(payload).envelope.timeWindow;
      assertComposedFallback(window);
    });

    it('lowercase t separator falls back (TKT-305 gap)', () => {
      const payload = basePayload({
        timeWindow: {
          start: '2026-12-01t00:00:00Z',
          end: VALID_END,
        } as TimeWindow,
      });
      const window = toSearchRequest(payload).envelope.timeWindow;
      assertComposedFallback(window);
    });

    it('rollover date 2026-02-30 falls back (TKT-305 gap)', () => {
      const payload = basePayload({
        timeWindow: {
          start: '2026-02-30T00:00:00Z',
          end: VALID_END,
        } as TimeWindow,
      });
      const window = toSearchRequest(payload).envelope.timeWindow;
      assertComposedFallback(window);
    });

    it('out-of-range time T24:00:00 falls back (TKT-305 gap)', () => {
      const payload = basePayload({
        timeWindow: {
          start: '2026-12-01T24:00:00Z',
          end: VALID_END,
        } as TimeWindow,
      });
      const window = toSearchRequest(payload).envelope.timeWindow;
      assertComposedFallback(window);
    });

    it('offset that does not round-trip falls back (TKT-305 gap)', () => {
      const payload = basePayload({
        timeWindow: {
          start: '2026-12-01T00:00:00+25:00',
          end: VALID_END,
        } as TimeWindow,
      });
      const window = toSearchRequest(payload).envelope.timeWindow;
      assertComposedFallback(window);
    });

    it('validateRankedPayload drops a non-object timeWindow (bad shape) without failing', () => {
      const body = {
        PIIFilteredText: 'x',
        structuredEnvelope: {
          serviceType: 'math_tutoring',
          timeWindow: 'not-an-object',
        },
        modelVersion: 'parser-wasm-qwen3-hash-384-v1',
      };
      const parsed = validateRankedPayload(body);
      expect('input' in parsed).toBe(true);
      if (!('input' in parsed)) return;
      expect(parsed.input.timeWindow).toBeUndefined();
      assertComposedFallback(toSearchRequest(parsed.input).envelope.timeWindow);
    });

    it('validateRankedPayload drops an array timeWindow', () => {
      const body = {
        PIIFilteredText: 'x',
        structuredEnvelope: {
          serviceType: 'math_tutoring',
          timeWindow: ['a', 'b'],
        },
        modelVersion: 'parser-wasm-qwen3-hash-384-v1',
      };
      const parsed = validateRankedPayload(body);
      expect('input' in parsed).toBe(true);
      if (!('input' in parsed)) return;
      expect(parsed.input.timeWindow).toBeUndefined();
    });

    it('validateRankedPayload drops timeWindow with non-string bounds', () => {
      const body = {
        PIIFilteredText: 'x',
        structuredEnvelope: {
          serviceType: 'math_tutoring',
          timeWindow: { start: 123, end: true },
        },
        modelVersion: 'parser-wasm-qwen3-hash-384-v1',
      };
      const parsed = validateRankedPayload(body);
      expect('input' in parsed).toBe(true);
      if (!('input' in parsed)) return;
      expect(parsed.input.timeWindow).toBeUndefined();
    });

    it('validateRankedPayload drops null timeWindow', () => {
      const body = {
        PIIFilteredText: 'x',
        structuredEnvelope: {
          serviceType: 'math_tutoring',
          timeWindow: null,
        },
        modelVersion: 'parser-wasm-qwen3-hash-384-v1',
      };
      const parsed = validateRankedPayload(body);
      expect('input' in parsed).toBe(true);
      if (!('input' in parsed)) return;
      expect(parsed.input.timeWindow).toBeUndefined();
    });

    it('validateRankedPayload still validates body when timeWindow malformed', () => {
      const body = {
        PIIFilteredText: 'x',
        structuredEnvelope: {
          serviceType: 'math_tutoring',
          timeWindow: { start: 'bad', end: 'bad' },
        },
        modelVersion: 'parser-wasm-qwen3-hash-384-v1',
      };
      const parsed = validateRankedPayload(body);
      expect('input' in parsed).toBe(true);
      if (!('input' in parsed)) return;
      // shape-valid (strings) so carried; RFC-invalid so toSearchRequest falls back.
      expect(parsed.input.timeWindow).toEqual({ start: 'bad', end: 'bad' });
      assertComposedFallback(toSearchRequest(parsed.input).envelope.timeWindow);
    });
  });

  describe('isClientTimeWindowValid', () => {
    it('returns true for a valid window', () => {
      expect(
        isClientTimeWindowValid({ start: VALID_START, end: VALID_END }),
      ).toBe(true);
    });

    it('returns false for non-objects', () => {
      expect(isClientTimeWindowValid(null)).toBe(false);
      expect(isClientTimeWindowValid(undefined)).toBe(false);
      expect(isClientTimeWindowValid('x')).toBe(false);
      expect(isClientTimeWindowValid(42)).toBe(false);
      expect(isClientTimeWindowValid([])).toBe(false);
    });

    it('returns false for missing/non-string bounds', () => {
      expect(isClientTimeWindowValid({ start: VALID_START })).toBe(false);
      expect(isClientTimeWindowValid({ end: VALID_END })).toBe(false);
      expect(isClientTimeWindowValid({ start: 1, end: 2 })).toBe(false);
    });

    it('returns false for bad RFC3339', () => {
      expect(isClientTimeWindowValid({ start: 'bad', end: VALID_END })).toBe(
        false,
      );
      expect(isClientTimeWindowValid({ start: VALID_START, end: 'bad' })).toBe(
        false,
      );
    });

    it('returns false when end <= start', () => {
      expect(
        isClientTimeWindowValid({ start: VALID_END, end: VALID_START }),
      ).toBe(false);
      expect(
        isClientTimeWindowValid({ start: VALID_START, end: VALID_START }),
      ).toBe(false);
    });

    it('returns false for out-of-range but shape-valid dates', () => {
      expect(
        isClientTimeWindowValid({
          start: '2026-13-40T25:99:99Z',
          end: VALID_END,
        }),
      ).toBe(false);
    });

    it('returns false for lowercase t separator (TKT-305 gap)', () => {
      expect(
        isClientTimeWindowValid({
          start: '2026-12-01t00:00:00Z',
          end: VALID_END,
        }),
      ).toBe(false);
    });

    it('returns false for rollover date 2026-02-30 (TKT-305 gap)', () => {
      expect(
        isClientTimeWindowValid({
          start: '2026-02-30T00:00:00Z',
          end: VALID_END,
        }),
      ).toBe(false);
    });

    it('returns false for out-of-range time T24:00:00 (TKT-305 gap)', () => {
      expect(
        isClientTimeWindowValid({
          start: '2026-12-01T24:00:00Z',
          end: VALID_END,
        }),
      ).toBe(false);
    });

    it('returns false for offset that does not round-trip (TKT-305 gap)', () => {
      expect(
        isClientTimeWindowValid({
          start: '2026-12-01T00:00:00+25:00',
          end: VALID_END,
        }),
      ).toBe(false);
    });

    it('narrows type to TimeWindow on true', () => {
      const value: unknown = { start: VALID_START, end: VALID_END };
      if (isClientTimeWindowValid(value)) {
        const w: TimeWindow = value;
        expect(w.start).toBe(VALID_START);
      }
    });
  });

  describe('DEFAULT_WINDOW_DAYS', () => {
    it('is 7', () => {
      expect(DEFAULT_WINDOW_DAYS).toBe(7);
    });
  });
});
