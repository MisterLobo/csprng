# Architectural Design Patterns Reference

> **Status:** Living document — update when adopting new patterns or changing architectural decisions.
> **Audience:** architects, backend-lead, security, research-lead.
> **Crossrefs:** crypto-layers.md, ADR-001, ADR-003, ADR-005, reliable-resilient-durable.md, tenancy-data.md.

---

## Executive Summary

This document catalogs architectural design patterns relevant to the CSPRNG multi-tenant B2B2C cryptographic platform. It provides decision context for pattern adoption: what each pattern solves, how it maps to this codebase, real-world examples, and a recommendation.

**Patterns already adopted** (implemented or defined in existing ADRs):

| Pattern                    | Status     | Reference                              |
| -------------------------- | ---------- | -------------------------------------- |
| Envelope Encryption        | ✅ Adopted | ADR-001, crypto-layers.md              |
| Key Hierarchy (KEK/DEK)    | ✅ Adopted | ADR-001, key-hierarchy-auth.md         |
| Blind Index                | ✅ Adopted | crypto-layers.md §4                    |
| Circuit Breaker            | ✅ Adopted | reliable-resilient-durable.md §2       |
| Bulkhead                   | ✅ Adopted | reliable-resilient-durable.md §2       |
| Health Endpoint Monitoring | ✅ Adopted | ADR-005, reliable-resilient-durable.md |
| Graceful Shutdown          | ✅ Adopted | ADR-005 §4                             |
| Idempotency                | ✅ Adopted | reliable-resilient-durable.md §4       |
| Retry with Backoff         | ✅ Adopted | reliable-resilient-durable.md §2       |
| HTTP+gRPC Dual Server      | ✅ Adopted | ADR-005                                |
| NATS Messaging             | ✅ Adopted | operations.md, ADR-002                 |
| Row-Level Security         | ✅ Adopted | rbac-rls.md, ADR-004                   |
| Temporal Saga              | ✅ Adopted | ADR-002, temporal-workflows.md         |

**Patterns recommended for adoption:**

| Pattern                      | Category      | Recommendation                              |
| ---------------------------- | ------------- | ------------------------------------------- |
| Asynchronous Request-Reply   | Messaging     | Consider for long-running operations        |
| Saga (Orchestration)         | Data          | Extend Temporal for cross-service workflows |
| External Configuration Store | Operational   | Adopt for multi-environment config          |
| Deployment Stamps            | Multi-tenancy | Consider for per-tenant isolation           |
| Valet Key                    | Security      | Adopt for pre-signed resource access        |
| Claim Check                  | Messaging     | Consider for large payload handling         |

---

## 1. Security and Cryptographic Patterns

### 1.1 Envelope Encryption

**Pattern name:** Envelope Encryption  
**Category:** Security/Cryptographic  
**What it solves:** Protects data by encrypting it with a Data Encryption Key (DEK), then wrapping (encrypting) the DEK with a Key Encryption Key (KEK). This allows DEK rotation without re-encrypting all data, and KEK rotation without touching ciphertext.

**How it applies:** The platform uses this pattern at L2 (tenant/org keys). Each envelope has a DEK that encrypts data, wrapped by a tenant KEK stored in OpenBao Transit. The `kid` references the KEK version used. Services never see KEK bytes—only wrapped DEKs.

```
┌─────────────────────────────────────────────────────┐
│  Envelope                                           │
│  {                                                   │
│    "kid": "tenant/t_9f3k/org/o_7q2m/booking/v3",   │
│    "wrappedDEK": "<base64-wrapped-dek>",            │
│    "ciphertext": "<base64-ciphertext>",             │
│    "blind": ["booking.slot.day"]                    │
│  }                                                   │
└─────────────────────────────────────────────────────┘
```

**Real-world examples:**

- AWS KMS Envelope Encryption: https://docs.aws.amazon.com/kms/latest/developerguide/concepts.html#enveloping
- Google Cloud AI Platform: https://cloud.google.com/kms/docs/envelope-encryption
- HashiCorp Vault Transit Secrets Engine: https://developer.hashicorp.com/vault/docs/secrets/transit

**Adoption recommendation:** ✅ **Adopted** — Core to the L2 crypto layer per ADR-001 and crypto-layers.md.

---

### 1.2 Key Hierarchy (KEK/DEK)

**Pattern name:** Key Hierarchy  
**Category:** Security/Cryptographic  
**What it solves:** Limits blast radius by separating key purposes. Compromise of one key (e.g., storage DEK) does not expose other keys (e.g., identity privkey). Enables purpose-specific key rotation cadences.

**How it applies:** The platform implements a 4-layer crypto hierarchy (L1–L4) with purpose-specific KEKs under L2:

| Purpose  | KEK                      | DEK scope           |
| -------- | ------------------------ | ------------------- |
| identity | `rootKEK → identity KEK` | Identity privkeys   |
| booking  | `rootKEK → booking KEK`  | Booking record DEKs |
| storage  | `rootKEK → storage KEK`  | Local app data DEKs |
| audit    | `rootKEK → audit KEK`    | Audit signing keys  |

Per `key-hierarchy-auth.md`, each purpose has its own KEK derived from `rootKEK`.

**Real-world examples:**

- AWS KMS Key Hierarchy: https://aws.amazon.com/blogs/security/creating-a-key-hierarchy-in-aws-kms/
- Google Cloud KMS: https://cloud.google.com/security/key-management
- WhatsApp End-to-End Encryption: https://www.whatsapp.com/security/

**Adoption recommendation:** ✅ **Adopted** — Defined in key-hierarchy-auth.md and crypto-layers.md.

---

### 1.3 Blind Index

**Pattern name:** Blind Index / Searchable Encryption  
**Category:** Security/Cryptographic  
**What it solves:** Enables lookup of encrypted fields without decrypting them. Tokens are scoped per field + purpose to prevent correlation across use cases.

**How it applies:** Stored PII uses per-field scoped tokens. The platform operates on ciphertext plus blind indexes only:

```json
{
  "kid": "tenant/t_9f3k/org/o_7q2m/booking/v3",
  "blind": ["booking.slot.day"]
}
```

Tokens leak frequency/access patterns; scope stays narrow (one field + one purpose), and high-cardinality fields are preferred.

**Real-world examples:**

- CryptDB (MIT): https://css.csail.mit.edu/cryptdb/
- Azure SQL Always Encrypted with randomization: https://learn.microsoft.com/en-us/sql/relational-databases/security/encryption/always-encrypted-char-bin
- Apple iCloud Keychain: https://support.apple.com/guide/security/icloud-keychain-sec20293(WebGlance/security)

**Adoption recommendation:** ✅ **Adopted** — Defined in crypto-layers.md §4. Construction details deferred to ADR-001 follow-on.

---

### 1.4 Secret Rotation

**Pattern name:** Secret Rotation / Key Rotation  
**Category:** Security/Operational  
**What it solves:** Limits exposure from key compromise. Rotating keys periodically reduces the window of exposure if a key is leaked. Rotation ceremonies handle the transition without downtime or data loss.

**How it applies:** Platform defines rotation cadences:

| Layer           | Rotation cadence                         | Mechanism                        |
| --------------- | ---------------------------------------- | -------------------------------- |
| L1 session keys | Ephemeral (per session, forward secrecy) | Ratchet per epoch                |
| L2 KEK          | ~90 days or on org offboard              | Re-wrap DEKs, dual-control       |
| L2 DEK          | Per purpose policy                       | Re-encrypt only that DEK's scope |
| L3 platform     | ~90 days                                 | SOPS/age re-seal                 |
| L4 TDE          | Per compliance schedule                  | Independent                      |

Superseded `kid` versions stay decryptable until rotation completes, then key material is destroyed.

**Real-world examples:**

- AWS KMS Key Rotation: https://docs.aws.amazon.com/kms/latest/developerguide/rotate-keys.html
- Vault Transit Key Rotation: https://developer.hashicorp.com/vault/docs/secrets/transit#key-types
- Azure Key Vault: https://learn.microsoft.com/en-us/azure/key-vault/keys/quick-create-net

**Adoption recommendation:** ✅ **Adopted** — Defined in crypto-layers.md §3. Dual-control ceremonies for L2 KEK rotation are specified.

---

### 1.5 Valet Key Pattern

**Pattern name:** Valet Key / Pre-signed Token  
**Category:** Security  
**What it solves:** Provides time-limited, scope-restricted access to resources without exposing credentials. Limits blast radius if a token is leaked.

**How it applies:** The platform can use this pattern for:

- Pre-signed URLs for consented artifact uploads/downloads
- Short-lived tokens for tenant-scoped API access
- Time-bound session tokens for live media relay access

**Real-world examples:**

- AWS S3 Pre-signed URLs: https://docs.aws.amazon.com/AmazonS3/latest/userguide/using-presigned-urls
- Google Cloud Storage Signed URLs: https://cloud.google.com/storage/docs/samples/storage-generate-signed-url
- Stripe Ephemeral Keys: https://stripe.com/docs/keys#ephemeral-keys

**Adoption recommendation:** 🔶 **Consider for future** — Pre-signed URLs for L1 artifact storage (consented recordings, transcripts) align with the explicit-consent disclosure model in crypto-layers.md §6.

---

### 1.6 Defense in Depth (Layered Security)

**Pattern name:** Defense in Depth / Layered Security  
**Category:** Security  
**What it solves:** No single layer provides complete security. Layered controls ensure that failure of one layer doesn't compromise the entire system.

**How it applies:** The platform implements 4 crypto layers (L1–L4) plus operational controls:

```
L1: Client-side E2EE (endpoints hold keys)
    ↓ (hard non-unwrap rule)
L2: Tenant/org keys via Vault Transit
    ↓ (hard non-unwrap rule)
L3: Platform keys via SOPS/age
    ↓ (independent)
L4: TDE (compliance only, NOT privacy)
    + RBAC/RLS at data layer
    + mTLS between services
    + OTel kid-only labels
```

**Real-world examples:**

- AWS Security Layers: https://aws.amazon.com/architecture/security-identity-compliance/
- Microsoft Zero Trust: https://learn.microsoft.com/en-us/security/zero-trust/
- NSA Defense in Depth: https://media.defense.gov/2020/Sep/01/2002488689/-1/-1/0/CTR_ZT_WINDOWS_PRIVILEGED_ACCOUNT_USE FINAL.B PDF

**Adoption recommendation:** ✅ **Adopted** — Core architecture defined in crypto-layers.md. Non-unwrap rule enforces layer separation.

---

## 2. Multi-Tenancy Patterns

### 2.1 Tenant Isolation (Row-Level Security)

**Pattern name:** Row-Level Security (RLS)  
**Category:** Data/Multi-tenancy  
**What it solves:** Ensures tenants cannot access each other's data at the database layer, regardless of application-level access controls.

**How it applies:** The platform uses RLS with tenancy tuple scoping:

```sql
(b1_tenant, org_id, provider_id, consumer_id, session_id)
```

Independent providers use `org_id = provider:{provider_id}` under a disjoint namespace. All queries filter on the tenancy tuple; RLS policies enforce tenant isolation per ADR-004.

**Real-world examples:**

- Azure SQL Row-Level Security: https://learn.microsoft.com/en-us/sql/relational-databases/security/row-level-security
- PostgreSQL Row-Level Security: https://www.postgresql.org/docs/current/ddl-rowsecurity.html
- Snowflake Multi-tenancy: https://docs.snowflake.com/en/user-guide/data-sharing-concepts

**Adoption recommendation:** ✅ **Adopted** — Defined in rbac-rls.md and ADR-004.

---

### 2.2 Tenant Context Propagation

**Pattern name:** Tenant Context / Request Scoping  
**Category:** Multi-tenancy  
**What it solves:** Ensures every operation is scoped to the correct tenant throughout the request lifecycle. Prevents cross-tenant data leakage due to forgotten context.

**How it applies:** The platform propagates tenant context via:

1. **Opaque IDs:** `kid` references (`tenant/{tid}/org/{oid}/{purpose}/v{n}`) are log-safe and opaque. Tenancy tuple IDs are opaque random values (e.g., `t_9f3k`), never slugs.
2. **OTel baggage:** Spans carry `kid` plus scope labels only—never key bytes, wrapped DEKs, or plaintext PII.
3. **gRPC/HTTP headers:** Tenant context passed via `gin-grpc` middleware extracting `kid` from metadata.

**Real-world examples:**

- Stripe Tenant Isolation: https://stripe.com/docs/building-a-platform
- Twilio Account Context: https://www.twilio.com/docs/usage/api
- Shopify Organization Context: https://shopify.dev/docs/api/usage/authentication

**Adoption recommendation:** ✅ **Adopted** — Tenant context propagation is defined in operations.md §4 and implemented via the gRPC/HTTP middleware.

---

### 2.3 Deployment Stamps

**Pattern name:** Deployment Stamps / Tenant Isolation via Deployment  
**Category:** Multi-tenancy/Deployment  
**What it solves:** Provides stronger tenant isolation by deploying dedicated infrastructure per tenant or tenant group, rather than relying solely on logical separation.

**How it applies:** The platform currently uses shared infrastructure with logical RLS isolation. For higher-assurance tenants (e.g., regulated counselling), deployment stamps could provide:

- Dedicated per-tenant Vault namespaces
- Isolated PgBouncer pools
- Separate NATS subject trees per tenant group

**Real-world examples:**

- Azure Government: https://learn.microsoft.com/en-us/azure/azure-government/
- Stripe Atlas: https://stripe.com/docs/building-a-platform
- Twilio Flex: https://www.twilio.com/docs/flex

**Adoption recommendation:** 🔶 **Consider for future** — Per-tenant deployment stamps are viable for high-assurance verticals. The architecture supports this via Vault namespaces and per-tenant `kid` prefixes. Track via a separate ADR.

---

### 2.4 Resource Pooling vs Dedicated Resources

**Pattern name:** Resource Pooling  
**Category:** Multi-tenancy  
**What it solves:** Optimizes infrastructure cost by sharing resources across tenants while maintaining isolation guarantees.

**How it applies:** The platform currently uses:

| Resource           | Model                         | Isolation                                       |
| ------------------ | ----------------------------- | ----------------------------------------------- |
| Database (Percona) | Shared with RLS               | Logical via tenancy tuple                       |
| PgBouncer          | Shared pool per tenant        | `pool_mode=transaction`, `default_pool_size=20` |
| NATS               | Shared with subject trees     | Per-consumer subscription isolation             |
| Vault Transit      | Shared with `kid` prefix auth | Exact `kid` prefix authorization                |
| Valkey             | Shared with key prefixes      | Per-tenant key namespace                        |

**Real-world examples:**

- AWS RDS Shared Tenancy: https://aws.amazon.com/rds/
- Google Cloud SQL: https://cloud.google.com/sql/
- Snowflake Virtual Warehouses: https://docs.snowflake.com/en/user-guide/warehouses

**Adoption recommendation:** ✅ **Adopted** — Resource pooling with logical isolation is the current model. See reliable-resilient-durable.md §2 for PgBouncer configuration.

---

## 3. Observability Patterns

### 3.1 Health Endpoint Monitoring

**Pattern name:** Health Endpoint Monitoring  
**Category:** Operational/Observability  
**What it solves:** Provides a standardized way for orchestrators (Kubernetes) and operators to check service health—separate from readiness (dependencies) and liveness (process alive).

**How it applies:** Implemented per ADR-005:

| Endpoint   | Purpose       | Dependency check                            |
| ---------- | ------------- | ------------------------------------------- |
| `/healthz` | Liveness      | None—returns `200 OK` if process alive      |
| `/readyz`  | Readiness     | Percona, NATS, OpenBao, Valkey connectivity |
| `/metrics` | Observability | Prometheus scrape endpoint                  |

`/readyz` returns `{"status":"degraded"}` if any dependency is unreachable but the service can still serve fallback paths.

**Real-world examples:**

- Kubernetes Health Probes: https://kubernetes.io/docs/tasks/configure-pod-container/configure-liveness-readiness-startup-probes/
- AWS ALB Health Checks: https://docs.aws.amazon.com/elasticloadbalancing/latest/application/target-group-health-checks.html
- Envoy Health Checking: https://www.envoyproxy.io/docs/envoy/v1.28.0/intro/arch_overview/health_checking

**Adoption recommendation:** ✅ **Adopted** — Defined in ADR-005 and reliable-resilient-durable.md §1.

---

### 3.2 Distributed Tracing

**Pattern name:** Distributed Tracing / Trace Context Propagation  
**Category:** Observability  
**What it solves:** Correlates requests across service boundaries, enabling end-to-end latency analysis and failure isolation in distributed systems.

**How it applies:** Platform uses OpenTelemetry (OTel) with `kid`-only baggage:

- All HTTP and gRPC calls instrumented via `otelhttp.NewMiddleware` and `otelgrpc.NewServerHandler`
- Spans carry `kid` plus scope labels only—never key bytes, wrapped DEKs, blind-index keys, or plaintext PII
- Trace pipeline: OTel collector → Loki/Tempo/Mimir per ADR-006

**Real-world examples:**

- Jaeger: https://www.jaegertracing.io/
- Zipkin: https://zipkin.io/
- AWS X-Ray: https://aws.amazon.com/xray/
- Datadog APM: https://www.datadoghq.com/product/apm/

**Adoption recommendation:** ✅ **Adopted** — Defined in ADR-006 (observability stack) and applied per ADR-005.

---

### 3.3 Structured Logging

**Pattern name:** Structured Logging  
**Category:** Observability  
**What it solves:** Machine-parseable logs with consistent fields enable efficient querying, alerting, and correlation with traces.

**How it applies:** Platform logs are:

- JSON-formatted with stable fields
- Locale-free error codes (e.g., `booking.slot_taken`)
- Include `traceId`, `kid`, and scope labels
- Never include: key bytes, wrapped DEKs, blind-index keys/values, plaintext PII

Example error envelope:

```json
{
  "code": "booking.slot_taken",
  "message": "Slot taken.",
  "traceId": "abc123",
  "tenantId": "t_9f3k"
}
```

**Real-world examples:**

- ECS Logging: https://aws.amazon.com/premiumsupport/knowledge-center/ecs-cluster-cloudwatch-logs/
- Kubernetes Structured Logging: https://kubernetes.io/docs/concepts/cluster-administration/logging/
- Grafana Loki: https://grafana.com/docs/loki/

**Adoption recommendation:** ✅ **Adopted** — Error envelope format defined in operations.md §4.

---

## 4. Resilience Patterns

### 4.1 Circuit Breaker

**Pattern name:** Circuit Breaker  
**Category:** Resilience  
**What it solves:** Prevents cascading failures by fast-failing requests to a degraded downstream service instead of exhausting resources with retries.

**How it applies:** Platform uses `sony/gobreaker` with Percona, NATS, and core-to-gateway calls:

| From    | To      | Open threshold | Reset timeout |
| ------- | ------- | -------------- | ------------- |
| core    | Percona | 5 failures/10s | 30s           |
| core    | NATS    | 5 failures/10s | 30s           |
| gateway | core    | 5 failures/10s | 30s           |

State machine: **closed** → **open** (fast-fail with `{"code":"circuit_open","retryAfter":30}`) → **half-open** (probe).

**Real-world examples:**

- Netflix Hystrix: https://github.com/Netflix/Hystrix
- Polly: https://github.com/App-vNext/Polly
- Resilience4j: https://resilience4j.readme.io/

**Adoption recommendation:** ✅ **Adopted** — Defined in reliable-resilient-durable.md §2.

---

### 4.2 Retry with Exponential Backoff

**Pattern name:** Retry / Exponential Backoff with Jitter  
**Category:** Resilience  
**What it solves:** Handles transient failures by retrying with increasing delays, plus jitter to prevent thundering herd.

**How it applies:** Platform retry policies:

| Layer             | Retry policy                                       | Backoff                                     |
| ----------------- | -------------------------------------------------- | ------------------------------------------- |
| HTTP client       | Up to 3 attempts, idempotent methods only          | Exponential + jitter (50–200ms initial)     |
| gRPC client       | Up to 3 attempts, per-method retry policy in proto | Exponential + jitter, 100ms initial         |
| Temporal activity | `MaxAttempts=5`                                    | `InitialInterval=1s`, `MaximumInterval=30s` |
| NATS JetStream    | `AckExplicit`; consumer retries on nak             | Native JetStream redelivery                 |

**Real-world examples:**

- AWS SDK Retry: https://aws.amazon.com/premiumsupport/knowledge-center/eks-api-server-timeout/
- gRPC Retry: https://grpc.io/docs/guides/retry/
- Polly Retry: https://github.com/App-vNext/Polly#retry

**Adoption recommendation:** ✅ **Adopted** — Defined in reliable-resilient-durable.md §2.

---

### 4.3 Bulkhead

**Pattern name:** Bulkhead  
**Category:** Resilience  
**What it solves:** Isolates resources so that failure in one part of the system doesn't affect other parts. Limits blast radius of resource exhaustion.

**How it applies:** Platform implements:

1. **Read vs write paths:** Separate goroutine pools for read (readonly DB queries, cache reads) and write (transactions, pub/sub)
2. **Per-tenant connection pools:** PgBouncer with `pool_mode=transaction`, `default_pool_size=20` per tenant
3. **NATS subscriptions:** Each consumer group gets its own subscription subject tree

**Real-world examples:**

- Netflix Hystrix Bulkhead: https://github.com/Netflix/Hystrix/wiki/How-it-Works#isolation
- AWS Lambda Reserved Concurrency: https://docs.aws.amazon.com/lambda/latest/operatorguide/reserved-concurrency.html
- Azure Service Fabric: https://learn.microsoft.com/en-us/azure/service-fabric/service-fabric-resource-governance

**Adoption recommendation:** ✅ **Adopted** — Defined in reliable-resilient-durable.md §2.

---

### 4.4 Graceful Degradation

**Pattern name:** Graceful Degradation / Fallback Path  
**Category:** Resilience  
**What it solves:** Allows a service to continue operating in a reduced functionality mode when dependencies are unavailable, rather than failing completely.

**How it applies:** Platform degradation paths:

| Service | Dependency down  | Degradation                                                                   |
| ------- | ---------------- | ----------------------------------------------------------------------------- |
| core    | Percona          | Read-only mode                                                                |
| gateway | core unreachable | Return cached responses or structured error `{"code":"upstream_unavailable"}` |
| signal  | NATS unavailable | Buffer events in-memory (bounded 10k), replay on reconnect                    |

**Real-world examples:**

- Netflix Fallback: https://netflixtechblog.com/making-the-netflix-api-more-resilient-abf5d3e1c2e5
- Stripe Idempotency: https://stripe.com/docs/idempotency
- AWS Lambda Provisioned Concurrency: https://docs.aws.amazon.com/lambda/latest/operatorguide/provisioned-concurrency.html

**Adoption recommendation:** ✅ **Adopted** — Defined in reliable-resilient-durable.md §1.

---

### 4.5 Idempotency

**Pattern name:** Idempotency / Idempotent Consumer  
**Category:** Resilience  
**What it solves:** Ensures duplicate requests produce the same result as a single request, enabling safe retries without side effects.

**How it applies:** Platform implements idempotency at multiple layers:

| Layer          | Mechanism                                          | TTL                        |
| -------------- | -------------------------------------------------- | -------------------------- |
| HTTP API       | `Idempotency-Key` header → Postgres table          | 24h                        |
| gRPC           | `grpc-metadata` (`idempotency-key`)                | 24h                        |
| Temporal       | Workflow ID as idempotency key                     | Workflow lifetime          |
| NATS JetStream | `Nats-Msg-Id` header                               | Stream `duplicates` window |
| Database       | Unique constraints + upsert                        | Permanent                  |
| Payments       | Kill Bill `X-Request-Id`, Stripe `Idempotency-Key` | Per provider               |

**Real-world examples:**

- Stripe Idempotency: https://stripe.com/docs/idempotency
- Microsoft Dynamics: https://learn.microsoft.com/en-us/power-apps/developer/data-platform/idempotency-operations
- PayPal Idempotency: https://developer.paypal.com/api/rest/idempotency/

**Adoption recommendation:** ✅ **Adopted** — Defined in reliable-resilient-durable.md §4.

---

### 4.6 Asynchronous Request-Reply

**Pattern name:** Asynchronous Request-Reply  
**Category:** Messaging/Resilience  
**What it solves:** Decouples long-running operations from the client connection. Client submits a request and receives a reference to poll or receive a callback.

**How it applies:** Platform uses this pattern for:

- Booking confirmation (submit → Temporal workflow → async confirmation)
- Consented artifact uploads (submit → validation → async processing via NATS)
- Payment processing (submit → Kill Bill → async receipt via webhook)

**Real-world examples:**

- AWS SQS Task Queue: https://aws.amazon.com/sqs/
- Azure Logic Apps: https://learn.microsoft.com/en-us/azure/logic-apps/logic-apps-overview
- Temporal Async Activities: https://docs.temporal.io/concepts/what-is-an-asynchronous-activity

**Adoption recommendation:** 🔶 **Consider for future** — Already used via Temporal for booking workflows. Extend to more async operations for better resilience.

---

## 5. API Design Patterns

### 5.1 API Gateway

**Pattern name:** API Gateway / Backend for Frontends  
**Category:** API Design  
**What it solves:** Acts as a single entry point for client requests, handling routing, aggregation, auth, and protocol translation.

**How it applies:** Platform uses NestJS (`N`) as API gateway:

- Routes to Go domain services (`G`) via gRPC
- Handles identity via Keycloak
- Emits OTel baggage with `kid` labels
- Gateway placement (edge vs NestJS) is an open ADR item

**Real-world examples:**

- Netflix Zuul: https://github.com/Netflix/zuul
- AWS API Gateway: https://aws.amazon.com/api-gateway/
- Kong: https://konghq.com/kong/
- Apigee: https://cloud.google.com/apigee

**Adoption recommendation:** ✅ **Adopted** — NestJS gateway defined in overview.md §2.

---

### 5.2 Request/Response Transformation

**Pattern name:** Request/Response Transformation  
**Category:** API Design  
**What it solves:** Converts between client-facing formats (REST/JSON) and internal formats (gRPC/protobuf), handling impedance mismatch.

**How it applies:** Platform uses Buf/protobuf for service schemas and OpenAPI for the gateway surface:

- Breaking-change CI gating on schema diff
- Error envelopes are locale-free with stable machine codes
- `code` values versioned with the contract

**Real-world examples:**

- Envoy Transformations: https://www.envoyproxy.io/docs/envoy/v1.28.0/api-v3/extensions/transformation/v3/transformation
- Kong Plugin: https://docs.konghq.com/hub/kong-inc/request-transformer/
- AWS Lambda Proxy Integration: https://docs.aws.amazon.com/apigateway/latest/developerguide/set-up-lambda-proxy-integrations.html

**Adoption recommendation:** ✅ **Adopted** — Contract versioning defined in operations.md §4.

---

### 5.3 Versioning Strategy

**Pattern name:** API Versioning  
**Category:** API Design  
**What it solves:** Enables API evolution without breaking existing clients. Supports multiple API versions simultaneously during migration.

**How it applies:** Platform uses `kid` for key versioning and API versioning via:

- Path-based versioning for REST (`/v1/`, `/v2/`)
- gRPC method packages (`package booking.v2`)
- Deprecation notices with maintenance windows

**Real-world examples:**

- Stripe API Versioning: https://stripe.com/docs/api/versioning
- GitHub API: https://docs.github.com/en/rest/guides/api-versioning
- Twilio API: https://www.twilio.com/docs/usage/api

**Adoption recommendation:** ✅ **Adopted** — Versioning discipline defined in operations.md §4. `kid` includes version: `tenant/{tid}/org/{oid}/{purpose}/v{n}`.

---

## 6. Data Patterns

### 6.1 Repository Pattern

**Pattern name:** Repository  
**Category:** Data Access  
**What it solves:** Abstracts data access behind a domain-focused interface, isolating business logic from storage concerns.

**How it applies:** Go services access data via repository interfaces:

- `bookingRepository` for booking operations
- `sessionRepository` for session state
- `tenantRepository` for tenant-scoped queries
- RLS applied at the data layer, not in repositories

**Real-world examples:**

- Microsoft Repository Pattern: https://learn.microsoft.com/en-us/aspnet/mvc/overview/older-versions/getting-started-with-ef-5-using-mvc-4/implementing-the-repository-and-unit-of-work-patterns-in-an-asp-net-mvc-application
- Spring Data: https://spring.io/projects/spring-data
- Django ORM: https://docs.djangoproject.com/

**Adoption recommendation:** 🔶 **Consider for future** — Currently using direct data access in handlers. Repository pattern would improve testability and isolation.

---

### 6.2 CQRS (Command Query Responsibility Segregation)

**Pattern name:** CQRS  
**Category:** Data Architecture  
**What it solves:** Separates read and write operations, enabling independent optimization of each path and different data models for query vs update.

**How it applies:** Platform partially implements CQRS:

- **Commands:** Temporal workflows for booking/session state transitions
- **Queries:** Read replicas via PgBouncer for read-heavy paths
- **Separate pools:** Bulkhead pattern separates read/write goroutine pools

**Real-world examples:**

- EventStore CQRS: https://eventstore.com/blog/a-gentle-introduction-to-cqrs/
- Azure CosmosDB Change Feed: https://learn.microsoft.com/en-us/azure/cosmos-db/change-feed
- AWS Lambda DynamoDB Streams: https://docs.aws.amazon.com/lambda/latest/dg/with-ddb.html

**Adoption recommendation:** 🔶 **Consider for future** — Partial adoption via Temporal workflows. Full CQRS with separate read/write models may benefit high-volume query paths.

---

### 6.3 Event Sourcing

**Pattern name:** Event Sourcing  
**Category:** Data Architecture  
**What it solves:** Stores state changes as an append-only sequence of events, enabling audit trails, temporal queries, and replay.

**How it applies:** Platform uses NATS JetStream for lightweight event sourcing:

- Booking state machine: `slot → hold → confirm → (cancel|no-show)`
- Live state machine: `lobby → live → ended`
- Presence events: join/leave keyed by `session_id`
- Consent receipts recorded per-artifact with artifact hash

**Real-world examples:**

- EventStoreDB: https://eventstore.com/
- Apache Kafka: https://kafka.apache.org/
- AWS EventBridge: https://aws.amazon.com/eventbridge/

**Adoption recommendation:** 🔶 **Consider for future** — Partial adoption via NATS JetStream for state machines. Full event sourcing with event replay may benefit audit and recovery scenarios.

---

### 6.4 Saga Pattern (Orchestrated)

**Pattern name:** Saga / Distributed Transaction  
**Category:** Data/Workflow  
**What it solves:** Maintains data consistency across services in distributed systems where ACID transactions are not available.

**How it applies:** Platform uses Temporal (saga-like) for booking workflows:

```
booking-saga:
  1. Create hold (slot → hold)
  2. Process payment (Kill Bill)
  3. Confirm booking (hold → confirm)
  ─────────────────────────
  Compensating: refund payment
```

Temporal handles retry and compensation on failure.

**Real-world examples:**

- Temporal.io: https://docs.temporal.io/
- Azure Durable Functions: https://learn.microsoft.com/en-us/azure/azure-functions/durable/durable-functions-overview
- AWS Step Functions: https://aws.amazon.com/step-functions/

**Adoption recommendation:** ✅ **Adopted** — Defined in ADR-002 and temporal-workflows.md.

---

## 7. Operational Patterns

### 7.1 Graceful Shutdown

**Pattern name:** Graceful Shutdown  
**Category:** Operational  
**What it solves:** Ensures in-flight requests complete before process termination, avoiding dropped connections and partial responses.

**How it applies:** Implemented per ADR-005 §4:

1. `SIGINT` or `SIGTERM` received
2. `grpcServer.GracefulStop()` — stop accepting new gRPC streams, drain active calls
3. `srv.Shutdown(shutdownCtx)` — close HTTP server with 10s timeout

Reverse order would strand in-flight gRPC calls that migrated from HTTP frontends.

**Real-world examples:**

- Kubernetes Graceful Shutdown: https://kubernetes.io/docs/concepts/containers/container-lifecycle-hooks/
- gRPC Graceful Shutdown: https://grpc.io/blog/grpc-logr/
- AWS ECS Graceful Shutdown: https://docs.aws.amazon.com/AmazonECS/latest/userguide/ecs-handling-shutdown-events.html

**Adoption recommendation:** ✅ **Adopted** — Defined in ADR-005 §4.

---

### 7.2 External Configuration Store

**Pattern name:** External Configuration Store  
**Category:** Operational  
**What it solves:** Centralizes configuration outside application code, enabling environment-specific values and secrets rotation without redeployment.

**How it applies:** Platform uses:

- SOPS/age for L3 platform secrets (service tokens, infra creds)
- Vault Transit for L2 KEKs
- Environment variables for runtime config (ports, timeouts)

**Real-world examples:**

- Consul: https://www.consul.io/
- etcd: https://etcd.io/
- Spring Cloud Config: https://spring.io/projects/spring-cloud-config
- AWS Secrets Manager: https://aws.amazon.com/secrets-manager/

**Adoption recommendation:** 🔶 **Consider for future** — Centralized config store (Consul/etcd) for runtime config could complement SOPS for secrets. Currently using env vars + SOPS.

---

## 8. Service Communication Patterns

### 8.1 gRPC Patterns

**Pattern name:** gRPC Service Communication  
**Category:** Service Communication  
**What it solves:** High-performance, type-safe service-to-service communication with built-in streaming and code generation.

**How it applies:** Defined in ADR-005:

- gRPC server on `:50051` for internal service-to-service calls
- `grpc.health.v1` for internal health (no TLS—service mesh handles mTLS)
- OTel instrumentation via `otelgrpc.NewServerHandler`
- Per-method retry policies in proto definitions
- gRPC + HTTP dual server from same process

**Real-world examples:**

- gRPC Official: https://grpc.io/
- Envoy gRPC: https://www.envoyproxy.io/docs/envoy/v1.28.0/start/sandboxes/grpc_bridge
- Lyft gRPC Middleware: https://github.com/grpc-ecosystem/go-grpc-middleware

**Adoption recommendation:** ✅ **Adopted** — Defined in ADR-005.

---

### 8.2 Service Mesh / mTLS

**Pattern name:** Service Mesh / Mutual TLS  
**Category:** Security/Service Communication  
**What it solves:** Secures service-to-service communication, provides identity via certificates, and enables policy enforcement without application changes.

**How it applies:** Platform uses:

- NATS with mTLS for service traffic (no session keys traverse NATS)
- Service mesh handles gRPC TLS (no app-level TLS on gRPC)
- cert-manager for certificate management

**Real-world examples:**

- Istio: https://istio.io/
- Linkerd: https://linkerd.io/
- Consul Connect: https://www.consul.io/docs/connect
- AWS App Mesh: https://aws.amazon.com/app-mesh/

**Adoption recommendation:** ✅ **Adopted** — mTLS defined in operations.md §2. Service mesh is the TLS termination layer per ADR-005.

---

### 8.3 Publisher-Subscriber (NATS)

**Pattern name:** Publisher-Subscriber / Message Bus  
**Category:** Messaging  
**What it solves:** Decouples producers from consumers, enables multiple subscribers for the same event, and provides asynchronous communication.

**How it applies:** Platform uses NATS JetStream:

- Subject trees per consumer group (tenant isolation)
- `AckExplicit` for at-least-once delivery
- File-based JetStream (`filestore`) with `replicas=3`
- Max 7 days or 10 GiB per stream

**Real-world examples:**

- NATS: https://docs.nats.io/
- Apache Kafka: https://kafka.apache.org/
- RabbitMQ: https://www.rabbitmq.com/
- AWS SNS: https://aws.amazon.com/sns/

**Adoption recommendation:** ✅ **Adopted** — Defined in reliable-resilient-durable.md §3 and ADR-002.

---

## 9. Decision Matrix

| Pattern                         | Category      | Status      | Priority | Notes                             |
| ------------------------------- | ------------- | ----------- | -------- | --------------------------------- |
| Envelope Encryption             | Security      | ✅ Adopted  | —        | Core to L2 crypto                 |
| Key Hierarchy (KEK/DEK)         | Security      | ✅ Adopted  | —        | Per ADR-001                       |
| Blind Index                     | Security      | ✅ Adopted  | —        | Construction deferred to ADR      |
| Secret Rotation                 | Security      | ✅ Adopted  | —        | Cadences defined                  |
| Defense in Depth                | Security      | ✅ Adopted  | —        | 4-layer crypto                    |
| Valet Key                       | Security      | 🔶 Consider | Low      | Pre-signed URLs for artifacts     |
| Row-Level Security              | Multi-tenancy | ✅ Adopted  | —        | Per ADR-004                       |
| Tenant Context Propagation      | Multi-tenancy | ✅ Adopted  | —        | Via middleware                    |
| Deployment Stamps               | Multi-tenancy | 🔶 Consider | Medium   | High-assurance verticals          |
| Resource Pooling                | Multi-tenancy | ✅ Adopted  | —        | PgBouncer, shared infra           |
| Health Endpoint Monitoring      | Observability | ✅ Adopted  | —        | Per ADR-005                       |
| Distributed Tracing             | Observability | ✅ Adopted  | —        | OTel per ADR-006                  |
| Structured Logging              | Observability | ✅ Adopted  | —        | Locale-free codes                 |
| Circuit Breaker                 | Resilience    | ✅ Adopted  | —        | gobreaker                         |
| Retry with Backoff              | Resilience    | ✅ Adopted  | —        | Per reliable-resilient-durable.md |
| Bulkhead                        | Resilience    | ✅ Adopted  | —        | Goroutine pools                   |
| Graceful Degradation            | Resilience    | ✅ Adopted  | —        | Fallback paths                    |
| Idempotency                     | Resilience    | ✅ Adopted  | —        | Multi-layer                       |
| Asynchronous Request-Reply      | Messaging     | 🔶 Consider | Medium   | Extend via Temporal/NATS          |
| API Gateway                     | API Design    | ✅ Adopted  | —        | NestJS gateway                    |
| Request/Response Transformation | API Design    | ✅ Adopted  | —        | Buf/OpenAPI                       |
| API Versioning                  | API Design    | ✅ Adopted  | —        | Path + gRPC packages              |
| Repository                      | Data          | 🔶 Consider | Low      | Improve testability               |
| CQRS                            | Data          | 🔶 Consider | Medium   | Partial via Temporal              |
| Event Sourcing                  | Data          | 🔶 Consider | Medium   | Partial via JetStream             |
| Saga (Orchestration)            | Data          | ✅ Adopted  | —        | Temporal workflows                |
| Graceful Shutdown               | Operational   | ✅ Adopted  | —        | Per ADR-005                       |
| External Configuration Store    | Operational   | 🔶 Consider | Medium   | Consul/etcd for runtime config    |
| gRPC Patterns                   | Service Comm  | ✅ Adopted  | —        | Per ADR-005                       |
| Service Mesh / mTLS             | Security      | ✅ Adopted  | —        | Service mesh TLS                  |
| Publisher-Subscriber (NATS)     | Messaging     | ✅ Adopted  | —        | JetStream                         |

---

## 10. References

### Primary Sources

- [crypto-layers.md](./crypto-layers.md) — L1–L4 crypto architecture
- [key-hierarchy-auth.md](./key-hierarchy-auth.md) — Auth-to-KEK hierarchy
- [tenancy-data.md](./tenancy-data.md) — Tenant isolation and data scoping
- [rbac-rls.md](./rbac-rls.md) — Row-level security implementation
- [reliable-resilient-durable.md](./reliable-resilient-durable.md) — Resilience patterns
- [ADR-001 — E2EE Key Hierarchy](./adr/ADR-001-e2ee-key-hierarchy.md)
- [ADR-002 — Temporal Workflows](./adr/ADR-002-temporal-workflows.md)
- [ADR-003 — Data Layer](./adr/ADR-003-data-layer.md)
- [ADR-004 — RBAC/RLS](./adr/ADR-004-rbac-rls.md)
- [ADR-005 — HTTP+gRPC Dual Server](./adr/ADR-005-http-grpc-dual-server.md)
- [ADR-006 — Observability Stack](./adr/ADR-006-observability-stack.md)

### External References

- [Azure Cloud Design Patterns](https://learn.microsoft.com/en-us/azure/architecture/patterns/)
- [AWS Architecture Center](https://aws.amazon.com/architecture/)
- [gRPC Documentation](https://grpc.io/docs/)
- [NATS Documentation](https://docs.nats.io/)
- [Temporal Documentation](https://docs.temporal.io/)
- [HashiCorp Vault Transit](https://developer.hashicorp.com/vault/docs/secrets/transit)
- [OpenTelemetry](https://opentelemetry.io/)

---

_Document version: 2026-09-07_
