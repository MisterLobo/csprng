<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Signal image build + two-tier env registry

- **Type:** bugfix
- **Priority:** P1
- **Tags:** devops, dx, backend
- **Status:** in-progress
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** supervisor (author/cutter); devops-deploy (implementer, pending); devops-lead (QA/review, pending)
- **Created:** 2026-11-30
- **Linked sessions:** `docs/sessions/2026-11-30.md`

## Goal

`tilt up -- --mode=staging` builds a working `csprng/signal` image and the Signal pod reaches Ready, using the same two-tier env layout as Core: shared `csprng-app-env` ConfigMap, app-specific `signal-config` ConfigMap, and a cluster-only Signal Secret for credentials. No env or cert bytes are baked into the Dockerfile.

## Requirements

- **R1 — Correct build context.** Signal's `docker_build` MUST use the context that contains `Cargo.toml`, `build.rs` and `src/`; the current `context='.'` fails with `/src: not found`. `Supersedes: none`
- **R2 — No baked env/certs.** `signal.Dockerfile` MUST contain no `ENV` block and no cert COPY; env comes from ConfigMaps/Secret, cert from the shared `csprng-dev-ca` ConfigMap mount at `/app/certs`. `Supersedes: none`
- **R3 — Two-tier env.** Every key in `apps/signal/.env` MUST be classified with evidence: non-secret app-specific → `signal-config`, credential-shaped → cluster-only Signal Secret, shared cross-app → `csprng-app-env`, unused → recorded with evidence. No credential in any ConfigMap. `Supersedes: none`
- **R4 — Narrow scope.** Only signal's `docker_build` block, `infrastructure/dockerfiles/signal.Dockerfile`, Signal env manifests/script, and the signal k8s resource deps may change. Core/gateway/ai/ops and all `k8s_resource` port-forwards stay byte-identical. `Supersedes: none`
- **R5 — Static verification only.** No `tilt`, `kubectl`, `docker`, port-forward or service command by an agent. `Supersedes: none`

## Background / context

User live rebuild reached signal after Core came up. Signal build fails:
```
ERROR IN: [builder 7/8] COPY src ./src
ERROR IN: [builder 4/8] COPY Cargo.toml Cargo.lock ./
Build Failed: ... "/src": not found
```
`infrastructure/dockerfiles/signal.Dockerfile` copies `Cargo.toml`/`Cargo.lock` and `src` from a root context that has no `src/`; `apps/signal` has `Cargo.toml`, `build.rs`, `src/`, but **no** `Cargo.lock` (the workspace lock is at repo root). The dummy-`main.rs` dependency-cache trick is therefore unnecessary and wrong. The Dockerfile HEALTHCHECK also uses `/health` while `apps/signal/src/controllers/health.rs:15-16` serves `/healthz`/`/readyz`.

Signal env sources: `apps/signal/.env` has 22 keys (including `OPENBAO_TOKEN`, `CSPRNG_JOIN_TICKET_SECRET`, `CSPRNG_JWT_SECRET`, `CSPRNG_TENANT_ADMIN_ASSERTION_SECRET`, `CSPRNG_TURN_SECRET`, `REDIS_URL` with embedded password). `apps/signal/src/**` reads them via `std::env::var` (`auth/openbao.rs:148-221`, `auth/opaque.rs:351`, `initializers/initialize_socketio.rs:22,163,177`, `rtc/signaling/mod.rs:407-413`, `bin/main.rs:37-52`). `infrastructure/kustomize/base/kustomization.yaml:61-63` currently has only `PORT=8080` in `signal-config`.

Core's pattern (`TKT-425`) is the reference: ConfigMap + Secret created by a user-run Tilt hook from gitignored `.env`, mounted dev CA from `csprng-dev-ca`, no env in image.

## Scope

- In scope: signal `docker_build` block in `Tiltfile`; `infrastructure/dockerfiles/signal.Dockerfile`; `signal-config` literals in `base/kustomization.yaml`; a new Signal Secret + its creation hook script; `base/signal.yaml` `envFrom`/volume and probe paths if needed; `Tiltfile` Signal `resource_deps` to include the token hook.
- Out of scope: Core, gateway, ai, ops, web/admin, shared ConfigMap values unrelated to signal, port-forward changes, any cluster/run command.

**Interface boundaries (consumed):** `csprng-app-env` and `csprng-dev-ca` are owned by TKT-425 and are read-only here; this ticket adds signal-specific references to them. `runtime_images()` is owned by TKT-386/423; only the signal declaration changes.

## Implementation details

- Build: change signal context to `apps/signal`, `only=['.']`; Dockerfile builder copies `Cargo.toml`, `build.rs`, `src/` and runs `cargo build --release` directly (no dummy main, no Cargo.lock copy); runtime stages copy the binary and keep `src/` only if a real live-update step needs it — staging has no sync, so omit if unnecessary. Fix HEALTHCHECK to `/healthz`.
- Env: extend `signal-config` with non-secret signal values from gitignored `apps/signal/.env` (read by key name, never echo); create a cluster-only Secret (e.g. `signal-secrets`) from credential-shaped keys via a Tilt-invoked script; wire `envFrom` in `base/signal.yaml` to shared ConfigMap + `signal-config` + Secret. Keep explicit PORT/SOCKETIO_PORT entries that are already there.
- Cert: mount `csprng-dev-ca` at `/app/certs` read-only in `base/signal.yaml` so `OPENBAO_CACERT`/`NATS_TLS_CA` paths resolve; no cert COPY in the Dockerfile.
- Probes: liveness `/healthz`, readiness `/readyz` (matching `apps/signal/src/controllers/health.rs:15-16`).
- Record the full env-source map in the ticket with `file:line` evidence.

## Plan

1. Implement build + env changes.
2. Static verification: Starlark compile, YAML parse, `bash -n` on any hook, grep proof no env/cert baked, doc-integrity REGRESSION=0, path-leak gate.
3. User live rebuild is the only proof of a Ready pod.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-30 | Cut TKT-427 rather than widen TKT-425/TKT-426 | Those tickets are scoped to Core and gateway respectively; signal has its own build and env inputs. | Fold into another app ticket (rejected: separate close bar and scope). |
| 2026-11-30 | `in-progress` at cut | User directly reported the build failure and ordered the next app. | Draft pre-flight (rejected: user-dispatched fix). |
| 2026-11-30 | P1 | Signal cannot start; it is required for RTC/auth. | Lower band (rejected: dead workload). |

## Acceptance criteria

- [ ] **AC1 — build context correct. (R1)** `grep -Fq "context='apps/signal'" Tiltfile` → exit 0; `grep -c 'COPY src' infrastructure/dockerfiles/signal.Dockerfile` matches the new app-relative context.
- [ ] **AC2 — no baked env/certs. (R2)** `grep -c '^ENV ' signal.Dockerfile` → 0; `grep -c 'COPY.*cert' signal.Dockerfile` → 0.
- [ ] **AC3 — env registry. (R3)** YAML parse + grep proof: every `.env` key classified, zero credentials in ConfigMaps, Signal Secret hook present.
- [ ] **AC4 — probes correct. (R4)** `base/signal.yaml` liveness `/healthz`, readiness `/readyz`.
- [ ] **AC5 — Starlark parses. (R5)** `python3 -c "compile(open('Tiltfile').read(),'Tiltfile','exec')"` → exit 0.
- [ ] **AC6 — live proof (USER-RUN).** Signal pod Ready with pinned image ref. Unticked until user confirms.

## AC waivers

(none at cut; AC6 intentionally unticked while `in-progress`)

## Verification

Implementation lane pastes executed static evidence here BY ADDITION. No cluster/service command may appear.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-30 | devops-lead | Static gate + code review | pending |
| 2026-11-30 | devops-qa | Doc-integrity gate (FINAL, read-only) | pending |
| 2026-11-30 | devops-lead | Close verdict + commits | pending |

## Files touched (TKT-427)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-427-signal-build-and-env.md` | 2026-11-30 | <cut commit> |
| `docs/tickets/README.md` (index row) | 2026-11-30 | <cut commit> |

### By-addition decision (2026-11-30) — port-forward sequencing

The user first asked to drop gRPC host forwards (apps use in-cluster Service DNS and only HTTP probes need host access) — landed as `73696055a`, which also added HTTP probe forwards in staging (`gateway 13000:3000`, `core 8080`, `signal 8081:8080`, `ai 8082:8080`, `ops 8083:8080`). The user then corrected: **remove the gRPC forwards only once every app is verified up and running**. Restored in `504b4d13e`; both HTTP and gRPC forwards are present in fullstack and staging. The earlier removal is retained as landed history and is SUPERSEDED by this ruling. Removal trigger: all app workloads Ready and probed, after which a separate narrow commit drops only the gRPC entries.

### By-addition decision (2026-11-30) — build Signal with in-cluster Kaniko, not host `docker_build`

The user ruled: "same way as core build the images via kaniko dont you think". The host `docker_build` push to `localhost:5000` was proven impossible (rootless dockerd runs in its own network namespace; `registry.yaml:4-12`), and Core now works only because Kaniko builds and pushes inside the cluster. Therefore Signal's image MUST be built by a Kaniko Job from a tarball of the local working tree, using `csprng-dev-ca`-style shared infrastructure. The earlier AC1 (`context='apps/signal'` in a `docker_build`) is SUPERSEDED by this decision; the Dockerfile/context fix and the two-tier env work remain.

Implementation shape: generalise Core's on-demand assets into reusable, parameterised ones so later apps (gateway, ops, ai, web, admin) can reuse them: a shared `build-context` PVC (already exists), a Job template parameterised by app name, `ensure-app-image.sh <app> <context-dir>` (probe → tarball → helper pod `kubectl cp` → Job → wait → re-probe), and `watch-app-kaniko-logs.sh` (read-only log stream). Core's currently-working `core-kaniko-job.yaml` / `ensure-core-image.sh` / `watch-core-kaniko-logs.sh` stay byte-identical — do not refactor a verified workload. Tiltfile: remove Signal's `docker_build`; add guarded `local_resource('signal-image', ...)` (resource_deps keep registry) and `signal-kaniko-logs`; Signal's `k8s_resource` depends on `signal-image` plus the existing deps. Keep bare selector contract for other apps and all port-forwards untouched. Record that convergence of Core onto the generic assets is a follow-up after all apps are verified.

## Risks / open questions

- Signal still uses a host `docker_build`; the rootless dockerd push path may fail as it did for Core. If so, Kaniko migration is a follow-up.
- The opaque setup file (`opaque-setup.bin`) may need to be delivered into the pod; record evidence if it does.
- Staging's gRPC port forwards for signal remain absent by prior ruling; user asked for gRPC on all built modes for specific apps only.
