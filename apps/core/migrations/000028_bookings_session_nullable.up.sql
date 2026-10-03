-- 000028_bookings_session_nullable — TKT-188 blocker fix: make
-- bookings.session_id nullable so a PENDING booking row can exist at all.
--
-- WHY: the reviewed template declared `session_id UUID NOT NULL`
-- (000001_init.up.sql:95) and the Go model declared it notnull
-- (models.Booking.SessionID). ADR-007 §2.1 starts the state machine at
-- PENDING — "slot selected by consumer; awaiting deposit payment; slot
-- is soft-locked" — and no live session row exists at that point; the
-- sessions row is created only once the booking is confirmed and the
-- parties join. The NOT NULL was therefore unsatisfiable by the FIRST
-- row of the booking flow, which is why the Phase-0 endpoint slice
-- (apps/core/internal/booking) could not write a durable booking at all
-- and shipped an in-memory store instead. Without this migration the
-- Phase-0 booking flow cannot start.
--
-- Nullability is honest for PENDING / HELD / EXPIRED / RELEASED /
-- CANCELLED and set from CONFIRMED onward (ADR-007 §2.3). The template's
-- audit_log.session_id is already nullable (000015_audit_log.up.sql:34),
-- so this is the same precedent, not a new one.
--
-- WHY a UNIQUE INDEX rather than a partial index or a CHECK:
--   - "At most one live session per booking" is a CROSS-ROW invariant.
--     A CHECK constraint is row-local and structurally cannot express it.
--   - Postgres treats NULLs as distinct inside a unique index, so a plain
--     UNIQUE already lets any number of PENDING rows coexist while capping
--     non-null session_id at one row. A partial index
--     (`WHERE session_id IS NOT NULL`) would state the same thing while
--     adding a second object to maintain and reason about.
--   - CREATE UNIQUE INDEX IF NOT EXISTS is idempotent; Postgres has no
--     `ADD CONSTRAINT ... UNIQUE IF NOT EXISTS`, so the constraint form
--     would not be re-runnable. This is the same shape 000021 used for
--     providers_slug_uidx.
-- The reverse direction (status IN (confirmed,completed,no_show) implies
-- session_id IS NOT NULL) is deliberately NOT added: a CONFIRMED booking
-- legitimately has no sessions row yet, because the lobby row is created
-- at join time, which can be long after confirmation, and CONFIRMED →
-- NO_SHOW is written by a timer with no attendance at all.
--
-- GENERATION (migration-policy §1 Go-first chain): models.Booking.SessionID
-- moved from `uuid.UUID bun:"session_id,notnull,type:uuid"` to
-- `*uuid.UUID bun:"session_id,unique,nullzero,type:uuid"` in
-- apps/core/internal/models/tenant.go in this same commit. Bun v1.2.18's
-- rendered NewCreateTable for the changed struct (verified DB-free on
-- 2026-10-04 via db.NewCreateTable().Model(&Booking{}).AppendQuery) emits:
--
--   "session_id" uuid, ... UNIQUE ("session_id")
--
-- i.e. nullable with an inline UNIQUE constraint. The statements below are
-- the ALTER rendering of exactly that delta against the existing template
-- (the CREATE TABLE itself is not re-emitted; only the two changed aspects
-- are). `migrate` still has no `diff` subcommand — see the identical
-- disclosure in 000020_availability_ddl.up.sql and
-- 000021_entity_id_uuid_convergence.up.sql — so the render-and-transcribe
-- step is recorded here, and the extended model≡SQL gate in
-- internal/provision/tenant_tables_test.go applies this file in order and
-- compares nullability/type/default/PK bidirectionally.
--
-- DATA SAFETY: DROP NOT NULL only relaxes a constraint; no existing row
-- value is generated, truncated, or discarded. Rolling back is lossy in
-- one direction only — see the down file.
--
-- Idempotency: the unique index uses IF NOT EXISTS; DROP NOT NULL is a
-- no-op when the column is already nullable. Both are safe to re-run.
--
-- Naming note: the template schema is addressed as bare `tenant_template`
-- (three-part names are a Postgres syntax error) — the same convention as
-- 000020/000021.

CREATE SCHEMA IF NOT EXISTS tenant_template;

-- 1. Nullability -------------------------------------------------------------
-- Relax NOT NULL so the PENDING row (the state machine's entry state,
-- ADR-007 §2.1) is writable. No USING cast: this changes nullability,
-- not type.

ALTER TABLE tenant_template.bookings
    ALTER COLUMN session_id DROP NOT NULL;

-- 2. One live session per booking --------------------------------------------
-- Idempotent form of the model's `unique` tag (see header for why an index
-- and not a constraint, and why not a partial index).

CREATE UNIQUE INDEX IF NOT EXISTS bookings_session_id_uidx
    ON tenant_template.bookings (session_id);