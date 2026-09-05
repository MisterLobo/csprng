# Caching Strategy

- **Status:** current
- **Tags:** backend, infrastructure
- **Reviewed:** 2026-09-06

## Purpose

Define what to cache, where, TTLs, and invalidation strategy for the CSPRNG platform.

---

## 1. Cache Layer Overview

**Valkey** (Redis-compatible) is the platform's caching layer. It serves as a shared, low-latency data store for read-heavy and rate-sensitive data that does not require durable storage.

### Valkey's role

| Data                | Pattern         | TTL                        | Reason                                                                                                                           |
| ------------------- | --------------- | -------------------------- | -------------------------------------------------------------------------------------------------------------------------------- |
| Availability slots  | Cache-aside     | 60s                        | Fresh enough for browsing; stale won't cause double-book (optimistic locking + unique constraint is the real guard — ADR-007 §4) |
| Provider profile    | Write-through   | 5min                       | Rarely changes; expensive to query from Percona                                                                                  |
| Session tokens      | Write-through   | 15min access / 24h refresh | Short-lived; invalidated on logout                                                                                               |
| Rate limit counters | Write-increment | 1min                       | Sliding window                                                                                                                   |
| Blind index lookups | Cache-aside     | 5min                       | Frequent reads; latency-sensitive                                                                                                |

### What NOT to cache in Valkey

| Data                | Source of truth     | Why not Valkey                                                                                 |
| ------------------- | ------------------- | ---------------------------------------------------------------------------------------------- |
| Booking state       | Temporal (ADR-007)  | Temporal is the durable workflow engine; booking state lives in workflow history and Percona   |
| Payment data        | Kill Bill           | Payment records are external; Valkey has no transactional guarantees needed for financial data |
| Encryption keys     | OpenBao             | Secrets must never leave the HSM-backed vault                                                  |
| Envelope ciphertext | SeaweedFS (ADR-010) | Ciphertext is large, written-once/read-rarely; SeaweedFS is the appropriate storage tier       |

---

## 2. Cache Patterns

### Cache-aside (lazy population)

```
1. App checks Valkey for key
2. On miss: read from Percona, populate Valkey with TTL
3. Return data
```

Used for: availability slots, blind index lookups.

**Cache key format for availability slots:**

```
slots:provider:{provider_id}:date:{YYYY-MM-DD}
```

Example:

```
slots:provider:p_9f3k:date:2026-09-15
```

### Write-through

```
1. App writes to Percona
2. App writes to Valkey (same key, same TTL)
3. Return success
```

Used for: provider profiles, session tokens.

**Cache key format for provider profiles:**

```
profile:provider:{provider_id}
```

### Write-invalidate

```
1. App writes to Percona
2. App deletes Valkey key (not updates it)
3. Next read repopulates cache
```

Used for: rate limit counters (sliding window uses increment, not overwrite), slot cache invalidation on booking events.

---

## 3. TTL Strategy

| Data                | TTL                       | Rationale                                                                                                                                                                                                        |
| ------------------- | ------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Availability slots  | 60s                       | Short enough that a PENDING→EXPIRED transition (15 min) does not leave a stale slot visible for more than 1% of its lifetime. Matches ADR-007 §4.4: "up to 60 seconds (cache TTL) before the cache invalidates." |
| Provider profiles   | 5min                      | Rarely changes; 5 min staleness is acceptable for display data                                                                                                                                                   |
| Session tokens      | 15min access, 24h refresh | Aligned with standard OAuth refresh token patterns; 15 min access token lifetime limits exposure if a token leaks                                                                                                |
| Rate limit counters | 1min sliding window       | Sliding window resets every minute; counters are cheap to recompute                                                                                                                                              |
| Blind index lookups | 5min                      | Frequent reads; recompute cost is non-trivial (encrypted field queries)                                                                                                                                          |

---

## 4. Invalidation

### TTL expiry

The primary invalidation mechanism for most cached data. Valkey evicts expired keys automatically.

### Event-driven invalidation

When a booking is confirmed (Temporal workflow emits `BookingConfirmed` via outbox — ADR-009), the outbox relay publishes to NATS. A Valkey invalidation subscriber listens on `events.booking.booking_confirmed` and deletes the affected slot cache key:

```
nats-sub events.booking.booking_confirmed
→ deletes Valkey key: slots:provider:{provider_id}:date:{YYYY-MM-DD}
```

### Invalidation triggers

| Event                      | NATS subject                           | Cache action                                 |
| -------------------------- | -------------------------------------- | -------------------------------------------- |
| Booking confirmed          | `events.booking.booking_confirmed`     | Delete slot cache for affected provider+date |
| Booking cancelled          | `events.booking.booking_cancelled`     | Delete slot cache for affected provider+date |
| Booking expired            | `events.booking.booking_expired`       | Delete slot cache for affected provider+date |
| Availability block updated | `events.provider.availability_updated` | Delete all slot cache keys for provider      |
| Provider profile updated   | `events.provider.profile_updated`      | Delete `profile:provider:{id}`               |

### Override block invalidation

Per ADR-007 §1.3, override blocks (vacation, ad-hoc changes) require cache invalidation:

```
Provider updates override block
→ outbox record written (ADR-009)
→ outbox relay publishes to NATS
→ Valkey invalidation subscriber deletes:
    slots:provider:{provider_id}:date:{override_date}
```

---

## 5. Connection Pooling

### Percona (PgBouncer)

PgBouncer sits between application services and Percona, running in **transaction mode** (ADR-003). This is not a Valkey concern but affects how services interact with the cache — services should treat Percona as the authoritative write path and Valkey as a read acceleration layer.

```
service → PgBouncer (transaction mode) → Percona
service → Valkey (direct)
```

### Valkey connection pool

Each service instance maintains its own Valkey connection pool:

```
Max connections per service instance: 10 (configurable via VALKEY_POOL_SIZE)
Connection string: valkey://valkey.csprng.svc:6379
Protocol: RESP2/RESP3
```

**Valkey pool configuration (environment variables):**

| Variable              | Default             | Description                          |
| --------------------- | ------------------- | ------------------------------------ |
| `VALKEY_HOST`         | `valkey.csprng.svc` | Valkey service address               |
| `VALKEY_PORT`         | `6379`              | Valkey port                          |
| `VALKEY_POOL_SIZE`    | `10`                | Max connections per service instance |
| `VALKEY_POOL_TIMEOUT` | `5s`                | Max wait for a connection from pool  |

---

## 6. What NOT to Cache

### Booking state (Temporal is source of truth)

Booking state transitions (PENDING → HELD → CONFIRMED, etc.) are orchestrated by Temporal workflows (ADR-007 §3). The workflow history is the durable record. Valkey must never be consulted for booking state — always query Temporal or Percona.

### Payment data (Kill Bill)

Payment captures, refunds, and chargebacks are managed by Kill Bill. The Kill Bill API is the source of truth. Valkey may cache payment method metadata (last 4 digits, card brand) for display purposes only, with a short TTL (60s).

### Encryption keys (OpenBao)

Key encryption keys (KEKs) and envelope keys (DEKs) are stored in OpenBao. Keys must never be cached outside the HSM boundary. Blind index keys (ADR-003 deferred) are derived values stored in Percona — they may be cached with a 5 min TTL.

### Envelope ciphertext (SeaweedFS)

L2-envelope ciphertext (booking fields, session content, documents) is stored in SeaweedFS (ADR-010). The ciphertext blob must not be cached in Valkey. Only the Percona metadata (envelope ID, `kid`, `object_ref`) may be cached.

---

## 7. Redis vs. Valkey

**Valkey** is the platform's cache. It is Redis-compatible at the protocol level (RESP2/RESP3) and is deployed as a drop-in replacement offering better memory efficiency under the Apache 2.0 license.

| Concern     | Decision                                                                                                                    |
| ----------- | --------------------------------------------------------------------------------------------------------------------------- |
| Protocol    | RESP2/RESP3 — Redis-compatible clients work without modification                                                            |
| Deployment  | Valkey process on `valkey.csprng.svc:6379`                                                                                  |
| Clustering  | Single-node Valkey for v1; migration to Valkey Cluster if needed                                                            |
| Persistence | RDB snapshots off by default (Valkey is a cache, not a database); enable AOF if durability is required in a future revision |

---

## 8. Cache Key Naming Convention

All Valkey keys follow the pattern:

```
{domain}:{entity}:{identifier}:{qualifier}
```

Examples:

```
slots:provider:p_9f3k:date:2026-09-15
profile:provider:p_9f3k
session:token:tok_abc123
ratelimit:api:consumer:c_9f3k
blindindex:booking:consumer:c_9f3k:slot:2026-09-15T14:00:00Z
```

---

## 9. Monitoring

| Metric                     | Alert threshold      | Action                                                  |
| -------------------------- | -------------------- | ------------------------------------------------------- |
| Valkey hit rate            | < 80% over 5 min     | Investigate cache sizing, TTL values, or query patterns |
| Valkey memory usage        | > 80% of `maxmemory` | Review key eviction policy; consider scaling Valkey     |
| Connection pool exhaustion | > 90% utilization    | Increase `VALKEY_POOL_SIZE`                             |
| Command latency (P99)      | > 10ms               | Check network path; check Valkey CPU                    |

---

## References

- [ADR-003: Data Layer](./ADR-003-data-layer.md) — Percona + PgBouncer
- [ADR-007: Booking and Scheduling Engine](./ADR-007-booking-scheduling-engine.md) — slot generation, conflict detection, Temporal workflows
- [ADR-009: Outbox Pattern](./ADR-009-outbox-pattern.md) — event-driven invalidation via NATS
- [ADR-010: Object Storage](./ADR-010-object-storage.md) — SeaweedFS for envelope ciphertext
