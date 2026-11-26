-- 000067_sessions_booking_unique — TKT-207z (ADR-052 D3): one session row
-- per booking, carried by a UNIQUE constraint on tenant.sessions.booking_id.
--
-- GENERATED (migration-policy §1 Go-first chain): transcribed from the
-- registered Go struct in apps/core/internal/models/tenant.go (TenantModels()
-- registration). The render probe ran, on 2026-11-27,
--   db.NewCreateTable().Model((*models.Session)(nil)).AppendQuery(...)
-- against the registered model (bun v1.2.18), emitting exactly:
--   CREATE TABLE "sessions" ("id" uuid NOT NULL DEFAULT gen_random_uuid(),
--   "booking_id" uuid NOT NULL, "provider_id" uuid NOT NULL,
--   "consumer_id" uuid NOT NULL, "status" text NOT NULL,
--   "lobby_entered_at" TIMESTAMPTZ, "live_started_at" TIMESTAMPTZ,
--   "ended_at" TIMESTAMPTZ, "end_reason" text, "consent_receipt" text,
--   "created_at" TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY ("id"),
--   UNIQUE ("booking_id"))
-- The probe lived at apps/core/internal/models/zz_render_probe_test.go,
-- ran once and was deleted after the run — never staged.
--
-- DISCLOSED TRANSCRIPTION EDITS (the only deviations from Bun's output):
--   (1) the constraint is added by ALTER to the table 000001 created,
--       because a CREATE TABLE cannot re-emit an existing table;
--   (2) the anonymous `UNIQUE ("booking_id")` is given the conventional
--       generated name `sessions_booking_id_key`, the same name used by the
--       runtime TableIndex in SessionIndexes so a materialized tenant
--       schema gains no duplicate object;
--   (3) the ALTER is wrapped in a catalog check because PostgreSQL has no
--       `ADD CONSTRAINT ... IF NOT EXISTS` (000028 precedent) — re-running
--       the migration must not fail on an already-converged template.
-- Column names, nullability, defaults and PK membership are unchanged.
--
-- WHY: ADR-052 D3 pins one session row per confirmed booking. The workflow's
-- CreateSession upserts `DO UPDATE ... RETURNING id` with a SELECT fallback;
-- the UNIQUE carrier is the storage-level guard that makes a racing replay
-- collapse to one row instead of two lobby rows and two timer sets. Tenancy
-- is the schema, never a row policy. This constraint carries no participant
-- PII — booking_id is an opaque server-minted uuid. Existing tenant schemas
-- receive the same named UNIQUE index from EnsureTenantSchema via
-- SessionIndexes, whose `indisunique` probe refuses a same-named plain
-- index standing in for the carrier.

DO $tkt207z_sessions_booking_unique$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conname = 'sessions_booking_id_key'
          AND conrelid = 'tenant_template.sessions'::regclass
    ) THEN
        ALTER TABLE tenant_template.sessions
            ADD CONSTRAINT sessions_booking_id_key UNIQUE (booking_id);
    END IF;
END
$tkt207z_sessions_booking_unique$;
