-- 000053_price_overrides_extend — TKT-316n Stage B: the tenant
-- authoring ledger learns to carry the tenant's override amounts as
-- TENANT BUSINESS DATA (option A, user ruling 2026-11-17, in-session:
-- 'A').
--
-- Extends tenant_template.price_changes (000052_market_catalogue) with
-- exactly three NULLABLE cells:
--
--   unit_amount_minor INTEGER NULL  -- the authored override amount, in
--                                    -- minor units of `currency`; integer
--                                    -- by the corpus money grammar
--                                    -- (ADR-012e D-1 lineage); NULL on
--                                    -- legacy rows and on verdict-only
--                                    -- rows forever
--   currency          TEXT NULL     -- ISO 4217 alpha-3, lowercase at the
--                                    -- seed of the house style; NULL
--                                    -- exactly when unit_amount_minor
--                                    -- is NULL
--   interval          TEXT NULL     -- the authored Price cadence token,
--                                    -- closed set {month, year} (the
--                                    -- packet's ratified launch cadences,
--                                    -- 2026-11-17); seams enforce the
--                                    -- closed set, never DDL CHECK
--                                    -- (000050 posture: lifecycle-like
--                                    -- cells carry no DDL enum)
--
-- WHY (migration-policy §1 — migrations carry a production-only
-- purpose): production needs the committed-pg record of the tenant's
-- authored override tuples to exist before the mint consumer can
-- re-derive the artefact rowset from pg (the 2026-11-17 Option A
-- ruling: 'price lives on Stripe only' survives as system-of-truth at
-- rest, not as carrier law between commit-time and mint-time). This
-- migration performs no outbound traffic of any class, calls no
-- payment API, reads no vault, and mints no artefact. It extends the
-- existing append-only ledger in place; it creates nothing new.
--
-- Option A carve-out (2026-11-17, recorded on TKT-316n and in ADR-041f
-- by addition): the value-free law binds the PUBLIC carrier surface
-- (public.market_template — never a value-class cell) and the
-- two-source-drift principle. Tenant-schema rows of
-- tenant_template.price_changes for AUTHORING rows now carry the
-- tenant's own business amounts — tenant business data, not template
-- data. Verdict-only rows (no authored override — e.g. D13(b)
-- mint-refused markers written by the mint consumer) keep all three
-- cells NULL forever.
--
-- APPEND-ONLY BAR unchanged: 000052's REVOKE pair already strips
-- INSERT/UPDATE/DELETE from PUBLIC at the TABLE level; new columns
-- inherit the table's privilege posture, so no re-REVOKE is minted
-- here. The table is never UPDATEd and never DELETEd at the
-- application layer (house precedent, 000015_audit_log); there is no
-- DELETE path anywhere in the lane. A row carrying non-NULL
-- unit_amount_minor is an authored override; the Save is its only
-- writer.
--
-- Tenant materialisation: per-tenant copies pick the columns up from
-- EnsureTenantSchema — TenantModels() registers PriceChanges
-- (internal/models/tenant.go, unchanged by this pair — the same table,
-- the same model) — new schemas get the columns at CREATE TABLE time,
-- and the additive-column convergence pass (TKT-262) backfills the
-- NULL columns onto schemas born before this pair. Do NOT hand-write
-- per-tenant DDL.
--
-- Go-first chain (migration-policy §1): the Bun model extension
-- (internal/models/market_catalogue_bun.go, PriceChanges + three
-- nullzero pointer cells, registered in TenantModels() unchanged)
-- lands in the same commit as this pair. `cmd/migrate` exposes no
-- `diff` subcommand (measured at HEAD, 000052's header); the DDL below
-- is the hand-reviewed twin of the model, transcribed from Bun's
-- CREATE TABLE renderer with the same disclosed mechanical edits as
-- 000052 (schema qualification, formatting only). ADD COLUMN IF NOT
-- EXISTS keeps re-runs convergent.
--
-- Nullable-by-design: unit_amount_minor/currency/interval ship NULL
-- for every pre-existing row; no default is given to any of the three
-- (a default would fabricate values for verdict-only rows).
--
-- Rollback: .down.sql drops exactly these three columns IF EXISTS.
-- Down-guard ruling (never by silence): if any row of any tenant
-- schema carries a non-NULL unit_amount_minor at drop time, STOP and
-- escalate — dropping the columns destroys committed tenant business
-- data; the per-tenant copies are dropped by per-tenant drop only
-- never by this pair.

ALTER TABLE tenant_template.price_changes
    ADD COLUMN IF NOT EXISTS unit_amount_minor INTEGER NULL,
    ADD COLUMN IF NOT EXISTS currency          TEXT NULL,
    ADD COLUMN IF NOT EXISTS interval          TEXT NULL;

COMMENT ON COLUMN tenant_template.price_changes.unit_amount_minor IS
    'authored tenant override amount, minor units of currency (integer; corpus money grammar); NULL on legacy and verdict-only rows forever; tenant business data (option A 2026-11-17), never template data';
COMMENT ON COLUMN tenant_template.price_changes.currency IS
    'ISO 4217 alpha-3 currency code of the authored override; NULL exactly when unit_amount_minor is NULL; tenant business data (option A 2026-11-17), never template data';
COMMENT ON COLUMN tenant_template.price_changes.interval IS
    'authored Price cadence token; closed set {month, year} enforced at the seams, never at DDL; NULL exactly when unit_amount_minor is NULL; tenant business data (option A 2026-11-17), never template data';
