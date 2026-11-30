-- 000046_provider_redemption_tokens — TKT-331e: the ADR-040 D7 Part 3
-- Step 1 redemption-token store, tenant_template.
-- provider_redemption_tokens (Bun model models.ProviderRedemptionToken).
--
-- GENERATED (migration-policy §1 Go-first chain): rendered-and-transcribed
-- from the single-sourced Go struct in
-- apps/core/internal/models/provider_redemption_token.go, registered in
-- TenantModels() (apps/core/internal/models/tenant.go). The CREATE TABLE
-- below is transcribed from Bun's own schema renderer —
-- db.NewCreateTable().Model((*models.ProviderRedemptionToken)(nil))
-- (bun v1.2.18) — run against the registered model on 2026-11-09, which
-- emitted exactly:
--   CREATE TABLE "provider_redemption_tokens" ("id" uuid NOT NULL
--   DEFAULT gen_random_uuid(), "submission_key" text NOT NULL,
--   "email_lookup" text NOT NULL, "token_hash" text NOT NULL,
--   "expires_at" TIMESTAMPTZ NOT NULL, "consumed_at" TIMESTAMPTZ,
--   "created_at" TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY ("id"),
--   UNIQUE ("token_hash"))
-- The ONLY transcription edits are mechanical, disclosed here:
-- (1) the table is qualified `tenant_template.` (000020 header
-- precedent: bare `tenant_template`, three-part names rejected by
-- Postgres); (2) IF NOT EXISTS added (migration-policy §3 idempotency);
-- (3) quoted identifiers unquoted and one column per line (000035/000042
-- transcription precedent); (4) base types uppercased to the file
-- convention (`text`→TEXT, `uuid`→UUID — byte-identical types,
-- formatting only); (5) Bun's anonymous `UNIQUE ("token_hash")` table
-- constraint is given its conventional generated name as a named
-- CONSTRAINT (000016 precedent:
-- `CONSTRAINT audit_log_outbox_audit_log_id_key UNIQUE (audit_log_id)`)
-- — the ddlparity parity parser only accepts the CONSTRAINT-prefixed
-- table-constraint form. Column names, nullability, defaults, and
-- PK/UNIQUE membership are byte-identical to Bun's output.
-- The throwaway render probe lived at
-- apps/core/internal/models/zz_render_probe_test.go, ran once, and was
-- deleted after the run — never staged. The tenant-model parity gate
-- (TestTenantModelsParityWithTenantTemplate, whose named migration list
-- carries this file) proves model and SQL agree. Nothing here is
-- hand-invented beyond that transcription.
--
-- WHY: the D7 Step 1 redemption token is a mailbox-possession bearer
-- minted by the approval-send (TKT-331f) and redeemed exactly once
-- against the pending record. Its carrier must be tenant-scoped (the
-- tenant's own schema — the same isolation as
-- tenant_template.provider_evidence_submissions, 000045), single-use,
-- and expiring. Only the token hash (SHA-256 hex) is stored — never
-- plaintext — so a leaked token table cannot leak a redeemable bearer;
-- the plaintext invitation precedent is the deliberate deviation the
-- ADR names. consumed_at is the one invalidation mechanism: redemption
-- sets it, and approval-send rotation sets it on prior unconsumed rows,
-- so a re-send invalidates the earlier link without a second mechanism
-- (no generation counter — one mechanism, one truth). token_hash is
-- UNIQUE so a hash collision cannot mint a second row for the same
-- bearer. submission_key/email_lookup are copied onto the row at mint
-- (TKT-331f) so redemption only compares the token; there is
-- deliberately no requirement_set_key — the pending record remains the
-- sole requirement-set carrier (ADR-040 round-15 pin). Tenancy is the
-- schema (search_path), never a column and never RLS.

CREATE TABLE IF NOT EXISTS tenant_template.provider_redemption_tokens (
    id UUID NOT NULL DEFAULT gen_random_uuid(),
    submission_key TEXT NOT NULL,
    email_lookup TEXT NOT NULL,
    token_hash TEXT NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    consumed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    CONSTRAINT provider_redemption_tokens_token_hash_key UNIQUE (token_hash)
);
