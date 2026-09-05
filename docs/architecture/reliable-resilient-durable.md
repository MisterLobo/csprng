# Reliable, resilient, and durable architecture

Purpose: define reliability SLAs, resilience patterns, and durability guarantees
across all runtimes. Links to ADRs for deep dives.

---

## 1. Reliability

### Runtime SLA targets

| Runtime      | Availability SLA | Error Budget (monthly) | Degradation path                            |
| ------------ | ---------------- | ---------------------- | ------------------------------------------- |
| core         | 99.9%            | 43.8 min/month         | Read-only mode if Percona down              |
| gateway      | 99.9%            | 43.8 min/month         | Return cached responses if core unreachable |
| consumer-api | 99.5%            | 3.7 h/month            | Static error pages                          |
| signal       | 99.5%            | 3.7 h/month            | Buffer locally, replay on reconnect         |
| ops          | 99.0%            | 7.3 h/month            | N/A — internal tooling only                 |

Error budgets are calculated as `(1 - SLA) × minutes_in_month`. Budget burn rate
should be tracked via the Mimir alerting pipeline (ADR-006).

### Graceful degradation

**core (`apps/core`):**
`/healthz` performs no dependency checks — returns `200 OK` as long as the process is alive.
`/readyz` checks Percona, NATS, OpenBao, and Valkey connectivity; returns `200` with
`{"status":"degraded"}` if any dependency is unreachable but the process can still serve
fallback paths. See ADR-005 for probe endpoint design.

**gateway (`apps/gateway`):**
If `core` is unreachable, the gateway returns cached responses where freshness permits,
otherwise a structured error (`{"code":"upstream_unavailable","message":"...","traceId":"..."}`).
Never returns a raw 502.

**signal (`apps/signal`):**
If NATS is unavailable, the signal runtime buffers events in-memory (bounded by
`SIGNAL_BUFFER_SIZE`, default 10 000 events). On reconnect, buffered events are
replayed in order before new event intake resumes.

---

## 2. Resilience

### Circuit breakers

Circuit breakers protect against cascading failures when a downstream service degrades.

| From    | To      | Library / implementation            | Open threshold | Reset timeout |
| ------- | ------- | ----------------------------------- | -------------- | ------------- |
| core    | Percona | `sony/gobreaker` + PgBouncer        | 5 failures/10s | 30 s          |
| core    | NATS    | `sony/gobreaker` + NATS client      | 5 failures/10s | 30 s          |
| gateway | core    | `sony/gobreaker` + Fiber middleware | 5 failures/10s | 30 s          |

State machine: **closed** (requests pass normally) → **open** (fast-fail, return
`{"code":"circuit_open","retryAfter":30}`) → **half-open** (probe request; if it
succeeds, transition to closed).

### Retries

| Layer             | Retry policy                                                | Backoff                                         |
| ----------------- | ----------------------------------------------------------- | ----------------------------------------------- |
| HTTP client       | Up to 3 attempts, idempotent methods only                   | Exponential + jitter (50–200 ms initial)        |
| gRPC client       | Up to 3 attempts, per-method retry policy in proto          | Exponential + jitter, 100 ms initial            |
| Temporal activity | Built-in; `ActivityOptions.RetryPolicy.MaximumAttempts = 5` | `InitialInterval = 1s`, `MaximumInterval = 30s` |
| NATS JetStream    | At-least-once via `AckExplicit`; consumer retries on nak    | Native JetStream redelivery                     |

### Timeouts

| Context              | Timeout value          | Reference                            |
| -------------------- | ---------------------- | ------------------------------------ |
| HTTP request (Fiber) | 10 s                   | ADR-005 `ReadTimeout`/`WriteTimeout` |
| gRPC call            | 30 s default           | ADR-005; configurable per-method     |
| Temporal activity    | 5 min default, 1 h max | ADR-002 `ActivityOptions`            |
| Percona query        | 30 s                   | PgBouncer `query_timeout`            |
| NATS publish (sync)  | 5 s                    | NATS client `Timeout`                |

### Bulkheads

- **Read vs write paths:** core uses separate goroutine pools for read (readonly DB queries,
  cache reads) and write (transactions, pub/sub) to prevent write stalls affecting read
  latency.
- **Per-tenant connection pools:** PgBouncer is configured with at least `pool_mode=transaction`
  and `default_pool_size=20` per tenant, preventing a single tenant from exhausting the
  aggregate connection limit. See ADR-003 for the full PgBouncer configuration.
- **NATS subscriptions:** each consumer group gets its own subscription subject tree,
  isolating delivery semantics between tenants.

### Rate limiting

| Layer           | Mechanism                           | Default limit                        |
| --------------- | ----------------------------------- | ------------------------------------ |
| Gateway         | Token bucket, per tenant ID (`kid`) | 1 000 req/min per tenant             |
| Per-service     | Token bucket, per service name      | 5 000 req/min per service            |
| Temporal worker | Activity polling rate               | 100 concurrent activities per worker |

Rate limit counters are stored in Valkey; see §3 for Valkey durability guarantees.

---

## 3. Durability

### Percona (PostgreSQL)

See ADR-003 for the full data layer decision.

| Property        | Value                                                                              |
| --------------- | ---------------------------------------------------------------------------------- |
| WAL             | Enabled; `fsync=ON`                                                                |
| Replication     | Semi-synchronous; Percona cluster, 3 nodes minimum                                 |
| Connection pool | PgBouncer (`transaction` mode)                                                     |
| Backup          | `pgBackRest` daily full + continuous WAL archiving to S3-compatible object storage |
| TDE             | `pg_tde` (Percona-only; not in vanilla Postgres)                                   |
| RTO             | < 5 min (primary promotion)                                                        |
| RPO             | < 1 min (continuous WAL archiving)                                                 |

### NATS JetStream

See ADR-002 for JetStream usage (lightweight delayed actions, not Temporal).

| Property           | Value                                                                |
| ------------------ | -------------------------------------------------------------------- |
| Persistence        | File-based JetStream (`filestore`)                                   |
| Stream replication | `replicas=3`                                                         |
| Acknowledgement    | `AckExplicit` — consumer must explicitly ack                         |
| Message retention  | `limits` mode: max 7 days or 10 GiB per stream                       |
| RTO                | < 30 s (pod restart via k8s liveness probe)                          |
| RPO                | Depends on JetStream `fsync` interval; < 1 s with `file_sync=normal` |

### OpenBao

| Property        | Value                                                                     |
| --------------- | ------------------------------------------------------------------------- |
| Consensus       | Raft (3 nodes minimum)                                                    |
| Unseal          | Auto-unseal via Kubernetes secrets (AWS KMS / Azure Key Vault / GCP CKMS) |
| Snapshot backup | Daily snapshot to S3-compatible object storage                            |
| RTO             | < 30 s (Raft election + auto-unseal)                                      |
| RPO             | < 1 min (daily snapshots + WAL-like Raft log)                             |

### Valkey (Redis)

| Property        | Value                                              |
| --------------- | -------------------------------------------------- |
| RDB persistence | Snapshot every 5 minutes                           |
| AOF persistence | `everysec` (fsync every second)                    |
| Replication     | Master-replica; replica promoted on master failure |
| RTO             | < 30 s (Sentinel or k8s promote replica)           |
| RPO             | < 5 min (RDB snapshot interval)                    |

Valkey is used for rate limiting counters, session caching, and read-through caching.
It is not the system of record for any domain data.

### Backup schedule

| Data store     | Frequency                      | Retention | Destination                          |
| -------------- | ------------------------------ | --------- | ------------------------------------ |
| Percona        | Daily full + continuous WAL    | 30 days   | S3-compatible (MinIO or self-hosted) |
| NATS JetStream | Daily stream export            | 7 days    | S3-compatible                        |
| OpenBao        | Daily snapshot                 | 30 days   | S3-compatible                        |
| Valkey         | RDB snapshots (5 min interval) | 7 days    | Local disk + replica                 |

---

## 4. Idempotency

Idempotency ensures that duplicate requests — caused by network retries, consumer
replay, or user double-clicks — produce the same result as a single request.

### HTTP API Idempotency Keys

Every `POST`, `PATCH`, and `DELETE` request carries an `Idempotency-Key: <uuid>` header.
The server stores the idempotency key alongside the response in Postgres with a 24-hour TTL.
On a duplicate key, the cached response is returned immediately without re-executing the
operation.

```sql
CREATE TABLE idempotency_keys (
    key         TEXT        PRIMARY KEY,
    response    JSONB       NOT NULL,
    status_code SMALLINT    NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_idempotency_keys_key_created
    ON idempotency_keys (key, created_at);
```

A background job purges rows older than 24 h.

### gRPC Idempotency

The same pattern applies: idempotency key is passed via `grpc-metadata` (`gin-grpc` middleware
extracts `idempotency-key`). Response caching and TTL are identical to the HTTP API.
gRPC calls are idempotent by method per ADR-005.

### Temporal Idempotency

- **Workflow ID** is used as the idempotency key: `booking-{booking_id}`. Temporal
  guarantees at-most-once workflow start — a duplicate `StartWorkflow` with the same
  workflow ID returns the existing run.
- **Activities** must be idempotent because Temporal guarantees at-least-once delivery.
  Use `ActivityID` as the idempotency key for deduplication within an activity retry.
  Activities that touch external systems (e.g., payment providers) should check for
  prior execution before acting.

### Database Idempotency

Unique constraints prevent duplicate records at the storage layer:

```sql
-- Example: booking slots must be unique per provider + time
ALTER TABLE slots
    ADD CONSTRAINT uq_slots_provider_start
    UNIQUE (provider_id, start_time);

-- Upsert idempotency: insert or update without duplication
INSERT INTO bookings (id, provider_id, slot_id, status)
    VALUES ($1, $2, $3, $4)
ON CONFLICT (id) DO UPDATE
    SET status = EXCLUDED.status;
```

### NATS JetStream Idempotency

Publish with `Nats-Msg-Id` header. JetStream deduplicates by message ID within the stream's
`duplicates` window (configurable, default 2 min). For consumer operations that trigger
side effects, set a `duplicates: 5m` window:

```text
stream config:
  duplicates: 5m
```

On the publisher side:

```go
msg := &nats.Msg{
    Subject: "bookings.created",
    Header:  nats.Header{"Nats-Msg-Id": []string{uuid}},
    Data:    payload,
}
js.Publish(ctx, msg)
```

### Payment Idempotency

Payment calls to Kill Bill and Stripe/Gateway use idempotency keys to prevent double-charging:

- **Kill Bill:** `X-Request-Id` header on each payment call; Kill Bill deduplicates by
  this ID within its own idempotency window.
- **Stripe/other gateways:** `Idempotency-Key` header on `PaymentIntent` create and confirm
  requests. Stripe holds the key for 24 h.

Consumer-facing flows must pass the idempotency key from the HTTP layer through to the
payment SDK to ensure end-to-end deduplication.

---

## 5. Failure modes

| Failure                   | Detection                         | Recovery                       | RTO      | RPO              |
| ------------------------- | --------------------------------- | ------------------------------ | -------- | ---------------- |
| Percona primary down      | k8s PDB + Percona operator probes | Auto-promote replica           | < 5 min  | < 1 min          |
| Percona cluster partition | Raft consensus timeout            | Manual intervention required   | < 30 min | < 1 min          |
| NATS pod down             | k8s liveness probe                | Auto-restart, JetStream replay | < 30 s   | Stream-dependent |
| OpenBao leader down       | Raft election timeout             | Auto-promote follower          | < 30 s   | < 1 min          |
| Valkey master down        | Sentinel or k8s readiness probe   | Auto-promote replica           | < 30 s   | < 5 min          |
| core pod down             | k8s liveness probe                | Auto-restart (stateless)       | < 10 s   | 0                |
| gateway pod down          | k8s liveness probe                | Auto-restart (stateless)       | < 10 s   | 0                |

---

## 6. References

| Document                                                                  | Relationship                                              |
| ------------------------------------------------------------------------- | --------------------------------------------------------- |
| [ADR-002 — Temporal workflows](./adr/ADR-002-temporal-workflows.md)       | Temporal saga patterns, retry policies, durable execution |
| [ADR-003 — Data layer](./adr/ADR-003-data-layer.md)                       | Percona topology, WAL, replication, PgBouncer             |
| [ADR-005 — HTTP+gRPC dual server](./adr/ADR-005-http-grpc-dual-server.md) | HTTP/gRPC graceful shutdown, timeouts                     |
| [ADR-006 — Observability stack](./adr/ADR-006-observability-stack.md)     | Loki/Tempo/Mimir/Grafana alerting                         |
| [operations.md](./operations.md)                                          | Runtime deployment topology, self-hosted shape            |
