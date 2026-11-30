-- 000056_public_market_transit_verdicts.up.sql
--
-- TKT-316s — public.market_transit_verdicts: the last-known-state
-- verdict ledger for the existing-tenant Transit backfill
-- (`admin transit-backfill`; internal/backfill/market_transit.go).
--
-- WHY this table exists: existing active tenants at cut time never
-- got the `market`-purpose per-purpose Transit key (`<slug>-market`,
-- ADR-026 per-purpose KEK hierarchy). The backfill verb installs it
-- through the existing EnsurePerPurposeKeys ergonomic (no bespoke
-- creation path) and records one verdict row per tenant here so the
-- operator can see, per tenant, whether the key was already present
-- (provisioned), was created by the sweep (backfilled), or could not
-- be ensured because Transit errored (refused). The table is
-- last-known-state only — sweep history is deliberately not kept;
-- rows are single-slot upserted (UNIQUE (tenant_id), never a PRIMARY
-- KEY) by the verb, gated by a compare-and-skip so an unchanged
-- repeat sweep writes nothing and checked_at freezes until a state
-- transition occurs. No audit row of any class is emitted (the
-- verdict ledger is private operational state; ADR-041f D8).
-- No INSERT happens by migration — rows are written only from the
-- verb, only on a state transition.
--
-- `tenant_id` is UUID NOT NULL: the NULL arm of the opaque_records
-- predicate is deliberately absent (this table never carries platform
-- rows) and the predicate order is app.current_tenant-first.
-- Sweeps run as B1/admin with app.is_b1_admin = 'true'; nothing else
-- writes this table. USING-only policy (no WITH CHECK), mirroring the
-- 000011_rls_enforcement / 000012_rls_force_rls precedent: every
-- ENABLE / FORCE / CREATE POLICY rides a DO $$ guard so a re-run
-- converges instead of failing.
--
-- Pinned shape (TKT-316s Scope 3): closed status class; scope pinned
-- to 'tenant_market'; migration_time_act fixed at 1 for this
-- invocation's version (never bumped at runtime); detail_jsonb holds
-- operator-facing class-only tokens only (the refused path persists
-- exactly {"class":"transit_unreachable"}) — never raw SDK/network
-- error text, never logged, never audited into any other class.

CREATE TABLE IF NOT EXISTS public.market_transit_verdicts (
    tenant_id          UUID        NOT NULL,
    status             TEXT        NOT NULL CHECK (status IN ('provisioned','backfilled','refused')),
    mount_slug         TEXT        NOT NULL,
    migration_time_act INTEGER     NOT NULL DEFAULT 1,
    checked_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    scope              TEXT        NOT NULL DEFAULT 'tenant_market'
                                       CHECK (scope = 'tenant_market'),
    detail_jsonb       JSONB       NULL,
    UNIQUE (tenant_id)
);

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'market_transit_verdicts'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
    ) THEN
        ALTER TABLE public.market_transit_verdicts ENABLE ROW LEVEL SECURITY;
    END IF;
END
$$;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_class c
        JOIN pg_namespace n ON n.oid = c.relnamespace
        WHERE c.relname = 'market_transit_verdicts'
          AND n.nspname = 'public'
          AND c.relrowsecurity = true
          AND c.relforcerowsecurity = true
    ) THEN
        ALTER TABLE public.market_transit_verdicts FORCE ROW LEVEL SECURITY;
    END IF;
END
$$;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM pg_policy
        WHERE polname = 'tenant_isolation_market_transit_verdicts'
          AND polrelid = 'public.market_transit_verdicts'::regclass
    ) THEN
        DROP POLICY tenant_isolation_market_transit_verdicts ON public.market_transit_verdicts;
    END IF;
END
$$;

-- B1 admins see all verdicts (cross-tenant sweep reads). Tenant-scoped
-- reads filter by app.current_tenant. app.current_tenant is read
-- WITHOUT missing-ok (unset errors SQLSTATE 42704 and aborts the
-- statement, fail-closed); app.is_b1_admin is read with missing-ok per
-- the opaque_records precedent. app.current_tenant arm FIRST — do not
-- reorder; do not add a tenant_id IS NULL arm (tenant_id is NOT NULL).
CREATE POLICY tenant_isolation_market_transit_verdicts ON public.market_transit_verdicts
    USING (tenant_id = current_setting('app.current_tenant')::UUID
           OR current_setting('app.is_b1_admin', true) = 'true');
