# Ticket: TKT-106l — vLLM embedding service (P runtime)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, devops
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-07
- **Parent:** [TKT-106 — Full AI search pipeline implementation](TKT-106-search-pipeline-implementation.md) (`in-progress`). **This is `TKT-106l`, a lettered slice of that parent** — cut when the user identified that vLLM serving is not implemented anywhere in the project and is a separate concern from [TKT-106b](TKT-106b-server-semantic-retrieval.md)'s gRPC proxy.
- **Depends on:** **Parent:** [TKT-106](TKT-106-search-pipeline-implementation.md) (`in-progress`). **Landed prerequisites:** [TKT-106h](TKT-106h-search-db-schema.md) (`done` — `provider_embeddings` table); [TKT-106b](TKT-106b-server-semantic-retrieval.md) (`done` — Python gRPC client, closed `7d0b6eb4`, whose AC1 "vLLM serves the selected embedding model" the user waived to this ticket); [TKT-106j](TKT-106j-semantic-retrieval-grpc-server.md) (`done` — Go/core gRPC server, landed `7555fbb8`).
- **References:** [ADR-019 D1 — Embedding model selection](../adr/ADR-019-server-semantic-retrieval.md) (`accepted` — the pinning ADR); [ADR-018 D6 — P runtime uses FastAPI + vLLM](../adr/ADR-018-discovery-search-pipeline.md) (`accepted`); [search-pipeline.md Stage 2 — Client-side Embedding & Quantization](../architecture/search-pipeline.md); [tech-stacks.md §Runtimes — P — AI authority (Python 3.12, FastAPI)](../architecture/tech-stacks.md); [consumer-discovery.md §2.2 — Server-side stages](../architecture/consumer-discovery.md)
- **Linked sessions:** [docs/sessions/2026-10-07.md](../sessions/2026-10-07.md) (cut), [docs/sessions/2026-10-10.md](../sessions/2026-10-10.md) (promotion review + this fix slice)

## Goal

Implement the P runtime's embedding service: a separately-launched `vllm serve` process owns the pinned embedding model and the FastAPI app in `apps/ai/` exposes an OpenAI-compatible `/v1/embeddings` endpoint as its client, returning a 768-dim float32 vector stamped `model_version = bge-base-en-v1.5@<hf-commit-sha>`. When this ticket is done, server-side embeddings for provider registration and update are producible on the accepted architecture, and the `(vector, model_version)` boundary contract exists for the parent's storage-ingest handoff.

## Background / context

[TKT-106b](TKT-106b-server-semantic-retrieval.md)'s AC1 read "vLLM serves the selected embedding model; OpenAI-compatible `/v1/embeddings` endpoint." That AC was **not** met and was waived to this ticket by the user in TKT-106b's own close record (commit `7d0b6eb4`): at HEAD, `apps/ai/` carries zero vLLM references — no import, no config, no script, no serve wiring. The only model-adjacent surface in the tree is the semantic-retrieval gRPC proxy. The provenance is that user waiver, not a backend-lead subagent finding for TKT-106b, and the "zero references" claim is scoped to `apps/ai/` at HEAD.

The vLLM serving is a separate concern from TKT-106b's gRPC proxy, and a separate process, because:

- The parent's own acceptance wording is "`vllm serve` with the selected embedding model; OpenAI-compatible embedding API" ([TKT-106](TKT-106-search-pipeline-implementation.md)), and [tech-stacks.md §Runtimes — P — AI authority](../architecture/tech-stacks.md) describes "serving self-hosted inference (vLLM, recommended …) behind a worker pool"
- It's a significant piece of infrastructure (model serving, weights lifecycle, resource sizing)
- It's distinct from the gRPC proxy work in TKT-106b
- It has its own deployment, configuration, and scaling concerns — which in-process hosting would contradict

**Dirty-tree dependency hazard the implementer must respect:** the working tree currently carries an **uncommitted** `vllm>=0.10.0` line in `apps/ai/pyproject.toml` (plus its `uv.lock` delta) owned by another lane, and the local `.venv` already has vLLM 0.10.0 importable. A naive local run therefore passes against a declaration that is not at HEAD. The AC bars below are written against committed state, and the implementer lands the dependency, its lock delta, and its code atomically in one commit.

## Scope

In scope:

- Model pin `BAAI/bge-base-en-v1.5` per [ADR-019 D1](../adr/ADR-019-server-semantic-retrieval.md) — 768-dim float32, mean pooling, cosine distance
- Serving shape: a separately-launched `vllm serve` process owns the model; the FastAPI app (`apps/ai/`) is its HTTP client
- OpenAI-compatible `/v1/embeddings` route on the app, forwarding to that serve process
- `model_version` stamped `bge-base-en-v1.5@<hf-commit-sha>` so `provider_embeddings.is_stale` comparisons stay meaningful
- Model-load state reflected on the existing `/healthz` + `/readyz` endpoints
- One env-overridable resource-knob config surface with asserted defaults (CPU-only numbers, `verify`-tagged)
- `vllm` as a committed dependency of `apps/ai`

Out of scope / non-goals:

- gRPC proxy to Go/core ([TKT-106b](TKT-106b-server-semantic-retrieval.md), `done`)
- ANN query logic ([TKT-106j](TKT-106j-semantic-retrieval-grpc-server.md), `done`)
- Schema/migration ([TKT-106h](TKT-106h-search-db-schema.md), `done`)
- Client-side pipeline (TKT-106a), availability search engine (TKT-106c), graph/relation enrichment (TKT-106d), rubric ranking (TKT-106e)
- GPU enablement — no GPU infrastructure exists in the tree; requalification is a devops-owned prerequisite, not this lane
- **Named handoff → parent [TKT-106](TKT-106-search-pipeline-implementation.md): storage ingest and provider-registration wiring.** This slice delivers `(vector, model_version)` at the service boundary only — it performs NO database write and names no ingest RPC. Owner: parent TKT-106. Entry state: this ticket's boundary contract exists.

## Plan

1. backend-dev: read [ADR-019 D1 — Embedding model selection](../adr/ADR-019-server-semantic-retrieval.md) (the model pin), [ADR-018 D6 — P runtime uses FastAPI + vLLM](../adr/ADR-018-discovery-search-pipeline.md), [search-pipeline.md Stage 2 — Client-side Embedding & Quantization](../architecture/search-pipeline.md), and [tech-stacks.md §Runtimes — P — AI authority (Python 3.12, FastAPI)](../architecture/tech-stacks.md). Reading only — no service is started (house rule 5).
2. backend-dev: commit the `vllm` dependency in `apps/ai/pyproject.toml` together with its `uv.lock` delta **in the same commit as the code that needs it** — the tree's current `vllm` line is another lane's uncommitted work, so AC1/AC2 are bars against HEAD, not against the working tree.
3. backend-dev: add the embedding service module and one config surface under `apps/ai/src/` — the model pin in exactly one place, env-overridable resource knobs with asserted defaults, `model_version` computed as `bge-base-en-v1.5@<hf-commit-sha>`.
4. backend-dev: mount the OpenAI-compatible `/v1/embeddings` route on the FastAPI app as an HTTP client of the separately-launched `vllm serve` process (no in-process engine), and report model-load state on the existing `/healthz` + `/readyz` endpoints.
5. backend-dev: add the in-process tests each AC names — `httpx.ASGITransport` against the app object, with the upstream vLLM client stubbed, so no server and no `vllm serve` process is started (`apps/ai/tests/test_ai_server.py:88-97` is the established pattern).
6. backend-testing: run the ticket's scoped suite via the runners named in the AC bars; record in `## Audit`
7. backend-qa: run the lint and type bars named in the ACs; record in `## Audit`
8. devops-qa: run `node scripts/gate-doc-integrity.mjs`; record in `## Audit`
9. backend-lead: verify ACs, record close verdict + commit SHAs, flip status

## Prerequisites

This slice performs no database I/O (decision log, 2026-10-10), so no Postgres venue is named here and none may be improvised.

- WHAT infra: one CPU-capable node/pod able to hold the model's ~1.2 GB of weights plus the vLLM process footprint, and an HTTP port the app side can reach the serve process on. No GPU is requested: `infrastructure/kustomize/base/ai.yaml:25,33-44` declares no `nvidia.com/gpu` resource and `infrastructure/dockerfiles/ai.Dockerfile` has no CUDA base image, so a GPU-dependent bar would be undispatchable in this tree.
- HOW to reach it: weights are pulled from the Hugging Face hub at serve start (`BAAI/bge-base-en-v1.5`); the exact commit SHA fetched is recorded in `model_version` as `bge-base-en-v1.5@<sha>`. The serve endpoint is an env-overridable URL on the app side, never a hardcoded service name (house rule: no hardcoded K8s service names in code defaults).
- WHO provisions it: backend-dev (this lane) configures the app-side knob and the serve command; devops owns any GPU requalification, weights cache, or volume, in the TKT-251 shape (provision first, then dispatch); the user owns any HF hub reachability / allowlist decision if the network boundary forbids outbound pulls.
- STOP LINE: if the weights cannot be fetched, or no CPU node with ~1.2 GB headroom exists, the lane records the missing path (exact URL or missing resource request) and stops. It does not improvise access, does not add a GPU request, does not switch models to force a fit, and does not fall back to a shared venue.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-10-07 | Cut TKT-106l for vLLM embedding service | vLLM is not installed or configured anywhere in the project. TKT-106b's AC1 requires it but the Python code is a gRPC proxy, not a vLLM server. vLLM is AI/ML infrastructure that belongs to the P runtime's domain and needs its own ticket. | Including vLLM in TKT-106b (rejected: TKT-106b is a gRPC proxy, vLLM is a separate service with different deployment and scaling concerns); Including vLLM in TKT-106j (rejected: TKT-106j is Go/core ANN query, vLLM is P runtime model serving); Deferring to ADR (rejected: ADR is design-only, this is implementation) |
| 2026-10-10 | MODEL PIN: serve `BAAI/bge-base-en-v1.5` per [ADR-019 D1](../adr/ADR-019-server-semantic-retrieval.md) (`accepted`) — 768-dim float32, mean pooling, cosine distance; `model_version` formatted `bge-base-en-v1.5@<hf-commit-sha>`. Supervisor-settled ruling from the 2026-10-10 two-lane promotion review, adopted not relitigated. | ADR-019 D1 is accepted and is the only document in the tree that pins a model; the ticket previously cited the `ADR-018-*.md` wildcard, which resolves to two ADRs and names no model. Stamping `model_version` with the HF commit SHA rather than the bare tag keeps `provider_embeddings.is_stale` comparisons meaningful: a re-pushed tag can silently point at different weights, the SHA cannot (the same hazard ADR-019 records for model upgrades invalidating stored vectors). | Leaving model selection to implementer discovery (rejected: the ticket's Plan step 1 pointed at ADR-018, which defers model selection to an ADR by construction, so the deferral would never resolve). Pinning the tag without the SHA (rejected: a mutable tag cannot detect a re-push, so staleness flags become unactionable). |
| 2026-10-10 | SERVING SHAPE: a separately-launched `vllm serve` process owns the model and the FastAPI app in `apps/ai/` is its HTTP client. Supervisor-settled ruling from the 2026-10-10 promotion review, adopted not relitigated. | Three independent sources agree: the parent's own acceptance wording is "`vllm serve` with the selected embedding model; OpenAI-compatible embedding API" ([TKT-106](TKT-106-search-pipeline-implementation.md)); [tech-stacks.md §Runtimes — P — AI authority](../architecture/tech-stacks.md) describes self-hosted inference served behind a worker pool; and this ticket's own Background grants vLLM "its own deployment, configuration, and scaling concerns", which in-process hosting contradicts. A separate process also keeps vLLM's dependency weight out of the app's import graph and lets each scale and restart independently. | In-process `AsyncLLMEngine` inside FastAPI (rejected: contradicts the parent's AC wording, the tech-stack description, and this ticket's own background; it couples the app's deploy and restart cycle to an engine shaped for a different lifecycle). |
| 2026-10-10 | GPU/CPU POSTURE: CPU-only for this ticket, with the CPU-side latency bar tagged `verify`. Supervisor-settled ruling from the 2026-10-10 promotion review, adopted not relitigated. | Zero GPU infrastructure exists anywhere in the tree: `infrastructure/kustomize/base/ai.yaml` carries no `nvidia.com/gpu` request, `infrastructure/dockerfiles/ai.Dockerfile` has no CUDA base image, and nothing references a device plugin — so a GPU-dependent ticket is undispatchable today. The pinned model is ~1.2 GB of weights, which fits the CPU path at registration/update time, and that is not the hot query path: ADR-018 D6 and ADR-019 record that ANN at query time reads stored pgvectors and needs no vLLM. | GPU-required implementation (rejected: no venue exists to dispatch it to, so the ticket would land undispatchable). A GPU-optional branch inside this slice (rejected: it doubles the surface for a branch no venue can exercise). Requalification, if ever, is a devops-owned prerequisite in the TKT-251 shape — venue and resource request first — not a call this lane makes. |
| 2026-10-10 | SCOPE / STORAGE HANDOFF: 106l delivers `(vector, model_version)` at the service boundary only — no database write and no ingest RPC. Storage ingest (a `StoreEmbeddings`-style RPC plus the Go writer that `provider_embeddings` currently lacks anywhere in the tree) and provider-registration wiring are a named handoff owned by the parent [TKT-106](TKT-106-search-pipeline-implementation.md). Supervisor-settled ruling from the 2026-10-10 promotion review, adopted not relitigated. | Python is gRPC-client-only by architecture — `b6f04c2c` removed asyncpg — so a Python-side writer is the wrong side of the boundary. No ingest RPC exists in `proto/csprng/search/v1/search.proto` and no provider-registration lane exists in the tree today, so both would make this ticket's close bar conditional on another lane's future state, which the AC standard forbids. Naming the handoff keeps 106l one lane with one close bar. | Ingest inside 106l (rejected: it needs a new RPC plus a Go writer that does not exist, making the slice unbounded and its close bar dependent on unstarted work). A Python-side DB write (rejected: contradicts the asyncpg removal and the P-runtime role). Dropping the handoff entirely (rejected: the gap would be invisible and the next lane would rediscover it). |
| 2026-10-10 | NO POSTGRES: this slice performs no DB I/O, so the pgtest venue block copied from sibling tickets is dropped from `## Prerequisites`. Supervisor-settled ruling from the 2026-10-10 promotion review, adopted not relitigated. | The venue block was inherited from TKT-106h/TKT-106k, which write schema. Citing a scratch Postgres this slice never touches invites an implementer to connect to it for no reason and misstates the prerequisite set. | Keeping the venue block (rejected: a prerequisite the lane does not need and must not touch). Provisioning a private venue (rejected: `docs/house-rules.md` forbids improvising venues — if one is ever needed, the sanctioned path is `apps/core/scripts/provision-rls-venue.sh`). |
| 2026-10-10 | HEALTH SEMANTICS: `/healthz` and `/readyz` both report model load state — 200 `ok` when the pinned model is loaded on the far side of the client, 503 `model-unavailable` with an `X-CSPRNG-Model-Reason` token when it is not. Both stay on the app's existing text/plain paths and byte-identical bodies for the ready case; no new route is added. | AC8 names both endpoints, and for this runtime "is the model loaded" is a real question the platform's always-ok probes (signal's, and this app's pre-106l) could not answer. The answer is a cached boolean plus a closed-vocabulary reason, so reporting it costs no downstream call — the expensive pattern core avoids is *probing* on the probe path, not reporting a cached state. The reason travels in a header so the ready-case body stays byte-identical to the platform contract the existing parity tests assert. | Leaving `/healthz` always-ok (rejected: fails AC8's wording, and an app that claims liveness while it can produce no vector misleads the operator). Gating only `/readyz` (rejected: same). A new JSON `/status` route (rejected: breaks platform path parity and adds surface no AC asks for). |
| 2026-10-10 | UPSTREAM TRUST BOUNDARY: the serve process's answers are validated as untrusted input — the envelope must parse, must carry data, and each datum must hold exactly 768 floats — and a violation is refused with 502 `upstream_contract_violation` rather than truncated or forwarded. `model_version` is derived as `<pin>@<EMBEDDING_MODEL_REVISION>` with `unknown` as the asserted default, and `/v1/models` must list the pinned model before the service reports ready. | A wrong-width vector would poison every future cosine comparison and a wrong model would put stored vectors in a different space, which is exactly the ADR-019 model-upgrade risk; both must fail loudly at the boundary rather than be stored. The HF commit SHA is exposed by neither the OpenAI-shaped `/v1/models` nor `/v1/embeddings` response, so the only honest runtime source available without a new dependency is an operator-supplied env var, and `unknown` is asserted so an unstamped vector is visibly unstamped instead of silently guessable. | Trusting the upstream shape (rejected: an unvalidated envelope turns an upstream bug into corrupt stored vectors). Pinning the revision from a live HF lookup (rejected: adds a dependency outside the cleared `vllm` one and a network call on the app's hot path). Defaulting the revision to a tag or empty string (rejected: a mutable tag cannot detect a re-push and an empty stamp hides the gap). |

## Acceptance criteria

- [ ] **AC1** — `vllm` is a committed dependency of `apps/ai`. Pass bar: `git show HEAD:apps/ai/pyproject.toml | rg -n '"vllm'` → exit 0, exactly one matching line. **The bar is written against HEAD state on purpose**: the tree's current `vllm>=0.10.0` line is another lane's uncommitted work, so a dirty line does not satisfy this box.
- [ ] **AC2** — `vllm` imports in the `apps/ai` virtualenv. Pass bar: `cd apps/ai && .venv/bin/python -c "import vllm; print(vllm.__version__)"` → exit 0, prints a `0.10.x` version.
- [ ] **AC3** — the pinned model occurs exactly once across `apps/ai/src/`. Pass bar: `rg -oN 'BAAI/bge-base-en-v1\.5' apps/ai/src/ | wc -l` → `1`.
- [ ] **AC4** — the app's `/v1/embeddings` route answers with the OpenAI-shaped envelope (`object`, `data`, `model`, `usage` keys) in-process. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_service.py::test_openai_envelope_shape" -q` → exit 0, `1 passed`. In-process only: `httpx.ASGITransport` with the vLLM upstream stubbed — no server and no `vllm serve` process started.
- [ ] **AC5** — each returned datum carries a 768-element float vector. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_service.py::test_vector_is_768_dim" -q` → exit 0, `1 passed`.
- [ ] **AC6** — `model_version` carries the pinned string `bge-base-en-v1.5@<hf-commit-sha>` in the response. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_service.py::test_model_version_is_pinned_with_commit_sha" -q` → exit 0, `1 passed`.
- [ ] **AC7** — the FastAPI app hosts no in-process inference engine: it is an HTTP client of the separately-launched `vllm serve` process. Pass bar: `rg -n 'from vllm|import vllm|AsyncLLMEngine|EngineArgs' apps/ai/src/ --glob '!src/gen/**'` → exit 1, zero hits.
- [ ] **AC8** — `/healthz` and `/readyz` reflect model load state. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_service.py::test_readyz_reflects_model_load_state" -q` → exit 0, `1 passed` (asserts not-ready before load, ready after). Scope note: the existing `/health`-vs-`/healthz` and `8080`-vs-`8081` mismatch between `apps/ai/src/app.py:65-75` / `apps/ai/src/config.py:33` and `infrastructure/dockerfiles/ai.Dockerfile:37` / `infrastructure/kustomize/base/ai.yaml:25,33-44` is a separate deployment defect (see Risks) and is deliberately not part of this box.
- [ ] **AC9** — the resource knobs (`max_model_len`, `max_num_seqs`, batch size, memory/worker pool sizing) form ONE env-overridable config surface with asserted defaults. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_service.py::test_resource_knob_defaults" -q` → exit 0, `1 passed`; plus `rg -c 'os\.getenv' apps/ai/src/` ≥ 1. **MEASURED 2026-10-10 (backend-dev) — the `verify` tag is replaced.** App-side p95 recorded in `## Verification`: **11.3 ms at the 32-input registration/update batch** (1.07 ms at 1 input, 3.37 ms at 8 inputs), measured in-process against the FastAPI app object with the upstream stubbed. Scope of that number, stated so it is not over-read: it is the app's own overhead (route dispatch, validation, pooled forwarding, envelope validation with the 768-dim guard, re-shaping, JSON serialisation) and it **excludes model inference**, which this lane cannot measure — house rule 5 bars launching the serve process and no weights are fetched. The CPU inference p95 of the pinned model remains unmeasured in the repo and is a named follow-up for the benchmark lane (TKT-106/TKT-251 shape, venue first). This box therefore certifies the surface, its asserted defaults and the app-side overhead; it does not certify the model's latency.
- [ ] **AC10** — the embedding path performs no database write. Pass bar: `rg -n 'INSERT INTO|UPDATE .*SET|asyncpg|psycopg|sqlalchemy|create_async_engine|\.commit\(\)|StoreEmbeddings' apps/ai/src/ --glob '!src/gen/**'` → exit 1, zero hits.
- [ ] **AC11** — the full `apps/ai` suite is green. Pass bar: `cd apps/ai && .venv/bin/python -m pytest -q` → exit 0, `0 failed`.
- [ ] **AC12** — lint is clean. Pass bar: `cd apps/ai && .venv/bin/python -m ruff check .` → exit 0, no findings.
- [ ] **AC13** — types are clean. Pass bar: `cd apps/ai && .venv/bin/python -m mypy src/` → exit 0, no errors.
- [ ] **AC14** — every reference on this ticket resolves. Pass bar: `cd docs/tickets && for p in ../adr/ADR-019-server-semantic-retrieval.md ../adr/ADR-018-discovery-search-pipeline.md ../architecture/search-pipeline.md ../architecture/tech-stacks.md ../architecture/consumer-discovery.md TKT-106-search-pipeline-implementation.md TKT-106h-search-db-schema.md TKT-106b-server-semantic-retrieval.md TKT-106j-semantic-retrieval-grpc-server.md; do test -f "$p" || { echo "MISSING $p"; exit 1; }; done; echo ALL-RESOLVE` → exit 0, prints `ALL-RESOLVE`.

## Verification

Every bar is inline on its AC (single outcome, no server started). Reference commands, all runnable without booting a service:

- `cd apps/ai && .venv/bin/python -m pytest -q` → exit 0, `0 failed` (nx equivalent: `nx run ai:test`)
- `cd apps/ai && .venv/bin/python -m ruff check .` → exit 0, clean (nx equivalent: `nx run ai:lint`)
- `cd apps/ai && .venv/bin/python -m mypy src/` → exit 0, no errors (no nx target exists for mypy)
- `node scripts/gate-doc-integrity.mjs` → exit 0
- `node scripts/gate-session-stamp-order.mjs` → exit 0
- `node scripts/gate-ticket-uniqueness.mjs` → exit 0
- **No coverage bar**: `pytest-cov` is not a declared dependency of `apps/ai` (absent from both `[project.optional-dependencies].dev` and `[tool.uv] dev-dependencies`), so no `--cov` bar is written here. Adding `pytest-cov` to the dev extra plus its lock entry is outside this file's scope and is a follow-up for the implementing lane.
- **No live-probe bar**: house rule 5 forbids starting a server, so every endpoint assertion is an in-process ASGI test; `apps/ai/tests/test_ai_server.py:88-97` is the established `httpx.ASGITransport` pattern.

### Per-AC evidence — backend-dev, 2026-10-10 (implementation slice, steps 1-3 of the Plan)

Bars run from `apps/ai` unless noted. AC1's bar is written against HEAD, so it was run **after** the commit that lands the dependency (it fails on the pre-commit tree by construction — that failure is the point of the bar).

| AC | Command (verbatim from the AC) | Result |
| -- | ------------------------------ | ------ |
| AC1 | `git show HEAD:apps/ai/pyproject.toml \| rg -n '"vllm'` | exit 0, exactly one line: `14:    "vllm>=0.10.0",` |
| AC2 | `cd apps/ai && .venv/bin/python -c "import vllm; print(vllm.__version__)"` | exit 0, prints `0.10.0` |
| AC3 | `rg -oN 'BAAI/bge-base-en-v1\.5' apps/ai/src/ \| wc -l` | `1` |
| AC4 | `.venv/bin/python -m pytest "tests/test_embedding_service.py::test_openai_envelope_shape" -q` | exit 0, `1 passed` |
| AC5 | `.venv/bin/python -m pytest "tests/test_embedding_service.py::test_vector_is_768_dim" -q` | exit 0, `1 passed` |
| AC6 | `.venv/bin/python -m pytest "tests/test_embedding_service.py::test_model_version_is_pinned_with_commit_sha" -q` | exit 0, `1 passed` |
| AC7 | `rg -n 'from vllm\|import vllm\|AsyncLLMEngine\|EngineArgs' apps/ai/src/ --glob '!src/gen/**'` | exit 1, zero hits |
| AC8 | `.venv/bin/python -m pytest "tests/test_embedding_service.py::test_readyz_reflects_model_load_state" -q` | exit 0, `1 passed` |
| AC9 | `.venv/bin/python -m pytest "tests/test_embedding_service.py::test_resource_knob_defaults" -q` and `rg -c 'os\.getenv' apps/ai/src/` | exit 0, `1 passed`; and `apps/ai/src/config.py:4` (≥ 1) |
| AC10 | `rg -n 'INSERT INTO\|UPDATE .*SET\|asyncpg\|psycopg\|sqlalchemy\|create_async_engine\|\.commit\(\)\|StoreEmbeddings' apps/ai/src/ --glob '!src/gen/**'` | exit 1, zero hits |
| AC11 | `.venv/bin/python -m pytest -q` | exit 0, `48 passed, 0 failed` |
| AC12 | `.venv/bin/python -m ruff check .` | exit 0, `All checks passed!` |
| AC13 | `.venv/bin/python -m mypy src/` | exit 0, `Success: no issues found in 8 source files` |
| AC14 | `cd docs/tickets && for p in … done; echo ALL-RESOLVE` | exit 0, prints `ALL-RESOLVE` |

**Measured p95 (AC9's tag replacement, 2026-10-10).** In-process measurement of the app's own overhead, upstream stubbed, 300 samples per batch size after a 20-request warm-up, Python 3.13.1:

| batch | p50 | p95 | p99 | max |
| ----- | --- | --- | ---- | --- |
| 1 input | 0.95 ms | **1.07 ms** | 1.53 ms | 3.53 ms |
| 8 inputs | 3.13 ms | **3.37 ms** | 3.71 ms | 4.31 ms |
| 32 inputs | 10.57 ms | **11.31 ms** | 12.27 ms | 13.67 ms |

Scope, stated so the number is not over-read: it is the app-side contribution only (route dispatch, request validation, pooled httpx forwarding, envelope validation with the 768-dim guard, re-shaping, JSON serialisation of 768 floats per datum). **It excludes model inference** — house rule 5 bars launching the serve process and no weights are fetched, so the model's CPU p95 is not measured here and stays a named follow-up. Against ADR-018 D5's per-stage budgets (~1.5-2.0 s summing to a 5 s threshold) even the 32-input registration batch adds ~11 ms.

**Dependency adoption, disclosed (AC1/AC2 provenance).** `apps/ai/pyproject.toml` (+1 line: `"vllm>=0.10.0",`) and `apps/ai/uv.lock` (4031-line diff, 157 locked packages) were **uncommitted and unattributed in the working tree** when this lane started — no commit in the log adds them and no session file records them, so they were adopted into this slice's commit rather than authored by it. Verification before adoption: `rg -n 'name = "vllm"' apps/ai/uv.lock` resolves `[[package]] name = "vllm", version = "0.10.0"` at `uv.lock:4041` with its full dependency block, and `uv lock --check` (uv 0.11.16) exits 0 with `Resolved 157 packages`, so the lock is consistent with the declaration and was **not** regenerated. License basis: `docs/architecture/license-policy.md:98,229` clears `vllm` as Apache-2.0; no dependency beyond it was added.

**What was built (files).**

- `apps/ai/src/embedding_service.py` — new. The one config surface (`EmbeddingConfig`, `EMBEDDING_*` env prefix, asserted CPU-path defaults, derived `serve_args()`), the httpx client of the serve process, the load-state model, the structured error types, and the `/v1/embeddings` router. No engine is hosted and no database is reachable.
- `apps/ai/src/app.py` — composition root: one `EmbeddingService` built from the env, mounted router, `app.state.embedding_service`, lifespan start/stop, and `/healthz` + `/readyz` reporting the load state.
- `apps/ai/src/config.py` — `Config.from_env(environ)` injection point so default assertions cannot be decided by an ambient `.env`.
- `apps/ai/tests/test_embedding_service.py` — new: the AC-named tests plus guards that keep AC3/AC7/AC10 true inside the suite.
- `apps/ai/tests/embedding_stubs.py` — new: the in-process `httpx.MockTransport` stub of the serve process (`/health`, `/v1/models`, `/v1/embeddings`, plus wrong-model / wrong-dim / malformed / error variants).
- `apps/ai/tests/test_ai_server.py` — `test_default_ports` and its siblings now read `Config.from_env({})` (the local `.env` sets `PORT=8082`, which made the old assertion read the ambient file, not the default); the health tests assert the new model-load contract.
- `apps/ai/scripts/serve-embeddings.sh` — new: starts (or `--print`s) the serve process with argv **derived from the app's own config surface**, so the pin stays in exactly one place.
- `apps/ai/env.example` — documents the `EMBEDDING_*` surface.
- `apps/ai/pyproject.toml` + `apps/ai/uv.lock` — adopted `vllm` dependency (see disclosure above).

**Test-hygiene note (AC11).** Two pre-existing test-hygiene defects were fixed inside `tests/test_ai_server.py` in the same slice, both disclosed rather than worked around: (1) `test_default_ports` read the ambient `apps/ai/.env` (`PORT=8082`) — the test was repaired, never the `.env`; (2) the deprecated session-scoped `event_loop` fixture (`tests/test_ai_server.py:34-39`) leaked an open loop into the second test module and produced an `unclosed event loop` warning once this slice added one — removing that fixture removed both its DeprecationWarning and the leak, and the suite went from `1 failed, 15 passed` to `48 passed, 0 failed, 0 warnings`.

**Not touched, per the brief.** `infrastructure/` (the `/health`-vs-`/healthz` and `8080`-vs-`8081` mismatch is TKT-254's scope), `apps/ai/.env`, the TKT-106 parent, sibling tickets, and the parallel docs lane's files.

**Named follow-up for the ingest writer (TKT-253 / parent TKT-106).** The boundary contract this slice delivers is `(vector, model_version)` per datum: `POST /v1/embeddings` on the app returns `data[].embedding` (768 floats) and `data[].model_version` (`bge-base-en-v1.5@<sha>`, `unknown` until the deployment sets `EMBEDDING_MODEL_REVISION`). The writer must persist the stamp verbatim alongside the vector, must treat a change in `model_version` as invalidating every stored vector for that provider (ADR-019's model-upgrade risk), and must be able to cope with `@unknown` — this lane deliberately stamps the gap rather than guessing a revision. No RPC and no `provider_embeddings` writer exist in the tree; both are the parent's handoff.

## Risks / open questions

- **Model selection is settled, not deferred.** [ADR-019 D1](../adr/ADR-019-server-semantic-retrieval.md) (accepted) pins `BAAI/bge-base-en-v1.5` and resolves the deferral this ticket previously carried as "deferred to ADR (TKT-105 deferred #1)". That older line was stale and is superseded by the 2026-10-10 decision row.
- **Deferral provenance corrected.** The "vLLM not met" finding did not come from a backend-lead subagent for TKT-106b. TKT-106b's AC1 was waived to this ticket by the user, recorded in TKT-106b's own close record at `7d0b6eb4`. The "zero references" claim is scoped to `apps/ai/` at HEAD.
- **Dirty-tree vllm dependency hazard.** The working tree carries an uncommitted `vllm>=0.10.0` line in `apps/ai/pyproject.toml` (plus its `uv.lock` delta) owned by another lane, and the local `.venv` already has vllm 0.10.0 importable — so a naive local run passes against a declaration that is not at HEAD. The implementer lands the dependency, its lock delta, and its code atomically in one commit; a slice whose only vLLM claim is a dirty line is not landed.
- **CPU latency figures are `verify`-tagged.** No CPU inference measurement exists in the repo, so the AC9 default numbers are asserted-as-configured rather than measured. The implementing lane records the first measured p95 at registration/update batch sizes.
- **Health-probe mismatch is a separate defect, out of this ticket's ACs.** The app serves `/healthz` and `/readyz` on the config default port 8081 (`apps/ai/src/app.py:65-75`, `apps/ai/src/config.py:33`), while `infrastructure/dockerfiles/ai.Dockerfile:37` and `infrastructure/kustomize/base/ai.yaml:25,33-44` probe `GET /health` on port 8080. Reconciling that deployment wiring is its own ticket; this slice only reports load state on the paths the app already serves.
- **Workspace is dirty with other slices' work; stage only owned files.**

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | backend-dev | Implementation | pending — not started at promotion |
| — | backend-testing | QA gate: `cd apps/ai && .venv/bin/python -m pytest -q` | pending |
| — | backend-qa | Static gate: `cd apps/ai && .venv/bin/python -m ruff check .` and `... -m mypy src/` | pending |
| — | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | pending |
| — | backend-lead | Close verdict + commits: `<full SHA> <subject>` | pending |
