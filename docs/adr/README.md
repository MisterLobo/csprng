# ADR index

Tracking for `docs/adr/`. Filename format: `ADR-NNN-<short-topic>.md` (NNN = zero-padded, sequential). ADRs require review and acceptance before the relevant tickets may start; each ticket must link its ADR and record the acceptance.

Status lifecycle: `draft` (being written) → `pending` (submitted, awaiting reviewers) → `in-review` (under review) → `accepted` (approved; implementation tickets may start) or `closed` (rejected, or accepted-but-never-implemented/superseded — closing always records the reasoning).

Tags use the shared area vocabulary (`backend`, `frontend`, `database`, `devops`, `security`, `crypto`, `research`, `process`, `docs`, `dx`, `vision`, `design`; max 3 per ADR, most-specific first) in a `- **Tags:**` header line; the index table mirrors them in a Tags column once ADRs exist.

| ADR                                               | Title                                                                                                               | Tags                              | Status   |
| ------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- | --------------------------------- | -------- |
| [ADR-001](ADR-001-e2ee-key-hierarchy.md)          | E2EE scope and key hierarchy (L1–L4, KEK/DEK, OpenBao Transit)                                                      | security, crypto, backend         | accepted |
| [ADR-002](ADR-002-temporal-workflows.md)          | Durable workflow orchestration with Temporal (saga patterns, history privacy)                                       | backend, security                 | accepted |
| [ADR-003](ADR-003-data-layer.md)                  | Data layer — Percona Server for PostgreSQL + pg_tde + pgvector + Apache AGE                                         | database, security, backend       | accepted |
| [ADR-004](ADR-004-rbac-rls.md)                    | RBAC and Row-Level Security enforcement model (Keycloak + RLS, `current_tenant` pattern)                            | security, backend, database       | accepted |
| [ADR-005](ADR-005-http-grpc-dual-server.md)       | HTTP and gRPC dual-server runtime (Fiber v3 on :8080, gRPC on :50051)                                               | backend, security                 | accepted |
| [ADR-006](ADR-006-observability-stack.md)         | Grafana Labs OSS observability stack (Loki, Tempo, Mimir, Grafana)                                                  | backend, security, devops         | accepted |
| [ADR-007](ADR-007-booking-scheduling-engine.md)   | Booking and scheduling engine (block-based availability, state machine, Temporal sagas)                             | backend, database, workflow       | accepted |
| [ADR-008](ADR-008-payment-provider.md)            | Payment provider — Stripe-only (Paddle, Lightning, Kill Bill rejected; self-hosted exception)                       | backend, security, database       | accepted |
| [ADR-009](ADR-009-outbox-pattern.md)              | Transactional outbox pattern for atomic DB+NATS event publishing                                                    | backend, database, workflow       | accepted |
| [ADR-010](ADR-010-object-storage.md)              | Object storage — Universal SeaweedFS for all binary/blob data (envelopes, docs, recordings, avatars)                | backend, security, database       | accepted |
| [ADR-011](ADR-011-tenant-provisioning.md)         | Tenant Provisioning Journey                                                                                         | —                                 | accepted |
| [ADR-012](ADR-012-premium-feature-gating.md)      | Premium Feature Gating (Paywall)                                                                                    | backend, frontend                 | draft    |
| [ADR-013](ADR-013-document-signing.md)            | Document Signing (E-Signature)                                                                                      | backend, security                 | draft    |
| [ADR-014](ADR-014-resilience-layer.md)            | Resilience Layer with Circuit Breaker and Exponential Backoff                                                       | backend, security                 | accepted |
| [ADR-015](ADR-015-hexagonal-go-core.md)           | Hexagonal dependency rule for Go core (membership context)                                                          | backend, docs                     | draft    |
| [ADR-016](ADR-016-delegated-authorization-ai.md)  | Delegated authorization for background AI services outside authenticated contexts                                   | backend, security, ai             | draft    |
| [ADR-017](ADR-017-auth-constructions.md)          | Auth constructions — OPAQUE, JWT profile, passkeys, migration gates                                                 | security, crypto, backend         | accepted |
| [ADR-018](ADR-018-discovery-search-pipeline.md)   | Discovery search pipeline architecture (client-side AI, structured envelope, sequential stages, 5-second threshold) | architecture, docs, backend       | accepted |
| [ADR-019](ADR-019-server-semantic-retrieval.md)   | Server-side semantic retrieval (pgvector ANN, embedding model, index construction)                                  | architecture, backend, security   | accepted |
| [ADR-020](ADR-020-client-side-stt-wasm-parser.md) | Client-side STT as WASM parser input                                                                                | architecture, frontend, security  | draft    |
| [ADR-021](ADR-021-encrypted-query-transport.md)   | Encrypted query text transport via ephemeral DHKE                                                                   | architecture, backend, security   | draft    |
| [ADR-022](ADR-022-webrtc-sfu-signaling.md)        | WebRTC SFU + signaling: mediasoup-rust, coturn, co-located WS, Temporal lifecycle                                   | architecture, backend, security   | draft    |
| [ADR-023](ADR-023-valkey-service-cache.md)        | Service-level Valkey caching layer                                                                                  | backend, database, infrastructure | accepted |
| [ADR-024](ADR-024-audit-trail-architecture.md)    | Audit trail architecture — per-tenant storage with JetStream cross-tenant mirroring                                 | backend, security, architecture   | accepted |
| [ADR-025](ADR-025-tenant-isolated-identity.md)    | Tenant-isolated identity — shared B1 vendor, per-tenant B2/C-side, unlinkability                                    | architecture, security, backend   | accepted |
| [ADR-026](ADR-026-recording-key-hierarchy.md)     | Recording key hierarchy — CRK, SRK, recDEK, DHKE, cross-device portability                                          | security, crypto, architecture    | accepted |
| [ADR-027](ADR-027-b1-admin-surface-separation.md) | B1 admin web surface separation — operator acts in `apps/admin`, participation on main web                          | architecture, security, frontend  | draft    |

Note (ADR-002 file): present as `ADR-002-temporal-workflows.md`; no missing-file gap.
