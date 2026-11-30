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
| 2026-11-30 | Build AI with the generic in-cluster Kaniko assets; delete AI's `docker_build` from `runtime_images()`. | TKT-425/427 proved the rootless host dockerd cannot push to the in-cluster registry (`registry.yaml:4-12`); `ensure-app-image.sh` probes the registry and builds only on 404, so the same verified path is reused. | Keeping host `docker_build` (rejected: impossible push); editing the generic script for an `ai)` case (rejected: hard constraint — TKT-427 asset is read-only here). |
| 2026-11-30 | Keep `registry-port-forward` in AI's `resource_deps` and append `ai-image` and `ai-secrets`; log watcher has no deps. | Strictly additive and matches the working Signal shape (`Tiltfile:122-130,394`); the watcher must not gate on a Job applied on demand (TKT-425/427 precedent). | Replacing the host bridge dep (rejected: user asked to ADD deps); gating the watcher (rejected: fails a warm tilt up with no Job). |
| 2026-11-30 | Remove all four runtime `ENV` lines from `ai.Dockerfile`; address the venv interpreter by absolute path in ENTRYPOINT and HEALTHCHECK. | The four values are deployment config (`ai-config` / pod), and `UV_SYSTEM_PYTHON=1` was runtime-only — the builder's `uv sync` already ran without it and produced the `/app/.venv` copied at line 28, so no builder ARG is needed. | Keeping a builder ENV for uv (rejected: no build-time need evidenced); a baked `PATH` (rejected: R2). |
| 2026-11-30 | Keep the Dockerfile HEALTHCHECK but invoke `/app/.venv/bin/python`. | Removing `PATH` would otherwise make the check run the system python, which has no httpx (installed only in the venv); the one-token interpreter substitution preserves the check. | Dropping the HEALTHCHECK (rejected: user said keep it); adding a `PATH` ENV (rejected: AC2 requires 0 ENV lines). The pre-existing `/health` at 8080 versus app `/healthz` at 8082 mismatch is recorded in Risks, out of scope. |
| 2026-11-30 | Classify all 11 `.env` keys: 4 Secret, 5 ConfigMap, 2 shared or unused as recorded; mirror only the 4 credential keys. | R3 requires evidence for every key and forbids credentials in ConfigMaps. Read sites are `config.py:41-47`, `embedding_service.py:366`, `embedding_servicer.py:123,126,220`; the shared endpoints already come from `csprng-app-env.yaml:20-25`. | Mirroring all 11 (rejected: plaintext config and unused keys would enter a Secret); mirroring endpoints from host `.env` (rejected: localhost does not resolve in a pod). |
| 2026-11-30 | Supply `EMBEDDING_BACKEND=vllm` in `ai-config` rather than the local `.env` value `fastembed`. | `env.example:33-40` and `embedding_service.py:22-28` pin fastembed as DEVELOPMENT ONLY and state the production image does not carry it. | Mirroring the host value (rejected: would select an unavailable backend in-cluster). |
| 2026-11-30 | Probe: readiness `/readyz`, liveness `/healthz` behind a `startupProbe` on `/healthz` with `periodSeconds: 5`, `failureThreshold: 60` (300 s budget). | `app.py:12-19` says `/healthz` answers 503 while the model is not loaded; Kubernetes suspends liveness while a startupProbe is pending, so a slow model load cannot restart the pod. | Fixed `initialDelaySeconds` alone (rejected: an arbitrary delay does not bound model load); liveness on `/readyz` (rejected: same failure mode and no readiness signal). |
| 2026-11-30 | Mount `csprng-dev-ca` at `/app/certs` read-only. | The inherited shared ConfigMap exposes `OPENBAO_CACERT` and `VALKEY_TLS_CA` at that exact path (`csprng-app-env.yaml:22,24`); it is the same mount Signal uses (`base/signal.yaml:52-55,75-78`). | No CA mount (rejected: inherited env paths would dangle, and the Valkey URL is `rediss://`). |
| 2026-11-30 | Static verification only; keep all 24 `port_forwards` expressions and gateway/ops `docker_build` blocks byte-identical; leave the foreign `ENV=staging` hunk unstaged. | R4/R5 and the concurrency protocol: Tilt builds no images here and another lane owns that hunk. | Running `tilt`, `kubectl`, `docker` (rejected: R5); staging the whole kustomization file (rejected: would sweep a foreign edit). |
| 2026-11-30 | **User live-failure ruling supersedes the earlier rejection of editing `ensure-app-image.sh`.** Add an `ai)` case with intrinsic `APP_CONTEXT_FILES="pyproject.toml uv.lock src README.md"`, add `COPY README.md ./` before `uv sync`, and remove the inline `APP_CONTEXT_FILES=` from the Tilt `ai-image` cmd. | Live Kaniko build failed with `OSError: Readme file does not exist: README.md` — `pyproject.toml:5` pins `readme = "README.md"` and hatchling's editable build needs that file in the tarball. Inline env was already proven unreliable for Signal (`466780fcc`); an intrinsic per-app contract makes the build deterministic. This row supersedes the earlier "editing the generic script rejected" row above; only the new `ai)` branch was added — the `signal)` branch stayed byte-identical and Core assets were untouched. | Keeping the three-file allowlist (rejected: live build fails); adding the README only to the Dockerfile (rejected: file absent from tarball); restoring the inline assignment (rejected: proven unreliable). |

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

### Implementation-slice static evidence (2026-11-30, code commit `919587d32`)

All commands below are static. No `tilt`, `kubectl`, `docker`, port-forward, service or build command was executed by an agent.

- `bash -n infrastructure/scripts/ensure-ai-secrets.sh` → exit **0**.
- `python3 -c "compile(open('Tiltfile').read(),'Tiltfile','exec')"` → exit **0**.
- PyYAML `safe_load_all`: `base/ai.yaml` 2 docs, `base/kustomization.yaml` 1 doc, `infra/env/csprng-app-env.yaml` 1 doc → all parse; parsed AI container `envFrom` = `csprng-app-env`, `ai-config`, `ai-secrets`; `startupProbe` `/healthz` port 8082 `periodSeconds=5` `failureThreshold=60`; liveness `/healthz`; readiness `/readyz`; ports `8082`/`50053`; image `csprng/ai:latest` unchanged.
- Python byte-identity check against `HEAD~1` (pre-slice `HEAD`): all **24** `port_forwards=...` expressions identical; gateway and ops `docker_build` blocks identical; AI `docker_build` absent; `ai-image`/`ai-kaniko-logs`/`ai-secrets` `local_resource` declarations present.
- Dockerfile assertions: `grep -c '^ENV '` → **0**; cert `COPY` → **0**; `ENTRYPOINT ["/app/.venv/bin/python", "-m", "src"]` present; HEALTHCHECK retained with the absolute interpreter.
- Endpoint translation probe on `sed -E` from `ensure-ai-secrets.sh`: `rediss://<creds>@localhost:6380` → `rediss://<creds>@valkey:6380`; `localhost:6380` → `valkey:6380`; `127.0.0.1:6380` → `valkey:6380`; a plain secret value is unchanged.
- `node scripts/gate-path-leak.mjs --staged` → `PASS: 0 violations in 5 file(s)`, exit **0**; `node scripts/gate-doc-integrity.mjs --quiet` → `REGRESSION=0`, exit **0**; stamp-order and stamp-future gates → `0 violation(s)` / `AHEAD=0`, exit **0** each.
- Atomic commit gate → `PASS staged=5 roots=(top-level files)|infrastructure`; the foreign unstaged `ENV=staging` hunk remained out of the commit.
- Test/live proof: **not run** — static-only slice per R5. AC6 stays unticked until the user confirms the pod Ready state.

### Full env-source map — all 11 `.env` keys plus the four moved Dockerfile `ENV` values

| Key | Destination | Evidence and in-cluster value |
| --- | --- | --- |
| `PORT` | `ai-config` (kept from `51a6f9508`) | `apps/ai/src/config.py:41,46` reads it; `PORT=8082` matches the container/service port and the HTTP port-forward. |
| `GRPC_PORT` | `ai-config` (kept from `51a6f9508`) | `apps/ai/src/config.py:42,47` reads it with default 50053; `GRPC_PORT=50053` matches the declared gRPC port. |
| `CSPRNG_MINT_TRANSIT` | `ai-config` literal `1` | `apps/ai/src/embedding_servicer.py:118-123` arms the RS256 public-key path; non-secret feature flag, same value as `core-config` (`base/kustomization.yaml:40`). |
| `EMBEDDING_BACKEND` | `ai-config` literal `vllm` | `apps/ai/src/embedding_service.py:93-100,366`; `env.example:33-40` pins `fastembed` as dev-only and states the production image omits it. Host `.env` value `fastembed` is deliberately not mirrored. |
| `OPENBAO_ADDR` | shared `csprng-app-env` (not duplicated) | `infra/env/csprng-app-env.yaml:21` already supplies the in-cluster `https://openbao:8200`; host `.env` uses `https://localhost:8200`, which a pod cannot dial. |
| `CORE_GRPC_URL` | unused by AI — recorded and omitted | `git grep` over `apps/ai/src` → no read site; it exists only in `apps/ai/scripts/dev.sh:44,84-85` for native host runs (and is read by gateway modules, not AI). No in-cluster value supplied. |
| `CSPRNG_CORE_RECORD_ENDPOINT` | unused by AI — recorded and omitted | `git grep` over `apps/ai/src` → no read site; the consumer is Signal (`apps/signal/src/auth/records.rs:49`), whose in-cluster value `http://core:50051` is already in `signal-config` (`base/kustomization.yaml:63`). Not a credential. |
| `CSPRNG_JWT_SECRET` | `ai-secrets` Secret | `apps/ai/src/embedding_servicer.py:220` — HS256 verification secret; credential-shaped, never in a ConfigMap. |
| `OPENBAO_TOKEN` | `ai-secrets` Secret | `apps/ai/env.example:74` — bearer token, credential-shaped by name; mirrored defensively, no read site in AI source. |
| `REDIS_URL` | `ai-secrets` Secret | `apps/ai/src/embedding_servicer.py:120-126` — DSN carries credentials; host `localhost:6380` translated to `valkey:6380` (`csprng-app-env.yaml:23`). |
| `VALKEY_URL` | `ai-secrets` Secret | `apps/ai/src/embedding_servicer.py:120,126` — fallback DSN, credential-shaped; host `localhost:6380` translated to `valkey:6380` (`csprng-app-env.yaml:23`). |
| `PYTHONDONTWRITEBYTECODE` | `ai-config` literal `1` | Removed from `ai.Dockerfile:19`; Python runtime config belongs to the pod. |
| `PYTHONUNBUFFERED` | `ai-config` literal `1` | Removed from `ai.Dockerfile:20`; Python runtime config belongs to the pod. |
| `UV_SYSTEM_PYTHON` | `ai-config` literal `1` | Removed from `ai.Dockerfile:21`; the original line was runtime-only, so the builder never depended on it. |
| `PATH` | no ConfigMap value — absolute interpreter | Removed from `ai.Dockerfile:32`; ENTRYPOINT and HEALTHCHECK now call `/app/.venv/bin/python` directly. |

Map totals: 11 of 11 `.env` keys classified (5 ConfigMap, 4 Secret, 1 shared ConfigMap, 2 unused) plus 3 moved Python `ENV` values and `PATH` retired. Zero credential keys or credential values in any ConfigMap.

### Live-failure fix evidence (2026-11-30, fix commit `40031aa1a`)

User-reported failure: Kaniko `uv sync --frozen --no-dev` → `hatchling.build.build_editable` → `OSError: Readme file does not exist: README.md`.

- `grep -n -i readme apps/ai/pyproject.toml` → `5:readme = "README.md"`; `apps/ai/README.md` exists in the worktree.
- `bash -n` on `ensure-app-image.sh` and `ensure-ai-secrets.sh` → exit **0**; Starlark compile of the edited Tiltfile → exit **0**.
- Python assertion: `ai)` branch pins exactly `APP_CONTEXT_FILES="${APP_CONTEXT_FILES:-pyproject.toml uv.lock src README.md}"`; the `signal)` branch is byte-identical to `HEAD` (Core assets untouched).
- Tilt assertion: the `ai-image` cmd is exactly `./infrastructure/scripts/ensure-app-image.sh ai apps/ai` — no inline `APP_CONTEXT_FILES=` remains anywhere in the Tiltfile.
- Dockerfile assertion: `COPY pyproject.toml uv.lock README.md ./` precedes `RUN uv sync --frozen --no-dev`; `grep -c '^ENV '` → **0**.
- Read-only staging probe (isolated scratch directory, no kubectl/docker/build): tarball members include `pyproject.toml`, `uv.lock`, `README.md`, `src/` → `README.md in tarball: PASS`; `grep '\.env'` over member names → no match → `.env excluded from tarball: PASS`.
- `node scripts/gate-path-leak.mjs --staged` → `PASS: 0 violations in 3 file(s)`, exit **0**.
- The user must force a rebuild so the stale PVC tarball/Dockerfile is replaced (same follow-up pattern as TKT-427). No agent ran a cluster command.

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
| `Tiltfile` (AI declarations only) | 2026-11-30 | 919587d32 |
| `infrastructure/dockerfiles/ai.Dockerfile` | 2026-11-30 | 919587d32 |
| `infrastructure/kustomize/base/ai.yaml` | 2026-11-30 | 919587d32 |
| `infrastructure/kustomize/base/kustomization.yaml` (ai-config literals only) | 2026-11-30 | 919587d32 |
| `infrastructure/scripts/ensure-ai-secrets.sh` (new, executable) | 2026-11-30 | 919587d32 |
| `docs/tickets/TKT-428-ai-image-and-env.md` (by-addition evidence) | 2026-11-30 | <docs commit> |
| `docs/sessions/2026-11-30.md` (one appended section) | 2026-11-30 | <docs commit> |
| `Tiltfile` (deterministic ai-image cmd) | 2026-11-30 | 40031aa1a |
| `infrastructure/dockerfiles/ai.Dockerfile` (README build input) | 2026-11-30 | 40031aa1a |
| `infrastructure/scripts/ensure-app-image.sh` (`ai)` intrinsic allowlist only) | 2026-11-30 | 40031aa1a |

### By-addition correction (2026-11-30) — Dockerfile EXPOSE follows bound ports

Commit `53787fe44` (`Refs: TKT-428`) sets AI `EXPOSE 8082` + `EXPOSE 50053` and points HEALTHCHECK at `8082/healthz`. Deployment env/config ports are unchanged.

## Risks / open questions

- AI still uses the generic Kaniko hook (host-side tarball) — temporary until remote/local git are in sync (TKT-425/427 ruling).
- Model-load readiness needs live confirmation; no agent starts services.
- **By addition (2026-11-30) — inline context allowlist may not reach the hook.** TKT-427's live builds proved that `APP_CONTEXT_FILES` / `APP_EXTRA_PATHS` assignments on a Tilt `local_resource` cmd string do not reach `ensure-app-image.sh` (recorded in `TKT-427-signal-build-and-env.md`, correction 2026-11-30); its script now sets app-name intrinsic defaults. The user's requested `ai-image` cmd keeps the explicit `APP_CONTEXT_FILES="pyproject.toml uv.lock src"` assignment verbatim, but the generic script cannot be edited under this ticket's hard constraints, so a live build may fall back to the whole-directory allowlist (`ensure-app-image.sh:189-195`). That fallback always excludes `.env`, so no credential enters the tarball; it can include dev caches. If a lean context is required, the fix is a separate, TKT-427-owned intrinsic `ai)` case.
- **By addition (2026-11-30) — Docker HEALTHCHECK path mismatch is pre-existing and out of scope.** The retained check probes `/health` on port 8080 while the app serves `/healthz` on 8082 (`app.py:116-135`, `base/ai.yaml`); Kubernetes startup/liveness/readiness probes are the authoritative dev-venue signal. Only the interpreter token was changed so the check still runs inside the venv after the `PATH` ENV removal.
- **By addition (2026-11-30) — startup budget and model backend.** The 300 s startupProbe budget assumes the embedding serve process becomes healthy; no vLLM/serve workload exists in the committed kustomize tree, so if the upstream never loads the pod will be restarted after the budget. Live proof is user-owned; this ticket does not add a serve workload or change `EMBEDDING_BASE_URL`.
- **By addition (2026-11-30) — `SIGNAL_GRPC_URL` is outside the 11-key map.** `config.py:43` defaults it to `localhost:50051` and `signal_proxy.py:24-30` dials it; it is absent from `apps/ai/.env`, so this ticket does not supply an in-cluster value. Follow-up needed if AI's Signal proxy is exercised in-cluster.
- **By addition (2026-11-30) — foreign hunk preserved.** The uncommitted `ENV=development` → `ENV=staging` edit in `base/kustomization.yaml` belongs to another lane and stayed unstaged (`git add -p`); this ticket's commit carries only the `ai-config` hunk.
- **By addition (2026-11-30) — inline-allowlist risk RESOLVED by user ruling.** The earlier bullet about an unreliable inline `APP_CONTEXT_FILES` is superseded: `40031aa1a` pins the allowlist intrinsically in the `ai)` case and removes the inline assignment from the Tilt cmd. The stale build-context PVC tarball must be replaced by a forced rebuild before the live proof is valid.
