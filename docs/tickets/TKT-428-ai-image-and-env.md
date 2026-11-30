<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: AI image via in-cluster Kaniko + two-tier env registry

- **Type:** bugfix
- **Priority:** P1
- **Tags:** devops, dx, backend
- **Status:** in-progress
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** supervisor (author/cutter); devops-deploy (implementer, pending); devops-lead (QA/review, pending)
- **Created:** 2026-11-30
- **Linked sessions:** `docs/sessions/2026-11-30.md`

## Goal

`csprng/ai` is built in-cluster by Kaniko from the local `apps/ai` workdir, pushed to the pinned registry, and the AI pod reaches Ready with env supplied by ConfigMaps + a cluster-only Secret — no env baked into the Dockerfile. No gRPC port is added (user ruling: gateway/admin/web have no gRPC; this ticket's port work is already landed in `51a6f9508`).

## Requirements

- **R1 — Kaniko build.** AI MUST use the generic `ensure-app-image.sh` / `app-kaniko-job.yaml` / `watch-app-kaniko-logs.sh` assets from TKT-427; no host `docker_build` for AI. `Supersedes: none`
- **R2 — No baked env/certs.** `infrastructure/dockerfiles/ai.Dockerfile` MUST contain no `ENV` lines for deployment config and no cert copy; env comes from `csprng-app-env` + `ai-config` + `ai-secrets`. `Supersedes: none`
- **R3 — Two-tier env.** Every key in `apps/ai/.env` is classified with evidence: non-secret → `ai-config`, credential-shaped → cluster-only `ai-secrets` (script mirrors from gitignored `.env`, names only logged), shared → `csprng-app-env`, unused → recorded. No credential in a ConfigMap. `Supersedes: none`
- **R4 — Narrow scope.** Only AI's `docker_build` block / new local_resources, `ai.Dockerfile`, `ai-config`/`ai.yaml` env wiring, the AI secret hook, and AI `resource_deps` may change. Core/Signal/gateway/ops, ports, and all infra resources stay byte-identical. `Supersedes: none`
- **R5 — Static verification only.** No agent runs `tilt`, `kubectl`, `docker`, or a service. `Supersedes: none`

## Background / context

AI's `.env` has 11 keys: `CORE_GRPC_URL`, `CSPRNG_CORE_RECORD_ENDPOINT`, `CSPRNG_JWT_SECRET`, `CSPRNG_MINT_TRANSIT`, `EMBEDDING_BACKEND`, `GRPC_PORT`, `OPENBAO_ADDR`, `OPENBAO_TOKEN`, `PORT`, `REDIS_URL`, `VALKEY_URL`. `infrastructure/dockerfiles/ai.Dockerfile` currently bakes `PYTHONDONTWRITEBYTECODE`, `PYTHONUNBUFFERED`, `UV_SYSTEM_PYTHON`, `PATH` via `ENV`, and uses `ENTRYPOINT ["python","-m","src"]`. `base/ai.yaml` currently has only explicit `PORT` from `ai-config` (now `PORT=8082`, `GRPC_PORT=50053` after `51a6f9508`). App source: `apps/ai/src/config.py:42,47` reads `GRPC_PORT` default 50053; `apps/ai/src/app.py:14-17` says `/healthz` answers 503 while the model is not loaded, so a liveness probe on `/healthz` can restart during model load — use a startupProbe or a sufficiently delayed liveness; readiness on `/readyz`.

Core/Signal already use the generic Kaniko assets; do not refactor their working paths.

## Scope

- In scope: `Tiltfile` (remove AI `docker_build`, add guarded `local_resource('ai-image', ...)` using `ensure-app-image.sh ai apps/ai`, `local_resource('ai-kaniko-logs', ...)`, `local_resource('ai-secrets', ...)`; AI workload `resource_deps`); `infrastructure/dockerfiles/ai.Dockerfile`; `ai-config` literals in `base/kustomization.yaml`; `base/ai.yaml` `envFrom`/volume/probes; new `ensure-ai-secrets.sh`.
- Out of scope: Core, Signal, gateway, ops, web/admin, any port change (already landed), `default_registry`, the shared ConfigMaps' existing values.

**Interface boundaries:** generic Kaniko assets are owned by TKT-427 and read-only here; `csprng-dev-ca` ConfigMap from TKT-425 is mounted read-only; `runtime_images()` is owned by TKT-386/423 and only AI's declaration is removed.

## Implementation details

- Build: `APP_CONTEXT_FILES="pyproject.toml uv.lock src"` for the generic hook (alpha python project at `apps/ai` root); Dockerfile builder uses `COPY pyproject.toml uv.lock ./`, `COPY src ./src`, `uv sync --frozen --no-dev`; runtime copies `.venv`, `src`, `pyproject.toml`.
- Env: move `PYTHONDONTWRITEBYTECODE`, `PYTHONUNBUFFERED`, `UV_SYSTEM_PYTHON` to `ai-config`; drop the `PATH` ENV by using `ENTRYPOINT ["/app/.venv/bin/python","-m","src"]`. Keep any pool/TLS paths in ConfigMap. Non-secret `.env` values to `ai-config`; `CSPRNG_JWT_SECRET`, `OPENBAO_TOKEN`, `REDIS_URL`, `VALKEY_URL`, `CSPRNG_CORE_RECORD_ENDPOINT` (assess) to `ai-secrets`; in-cluster endpoint translations with evidence.
- Probe: readiness `/readyz`; liveness `/healthz` with a startupProbe or delayed initialDelay so model load doesn't restart the pod — record the chosen mechanism and evidence from `app.py:14-17`.
- Mount `csprng-dev-ca` at `/app/certs` if any env points to a CA path.
- Ticket: BY ADDITION decision rows, full env-source map, verification. No AC ticks, no Status change, no close.

## Plan

1. Implement build + env changes.
2. Static verification: `bash -n`, YAML parse, Starlark compile, grep no baked env/certs, doc-integrity REGRESSION=0, path-leak gate.
3. User live rebuild is the only proof (user-owned).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-30 | Cut TKT-428 rather than reuse TKT-427 | TKT-427 is Signal's close bar; AI has its own env and build inputs. | Widen Signal ticket (rejected: separate scope/close bar). |
| 2026-11-30 | `in-progress` at cut | User asked to proceed with the next workload while Signal builds. | Draft pre-flight (rejected: user-dispatched fix). |
| 2026-11-30 | P1 | AI cannot start; it is required for embedding/search. | Lower band (rejected: dead workload). |

## Acceptance criteria

- [ ] **AC1 — Kaniko hook.** `grep -Fq "local_resource('ai-image'" Tiltfile` → 0; AI `docker_build` absent.
- [ ] **AC2 — no baked env/certs.** `grep -c '^ENV ' infrastructure/dockerfiles/ai.Dockerfile` → 0; no cert COPY.
- [ ] **AC3 — env map.** YAML parse + grep: all 11 `.env` keys classified; zero credentials in ConfigMaps; `ai-secrets` hook present.
- [ ] **AC4 — probes.** AI readiness `/readyz` and liveness with startup delay/startupProbe, evidenced.
- [ ] **AC5 — Starlark.** `python3 -c "compile(open('Tiltfile').read(),'Tiltfile','exec')"` → 0.
- [ ] **AC6 — live proof (USER-RUN).** AI pod Ready with pinned image. Unticked until user confirms.

## AC waivers

(none at cut; AC6 intentionally unticked while `in-progress`)

## Verification

Implementation lane pastes executed static evidence here BY ADDITION. No cluster/service command.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-30 | devops-lead | Static gate + code review | pending |
| 2026-11-30 | devops-qa | Doc-integrity gate (FINAL, read-only) | pending |
| 2026-11-30 | devops-lead | Close verdict + commits | pending |

## Files touched (TKT-428)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-428-ai-image-and-env.md` | 2026-11-30 | <cut commit> |
| `docs/tickets/README.md` (index row) | 2026-11-30 | <cut commit> |

## Risks / open questions

- AI still uses the generic Kaniko hook (host-side tarball) — temporary until remote/local git are in sync (TKT-425/427 ruling).
- Model-load readiness needs live confirmation; no agent starts services.
