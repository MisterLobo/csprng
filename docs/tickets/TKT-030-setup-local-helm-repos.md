# Ticket: Fix setup-local missing nats/openbao helm repos

- **Type:** bugfix
- **Tags:** devops, dx
- **Status:** done
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

`./infrastructure/scripts/setup-local.sh` runs end-to-end without `Error: repo nats not found` (and the same latent failure for `openbao`), so a developer gets a working local cluster from one script run.

## Background / context

User reported `Error: repo nats not found` when running setup-local. Triage: `setup-local.sh` step 7 installs `nats/nats` (line 68) and `openbao/openbao` (line 74), but step 3 only registers `ingress-nginx` (line 36) and `valkey` (line 37) repos before `helm repo update` (line 38). `Tiltfile` lines 39-47 is the in-repo source of truth for all four repo URLs (nats, openbao, valkey, grafana). Related: TKT-014 (local infra cluster, done — script written but actual cluster run deferred to sudo, which is why this slipped through).

## Scope

- In scope:
  - Add missing `helm repo add nats …` + `helm repo add openbao …` in setup-local.sh step 3, idempotent (`2>/dev/null || true`) like the valkey line, URLs matching Tiltfile.
  - Static verification (`bash -n`, idempotency grep, repo-name/chart-ref cross-check vs Tiltfile). Actual cluster run stays deferred (needs sudo + k3d).
- Out of scope / non-goals:
  - Grafana/observability repos in setup-local (script does not install that stack; Tiltfile-only).
  - Changing chart versions, values files, or install flags.
  - Running k3d/helm for real (requires elevated privileges; user runs it).

## Plan

1. DevOps slice: apply the two-line fix + static verification.
2. Supervisor: verify whole (read-back, bash -n, cross-check), owner-subagent commits own scope, index + session updated.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                                                                                                 | Reasoning                                                                                                                                                                                                                                                                                         | Alternatives rejected (and why)                                                                                                                                                                                                                                                                 |
| ---------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-06 | Ticket opened as bugfix for setup-local helm repos (not a silent edit)                                                                                                                                   | Patch/bug-fix work needs ticket trace per house rules; TKT-014 is done and its verification explicitly deferred the real cluster run, so this failure mode was never exercised                                                                                                                    | Editing script without ticket (rejected: loses decision trace for infra-affecting change)                                                                                                                                                                                                       |
| 2026-09-06 | (Supervisor) Root cause: step 3 registers only ingress-nginx + valkey repos, step 7 consumes nats + openbao charts                                                                                       | `setup-local.sh:36-38` vs `:68-80` read directly; `helm upgrade --install <repo>/<chart>` fails when `<repo>` was never added — matches reported `Error: repo nats not found` exactly                                                                                                             | Suspecting chart renames/network issues first (rejected: error names the repo, and Tiltfile proves the intended repo URLs exist in-repo)                                                                                                                                                        |
| 2026-09-06 | (devops-deploy) Added `helm repo add nats` + `helm repo add openbao` at setup-local.sh:38-39, idempotent (`2>/dev/null \|\| true`) matching the valkey line style, URLs byte-identical to Tiltfile:41,46 | Ticket scope explicitly authorized exactly these two lines before `helm repo update`; idempotency guard keeps reruns safe (same pattern as valkey line 37, which tolerates already-registered repos); Tiltfile is the in-repo source of truth for repo URLs so byte-identical copy prevents drift | Consolidating ingress-nginx line to the same idempotent style (rejected: out of scope — "nothing else in the script changes"; would alter existing behavior) / adding a grafana repo (rejected: script installs no observability stack, so no `grafana/*` chart ref exists — dead registration) |

## Acceptance criteria

- [x] `helm repo add nats` + `helm repo add openbao` present in setup-local.sh before `helm repo update`, URLs identical to Tiltfile, idempotent reruns safe
- [x] Every `helm upgrade --install <repo>/…` in the script has its `<repo>` registered earlier in the same script
- [x] `bash -n` clean; no other script behavior changed
- [x] Owner commit (atomic, scoped) after gates; ticket done; index + session updated

## Verification

`bash -n infrastructure/scripts/setup-local.sh` → CLEAN (no output, exit 0).

Repo/chart cross-check (`grep -n "helm repo add"` / `grep -n "helm upgrade --install"` on setup-local.sh):

- `helm repo add` lines: 36 ingress-nginx, 37 valkey, 38 nats, 39 openbao — all before `helm repo update` (line 40).
- `helm upgrade --install` refs: line 41 `ingress-nginx/ingress-nginx` (repo added :36 ✓); lines 56/63 `pg-operator`/`postgresql` use local `$PERCONA_CHARTS_DIR/charts/...` paths, no repo needed ✓; line 70 `nats/nats` (repo added :38 ✓); line 76 `openbao/openbao` (repo added :39 ✓); line 82 `valkey/valkey` (repo added :37 ✓).
- URL byte-identity vs Tiltfile:39-52: script `https://nats-io.github.io/k8s/helm/charts` == Tiltfile:41 ✓; script `https://openbao.github.io/openbao-helm` == Tiltfile:46 ✓; existing `https://valkey.io/charts` == Tiltfile:51 ✓.
- Grafana correctly NOT added: no `grafana/*` chart ref in setup-local.sh (observability stack is Tiltfile-only, lines 54-57 + 128-174); registering it would be dead config.

Real cluster run deferred (needs `sudo ./infrastructure/scripts/setup-local.sh` by user; no sudo, no cluster runs, no network calls in this slice).

## Risks / open questions

- Helm repo URLs drift between Tiltfile and setup-local.sh over time — consider a single shared source later (out of scope here).
- Real run still unverified (needs `sudo ./infrastructure/scripts/setup-local.sh` by user).
