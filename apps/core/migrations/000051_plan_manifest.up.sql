-- 000051_plan_manifest — TKT-365d: the platform-global, value-free,
-- migration-provisioned manifest carrier (ADR-012d D-14; D-4 boot-time
-- read-only verification; the ADR-012d database-lead ACCEPT advisory).
--
-- WHY (migration-policy §1 — migrations carry a production-only
-- purpose): production needs a durable, deploy-time, read-only record of
-- which platform catalogue artefacts were verified, so the boot/readiness
-- gate has ONE indexed read to answer "may this deployment sell the
-- catalogue" — instead of dialing the payment provider at boot and
-- instead of trusting "the migration was green". This migration creates
-- the carrier and its SENTINEL rows only: it performs no outbound traffic
-- of any class, calls no payment API, reads no vault, and mints no
-- artefact. Every seed row ships status='unverified', digest NULL,
-- checked_at/expires_at NULL — NEVER a verified digest. ONLY the
-- deploy-time provisioner (TKT-365c) persists a verified digest; ONLY it
-- (or a human re-running it) can move a row out of sentinel. The app
-- server NEVER writes this table.
--
-- Go-first chain (migration-policy §1): the Bun model
-- (models.PlanManifest in apps/core/internal/models/plan_manifest_bun.go,
-- registered in PublicModels() — apps/core/internal/models/public.go)
-- landed in the same commit as this pair. `cmd/migrate` exposes only
-- up/down/fresh/status/one/up-to (measured at HEAD) — no `diff`
-- subcommand exists; the DDL below is the hand-reviewed twin of the
-- model, transcribed from the model tags and nothing else:
--   * bun plan_key pk                ↔ TEXT PRIMARY KEY
--   * bun digest nullzero            ↔ TEXT NULL (NULL = sentinel)
--   * bun status notnull default:'unverified' ↔ TEXT NOT NULL DEFAULT 'unverified'
--   * bun checked_at nullzero        ↔ TIMESTAMPTZ NULL
--   * bun expires_at nullzero        ↔ TIMESTAMPTZ NULL
--
-- Constraint-shape ruling (TKT-365d design pass, 2026-11-16): the
-- closed token set is exactly `unverified|verified`; DEFAULT
-- 'unverified' is the fail-closed cell (any accidental write lands
-- sentinel) — the byte-mirror of the 000050 closed-token posture. NO
-- CHECK constraint at DDL — consistent with the 000050_plan_registry
-- and 000006_tenant_journey_checks posture (intentionally no plan
-- CHECK). The closed enum is enforced at the seams. UNIQUE(plan_key) is
-- the PRIMARY KEY. A TTL-class index rides expires_at (the ADR-012d
-- database-lead ACCEPT advisory: "UNIQUE(plan_key) + a TTL index
-- relationship to the reconciler verdict carrier"); the verdict carrier
-- itself remains TKT-365c's to land.
--
-- Seed: idempotent INSERT ... ON CONFLICT (plan_key) DO NOTHING with
-- exactly the four paying-only keys ruled by the 2026-11-15 product
-- ruling (ADR-012e D1/D-16) — byte-equal, lower-case, hyphenated, ASCII:
-- exactly `pro`, `scale`, `enterprise-monthly`, `enterprise-annual`.
-- The bare key `enterprise` is never minted. Every seed row ships
-- status='unverified', digest NULL, checked_at/expires_at NULL — never a
-- verified row. Re-runs converge to exactly one row per plan_key.
--
-- Value-free is absolute: no price, currency, amount, cadence,
-- interval, period, tier-name, SKU, interval_count, or unit_amount cell
-- may ride this table now or later — digests are SHA-256 over the
-- canonical projection ("stripe-catalog-digest-v1"); a hex digest is a
-- public value, never reversible to an amount. No tenant_id column, no
-- coupling to the tenant-template chain, no RLS (N/A by construction —
-- platform-global), NO foreign key to public.plans (independent
-- deploy-time lifecycle; either table may be rebuilt by its owning
-- lane; no cascade against the registry).
--
-- Rollback: .down.sql drops the table IF EXISTS. Proven on the
-- disposable pgtest venue (15432 only, never 5432): up ⇒ \d
-- public.plan_manifest ⇒ down ⇒ table gone ⇒ up ⇒ four sentinel rows
-- again; the seed replay is a no-op (ON CONFLICT DO NOTHING).

CREATE TABLE IF NOT EXISTS public.plan_manifest (
    plan_key   TEXT PRIMARY KEY,                -- opaque, closed-enum-bound identity, byte-equal to public.plans.plan_key
    digest     TEXT,                            -- SHA-256 of the canonical projection; NULL = sentinel (never a value)
    status     TEXT NOT NULL DEFAULT 'unverified', -- lifecycle cell: exactly unverified|verified (no CHECK at DDL; seams enforce)
    checked_at TIMESTAMPTZ,                     -- provisioner stamp at verify time; NULL while sentinel
    expires_at TIMESTAMPTZ                      -- manifest TTL bound (checked_at + the provisioner's manifestTTL); NULL while sentinel
);

-- TTL-class index: freshness lapse scans (and the ADR-012d
-- database-lead advisory's TTL-index posture) hit this index.
CREATE INDEX IF NOT EXISTS plan_manifest_expires_at_idx
    ON public.plan_manifest (expires_at);

INSERT INTO public.plan_manifest (plan_key, digest, status, checked_at, expires_at)
VALUES ('pro',NULL,'unverified',NULL,NULL),
       ('scale',NULL,'unverified',NULL,NULL),
       ('enterprise-monthly',NULL,'unverified',NULL,NULL),
       ('enterprise-annual',NULL,'unverified',NULL,NULL)
ON CONFLICT (plan_key) DO NOTHING;
