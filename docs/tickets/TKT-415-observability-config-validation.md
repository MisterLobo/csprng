<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-415 — Observability config validation: Mimir limits, Collector OTLP exporter, Loki TSDB

- **Type:** bugfix
- **Priority:** P1
- **Tags:** devops, dx
- **Status:** open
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

## Acceptance criteria

- [ ] **AC1 — Mimir Kustomize field gone. (R1)** Pass bar: `! grep -Fq 'max_bytes_per_metric' infrastructure/kustomize/infra/observability/mimir.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC2 — Mimir Helm value gone. (R1)** Pass bar: `! grep -Fq 'max_bytes_per_metric' infrastructure/helm/mimir-values.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC3 — Collector exporter declared. (R2)** Pass bar: `grep -Fq 'otlphttp/loki:' infrastructure/kustomize/infra/observability/otel-collector.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC4 — Collector OTLP endpoint. (R2)** Pass bar: `grep -Fq 'http://loki:3100/otlp' infrastructure/kustomize/infra/observability/otel-collector.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC5 — Old exporter gone. (R2)** Pass bar: `! grep -Fq 'exporters: [loki]' infrastructure/kustomize/infra/observability/otel-collector.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC6 — Loki TSDB schema. (R3)** Pass bar: `grep -Fq 'store: tsdb' infrastructure/kustomize/infra/observability/loki.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC7 — Structured metadata enabled. (R3)** Pass bar: `grep -Fq 'allow_structured_metadata: true' infrastructure/kustomize/infra/observability/loki.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC8 — TSDB shipper paths. (R3)** Pass bar: `grep -Fq 'active_index_directory: /loki/tsdb-index' infrastructure/kustomize/infra/observability/loki.yaml && grep -Fq 'cache_location: /loki/tsdb-cache' infrastructure/kustomize/infra/observability/loki.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC9 — Rendered overlay valid. (R1/R2/R3/R4)** Pass bar: `kubectl kustomize infrastructure/kustomize/overlays/infra > tmp/tkt415-infra.yaml && grep -Fq 'store: tsdb' tmp/tkt415-infra.yaml && grep -Fq 'otlphttp/loki' tmp/tkt415-infra.yaml && ! grep -Fq 'max_bytes_per_metric' tmp/tkt415-infra.yaml && echo OK` → exit `0`, output `OK`.
- [ ] **AC10 — Doc integrity + review. (R5)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`; `## Audit` carries a devops-lead `grade A` row and seven per-criterion findings; expected RED at cut on the placeholder.
- [ ] **AC11 — Disjoint Mimir filesystem paths. (R1)** Pass bar: `grep -Eq 'dir: [^[:space:]]+blocks$' infrastructure/kustomize/infra/observability/mimir.yaml && echo OK` → exit `0`, output `OK`. Mimir 2.13 `validateFilesystemPaths` rejects overlapping or nested paths; the blocks directory must be a sibling of the tsdb and compactor directories.

## Verification

_To be filled by devops-qa at close with AC1–AC10 outputs._

NO-LIVE-ACTIONS: no tilt trigger, no kubectl apply, no service start was executed by this lane.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-28 | devops-qa | QA gate: AC1–AC10 | To be filled at QA |
| 2026-11-28 | devops-lead | Code review — grade A | To be filled by the independent reviewer |
| 2026-11-28 | devops-qa | Doc-integrity gate (final, read-only) | To be filled at close |
| 2026-11-28 | devops-lead | Close verdict + commit SHAs | To be filled at close |

## Files touched (TKT-415)

| File | Date | Commit |
| ---- | ---- | ------ |
| `infrastructure/kustomize/infra/observability/mimir.yaml` | 2026-11-28 | pending |
| `infrastructure/helm/mimir-values.yaml` | 2026-11-28 | pending |
| `infrastructure/kustomize/infra/observability/otel-collector.yaml` | 2026-11-28 | pending |
| `infrastructure/kustomize/infra/observability/loki.yaml` | 2026-11-28 | pending |
| `docs/tickets/TKT-415-observability-config-validation.md` | 2026-11-28 | pending |
| `docs/tickets/README.md` | 2026-11-28 | pending |
| `docs/sessions/2026-11-28.md` | 2026-11-28 | pending |

## Risks / open questions

- Live proof is user-run: restart pods, confirm Mimir/Collector/Loki readiness and `nc -z localhost 4317`; agents do not start services.
- The TSDB migration changes the on-disk index format; the dev volume is an emptyDir, so a pod recreate is the reset button.
- `max_bytes_per_metric`'s original 50000-byte intent is intentionally not carried forward; record a follow-up if a limit is later required.
