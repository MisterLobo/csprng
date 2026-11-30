<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-417c — Signal Rust OTLP log exporter

- **Type:** feature
- **Priority:** P2
- **Tags:** devops, security, dx
- **Status:** draft
- **Responsible agent:** backend-dev (implementer accountable after dispatch; pre-flight gate pending)
- **Agents (lifecycle):** Supervisor — author/cutter and index row; security (D4/topology sign-off, pending); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`

## Goal

The Rust Signal runtime emits Info-and-above redacted logs as OTLP records to the already-accepted Collector endpoint, visible in Grafana under `service_name="csprng-signal"`. DEBUG/trace records — including the raw-cause tier owned by TKT-412 — stay in the local tracing subscriber; no credential, claim, identifier or raw error prose crosses OTLP. This child is lettered under [TKT-417](TKT-417-service-logs-via-otlp.md) and lands no ADR, Collector or Core change.

## Requirements

- **R1 — Closed export set.** The only fields crossing OTLP are resource `service.name` and `service.version`, record severity, a closed `outcome` token, a closed `operation` token and an already-redacted static message. Explicitly forbidden: token/bearer/JWT, claim value, email, UUID, tenant/user/room/peer id, Stripe reference, idempotency key, SQL text, raw external error prose and the DEBUG decoded-claim tier. Mirrors ADR-006a D4 and the TKT-401 R3 floor; adversarial sentinels live in the test target only. Supersedes: none
- **R2 — License-first.** No OTel Rust SDK/exporter crate is added before primary-source license verification and a GREEN (or recorded-waived) row exists in `docs/architecture/license-policy.md`. Supersedes: none
- **R3 — Resource identity and endpoint.** `service.name` is `csprng-signal` (the value already declared by `apps/signal/scripts/dev.sh`); the exporter reads `OTEL_EXPORTER_OTLP_ENDPOINT` from that same dev contract. No new port, host, credential or env name. Supersedes: none
- **R4 — Info-and-above and fail-closed boot.** The OTLP layer admits only `INFO` and above; `DEBUG`/`TRACE` remain local. Empty/malformed endpoint or exporter-construction failure refuses Signal boot with one generic diagnostic, as in TKT-414a; no warn-and-continue, no fallback sink. Supersedes: none
- **R5 — Hermetic proof.** All fixtures use a fake exporter behind a layer seam; no live Collector, Loki, NATS, DB or Tempo is required by the suite. The live Grafana check is user-run. Supersedes: none
- **R6 — ADR/security gate.** ADR-006a D4 redaction/topology review and a `security` lane sign-off are recorded in this ticket before dispatch; this family never edits the ADR without user acceptance. Supersedes: none

## Background / context

`apps/signal/scripts/dev.sh:37` exports `OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317` and `:38` sets `OTEL_SERVICE_NAME=csprng-signal`. `apps/signal/Cargo.toml` already pins `tracing 0.1` and `tracing-subscriber 0.3` (env-filter, json) and TKT-412 owns the DEBUG-cause subscriber; there is no OTel crate in the manifest. `apps/signal/src/bin/main.rs` installs the subscriber at boot. [ADR-006a](../adr/ADR-006a-otel-collector-at-4317.md) D2/D4 supplies the label and redaction limits; [TKT-414a](../tickets/TKT-414a-core-otlp-log-exporter.md) is the accepted pattern. TKT-412's DEBUG tier stays byte-identical — this child adds a second, filtered layer, never raises the local level.

## Scope

- In scope: new `apps/signal/src/observability/otlp_logs.rs`, new named test target `apps/signal/tests/rtc_otlp_logs.rs` plus its `[[test]]` entry in `apps/signal/Cargo.toml`, wiring in `apps/signal/src/bin/main.rs`, pinned OTel crates in `apps/signal/Cargo.toml` and `Cargo.lock`, the GREEN license registry row (filed by Supervisor), this ticket and its index row.
- Out of scope / non-goals: Core, Collector, Loki/Grafana config, Tilt/Kustomize, schema/migrations, proto, TKT-412's DEBUG-cause bytes, SFU/media behavior, live service start, deployed-cluster rollout.
- Interface boundaries:
  - `OTEL_EXPORTER_OTLP_ENDPOINT` and `OTEL_SERVICE_NAME` are owned by `apps/signal/scripts/dev.sh`; this child only reads them and adds no env name.
  - The Collector receiving `4317` is owned by TKT-414b; this child targets the endpoint and never edits infra.
  - ADR-006a owns topology/redaction; [TKT-417](TKT-417-service-logs-via-otlp.md) owns the family map; TKT-412 owns the local `tracing` subscriber and DEBUG tier, which this child consumes unchanged.
  - The `tracing` layer is the owned seam: a filtered OTLP layer sits beside the existing subscriber layer; no local log statement is rewritten.

## Implementation details

- `otlp_logs.rs` exposes `install_otlp_logging(endpoint: &str, service_name: &str) -> Result<OtlpGuard, OtlpError>` and a `Drop` impl that flushes the batch processor. It builds an OTel `LoggerProvider` with an OTLP gRPC log exporter and a `tracing` layer whose `Enabled`/`on_event` path admits only `INFO` and above; `DEBUG`/`TRACE` events return before any conversion. Construction errors (empty/whitespace/malformed endpoint or exporter build failure) return a typed error; `main.rs` maps it to one generic stderr diagnostic and exits non-zero before the server starts.
- Conversion is a single function with a fixed match over the pinned allowlist: resource `service.name`, `service.version`, severity, closed `outcome`, closed `operation`, static redacted message. Event fields not on that list are dropped by default; no format string from a log call site is forwarded as message text.
- Resource identity: `service.name = csprng-signal` from `OTEL_SERVICE_NAME`, defaulting to that same literal (the dev-script value); `service.version` is a fixed non-identifying build token. No K8s service name is invented.
- Exact test cases in the named target `rtc_otlp_logs` (fn names, no `#[ignore]`): `info_exports_closed_set`, `debug_records_never_export`, `empty_endpoint_refuses_boot`, `invalid_endpoint_refuses_boot`, `fake_exporter_refuses_production`, `adversarial_record_has_no_forbidden_value`, `diagnostic_has_no_endpoint_detail`, `resource_identity_is_csprng_signal`. Each drives an in-memory fake exporter behind a trait seam; no socket, NATS or DB.
- The fake exporter refuses production boot and is never the wired exporter.

## Prerequisites

- WHAT infra: none. Hermetic `cargo test -p signal --test rtc_otlp_logs` only; no venue, port or credential.
- WHO provisions it: no lane; the user runs live Grafana verification after dispatch and landing.
- STOP LINE: if the license row is not GREEN or the `security` sign-off row is absent, record the missing evidence and stop — no crate addition, no dispatch, no hand-rolled OTLP encoder.

## Plan

1. security + pre-flight lanes: file the D4/topology sign-off and execute every AC bar; no dispatch before both halves ACCEPT.
2. research-analyst/Supervisor + backend-lead: verify primary-source license evidence and file the GREEN Rust SDK row before any crate is added.
3. backend-dev: land the module, named test target, `main.rs` wiring and pinned crates under `Refs: TKT-417c`.
4. backend-testing: scoped Rust suite; backend-qa: fmt/check/clippy static gates.
5. QA gate (owner: testing + QA agents + team lead): scoped suite with coverage, static analysis and the independent lead code review (seven criteria, `A` floor) recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Add a filtered `tracing` layer beside the TKT-412 subscriber. | TKT-412's raw-cause DEBUG tier is byte-frozen; a second layer leaves it intact while giving OTLP its own level gate. | Raising the subscriber level (rejected: breaks TKT-412); rewriting every log call site (rejected: scope creep and drift). |
| 2026-11-29 | Named `[[test]]` target `rtc_otlp_logs`. | The repo's established Rust AC pattern uses named targets so a bar runs exactly one fixture file and fails closed when absent. | A `#[cfg(test)]` module inside `src` (rejected: no exact target selector); one giant lib test (rejected: unrelated reds mask the bar). |
| 2026-11-29 | Closed positive field set of six safe fields. | ADR-006a D2/D4 and TKT-414a constrain attributes; a fixed match with default-drop is mechanically checkable. | Forwarding all `tracing` fields (rejected: room/peer identifiers and raw causes); emitting formatted event messages (rejected: raw external error prose). |
| 2026-11-29 | Fail closed before the server starts. | ADR-006a D7 rejects warn-and-continue; a silent local-only Signal would leave the family's signal missing. | Lazy re-try after boot (rejected: fail-open); fallback to Tempo (rejected: wrong sink and new address). |

## Acceptance criteria

- [ ] **AC1 — ADR accepted. (R6)** Pass bar: `grep -Eq '^- \*\*Status:\*\* accepted' docs/adr/ADR-006a-otel-collector-at-4317.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC2 — Security sign-off recorded before dispatch. (R6)** Pass bar: `sed -n '/^## Decision log/,/^## Acceptance criteria/p' docs/tickets/TKT-417c-signal-rust-log-exporter.md | grep -Eq '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \|.*security.*ACCEPT' && echo OK` → exit `0`, output `OK`; the row is filed by the security lane, scoped to the Decision log.
- [ ] **AC3 — License GREEN row and pinned crates. (R2)** Pass bar: `row=$(grep -F '| OTel Rust log SDK' docs/architecture/license-policy.md); test -n "$row"; printf '%s\n' "$row" | grep -Eq '\|[[:space:]]*cleared[[:space:]]*\|' && grep -Fq 'opentelemetry_sdk' apps/signal/Cargo.toml && grep -Fq 'opentelemetry-otlp' apps/signal/Cargo.toml && echo OK` → exit `0`, output `OK`.
- [ ] **AC4 — Module, named target and wiring exist. (R3/R4)** Pass bar: `test -s apps/signal/src/observability/otlp_logs.rs && test -s apps/signal/tests/rtc_otlp_logs.rs && grep -Eq '^name = "rtc_otlp_logs"' apps/signal/Cargo.toml && grep -Fq 'OTEL_EXPORTER_OTLP_ENDPOINT' apps/signal/src/observability/otlp_logs.rs && grep -Fq 'install_otlp_logging' apps/signal/src/bin/main.rs && echo OK` → exit `0`, output `OK`.
- [ ] **AC5 — Hermetic fixture suite passes. (R1/R4/R5)** Pass bar (executed loop over the exact pinned fixtures): `printf '%s\n' 'info_exports_closed_set' 'debug_records_never_export' 'empty_endpoint_refuses_boot' 'invalid_endpoint_refuses_boot' 'fake_exporter_refuses_production' 'adversarial_record_has_no_forbidden_value' 'diagnostic_has_no_endpoint_detail' 'resource_identity_is_csprng_signal' | while IFS= read -r N; do out=$(cd apps/signal && cargo test -p signal --test rtc_otlp_logs "$N" -- --nocapture 2>&1) || { printf '%s\n' "$out"; exit 1; }; printf '%s\n' "$out" | grep -qE '^test result: ok\. 1 passed' || exit 1; done && echo OK` → exit `0`, output `OK`; an absent target fails cargo with exit 101 and the bar fails closed.
- [ ] **AC6 — Production source carries no forbidden literal. (R1)** Pass bar: `test -s apps/signal/src/observability/otlp_logs.rs && ! grep -Eqi 'jwt|bearer|claim|stripe|idempotency|select[[:space:]]|sql|password|secret|[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}' apps/signal/src/observability/otlp_logs.rs && echo OK` → exit `0`, output `OK`; the `test -s` guard stops an absent file from passing the negative grep vacuously, and sentinels are confined to the test target.
- [ ] **AC7 — Resource identity is pinned. (R3)** Pass bar: `test -s apps/signal/src/observability/otlp_logs.rs && grep -Fq 'csprng-signal' apps/signal/src/observability/otlp_logs.rs && grep -Fq 'OTEL_SERVICE_NAME=csprng-signal' apps/signal/scripts/dev.sh && echo OK` → exit `0`, output `OK`; the file guard makes an absent exporter RED.
- [ ] **AC8 — No second log endpoint or credential. (R3)** Pass bar: `test -s apps/signal/src/observability/otlp_logs.rs && ! grep -Eq 'CSPRNG_.*LOG|LOKI_PUSH|OTEL_LOG_ENDPOINT|4317' apps/signal/src/observability/otlp_logs.rs && echo OK` → exit `0`, output `OK`; the file guard stops a vacuous green, and the exporter reads `OTEL_EXPORTER_OTLP_ENDPOINT` only.
- [ ] **AC9 — Rust static gates. (R4)** Pass bar: `test -s apps/signal/src/observability/otlp_logs.rs && test -s apps/signal/tests/rtc_otlp_logs.rs && (cd apps/signal && cargo fmt --check -p signal && cargo check -p signal --tests && cargo clippy -p signal --tests) && echo OK` → exit `0`, output `OK`; the file guards stop a pre-existing green toolchain from passing before the deliverable exists.
- [ ] **AC10 — Documentation integrity. (R6)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet > tmp/tkt417c-doc-integrity.txt 2>&1; RC=$?; test "$RC" -eq 0; grep -q 'REGRESSION=0' tmp/tkt417c-doc-integrity.txt && echo OK` → exit `0`, output `OK`.
- [ ] **AC11 — Independent lead review recorded. (R6)** Pass bar: `sed -n '/^## Audit/,$p' docs/tickets/TKT-417c-signal-rust-log-exporter.md | grep -Eq '^\| [0-9]{4}-[0-9]{2}-[0-9]{2} \| [a-z-]*-lead \|.*grade A' && echo OK` → exit `0`, output `OK`; a non-author `-lead` files the `A`/`A+` grade.

## Verification

Cut-time bars (executed by the cutter; no services started):

```
AC1 ADR status                     → exit 0, OK
AC2 security sign-off row          → exit 1 (RED: unfiled)
AC3 license row + crates           → exit 1 (RED: no Rust log SDK row)
AC4 module/target/wiring           → exit 1 (RED: no files)
AC5 eight named Rust fixtures      → exit 1 (RED: no named target)
AC6 forbidden-literal scan         → exit 1 (RED: no production file)
AC7 resource identity              → exit 1 (RED: no production file)
AC8 no second endpoint             → exit 1 (RED: no production file)
AC9 fmt/check/clippy               → exit 1 (RED: no target in manifest)
AC10 doc-integrity gate            → exit 0, REGRESSION=0
AC11 lead review row               → exit 1 (RED: Audit placeholder)
```

Close-time evidence is pasted here by the closing lead, including exactly one `- Evidence: COMPOSED_417C_OK <sha>` line carrying the landing SHA.

NO-LIVE-ACTIONS: no service, port-forward, Collector, Loki, NATS, DB or Grafana action by agents.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | — | To be filled at close | — |

## Files touched (TKT-417c)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-417c-signal-rust-log-exporter.md` | 2026-11-29 | pending |
| `apps/signal/src/observability/otlp_logs.rs` | 2026-11-29 | pending |
| `apps/signal/tests/rtc_otlp_logs.rs` | 2026-11-29 | pending |
| `apps/signal/Cargo.toml`, `Cargo.lock` | 2026-11-29 | pending |
| `apps/signal/src/bin/main.rs` | 2026-11-29 | pending |
| `docs/architecture/license-policy.md` | 2026-11-29 | pending |
| `docs/tickets/README.md` | 2026-11-29 | pending |

## Risks / open questions

- **Crate availability.** OTel Rust crates must be license-verified and pinned before addition; no hand-rolled OTLP encoder is permitted.
- **Cargo.lock is shared.** Foreign lanes also touch the workspace lockfile; stage only this ticket's hunks with explicit pathspec or `git add -p`, never a blanket add.
- **Boot refusal in dev.** Without the Collector port-forward Signal refuses to start its log export; this is ADR-006a D7.
- **Live visibility is user-run.** This child proves emission only; Grafana visibility under `csprng-signal` is the user's check.
