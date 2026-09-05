# ADR-009: Transactional Outbox Pattern

- **Status:** accepted
- **Tags:** backend, database, workflow
- **Date:** 2026-09-06

## Decision

Adopt the transactional outbox pattern for all event-driven state changes.

**How it works:**

1. Business data + outbox record written in same Percona transaction
2. Transaction commits → outbox record guaranteed persisted
3. Outbox relay process polls `outbox` table, publishes to NATS
4. On successful publish, outbox record marked `processed = true`
5. Relay runs on a schedule (e.g., every 100ms)

**Outbox table schema:**

```sql
CREATE TABLE outbox (
  id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  aggregate   TEXT NOT NULL,          -- e.g., 'booking', 'session'
  aggregate_id UUID NOT NULL,          -- FK to the aggregate
  event_type  TEXT NOT NULL,          -- e.g., 'booking.held', 'booking.confirmed'
  payload     JSONB NOT NULL,          -- event data
  created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  processed   BOOLEAN NOT NULL DEFAULT FALSE,
  processed_at TIMESTAMPTZ,
  UNIQUE (aggregate, aggregate_id, event_type, created_at)
);
CREATE INDEX idx_outbox_pending ON outbox(processed, created_at) WHERE processed = FALSE;
```

**Relay design:**

- Poll `SELECT * FROM outbox WHERE processed = FALSE ORDER BY created_at LIMIT 100`
- Publish each to NATS subject `events.{aggregate}.{event_type}`
- On success: `UPDATE outbox SET processed = TRUE, processed_at = NOW() WHERE id = ?`
- On failure: leave processed=FALSE, retry next cycle
- Idempotent: NATS publish uses `Nats-Msg-Id = outbox.id` — JetStream deduplicates

**Transactional scope:**

- Every booking state transition: PENDING→HELD, HELD→CONFIRMED, etc.
- Every session state transition
- Every payment event (captured, refunded, failed)

**What NOT to use outbox for:**

- Pure read operations
- Internal state updates that don't need event emission
- High-frequency telemetry (use NATS direct publish with at-least-once)

## Consequences

Positive:

- Atomic: DB commit + event always paired
- NATS never receives event for uncommitted data
- Survives NATS downtime (relay retries)
- Single source of truth: Percona
- Idempotent publish via JetStream deduplication

Negative:

- Eventual consistency: ~100ms delay before NATS receives event
- Additional DB table + relay process to operate
- Outbox relay must be HA (if it crashes, events stop publishing)

## Alternatives rejected

| Alternative                              | Why rejected                                 |
| ---------------------------------------- | -------------------------------------------- |
| CDC (Debezium)                           | Operationally complex, adds Kafka dependency |
| Saga pattern (compensating transactions) | Outbox is simpler for event ordering         |
| 2PC (two-phase commit)                   | Not supported by NATS; increases latency     |
| Direct NATS publish after commit         | Loses atomicity — the problem we're solving  |
