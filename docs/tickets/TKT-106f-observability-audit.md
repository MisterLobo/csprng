<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Observability + audit + encrypted result delivery

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, devops, security
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** architect (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Parent ticket:** TKT-106 (full search pipeline implementation)
- **References:** `docs/architecture/search-pipeline.md` Stage 8, `docs/architecture/tech-stacks.md` (OTel, OpenBao, NATS), `docs/architecture/crypto-layers.md`
- **Resolves per (flag dimension):** [ADR-018a](../adr/ADR-018a-search-enrichment-placement.md) (accepted 2026-10-09, commit `c847e39`)

## Goal

Implement privacy-preserving observability, audit hooks, and encrypted result delivery for the full search pipeline. Every stage logs stage-name + tenant_id + envelope_hash + candidate counts + rubric_version — never raw text, PII, or key bytes. Metrics are bucketed by tenant_id. Results are encrypted under the consumer session key before passing through the gateway boundary.

## Background / context

This work is search pipeline Phase 7 (Stage 8 — Audit & Encrypted Result Delivery) and depends on Phase 5 (TKT-106e rubric ranking, done) plus the OTel/OpenBao/NATS infrastructure. It consumes the privacy-preserving observability contract in `docs/architecture/search-pipeline.md` Stage 8 and §2.4, the OTel/OpenBao/NATS stack choices in `docs/architecture/tech-stacks.md`, the `kid` + scope-labels-only logging rule and session-key (L1) encryption boundary in `docs/architecture/crypto-layers.md`, and the enrichment placement decision in [ADR-018a](../adr/ADR-018a-search-enrichment-placement.md). No new schema is owed (migration-policy §0 — read/query only against the existing `search_audit_log` table); any new column triggers the Go-first chain.

## Scope

- In scope:
  - Per-stage logging: stage name, tenant_id, envelope_hash, candidate_count_in, candidate_count_out, rubric_version, stage duration
  - Never logged: raw NL query, PII-filtered text, key bytes, wrapped DEKs, blind-index keys/values, plaintext PII
  - Vectors hashed in debug logs (kid + scope labels only, per `crypto-layers.md` §4)
  - Metrics bucketed by `tenant_id`; per-stage latency histograms, candidate set size trajectories, fallback invocation counts, filter false-positive rates
  - Metric cardinality constrained by `tenant_id` bucketing (query-hash-only metrics leak query content — banned)
  - OTel spans carry `kid` + scope labels only across all runtime boundaries (N → P → G → R)
  - Audit hooks: stage-boundary records (envelope_hash, stage_name, candidates_in_out, rubric_version, EST_score_components, final_ranked_ids)
  - Audit is best-effort for delivery, mandatory for compliance — failed audit write does not block result
  - Result delivery: G produces final ranked list → N (NestJS gateway) routing boundary → encrypted under consumer session key → client
  - Metadata (candidate count, rank positions) tenant-scoped before encryption
  - No session keys on NATS; service traffic uses mTLS
  - Retention per tenant config and regulation
- Out of scope / non-goals:
  - Log aggregation infrastructure (Loki/Tempo/Mimir/Grafana — already chosen in `tech-stacks.md`)
  - Retention enforcement mechanism (deferred to Audit ADR — TKT-105 deferred #9)
  - Implementation tickets (follow ADR acceptance per gating rule)

## Implementation details

Binding contract for the implementer. Every detail below is fixed by this ticket; nothing is left to implementer discretion.

- **Per-stage log record struct layout** (Go, `apps/core`): `stage_name string`, `tenant_id string`, `envelope_hash string`, `candidate_count_in int`, `candidate_count_out int`, `rubric_version string`, `stage_duration_ms int64`, `kid string`, `scope_labels map[string]string` (or a fixed struct of scope labels). Emitted at every stage boundary (Stages 1–8). No raw NL query, PII-filtered text, key bytes, wrapped DEKs, blind-index keys/values, or plaintext PII fields are ever added to this struct.
- **OTel span attribute allow-list:** `kid` + scope labels only. Banned from all span-setting code: key bytes, wrapped DEKs, blind-index values, plaintext PII, raw NL query, PII-filtered text. Cross-runtime (N → P → G) spans carry only this allow-list.
- **Metric key scheme:** bucketed by `tenant_id` as the primary dimension. Metric names: (a) per-stage latency histograms; (b) candidate set size trajectories; (c) fallback invocation counts with required dimensions `tenant_id` (bucket), `graph_fallback` (bool flag), `rubric_version` (string); `envelope_hash` allowed as an optional dimension. No `query_hash`-only keys (a query-hash-only key leaks query content into observability).
- **Audit record fields:** `envelope_hash`, `stage_name`, `candidates_in_out` (in/out counts), `rubric_version`, `EST_score_components`, `final_ranked_ids`. Best-effort for delivery (failed write does not block the response), mandatory for compliance. Retention per tenant config and regulation.
- **Encryption boundary:** G produces the final ranked list → passes through N (NestJS gateway) as the routing boundary → result encrypted under the consumer session key (L1 client-side E2EE, per `crypto-layers.md` §3 L1) → client. The gateway routes but never sees plaintext content. Metadata (candidate count, rank positions) is tenant-scoped before encryption.
- **NATS subject list:** no session keys on NATS; service traffic uses mTLS. Subjects carry only non-secret routing/audit payloads; session key material never appears on any subject.
- **Cache key:** `(tenant_id, envelope_hash, rubric_version)` — never `query_hash` alone. A query-hash-only cache key would allow cross-tenant bleed and leak query content.
- **Consumed interfaces — boundary (which half this ticket drives vs owning system):**
  - `AuditLogger` (`apps/core/internal/audit/logger.go`): this ticket drives the call sites at every stage boundary and the record shape; the logger implementation, persistence, and retention enforcement belong to TKT-126 (audit trail) and the future Audit ADR.
  - `SearchAuditLog` model (`apps/core/internal/models/provider_embeddings.go:90`): this ticket drives read/query usage for audit verification and the `graph_fallback`/`rubric_version` columns reference; the stored-column DDL is owned by the TKT-106d rescope commit (TKT-106d AC5/AC6), referenced not duplicated here.
  - OTel provider (`tech-stacks.md`): this ticket drives span/metric emission with the allow-list above; collector/exporter wiring belongs to the infra/observability setup.
  - NATS client (`tech-stacks.md`): this ticket drives subject naming and the no-session-keys rule; client/mTLS wiring belongs to the infra setup.
  - Gateway route (NestJS, `tech-stacks.md`): this ticket drives the routing boundary contract and encryption-before-N rule; the route implementation belongs to the gateway slice (TKT-106o and gateway tickets).
  - Crypto session-key infra (L1, `crypto-layers.md` §3 L1): this ticket consumes it (encrypt result under consumer session key); derivation/rotation/revocation belong to the crypto-layers L1 work (TKT-125 family) and are not redefined here.
- **Schema:** no new schema is owed (migration-policy §0 — read/query only against the existing `search_audit_log` table). Any new column triggers the Go-first chain (model → register in `PublicModels()`/`TenantModels()` → `migrate diff` SQL → model + SQL in the same commit).

## Architecture

**Observability stack:** OTel collector + Loki/Tempo/Mimir/Grafana (all self-hosted, Apache-2.0). Spans carry `kid` + scope labels only. No key bytes, wrapped DEKs, blind-index values, or plaintext PII in logs/metrics/traces/spans.

**Audit:** Stage-boundary audit records. Best-effort for delivery (failed write does not block response), mandatory for compliance. Retention per tenant config and regulation.

**Encryption:** Result encrypted under consumer session key before passing through the N gateway routing boundary. The gateway routes but never sees plaintext content. Session keys are endpoint-held (L1 client-side E2EE, per `crypto-layers.md`); no standing decryption right; no break-glass.

**Cache keys:** `(tenant_id, envelope_hash, rubric_version)` — never `query_hash` alone. A query-hash-only metric key would leak query content into observability.

## Prerequisites

- **Sanctioned DB venue:** scratch Postgres at `localhost:15432` (`csprngtest_app`/`csprngtest`), disposable `emptyDir`; OTel collector endpoint; gateway (N) routing boundary; mTLS infra between services. **Owner:** devops lane provisions OTel collector + gateway + mTLS (not this ticket's implementer). **Stop line:** if any of 15432/OTel collector/gateway/mTLS is unreachable, record the missing path in the ticket and stop — never improvise access, never touch the durable 5432 cluster as fallback.

## Plan

1. Implement per-stage log record struct + OTel span/metric emission per `## Implementation details`.
2. Wire audit record writes at every stage boundary (best-effort, non-blocking).
3. Implement encrypted result delivery through the N gateway routing boundary under the consumer session key.
4. Enforce cache keys `(tenant_id, envelope_hash, rubric_version)` and tenant-bucketed metrics.
5. QA gate (owner: testing + QA agents): run the ticket's scoped Go suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-09 | Bind `graph_fallback` flag + `rubric_version` as required dimensions of the fallback-count AC per [ADR-018a](../adr/ADR-018a-search-enrichment-placement.md) acceptance (commit `c847e39`) + product CONTRACT-REQUIRED verdict | Per-search reconstructibility needs the dimension: metrics without it cannot answer disputed searches (which ranked set was degraded); tenant-bucketed counts + `envelope_hash` + `rubric_version` + flag, no query text | Stored-column DDL owned by the TKT-106d rescope commit ([TKT-106d](./TKT-106d-graph-relation-enrichment.md) AC5 flag-in-metadata, AC6 audit DDL), referenced not duplicated here; no new audit machinery on the 106f side |
| 2026-10-17 | Pre-flight pass-1→pass-2 fixes (F1–F15) applied; ticket promoted draft→open | Review lanes identified structural/contract gaps (missing sections, wrong stage ref, non-runnable ACs); fixes make ACs mechanically checkable and bind the implementation contract | Leaving as draft would block dispatch; rewriting existing rows rejected (append-only) |

## Acceptance criteria

- [ ] AC1 OTel spans carry `kid` + scope labels only across all runtime boundaries (N → P → G → R): pass bar — `rg` over implementer-created Go files for span attribute-setting calls; expected zero hits for banned attributes (key bytes, wrapped DEKs, blind-index values, plaintext PII, raw NL query, PII-filtered text). Command: `rg -n 'SetAttribute|span\\.SetAttributes' apps/core --type go` scoped to new files; banned-attr grep returns exit 1 (no matches).
- [ ] AC2 No raw NL query or PII in logs/metrics/traces/spans: pass bar — `rg` over implementer-created Go code files (exclude `*_test.go` doc comments by scoping to `.go` non-test files) for raw query/PII in log calls; expected zero hits. Command: `rg -n 'log\\.(Info|Debug|Warn|Error).*[Qq]uery|[Pp]ii' apps/core/internal --type go` → exit 1 (no matches) on non-test files.
- [ ] AC3 Metrics bucketed by `tenant_id`; no `query_hash`-only keys: pass bar — `rg` over implementer-created files for metric key construction; expected `tenant_id` present in every metric key, no `query_hash`-only keys. Command: `rg -n 'MetricKey|metricKey|tenant_id' apps/core --type go` → every construction site includes `tenant_id`; `rg -n 'query_hash'` scoped to metric code → exit 1.
- [ ] AC4 Vectors hashed in debug logs (kid + scope labels only): pass bar — `rg` over implementer-created files for debug log of vectors; expected `kid` + scope labels only, no raw vector bytes. Command: `rg -n 'Debug.*[Vv]ector|vector.*[Dd]ebug' apps/core --type go` → no raw vector bytes in log calls.
- [ ] AC5 Audit records complete; failed audit write does not block result: pass bar — `go test ./internal/audit/... ./internal/search/... -run Audit` exits 0; test asserts (a) record contains envelope_hash, stage_name, candidates_in_out, rubric_version, EST_score_components, final_ranked_ids, and (b) a forced audit-write failure still returns the result with a logged warning.
- [ ] AC6 Result encrypted under consumer session key before passing through gateway boundary: pass bar — `go test ./internal/search/... -run Encrypt` exits 0; test asserts ciphertext leaves G and gateway receives only ciphertext (no plaintext fields).
- [ ] AC7 No session keys on NATS; service traffic uses mTLS: pass bar — `rg` over implementer-created files for session key material on NATS subjects; expected zero hits. Command: `rg -n 'NATS.*[Ss]ession[Kk]ey|[Ss]ession[Kk]ey.*NATS' apps/core --type go` → exit 1.
- [ ] AC8 mTLS: config/infra verification bar — NATS client config sets `tls`/mTLS certs; pass bar: `grep -R "tls" <infra config>` shows mTLS enabled for service traffic; exit 0.
- [ ] AC9 Cache keys use `(tenant_id, envelope_hash, rubric_version)` — never `query_hash` alone: pass bar — `rg` over implementer-created files for cache key construction; expected `(tenant_id, envelope_hash, rubric_version)`. Command: `rg -n 'CacheKey|cacheKey|envelope_hash' apps/core --type go` → construction sites include all three components.
- [ ] AC10a Fallback-count dimensions recorded (tenant-bucketed + `graph_fallback` flag + `rubric_version`): pass bar — `rg` over implementer-created files for fallback metric emission; expected all three dimensions present.
- [ ] AC10b Stored columns exist (reference, not duplicate): pass bar — `grep`/`rg` confirms `graph_fallback` and `rubric_version` columns present in `provider_embeddings.go` model and the TKT-106d migration SQL; no new DDL added by this ticket.
- [ ] AC10c Runnable query bar against `tenant_template.search_audit_log` with seeded data: pass bar — query `SELECT graph_fallback, rubric_version, count(*) FROM tenant_template.search_audit_log GROUP BY graph_fallback, rubric_version` returns ≥1 row per flag value (0 and 1) on seeded data; exit 0.
- [ ] AC11 Cross-references resolve: pass bar — `grep`/`ls` bars for each referenced file/section: `ls docs/architecture/search-pipeline.md docs/architecture/crypto-layers.md docs/architecture/tech-stacks.md` exits 0; `grep -n "Stage 8" docs/architecture/search-pipeline.md` exits 0; `grep -n "§4\\|§5" docs/architecture/crypto-layers.md` exits 0.
- [ ] AC12 `go test ./...` and `go vet ./...` clean for touched Go packages; prettier clean on touched `.md` files. (Go + infra only; cargo/npx jest only if R/gateway code is touched.) Pass bar: `go test ./...` exit 0; `go vet ./...` exit 0; `npx prettier --check docs/tickets/TKT-106f-observability-audit.md` exit 0.
- [ ] AC13 Retention per tenant config and regulation (policy stated; enforcement deferred to Audit ADR): pass bar — doc check: `grep -n "Retention" docs/tickets/TKT-106f-observability-audit.md` exits 0.

## Verification

- `grep` for raw NL query in logs/metrics/traces — zero occurrences
- `grep` for `query_hash`-only metric keys — zero occurrences
- `grep` for key bytes in logs — zero occurrences
- `grep` for session keys on NATS subjects — zero occurrences
- Cache key strategy grep — `(tenant_id, envelope_hash, rubric_version)` present
- `go test ./...` + `go vet ./...` — clean (Go + infra only; cargo/npx jest only if R/gateway code touched)
- Prettier clean on all touched `.md` files

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- **Audit retention enforcement** is deferred to a future Audit ADR (TKT-105 deferred #9) — policy stated here, mechanism not yet implemented
- **Envelope_hash computation** — the hash must be deterministic per-stage and privacy-preserving (no raw text input). The exact construction is an ADR decision
- **Tenant-scoped metric sampling** — sampling must preserve tenant distribution; the sampling strategy is an ADR decision
- **Encrypted result delivery** — the session key lifecycle (derivation, rotation, revocation) is governed by `crypto-layers.md` L1; this ticket consumes that infrastructure without redefining it
- **TKT-106d handoff (owner: TKT-106d closer / backend-lead):** stored columns `graph_fallback` and `rubric_version` DDL is owned by the TKT-106d rescope commit (TKT-106d AC5 flag-in-metadata, AC6 audit DDL). This ticket references those columns and does not duplicate the DDL; any new column here triggers the Go-first chain.
- **Workspace is dirty with other slices' work; stage only owned files.**
