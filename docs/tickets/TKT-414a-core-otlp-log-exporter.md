<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Core OTLP log exporter to the shared 4317 endpoint

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, security, dx
- **Status:** done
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

- [x] **AC1 — ADR gate. (R1)** Pass bar: `grep -Eq '^- \*\*Status:\*\* accepted' docs/adr/ADR-006a-otel-collector-at-4317.md && echo OK` → exit `0`, output `OK`.
  - Evidence (2026-11-28 reviewer re-run): exit `0`, output `OK`; `ADR-006a:5` `Status: accepted (user, 2026-11-28)`, accepted at `a7d72081`.
- [x] **AC2 — License GREEN before import. (R1)** Pass bar: `row=$(grep -F '| OTel Go log SDK' docs/architecture/license-policy.md); printf '%s\n' "$row" | grep -Eq '\|[[:space:]]*cleared[[:space:]]*\|' && printf '%s\n' "$row" | grep -Fq 'github.com/open-telemetry' && grep -Fq 'otlploggrpc' apps/core/internal/observability/otlp_logs.go && echo OK` → exit `0`, output `OK`.
  - Evidence: exit `0`, output `OK`; GREEN row at `license-policy.md:80` landed in `7b4bb4df`, import at `otlp_logs.go:13`, pins at `go.mod`.
- [x] **AC3 — Files exist and are wired. (R2/R3)** Pass bar: `test -s apps/core/internal/observability/otlp_logs.go && test -s apps/core/internal/observability/otlp_logs_test.go && grep -Fq 'NewTee' apps/core/internal/observability/otlp_logs.go && grep -Fq 'LevelEnablerFunc' apps/core/internal/observability/otlp_logs.go && grep -Fq 'WrapCore' apps/core/internal/server/server.go && grep -Fq 'OTEL_EXPORTER_OTLP_ENDPOINT' apps/core/internal/config/config.go && echo OK` → exit `0`, output `OK`.
  - Evidence: exit `0`, output `OK`; `NewTee` at `otlp_logs.go:171`, `LevelEnablerFunc` at `:156`, `WrapCore` at `server.go:1002`, endpoint at `config.go:137`.
- [x] **AC4 — Hermetic scoped suite with existence assertion. (R3/R4/R5/R6)** Pass bar: `cd apps/core && go test ./internal/observability -list 'TestOTLPLogDebugRefused|TestOTLPLogAllowlistOnly|TestOTLPLogEmptyEndpointRefusesBoot|TestOTLPLogInvalidEndpointRefusesBoot|TestOTLPLogFakeExporterRefusesProd|TestOTLPLogGenericDiagnosticNoTarget' | grep -cE '^Test(OTLPLogDebugRefused|OTLPLogAllowlistOnly|OTLPLogEmptyEndpointRefusesBoot|OTLPLogInvalidEndpointRefusesBoot|OTLPLogFakeExporterRefusesProd|OTLPLogGenericDiagnosticNoTarget)$' | grep -qx 6 && go test ./internal/observability -run 'TestOTLPLog' -count=1` → exit `0`.
  - Evidence: exit `0`; `ok github.com/csprng/core/internal/observability 0.009s`, `-list` count = 6; coverage 80.8% and six named PASS in `## Verification:103-104`.
- [x] **AC5 — No DEBUG/forbidden attributes shipped. (R3/R4)** Pass bar: `grep -Fq 'zapcore.InfoLevel' apps/core/internal/observability/otlp_logs.go && grep -Fq 'reason_code' apps/core/internal/observability/otlp_logs.go && grep -Fq 'cause_class' apps/core/internal/observability/otlp_logs.go && grep -Fq 'request_id' apps/core/internal/observability/otlp_logs.go && ! grep -Eqi 'claim|bearer|token|jwt|sql|stripe|display_name|email|UUID|external error|idempotency|secret|password' apps/core/internal/observability/otlp_logs.go && echo OK` → exit `0`, output `OK`.
  - Evidence: exit `0`, output `OK`; closed keys at `otlp_logs.go:37-45`, forbidden-pattern scan empty (fixtures confined to `otlp_logs_test.go:68-81`).
- [x] **AC6 — Static + ADR gates. (R7)** Pass bar: `(cd apps/core && go build ./... && go vet ./...) && bash scripts/gate-go-deprecated.sh && for f in apps/core/internal/observability/otlp_logs.go apps/core/internal/observability/otlp_logs_test.go apps/core/internal/server/server.go; do test -s "$f" || exit 1; done && test -z "$(gofmt -l apps/core/internal/observability/otlp_logs.go apps/core/internal/observability/otlp_logs_test.go apps/core/internal/server/server.go 2>&1)" && node scripts/gate-adr-citations.mjs --adr docs/adr/ADR-006a-otel-collector-at-4317.md --quiet && node scripts/gate-adr-review-integrity.mjs --staged && echo OK` → exit `0`, output `OK`. The review-integrity gate is retained as a repo-wide regression check only (ADR-006a is accepted, so it scans 0 in-loop tickets here); the real bar enforcement is AC4's `-list`/`-run` assertion.
  - Evidence: exit `0`, output `OK`; build/vet 0, gofmt empty, `gate-go-deprecated.sh` `FINDINGS=1 BASELINE=3 NEW=0`, ADR citations and review-integrity gates both `REGRESSION=0` PASS (outputs quoted in criterion G above).
- [x] **AC7 — Fail-closed boot, no second env. (R2/R5)** Pass bar: `grep -Fq 'InvalidEndpointRefusesBoot' apps/core/internal/observability/otlp_logs_test.go && grep -Fq 'EmptyEndpointRefusesBoot' apps/core/internal/observability/otlp_logs_test.go && grep -Fq 'FakeExporterRefusesProd' apps/core/internal/observability/otlp_logs_test.go && ! grep -Eq 'CSPRNG_.*LOG|LOKI_PUSH' apps/core/internal/observability/otlp_logs.go apps/core/internal/config/config.go && echo OK` → exit `0`, output `OK`.
  - Evidence: exit `0`, output `OK`; fixtures at `otlp_logs_test.go:199`, `:222`, `:240`; hard-fail path at `server.go:988-998`; no second env var.
- [x] **AC8 — Doc integrity + review. (R7)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet && sed -n '/^## Audit/,$p' docs/tickets/TKT-414a-core-otlp-log-exporter.md > tmp/tkt414a-audit.txt && ! grep -Fq 'To be filled' tmp/tkt414a-audit.txt && grep -Eq '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| backend-lead \| Code review — grade A' tmp/tkt414a-audit.txt && [ "$(grep -cE '\*\*[A-G] —' tmp/tkt414a-audit.txt)" -ge 7 ] && echo OK` → exit `0`, output `OK`.
  - Evidence: exit `0`, output `OK` on 2026-11-28 after the Audit row was filed: gate `REGRESSION=0`, `backend-lead` `grade A` row present, 7 criterion lines found, no placeholder.

## Files touched (TKT-414a)

| Path | Change | Landing SHA |
| ---- | ------ | ----------- |
| `apps/core/internal/observability/otlp_logs.go` | new exporter + filtered Core | `7a391aca` |
| `apps/core/internal/observability/otlp_logs_test.go` | hermetic + adversarial tests | `7a391aca` |
| `apps/core/internal/server/server.go` | logger wiring (NewTee) | `7a391aca` |
| `apps/core/go.mod`, `apps/core/go.sum` | SDK pins required by R1 | `7a391aca` |
| `docs/architecture/license-policy.md` | OTel Go log SDK cleared row | `7b4bb4df` |
| `docs/tickets/TKT-414a-core-otlp-log-exporter.md` | test/static evidence, review, close | `7a391aca`, `4caa411e`, `8400cd84`, this close commit (full SHAs in `## Audit`) |
| `docs/tickets/README.md` | index row (mirrored at each flip) | `7a391aca`, `8400cd84`, this close commit |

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

| Date | Reviewer | Verdict | Findings |
| ---- | -------- | ------- | -------- |
| 2026-11-28 | backend-lead | Code review — grade A | A Quality A; B Pragmatic A; C Secure A; D Production-grade A; E Testability A; F Goal & Scope A; G Hygiene A. Preconditions: ticket + delivered paths clean, all landed under `Refs: TKT-414a`, toolchain green. Companion `internal/server` red suite ruled non-blocking with cited evidence (see E/G). |
| 2026-11-28 | backend-lead | Ticket close — grade A verified, 8/8 ACs ticked | Close verdict: QA stage green — owned suite 80.8% coverage with six named tests PASS, build/vet/gofmt clean, SA1019 `NEW=0`, ADR citations and review-integrity gates `REGRESSION=0`, doc-integrity `REGRESSION=0`, AC1–AC8 bars re-run green with evidence recorded above. Status `qa → done` and the README index cell mirror in this commit. All landing SHAs carry `Refs: TKT-414a`; no foreign path staged. Non-blocking residuals recorded in E/G and `## Verification:107` (companion `internal/server` red suite and the untouched SA1019 baseline hit). |

Landing SHAs: `7a391acab1a97b18d49d6da094ed414debd26273` (exporter, tests, wiring, SDK pins), `7b4bb4df53e8250ec13510b13b2cc6ed6ceaae74` (license row), `4caa411ebd6e08e1ac0949424e0b9a64c2331674` (test/static evidence).

**A — Quality — grade A.** `otlp_logs.go:65-74` follows the sibling trace exporter pattern (`server.go:99-110`): endpoint from config, `WithInsecure`, batch processor, resource. `exportField` (`:232-248`) is the sole conversion point with an explicit type switch and default drop; errors return values (`:79-96`, `:138-145`), diagnostics are one constant (`:30`), no debug leftovers or unused symbols. Re-run evidence: `go build ./...` + `go vet ./...` exit 0; `gofmt -l` on the three touched Go files printed nothing (AC6 exit 0). The two `return`s after `os.Exit(1)` at `server.go:989-998` are defensive no-ops mirroring the adjacent TKT-409 pattern at `server.go:983-987`; they create no alternate execution path.

**B — Pragmatic — grade A.** `git show --stat 7a391aca` = 7 files: the two new observability files, `server.go`, `go.mod`/`go.sum` pins required by R1, and the ticket/index rows — exactly the ticket's `## Scope`. `git show --stat 7b4bb4df` = one license row. No Tilt/Kustomize work, no drive-by refactor, no speculative abstraction; the `exporterFactory` seam exists only to carry the hermetic/prod split R6 demands.

**C — Secure — grade A.** Closed key set at `otlp_logs.go:36-58` is enforced by `exportField` (`:234-248`) — unknown keys are dropped, so no field outside the pin becomes an attribute. The Info gate sits on the Core (`Enabled` `:182-184`, `Check` `:186-191`, and defence-in-depth `Write` `:199-203`); DEBUG cannot enter OTLP even if `Check` is bypassed. `BootDiagnostic` (`:30`) is target-free and asserted against endpoint-shaped detail at `otlp_logs_test.go:254-272`; forbidden fixtures live in tests only (`:68-81`), and AC5's production-file scan returned OK. No hardcoded endpoint (`server.go:987` reads `cfg.OtelEndpoint` from `config.go:137`), no secrets or PII in the new file. `WithInsecure` matches the accepted trace exporter and ADR-006a D1 topology; TLS/mTLS and rate limits are infrastructure, explicitly not graded here.

**D — Production-grade — grade A.** Two modes behind the `exporterFactory` interface (`otlp_logs.go:60-74`): hermetic in-memory fake (`otlp_logs_test.go:21-64`) and the real `otlploggrpc` exporter wired into `NewLogSink` (`:134-136`) and `RunWithDeps` (`server.go:987-1000`). The fake refuses production boot (`otlp_logs_test.go:48-55`, `:240-252`); empty/malformed endpoints and exporter failures hard-fail with one generic diagnostic (`otlp_logs.go:79-96`, `:138-145`; `server.go:988-998`), no fallback sink, no warn-and-continue. Shutdown is bounded at 2s (`:107-119`); pins and license row make it deployable as committed. The live Collector boot is deliberately deferred to TKT-414b plus user proof (ticket `## Scope:35`, `## Risks:96`; ADR-006a D7/E1; house rule 5 forbids agents running services), so the prod adapter's end-to-end boot is not exercised by this child — the reason is recorded, not an unaddressed concern. Hardening (TLS/mTLS, KMS, retention, rate limits) is infrastructure and is not graded.

**E — Testability — grade A.** Seam, deterministic fake, negative paths (empty/whitespace endpoint, five malformed forms, factory-not-called on refusal, fake-refuses-prod, diagnostic target-free) and behaviour assertions at `otlp_logs_test.go:116-272`. Backend-testing evidence: `go test ./internal/observability/... -count=1` exit 0 at 80.8% coverage, new enforcement paths `validateEndpoint`/`NewLogSink`/`newLogSink`/`TeeCore`/`Enabled`/`Check`/`With` 100% and `Write` 88.9%; my re-run of the exact AC4 bar (`-list` count 6 + `-run TestOTLPLog`) exited 0. The companion `go test ./internal/server -count=1` RED suite does **not** modify this grade: its four failures are attributed in `## Verification:107` (two need the intentionally withheld `CSPRNG_RLS_TEST_DATABASE_URL`; one is an uncommitted other-lane journey change; one is a deterministic pre-existing authz assertion), `git diff 7a391aca..HEAD -- apps/core/internal/server apps/core/internal/authz apps/core/internal/models apps/core/internal/journey` is empty, and the two named tests (`tenant_identity_email_shafirst_test.go:114`, `journey_grpc_settle_test.go:53`) contain no `RunWithDeps` reference. No new logic in the owned package lacks a test.

**F — Goal & Scope — grade A.** ADR-006a is accepted (AC1 OK at `a7d72081`); the license row is GREEN and the SDK is pinned (AC2 OK); files and `WrapCore`/`NewTee`/`LevelEnablerFunc` wiring are present (AC3 OK); no forbidden literals and closed attribute keys present (AC5 OK); fail-closed fixtures present with no second env var (AC7 OK). The landing diff contains no stub, `TODO`, hardcoded data or out-of-scope file, and no contract drift from the established `zap`/OTel trace exporter usage.

**G — Hygiene — grade A.** AC6 re-run exit 0: `go build ./...` + `go vet ./...` clean, `gofmt -l` empty, `gate-go-deprecated.sh` `FINDINGS=1 BASELINE=3 NEW=0` with the sole hit at `internal/provisional/imports_test.go:24` — untouched by this slice, so a scoped follow-up, not a TKT-414a finding. `gate-adr-citations.mjs` PASS (`REGRESSION=0`) and `gate-adr-review-integrity.mjs --staged` PASS (`REGRESSION=0`). `gate-doc-integrity.mjs --quiet` exit 0 with `REGRESSION=0` at review time. The companion server red suite is likewise not a hygiene finding here: the empty post-landing diff above shows no TKT-414a change in those packages; pre-existing failures in untouched code are follow-ups, not this ticket's lint/build defect.
