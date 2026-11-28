<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Core OTLP log exporter to the shared 4317 endpoint

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security, dx
- **Status:** draft
- **Responsible agent:** backend-dev (implementer accountable for the next action; blocked until ADR-006a is accepted)
- **Agents (lifecycle):** Supervisor — author/cutter, index row, round-1 fold; backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

## Goal

Core emits its structured server log records as OTLP logs to the shared OTEL endpoint already named by `OTEL_EXPORTER_OTLP_ENDPOINT` (`localhost:4317` in native dev, in-cluster Collector service in fullstack). Only zap Info-and-above records are exported through a **separate `zapcore.Core` with a level filter**; DEBUG claim values, tokens, PII and slog observability records stay local. The native-dev file log is unchanged. Blocked on [ADR-006a](../../docs/adr/ADR-006a-otel-collector-at-4317.md) reaching `accepted`.

## Requirements

- **R1 — Official SDK, license-first.** Use the OpenTelemetry Go OTLP log exporter (`otlploggrpc`) from a pinned module. `research-analyst` gathers the upstream LICENSE evidence, `backend-lead` adopts the pin, `Supervisor` files a `cleared` row in `docs/architecture/license-policy.md`; **no import before that row is GREEN**. Supersedes: none.
- **R2 — Same endpoint, no new env.** Read `OTEL_EXPORTER_OTLP_ENDPOINT` via `apps/core/internal/config/config.go:137`; never introduce a second log endpoint variable. Supersedes: none.
- **R3 — Info-and-above at the Core seam.** The OTLP sink is a separate `zapcore.Core` with a `LevelEnabler` that refuses `DebugLevel` (e.g. `zapcore.NewTee` of the stderr core and the filtered OTLP core). A `WriteSyncer` alone cannot express this. TKT-409's decoded claim tier and slog `LogStageBoundary` records stay local; there is no runtime `slog.SetDefault`. Supersedes: none.
- **R4 — Redaction inherited.** Export only TKT-401 R3's allowlisted fields; no bearer, JWT claim value, email, UUID, Stripe reference, idempotency key, SQL text or raw external error prose in OTLP attributes or body. Supersedes: none.
- **R5 — Fail-closed at boot.** Missing/malformed endpoint or exporter-construction failure **refuses Core boot** with one generic stderr diagnostic (no target detail, token, claim or credential); no warn-and-continue, no fallback sink, no process that silently logs only locally. Supersedes: none.
- **R6 — Hermetic proof.** Tests use an in-memory/fake OTLP exporter; no DSN, cluster, port-forward or credential. A fake exporter must refuse to boot when wired as the production exporter. Supersedes: none.
- **R7 — Toolchain clean and gates pinned.** `cd apps/core && go build ./... && go vet ./...`, `gofmt -l` on touched files, SA1019 gate, plus `node scripts/gate-adr-review-integrity.mjs --staged` and `node scripts/gate-adr-citations.mjs --adr docs/adr/ADR-006a-otel-collector-at-4317.md --quiet`. Supersedes: none.

## Background / context

TKT-413 starts the observability stack in both Tilt modes but provides no log ingest. Core emits **traces** through `otlptracegrpc` (`apps/core/internal/server/server.go:99-110`) and logs only to stderr via `zap.NewDevelopment()/NewProduction()` (`:453-466`, `:964-966`); `apps/core/internal/observability/logs.go` uses `slog.Logger.Info` locally with no runtime `slog.SetDefault`. A repo-wide grep finds no `otlplog`, `sdklog` or `LogExporter` import. The user chose a Collector at `:4317`; ADR-006a governs that topology. TKT-401/409 define the emitted bytes; this ticket adds a transport without widening them.

## Scope

- In scope: new `apps/core/internal/observability/otlp_logs.go` and `otlp_logs_test.go`; wiring in `apps/core/internal/server/server.go`; `docs/architecture/license-policy.md` GREEN row (filed by Supervisor); this ticket and its index row.
- Out of scope: Tiltfile/Kustomize/Collector (TKT-414b), log content changes (TKT-401/409), DEBUG file log, live proof, services.
- Interface boundaries: TKT-414b owns the Collector receiving 4317; TKT-401/409 own redaction; ADR-006a owns topology; no dispatch before acceptance.

## Implementation details

- `otlp_logs.go` exposes a constructor taking the endpoint string and returning `(io.Closer, error)`; it builds an `otlploggrpc` exporter, an `sdklog.LoggerProvider` with a batch processor, and a `zapcore.Core` adapter that converts each allowed zap entry into one OTLP log record.
- Wiring: replace the proposed `zapcore.NewMultiWriteSyncer(..., otlpSink)` with `zapcore.NewTee(stderrCore, otlpCore)` where `otlpCore` is built with `zap.LevelEnablerFunc(func(l zapcore.Level) bool { return l >= zapcore.InfoLevel })`. DEBUG entries therefore never enter the OTLP provider.
- Each record carries only allowlisted attributes and the already-redacted zap message body. Empty/malformed endpoint or exporter-construction error returns an error; the caller logs one generic diagnostic and exits non-zero (fail-closed boot).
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

## Acceptance criteria

- [ ] **AC1 — ADR gate. (R1)** Pass bar: `grep -Fq 'Status: accepted' docs/adr/ADR-006a-otel-collector-at-4317.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC2 — License GREEN before import. (R1)** Pass bar: `grep -Eq '^\| OTel Go log SDK \|[^|]*\|[^|]*\|[[:space:]]*cleared[[:space:]]*\|' docs/architecture/license-policy.md && grep -Fq 'github.com/open-telemetry' docs/architecture/license-policy.md && grep -Fq 'otlploggrpc' apps/core/internal/observability/otlp_logs.go && echo OK` → exit `0`, output `OK`.
- [ ] **AC3 — Files exist and are wired. (R2/R3)** Pass bar: `test -s apps/core/internal/observability/otlp_logs.go && test -s apps/core/internal/observability/otlp_logs_test.go && grep -Fq 'NewTee' apps/core/internal/observability/otlp_logs.go && grep -Fq 'LevelEnablerFunc' apps/core/internal/observability/otlp_logs.go && grep -Fq 'OTEL_EXPORTER_OTLP_ENDPOINT' apps/core/internal/config/config.go && echo OK` → exit `0`, output `OK`.
- [ ] **AC4 — Hermetic scoped suite with existence assertion. (R3/R4/R5/R6)** Pass bar: `cd apps/core && go test ./internal/observability -list 'TestOTLPLogDebugRefused|TestOTLPLogAllowlistOnly|TestOTLPLogEmptyEndpointRefusesBoot|TestOTLPLogInvalidEndpointRefusesBoot|TestOTLPLogFakeExporterRefusesProd|TestOTLPLogGenericDiagnosticNoTarget' | grep -cE '^Test(OTLPLogDebugRefused|OTLPLogAllowlistOnly|OTLPLogEmptyEndpointRefusesBoot|OTLPLogInvalidEndpointRefusesBoot|OTLPLogFakeExporterRefusesProd|OTLPLogGenericDiagnosticNoTarget)$' | grep -qx 6 && go test ./internal/observability -run 'TestOTLPLog' -count=1` → exit `0`.
- [ ] **AC5 — No DEBUG/forbidden attributes shipped. (R3/R4)** Pass bar: `grep -Fq 'zapcore.InfoLevel' apps/core/internal/observability/otlp_logs.go && ! grep -Eq 'claim|bearer|password|idempotency_key|card_number|email' apps/core/internal/observability/otlp_logs.go && echo OK` → exit `0`, output `OK`.
- [ ] **AC6 — Static + ADR gates. (R7)** Pass bar: `cd apps/core && go build ./... && go vet ./... && bash scripts/gate-go-deprecated.sh` → exit `0` (from repo root, separate step: `node scripts/gate-adr-review-integrity.mjs --staged && node scripts/gate-adr-citations.mjs --adr docs/adr/ADR-006a-otel-collector-at-4317.md --quiet` → exit `0`); `gofmt -l` over touched `.go` prints nothing.
- [ ] **AC7 — Fail-closed boot, no second env. (R2/R5)** Pass bar: `grep -Fq 'InvalidEndpointRefusesBoot' apps/core/internal/observability/otlp_logs_test.go && grep -Fq 'EmptyEndpointRefusesBoot' apps/core/internal/observability/otlp_logs_test.go && grep -Fq 'FakeExporterRefusesProd' apps/core/internal/observability/otlp_logs_test.go && ! grep -Eq 'CSPRNG_.*LOG|LOKI_PUSH' apps/core/internal/observability/otlp_logs.go apps/core/internal/config/config.go && echo OK` → exit `0`, output `OK`.
- [ ] **AC8 — Doc integrity + review. (R7)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`, and `## Audit` carries a backend-lead `grade A` row with ≥7 per-criterion findings.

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

_To be filled by backend-testing / backend-qa._

NO-LIVE-ACTIONS: no tilt up, no kubectl apply, no setup-local.sh, no service start was executed by this lane.

## Audit

_To be filled by backend-lead at close with `grade A` and per-criterion findings._
