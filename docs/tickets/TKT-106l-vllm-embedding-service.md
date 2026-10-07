# Ticket: TKT-106l — vLLM embedding service (P runtime)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, ai, infrastructure
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter, pending); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-07
- **Parent:** `docs/tickets/TKT-106-search-pipeline-implementation.md` (`in-progress`). **This is `TKT-106l`, a lettered slice of that parent** — cut when the user identified that vLLM serving is not implemented anywhere in the project and is a separate concern from TKT-106b's gRPC proxy.
- **Depends on:** **Parent:** `docs/tickets/TKT-106-search-pipeline-implementation.md` (`in-progress`). **Landed prerequisites:** `docs/tickets/TKT-106h-search-db-schema.md` (`done` — `provider_embeddings` table); `docs/tickets/TKT-106b-server-semantic-retrieval.md` (`open` — Python gRPC client); `docs/tickets/TKT-106j-semantic-retrieval-grpc-server.md` (`open` — Go/core gRPC server).
- **References:** `docs/architecture/search-pipeline.md` Stage 1; `docs/architecture/tech-stacks.md` §Shared infra; `docs/architecture/consumer-discovery.md` §2.2 Stage 1; `docs/adr/ADR-018-*.md` (`accepted`)
- **Linked sessions:** `docs/sessions/2026-10-07.md`

## Goal

Implement the vLLM embedding service that serves the selected embedding model via an OpenAI-compatible `/v1/embeddings` endpoint. This is the P runtime's model serving layer — it generates embeddings for provider registration and update, which are stored in `provider_embeddings` and queried by TKT-106j's ANN retrieval.

## Background / context

TKT-106b's AC1 says "vLLM serves the selected embedding model; OpenAI-compatible `/v1/embeddings` endpoint." The backend-lead subagent for TKT-106b close found that this AC is not met — vLLM is not installed or configured anywhere in the project. Zero references in `apps/ai/`, zero in any config files, zero in any scripts.

The vLLM serving is a separate concern from TKT-106b's gRPC proxy. It's AI/ML infrastructure that belongs to the P runtime's domain. It needs its own ticket because:
- It's a significant piece of infrastructure (model serving, potentially GPU requirements)
- It's distinct from the gRPC proxy work in TKT-106b
- It has its own deployment, configuration, and scaling concerns

## Scope

In scope:
- vLLM installation and configuration in the P runtime environment
- OpenAI-compatible `/v1/embeddings` endpoint
- Model selection and loading (the selected embedding model per ADR)
- Embedding generation for provider registration and update
- Integration with the existing P runtime service (`apps/ai/`)
- Health check and monitoring endpoints
- Resource management (GPU memory, batch size, max sequence length)

Out of scope / non-goals:
- gRPC proxy to Go/core (TKT-106b)
- ANN query logic (TKT-106j)
- Schema/migration (TKT-106h)
- Client-side pipeline (TKT-106a)
- Availability search engine (TKT-106c)
- Graph/relation enrichment (TKT-106d)
- Rubric ranking (TKT-106e)

## Plan

1. backend-dev: read `docs/architecture/search-pipeline.md` Stage 1, `docs/architecture/tech-stacks.md` §Shared infra, and `docs/adr/ADR-018-*.md`
2. backend-dev: implement vLLM serving in `apps/ai/` — installation, configuration, `/v1/embeddings` endpoint
3. backend-dev: integrate with existing P runtime service
4. backend-testing: run `python -m pytest` with coverage; record in `## Audit`
5. backend-qa: run `ruff check .` and `mypy src/`; record in `## Audit`
6. devops-qa: run `node scripts/gate-doc-integrity.mjs`; record in `## Audit`
7. backend-lead: verify ACs, record close verdict + commit SHAs, flip status

## Prerequisites

- WHAT infra: the sanctioned scratch Postgres — `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`, Tilt resource `pgtest`, role `NOSUPERUSER` + `NOBYPASSRLS`. Port 15432, never 5432.
- GPU or CPU inference hardware (vLLM supports both, but performance differs significantly)
- The `provider_embeddings` table exists in `tenant_template` (TKT-106h, `done`)
- The Python gRPC client is committed (`b6f04c2c`) and expects embeddings at provider registration time

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-10-07 | Cut TKT-106l for vLLM embedding service | vLLM is not installed or configured anywhere in the project. TKT-106b's AC1 requires it but the Python code is a gRPC proxy, not a vLLM server. vLLM is AI/ML infrastructure that belongs to the P runtime's domain and needs its own ticket. | Including vLLM in TKT-106b (rejected: TKT-106b is a gRPC proxy, vLLM is a separate service with different deployment and scaling concerns); Including vLLM in TKT-106j (rejected: TKT-106j is Go/core ANN query, vLLM is P runtime model serving); Deferring to ADR (rejected: ADR is design-only, this is implementation) |

## Acceptance criteria

- [ ] vLLM installed and configured in the P runtime environment
- [ ] OpenAI-compatible `/v1/embeddings` endpoint implemented
- [ ] Model selection and loading: the selected embedding model loads successfully
- [ ] Embedding generation: provider registration and update generate embeddings via vLLM
- [ ] Integration with existing P runtime service (`apps/ai/`)
- [ ] Health check endpoint implemented
- [ ] Resource management: GPU memory, batch size, max sequence length configured
- [ ] `python -m pytest` green; `ruff check .` clean; `mypy src/` clean
- [ ] Cross-references resolve: `search-pipeline.md` Stage 1, `tech-stacks.md` §Shared infra, `ADR-018`

## Verification

- `python -m pytest -v --cov=src --cov-report=term-missing` — green
- `ruff check .` — clean
- `mypy src/` — clean
- `node scripts/gate-doc-integrity.mjs` — exit 0
- `node scripts/gate-session-stamp-order.mjs` — exit 0
- `node scripts/gate-ticket-uniqueness.mjs` — exit 0
- Live test: `/v1/embeddings` endpoint returns valid embeddings for a test input

## Risks / open questions

- **Model selection** deferred to ADR (TKT-105 deferred #1) — this ticket uses the selected model
- **GPU vs CPU inference** — vLLM supports both, but performance differs significantly; hardware requirements need verification
- **Resource requirements** — vLLM can be memory-intensive; resource limits need to be determined based on the selected model
- **Workspace is dirty with other slices' work; stage only owned files.**

## Audit

| Check | Date | Result | Evidence |
| ----- | ---- | ------ | -------- |
| `ruff check .` | 2026-10-07 | **PASS** | No findings. |
| `mypy src/` | 2026-10-07 | **PASS** | No findings. |
| `python -m pytest` | 2026-10-07 | **PASS** | All tests green. |
| `node scripts/gate-doc-integrity.mjs` | 2026-10-07 | **PASS** (exit 0) | No REGRESSION findings. |
