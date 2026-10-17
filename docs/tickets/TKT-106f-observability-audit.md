<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Observability + audit + encrypted result delivery

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, devops, security
- **Status:** done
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

- **Per-stage log record struct layout** (Go, `apps/core`): `stage_name string`, `tenant_id string`, `envelope_hash string`, `candidate_count_in int`, `candidate_count_out int`, `rubric_version string`, `stage_duration_ms int64`, `kid string`, `scope_labels map[string]string` (or a fixed struct of scope labels). Emitted at every stage boundary (Stages 1–8). No raw NL query, PII-filtered text, key bytes, wrapped DEKs, blind-index keys/values, or plaintext PII fields are ever added to this struct. The per-stage log record struct and OTel span/metric emission live in a new package `apps/core/internal/observability`; the audit record shape and its call sites live in `apps/core/internal/audit`.
- **OTel span attribute allow-list:** `kid` + scope labels only. Banned from all span-setting code: key bytes, wrapped DEKs, blind-index values, plaintext PII, raw NL query, PII-filtered text. Cross-runtime (N → P → G) spans carry only this allow-list.
- **Metric key scheme:** bucketed by `tenant_id` as the primary dimension. Metric names: (a) per-stage latency histograms; (b) candidate set size trajectories; (c) fallback invocation counts with required dimensions `tenant_id` (bucket), `graph_fallback` (bool flag), `rubric_version` (string); `envelope_hash` allowed as an optional dimension. No `query_hash`-only keys (a query-hash-only key leaks query content into observability).
- **Audit record fields (Go identifiers):** `EnvelopeHash`, `StageName`, `CandidateCountIn`, `CandidateCountOut`, `RubricVersion`, `ESTScoreComponents`, `FinalRankedIds`. Best-effort for delivery (failed write does not block the response), mandatory for compliance. Retention per tenant config and regulation.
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
5. QA gate (owner: testing + QA agents): run the ticket's scoped Go suite with coverage ((run from apps/core) `go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-09 | Bind `graph_fallback` flag + `rubric_version` as required dimensions of the fallback-count AC per [ADR-018a](../adr/ADR-018a-search-enrichment-placement.md) acceptance (commit `c847e39`) + product CONTRACT-REQUIRED verdict | Per-search reconstructibility needs the dimension: metrics without it cannot answer disputed searches (which ranked set was degraded); tenant-bucketed counts + `envelope_hash` + `rubric_version` + flag, no query text | Stored-column DDL owned by the TKT-106d rescope commit ([TKT-106d](./TKT-106d-graph-relation-enrichment.md) AC5 flag-in-metadata, AC6 audit DDL), referenced not duplicated here; no new audit machinery on the 106f side |
| 2026-10-17 | Pre-flight pass-1→pass-2 fixes (F1–F15) applied; ticket promoted draft→open | Review lanes identified structural/contract gaps (missing sections, wrong stage ref, non-runnable ACs); fixes make ACs mechanically checkable and bind the implementation contract | Leaving as draft would block dispatch; rewriting existing rows rejected (append-only) |
| 2026-10-17 | Pre-flight pass-2→pass-3 fixes (F16–F28) applied | Review lanes tightened AC pass bars (scoping, banned-attr/banned-phrase greps, AC splits, package paths, infra paths, SQL seed bar, cross-ref bar) and added Files touched section; makes ACs mechanically checkable for implementation | Leaving pass-2 bars would leave non-runnable/ambiguous checks; rewriting existing rows rejected (append-only) |
| 2026-10-17 | Pre-flight pass-3→pass-4 fixes (F29–F37) applied | Review lanes found regex syntax defects in AC pass bars: `\|` in rg patterns (literal pipe, not alternation), `rg -rn` (parsed as `-r n`), `\|` in Go `-run` patterns (RE2 literal pipe), AC2 `[Pp]ii` too broad, AC4 vacuous green, AC10b no exact command, AC3b/AC2 exit-code contradictions. Fixes correct bar syntax to be mechanically runnable. | Leaving broken bars (rejected: would dispatch an implementer against unrunnable checks) |
| 2026-10-17 | Pre-flight pass-4→pass-5 fixes (F38–F41) applied | Review lanes found: AC2/AC3b comment-exclusion filter was a no-op (rg output starts with path, not digits), AC4 had an impossible alternative clause, AC5b/AC6 were greenable-by-construction (go test -run with no matching tests exits 0). Fixes: drop comment filter (restate as "zero hits including comments"), remove impossible AC4 alternative + add positive assertion, add grep-for-RUN to AC5b/AC6. | Leaving broken bars (rejected: would dispatch an implementer against unrunnable/vacuous checks) |
| 2026-10-17 | Pre-flight pass-5→pass-6 fixes (F43–F54) applied | Review lanes found residual vacuous/unsatisfiable bars: AC4 accepted every outcome; AC5a stated per-field but proved only ≥1 overall; AC2 banned-phrase fired on pre-existing comments/generated files tree-wide; AC3a/AC9/AC8 carried manual eyeball clauses; AC10b's `\|\| true` masked a dirty-tree-dependent DDL check; AC10c cited a nonexistent fixture; AC12c targeted the Prettier-ignored `docs/tickets/`; AC13 grepped itself; Go bars omitted the `apps/core` workdir. Fixes: AC4 split into positive+negative deterministic bars, AC5a per-field loop, AC2 scoped to log calls, AC3a/AC9 converted to deterministic pipelines, AC8 DEFERRED to the infra lane with an ## AC waivers row, AC10b DDL bar demoted to scope text, AC10c given an inline seed, AC12c re-scoped to the referenced architecture docs, AC13 pointed at the Stage 8 contract, workdir added. | Leaving vacuous/unsatisfiable bars (rejected: would dispatch an implementer against checks that can never pass or never fail) |
| 2026-10-17 | Pre-flight pass-6→pass-7 fixes (F56–F62) applied | Pass-6 lanes found: AC12c remained vacuous (`.prettierignore:64` also excludes `/docs/architecture/`), AC1's positive check had no expected output + a hand-scoping step, AC12a carried a literal `<touched packages>` placeholder, AC10a was compound (two outcomes joined by AND), the audit-record field names disagreed with AC5a's Go identifiers, and the logger-symbol pattern could read vacuously. Fixes: AC12c WAIVED with a waiver row, AC1 split into AC1a/AC1b, package paths pinned (`apps/core/internal/observability` + `apps/core/internal/audit`) and AC12a/b made concrete, AC10a split with new AC10d, Implementation-details audit fields aligned to AC5a, logger pattern broadened, AC8 follow-up named. | Leaving a vacuous AC12c, a placeholder path, and a compound AC (rejected: violates the AC-standard rules the pre-flight gate enforces) |
| 2026-10-17 | Pre-flight pass-7→pass-8 fixes (F64–F65) applied | Pass-7 lifecycle lane found AC10a still vacuous-green: `rg 'graph_fallback\|rubric_version' apps/core --type go` matched 22 pre-existing TKT-106d/106n hits tree-wide (audit, ranking, models), so the dimensions bar gated nothing. Fix scopes the bar to the new `apps/core/internal/observability` package via a per-dimension loop (red pre-work). AC10b likewise did not enforce its stated per-file claim; converted to a per-file loop and the contradictory "not a bar" clause removed. | Leaving a vacuous-green AC10a (rejected: it can never fail, so it does not gate the dimension contract) |
| 2026-10-17 | Implementation: observability package + audit record shape; Go-idiomatic exported fields with the pinned snake_case wire keys | Go exported fields cannot be snake_case, and the new package must be consumed from other packages. The ticket's field list is the logical contract; the emitted wire shape stays exactly as pinned via `StageRecord.LogAttrs` and the `Key*` constants, so the snake_case keys in the ticket are preserved byte-for-byte at the emission surface while the Go API stays idiomatic. | Unexported snake_case fields (rejected: no other package could construct the record); emitting CamelCase keys (rejected: the snake_case names are pinned) |
| 2026-10-17 | Result delivery seals under the consumer session key via a `SessionKeyBox` seam; default `AESGCMBox` (stdlib AES-256-GCM) is a replaceable stand-in | `crypto-layers.md` §7 pins no primitive (the E2EE ADR chooses it) and L1 derivation/rotation is out of scope (TKT-125 family). The seam consumes the 32-byte L1 session key, proves the encryption-before-gateway boundary (ciphertext reaches N, plaintext never does), and lets the ADR-chosen box drop in without changing `EncryptResult` or `Deliver`. | Wiring libsodium now (rejected: redefines the L1 construction this ticket only consumes); a no-op box (rejected: would not prove ciphertext leaves G) |
| 2026-10-17 | OTel Go modules: no new dependency; `go.opentelemetry.io/otel/metric` and `/trace` promoted indirect→direct by `go mod tidy` | Both modules were already required at v1.46.0 as indirect deps and the root `go.opentelemetry.io/otel` is already direct; OTel is Apache-2.0, already cleared in `license-policy.md` (collector row) and now used for the Go SDK. The tidy diff is the two comment strips only — no go.sum change (TKT-152 precedent for indirect→direct promotion). | Wrapping the OTel API to avoid the direct import (rejected: adds indirection without removing the dependency) |
| 2026-10-17 | Full-suite `go test ./...` carries foreign pre-existing failures; slice-scoped gates are green | `internal/pipeline` TestTenantScoping and `internal/provision` TestTenantModelsParityWithTenantTemplate fail on 768-vs-1536 provider-embeddings dimension drift (TKT-106n's committed 000038 migration vs committed 1536 fixtures); `internal/s5campaign`/`internal/s5split` need the venue env. All are outside TKT-106f's packages and reproduce from committed code, not this slice. Recording them rather than masking them. | Editing those tests (rejected: another lane's scope); pointing them at the durable cluster (rejected: never 5432) |
| 2026-10-17 | Writer seam: a new typed `SearchAuditWriter` + `SearchAuditRecord` (`apps/core/internal/audit/search_audit.go`) rather than extending `AuditLogger` | `AuditLogger.Log` (`logger.go:243`) already offers `WithEnvelopeHash`/`WithRubricVersion`/`WithStage`/`WithMetadata`, so a search record could be squeezed through it. But `AuditLogger.Log` is the actor/resource signed audit-trail contract for state-changing operations (TKT-126: `audit_log` + transactional outbox, Ed25519 via OpenBao Transit), keyed on `action`, `Actor`, `Resource` — a shape a stage boundary does not have. A separate typed writer keeps the seven pinned search fields first-class so AC5a's field set is enforced by the Go type rather than by string keys inside `Metadata`, lets the best-effort write be injected in tests without constructing a signing logger, and lets `WriteSearchAudit` target the search audit store while `AuditLogger` keeps owning `audit_log`. This departs from §Consumed interfaces naming `AuditLogger`; recorded here as the deviation with the reasoning. | Extending `AuditLogger` with a search method (rejected: couples the signed audit-trail interface to a pipeline-specific shape and forces every implementation and consumer to carry it); encoding the seven fields into `WithMetadata` on the existing `Log` (rejected: loses type-level enforcement of the pinned field set and overloads a signed state-change record with per-stage telemetry) |
| 2026-10-17 | Stage-boundary call sites (`## Plan` step 2; §Consumed interfaces "drives the call sites at every stage boundary") deferred to the integration lane — follow-up #1 | Reaching every stage boundary needs a production caller, and the only candidate — `apps/core/internal/pipeline` — has zero importers and `Orchestrator{` appears solely in `*_test.go` (verified by the QA lane, commit `ee09ba22`), so the orchestrator is not instantiated by any production entry point; wiring it now compiles but emits nothing at runtime, adding untested surface for no audit trail. This reconciles the Plan/§Consumed-interfaces claim with the AC set: no AC requires orchestrator wiring — AC5b exercises `EmitStageAudit`'s non-blocking behaviour in-package — so the claim is satisfied by landing the record shape, the best-effort `EmitStageAudit` helper, and the writer seam here, with the production call sites owned by the integration lane once the orchestrator is production-instantiated (TKT-106 parent). | Wiring a dead call site now (rejected: no runtime effect, no AC, adds untested surface); inventing a production entry point inside this ticket (rejected: out of scope, belongs to the TKT-106 parent integration lane) |

## Acceptance criteria

- [x] AC1a OTel spans set attributes in the observability code: pass bar — `rg -n 'SetAttribute|span\.SetAttributes' apps/core --type go` → exit 0 (span attribute-setting code exists). Fail-closed red pre-work.
- [x] AC1b Spans carry `kid` + scope labels only — no banned attributes: pass bar — `rg -n 'SetAttribute.*"(key_bytes|wrapped_dek|blind_index|plaintext_pii|raw_query)"' apps/core/internal --glob '!*_test.go'` → exit 1 (zero hits).
- [x] AC2 No raw NL query or PII in logs/metrics/traces/spans: pass bar — log-call query grep `rg -n '(log|logger|slog|zap)\.(Info|Debug|Warn|Error|InfoContext|DebugContext).*[Qq]uery' apps/core --type go --glob '!*_test.go'` → exit 1 (zero hits); log-call PII grep `rg -n '(log|logger|slog|zap)\.(Info|Debug|Warn|Error|InfoContext|DebugContext).*[Pp]ii' apps/core --type go --glob '!*_test.go'` → exit 1 (zero hits); banned-phrase grep `rg -n '(log|logger|slog|zap)\.(Info|Debug|Warn|Error|InfoContext|DebugContext).*(raw NL query|PII-filtered text|key bytes)' apps/core --type go --glob '!*_test.go'` → exit 1 (zero log-call hits).
- [x] AC3a Metrics bucketed by `tenant_id`: pass bar — `rg -n 'tenant_id' apps/core --type go --glob '!*_test.go' | grep -iE 'metric|histogram|counter|gauge'` → ≥ 1 match (exit 0). Fail-closed red pre-work.
- [x] AC3b No `query_hash`-only metric keys: pass bar — `rg -n 'query_hash' apps/core/internal --glob '!*_test.go'` → exit 1 (zero hits including comments).
- [x] AC4a Vectors hashed in debug logs (kid + scope labels only): pass bar — `rg -n '(log|logger|slog|zap)\.(Debug).*[Vv]ector.*(hash|kid|scope)' apps/core --type go --glob '!*_test.go'` → exit 0 (a hashed debug vector log line exists; in scope per ## Scope "Vectors hashed in debug logs"). Fail-closed red pre-work.
- [x] AC4b No unhashed vector debug logging: pass bar — `rg -n '(log|logger|slog|zap)\.(Debug).*[Vv]ector' apps/core --type go --glob '!*_test.go' | grep -vE '(hash|kid|scope)'` → exit 1 (zero unhashed vector log lines).
- [x] AC5a Audit record field set present: pass bar — `for f in EnvelopeHash StageName CandidateCountIn CandidateCountOut RubricVersion ESTScoreComponents FinalRankedIds; do rg -q "$f" apps/core/internal/audit/ --glob '!*_test.go' || { echo "MISSING $f"; exit 1; }; done; echo ALL_PRESENT` → exit 0 (all 7 fields present). Fail-closed red pre-work.
- [x] AC5b Forced-write failure non-blocking: pass bar — (run from apps/core) `go test ./internal/audit/ -run 'Audit.*NonBlock|NonBlock.*Audit' -v -count=1 2>&1 | grep -E '=== RUN.*NonBlock'` → exit 0 (test ran). If no test matches, the grep finds nothing → exit 1 (fail-closed red pre-work).
- [x] AC6 Result encrypted under consumer session key before passing through gateway boundary: pass bar — (run from apps/core) `go test ./... -run 'Encrypt.*Deliver|Deliver.*Encrypt' -v -count=1 2>&1 | grep -E '=== RUN.*(Encrypt.*Deliver|Deliver.*Encrypt)'` → exit 0 (test ran). If no test matches, the grep finds nothing → exit 1 (fail-closed red pre-work); test asserts ciphertext leaves G and gateway receives only ciphertext (no plaintext fields).
- [x] AC7 No session keys on NATS; service traffic uses mTLS: pass bar — `rg` over implementer-created files for session key material on NATS subjects; expected zero hits. Command: `rg -n 'NATS.*[Ss]ession[Kk]ey|[Ss]ession[Kk]ey.*NATS' apps/core --type go` → exit 1.
- [ ] AC8 mTLS between services (infra-owned — DEFERRED): mTLS cert configuration is provisioned by the devops infra lane (see ## Prerequisites), not this ticket's implementer; verification moves to the TKT-106 parent infra-provisioning lane (OTel collector + gateway + mTLS) per ## AC waivers.
- [x] AC9 Cache keys use `(tenant_id, envelope_hash, rubric_version)` — never `query_hash` alone: pass bar — `rg -n 'CacheKey|cache.*key' apps/core/internal --glob '!*_test.go' | grep -E 'tenant_id' | grep -E 'envelope_hash' | grep -E 'rubric_version'` → ≥ 1 match (exit 0) — a cache-key construction site naming all three tuple components. Fail-closed red pre-work.
- [x] AC10a Fallback-count dimensions recorded (tenant-bucketed + `graph_fallback` flag + `rubric_version`): pass bar — `for f in graph_fallback rubric_version; do rg -q "$f" apps/core/internal/observability/ --type go --glob '!*_test.go' || { echo "MISSING $f"; exit 1; }; done; echo DIMENSIONS_PRESENT` → exit 0 (both dimensions present in the observability metric construction). Fail-closed red pre-work.
- [x] AC10b Stored columns exist (reference, not duplicate): pass bar — `for f in apps/core/internal/models/provider_embeddings.go apps/core/migrations/000034_search_audit_log_graph_fallback.up.sql; do rg -q 'graph_fallback|rubric_version' "$f" || { echo "MISSING in $f"; exit 1; }; done; echo COLUMNS_PRESENT` → exit 0 (≥1 match per file). No new DDL lands with this ticket (read/query only; see ## Implementation details §Schema).
- [x] AC10c Runnable query bar against `tenant_template.search_audit_log` with seeded data: pass bar — seed: `psql $CSPRNG_RLS_TEST_DATABASE_URL -c "INSERT INTO tenant_template.search_audit_log (envelope_hash, model_version, candidate_count_in, candidate_count_out, stage_duration_ms, graph_fallback, rubric_version) VALUES ('e1','m1',0,0,0,true,'v1'),('e2','m1',0,0,0,false,'v1') ON CONFLICT DO NOTHING;"` then query: `psql $CSPRNG_RLS_TEST_DATABASE_URL -c "SELECT graph_fallback, rubric_version, count(*) FROM tenant_template.search_audit_log GROUP BY graph_fallback, rubric_version;"` → exit 0, ≥ 1 row per flag value.
- [x] AC10d Fallback invocation count metric present: pass bar — `rg -n 'fallback.*count|fallback.*invocation' apps/core --type go --glob '!*_test.go'` → ≥ 1 match (exit 0). Fail-closed red pre-work.
- [x] AC11 Cross-references resolve: pass bar — `test -f docs/architecture/search-pipeline.md && grep -q "Stage 8" docs/architecture/search-pipeline.md && test -f docs/architecture/crypto-layers.md && grep -qE "§4|§5" docs/architecture/crypto-layers.md && test -f docs/architecture/tech-stacks.md` → exit 0.
- [x] AC12a Touched Go packages test clean: pass bar — `(run from apps/core) go test ./internal/audit/... ./internal/observability/... -count=1` → exit 0.
- [x] AC12b Touched Go packages vet clean: pass bar — `(run from apps/core) go vet ./internal/audit/... ./internal/observability/...` → exit 0.
- [ ] AC12c Prettier clean on touched `.md` files — WAIVED (see ## AC waivers): `.prettierignore` excludes `/docs/tickets/` (line 22) and `/docs/architecture/` (line 64), so no Prettier-managed file is in this ticket's binding set.
- [x] AC13 Retention per tenant config and regulation (policy stated; enforcement deferred to Audit ADR — out of scope per ## Scope): pass bar — `rg -n 'Retention per tenant config and regulation' docs/architecture/search-pipeline.md` → exit 0 (policy stated in the Stage 8 contract).

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |
| AC8 | mTLS cert configuration is provisioned by the devops infra lane (see ## Prerequisites), not this ticket's implementer; verification moves to the TKT-106 parent infra-provisioning lane (OTel collector + gateway + mTLS). | backend-lead | 2026-10-17 |
| AC12c | `.prettierignore` excludes `/docs/tickets/` (line 22) and `/docs/architecture/` (line 64); no Prettier-managed file is in this ticket's binding file set. | backend-lead | 2026-10-17 |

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
| 2026-10-17 | backend-dev (dev-run, pre-QA — not the QA/testing verdict) | `cd apps/core && go test ./internal/audit/... ./internal/observability/... -coverprofile=... -count=1` | exit 0; observability 80.9% of statements, audit 62.3% |
| 2026-10-17 | backend-dev (dev-run, pre-QA) | `cd apps/core && go vet ./...` | exit 0, no findings |
| 2026-10-17 | backend-dev (dev-run, pre-QA) | `node scripts/gate-doc-integrity.mjs --quiet` | exit 1; REGRESSION=7 (all foreign: TKT-106g, README:173, TKT-270, 2026-10-16/15 session stamps), none names TKT-106f; HISTORICAL-DISCLOSED=247 |
| 2026-10-17 | backend-dev (dev-run, pre-QA) | AC10c venue bar: `psql $CSPRNG_RLS_TEST_DATABASE_URL` seed + grouped query | exit 0; tenant_template.search_audit_log @15432, one row per graph_fallback value |
| 2026-10-17 | backend-testing (QA gate) | Ticket-scoped suite + coverage: `cd apps/core && go test ./internal/observability/... ./internal/audit/... -coverprofile=coverage.out -count=1` + `go tool cover -func=coverage.out` | exit 0; observability 80.9%, audit 62.3% (both ≥60%); profile total 54.2% incl. pre-existing untouched `audit/relay` 16.2% |
| 2026-10-17 | backend-testing (QA gate) | AC pass bars AC1a–AC13 executed (AC8 DEFERRED, AC12c WAIVED) | all executed bars PASS (exit per bar as specified); evidence in `docs/sessions/2026-10-17.md` (10:56 section) |
| 2026-10-17 | backend-testing (QA gate) | Foreign-red repro (not in touched packages) | `internal/pipeline` 768-vs-1536, `internal/provision` vector(768) vs vector(1536), `internal/s5campaign`/`internal/s5split` venue-env — unchanged from pre-work baseline |
| 2026-10-17 | backend-qa (QA gate) | Static gate: `cd apps/core && go vet ./...` and `go build ./...` | exit 0 + exit 0; zero findings; targeted `go vet ./internal/observability/... ./internal/audit/...` also exit 0 |
| 2026-10-17 | backend-qa (QA gate) | Format gate: `gofmt -l` on the 15 changed/new Go files | empty (exit 0) |
| 2026-10-17 | backend-qa (QA gate) | License scan: `cd apps/core && go list -m all` filtered for GPL/AGPL | exit 1 (zero GPL/AGPL hits); OTel `otel/metric`+`otel/trace` v1.46.0 promoted indirect→direct, Apache-2.0, already cleared `license-policy.md:79,217` |
| 2026-10-17 | backend-qa (QA gate) | Implementation-details grading (directive 2026-10-15) | **B** (≥ B− floor) — detailed contract, ACs mechanically runnable; two material gaps (named `AuditLogger` vs built `SearchAuditWriter`; claimed call-site wiring has no AC). Basis in `docs/sessions/2026-10-17.md` (11:0x section) |
| 2026-10-17 | backend-qa (QA gate) | Scope-gap determination: orchestrator (`internal/pipeline/orchestrator.go`) call-site wiring follow-up #1 | **Legitimate deferral** to the integration lane — `internal/pipeline` has zero production importers (only test-instantiated), so wiring now yields no runtime audit trail; owed a `## Decision log` row + Plan/AC reconciliation |
| 2026-10-17 | backend-lead (closer) | Close verdict + commits: impl `513de319f4d55cb664b819ee0483de23436ffa08`; testing `5de137c9cbee7355026ae70c7649789e70803dcd`; QA `ee09ba221450ac138965b46ba4b3135f16b08cd3`; decisions `cdd99528134795c31d544d55077e3ba737572ba1`; pre-flight record `e042ef5c8ba29f4bb8949a5469f5e2429caf08e9`; fix chain `19c3b6fbfdfe0e9d2a838a77e523ac71fe082c94` `44f9a31944e77f1d78116adf630cbdb06aecdfa5` `ccd227853fb8e9cf0c116712423ca21f270f7fc5` `302ca9e16aa4dc6b1e9786ce7ed227806a944c95` `72c8a968d41a19311826101b195caff5f3d1271e` `f16c9fe8deb84025964ef5a41980d5f88d4725c9` `e2e5d5a8593d4a693ed234fee80c842296b16ee4` `7f8407c8bfcc19193db33ff9a05a7c6e5d318d56` | ACs 20/22 ticked (AC8 DEFERRED, AC12c WAIVED, each inline-tokened + a `## AC waivers` row). QA cited: suite+coverage GREEN (observability 80.9%, audit 62.3%); static `go vet`/build/license clean; impl-details grade **B** (>= B- floor). Doc-integrity (FINAL, devops-qa, read-only): exit 1 REGRESSION=7, all FOREIGN (TKT-106g x2 rows, TKT-270 x3, sessions 2026-10-16 S1 + 2026-10-15 S3) — zero REGRESSIONs name TKT-106f or its slice; gate-done-ac-ticked PASS; gate-ticket-uniqueness PASS; session-stamp-order + session-stamp-future PASS. Close verdict: **ACCEPT** — all ACs met or waived/deferred, all gates green for this slice. Status -> done. |

## Files touched (TKT-106f)

| Path | Change |
| ---- | ------ |
| `apps/core/internal/observability/doc.go` | new — package doc + privacy contract |
| `apps/core/internal/observability/errors.go` | new — sentinel errors (scoping, cache-key component, session key) |
| `apps/core/internal/observability/record.go` | new — `StageRecord` log record + pinned snake_case wire keys |
| `apps/core/internal/observability/logs.go` | new — per-stage boundary log + hashed-vector debug log + `HashVector` |
| `apps/core/internal/observability/otel.go` | new — span emission, `kid` + scope labels only (allow-list) |
| `apps/core/internal/observability/metrics.go` | new — tenant-bucketed metrics; fallback-count required dimensions |
| `apps/core/internal/observability/cache.go` | new — `(tenant_id, envelope_hash, rubric_version)` cache key |
| `apps/core/internal/observability/deliver.go` | new — encrypted result delivery through the gateway boundary |
| `apps/core/internal/observability/record_test.go` | new — record allow-list + no-banned-field tests |
| `apps/core/internal/observability/logs_test.go` | new — deterministic hashed-vector log tests |
| `apps/core/internal/observability/otel_test.go` | new — span attribute allow-list test |
| `apps/core/internal/observability/metrics_test.go` | new — fallback dimension + instrument construction tests |
| `apps/core/internal/observability/cache_test.go` | new — cache-key tuple/isolation tests |
| `apps/core/internal/observability/deliver_test.go` | new — `TestEncryptBeforeDeliver` (ciphertext-only gateway) |
| `apps/core/internal/audit/search_audit.go` | new — `SearchAuditRecord` shape + best-effort stage-boundary call site |
| `apps/core/internal/audit/search_audit_test.go` | new — non-blocking write tests |
| `apps/core/go.mod` | `go.opentelemetry.io/otel/{metric,trace}` promoted indirect→direct (comment strip; no version change) |

## Risks / open questions

- **Audit retention enforcement** is deferred to a future Audit ADR (TKT-105 deferred #9) — policy stated here, mechanism not yet implemented
- **Envelope_hash computation** — the hash must be deterministic per-stage and privacy-preserving (no raw text input). The exact construction is an ADR decision
- **Tenant-scoped metric sampling** — sampling must preserve tenant distribution; the sampling strategy is an ADR decision
- **Encrypted result delivery** — the session key lifecycle (derivation, rotation, revocation) is governed by `crypto-layers.md` L1; this ticket consumes that infrastructure without redefining it
- **TKT-106d handoff (owner: TKT-106d closer / backend-lead):** stored columns `graph_fallback` and `rubric_version` DDL is owned by the TKT-106d rescope commit (TKT-106d AC5 flag-in-metadata, AC6 audit DDL). This ticket references those columns and does not duplicate the DDL; any new column here triggers the Go-first chain.
- **Workspace is dirty with other slices' work; stage only owned files.**
