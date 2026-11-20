# Ticket: Document adoptable system architecture design patterns

- **Type:** docs
- **Tags:** architecture, docs
- **Status:** done
- **Responsible agent:** supervisor
- **Created:** 2026-09-13
- **Linked sessions:** `docs/sessions/2026-09-13.md`

## Goal

Update `docs/architecture/design-patterns.md` so it accurately documents which system architecture design patterns are adopted, which are recommended for adoption, and how each maps to this codebase (5 runtimes + shared infra + ADRs).

## Background / context

User opened `apps/signal/src/grpc.rs` and asked to "doc the system architecture design patterns that can be adopted". A living reference already exists (`docs/architecture/design-patterns.md`, v2026-09-07, ~897 lines) cataloguing adopted vs consider-for-future patterns with crossrefs. Since then the system grew: ADR-009 outbox, ADR-014 resilience layer, ADR-015 hexagonal Go core, ADR-016 delegated authorization AI, ADR-017 auth constructions, TKT-028/TKT-053 hexagonal rollout, TKT-054 graceful shutdown, TKT-058 shared proto contracts, TKT-070 OPAUTH layer, plus real gRPC services (`Signal`, `OpaqueAuthService`, health+reflection in signal `grpc.rs`). Related: TKT-005, TKT-007, TKT-024, TKT-028, TKT-053, ADR-001–017.

## Scope

- In scope:
  - Audit `design-patterns.md` against ADR-001–017 + codebase reality (gateway NestJS, core Go hexagonal, signal Rust/Loco gRPC+OPAQUE, ai Python proxy, ops .NET proxy, proto contracts, NATS/Temporal/Valkey/OpenBao/SeaweedFS)
  - Document adopted vs recommended patterns with: what it solves, how it applies here (file/ADR refs), real-world examples with source URLs, adoption recommendation with reasoning
  - Keep readable subsection format (D-style per-pattern sections, not wide tables); refresh executive summary + decision matrix + version stamp
- Out of scope / non-goals:
  - Implementing new patterns in code (separate tickets)
  - Changing ADRs (separate review flow)
  - IaC choices (covered by TKT-074)

## Plan

1. Architect slice: gap audit — design-patterns.md vs ADR-001–017 + TKT-028/053/054/058/070 (research-only)
2. Backend slice: map backend patterns to code (hexagonal, outbox, CQRS/event-sourcing/saga, repository, idempotency, graceful shutdown, dual-server, NATS pub-sub, resilience) with file refs incl. signal grpc.rs (research-only)
3. Research slice: candidate new patterns worth adopting (with source URLs, uncertain tagged `verify`) + stale-link check (research-only)
4. Supervisor synthesizes doc update, updates ticket + session, runs verification (markdown render check, no code changes)

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-09-13 | TKT-075 opened for patterns doc | User asked directly; docs-type with broad scope needs ticket per workflow; living doc `design-patterns.md` exists so update-in-place rather than new file | New standalone patterns file (rejected: duplicates living doc, splits crossrefs) |

### D1 — Backend pattern→code map is the doc's evidence base (2026-09-13, backend-lead, research-only)

What was decided: `design-patterns.md` may only mark a backend pattern ✅ Adopted where a code path exists today; ADR-accepted-but-unimplemented stays 🔶 Planned with the ADR ref, never a file ref.

Reasoning: the audit found three live overclaim risks — outbox (ADR-009 accepted, zero `outbox` hits under `apps/core/internal/`), CQRS/event-sourcing (`docs/architecture/architecture.md` §6 says not adopted; 2026-09-06 session confirms), and signal enrich/query (explicit `// Placeholder` mocks). Grounding each pattern in 1–2 file refs keeps the doc honest and gives the supervisor a checkable list.

Per-pattern mapping (adopted vs partial):

- Hexagonal/Ports-Adapters — adopted (partial rollout): `apps/core/internal/server/checker.go` (HealthChecker port, stdlib-only) + `health.go` (adapters); `server.go` `Deps`/`RunWithDeps` Seam 1 injection; `internal/authz/bun_repo.go` (DTO scan → `mapping.go` domain conversion) + `internal/provision/provisioner.go` (Provisioner port, hermetic steps). Gateway/ai/ops are hexagon-lite proxies owning no domain (`gateway/src/grpc/signal-proxy.service.ts`, `ai/src/signal_proxy.py`, `ops/SignalProxy.cs`).
- Repository — adopted: `BunMembershipRepository` (`bun_repo.go`) + `BunOpaqueRecordRepository` behind `MembershipRepository`/`OpaqueRecordStore` ports; `internal/models/` owns Bun DTOs; in-memory/recording fakes for tests (`membership.go`).
- Idempotency — partial: SQL-side `ON CONFLICT (user_id,tenant_id,role) DO UPDATE` re-grant (`bun_repo.go` AssignRole), `AcceptInvitation` tx (`SELECT … FOR UPDATE` + typed `ErrInvitationAlreadyAccepted`), `idempotency_key TEXT UNIQUE` column (`migrations/000001_init.up.sql`, `models/tenant.go`); no HTTP `Idempotency-Key` enforcement — only draft contract (`internal/journey/contracts_draft.go`).
- Dual-server (HTTP+gRPC) — adopted: core `server.go` (Fiber HTTP + `:50051` gRPC with OTEL + recovery interceptors); signal Loco HTTP (`controllers/health.rs`) + tonic sidecar (`initializers/initialize_grpc_server.rs`, `serve_with_shutdown`); gateway `main.ts` (HTTP + grpc-js `:50052`, fail-fast bind); ai `grpc_server.py` / ops `GrpcServer.cs` mirror the shape.
- Pub-Sub (NATS JetStream) — partial (config + probes only): `async-nats` `jetstream` feature (`signal/Cargo.toml`), `NATS_URL` config (`core/internal/config/config.go`), TCP-dial `NATSChecker` (`health.go`); no publish/subscribe call sites on server paths. Doc must not claim an event data-plane.
- Saga-orchestration (Temporal) — planned/partial: ADR-002 accepted, namespaces referenced (`provisioner.go` `provisionTemporal` is direct HTTP namespace ensure, not Temporal SDK; `contracts_draft.go` describes re-running workflows). Sequential provision steps with per-step idempotency are the current reality, not compensated sagas.
- Outbox — accepted, not implemented: ADR-009 schema/relay design exists; no outbox table writer/relay under `apps/core/internal/`. Mark 🔶 Planned, cite ADR-009 only.
- CQRS / Event-sourcing — not adopted: `architecture.md` §6 + 2026-09-06 session decision (Percona + blind indexes handle reads; outbox is the future foundation). Correct `design-patterns.md` §§6.2–6.3 which currently imply partial adoption.
- Resilience (breaker/bulkhead/retry) — partial: core `internal/resilience/` (`combine.go` `Do` breaker-outer/retry-inner, `backoff`) is real and used retry-only (`resilience.Do(ctx, nil, …)`) in `bun_repo.go` reads; probes deliberately unwrapped (ADR-014). Signal declares `tower-resilience` (circuitbreaker/bulkhead/retry) + `governor` + `backoff` in `Cargo.toml` but no usage in `src/` (comment-only). Gateway/ai/ops use 5s deadlines + uniform `UNAVAILABLE` mapping (`mapProxyError`), no breakers.
- Graceful shutdown — adopted: core TKT-054 ordered drain (`server.go`: `stopping` flag → `/readyz` 503, shared `shutdownCtx` budget, `stopGRPCGracefully` race, tracer→DB→logger order); signal `serve_with_shutdown(..., loco_rs::boot::shutdown_signal())`; gateway `stopGrpcServer.tryShutdown` + `app.close()` on SIGINT/SIGTERM (`main.ts`, `grpc-server.ts`).

### D2 — Signal `grpc.rs` reality check: what the doc must NOT overclaim (2026-09-13, backend-lead, research-only)

What was decided: the patterns doc must label `Signal.Enrich`/`Query` as contract-shape placeholders and credit only the wiring as real.

Reasoning: `apps/signal/src/grpc.rs` says it plainly — `enrich` builds mock `EnrichedEntity` rows (`score: 0.95`, `enriched=true`), `query` synthesizes `result-{i}` with hardcoded `total_count: 100`. What IS real: `health_check` trivial-healthy, `build_grpc_services`/`build_opaque_service` constructors, and the initializer (`initialize_grpc_server.rs`: health-reporter `set_serving` ×3, file-descriptor reflection, `AuthInterceptor` passthrough, `GRPC_PORT` bind). The OPAQUE side (`auth/opaque.rs` + `auth/service.rs`, `MAX_PENDING_LOGINS` backpressure, one-shot logins) is real verifier logic over an ephemeral store (persistent store OPEN per ADR-017). Any doc sentence implying graph enrichment works end-to-end would be false.

### D3 — Recommended `design-patterns.md` edits (2026-09-13, backend-lead, research-only, no implementation)

What was decided: hand the supervisor these bullets as the doc-update worklist (no code changes in this slice).

Reasoning: each bullet fixes a concrete drift found above, so the supervisor can apply them without re-auditing.

- Downgrade Outbox to 🔶 Planned citing ADR-009 only (remove code refs; note relay HA + `Nats-Msg-Id` dedup as future work).
- Correct CQRS to ❌ Not adopted (cite `architecture.md` §6 + 2026-09-06 session); event-sourcing to 🔶 Consider (NATS JetStream as future stream, no replay today).
- Mark NATS pub-sub and Temporal sagas 🔶 Partial/Planned with the exact file reality (probes/config vs no data-plane; sequential idempotent provision vs SDK sagas).
- Record resilience honestly: core breaker+retry adopted on the data path (probes excluded per ADR-014); signal `tower-resilience`/`governor` as declared-not-wired.
- Add per-pattern file refs from D1; add a Signal grievance note from D2 (placeholder vs real wiring).
- Keep D-style subsections; refresh executive summary + decision matrix + version stamp; no wide tables.

### D1: Recommend Adopt for Claim-Check + Valet-Key (SeaweedFS S3, ADR-010)

Reasoning: ADR-010 (accepted 2026-09-06) already splits queryable Percona metadata (`kid`, `object_ref`) from SeaweedFS ciphertext blobs, which is the Claim-Check shape; NATS JetStream penalises large messages, so passing only `object_ref` claim-checks keeps the bus fast and keeps ciphertext/PII out of traces. Valet-Key (S3 pre-signed URLs) fits consented artifacts (recordings/docs) because it is time-bound and scope-restricted, matching the explicit-consent model. Sources: Claim-Check pattern (https://learn.microsoft.com/en-us/azure/architecture/patterns/claim-check), Valet Key pattern (https://learn.microsoft.com/en-us/azure/architecture/patterns/valet-key), ADR-010.

### D2: Recommend Adopt for Strangler Fig for OPAUTH migration (TKT-070)

Reasoning: `apps/signal/src/grpc.rs` already serves `Signal` and `OpaqueAuthService` side-by-side behind `tonic_health`, and TKT-070 is a phased auth migration — the textbook Strangler Fig setup (intercept, route incrementally, retire legacy). Documenting it as Adopt gives the migration a named pattern with facade/routing discipline instead of ad-hoc coexistence. Sources: Strangler Fig (https://learn.microsoft.com/en-us/azure/architecture/patterns/strangler-fig), OPAQUE RFC 9807 (https://datatracker.ietf.org/doc/rfc9807/).

### D3: Recommend Adopt for Rate-Limiting/Throttling + Backpressure and Cache-Aside (Valkey)

Reasoning: multi-tenant B2B2C with opaque tenant IDs needs per-tenant quotas to stop one tenant starving shared pools (PgBouncer, NATS); NATS consumer flow-control plus gateway throttle is the backpressure path. Cache-Aside on Valkey with per-tenant key prefixes fits read-heavy paths, provided invalidation discipline and never caching plaintext PII/key material (traces stay kid-only). Sources: Throttling (https://learn.microsoft.com/en-us/azure/architecture/patterns/throttling), Queue-Based Load Leveling (https://learn.microsoft.com/en-us/azure/architecture/patterns/queue-based-load-leveling), Cache-Aside (https://learn.microsoft.com/en-us/azure/architecture/patterns/cache-aside).

### D4: Recommend Adopt for Sidecar (OTel collector) + Zero-Trust extension; Consider for gRPC health sidecar

Reasoning: ADR-006 already pipelines OTel via a collector (classic Sidecar/Ambassador offload keeping SDKs thin and PII out of spans); in-process `tonic_health` exists in `grpc.rs`, so a separate health sidecar adds little — Consider only. mTLS transport is adopted, but full Zero-Trust (identity-based policy, short-lived certs, verify-every-hop) is not yet documented — Adopt as posture extension. Sources: Sidecar (https://learn.microsoft.com/en-us/azure/architecture/patterns/sidecar), Ambassador (https://learn.microsoft.com/en-us/azure/architecture/patterns/ambassador), OTel Collector (https://opentelemetry.io/docs/collector/), NIST SP 800-207 (https://doi.org/10.6028/NIST.SP.800-207).

### D5: Recommend Consider for BFF-vs-gateway split, External Config Store, Leader Election; Defer for Deployment Stamps and per-tenant Sharding

Reasoning: the NestJS gateway is a single entry point, not per-client BFFs — splitting BFFs now adds coupling without a second client type driving divergence (Gateway Aggregation warns of shared-model coupling: https://learn.microsoft.com/en-us/azure/architecture/patterns/gateway-aggregation; BFF: https://learn.microsoft.com/en-us/azure/architecture/patterns/backends-for-frontends). External Config Store overlaps working SOPS/OpenBao/env (https://learn.microsoft.com/en-us/azure/architecture/patterns/external-configuration-store) — no new operator until runtime-config churn demands it. Leader Election is needed only for singleton jobs (cleanup reconciler in ADR-010); Temporal owns workflows while `pg_try_advisory_lock` covers singletons — no new infra (https://learn.microsoft.com/en-us/azure/architecture/patterns/leader-election). Deployment Stamps (https://learn.microsoft.com/en-us/azure/architecture/patterns/deployment-stamp) and physical Sharding (https://learn.microsoft.com/en-us/azure/architecture/patterns/sharding) are overkill while shared-pool + RLS + schema-per-tenant (ADR-003/004) holds; revisit for regulated verticals or scale pressure.

### D6: Flag dead or suspect external links in design-patterns.md (spot-check, 2026-09-13)

Reasoning: by inspection (malformed URLs need no fetch to flag; rest tagged `verify`): (1) §1.3 Apple iCloud link has literal `(WebGlance/security)` appended — dead by malformation. (2) §1.6 NSA link contains spaces and truncated `FINAL.B PDF` — dead by malformation. (3) §5.2 Envoy transformation path (`extensions/transformation/v3/transformation`) matches no real Envoy API — `verify`/likely dead. (4) §7.1 `grpc.io/blog/grpc-logr/` — no such known post slug — `verify`. (5) §3.3 `aws.amazon.com/premiumsupport/...` ECS path — AWS retired premiumsupport URLs — `verify` (likely redirect). (6) §2.3 `stripe.com/docs/building-a-platform` and `twilio.com/docs/flex` (Flex EOL) — `verify`. (7) §4.4 cites Lambda provisioned-concurrency for fallback — not dead but mismatched relevance, replace.

### D7 — Supervisor synthesis: conflict resolved toward evidence (2026-09-13, supervisor)

What was decided: Outbox is 🔶 Planned (not Adopted) — backend zero-`outbox`-hit evidence beats architect's Adopted label; doc now says "ADR-009 accepted, not implemented". Repository → Adopted (membership scope per `bun_repo.go`); Async Request-Reply → Adopted (Temporal booking reality); BFF corrected to proxy-only gateway per ADR-017/TKT-070; Valet-Key → Adopt (SeaweedFS consented artifacts); Stamps/Sharding → Defer; ADR-016 stays Draft. Dead links fixed (Apple, NSA); `verify`-tagged links left for follow-up link-check. Signal placeholders explicitly warned, not claimed.

Reasoning: hypotheses conflicting with evidence lose — trust code grep over ADR-accepted status for adoption claims; keep doc honest with file refs per pattern so future audits are checkable.

## Acceptance criteria

- [x] `design-patterns.md` executive summary reflects current adopted vs recommended set
- [x] Every adopted pattern maps to codebase file(s) and/or ADR(s)
- [x] Every recommended pattern has reasoning + priority, no bare assertions (source URLs for material claims)
- [x] Decision matrix + version stamp refreshed; no wide unreadable tables introduced

## Verification

- Docs-only: markdown structure check (`grep -c "^### "` sections, link check on touched refs), no `go vet` / test gate
- Evidence: architect gap-audit (ADR-001–017 + TKT-028/053/054/058/070), backend code-map (core/signal/gateway/ai/ops/proto + grpc.rs placeholder warning), research candidates (13 patterns + dead-link spot-check) — all above
- Supervisor (2026-09-13): applied ~12 targeted edits to `docs/architecture/design-patterns.md` (crossrefs, summary, §5.1, §4.6, §6.1, Valet-Key, dead links, new §9.1–9.5, matrix, refs, version `2026-09-13`); structure check in session evidence; no code changes so no commit SHAs (docs ticket)

## Risks / open questions

- Doc drift: code moved faster than ADRs (hexagonal rollout partial, OPAUTH phased)
- Signal `grpc.rs` placeholder handlers (mock enrich/query) vs documented contract reality
