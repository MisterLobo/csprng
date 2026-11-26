-- 000066_live_session_trigger_job — TKT-207ab: the durable live-session
-- trigger job carrier on tenant_template. One row per (tenant_id,
-- booking_id), holding the single opaque session_id and the deterministic
-- Temporal workflow id for the ADR-052 D2 steps 2–3 consumer.
--
-- GENERATED (migration-policy §1 Go-first chain): transcribed from the
-- registered Go struct in apps/core/internal/models/live_session_trigger_job.go
-- (TenantModels() registration in apps/core/internal/models/tenant.go).
-- A throwaway render probe ran
--   db.NewCreateTable().Model((*models.LiveSessionTriggerJob)(nil))
--     .AppendQuery(db.QueryGen(), nil)
-- against the registered model on 2026-11-27 (bun v1.2.18), emitting exactly:
--   CREATE TABLE "live_session_trigger_job" ("id" uuid NOT NULL
--   DEFAULT gen_random_uuid(), "tenant_id" text NOT NULL,
--   "booking_id" uuid NOT NULL, "session_id" uuid NOT NULL,
--   "workflow_id" text NOT NULL, "created_at" TIMESTAMPTZ NOT NULL
--   DEFAULT now(), "processed_at" TIMESTAMPTZ, PRIMARY KEY ("id"))
-- The probe lived at apps/core/internal/models/zz_render_probe_test.go,
-- ran once and was deleted after the run — never staged.
--
-- DISCLOSED TRANSCRIPTION EDITS (the only deviations from Bun's raw output):
--   (1) the table is qualified `tenant_template.` (000020 header precedent:
--       bare tenant_template, three-part names rejected by Postgres);
--   (2) IF NOT EXISTS added (migration-policy §3 idempotency);
--   (3) quoted identifiers unquoted, one column per line, base types
--       uppercased to the file convention (`uuid`→UUID, `text`→TEXT —
--       byte-identical types, formatting only);
--   (4) the composite UNIQUE (tenant_id, booking_id) below is added from
--       the model's Go-first source of truth, its
--       `UniqueConstraints() [][]string{{"tenant_id", "booking_id"}}`
--       method. Bun v1.2.18's CreateTable renderer emits only tag-derived
--       UNIQUE constraints and has no struct-tag form for a composite pair,
--       so the method's literal is transcribed here as a named CONSTRAINT
--       (000016 / 000047 / 000065 precedent). Column names, nullability,
--       defaults and PK membership are byte-identical to Bun's output.
--
-- WHY: the consumer's durable job must be keyed by (tenant_id, booking_id)
-- so a redelivered outbox event cannot mint a second session id. The
-- session_id is recorded on this row BEFORE ExecuteWorkflow because the
-- workflow id embeds it ({tenant_id}:session:lifecycle:{session_id},
-- ADR-051 D4): a forked id would fork the workflow, and a per-delivery
-- mint would strand the first. The UNIQUE pair is the idempotency carrier
-- that makes replay reuse the recorded id. tenant_id is the server-derived
-- routing key, never caller-supplied; tenancy is the schema, not a row
-- policy. This is a job record, not a session row — the workflow remains
-- the sole writer of tenant.sessions (ADR-051 D1). The row carries opaque
-- identifiers only, no participant PII.

CREATE TABLE IF NOT EXISTS tenant_template.live_session_trigger_job (
    id UUID NOT NULL DEFAULT gen_random_uuid(),
    tenant_id TEXT NOT NULL,
    booking_id UUID NOT NULL,
    session_id UUID NOT NULL,
    workflow_id TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed_at TIMESTAMPTZ,
    PRIMARY KEY (id),
    CONSTRAINT live_session_trigger_job_tenant_id_booking_id_key UNIQUE (tenant_id, booking_id)
);
