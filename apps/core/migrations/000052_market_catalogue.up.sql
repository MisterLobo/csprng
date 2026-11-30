-- 000052_market_catalogue — TKT-316n Stage A: the value-free market
-- catalogue substrate (four objects, one pair).
--
--   public.market_template      — the value-free, platform-global template
--                                 carrier (ADR-041f D2 carrier ruling
--                                 2026-11-16; `type ∈ {plan, addon}`
--                                 discriminator pinned 2026-11-17
--                                 pre-cut; 2026-11-17 SUPERSESSION pins
--                                 twelve seed rows)
--   public.mint_outbox          — the pre-publish carrier for
--                                 market-mint snapshot events (Scope
--                                 item 12 / AC13; user ruling
--                                 2026-11-17 in-session: 'outbox';
--                                 ADR-042 D4 shape, accepted
--                                 `bd9a3442`; drained by a
--                                 PlatformRelay-shaped relay)
--   tenant_template.price_changes     — the D4 authoring-Save history
--                                 (ADR-041f D4 step 2); append-only,
--                                 audit-like, hash-only/mask-only
--   tenant_template.mint_dedup_ledger — the mint consumer's pre-insert
--                                 dedup store (security ruling
--                                 2026-11-17: consumer-side UNIQUE
--                                 before any carrier call; digest
--                                 compare at the Query boundary)
--
-- WHY (migration-policy §1 — migrations carry a production-only
-- purpose): production needs a durable, deploy-time record of the
-- persona-grouped template tokens the tenant-authored market catalogue
-- may bind, a pre-publish carrier for the Save → mint hand-off, and
-- the two tenant-schema ledgers the D4/D5 seams ride — all of which
-- must exist before the first tenant authors a catalogue, so the Save
-- and the mint read pg instead of any payment provider. This migration
-- creates the substrate only: it performs no outbound traffic of any
-- class of any kind, calls no payment API, reads no vault, and mints no
-- artefact. price_present ships false for every row forever — on this
-- carrier it is a constant-false presence signal (2026-11-17
-- M-PresenceSemantics ruling), never a number of any kind.
--
-- Go-first chain (migration-policy §1): the Bun models
-- (models.MarketTemplate / models.MintOutbox in
-- apps/core/internal/models/market_catalogue_bun.go, registered in
-- PublicModels(); models.PriceChanges / models.MintDedupLedger,
-- registered in TenantModels() — apps/core/internal/models/public.go /
-- tenant.go) landed in the same commit as this pair. `cmd/migrate`
-- exposes only up/down/fresh/status/one/up-to (measured at HEAD) — no
-- `diff` subcommand exists; the DDL below is the hand-reviewed twin of
-- the models, transcribed from Bun's own schema renderer
-- (bun v1.2.18, db.NewCreateTable().Model(...).IfNotExists().String(),
-- run once 2026-11-17 against the registered models and deleted
-- after the run — never staged). The transcription edits, all
-- mechanical, disclosed here:
--   (1) tenant tables qualified `tenant_template.` (000020/000047
--       precedent: bare `tenant_template`, three-part names rejected
--       by Postgres);
--   (2) quoted identifiers unquoted and one column per line
--       (000035/000042 precedent);
--   (3) base types uppercased to the file convention
--       (output bytes identical to the renderer, formatting only);
--   (4) Bun's anonymous `UNIQUE ("snapshot_uuid")` is given its
--       conventional generated name as a named CONSTRAINT
--       (000016/000047 precedent — the ddlparity parser only accepts
--       the CONSTRAINT-prefixed table-constraint form); the composite
--       dedup artifact on mint_dedup_ledger rides the composite
--       PRIMARY KEY (see the table's own note) — no separate UNIQUE
--       constraint was minted there.
--   (5) hand-added, NOT Bun-renderable, mandated by the pinned shape:
--       CHECK (type IN ('plan','addon')) on public.market_template
--       (Bun cannot render CHECK), the COMMENT ON TABLE
--       value-free law note, the CREATE SCHEMA IF NOT EXISTS
--       tenant_template declaration (idempotent; the full chain owns
--       the schema since 000001_init, and this pair applies cleanly
--       onto an empty venue), the REVOKE pair on
--       tenant_template.price_changes (AC3 / ADR-041f D10 row 1,
--       re-grounded 2026-11-16 by addition), and the seed INSERT.
-- Column names, nullability, defaults, and PK/UNIQUE membership are
-- byte-identical to Bun's output except the disclosed additions.
--
-- market_template CHECK posture: the type discriminator carries a DDL
-- CHECK exactly as pinned (the closed enum `{plan, addon}` is a
-- structural constant, not a token set that evolves with lifecycle);
-- lifecycle carries NO CHECK at DDL — consistent with the 000050
-- posture (intentionally no enum CHECK; seams enforce). persona and
-- lifecycle token vocabularies beyond the closed sets are enforced at
-- the seams, never at DDL.
--
-- APPEND-ONLY BAR (tenant_template.price_changes): the table is
-- audit-like — never UPDATEd, never DELETEd at the application layer
-- (house precedent, 000015_audit_log). The REVOKE pair below strips
-- INSERT/UPDATE/DELETE from the PUBLIC pseudo-role; every non-owner
-- role is therefore default-deny on the table. The tenant role itself
-- holds no explicit grant here — INSERT stays available to the table
-- OWNER (the application's own connection), which is the D4 Save's
-- writer. NO trigger is installed: house precedent
-- (000015_audit_log note; 000027 ruling-3 posture) keeps append-only
-- bars at the application layer + privilege layer, and a
-- tenant_template-only trigger would fork the runtime per-tenant
-- shape (EnsureTenantSchema has no trigger seam) — if an owner rules a
-- DB-enforced bar it rides a follow-up migration by addition.
-- FORCE RLS is deliberately NOT installed: the ADR-041f D10 row 1
-- re-grounding (2026-11-16) rejected it as default-deny/placebo on
-- tenant carriers; the re-grounded pin is REVOKE UPDATE/DELETE +
-- append-only bar, exactly this pair.
--
-- Seed: idempotent INSERT ... ON CONFLICT (key) DO NOTHING with
-- exactly the twelve 2026-11-17-ruled tokens (ADR-041f 2026-11-17
-- SUPERSESSION rows): `free` + eleven paid rungs in the grouped
-- taxonomy — consumer-basic|consumer-pro|consumer-premium ·
-- provider-basic|provider-pro|provider-premium ·
-- guardian-solo|guardian-family · org-starter|org-team|org-scale.
-- Every row is type='plan' (zero type='addon' rows ever seeded),
-- price_present=false, lifecycle='active'. No amount, currency,
-- cadence, interval, period, tier, SKU, or price-class cell appears
-- here or ever may (value-free gate:
-- apps/core/internal/models/market_template_valuefree_test.go).
-- Re-runs converge to exactly one row per key.
--
-- No tenant_id column anywhere in the public pair;
-- tenant_id appears nowhere (the tenant is the schema for the
-- tenant-schema pair). No FK of any kind in any of the four objects.
-- Rollback: .down.sql drops the four objects IF EXISTS. Proven on the
-- disposable pgtest venue (15432 only, never 5432): up ⇒ \d each table
-- ⇒ down ⇒ gone ⇒ up ⇒ the twelve rows again; the seed replay is a
-- no-op (ON CONFLICT DO NOTHING).

CREATE TABLE IF NOT EXISTS public.market_template (
    key           TEXT PRIMARY KEY,                -- opaque, closed-enum-bound identity; twelve ruled 2026-11-17 keys
    type          TEXT NOT NULL CHECK (type IN ('plan','addon')), -- the 2026-11-17 discriminator (DDL-carried; seams enforce)
    persona       TEXT NOT NULL,                   -- ladder/segment token (consumer|provider|guardian|org; universal for the Free row)
    lifecycle     TEXT NOT NULL,                   -- lifecycle cell: exactly active|retired (no CHECK at DDL; seams enforce)
    price_present BOOLEAN NOT NULL DEFAULT false    -- presence-only signal; constant-false on this carrier, never a number
);

COMMENT ON TABLE public.market_template IS
    'value-free market template carrier (TKT-316n, ADR-041f): existence/presence/lifecycle/persona/class/keyset answers only; no value-class cell of any kind may ever ride this table (value-free law; gate: internal/models/market_template_valuefree_test.go)';

CREATE TABLE IF NOT EXISTS public.mint_outbox (
    id            UUID NOT NULL DEFAULT gen_random_uuid(),
    subject       TEXT NOT NULL,                     -- 'marketplace.<slug>.mint'-class, bound at publish time (ADR-042 D5)
    payload       JSONB NOT NULL,                    -- snapshot identity ONLY (opaque rowset reference); never a value of any class
    snapshot_uuid UUID NOT NULL,                     -- the save snapshot identity; dedup backstop anchor
    pub_at        TIMESTAMPTZ,                       -- NULL until the relay publishes; set by the relay at publish time
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    CONSTRAINT mint_outbox_snapshot_uuid_key UNIQUE (snapshot_uuid)
);

-- The tenant-schema half: the template schema itself (000001_init
-- creates it in the full chain; re-declared here, idempotently, so
-- this pair applies cleanly onto an empty venue — the venue tests
-- apply this file alone).
CREATE SCHEMA IF NOT EXISTS tenant_template;

CREATE TABLE IF NOT EXISTS tenant_template.price_changes (
    id             UUID NOT NULL DEFAULT gen_random_uuid(),
    snapshot_id    UUID NOT NULL,                    -- the save snapshot identity; one row per changed rung per snapshot
    rung_key       TEXT NOT NULL,                    -- the market_template key of the changed rung (identifiers only, never a value)
    verdict        TEXT NOT NULL,                    -- Save-time verdict class token (mask-only, class-only)
    policy_version TEXT NOT NULL,                    -- the policy/ADR literal the Save ran under
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (id)
);

COMMENT ON TABLE tenant_template.price_changes IS
    'append-only D4 authoring-Save history (TKT-316n, ADR-041f D4): identifiers/versions/verdicts only; never updated, never deleted; no value-class cell of any kind may ever ride this table (value-free law)';

-- AC3 / ADR-041f D10 row 1 (re-grounded 2026-11-16): stripped from
-- PUBLIC; the owner's INSERT stays available (the D4 Save writer);
-- every non-owner role is default-deny.
REVOKE INSERT ON tenant_template.price_changes FROM PUBLIC;
REVOKE UPDATE, DELETE ON tenant_template.price_changes FROM PUBLIC;

CREATE TABLE IF NOT EXISTS tenant_template.mint_dedup_ledger (
    snapshot_uuid UUID NOT NULL,                     -- the save snapshot identity; dedup scope
    kind          TEXT NOT NULL,                     -- closed artefact-kind set (product|price|webhook_endpoint|customer; subscription_shell admitted by the security proviso)
    item_token    TEXT NOT NULL,                     -- value-free template key / snapshot-local opaque item id ([a-z0-9._-], <=255 bytes, ':' excluded)
    digest        TEXT,                              -- SHA-256 canonical-tuple digest (hex); NULL = key claimed, digest pending — never a verdict
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- The pinned "UNIQUE constraint on the full key" is carried as the
    -- composite PRIMARY KEY: unique by definition over exactly
    -- (snapshot_uuid, kind, item_token), one unique btree index, and
    -- Bun requires every tenant model to declare at least one primary
    -- key (TestTenantModelsRegisterWithBun). The security ruling's
    -- full-key UNIQUE is enforced exactly as pinned; the literal
    -- constraint class is the composite PK (flagged for database-lead:
    -- a separate UNIQUE alongside a PK would be a duplicate index).
    PRIMARY KEY (snapshot_uuid, kind, item_token)
);

COMMENT ON TABLE tenant_template.mint_dedup_ledger IS
    'mint consumer pre-insert dedup store (TKT-316n, ADR-041f D5; security ruling 2026-11-17): key + digest only; compare-before-call; never a value of any class rides this table (value-free law)';

INSERT INTO public.market_template (key, type, persona, lifecycle, price_present)
VALUES
    ('free',             'plan', 'universal', 'active', false),
    ('consumer-basic',   'plan', 'consumer',  'active', false),
    ('consumer-pro',     'plan', 'consumer',  'active', false),
    ('consumer-premium', 'plan', 'consumer',  'active', false),
    ('provider-basic',   'plan', 'provider',  'active', false),
    ('provider-pro',     'plan', 'provider',  'active', false),
    ('provider-premium', 'plan', 'provider',  'active', false),
    ('guardian-solo',    'plan', 'guardian',  'active', false),
    ('guardian-family',  'plan', 'guardian',  'active', false),
    ('org-starter',      'plan', 'org',       'active', false),
    ('org-team',         'plan', 'org',       'active', false),
    ('org-scale',        'plan', 'org',       'active', false)
ON CONFLICT (key) DO NOTHING;
