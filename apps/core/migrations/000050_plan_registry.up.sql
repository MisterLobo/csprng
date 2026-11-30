-- 000050_plan_registry — TKT-365b: the platform-global, value-free
-- plan registry (ADR-012d D1; ADR-012a D1/D3; ADR-012e D1).
--
-- WHY (migration-policy §1 — migrations carry a production-only
-- purpose): production needs a durable, deploy-time record of the four
-- paying-only plan keys the platform sells, so the confirm seam and
-- every downstream catalogue lane can answer existence/lifecycle/
-- presence questions against the database instead of against any payment
-- provider — and so those answers exist before the first tenant is asked
-- to pay. This migration creates the substrate only: it performs no
-- outbound traffic of any class, calls no payment API, reads no vault,
-- and mints no artefact. price_present ships false for every row and flips only
-- under the deploy-time provisioner's verify-after-create authority
-- (ADR-012d D3) — never here.
--
-- Go-first chain (migration-policy §1): the Bun model
-- (models.Plan in apps/core/internal/models/plans_bun.go, registered in
-- PublicModels() — apps/core/internal/models/public.go) landed in the
-- same commit as this pair. `cmd/migrate` exposes only
-- up/down/fresh/status/one/up-to (measured at HEAD) — no `diff`
-- subcommand exists; the DDL below is the hand-reviewed twin of the
-- model, transcribed from the model tags and nothing else:
--   * bun plan_key pk                ↔ TEXT PRIMARY KEY
--   * bun status notnull default:'active' ↔ TEXT NOT NULL DEFAULT 'active'
--   * bun retired_at nullzero        ↔ TIMESTAMPTZ NULL
--   * bun price_present notnull default:false ↔ BOOLEAN NOT NULL DEFAULT false
--
-- Constraint-shape ruling (TKT-365b decision log, 2026-11-16): the
-- closed token set is exactly `active|retired`; DEFAULT 'active';
-- NO CHECK constraint at DDL — consistent with the 000006_tenant_journey_checks
-- posture (intentionally NO plan CHECK; header :31-35) and ADR-012a's
-- recorded no-CHECK intent. The closed enum is enforced at the seams.
--
-- Seed: idempotent INSERT ... ON CONFLICT (plan_key) DO NOTHING with
-- exactly the four paying-only keys ruled by the 2026-11-15 product
-- R-number ruling (`bb1527544`; codified in accepted ADR-012e D1/D-16) —
-- byte-equal, lower-case, hyphenated, ASCII: exactly `pro`,
-- `scale`, `enterprise-monthly`, `enterprise-annual`. The bare key
-- `enterprise` is never minted. Every seed row ships
-- price_present=false and status='active'. Re-runs converge to exactly
-- one row per plan_key.
--
-- No tenant_id column, no coupling to the tenant-template chain, no
-- RLS (N/A by construction — platform-global). No price, currency, amount, cadence,
-- interval, period, tier-name, SKU, or unit_amount cell may ride this
-- table now or later — the value-free gate
-- (apps/core/internal/models/plans_valuefree_test.go, TKT-365b AC7)
-- fails closed on any amount-class column name.
--
-- Rollback: .down.sql drops the table IF EXISTS. Proven on the
-- disposable pgtest venue (15432 only, never 5432): up ⇒ \d public.plans
-- ⇒ down ⇒ table gone ⇒ up ⇒ four rows again; the seed replay is a
-- no-op (ON CONFLICT DO NOTHING).

CREATE TABLE IF NOT EXISTS public.plans (
    plan_key      TEXT PRIMARY KEY,               -- opaque, closed-enum-bound identity
    status        TEXT NOT NULL DEFAULT 'active', -- lifecycle cell: exactly active|retired (no CHECK at DDL; 2026-11-16 ruling)
    retired_at    TIMESTAMPTZ,                    -- NULL while active
    price_present BOOLEAN NOT NULL DEFAULT false   -- presence signal; never a number
);

INSERT INTO public.plans (plan_key, status, price_present)
VALUES ('pro','active',false), ('scale','active',false), ('enterprise-monthly','active',false), ('enterprise-annual','active',false)
ON CONFLICT (plan_key) DO NOTHING;
