/**
 * TKT-316z — billing plan catalog (pure render model).
 *
 * The billing rail renders exactly three plan *classes* — Pro, Scale,
 * Enterprise — with Enterprise admitting at both cadences (monthly and
 * annual). The only value source is `public.plan_prices` filtered to
 * `verdict='verified'` (R18/R19); never a direct Stripe artefact at
 * render, never a hardcoded price, never Starter/Free.
 *
 * The module is pure (no DOM, no fetch, no clock) so the fixture tests
 * drive it deterministically. `PlanPriceRow` mirrors the committed
 * 000059_plan_prices shape exactly — including the NULL-envelope
 * invariant the DDL enforces (`unit_amount_minor IS NULL ⇔ currency IS
 * NULL AND interval IS NULL`), pinned here at the reader so a corrupt
 * row is discarded rather than rendered.
 */

/** The verified price tuple per plan_key, as stored in public.plan_prices. */
export interface PlanPriceRow {
  plan_key: string;
  verdict: 'unverified' | 'verified';
  price_id: string | null;
  unit_amount_minor: number | null;
  currency: string | null;
  interval: string | null;
  created_at: string;
}

/** The three renderable plan classes. Enterprise admits at two cadences. */
export type PlanClass = 'Pro' | 'Scale' | 'Enterprise';

export const PLAN_CLASS_OPTIONS: readonly PlanClass[] = [
  'Pro',
  'Scale',
  'Enterprise',
] as const;

export type EnterpriseCadence = 'monthly' | 'annual';

/** The wire plan_key for each (class, cadence) pair. */
export function planKeyForClass(
  planClass: PlanClass,
  cadence: EnterpriseCadence,
): string {
  if (planClass === 'Pro') return 'pro';
  if (planClass === 'Scale') return 'scale';
  return cadence === 'monthly' ? 'enterprise-monthly' : 'enterprise-annual';
}

/** Map a wire plan_key back to its class (and cadence for Enterprise). */
export function classForPlanKey(
  planKey: string,
): { planClass: PlanClass; cadence: EnterpriseCadence } | null {
  switch (planKey) {
    case 'pro':
      return { planClass: 'Pro', cadence: 'monthly' };
    case 'scale':
      return { planClass: 'Scale', cadence: 'monthly' };
    case 'enterprise-monthly':
      return { planClass: 'Enterprise', cadence: 'monthly' };
    case 'enterprise-annual':
      return { planClass: 'Enterprise', cadence: 'annual' };
    default:
      return null;
  }
}

/**
 * The rows that may render: verdict='verified' and the NULL-envelope
 * invariant holds. Anything else is discarded — the rail never renders
 * a partial envelope or an unverified pointer.
 */
export function verifiedRows(rows: readonly PlanPriceRow[]): PlanPriceRow[] {
  return rows.filter((row) => {
    if (row.verdict !== 'verified') return false;
    const hasAmount = row.unit_amount_minor != null;
    const currencyNull = row.currency == null;
    const intervalNull = row.interval == null;
    return hasAmount
      ? !currencyNull && !intervalNull
      : currencyNull && intervalNull;
  });
}

/** The verified row for one wire plan_key, or null when none exists. */
export function priceFor(
  rows: readonly PlanPriceRow[],
  planKey: string,
): PlanPriceRow | null {
  return verifiedRows(rows).find((row) => row.plan_key === planKey) ?? null;
}

/**
 * Minor-units → display amount. ISO 4217 currency is stored lowercase;
 * Intl.NumberFormat honors the case it is given, so normalize for
 * display. Whole-major currencies (JPY-style zero-minor) are out of the
 * catalog (USD-first corpus) — formatted as-usual for 2-minor invariants.
 */
export function formatMinor(amount: number, currency: string): string {
  const normalized = currency.trim().toUpperCase();
  try {
    return new Intl.NumberFormat('en-US', {
      style: 'currency',
      currency: normalized,
    }).format(amount / 100);
  } catch {
    return `${normalized} ${(amount / 100).toFixed(2)}`;
  }
}
