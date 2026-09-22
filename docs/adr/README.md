# ADR index

Tracking for `docs/adr/`. Filename format: `ADR-NNN-<short-topic>.md` (NNN = zero-padded, sequential). ADRs require review and acceptance before the relevant tickets may start; each ticket must link its ADR and record the acceptance.

Status lifecycle: `draft` (being written) → `pending` (submitted, awaiting reviewers) → `in-review` (under review) → `accepted` (approved; implementation tickets may start) or `closed` (rejected, or accepted-but-never-implemented/superseded — closing always records the reasoning).

Tags use the shared area vocabulary (`backend`, `frontend`, `database`, `devops`, `security`, `crypto`, `research`, `process`, `docs`, `dx`, `vision`, `design`; max 3 per ADR, most-specific first) in a `- **Tags:**` header line; the index table mirrors them in a Tags column once ADRs exist.

| ADR     | Title                                                                                                               | Tags                              | Status   |
| ------- | ------------------------------------------------------------------------------------------------------------------- | --------------------------------- | -------- |
| ADR-001 | E2EE scope and key hierarchy (L1–L4, KEK/DEK, OpenBao Transit)                                                      | security, crypto, backend         | accepted |
| ADR-002 | Durable workflow orchestration with Temporal (saga patterns, history privacy)                                       | backend, security                 | accepted |
| ADR-003 | Data layer — Percona Server for PostgreSQL + pg_tde + pgvector + Apache AGE                                         | database, security, backend       | accepted |
| ADR-004 | RBAC and Row-Level Security enforcement model (Keycloak + RLS, `current_tenant` pattern)                            | security, backend, database       | accepted |
| ADR-005 | HTTP and gRPC dual-server runtime (Fiber v3 on :8080, gRPC on :50051)                                               | backend, security                 | accepted |
| ADR-006 | Grafana Labs OSS observability stack (Loki, Tempo, Mimir, Grafana)                                                  | backend, security, devops         | accepted |
| ADR-007 | Booking and scheduling engine (block-based availability, state machine, Temporal sagas)                             | backend, database, workflow       | accepted |
| ADR-008 | Payment provider — Stripe + Paddle (external) + Lightning (self-hosted)                                             | backend, security, database       | accepted |
| ADR-009 | Transactional outbox pattern for atomic DB+NATS event publishing                                                    | backend, database, workflow       | accepted |
| ADR-010 | Object storage — Universal SeaweedFS for all binary/blob data (envelopes, docs, recordings, avatars)                | backend, security, database       | accepted |
| ADR-011 | Tenant Provisioning Journey                                                                                         | —                                 | accepted |
| ADR-012 | Premium Feature Gating (Paywall)                                                                                    | backend, frontend                 | draft    |
| ADR-013 | Document Signing (E-Signature)                                                                                      | backend, security                 | draft    |
| ADR-014 | Resilience Layer with Circuit Breaker and Exponential Backoff                                                       | backend, security                 | accepted |
| ADR-015 | Hexagonal dependency rule for Go core (membership context)                                                          | backend, docs                     | accepted |
| ADR-016 | Delegated authorization for background AI services outside authenticated contexts                                   | backend, security, ai             | draft    |
| ADR-017 | Auth constructions — OPAQUE, JWT profile, passkeys, migration gates                                                 | security, crypto, backend         | draft    |
| ADR-018 | Discovery search pipeline architecture (client-side AI, structured envelope, sequential stages, 5-second threshold) | architecture, docs, backend       | accepted |
| ADR-019 | Server-side semantic retrieval (pgvector ANN, embedding model, index construction)                                  | architecture, backend, security   | accepted |
| ADR-020 | Client-side STT as WASM parser input                                                                                | architecture, frontend, security  | draft    |
| ADR-021 | Encrypted query text transport via ephemeral DHKE                                                                   | architecture, backend, security   | draft    |
| ADR-022 | WebRTC SFU + signaling: mediasoup-rust, coturn, co-located WS, Temporal lifecycle                                   | architecture, backend, security   | draft    |
| ADR-023 | Service-level Valkey caching layer                                                                                  | backend, database, infrastructure | draft    |
| ADR-024 | Audit trail architecture — per-tenant storage with JetStream cross-tenant mirroring                                 | backend, security, architecture   | accepted |
| ADR-025 | Tenant-isolated identity — shared B1/B2 operators, per-tenant C-side, unlinkability                                 | architecture, security, backend   | draft    |
| ADR-026 | Recording key hierarchy — CRK, SRK, recDEK, DHKE, cross-device portability                                          | security, crypto, architecture    | draft    |

Note (ADR-002 file): present as `ADR-002-temporal-workflows.md`; no missing-file gap.
