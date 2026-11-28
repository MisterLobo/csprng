<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Observability stack in shared infra — present in both setup-local modes

- **Type:** feature
- **Priority:** P2
- **Tags:** devops, dx, backend
- **Status:** draft
- **Responsible agent:** devops-deploy (implementer accountable for the next action)
- **Agents (lifecycle):** Supervisor — author/cutter and index row; devops-deploy (implementer, pending); devops-qa (testing + QA gates, pending); devops-lead (closer, pending)
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

## Goal

Running `infrastructure/scripts/setup-local.sh --infra-only` (native-dev/Tilt infra-only) **or** `setup-local.sh` with no flag (fullstack) brings up the accepted Loki → Tempo → Mimir → Grafana observability stack with no extra `--observability` flag. The stack is declared once in shared infra Kustomize and managed by Tilt in both modes, with the same port-forwards and dependency order the fullstack path has today. Component versions, manifests, licenses, credentials, staging topology and live behaviour are unchanged.

## Requirements

- **R1 — Declare once in shared infra.** The observability directory is a resource of `infrastructure/kustomize/infra/kustomization.yaml`, so both `overlays/infra` and `overlays/staging` inherit it transitively; it is not declared a second time in an overlay. `kubectl kustomize infrastructure/kustomize/overlays/infra` renders all four workloads. Supersedes: none.
- **R2 — Tilt owns the stack in every mode.** The four workloads are loaded once in Tilt's shared section (before the `mode == 'staging'` / `mode == 'fullstack'` / `mode == 'infra-only'` branches). The existing fullstack-only `k8s_yaml(kustomize('infrastructure/kustomize/infra/observability'))` is removed, so no mode renders it twice. `k8s_resource` declarations for tempo/mimir/grafana are shared, with dependency order loki → tempo → mimir → grafana. Supersedes: none.
- **R3 — Infra-only gets usable endpoints.** In infra-only mode Tilt exposes Tempo OTLP on host port `4317` and Grafana on host port `3030`, the same values fullstack uses today; no new port number is invented. Supersedes: none.
- **R4 — setup-local has no flag gate.** Step 7's conditional `kubectl apply -k .../infra/observability` is removed, because step 6's `kubectl apply -k .../overlays/infra` now carries the stack under R1. The `--observability` flag remains accepted by the argument parser as a deprecated no-op so existing invocations do not break; help text says it is always on. Supersedes: none.
- **R5 — No component drift.** No file under `infrastructure/kustomize/infra/observability/` is edited: versions, dashboards, admin secret generator and labels stay byte-identical. ADR-006's accepted component choice and TKT-015's AGPL waiver are untouched. Supersedes: none.
- **R6 — No new substrate.** No schema, Bun model, migration, `.proto`, new environment variable, new credential, new PVC, new dependency or service restart by any agent. `infrastructure/kustomize/data/` PVC set is unchanged. Supersedes: none.
- **R7 — Hermetic proof only.** Verification is text/render/gate based (`grep`, `kubectl kustomize`, node gates). No agent runs `tilt up`, `kubectl apply`, `setup-local.sh` or any service; live proof is the user's run. Supersedes: none.
- **R8 — Gates and review.** Doc-integrity gate exits `0` with `REGRESSION=0`; a non-author devops-lead performs the QA-stage code review on the delivered config (seven criteria, `A` floor) and files the grade with evidence in `## Audit`. Supersedes: none.

## Background / context

[ADR-006](../../docs/adr/ADR-006-observability-stack.md) is `accepted`: Loki, Tempo, Mimir and Grafana are the required dev observability stack, vendored Helm-free into Kustomize by TKT-038. Today the stack is **not** in shared infra: `infrastructure/kustomize/overlays/infra/kustomization.yaml` says "Observability is NOT included here" and `infrastructure/kustomize/infra/kustomization.yaml` lists components without it. It is applied only by (a) `setup-local.sh` step 7 when `--observability` is passed, and (b) `Tiltfile`'s `if mode == 'fullstack'` block. Consequently `setup-local.sh --infra-only` has no observability unless the extra flag is supplied, and Tilt's infra-only mode does not manage the stack at all. TKT-411 is the pattern precedent for adding one infra component to Kustomize plus a declarative Tilt `k8s_resource`. The user's ruling is explicit: it **must start on either `setup-local --infra-only` or fullstack**.

## Scope

- In scope:
  - `infrastructure/kustomize/infra/kustomization.yaml` — add the observability resource once.
  - `infrastructure/kustomize/overlays/infra/kustomization.yaml` — replace the stale "NOT included" comment with a pointer to shared infra.
  - `Tiltfile` — move observability load + `k8s_resource` declarations to the shared section; remove the fullstack-only block.
  - `infrastructure/scripts/setup-local.sh` — remove the step-7 conditional; keep `--observability` as a deprecated no-op; adjust help text.
  - This ticket file and the `docs/tickets/README.md` index row.
- Out of scope / non-goals:
  - Editing observability manifests, versions, dashboards, admin secret or labels.
  - Staging topology changes beyond the automatic inheritance from shared infra; no new staging-only wiring.
  - Starting services, applying manifests to a cluster, or verifying pod readiness.
  - Adding ports other than the existing `4317` and `3030`; adding PVCs; adding env vars or credentials.
- Interface boundaries consumed by this ticket:
  - **TKT-038 / ADR-006** own the Helm-free Kustomize layout and the component choice. This ticket consumes the existing `infra/observability` directory as an opaque resource; it does not edit its contents.
  - **TKT-033/035** own setup-local mode selection (`--infra-only` → Tilt `infra-only`, default fullstack). This ticket consumes those parsed modes; it does not redesign flag derivation.
  - **TKT-411** owns the one-declarative-`k8s_resource` Tilt pattern. This ticket repeats that pattern for the four already-declared observability workloads.
  - **TKT-071** owns PVC placement; this ticket adds no PVC and touches nothing under `infrastructure/kustomize/data/`.

## Implementation details

- `infrastructure/kustomize/infra/kustomization.yaml` gains exactly one line in `resources:` — `  - observability/` — placed with the other component entries. Because that directory carries its own `kustomization.yaml`, the directory form is valid (unlike the explicit-file components noted in the file header).
- `infrastructure/kustomize/overlays/infra/kustomization.yaml` keeps `../../infra` as its sole resources entry; only the three-line explanatory comment about exclusion is replaced by a note that observability arrives through `../../infra`.
- `Tiltfile`: the `k8s_yaml(kustomize('infrastructure/kustomize/infra/observability'))` line and the `k8s_resource` blocks for `tempo` (`port_forwards='4317'`, `resource_deps=['loki']`), `mimir` (`resource_deps=['tempo']`) and `grafana` (`port_forwards='3030'`, `resource_deps=['mimir']`) are placed in the shared section after the overlay load at line 68 and before `if mode == 'staging':` at line 63-equivalent location; the copy under `if mode == 'fullstack':` is deleted. No other Tilt branch is edited.
- `infrastructure/scripts/setup-local.sh`: delete the `if [ "$OBSERVABILITY" = "true" ]; then … fi` wrapper around step 7 (keeping the step number sequence `[7/9]…[9/9]` intact by turning step 7 into a no-op comment or renumbering only if the final step count stays 9). The `--observability` case label stays in the argument parser; its help line becomes "deprecated — always on". No other step is changed.
- Documentation: this ticket's `## Verification` records the exact greps/renders run; no architecture doc is edited.

## Prerequisites

- WHAT infra: none required for the lane. Text files and read-only `kubectl kustomize` rendering only; no cluster connection, port-forward, credential or service binary is needed.
- WHO provisions it: not applicable — no venue is created or mutated by this ticket.
- STOP LINE: if `kubectl` is unavailable, record the exact missing command path and use the text-only greps; never install, never improvise a cluster, never use the durable 5432 venue or any live cluster. No agent may run `tilt up`, `setup-local.sh`, `kubectl apply` or start any service under this ticket.

## Plan

1. devops-deploy: apply the four file edits exactly as pinned in `## Implementation details`, each as one scoped commit only if separable; otherwise one atomic config commit with explicit pathspec.
2. devops-qa: run every AC bar verbatim, paste outputs into `## Verification`; run `node scripts/gate-doc-integrity.mjs --quiet`.
3. QA gate (owner: testing + QA agents + team lead): scoped static checks on the touched config, `A`-floor code review by devops-lead, grade + per-criterion findings in `## Audit`.
4. Lead close-out (owner: devops-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Put observability in `infra/kustomization.yaml`, not in `overlays/infra`. | Shared infra is inherited by both overlays; one declaration serves fullstack, infra-only and staging with no duplicate. Staging gaining the already-required stack is consistent with ADR-006. | Overlay-only declaration (rejected: staging would still lack it, and the user asked for "infra"); separate Tilt-only k8s_yaml (rejected: that is today's split and is what leaves infra-only empty). |
| 2026-11-28 | Remove the step-7 apply instead of making it unconditional. | Step 6 already applies `overlays/infra`; two `kubectl apply -k` paths for the same objects risk drift and duplicate history. | Keeping a second unconditional apply (rejected: redundant, and Tilt already manages the workloads). |
| 2026-11-28 | Keep `--observability` accepted as a deprecated no-op. | Existing scripts and docs invoke it; removing the flag outright would break them for no security or correctness gain. | Rejecting the flag with an error (rejected: gratuitous breakage); silently ignoring with no help note (rejected: misleading). |
| 2026-11-28 | Shared Tilt `k8s_resource` declarations, not per-mode copies. | One declaration keeps port-forwards and dependency order identical across modes; a per-mode copy can drift. | Duplicating the block in both mode branches (rejected: two sources of truth). |

## Acceptance criteria

- [ ] **AC1 — Shared infra renders all four workloads. (R1)** Pass bar: `for w in loki tempo mimir grafana; do kubectl kustomize infrastructure/kustomize/overlays/infra | grep -q "name: $w" || exit 1; done; echo OK` → exit `0`, output `OK`. If `command -v kubectl` is missing, record `not-run` with the exact missing path and use the text bar: `grep -Fq '  - observability/' infrastructure/kustomize/infra/kustomization.yaml` → exit `0`.
- [ ] **AC2 — No duplicate Tilt load; declarations are in the shared section. (R2)** Pass bar: `grep -c "k8s_yaml(kustomize('infrastructure/kustomize/infra/observability'))" Tiltfile` prints `0`, AND a read-only Python check asserts the line numbers of `k8s_resource(workload='tempo'`, `'mimir'` and `'grafana'` are all less than the line number of `if mode == 'staging':`.
- [ ] **AC3 — Infra-only endpoints are declared. (R3)** Pass bar: `grep -Fq "port_forwards='4317'" Tiltfile` and `grep -Fq "port_forwards='3030'" Tiltfile` and `grep -Fq "resource_deps=['loki']" Tiltfile` and `grep -Fq "resource_deps=['mimir']" Tiltfile` all exit `0`.
- [ ] **AC4 — setup-local needs no flag. (R4)** Pass bar: `! grep -Fq 'kubectl apply -k infrastructure/kustomize/infra/observability' infrastructure/scripts/setup-local.sh`, `! grep -Fq 'if [ "$OBSERVABILITY" = "true" ]' infrastructure/scripts/setup-local.sh`, and `grep -Fq -- '--observability)' infrastructure/scripts/setup-local.sh` all exit `0`.
- [ ] **AC5 — Component manifests byte-identical. (R5)** Pass bar: `git status --short -- infrastructure/kustomize/infra/observability` prints nothing at close, and `git diff --stat HEAD~1 -- infrastructure/kustomize/infra/observability` prints nothing for the implementation commit.
- [ ] **AC6 — No new substrate. (R6)** Pass bar: `git status --short -- apps/core/internal/models apps/core/migrations infrastructure/kustomize/data proto` prints nothing attributable to this ticket, and `! grep -Rq 'CSPRNG_OBSERVABILITY' Tiltfile infrastructure/scripts/setup-local.sh` exits `0`.
- [ ] **AC7 — No live action by the lane. (R7)** Pass bar: `## Verification` pastes a statement that no `tilt up`, `kubectl apply`, `setup-local.sh` or service start was executed, with the exact commands that WERE run; no AC above relies on a live pod.
- [ ] **AC8 — Doc integrity. (R8)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`.
- [ ] **AC9 — A-floor code review filed. (R8)** Pass bar: `## Audit` carries a devops-lead row with `grade A` or `grade A+` token and per-criterion findings; `gate-doc-integrity.mjs` L8 reports no REGRESSION for this ticket.

## Verification

_To be filled by devops-qa with executed commands and outputs._

## Audit

_To be filled by devops-lead at close: code-review grade, per-criterion findings, gate evidence, commit SHAs._
