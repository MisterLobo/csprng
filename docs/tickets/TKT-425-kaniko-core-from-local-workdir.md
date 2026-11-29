<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Build the Core image in-cluster with Kaniko from the local working tree

- **Type:** feature
- **Priority:** P1
- **Tags:** devops, k8s, dx
- **Status:** in-progress
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** supervisor (author/cutter); devops-deploy (implementer, pending); devops-lead (QA/review, pending); devops-lead (closer, pending)
- **Created:** 2026-11-30
- **Linked sessions:** `docs/sessions/2026-11-30.md`

## Goal

Tilt's `staging` (and `fullstack`) mode builds the `core` image **in-cluster** with Kaniko from the local working tree and pushes it straight to the pinned registry `10.43.109.94:5000`, so the Core pod pulls a real image and becomes Ready. The host-side `docker push` to `localhost:5000` is removed for Core. `infra-only` is unchanged.

## Requirements

- **R1 — In-cluster build.** Core's image MUST be built by a Kaniko Job inside the cluster, using the pgtest pattern (`infrastructure/kustomize/infra/registry/pgtest-kaniko-job.yaml`) as the reference: ConfigMap-delivered Dockerfile, Job applied on demand, pinned ClusterIP destination, `--insecure`. `Supersedes: none`
- **R2 — Local working-tree context.** The build context MUST come from the local working tree (`apps/core/go.mod`, `go.sum`, `cmd/`, `internal/`), delivered into the cluster by a host-side script that Tilt invokes as a `local_resource`; no git-origin clone is acceptable. `Supersedes: none`
- **R3 — Fail-closed idempotence.** The build hook MUST probe the registry manifest first (200 = no-op, 404 = build), fail closed on unexpected probe results, and re-probe after the Job completes, mirroring `infrastructure/scripts/ensure-pgtest-image.sh`. `Supersedes: none`
- **R4 — No host Docker push for Core.** Core MUST NOT be declared via `docker_build` in Tilt; the manifest image MUST reference the pinned in-cluster registry so kubelet never resolves a bare `csprng/core` name. `Supersedes: none`
- **R5 — Static verification only.** No agent may run `kubectl`/`tilt`/`docker`/port-forwards or start a service; the user runs all live checks. `Supersedes: none`

## Background / context

TKT-423 established that Tilt injects the pinned ref but `docker push` to `localhost:5000` fails with `connect: connection refused` even while a host port-forward listens on `[::1]:5000`. `infrastructure/kustomize/infra/registry/registry.yaml:4-12` records why: the shell's `DOCKER_HOST` resolves to a **rootless dockerd in its own network namespace**, so host `localhost` is not the daemon's `localhost`. No host port-forward can bridge it. The user ruled: use Kaniko, with the **local workdir** as context.

Core build inputs measured: `apps/core/go.mod` 8 KB, `go.sum` 28 KB, `cmd/` 804 KB, `internal/` 13 MB, 928 files, tarball ≈ 2.9 MB. Context delivery must therefore use a PVC + `kubectl cp` helper pod (a ConfigMap cannot hold 2.9 MB; the 1 MiB limit applies). The PVC must live in `infrastructure/kustomize/data` (outside Tilt) so `tilt down` cannot delete it, per TKT-071.

The pgtest Job is the proven reference: `infrastructure/kustomize/infra/registry/pgtest-kaniko-job.yaml` (Job, `gcr.io/kaniko-project/executor:latest`, `privileged: true`, `--context=/workspace`, `--destination=10.43.109.94:5000/csprng/pgtest:latest`, `--insecure`) and `infrastructure/scripts/ensure-pgtest-image.sh` (registry probe, ConfigMap create, stale-Job guard, apply, wait, re-probe).

## Scope

- In scope (CORE ONLY):
  - A new PVC manifest in `infrastructure/kustomize/data/` for the build context.
  - A new Kaniko Job template under `infrastructure/kustomize/infra/registry/` for Core.
  - A new host-side hook script under `infrastructure/scripts/` that tars the local Core inputs, copies them into the PVC via a short-lived helper pod, applies the Job, waits, verifies, and cleans up.
  - `Tiltfile`: replace Core's `docker_build` with a `local_resource` hook; keep the other four `docker_build` calls, `default_registry`, gRPC forwards, and the registry-port-forward bridge byte-identical; change Core's app-resource dependency to the new hook.
  - `infrastructure/kustomize/base/core.yaml`: image ref to the pinned in-cluster registry.
  - `docs/tickets/TKT-423...`: by-addition scope note that this supersedes its Core host-build path (do not rewrite history).
- Out of scope / non-goals:
  - gateway, signal, ai, ops, web, admin builds (still host `docker_build` for now).
  - Any change to `apps/core` source, Dockerfile semantics beyond the builder image already fixed in TKT-423, or the staging overlay's label contract.
  - Running any cluster/service command by an agent (R5).
  - Cluster recreation, PVC deletion, or any destructive operation.

**Interface boundaries (consumed):** pgtest's Kaniko Job + hook are read-only references; this ticket owns new Core-specific copies. `default_registry` is consumed unchanged but no longer applies to Core. The Tilt `runtime_images()` helper is owned by TKT-386/423; this ticket removes exactly one declaration from it and adds one `local_resource` outside it. The PVC set is owned by `infrastructure/kustomize/data`; this ticket adds one file there and does not edit existing PVCs.

## Implementation details

- PVC: `build-context` in namespace `csprng`, local-path StorageClass, modest size (e.g. 2Gi), declared in a new file under `infrastructure/kustomize/data/` so `setup-local.sh` step 4 applies it and `tilt down` cannot delete it.
- Job template: Core-specific copy of the pgtest Job with placeholders for tag and destination; `--context=<job workspace>/core`, `--dockerfile=<job workspace>/core/Dockerfile`, `--destination=10.43.109.94:5000/csprng/core:latest` and a second `--destination=...:staging` so either overlay tag resolves. Dockerfile delivered via ConfigMap from `infrastructure/dockerfiles/core.Dockerfile` as in pgtest.
- Hook script (user-run via Tilt `local_resource`): mirror `ensure-pgtest-image.sh` structure — registry-ready gate; short-lived `kubectl port-forward svc/registry` probe of `/v2/csprng/core/manifests/<tag>`; 200 no-op; 404 → create/update ConfigMap, ensure PVC, start a helper pod mounting it, `kubectl cp` a tar of `go.mod`, `go.sum`, `cmd`, `internal` into the Job workspace path under `core/`, delete helper, apply Job, wait ≤30m, re-probe, exit non-zero if still absent; unexpected probe status → exit 2. Concurrency: if a Core Kaniko Job is Running, wait rather than delete.
- Tiltfile: remove Core's `docker_build` block from `runtime_images()`; add `local_resource('core-image', cmd='./infrastructure/scripts/ensure-core-image.sh', ...)` outside the helper, guarded by `if mode != 'infra-only':`; Core's `k8s_resource` depends on `core-image` instead of (or in addition to) `registry-port-forward`.
- `base/core.yaml`: `image: 10.43.109.94:5000/csprng/core:latest` so kubelet pulls from the pinned registry without Tilt rewriting. Verify the staging overlay's `newTag: staging` behavior against this ref before choosing the final tag; record the evidence.
- All generated temp files (Job YAML, tarball) go under the repo's gitignored `tmp/`, never committed.

## Plan

1. Implement Core Kaniko PVC, Job template, hook script, Tiltfile and manifest changes.
2. Static verification: YAML parse, `bash -n`, Starlark compile, read-only kustomize render, doc-integrity gate; paste outputs into `## Verification`.
3. QA gate (devops-lead): seven-criterion code review, `A` floor, verdict in `## Audit`.
4. User live verification (user-run, agents never): `tilt up -- --mode=staging`, then `kubectl -n csprng get pods -o wide` showing Core Ready with a pinned image ref. Status → `done` only after this.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-30 | Cut TKT-425 rather than widen TKT-423 | TKT-423's scope was the host `docker_build` path; a new in-cluster build system with PVC, Job, and hook script is a separate feature with its own close bar. TKT-423 stays open for its other ACs. | Widen TKT-423 (rejected: breaks its narrow scope and audited history); no ticket (rejected: commit footer + QA gate). |
| 2026-11-30 | Kaniko in-cluster, context from local workdir via PVC + `kubectl cp` | The host `docker push` cannot reach the in-cluster registry because the rootless dockerd has its own network namespace (`registry.yaml:4-12`); git-origin context would not include local edits; ConfigMap cannot hold 2.9 MB. | Host port-forward (rejected: proven by push error + namespace evidence); git context (rejected: user chose local workdir); ConfigMap context (rejected: 1 MiB limit). |
| 2026-11-30 | Core only first | The user asked to start with the Core workload; the other four apps have separate build defects and remain host builds for now. | All five at once (rejected: larger blast radius, no live proof yet). |

## Acceptance criteria

- [ ] **AC1 — Core Kaniko Job template exists. (R1)** `test -s infrastructure/kustomize/infra/registry/core-kaniko-job.yaml` → exit 0; grep proves `--context=<job workspace>/core`, pinned `--destination`, `--insecure`.
- [ ] **AC2 — Hook script exists and is syntactically valid. (R2, R3)** `bash -n infrastructure/scripts/ensure-core-image.sh` → exit 0; grep proves registry probe, ConfigMap create, `kubectl cp`, Job apply, wait, re-probe, fail-closed exit.
- [ ] **AC3 — Build-context PVC is outside Tilt. (R2)** `grep -Fq '<pvc-file>' infrastructure/kustomize/data/kustomization.yaml` → exit 0; PVC file exists.
- [ ] **AC4 — Tilt no longer docker_builds Core. (R4)** `grep -c "        'csprng/" Tiltfile` → `4`; `grep -Fq "local_resource('core-image'" Tiltfile` → exit 0.
- [ ] **AC5 — Core manifest uses pinned registry. (R4)** `grep -Fq '10.43.109.94:5000/csprng/core' infrastructure/kustomize/base/core.yaml` → exit 0.
- [ ] **AC6 — Starlark and YAML parse. (R5)** `python3 -c "compile(open('Tiltfile').read(),'Tiltfile','exec')"` → exit 0; `python3 -c` YAML parse of new files → exit 0.
- [ ] **AC7 — Live proof (USER-RUN).** Core pod Ready with image `10.43.109.94:5000/csprng/core:*`. Unticked until the user reports.

## AC waivers

(none at cut — AC7 is intentionally unticked while `in-progress`)

## Verification

Implementation lane pastes executed static evidence here BY ADDITION. No cluster/service command may appear.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-30 | devops-lead | Static gate + code review | pending |
| 2026-11-30 | devops-qa | **Doc-integrity gate (FINAL, read-only)** | pending |
| 2026-11-30 | devops-lead | Close verdict + commits | pending |

## Files touched (TKT-425)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-425-kaniko-core-from-local-workdir.md` | 2026-11-30 | <cut commit> |
| `docs/tickets/README.md` (index row) | 2026-11-30 | <cut commit> |

## Risks / open questions

- The hook script runs `kubectl` on the host and is invoked by Tilt (user-owned runtime); agents never run it.
- Helper-pod `kubectl cp` requires the PVC to be bound; fail-closed on timeout.
- Kaniko Job runs privileged, as in pgtest; acceptable only in this dev cluster.
- If kustomize transforms the pinned ref unexpectedly, record the rendered evidence and adjust the overlay rather than reverting the Kaniko path.
- `infra-only` must remain byte-identical; the new resources are guarded off there.
