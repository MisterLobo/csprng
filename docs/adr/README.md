# ADR index

Tracking for `docs/adr/`. Filename format: `ADR-NNN-<short-topic>.md` (NNN = zero-padded, sequential). ADRs require review and acceptance before the relevant tickets may start; each ticket must link its ADR and record the acceptance.

Status lifecycle: `draft` (being written) → `pending` (submitted, awaiting reviewers) → `in-review` (under review) → `accepted` (approved; implementation tickets may start) or `closed` (rejected, or accepted-but-never-implemented/superseded — closing always records the reasoning).

Tags use the shared area vocabulary (`backend`, `frontend`, `database`, `devops`, `security`, `crypto`, `research`, `process`, `docs`, `dx`, `vision`; max 3 per ADR, most-specific first) in a `- **Tags:**` header line; the index table mirrors them in a Tags column once ADRs exist.

| ADR     | Title                                                                                                | Tags                        | Status   |
| ------- | ---------------------------------------------------------------------------------------------------- | --------------------------- | -------- |
| ADR-001 | E2EE scope and key hierarchy (L1–L4, KEK/DEK, OpenBao Transit)                                       | security, crypto, backend   | accepted |
| ADR-002 | Durable workflow orchestration with Temporal (saga patterns, history privacy)                        | backend, security           | accepted |
| ADR-003 | Data layer — Percona Server for PostgreSQL + pg_tde + pgvector + Apache AGE                          | database, security, backend | accepted |
| ADR-004 | RBAC and Row-Level Security enforcement model (Keycloak + RLS, `current_tenant` pattern)             | security, backend, database | accepted |
| ADR-005 | HTTP and gRPC dual-server runtime (Fiber v3 on :8080, gRPC on :50051)                                | backend, security           | accepted |
| ADR-006 | Grafana Labs OSS observability stack (Loki, Tempo, Mimir, Grafana)                                   | backend, security, devops   | accepted |
| ADR-007 | Booking and scheduling engine (block-based availability, state machine, Temporal sagas)              | backend, database, workflow | accepted |
| ADR-008 | Payment provider — Kill Bill (Apache-2.0) + Lightning hybrid (MIT)                                   | backend, security, database | accepted |
| ADR-009 | Transactional outbox pattern for atomic DB+NATS event publishing                                     | backend, database, workflow | accepted |
| ADR-010 | Object storage — Universal SeaweedFS for all binary/blob data (envelopes, docs, recordings, avatars) | backend, security, database | accepted |
