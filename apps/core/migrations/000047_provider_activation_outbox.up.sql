-- 000047_provider_activation_outbox — TKT-331g: the ProviderActivated
-- transactional outbox, tenant_template.
-- provider_activation_outbox (Bun model
-- models.ProviderActivationOutbox).
--
-- GENERATED (migration-policy §1 Go-first chain): rendered-and-transcribed
-- from the single-sourced Go struct in
-- apps/core/internal/models/provider_activation_outbox.go, registered in
-- TenantModels() (apps/core/internal/models/tenant.go). The CREATE TABLE
-- below is transcribed from Bun's own schema renderer —
-- db.NewCreateTable().Model((*models.ProviderActivationOutbox)(nil))
-- (bun v1.2.18) — run against the registered model on 2026-11-09, which
-- emitted exactly:
--   CREATE TABLE "provider_activation_outbox" ("id" uuid NOT NULL
--   DEFAULT gen_random_uuid(), "provider_id" uuid NOT NULL, "tenant_id"
--   text NOT NULL, "event_type" text NOT NULL DEFAULT
--   'provider.activated', "payload" jsonb NOT NULL, "attempts" INTEGER
--   NOT NULL DEFAULT 0, "last_error" text, "processed" BOOLEAN NOT NULL
--   DEFAULT false, "processed_at" TIMESTAMPTZ, "dead_letter" BOOLEAN
--   NOT NULL DEFAULT false, "created_at" TIMESTAMPTZ NOT NULL DEFAULT
--   now(), PRIMARY KEY ("id"), UNIQUE ("provider_id"))
-- The ONLY transcription edits are mechanical, disclosed here:
-- (1) the table is qualified `tenant_template.` (000020 header
-- precedent: bare `tenant_template`, three-part names rejected by
-- Postgres); (2) IF NOT EXISTS added (migration-policy §3 idempotency);
-- (3) quoted identifiers unquoted and one column per line (000035/000042
-- transcription precedent); (4) base types uppercased to the file
-- convention (`text`→TEXT, `uuid`→UUID — byte-identical types,
-- formatting only); (5) Bun's anonymous `UNIQUE ("provider_id")` table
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
-- WHY: after the ADR-040 release transaction commits a provider `active`
-- (D4/D7), the async embedding + graph sync for that one provider must
-- run without blocking or rolling back registration, and a failed
-- release must never fire the event. The transactional outbox is that
-- carrier: the release transaction inserts one row in the SAME
-- transaction as the `active` write (ON CONFLICT (provider_id) DO
-- NOTHING), so commit and event are atomic. UNIQUE(provider_id) gives
-- registration/readmission idempotency at the row — one activation sync
-- per provider, ever — because the derived stores are convergent and
-- the worker is idempotent. The worker (internal/providersync, binary
-- cmd/provider-sync) drains unprocessed rows per tenant; at attempts
-- >= 3 a row is dead-lettered and stops polling until an operator
-- requeues it. Tenancy is the schema (search_path), never a column and
-- never RLS — tenant_id is the event payload's tenant key, mirrored
-- from AuditLogOutbox.

CREATE TABLE IF NOT EXISTS tenant_template.provider_activation_outbox (
    id UUID NOT NULL DEFAULT gen_random_uuid(),
    provider_id UUID NOT NULL,
    tenant_id TEXT NOT NULL,
    event_type TEXT NOT NULL DEFAULT 'provider.activated',
    payload JSONB NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    last_error TEXT,
    processed BOOLEAN NOT NULL DEFAULT false,
    processed_at TIMESTAMPTZ,
    dead_letter BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    CONSTRAINT provider_activation_outbox_provider_id_key UNIQUE (provider_id)
);
