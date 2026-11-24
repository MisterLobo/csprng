import { enforceWindow, excludeTaken, withinWindow } from './slots';

describe('booking/slots', () => {
  it('enforces 30-day cap', () => {
    expect(enforceWindow('2026-01-01', '2026-01-31').ok).toBe(true);
    expect(enforceWindow('2026-01-01', '2026-03-02').ok).toBe(false);
  });
  it('excludes taken slots', () => {
    const slots = [
      { start_utc: 'a', end_utc: 'b' },
      { start_utc: 'c', end_utc: 'd' },
    ];
    expect(excludeTaken(slots, new Set(['a']))).toHaveLength(1);
  });
  it('withinWindow', () => {
    expect(withinWindow('2026-01-15', '2026-01-01', '2026-01-31')).toBe(true);
  });
});
