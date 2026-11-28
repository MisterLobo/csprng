<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Core OTLP log exporter to the shared 4317 endpoint

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security, dx
- **Status:** in-progress
- **Responsible agent:** backend-dev (implementer accountable for the next action; ADR-006a accepted at `a7d72081`, pre-flight gate pending)
- **Agents (lifecycle):** Supervisor — author/cutter, index row, round-1 fold; backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending); backend-dev — implementer
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

## Goal

Core emits its structured server log records as OTLP logs to the shared OTEL endpoint already named by `OTEL_EXPORTER_OTLP_ENDPOINT` (`localhost:4317` in native dev, in-cluster Collector service in fullstack). Only zap Info-and-above records are exported through a **separate `zapcore.Core` with a level filter**; DEBUG claim values, tokens, PII and slog observability records stay local. The native-dev file log is unchanged. [ADR-006a](../../docs/adr/ADR-006a-otel-collector-at-4317.md) is `accepted` at `a7d72081`; AC1 is now an executable gate, not a blocker.

## Requirements

- **R1 — Official SDK, license-first.** Use the OpenTelemetry Go OTLP log exporter (`otlploggrpc`) from a pinned module. `research-analyst` gathers the upstream LICENSE evidence, `backend-lead` adopts the pin, `Supervisor` files a `cleared` row in `docs/architecture/license-policy.md`; **no import before that row is GREEN**. Supersedes: none.
- **R2 — Same endpoint, no new env.** Read `OTEL_EXPORTER_OTLP_ENDPOINT` via `apps/core/internal/config/config.go:137`; never introduce a second log endpoint variable. Supersedes: none.
- **R3 — Info-and-above at the Core seam.** The OTLP sink is a separate `zapcore.Core` with a `LevelEnabler` that refuses `DebugLevel` (e.g. `zapcore.NewTee` of the stderr core and the filtered OTLP core). A `WriteSyncer` alone cannot express this. TKT-409's decoded claim tier and slog `LogStageBoundary` records stay local; there is no runtime `slog.SetDefault`. Supersedes: none.
- **R4 — Closed export set.** The OTLP **record attributes** are this ticket's closed pin, constrained by ADR-006a D2/D4: `service.name`, `service.version`, severity, and `reason_code`/`cause_class`/`rpc`/`status`/`role` from TKT-401 plus `request_id` from [TKT-409](../../docs/tickets/TKT-409-core-debug-cause-logging.md) (`:25`; TKT-401 does not define it), and an already-redacted message body. These are OTLP attributes only: TKT-414b must not promote them to Loki stream labels, because ADR-006a D2 (`:49`) limits labels to the resource set + severity. [TKT-401](../tickets/TKT-401-core-path-logging.md) R3 is a **denylist** (`:22`), not an allowlist; it names what must never appear (bearer, JWT claim value, email, UUID, Stripe reference, idempotency key, SQL text, raw external error prose). The forbidden key names appear only in tests, never in the production file. Supersedes: none.
- **R5 — Fail-closed at boot.** Missing/malformed endpoint or exporter-construction failure **refuses Core boot** with one generic stderr diagnostic (no target detail, token, claim or credential); no warn-and-continue, no fallback sink, no process that silently logs only locally. Supersedes: none.
- **R6 — Hermetic proof.** Tests use an in-memory/fake OTLP exporter; no DSN, cluster, port-forward or credential. A fake exporter must refuse to boot when wired as the production exporter. Supersedes: none.
- **R7 — Toolchain clean and gates pinned.** `cd apps/core && go build ./... && go vet ./...`, `gofmt -l` on touched files, SA1019 gate, plus `node scripts/gate-adr-review-integrity.mjs --staged` and `node scripts/gate-adr-citations.mjs --adr docs/adr/ADR-006a-otel-collector-at-4317.md --quiet`. Supersedes: none.

## Background / context

TKT-413 starts the observability stack in both Tilt modes but provides no log ingest. Core emits **traces** through `otlptracegrpc` (`apps/core/internal/server/server.go:99-110`) and logs only to stderr via `zap.NewDevelopment()/NewProduction()` (`:453-466`, `:964-966`); `apps/core/internal/observability/logs.go` uses `slog.Logger.Info` locally with no runtime `slog.SetDefault`. A repo-wide grep finds no `otlplog`, `sdklog` or `LogExporter` import. The user chose a Collector at `:4317`; ADR-006a governs that topology. TKT-401/409 define the emitted bytes; this ticket adds a transport without widening them.

## Scope

- In scope: new `apps/core/internal/observability/otlp_logs.go` and `otlp_logs_test.go`; wiring in `apps/core/internal/server/server.go`; `docs/architecture/license-policy.md` GREEN row (filed by Supervisor); this ticket and its index row.
- Out of scope: Tiltfile/Kustomize/Collector (TKT-414b), log content changes (TKT-401/409), DEBUG file log, live proof, services.
- Interface boundaries: TKT-414b owns the Collector receiving 4317; [TKT-413](../tickets/TKT-413-observability-in-shared-infra-both-modes.md) owns the inherited `4317`/`3030` Tilt strings and their retarget (this child consumes only `OTEL_EXPORTER_OTLP_ENDPOINT` from `config.go:137`); TKT-401/409 own redaction; ADR-006a owns topology.

## Implementation details

- `otlp_logs.go` exposes a constructor taking the endpoint string and returning `(io.Closer, error)`; it builds an `otlploggrpc` exporter, an `sdklog.LoggerProvider` with a batch processor, and a `zapcore.Core` adapter that converts each allowed zap entry into one OTLP log record.
- Wiring: at the chosen logger init site use `logger.WithOptions(zap.WrapCore(func(c zapcore.Core) zapcore.Core { return zapcore.NewTee(c, otlpCore) }))`, where `otlpCore` is built with `zap.LevelEnablerFunc(func(l zapcore.Level) bool { return l >= zapcore.InfoLevel })`. `zap.WrapCore` exists in the pinned `go.uber.org/zap v1.28.0`; `NewMultiWriteSyncer` is explicitly rejected because a `WriteSyncer` cannot filter DEBUG. DEBUG entries therefore never enter the OTLP provider.
- `otlp_logs.go` defines one named constant list of exported attribute keys: `service.name`, `service.version`, severity, `reason_code`, `cause_class`, `rpc`, `status`, `role`, `request_id`. The forbidden key/value patterns from TKT-401 R3 live in `otlp_logs_test.go` only, so the production file contains no such literals and AC5 cannot false-red on a legitimate denylist constant. The message body is the zap entry's already-redacted message; DEBUG entries are refused at the Core. Empty/malformed endpoint or exporter-construction error returns an error; the caller logs one generic diagnostic and exits non-zero (fail-closed boot).
- The fake exporter used in tests refuses to boot when the environment is production; it is never the wired production exporter.
- Tests: `TestOTLPLogDebugRefused`, `TestOTLPLogAllowlistOnly`, `TestOTLPLogEmptyEndpointRefusesBoot`, `TestOTLPLogInvalidEndpointRefusesBoot`, `TestOTLPLogFakeExporterRefusesProd`, `TestOTLPLogGenericDiagnosticNoTarget`; plus an adversarial record scan for forbidden key/value patterns and a `go test -list` existence assertion.

## Prerequisites

- WHAT infra: none. Hermetic Go tests only.
- WHO provisions it: not applicable.
- STOP LINE: if the Go log SDK module is unavailable at the pinned version or its license row is not GREEN, record exact module path/version and stop; never substitute a hand-rolled OTLP encoder.

## Plan

1. research-analyst/backend-lead/Supervisor: license evidence + GREEN row before any import.
2. backend-dev: land code + tests once ADR-006a is accepted.
3. backend-testing: scoped suite with coverage; backend-qa: static gates; backend-lead: `A`-floor review in `## Audit`.
4. Lead close-out: tick ACs, file SHAs, flip `Status` in same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Add an OTLP log exporter in Core instead of a log shipper. | User chose the Collector at 4317; app-side export works in both Tilt modes with no new runtime tool. | Alloy/Promtail (rejected: cluster scope deferred); direct Loki push (rejected: user wants the OTEL endpoint). |
| 2026-11-28 | Info-and-above only; never export DEBUG records. | TKT-409's DEBUG tier deliberately logs decoded JWT claims for local diagnosis; Loki is a different custody surface. | Export all levels (rejected: claim/PII exposure); promote claim map to INFO (rejected: TKT-409 byte-frozen tier). |
| 2026-11-28 | Round-1 fold: separate `zapcore.Core` with level filter; hard-refuse boot; license GREEN row before import; bind gate bars to real AC tokens. | Reviewers graded C: a `WriteSyncer` cannot express Info-and-above; warn-and-disable failed open against ADR D7; owner/license propagation drifted; placeholder carriers made F2 vacuous. | `NewMultiWriteSyncer` (rejected: DEBUG leaks to OTLP); warn-and-continue (rejected: fail-open); self-verified license (rejected: author is not acceptor). |
| 2026-11-28 | Round-2 carry fold: rename the empty-endpoint fixture to `EmptyEndpointRefusesBoot`, scope the license status cell to its own row, and run the ADR gates from repo root. | Round-2 reviewers ACCEPTed but found local carry defects: a fixture name implying disable contradicted hard-fail D7; a bare `cleared` grep could match any license row; gate paths prefixed from `apps/core` resolved to nonexistent directories. | Keeping the old fixture name (rejected: false semantics); whole-file status grep (rejected: vacuous); prefixed gate paths (rejected: unreachable commands). |
| 2026-11-28 | Pre-flight pass-1 fold: correct the ADR-status grep literal, move SA1019 to repo root, command the Audit bar, pin the closed export attribute set (TKT-401 R3 is a **denylist**), add the TKT-413 boundary, and retain P1 with reasoning. | All four pre-flight lanes returned HOLD below B−: `Status: accepted` never matched `**Status:** accepted`; `scripts/gate-go-deprecated.sh` is at repo root, not `apps/core/scripts`; the Audit half had no command; "TKT-401 R3 allowlist" is factually wrong (`TKT-401:22` is a denylist) and the exported field set was unpinned. P1 retained because the user explicitly required Core logs in Grafana and the live-dev Loki failure blocked the stack; band table's P3 is a selection default, not a veto (README priority rules). | Keep broken literals (rejected: ungreenable bars); invent an allowlist (rejected: TKT-401 is a denylist); re-level P3 silently (rejected: user-required work). |
| 2026-11-28 | Stop-line refinement: the "no import before GREEN row" ordering is a STOP LINE in Implementation details, not a mechanically graded bar. | No command can prove a negative temporal ordering at close; AC2 checks the end-state row, and the STOP LINE plus named owners carries the license-first duty. | Fabricating a `git log` order bar (rejected: not mechanically checkable across lanes); dropping license-first (rejected: house rule). |
| 2026-11-28 | Pre-flight pass-2 fold: make the gofmt leg fail on absent files and capture stderr, pin `zap.WrapCore` at the wiring site, attribute `request_id` to TKT-409:25, forbid promoting OTLP attributes to Loki labels (ADR-006a D2), and replace the vestigial placeholder guard in AC8. | Technical lane ACCEPTed at A−; composition lane HOLD at B on one vacuous green: `test -z "$(gofmt -l …)"` discarded gofmt's exit 2 when files were absent, so the whole AC6 chain passed at draft. `WrapCore` was asserted by AC3 but absent from Implementation details, and `request_id` provenance was wrong. | Keeping stderr-suppressed gofmt (rejected: vacuous green); attributing `request_id` to TKT-401 (rejected: zero hits there); promoting attributes to labels (rejected: ADR-006a D2 label limit). |
| 2026-11-28 | Standing draft→open auto-promotion on pre-flight pass 3 ACCEPT from both read-only lanes at HEAD `f5eecc56`: composition grade B+, technical grade A−, overall B+ (B− floor cleared). | House rule flips a draft to open when both halves ACCEPT at one HEAD; ADR-006a is accepted; no AC was ticked and no implementation lane was dispatched. The README index cell mirrors this flip in the same commit. | Holding `draft` pending a separate dispatch instruction (rejected: house rule auto-promotes); ticking ACs or setting in-progress/qa/done at promotion (rejected: bars are met at close). Advisory follow-ups recorded for the implementer: implementation/close commits must carry `Refs: TKT-414a`; TKT-414b should mirror the attribute-not-label duty; adversarial scan rides on `TestOTLPLogAllowlistOnly`. |

## Acceptance criteria

- [ ] **AC1 — ADR gate. (R1)** Pass bar: `grep -Eq '^- \*\*Status:\*\* accepted' docs/adr/ADR-006a-otel-collector-at-4317.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC2 — License GREEN before import. (R1)** Pass bar: `row=$(grep -F '| OTel Go log SDK' docs/architecture/license-policy.md); printf '%s\n' "$row" | grep -Eq '\|[[:space:]]*cleared[[:space:]]*\|' && printf '%s\n' "$row" | grep -Fq 'github.com/open-telemetry' && grep -Fq 'otlploggrpc' apps/core/internal/observability/otlp_logs.go && echo OK` → exit `0`, output `OK`.
- [ ] **AC3 — Files exist and are wired. (R2/R3)** Pass bar: `test -s apps/core/internal/observability/otlp_logs.go && test -s apps/core/internal/observability/otlp_logs_test.go && grep -Fq 'NewTee' apps/core/internal/observability/otlp_logs.go && grep -Fq 'LevelEnablerFunc' apps/core/internal/observability/otlp_logs.go && grep -Fq 'WrapCore' apps/core/internal/server/server.go && grep -Fq 'OTEL_EXPORTER_OTLP_ENDPOINT' apps/core/internal/config/config.go && echo OK` → exit `0`, output `OK`.
- [ ] **AC4 — Hermetic scoped suite with existence assertion. (R3/R4/R5/R6)** Pass bar: `cd apps/core && go test ./internal/observability -list 'TestOTLPLogDebugRefused|TestOTLPLogAllowlistOnly|TestOTLPLogEmptyEndpointRefusesBoot|TestOTLPLogInvalidEndpointRefusesBoot|TestOTLPLogFakeExporterRefusesProd|TestOTLPLogGenericDiagnosticNoTarget' | grep -cE '^Test(OTLPLogDebugRefused|OTLPLogAllowlistOnly|OTLPLogEmptyEndpointRefusesBoot|OTLPLogInvalidEndpointRefusesBoot|OTLPLogFakeExporterRefusesProd|OTLPLogGenericDiagnosticNoTarget)$' | grep -qx 6 && go test ./internal/observability -run 'TestOTLPLog' -count=1` → exit `0`.
- [ ] **AC5 — No DEBUG/forbidden attributes shipped. (R3/R4)** Pass bar: `grep -Fq 'zapcore.InfoLevel' apps/core/internal/observability/otlp_logs.go && grep -Fq 'reason_code' apps/core/internal/observability/otlp_logs.go && grep -Fq 'cause_class' apps/core/internal/observability/otlp_logs.go && grep -Fq 'request_id' apps/core/internal/observability/otlp_logs.go && ! grep -Eqi 'claim|bearer|token|jwt|sql|stripe|display_name|email|UUID|external error|idempotency|secret|password' apps/core/internal/observability/otlp_logs.go && echo OK` → exit `0`, output `OK`.
- [ ] **AC6 — Static + ADR gates. (R7)** Pass bar: `(cd apps/core && go build ./... && go vet ./...) && bash scripts/gate-go-deprecated.sh && for f in apps/core/internal/observability/otlp_logs.go apps/core/internal/observability/otlp_logs_test.go apps/core/internal/server/server.go; do test -s "$f" || exit 1; done && test -z "$(gofmt -l apps/core/internal/observability/otlp_logs.go apps/core/internal/observability/otlp_logs_test.go apps/core/internal/server/server.go 2>&1)" && node scripts/gate-adr-citations.mjs --adr docs/adr/ADR-006a-otel-collector-at-4317.md --quiet && node scripts/gate-adr-review-integrity.mjs --staged && echo OK` → exit `0`, output `OK`. The review-integrity gate is retained as a repo-wide regression check only (ADR-006a is accepted, so it scans 0 in-loop tickets here); the real bar enforcement is AC4's `-list`/`-run` assertion.
- [ ] **AC7 — Fail-closed boot, no second env. (R2/R5)** Pass bar: `grep -Fq 'InvalidEndpointRefusesBoot' apps/core/internal/observability/otlp_logs_test.go && grep -Fq 'EmptyEndpointRefusesBoot' apps/core/internal/observability/otlp_logs_test.go && grep -Fq 'FakeExporterRefusesProd' apps/core/internal/observability/otlp_logs_test.go && ! grep -Eq 'CSPRNG_.*LOG|LOKI_PUSH' apps/core/internal/observability/otlp_logs.go apps/core/internal/config/config.go && echo OK` → exit `0`, output `OK`.
- [ ] **AC8 — Doc integrity + review. (R7)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet && sed -n '/^## Audit/,$p' docs/tickets/TKT-414a-core-otlp-log-exporter.md > tmp/tkt414a-audit.txt && ! grep -Fq 'To be filled' tmp/tkt414a-audit.txt && grep -Eq '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| backend-lead \| Code review — grade A' tmp/tkt414a-audit.txt && [ "$(grep -cE '\*\*[A-G] —' tmp/tkt414a-audit.txt)" -ge 7 ] && echo OK` → exit `0`, output `OK`.

## Files touched (TKT-414a)

| Path | Change | Landing SHA |
| ---- | ------ | ----------- |
| `apps/core/internal/observability/otlp_logs.go` | new exporter + filtered Core | pending |
| `apps/core/internal/observability/otlp_logs_test.go` | hermetic + adversarial tests | pending |
| `apps/core/internal/server/server.go` | logger wiring (NewTee) | pending |
| `docs/architecture/license-policy.md` | OTel Go log SDK cleared row | pending |
| `docs/tickets/TKT-414a-core-otlp-log-exporter.md` | close evidence | pending |

## Risks / open questions

- **Boot refusal in dev.** If the Collector is not yet up, Core refuses boot; this is ADR D7's fail-closed posture, not a regression to warn-and-continue.
- **Live visibility is TKT-414b + user proof.** This child proves emission only.
- **Shared tree.** Stage only listed paths; foreign hunks belong to other lanes.

## Verification

Executed by backend-testing / backend-qa (2026-11-28), read-only, no services:

- `go test ./internal/observability/... -count=1 -coverprofile=tmp/tkt414a-cover.out` → exit 0, **80.8%** coverage (floor 60%). `go tool cover -func` reviewed; new enforcement paths `validateEndpoint`, `NewLogSink`, `newLogSink`, `TeeCore`, `Enabled`, `Check`, `With` = 100%, `Write` = 88.9%.
- `go test ./internal/observability/... -run 'TestOTLPLog' -v` → all six named tests PASS (DebugRefused, AllowlistOnly, EmptyEndpointRefusesBoot, InvalidEndpointRefusesBoot, FakeExporterRefusesProd, GenericDiagnosticNoTarget); `-list`/`grep -cE` count = 6.
- `go build ./...`, `go vet ./...` → exit 0. `scripts/gate-go-deprecated.sh` → `FINDINGS=1 BASELINE=3 NEW=0`; sole finding is `internal/provisional/imports_test.go:24`, untouched by this slice (scoped follow-up, not a TKT-414a defect). `gofmt -l` on the three touched `.go` files printed nothing.
- Secret/PII scan of `otlp_logs.go` → no forbidden literals. `gate-adr-citations.mjs --adr docs/adr/ADR-006a-otel-collector-at-4317.md --quiet` → PASS. `gate-doc-integrity.mjs --quiet` → exit 0, `REGRESSION=0`, index coverage 712+/712, orphans 0.
- **Companion `go test ./internal/server -count=1` is RED (4 failures), none attributable to this slice:** two require `CSPRNG_RLS_TEST_DATABASE_URL` (venue intentionally not provided); `TestNewJourneyServiceSettleTargetsServiceStore` is an uncommitted other-lane journey change (`internal/journey/store_bun_adapter.go`, `internal/models/*`); `TestMintReadsResolvedIDMembershipsDigest` is a deterministic pre-existing authz assertion failure (last touched by TKT-347b lineage, test files untouched here). `git diff 7a391aca..HEAD -- apps/core/internal/server apps/core/internal/authz apps/core/internal/models apps/core/internal/journey` is empty and in-scope paths are clean; the failing tests never call `RunWithDeps`. Disclosed under the "red suite blocks" rule; the owned slice is green.

NO-LIVE-ACTIONS: no tilt up, no kubectl apply, no setup-local.sh, no service start was executed by this lane.

## Audit

_To be filled by backend-lead at close with `grade A` and per-criterion findings._
