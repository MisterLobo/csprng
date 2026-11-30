<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Fix the gateway production image build (bun/bunx, real build command)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** devops, dx, frontend
- **Status:** in-progress
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** supervisor (author/cutter); devops-deploy (implementer, pending); devops-lead (QA/review, pending)
- **Created:** 2026-11-30
- **Linked sessions:** `docs/sessions/2026-11-30.md`

## Goal

`tilt up -- --mode=staging` produces a working `csprng/gateway` image: the Docker build uses `bun`/`bunx` (never `npm`/`npx`), runs a command that actually exists for this NestJS app, and the container serves the gateway on its real port. The gateway pod reaches Ready and is reachable on the port the user runs.

## Requirements

- **R1 — bun/bunx only.** The gateway image build MUST use `bun install`/`bunx` for dependency install and task execution; no `npm ci`, `npm install`, `npx` or `npm run` in the Dockerfile. The canonical lockfile is `bun.lock`. `Supersedes: none`
- **R2 — real build command.** The build step MUST be a command that exists and compiles `apps/gateway/src` to the path the runtime stage copies; `npm run build` is impossible because `apps/gateway/package.json:scripts` contains only `proto:generate`. `Supersedes: none`
- **R3 — correct port posture.** Determine from manifests/dev scripts whether the served port is 3000 or 3001 and record the evidence; do not guess. `Supersedes: none`
- **R4 — static verification only.** No agent may run `tilt`, `docker`, `kubectl`, port-forwards, or any service. `Supersedes: none`

## Background / context

User reports gateway pod logs show a failed npm build inside Docker. Verified at HEAD:
- `infrastructure/dockerfiles/gateway.Dockerfile` does `COPY package*.json ./`, `RUN npm ci`, `COPY . .`, `RUN npm run build`.
- `apps/gateway/package.json` has no `scripts.build` (only `proto:generate`); no `package-lock.json` exists in `apps/gateway`; root `package.json` also has no `build` script. So the build cannot succeed.
- Tilt builds gateway with `context='.'` (repo root) in `runtime_images()`; `bun.lock` at the root carries the workspaces.
- The user stated "gateway is 3001 not 3000". `docs/architecture/ports.md:24` records 3001 as gateway's native dev port and 3000 as its in-cluster port; `apps/gateway/scripts/dev.sh` (if present) may confirm. Record the resolution with evidence.
- Port 3000 on the host is currently occupied by a local `next-server` dev process, so localhost:3000 responses are NOT the gateway pod (verified with `ss -ltnp` + `curl -I` showing `X-Powered-By: Next.js`).

## Scope

- In scope: `infrastructure/dockerfiles/gateway.Dockerfile` and the gateway `docker_build` block in `Tiltfile` (context/`only` if needed). A short by-addition note in TKT-425 that gateway remains a host build while Core uses Kaniko.
- Out of scope: Core, signal, ai, ops, web/admin, kustomize manifests, `default_registry`, the registry port-forward bridge, gRPC forwards, and any cluster/run command.

**Interface boundaries (consumed):** `runtime_images()` is owned by TKT-386/423; this ticket edits only the gateway declaration inside it and the gateway Dockerfile. The shared ConfigMap/Secret work in TKT-425 is read-only here.

## Implementation details

- Use `oven/bun:1.3` (or an evidence-backed bun base) for builder and runtime; install with `bun install --frozen-lockfile` from the repo root where `bun.lock` lives; build with `bunx tsc -p apps/gateway/tsconfig.app.json` (or an evidenced equivalent) so output lands where the runtime stage copies it. Record the exact command with `file:line` evidence.
- Keep staging's no-live-sync posture (`live_update=[]` via the `staging` flag); do not reintroduce `sync` for gateway in staging.
- Keep the bare selector `'csprng/gateway'`, `default_registry`, all other app blocks, and every `k8s_resource` line byte-identical.
- If the correct build command requires a different context or extra copied files (e.g. `tsconfig.base.json`), make the smallest change and record it.

### By-addition implementation detail (2026-11-30) — exact command and evidence

- Builder: `oven/bun:1.3-alpine` (`infrastructure/dockerfiles/gateway.Dockerfile:3`). Install: `bun install --frozen-lockfile` at `/app` (`:14`) from `package.json`, `bun.lock`, and all five `apps/*/package.json` copies (`:8-13`). This is the only install path; no `npm`/`npx` token remains in the file.
- Build: **`bunx tsc -p apps/gateway/tsconfig.app.json --emitDeclarationOnly false`** (`infrastructure/dockerfiles/gateway.Dockerfile:23`). Evidence: `apps/gateway/scripts/dev.sh:103-108,127` (same project, same flag), `apps/gateway/tsconfig.app.json:2,4,7,19` (extends root base, `outDir: dist`, `rootDir: src`), `tsconfig.base.json:5` (`emitDeclarationOnly: true` must be flipped), `apps/gateway/project.json:7-10` (`build` is `nx:noop`), `apps/gateway/package.json:5-7` (no build script).
- Output path: `/app/apps/gateway/dist/main.js`, copied at `infrastructure/dockerfiles/gateway.Dockerfile:38` into `/app/apps/gateway/dist`; `ENTRYPOINT ["node", "apps/gateway/dist/main.js"]` (`:52`). Root `node_modules`, gateway workspace `node_modules` and gateway `package.json` are copied at `:35-37` so Node resolves root-hoisted and workspace-linked deps (ioredis/jsonwebtoken are linked only in the workspace).
- Health path: `HEALTHCHECK ... http://localhost:3000/healthz` (`:49-50`) matches `apps/gateway/src/health/health.controller.ts:14`. The manifest probes still use `/health` (`base/gateway.yaml:40,46`) — pre-existing drift, manifests out of scope; recorded as a live-proof risk below.
- Tilt: only the gateway `only=[...]` list changed (`Tiltfile:301-312`) to add `package.json`, `bun.lock`, `tsconfig.base.json`, and the admin/admin-e2e/web/web-e2e package manifests. `context='.'`, the bare selector `'csprng/gateway'`, `default_registry`, every other `docker_build` block, `runtime_images(staging=True)` (`Tiltfile:407`), the no-live-sync line `lu = [] if staging else [sync('apps/gateway/src', '/app/src')]` (`Tiltfile:295`), and every `k8s_resource` line are byte-identical.

## Plan

1. Diagnose the exact working build command and port posture with read-only evidence.
2. Implement the Dockerfile/Tiltfile change.
3. Static verification: `python3 -c "compile(open('Tiltfile').read(),'Tiltfile','exec')"`, YAML parse if manifests touched, grep proof no npm/npx remains, doc-integrity REGRESSION=0.
4. User live rebuild is the only proof of a running pod; no agent runs services.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-30 | Cut TKT-426 rather than fold into TKT-425 | TKT-425 is the Core Kaniko/env slice; gateway's build defect is a separate app with its own close bar. | Widen TKT-425 (rejected: breaks its narrow scope). |
| 2026-11-30 | `in-progress` at cut | The user directly reported the failure and asked for the fix. | `draft` + pre-flight (rejected: user-dispatched fix). |
| 2026-11-30 | Priority P1 | Gateway cannot start at all; it is a user-facing API dependency of the staging venue. | P3 (rejected: understates a dead workload). |
| 2026-11-30 | **BY ADDITION — bun/bunx only, installed from the root workspace.** | User ruling bans `npm ci`, `npm install`, `npx` and `npm run` in the image. `package.json:78-80` declares `workspaces: ["apps/*"]`, `bun.lock` is the canonical lockfile, and `apps/gateway/package.json:5-7` has no build script, so the old `COPY package*.json ./` + `npm ci` could not even find a lockfile. Builder is `oven/bun:1.3-alpine` (tag verified on Docker Hub); install is `bun install --frozen-lockfile` at `/app` against root `package.json` + `bun.lock`. | `npm ci` (rejected: user ban and no app-local lockfile); installing only in `apps/gateway` (rejected: workspace deps and `tsconfig.base.json` live at the root). |
| 2026-11-30 | **BY ADDITION — real build command: `bunx tsc -p apps/gateway/tsconfig.app.json --emitDeclarationOnly false`.** | Evidence: `apps/gateway/scripts/dev.sh:103-108,127` sets `TSC_PROJECT="apps/gateway/tsconfig.app.json"`, `ENTRY="apps/gateway/dist/main.js"` and `EMIT_JS="--emitDeclarationOnly false"` because `tsconfig.base.json:5` sets `emitDeclarationOnly: true` (plain `tsc -p` would emit `.d.ts` only). `apps/gateway/tsconfig.app.json:2,4,7,19` extends the root base, emits to `dist`, roots at `src`, includes `src/**/*.ts`. `apps/gateway/project.json:7-10` shows the Nx `build` target is `nx:noop` — there is no Nx build to call. `apps/gateway/package.json:5-7` has only `proto:generate`. | `npm run build` (rejected: script does not exist); `nx build gateway` (rejected: `nx:noop`, emits nothing); plain `tsc -p` without the flag (rejected: declaration-only output). |
| 2026-11-30 | **BY ADDITION — port posture: keep 3000 in the image; 3001 is native-dev only.** | User said "gateway is 3001 not 3000", but the evidence splits by layer: `apps/gateway/src/main.ts:19` defaults `DEFAULT_HTTP_PORT = 3001`, `apps/gateway/scripts/dev.sh:6,62` offsets native dev to `PORT=3001`, and `docs/architecture/ports.md:23-24` records 3001 as native-dev and 3000 as in-cluster. In-cluster, `infrastructure/kustomize/base/kustomization.yaml:25` injects `PORT=3000`, `base/gateway.yaml:25,41,47,67` bind/probe/forward 3000, and `Tiltfile:362` forwards host 3000. The image therefore keeps `EXPOSE 3000` and the port-3000 healthcheck; no Service or manifest port was changed. Host localhost:3000 is a local `next-server`, not the gateway pod. | Change Service/port-forwards to 3001 (rejected: contradicts ConfigMap, probes and targetPort; would break Ready without a separate ticket); bake `PORT=3001` into the image (rejected: runtime ConfigMap owns env, user ruling in TKT-425). |
| 2026-11-30 | **BY ADDITION — expand only the gateway `docker_build` `only=[...]`.** | `bun install --frozen-lockfile` needs root `package.json`, `bun.lock` and every `apps/*/package.json` named in the lockfile, and `tsc -p` needs root `tsconfig.base.json`. Tilt sends only the paths in `only=`, so those six files plus the existing gateway entries must be listed. `context='.'` stays. | `COPY . .` (rejected: no layer caching and reintroduces the whole tree); switch to an app-scoped context (rejected: `bun.lock` and `tsconfig.base.json` are at the repo root). |

## Acceptance criteria

- [ ] **AC1 — no npm/npx in gateway build. (R1)** `grep -nE 'npm ci|npm install|npx |npm run' infrastructure/dockerfiles/gateway.Dockerfile` → exit 1 (no match).
- [ ] **AC2 — bun install present. (R1)** `grep -Fq 'bun install --frozen-lockfile' infrastructure/dockerfiles/gateway.Dockerfile` → exit 0.
- [ ] **AC3 — real build command. (R2)** grep proves the build command cited in Implementation details is present; the ticket records its evidence.
- [ ] **AC4 — staging still no live sync. (Scope)** AST/grep proof gateway's `live_update` is `[]` in staging and unchanged in fullstack.
- [ ] **AC5 — Tiltfile parses. (R4)** `python3 -c "compile(open('Tiltfile').read(),'Tiltfile','exec')"` → exit 0.
- [ ] **AC6 — live proof (USER-RUN).** Gateway pod Ready and reachable on the evidenced port. Unticked until the user confirms.

## AC waivers

(none at cut; AC6 intentionally unticked while `in-progress`)

## Verification

Implementation lane pastes executed static evidence here BY ADDITION. No cluster/service command may appear.

### By-addition verification (2026-11-30, static only — implementation lane)

No `kubectl`, `tilt`, `docker`, k3d, port-forward, package install, build or service command was executed by an agent; AC6 is user-owned. Exact outputs against the final files:

- `python3 -c "compile(open('Tiltfile').read(),'Tiltfile','exec')"` → no stdout, exit **0** (AC5).
- `grep -nE 'npm ci|npm install|npx |npm run' infrastructure/dockerfiles/gateway.Dockerfile` → no match, exit **1** (AC1).
- `grep -nF 'bun install --frozen-lockfile' infrastructure/dockerfiles/gateway.Dockerfile` → `14:RUN mkdir -p apps/gateway/node_modules && bun install --frozen-lockfile`, exit **0** (AC2).
- `grep -nF 'bunx tsc -p apps/gateway/tsconfig.app.json --emitDeclarationOnly false' infrastructure/dockerfiles/gateway.Dockerfile` → `23:RUN bunx tsc -p apps/gateway/tsconfig.app.json --emitDeclarationOnly false`, exit **0** (AC3).
- `grep -n "lu = [] if staging else [sync('apps/gateway/src', '/app/src')]" Tiltfile` → line **295**, byte-identical; `grep -n 'runtime_images(staging=True)'` → line **407**; `git diff -- Tiltfile` shows only the seven added `only=[...]` entries (lines 301-312) with no other hunk — bare selector, `default_registry`, all other `docker_build` blocks and every `k8s_resource` unchanged (AC4).
- `git diff -- infrastructure/dockerfiles/gateway.Dockerfile` → builder `node:22-alpine`/`npm ci`/`npm run build` replaced by `oven/bun:1.3-alpine` + `bun install --frozen-lockfile` + `bunx tsc ...`; runtime copy path corrected to `/app/apps/gateway/dist`; health path corrected to `/healthz`; entrypoint corrected to `apps/gateway/dist/main.js`.
- `node scripts/gate-session-stamp-order.mjs` before append → `TOTAL: 3064 stamps across 88 file(s), 0 violation(s)`, PASS, exit **0**; after append → `TOTAL: 3065 stamps across 88 file(s), 0 violation(s)`, PASS, exit **0**. `node scripts/gate-session-stamp-future.mjs` before → `AHEAD=0 COMPARABLE=3063`, PASS; after → `AHEAD=0 COMPARABLE=3064`, PASS.
- `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, `VERDICT: PASS`, exit **0**.
- Live-proof risk carried forward: `infrastructure/kustomize/base/gateway.yaml:40,46` still probes `/health` while `apps/gateway/src/health/health.controller.ts:14` serves `/healthz`; manifests are out of scope for this ticket, so pod Readiness may still need a separate manifest fix. Host `localhost:3000` is a local `next-server`, not the gateway pod.
- `node scripts/gate-path-leak.mjs --staged` → first run with the session file staged reported **14 pre-existing** P2/P3/P5 findings on older committed session lines (home path, username, scratch paths), none in this lane's bytes; rather than rewrite pre-existing content or bypass the hook, the appended session section was unstaged. Re-run → `PASS: 0 violations in 4 file(s)`, exit **0**. The commit therefore covers the Dockerfile, Tiltfile and the two ticket files; the session section stays uncommitted by explicit disclosure.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-30 | devops-lead | Static gate + code review | pending |
| 2026-11-30 | devops-qa | Doc-integrity gate (FINAL, read-only) | pending |
| 2026-11-30 | devops-lead | Close verdict + commits | pending |

## Files touched (TKT-426)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-426-gateway-production-build.md` | 2026-11-30 | <cut commit> |
| `docs/tickets/README.md` (index row) | 2026-11-30 | <cut commit> |

### By-addition correction (2026-11-30) — gateway probe paths

The live rebuild risk named in this ticket was real: `infrastructure/kustomize/base/gateway.yaml:40,46` probed `/health`, but `apps/gateway/src/health/health.controller.ts:14,20` serves `/healthz` and `/readyz` (the Dockerfile HEALTHCHECK at `:50` already used `/healthz`). Fixed in commit `94cc8de14` (`Refs: TKT-426`): liveness → `/healthz`, readiness → `/readyz`. Manifest-only; no image rebuild needed for the probe change. This mirrors the Core readiness correction recorded in TKT-425.

## Risks / open questions

- Gateway still uses a host `docker_build`; the rootless dockerd cannot push to host `localhost:5000`. If the user reports a push failure after the build is fixed, gateway needs the same Kaniko treatment as Core (separate slice).
- The correct port (3000 in-cluster vs 3001 native dev) must be evidenced, not assumed.
