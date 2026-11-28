<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-006a: OTEL Collector at :4317 — one OTLP endpoint for Core traces and logs (lettered sibling of ADR-006)

- **Status:** draft
- **Tags:** devops, backend, security — devops owns the Collector workload, the Kustomize render and the Tilt retarget; backend owns Core's OTLP log exporter and endpoint wiring; security owns the redaction boundary and the fail-closed sink rule (max 3, most-specific first)
- **Date:** 2026-11-28
- **Linked ticket:** `docs/tickets/TKT-414-core-logs-via-otel-collector.md` — to be cut by the Supervisor; this ADR must be `accepted` before that ticket's implementation children are dispatched
- **Author:** architect · **Reviewers:** security, backend-lead, devops-lead — the tags name them; the author reviews none of its own ADR

> **Implementation gate (binding).** No implementation may start before the user accepts this ADR. `draft` and even `reviewed` are not permission to build: `docs/adr/README.md:12-13` puts `accepted` in the user's hands alone. No dev lane is dispatched, no Tilt/Kustomize/Go file is edited, and no ticket is promoted to enable work against this ADR until that acceptance exists. This lane does not prompt for it.

> **Amendment method.** This is a **lettered sibling** of the accepted `ADR-006-observability-stack.md`, not an edit to it. It supersedes the routing pins at `ADR-006:66` and `ADR-006:168` **by reference only**: the parent stays byte-frozen and `accepted`; its component choice, licenses, Grafana datasources and Mimir query path are untouched. ADR-006's "zero translation" claim described the pre-Collector topology and is no longer the live routing statement after this amendment is accepted.

## Purpose

The user ruled that Core server logs must reach the OTEL endpoint and be viewable in Grafana, choosing explicitly **"Collector at :4317"**: deploy an OTEL Collector that receives traces and logs on the standard OTLP endpoint, forwards traces to Tempo and logs to Loki. Today nothing listens as such a Collector — a ConfigMap declares the pipelines but no workload runs them — and Tilt's host port `4317` points straight at Tempo, which has no log pipeline. This ADR settles the single-endpoint topology, the Core-side log exporter, the redaction boundary, and the fail-closed posture before any of it is built.

## Audience

- **architect:** authors this ADR and owns the supersession-by-reference of ADR-006; not a reviewer of its own ADR.
- **security:** reviews the no-token/no-claim/no-PII attribute rule, the DEBUG-tier exclusion, and every fail-closed failure mode (D4, D7).
- **backend-lead:** reviews Core's OTLP log-exporter seam, the info-and-above filter, the dev/fullstack endpoint contract and hermetic testability (D3, D8).
- **devops-lead:** reviews the Collector Deployment/Service/config render, the Tilt `4317` retarget, and the two-mode parity (D1, D2, D5, D8).
- **backend-dev / devops-deploy:** implement only after user acceptance, through the children of TKT-414.
- **project-manager / Supervisor:** cut TKT-414 and its implementation children after acceptance; own the ADR index row and ticket index; no ticket is cut or flipped by this lane.

## Context

**The accepted stack predates a Collector.** ADR-006 (`accepted`) pins Loki, Tempo, Mimir and Grafana as the OSS dev observability stack (`ADR-006:13-20`) with Apache-2.0/AGPL provenance (`ADR-006:26-31`). Its routing pins are explicit: "OTLP gRPC receiver is on port 4317 ... which matches the core service's `OTEL_EXPORTER_OTLP_ENDPOINT` env var default (`localhost:4317`)" (`ADR-006:66`) and "Tempo accepts OTLP on 4317, matching the core service's configured exporter endpoint with zero translation" (`ADR-006:168`). Grafana's Loki datasource is `http://loki:3100` and Tempo's is `http://tempo:3100` (`ADR-006:139-144`); Grafana is exposed at localhost `3030` (`ADR-006:160`).

**The Collector exists only as a ConfigMap.** `infrastructure/kustomize/base/otel-collector-config.yaml:1-7` declares the OTLP gRPC receiver on `0.0.0.0:4317` and HTTP on `0.0.0.0:4318`; `:9-12` declares `batch`; `:14-22` declares `prometheus` (`:8889`), `loki` (`http://loki:3100/loki/api/v1/push`) and `jaeger` (`jaeger:14250`) exporters; `:24-37` wires `traces→jaeger`, `metrics→prometheus`, `logs→loki`. `infrastructure/kustomize/base/kustomization.yaml:38-40` consumes that file as a **ConfigMap generator** only. A repo-wide search found no Collector Deployment, DaemonSet or Service, and no scrape target for `8889` — the pipelines are declared but nothing runs them. The `jaeger:14250` exporter has no destination workload in the Kustomize tree, so the traces pipeline is orphaned.

**Tempo still owns the host endpoint today.** `infrastructure/kustomize/infra/observability/tempo.yaml:50-55` configures Tempo's OTLP gRPC/HTTP receivers on `4317`/`4318`, and its Service exposes `4317` (`:120-123`). `docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md:22` pins Tilt's host forward `localhost:4317` to the Tempo resource and Grafana's `3030:3000`; that ticket is `in-progress` and owns those Tilt strings. Loki serves push on `:3100` (`infrastructure/kustomize/infra/observability/loki.yaml:71-73`, Service `:155-180`) with `auth_enabled: true` at `:28`; the Collector's existing `loki` exporter (`otel-collector-config.yaml:17-18`) declares no tenant header, which is a verification item, not a ruling, here.

**Core exports traces only.** `apps/core/internal/server/server.go:99-121` builds an OTLP **trace** exporter against `cfg.OtelEndpoint` with `WithInsecure()`, batching and a `csprng-core` resource; `apps/core/internal/config/config.go:137` defaults `OTEL_EXPORTER_OTLP_ENDPOINT` to `localhost:4317`. A search of `apps/core` for an OTLP log exporter or log provider returns no hits. The in-package observability code carries a deliberately tiny span attribute allow-list (`apps/core/internal/observability/otel.go:10-39`), emits stage-boundary logs at Info (`apps/core/internal/observability/logs.go:10-22`) and hashed-vector detail at Debug (`:32-40`); neither is exported over OTLP today.

**The redaction tiers are prior, accepted decisions.** `docs/tickets/TKT-401-core-path-logging.md:22` (R3) forbids raw bearer/JWT/token, email, identifiers, Stripe references and external error prose in logs. `docs/tickets/TKT-409-core-debug-cause-logging.md:25` adds an always-on redacted WARN carrying only an outcome code, optional `request_id` and presence booleans; `:27` adds a **dev/test DEBUG-only** decoded-JWT-claim-map tier by user ruling; `:19` makes `DEBUG=1` in production FATAL at boot. Those tiers stay byte-unchanged; only their transport changes.

**License position.** `docs/architecture/license-policy.md:15` requires primary-source verification before adoption; the OTel Collector is already cleared Apache-2.0 at `:79`. There is **no registry row** for the OTel Go **log SDK** module, so its license and version pin are tagged `verify` below and assigned to a named owner with a trigger.

## Decision

**D1 — The Collector is the single OTLP endpoint on `4317` for both traces and logs.** Deploy an OTEL Collector workload receiving OTLP gRPC on `4317` (and HTTP on `4318` only as the already-declared receiver; no new port is introduced by this ADR). Core targets **one** endpoint, the Collector; the Collector forwards traces to Tempo and logs to Loki. Tempo's OTLP receiver stays configured (`tempo.yaml:50-55`) as the Collector's in-cluster destination, but Core no longer sends OTLP to Tempo directly and Tilt's host `4317` forward moves off the Tempo resource onto the Collector. This **supersedes ADR-006:66 and ADR-006:168 by reference only** (the "zero translation" pin) after acceptance; the parent is never edited. Reasoning: one endpoint keeps the exporter contract a single env var, gives logs a real intake, and puts translation/routing in one reviewed place instead of duplicating it in Core and in Tilt.

**D2 — Collector pipelines: traces → Tempo, logs → Loki, metrics dropped (explicit).** In the deployed Collector config, the `traces` pipeline uses an OTLP gRPC exporter to `tempo:4317`, **replacing the orphan `jaeger` exporter** at `otel-collector-config.yaml:19-22,26-29`; the `logs` pipeline keeps `loki` at `http://loki:3100/loki/api/v1/push` (`:17-18,34-37`); `batch` stays on both. The `metrics` pipeline and `prometheus` exporter (`:15-16,30-33`) are **dropped**: nothing scrapes `:8889` in the Kustomize tree and no Mimir remote-write receiver is declared (ADR-006:91-120), so adding one would introduce a new endpoint and substrate beyond this ruling; Core `/metrics` remains the accepted metrics path (ADR-006:169). No new credential, no new port, and **no high-cardinality labels**: Loki stream labels are limited to the closed resource set Core already emits (`service.name`, `service.version`, `server.go:110-114`) plus severity — never tenant, user, room, peer, claim or token values, and no labels derived from log bodies. The `auth_enabled: true` question at `loki.yaml:28` must be resolved by the deploy child with a tenant header if required; an unauthenticated push that is rejected must fail loudly, never be swallowed.

**D3 — Core's endpoint contract is unchanged; the log exporter is additive.** Native dev keeps `OTEL_EXPORTER_OTLP_ENDPOINT=localhost:4317` (`config.go:137`) with Tilt's host `4317` forward retargeted from Tempo to the Collector (the `TKT-413:22` strings are that ticket's property and are re-pointed by its successor, not edited here). Fullstack supplies the in-cluster Collector DNS (`otel-collector:4317`) through the environment/manifest; no Kubernetes service name is added to a Go code default (`docs/house-rules.md` forbidden rules). Add an OTLP **log** exporter to Core behind a seam: an in-memory/fake exporter for hermetic tests, a real OTLP exporter for the wired runtime, and an **Info-and-above** severity filter so Debug records cannot enter OTLP by construction. The implementation uses the OpenTelemetry Apache-2.0 SDK; the Go **log SDK module's** license and exact pin are tagged `verify` and registered before adoption (Deferred row 1). The native-dev file log remains the agents' direct access path and is not replaced.

**D4 — Redaction and DEBUG tiers are unchanged; claims never go over OTLP.** TKT-401 R3, the TKT-409 redacted always-on WARN, the dev-only decoded-claim DEBUG tier and the production `DEBUG=1` FATAL gate all stay byte-identical. The dev-only decoded JWT claim map from TKT-409's second amendment **MUST NOT** be shipped through OTLP — the Info-and-above filter excludes every DEBUG record, including that one; the redacted WARN carries no claim value and is not a vehicle for one. No token, bearer, signature, secret, credential, PII, tenant/user/room/peer identifier or decoded claim is ever an OTLP attribute or Loki label. The existing file log keeps the DEBUG tier for direct agent access; this ADR adds a transport, not a new diagnostic surface.

**D5 — Deployed (non-Tilt) cluster is deferred; this is a Tilt-dev topology change.** The authorization covers `setup-local --infra-only` and fullstack dev. No production/deployed-cluster rollout, HA, retention, TLS/mTLS, object store, credential or capacity decision is made here. Staging inherits shared infra through TKT-413's wiring; that inheritance is not a production claim and adds no new substrate beyond the Collector workload authorized here. A deployed-cluster adoption needs its own lettered amendment with security review.

**D6 — Alternatives rejected (with reasons).** (a) **Direct Loki HTTP push from Core** — rejected: it bypasses the single OTLP endpoint, hand-rolls Loki's push contract (including the tenant question at `loki.yaml:28`) inside Core, and splits translation between app and infra. (b) **Alloy/Promtail DaemonSet** — rejected: node-level collection is cluster scope, which D5 defers; Promtail is AGPL-3.0 and enters the waiver flow at `docs/architecture/license-policy.md:23`, while any Alloy tier must be verified and registered before adoption (`verify`, never asserted here). (c) **Tempo direct for logs** — rejected: Tempo is the trace backend (ADR-006:16, `:62-89`) with no log pipeline; logs sent there would not appear in Grafana's Loki datasource (`ADR-006:139-144`). (d) **Keeping the `jaeger` exporter** — rejected: its `jaeger:14250` target has no workload in the Kustomize tree, so traces would go to a dead sink.

**D7 — Exposure and fail-closed posture.** A missing/empty Collector endpoint, malformed config or a failed exporter **refuses log export at initialization** — it never warns and continues, never silently drops to a wrong sink, and never falls back to Tempo or a hardcoded address. The hermetic dev/test mode is a fake exporter behind the seam and is fail-closed against production: it must refuse to boot as the wired exporter when the environment is production. Failure produces a generic error with no token, claim, PII or target detail. No new port is opened (only the existing `4317`/`4318` receivers), no credential is introduced, and no PVC is added. Trust assumptions: in-cluster `tempo:4317` and `loki:3100` are reachable by service DNS, and the dev-only DEBUG gate at TKT-409 keeps dev claims off the export path.

**D8 — Enforcement surfaces are command-shaped; carriers are assigned by post-acceptance tickets.** Exact AC IDs are deliberately **not** asserted here: TKT-414 is to be cut by the Supervisor and its implementation children do not exist at draft time, so a resolving `TKT-NNN ACn` token would be a false witness. The post-acceptance children must pin these bars verbatim and give each a real AC:

### Enforcement surfaces

- **E1 — Hermetic Core log-export tests.** Pass bar shape: `cd apps/core && go test ./internal/observability -run '<named fake-exporter and negative-config fixtures>' -count=1` with a `go test -list` existence assertion in the same AC; fixtures run with an in-memory/fake OTLP exporter, no service, port, DSN or credential, cover Info-and-above vs Debug exclusion, missing/invalid endpoint refusal, and an adversarial token/claim/PII scan. **Carrier:** TKT-414 implementation children (cut by the Supervisor after acceptance; AC IDs assigned then).
- **E2 — Kustomize render of a real Collector.** Pass bar shape: `kubectl kustomize infrastructure/kustomize/overlays/infra | grep -qxF '  name: otel-collector'` plus an assertion that the rendered Collector config carries the `tempo:4317` trace exporter and the `loki:3100/loki/api/v1/push` log exporter and no `jaeger` exporter; text-only fallback if `kubectl` is absent. **Carrier:** TKT-414 implementation children (post-acceptance).
- **E3 — Tilt endpoint retarget in both modes.** Pass bar shape: a Tilt text assertion that host `4317` is pinned on the Collector `k8s_resource` and absent from Tempo's, in the shared block reachable by both infra-only and fullstack. **Carrier:** TKT-414 implementation children (post-acceptance).
- **E4 — ADR and doc gates.** Pass bar shape: `node scripts/gate-adr-review-integrity.mjs --staged`, `node scripts/gate-adr-citations.mjs --adr docs/adr/ADR-006a-otel-collector-at-4317.md --quiet`, and `node scripts/gate-doc-integrity.mjs --quiet` each exit `0` with zero REGRESSION findings. **Carrier:** TKT-414 implementation children (post-acceptance).

## Alternatives rejected

| Alternative | Why rejected |
| ----------- | ------------ |
| Core pushes logs straight to Loki's HTTP API | Bypasses the user's single-endpoint ruling; couples Core to Loki's push contract and tenant header; duplicates routing in app and infra (D6a). |
| Grafana Alloy / Promtail DaemonSet | Node-level collection is cluster scope (D5 deferred); Promtail AGPL-3.0 waiver flow; Alloy license `verify`, not registered (D6b). |
| Send logs to Tempo | Tempo is a trace backend with no log pipeline; Loki is Grafana's log datasource (D6c). |
| Keep the `jaeger` exporter for traces | `jaeger:14250` has no workload in the Kustomize tree — a dead sink (D6d). |
| Add a metrics pipeline to Mimir via the Collector | No declared remote-write receiver or `:8889` consumer; new endpoint/substrate beyond the ruling; Core `/metrics` already works (D2). |
| Let DEBUG claims ride the OTLP stream for diagnosis | Dev-only claim visibility is TKT-409's file-log tier; OTLP is Info-and-above and has a wider audience (D4). |

## Consequences

**Positive.** One exporter endpoint for traces and logs; logs become viewable in Grafana's Loki datasource; translation/routing lives in one reviewed config; the orphan `jaeger` and `prometheus` pipelines stop claiming destinations that do not exist; hermetic tests can prove the export contract without a cluster.

**Negative / cost.** One more workload on the laptop (Collector alongside four observability pods); Core gains a Go SDK dependency and an exporter lifecycle; the `4317` host forward changes owner from Tempo to Collector; the Loki tenant-header question must be settled by the deploy child before a push is assumed to work. ADR-006's "zero translation" sentence is now stale by reference — readers reach the correction through this sibling and the index row, not by editing the parent.

**Trust assumptions.** In-cluster DNS reaches `tempo:4317` and `loki:3100`; the production DEBUG gate at TKT-409 holds; no lane runs a service under this ADR (house rule 5 — the user runs `setup-local`/Tilt for live proof).

## Deferred

| Item | Owner | What it blocks | Trigger to revisit |
| ---- | ----- | -------------- | ------------------ |
| OTel Go log SDK module license + exact pin (tagged `verify`; collector itself is cleared at `docs/architecture/license-policy.md:79`) | research-analyst (gather) + backend-lead (adopt) + Supervisor (registry row) | Core's log-exporter implementation — no adoption before a GREEN registry row | Before the first implementation child imports the module |
| Loki `auth_enabled: true` tenant header on the collector push (`loki.yaml:28`) | devops-lead | Deploy child's collector config sign-off | When the deploy child renders the Collector config; fail closed if the push is rejected |
| Deployed (non-Tilt) cluster rollout, HA, TLS, retention (D5) | devops-lead | Any production use of this topology | First request to run this stack outside Tilt dev; needs a lettered amendment + security review |
| Metrics into Mimir through the Collector (D2) | devops-lead | Collector metrics pipeline re-enablement | A declared Mimir remote-write receiver and a named consumer for the exported metrics exist |
| `4318` HTTP receiver in the existing ConfigMap (`otel-collector-config.yaml:6-7`) | devops-lead | Removal or activation decision | A consumer needs OTLP/HTTP; it is not a new port and is untouched by this ADR |
| README index row for this ADR | project-manager | Discoverability (`docs/adr/README.md:3`) | Supervisor files the index row; this lane edits only its own ADR file |

## References

- [ADR-006 — Grafana Labs OSS observability stack](ADR-006-observability-stack.md) — parent; `:66` and `:168` superseded by reference only after acceptance
- [TEMPLATE](TEMPLATE.md) — ADR structure, review rubric slots, append-only decision log
- [README — lettered amendment rule, review loop, rubric, B− floor, 10-round cap](README.md) — review and acceptance governance
- [`otel-collector-config.yaml`](../../infrastructure/kustomize/base/otel-collector-config.yaml) — declared receivers, exporters and pipelines; ConfigMap only
- [`base/kustomization.yaml`](../../infrastructure/kustomize/base/kustomization.yaml) — consumes the config as a ConfigMap generator
- [`tempo.yaml`](../../infrastructure/kustomize/infra/observability/tempo.yaml) — OTLP receiver and Service on `4317`
- [`loki.yaml`](../../infrastructure/kustomize/infra/observability/loki.yaml) — push endpoint `:3100`, `auth_enabled: true`
- [`server.go`](../../apps/core/internal/server/server.go) — `initTracer` OTLP trace exporter
- [`config.go`](../../apps/core/internal/config/config.go) — `OTEL_EXPORTER_OTLP_ENDPOINT` default `localhost:4317`
- [`otel.go`](../../apps/core/internal/observability/otel.go) / [`logs.go`](../../apps/core/internal/observability/logs.go) — closed attribute allow-list and Info/Debug log tiers
- [TKT-413 — observability in shared infra, both modes](../../docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md) — owns the current `4317`/`3030:3000` Tilt strings
- [TKT-401 — core-path logging](../../docs/tickets/TKT-401-core-path-logging.md) / [TKT-409 — DEBUG cause and join-ticket tenant carrier](../../docs/tickets/TKT-409-core-debug-cause-logging.md) — redaction and DEBUG tiers
- [license-policy.md](../../docs/architecture/license-policy.md) — license-first rule, OTel Collector cleared row, waiver tiers

## Review rubric

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades the ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, with **`B−` as the floor**. Each reviewer grades **its own domain's half** and names that half; the overall grade is the **lowest** half grade.

One row per criterion the reviewer graded. **A bare letter with no finding is not a grade** — the third column is the evidence that sets it, and the reviewer audits its own grade.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context |  |  |
| B — Goal |  |  |
| C — Substance |  |  |
| D — Alternatives |  |  |
| E — Deferred |  |  |
| F — Exposure |  |  |

**Halves and the overall grade:** security — exposure/redaction half — <grade>; backend-lead — buildability half — <grade>; devops-lead — topology/deploy half — <grade>. **Overall: <grade>** (the lowest half grade; the floor is `B−`).

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |

No review round has run at draft. Append one row per round; `Status: reviewed` requires ACCEPT rows here. The verdict cell carries the grade and the half, and the disposition cell begins with the round's class token (`DESIGN` / `REACH` / `EXPRESS` / `PROPAGATE` / `MECHANIC` / `STALE`, with its count).

## Review rubric and round ledger

*Not applicable: zero rounds have run and the hard cap of 10 has not been reached. Add the per-round ledger only if the ADR passes the cap.*

## Decision log (append-only)

Record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row naming what it replaces.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Cut a lettered sibling ADR-006a at `draft` pinning an OTEL Collector as the single OTLP endpoint on `4317` for traces and logs, superseding ADR-006:66 and ADR-006:168 by reference only. | The user ruled "Collector at :4317" so Core logs reach the OTEL endpoint and are viewable in Grafana; ADR-006 is accepted and its routing pins describe the pre-Collector topology. A sibling preserves the parent byte-for-byte while making the new route discoverable. Tags `devops, backend, security` name the three reviewers (devops-lead, backend-lead, security); the author reviews none of its own ADR. No implementation starts before user acceptance, and TKT-414's implementation children are cut only after it. | Editing ADR-006 in place (rejected: breaks byte-frozen accepted status and line-number citations); a standalone non-lettered ADR (rejected: hides the supersession of the parent's routing pins); dispatching implementation before acceptance (rejected: `docs/adr/README.md:13` gives acceptance to the user alone). |
