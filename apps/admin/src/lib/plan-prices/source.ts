/**
 * TKT-316z — the `plan_prices` read seam for the billing rail.
 *
 * The honest posture at this cut: there is NO live read carrier for
 * `public.plan_prices` anywhere at this HEAD — no gateway route, no ops
 * edge route, no core RPC, no RSC channel for the browser-trusted
 * bootstrap bearer (the bearer lives in sessionStorage; an RSC fetch
 * cannot ride it, and the platform-global rows are not own-row data
 * either). Minting a new anonymous/own-row platform-data route at the
 * edge is a perimeter ruling this lane does not own.
 *
 * So this seam returns an empty set at this cut by construction — the
 * rail renders the honest "not yet reconciled" state until the
 * provision-catalog reconcile runs (out of band of this lane; rows = 0
 * at cut by design) AND a read carrier lands by ruling. Never a
 * fabricated row, never a cached seed, never Stripe at render (R18/R20).
 *
 * The render path stays a verified-rows reader and never a writer.
 */

import type { PlanPriceRow } from '@/app/onboarding/billing/plan-catalog';

export async function loadPlanPrices(): Promise<PlanPriceRow[]> {
  return [];
}
