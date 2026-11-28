<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Observability stack in shared infra — present in both setup-local modes

- **Type:** feature
- **Priority:** P2
- **Tags:** devops, dx, backend
- **Status:** draft
- **Responsible agent:** devops-deploy (implementer accountable for the next action)
- **Agents (lifecycle):** Supervisor — author/cutter, pre-flight fold, and index row; devops-deploy (implementer, pending); devops-qa (testing + QA gates, pending); devops-lead (closer, pending)
- **Created:** 2026-11-28
- **Linked sessions:** `docs/sessions/2026-11-28.md`

## Goal

Running [`infrastructure/scripts/setup-local.sh`](../../infrastructure/scripts/setup-local.sh) `--infra-only` (native-dev/Tilt infra-only) **or** with no flag (fullstack) brings up the accepted Loki → Tempo → Mimir → Grafana observability stack with no extra `--observability` flag. The stack is declared once in shared infra Kustomize and managed by Tilt in both modes, with the same port-forwards and dependency order the fullstack path has today. Component versions, manifests, licenses and credentials are unchanged; topology changes only by the inherited stack reaching infra-only and staging, and live behaviour changes only in that observability now starts in both modes.

## Requirements

- **R1 — Declare once in shared infra.** The observability directory is a resource of `infrastructure/kustomize/infra/kustomization.yaml`, so both `overlays/infra` and `overlays/staging` inherit it transitively; it is not declared in any overlay kustomization. `kubectl kustomize infrastructure/kustomize/overlays/infra` renders all four workloads, anchored on exact `  name: <workload>` lines. Supersedes: none.
- **R2 — Tilt loads via the shared overlay; no standalone observability load.** The standalone `k8s_yaml(kustomize('infrastructure/kustomize/infra/observability'))` line is **deleted**. The four workloads arrive from the shared overlay load at `Tiltfile:68`. Only the three `k8s_resource` declarations for tempo/mimir/grafana are placed in the shared infra resource block, before the first `if mode == 'staging':` at `Tiltfile:63`; dependency order is loki → tempo → mimir → grafana. Supersedes: none.
- **R3 — Both modes get usable endpoints.** Tilt exposes Tempo OTLP on host port `4317` and Grafana on host port `3030` in fullstack and infra-only, the same values fullstack uses today; no new port number is invented. Supersedes: none.
- **R4 — setup-local needs no flag.** Step 7's `kubectl apply -k .../infra/observability` and its `[7/9]` echo are deleted; the `[6b/9]`, `[8/9]` and `[9/9]` echo lines stay byte-identical and no step is renumbered. The `--observability` flag stays accepted as a deprecated no-op; all four help/example/echo carriers are updated to say "always on". Supersedes: none.
- **R5 — No component drift.** No file under `infrastructure/kustomize/infra/observability/` is edited except the two header comment lines in its `kustomization.yaml` (R9). Versions, dashboards, admin secret generator, resources and labels stay byte-identical. [ADR-006](../../docs/adr/ADR-006-observability-stack.md)'s component choice and [TKT-015](../tickets/TKT-015-waiver-agpl-observability.md)'s waiver are untouched. Supersedes: none.
- **R6 — No new substrate.** No schema, Bun model, migration, `.proto`, new environment variable, new credential, new PVC or new dependency. `infrastructure/kustomize/data/` is unchanged. Supersedes: none.
- **R7 — Hermetic proof only.** Verification is text/render/gate based. No agent runs `tilt up`, `kubectl apply`, `setup-local.sh` or any service; live proof is the user's run. Supersedes: none.
- **R8 — Gates and review.** Doc-integrity gate exits `0` with `REGRESSION=0`; a non-author devops-lead performs the QA-stage code review (seven criteria, `A` floor) and files the grade with per-criterion findings in `## Audit`. Supersedes: none.
- **R9 — Truthful stale carriers.** The two header comments in `infrastructure/kustomize/infra/observability/kustomization.yaml`, the four setup-local flag carriers, and the two `[docs/architecture/ports.md](../../docs/architecture/ports.md)` note cells are updated to the always-on, both-modes reality. `scripts/check-ports.sh`'s `--observability` gate is a named follow-up with owner and trigger, not silently left false. Supersedes: none.

## Background / context

[ADR-006](../../docs/adr/ADR-006-observability-stack.md) is `accepted`: Loki, Tempo, Mimir and Grafana are the required dev observability stack, vendored Helm-free into Kustomize by [TKT-038](../tickets/TKT-038-helmfree-dev-infra.md). Today the stack is **not** in shared infra: `infrastructure/kustomize/overlays/infra/kustomization.yaml` says it is excluded and `infrastructure/kustomize/infra/kustomization.yaml` omits it. It is applied only by `setup-local.sh` step 7 when `--observability` is passed, and by `Tiltfile`'s fullstack-only block. Consequently `--infra-only` has no observability unless the extra flag is supplied, and Tilt's infra-only mode does not manage it. [TKT-411](../tickets/TKT-411-nats-nui-dev-infra-tilt.md) is the pattern precedent for one Kustomize declaration plus a declarative Tilt `k8s_resource`. The user's ruling is explicit: it **must start on either `setup-local --infra-only` or fullstack**.

## Scope

- In scope:
  - `infrastructure/kustomize/infra/kustomization.yaml` — add `  - observability/` once.
  - `infrastructure/kustomize/overlays/infra/kustomization.yaml` — replace the stale exclusion comment.
  - `Tiltfile` — delete the standalone observability `k8s_yaml`; place only the three `k8s_resource` declarations in the shared section.
  - `infrastructure/scripts/setup-local.sh` — delete step 7's echo + conditional; update the four flag carriers.
  - `infrastructure/kustomize/infra/observability/kustomization.yaml` — two header comment lines only (R5/R9).
  - `docs/architecture/ports.md` — the `3030` and `4317` note cells only (R9).
  - This ticket and the `docs/tickets/README.md` index row.
- Out of scope / non-goals:
  - Editing observability resources, versions, dashboards, admin secret or labels.
  - Editing `scripts/check-ports.sh`; a named follow-up is recorded instead.
  - Starting services, applying manifests to a cluster, or verifying pod readiness.
  - Adding ports, PVCs, env vars, credentials or dependencies.
- Interface boundaries consumed by this ticket:
  - [TKT-038](../tickets/TKT-038-helmfree-dev-infra.md) / [ADR-006](../../docs/adr/ADR-006-observability-stack.md) own the Helm-free Kustomize layout and component choice. This ticket consumes `infra/observability` as an opaque resource and edits only its two header comment lines.
  - [TKT-033](../tickets/TKT-033-infra-only-setup.md)/[TKT-035](../tickets/TKT-035-tilt-always-modes.md) own setup-local mode selection; this ticket consumes the parsed modes and does not redesign flag derivation.
  - [TKT-411](../tickets/TKT-411-nats-nui-dev-infra-tilt.md) owns the one-declarative-`k8s_resource` Tilt pattern; this ticket repeats it for four already-declared workloads.
  - [TKT-071](../tickets/TKT-071-tilt-down-data-survival.md) owns PVC placement; this ticket adds no PVC.

## Implementation details

- `infrastructure/kustomize/infra/kustomization.yaml`: add exactly `  - observability/` to `resources:`. The directory form is valid because the component carries its own `kustomization.yaml` (unlike the explicit-file entries named in the file header; `temporal/` already uses the directory form).
- `infrastructure/kustomize/overlays/infra/kustomization.yaml`: keep `../../infra` as the sole resource; replace the three "Observability is NOT included here / applied separately" comment lines with a pointer that it arrives through `../../infra`.
- `Tiltfile`: **delete** the line `    k8s_yaml(kustomize('infrastructure/kustomize/infra/observability'))` (currently line 313). Place the three `k8s_resource` blocks for `tempo` (`port_forwards='4317'`, `resource_deps=['loki']`), `mimir` (`resource_deps=['tempo']`) and `grafana` (`port_forwards='3030'`, `resource_deps=['mimir']`) in the shared infra resource block, immediately before the first `if mode == 'staging':` (currently line 63) — i.e. after the shared `k8s_resource` block ending at line 233. Remove the fullstack-only copies at lines 316–330. No other Tilt branch is edited. Tilt ordering (`k8s_resource` vs `k8s_yaml`) is not live-validated under house rule 5; record `tilt file` validation as `not-run`.
- `infrastructure/scripts/setup-local.sh`: delete the `[7/9]` echo and the whole `if [ "$OBSERVABILITY" = "true" ]; then … fi` block (currently lines 301–305). Final pinned carriers: header usage comment line 13 ends with `--observability (deprecated — always on)`; help block line 61 says `--observability  Deprecated — stack is always on`; example line 100 drops `--observability` from the third command and adds a fourth example note that the flag is deprecated; echo at line 168 becomes `echo "Observability: always on (loki, tempo, mimir, grafana)"`. No step renumbering.
- `infrastructure/kustomize/infra/observability/kustomization.yaml`: replace only the header comments at lines 2–3 with "Applied as part of shared infra (`infrastructure/kustomize/infra/kustomization.yaml`) via `kubectl apply -k infrastructure/kustomize/overlays/infra`, and managed by Tilt in fullstack, infra-only and staging. Not applied separately."
- `docs/architecture/ports.md`: change the `3030` note from "fullstack only / Observability not in infra overlay" to "Tilt fwd in fullstack and infra-only / included in shared infra"; change the `4317` note from "Tilt fwd fullstack only" to "Tilt fwd in fullstack and infra-only". No other cell.
- Documentation: this ticket's `## Verification` records the exact commands run; no other architecture doc is edited.

## Prerequisites

- WHAT infra: none required for the lane. Text files and read-only `kubectl kustomize` rendering only.
- WHO provisions it: not applicable — no venue is created or mutated by this ticket.
- STOP LINE: if `kubectl` is unavailable, record the exact missing command path and use the text bars; never install, never improvise a cluster, never touch the durable 5432 venue. No agent may run `tilt up`, `setup-local.sh`, `kubectl apply` or start a service under this ticket.

## Plan

1. devops-deploy: apply the edits exactly as pinned in `## Implementation details`, in one atomic config commit with explicit pathspec.
2. devops-qa: run every AC bar verbatim, paste outputs into `## Verification`; run `node scripts/gate-doc-integrity.mjs --quiet`.
3. QA gate (owner: testing + QA agents + team lead): scoped static checks, `A`-floor code review by devops-lead, grade + per-criterion findings in `## Audit`.
4. Lead close-out (owner: devops-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-28 | Put observability in `infra/kustomization.yaml`, not in an overlay. | Shared infra is inherited by both overlays; one declaration serves fullstack, infra-only and staging with no duplicate. Staging gaining the already-required stack is consistent with ADR-006. | Overlay-only declaration (rejected: staging would still lack it); separate Tilt-only `k8s_yaml` (rejected: today's split leaves infra-only empty). |
| 2026-11-28 | Delete the step-7 apply instead of making it unconditional. | Step 6 already applies `overlays/infra`; a second apply path risks drift and duplicate history. | Keeping a second apply (rejected: redundant; Tilt manages the workloads). |
| 2026-11-28 | Keep `--observability` accepted as a deprecated no-op and update all four carriers. | Existing scripts invoke it; removing it outright breaks them for no gain, and leaving help/echo saying "excluded by default" would be false. | Rejecting the flag (rejected: gratuitous breakage); silent no-op with no help note (rejected: misleading). |
| 2026-11-28 | Shared Tilt `k8s_resource` declarations, not per-mode copies. | One declaration keeps port-forwards and dependency order identical across modes. | Duplicating the block per mode (rejected: two sources of truth). |
| 2026-11-28 | Pre-flight pass-1 fold: delete the standalone Tilt `k8s_yaml` rather than move it, make all AC bars mechanical, and correct the Goal/R2 contradiction. | Both pre-flight lanes returned HOLD (technical C+, composition C−): the draft said "move" while AC2 demanded deletion, used an impossible line anchor, and had six defective bars. Workloads arrive via the shared overlay load, so a standalone load is not needed. | Moving the `k8s_yaml` into the shared section (rejected: duplicate resources after R1); keeping per-mode copies (rejected: drift). |
| 2026-11-28 | Allow comment-only edits to the observability kustomization header and add `ports.md` to scope; record `check-ports.sh` as a named follow-up. | Stale comments would otherwise become false at landing, and R5 must not hide that. `check-ports.sh` is a separate verification tool with its own flag contract. | Leaving both docs stale (rejected: false pins); editing `check-ports.sh` here (rejected: second lane and close bar). |

## Acceptance criteria

- [ ] **AC1 — Shared infra renders all four workloads. (R1)** Pass bar: `kubectl kustomize infrastructure/kustomize/overlays/infra > tmp/tkt413-infra.yaml && for w in loki tempo mimir grafana; do grep -qxF "  name: $w" tmp/tkt413-infra.yaml || exit 1; done; echo OK` → exit `0`, output `OK`. Text-only fallback if `kubectl` is absent: `grep -Fq '  - observability/' infrastructure/kustomize/infra/kustomization.yaml && ! grep -Rqs 'infra/observability' infrastructure/kustomize/overlays/*/kustomization.yaml && echo OK`.
- [ ] **AC2 — No standalone Tilt load; declarations shared. (R2)** Pass bar: `test "$(grep -c "k8s_yaml(kustomize('infrastructure/kustomize/infra/observability'))" Tiltfile)" -eq 0 && python3 - <<'PY' … PY` where the heredoc is: `lines=open('Tiltfile').read().splitlines(); first=next(i for i,l in enumerate(lines) if l.strip()=="if mode == 'staging':"); loc={k:next(i for i,l in enumerate(lines) if "workload='%s'"%k in l) for k in ('tempo','mimir','grafana')}; assert all(i<first for i in loc.values()), (loc,first); print('PASS')`. Expected: exit `0`, output `PASS`.
- [ ] **AC3 — Port/dependency strings are in the shared section only. (R3)** Pass bar: `python3 - <<'PY' … PY` asserting each of `port_forwards='4317'`, `port_forwards='3030'`, `resource_deps=['loki']`, `resource_deps=['mimir']` occurs at a line index < the first `if mode == 'staging':` and at **zero** line indices >= the first `if mode == 'fullstack':`; prints `PASS`, exit `0`.
- [ ] **AC4 — setup-local needs no flag. (R4)** Pass bar: `! grep -Fq 'kubectl apply -k infrastructure/kustomize/infra/observability' infrastructure/scripts/setup-local.sh && ! grep -Fq 'if [ "$OBSERVABILITY" = "true" ]' infrastructure/scripts/setup-local.sh && grep -Fq -- '--observability)' infrastructure/scripts/setup-local.sh && grep -Fq 'Observability: always on (loki, tempo, mimir, grafana)' infrastructure/scripts/setup-local.sh && grep -Fq 'Deprecated — stack is always on' infrastructure/scripts/setup-local.sh && echo OK` → exit `0`, output `OK`. Plus `bash -n infrastructure/scripts/setup-local.sh` → exit `0`.
- [ ] **AC5 — Component resources byte-identical. (R5)** Pass bar: `test -z "$(git diff --stat 2ddf13fd..HEAD -- infrastructure/kustomize/infra/observability/loki.yaml infrastructure/kustomize/infra/observability/tempo.yaml infrastructure/kustomize/infra/observability/mimir.yaml infrastructure/kustomize/infra/observability/grafana.yaml infrastructure/kustomize/infra/observability/grafana-admin.env)" && test -z "$(git log --oneline 2ddf13fd..HEAD -- infrastructure/kustomize/infra/observability/loki.yaml infrastructure/kustomize/infra/observability/tempo.yaml infrastructure/kustomize/infra/observability/mimir.yaml infrastructure/kustomize/infra/observability/grafana.yaml infrastructure/kustomize/infra/observability/grafana-admin.env)" && echo OK` → exit `0`, output `OK`.
- [ ] **AC6 — No new substrate and no off-scope paths. (R6)** Pass bar: `git diff --name-only 2ddf13fd..HEAD | grep -vE '^(Tiltfile|infrastructure/kustomize/infra/kustomization.yaml|infrastructure/kustomize/overlays/infra/kustomization.yaml|infrastructure/kustomize/infra/observability/kustomization.yaml|infrastructure/scripts/setup-local.sh|docs/architecture/ports.md|docs/tickets/TKT-413-.*\.md|docs/tickets/README\.md)$'` prints nothing; and `git diff 2ddf13fd..HEAD -- Tiltfile infrastructure/scripts/setup-local.sh | grep -E '^\+.*(CSPRNG_[A-Z_]*OBSERV|PVC|environmentVariable)'` prints nothing; exit `0`.
- [ ] **AC7 — No live action by the lane. (R7)** Pass bar: `grep -Fq 'NO-LIVE-ACTIONS: no tilt up, no kubectl apply, no setup-local.sh, no service start was executed by this lane.' docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md && ! grep -qnE '^\$ (tilt up|kubectl apply|setup-local\.sh)' docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md && test -s docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md && echo OK` → exit `0`, output `OK`.
- [ ] **AC8 — Doc integrity. (R8)** Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION=0`.
- [ ] **AC9 — A-floor code review filed. (R8)** Pass bar: `grep -Fq 'grade A' docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md && grep -Fq 'devops-lead' docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md && [ "$(grep -cE '^\| \*\*[A-G] —' docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md)" -ge 7 ] && echo OK` → exit `0`, output `OK`.
- [ ] **AC10 — Stale carriers updated. (R9)** Pass bar: `grep -Fq 'included in shared infra' docs/architecture/ports.md && grep -Fq 'Tilt fwd in fullstack and infra-only' docs/architecture/ports.md && ! grep -Fq 'Tilt fwd fullstack only' docs/architecture/ports.md && grep -Fq 'Not applied separately.' infrastructure/kustomize/infra/observability/kustomization.yaml && echo OK` → exit `0`, output `OK`.

## Files touched (TKT-413)

| Path | Change | Landing SHA |
| ---- | ------ | ----------- |
| `infrastructure/kustomize/infra/kustomization.yaml` | add `observability/` resource | pending |
| `infrastructure/kustomize/overlays/infra/kustomization.yaml` | replace stale comment | pending |
| `Tiltfile` | delete standalone load; shared `k8s_resource` block | pending |
| `infrastructure/scripts/setup-local.sh` | delete step 7; update flag carriers | pending |
| `infrastructure/kustomize/infra/observability/kustomization.yaml` | two header comments only | pending |
| `docs/architecture/ports.md` | `3030`/`4317` note cells | pending |
| `docs/tickets/TKT-413-observability-in-shared-infra-both-modes.md` | cut + pre-flight fold + close evidence | `2ddf13fd` |
| `docs/tickets/README.md` | index row | `2ddf13fd` |

## Risks / open questions

- **No live proof.** Tilt/K8s are not started by any lane under R7; the user runs `setup-local.sh --infra-only` or `setup-local.sh` to confirm. `tilt file` validation is `not-run` (house rule 5); record the exact missing command.
- **Named follow-up — `scripts/check-ports.sh`.** Its `--observability` flag still gates the 3030/4317 checks. Owner: devops-qa. Trigger: this ticket lands and the first user-run setup proves both modes; a separate ticket then decides whether to default those checks on. Not silently changed here.
- **Pre-existing evidence — license waiver.** [TKT-015](../tickets/TKT-015-waiver-agpl-observability.md) is `draft` with unticked ACs while `ADR-006` claims approval and `license-policy.md` says `waiver-needed`. This is consumed pre-existing evidence, not reopened here; owner devops-doc, trigger a separate license sweep.
- **Staging inheritance is intentional.** Adding the stack to shared infra gives staging the same four workloads; no staging-only wiring is added.

## Verification

_To be filled by devops-qa with executed AC commands and outputs._

NO-LIVE-ACTIONS: no tilt up, no kubectl apply, no setup-local.sh, no service start was executed by this lane.

## Audit

_To be filled by devops-lead at close: code-review grade, per-criterion findings, gate evidence, commit SHAs._
