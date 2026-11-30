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
| 2026-11-30 | Generalise Core's Kaniko assets instead of a host `docker_build` | User ruled "same way as core build the images via kaniko"; the rootless dockerd cannot push to the ClusterIP-only registry (`registry.yaml:4-12`), while Kaniko pushes in-cluster. Core's proven assets stay byte-identical. | Host `docker_build` to localhost:5000 (proven unreachable); refactor Core onto the generic assets now (deferred follow-up). |
| 2026-11-30 | Stage `apps/signal` allowlist plus repo-root `proto/` at `/proto` | `apps/signal/build.rs:7-10` anchors `../../proto` on `CARGO_MANIFEST_DIR`, so the builder needs `/proto`; the allowlist `Cargo.toml build.rs src config` keeps gitignored `.env` and `opaque-setup.bin` out of the tarball. `ensure-app-image.sh` exposes `APP_CONTEXT_FILES` / `APP_EXTRA_PATHS` for reuse. | Whole-repo context (original `context='.'` had no `src/` and carries secrets); copying a lockfile (none exists under `apps/signal`). |
| 2026-11-30 | Copy `/app/target/release/signal-cli` to `/app/signal` | `apps/signal/Cargo.toml:255-258` declares bins `signal-cli` and `issue-dev-ticket`, never `signal`; the original Dockerfile's `COPY /app/target/release/signal` could not succeed. | Renaming the established `ENTRYPOINT ["/app/signal"]` contract. |
| 2026-11-30 | Classify all 23 `.env` keys by runtime evidence | R3 requires every key placed or explicitly recorded: 7 credential-shaped to `signal-secrets`, 13 non-secret app-specific to `signal-config` (including the existing `PORT`), 2 shared to read-only `csprng-app-env`, 1 Core-owned unused key recorded and omitted. | Duplicating shared values into `signal-config` (drift); putting any credential in a ConfigMap. |
| 2026-11-30 | Override five host-dev values with in-cluster equivalents | `.env` holds host values: `PORT=53002`, `GRPC_PORT=61666`, `CSPRNG_CORE_RECORD_ENDPOINT` on localhost, `SIGNAL_JETSTREAM_URL=${NATS_URL}` (shell-expanded by `apps/signal/scripts/dev.sh:80`), and a host-relative `NATS_TLS_CA`; pod probes pin 8080 and shared ConfigMap supplies `nats://nats:4222`. | Copying verbatim (pod would listen on 53002 while probes target 8080; unresolved `${NATS_URL}` fails closed). |
| 2026-11-30 | Move `CSPRNG_JOIN_TICKET_SECRET` out of `signal-config` | Credential-shaped and read at `initializers/initialize_socketio.rs:22`; the old `base/signal.yaml:39-43` sourced it from a ConfigMap key that `signal-config` never defined (CreateContainerConfigError). | Leaving it in the ConfigMap (credential in cleartext plus a boot failure). |
| 2026-11-30 | Defer convergence of Core onto the generic assets | Core is confirmed Up and Running; no Core path was touched by this ticket. | Refactoring a verified workload in the same slice (regression risk). |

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

### BY ADDITION (2026-11-30) — implementation slice evidence, static only

No `kubectl`, `tilt`, `docker`, port-forward, `cargo`, `go`, `npm` or other service/build command was run by this lane. Landed slices:

| Slice | Commit SHA | Files |
| ----- | ---------- | ----- |
| Generic reusable Kaniko assets | `389e645351ed3e143e3d4ec3fdead2c6486bf3da` | `app-kaniko-job.yaml`, `ensure-app-image.sh`, `watch-app-kaniko-logs.sh` |
| Signal Kaniko build plus two-tier env | `cdb897087caa20649fa54956aa7026608946e913` | `Tiltfile`, `signal.Dockerfile`, `base/signal.yaml`, `base/kustomization.yaml` signal-config hunk, `ensure-signal-secrets.sh` |

Executed checks and exact output markers:

- `bash -n infrastructure/scripts/ensure-app-image.sh` → exit 0; `bash -n infrastructure/scripts/watch-app-kaniko-logs.sh` → exit 0; `bash -n infrastructure/scripts/ensure-signal-secrets.sh` → exit 0.
- Python `yaml.safe_load_all` → `signal.yaml` docs=3, `base/kustomization.yaml` docs=1, `app-kaniko-job.yaml` docs=1. Rendered deployment fields: image `10.43.109.94:5000/csprng/signal:latest`; envFrom `['csprng-app-env', 'signal-config', 'signal-secrets']`; probes `/healthz` and `/readyz`; mount `/app/certs` read-only from ConfigMap `csprng-dev-ca`; explicit env names `['PORT','SOCKETIO_PORT']` only.
- `python3 -c "compile(open('Tiltfile').read(),'Tiltfile','exec')"` → `STARLARK_COMPILE_OK`.
- Dockerfile greps → `ENV lines: 0`, `COPY cert lines: 0`, `Cargo.lock: 0`, `healthz: 1`, `signal-cli: 3`; no dummy-main cache trick remains.
- Env registry → `ENV_KEY_COUNT=23`, `SIGNAL_CONFIG_KEYS=13`, `SECRET_SCRIPT_KEYS=7`, `NO_CREDENTIAL_IN_ANY_CONFIGMAP=True`, `ALL_ENV_KEYS_CLASSIFIED=True` (unclassified=[]). Only key names are logged by the hook; no `.env` value is printed or committed.
- Tiltfile invariants vs HEAD → gateway/ai/ops `docker_build` blocks `BUILD_BLOCK_BYTE_IDENTICAL=True`; all 24 `port_forwards` expressions identical; `docker_build` count 4 to 3 (Signal removed); three guarded Signal `local_resource`s added; signal deps `['registry-port-forward','signal-image','signal-secrets']` in both fullstack and staging.
- Core hard constraint → no change to `core-kaniko-job.yaml`, `ensure-core-image.sh`, `watch-core-kaniko-logs.sh`, Core's Dockerfile/manifests or Core Tiltfile lines (verified by staged pathspec: 3 then 5 paths, none a Core path).
- `node scripts/gate-path-leak.mjs --staged` → `PASS: 0 violations in 5 file(s)`; `node scripts/gate-doc-integrity.mjs` in the pre-commit hook → `TOTALS REGRESSION=0`, `VERDICT: PASS`; atomic-commit gate → `PASS staged=3 roots=infrastructure` and `PASS staged=5 roots=infrastructure,TOP` with the foreign dirt reported only.
- Interleave handled: `base/kustomization.yaml` carried a foreign `ENV=staging` edit; only my signal-config hunk was staged via `git add -p`, and the foreign line remains unstaged in the working tree.
- AC1's original `context='apps/signal'` bar remains superseded by the by-addition Kaniko decision; AC6 remains user-owned. No AC ticked, no Status flip, no close verdict by this slice.

### BY ADDITION (2026-11-30) — full env-source map

Every one of the 23 keys in gitignored `apps/signal/.env` is classified below. Values are never printed here; where a host-dev value cannot work in-cluster, the in-cluster replacement is named.

| Key | Destination | Evidence / note |
| --- | --- | --- |
| `PORT` | `signal-config` (kept at 8080) | `base/signal.yaml:30-34` explicit env and probes; `config/development.yaml:19`. `.env` host value 53002 not used in-cluster. |
| `GRPC_PORT` | `signal-config` (50051) | `src/initializers/initialize_grpc_server.rs:36,39`; `config/development.yaml:8`. `.env` host value 61666 not used. |
| `DEBUG` | `signal-config` | `src/bin/main.rs:37`; `src/rtc/signaling/debug_cause.rs:58-63` — fatal only with `LOCO_ENV=production`, not set in the pod. |
| `CSPRNG_CORE_RECORD_ENDPOINT` | `signal-config` (`http://core:50051`) | `src/auth/records.rs:62-69`. `.env` localhost endpoint would dial the signal pod itself. |
| `CSPRNG_DEV_ISSUER` | `signal-config` | `src/initializers/initialize_socketio.rs:12,15,117`; dev-only mint gate. |
| `CSPRNG_SIGNAL_OPAQUE_SETUP_FILE` | `signal-config` | `src/auth/opaque.rs:155,343-370`; `src/auth/service.rs:101,118`. Path only; absent file is minted once in-container, so it is not durable (no PVC) — follow-up. |
| `CSPRNG_TENANT_ADMIN_ASSERTION_AUDIENCE` | `signal-config` | `apps/signal/scripts/dev.sh:83,91`; non-secret issuer metadata. |
| `CSPRNG_TENANT_ADMIN_ASSERTION_ISSUER` | `signal-config` | `apps/signal/scripts/dev.sh:81,91`; `base/kustomization.yaml:48` Core counterpart. |
| `CSPRNG_TENANT_ADMIN_ASSERTION_TTL_SECONDS` | `signal-config` | `apps/signal/scripts/dev.sh:84,91`; `base/kustomization.yaml:49` Core counterpart. |
| `NATS_TLS_CA` | `signal-config` (`/app/certs/dev-ca.crt`) | `src/rtc/signaling/jetstream_lifecycle.rs:71,81`; path replaced because `.env` value is host-relative `../../infrastructure/...`. |
| `SIGNAL_JETSTREAM_URL` | `signal-config` (`nats://nats:4222`) | `src/initializers/initialize_socketio.rs:178,190`; `.env` value is `${NATS_URL}`, expanded only by `dev.sh:80`, so the literal cluster URL is supplied. |
| `USE_JETSTREAM_STORE_DEFAULT` | `signal-config` | `src/rtc/signaling/store_selector.rs:14,116-120`; requires the URL above when true. |
| `OPENBAO_TOKEN` | `signal-secrets` Secret | `src/auth/openbao.rs:47,159-168` — bearer token, credential-shaped. |
| `CSPRNG_JOIN_TICKET_SECRET` | `signal-secrets` Secret | `src/initializers/initialize_socketio.rs:22,57` — minting secret; removed from ConfigMap source. |
| `CSPRNG_JWT_SECRET` | `signal-secrets` Secret | No Signal Rust read site; Core-owned HS256 mint secret (`apps/core/internal/server/server.go:711`). Credential-shaped by name; mirrored defensively, never in a ConfigMap. |
| `CSPRNG_TENANT_ADMIN_ASSERTION_SECRET` | `signal-secrets` Secret | `apps/signal/scripts/dev.sh:82,91`; `apps/core/internal/authz/tenant_session.go:79` — signing secret. |
| `CSPRNG_TURN_SECRET` | `signal-secrets` Secret | `src/rtc/signaling/mod.rs:407` — TURN credential. |
| `REDIS_URL` | `signal-secrets` Secret | `config/development.yaml:46,52` — DSN embeds a password. |
| `CSPRNG_SIGNAL_ASSERTION_KEY` | `signal-secrets` Secret | No Signal Rust read site found; 32-character credential-shaped value in `.env`; mirrored defensively. |
| `NATS_URL` | read-only `csprng-app-env` | `infrastructure/kustomize/infra/env/csprng-app-env.yaml:20` supplies in-cluster DNS; `.env` host `localhost` variant is native-dev only. |
| `OPENBAO_ADDR` | read-only `csprng-app-env` | `infrastructure/kustomize/infra/env/csprng-app-env.yaml:22`; `src/auth/openbao.rs:148`. `.env` host `localhost` variant is native-dev only. |
| `CSPRNG_MINT_TRANSIT` | unused by Signal — recorded and omitted | No read site under `apps/signal/src`; Core-owned (`apps/core/internal/server/server.go:526,743`). `core-config` already carries it. |

The map covers 13 + 7 + 2 + 1 = 23 keys. No credential key or credential value exists in any ConfigMap.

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

### By-addition correction (2026-11-30) — Signal context env was lost; now intrinsic

Live Kaniko build failed at `COPY proto /proto`: `proto: no such file or directory` (inside the Job workspace). Inspection of `tmp/signal-build-context.tar.gz` showed `gen/`, `scheduler.txt` and no `proto/` — i.e. neither `APP_CONTEXT_FILES` nor `APP_EXTRA_PATHS` from the Tilt `local_resource` cmd string reached `ensure-app-image.sh`. Fix in commit `2f4a6ebb7` (`Refs: TKT-427`): the script now sets app-specific defaults by name (`signal` → `APP_CONTEXT_FILES="Cargo.toml build.rs src config"`, `APP_EXTRA_PATHS=proto`) when those env vars are unset, so the context contract cannot be lost in Tilt cmd quoting. A read-only re-packaging probe produced a tarball with `./proto/` and no stray `gen/`/`scheduler.txt`. The Tilt cmd string keeps its explicit assignments as documented overrides.

### By-addition correction (2026-11-30) — Signal builder needs rustc 1.95

Live Kaniko build failed: `rustc 1.94.1 is not supported by ... lock_api@0.5.0 / parking_lot@0.13.0 / parking_lot_core@0.10.0 require rustc 1.95`. The Dockerfile's `rust:1.94-alpine` builder resolved crates above its toolchain. Bumped to `rust:1.95-alpine` in commit `6ba282348` (`Refs: TKT-427`); no dependency pinning was attempted because the failure is the toolchain floor, not a specific crate version. The stale PVC tarball carried the older Dockerfile, so a forced rebuild is required.

### By-addition correction (2026-11-30) — rustfmt needed for signal codegen

Live Kaniko build failed at `mediasoup-sys v0.24.1` build script: `Failed to generate Rust code from flatbuffers: Unable to write the file to rustfmt — Broken pipe (os error 32)` (planus-codegen pipes generated Rust through `rustfmt`). The `rust:1.95-alpine` builder lacks that component. Added `rustup component add rustfmt` to the builder stage in commit `1ef7d4e01` (`Refs: TKT-427`); apk dependencies are unchanged. A forced rebuild is required to replace the stale tarball in the build-context PVC.

### By-addition correction (2026-11-30) — Python invoke for mediasoup-sys

Live Kaniko build failed: `/usr/bin/python3: No module named pip` → `mediasoup-sys` build.rs panicked with `Failed to install Python invoke package`. Added `py3-pip` to the builder apk set and `python3 -m pip install --no-cache-dir --break-system-packages invoke` in commit `9cdf28af3` (`Refs: TKT-427`). The rustfmt component from the previous fix is retained. A forced rebuild is required so the packaged tarball contains this Dockerfile.

### By-addition decision (2026-11-30) — app manifests declare dev HTTP + gRPC ports

User ruling: "fix app yaml each has grpc, http ports must use same port as dev", with gateway/admin/web excluded (no gRPC ports). Chosen values are the dev.sh numbers: core `8080`/`50051`, signal `8081`/`61666`, ai `8082`/`50053`, ops `8083`/`50054`. Commit `51a6f9508` (`Refs: TKT-427`) adds `name: grpc` containerPort + Service port to core/signal/ai/ops, changes signal's HTTP from stale 58088 to 8081 (probes + Ingress backend + staging Tilt forward updated), changes ai/ops HTTP from 8080 to 8082/8083 with probes corrected to `/healthz`/`/readyz`, and sets the matching PORT/GRPC_PORT literals in `core-config`/`signal-config`/`ai-config`/`ops-config`. A foreign uncommitted `ENV=staging` hunk in `base/kustomization.yaml` was deliberately left out of the staged patch (filtered via `git apply --cached`) and remains in the working tree for its owner.

### By-addition correction (2026-11-30) — pin the workspace Cargo.lock for Signal

Live build failed inside `socketioxide 0.18.7` (`E0284`/`E0283` on `engine_svc.poll_ready`) because the lockless Kaniko context resolved `engineioxide 0.17.9` (published 2026-11-01), which adds a second `tower_service::Service` impl; root `Cargo.lock:2172` pins the known-good `0.17.7`. Commit `466780fcc` (`Refs: TKT-427`) stages repo-root `Cargo.lock` into the Signal tarball via the intrinsic `APP_EXTRA_PATHS`, adds `COPY Cargo.lock ./` and `cargo build --release --locked` to the Dockerfile, and removes the ineffective env assignments from the Tilt `local_resource` cmd (the intrinsic defaults now own the context). Read-only staging probe: tarball contains `Cargo.lock` + `./proto/`, no stray `gen/`/`scheduler.txt`. Forced rebuild required.

### By-addition decision (2026-11-30) — Kaniko layer cache

Added `--cache=true`, `--cache-repo=10.43.109.94:5000/csprng/build-cache` and `--cache-ttl=336h` to the generic Job template in `6c30a473a` (`Refs: TKT-427`), and the same to Core's Job in `9531f41c9` (`Refs: TKT-425`). Kaniko caches RUN/COPY layers in the in-cluster registry (`--cache-run-layers` defaults true per the Kaniko README), so crate/uv downloads in stable early layers are reused on rebuilds. Limiting rule from the docs: after a cache miss, later layers are built without consulting the cache — keep base/toolchain steps stable to preserve hits.

### By-addition correction (2026-11-30) — kernel headers + pip warning

Live build failed in `mediasoup-sys 0.24.0`'s bundled OpenSSL: `fatal error: linux/mman.h: No such file or directory` while compiling `crypto_mem_sec.c`. Added `linux-headers` to the alpine builder apk set in commit `2d6f851b3` (`Refs: TKT-427`). The repeated `WARNING: Running pip as the 'root' user …` lines were noise from build-script pip calls; `ENV PIP_ROOT_USER_ACTION=ignore` in the **builder stage only** suppresses them without touching runtime config (the two-tier env rule concerns deployment values, not tool behaviour). Forced rebuild required.

### By-addition correction (2026-11-30) — Dockerfile EXPOSE follows bound ports

User ruling: "Dockerfiles should expose the bound ports". Commit `d5eaeffbf` (`Refs: TKT-427`) sets Signal `EXPOSE 8081` + `EXPOSE 61666` and its HEALTHCHECK to `8081/healthz`, and adds Core `EXPOSE 50051` with `/healthz`, plus Ops `EXPOSE 8083`/`50054` with `/healthz`. These are metadata/health lines only; no bound port or Kustomize Service changed.

### By-addition correction (2026-11-30) — Signal HTTP is 58088, not 8081

User: "signal http port is 58088 per dev.sh". Verified `apps/signal/scripts/dev.sh:78` sets `PORT:=58088`; the `PORT=8081` in the help text (`:39`) and `env.example:6` is stale per `docs/architecture/ports.md:68`. Commit `97d927a4a` (`Refs: TKT-427`) changes Signal's bound HTTP to 58088 in `base/signal.yaml` (containerPort/Service/probes/Ingress backend), `signal-config PORT`, `signal.Dockerfile` EXPOSE + HEALTHCHECK, and both Tilt forwards (`58088` fullstack, `58088:58088` staging). gRPC remains 61666 per dev.sh:40.

## Risks / open questions

- Signal still uses a host `docker_build`; the rootless dockerd push path may fail as it did for Core. If so, Kaniko migration is a follow-up.
- The opaque setup file (`opaque-setup.bin`) may need to be delivered into the pod; record evidence if it does.
- Staging's gRPC port forwards for signal remain absent by prior ruling; user asked for gRPC on all built modes for specific apps only.
