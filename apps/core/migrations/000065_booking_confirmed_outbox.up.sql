-- 000065_booking_confirmed_outbox — TKT-207aa: the tenant booking-confirmed
-- outbox carrier, tenant_template. One row per booking, keyed by
-- booking_id, for the HELD → CONFIRMED same-transaction emit (ADR-052 D2/D3).
--
-- GENERATED (migration-policy §1 Go-first chain): rendered-and-transcribed
-- from the single-sourced Go struct in
-- apps/core/internal/models/booking_confirmed_outbox.go, registered in
-- TenantModels() (apps/core/internal/models/tenant.go). The CREATE TABLE
-- below is transcribed from Bun's own schema renderer —
-- db.NewCreateTable().Model((*models.BookingConfirmedOutbox)(nil))
-- (bun v1.2.18), run against the registered model on 2026-11-27 — which
-- emitted exactly:
--   CREATE TABLE "booking_confirmed_outbox" ("id" uuid NOT NULL
--   DEFAULT gen_random_uuid(), "booking_id" uuid NOT NULL, "tenant_id"
--   text NOT NULL, "event_type" text NOT NULL, "payload" jsonb NOT NULL,
--   "attempts" INTEGER NOT NULL DEFAULT 0, "processed" BOOLEAN NOT NULL
--   DEFAULT false, "processed_at" TIMESTAMPTZ, "last_error" text,
--   "dead_letter" BOOLEAN NOT NULL DEFAULT false, "created_at"
--   TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY ("id"), UNIQUE
--   ("booking_id"))
-- The ONLY transcription edits are mechanical, disclosed here:
-- (1) the table is qualified `tenant_template.` (000020 header precedent:
-- bare tenant_template, three-part names rejected by Postgres);
-- (2) IF NOT EXISTS added (migration-policy §3 idempotency);
-- (3) quoted identifiers unquoted and one column per line (000035/000042
-- and 000047 transcription precedent);
-- (4) base types uppercased to the file convention (`text`→TEXT,
-- `uuid`→UUID, `jsonb`→JSONB — byte-identical types, formatting only);
-- (5) Bun's anonymous `UNIQUE ("booking_id")` table constraint is given
-- its conventional generated name as a named CONSTRAINT (000016 and
-- 000047 precedents: `CONSTRAINT ..._booking_id_key UNIQUE (booking_id)`)
-- — the ddlparity parser only accepts the CONSTRAINT-prefixed
-- table-constraint form, and the same name is used by the runtime
-- TableIndex in tenantExtraIndexes() so new schemas get no duplicate
-- object. Column names, nullability, defaults and PK/UNIQUE membership
-- are byte-identical to Bun's output. The throwaway render probe lived at
-- apps/core/internal/models/zz_render_probe_test.go, ran once and was
-- deleted after the run — never staged.
--
-- WHY: the booking lane emits HELD → CONFIRMED as one durable event in the
-- SAME tenant transaction as the confirmed status write; a rolled-back
-- transition must leave no event behind. UNIQUE (booking_id) makes that
-- emit idempotent and latest-event-wins: confirm → cancel/reschedule
-- collapses to one row with the last opaque event, attempts reset to 0
-- and processed back to false, so a duplicate delivery cannot queue a
-- redundant session trigger. Tenancy is the schema, never a row-level
-- policy; tenant_id is only the event's routing key, always taken from
-- the transaction's server-side identity. Payload carries opaque ids
-- only — no participant PII. The relay/consumer that drains this row is
-- owned by TKT-207ab; this migration only creates its durable carrier.

CREATE TABLE IF NOT EXISTS tenant_template.booking_confirmed_outbox (
    id UUID NOT NULL DEFAULT gen_random_uuid(),
    booking_id UUID NOT NULL,
    tenant_id TEXT NOT NULL,
    event_type TEXT NOT NULL,
    payload JSONB NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    processed BOOLEAN NOT NULL DEFAULT false,
    processed_at TIMESTAMPTZ,
    last_error TEXT,
    dead_letter BOOLEAN NOT NULL DEFAULT false,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    CONSTRAINT booking_confirmed_outbox_booking_id_key UNIQUE (booking_id)
);
