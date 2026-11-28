<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Core OTLP log exporter to the shared 4317 endpoint

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security, dx
- **Status:** draft
- **Responsible agent:** backend-dev (implementer accountable for the next action; blocked until ADR-006a is accepted)
- **Agents (lifecycle):** Supervisor — author/cutter and index row; backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

## Goal

Core emits its structured server log records as OTLP logs to the shared OTEL endpoint already named by `OTEL_EXPORTER_OTLP_ENDPOINT` (`localhost:4317` in native dev, in-cluster Collector service in fullstack). Only Info-and-above records are exported; no DEBUG claim values, tokens, PII or new environment variable. The native-dev file log is unchanged. Blocked on [ADR-006a](../../docs/adr/ADR-006a-otel-collector-at-4317.md) reaching `accepted`.

## Requirements

- **R1 — Official SDK, license-first.** Use the OpenTelemetry Go OTLP log exporter (`otlploggrpc`) from the pinned module; verify Apache-2.0 from upstream LICENSE and record the source URL in the Decision log. Supersedes: none.
- **R2 — Same endpoint, no new env.** Read `OTEL_EXPORTER_OTLP_ENDPOINT` via `apps/core/internal/config/config.go:137`; never introduce a second log endpoint variable. Supersedes: none.
- **R3 — Info-and-above only.** The log exporter's `LevelEnabler` refuses `zapcore.DebugLevel`; TKT-409's decoded claim tier stays local. Supersedes: none.
- **R4 — Redaction inherited.** Export only TKT-401 R3's allowlisted fields (`reason_code`, `cause_class`, `rpc`, status/error class, role, token fingerprint); no bearer, JWT claim value, email, UUID, Stripe reference, idempotency key, SQL text or raw external error prose in OTLP attributes or body. Supersedes: none.
- **R5 — Fail-closed, non-blocking.** If exporter construction or push fails, report once to stderr and disable the log sink; never fall back to a different endpoint and never take down the server. Supersedes: none.
- **R6 — Hermetic proof.** Tests use an in-memory/fake OTLP exporter and `httptest`-style seams; no DSN, cluster, port-forward or credential is needed. Supersedes: none.
- **R7 — Toolchain clean.** `cd apps/core && go build ./... && go vet ./...`, `gofmt -l` on touched files, `bash scripts/gate-go-deprecated.sh` (SA1019) exit clean. Supersedes: none.

## Background / context

TKT-413 starts Loki/Tempo/Mimir/Grafana in both Tilt modes but provides no log ingest. The user ruled that Core logs must reach the OTEL endpoint and be viewed in Grafana, choosing a Collector at `:4317` over a direct Loki push or a cluster log shipper. ADR-006a is being authored to supersede ADR-006's Tempo-zero-translation pin. Core already installs an OTLP **trace** exporter at `apps/core/internal/server/server.go:100-109`; this ticket adds the sibling log exporter at the same endpoint. TKT-401 and TKT-409 define what may be logged; this ticket does not widen either.

## Scope

- In scope:
  - New `apps/core/internal/observability/otlp_logs.go` and `otlp_logs_test.go`.
  - Wiring in `apps/core/internal/server/server.go` beside the existing tracer setup (both `initLogger` and `RunWithDeps` paths as applicable).
  - One `cleared` entry in `docs/architecture/license-policy.md` for the OTel Go log SDK module if not already covered by the OTel collector row.
  - This ticket and its index row.
- Out of scope / non-goals:
  - Tiltfile, Kustomize, collector Deployment, Loki/Grafana manifests (TKT-414b).
  - Changing emitted log content or the DEBUG file log (TKT-401/409, TKT-413).
  - Starting services, live push proof, or cluster deployment.
- Interface boundaries:
  - TKT-414b owns the collector listening on 4317; this ticket consumes the endpoint value only.
  - TKT-401/409 own log emission and redaction; this ticket consumes their records without changing fields.
  - ADR-006a owns the collector topology; no implementation before acceptance.

## Implementation details

- `otlp_logs.go` exposes a constructor taking the endpoint string and returning `(io.Closer, error)`; it builds an `otlploggrpc` exporter with insecure dev transport, a `sdklog.LoggerProvider` with a batch processor, and a `zapcore.WriteSyncer`-equivalent bridge that converts each zap entry into one OTLP log record.
- The bridge is installed via `zapcore.NewMultiWriteSyncer(zapcore.AddSync(os.Stderr), otlpSink)` in the same logger initialization that currently creates `zap.NewDevelopment()` / `zap.NewProduction()` (`server.go:445-460` and the `RunWithDeps` counterpart), so console/file logging continues.
- Each OTLP record carries only allowlisted attributes and a body equal to the already-redacted zap message; no `DebugLevel` entry reaches the provider.
- Empty or malformed endpoint: constructor returns an error; caller logs once to stderr and proceeds with the stderr-only logger. No default endpoint is invented in this file.
- Tests: fake exporter captures records; assert (a) Info+ emitted, (b) Debug refused, (c) no forbidden key/value appears, (d) empty endpoint disables, (e) exporter failure is non-fatal, (f) endpoint comes from config only.

## Prerequisites

- WHAT infra: none. Hermetic Go tests only; no cluster, port-forward, DSN or credential.
- WHO provisions it: not applicable.
- STOP LINE: if the OTel Go log SDK module is unavailable at the pinned version, record the exact module path/version and stop; never substitute a hand-rolled OTLP encoder or a second endpoint.

## Plan

1. backend-dev: land code + tests + license row in one scoped commit after ADR-006a is accepted.
2. backend-testing: run the scoped suite with coverage; paste output.
3. QA gate: `go vet`, SA1019 gate, `A`-floor review by backend-lead with per-criterion findings in `## Audit`.
4. Lead close-out: tick all ACs from recorded evidence, file SHAs, flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Add an OTLP log exporter in Core instead of a log shipper. | User chose the Collector at 4317; app-side export works in both Tilt modes with no new runtime tool. | Alloy/Promtail (rejected: cluster scope deferred); direct Loki HTTP push (rejected: user wants the OTEL endpoint). |
| 2026-11-28 | Info-and-above only; never export DEBUG records. | TKT-409's DEBUG tier deliberately logs decoded JWT claims for local diagnosis; Loki is a different custody surface. | Export all levels (rejected: claim/PII exposure); promote claim map to INFO (rejected: TKT-409 byte-frozen tier). |

## Acceptance criteria

- [ ] **AC1 — ADR gate. (R1)** Pass bar: `grep -Fq 'Status: accepted' docs/adr/ADR-006a-otel-collector-at-4317.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC2 — Files exist and are wired. (R1/R2)** Pass bar: `test -s apps/core/internal/observability/otlp_logs.go && test -s apps/core/internal/observability/otlp_logs_test.go && grep -Fq 'otlploggrpc' apps/core/internal/observability/otlp_logs.go && grep -Fq 'OTEL_EXPORTER_OTLP_ENDPOINT' apps/core/internal/config/config.go && echo OK` → exit `0`, output `OK`.
- [ ] **AC3 — Hermetic scoped suite. (R3/R4/R5/R6)** Pass bar: `cd apps/core && go test ./internal/observability -run 'TestOTLPLog' -count=1` → exit `0`; test names must cover `DebugRefused`, `AllowlistOnly`, `EmptyEndpointDisables`, `ExporterFailureNonFatal`.
- [ ] **AC4 — No DEBUG/forbidden attributes shipped. (R3/R4)** Pass bar: `grep -Fq 'DebugLevel' apps/core/internal/observability/otlp_logs.go && ! grep -Eq 'claim|bearer|password|idempotency_key|email' apps/core/internal/observability/otlp_logs.go && echo OK` → exit `0`, output `OK` (the `DebugLevel` reference is the refusal check).
- [ ] **AC5 — Static gates. (R7)** Pass bar: `cd apps/core && go build ./... && go vet ./... && bash scripts/gate-go-deprecated.sh` → exit `0`; `gofmt -l` over touched `.go` prints nothing.
- [ ] **AC6 — No second env / no new credential. (R2/R6)** Pass bar: `! grep -Eq 'CSPRNG_.*LOG|LOKI_PUSH' apps/core/internal/observability/otlp_logs.go apps/core/internal/config/config.go apps/core/internal/server/server.go && echo OK` → exit `0`, output `OK`.
- [ ] **AC7 — Doc integrity + review. (R6/R7)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`, and `## Audit` carries a backend-lead `grade A` row with ≥7 per-criterion findings.

## Files touched (TKT-414a)

| Path | Change | Landing SHA |
| ---- | ------ | ----------- |
| `apps/core/internal/observability/otlp_logs.go` | new exporter + bridge | pending |
| `apps/core/internal/observability/otlp_logs_test.go` | hermetic tests | pending |
| `apps/core/internal/server/server.go` | logger wiring | pending |
| `docs/architecture/license-policy.md` | OTel Go log SDK row if needed | pending |
| `docs/tickets/TKT-414a-core-otlp-log-exporter.md` | close evidence | pending |

## Risks / open questions

- **Live visibility is TKT-414b + user proof.** This child proves emission only; Grafana visibility needs the collector and the user's dashboard check.
- **No DEBUG export by design.** Agents needing raw claims use the native-dev file log, not Grafana.
- **Shared tree.** Stage only the listed paths; foreign hunks belong to other lanes.

## Verification

_To be filled by backend-testing / backend-qa._

NO-LIVE-ACTIONS: no tilt up, no kubectl apply, no setup-local.sh, no service start was executed by this lane.

## Audit

_To be filled by backend-lead at close with `grade A` and per-criterion findings._
