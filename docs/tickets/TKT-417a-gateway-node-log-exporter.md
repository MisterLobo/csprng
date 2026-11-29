<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-417a — Gateway Node/NestJS OTLP log exporter

- **Type:** feature
- **Priority:** P2
- **Tags:** devops, security, dx
- **Status:** draft
- **Responsible agent:** backend-dev (implementer accountable after dispatch; pre-flight gate pending)
- **Agents (lifecycle):** Supervisor — author/cutter and index row; security (D4/topology sign-off, pending); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`

## Goal

The Node/NestJS Gateway emits Info-and-above redacted logs as OTLP records to the already-accepted Collector endpoint, visible in Grafana under `service_name="csprng-gateway"`. DEBUG and verbose Nest records stay local; no token, claim, identifier or raw error prose crosses OTLP. This child is lettered under [TKT-417](TKT-417-service-logs-via-otlp.md) and lands no ADR, Collector or Core change.

## Requirements

- **R1 — Closed export set.** The only fields crossing OTLP are resource `service.name` and `service.version`, record severity, a closed `outcome` token, a closed `operation` token and an already-redacted static message. Explicitly forbidden: token/bearer/JWT, claim value, email, UUID, tenant/user/room/peer id, Stripe reference, idempotency key, SQL text, raw external error prose and the DEBUG decoded-claim tier. This mirrors ADR-006a D4 and the TKT-401 R3 floor; forbidden sentinels appear in the spec only, never in production source. Supersedes: none
- **R2 — License-first.** No OTel Node SDK/exporter dependency is imported before primary-source license verification and a GREEN (or recorded-waived) row exists in `docs/architecture/license-policy.md`. Supersedes: none
- **R3 — Resource identity and endpoint.** `service.name` is `csprng-gateway` (the value already declared by `apps/gateway/scripts/dev.sh`); the exporter reads `OTEL_EXPORTER_OTLP_ENDPOINT` from that same dev contract. No new port, host, credential or env name. Supersedes: none
- **R4 — Info-and-above and fail-closed boot.** Only Info and above (Nest `log`/`warn`/`error`/`fatal`) is exported; `debug`/`verbose` is local only. Empty/malformed endpoint or exporter-construction failure refuses Gateway boot with one generic diagnostic, as in TKT-414a; no warn-and-continue, no fallback sink. Supersedes: none
- **R5 — Hermetic proof.** All fixtures use a fake exporter; no live Collector, Loki, DB or Tempo is required by the suite. The live Grafana check is user-run. Supersedes: none
- **R6 — ADR/security gate.** ADR-006a D4 redaction/topology review and a `security` lane sign-off are recorded in this ticket before dispatch; this family never edits the ADR without user acceptance. Supersedes: none

## Background / context

`apps/gateway/scripts/dev.sh:41` exports `OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317` and `:42` exports `OTEL_SERVICE_NAME=csprng-gateway`. `apps/gateway/src/main.ts` uses Nest's static `Logger` and creates the app with `NestFactory.create(AppModule, { bodyParser: false })`; there is no OTel log dependency in `apps/gateway/package.json` and no log exporter in `apps/gateway/src`. [ADR-006a](../adr/ADR-006a-otel-collector-at-4317.md) D2 limits Loki labels and D4 forbids claims/PII on the export path; [TKT-414a](../tickets/TKT-414a-core-otlp-log-exporter.md) is the accepted pattern (fake seam, level gate, closed key set, hard-fail boot).

## Scope

- In scope: new `apps/gateway/src/observability/otlp-logs.ts` and `otlp-logs.spec.ts`; wiring in `apps/gateway/src/main.ts`; pinned deps in `apps/gateway/package.json` and `bun.lock`; the GREEN license registry row (filed by Supervisor); this ticket and its index row.
- Out of scope / non-goals: Core, Collector, Loki/Grafana config, Tilt/Kustomize, schema/migrations, proto, Gateway route behavior, DEBUG tier content, live service start, deployed-cluster rollout.
- Interface boundaries:
  - `OTEL_EXPORTER_OTLP_ENDPOINT` and `OTEL_SERVICE_NAME` are owned by `apps/gateway/scripts/dev.sh`; this child only reads them and adds no env name.
  - The Collector receiving `4317` is owned by TKT-414b; this child targets the existing endpoint and never edits infra.
  - ADR-006a owns topology/redaction; [TKT-417](TKT-417-service-logs-via-otlp.md) owns the family map; [TKT-401](../tickets/TKT-401-core-path-logging.md) owns Core-side redaction vocabulary, consumed as a floor.
  - Nest's `LoggerService` seam is owned by this child: the custom logger wrapper forwards only allowed levels to the exporter and delegates all non-exported records to the existing console logger.

## Implementation details

- `otlp-logs.ts` exports a factory taking the endpoint and resource name, returning a disposable handle, plus a `LoggerService` implementation. The factory builds an OTel `LoggerProvider` with an OTLP gRPC log exporter and a batch processor; the wrapper translates Nest `log`/`warn`/`error`/`fatal` to Info/Warn/Error/Fatal records and refuses `debug`/`verbose` at the method boundary (before serialization). No `WriteSyncer`-style post-serialization filter is used.
- `main.ts` wires the wrapper with `app.useLogger(...)` immediately after `NestFactory.create(...)`; the existing static `Logger.log` boot lines remain local. A construction failure throws before `app.listen` and produces one generic stderr diagnostic with no endpoint, target, token or claim detail.
- The production file declares one named constant allowlist of exported fields: `service.name`, `service.version`, severity, `outcome`, `operation`, and a static redacted message template. Every value is a closed token or an already-redacted literal; no header, request body, URL, error object or identifier is interpolated. All adversarial sentinel strings live in `otlp-logs.spec.ts` only.
- Resource identity: `service.name = csprng-gateway` from `OTEL_SERVICE_NAME` with the same literal as the dev script as the code-side default (Core precedent at `otlp_logs.go:23`); `service.version` is a fixed non-identifying build token. No K8s service name is invented.
- Exact Jest fixture names in `otlp-logs.spec.ts` (each a top-level `it`/`test`): `TKT417A Info exports the closed field set`, `TKT417A Debug records never reach the exporter`, `TKT417A empty endpoint refuses boot`, `TKT417A invalid endpoint refuses boot`, `TKT417A fake exporter refuses production boot`, `TKT417A adversarial record carries no forbidden value`, `TKT417A diagnostic has no endpoint detail`, `TKT417A resource identity is csprng-gateway`. Each fixture drives the fake exporter, asserts on captured records, and uses no port or network.
- The fake exporter refuses to serve as the wired exporter when the environment is production; it is test-only.

## Prerequisites

- WHAT infra: none. Hermetic Jest suite only.
- WHO provisions it: no lane; the user runs live Grafana verification after dispatch and landing.
- STOP LINE: if the license row is not GREEN or the `security` sign-off row is absent, record the missing evidence and stop — no import, no dispatch, no substitute hand-rolled encoder.

## Plan

1. security + pre-flight lanes: file the D4/topology sign-off and execute every AC bar; no dispatch before both halves ACCEPT.
2. research-analyst/Supervisor + backend-lead: verify primary-source license evidence and file the GREEN Node SDK row before any import.
3. backend-dev: land `otlp-logs.ts`, spec, `main.ts` wiring and pinned deps under `Refs: TKT-417a`.
4. backend-testing: scoped Jest suite with coverage; backend-qa: tsc/eslint static gates.
5. QA gate (owner: testing + QA agents + team lead): scoped suite with coverage, static analysis and the independent lead code review (seven criteria, `A` floor) recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Use a Nest `LoggerService` wrapper installed with `app.useLogger`, not a global console patch. | Nest owns level dispatch at the logger seam; overriding `Logger` methods globally would capture developer `debug` output and risk forwarding it. | Monkey-patching `console.log` (rejected: no level information, catches framework noise); log-file tailing (rejected: would require a second process, ADR D6b). |
| 2026-11-29 | Closed positive field set of six safe fields. | ADR-006a D2/D4 and TKT-414a constrain labels/attributes; a positive allowlist is mechanically checkable and cannot drift with new log call sites. | Forwarding structured request context (rejected: headers carry bearer and identifiers); logging raw error objects (rejected: raw external error prose). |
| 2026-11-29 | Fail closed at boot on exporter construction error. | ADR-006a D7 rejects warn-and-continue; silently local-only logs would leave the family's only new signal missing. | Warn-and-disable (rejected: fail-open); fallback to Tempo (rejected: wrong sink, new address). |
| 2026-11-29 | Pin the endpoint and identity from the existing dev script. | `apps/gateway/scripts/dev.sh` already defines both values; a second env or hardcoded cluster address would violate R3 and the house rule on service-name defaults. | New `LOKI_PUSH_URL` (rejected: second endpoint); hardcoded `otel-collector:4317` default (rejected: K8s name in code). |

## Acceptance criteria

- [ ] **AC1 — ADR accepted. (R6)** Pass bar: `grep -Eq '^- \*\*Status:\*\* accepted' docs/adr/ADR-006a-otel-collector-at-4317.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC2 — Security sign-off recorded before dispatch. (R6)** Pass bar: `sed -n '/^## Decision log/,/^## Acceptance criteria/p' docs/tickets/TKT-417a-gateway-node-log-exporter.md | grep -Eq '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \|.*security.*ACCEPT' && echo OK` → exit `0`, output `OK`. The row is filed by the security lane, scoped to the Decision log so AC text cannot self-tick.
- [ ] **AC3 — License GREEN row and pinned dependency. (R2)** Pass bar: `row=$(grep -F '| OTel Node log SDK' docs/architecture/license-policy.md); test -n "$row"; printf '%s\n' "$row" | grep -Eq '\|[[:space:]]*cleared[[:space:]]*\|' && grep -Fq '"@opentelemetry/sdk-logs"' apps/gateway/package.json && echo OK` → exit `0`, output `OK`.
- [ ] **AC4 — Exporter, spec and wiring exist. (R3/R4)** Pass bar: `test -s apps/gateway/src/observability/otlp-logs.ts && test -s apps/gateway/src/observability/otlp-logs.spec.ts && grep -Fq 'OTEL_EXPORTER_OTLP_ENDPOINT' apps/gateway/src/observability/otlp-logs.ts && grep -Fq 'useLogger' apps/gateway/src/main.ts && echo OK` → exit `0`, output `OK`.
- [ ] **AC5 — Hermetic fixture suite passes. (R1/R4/R5)** Pass bar (executed loop over the exact pinned fixtures): `printf '%s\n' 'TKT417A Info exports the closed field set' 'TKT417A Debug records never reach the exporter' 'TKT417A empty endpoint refuses boot' 'TKT417A invalid endpoint refuses boot' 'TKT417A fake exporter refuses production boot' 'TKT417A adversarial record carries no forbidden value' 'TKT417A diagnostic has no endpoint detail' 'TKT417A resource identity is csprng-gateway' | while IFS= read -r N; do out=$(cd apps/gateway && npx jest --runTestsByPath src/observability/otlp-logs.spec.ts -t "$N" --silent --json 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | node -e 'const s=require("fs").readFileSync(0,"utf8");const i=s.indexOf("{");if(i<0)process.exit(1);const r=JSON.parse(s.slice(i));process.exit(r.numPassedTests===1&&r.numFailedTests===0?0:1)' || exit 1; done && echo OK` → exit `0`, output `OK`; a missing or renamed fixture yields zero passes and fails closed.
- [ ] **AC6 — Production source carries no forbidden literal. (R1)** Pass bar: `test -s apps/gateway/src/observability/otlp-logs.ts && ! grep -Eqi 'jwt|bearer|claim|stripe|idempotency|select[[:space:]]|sql|password|secret|[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}' apps/gateway/src/observability/otlp-logs.ts && echo OK` → exit `0`, output `OK`; the `test -s` guard stops an absent file from passing the negative grep vacuously, and sentinels are confined to the spec.
- [ ] **AC7 — Resource identity is pinned. (R3)** Pass bar: `test -s apps/gateway/src/observability/otlp-logs.ts && grep -Fq 'csprng-gateway' apps/gateway/src/observability/otlp-logs.ts && grep -Fq 'OTEL_SERVICE_NAME=csprng-gateway' apps/gateway/scripts/dev.sh && echo OK` → exit `0`, output `OK`; the file guard makes an absent exporter RED.
- [ ] **AC8 — No second log endpoint or credential. (R3)** Pass bar: `test -s apps/gateway/src/observability/otlp-logs.ts && ! grep -Eq 'CSPRNG_.*LOG|LOKI_PUSH|OTEL_LOG_ENDPOINT|4317' apps/gateway/src/observability/otlp-logs.ts && echo OK` → exit `0`, output `OK`; the file guard stops a vacuous green, and the exporter reads `OTEL_EXPORTER_OTLP_ENDPOINT` only, with no hardcoded port literal.
- [ ] **AC9 — Gateway TypeScript hygiene. (R4)** Pass bar: `(cd apps/gateway && npx tsc --noEmit -p tsconfig.app.json && npx eslint src/observability/otlp-logs.ts src/observability/otlp-logs.spec.ts src/main.ts) && echo OK` → exit `0`, output `OK`.
- [ ] **AC10 — Documentation integrity. (R6)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet > tmp/tkt417a-doc-integrity.txt 2>&1; RC=$?; test "$RC" -eq 0; grep -q 'REGRESSION=0' tmp/tkt417a-doc-integrity.txt && echo OK` → exit `0`, output `OK`.
- [ ] **AC11 — Independent lead review recorded. (R6)** Pass bar: `sed -n '/^## Audit/,$p' docs/tickets/TKT-417a-gateway-node-log-exporter.md | grep -Eq '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| [a-z-]*-lead \|.*grade A' && echo OK` → exit `0`, output `OK`; a non-author `-lead` must file the `A`/`A+` grade.

## Verification

Cut-time bars (executed by the cutter; no services started):

```
AC1 ADR status                     → exit 0, OK
AC2 security sign-off row          → exit 1 (RED: unfiled)
AC3 license row + dependency       → exit 1 (RED: no Node log SDK row)
AC4 exporter files + wiring        → exit 1 (RED: no files)
AC5 eight named Jest fixtures      → exit 1 (RED: no spec)
AC6 forbidden-literal scan         → exit 1 (RED: no production file)
AC7 resource identity              → exit 1 (RED: no production file)
AC8 no second endpoint             → exit 1 (RED: no production file)
AC9 tsc/eslint                     → exit 2 (RED: eslint cannot find the spec files)
AC10 doc-integrity gate            → exit 0, REGRESSION=0
AC11 lead review row               → exit 1 (RED: Audit placeholder)
```

Close-time evidence is pasted here by the closing lead, including exactly one `- Evidence: COMPOSED_417A_OK <sha>` line carrying the landing SHA.

NO-LIVE-ACTIONS: no service, port-forward, Collector, Loki or Grafana action by agents.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | — | To be filled at close | — |

## Files touched (TKT-417a)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-417a-gateway-node-log-exporter.md` | 2026-11-29 | pending |
| `apps/gateway/src/observability/otlp-logs.ts` | 2026-11-29 | pending |
| `apps/gateway/src/observability/otlp-logs.spec.ts` | 2026-11-29 | pending |
| `apps/gateway/src/main.ts` | 2026-11-29 | pending |
| `apps/gateway/package.json`, `bun.lock` | 2026-11-29 | pending |
| `docs/architecture/license-policy.md` | 2026-11-29 | pending |
| `docs/tickets/README.md` | 2026-11-29 | pending |

## Risks / open questions

- **SDK availability.** The Node log SDK/exporter must be license-verified and pinned before import; no hand-rolled OTLP encoder is permitted.
- **Boot refusal in dev.** Without the Collector port-forward the Gateway refuses to start its log export; this is ADR-006a D7, not a regression.
- **Live visibility is user-run.** This child proves emission only; Grafana visibility under `csprng-gateway` is the user's check.
- **Shared tree.** Stage only listed paths; foreign uncommitted work stays untouched.
