# Ticket: setup-local infra-only mode for native dev

- **Type:** feature
- **Tags:** devops, dx
- **Status:** done
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

`sudo ./infrastructure/scripts/setup-local.sh --infra-only` provisions cluster + data-plane infra (Percona operator/Postgres, NATS, OpenBao, Valkey) and nothing else — no ingress-nginx, no Tilt handoff — matching dev reality where apps run natively on the host.

## Background / context

User directed (with setup-local.sh open): "in dev apps run natively so add option to run local with infra only". Evidence: no `Ingress` objects exist anywhere under `infrastructure/kustomize`, and `Tiltfile` has zero ingress references — ingress-nginx currently serves nothing in-repo (future capacity for full-mode runtimes). Native apps reach infra via localhost port-forwards/env defaults, never via ingress. Related: TKT-014 (cluster setup), TKT-032 (`--tilt-mode` wrap).

## Scope

- In scope:
  - `--infra-only` flag: step 3 prints a skip notice in place (keeps `[3/8]` numbering stable) and installs nothing; step 9 Tilt handoff forced off with an info notice (infra-only means infra only).
  - Combining `--infra-only` with an explicit `--tilt-mode=full|infra` is a contradiction → usage error exit 2. (`--tilt-mode=none` + `--infra-only` is redundant but harmless — allow.)
  - Usage text + header comment document the flag and the combination rule.
- Out of scope / non-goals:
  - Removing ingress from default mode (full-mode future + existing behavior stay).
  - Tiltfile, per-app scripts, values files.
  - Running for real (sudo + cluster; user runs it).

## Plan

1. DevOps slice: implement flag + skips + combination guard in setup-local.sh.
2. Supervisor: verify whole (read-back, bash -n, safe arg-path checks, stub-PATH dry run showing skips), owner commits own scope, index + session updated.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                                                                                                      | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                               | Alternatives rejected (and why)                                                                                                                                                                                                                                                                                          |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 2026-09-06 | Ticket opened for --infra-only (not a silent script edit)                                                                                                                                                     | User-visible entry-point behavior; needs trace                                                                                                                                                                                                                                                                                                                                                                          | Silent flag addition (rejected: hides provisioning-scope change)                                                                                                                                                                                                                                                         |
| 2026-09-06 | (Supervisor) --infra-only skips ingress AND Tilt handoff; explicit --tilt-mode=full\|infra with it errors                                                                                                     | "Infra only" read literally: cluster + data plane, nothing else; launching Tilt (even infra mode supervising apps) exceeds that; explicit tilt-mode alongside is contradictory intent, fail fast beats silent override                                                                                                                                                                                                  | Skip ingress only, keep Tilt default (rejected: half-state — Tilt managing apps against an ingress-less cluster the user asked to exclude; confusing) / two-flag composition `--infra-only --tilt-mode=none` (rejected: more typing, undiscoverable; single preset is the request)                                       |
| 2026-09-06 | (Supervisor) Skip notice in place, keep [n/8] numbering static                                                                                                                                                | Stable log references across modes; the skip stays visible instead of silently renumbering steps                                                                                                                                                                                                                                                                                                                        | Dynamic renumbering (rejected: churn + unstable step refs in docs/logs)                                                                                                                                                                                                                                                  |
| 2026-09-06 | (devops-deploy) Explicit `TILT_MODE_EXPLICIT` tracker for the contradiction guard (set on both `--tilt-mode=<v>` and `--tilt-mode <v>`, checked after value validation)                                       | Default `TILT_MODE=infra` is indistinguishable from an explicit `--tilt-mode=infra` without a presence flag; the ticket allows bare `--infra-only` (implicit default) but forbids explicit `full\|infra`, so presence must be tracked separately. Checking after the existing value-validation keeps one error path for bad values and one for contradictions, both `set -euo pipefail` safe (initialized to `"false"`) | Inferring explicitness by comparing against default (rejected: false-positive on bare `--infra-only`, which must be allowed) / placing the guard before value validation (rejected: a bad value like `--tilt-mode=bogus` with `--infra-only` would report contradiction instead of the more precise invalid-value error) |
| 2026-09-06 | (devops-deploy) Step 3 wrapped in `if INFRA_ONLY` skip-branch with identical install body in `else`; step 9 `--infra-only` pre-guard placed before the existing `none` early-exit with its own `[9/9]` notice | Keeps `[3/8]`/`[9/9]` slots static per the decided design; the install commands are byte-identical (re-indented only) so default-mode behavior is unchanged; the pre-guard forces the same exit-after-verify outcome as `none` while leaving the `none` branch byte-untouched and reading naturally (infra-only notice, then the old silent `none` exit)                                                                | Separate `--tilt-mode=none` composition instead of a forced exit (rejected: ticket decided single-preset UX) / merging into the `none` branch with a combined condition (rejected: `none` would gain a notice it never had — behavior change outside scope)                                                              |

## Acceptance criteria

- [x] `--infra-only` skips ingress install (visible skip notice) and Tilt handoff (info notice), everything else runs
- [x] `--infra-only` + explicit `--tilt-mode=full|infra` → usage error exit 2
- [x] `--help` documents flag + rule; `bash -n` clean; steps 1-2/4-8 untouched
- [x] Owner commit (atomic, scoped) after gates; ticket done; index + session updated

## Verification

Owner: devops-deploy, 2026-09-06. No sudo, no cluster, no network (real sudo run deferred to user).

- `bash -n infrastructure/scripts/setup-local.sh` → clean (no output, exit 0).
- `--help` → exit 0, usage shows `--infra-only` block + combination rule + `--infra-only` example.
- Contradiction guard → exit 2 with usage on stderr in all explicit forms:
  - `--infra-only --tilt-mode=full` → `Error: --infra-only cannot be combined with an explicit --tilt-mode=full ...` exit 2
  - `--infra-only --tilt-mode=infra` (both `=` and space forms) → same, exit 2
- Allowed/redundant: `--infra-only --tilt-mode=none` passes arg parsing (proceeds to step 1; under stubs exits 0 with the `--infra-only` step-9 notice). Unknown-flag handling unchanged: `--bogus` → `Error: unknown option` + usage, exit 2.
- Stub-PATH dry run (`--infra-only`, stubs shadowing k3d/kubectl/helm/git/sleep/tilt/runuser/sudo, zero side effects) → exit 0; output traverses `[1/8][2/8][4/8][5/8][6/8][7/8][8/8]` plus both skip notices:
  - `[3/8] Skipping ingress-nginx (--infra-only: dev apps run natively)...`
  - `[9/9] Skipping Tilt handoff (--infra-only)...`
  - Full output in `/tmp/opencode/tkt033/out-infraonly.log`. Stub log (`STUB_LOG=/tmp/opencode/tkt033/stub-infraonly.log`):

```text
STUB k3d cluster delete csprng
STUB k3d cluster create csprng --registry-create localhost:5000 --k3s-arg --disable=traefik@server:0 --port 80:80@loadbalancer --port 443:443@loadbalancer --k3s-arg --disable=metrics-server@server:0
STUB sleep 5
STUB kubectl cluster-info
STUB helm upgrade --install pg-operator /tmp/percona-helm-charts/charts/pg-operator --namespace csprng --create-namespace --wait --timeout 5m
STUB helm upgrade --install postgresql /tmp/percona-helm-charts/charts/pg-db --namespace csprng --values infrastructure/helm/postgres-values.yaml --wait --timeout 10m
STUB helm upgrade --install nats nats/nats --namespace csprng --create-namespace --values infrastructure/helm/nats-values.yaml --wait --timeout 5m
STUB helm upgrade --install openbao openbao/openbao --namespace csprng --create-namespace --values infrastructure/helm/openbao-values.yaml --wait --timeout 5m
STUB helm upgrade --install valkey valkey/valkey --namespace csprng --create-namespace --values infrastructure/helm/valkey-values.yaml --wait --timeout 5m
STUB kubectl get pods -n csprng
STUB kubectl get svc -n csprng
```

- `grep -ci ingress` on stub log → 0 (no `helm repo add ingress-nginx` / `helm upgrade --install ingress-nginx`); `grep -cE 'STUB (tilt|runuser|sudo)'` → 0 (Tilt never invoked). No `STUB git` line because `/tmp/percona-helm-charts` pre-exists so the script's idempotent `[ ! -d ... ]` guard correctly skipped the clone; the `[4/8]` echo still traversed.
- Contrast: same stubs with `--tilt-mode=none` (no `--infra-only`) → exit 0 AND the stub log DOES contain the `helm repo add ingress-nginx` + `helm upgrade --install ingress-nginx ...` lines, proving the skip is conditional and the default path is untouched. The `none` early-exit itself is unchanged (silent exit after verify, no `[9/9]` notice).
- Scope: `git status --short -- infrastructure/scripts/setup-local.sh docs/tickets/TKT-033-infra-only-setup.md` → only `M infrastructure/scripts/setup-local.sh` (plus the untracked ticket file itself, owned by Supervisor); `git diff` shows steps 1-2/4-8 bodies byte-identical (step 3 install block re-indented only), no Tiltfile/per-app/values changes.
- NOT run: real `sudo ./infrastructure/scripts/setup-local.sh --infra-only` against a cluster (needs docker daemon + network + sudo; explicitly out of scope — user runs it).

## Risks / open questions

- Later `tilt up -- --mode=full` on an infra-only cluster will have unserved Ingress objects IF any are ever added (none exist in-repo today) — user re-runs setup without the flag to add ingress.
