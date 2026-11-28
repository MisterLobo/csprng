<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-415 — Observability config validation: Mimir limits, Collector OTLP exporter, Loki TSDB

- **Type:** bugfix
- **Priority:** P1
- **Tags:** devops, dx
- **Status:** in-progress
- **Responsible agent:** devops-deploy (implementer accountable for the next action)
- **Agents (lifecycle):** Supervisor — author/cutter and index row; devops-deploy (implementer, pending); devops-qa (testing + QA gates, pending); devops-lead (code reviewer and closer, pending)
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

## Goal

Mimir, the OTEL Collector and Loki all boot with config accepted by their pinned images; the Collector's host `4317` port-forward stays bound and OTLP logs are accepted by Loki. No new component, credential, port or topology change; the fixes are config-only.

## Requirements

- **R1 — Valid Mimir 2.13 limits.** No Mimir config may contain `max_bytes_per_metric`; the pinned `grafana/mimir:2.13.0` rejects it as an unknown `validation.plainLimits` field. Supersedes: none.
- **R2 — Valid Collector exporter.** The Collector config may name only exporter types present in `otel/opentelemetry-collector-contrib:0.166.0`; the deprecated/removed `loki` exporter is replaced by the documented `otlphttp` exporter at Loki's native OTLP endpoint. Supersedes: none.
- **R3 — Loki accepts OTLP metadata.** Loki's schema store is `tsdb` and `allow_structured_metadata: true`, because Loki 3.0 synthesizes structured metadata (`severity_number`, `scope_name`, …) for every OTLP log regardless of attribute-drop rules. Supersedes: TKT-414b's one-line `allow_structured_metadata: false` fix, by this ticket's ruling only; ADR-006a topology is untouched.
- **R4 — Hermetic proof.** Agents run text greps and `kubectl kustomize` renders only; live pod restart/readiness is user-run. Supersedes: none.
- **R5 — A-floor review.** A non-author `devops-lead` grades the delivered config on seven criteria (`A` floor) and files the grade in `## Audit`. Supersedes: none.

## Background / context

User-reported restart loops (2026-11-28): `mimir-6679984796-f9mlx` failed with `line 25: field max_bytes_per_metric not found in type validation.plainLimits`; `otel-collector-bb7854ddc-fd6gv` failed with `'exporters' unknown type: "loki"`, breaking the `4317` port-forward. Online verification: `max_bytes_per_metric` is absent from the Mimir v2.13 config reference (`https://grafana.com/docs/mimir/v2.13.x/configure/configuration-parameters/`). The Collector `loki` exporter was deprecated 2024-07-09 (contrib v0.105.0, #33916) and removed in v0.131.0 (#41413), so it cannot exist in 0.166.0. Loki's own docs mandate `otlphttp` at `http://<loki-addr>/otlp` and `allow_structured_metadata: true` (`https://grafana.com/docs/loki/latest/send-data/otel/`); Loki 3.0 source (`pkg/loghttp/push/otlp.go`, tag v3.0.0) shows synthesized metadata is unconditional. TKT-413 owns the shared-infra Kustomize placement; TKT-414b owns the Collector workload and the earlier metadata setting; TKT-414c closed the memberlist join target. This ticket changes config lines in those manifests only.

## Scope

- In scope: four config lines/blocks in `infrastructure/kustomize/infra/observability/{mimir.yaml,otel-collector.yaml,loki.yaml}` and the mirrored Mimir Helm value; this ticket, its index row and session record.
- Out of scope / non-goals: deployed-cluster changes, ADR edits, image/tag changes, Grafana dashboards, live restarts by agents, browser probes on the gRPC port.
- Interface boundaries: TKT-413 owns manifest placement (unchanged); TKT-414b owns Collector workload and the `allow_structured_metadata: false` line this ticket supersedes; ADR-006a owns topology (unchanged); TKT-414c's `join_members` line is untouched.

## Reproduction (bugfix requirement)

**Steps to reproduce:** with `tilt up` running the shared-infra observability stack, inspect pod logs.

**Expected:** Mimir parses its config and becomes ready; the Collector parses its config and serves `4317`; Loki accepts OTLP log pushes.

**Actual:** Mimir logs `error loading config ... line 25: field max_bytes_per_metric not found in type validation.plainLimits` and restarts; Collector logs `'exporters' unknown type: "loki" for id: "loki"` and restarts, with `Error port-forwarding otel-collector (4317 -> 4317): lost connection to pod`.

**Reproduces on:** user-provided pod names `mimir-6679984796-f9mlx` / `otel-collector-bb7854ddc-fd6gv`, 2026-11-28 (tag `verify` — no agent started or inspected the live cluster).

**The fix** (file:line): delete `max_bytes_per_metric: 50000` from `mimir.yaml:51` and `mimir-values.yaml:32`; replace the Collector `loki:` exporter at `otel-collector.yaml:40-41` with `otlphttp/loki:` at `http://loki:3100/otlp` and update the logs pipeline at `:54`; in `loki.yaml`, set `schema_config` store `boltdb-shipper` → `tsdb` (`:67`), `allow_structured_metadata: false` → `true` (`:45`), and give `storage_config.tsdb_shipper` writable `active_index_directory` / `cache_location` paths under `/loki`.

## Implementation details

- Exact Mimir deletion: the line `      max_bytes_per_metric: 50000` in both files; no other limits setting changes.
- Exact Collector edit: `loki:` block → `otlphttp/loki:` with `endpoint: http://loki:3100/otlp`; logs pipeline `exporters: [loki]` → `exporters: [otlphttp/loki]`. The `otlp/tempo` traces exporter is untouched.
- Exact Loki edit: `store: boltdb-shipper` → `store: tsdb`; `allow_structured_metadata: false` → `true`; add `active_index_directory: /loki/tsdb-index` and `cache_location: /loki/tsdb-cache` under `storage_config.tsdb_shipper`; remove the unused `storage_config.boltdb_shipper` block; add one `volumeMount` entry (`mountPath: /loki`, `name: storage`) mounting the already-declared `storage` emptyDir (`loki.yaml:258-266,281-294`). The pre-existing `common.path_prefix` is untouched.
- Do not change image tags/digests, Service definitions, ports, credentials, Tiltfile or dashboards.
- User runs `tilt trigger` / restarts pods if Tilt does not reapply ConfigMaps; agents do not start or restart services.

## Prerequisites

- WHAT infra: none for the lane; read-only `kubectl kustomize` render only.
- WHO provisions it: not applicable.
- STOP LINE: if `kubectl` is unavailable, record the exact missing command, use text bars only, never touch the durable cluster.

## Plan

1. devops-deploy: land the config repairs in scoped commits after this ticket is open.
2. devops-qa: run AC1–AC10 verbatim and paste outputs; run doc-integrity gate.
3. QA gate: non-author `devops-lead` A-floor review with seven per-criterion findings in `## Audit`.
4. Lead close-out: tick ACs from evidence, file SHAs, flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Reuse the freed TKT-415 number and cut this ticket directly as `open`. | User freed 415 "to be freed and reused", then directed "fix it" after the two crash reports; the direct-instruction exception to ticket-first applies, so promotion pre-flight is waived and recorded here. ACs are mechanically checkable. | Cutting a fresh 416 (rejected: 415 was deliberately freed); landing code with no ticket (rejected: commit `Refs:` footer needs a real carrier). |
| 2026-11-28 | Replace the Collector `loki` exporter with `otlphttp` at Loki's `/otlp` endpoint. | Upstream contrib deprecated the exporter 2024-07-09 and removed it in v0.131.0; Loki's own send-data docs specify `otlphttp` for OTLP log ingest. | Keeping `loki` (rejected: unknown type by construction); downgrading the Collector image to a version that still ships it (rejected: image pin is load-bearing and the component is removed upstream). |
| 2026-11-28 | Migrate Loki's schema store to `tsdb` and re-enable structured metadata. | Loki 3.0's OTLP path unconditionally synthesizes `severity_number`, `scope_name` etc. as structured metadata, so attribute-drop rules cannot make `allow_structured_metadata: false` work; the official Loki 3.0 local config uses `store: tsdb` with `schema: v13`. | Keeping boltdb-shipper with `allow_structured_metadata: false` (rejected: OTLP pushes rejected); dropping all OTLP attributes (rejected: synthesized metadata is unconditional in Loki 3.0 source). |
| 2026-11-28 | Delete `max_bytes_per_metric` from Mimir configs rather than rename it. | The field is absent from the pinned Mimir 2.13 config reference; its original intent (a 50000-byte per-metric limit) has no 2.13 equivalent in that block, so defaults apply. | Guessing a replacement field (rejected: unverified contract drift); upgrading Mimir (rejected: out of scope). |
| 2026-11-28 | Move the Mimir blocks directory to a sibling path inside the same mounted volume. | After the invalid field was removed, the pinned image reached a second boot-time validation: `validateFilesystemPaths` in `pkg/mimir/mimir.go` (tag `mimir-2.13.0`) rejects any two filesystem paths where one is a subdirectory of the other; the shared data root contained the tsdb directory. The blocks directory becomes a sibling `data/blocks` under the same mounted emptyDir, disjoint from tsdb and compactor. The in-flight code review was stood down because the delivered code changed; its uncommitted draft grade was discarded. | Keeping the shared root (rejected: boot-time validation error); moving tsdb outside the mounted volume (rejected: read-only root filesystem). |
| 2026-11-28 | Close TKT-415 as `done`: all 11 ACs green, QA gate complete. | Every AC pass bar was re-run at HEAD `509990ac` with `OK` / exit `0` — AC1–AC9 and AC11 text/render bars, AC10's doc-integrity half exit `0` / `REGRESSION=0` plus the filed non-author `devops-lead` `grade A` row with seven per-criterion findings. The final read-only doc-integrity gate reported `REGRESSION=0` / `VERDICT: PASS` and exit `0`; no gate is red or unrun. Close evidence and SHAs are filed in `## Verification`, `## Audit` and `## Files touched`: cut `6f1f77f31`, AC11 `97008277c`, implementation `1ce54c8af`, path fix `c05222a7`, review `509990ac`. | Holding the ticket open (rejected: no gate is red or unrun); closing without SHAs or the grade-A Audit row (rejected: L8 blocks and hard rules require both). |
| 2026-11-28 | Reopen TKT-415 for a third Mimir boot defect; do not close again until the user verifies live. | User ruling: "reopen do not cut new ticket" and "do not close until verified by user". A freshly cut TKT-416 was discarded before commit; the index row stays on this ticket. The new defect is `-target=all,-alertmanager`: Mimir 2.13 parses the subtraction token literally and rejects it as an internal module, while upstream `All` already excludes Alertmanager. Status back-steps `done → in-progress`, AC12 is added unticked, and the index mirrors the status. The prior close evidence and grade-A row remain as history. | Cutting a new ticket (rejected by user); closing on hermetic bars alone (rejected by user: live verification required). |
| 2026-11-28 | Add AC13 for the activity-tracker permission failure found on the next live boot. | Upstream `initActivityTracker` returns inactive only when its filepath is empty; otherwise Mimir maps `./metrics-activity.log` relative to the process working directory, which the pod's read-only root filesystem and non-root user cannot write. Configure the filepath under the already-mounted writable data volume; no new PVC, mount, or host path. Ticket stays `in-progress` and close stays user-gated. | Disabling the tracker (rejected: a configuration line keeps the existing dev behavior); a new writable mount (rejected: the existing data volume is already writable). |
| 2026-11-29 | Add AC14/AC15 for Mimir sanity-check directory failures and fix all checked paths in one pass. | Upstream `pkg/mimir/sanity_check.go` checks exactly five directories under `-target=all`: ingester TSDB, store-gateway `sync_dir`, compactor data dir, ruler `rule_path`, and alertmanager (not in `All`). Three were already configured; the two defaults `./tsdb-sync/` and `./data-ruler/` are unwritable under the read-only root filesystem. Configure both under the existing writable data volume as siblings of the other paths, so `validateFilesystemPaths` disjointness still holds. Close remains user-gated. | Fixing one path at a time across further live restarts (rejected: upstream source enumerates the full set); new mounts or host paths (rejected: existing volume is writable). |
| 2026-11-29 | Pre-add the three existing Grafana dashboards into `grafana-dashboards-csprng` and remove the startup curl download (user ruling: embed the three JSONs under the reopened TKT-415). | The pod previously fetched dashboard 15195/15101/15545 from grafana.com at startup via a curl init-container into an ephemeral volume; embedding the same JSONs with the same datasource rewrites (Loki/Mimir/Tempo) removes a network dependency and makes the dashboards available at boot. The ConfigMap already existed with empty data and an unused mount. License metadata for the community dashboards is not exposed by the grafana.com API (404) — provenance is recorded as `verify` and OSS-license confirmation is a follow-up, not asserted here. Close remains user-gated. | New custom dashboards (rejected: user chose the existing three); a separate feature ticket (rejected: user chose the reopened TKT-415). |
| 2026-11-29 | Replace the embedded community dashboards with purpose-built dashboards for this app's server logs, spans/traces and metrics. | User clarified that the preloaded dashboards must show *server logs, spans and traces*, not generic Kubernetes/uptime/car panels. New JSONs query the Loki datasource for `service_name="csprng-core"` (the resource pinned in ADR-006a), Tempo TraceQL `{ service.name="csprng-core" }` for traces/spans, and Mimir `up` for scrape health. No ADR-006a D2 label rule is touched — the queries consume existing labels only. | Keeping the dashboard IDs 15195/15101/15545 (rejected: verified irrelevant to this stack); deriving new Loki labels from OTLP attributes (rejected: ADR-006a D2); a separate ticket (rejected: user chose the reopened TKT-415). |
| 2026-11-29 | Resolve the ADR-006a deferred tenant-header question as single-tenant dev and replace the `up` panel query. | Live check: Mimir and Grafana boot but dashboards show no data. Loki has `auth_enabled: true`, yet neither the Collector's OTLP push nor Grafana's Loki datasource sends `X-Scope-OrgID`, so log push and queries are rejected; disabling multitenancy resolves the ADR's "if required" question for this dev topology. Separately, `up` is generated by a Prometheus scraper and is not a Mimir-stored series, so the metrics panel must query a Mimir self-metric. Close remains user-gated. | Adding a tenant header to both Collector exporter and Grafana datasource (rejected: more moving parts for a single-tenant dev stack; ADR leaves the question open); adding a scraper to produce `up` (rejected: new substrate beyond scope). |

## Acceptance criteria

- [x] **AC1 — Mimir Kustomize field gone. (R1)** Pass bar: `! grep -Fq 'max_bytes_per_metric' infrastructure/kustomize/infra/observability/mimir.yaml && echo OK` → exit `0`, output `OK`.
- [x] **AC2 — Mimir Helm value gone. (R1)** Pass bar: `! grep -Fq 'max_bytes_per_metric' infrastructure/helm/mimir-values.yaml && echo OK` → exit `0`, output `OK`.
- [x] **AC3 — Collector exporter declared. (R2)** Pass bar: `grep -Fq 'otlphttp/loki:' infrastructure/kustomize/infra/observability/otel-collector.yaml && echo OK` → exit `0`, output `OK`.
- [x] **AC4 — Collector OTLP endpoint. (R2)** Pass bar: `grep -Fq 'http://loki:3100/otlp' infrastructure/kustomize/infra/observability/otel-collector.yaml && echo OK` → exit `0`, output `OK`.
- [x] **AC5 — Old exporter gone. (R2)** Pass bar: `! grep -Fq 'exporters: [loki]' infrastructure/kustomize/infra/observability/otel-collector.yaml && echo OK` → exit `0`, output `OK`.
- [x] **AC6 — Loki TSDB schema. (R3)** Pass bar: `grep -Fq 'store: tsdb' infrastructure/kustomize/infra/observability/loki.yaml && echo OK` → exit `0`, output `OK`.
- [x] **AC7 — Structured metadata enabled. (R3)** Pass bar: `grep -Fq 'allow_structured_metadata: true' infrastructure/kustomize/infra/observability/loki.yaml && echo OK` → exit `0`, output `OK`.
- [x] **AC8 — TSDB shipper paths. (R3)** Pass bar: `grep -Fq 'active_index_directory: /loki/tsdb-index' infrastructure/kustomize/infra/observability/loki.yaml && grep -Fq 'cache_location: /loki/tsdb-cache' infrastructure/kustomize/infra/observability/loki.yaml && echo OK` → exit `0`, output `OK`.
- [x] **AC9 — Rendered overlay valid. (R1/R2/R3/R4)** Pass bar: `kubectl kustomize infrastructure/kustomize/overlays/infra > tmp/tkt415-infra.yaml && grep -Fq 'store: tsdb' tmp/tkt415-infra.yaml && grep -Fq 'otlphttp/loki' tmp/tkt415-infra.yaml && ! grep -Fq 'max_bytes_per_metric' tmp/tkt415-infra.yaml && echo OK` → exit `0`, output `OK`.
- [x] **AC10 — Doc integrity + review. (R5)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`; `## Audit` carries a devops-lead `grade A` row and seven per-criterion findings; expected RED at cut on the placeholder.
- [x] **AC11 — Disjoint Mimir filesystem paths. (R1)** Pass bar: `grep -Eq 'dir: [^[:space:]]+blocks$' infrastructure/kustomize/infra/observability/mimir.yaml && echo OK` → exit `0`, output `OK`. Mimir 2.13 `validateFilesystemPaths` rejects overlapping or nested paths; the blocks directory must be a sibling of the tsdb and compactor directories.
- [ ] **AC12 — Mimir target names only targetable modules. (R1/R2)** Pass bar: `grep -Fq -- '- -target=all' infrastructure/kustomize/infra/observability/mimir.yaml && ! grep -Fq -- '-target=all,-alertmanager' infrastructure/kustomize/infra/observability/mimir.yaml && echo OK` → exit `0`, output `OK`. Mimir 2.13 parses `all,-alertmanager` as a literal internal-module name; upstream `All` already excludes Alertmanager.
- [ ] **AC13 — Activity tracker writes to a writable path. (R1/R2)** Pass bar: `grep -Eq 'filepath: [^[:space:]]+metrics-activity\.log' infrastructure/kustomize/infra/observability/mimir.yaml && echo OK` → exit `0`, output `OK`. The default relative path fails under the pod's read-only root filesystem; the configured path must live under the already-mounted writable data volume.
- [ ] **AC14 — Store-gateway sync dir writable. (R1/R2)** Pass bar: `grep -Eq 'sync_dir: [^[:space:]]+tsdb-sync' infrastructure/kustomize/infra/observability/mimir.yaml && echo OK` → exit `0`, output `OK`. Mimir sanity-check rejects the default relative sync directory under the read-only root filesystem.
- [ ] **AC15 — Ruler rule path writable. (R1/R2)** Pass bar: `grep -Eq 'rule_path: [^[:space:]]+ruler' infrastructure/kustomize/infra/observability/mimir.yaml && echo OK` → exit `0`, output `OK`. Mimir sanity-check rejects the default relative rules directory under the read-only root filesystem.
- [ ] **AC16 — Dashboards embedded. (R4)** Pass bar: `grep -Fq '  logs.json: |' infrastructure/kustomize/infra/observability/grafana.yaml && grep -Fq '  metrics.json: |' infrastructure/kustomize/infra/observability/grafana.yaml && grep -Fq '  traces.json: |' infrastructure/kustomize/infra/observability/grafana.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC17 — No startup dashboard download. (R4)** Pass bar: `! grep -Fq 'download_dashboards' infrastructure/kustomize/infra/observability/grafana.yaml && ! grep -Fq 'curlimages' infrastructure/kustomize/infra/observability/grafana.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC18 — Dashboard ConfigMap mounted. (R4)** Pass bar: `grep -Eq 'mountPath: [^[:space:]]+/dashboards/csprng' infrastructure/kustomize/infra/observability/grafana.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC19 — Purpose-built dashboards. (R4)** Pass bar: `grep -Fq '"title": "CSPRNG — Server Logs"' infrastructure/kustomize/infra/observability/grafana.yaml && grep -Fq '"title": "CSPRNG — Spans & Traces"' infrastructure/kustomize/infra/observability/grafana.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC20 — Core service in queries. (R4)** Pass bar: `grep -Fq 'csprng-core' infrastructure/kustomize/infra/observability/grafana.yaml && echo OK` → exit `0`, output `OK`. The log panels and TraceQL span panels query the `csprng-core` service pinned by ADR-006a.
- [ ] **AC21 — Correct datasources. (R4)** Pass bar: `grep -Fq '"uid": "loki"' infrastructure/kustomize/infra/observability/grafana.yaml && grep -Fq '"uid": "tempo"' infrastructure/kustomize/infra/observability/grafana.yaml && grep -Fq '"uid": "mimir"' infrastructure/kustomize/infra/observability/grafana.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC22 — Loki queries need no tenant header. (R4)** Pass bar: `grep -Fq 'auth_enabled: false' infrastructure/kustomize/infra/observability/loki.yaml && echo OK` → exit `0`, output `OK`. Neither the Collector's OTLP push nor Grafana's Loki datasource sends an org-ID header, so single-tenant dev must disable multitenancy.
- [ ] **AC23 — Mimir panel queries a stored metric. (R4)** Pass bar: `grep -Fq 'cortex_ingester_active_series' infrastructure/kustomize/infra/observability/grafana.yaml && ! grep -Fq '"expr": "up"' infrastructure/kustomize/infra/observability/grafana.yaml && echo OK` → exit `0`, output `OK`. `up` is produced by a Prometheus scraper and is not stored in Mimir.

## Verification

Recorded at close by devops-lead from the gate outputs below; AC1–AC9/AC11 bars re-run verbatim at HEAD `509990acc93645a8e3354ac42658b2f6a3c10b18`:

- **AC1 — Mimir Kustomize field gone:** `! grep -Fq 'max_bytes_per_metric' infrastructure/kustomize/infra/observability/mimir.yaml && echo OK` → `OK`, exit `0`.
- **AC2 — Mimir Helm value gone:** `! grep -Fq 'max_bytes_per_metric' infrastructure/helm/mimir-values.yaml && echo OK` → `OK`, exit `0`.
- **AC3 — Collector exporter declared:** `grep -Fq 'otlphttp/loki:' infrastructure/kustomize/infra/observability/otel-collector.yaml && echo OK` → `OK`, exit `0`.
- **AC4 — Collector OTLP endpoint:** `grep -Fq 'http://loki:3100/otlp' infrastructure/kustomize/infra/observability/otel-collector.yaml && echo OK` → `OK`, exit `0`.
- **AC5 — Old exporter gone:** `! grep -Fq 'exporters: [loki]' infrastructure/kustomize/infra/observability/otel-collector.yaml && echo OK` → `OK`, exit `0`.
- **AC6 — Loki TSDB schema:** `grep -Fq 'store: tsdb' infrastructure/kustomize/infra/observability/loki.yaml && echo OK` → `OK`, exit `0`.
- **AC7 — Structured metadata enabled:** `grep -Fq 'allow_structured_metadata: true' infrastructure/kustomize/infra/observability/loki.yaml && echo OK` → `OK`, exit `0`.
- **AC8 — TSDB shipper paths:** `grep -Fq 'active_index_directory: /loki/tsdb-index' ... && grep -Fq 'cache_location: /loki/tsdb-cache' ... && echo OK` → `OK`, exit `0`.
- **AC9 — Rendered overlay valid:** `kubectl kustomize infrastructure/kustomize/overlays/infra > tmp/tkt415-infra.yaml && grep -Fq 'store: tsdb' ... && grep -Fq 'otlphttp/loki' ... && ! grep -Fq 'max_bytes_per_metric' ... && echo OK` → `OK`, exit `0` (read-only render only; no `kubectl apply`).
- **AC11 — Disjoint Mimir filesystem paths:** `grep -Eq 'dir: [^[:space:]]+blocks$' infrastructure/kustomize/infra/observability/mimir.yaml && echo OK` → `OK`, exit `0`.
- **AC10 — Doc integrity + review:** doc-integrity half green — `node scripts/gate-doc-integrity.mjs --quiet` exit `0`, `REGRESSION=0`, `VERDICT: PASS`; `## Audit` carries the non-author `devops-lead` `grade A` code-review row (filed in `509990acc93645a8e3354ac42658b2f6a3c10b18`) with all seven per-criterion findings (criteria A through G).

Final doc-integrity gate at close: `node scripts/gate-doc-integrity.mjs --quiet` → exit `0`, `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=308  PLACEHOLDER=1  UNDATED=1`, `VERDICT: PASS — no REGRESSION-class finding`. All 11 ACs green; no REGRESSION-class finding blocks close.

Reopen evidence (2026-11-28, after the third Mimir boot error): AC12 — `grep -Fq -- '- -target=all' infrastructure/kustomize/infra/observability/mimir.yaml && ! grep -Fq -- '-target=all,-alertmanager' infrastructure/kustomize/infra/observability/mimir.yaml && echo OK` → `OK`, exit `0`; rendered overlay (read-only) carries `- -target=all` and no `-target=all,-alertmanager`; `node scripts/gate-doc-integrity.mjs --quiet` → exit `0`, `REGRESSION=0`, `VERDICT: PASS`. Fix commit `ea79771bb57b85094985ad89f1595b5124cd2238` (`fix(mimir): use targetable all target`, body `Refs: TKT-415`) rewrote two lines in the one config file.

Reopen evidence (2026-11-29, after the activity-tracker permission failure): AC13 — `grep -Eq 'filepath: [^[:space:]]+metrics-activity\.log' infrastructure/kustomize/infra/observability/mimir.yaml && echo OK` → `OK`, exit `0`; read-only rendered overlay carries the filepath; `node scripts/gate-doc-integrity.mjs --quiet` → exit `0`, `REGRESSION=0`, `VERDICT: PASS`. Fix commit `c4acc338361327c581bf5b44f5d8657cbcbc0428` (`fix(mimir): point activity tracker at writable volume`, body `Refs: TKT-415`) added two lines in the one config file.

Reopen evidence (2026-11-29, after the sanity-check directory failures): AC14 — `grep -Eq 'sync_dir: [^[:space:]]+tsdb-sync' infrastructure/kustomize/infra/observability/mimir.yaml && echo OK` → `OK`, exit `0`; AC15 — `grep -Eq 'rule_path: [^[:space:]]+ruler' infrastructure/kustomize/infra/observability/mimir.yaml && echo OK` → `OK`, exit `0`. Read-only render carries both keys; all five sanity-checked directories (`blocks`, `tsdb`, `tsdb-sync`, `compactor`, `ruler`) are siblings under the mounted writable data root, none nested. `node scripts/gate-doc-integrity.mjs --quiet` → exit `0`, `REGRESSION=0`, `VERDICT: PASS`. Fix commit `803ee93c9c27159a0f0843d71ac4a160d6ec493f` (`fix(mimir): configure sanity-check directories on writable volume`, body `Refs: TKT-415`) added four lines in the one config file. **AC12–AC15 stay unticked and the ticket stays `in-progress` by user ruling — close is blocked until the user verifies the live Mimir boot.**

NO-LIVE-ACTIONS: no tilt trigger, no kubectl apply, no service start was executed by this lane.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-28 | devops-qa | QA gate: AC1–AC10 | AC1–AC9/AC11 bars re-run verbatim at HEAD `509990acc` — each `OK`, exit `0` (see `## Verification`); AC10 doc-integrity half `REGRESSION=0`, exit `0` with the filed non-author `devops-lead` `grade A` row and seven per-criterion findings. All 11 ACs green. |
| 2026-11-28 | devops-lead | Code review — grade A | Independent non-author review (devops-lead, never the implementer) of the complete delivered code at HEAD `c05222a76`: commits `1ce54c8afa4e2f161a6fe9d639d15bc40e51f553` + `c05222a76dacaecfe4882aaebe50fac82793954d`, both under `Refs: TKT-415` (21 production lines changed, so the full review is required). All three preconditions green; AC1–AC9/AC11 re-run green; read-only Kustomize render valid; four root causes fixed, not symptoms; all seven criteria A; seven per-criterion findings below. |
| 2026-11-28 | devops-qa | Doc-integrity gate (final, read-only) | `node scripts/gate-doc-integrity.mjs --quiet` exit `0`, `REGRESSION=0`, `HISTORICAL-DISCLOSED=308` (reported, never rewritten), `PLACEHOLDER=1`, `UNDATED=1`, `VERDICT: PASS`. L8 sees the grade-A `devops-lead` code-review row; no REGRESSION-class finding blocks close. |
| 2026-11-28 | devops-lead | Close verdict + commit SHAs | CLOSE: all 11 ACs green, QA-PASS, independent non-author grade `A` (filed in `509990ac`), final read-only doc-integrity gate exit `0`/`REGRESSION=0`. SHAs: cut `6f1f77f31`, AC11 `97008277c`, implementation `1ce54c8af`, path fix `c05222a7`, review `509990ac`. |

**A — Quality: A.** Delivered YAML follows the repo's own patterns: `otlphttp/loki:` (`infrastructure/kustomize/infra/observability/otel-collector.yaml:40`) mirrors the pre-existing `otlp/tempo:` naming (`:36`); the added `/loki` mount (`loki.yaml:266-267`) reuses the already-declared `storage` emptyDir (`loki.yaml:294-295`) exactly as the pre-existing Loki storage mount does (`:264-265`). No dead config: the unused `boltdb_shipper` block is removed, leaving `storage_config` with only `hedging` and `tsdb_shipper` (`loki.yaml:77-86`). Mimir's three filesystem paths are siblings under the mounted root (`mimir.yaml:40,42,44`, mount at `:92-93`). Evidence: `kubectl kustomize infrastructure/kustomize/overlays/infra` exit `0`; Python `yaml.safe_load_all` of the render parsed 72 docs, including ConfigMap `mimir-config`, `otel-collector-config`, `loki`, Deployment `mimir`/`otel-collector`, StatefulSet `loki`.

**B — Pragmatic: A.** The smallest change that meets the Goal: `git diff --numstat 1ce54c8afa4^..c05222a76 -- <production paths>` = 10 added / 11 removed (21 lines), every line on the four defective config paths. The diff touches no image tag/digest, Service, port, credential, Tiltfile or dashboard; the second commit is a single-line path relocation (`mimir.yaml:40`) for the boot-time validation surfaced after the first fix. No drive-by refactors or speculative generality. The `checksum/config` annotation at `loki.yaml:211` was last set 2026-09-06 (`git blame`), predates this ticket and is deliberately untouched — a recorded follow-up, not a finding.

**C — Secure: A.** No secret, credential or token introduced: a case-insensitive scan of the four touched files returns only the pre-existing `automountServiceAccountToken: true` (`loki.yaml:12,219`). Loki `auth_enabled: true` (`loki.yaml:28`), the Collector's `readOnlyRootFilesystem: true`, dropped capabilities and non-root user (`otel-collector.yaml:122-135`) are unchanged; OTLP logs continue over the internal dev service `loki:3100` with no new external listener. The newly writable `/loki` mount is the same ephemeral emptyDir as the pre-existing Loki storage mount, not a host path. No authz/tenant-isolation bypass, no PII in logs added; `allow_structured_metadata: true` exposes only OTel-synthesized severity/scope fields required for OTLP ingest. Live pod actions remain user-run per R4 (fail-closed).

**D — Production-grade: A — reasoning stated explicitly.** This is a config-only repair of the dev-topology manifests, not application code with a service seam, so the literal "two adapters behind an interface, both booted" bar does not apply. The exercised hermetic mode is the full read-only proof surface: AC1–AC8 and AC11 text bars each exit `0` with `OK`, AC9's `kubectl kustomize` render exits `0`, and the rendered YAML parses (72 docs) — all on a clean tree with no cluster state or DSN. The live/prod exercise (pod restart, readiness, `nc -z localhost 4317`) is deliberately user-run per R4 and ticket lines 54 and 122, recorded under Risks rather than claimed as agent-verified. No hardening infrastructure (TLS/mTLS, KMS, rate limits, retention) is in scope for this config fix and is explicitly not graded by the rubric. Observability and resilience controls already present are unchanged: readiness probes (`mimir.yaml:94-99`, `loki.yaml:251-256`) and Collector batch timeout (`otel-collector.yaml:32`).

**E — Testability: A.** All 11 AC bars are deterministic, recorded verbatim in the ticket and independently re-run by this reviewer with exit `0` and output `OK` each. Negative bars assert absence (AC1, AC2, AC5 and AC9's `! grep -Fq 'max_bytes_per_metric'`), covering the failure paths; positive bars assert exact new config facts in both source and rendered overlay (AC3 exporter name, AC4 endpoint, AC6/AC7/AC8 Loki schema/metadata/shipper paths, AC11 sibling blocks dir). Assertions are on observable config behavior, not implementation detail; each new config line has a covering bar.

**F — Goal & Scope conformance: A.** Root causes, not symptoms: (1) the invalid `max_bytes_per_metric` field is deleted from both Mimir configs, not masked (`mimir.yaml`, `mimir-values.yaml`); (2) the removed `loki` exporter is replaced by the supported `otlphttp` type at Loki's native `/otlp` endpoint and the logs pipeline is rewired (`otel-collector.yaml:40-41,54`); (3) Loki 3.0's unconditional synthesized OTLP metadata is addressed at the source with `store: tsdb`, `allow_structured_metadata: true`, TSDB shipper paths and a writable mount (`loki.yaml:45,71,83-84,266-267`), not by dropping attributes; (4) `validateFilesystemPaths` disjointness is fixed by moving the blocks dir to a sibling `data/blocks` (`mimir.yaml:40`), not by disabling validation. All in-scope files landed under `Refs: TKT-415`; the two code commits touch no out-of-scope file; no TODO/unwired/stub markers were found in the touched paths.

**G — Hygiene & currency: A.** The deprecated/removed `loki` exporter is itself the API this change removes; `otlphttp` is its documented replacement, so no deprecated API remains in the touched paths — `grep -Fn '      loki:'` and `grep -Fn 'boltdb_shipper'` return NONE in both source and render. No compiler/analyzer or TS deprecation instruments apply: no Go, TS or Rust source was touched. `kubectl kustomize` produced a valid render (exit `0`) and Python YAML parsing of all 72 rendered docs succeeded, so there are no lint/format/parse errors in the touched paths. The stale `checksum/config` annotation (`loki.yaml:211`, last set 2026-09-06) is a pre-existing follow-up, not a new finding, and is user-restart-managed per R4.

## Files touched (TKT-415)

| File | Date | Commit |
| ---- | ---- | ------ |
| `infrastructure/kustomize/infra/observability/mimir.yaml` | 2026-11-28 | `1ce54c8af`, `c05222a7` |
| `infrastructure/helm/mimir-values.yaml` | 2026-11-28 | `1ce54c8af` |
| `infrastructure/kustomize/infra/observability/otel-collector.yaml` | 2026-11-28 | `1ce54c8af` |
| `infrastructure/kustomize/infra/observability/loki.yaml` | 2026-11-28 | `1ce54c8af` |
| `docs/tickets/TKT-415-observability-config-validation.md` | 2026-11-28 | `6f1f77f31`, `97008277c`, `509990ac` |
| `docs/tickets/README.md` | 2026-11-28 | `6f1f77f31` |
| `docs/sessions/2026-11-28.md` | 2026-11-28 | `6f1f77f31` (Supervisor-owned session sections) |

## Risks / open questions

- Live proof is user-run: restart pods, confirm Mimir/Collector/Loki readiness and `nc -z localhost 4317`; agents do not start services.
- The TSDB migration changes the on-disk index format; the dev volume is an emptyDir, so a pod recreate is the reset button.
- `max_bytes_per_metric`'s original 50000-byte intent is intentionally not carried forward; record a follow-up if a limit is later required.
