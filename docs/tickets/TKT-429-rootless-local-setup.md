<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Rootless local k3d + Tilt setup (no sudo)

- **Type:** feature
- **Priority:** P2
- **Tags:** devops, dx, infra
- **Status:** in-progress
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** supervisor (author/cutter); devops-deploy (implementer, pending); devops-lead (QA/review, pending)
- **Created:** 2026-11-30
- **Linked sessions:** `docs/sessions/2026-11-30.md`

## Goal

`./infrastructure/scripts/setup-local.sh --staging` (and the default/`--infra-only` modes) provisions the same k3d cluster, namespace, PVCs, certs, infra overlay and Tilt handoff **as the current non-root user, with no sudo**. The cluster uses high host ports instead of 80/443, and app images continue to be built/pushed in-cluster by Kaniko. The sudo path is not patched in place — it is replaced by an explicit rootless posture with a clear refusal when the environment is not rootless.

## Requirements

- **R1 — Rootless assertion.** The script MUST refuse to run as root and MUST verify `DOCKER_HOST` resolves to a user-owned rootless socket (`docker info` reports `rootless`, socket owner is the invoking user) before any cluster command. `Supersedes: none`
- **R2 — No sudo anywhere in the handoff.** `setup-local.sh` MUST NOT call `sudo`, `runuser`, or depend on `SUDO_USER`; Tilt MUST be exec'd as the invoking user with the inherited `DOCKER_HOST`. `Supersedes: none`
- **R3 — High load-balancer ports.** k3d cluster creation MUST map high host ports (default `30080:80`, `30443:443`) instead of privileged 80/443, because `ip_unprivileged_port_start=1024` here. Ports MUST be env-overridable. `Supersedes: none`
- **R4 — Registry stays in-cluster.** App images MUST continue to use the Kaniko hooks + pinned `10.43.109.94:5000` registry; no host `docker_build` push path may be reintroduced. `Supersedes: none`
- **R5 — Static verification only.** No agent may run `sudo`, `k3d`, `docker`, `tilt`, `kubectl`, or any service. The user runs the live replication on the target machine. `Supersedes: none`

## Background / context

Measured on this machine (read-only): the current user is non-root, `DOCKER_HOST` points to a user-owned socket in the user runtime directory, `docker info --format '{{.SecurityOptions}}'` includes `name=rootless`, `k3d version v5.8.3`, and `/proc/sys/net/ipv4/ip_unprivileged_port_start` is `1024`. Machine-specific socket paths and usernames are deliberately omitted from this committed ticket.

Current `setup-local.sh` is sudo-rooted: usage `sudo ./…` (`:3,68,98-102`), `SUDO_USER` kubeconfig merge (`:211-214`), cluster creation with `--port 80:80@loadbalancer --port 443:443@loadbalancer` (`:179-185`), and a handoff block that re-execs Tilt via `runuser`/`sudo -u` and refuses root (`:310-351`). TKT-227 (sudo-mode implementation) is done; this ticket supersedes that posture for local development while preserving the same modes.

The in-cluster registry (`registry.yaml:4-12`) and Kaniko hooks exist because the rootless dockerd cannot reach host `localhost:5000` from the k3d node. Rootless k3d under the **same** daemon removes that split, but this ticket deliberately keeps Kaniko (the build path is verified) and does not reintroduce host Docker builds.

The staging guide (`docs/local-k8s-setup-and-deploy.md:51,79`) must be updated: no sudo, high ports, Kaniko image builds.

## Scope

- In scope: `infrastructure/scripts/setup-local.sh` (rootless assertion, no-sudo handoff, high ports, env overrides); `infrastructure/scripts/k3d-registries.yaml` only if the mirror must change for high ports (record evidence); `docs/local-k8s-setup-and-deploy.md` and `docs/architecture/ports.md` (host port rows); `Tiltfile` only if a Tilt forward must follow a changed host port (app ports are byte-frozen by the dev-port ruling).
- Out of scope: app manifests/Dockerfiles, Kaniko hooks/templates (TKT-425/427), env ConfigMaps/Secrets, prod deployment, cluster recreation by an agent, ADR authoring (architect lane if a front-door contract is needed).

**Interface boundaries:** the k3d cluster is owned by `setup-local.sh`; this ticket rewrites its creation. Tilt is consumed unchanged except for host-port alignment. The in-cluster registry pin and Kaniko assets are read-only here.

**Implementation-slice scope note (2026-11-30).** Only four paths changed: `infrastructure/scripts/setup-local.sh`, `docs/local-k8s-setup-and-deploy.md`, `docs/architecture/ports.md`, and this ticket. `infrastructure/scripts/k3d-registries.yaml` is untouched — its mirror pins the in-cluster ClusterIP `10.43.109.94:5000`, while the host-port remap is a k3d load-balancer binding, so no mirror entry follows the changed host ports. `Tiltfile` is untouched — no app port-forward derives from the LB host ports. Other tickets with historical sudo setup references were discovered by grep but deliberately not edited (out of scope, append-only discipline). No AC was ticked, no Status flipped, no close verdict filed.

## Implementation details

- Replace the sudo header/usage with rootless invocation; add a fail-closed preflight: `id -u != 0`, `DOCKER_HOST` non-empty and socket exists/owned by the user, `docker info` contains `rootless`. Exit 2 with a class-only message before any cluster command on failure.
- Keep mode flags (`--staging`, `--infra-only`, `--recreate`, `--mtls`, help) byte-identical in behavior; only the provisioning/handoff changes.
- Cluster create: `--port "${HTTP_HOST_PORT:-30080}:80@loadbalancer" --port "${HTTPS_HOST_PORT:-30443}:443@loadbalancer"`; keep registry-create + registry-config + k3s-arg lines unless evidence requires change.
- Handoff: `exec tilt up -- --mode="$TILT_MODE"` as the current user, inheriting `DOCKER_HOST`; remove SUDO_USER/HOME rewrite and runuser/sudo branches.
- Docs: update setup guide command examples (no sudo), high host ports, and the image-build section (Kaniko, not five `docker_build`s); update ports.md host port rows for 30080/30443 as local-only overrides.
- Record a by-addition note in TKT-419/other venue tickets only if they reference sudo (discover by grep; do not edit unrelated tickets).

## Plan

1. Research/read-only: confirm which lines of `setup-local.sh` and docs assume sudo/80/443; no cluster commands.
2. Implement the rootless script + docs changes.
3. Static verification: `bash -n`, grep no sudo/runuser/SUDO_USER in setup-local.sh, grep high ports, YAML/Markdown sanity, doc-integrity REGRESSION=0, path-leak gate.
4. User live replication on a clean machine is the only proof of cluster creation and Tilt handoff.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-30 | Cut TKT-429 rather than edit the sudo path in place | The sudo handoff block is load-bearing (SUDO_USER, runuser, privileged ports); replacing it is a new posture with its own close bar. | Patch sudo script (rejected: mixed posture, unverifiable). |
| 2026-11-30 | `in-progress` at cut | User directly instructed "lets setup a rootless infra and Tilt". | Draft pre-flight (rejected: user-dispatched work). |
| 2026-11-30 | P2 | Without rootless, agents cannot run the setup (house rule 1) and the daemon split forces Kaniko complexity. | P4 (rejected: blocks automation and portability). |
| 2026-11-30 | Keep Kaniko despite rootless daemon | The Kaniko build/push path is verified; reintroducing host `docker_build` would be an untested parallel path. | Host Docker builds (rejected: unverified, reopens the namespace split). |
| 2026-11-30 | Run one fail-closed preflight before any cluster command | R1/R5: root refusal, `DOCKER_HOST` socket existence + owner check, and the `docker info` rootless check live in one function that exits 2 with a class-only `Error:` line; machine-specific socket paths and usernames stay out of committed bytes. | Inline checks after cluster create (rejected: would already have touched infra). |
| 2026-11-30 | Inherit `DOCKER_HOST`; delete the hardcoded socket literal and the user-switch handoff | The old handoff overrode `DOCKER_HOST` with a uid-specific literal and re-exec'd Tilt through a user switch, contradicting R2 and making the validated socket irrelevant. A direct `exec tilt up` keeps one authority and the current user's environment. | Keep the user-switch re-exec (rejected: `sudo`/`runuser` path is forbidden by R2 and house rule 1). |
| 2026-11-30 | High load-balancer host ports with env overrides only | Rootless hosts cannot bind privileged 80/443; defaults `30080`/`30443` with `HTTP_HOST_PORT`/`HTTPS_HOST_PORT` keep the venue flexible. This is a local host binding, not a prod ingress value, and no in-cluster Service port follows it. | Keep `80:80`/`443:443` (rejected: privileged bind fails on this venue). |
| 2026-11-30 | Correct the guide's image-build section rather than leave the five-`docker_build` claim | At this HEAD `runtime_images()` has only gateway + ops host builds; core/signal/ai/pgtest build in-cluster through the Kaniko hooks (TKT-425/427/428). Five host builds would contradict the tree and the rootless rationale. | Leave the stale text (rejected: contract drift). |
| 2026-11-30 | No edits to other tickets, the registry mirror, or the Tiltfile | A grep discovered historical sudo setup references in other tickets, but the hard scope binds this slice to four paths and R5 forbids live checks; there is no evidence a mirror or app port must change. The mirror pins the in-cluster ClusterIP, not a host port. | Edit those tickets / `k3d-registries.yaml` (rejected: out of scope, no evidence). |

## Acceptance criteria

- [ ] **AC1 — no sudo.** `grep -nE 'sudo|runuser|SUDO_USER' infrastructure/scripts/setup-local.sh` → exit 1 (no match).
- [ ] **AC2 — rootless preflight.** `bash -n` → 0; grep proves root refusal + `DOCKER_HOST` socket-owner check + `docker info` rootless check before cluster command.
- [ ] **AC3 — high ports.** grep proves default `30080`/`30443` load-balancer mappings with env overrides; no `80:80@loadbalancer`/`443:443@loadbalancer`.
- [ ] **AC4 — Tilt handoff.** grep proves `exec tilt up -- --mode="$TILT_MODE"` as current user with inherited DOCKER_HOST.
- [ ] **AC5 — docs.** grep proves setup guide no longer says `sudo ./…` and mentions high ports + Kaniko builds.
- [ ] **AC6 — live proof (USER-RUN).** On a clean machine, `./infrastructure/scripts/setup-local.sh --staging` creates the cluster and Tilt up works without sudo. Unticked until user confirms.

## AC waivers

(none at cut; AC6 intentionally unticked while `in-progress`)

## Verification

Implementation lane pastes executed static evidence here BY ADDITION. No cluster/service command may appear.

### Static evidence (implementation lane, 2026-11-30)

No agent ran `sudo`, `k3d`, `docker`, `tilt`, `kubectl`, a port-forward or any service; AC6 stays user-owned and unticked.

| Bar | Command | Result |
| --- | --- | --- |
| Syntax | `bash -n infrastructure/scripts/setup-local.sh` | exit 0, no output |
| AC1 | `grep -nE 'sudo\|runuser\|SUDO_USER' infrastructure/scripts/setup-local.sh` | exit 1, no match |
| AC2 | grep of `setup-local.sh:170-209` | `id -u` root refusal, `DOCKER_HOST` non-empty + `unix://` socket + `stat -c '%u'` owner check, `docker info --format '{{.SecurityOptions}}'` piped to `grep -qi rootless`, `rootless_preflight \|\| exit 2` — all before Step 1 at `:218` |
| AC3 | grep of `setup-local.sh:229-230` | `--port "${HTTP_HOST_PORT:-30080}:80@loadbalancer"` and `--port "${HTTPS_HOST_PORT:-30443}:443@loadbalancer"`; no privileged-literal mapping remains |
| AC4 | grep of `setup-local.sh:339-360` | `exec tilt up -- --mode="$TILT_MODE"` as the current user; no user-switch branch and no hardcoded socket assignment; `FORCE_CORE_IMAGE=1` / `CORE_KANIKO_WATCH_SECONDS=900` retained |
| AC5 | grep of `docs/local-k8s-setup-and-deploy.md` | no `sudo`/`SUDO_USER`/`runuser` (exit 1); `30080`/`30443`, the rootless preflight and the Kaniko builds are documented; `docs/architecture/ports.md:70-73` adds the local-only host rows |
| Doc gate | `node scripts/gate-doc-integrity.mjs --quiet` | exit 0, `REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, before and after the doc edits |
| Path leak | `node scripts/gate-path-leak.mjs --staged` | PASS on each committed slice (see session for exact per-commit results) |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-30 | devops-lead | Static gate + code review | pending |
| 2026-11-30 | devops-qa | Doc-integrity gate (FINAL, read-only) | pending |
| 2026-11-30 | devops-lead | Close verdict + commits | pending |

## Files touched (TKT-429)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-429-rootless-local-setup.md` | 2026-11-30 | <cut commit> |
| `docs/tickets/README.md` (index row) | 2026-11-30 | <cut commit> |
| `infrastructure/scripts/setup-local.sh` | 2026-11-30 | `e986113c5` |
| `docs/local-k8s-setup-and-deploy.md` | 2026-11-30 | `8d0931740` |
| `docs/architecture/ports.md` | 2026-11-30 | `6a9074852` |

## Risks / open questions

- Rootless k3d with `--registry-create` and the node-side mirror needs live verification; no agent can run it here.
- Changing host load-balancer ports may affect any docs/tests that assume `localhost` 80/443 — grep before editing and record residual references.
- This ticket does not set up prod or a remote machine; it makes this repo's local venue reproducible by the user without sudo.
