<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Add the Next.js apps (web, admin) to Tilt staging as built-and-pushed images

- **Type:** feature
- **Priority:** P3
- **Tags:** devops, frontend, dx
- **Status:** in-progress
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** supervisor (author/cutter); frontend-nextjs (build-contract research, pending); devops-deploy (implementer, pending); devops-lead (QA/review, pending); devops-lead (closer, pending)
- **Created:** 2026-11-29
- **Linked sessions:** `docs/sessions/2026-11-29.md`

## Goal

`tilt up -- --mode=staging` builds, pushes and deploys the two Next.js frontends `apps/web` and `apps/admin` as full container images with **no live sync**, registers them as Tilt resources alongside the five existing apps, and exposes them on non-colliding in-cluster ports. The seven app workloads in staging are then all Tilt-built images from the same registry path. `fullstack` behavior is unchanged.

## Requirements

- **R1 — Tilt builds both frontends.** The staging branch MUST declare one `docker_build` each for `csprng/web` and `csprng/admin`, using the shared `default_registry` push/rewrite path; no pre-built or externally supplied image is acceptable. `Supersedes: none`
- **R2 — Production image, no live sync.** Each frontend image MUST contain a production Next.js build and start command; the staging build MUST pass `live_update=[]` (no host source sync), per the standing user ruling that staging builds and pushes images. `Supersedes: none`
- **R3 — No port/service collision.** Web and admin MUST each have a unique in-cluster Service name and port; neither may reuse `gateway`'s in-cluster port 3000 or any existing port in `docs/architecture/ports.md`. `Supersedes: none`
- **R4 — Manifest/image contract parity.** The new workloads MUST be included in `infrastructure/kustomize/base` and receive the same `:staging` `newTag` transform in `overlays/staging` as the five existing apps, so the staging overlay deploys them consistently. `Supersedes: none`
- **R5 — Static verification only.** No agent may provision a cluster, run `tilt`/`kubectl`/`docker`/port-forwards, or start a service. Verification is kustomize render (read-only), grep, and syntax parse. `Supersedes: none`

## Background / context

TKT-386 wired staging mode with exactly five app resources (`gateway`, `core`, `signal`, `ai`, `ops`). TKT-423 then fixed their image build path. The user now reports that the Next.js apps are missing from the Tiltfile: `apps/web` and `apps/admin` are Next.js App Router apps (both have `next.config.js`, both depend on `next`) but the repo has **no** Dockerfiles for them, **no** kustomize Deployment/Service manifests, **no** `docker-bake.hcl` targets, and **no** `build`/`start` scripts in their `package.json`. `apps/web` also aliases gitignored wasm-pack outputs (`public/pkg/parser.js`, `public/pkg/csprng_crypto.js`) in `next.config.js`, which may make a clean container build impossible without a build-time step. `apps/web/scripts/dev.sh` uses host port 3000, which `gateway` already owns in-cluster.

TKT-420 documents the staging path and already rules that staging is an image-build deploy with Tilt web-UI log watching and no host dev-service watch loop; this ticket supplies the two missing workloads.

## Scope

- In scope:
  - Two new production Dockerfiles under `infrastructure/dockerfiles/` for web and admin.
  - Two new kustomize base manifests (Deployment + Service each) and their inclusion in `infrastructure/kustomize/base/kustomization.yaml`.
  - Image `newTag: staging` entries for web and admin in `infrastructure/kustomize/overlays/staging/kustomization.yaml`.
  - Two `docker_build` declarations wired into `runtime_images()` and two `k8s_resource(workload=...)` registrations in the staging branch of `Tiltfile`, with `live_update=[]` in staging.
  - A short scope/decision note in TKT-423 recording that the two frontends are additive and do not revert its Core fixes.
- Out of scope / non-goals:
  - `fullstack` and `infra-only` behavior, existing five-app manifests/Dockerfiles, `default_registry`, ports of existing services.
  - Changing Next.js application source, `next.config.js`, package.json scripts, or wasm-pack artifacts in `apps/`.
  - Production deployment or a second cluster.
  - Running any cluster/service command (R5).

**Interface boundaries (consumed):** (a) TKT-386's `runtime_images()` seam — this ticket adds two declarations to the shared helper and two registrations to the staging branch; the helper's existing five declarations and the fullstack call stay byte-identical; (b) `infrastructure/kustomize/base` and `overlays/staging` contracts — this ticket owns the two new manifests and overlay entries, not the existing five; (c) `default_registry` (TKT-386/cb6124839) — consumed unchanged as the push/rewrite mechanism.

## Prerequisites

A production build contract for each frontend must be established by read-only research before any Dockerfile is written: exact build command, start command, Node version, required env vars (`NEXT_PUBLIC_GATEWAY_URL`, `NEXT_PUBLIC_OPS_URL`, `CSPRNG_SIGNAL_PROXY_TARGET`), and whether the gitignored wasm outputs block a clean build. STOP LINE: if a clean production image is impossible without changing app source (out of scope), record the blocker in the ticket and stop that half — do not invent build steps or commit a Dockerfile that cannot build.

## Implementation details

- Frontend build contract: to be established by the `frontend-nextjs` research lane and recorded BY ADDITION in this ticket's Decision log before implementation; the implementer must not invent a build command.
- Dockerfiles: one per app under `infrastructure/dockerfiles/`, named `web.Dockerfile` and `admin.Dockerfile`; production Next.js build in a builder stage, runtime stage with an explicit `EXPOSE` and `CMD`/`ENTRYPOINT` matching the researched start command.
- Kustomize: `infrastructure/kustomize/base/web.yaml` and `admin.yaml` each contain one Deployment and one ClusterIP Service with `namespace: csprng`, image refs `csprng/web:latest` / `csprng/admin:latest`, explicit column-list env only, and health probes on paths the app actually serves (verify; do not assume `/health`).
- Ports: assign from the free range and record the choice with evidence in the Decision log; never reuse 3000 for either app in-cluster.
- Tiltfile: add `docker_build('csprng/web', ...)` and `docker_build('csprng/admin', ...)` inside `runtime_images()` with `live_update=[]` for staging; add `k8s_resource(workload='web')` and `k8s_resource(workload='admin')` in the staging branch after the existing five; leave fullstack's call and block byte-identical.
- Overlay: add two `images:` entries with `newTag: staging` to `overlays/staging/kustomization.yaml`.

### By-addition implementation detail (2026-11-29) — WEB slice, bun/bunx

- Base image: `oven/bun:1.3` (no in-tree bun base convention; chosen to match local `bun --version` 1.3.10 — `verify` in review). Build from repo root so `bun.lock` and all workspace manifests are in context.
- Install: `bun install --frozen-lockfile` (canonical lockfile `bun.lock:73` carries the workspace).
- Build: `bunx next build apps/web` (Next CLI `[directory]` form; no app `build` script exists — `apps/web/package.json` has no `scripts` block; root scripts have no build either).
- Start: `bunx next start apps/web -p 3003`; container/Service port 3003; host Tilt forward 3003 in non-`infra-only` modes.
- Build-time env: `NEXT_PUBLIC_GATEWAY_URL`, `NEXT_PUBLIC_SIGNAL_URL`, `NEXT_PUBLIC_STRIPE_PUBLISHABLE_KEY`, `CSPRNG_SIGNAL_PROXY_TARGET`; runtime env: `CORS_ORIGIN`. `NEXT_PUBLIC_*` must be in the builder stage for client-bundle inlining (`apps/web/.env.example:9`).
- Runtime stage must carry `.next`, `public` (including the working-tree `pkg/` wasm outputs), `node_modules`, `package.json`, `next.config.js` — no `output: 'standalone'` is configured (`apps/web/next.config.js:17-39`), so a standalone-only copy would break startup.
- Probes: liveness `GET /api/hello`, readiness `GET /` (no health route exists in web).
- Web build context includes the untracked `apps/web/public/pkg/*` wasm outputs; see `## Risks` for the fresh-clone caveat.
- ADMIN slice remains outstanding and is NOT part of this detail; implement only after web is confirmed.

## Plan

1. Read-only research (frontend-nextjs): determine the production build/start contract for web and admin, Node version, required env, and the wasm-output blocker; file findings in the ticket Decision log BY ADDITION.
2. Read-only research (devops-deploy): determine free ports, manifest shape, and Tiltfile wiring consistent with the five existing apps; file findings BY ADDITION.
3. Implement (devops-deploy): Dockerfiles, base manifests, base kustomization, staging overlay entries, Tiltfile additions; commit atomically with `Refs: TKT-424`.
4. QA gate (devops-qa + devops-lead): static bars + kustomize render + Starlark parse; team-lead code review, seven criteria, `A` floor, verdict in `## Audit`.
5. Lead close-out (devops-lead): 100% ACs ticked, commits footered and scoped, QA green cited, Status → `done` only after user live verification; mirror README row.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-29 | Cut TKT-424 rather than fold the frontends into the reopened TKT-423 | TKT-423 is a bugfix for the five existing images with a narrow scope and a live-proof gate; adding two new workloads with new Dockerfiles/manifests/ports is a separate feature with its own close bar and owner. | Widen TKT-423 (rejected: breaks its narrow bugfix scope and delays its live proof); no ticket (rejected: committed slices need a `Refs:` footer and QA). |
| 2026-11-29 | `in-progress` at cut (no draft pre-flight) | The user directly instructed that the Next.js apps are missing from the Tiltfile; that is the dispatch authorization. The draft promotion loop applies to tickets awaiting dispatch. | `draft` + promotion loop (rejected: unnecessary gate for a user-dispatched slice). |
| 2026-11-29 | Priority P3 | Two user-facing frontends absent from the staging deploy is a functional gap in the local staging venue, but no production or money path is affected. | P1 (rejected: no prod impact); P5 (rejected: understates a missing deploy target). |
| 2026-11-29 | **User ruling: implement WEB first; use `bun`/`bunx`, never `npm`/`npx`, for package install and task execution.** | AGENTS.md pins Bun as the canonical package manager (`.npmrc:1`, `bun.lock` present, local `bun --version` 1.3.10). `bun.lock:73` already carries the `apps/admin` workspace, so a frozen install works from the repo root. The frontend research lane's `npx next build/start` recommendation is therefore superseded: use `bun install --frozen-lockfile`, `bunx next build apps/web`, and `bunx next start apps/web -p <port>`. No bun base-image convention exists in-tree (`verify`), so `oven/bun:1.3` is the implementation choice pending review. | `npm ci`/`npx next` (rejected: user ruling and canonical package manager); `npm install` (rejected: same); inventing a new lockfile (rejected: `bun.lock` is canonical and already carries the workspaces). |
| 2026-11-29 | **Web build is allowed to consume the untracked wasm outputs present in the working tree; record the fresh-clone caveat instead of stopping the ticket.** | TKT-386/423-style Tilt builds run from the local working tree, where `apps/web/public/pkg/parser.js`, `csprng_crypto.js` and both `_bg.wasm` files exist. `apps/web/next.config.js:7,15` aliases both packages into webpack and turbopack, so a build from this tree can resolve them; a clean git clone cannot. Rather than change app source (out of scope) or block the user's "web first" instruction, the Dockerfile build context includes those working-tree files and the caveat is recorded in `## Risks` with the exact `wasm-pack` regeneration steps from `next.config.js:2-14`. | Stop the web half (overruled by the user's "web first" instruction); commit wasm binaries (rejected: untracked generated artifacts, separate decision); edit `next.config.js` to remove aliases (rejected: app-source change expressly out of scope). |
| 2026-11-29 | Web in-cluster/Service port assigned **3003**; proof from `docs/architecture/ports.md` table and base Service inventory that 3003 is unused (3002 is occupied at host level by native admin dev per `apps/admin-e2e/playwright.config.mts:6,17`; gateway owns in-cluster 3000). | Research lane verified 3003 free of any documented claim, base Service port, and Tiltfile forward (`docs/tickets/TKT-423...` not relevant; see TKT-424 verification). Web process binds `PORT=3003` via its configMap; host forward 3003 in non-infra-only modes. | 3000 (rejected: gateway collision); 3002 (rejected: native admin dev collision); 8080 (rejected: used by core/signal/ai/ops Services). |
| 2026-11-29 | Web probes use `/api/hello` (liveness) and `/` (readiness); no health route exists in web source. | Research lane found no `/health`, `/healthz`, `/ready` or `/live` Route Handler in `apps/web/src/app`; the only unauthenticated 200-capable API path is `GET /api/hello` (`apps/web/src/app/api/hello/route.ts:1-3`) and `/` is a real page (`apps/web/src/app/page.tsx`). Copying gateway's `/health` would create a probe that can never succeed. | `/health` (rejected: not served by web); omit probes (rejected: weaker deploy signal when real paths exist). |

## Acceptance criteria

- [ ] **AC1 — Two frontend Dockerfiles exist. (R1, R2)** Pass bar: `test -s infrastructure/dockerfiles/web.Dockerfile && test -s infrastructure/dockerfiles/admin.Dockerfile` → exit 0, and each contains a production Next.js build command and a start command (grep, exact strings recorded at implementation).
- [ ] **AC2 — Two base manifests exist and are included. (R4)** Pass bar: `test -f infrastructure/kustomize/base/web.yaml && test -f infrastructure/kustomize/base/ports.yaml` is NOT required; instead `test -f infrastructure/kustomize/base/web.yaml && test -f infrastructure/kustomize/base/admin.yaml && grep -Fq 'web.yaml' infrastructure/kustomize/base/kustomization.yaml && grep -Fq 'admin.yaml' infrastructure/kustomize/base/kustomization.yaml` → exit 0.
- [ ] **AC3 — Staging overlay tags both frontends. (R4)** Pass bar: `grep -c 'newTag: staging' infrastructure/kustomize/overlays/staging/kustomization.yaml` → `7`; `grep -Fq 'csprng/web' ... && grep -Fq 'csprng/admin' ...` → exit 0.
- [ ] **AC4 — Tilt builds both with no live sync. (R1, R2)** Pass bar: `grep -c "docker_build('csprng/" Tiltfile` → `7`; `grep -Fq "docker_build('csprng/web'" Tiltfile && grep -Fq "docker_build('csprng/admin'" Tiltfile` → exit 0; AST or scoped check proves both pass `live_update=[]` in staging.
- [ ] **AC5 — Staging registers both resources. (R1)** Pass bar: `awk '/^if mode == .staging.:/,/^$/' Tiltfile | grep -c 'k8s_resource('` → `7`, including `workload='web'` and `workload='admin'`.
- [ ] **AC6 — Ports are unique. (R3)** Pass bar: read-only comparison of the two new Service ports against `docs/architecture/ports.md` and the other base Services; no duplicate; evidence pasted in `## Verification`.
- [ ] **AC7 — Kustomize renders. (R4)** Pass bar: `kubectl kustomize infrastructure/kustomize/overlays/staging` is a cluster command? NO — it is read-only rendering and is permitted; run it and confirm both new images render as `csprng/web:staging` and `csprng/admin:staging`. If the tool is unavailable, use a read-only Python YAML render and disclose.
- [ ] **AC8 — Starlark parses. (R5)** Pass bar: `python3 -c "compile(open('Tiltfile').read(),'Tiltfile','exec')"` → exit 0.
- [ ] **AC9 — Live proof (USER-RUN).** `tilt up -- --mode=staging`, then `kubectl -n csprng get pods -o wide` shows `web` and `admin` Ready with pinned registry image refs. Unticked until the user reports.

## AC waivers

(none at cut — AC9 is intentionally unticked while the ticket is `in-progress`; no waiver needed until a `done` status is requested)

## Verification

Research and implementation lanes paste executed static evidence here BY ADDITION. No cluster/service command may appear.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-29 | devops-lead | Static gate + kustomize render | pending |
| 2026-11-29 | devops-lead | **Code review (QA stage) — grade A** | pending |
| 2026-11-29 | devops-qa | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | pending |
| 2026-11-29 | devops-lead | Close verdict + commits | pending |

## Files touched (TKT-424)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-424-nextjs-apps-in-tilt-staging.md` | 2026-11-29 | <cut commit> |
| `docs/tickets/README.md` (index row) | 2026-11-29 | <cut commit> |

## Risks / open questions

- `apps/web` imports gitignored wasm-pack outputs; a clean container build may be impossible without app-source changes (out of scope). Research must confirm before implementation.
- **Web fresh-clone caveat (by addition):** the build succeeds only from the current working tree, where `apps/web/public/pkg/parser.js`, `csprng_crypto.js` and both `_bg.wasm` files exist as untracked artifacts. A fresh git checkout needs manual regeneration before building: `wasm-pack build apps/parser --target web --release` and `wasm-pack build apps/parser --target web --no-default-features --features crypto` (scratch `pkg/`, then move to `pkg-crypto/` per `apps/web/next.config.js:12-14`), followed by a manual copy of both outputs into `apps/web/public/pkg/` (no copy script exists — `docs/tickets/TKT-106m-c2-search-wiring.md:69`). This is a build-input dependency, not a code change in this ticket.
- Neither frontend has a `build`/`start` script; the build command must be derived from the Next.js CLI and the monorepo layout, not invented.
- Port assignment must avoid gateway's in-cluster 3000; host ports in dev scripts are not in-cluster ports.
- This ticket does not fix the still-failing Core pull (TKT-423 remains open); both tickets must be live-verified by the user.
- **Tiltfile interleave (by addition):** another lane is actively editing `Tiltfile` for TKT-423 (registry push bridge + gRPC forwards). The web slice must not sweep those lines: stage by explicit pathspec and prefer `git add -p`; if a hunk entangles, stop and escalate.
