<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Core server logs via OTEL Collector → Loki → Grafana under Tilt

- **Type:** feature
- **Priority:** P1
- **Tags:** devops, backend, dx
- **Status:** draft
- **Responsible agent:** Supervisor (ADR routing and pre-flight; child dispatch is user-only and blocked on ADR-006a acceptance)
- **Agents (lifecycle):** Supervisor — author/cutter and index rows; architect — ADR-006a author (pending); backend-dev (child 414a implementer, pending); devops-deploy (child 414b implementer, pending); devops-qa (testing + QA gates, pending); backend-lead / devops-lead (closers, pending)
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

## Goal

Core's server log records reach the **single OTEL endpoint on `localhost:4317`** and are viewable in Grafana through Loki: an OTEL Collector receives OTLP traces + logs, forwards traces to Tempo and logs to Loki. Native-dev agents keep the direct file log at `apps/core/logs/core-debug.log` (DEBUG mode only). This is a **Tilt-dev** topology change; deployed-cluster log shipping stays deferred.

## Requirements

- **R1 — ADR gate.** [ADR-006a](../../docs/adr/ADR-006a-otel-collector-at-4317.md) must reach `accepted` before any child is dispatched; it supersedes ADR-006's zero-translation pin by reference only. Supersedes: none.
- **R2 — Five scoped children.** `TKT-414a` owns Core's OTLP log exporter; `TKT-414b` owns the Collector Deployment/config and Tilt wiring; `TKT-414c` owns the Loki memberlist join target (absorbs the former TKT-415); `TKT-414d` owns the read-only Grafana Postgres datasource and SQL panels; `TKT-414e` owns Bun SQL-query duration spans. This parent lands no code. Supersedes: none.
- **R3 — One endpoint.** Core keeps `OTEL_EXPORTER_OTLP_ENDPOINT=localhost:4317` in native dev; the Tilt host port-forward retargets from Tempo to Collector. Fullstack Core uses the in-cluster Collector service. Supersedes: none.
- **R4 — Redaction inherited.** TKT-401 R3 is a **denylist** (`TKT-401:22`); TKT-409's DEBUG-only decoded claims are unchanged. Only the closed attribute set pinned in TKT-414a is exported, Info-and-above, with no claim/token/PII attribute crossing OTLP. Supersedes: none.
- **R5 — No cluster shipper.** No Alloy/Promtail/Fluent Bit DaemonSet; no deployed-cluster manifests; no new PVC, credential or host port other than reusing 4317. Supersedes: none.
- **R6 — Live proof by user.** Agents run hermetic/grep/render bars; the user runs the Grafana dashboard smoke check. Supersedes: none.

## Background / context

TKT-413 made Loki/Tempo/Mimir/Grafana start in both Tilt modes and exposed `localhost:4317` (Tempo) and Grafana `localhost:3030` (`3030:3000`), but added no log-ingest path. [`infrastructure/kustomize/base/otel-collector-config.yaml`](../infrastructure/kustomize/base/otel-collector-config.yaml) already declares OTLP receivers on 4317/4318 and a `logs → loki` pipeline, but is a **ConfigMap with no Deployment**, and its traces exporter still targets an undeployed `jaeger`. Core exports traces directly via `otlptracegrpc` (`apps/core/internal/server/server.go:100-109`) with no log exporter. The user explicitly chose "Collector at :4317" over direct Loki push and over a cluster log shipper.

## Scope

- In scope: this parent, the three child tickets, their index rows, and the ADR link.
- Out of scope: cluster deployment, Alloy/Promtail, changes to TKT-401/409 log content or the native-dev file log, new credentials/PVCs, live service starts by agents.
- Interface boundaries:
  - [ADR-006](../docs/adr/ADR-006-observability-stack.md) owns component choice; [ADR-006a](../../docs/adr/ADR-006a-otel-collector-at-4317.md) owns the collector topology; children implement it after acceptance.
  - [TKT-413](../tickets/TKT-413-observability-in-shared-infra-both-modes.md) owns Grafana/Loki/Tempo manifests and host ports; child 414b retargets only the 4317 forward and adds the Collector workload.
  - [TKT-401](../tickets/TKT-401-core-path-logging.md)/[TKT-409](../tickets/TKT-409-core-debug-cause-logging.md) own emitted log content; child 414a consumes it without widening the allowlist.

## Child map

| Child | Scope | Owner | Status | Landing SHA |
| ----- | ----- | ----- | ------ | ----------- |
| [TKT-414a](TKT-414a-core-otlp-log-exporter.md) | Core OTLP log exporter + hermetic tests | backend-dev | draft | pending |
| [TKT-414b](TKT-414b-otel-collector-tilt-wiring.md) | Collector Deployment/config + Tilt 4317 retarget + ports note | devops-deploy | draft | pending |
| [TKT-414c](TKT-414c-loki-memberlist-join.md) | Loki memberlist join target — one-line `join_members` fix (absorbs the former TKT-415) | devops-deploy | done | d6c7beb48 |
| [TKT-414d](TKT-414d-grafana-postgres-datasource.md) | Grafana Postgres datasource — read-only role + Secret-backed password + non-PII SQL panels | devops-deploy | draft | pending |
| [TKT-414e](TKT-414e-bun-query-span-instrumentation.md) | Bun SQL-query duration spans — observation-only hook, closed attributes, bounded emission | backend-dev | draft | pending |

Parent closes only when all five children close.

## Implementation details

- This parent commits **no code**; its deliverable is the goal, child map and boundary. The three children pin their own file-level contracts in their `## Implementation details` sections.
- ADR-006a must be `accepted` before any child is dispatched; the parent's AC1 is the mechanical gate for that.
- The 4317 endpoint value is inherited from `apps/core/internal/config/config.go:137` (`OTEL_EXPORTER_OTLP_ENDPOINT`, default `localhost:4317`); neither child invents a second log endpoint.
- TKT-401's redaction allowlist and TKT-409's DEBUG-only claim tier are consumed as opaque rules; this family never widens them.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | OTEL Collector on 4317 carries both traces and logs; ADR-006a amendment first. | User ruling; ADR-006:66/:168 pins Tempo's zero-translation 4317 endpoint, which this supersedes by reference. | Direct Loki push (rejected by user); Tempo as log sink (rejected: traces backend); no collector (rejected: logs have no OTLP consumer). |
| 2026-11-28 | Deployed cluster deferred; Tilt-only wiring. | User ruling: focus on observability in Tilt, keep native-dev file log. | Alloy DaemonSet (rejected: cluster scope deferred); host-side curl shipper (rejected: misses fullstack Tilt). |
| 2026-11-28 | Register TKT-414c in the child map and widen the parent close bar to all three children. | The lettered child was cut after the family closed; the independent lifecycle reviewer found the parent's child map named only 414a/414b and "both children close", so the child's parent pointer and the auto-promotion family status cell had no carrier. Registered at `draft` with SHA `pending`; the row flips with the child's status at promotion. | Leaving the parent map at two rows (rejected: false pointer and no status-cell carrier); renumbering the fix to a new numeric ticket (rejected: user ruled 414c is the surviving ID and 415 is freed). |
| 2026-11-29 | Register TKT-414d (Grafana Postgres datasource) and TKT-414e (Bun query duration spans); widen R2, the child map and AC2 to five children. | User asked why 414d was skipped and chose Tempo spans with no SQL text for query-duration instrumentation. Both new children are Grafana/Core observability work in this family; the Grafana SQL ticket was renumbered from standalone TKT-417 to 414d so the lettering is contiguous, and the Bun hook work is cut as 414e. ADR-006a's span allowlist amendment and the ADR-006a topology ruling for a direct DB→Grafana path are hard pre-flight gates; this parent edits no ADR. | Standalone numeric tickets (rejected: user prefers the 414 family); keeping three children (rejected: false parent pointer for the two new children). |

## Acceptance criteria

- [ ] **AC1 — ADR accepted before dispatch. (R1)** Pass bar: `grep -Eq '^- \*\*Status:\*\* accepted' docs/adr/ADR-006a-otel-collector-at-4317.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC2 — All five children closed. (R2)** Pass bar: `grep -Fq 'Status: done' docs/tickets/TKT-414a-core-otlp-log-exporter.md && grep -Fq 'Status: done' docs/tickets/TKT-414b-otel-collector-tilt-wiring.md && grep -Fq 'Status: done' docs/tickets/TKT-414c-loki-memberlist-join.md && grep -Fq 'Status: done' docs/tickets/TKT-414d-grafana-postgres-datasource.md && grep -Fq 'Status: done' docs/tickets/TKT-414e-bun-query-span-instrumentation.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC3 — No cluster shipper / native file log intact. (R3/R5)** Pass bar: `! grep -Rqs 'kind: DaemonSet' infrastructure/kustomize/infra/observability && grep -Fq 'core-debug.log' apps/core/scripts/dev.sh && echo OK` → exit `0`, output `OK`.
- [ ] **AC4 — Doc integrity. (R4)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`.

## Files touched (TKT-414)

| Path | Change | Landing SHA |
| ---- | ------ | ----------- |
| `docs/tickets/TKT-414-core-logs-via-otel-collector.md` | re-scoped parent | pending |
| `docs/tickets/TKT-414a-core-otlp-log-exporter.md` | child cut | pending |
| `docs/tickets/TKT-414b-otel-collector-tilt-wiring.md` | child cut | pending |
| `docs/tickets/TKT-414c-loki-memberlist-join.md` | child cut | d6c7beb48 |
| `docs/tickets/TKT-414d-grafana-postgres-datasource.md` | child cut | pending |
| `docs/tickets/TKT-414e-bun-query-span-instrumentation.md` | child cut | pending |
| `docs/tickets/README.md` | index rows | pending |

## Verification

_To be filled at close._

NO-LIVE-ACTIONS: no tilt up, no kubectl apply, no setup-local.sh, no service start was executed by this lane.

## Audit

_To be filled by lead at close._
