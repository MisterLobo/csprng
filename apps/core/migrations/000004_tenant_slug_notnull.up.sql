-- 000004_tenant_slug_notnull — backfill public.tenants.slug, then enforce NOT NULL.
--
-- Context: 000002_tenant_slug added `slug TEXT` as NULLABLE because
-- apps/core/cmd/provision-slug only wrote (subdomain, name) and existing
-- rows had no slug value (see the TKT-026 decision log rows "Separate
-- slug and subdomain columns" and "slug column nullable in this slice").
-- This migration is the promised follow-up:
--
--   (a) one-shot backfill of `slug` for every row where it IS NULL,
--       derived from `schema_name` (preferred) or `subdomain`, with a
--       deterministic slugify fallback;
--   (b) `ALTER COLUMN slug SET NOT NULL` so new rows can never omit it.
--
-- In the same slice the Bun model tag moves to
-- `bun:"slug,unique,notnull"` (apps/core/internal/models/public.go) and
-- `internal/provision` writes `slug` (plus `schema_name`) on every
-- create/upsert, so the application and the schema agree going forward.
--
-- `subdomain` and `slug` stay separate columns: the slug is the
-- server-validated canonical identifier that names the Postgres schema
-- `tenant_{slug}` (rbac-rls.md §3.4); the subdomain is the user-chosen
-- host label. They are intentionally initialised to the same value by
-- the provision flow and may diverge later (vanity hostnames).
--
-- Backfill derivation (first match wins, evaluated per row):
--
--   1. `schema_name` looks like `tenant_<slug>` where `<slug>` already
--      matches the slug-format regex → use `<slug>` verbatim. The
--      schema name is preferred because it is the value the platform
--      already derived from the canonical slug at provisioning time.
--   2. `lower(subdomain)` matches the slug-format regex → use it.
--      (`lower` because legacy subdomains predate the lowercase-only
--      provision-slug validator, while the CHECK constraint is
--      lowercase-only, so the derived value must be folded.)
--   3. Otherwise slugify `subdomain`: lowercase, replace every run of
--      non-`[a-z0-9]` with a single `-`, trim leading/trailing `-`,
--      truncate to 64 chars (re-trimming a trailing `-` the truncation
--      may expose). This yields the CHECK shape for every non-empty
--      input.
--   4. Last resort (slugify produced the empty string, e.g. a subdomain
--      of only punctuation): `tenant-<first-8-hex-of-id>`, which is
--      valid by construction and unique per row.
--
-- Uniqueness: two legacy rows can derive the same candidate (e.g.
-- case-variant subdomains, or a candidate that collides with a slug a
-- newer row already carries). The single UPDATE below keeps the
-- earliest `(created_at, id)` claimant's clean candidate and appends
-- `-<first-8-hex-of-id>` to every other claimant. The suffix keeps the
-- value inside the CHECK shape: the 8 hex chars are `[0-9a-f]`, and the
-- trailing-`-` trim after the 64-char truncation covers the case where
-- the truncation lands on the joining hyphen. Rows whose slug is
-- already non-NULL are never touched. A residual collision (a second
-- claimant whose suffixed value also collides) fails loudly via the
-- unique index rather than silently corrupting data.
--
-- The slug-format regex below is copied verbatim from
-- 000002_tenant_slug.up.sql (`tenants_slug_format_chk`) so the two
-- migrations cannot drift. The existing CHECK constraint is kept as-is:
-- after SET NOT NULL its `slug IS NULL OR ...` disjunct is dead but
-- harmless, and keeping it avoids constraint churn.
--
-- Idempotency: the UPDATE only touches rows with `slug IS NULL`, so a
-- re-run after the backfill is a no-op; `ALTER COLUMN ... SET NOT NULL`
-- is idempotent. The matching .down.sql relaxes the column back to
-- nullable (it does NOT null out backfilled values — the backfill is
-- intentionally non-reversible).
--
-- Defensive preamble: tables created by the pre-slug provision fallback
-- (apps/core/internal/provision before this slice created `tenants`
-- without `schema_name`) never received `schema_name`, because
-- 000001's `CREATE TABLE IF NOT EXISTS` is a no-op when the table
-- already exists. The derivation expression below references
-- `schema_name`, so the guards below ensure it (and `slug`, for a DB
-- that somehow skipped 000002) exists before the backfill reads them.
-- `schema_name` stays nullable here — 000001 owns its NOT NULL on
-- fresh DBs; this slice must not re-shape columns outside its remit.
-- A NULL `schema_name` simply falls through to the subdomain branch.
ALTER TABLE public.tenants
    ADD COLUMN IF NOT EXISTS slug TEXT;

ALTER TABLE public.tenants
    ADD COLUMN IF NOT EXISTS schema_name TEXT;

UPDATE public.tenants AS t
SET slug = v.slug
FROM (
    SELECT
        id,
        CASE
            WHEN rn = 1 AND NOT taken THEN cand
            ELSE btrim(LEFT(cand || '-' || LEFT(REPLACE(id::text, '-', ''), 8), 64), '-')
        END AS slug
    FROM (
        SELECT
            c.id,
            c.cand,
            ROW_NUMBER() OVER (PARTITION BY c.cand ORDER BY c.created_at, c.id) AS rn,
            EXISTS (
                SELECT 1
                FROM public.tenants o
                WHERE o.slug = c.cand
                  AND o.id <> c.id
            ) AS taken
        FROM (
            SELECT
                id,
                created_at,
                COALESCE(
                    NULLIF(
                        CASE
                            WHEN schema_name ~ '^tenant_([a-z0-9][a-z0-9-]{0,62}[a-z0-9]|[a-z0-9])$'
                                THEN substring(schema_name from '^tenant_(.+)$')
                            WHEN lower(subdomain) ~ '^[a-z0-9][a-z0-9-]{0,62}[a-z0-9]$|^[a-z0-9]$'
                                THEN lower(subdomain)
                            ELSE NULL
                        END,
                        ''
                    ),
                    NULLIF(
                        btrim(LEFT(btrim(regexp_replace(lower(subdomain), '[^a-z0-9]+', '-', 'g'), '-'), 64), '-'),
                        ''
                    ),
                    'tenant-' || LEFT(REPLACE(id::text, '-', ''), 8)
                ) AS cand
            FROM public.tenants
            WHERE slug IS NULL
        ) AS c
    ) AS r
) AS v
WHERE t.id = v.id;

-- Enforce NOT NULL now that every row carries a slug. New rows written
-- by internal/provision always supply slug (and schema_name), so this
-- constraint cannot break the provision flow.
ALTER TABLE public.tenants
    ALTER COLUMN slug SET NOT NULL;
