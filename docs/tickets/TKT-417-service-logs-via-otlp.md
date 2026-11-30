<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-417 — Remaining service logs via OTLP Collector → Loki → Grafana

- **Type:** feature
- **Priority:** P2
- **Tags:** devops, security, dx
- **Status:** draft
- **Responsible agent:** Supervisor (ADR/security routing and pre-flight; child dispatch is user-only)
- **Agents (lifecycle):** Supervisor — author/cutter and index rows; security (ADR-006a D4 redaction/topology ACCEPT, pending); backend-lead / frontend-lead (per-runtime code review, pending); devops-qa (final doc-integrity gate, pending); team leads (child and parent closes, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`

## Goal

Gateway, AI, Signal and Ops emit **Info-and-above redacted** logs through the existing OTEL Collector at `4317` to Loki, viewable in Grafana under `service_name` values `csprng-gateway`, `csprng-ai`, `csprng-signal` and `csprng-ops`. This is the completion of the log-export path begun for Core by [TKT-414a](../tickets/TKT-414a-core-otlp-log-exporter.md): the endpoint, Collector and topology are already accepted; this family adds four runtime-specific exporters, one scoped child per runtime. This parent lands **no code**; it owns the goal, the child map, the closed-field boundary and the composed close.

## Requirements

- **R1 — ADR/security gate before dispatch.** [ADR-006a](../adr/ADR-006a-otel-collector-at-4317.md) is `accepted`; its D4 redaction/topology rule and a `security` lane ACCEPT are recorded in each child before that child is dispatched. This family never edits the ADR without a user acceptance ruling. Supersedes: none
- **R2 — Four scoped children.** `417a` owns Node/NestJS Gateway, `417b` owns Python AI, `417c` owns Rust Signal, `417d` owns .NET Ops; each child is one lane with one close bar and its own hermetic ACs. Supersedes: none
- **R3 — One endpoint, known identity.** Every child reuses `OTEL_EXPORTER_OTLP_ENDPOINT` from that runtime's `apps/<service>/scripts/dev.sh` and reports `service.name = csprng-<service>`; no new port, host, credential or env name. Supersedes: none
- **R4 — Closed redaction set.** Only the small positive field set pinned in each child crosses OTLP: resource `service.name`/`service.version`, severity, a closed outcome token, a closed operation token and an already-redacted static message. No token/bearer/JWT, claim value, email, UUID, tenant/user/room/peer id, Stripe reference, idempotency key, SQL text, raw external error prose or DEBUG decoded-claim tier. Supersedes: none
- **R5 — Hermetic proof, user-run live check.** Child suites use fake exporters with no cluster, DB, Tempo or Loki; the user runs the live Grafana `service_name` check. Supersedes: none
- **R6 — Parent is documentation-only.** This parent changes no runtime code, manifest, dependency, schema or wire format; it closes only on its composed ACs and four closed children. Supersedes: none

## Background / context

[TKT-414](../tickets/TKT-414-core-logs-via-otel-collector.md) and its children settled the single OTLP intake: the Collector receives on `4317`, forwards logs to Loki, and Core exports Info-and-above records with a closed attribute set. [ADR-006a](../adr/ADR-006a-otel-collector-at-4317.md) D2 restricts Loki stream labels to the closed resource set plus severity, and D4 forbids claims, tokens, PII and identifiers on the OTLP path. The other four runtimes already define `OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317` and `OTEL_SERVICE_NAME=csprng-<service>` in their dev scripts but ship no log exporter. Live verification on 2026-11-29 showed Core logs in Loki under `service_name="csprng-core"`, with no data for the other four services — the gap this family closes.

## Scope

- In scope: this parent file, the four lettered child tickets, their five index rows, and the composed close evidence.
- Out of scope / non-goals: runtime code, SDK pins, license registry rows, Collector/Grafana config changes, ADR edits, deployed-cluster or production rollout, live service starts by agents, metrics ingestion.
- Interface boundaries:
  - [ADR-006a](../adr/ADR-006a-otel-collector-at-4317.md) owns the accepted 4317 topology, label limit and redaction rule; this family consumes it and never rewrites it.
  - [TKT-414](../tickets/TKT-414-core-logs-via-otel-collector.md)/[TKT-414a](../tickets/TKT-414a-core-otlp-log-exporter.md) own Core's exporter and the Collector wiring; the children copy the *pattern* (fake seam, Info gate, closed set) but do not touch Core, the Collector or TKT-414's files.
  - Each child owns its own runtime package files and dev script's env contract; no child owns another child's files.

## Child map

| Child | Scope | Owner | Status | Landing SHA |
| ----- | ----- | ----- | ------ | ----------- |
| [TKT-417a](TKT-417a-gateway-node-log-exporter.md) | Node/NestJS Gateway OTLP log exporter + fake-exporter Jest suite | backend-dev | draft | pending |
| [TKT-417b](TKT-417b-ai-python-log-exporter.md) | Python AI OTLP log exporter + fake-exporter pytest suite | backend-dev | draft | pending |
| [TKT-417c](TKT-417c-signal-rust-log-exporter.md) | Rust Signal OTLP log exporter + named fake-exporter test target | backend-dev | draft | pending |
| [TKT-417d](TKT-417d-ops-dotnet-log-exporter.md) | .NET Ops OTLP log exporter + fake-exporter xUnit facts | backend-dev | draft | pending |

Parent closes only when all four children close.

## Implementation details

- This parent commits **no code, dependency, manifest or config**; its artifact is the map and boundaries above. All runtime-level pins live in the children.
- The close-time convention is one evidence line per child in that child's `## Verification`: `- Evidence: COMPOSED_417A_OK <sha>` (and `417B`, `417C`, `417D`), where `<sha>` is a 7–40 hex landing SHA. The parent's AC2 requires all four children at `Status: done`; no bare token in the map can satisfy it.
- Wave plan: 417a + 417b in wave 1 (both Node/Python package seams), 417c + 417d in wave 2 (Rust/.NET package seams), max two in flight; each child closes on its own ACs alone and forward order constrains START only.
- The exported field set is a **positive allowlist** in every child; [TKT-401 R3](../tickets/TKT-401-core-path-logging.md) remains a denylist and is inherited as a floor, never rewritten.

## Prerequisites

- No live infra for the parent. ADR-006a is already `accepted`; each child needs its own `security` ACCEPT row and a GREEN license registry row before its implementation lane is dispatched.
- STOP LINE: if the ADR status gate or a child's security ACCEPT is absent, do not dispatch that child — record the missing evidence and stop.

## Plan

1. Supervisor: cut parent + four children and mirror five index rows (this change).
2. Pre-flight (per child): two read-only lanes execute every AC bar; `security` files the D4/topology ACCEPT; fix and re-review until ACCEPT, max 10 passes. No dispatch before both halves ACCEPT.
3. Implementers (per child, after user dispatch): land exporter + fake-exporter tests + license row; testing/QA run the scoped suite and static gates.
4. Team leads: independent `A`-floor code review and close each child; the parent's composed ACs are re-run and the parent closes last.
5. QA gate (owner: testing + QA agents + team lead): each child's scoped suite with coverage, static analysis for its runtime, and the independent lead code review (seven criteria, `A` floor) recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | One parent with four lettered children, one per runtime. | The user chose "All four in one family"; each runtime has a different SDK, package manager and test runner, so one lane/close bar per runtime keeps each slice independently landable and gateable. | One monolithic numeric ticket (rejected: four distinct toolchains in one close bar); four unrelated numeric tickets (rejected: no shared ADR/security gate or composed proof). |
| 2026-11-29 | Priority P2 for all five tickets. | P2 orders this work below the accepted ADR's live-path correctness work but above speculative observability; priority never overrides the QA gate or the ADR/security dispatch gate. | P1 (rejected: no live data-integrity defect); P3 (rejected: understates the user-required completion of the observability path). |
| 2026-11-29 | Parent stays `draft` and lands no code. | The parent's ACs are metadata/document gates; its children carry all runnable proof. Closing the parent on anything less than four `done` children would let green parts pass as a working whole. | Parent `open`/`in-progress` at cut (rejected: pre-flight has not ACCEPTed); code in parent (rejected: four separate lanes own the SDK seams). |
| 2026-11-29 | Closed positive field set inherited from TKT-414a, not a denylist. | ADR-006a D2/D4 limits labels and forbids identifiers/claims; a positive set is mechanically checkable while [TKT-401 R3](../tickets/TKT-401-core-path-logging.md) stays a denylist floor. | Copying the message body verbatim (rejected: raw external error prose); adding request/tenant identifiers for correlation (rejected: UUID and tenant-id ban). |
| 2026-11-29 | Two waves of two, forward order only. | Max two concurrent slices limits shared-tree interleave; contracts (license row + security ACCEPT) are resolved before either wave starts. | Four at once (rejected: four package-manager lockfiles and staging hazards); strictly serial waves (rejected: no dependency between Node/Python seams). |

## Acceptance criteria

- [ ] **AC1 — ADR accepted at cut. (R1)** Pass bar: `grep -Eq '^- \*\*Status:\*\* accepted' docs/adr/ADR-006a-otel-collector-at-4317.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC2 — Four children resolve to `Status: done`. (R2/R6)** Pass bar: `for f in docs/tickets/TKT-417a-gateway-node-log-exporter.md docs/tickets/TKT-417b-ai-python-log-exporter.md docs/tickets/TKT-417c-signal-rust-log-exporter.md docs/tickets/TKT-417d-ops-dotnet-log-exporter.md; do test -s "$f" || exit 1; grep -Eq '^- \*\*Status:\*\* done' "$f" || exit 1; done && echo OK` → exit `0`, output `OK`.
- [ ] **AC3 — No forbidden value shapes in this family's tickets. (R4)** Pass bar: `! grep -REqi 'eyJ[A-Za-z0-9_-]{8,}\.|Bearer[[:space:]]+[A-Za-z0-9._-]{8,}|[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}|(sk|pk)_(live|test)_[A-Za-z0-9]{6,}|whsec_[A-Za-z0-9]{6,}' docs/tickets/TKT-417-service-logs-via-otlp.md docs/tickets/TKT-417a-gateway-node-log-exporter.md docs/tickets/TKT-417b-ai-python-log-exporter.md docs/tickets/TKT-417c-signal-rust-log-exporter.md docs/tickets/TKT-417d-ops-dotnet-log-exporter.md && echo OK` → exit `0`, output `OK`. This checks **value shapes**, never the rule words in R1, so the tickets cannot self-red for naming the forbidden classes.
- [ ] **AC4 — Documentation integrity. (R6)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet > tmp/tkt417-doc-integrity.txt 2>&1; RC=$?; test "$RC" -eq 0; grep -q 'REGRESSION=0' tmp/tkt417-doc-integrity.txt && echo OK` → exit `0`, output `OK`.

## Verification

Cut-time bars (executed by the cutter; no services, no live cluster):

```
AC1 grep ADR status                 → exit 0, OK (ADR-006a accepted)
AC2 four child status greps         → exit 1 (RED: children are draft, no done)
AC3 forbidden-value-shape scan      → exit 0, OK (no value shapes at cut)
AC4 doc-integrity gate              → exit 0, REGRESSION=0
```

Close-time evidence is pasted here by the closing lead: four `- Evidence: COMPOSED_417<A|B|C|D>_OK <sha>` lines, one per child, plus the re-run outputs of AC1–AC4.

NO-LIVE-ACTIONS: no service, port-forward, cluster or dashboard action by this lane.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | — | To be filled at close | — |

## Files touched (TKT-417)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-417-service-logs-via-otlp.md` | 2026-11-29 | pending |
| `docs/tickets/TKT-417a-gateway-node-log-exporter.md` | 2026-11-29 | pending |
| `docs/tickets/TKT-417b-ai-python-log-exporter.md` | 2026-11-29 | pending |
| `docs/tickets/TKT-417c-signal-rust-log-exporter.md` | 2026-11-29 | pending |
| `docs/tickets/TKT-417d-ops-dotnet-log-exporter.md` | 2026-11-29 | pending |
| `docs/tickets/README.md` | 2026-11-29 | pending |
| `docs/sessions/2026-11-29.md` | 2026-11-29 | pending |

## Risks / open questions

- **Dispatch is user-only.** Pre-flight ACCEPT on all five tickets does not authorize implementation; each wave needs an explicit user ruling.
- **Live proof is user-run.** Agents never start services, port-forward or restart the Collector/Loki; Grafana visibility under each `service_name` is verified by the user.
- **License rows are unwritten.** None of the four runtime SDK/license rows exists at cut; a child cannot import anything until its row is verified GREEN by primary source and filed.
- **Shared tree.** Stage only the paths named above; foreign uncommitted work is never staged, reverted or amended here.
