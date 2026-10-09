# Ticket: TKT-060a — P-runtime health probe mismatch (/health + 8080 vs /healthz + 8081)

- **Type:** patch
- **Priority:** P1
- **Tags:** devops, backend
- **Status:** draft
- **Responsible agent:** devops-lead
- **Agents (lifecycle):** Supervisor (author/cutter); backend-dev (implementer, pending); devops-deploy (implementer — manifest side, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); devops-lead (closer — pending)
- **Created:** 2026-10-10
- **Linked sessions:** `docs/sessions/2026-10-10.md`
- **Parent:** [TKT-060](TKT-060-ai-http-grpc-server.md) (`done` — the AI HTTP+gRPC server whose delivered surface this defect lives in; **TKT-060a** is its first lettered child — the TKT-188 family is the precedent for lettering under a closed parent, and the cut was not a pipeline phase so it does not belong to the TKT-106 family).
- **Depends on:** [TKT-106l](TKT-106l-vllm-embedding-service.md) (`open`, implemented `e0d30209` — its `/healthz` now returns 503 while the model is unloaded, which constrains how the probes must be wired).
- **References:** [`apps/ai/src/app.py`](../../apps/ai/src/app.py); [`apps/ai/src/config.py`](../../apps/ai/src/config.py); [`infrastructure/kustomize/base/ai.yaml`](../../infrastructure/kustomize/base/ai.yaml); [`infrastructure/dockerfiles/ai.Dockerfile`](../../infrastructure/dockerfiles/ai.Dockerfile).

## Goal

Reconcile the P runtime's health signal so the deployment probes address a route the served app actually exposes, on a port it actually binds — and keep liveness and readiness on separate paths now that `/healthz` reports model load state.

## Background / context

**ID history:** cut as **TKT-254** (2026-10-10) and renumbered to **TKT-060a** the same day — the defect lives in the surface [TKT-060](TKT-060-ai-http-grpc-server.md) delivered, so TKT-060 is its parent, and the TKT-188 family (parent `done`, children 188a–d) is the precedent for lettering under a closed parent. It is not a search-pipeline phase, so the TKT-106 family would be the wrong home.

Verified defect at cut time (2026-10-10), every line read directly:

- The app serves `/healthz` and `/readyz` (`apps/ai/src/app.py:65-75`) and defaults `PORT=8081` / `GRPC_PORT=50053` (`apps/ai/src/config.py:33-34`), while `apps/ai/.env:1` sets `PORT=8082` in the working environment.
- The deployment probes `path: /health` on `port: 8080` (`infrastructure/kustomize/base/ai.yaml:25,35-36,41-42`, plus the Service port `:61`), and the container `HEALTHCHECK` in `infrastructure/dockerfiles/ai.Dockerfile` agrees with `/health` on 8080.
- No route `/health` exists anywhere in `apps/ai/src`.

So the first real deployment's liveness and readiness probes — and the Docker healthcheck — address a path the served app does not expose, on a port it does not bind. Nothing is broken in the local dev flow (the app is run directly, probes never fire), which is why the mismatch survived: it is latent on any cluster and invisible in Tilt.

**New constraint from the TKT-106l implementation** (commit `e0d30209`, session section 2026-10-10T03:08:51+08:00): `/healthz` returns 503 while the embedding model is unloaded (its AC8). Therefore liveness and readiness must **not** share a path once the probes are wired — a shared path restarts the pod during weight load.

**Already done, do not redo:** `tests/test_ai_server.py`'s `test_default_ports` was made hermetic in `e0d30209` (it no longer reads the ambient `.env`); the 8081/50053 defaults are now asserted from injected config, not the environment.

## Scope

- In scope:
  - A single source of truth for the served health paths and the HTTP port, consumed by both the app and the manifests.
  - Probe wiring in `infrastructure/kustomize/base/ai.yaml` and `infrastructure/dockerfiles/ai.Dockerfile` against the real routes, with liveness and readiness on separate paths.
  - The `.env` drift (`PORT=8082` vs the 8081 default) reconciled or documented with an owner.
  - Tests pinning the agreement between the app's routes and the probe configuration.
- Out of scope / non-goals:
  - Model load-state semantics (TKT-106l, `open`).
  - Any other workload's probes; the Caddy/gateway manifests.
  - Re-doing the test hermeticity that landed in `e0d30209`.

## Plan

1. backend-dev + devops-deploy: agree the canonical health path/port pair and where it lives (config surface consumed by app and manifests).
2. backend-dev: pin the agreement with tests (app routes vs probe configuration).
3. devops-deploy: wire `infrastructure/kustomize/base/ai.yaml` and `infrastructure/dockerfiles/ai.Dockerfile` to the canonical pair; separate liveness/readiness paths.
4. backend-testing: run the scoped suite; record in `## Audit`.
5. backend-qa: run the lint/type/static bars; record in `## Audit`.
6. devops-qa: run `node scripts/gate-doc-integrity.mjs`; record in `## Audit`.
7. devops-lead: verify ACs, record close verdict + commit SHAs, flip status.

## Prerequisites

- No test venue: this ticket touches app routes and manifests only. If a cluster action (apply, rollout, restart) is ever needed to verify probes live, house rule 5 applies — explicit user instruction first, recorded in the Decision log before the action.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-10 | Cut TKT-254 rather than fixing the mismatch inline during TKT-106l | The defect spans two file families with two owners — app code (`apps/ai/src/`) and deployment manifests (`infrastructure/`). Fixing it inside 106l's implementer slice would have that lane edit infra files it was explicitly forbidden to touch, and would tie a deployment-correctness close bar to a serving-surface ticket. | Inline fix in TKT-106l (rejected: cross-owner scope sweep, and 106l's brief forbade infra edits); leaving it unfixed (rejected: the first real deployment's health signal is wrong by construction). |
| 2026-10-10 | Liveness and readiness take separate paths | `/healthz` now returns 503 while the model is unloaded (106l's AC8, `e0d30209`); a shared path makes the kubelet kill the pod mid-load, turning a slow start into a restart loop. Liveness must answer "process alive" independent of model state. | One shared path (rejected: restart loop during weight load); readiness-only (rejected: a wedged-but-alive process would never be restarted). |
| 2026-10-10 | Priority P1 | The committed manifests address a route the served app does not expose, so the deployment contract is wrong at HEAD for the first real cluster — a live-path correctness defect with no security or data consequence. | P0 (rejected: no exposure, no data at risk); P2 (rejected: nothing loses or corrupts data — the pod simply never becomes healthy); P3 (rejected: the manifests are committed and wrong, this is not merely unbuilt enabling work). |
| 2026-10-10 | Renumbered TKT-254 → TKT-060a, superseding the ID in the cut row above | The defect is in the surface TKT-060 delivered — the AI HTTP+gRPC server's health contract and its deployment wiring — so TKT-060 is the parent. The TKT-188 family is the on-disk precedent for lettering under a closed parent. | Keeping TKT-254 (rejected: an orphan number with no family, breaking the handoff map); filing under the TKT-106 family (rejected: not a search-pipeline phase). |
| 2026-10-10 | Canonical pair is pinned by the app's config surface, not by the manifests | The manifests already drifted from the app once; making the app's config the single source and the manifests consumers means the drift has one home, and a test can assert agreement mechanically. | Manifest-side constant (rejected: the app would still serve what it wants; drift recurs); duplicating the pair in both (rejected: the exact failure this ticket repairs). |

## Acceptance criteria

- [ ] **AC1** — the served routes and the probe paths agree. Pass bar: `rg -n '@app\.get\("' apps/ai/src/app.py` and `rg -n 'path: /' infrastructure/kustomize/base/ai.yaml` reviewed together with `rg -n '"/health' apps/ai/src` → exit 1 (no orphan probe path; every probed path has a matching route). Output pasted in `## Verification`.
- [ ] **AC2** — the probed port equals the port the app binds by default. Pass bar: `rg -n 'containerPort|port:' infrastructure/kustomize/base/ai.yaml` and `rg -n 'http_port' apps/ai/src/config.py` agree on one number; the agreement is asserted by a test: `go`-independent bar — `cd apps/ai && .venv/bin/python -m pytest tests/ -k "port or probe or health" -q` → exit 0.
- [ ] **AC3** — liveness and readiness use different paths. Pass bar: `rg -n 'livenessProbe|readinessProbe' -A3 infrastructure/kustomize/base/ai.yaml` → the two `path:` values differ.
- [ ] **AC4** — a test pins the app-vs-manifest agreement so drift fails CI. Pass bar: `cd apps/ai && .venv/bin/python -m pytest -q` → exit 0, and the new pin test is named in `## Verification`.
- [ ] **AC5** — the `.env` port drift is reconciled or documented with an owner. Pass bar: `rg -n '^PORT=' apps/ai/.env` compared against the canonical default; if changed, `git diff -- apps/ai/.env` shown; if documented, the Decision-log row names the owner.
- [ ] **AC6** — no hardcoded service names in the manifests. Pass bar: `rg -n 'csprng|ai-' infrastructure/kustomize/base/ai.yaml | rg -v 'name:|app:'` → exit 1 (zero hits outside label fields).
- [ ] **AC7** — suite and statics green. Pass bar: `cd apps/ai && .venv/bin/python -m pytest -q` → exit 0; `.venv/bin/python -m ruff check .` → exit 0; `.venv/bin/python -m mypy src/` → exit 0.
- [ ] **AC8** — doc-integrity gate green. Pass bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0 (REGRESSION=0).

## Verification

- Filled at implementation time with the exact commands above and their outputs.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | backend-dev + devops-deploy | Implementation | pending |
| — | backend-testing | QA gate: `cd apps/ai && .venv/bin/python -m pytest -q` | pending |
| — | backend-qa | Static gate: `ruff` + `mypy` per AC7 | pending |
| — | devops-qa | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | pending |
| — | devops-lead | Close verdict + commits: `<full SHA> <subject>` | pending |

## Risks / open questions

- **Cluster verification is gated**: proving the probes live needs an apply/rollout, which house rule 5 reserves for explicit user instruction — record the authorization in the Decision log before any such action.
- **The Dockerfile HEALTHCHECK and the k8s probes may want different semantics** (container-local vs kubelet-visible); the canonical pair must satisfy both or the ticket records why they diverge.
- **`apps/ai/.env` is working-environment state**, not deployment state; the drift fix must not silently re-point a developer's local run without a decision row.
- Workspace is dirty with other lanes' work; stage only owned files.
