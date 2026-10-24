import {
  formatInZone,
  toDisplay,
  toUtcIso,
  utcPassThrough,
  type DisplayTime,
  type UtcIso,
} from '@/lib/booking/timezone';

/**
 * Provider schedule console (TKT-155a) — time discipline helpers.
 *
 * The engine stores every instant as UTC (`UtcIso`); the console renders it
 * provider-local. These helpers are the ONLY sanctioned conversion path from
 * a stored UTC value to a displayed provider-local string, so the page cannot
 * hand-roll calendar math or drift between display rules.
 *
 * `UtcIso` → `DisplayTime` is a one-way conversion: the branded types make a
 * converted value un-assignable back to a storage slot (see the TKT-155c
 * contract). `display()` therefore takes a `UtcIso` and never returns one.
 */

/** An ISO date (`YYYY-MM-DD`) is the storage shape of an override window. */
export interface OverrideWindow {
  /** Inclusive start of the override window, UTC ISO. */
  startUtc: UtcIso;
  /** Exclusive end of the override window, UTC ISO. */
  endUtc: UtcIso;
}

/** Display shape of one override window, provider-local. */
export interface OverrideDisplay {
  /** The rendered window, e.g. `11/01/2026, 00:30 – 11/08/2026, 04:30`. */
  range: string;
  /** The provider-local timezone the window was rendered in. */
  timezone: string;
}

/**
 * Render a weekly block's window. Blocks are provider-local by definition
 * (the engine stores their wall-clock `start_local`/`end_local` in the
 * provider's own zone), so this is a pure label join — no instant conversion
 * and therefore no DST ambiguity: a block is 09:00–17:00 provider-local for
 * every week it applies to, including weeks that straddle a DST transition.
 *
 * Returns `null` when the wall clock is not a valid `HH:MM` pair; the caller
 * renders the validation error instead of a silently blank row.
 */
export function displayBlockWindow(
  startLocal: string,
  endLocal: string,
): string | null {
  if (!isWallClock(startLocal) || !isWallClock(endLocal)) return null;
  return `${startLocal} – ${endLocal}`;
}

/**
 * Render an override window provider-local.
 *
 * `toUtcIso` is applied only to pass the storage value through the 155c
 * typed boundary (`UtcIso` → `UtcIso`); the conversion that matters is
 * `formatInZone`, which formats the instant in the provider's zone with
 * `Intl.DateTimeFormat` — so a window that straddles a DST transition is
 * labelled with the provider-local wall clock of each endpoint, not with a
 * naive UTC offset.
 *
 * Returns `null` when either bound is missing or not a real instant; the
 * caller renders the validation error instead of a blank row.
 */
export function displayOverrideWindow(
  window: OverrideWindow,
  timezone: string,
): OverrideDisplay | null {
  if (!window.startUtc || !window.endUtc) return null;
  if (!isInstant(window.startUtc) || !isInstant(window.endUtc)) return null;
  const startUtc = utcPassThrough(window.startUtc);
  const endUtc = utcPassThrough(window.endUtc);
  const range = `${formatInZone(
    startUtc,
    timezone,
    'MM/dd/yyyy, HH:mm',
  )} – ${formatInZone(endUtc, timezone, 'MM/dd/yyyy, HH:mm')}`;
  return { range, timezone };
}

/**
 * The timezone label a stored row renders under. A stored row's zone is part
 * of its own data (`row.timezone`); when a caller has an instant but no zone
 * on the row (e.g. an override bound that arrived as a bare UTC ISO), the
 * label falls back to the console's provider timezone so the label is never
 * blank.
 */
export function providerTimezone(
  ...zones: Array<string | undefined | null>
): string {
  for (const z of zones) {
    if (typeof z === 'string' && z.length > 0) return z;
  }
  return DEFAULT_PROVIDER_TIMEZONE;
}

/** Fallback zone when a stored row carries none. Display-only. */
export const DEFAULT_PROVIDER_TIMEZONE = 'America/New_York';

/**
 * Provider-local rendering of one stored UTC instant. This is the page's
 * single display entry point for booking/override timestamps.
 */
export function displayInstant(utc: UtcIso, timezone: string): DisplayTime {
  return toDisplay(utc, timezone) as DisplayTime;
}

function isWallClock(value: string): boolean {
  return /^([01]\d|2[0-3]):[0-5]\d$/.test(value);
}

function isInstant(value: string): boolean {
  return !Number.isNaN(Date.parse(value));
}

/** Re-export the storage boundary so callers import both halves from one place. */
export { toUtcIso };
