-- 000029_payment_event_dedup_ledger — TKT-188 blocker fix: give the A1
-- payment-event dedup ledger a column home.
--
-- WHY: ADR-007 accepted appendix A1 (made binding by TKT-188's
-- CONFLICT-1) requires signature verification + timestamp tolerance +
-- DEDUP ON event.id + amount/currency assertion, all of it, before any
-- PENDING -> HELD mutation. Dedup state currently has nowhere durable to
-- live: the only implementation is an in-process set
-- (apps/core/internal/booking/store.go), which is correct for tests and
-- insufficient for production. With two API replicas behind a load
-- balancer, a provider event replayed to the OTHER replica is not in that
-- process's set, so PENDING -> HELD is applied twice. CONFLICT-1 is
-- therefore not satisfiable from memory, and no durable booking store can
-- be built until this table exists.
--
-- WHY a new tenant-scoped table rather than the alternatives:
--   - NOT a column on bookings: one column holds one event, but the
--     PaymentIntent lifecycle emits more than one event per booking
--     (payment_intent.succeeded AND payment_intent.payment_failed, plus
--     refunds later), and the creation-saga sibling (188b) owns the
--     failed-payment effect. It would also park dedup state on the very row
--     the transition mutates.
--   - NOT public.idempotency_records (000007, TKT-084): that table is
--     platform-global, keyed (op, key), with no tenant scoping. Payment
--     dedup IS tenant-scoped — the kid comes from the edge's tenant-scoped
--     endpoint-secret mapping and never from the payload
--     (internal/booking/payment.go), precisely so a hostile body cannot
--     choose its own scope. Reusing it would make dedup a cross-tenant
--     read and let one tenant consume another's event id. Its
--     `body BYTEA NOT NULL` would also force storing the raw signed webhook
--     bytes, which ADR-007 A2 forbids landing unblinded.
--   - NOT an existing KV surface: org_settings is org configuration and
--     public.platform_config is read-only platform config. Abusing either
--     puts unbounded per-event growth into a config table.
-- The schema IS the tenant boundary (rbac-rls.md §3.3): no tenant_id
-- column, no SQL FK to bookings — matching every other tenant table.
--
-- WHY event_id is the PRIMARY KEY: the dedup guarantee is the key itself,
-- enforced by the database. Two concurrent deliveries of one event cannot
-- both insert, which closes the read-then-write race an application-level
-- "have I seen this id?" check leaves open.
--
-- NO PII COLUMN IS ADDED. The Phase-0 booking PII column home is TBD and
-- owned by the TKT-125 Phase-0 builder; nothing here anticipates its shape.
-- The table also carries no amount, currency, signature, raw body, or party
-- id: it answers exactly one question ("has this event id been applied in
-- this tenant?"), and each extra column would be a second source of truth
-- or a durable copy of attacker-controlled bytes.
--
-- GENERATION (migration-policy §1 Go-first chain): models.PaymentEvent is
-- new in apps/core/internal/models/payment_event.go and is registered in
-- TenantModels() in the same commit, so a provisioned tenant is born WITH
-- this table. Bun v1.2.18's rendered NewCreateTable for the struct
-- (verified DB-free on 2026-10-04 via
-- db.NewCreateTable().Model(&PaymentEvent{}).ModelTableExpr(...).IfNotExists()
-- .AppendQuery) emits, with the schema-qualified ModelTableExpr form
-- EnsureTenantSchema uses:
--
--   CREATE TABLE IF NOT EXISTS "tenant_x"."payment_events" (
--       "event_id" text NOT NULL, "event_type" text NOT NULL,
--       "booking_id" uuid NOT NULL,
--       "received_at" TIMESTAMPTZ NOT NULL DEFAULT now(),
--       PRIMARY KEY ("event_id"))
--
-- transcribed below for the bare `tenant_template` schema (three-part names
-- are a Postgres syntax error). The two CREATE INDEX lines are verbatim
-- output of the shared renderer createIndexSQL from the single Go source
-- PaymentEventIndexes, consumed by EnsureTenantSchema for the runtime
-- per-tenant shape — Bun's NewCreateTable does not emit secondary indexes,
-- so without this both the template and every tenant schema would be
-- missing them. `migrate` still has no `diff` subcommand; the identical
-- disclosure appears in 000020_availability_ddl.up.sql and
-- 000021_entity_id_uuid_convergence.up.sql.
--
-- RETENTION: received_at is the sweep key for this ephemeral dedup state.
-- The window is deliberately unset here — it depends on the payment
-- provider's own retry horizon, which the payment-port owner lane pins.
-- tenancy-data §7's booking-retention windows do NOT apply to this table.
--
-- Idempotency: CREATE TABLE IF NOT EXISTS + IF NOT EXISTS on both indexes.

CREATE SCHEMA IF NOT EXISTS tenant_template;

CREATE TABLE IF NOT EXISTS tenant_template.payment_events (
    event_id    TEXT NOT NULL,
    event_type  TEXT NOT NULL,
    booking_id  UUID NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (event_id)
);

CREATE INDEX IF NOT EXISTS payment_events_booking_idx
    ON tenant_template.payment_events (booking_id);
CREATE INDEX IF NOT EXISTS payment_events_received_at_idx
    ON tenant_template.payment_events (received_at);