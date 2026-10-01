# ADR index

Tracking for `docs/adr/`. Filename format: `ADR-NNN-<short-topic>.md` (NNN = zero-padded, sequential). New ADRs are written from `TEMPLATE.md`; **Purpose and Audience are required in every ADR** (Audience names each agent that acts on it and is what review routing resolves against). ADRs require review and acceptance before the relevant tickets may start; each ticket must link its ADR and record the acceptance.

Status lifecycle: `draft` (being written) → `reviewed` (passed internal review; awaiting user acceptance) → `accepted` (approved by the user; implementation tickets may start) or `closed` (rejected, or accepted-but-never-implemented/superseded — closing always records the reasoning). `pending` and `in-review` are retired: review is one loop, not two states.

## The review loop (binding, user directive 2026-10-02)

1. **Draft** the ADR. The authoring agent may not be the sole reviewer of its own ADR.
2. **Submit to the reviewing agents the ADR's tags name.** `security` reviews any `security`/`crypto` tag, `architect` reviews structural and `architecture`-tagged decisions, `backend-lead` / `database-lead` / `frontend-lead` / `devops-lead` review their own domains. Each reviewer responds **ACCEPT** or **REQUEST-CHANGES** with concrete items.
3. **Address every requested change immediately and resubmit**, repeating step 2 until the reviewers return ACCEPT. Partial fixes do not count as a pass, and a re-scoped gate does not satisfy a requested item (the F1 shape).
4. **On ACCEPT, promote the ADR to `reviewed`** and record the reviewer verdicts with their date in the ADR.
5. **Then prompt the user for final review and acceptance.** `accepted` is the user's decision alone — no agent may set it, and `reviewed` is never sufficient to start implementation tickets.

Architecture documents (`docs/architecture/`) are **not** ADRs: they are design/spec documents, may hold broad concepts and scope, and carry **no status** and no acceptance gate. An architecture doc authorizes nothing by existing; anything binding on implementation needs an ADR or a ticket.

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
| [ADR-028](ADR-028-rate-limit-counter-dimensions.md) | Rate-limit counter dimensions — amended `Counter` port: L2 caller×target, burst windows, truthful `Retry-After`; L5 withdrawn | security, backend, architecture   | accepted |

Note (ADR-002 file): present as `ADR-002-temporal-workflows.md`; no missing-file gap.
Note (ADR-028, added 2026-10-02): amends ADR-023's rate-limit row additively — see the "Amendment 2026-10-02" section appended at the end of `ADR-023-valkey-service-cache.md`. `accepted` by the user 2026-10-02T04:55:09+08:00 (user-only state per `AGENTS.md`; no agent set it) after `security: ACCEPT` (2026-10-02T04:19:10+08:00) and `backend-lead: ACCEPT` (2026-10-02T04:34:08+08:00). That discharges the ADR gate but does **not** start `docs/tickets/TKT-206b-counter-dimension-port-build.md`: that ticket's own start gate remains the reviewer conditions B2, B4, B5(ii), B6, B7, B8, B3-a plus `TKT-205`'s threshold ratification. See the "Acceptance — appended 2026-10-02" section at the end of `ADR-028-rate-limit-counter-dimensions.md` (`ef6762f`).
