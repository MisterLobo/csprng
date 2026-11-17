/**
 * NON-AUTHORITATIVE client-side floor hints for the market-catalog wizard.
 *
 * These constants are copied VERBATIM from the ratified floor artefact
 * `apps/core/internal/cataloginfo/floor.go` (TKT-316n Stage C-1a; values
 * ratified by the user 2026-11-17 in-session — free=0 · consumer-basic=500 ·
 * consumer-pro=1500 · consumer-premium=3000 · provider-basic=500 ·
 * provider-pro=1500 · provider-premium=3000 · guardian-solo=800 ·
 * guardian-family=1500 · org-starter=4900 · org-team=9900 · org-scale=19900,
 * USD minor units, month+year cadences, annual = exactly
 * MARKET_CATALOG_ANNUAL_MULTIPLIER × monthly — pinned integer rule).
 *
 * This module is a compiled-constants sibling, NOT a source of truth. The
 * binding floor check runs server-side at commit time (the Save pipeline in
 * `apps/core/internal/catalog`); the server refuses any below-floor amount
 * regardless of anything rendered here. The client NEVER revalidates in
 * lieu of the server and NEVER claims a below-floor attempt as saved — the
 * hints exist only so the wizard can warn adjacent to an amount input.
 *
 * Custom tiers are floor-free BY ABSENCE: a rung key absent from the closed
 * map has no floor — never a refused floor token (absence is the mechanism).
 *
 * Editing any number here requires the floor artefact itself to be re-cut
 * first (a user act + a TKT-316n amendment row) — never an edit in this file
 * alone. If this file and `floor.go` ever drift, `floor.go` wins and this
 * file is wrong.
 */

/** Closed admitted cadence set (2026-11-17 packet: `interval ∈ {month, year}`). */
export const MARKET_CATALOG_INTERVAL_MONTH = 'month' as const;
export const MARKET_CATALOG_INTERVAL_YEAR = 'year' as const;
export const MARKET_CATALOG_INTERVALS: readonly [
  typeof MARKET_CATALOG_INTERVAL_MONTH,
  typeof MARKET_CATALOG_INTERVAL_YEAR,
] = Object.freeze([
  MARKET_CATALOG_INTERVAL_MONTH,
  MARKET_CATALOG_INTERVAL_YEAR,
]);

/** The only admitted currency at launch (ISO 4217 alpha-3; byte-exact `USD`). */
export const MARKET_CATALOG_CURRENCY_USD = 'USD' as const;

/** Pinned integer rule: the annual floor is EXACTLY this multiple of the monthly floor. */
export const MARKET_CATALOG_ANNUAL_MULTIPLIER = 10 as const;

/** The closed Free rung key ("free"). The one chargeability-only row. */
export const MARKET_CATALOG_FREE_KEY = 'free' as const;

/** The closed set of twelve ratified rung keys (lower kebab). */
export type MarketCatalogRungKey =
  | 'free'
  | 'consumer-basic'
  | 'consumer-pro'
  | 'consumer-premium'
  | 'provider-basic'
  | 'provider-pro'
  | 'provider-premium'
  | 'guardian-solo'
  | 'guardian-family'
  | 'org-starter'
  | 'org-team'
  | 'org-scale';

/** Grammar for rung keys: `<segment>-<rung>` lower kebab, `^[a-z][a-z0-9-]{1,19}$`. */
export const MARKET_CATALOG_RUNG_KEY_PATTERN = /^[a-z][a-z0-9-]{1,19}$/;

/** The four ladders of the ratified packet, in spelling order (invariant reference). */
export const MARKET_CATALOG_LADDERS: readonly (readonly MarketCatalogRungKey[])[] =
  Object.freeze([
    Object.freeze([
      'consumer-basic',
      'consumer-pro',
      'consumer-premium',
    ] as const),
    Object.freeze([
      'provider-basic',
      'provider-pro',
      'provider-premium',
    ] as const),
    Object.freeze(['guardian-solo', 'guardian-family'] as const),
    Object.freeze(['org-starter', 'org-team', 'org-scale'] as const),
  ]) as readonly (readonly MarketCatalogRungKey[])[];

/**
 * Monthly floors in USD minor units — the literal IS the ruling. Values
 * verbatim from `floor.go`'s `monthlyFloorMinorUnits` map.
 */
export const MARKET_CATALOG_MONTHLY_FLOOR_MINOR_UNITS: Readonly<
  Record<MarketCatalogRungKey, number>
> = Object.freeze({
  free: 0,
  'consumer-basic': 500,
  'consumer-pro': 1500,
  'consumer-premium': 3000,
  'provider-basic': 500,
  'provider-pro': 1500,
  'provider-premium': 3000,
  'guardian-solo': 800,
  'guardian-family': 1500,
  'org-starter': 4900,
  'org-team': 9900,
  'org-scale': 19900,
});

/**
 * Annual floors in USD minor units — EXACTLY
 * `MARKET_CATALOG_ANNUAL_MULTIPLIER ×` the monthly integer, verbatim from the
 * pinned integer rule in `floor.go` (there is no stored annual row to drift;
 * `floor.go` constructs them the same way at runtime).
 */
export const MARKET_CATALOG_ANNUAL_FLOOR_MINOR_UNITS: Readonly<
  Record<MarketCatalogRungKey, number>
> = Object.freeze({
  free: 0,
  'consumer-basic': 5000,
  'consumer-pro': 15000,
  'consumer-premium': 30000,
  'provider-basic': 5000,
  'provider-pro': 15000,
  'provider-premium': 30000,
  'guardian-solo': 8000,
  'guardian-family': 15000,
  'org-starter': 49000,
  'org-team': 99000,
  'org-scale': 199000,
});

/**
 * Monthly floor for `rungKey`, or `undefined` when the key is absent from
 * the closed set (a custom tier — floor-free by absence). Non-authoritative.
 */
export function marketCatalogMonthlyFloorMinorUnits(
  rungKey: string,
): number | undefined {
  return (
    MARKET_CATALOG_MONTHLY_FLOOR_MINOR_UNITS as Readonly<Record<string, number>>
  )[rungKey];
}

/**
 * Annual floor for `rungKey` (monthly × MARKET_CATALOG_ANNUAL_MULTIPLIER),
 * or `undefined` when the key is absent from the closed set (a custom tier —
 * floor-free by absence). Non-authoritative.
 */
export function marketCatalogAnnualFloorMinorUnits(
  rungKey: string,
): number | undefined {
  return (
    MARKET_CATALOG_ANNUAL_FLOOR_MINOR_UNITS as Readonly<Record<string, number>>
  )[rungKey];
}

/**
 * Floor for `rungKey` under the given interval (`month` | `year`), USD minor
 * units, or `undefined` when the key is absent from the closed set (a custom
 * tier — floor-free by absence). Non-authoritative; the server enforces.
 */
export function marketCatalogFloorMinorUnits(
  rungKey: string,
  interval:
    | typeof MARKET_CATALOG_INTERVAL_MONTH
    | typeof MARKET_CATALOG_INTERVAL_YEAR,
): number | undefined {
  return interval === MARKET_CATALOG_INTERVAL_YEAR
    ? marketCatalogAnnualFloorMinorUnits(rungKey)
    : marketCatalogMonthlyFloorMinorUnits(rungKey);
}

/** Reports whether `rungKey` is byte-exactly the Free row. Never a substring match. */
export function isMarketCatalogFreeKey(rungKey: string): boolean {
  return rungKey === MARKET_CATALOG_FREE_KEY;
}
