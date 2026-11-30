/**
 * Timezone discipline helpers (TKT-155c).
 *
 * Storage values are UTC (`UtcIso`); display values are `DisplayTime`. The
 * branded types make the conversion explicit so a converted value can never
 * be silently stored as UTC.
 *
 * IANA handling: display uses `Intl.DateTimeFormat` with `timeZone`. Parsing a
 * wall-clock string in `fromTz` to UTC in `toUtcIso` uses an Intl-based
 * offset probe (no hand-rolled calendar math).
 */

export type UtcIso = string & { readonly __brand: 'UtcIso' };
export type DisplayTime = string & { readonly __brand: 'DisplayTime' };

function offsetMsAt(timeZone: string, instant: Date): number {
  const fmt = new Intl.DateTimeFormat('en-US', {
    timeZone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
  });
  const parts = fmt.formatToParts(instant);
  const get = (type: string): number => {
    const found = parts.find((p) => p.type === type);
    return found === undefined ? Number.NaN : Number(found.value);
  };
  const asUtc = Date.UTC(
    get('year'),
    get('month') - 1,
    get('day'),
    get('hour') % 24,
    get('minute'),
    get('second'),
  );
  return asUtc - instant.getTime();
}

export function toUtcIso(value: string, fromTz: string): UtcIso {
  const m = value
    .trim()
    .match(
      /^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2})(?::(\d{2}))?(?:\.(\d{3}))?/,
    );
  if (!m) {
    // Fall back: interpret as UTC instant if already an ISO instant.
    return new Date(value).toISOString() as UtcIso;
  }
  const [, y, mo, d, h, mi, s, ms] = m;
  const wallUtc = Date.UTC(
    Number(y),
    Number(mo) - 1,
    Number(d),
    Number(h),
    Number(mi),
    Number(s || '0'),
    Number(ms || '0'),
  );
  let utc = wallUtc;
  for (let i = 0; i < 5; i++) {
    const off = offsetMsAt(fromTz, new Date(utc));
    const newUtc = wallUtc - off;
    if (newUtc === utc) break;
    utc = newUtc;
  }
  return new Date(utc).toISOString() as UtcIso;
}

export function utcPassThrough(value: UtcIso): UtcIso {
  return value;
}

export function toDisplay(
  utc: UtcIso,
  tz: string,
  locale?: string,
): DisplayTime {
  const fmt = new Intl.DateTimeFormat(locale ?? 'en-US', {
    timeZone: tz,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
  });
  return fmt.format(new Date(utc)) as DisplayTime;
}

export function formatInZone(
  utc: UtcIso,
  tz: string,
  format: string,
  locale?: string,
): DisplayTime {
  const date = new Date(utc);
  const fmt = new Intl.DateTimeFormat(locale ?? 'en-US', {
    timeZone: tz,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hourCycle: 'h23',
  });
  const parts = fmt.formatToParts(date);
  const get = (type: string): string =>
    parts.find((p) => p.type === type)?.value ?? '';
  const year = get('year');
  const month = get('month');
  const day = get('day');
  const hour = get('hour');
  const minute = get('minute');
  const second = get('second');

  // Token replacement for common patterns.
  let out = format
    .replace(/yyyy|YYYY/g, year)
    .replace(/MM/g, month)
    .replace(/dd|DD/g, day)
    .replace(/HH|hh/g, hour)
    .replace(/mm/g, minute)
    .replace(/ss/g, second);
  // If no tokens were present, fall back to default formatted string.
  if (out === format && !/yyyy|YYYY|MM|dd|DD|HH|hh|mm|ss/.test(format)) {
    out = fmt.format(date);
  }
  return out as DisplayTime;
}
