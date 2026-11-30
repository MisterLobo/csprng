<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-417b — AI Python OTLP log exporter

- **Type:** feature
- **Priority:** P2
- **Tags:** devops, security, dx
- **Status:** draft
- **Responsible agent:** backend-dev (implementer accountable after dispatch; pre-flight gate pending)
- **Agents (lifecycle):** Supervisor — author/cutter and index row; security (D4/topology sign-off, pending); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`

## Goal

The Python AI runtime emits Info-and-above redacted logs as OTLP records to the already-accepted Collector endpoint, visible in Grafana under `service_name="csprng-ai"`. Python `logging.DEBUG` records, including any local diagnostic detail, stay in the local handler; no credential, claim, identifier or raw error prose crosses OTLP. This child is lettered under [TKT-417](TKT-417-service-logs-via-otlp.md) and lands no ADR, Collector or Core change.

## Requirements

- **R1 — Closed export set.** The only fields crossing OTLP are resource `service.name` and `service.version`, record severity, a closed `outcome` token, a closed `operation` token and an already-redacted static message. Explicitly forbidden: token/bearer/JWT, claim value, email, UUID, tenant/user/room/peer id, Stripe reference, idempotency key, SQL text, raw external error prose and the DEBUG decoded-claim tier. Mirrors ADR-006a D4 and the TKT-401 R3 floor; adversarial sentinels live in the test file only. Supersedes: none
- **R2 — License-first.** No OTel Python SDK/exporter dependency is imported before primary-source license verification and a GREEN (or recorded-waived) row exists in `docs/architecture/license-policy.md`. Supersedes: none
- **R3 — Resource identity and endpoint.** `service.name` is `csprng-ai` (the value already declared by `apps/ai/scripts/dev.sh`); the exporter reads `OTEL_EXPORTER_OTLP_ENDPOINT` from that same dev contract. No new port, host, credential or env name. Supersedes: none
- **R4 — Info-and-above and fail-closed boot.** A `logging.Filter` on the OTLP handler admits `INFO` and above only; `DEBUG` stays on the local `basicConfig` handler. Empty/malformed endpoint or exporter-construction failure refuses AI boot with one generic diagnostic, as in TKT-414a; no warn-and-continue, no fallback sink. Supersedes: none
- **R5 — Hermetic proof.** All fixtures use a fake exporter; no live Collector, Loki, DB, vLLM or Tempo is required by the suite. The live Grafana check is user-run. Supersedes: none
- **R6 — ADR/security gate.** ADR-006a D4 redaction/topology review and a `security` lane sign-off are recorded in this ticket before dispatch; this family never edits the ADR without user acceptance. Supersedes: none

## Background / context

`apps/ai/scripts/dev.sh:41` exports `OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317`, and `:43`/`:89` set `OTEL_SERVICE_NAME=csprng-ai`. `apps/ai/src/__main__.py` calls `logging.basicConfig(level=logging.INFO, format=...)` and runs uvicorn plus the gRPC server. `apps/ai/pyproject.toml` has no OTel dependency, and `apps/ai/src` has no exporter. The accepted shape is [TKT-414a](../tickets/TKT-414a-core-otlp-log-exporter.md): fake exporter, level gate, closed field set, hard-fail construction; [ADR-006a](../adr/ADR-006a-otel-collector-at-4317.md) D2/D4 supplies the label and redaction limits.

## Scope

- In scope: new `apps/ai/src/otlp_logs.py` and `apps/ai/tests/test_otlp_logs.py`; wiring in `apps/ai/src/__main__.py`; pinned deps in `apps/ai/pyproject.toml` and `apps/ai/uv.lock`; the GREEN license registry row (filed by Supervisor); this ticket and its index row.
- Out of scope / non-goals: Core, Collector, Loki/Grafana config, Tilt/Kustomize, schema/migrations, proto, AI inference behavior, DEBUG tier content, live service start, deployed-cluster rollout.
- Interface boundaries:
  - `OTEL_EXPORTER_OTLP_ENDPOINT` and `OTEL_SERVICE_NAME` are owned by `apps/ai/scripts/dev.sh`; this child only reads them and adds no env name.
  - The Collector receiving `4317` is owned by TKT-414b; this child targets the endpoint and never edits infra.
  - ADR-006a owns topology/redaction; [TKT-417](TKT-417-service-logs-via-otlp.md) owns the family map; [TKT-401](../tickets/TKT-401-core-path-logging.md) owns Core-side redaction vocabulary, consumed as a floor.
  - Python `logging` is the owned seam: a dedicated OTLP handler with a level filter is attached alongside the existing console handler; `logging.basicConfig` and third-party log records are otherwise untouched.

## Implementation details

- `otlp_logs.py` exposes `install_otlp_logging(endpoint: str, service_name: str) -> LogHandle` and a `LogHandle.close()`. It builds an OTel `LoggerProvider` with a batch processor and OTLP gRPC log exporter, attaches a `logging.Handler` whose filter admits only `record.levelno >= logging.INFO`, and returns the handle for shutdown. Construction errors raise a typed exception; `__main__.py` catches it, emits one generic diagnostic and exits non-zero before any server starts.
- The handler converts each admitted record into exactly one OTLP record with the pinned allowlist: resource `service.name`, `service.version`, severity, closed `outcome`, closed `operation` and a static redacted message. No `record.msg` interpolation from request/response objects, no exception traceback prose, no `extra` passthrough.
- Resource identity: `service.name = csprng-ai` from `OTEL_SERVICE_NAME`, defaulting to that same literal (the dev-script value); `service.version` is a fixed non-identifying build token. No K8s service name is invented in a code default beyond that literal.
- Exact pytest fixture names in `tests/test_otlp_logs.py`: `tkt417b_info_exports_closed_set`, `tkt417b_debug_records_never_export`, `tkt417b_empty_endpoint_refuses_boot`, `tkt417b_invalid_endpoint_refuses_boot`, `tkt417b_fake_exporter_refuses_production`, `tkt417b_adversarial_record_has_no_forbidden_value`, `tkt417b_diagnostic_has_no_endpoint_detail`, `tkt417b_resource_identity_is_csprng_ai`. Each drives a fake exporter in-process and asserts on captured records; no socket is opened.
- The fake exporter refuses to be wired as the production exporter when the environment is production; it is test-only.

## Prerequisites

- WHAT infra: none. Hermetic pytest suite runs on the existing `apps/ai/.venv` with `uv run --no-sync`; no vLLM, DB, Collector or Loki.
- WHO provisions it: no lane; the user runs live Grafana verification after dispatch and landing.
- STOP LINE: if the license row is not GREEN or the `security` sign-off row is absent, record the missing evidence and stop — no import, no dispatch, no substitute hand-rolled encoder.

## Plan

1. security + pre-flight lanes: file the D4/topology sign-off and execute every AC bar; no dispatch before both halves ACCEPT.
2. research-analyst/Supervisor + backend-lead: verify primary-source license evidence and file the GREEN Python SDK row before any import.
3. backend-dev: land `otlp_logs.py`, tests, `__main__.py` wiring and pinned deps under `Refs: TKT-417b`.
4. backend-testing: scoped pytest suite with coverage; backend-qa: ruff/mypy static gates.
5. QA gate (owner: testing + QA agents + team lead): scoped suite with coverage, static analysis and the independent lead code review (seven criteria, `A` floor) recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Attach a filtered `logging.Handler`, not a root-level level change. | Raising the root level to INFO would change local DEBUG behavior and violate the unchanged-tier rule; a handler filter isolates the export leg. | Root `setLevel(INFO)` (rejected: changes local diagnostics); editing every call site (rejected: scope creep and drift). |
| 2026-11-29 | Closed positive field set of six safe fields. | ADR-006a D2/D4 and TKT-414a constrain exported attributes; a positive allowlist is mechanically checkable at the handler boundary. | Forwarding `record.__dict__` (rejected: arbitrary `extra` fields may carry identifiers); shipping exception text (rejected: raw external error prose). |
| 2026-11-29 | Fail closed before any server starts. | A silently local-only AI runtime would leave this family's signal missing with no operator signal, contrary to ADR-006a D7. | Warn-and-continue (rejected: fail-open); delayed lazy exporter (rejected: moves the failure past boot). |
| 2026-11-29 | Hermetic proof on `uv run --no-sync` with a fake exporter. | The existing venv and lockfile are authoritative; `--no-sync` avoids a network sync and keeps the suite deterministic without a venue. | `uv run` with sync (rejected: network-dependent); live Collector fixture (rejected: R5 and house rule 5). |

## Acceptance criteria

- [ ] **AC1 — ADR accepted. (R6)** Pass bar: `grep -Eq '^- \*\*Status:\*\* accepted' docs/adr/ADR-006a-otel-collector-at-4317.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC2 — Security sign-off recorded before dispatch. (R6)** Pass bar: `sed -n '/^## Decision log/,/^## Acceptance criteria/p' docs/tickets/TKT-417b-ai-python-log-exporter.md | grep -Eq '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \|.*security.*ACCEPT' && echo OK` → exit `0`, output `OK`; the row is filed by the security lane, scoped to the Decision log.
- [ ] **AC3 — License GREEN row and pinned dependency. (R2)** Pass bar: `row=$(grep -F '| OTel Python log SDK' docs/architecture/license-policy.md); test -n "$row"; printf '%s\n' "$row" | grep -Eq '\|[[:space:]]*cleared[[:space:]]*\|' && grep -Fq '"opentelemetry-sdk' apps/ai/pyproject.toml && grep -Fq 'opentelemetry-exporter-otlp-proto-grpc' apps/ai/pyproject.toml && echo OK` → exit `0`, output `OK`.
- [ ] **AC4 — Exporter, tests and wiring exist. (R3/R4)** Pass bar: `test -s apps/ai/src/otlp_logs.py && test -s apps/ai/tests/test_otlp_logs.py && grep -Fq 'OTEL_EXPORTER_OTLP_ENDPOINT' apps/ai/src/otlp_logs.py && grep -Fq 'install_otlp_logging' apps/ai/src/__main__.py && echo OK` → exit `0`, output `OK`.
- [ ] **AC5 — Hermetic fixture suite passes. (R1/R4/R5)** Pass bar (executed loop over the exact pinned fixtures): `printf '%s\n' 'tkt417b_info_exports_closed_set' 'tkt417b_debug_records_never_export' 'tkt417b_empty_endpoint_refuses_boot' 'tkt417b_invalid_endpoint_refuses_boot' 'tkt417b_fake_exporter_refuses_production' 'tkt417b_adversarial_record_has_no_forbidden_value' 'tkt417b_diagnostic_has_no_endpoint_detail' 'tkt417b_resource_identity_is_csprng_ai' | while IFS= read -r N; do out=$(cd apps/ai && uv run --no-sync python -m pytest -q tests/test_otlp_logs.py -k "$N" 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -qE '1 passed' || exit 1; done && echo OK` → exit `0`, output `OK`; a missing fixture exits pytest 5 and fails closed.
- [ ] **AC6 — Production source carries no forbidden literal. (R1)** Pass bar: `test -s apps/ai/src/otlp_logs.py && ! grep -Eqi 'jwt|bearer|claim|stripe|idempotency|select[[:space:]]|sql|password|secret|[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}' apps/ai/src/otlp_logs.py && echo OK` → exit `0`, output `OK`; the `test -s` guard stops an absent file from passing the negative grep vacuously, and sentinels are confined to the test file.
- [ ] **AC7 — Resource identity is pinned. (R3)** Pass bar: `test -s apps/ai/src/otlp_logs.py && grep -Fq 'csprng-ai' apps/ai/src/otlp_logs.py && grep -Fq 'OTEL_SERVICE_NAME=csprng-ai' apps/ai/scripts/dev.sh && echo OK` → exit `0`, output `OK`; the file guard makes an absent exporter RED.
- [ ] **AC8 — No second log endpoint or credential. (R3)** Pass bar: `test -s apps/ai/src/otlp_logs.py && ! grep -Eq 'CSPRNG_.*LOG|LOKI_PUSH|OTEL_LOG_ENDPOINT|4317' apps/ai/src/otlp_logs.py && echo OK` → exit `0`, output `OK`; the file guard stops a vacuous green, and the exporter reads `OTEL_EXPORTER_OTLP_ENDPOINT` only.
- [ ] **AC9 — Python static gates. (R4)** Pass bar: `(cd apps/ai && uv run --no-sync ruff check src/otlp_logs.py tests/test_otlp_logs.py && uv run --no-sync mypy src/otlp_logs.py) && echo OK` → exit `0`, output `OK`.
- [ ] **AC10 — Documentation integrity. (R6)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet > tmp/tkt417b-doc-integrity.txt 2>&1; RC=$?; test "$RC" -eq 0; grep -q 'REGRESSION=0' tmp/tkt417b-doc-integrity.txt && echo OK` → exit `0`, output `OK`.
- [ ] **AC11 — Independent lead review recorded. (R6)** Pass bar: `sed -n '/^## Audit/,$p' docs/tickets/TKT-417b-ai-python-log-exporter.md | grep -Eq '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| [a-z-]*-lead \|.*grade A' && echo OK` → exit `0`, output `OK`; a non-author `-lead` files the `A`/`A+` grade.

## Verification

Cut-time bars (executed by the cutter; no services started):

```
AC1 ADR status                     → exit 0, OK
AC2 security sign-off row          → exit 1 (RED: unfiled)
AC3 license row + deps             → exit 1 (RED: no Python log SDK row)
AC4 exporter files + wiring        → exit 1 (RED: no files)
AC5 eight named pytest fixtures    → exit 1 (RED: no test file)
AC6 forbidden-literal scan         → exit 1 (RED: no production file)
AC7 resource identity              → exit 1 (RED: no production file)
AC8 no second endpoint             → exit 1 (RED: no production file)
AC9 ruff/mypy                      → exit 1 (RED: no files)
AC10 doc-integrity gate            → exit 0, REGRESSION=0
AC11 lead review row               → exit 1 (RED: Audit placeholder)
```

Close-time evidence is pasted here by the closing lead, including exactly one `- Evidence: COMPOSED_417B_OK <sha>` line carrying the landing SHA.

NO-LIVE-ACTIONS: no service, port-forward, Collector, Loki, vLLM or Grafana action by agents.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | — | To be filled at close | — |

## Files touched (TKT-417b)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-417b-ai-python-log-exporter.md` | 2026-11-29 | pending |
| `apps/ai/src/otlp_logs.py` | 2026-11-29 | pending |
| `apps/ai/tests/test_otlp_logs.py` | 2026-11-29 | pending |
| `apps/ai/src/__main__.py` | 2026-11-29 | pending |
| `apps/ai/pyproject.toml`, `apps/ai/uv.lock` | 2026-11-29 | pending |
| `docs/architecture/license-policy.md` | 2026-11-29 | pending |
| `docs/tickets/README.md` | 2026-11-29 | pending |

## Risks / open questions

- **SDK availability.** OTel Python SDK/exporter must be license-verified and pinned before import; no hand-rolled OTLP encoder is permitted.
- **Boot refusal in dev.** Without the Collector port-forward the AI runtime refuses to start its log export; this is ADR-006a D7.
- **Live visibility is user-run.** This child proves emission only; Grafana visibility under `csprng-ai` is the user's check.
- **Shared tree.** Stage only listed paths; foreign uncommitted work stays untouched.
