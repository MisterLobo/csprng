# Ticket: Wrap Tilt invocation in setup-local

- **Type:** feature
- **Tags:** devops, dx
- **Status:** done
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

`sudo ./infrastructure/scripts/setup-local.sh` finishes by launching Tilt itself (mode selectable, default infra), so one command takes a developer from zero to a running dev loop (cluster + infra + Tilt-supervised apps) with no second manual step.

## Background / context

User directed: "wrap the Tilt command in setup-local" (with setup-local.sh open). Current state: setup-local.sh provisions k3d + helm infra and exits with "Next steps" pointers (`setup-local.sh:91-96`); Tilt runs separately (`tilt up -- --mode=infra`, TKT-031). Tilt v0.37.3 installed. Related: TKT-014 (cluster setup), TKT-030 (helm repos), TKT-031 (Tilt-managed dev).

## Scope

- In scope:
  - `--tilt-mode=full|infra|none` flag on setup-local.sh, default `infra` (matches the TKT-031 Tilt-supervised native-dev direction; `full` preserved as option; `none` preserves old exit-after-verify behavior).
  - Privilege drop: script runs under sudo, Tilt must run as the invoking user (`$SUDO_USER`, `runuser`/`sudo -u`); never run Tilt as root. Plain-user invocation (no sudo) runs Tilt directly.
  - Final-step `exec` semantics (Tilt replaces the script; it blocks by design) with a clear handoff message.
- Out of scope / non-goals:
  - Removing setup-local's own helm installs (TKT-014 contract + standalone use stay; Tilt helm_resources convergently adopt the same releases/values — note, don't restructure).
  - Changing Tiltfile modes, per-app scripts, or values files.
  - Running k3d/Tilt for real (needs sudo + cluster; user runs it).

## Plan

1. DevOps slice: implement flag + priv-drop + exec handoff in setup-local.sh.
2. Supervisor: verify whole (read-back, bash -n, arg-path dry checks without cluster), owner commits own scope, index + session updated.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                                                                         | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                       | Alternatives rejected (and why)                                                                                                                                                                                                                                                                                                                                                                       |
| ---------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-06 | Ticket opened for Tilt-in-setup-local wrap (not a silent script edit)                                                                                                            | User-visible behavior change to the repo's front-door provisioning script; needs trace                                                                                                                                                                                                                                                                                                                          | Editing setup-local without ticket (rejected: hides entry-point behavior change)                                                                                                                                                                                                                                                                                                                      |
| 2026-09-06 | (Supervisor) Default `--tilt-mode=infra`, keep `full` + `none`; Tilt runs as invoking user, never root; final-step exec                                                          | Infra mode is the TKT-031 native-dev direction; `none` preserves old behavior for CI/scripted use; Tilt-as-root would create root-owned state and break the dev loop (also violates no-sudo posture for dev tools); exec fits a blocking final step                                                                                                                                                             | Default `full` (rejected: heavyweight image builds + k8s runtimes by default; infra/native is the current dev path) / backgrounding Tilt with `&` (rejected: orphaned process, lost logs, unclear ownership) / restructuring helm installs out of setup-local (rejected: breaks TKT-014 standalone contract; helm adoption is convergent)                                                             |
| 2026-09-06 | (devops-deploy) Real-root-shell (EUID 0, no usable SUDO_USER) refusal exits 1, not 0                                                                                             | Exit 1 fail-fast signals mis-invocation to callers/CI; exit 0 would falsely report full success while the Tilt dev loop never started, hiding a broken setup                                                                                                                                                                                                                                                    | Exit 0 after verify (rejected: silent skip looks like success; the user asked for a one-command zero-to-dev-loop, so a missing Tilt stage must be loud)                                                                                                                                                                                                                                               |
| 2026-09-06 | (devops-deploy) Step 9 appended after the existing trailing echoes; `none` exits before the tilt-binary check                                                                    | Keeps steps 1-8 byte-untouched and makes `none` output byte-identical to old behavior (same text, exit 0 as before); `none` must not require `tilt` installed since it never launches Tilt                                                                                                                                                                                                                      | Wrapping/skipping the old "Next steps" echoes for Tilt modes (rejected: would modify steps-1-8 region and remove context users still want before the handoff) / checking tilt binary before the `none` exit (rejected: would make `none` fail on machines without Tilt, breaking CI/scripted use)                                                                                                     |
| 2026-09-06 | (devops-deploy) Priv-drop via `runuser -u $SUDO_USER` preferred, `sudo -u $SUDO_USER` fallback; explicit `env HOME=<invoking-user-home>` only when HOME is /root; no login shell | `runuser` (util-linux) has no sudoers/PAM dependency and is standard on Linux; fallback covers minimal images lacking it; both are login-independent so no login-shell side effects; under sudo HOME is /root, which would mis-resolve the invoking user's kubeconfig (~/.kube), so HOME is restored from `getent passwd`; gating on HOME=/root avoids clobbering an explicitly-set HOME/KUBECONFIG environment | `su -` / `runuser -l` login shells (rejected: PAM/login side effects, env reset beyond what the handoff needs) / unconditionally overwriting HOME (rejected: would discard a deliberate KUBECONFIG/HOME override) / resolving `tilt` as root vs as target user (noted: `command -v tilt` runs pre-drop under root's PATH, the same PATH `runuser` inherits, so the check matches what exec will find) |
| 2026-09-06 | (devops-deploy) Verified without cluster/sudo/network via stub-PATH dry run; real `sudo` + `tilt up` run deferred to user                                                        | This environment must not provision a cluster or exec Tilt; stubs prove arg plumbing, step traversal, and the `none`-skips-Tilt property with zero side effects; help/invalid paths exit before step 1 by construction (parse block precedes it)                                                                                                                                                                | Running default/full/infra modes here (rejected: would exec real Tilt / touch a real cluster)                                                                                                                                                                                                                                                                                                         |

## Acceptance criteria

- [x] `--tilt-mode` flag parsed (full|infra|none, default infra, invalid value errors out with usage)
- [x] Tilt launched as invoking user even when script runs under sudo; root Tilt impossible by construction
- [x] `none` reproduces old behavior exactly (verify step + exit, no Tilt)
- [x] `bash -n` clean; steps 1-8 untouched
- [x] Owner commit (atomic, scoped) after gates; ticket done; index + session updated

## Verification

(devops-deploy, 2026-09-06 — no sudo, no cluster, no `tilt up`, no network.)

- `bash -n infrastructure/scripts/setup-local.sh` → clean (`SYNTAX OK`).
- Arg-path dry checks (all exit before step 1, no cluster touched):
  - `bash .../setup-local.sh --help` → exit 0; `-h` → exit 0.
  - `--tilt-mode=bogus` → exit 2 (usage to stderr); `--tilt-mode` (missing value) → exit 2; `--tilt-mode=` (empty) → exit 2; `--frobnicate` → exit 2.
- `--tilt-mode=none` stub-PATH dry run (stubs for k3d/kubectl/helm/git/sleep in `/tmp/opencode/stubs`, `PATH` prefixed):
  - Both `--tilt-mode=none` and `--tilt-mode none` → exit 0.
  - Stub log shows all of steps 1-8 traversed (k3d create, kubectl cluster-info/get, helm repo add/update + 5× upgrade --install, sleep); `git clone` not invoked because `/tmp/percona-helm-charts` already exists here (pre-existing step-4 guard, untouched).
  - Stdout is the exact old trailing output ("Next steps" + "Cluster tools" + "Percona notes"), no `[9/9]` handoff line; stub log contains no tilt/runuser/sudo invocation → Tilt never launched.
- `git diff` confirms scope: only the usage-comment header changed, the arg-parsing block was inserted before step 1, and step 9 was appended after the verify block; steps 1-8 have zero `-` lines (byte-untouched).
- NOT run (deferred to user per ticket): default/`full`/`infra` modes (would `exec tilt up`), any real `sudo`/k3d/helm invocation, any network access.
- `git status --short` scoped to touched files (see close-out evidence; only `infrastructure/scripts/setup-local.sh` + this ticket).

## Risks / open questions

- `tilt up` needs the user's kubeconfig for the new cluster — priv-drop must preserve HOME/kubeconfig resolution for $SUDO_USER.
- Setup-local helm installs + Tilt helm_resources co-manage the same releases — convergent by `helm upgrade --install` idempotency + shared values files, but first real run should confirm no fight.
