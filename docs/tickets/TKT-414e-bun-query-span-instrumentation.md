<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-414e — Bun SQL query duration spans (lettered child of TKT-414)

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, security, dx
- **Status:** draft
- **Responsible agent:** backend-dev (implementer accountable after dispatch)
- **Agents (lifecycle):** Supervisor — author/cutter and index row; architect — ADR-006a span-allowlist amendment author (pending); backend-dev (implementer, pending); backend-testing (tests, pending); backend-qa / devops-qa (QA gates, pending); backend-lead (closer, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`

## Goal

Core's Bun SQL executions produce **Tempo spans with duration**, so query timing is visible alongside traces — without ever putting SQL text, bind parameters, tenant identifiers or PII into a span. The existing stage-boundary spans and OTLP log export are unchanged.

## Requirements

- **R1 — Observation only.** Instrumentation must use Bun's `QueryHook` observation seam; no query rewrite, re-scoping, `search_path` mutation, or change to SQL execution. `models/doc.go:31` and `tenant.go:556` pin that hooks can only observe. Supersedes: none.
- **R2 — Closed span attributes.** The new span kind may carry only: span name `db.query`, coarse operation class (`select`/`insert`/`update`/`delete`/`other`), outcome (`ok`/`error`), and duration (span intrinsic). No SQL text, normalized SQL, bind values, table names derived from tenant ids, schema names, `kid`, claims, tokens, emails, UUIDs or other PII. `otel.go:13,31` bans raw query text and query content from spans. Supersedes: none.
- **R3 — ADR-006a gate.** ADR-006a is accepted and its span allowlist in `observability/otel.go` is deliberately tiny (stage-boundary spans only). Adding a `db.query` span kind and attributes requires an architect-authored, user-accepted by-addition amendment before implementation; this ticket does not edit the ADR. Supersedes: none (no ADR text changed by this ticket).
- **R4 — Fail-closed telemetry.** A nil/unavailable tracer or hook must not change query behavior; instrumentation errors are swallowed to a diagnostic that contains no SQL and no PII. No production data path may depend on tracing. Supersedes: none.
- **R5 — Volume control.** Spans must be bounded (sampling or a slow-query threshold) so a busy Core cannot flood Tempo; the chosen bound and removal trigger are pinned in the ADR amendment and `## Implementation details`. Supersedes: none.
- **R6 — Hermetic proof.** Tests use an in-memory/fake span exporter; no live DB, Tempo, or OTel endpoint is required for the suite. Live verification is user-run. Supersedes: none.

## Background / context

The user asked how long Core's SQL queries run. Today the repo has no `pg_stat_statements`, no `otelsql`/`otelpgx`, and no slow-query logging; `observability/otel.go` allows only stage-boundary spans with `kid` + scope labels and explicitly bans raw query text and query content. Bun exposes a `QueryHook` seam (`models/doc.go:31`, `tenant.go:556`, used at `server/journey_grpc.go:311`) that observes every exec path (`DB`/`Conn`/`Tx` × `Exec`/`Query`/`QueryRow`) but cannot rewrite SQL — the right place to start a timer. TKT-414's family owns Core→OTLP telemetry (414a logs, 414b Collector, 414c Loki readiness, 414d Grafana SQL panels); this child adds query-duration spans to the same Tempo backend.

## Scope

- In scope: an observation-only Bun query hook, a closed `db.query` span kind behind the existing OTel provider, bounded emission, hermetic tests, the ADR-006a amendment request, this ticket/index/session record.
- Out of scope / non-goals: SQL text or parameter capture, tenant schema names, any change to query execution or tenant scoping, Mimir metrics histograms, `pg_stat_statements`, Grafana panels, deployed-cluster changes, changes to TKT-401/409/414a log content.
- Interface boundaries: ADR-006a owns the span allowlist and topology (R3 gate); `internal/models` owns the Bun hook contract (consumed, not modified structurally); `internal/observability` owns OTel setup (extended by addition only); TKT-414d owns the Grafana Postgres datasource (untouched); Tempo owns span storage (unchanged).

## Implementation details

- Add a `QueryHook` implementation in `apps/core/internal/observability/` (or a sibling package) that records start/end around `BeforeQuery`/`AfterQuery`; compose it with the existing `queryHook{}` at `WithQueryHook` call sites without removing or altering the existing hook.
- Span name `db.query`; attributes limited to a coarse operation class and outcome (one closed token each); duration from the span's own start/end — never from SQL text.
- Operation class derived from the hook's observable metadata, not from parsing SQL text; if the hook cannot classify safely, emit `other` rather than parsing the query.
- Bound emission with a single named seam (threshold or sampler) that is configurable in dev/test and fail-closed in production until the ADR amendment is accepted; no environment branch sprinkled through query paths.
- Tests: fake span exporter asserting (a) duration recorded, (b) closed attribute set only, (c) no SQL/parameter/PII strings in any span, (d) no behavior change on hook/tracer error. No live venue.

## Prerequisites

- WHAT infra: none for the lane — Go module deps already present (`go.opentelemetry.io/otel`, Bun); hermetic fake exporter.
- WHO provisions it: not applicable.
- STOP LINE: if the ADR-006a amendment is not accepted, stop at pre-flight; do not implement the span kind.

## Plan

1. Pre-flight: two read-only lanes; architect drafts the ADR-006a by-addition span amendment; security reviews R1/R2/R5; user accepts the ADR before dispatch.
2. backend-dev: land the hook and bounded span emission in scoped commits.
3. backend-testing: run the hermetic suite with coverage; backend-qa/devops-qa: static gates + doc-integrity.
4. backend-lead: A-floor code review (seven findings in `## Audit`) and close with SHAs.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Instrument Bun queries with observation-only spans, not SQL text in logs or Grafana SQL panels. | User chose Tempo spans with no SQL text. `QueryHook` observes every exec path without rewriting SQL; `otel.go` bans query content in spans, so timing is the only safe value. | Logging SQL (rejected: TKT-401 R3); `pg_stat_statements` (rejected: DB-side aggregate, not a trace, and a new venue config); Grafana SQL panels (rejected: those query data, not execution time). |
| 2026-11-29 | Cut as TKT-414e and move the Grafana Postgres ticket to TKT-414d. | Both are observability children of TKT-414, matching 414a/b/c; the user asked why 414d was skipped. Parent child map, R2 and AC2 must be widened to five children. | Standalone numeric tickets (rejected: user prefers the 414 family); skipping 414d (rejected by user). |

## Acceptance criteria

- [ ] **AC1 — Hook observes only. (R1)** Pass bar: `grep -Fq 'QueryHook' apps/core/internal/observability/*.go && ! grep -Eq 'event\.Query[[:space:]]*=' apps/core/internal/observability/*.go && echo OK` → exit `0`, output `OK`.
- [ ] **AC2 — Closed span name. (R2)** Pass bar: `grep -Fq 'db.query' apps/core/internal/observability/*.go && echo OK` → exit `0`, output `OK`.
- [ ] **AC3 — No SQL text in source. (R2)** Pass bar: `! grep -Eqi 'SELECT[[:space:]]|INSERT[[:space:]]|UPDATE[[:space:]]|DELETE[[:space:]]' apps/core/internal/observability/<new-hook>.go && echo OK` → exit `0`, output `OK` (the exact filename is pinned in `## Implementation details` at dispatch).
- [ ] **AC4 — Volume bound exists. (R5)** Pass bar: `grep -Fq '<named bound symbol>' apps/core/internal/observability/*.go && echo OK` → exit `0`, output `OK` (symbol pinned in ADR amendment).
- [ ] **AC5 — ADR accepted before dispatch. (R3)** Pass bar: `grep -Eq '^- \*\*Status:\*\* accepted' docs/adr/ADR-006a-otel-collector-at-4317.md && grep -Fq 'db.query' docs/adr/ADR-006a-otel-collector-at-4317.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC6 — Hermetic suite green. (R6)** Pass bar: `(cd apps/core && go test ./internal/observability/... -count=1) > tmp/tkt414e-observability.out 2>&1; RC=$?; test "$RC" -eq 0; grep -q '^ok' tmp/tkt414e-observability.out && echo OK` → exit `0`, output `OK`.
- [ ] **AC7 — Doc integrity + review. (R1-R5)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`; `## Audit` carries a backend-lead `grade A`/`A+` row with seven findings.

## Files touched (TKT-414e)

| File | Date | Commit |
| ---- | ---- | ------ |
| `apps/core/internal/observability/<new-hook>.go` | 2026-11-29 | pending |
| `apps/core/internal/observability/<new-hook>_test.go` | 2026-11-29 | pending |
| `docs/tickets/TKT-414-core-logs-via-otel-collector.md` | 2026-11-29 | pending |
| `docs/tickets/TKT-414e-bun-query-span-instrumentation.md` | 2026-11-29 | pending |
| `docs/tickets/README.md` | 2026-11-29 | pending |
| `docs/sessions/2026-11-29.md` | 2026-11-29 | pending |

## Verification

_To be filled by backend-testing / QA at close._

NO-LIVE-ACTIONS: no live DB, Tempo endpoint, service start or port-forward was executed by any agent on this ticket.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-29 | architect / user | ADR-006a span amendment | To be filled before dispatch |
| 2026-11-29 | backend-testing | Hermetic suite + coverage | To be filled at QA |
| 2026-11-29 | backend-lead | Code review — grade A | To be filled by independent reviewer |
| 2026-11-29 | devops-qa | Doc-integrity gate (final, read-only) | To be filled at close |
| 2026-11-29 | backend-lead | Close verdict + commit SHAs | To be filled at close |

## Risks / open questions

- ADR-006a acceptance is user-only and is a hard blocker.
- Span volume is a resource-limit concern; the bound must be measured in dev before prod exposure.
- `QueryHook` cannot safely classify SQL without parsing text; `other` is the fail-closed class.
