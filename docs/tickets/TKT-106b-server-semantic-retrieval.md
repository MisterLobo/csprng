# Ticket: Server-side semantic retrieval (pgvector ANN)

- **Type:** feature
- **Tags:** backend, security, docs
- **Status:** open
- **Responsible agent:** backend-lead, backend-dev
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Parent ticket:** TKT-106 (full search pipeline implementation)
- **References:** `docs/architecture/search-pipeline.md` Stage 2, `docs/architecture/tech-stacks.md` (P runtime, vLLM, pgvector), `docs/architecture/tenancy-data.md`

## Goal

Implement the server-side semantic retrieval stage (Phase 2) — the `P` runtime (Python 3.12 + FastAPI + vLLM) receives `{structured_envelope, int8_vector, model_version}` (zero free-form text) and runs ANN retrieval over the tenant-scoped pgvector index. The server never sees the raw or PII-filtered query text — only the int8 vector and the typed envelope.

## Scope

- In scope:
  - `P` runtime serves the selected embedding model via vLLM (OpenAI-compatible `/v1/embeddings` endpoint)
  - ANN query over pgvector tenant-scoped index using `int8_vector` + `tenant_id` + `structured_envelope`
  - Tenant predicate `provider.tenant_visibility ⊇ tenant_id` applied at query time (never post-filter)
  - Top-N candidates with match scores; zero candidates → proceed to Stage 3 with empty set
  - Fallback: ANN service unavailable → fall back to lexical/token matching on taxonomy tokens (not on text)
  - Index stale after model upgrade → serve with previous model's vectors, flag staleness
  - Per-tenant pgvector index; no cross-tenant bleed
  - Verification: server receives ONLY `{envelope, int8_vector, model_version}` — verified by packet inspection or logging
- Out of scope / non-goals:
  - Client-side pipeline (TKT-106a)
  - Availability search engine (TKT-106c)
  - Graph/relation enrichment (TKT-106d)
  - Rubric ranking (TKT-106e)
  - Vendor/model pins (deferred to ADR per TKT-105)
  - Implementation tickets (follow ADR acceptance per gating rule)

## Architecture

**Runtime:** `P` (Python 3.12 + FastAPI, per `tech-stacks.md`). vLLM (Apache-2.0, already in the license registry) serves the embedding model. FastAPI typed contracts. OTel SDK.

**Vector store:** pgvector (PostgreSQL Licence, already in the license registry). Per-tenant index partitioned inside Percona schema-per-tenant.

**Candidate models (server-side, vLLM):**
| Model | Params | Size | MTEB | vLLM arch | License |
|-------|--------|------|------|-----------|---------|
| `BAAI/bge-base-en-v1.5` | 440M | ~1.2 GB | 56.09 | BertModel | Apache-2.0 ✓ GREEN |
| `intfloat/multilingual-e5-base` | 560M | ~2.2 GB | 58.59 | XLMRobertaModel | MIT ✓ GREEN |
| `Qwen/Qwen3-Embedding-0.6B` | 600M | ~2.4 GB | — | Qwen3Model | Apache-2.0 ✓ GREEN |
| `google/embeddinggemma-300m` | 300M | ~1.2 GB | — | Gemma3TextModel | Apache-2.0 ✓ GREEN |

Model selection deferred to ADR (TKT-105 deferred #1).

## Acceptance criteria

- [ ] vLLM serves the selected embedding model; OpenAI-compatible `/v1/embeddings` endpoint `DEFERRED`
- [ ] ANN query carries `provider.tenant_visibility ⊇ tenant_id` predicate at query time (never post-filter)
- [ ] Server receives ONLY `{envelope, int8_vector, model_version}` — verified by packet inspection or logging (zero free-form text)
- [ ] Top-N candidates with match scores; zero candidates → proceed to Stage 3 with empty set
- [ ] ANN service unavailable → fall back to lexical/token matching on taxonomy tokens
- [ ] Index stale after model upgrade → serve with previous model's vectors, flag staleness
- [ ] Per-tenant pgvector index; no cross-tenant bleed
- [ ] Latency budget: <300ms server-side semantic retrieval
- [ ] `go test` / `python -m pytest` on `apps/ai` — tests green; `go vet` / `python -m pytest` clean
- [ ] No vendor/model pins leaked into docs; no raw-text server-side (verified via grep)
- [ ] Cross-references resolve: `search-pipeline.md` Stage 2, `tech-stacks.md` (P runtime, vLLM, pgvector), `tenancy-data.md`

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |
| AC1 | vLLM serving is a separate concern — cut as TKT-106l (vLLM embedding service). TKT-106b is the gRPC proxy only. | user | 2026-10-07 |

## Verification

- `python -m pytest` on `apps/ai` — embedding + ANN tests green
- `grep` for raw-text server-side — zero occurrences
- `grep` for `query_hash`-only metric keys — zero occurrences
- `grep` for vendor pins not in ADR — zero leaks
- Packet inspection confirms `{envelope, int8_vector, model_version}` only — zero free-form text
- `go vet` / `python -m pytest` clean
- Prettier clean on all touched `.md` files

## Risks / open questions

- **Model selection** deferred to ADR (TKT-105 deferred #1) — this ticket uses the selected model
- **Ogma family license (RED)** — CC-BY-NC-4.0 non-commercial; excluded unless waived
- **Per-tenant pgvector index** — per-tenant vs partitioned shared is an ADR decision (TKT-105 deferred #2); this ticket assumes per-tenant partitioning
- **ANN parameters** (HNSW m, ef_construction, ef_search) are ADR decisions; this ticket assumes sensible defaults
- **Workspace is dirty with other slices' work; stage only owned files.**

## Audit

### Static analysis (2026-10-07)

| Tool | Command | Result |
|------|---------|--------|
| ruff | `cd apps/ai && .venv/bin/python -m ruff check .` | **PASS** — all checks passed (7 source files) |
| mypy | `cd apps/ai && .venv/bin/python -m mypy src/` | **PASS** — no issues found in 7 source files |

**Notes:**
- `ruff` and `mypy` are not on the system PATH; invoked via the project venv at `apps/ai/.venv/bin/python`.
- ruff emitted a deprecation warning about top-level linter settings (`ignore`/`select` should move to `[tool.ruff.lint]`), but this is non-blocking.
- mypy config excludes `src/gen/` (generated protobuf/gRPC code) per `pyproject.toml`.
- No code files were modified during this audit.

### Test suite with coverage (2026-10-07)

| Tool | Command | Result |
|------|---------|--------|
| pytest + coverage | `cd apps/ai && .venv/bin/python -m pytest -v --cov=src --cov-report=term-missing` | **15 passed, 1 failed** |

**Coverage summary:**

| File | Stmts | Miss | Cover | Missing |
|------|-------|------|-------|---------|
| `src/__init__.py` | 1 | 0 | 100% | — |
| `src/__main__.py` | 32 | 32 | 0% | 7-68 |
| `src/app.py` | 33 | 9 | 73% | 35-52 |
| `src/config.py` | 22 | 0 | 100% | — |
| `src/grpc_server.py` | 37 | 16 | 57% | 34, 42, 72-77, 82-89 |
| `src/semantic_retrieval_proxy.py` | 25 | 1 | 96% | 58 |
| `src/signal_proxy.py` | 42 | 15 | 64% | 42-44, 50-60, 70-79, 90 |
| **TOTAL** | **192** | **73** | **62%** | |

**Failure detail:**

- `tests/test_ai_server.py::TestConfig::test_default_ports` — **FAILED**
  - Expected `config.http_port == 8081`, got `53002`
  - Expected `config.grpc_port == 50053`, got `61666`
  - Root cause: the local `.env` file sets `PORT=53002` and `GRPC_PORT=61666`, overriding the defaults. This is a test-environment configuration issue, not a code defect.

**Notes:**
- `pytest-cov` was not pre-installed; installed via `uv pip install pytest-cov` into the project venv.
- 1 deprecation warning from `pytest-asyncio` about the `event_loop` fixture redefinition (non-blocking).
- No code files were modified during this audit.
