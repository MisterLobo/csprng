<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-006a: OTEL Collector at :4317 — one OTLP endpoint for Core traces and logs (lettered sibling of ADR-006)

- **Status:** accepted (user, 2026-11-28)
- **Tags:** devops, backend, security — devops owns the Collector workload, the Kustomize render and the Tilt retarget; backend owns Core's OTLP log exporter and endpoint wiring; security owns the redaction boundary and the fail-closed sink rule (max 3, most-specific first)
- **Date:** 2026-11-28
- **Linked ticket:** `docs/tickets/TKT-414-core-logs-via-otel-collector.md` — to be cut by the Supervisor; this ADR must be `accepted` before that ticket's implementation children are dispatched
- **Ticket family (fold 2026-11-28):** `TKT-414`, `TKT-414a` and `TKT-414b` were cut at `d7e198cc`; the carriers below resolve to their unchecked AC tokens. The earlier "to be cut" sentence above is retained as historical.
- **Author:** architect · **Reviewers:** security, backend-lead, devops-lead — the tags name them; the author reviews none of its own ADR

> **Implementation gate (binding).** No implementation may start before the user accepts this ADR. `draft` and even `reviewed` are not permission to build: `docs/adr/README.md:12-13` puts `accepted` in the user's hands alone. No dev lane is dispatched, no Tilt/Kustomize/Go file is edited, and no ticket is promoted to enable work against this ADR until that acceptance exists. This lane does not prompt for it.

> **Amendment method.** This is a **lettered sibling** of the accepted `ADR-006-observability-stack.md`, not an edit to it. It supersedes the routing pins at `ADR-006:66` and `ADR-006:168` **by reference only**: the parent stays byte-frozen and `accepted`; its component choice, licenses, Grafana datasources and Mimir query path are untouched. ADR-006's "zero translation" claim described the pre-Collector topology and is no longer the live routing statement after this amendment is accepted.

- **Citation amendment pointer (by addition, 2026-11-28):** [Amendment 1](#amendment-1--citation-only-correction-2026-11-28-tkt-414b-6f8e1c3ec) supersedes the two pre-TKT-414b `base/` ConfigMap witnesses at `:33` with the post-landing `infrastructure/kustomize/infra/observability/` witnesses; this accepted ADR is otherwise byte-frozen — no decision, rule, grade, verdict or `Status` byte changes.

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

**The Collector exists only as a ConfigMap (pre-TKT-414b history).** `infrastructure/kustomize/base/otel-collector-config.yaml` lines 1-7 declares the OTLP gRPC receiver on `0.0.0.0:4317` and HTTP on `0.0.0.0:4318`; `:9-12` declares `batch`; `:14-22` declares `prometheus` (`:8889`), `loki` (`http://loki:3100/loki/api/v1/push`) and `jaeger` (`jaeger:14250`) exporters; `:24-37` wires `traces→jaeger`, `metrics→prometheus`, `logs→loki`. The `jaeger` hostname has no workload in the Kustomize tree, **although Tempo does expose a Jaeger receiver on `0.0.0.0:14250`** (`tempo.yaml:42-43`); the trace fix is an OTLP exporter to `tempo:4317`, not Jaeger-format forwarding to a dead hostname. `infrastructure/kustomize/base/kustomization.yaml` lines 38-40 consumes that file as a **ConfigMap generator** only. A repo-wide search found no Collector Deployment, DaemonSet or Service, and no scrape target for `8889` — the pipelines are declared but nothing runs them. The `jaeger:14250` exporter has no destination workload in the Kustomize tree, so the traces pipeline is orphaned. **Topology reachability (fold 2026-11-28):** Tilt loads `infrastructure/kustomize/overlays/infra` for infra-only at [Tiltfile:68](../../Tiltfile#L68) (staging loads `overlays/staging` at [Tiltfile:66](../../Tiltfile#L66)); fullstack additionally loads `base` at [Tiltfile:335](../../Tiltfile#L335) and the TURN manifest at [Tiltfile:389](../../Tiltfile#L389), but [overlays/infra/kustomization.yaml:17](../../infrastructure/kustomize/overlays/infra/kustomization.yaml#L17) inherits only `../../infra`. A Collector left under `base/` is therefore unreachable in infra-only — the workload, ConfigMap, Service and kustomization entries must live under `infrastructure/kustomize/infra/observability/`. **Citation status (by addition, 2026-11-28):** the two `base/` witnesses above are retained as history and are superseded at this line by [Amendment 1](#amendment-1--citation-only-correction-2026-11-28-tkt-414b-6f8e1c3ec), which carries the resolving citations.

**Tempo still owns the host endpoint today.** `infrastructure/kustomize/infra/observability/tempo.yaml:50-55` configures Tempo's OTLP gRPC/HTTP receivers on `4317`/`4318`, and its Service exposes `4317` (`:120-123`). `docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md:22` pins Tilt's host forward `localhost:4317` to the Tempo resource and Grafana's `3030:3000`; that ticket is `in-progress` and owns those Tilt strings. Loki serves push on `:3100` (`infrastructure/kustomize/infra/observability/loki.yaml:71-73`, Service `:155-180`) with `auth_enabled: true` at `:28`; the Collector's existing `loki` exporter (`otel-collector-config.yaml:17-18`) declares no tenant header, which is a verification item, not a ruling, here.

**"Core server log" means the package-level zap logger** at [server.go:73](../../apps/core/internal/server/server.go#L73); `git grep 'slog.SetDefault' apps/core` on 2026-11-28 returns only `*_test.go` files, so there is no runtime `slog.SetDefault` today.

**Core exports traces only.** `apps/core/internal/server/server.go:99-121` builds an OTLP **trace** exporter against `cfg.OtelEndpoint` with `WithInsecure()`, batching and a `csprng-core` resource; `apps/core/internal/config/config.go:137` defaults `OTEL_EXPORTER_OTLP_ENDPOINT` to `localhost:4317`. A search of `apps/core` for an OTLP log exporter or log provider returns no hits. The in-package observability code carries a deliberately tiny span attribute allow-list (`apps/core/internal/observability/otel.go:10-39`), emits stage-boundary logs at Info (`apps/core/internal/observability/logs.go:10-22`) and hashed-vector detail at Debug (`:32-40`); neither is exported over OTLP today.

**The redaction tiers are prior, accepted decisions.** `docs/tickets/TKT-401-core-path-logging.md:22` (R3) forbids raw bearer/JWT/token, email, identifiers, Stripe references and external error prose in logs. `docs/tickets/TKT-409-core-debug-cause-logging.md:25` adds an always-on redacted WARN carrying only an outcome code, optional `request_id` and presence booleans; `:27` adds a **dev/test DEBUG-only** decoded-JWT-claim-map tier by user ruling; `:19` makes `DEBUG=1` in production FATAL at boot. Those tiers stay byte-unchanged; only their transport changes.

**License position.** `docs/architecture/license-policy.md:15` requires primary-source verification before adoption; the OTel Collector is already cleared Apache-2.0 at `:79`. There is **no registry row** for the OTel Go **log SDK** module, so its license and version pin are tagged `verify` below and assigned to a named owner with a trigger.

## Decision

**D1 — The Collector is the single OTLP endpoint on `4317` for both traces and logs.** Deploy an OTEL Collector workload receiving OTLP gRPC on `4317` (and HTTP on `4318` only as the already-declared receiver; no new port is introduced by this ADR). Core targets **one** endpoint, the Collector; the Collector forwards traces to Tempo and logs to Loki. Tempo's OTLP receiver stays configured (`tempo.yaml:50-55`) as the Collector's in-cluster destination, but Core no longer sends OTLP to Tempo directly and Tilt's host `4317` forward moves off the Tempo resource onto the Collector. The deployed workload, its ConfigMap and its Service live under `infrastructure/kustomize/infra/observability/` and are added to that kustomization, so [overlays/infra/kustomization.yaml:17](../../infrastructure/kustomize/overlays/infra/kustomization.yaml#L17) loads them in both infra-only ([Tiltfile:68](../../Tiltfile#L68)) and fullstack ([Tiltfile:335](../../Tiltfile#L335)); a `base/`-only placement would be unreachable in infra-only. This **supersedes ADR-006:66 and ADR-006:168 by reference only** (the "zero translation" pin) after acceptance; the parent is never edited. Reasoning: one endpoint keeps the exporter contract a single env var, gives logs a real intake, and puts translation/routing in one reviewed place instead of duplicating it in Core and in Tilt.

**D2 — Collector pipelines: traces → Tempo, logs → Loki, metrics dropped (explicit).** In the deployed Collector config, the `traces` pipeline uses an OTLP gRPC exporter to `tempo:4317`, **replacing the orphan `jaeger` exporter** at `otel-collector-config.yaml:19-22,26-29`; the `logs` pipeline keeps `loki` at `http://loki:3100/loki/api/v1/push` (`:17-18,34-37`); `batch` stays on both. The `metrics` pipeline and `prometheus` exporter (`:15-16,30-33`) are **dropped**: nothing scrapes `:8889` in the Kustomize tree and a repo-wide `git grep -n -i 'remote_write' -- infrastructure/kustomize` on 2026-11-28 returned **0 hits** (replacing the earlier ADR-006:91-120 derivation), so adding a remote-write receiver would introduce a new endpoint and substrate beyond this ruling; Core `/metrics` remains the accepted metrics path (ADR-006:169). No new credential, no new port, and **no high-cardinality labels**: Loki stream labels are limited to the closed resource set Core already emits (`service.name`, `service.version`, `server.go:110-114`) plus severity — never tenant, user, room, peer, claim or token values, and no labels derived from log bodies. The `auth_enabled: true` question at `loki.yaml:28` must be resolved by the deploy child with a tenant header if required; an unauthenticated push that is rejected must fail loudly, never be swallowed.

**D3 — Core's endpoint contract is unchanged; the log exporter is additive.** Native dev keeps `OTEL_EXPORTER_OTLP_ENDPOINT=localhost:4317` (`config.go:137`) with Tilt's host `4317` forward retargeted from Tempo to the Collector (the `TKT-413:22` strings are that ticket's property and are re-pointed by its successor, not edited here). Fullstack supplies the in-cluster Collector DNS (`otel-collector:4317`) through the environment/manifest; no Kubernetes service name is added to a Go code default (`docs/house-rules.md` forbidden rules). Both-mode reachability is the Context evidence: staging loads `overlays/staging` at [Tiltfile:66](../../Tiltfile#L66), infra-only loads `overlays/infra` at [Tiltfile:68](../../Tiltfile#L68), fullstack additionally loads `base` at [Tiltfile:335](../../Tiltfile#L335) and TURN at [Tiltfile:389](../../Tiltfile#L389), and [overlays/infra/kustomization.yaml:17](../../infrastructure/kustomize/overlays/infra/kustomization.yaml#L17) inherits only `../../infra`. Add an OTLP **log** exporter to Core behind a seam: an in-memory/fake exporter for hermetic tests, a real OTLP exporter for the wired runtime, and an **Info-and-above** severity filter so Debug records cannot enter OTLP by construction. The Info-and-above filter sits at a **separate `zapcore.Core` / `LevelEnabler`** (e.g. `zapcore.NewTee` with an Info-enabler on the export leg), **not at a `WriteSyncer`** — a writer-level filter cannot see record levels before serialization. The implementation uses the OpenTelemetry Apache-2.0 SDK; the Go **log SDK module's** license and exact pin are tagged `verify` and registered before adoption (Deferred row 1). The native-dev file log remains the agents' direct access path and is not replaced.

**D4 — Redaction and DEBUG tiers are unchanged; claims never go over OTLP.** TKT-401 R3, the TKT-409 redacted always-on WARN, the dev-only decoded-claim DEBUG tier and the production `DEBUG=1` FATAL gate all stay byte-identical. The dev-only decoded JWT claim map from TKT-409's second amendment **MUST NOT** be shipped through OTLP — the Info-and-above filter excludes every DEBUG record, including that one; the redacted WARN carries no claim value and is not a vehicle for one. No token, bearer, signature, secret, credential, PII, tenant/user/room/peer identifier or decoded claim is ever an OTLP attribute or Loki label. The filter is the D3 `zapcore.Core`/`LevelEnabler` boundary, not a `WriteSyncer`; DEBUG/slog claim records stay in the local package-level zap logger at [server.go:73](../../apps/core/internal/server/server.go#L73), and there is no runtime `slog.SetDefault` to divert them ([git grep 2026-11-28]: only test files). The existing file log keeps the DEBUG tier for direct agent access; this ADR adds a transport, not a new diagnostic surface.

**D5 — Deployed (non-Tilt) cluster is deferred; this is a Tilt-dev topology change.** The authorization covers `setup-local --infra-only` and fullstack dev. No production/deployed-cluster rollout, HA, retention, TLS/mTLS, object store, credential or capacity decision is made here. Collector manifests belong under `infrastructure/kustomize/infra/observability/` and are loaded through [overlays/infra/kustomization.yaml:17](../../infrastructure/kustomize/overlays/infra/kustomization.yaml#L17) in **both** infra-only ([Tiltfile:68](../../Tiltfile#L68)) and fullstack ([Tiltfile:335](../../Tiltfile#L335)); a `base/`-only placement is unreachable in infra-only. Staging inherits shared infra through TKT-413's wiring; that inheritance is not a production claim and adds no new substrate beyond the Collector workload authorized here. A deployed-cluster adoption needs its own lettered amendment with security review.

**D6 — Alternatives rejected (with reasons).** (a) **Direct Loki HTTP push from Core** — rejected: it bypasses the single OTLP endpoint, hand-rolls Loki's push contract (including the tenant question at `loki.yaml:28`) inside Core, and splits translation between app and infra. (b) **Alloy/Promtail DaemonSet** — rejected: node-level collection is cluster scope, which D5 defers; Promtail is AGPL-3.0 and enters the waiver flow at `docs/architecture/license-policy.md:23`, while any Alloy tier must be verified and registered before adoption (`verify`, never asserted here). (c) **Tempo direct for logs** — rejected: Tempo is the trace backend (ADR-006:16, `:62-89`) with no log pipeline; logs sent there would not appear in Grafana's Loki datasource (`ADR-006:139-144`). (d) **Keeping the `jaeger` exporter** — rejected: the `jaeger` hostname has no workload in the Kustomize tree; Tempo does have a Jaeger receiver at `14250` ([tempo.yaml:42-43](../../infrastructure/kustomize/infra/observability/tempo.yaml#L42-L43)), but forwarding Jaeger-format traces to a dead hostname is not the chosen OTLP route (D1/D2).

**D7 — Exposure and fail-closed posture.** A missing/empty Collector endpoint, malformed config or a failed exporter **refuses log export at initialization** — it never warns and continues, never silently drops to a wrong sink, and never falls back to Tempo or a hardcoded address. The hermetic dev/test mode is a fake exporter behind the seam and is fail-closed against production: it must refuse to boot as the wired exporter when the environment is production. This is a **HARD FAIL at initialization**: no warn-and-continue (the live precedent is [server.go:1011](../../apps/core/internal/server/server.go#L1011)), no fallback sink, no Tempo fallback and no hardcoded address. Failure produces one generic stderr diagnostic with no token, claim, PII, target, endpoint or exporter detail. Whole-decision exposure: one OTLP intake serves both traces and logs, so an absent Collector means Core refuses to start its log export rather than silently shipping one signal; in native dev the absent host-forward target and in fullstack the absent `otel-collector:4317` DNS both take that same hard-fail path. The fake exporter is test-only and must refuse to boot as the wired exporter in production. No new port is opened (only the existing `4317`/`4318` receivers), no credential is introduced, and no PVC is added. Trust assumptions: in-cluster `tempo:4317` and `loki:3100` are reachable by service DNS, and the dev-only DEBUG gate at TKT-409 keeps dev claims off the export path.

**D8 — Enforcement surfaces are command-shaped; carriers are assigned by post-acceptance tickets.** Exact AC IDs are deliberately **not** asserted here: TKT-414 is to be cut by the Supervisor and its implementation children do not exist at draft time, so a resolving `TKT-NNN ACn` token would be a false witness. **Fold 2026-11-28:** the children now exist — `TKT-414`, `TKT-414a` and `TKT-414b` were cut at `d7e198cc` — and the carriers below resolve to their unchecked AC tokens; the earlier "children do not exist" sentence is retained as historical reasoning about the original draft cut. The children must pin these bars verbatim and give each a real AC:

### Enforcement surfaces

- **E1 — Hermetic Core log-export tests.** Pass bar shape: `cd apps/core && go test ./internal/observability -run 'TestOTLPLog' -count=1` with a `go test -list` existence assertion in the same AC; fixtures run with an in-memory/fake OTLP exporter, no service, port, DSN or credential, cover Info-and-above vs Debug exclusion, missing/invalid endpoint refusal, exporter-construction hard fail, the fake exporter's production boot refusal, and an adversarial token/claim/PII scan. **Carrier:** `TKT-414a AC3`; **Carrier:** `TKT-414a AC4`.
- **E2 — Kustomize render of a real Collector.** Pass bar: `kubectl kustomize infrastructure/kustomize/overlays/infra | grep -qxF '  name: otel-collector'` plus assertions that the Deployment/ConfigMap/Service are sourced under `infrastructure/kustomize/infra/observability/`, that the rendered config carries the `tempo:4317` trace exporter and the `loki:3100/loki/api/v1/push` log exporter and no `jaeger` exporter; text-only fallback if `kubectl` is absent. This is the overlays/infra path loaded in both infra-only ([Tiltfile:68](../../Tiltfile#L68)) and fullstack ([Tiltfile:335](../../Tiltfile#L335)). **Carrier:** `TKT-414b AC2`.
- **E3 — Tilt endpoint retarget in both modes.** Pass bar: a Tilt text assertion that host `4317` is pinned on the Collector `k8s_resource` and absent from Tempo's, in the shared block reachable by both infra-only ([Tiltfile:68](../../Tiltfile#L68)) and fullstack ([Tiltfile:335](../../Tiltfile#L335)); `base/`-only manifests are not loaded in infra-only ([Tiltfile:389](../../Tiltfile#L389) is TURN only). **Carrier:** `TKT-414b AC4`.
- **E4 — ADR and doc gates.** Pass bar: `node scripts/gate-adr-review-integrity.mjs --staged`, `node scripts/gate-adr-citations.mjs --adr docs/adr/ADR-006a-otel-collector-at-4317.md --quiet`, and `node scripts/gate-doc-integrity.mjs --quiet` each exit `0` with zero REGRESSION findings. **Carrier:** `TKT-414b AC7`. All three gate commands resolve in that AC (`TKT-414b AC7`); the earlier `TKT-414 AC4` carrier is superseded by addition.

## Alternatives rejected

| Alternative | Why rejected |
| ----------- | ------------ |
| Core pushes logs straight to Loki's HTTP API | Bypasses the user's single-endpoint ruling; couples Core to Loki's push contract and tenant header; duplicates routing in app and infra (D6a). |
| Grafana Alloy / Promtail DaemonSet | Node-level collection is cluster scope (D5 deferred); Promtail AGPL-3.0 waiver flow; Alloy license `verify`, not registered (D6b). |
| Send logs to Tempo | Tempo is a trace backend with no log pipeline; Loki is Grafana's log datasource (D6c). |
| Keep the `jaeger` exporter for traces | `jaeger:14250` has no workload in the Kustomize tree — a dead sink (D6d). |
| Keep the `jaeger` exporter for traces — round-2 clarification (supersedes the row above by addition) | The unresolved `jaeger` hostname has no Service; Tempo has a Jaeger receiver at `tempo.yaml:42-43`. The ruling still replaces it with OTLP to `tempo:4317` (Context `:33`, D6d `:57`); the original row is retained as landed history. |
| Add a metrics pipeline to Mimir via the Collector | No declared remote-write receiver or `:8889` consumer; new endpoint/substrate beyond the ruling; Core `/metrics` already works (D2). |
| Let DEBUG claims ride the OTLP stream for diagnosis | Dev-only claim visibility is TKT-409's file-log tier; OTLP is Info-and-above and has a wider audience (D4). |
| Warn-and-continue on OTLP exporter failure | Rejected: the live precedent at [server.go:1011](../../apps/core/internal/server/server.go#L1011) warns and continues without tracing; copying it for logs would silently lose the only signal this ADR adds. D7 requires a hard initialization refusal and one generic diagnostic. |

## Consequences

**Positive.** One exporter endpoint for traces and logs; logs become viewable in Grafana's Loki datasource; translation/routing lives in one reviewed config; the orphan `jaeger` and `prometheus` pipelines stop claiming destinations that do not exist; hermetic tests can prove the export contract without a cluster.

**Negative / cost.** One more workload on the laptop (Collector alongside four observability pods); Core gains a Go SDK dependency and an exporter lifecycle; the `4317` host forward changes owner from Tempo to Collector; the Loki tenant-header question must be settled by the deploy child before a push is assumed to work. ADR-006's "zero translation" sentence is now stale by reference — readers reach the correction through this sibling and the index row, not by editing the parent.

**Trust assumptions.** In-cluster DNS reaches `tempo:4317` and `loki:3100`; the production DEBUG gate at TKT-409 holds; no lane runs a service under this ADR (house rule 5 — the user runs `setup-local`/Tilt for live proof).

## Deferred

| Item | Owner | What it blocks | Trigger to revisit |
| ---- | ----- | -------------- | ------------------ |
| OTel Go log SDK module license + exact pin, owned by `TKT-414a` (tagged `verify`; collector itself is cleared at `docs/architecture/license-policy.md:79`) | research-analyst (gather) + backend-lead (adopt) + Supervisor (files the GREEN registry row) | Core's log-exporter implementation — no adoption before a GREEN registry row | Before the first implementation child imports the module |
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

## Prior-round rubric (round 1)

The rubric (`docs/adr/README.md` → *The review rubric and the round cap*) grades the ADR on six criteria — **A Context · B Goal · C Substance · D Alternatives · E Deferred · F Exposure** — on the house scale `A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F`, with **`B−` as the floor**. Each reviewer grades **its own domain's half** and names that half; the overall grade is the **lowest** half grade.

One row per criterion the reviewer graded. **A bare letter with no finding is not a grade** — the third column is the evidence that sets it, and the reviewer audits its own grade.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context (`security`) | B | Prior redaction citations resolve; Mimir no-remote-write claim was re-derived from ADR-006 and is now a dated `git grep` result. |
| B — Goal (`security`) | A | Single-endpoint topology and redaction boundary clearly stated. |
| C — Substance (`security`) | C | PROPAGATE/REACH: carrier tokens, hard-fail sink rule and topology placement did not reach enforceable bars; folded into E1–E4 and D7. |
| D — Alternatives (`security`) | B | Alternatives argued; warn-and-continue on exporter failure was missing and is now rejected with `server.go:1011`. |
| E — Deferred (`security`) | A | License row names gather/adopt/registry owners and a GREEN-row-before-import trigger. |
| F — Exposure (`security`) | C | One intake for both signals and absent-Collector failure modes were not stated per mode; D7 now hard-fails in both. |
| A — Context (`backend-lead`) | B | Core trace-only and package-level zap logger are cited; runtime `slog.SetDefault` absence now evidenced by `git grep`. |
| B — Goal (`backend-lead`) | A | Additive log exporter and unchanged endpoint contract are explicit. |
| C — Substance (`backend-lead`) | C | REACH ×6: fake-exporter refusal, zapcore-level seam, carriers and gate bars were unresolved; now carried in D3/D4/E1/E4. |
| D — Alternatives (`backend-lead`) | A | Direct Loki push and DEBUG-over-OTLP rejections carry reasons. |
| E — Deferred (`backend-lead`) | A | Log SDK license/pin owner reconciled with TKT-414a and GREEN-row gate retained. |
| F — Exposure (`backend-lead`) | B | Hard fail at initialization is pinned; one generic diagnostic with no target/token detail. |
| A — Context (`devops-lead`) | A | Tilt/overlay anchors resolve at `Tiltfile:66,68,335,389` and `overlays/infra/kustomization.yaml:17`. |
| B — Goal (`devops-lead`) | A | Both-mode topology stated as the goal. |
| C — Substance (`devops-lead`) | C | REACH/MECHANIC: `base/`-only placement unreachable in infra-only; E2/E3 now render and assert the overlays/infra path. |
| D — Alternatives (`devops-lead`) | A | DaemonSet, metrics pipeline and Jaeger exporters each carry a reason. |
| E — Deferred (`devops-lead`) | A | Loki tenant header and `4318` rows retained with owners and triggers. |
| F — Exposure (`devops-lead`) | B | No new port or substrate; absent Collector now fails closed in both dev modes. |

**Halves and the overall grade:** security — exposure/redaction half — C; backend-lead — buildability half — C; devops-lead — topology/deploy half — C. **Overall: C** (the lowest half grade; the floor is `B−`, not cleared).

## Review rubric (round 2)

Round-2 grades by criterion; prior rubric rows are unchanged. Each row carries the grade that reviewer set for THAT criterion.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| A — Context (`security`) | A | Non-blocking PROPAGATE/STALE/MECHANIC residuals only; dated citations resolve. |
| B — Goal (`security`) | A | Single-endpoint and redaction goal unchanged and unambiguous. |
| C — Substance (`security`) | A− | Hard-fail, seam and carriers verified; one non-blocking propagation residual. |
| D — Alternatives (`security`) | A− | Warn-and-continue rejection present; minor stale wording residual. |
| E — Deferred (`security`) | A | License and tenant-header owners/triggers intact. |
| F — Exposure (`security`) | A | One intake, hard fail in both dev modes, generic diagnostic. |
| A — Context (`backend-lead`) | B | Local carry defects in anchors and duplicated evidence; no new substance gap. |
| B — Goal (`backend-lead`) | A | Endpoint contract and additive exporter clear. |
| C — Substance (`backend-lead`) | B | Local STALE/MECHANIC carry defects; gate command E4 carrier misaddressed. |
| D — Alternatives (`backend-lead`) | A | Alternatives argued with reasons. |
| E — Deferred (`backend-lead`) | A | TKT-414a license ownership reconciled. |
| F — Exposure (`backend-lead`) | A− | Fail-closed posture holds; small local propagation residual. |
| A — Context (`devops-lead`) | A | Tilt/overlay anchors resolve. |
| B — Goal (`devops-lead`) | A | Both-mode topology stated. |
| C — Substance (`devops-lead`) | B+ | E4 carrier misaddressed; AC4/plan string mismatch; D3 anchors missing — all now carried by addition. |
| D — Alternatives (`devops-lead`) | A | Topology alternatives argued. |
| E — Deferred (`devops-lead`) | A | Deferred rows retained. |
| F — Exposure (`devops-lead`) | A | No new port or substrate; absent Collector fails closed. |

**Halves and the overall grade:** security — A−; backend-lead — B; devops-lead — B+. **Overall: B** (lowest half grade; `B−` floor cleared). Devops returned REQUEST-CHANGES on two mechanical items, so `Status` stays `draft` until those are folded and re-reviewed.

**Final re-read (2026-11-28):** all three halves ACCEPT — security A−, backend-lead B, devops-lead B+; **Overall B** (lowest half grade; B− floor cleared). Three rounds used, cap not approached. The preceding REQUEST-CHANGES sentence is retained as round-2 history.

## Review rubric

Final consolidated record after the round-3 targeted re-read; the earlier round-1 and round-2 tables remain in the record above. Each row carries the final grade that reviewer set for that criterion.

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| **A — Context** | A− | security final re-read; dated citations and anchors resolve. |
| **B — Goal** | A | security: single-endpoint and redaction goal clear. |
| **C — Substance** | A− | security: carriers and hard-fail posture verified. |
| **D — Alternatives** | A− | security: warn-and-continue and Jaeger alternatives argued. |
| **E — Deferred** | A | security: license and tenant-header owners/triggers intact. |
| **F — Exposure** | A | security: one intake, hard fail in both dev modes, generic diagnostic. |
| **A — Context** | B | backend: local carry defects resolved; no new substance gap. |
| **B — Goal** | A | backend: endpoint contract and additive exporter clear. |
| **C — Substance** | B | backend: E4 carrier repointed to `TKT-414b AC7`; gate bars resolve. |
| **D — Alternatives** | A | backend: alternatives argued with reasons. |
| **E — Deferred** | A | backend: TKT-414a license ownership reconciled. |
| **F — Exposure** | A− | backend: fail-closed posture holds. |
| **A — Context** | A | devops: Tilt/overlay anchors resolve. |
| **B — Goal** | A | devops: both-mode topology stated. |
| **C — Substance** | B+ | devops: E4 carrier and AC4/plan pin corrected; D3 anchors added. |
| **D — Alternatives** | A | devops: topology alternatives argued. |
| **E — Deferred** | A | devops: Deferred rows retained. |
| **F — Exposure** | A | devops: no new port/substrate; absent Collector fails closed. |

**Halves and the overall grade:** security — A−; backend-lead — B; devops-lead — B+. **Overall: B** (lowest half grade; `B−` floor cleared). Three rounds used, 10-round cap not approached.

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-28 | `security` | REQUEST-CHANGES — security half, grade C | PROPAGATE ×5, REACH ×2, EXPRESS ×1, STALE ×1, DESIGN ×1 — carrier tokens, hard-fail sink rule and topology placement propagated into E1–E4/D7; zapcore-level seam expressed; stale Mimir/Jaeger wording corrected; warn-and-continue alternative rejected. |
| 2026-11-28 | `backend-lead` | REQUEST-CHANGES — buildability half, grade C | REACH ×6, PROPAGATE ×2, MECHANIC ×2 — fake-exporter refusal, carrier tokens, gate bars, logger seam and production hard fail now carried in D3/D4/E1/E4; TKT-414 child AC tokens verified; no code touched. |
| 2026-11-28 | `devops-lead` | REQUEST-CHANGES — devops half, grade C | REACH ×3, MECHANIC ×1, PROPAGATE ×2 — Collector manifests moved in scope to `infrastructure/kustomize/infra/observability/`, E2/E3 render and assert the overlays/infra path in both modes; Tilt anchors cited. |
| 2026-11-28 | `security` | ACCEPT — security half, grade A− | PROPAGATE ×1, STALE ×1, MECHANIC ×1 — non-blocking residuals |
| 2026-11-28 | `backend-lead` | ACCEPT — buildability half, grade B | MECHANIC ×2, STALE ×2, PROPAGATE ×1, REACH ×1 — local carry defects |
| 2026-11-28 | `devops-lead` | REQUEST-CHANGES — devops half, grade B+ | MECHANIC ×2, PROPAGATE ×1 — E4 carrier misaddressed; AC4/plan string mismatch; D3 anchors |
| 2026-11-28 | `devops-lead` | ACCEPT — devops half, grade B+ | NONE ×0 — E4 carrier repointed to TKT-414b AC7 and AC4 dependency pin byte-matched to plan; prior ACCEPTs stand |

Round 1 ran on 2026-11-28 with three REQUEST-CHANGES verdicts (overall C); round 2 returned security ACCEPT A−, backend-lead ACCEPT B and devops-lead REQUEST-CHANGES B+. This draft records both rounds. Append one row per round; `Status: reviewed` requires ACCEPT rows here. The verdict cell carries the grade and the half, and the disposition cell begins with the round's class token (`DESIGN` / `REACH` / `EXPRESS` / `PROPAGATE` / `MECHANIC` / `STALE`, with its count).

## Review rubric and round ledger

*Two rounds have run; the hard cap of 10 has not been approached. Add the per-round ledger only if the ADR passes the cap.*

## Decision log (append-only)

Record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row naming what it replaces.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Cut a lettered sibling ADR-006a at `draft` pinning an OTEL Collector as the single OTLP endpoint on `4317` for traces and logs, superseding ADR-006:66 and ADR-006:168 by reference only. | The user ruled "Collector at :4317" so Core logs reach the OTEL endpoint and are viewable in Grafana; ADR-006 is accepted and its routing pins describe the pre-Collector topology. A sibling preserves the parent byte-for-byte while making the new route discoverable. Tags `devops, backend, security` name the three reviewers (devops-lead, backend-lead, security); the author reviews none of its own ADR. No implementation starts before user acceptance, and TKT-414's implementation children are cut only after it. | Editing ADR-006 in place (rejected: breaks byte-frozen accepted status and line-number citations); a standalone non-lettered ADR (rejected: hides the supersession of the parent's routing pins); dispatching implementation before acceptance (rejected: `docs/adr/README.md:13` gives acceptance to the user alone). |
| 2026-11-28 | Fold round-1 REQUEST-CHANGES (overall C) into the draft by addition; keep `Status: draft`. | Three reviewers graded C; every item was deduped into concrete carriers: resolving `TKT-414/AC4`, `TKT-414a/AC3,AC4` and `TKT-414b/AC2,AC4` tokens; Collector manifests under `infrastructure/kustomize/infra/observability/` reachable from overlays/infra in both Tilt modes; info-only filter at a `zapcore.Core`/`LevelEnabler`, not a `WriteSyncer`; hard-fail initialization with one generic diagnostic; dated `git grep` evidence for Mimir and corrected `jaeger:14250` wording; warn-and-continue rejected; license owner reconciled with TKT-414a. | **Rewrite existing rows** (rejected: append-only). **Ship with placeholder carriers** (rejected: gate F2). **Set `reviewed`/`accepted`** (rejected: all three halves REQUEST-CHANGES and acceptance is user-only). |
| 2026-11-28 | Fold round-2 verdicts into the draft by addition; keep `Status: draft` pending devops re-review. | security ACCEPT A− and backend-lead ACCEPT B are recorded with their non-blocking residuals; devops-lead REQUEST-CHANGES B+ named two mechanical propagation defects. E4 now carries `TKT-414b AC7` (the AC holding all three gate commands); the Jaeger alternative is superseded by a clarifying row that retains the original; D2's duplicated dated `git grep` sentence is removed; D3 now repeats the both-mode Tilt/overlay anchors. Hard-fail D7, NewTee seam, license owners, topology and all Deferred rows are unchanged. | **Rewrite prior rows** (rejected: append-only record). **Set `reviewed`** (rejected: devops REQUEST-CHANGES). **Touch tickets/Tilt/Kustomize** (rejected: Supervisor owns those lanes). |
| 2026-11-28 | Promote `Status: draft → reviewed` after unanimous round-3 ACCEPT; add the ADR index row with status `reviewed`. | security ACCEPT A−, backend-lead ACCEPT B and devops-lead ACCEPT B+ were returned at one HEAD (`27917f60`); overall B clears the B− floor and three rounds were used. No gate was skipped: `gate-adr-review-integrity.mjs --staged`, `gate-adr-citations.mjs --adr … --quiet` and `gate-doc-integrity.mjs --quiet` all passed. `accepted` remains user-only; ACs in the TKT-414 children stay unticked until their own close. | **Set `accepted`** (rejected: user-only). **Promote before unanimous ACCEPT** (rejected: review loop step 4). **Tick child ACs here** (rejected: their owners close them). |
| 2026-11-28 | User acceptance: "accept ADR-006a" (verbatim ruling, 2026-11-28); flip `Status: reviewed → accepted (user, 2026-11-28)` and mirror the index row. | Three review rounds concluded with security A−, buildability B and devops B+ (overall B, B− floor cleared); no gate was skipped. ADR-006's zero-translation pin at `:66`/`:168` stays byte-frozen and is superseded by reference only. TKT-414 children may now enter draft-ticket pre-flight; their ACs stay unticked until each child closes, and this ADR does not dispatch implementation lanes. | **Agent-set acceptance** (rejected: `accepted` is user-only per `docs/adr/README.md:13`). **Editing ADR-006** (rejected: accepted parent is byte-frozen). **Ticking child ACs or dispatching here** (rejected: owned by their own lanes). |

## Amendment 1 — citation-only correction (2026-11-28, TKT-414b `6f8e1c3ec`)

- **Status and form.** ADR-006a remains **`accepted (user, 2026-11-28)`**. This is a **carrier-level correction by addition**, not a verdict-level amendment: `docs/adr/README.md:3` routes verdict-level amendments to lettered siblings with their own lifecycle, while this one changes no decision, rule, grade, verdict or status — it only restores the resolution of two `file:line` witnesses after TKT-414b moved the ConfigMap. It therefore uses the repo's in-file by-addition form for accepted ADRs (`ADR-012f:401`, `ADR-012e:375`, `ADR-018b:155`, `ADR-033:265`). No decision D1–D8, rubric cell, verdict, grade, Deferred row or earlier decision-log row is rewritten; the only changes to the frozen body are one added pointer line, and on `:33` a history label, a pointer sentence, and the two stale `path:line` tokens de-escalated to prose (`path` + "lines 1-7" / "lines 38-40") so the historical sentence stays as history and is no longer read as a live witness.

- **The superseded clause and why it broke.** The Context paragraph at `ADR-006a:33` recorded the orphan ConfigMap at `infrastructure/kustomize/base/otel-collector-config.yaml` lines 1-7 and its ConfigMap-generator entry at `infrastructure/kustomize/base/kustomization.yaml` lines 38-40. TKT-414b's implementation commit `6f8e1c3ec` deleted the former file and removed the latter entry, moving the ConfigMap to `infrastructure/kustomize/infra/observability/`. `node scripts/gate-adr-citations.mjs --adr docs/adr/ADR-006a-otel-collector-at-4317.md --quiet` then reported `C1-MISSING` (deleted path) and `C1-OUT-OF-RANGE` (the base kustomization is now 37 lines) — REGRESSION=2 — blocking `TKT-414b AC7`. The historical sentence remains in Context as pre-landing history (with a history label and its two stale witness tokens de-escalated to prose); only its live witness role moves here.

- **Corrected citations (resolved against the tree at HEAD).**
  - ConfigMap declaration: `infrastructure/kustomize/infra/observability/otel-collector.yaml:11-14`.
  - Receivers, processors and exporters: `infrastructure/kustomize/infra/observability/otel-collector.yaml:21-41`.
  - Traces and logs pipelines: `infrastructure/kustomize/infra/observability/otel-collector.yaml:45-54`.
  - Kustomize entry: `infrastructure/kustomize/infra/observability/kustomization.yaml:11`.

### Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Correct the two stale `base/` ConfigMap witnesses on this ADR's `:33` by addition, add one acceptance-pointer line, and record the corrected `infra/observability` citations above; keep ADR-006a `accepted (user, 2026-11-28)` with every decision, rule, grade, verdict and status token unchanged. | TKT-414b `6f8e1c3ec` moved the ConfigMap into `infrastructure/kustomize/infra/observability/otel-collector.yaml` and removed the `base/` generator entry, so the two Context witnesses failed the citation gate as REGRESSION=2 and blocked `TKT-414b AC7`. The citation gate checks the named ADR's live sections against the working tree, so the correction has to resolve in ADR-006a itself; the in-file by-addition form is the repo's accepted-ADR precedent for carrier-level corrections. The old line numbers stay in the sentence as history (prose form, not a `path:line` witness), and this row names the superseded clause by line. | **A lettered sibling** (rejected: `docs/adr/README.md:3` reserves it for verdict-level amendments with their own lifecycle; no verdict, bound or status changed here). **Editing `ADR-006-observability-stack.md`** (rejected: accepted parent is byte-frozen and never held these citations). **Deleting the historical sentence** (rejected: it is the pre-landing evidence for D2, D5 and D6). **Restoring the deleted `base/` manifest or generator entry** (rejected: Kustomize is TKT-414b's slice, not this ADR's). **Editing any decision, rule, grade, verdict or status** (rejected: citation-only correction; acceptance is user-only). |
