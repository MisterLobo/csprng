<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-417d — Ops .NET OTLP log exporter

- **Type:** feature
- **Priority:** P2
- **Tags:** devops, security, dx
- **Status:** draft
- **Responsible agent:** backend-dev (implementer accountable after dispatch; pre-flight gate pending)
- **Agents (lifecycle):** Supervisor — author/cutter and index row; security (D4/topology sign-off, pending); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`

## Goal

The .NET Ops runtime emits Info-and-above redacted logs as OTLP records to the already-accepted Collector endpoint, visible in Grafana under `service_name="csprng-ops"`. `LogLevel.Debug` and `Trace` stay on the local console provider; no credential, claim, identifier or raw error prose crosses OTLP. This child is lettered under [TKT-417](TKT-417-service-logs-via-otlp.md) and lands no ADR, Collector or Core change.

## Requirements

- **R1 — Closed export set.** The only fields crossing OTLP are resource `service.name` and `service.version`, record severity, a closed `outcome` token, a closed `operation` token and an already-redacted static message. Explicitly forbidden: token/bearer/JWT, claim value, email, UUID, tenant/user/room/peer id, Stripe reference, idempotency key, SQL text, raw external error prose and the DEBUG decoded-claim tier. Mirrors ADR-006a D4 and the TKT-401 R3 floor; adversarial sentinels live in the test fixture only. Supersedes: none
- **R2 — License-first.** No OTel .NET SDK/exporter package is referenced before primary-source license verification and a GREEN (or recorded-waived) row exists in `docs/architecture/license-policy.md`. Supersedes: none
- **R3 — Resource identity and endpoint.** `service.name` is `csprng-ops` (the value already declared by `apps/ops/scripts/dev.sh`); the exporter reads `OTEL_EXPORTER_OTLP_ENDPOINT` from that same dev contract. No new port, host, credential or env name. Supersedes: none
- **R4 — Info-and-above and fail-closed boot.** An `ILoggerProvider` filter admits `LogLevel.Information` and above only; `Debug`/`Trace` stay local. Empty/malformed endpoint or exporter-construction failure refuses Ops boot with one generic diagnostic, as in TKT-414a; no warn-and-continue, no fallback sink. Supersedes: none
- **R5 — Hermetic proof.** All facts use a fake exporter behind a provider seam; no live Collector, Loki, DB or Tempo is required by the suite. The live Grafana check is user-run. Supersedes: none
- **R6 — ADR/security gate.** ADR-006a D4 redaction/topology review and a `security` lane sign-off are recorded in this ticket before dispatch; this family never edits the ADR without user acceptance. Supersedes: none

## Background / context

`apps/ops/scripts/dev.sh:38` exports `OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317` and `:41` sets `OTEL_SERVICE_NAME=csprng-ops`. `apps/ops/CsPrng.Ops.csproj` targets `net10.0`, treats warnings as errors and references gRPC packages only; `apps/ops/Program.cs` configures the standard `ILogger` host. [ADR-006a](../adr/ADR-006a-otel-collector-at-4317.md) D2/D4 supplies the label and redaction limits; [TKT-414a](../tickets/TKT-414a-core-otlp-log-exporter.md) is the accepted pattern (fake seam, level gate, closed set, hard-fail boot). The Ops test project is `apps/ops/Tests/CsPrng.Ops.Tests.csproj` and is run with `dotnet test Tests/CsPrng.Ops.Tests.csproj -c Release` from `apps/ops`.

## Scope

- In scope: new `apps/ops/Observability/OtlpLogExporter.cs`, new `apps/ops/Tests/OtlpLogExporterTests.cs`, wiring in `apps/ops/Program.cs`, pinned package refs in `apps/ops/CsPrng.Ops.csproj`, the GREEN license registry row (filed by Supervisor), this ticket and its index row.
- Out of scope / non-goals: Core, Collector, Loki/Grafana config, Tilt/Kustomize, schema/migrations, proto, Ops route/transport behavior, DEBUG tier content, live service start, deployed-cluster rollout, Serilog adoption.
- Interface boundaries:
  - `OTEL_EXPORTER_OTLP_ENDPOINT` and `OTEL_SERVICE_NAME` are owned by `apps/ops/scripts/dev.sh`; this child only reads them and adds no env name.
  - The Collector receiving `4317` is owned by TKT-414b; this child targets the endpoint and never edits infra.
  - ADR-006a owns topology/redaction; [TKT-417](TKT-417-service-logs-via-otlp.md) owns the family map; [TKT-401](../tickets/TKT-401-core-path-logging.md) owns Core-side redaction vocabulary, consumed as a floor.
  - Microsoft `ILogger` is the owned seam: a filtered provider is added beside the existing console provider; no existing log call site is rewritten.

## Implementation details

- `OtlpLogExporter.cs` implements `ILoggerProvider` and `ILogger`, creating an OTel `LoggerProvider` with an OTLP gRPC exporter and batch processor. `IsEnabled(LogLevel)` returns true only for `Information` and above (`None` never); `Log<TState>` converts an admitted entry into exactly one OTLP record. Empty/whitespace/malformed endpoint or exporter build failure throws a typed exception; `Program.cs` catches it, emits one generic stderr diagnostic and exits non-zero before `app.Run()`.
- Conversion uses a fixed switch over the pinned allowlist: resource `service.name`, `service.version`, severity, closed `outcome`, closed `operation`, static redacted message. `formatter`/`state`/`exception` values are never forwarded; unknown state keys are dropped by default.
- Resource identity: `service.name = csprng-ops` from `OTEL_SERVICE_NAME`, defaulting to that same literal (the dev-script value); `service.version` is a fixed non-identifying build token. No K8s service name is invented.
- Exact xUnit fact method names in `OtlpLogExporterTests.cs`: `TKT417D_InfoExportsClosedSet`, `TKT417D_DebugRecordsNeverExport`, `TKT417D_EmptyEndpointRefusesBoot`, `TKT417D_InvalidEndpointRefusesBoot`, `TKT417D_FakeExporterRefusesProduction`, `TKT417D_AdversarialRecordHasNoForbiddenValue`, `TKT417D_DiagnosticHasNoEndpointDetail`, `TKT417D_ResourceIdentityIsCsprngOps`. Each injects a fake exporter and asserts on captured records; no socket, DB or venue.
- The fake exporter refuses production boot and is never the wired exporter.

## Prerequisites

- WHAT infra: none. Hermetic `dotnet test Tests/CsPrng.Ops.Tests.csproj -c Release` only; no venue, port or credential.
- WHO provisions it: no lane; the user runs live Grafana verification after dispatch and landing.
- STOP LINE: if the license row is not GREEN or the `security` sign-off row is absent, record the missing evidence and stop — no package reference, no dispatch, no hand-rolled OTLP encoder.

## Plan

1. security + pre-flight lanes: file the D4/topology sign-off and execute every AC bar; no dispatch before both halves ACCEPT.
2. research-analyst/Supervisor + backend-lead: verify primary-source license evidence and file the GREEN .NET SDK row before any package reference.
3. backend-dev: land the provider, facts, `Program.cs` wiring and pinned packages under `Refs: TKT-417d`.
4. backend-testing: scoped xUnit facts plus full Release suite; backend-qa: `dotnet build` static gate.
5. QA gate (owner: testing + QA agents + team lead): scoped suite with coverage, static analysis and the independent lead code review (seven criteria, `A` floor) recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Use the standard `ILoggerProvider` seam, not Serilog. | Ops already uses `ILogger`; adding Serilog would introduce a second new dependency and a new license row beyond R1/R2 scope, while `ILogger` gives the same level gate. | Serilog sink (rejected: extra dep and rewrite of every call site); console-file tailing (rejected: ADR D6b cluster/shipper scope). |
| 2026-11-29 | Closed positive field set of six safe fields. | ADR-006a D2/D4 constrain exported attributes; a fixed switch with default-drop is mechanically checkable at the provider boundary. | Forwarding formatter output (rejected: raw error prose and interpolated identifiers); exporting `state` keys (rejected: unbounded fields). |
| 2026-11-29 | Fail closed before `app.Run()`. | ADR-006a D7 rejects warn-and-continue; a silent local-only Ops would leave the family's signal missing. | Lazy provider registration after start (rejected: fail-open); fallback file sink (rejected: wrong sink, no OTLP proof). |
| 2026-11-29 | Named xUnit facts with an output guard rather than a bare exit code. | `dotnet test --filter` exits 0 when no test matches; the bar requires a `Passed!` line with exactly one passed fact so an absent fixture cannot pass vacuously (measured at cut). | Exit-code-only bar (rejected: vacuous green on zero matches). |

## Acceptance criteria

- [ ] **AC1 — ADR accepted. (R6)** Pass bar: `grep -Eq '^- \*\*Status:\*\* accepted' docs/adr/ADR-006a-otel-collector-at-4317.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC2 — Security sign-off recorded before dispatch. (R6)** Pass bar: `sed -n '/^## Decision log/,/^## Acceptance criteria/p' docs/tickets/TKT-417d-ops-dotnet-log-exporter.md | grep -Eq '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \|.*security.*ACCEPT' && echo OK` → exit `0`, output `OK`; the row is filed by the security lane, scoped to the Decision log.
- [ ] **AC3 — License GREEN row and pinned packages. (R2)** Pass bar: `row=$(grep -F '| OTel .NET log SDK' docs/architecture/license-policy.md); test -n "$row"; printf '%s\n' "$row" | grep -Eq '\|[[:space:]]*cleared[[:space:]]*\|' && grep -Fq 'OpenTelemetry.Exporter.OpenTelemetryProtocol' apps/ops/CsPrng.Ops.csproj && echo OK` → exit `0`, output `OK`.
- [ ] **AC4 — Provider, facts and wiring exist. (R3/R4)** Pass bar: `test -s apps/ops/Observability/OtlpLogExporter.cs && test -s apps/ops/Tests/OtlpLogExporterTests.cs && grep -Fq 'OTEL_EXPORTER_OTLP_ENDPOINT' apps/ops/Observability/OtlpLogExporter.cs && grep -Fq 'AddOtlpLogExport' apps/ops/Program.cs && echo OK` → exit `0`, output `OK`.
- [ ] **AC5 — Hermetic fact suite passes. (R1/R4/R5)** Pass bar (executed loop over the exact pinned facts; the output guard is required because `dotnet test --filter` exits 0 on zero matches): `printf '%s\n' 'TKT417D_InfoExportsClosedSet' 'TKT417D_DebugRecordsNeverExport' 'TKT417D_EmptyEndpointRefusesBoot' 'TKT417D_InvalidEndpointRefusesBoot' 'TKT417D_FakeExporterRefusesProduction' 'TKT417D_AdversarialRecordHasNoForbiddenValue' 'TKT417D_DiagnosticHasNoEndpointDetail' 'TKT417D_ResourceIdentityIsCsprngOps' | while IFS= read -r N; do out=$(cd apps/ops && dotnet test Tests/CsPrng.Ops.Tests.csproj -c Release --filter "FullyQualifiedName~$N" 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -qE 'Passed!.*Passed:[[:space:]]*1' || exit 1; done && echo OK` → exit `0`, output `OK`; a missing fact prints no `Passed!` line and fails closed.
- [ ] **AC6 — Production source carries no forbidden literal. (R1)** Pass bar: `test -s apps/ops/Observability/OtlpLogExporter.cs && ! grep -Eqi 'jwt|bearer|claim|stripe|idempotency|select[[:space:]]|sql|password|secret|[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}' apps/ops/Observability/OtlpLogExporter.cs && echo OK` → exit `0`, output `OK`; the `test -s` guard stops an absent file from passing the negative grep vacuously, and sentinels are confined to the test fixture.
- [ ] **AC7 — Resource identity is pinned. (R3)** Pass bar: `test -s apps/ops/Observability/OtlpLogExporter.cs && grep -Fq 'csprng-ops' apps/ops/Observability/OtlpLogExporter.cs && grep -Fq 'OTEL_SERVICE_NAME=csprng-ops' apps/ops/scripts/dev.sh && echo OK` → exit `0`, output `OK`; the file guard makes an absent exporter RED.
- [ ] **AC8 — No second log endpoint or credential. (R3)** Pass bar: `test -s apps/ops/Observability/OtlpLogExporter.cs && ! grep -Eq 'CSPRNG_.*LOG|LOKI_PUSH|OTEL_LOG_ENDPOINT|4317' apps/ops/Observability/OtlpLogExporter.cs && echo OK` → exit `0`, output `OK`; the file guard stops a vacuous green, and the exporter reads `OTEL_EXPORTER_OTLP_ENDPOINT` only.
- [ ] **AC9 — .NET Release build. (R4)** Pass bar: `test -s apps/ops/Observability/OtlpLogExporter.cs && test -s apps/ops/Tests/OtlpLogExporterTests.cs && (cd apps/ops && dotnet build CsPrng.Ops.csproj -c Release > /dev/null) && echo OK` → exit `0`, output `OK`; the file guards stop a pre-existing green build from passing before the deliverable exists. The project's `TreatWarningsAsErrors` setting makes this the static gate.
- [ ] **AC10 — Documentation integrity. (R6)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet > tmp/tkt417d-doc-integrity.txt 2>&1; RC=$?; test "$RC" -eq 0; grep -q 'REGRESSION=0' tmp/tkt417d-doc-integrity.txt && echo OK` → exit `0`, output `OK`.
- [ ] **AC11 — Independent lead review recorded. (R6)** Pass bar: `sed -n '/^## Audit/,$p' docs/tickets/TKT-417d-ops-dotnet-log-exporter.md | grep -Eq '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| [a-z-]*-lead \|.*grade A' && echo OK` → exit `0`, output `OK`; a non-author `-lead` files the `A`/`A+` grade.

## Verification

Cut-time bars (executed by the cutter; no services started):

```
AC1 ADR status                     → exit 0, OK
AC2 security sign-off row          → exit 1 (RED: unfiled)
AC3 license row + package          → exit 1 (RED: no .NET log SDK row)
AC4 provider/facts/wiring          → exit 1 (RED: no files)
AC5 eight named xUnit facts        → exit 1 (RED: zero matches, no Passed! line)
AC6 forbidden-literal scan         → exit 1 (RED: no production file)
AC7 resource identity              → exit 1 (RED: no production file)
AC8 no second endpoint             → exit 1 (RED: no production file)
AC9 Release build                  → exit 0, OK (pre-existing build invariant, no deliverable yet)
AC10 doc-integrity gate            → exit 0, REGRESSION=0
AC11 lead review row               → exit 1 (RED: Audit placeholder)
```

Close-time evidence is pasted here by the closing lead, including exactly one `- Evidence: COMPOSED_417D_OK <sha>` line carrying the landing SHA.

NO-LIVE-ACTIONS: no service, port-forward, Collector, Loki or Grafana action by agents.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | — | To be filled at close | — |

## Files touched (TKT-417d)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-417d-ops-dotnet-log-exporter.md` | 2026-11-29 | pending |
| `apps/ops/Observability/OtlpLogExporter.cs` | 2026-11-29 | pending |
| `apps/ops/Tests/OtlpLogExporterTests.cs` | 2026-11-29 | pending |
| `apps/ops/Program.cs` | 2026-11-29 | pending |
| `apps/ops/CsPrng.Ops.csproj` | 2026-11-29 | pending |
| `docs/architecture/license-policy.md` | 2026-11-29 | pending |
| `docs/tickets/README.md` | 2026-11-29 | pending |

## Risks / open questions

- **Package availability.** OTel .NET packages must be license-verified and pinned before a package reference is added; no hand-rolled OTLP encoder is permitted.
- **Filter exit code.** `dotnet test --filter` returns 0 on zero matches; AC5's `Passed!` guard is load-bearing and must not be dropped.
- **Boot refusal in dev.** Without the Collector port-forward Ops refuses to start its log export; this is ADR-006a D7.
- **Live visibility is user-run.** This child proves emission only; Grafana visibility under `csprng-ops` is the user's check.
