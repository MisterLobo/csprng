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

## Risks / open questions

- Gateway still uses a host `docker_build`; the rootless dockerd cannot push to host `localhost:5000`. If the user reports a push failure after the build is fixed, gateway needs the same Kaniko treatment as Core (separate slice).
- The correct port (3000 in-cluster vs 3001 native dev) must be evidenced, not assumed.
