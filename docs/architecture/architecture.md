# Architecture

Purpose: single reference for the overall CSPRNG platform architecture. Links to ADRs instead of restating detail.

---

## 1. Architecture Style: Modular Monolith

The platform is a **modular monolith** — domain-isolated runtimes share one Percona database. Not microservices.

Each runtime owns its domain. All runtimes share Percona (schema-per-tenant).

```
Runtimes (domain boundaries, same Percona DB):
  G (Go)     → business logic, data, payments
  N (NestJS) → API Gateway
  R (Rust)   → RT Control Plane
  P (Python) → AI authority
  CS (C#)    → Platform Ops
  core (Go)  → current G implementation
```

Rationale: per [ADR-002](./ADR-002-temporal-workflows.md), payment-grade sagas require durable execution with compensation — not a natural fit for event-driven microservices. Modular monolith keeps saga reliability without the distributed-systems cost. Per [ADR-003](./ADR-003-data-layer.md), schema-per-tenant isolation in Percona provides the same tenant boundary enforcement as microservices without the network hop.

**What "shared Percona" means:** All runtimes connect to the same Percona instance. Tenant isolation is structural (schema-per-tenant, §4), not query-enforced. A runtime compromise does not automatically expose other tenants' data.

**What it does not mean:** Shared deployment unit, shared process, or shared service. Each runtime is a separate process/container. Communication between runtimes uses the patterns in §3.

---

## 2. Runtime Map

| Runtime | Language  | App            | Owns                                                                     |
| ------- | --------- | -------------- | ------------------------------------------------------------------------ |
| G       | Go        | `apps/core`    | Domain data, business logic, payments (Kill Bill), Temporal saga workers |
| N       | NestJS    | `apps/gateway` | API Gateway, external-facing HTTP surface                                |
| R       | Rust      | `apps/signal`  | Real-time control plane, WebSocket signaling, MediaSoup integration      |
| P       | Python    | `apps/ai`      | AI authority, inference, intelligence                                    |
| CS      | C# / .NET | `apps/ops`     | Platform ops tooling, remediation workflows                              |

**core runtime:** The current Go implementation lives in `apps/core`. This is the G runtime. `apps/gateway` is the N runtime. `apps/signal` is the R runtime. `apps/ai` is the P runtime. `apps/ops` is the CS runtime.

Each runtime ships as a self-hosted container/binary. No hosted dependencies per [tech-stacks.md](./tech-stacks.md).

---

## 3. Communication Patterns

| Pattern            | Protocol/Port           | Where used                                                  |
| ------------------ | ----------------------- | ----------------------------------------------------------- |
| **gRPC**           | `:50051`                | Internal service-to-service; core runtime serves gRPC       |
| **HTTP**           | `:8080`                 | External probes: `/healthz`, `/readyz`, `/metrics`          |
| **NATS JetStream** | default                 | Async events: reminders, slot holds, retry backoff          |
| **Temporal**       | `csprng-saga` namespace | Saga orchestration: booking lifecycle, payment compensation |
| **Outbox**         | Percona + NATS          | Atomic DB commit + event publish (ADR-009)                  |

### HTTP + gRPC dual server (core runtime)

Per [ADR-005](./ADR-005-http-grpc-dual-server.md):

- **HTTP** on `:8080` — liveness/readiness probes, metrics (Prometheus format). Kubernetes kubelet polls HTTP only.
- **gRPC** on `:50051` — internal service-to-service calls. No TLS on gRPC; transport security delegated to service mesh (k8s mTLS).
- OTEL traces span both HTTP and gRPC with shared trace ID.

### NATS JetStream vs Temporal

Per [ADR-002 §2](./ADR-002-temporal-workflows.md):

- **Temporal** for: booking/payment/session/payout sagas with compensation.
- **NATS JetStream** for: lightweight delayed actions (reminder pings, slot-hold expiry, retry backoff).
- Temporal histories must never contain plaintext PII — only L2-opaque envelopes.

### Outbox pattern

Per [ADR-009](./ADR-009-outbox-pattern.md): Every booking state transition writes the business record + outbox record in the same Percona transaction. A relay process polls `outbox` table and publishes to NATS. JetStream deduplication via `Nats-Msg-Id = outbox.id`.

---

## 4. Data Ownership

### Percona — Single source of truth

Per [ADR-003](./ADR-003-data-layer.md): **Percona Server for PostgreSQL 18** with three extensions in one instance:

| Extension    | Purpose                                                           |
| ------------ | ----------------------------------------------------------------- |
| `pg_tde`     | Transparent Data Encryption — database files and volumes at rest  |
| `pgvector`   | Vector similarity search — provider/service embeddings            |
| `Apache AGE` | Graph database — relation graph (bookings, sessions, preferences) |

### Schema-per-tenant

Per [ADR-004](./ADR-004-rbac-rls.md): Each tenant has its own Postgres schema (`tenant_{tid}.*`). Schema IS the isolation boundary — no `tenant_id` column, no RLS policies needed on tenant data.

```
tenant_t9f3k.bookings    -- tenant data
ind_p_abc123.sessions    -- independent provider data
public.platform_config   -- shared reference data (RLS-protected)
```

Application sets `search_path = 'tenant_{kid}'` at transaction start. PgBouncer transaction-mode pooling requires `SET search_path` before the first query of each transaction.

### Object storage — SeaweedFS

Per [ADR-010](./ADR-010-object-storage.md): **SeaweedFS** (S3-compatible, Apache-2.0) stores envelope ciphertext only.

```
Storage key: envelopes/{tenant_id}/{kid}/{envelope_id}
```

Split is intentional:

- **Percona:** `kid`, `purpose`, `creator_id`, `envelope_id`, `object_ref` — queryable, RLS-protected
- **SeaweedFS:** raw ciphertext blob — inaccessible without Percona metadata

### Key storage — OpenBao

Per [ADR-001 §4](./ADR-001-e2ee-key-hierarchy.md):

- **L2 KEK** stored in OpenBao Transit (non-exportable). Per-`kid` exact-prefix authorization.
- **L3 platform keys** (service tokens, signing keys) sealed with SOPS/age.
- L1 client-held key material never touches OpenBao.

### Caching — Valkey

Session state and short-lived caching. Not a data store.

### NATS — Messaging only

NATS carries events and signals, not domain data. No session keys ever on NATS.

---

## 5. Key Architectural Patterns

### Saga orchestration via Temporal

Per [ADR-002](./ADR-002-temporal-workflows.md) and [ADR-007](./ADR-007-booking-scheduling-engine.md):

**Booking state machine:**

```
PENDING → HELD → CONFIRMED → COMPLETED
    ↓        ↓        ↓
  EXPIRED  RELEASED  NO_SHOW → CANCELLED
```

Each state transition is a step in a Temporal workflow. Compensation (refund, slot release) executes automatically on failure — no manual cleanup.

| Namespace           | Purpose                                | Workers     |
| ------------------- | -------------------------------------- | ----------- |
| `csprng-saga`       | Booking/payment/session/payout         | G (Go)      |
| `csprng-onboarding` | Tenant onboarding, credential issuance | N (NestJS)  |
| `csprng-ops`        | CS tooling, remediation workflows      | ops (.NET)  |
| `csprng-ai`         | Model retraining, embedding triggers   | ai (Python) |

### Outbox pattern

Per [ADR-009](./ADR-009-outbox-pattern.md): Atomic DB commit + NATS event publish. Relay polls `outbox` table every ~100ms, publishes to `events.{aggregate}.{event_type}`, marks `processed = true` on success. JetStream deduplication prevents duplicate delivery.

### End-to-End Encryption (E2EE)

Per [ADR-001](./ADR-001-e2ee-key-hierarchy.md):

| Layer | What                                  | Who holds key                           | Where               |
| ----- | ------------------------------------- | --------------------------------------- | ------------------- |
| L1    | Live media, confidential doc bodies   | Client only (WebCrypto, Secure Enclave) | Device edge         |
| L2    | Stored PII, booking fields, envelopes | OpenBao Transit (server-held)           | Percona + SeaweedFS |
| L3    | Platform secrets, service tokens      | SOPS/age                                | OpenBao             |
| L4    | DB/filesystem at rest                 | Percona pg_tde + LUKS/ZFS               | Storage volume      |

**Non-unwrap rule:** No layer may request unwrap of a key it created. L2 KEK compromise does not expose L1 key material.

### L2 envelope discipline

Per [ADR-001 §4](./ADR-001-e2ee-key-hierarchy.md): DEK generated per envelope, never stored unencrypted. KEK wraps per-envelope DEK. Key rotation: ~90 days or on personnel/host compromise.

### RBAC + RLS

Per [ADR-004](./ADR-004-rbac-rls.md):

- **RBAC** (Keycloak): enforced at API gateway. OIDC tokens scoped to `kid` (tenant ID), short-lived.
- **Schema isolation** (Percona): each tenant has its own schema. Application sets `search_path` at transaction start. Schema isolation cannot be bypassed by application code.

---

## 6. CQRS Position

**CQRS is not adopted.**

Read optimization is handled via **blind indexes** (`ind_{provider_id}.*` tables). Writes go through the booking state machine (Temporal saga). See [ADR-003](./ADR-003-data-layer.md) §Deferred and [ADR-001 §Deferred](./ADR-001-e2ee-key-hierarchy.md) for blind-index construction deferred work.

---

## 7. Deployment

### Local: k3d via Tilt

Per [tech-stacks.md](./tech-stacks.md) §Deployment:

- **k3d** for local Kubernetes (k3s in Docker)
- **Tilt** for live reload across all runtimes: unified logs, port forwards, live update without rebuilding images
- All runtimes, Percona, NATS, SeaweedFS, Temporal, OpenBao start together

Startup: `pnpm nx run-many -t dev` or Tilt `up` from project root.

### Prod: self-hosted Kubernetes

Per [tech-stacks.md](./tech-stacks.md) §Deployment and [operations.md](./operations.md):

- **Kubernetes** (k8s) or **K3s** for edge
- **Percona Cluster** — HA with PgBouncer connection pooling
- **NATS** with mTLS
- **SeaweedFS** — S3-compatible object storage
- **Temporal** — self-hosted server + workers
- **OpenBao** — Transit for L2 KEKs and L3 keys (the KMS); L3 keys sealed at rest with SOPS/age
- **ArgoCD** — GitOps deployment
- **Kustomize** — sole config management for dev (incl. infra); Helm only to vendor upstream renders, never in the dev loop
- **Caddy** — TLS termination and reverse proxy

No managed cloud services. Self-hosted only.

---

## References

### Architecture Decision Records

| ADR     | Topic                                                                             |
| ------- | --------------------------------------------------------------------------------- |
| ADR-001 | [E2EE scope and key hierarchy](./ADR-001-e2ee-key-hierarchy.md)                   |
| ADR-002 | [Temporal workflow orchestration](./ADR-002-temporal-workflows.md)                |
| ADR-003 | [Data layer — Percona + pg_tde + pgvector + AGE](./ADR-003-data-layer.md)         |
| ADR-004 | [RBAC and RLS enforcement model](./ADR-004-rbac-rls.md)                           |
| ADR-005 | [HTTP and gRPC dual-server runtime](./ADR-005-http-grpc-dual-server.md)           |
| ADR-009 | [Transactional outbox pattern](./ADR-009-outbox-pattern.md)                       |
| ADR-010 | [Object storage — SeaweedFS for envelope ciphertext](./ADR-010-object-storage.md) |

### Architecture Docs

| Doc                                              | Topic                                                |
| ------------------------------------------------ | ---------------------------------------------------- |
| [overview.md](./overview.md)                     | System context, runtime roles, journeys, constraints |
| [tech-stacks.md](./tech-stacks.md)               | Recommended stacks per runtime + shared infra        |
| [module-subsystem.md](./module-subsystem.md)     | Cross-runtime capabilities (11 capabilities)         |
| [tenancy-data.md](./tenancy-data.md)             | Tenancy key, schema layout, org vs independent       |
| [rbac-rls.md](./rbac-rls.md)                     | RBAC roles, schema isolation, session key isolation  |
| [migration-policy.md](./migration-policy.md)     | Go-first migration workflow, dev/prod split           |
| [session-recording.md](./session-recording.md)   | Live session recording & playback architecture       |
| [crypto-layers.md](./crypto-layers.md)           | L1–L4 mechanisms and key hierarchy                   |
| [temporal-workflows.md](./temporal-workflows.md) | Saga patterns, journey inventory                     |
| [security.md](./security.md)                     | Trust boundaries, guarantees, disclosure             |
| [operations.md](./operations.md)                 | Topology, OSS posture, supply chain                  |
| [auth.md](./auth.md)                             | Auth trajectory, day-one invariants, phases P0–P2    |
| [mfa.md](./mfa.md)                               | Second factor: class, storage, credential classes    |

### Key Tickets (for implementation tracking)

| Ticket  | Topic             |
| ------- | ----------------- |
| TKT-004 | Crypto layers doc |
| TKT-008 | Adopt Temporal    |
| TKT-009 | Auth design       |
