-- 000048_saas_subscription_projection — TKT-316h: two additive nullable
-- columns on public.tenants projecting the tenant's platform SaaS Stripe
-- Subscription anchor (subscription_id, `sub_…`-class) and its mapped
-- provider state (subscription_status).
--
-- Go-first chain (migration-policy §1): the Bun models
-- (models.Tenant in apps/core/internal/models/public.go and
-- models.TenantBun in apps/core/internal/models/tenants_bun.go,
-- registered in PublicModels() — registration UNCHANGED, Tenant is
-- already registered) were widened first, in the same commit as this
-- pair. `cmd/migrate` exposes only up/down/fresh/status/one/up-to
-- (measured at HEAD) — no `diff` subcommand exists; the two ALTERs
-- below are the hand-reviewed twin of the model widen, transcribed
-- from the model tags (nullzero,type:text ↔ TEXT NULL), and nothing
-- else: nullable, no default, no UNIQUE beyond the named constraint,
-- no CHECK, no backfill, no seed. The plan-pointer column is untouched
-- (`plan TEXT NOT NULL DEFAULT 'starter'`, 000001_init.up.sql:34) and
-- gains no enum/CHECK — vocabulary caps and the registry are ADR-012a
-- D-6/D-7's, never this migration's.
--
-- subscription_id is UNIQUE at the DDL (one Stripe Subscription anchors
-- at most one tenant row). subscription_status is CORROBORATING
-- TELEMETRY ONLY — never a decision input, never read at any admission
-- seam, never rendered or logged raw (ADR-012a D6; ADR-047 D4 closed
-- vocabulary over an unknown ⇒ deterministic error, handled at the
-- confirm seam, never here).
--
-- Rollback: .down.sql drops both columns. Proven on a scratch venue
-- (create-only dedicated venue, psql round-trip): up ⇒ columns present
-- ⇒ down ⇒ columns gone ⇒ up ⇒ present.

ALTER TABLE public.tenants
    ADD COLUMN subscription_id TEXT UNIQUE,
    ADD COLUMN subscription_status TEXT;
