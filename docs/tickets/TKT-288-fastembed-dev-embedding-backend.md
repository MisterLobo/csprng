<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-288 — fastembed as a dev-only embedding backend for the Python AI service

- **Type:** feature
- **Priority:** P5
- **Tags:** dx, backend
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-21
- **Linked sessions:** `docs/sessions/2026-10-21.md`

## Goal

A developer running the Python AI service (`apps/ai`) locally can select **fastembed** (ONNX
Runtime, in-process) as the embedding engine by exporting one environment variable, instead of
launching and waiting on a separate `vllm serve` process — while the production serving shape
remains exactly what it is today: an HTTP client of a separately-launched vLLM serve process.

## Background / context

`apps/ai` is an HTTP *client* of an embedding engine it does not host. The engine is a
separately-launched `vllm serve` process holding the pinned weights; the app forwards
`POST {EMBEDDING_BASE_URL}/v1/embeddings` and re-shapes the answer
([`apps/ai/src/embedding_service.py`](../apps/ai/src/embedding_service.py) module docstring;
[ADR-019 §D1](../adr/ADR-019-server-semantic-retrieval.md#d1--embedding-model-selection-server-side-resolves-tkt-105-deferred-1);
[TKT-106l](../tickets/TKT-106l-vllm-embedding-service.md) Decision log 2026-10-10,
"SERVING SHAPE"). The model is pinned to `BAAI/bge-base-en-v1.5` at 768 dimensions
([ADR-019 §D1](../adr/ADR-019-server-semantic-retrieval.md#d1--embedding-model-selection-server-side-resolves-tkt-105-deferred-1)).

That shape is right for production and expensive in development. `vllm` drags in a PyTorch
runtime tree, the pinned weights are ~1.2 GB, and the serve process must be started and warmed
before the app is useful. In dev, where there is no GPU anywhere in this tree (the CPU posture
settled in the `embedding_service.py` docstring), that startup cost buys nothing.

**fastembed** (https://github.com/qdrant/fastembed) is an Apache-2.0 ONNX-Runtime embedding
library. Verified against the pinned model:

- it registers `BAAI/bge-base-en-v1.5` at **exactly 768 dimensions**
  (`fastembed/text/onnx_embedding.py`, `dim=768`) — dimension parity with the pin holds;
- it applies **CLS pooling + L2 normalisation**, the same pipeline the HF sentence-transformers
  `1_Pooling`/`2_Normalize` modules specify and the same one vLLM's
  `get_pooling_config()` derives — no pooling divergence;
- it has **no server mode**: no `[project.scripts]`, no `entry_points.txt`, no HTTP code
  anywhere in the package. It is an in-process library, so adopting it means the engine moves
  *into* the Python process;
- its `BAAI/bge-base-en-v1.5` entry resolves to a **different Hugging Face repo**
  (`Qdrant/bge-base-en-v1.5-onnx-Q`) and an **fp16 ONNX export** of the same model — not the
  fp32 BAAI weights vLLM serves. Same model, same dimensionality, same pooling; a different
  numeric artifact, and therefore a different vector space at the ~1e-3 level.

The user asked for exactly this: *"allow py service to use fastembed for faster embedding in
dev"*. The dev-only framing is load-bearing — it is what keeps the accepted production
serving shape untouched.

## Scope

- In scope:
  - A **second embedding backend** for `apps/ai` that runs the pinned model in-process through
    fastembed, selected by one environment variable, with the vLLM HTTP-client path left
    byte-identical and still the default.
  - The **seam** that lets one route, one gRPC servicer and one composition root serve either
    backend.
  - The **dependency and lockfile** changes that make fastembed installable in this project
    without breaking the vLLM path.
  - The **license-registry rows** the license-first rule requires before adopting the library.
  - The **documentation** of the knob (`apps/ai/env.example`, `apps/ai/scripts/dev.sh` usage,
    and a dev-only note in [`docs/architecture/tech-stacks.md`](../architecture/tech-stacks.md)).
- Out of scope / non-goals:
  - **Changing the production serving shape.** `EMBEDDING_BACKEND` defaults to `vllm`; the
    vLLM path keeps its own config surface, its own `serve_args()`, and its own upstream
    contract. No production manifest, Dockerfile or deployment changes.
  - **Changing the model pin.** Still `BAAI/bge-base-en-v1.5`, still 768 dimensions. The
    384-dimension fastembed models (`bge-small-en-v1.5`, `all-MiniLM-L6-v2`) are out of scope —
    they are not dimension-compatible with the stored `vector(768)` column.
  - **Re-embedding existing data.** No migration, no re-index, no backfill. The
    `model_version` stamp is what keeps the two spaces apart (see Implementation details).
  - **Replacing vLLM.** vLLM stays the production engine and stays in the lockfile.
  - **Writing an OpenAI-compatible fastembed server.** fastembed has no serve mode and this
    ticket does not invent one (see Decision log 2026-10-21, "IN-PROCESS, NOT A SERVER").
  - **Anything in `apps/core`, `apps/gateway` or `apps/web`.** The Go side is untouched; it
    already reads `model_version` off the envelope and is the wrong place to change the
    embedding engine.

### Scope boundary — interfaces this ticket consumes

| Interface | Owning half | This ticket's half |
| --- | --- | --- |
| `EmbeddingService` (vLLM HTTP client), `EmbeddingConfig`, `EmbeddingResponse`, `ModelLoadState`, `ModelNotReadyError`, `UpstreamContractError` | TKT-106l (`apps/ai/src/embedding_service.py`) | **Consumes** them read-only. This ticket adds a sibling backend and a shared abstract base class; it does **not** change the vLLM client's behaviour, its env surface, its error codes, or its `serve_args()`. |
| `/v1/embeddings` route, `service_from()` | TKT-106l | **Consumes** the route; widens `service_from()`'s type check from the concrete `EmbeddingService` to the shared base class so either backend resolves. The route's request validation, status codes and error envelope are unchanged. |
| gRPC `csprng.search.v1.EmbeddingService/EmbedQuery` servicer | TKT-106z (`apps/ai/src/embedding_servicer.py`) | **Consumes** the servicer; widens its constructor's annotation from `EmbeddingService` to the shared base class. Its error→status mapping, its auth interceptor and its deadline behaviour are unchanged. |
| The `model_version` stamp and the staleness flagging it keys | TKT-106n (`apps/core/internal/server/provider_embeddings_writer.go`) | **Consumes** the stamp semantics. This ticket emits a *different* stamp for the fastembed space; it does **not** change the writer, the column, or the flagging query. |
| The model pin and its dimensionality | ADR-019 §D1 | **Consumes** the pin verbatim (`EMBEDDING_MODEL_ID`), reusing the same constant — the pin must not be re-declared. |

## Implementation details

The implementer builds the following. Every item is fixed by this ticket; a detail not fixed
here is free to drift.

### 1. The shared seam — `apps/ai/src/embedding_service.py`

Add an abstract base class **in `embedding_service.py`** (not a new module — it references
`EmbeddingConfig`, `EmbeddingResponse` and `ModelLoadState`, which live there):

```python
class EmbeddingBackend(abc.ABC):
    """The seam both embedding backends satisfy (TKT-288)."""

    @property
    @abc.abstractmethod
    def config(self) -> EmbeddingConfig: ...

    @property
    @abc.abstractmethod
    def model_version(self) -> str: ...

    @property
    @abc.abstractmethod
    def is_ready(self) -> bool: ...

    @abc.abstractmethod
    def load_state(self) -> ModelLoadState: ...

    @abc.abstractmethod
    async def start(self) -> ModelLoadState: ...

    @abc.abstractmethod
    async def stop(self) -> None: ...

    @abc.abstractmethod
    async def embed(self, inputs: Sequence[str]) -> EmbeddingResponse: ...
```

`EmbeddingService` becomes `class EmbeddingService(EmbeddingBackend):` — **no other change to
that class**. It already implements all seven members.

Also in `embedding_service.py`:

- `service_from(request)` changes its type check from `isinstance(candidate, EmbeddingService)`
  to `isinstance(candidate, EmbeddingBackend)`. Nothing else in that function changes.
- A new closed-vocabulary load-state reason is added for the case where the fastembed engine
  cannot be constructed: `_REASON_ENGINE_UNAVAILABLE: Final[str] = "engine-unavailable"`.
- The module docstring's "This module holds NO inference engine" sentence is amended to state
  the production rule and the dev-only exception, and to name the new module. The amendment
  must say that the vLLM path (the default) still holds no engine, and that the fastembed
  backend is a dev-only, explicitly-selected alternative.

### 2. The backend knob — `EmbeddingConfig`

`EmbeddingConfig` gains one field and four fastembed-specific fields. All read from the
`EMBEDDING_` prefix (the docstring's single-surface rule).

| Field | Type | Default | Env var | Repair rule |
| --- | --- | --- | --- | --- |
| `backend` | `Literal["vllm", "fastembed"]` | `"vllm"` | `EMBEDDING_BACKEND` | An unrecognised value falls back to `"vllm"` with a `logger.warning`, matching the repo's `_str_env` repair pattern. The value is case-insensitive and trimmed. |
| `fastembed_threads` | `int \| None` | `None` | `EMBEDDING_FASTEMBED_THREADS` | `None` means "let ONNX Runtime decide". A supplied value below 1 is repaired to `None` with a warning. |
| `fastembed_batch_size` | `int` | `256` | `EMBEDDING_FASTEMBED_BATCH_SIZE` | fastembed's own default. Below 1 is repaired to `256` with a warning. |
| `fastembed_cache_dir` | `str \| None` | `None` | `EMBEDDING_FASTEMBED_CACHE_DIR` | `None` means fastembed's own default (`$FASTEMBED_CACHE_PATH`, else the platform temp dir). A blank value is treated as unset. |
| `fastembed_local_files_only` | `bool` | `False` | `EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY` | Parsed with the same repair-and-warn pattern; an unrecognised value is `False`. |

`serve_args()`, `model_name`, `model_version`, `serve_port` and the vLLM client's other
behaviour are **unchanged**.

### 3. The fastembed backend — `apps/ai/src/embedding_fastembed.py` (new module)

```python
class FastEmbedService(EmbeddingBackend):
    def __init__(
        self,
        config: EmbeddingConfig | None = None,
        *,
        model: Any | None = None,
    ) -> None: ...
```

- `model` is the **test injection seam**, the counterpart of `EmbeddingService`'s `transport`
  seam. When it is supplied, `start()` uses it as-is and never imports fastembed. When it is
  not, `start()` imports fastembed lazily.
- **fastembed is imported lazily, inside `start()`** — never at module import time. This is
  what keeps the production image (installed with `uv sync --frozen --no-dev`, which does not
  carry fastembed) working, and it keeps `apps/ai/src/app.py` importable without fastembed.
- `start()` constructs:
  `TextEmbedding(model_name=EMBEDDING_MODEL_ID, threads=config.fastembed_threads, cache_dir=config.fastembed_cache_dir, local_files_only=config.fastembed_local_files_only)`.
  `EMBEDDING_MODEL_ID` is **imported from `embedding_service.py`** — the pin is not
  re-declared here.
  - `ImportError` (fastembed not installed) → load state `ready=False`,
    `reason="engine-unavailable"`, and a `logger.warning`. The app still boots; `/readyz`
    reports the reason.
  - Any other exception raised while constructing the engine → `ready=False`,
    `reason="config-error"`, `logger.warning`. The exception is **not** propagated to the
    caller — an operator sees a reason string, never a traceback.
- `refresh()` is **local**, not an HTTP probe: `ready` iff the engine object exists, else
  `reason="not-probed"`.
- `stop()` drops the engine reference and sets `reason="service-stopped"`.
- `model_version` is `f"{config.model_name}@fastembed/{FASTEMBED_ARTIFACT_REPO}"` where
  `FASTEMBED_ARTIFACT_REPO` is the module constant `"Qdrant/bge-base-en-v1.5-onnx-Q"`.
  The rendered stamp is `bge-base-en-v1.5@fastembed/Qdrant/bge-base-en-v1.5-onnx-Q`.
  It is **guaranteed distinct** from the vLLM stamp (`bge-base-en-v1.5@<revision>`) because it
  contains a `/`, which a revision cannot.
  The constant string `Qdrant/bge-base-en-v1.5-onnx-Q` must **not** contain the substring
  `BAAI/bge-base-en-v1.5` — the pin-occurrence guard (AC9) depends on that.
- `embed(inputs)`:
  1. If not ready → raise `ModelNotReadyError(f"embedding model is not loaded ({self._reason})")`.
  2. Call the engine **off the event loop**: `await asyncio.to_thread(self._embed_blocking, list(inputs))`.
     `TextEmbedding.embed()` is synchronous and blocking; ONNX Runtime releases the GIL during
     compute, so a worker thread keeps the event loop responsive.
  3. `_embed_blocking` calls `list(self._model.embed(inputs, batch_size=self._config.fastembed_batch_size))`
     — **`embed()`, never `query_embed()` or `passage_embed()`**, so that **no prefix is added**
     to the text. fastembed's own documentation recommends a `"query:"` prefix for retrieval
     and its `query_embed`/`passage_embed` helpers exist, but the vLLM path sends raw text
     (`embedding_service.py:550-556`) and adding a prefix would silently change the vector
     distribution. The bge instruction (`"Represent this sentence for searching relevant
     passages: "`) is likewise never added.
  4. Each returned vector must have exactly `EMBEDDING_VECTOR_DIM` (768) components; a vector
     of any other width raises `UpstreamContractError` — the same class, code and status the
     vLLM path raises for a wrong-width datum, so the gRPC servicer needs no new branch.
  5. The response is the same `EmbeddingResponse` envelope the vLLM path returns, with one
     `EmbeddingDatum` per input, in input order, each stamped with this backend's
     `model_version`. `usage.prompt_tokens` / `usage.total_tokens` come from the engine's
     `token_count(inputs)` when the engine exposes it, and are `0` when it does not.

### 4. The composition root — `apps/ai/src/app.py`

The module-scope composition becomes backend-dependent:

```python
embedding_config = EmbeddingConfig.from_env()
if embedding_config.backend == "fastembed":
    from .embedding_fastembed import FastEmbedService

    embedding_service: EmbeddingBackend = FastEmbedService(embedding_config)
else:
    embedding_service = EmbeddingService(embedding_config)
```

The `FastEmbedService` import stays at module scope (the module is import-light: it imports
fastembed only inside `start()`), so the composition root stays a single module-scope object as
TKT-106z F13 requires. `app.state.embedding_service` is set exactly as today.

### 5. The gRPC servicer — `apps/ai/src/embedding_servicer.py`

`EmbeddingServicer.__init__`'s first parameter is re-annotated from `EmbeddingService` to
`EmbeddingBackend`. **No other change** — the four `except` clauses, the auth interceptor, the
deadline behaviour and the response shape are untouched.

### 6. Dependencies — `apps/ai/pyproject.toml` and `apps/ai/uv.lock`

- `fastembed>=0.9.0,<0.10.0` is added to **both** `[project.optional-dependencies].dev` and
  `[tool.uv] dev-dependencies` — the two blocks that already carry an identical set.
  It is **not** added to `[project] dependencies`, so the production image
  (`uv sync --frozen --no-dev`, `infrastructure/dockerfiles/ai.Dockerfile:10`) does not carry
  ONNX Runtime.
- `requires-python` changes from `">=3.12"` to `">=3.12,<3.14"`. **Reason (verified by
  resolution, not by inference):** fastembed's Python-3.14 marker requires `numpy>=2.3.0`,
  while this project's `pydantic>=2.10.0,<2.11.0` pin forces `vllm<=0.11.0`, which requires
  `numba==0.61.2`, which requires `numpy<2.3`. The two constraints are mutually exclusive on
  Python 3.14. The Dockerfile builds on `python:3.12-slim`
  (`infrastructure/dockerfiles/ai.Dockerfile:2`) and the local venv is Python 3.13.1, so the
  narrowed range covers every interpreter this project actually uses.
- `apps/ai/uv.lock` is regenerated. The **expected** resolution delta, verified by running
  `uv lock` against a copy of the current `pyproject.toml` + `uv.lock`:

  | Package | Before | After |
  | --- | --- | --- |
  | `fastembed` | absent | `0.9.0` |
  | `onnxruntime` | absent | `1.31.0` |
  | `huggingface-hub` | `2.2.0` | `1.33.0` |
  | `vllm` | `0.10.0` | `0.10.0` (unchanged) |
  | `transformers` | `5.19.0` | `5.19.0` (unchanged) |
  | `tokenizers` | `0.23.3` | `0.23.3` (unchanged) |
  | `numpy` | `2.2.6` | `2.2.6` (unchanged) |
  | `pydantic` | `2.10.6` | `2.10.6` (unchanged) |

  The `huggingface-hub` downgrade is required by fastembed's own pin
  (`huggingface-hub>=0.20,<2.0`) and is accepted by both `vllm` and `transformers` — uv's
  resolver confirms the resolution is satisfiable. If the regenerated lock moves any of the
  "unchanged" rows above, **stop and report it** rather than accepting it: that is a
  different resolution than the one this ticket reasoned about.

### 7. The stub — `apps/ai/tests/fastembed_stubs.py` (new)

A fake engine object implementing the surface `FastEmbedService` uses: `embed(documents,
batch_size=...)` returning an iterable of 768-component float sequences, and optionally
`token_count(documents)`. It records the texts it was given so the "no prefix" property can be
asserted. It loads **no weights, opens no socket and starts no process** — the same
constraint `apps/ai/tests/embedding_stubs.py` states for the vLLM stub.

### 8. Documentation

- `apps/ai/env.example` gains `EMBEDDING_BACKEND` (with the two accepted values and the
  `vllm` default), the four `EMBEDDING_FASTEMBED_*` knobs, and a comment marking the fastembed
  backend **development-only**.
- `apps/ai/scripts/dev.sh`'s usage text lists `EMBEDDING_BACKEND` and the four
  `EMBEDDING_FASTEMBED_*` variables in its existing `Env` block. The script's behaviour is
  otherwise unchanged.
- [`docs/architecture/license-policy.md`](../architecture/license-policy.md) gains cleared
  registry rows for **fastembed** (Apache-2.0), **onnxruntime** (MIT), **tokenizers**
  (Apache-2.0), **huggingface-hub** (Apache-2.0) and **numpy** (BSD-3-Clause) — the license-first
  rule requires a registry row before an adoption. Each row names the version resolved in
  `apps/ai/uv.lock`, the upstream repo, and the tier.
- [`docs/architecture/tech-stacks.md`](../architecture/tech-stacks.md) §P gains one line
  recording the dev-only alternative backend, so the next reader of "serving self-hosted
  inference (vLLM)" learns that a development-only fastembed path exists.

### 9. What this ticket does NOT do to the vLLM path

Stated so the reviewer can check it: no change to `EmbeddingService.embed()`,
`EmbeddingService.refresh()`, the `_probe_health` / `_probe_models` probes, the upstream
envelope models, the error classes, `serve_args()`, the `/v1/embeddings` handler's validation,
or the `apps/ai/tests/embedding_stubs.py` stub.

## Prerequisites

None for the close bar. Every acceptance criterion below is met with a **stubbed** engine: no
weights are downloaded, no network call is made, no server is started (house rule 5).

For **manual** dev use, the first run of the fastembed backend downloads the ONNX artifact
(~208 MB) from the Hugging Face Hub into fastembed's cache directory
(`$FASTEMBED_CACHE_PATH`, else the platform temp dir) unless
`EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY=1` is set against a pre-warmed cache. If the Hub is
unreachable, the backend reports `engine-unavailable` on `/readyz` and the app keeps serving —
it never crashes and never raises past the health surface. That is the stop line: record the
unreachable path, do not improvise another venue or another model.

## Plan

1. Cut the ticket with the full decision log (supervisor, this file).
2. Promotion pre-flight: the two read-only review lanes of
   `.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md` §1, until
   ACCEPT (max 10 passes), then `Status` `draft` → `open` plus the index row in
   `docs/tickets/README.md`, in one commit.
3. Implementation slice (backend-dev): the seam, the config knob, the fastembed module, the
   composition root, the servicer annotation, the dependency and lockfile changes, the stub,
   the tests, and the documentation, as separate atomic commits.
4. Testing gate (backend-testing): run the full `apps/ai` suite plus every AC bar verbatim.
5. Static gate (backend-qa): `ruff check .` and `mypy src/`, plus the implementation-detail
   grade of this ticket's `## Implementation details` (scale A+..F, B− floor).
6. Doc-integrity gate (devops-qa, final, read-only): `node scripts/gate-doc-integrity.mjs`.
7. Lead close-out (backend-lead): verify 100% of ACs ticked, cite the QA rows, record the
   commit SHAs, flip `Status` to `done` in the same commit, and mirror the index.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-21 | ADOPT fastembed as a **second, dev-only** embedding backend in `apps/ai`, selected by `EMBEDDING_BACKEND`; `vllm` stays the default and the production path is unchanged. | The user asked for "fastembed for faster embedding in dev". fastembed is Apache-2.0 (GREEN), registers the pinned model at exactly 768 dimensions, and uses the same CLS-plus-L2 pooling the vLLM path uses — so it is a drop-in for the *model*, with the serving shape as the only variable. Keeping the default on `vllm` means production is untouched: same config surface, same upstream contract, same image contents. | Adopting fastembed as the only backend (rejected: it changes the accepted production serving shape in [ADR-019 §D1](../adr/ADR-019-server-semantic-retrieval.md#d1--embedding-model-selection-server-side-resolves-tkt-105-deferred-1) and [TKT-106l](../tickets/TKT-106l-vllm-embedding-service.md) for a dev-only benefit). Swapping to a 384-dimension fastembed model such as `BAAI/bge-small-en-v1.5` (rejected: not dimension-compatible with the stored `vector(768)` column, and it would change the model pin). |
| 2026-10-21 | IN-PROCESS, NOT A SERVER: the fastembed engine is hosted **inside** the Python process; no OpenAI-compatible fastembed server is written. | fastembed has no serve mode — verified: no `[project.scripts]`, no `entry_points.txt` in the published wheel, and no HTTP code in the package. A separate fastembed process would need a hand-written OpenAI-compatible shim to satisfy the app's existing client, which re-adds the process the dev path is trying to remove and adds a contract the repo does not otherwise need. | A hand-written fastembed serve process exposing `/v1/embeddings` (rejected: ~120 lines of new contract surface, a second process, and a new failure mode — for no gain over in-process hosting, since the app already speaks the OpenAI shape). `huggingface/text-embeddings-inference` (Apache-2.0, an OpenAI-compatible ONNX server) (rejected: it keeps the second process, so it fixes the startup cost but not the "the Python service uses fastembed" shape the user asked for). Keeping vLLM and only tuning its flags (rejected: it does not use fastembed at all). |
| 2026-10-21 | The fastembed backend emits a **different `model_version`** — `bge-base-en-v1.5@fastembed/Qdrant/bge-base-en-v1.5-onnx-Q` — never the vLLM stamp. | fastembed's `BAAI/bge-base-en-v1.5` resolves to a **different Hugging Face repo** (`Qdrant/bge-base-en-v1.5-onnx-Q`) holding an **fp16 ONNX export**, not the fp32 BAAI weights vLLM serves. The two artifacts share a model and a dimensionality but are different numeric spaces. The `model_version` stamp is the key the staleness flagging works on (`apps/core/internal/server/provider_embeddings_writer.go` flags every row whose version is not in the incoming set), so a shared stamp would let the two spaces collide in one `vector(768)` column and defeat the flagging entirely. The `/` in the stamp makes the collision impossible by construction, since an HF revision cannot contain one. | Reusing the vLLM stamp so dev and prod rows are interchangeable (rejected: the spaces are not interchangeable — the artifacts differ). Leaving the stamp identical and relying on operators to remember (rejected: a silent cross-space comparison is exactly the failure the stamp exists to prevent). Using the `BAAI/` repo id in the fastembed stamp (rejected: it would name weights that are not loaded, and it would put the pin's substring in a second file, tripping the pin-occurrence guard). |
| 2026-10-21 | The `query:` / passage prefixes fastembed's documentation recommends are **never** applied; the engine is driven through `embed()` with the raw text. | The vLLM path forwards the caller's raw strings unchanged (`embedding_service.py:550-556`), and vLLM does not inject bge's instruction either — so the current vector space is "raw text, CLS, L2-normalised". fastembed's getting-started notes recommend a `"query:"` prefix for retrieval, and its `query_embed` / `passage_embed` helpers exist; using them would silently shift the query-vector distribution relative to the stored provider vectors. | `query_embed()` / `passage_embed()` (rejected: they change the input distribution relative to the vLLM path and relative to the already-stored vectors). Adding bge's `Represent this sentence for searching relevant passages: ` instruction (rejected: vLLM does not add it either, so adding it here would make the dev space differ from the production space in a second, independent way). |
| 2026-10-21 | `requires-python` is narrowed to `">=3.12,<3.14"` and fastembed is pinned to `>=0.9.0,<0.10.0` as a **dev-only** dependency. | Verified by resolution, not inferred: fastembed's Python-3.14 marker requires `numpy>=2.3.0`, while this project's `pydantic<2.11` pin forces `vllm<=0.11.0` → `numba==0.61.2` → `numpy<2.3`; the two are mutually exclusive on 3.14. The Dockerfile builds on `python:3.12-slim` and the local venv is 3.13.1, so the narrowed range covers every interpreter in use. Dev-only placement keeps ONNX Runtime out of the production image (`uv sync --frozen --no-dev`). fastembed is pinned at 0.9.0 because versions 0.6.1–0.8.x returned float64 for mean-pooled models (upstream #754) and 0.9.0 is the release whose Python 3.14 behaviour is what the narrowing accounts for. | Leaving `requires-python` unbounded and using fastembed 0.7.x (rejected: 0.7.x resolves `transformers` 5.19.0 → 4.57.6 and `tokenizers` 0.23.3 → 0.22.2 — a major downgrade of a dependency vLLM pins, a far larger blast radius than excluding an interpreter the project does not use). Relaxing the `pydantic` pin to reach a newer vLLM (rejected: the pydantic pin is load-bearing across the whole app and its widening is not this ticket's scope). Shipping fastembed in the runtime dependencies (rejected: it would put ONNX Runtime in the production image for a dev-only feature). |
| 2026-10-21 | The fastembed engine call runs in a worker thread (`asyncio.to_thread`), not on the event loop. | `TextEmbedding.embed()` is synchronous and blocking. The app is async (FastAPI + gRPC aio); running the call inline would stall the event loop for the whole batch and break the health probes and the gRPC server's responsiveness for the duration. ONNX Runtime releases the GIL during compute, so the thread genuinely overlaps. | Calling it inline on the event loop (rejected: it blocks every other request for the batch's duration). fastembed's `parallel=` worker-process mode (rejected: it forks processes, which is fragile in a container and duplicates the intra-op parallelism `threads` already provides; it is not exposed as a knob). |
| 2026-10-21 | The seam is an **abstract base class** `EmbeddingBackend` declared in `embedding_service.py`, and `EmbeddingService` inherits it. | The route's `service_from()` and the gRPC servicer both need to accept either backend. A structural `Protocol` would work but `isinstance()` against a runtime-checkable `Protocol` only checks attribute presence, which is a weaker guard on the object the HTTP route is about to call methods on than a real base class. The ABC keeps `isinstance` a strong check and costs the vLLM class exactly one base-class token. It lives in `embedding_service.py` because it references `EmbeddingConfig`, `EmbeddingResponse` and `ModelLoadState`, which are declared there. | A `typing.Protocol` (rejected: weaker `isinstance` semantics on the route's dispatch path). Duplicating the surface on both classes with no shared base (rejected: the drift the seam exists to prevent). A separate `embedding_backend.py` module (rejected: it would have to own `ModelLoadState` and `EmbeddingResponse`, moving TKT-106l's public surface out of `embedding_service.py` and widening the diff against that closed ticket). |
| 2026-10-21 | The fastembed backend **reuses** the existing error classes — `ModelNotReadyError` and `UpstreamContractError` — rather than introducing new ones. | The gRPC servicer maps those four classes onto status codes; reusing them means the servicer needs no new `except` branch and no new error-code vocabulary reaches callers. The "upstream" wording in the class name reads as "the engine that produces the vector", which is true for both backends. | New error classes (rejected: they would add codes to a caller-visible contract and force a servicer change for no behavioural gain). Letting a raw `fastembed` exception escape (rejected: the module's rule is that an operator never sees a traced exception; a failure becomes a reason string or a structured error). |

## Acceptance criteria

- [ ] **AC1** — `apps/ai/pyproject.toml` declares `fastembed>=0.9.0,<0.10.0` exactly once in the `[project.optional-dependencies].dev` block and exactly once in the `[tool.uv] dev-dependencies` block, and does **not** declare it in `[project] dependencies`. Pass bar: `cd apps/ai && grep -c 'fastembed>=0.9.0,<0.10.0' pyproject.toml` → exit 0, output `2`; `cd apps/ai && awk '/^\[project\]/,/^\[project.optional-dependencies\]/' pyproject.toml | grep -c 'fastembed'` → exit 1, output `0`.
- [ ] **AC2** — `apps/ai/pyproject.toml` sets `requires-python = ">=3.12,<3.14"`. Pass bar: `cd apps/ai && grep -c 'requires-python = ">=3.12,<3.14"' pyproject.toml` → exit 0, output `1`.
- [ ] **AC3** — `apps/ai/uv.lock` resolves `fastembed` to `0.9.0` and `onnxruntime` to `1.31.0`, and leaves `vllm`, `transformers`, `tokenizers`, `numpy` and `pydantic` at their pre-change versions (`0.10.0`, `5.19.0`, `0.23.3`, `2.2.6`, `2.10.6`). Pass bar: `cd apps/ai && python3 -c "import pathlib,re;s=pathlib.Path('uv.lock').read_text();want={'fastembed':'0.9.0','onnxruntime':'1.31.0','vllm':'0.10.0','transformers':'5.19.0','tokenizers':'0.23.3','numpy':'2.2.6','pydantic':'2.10.6'};got={n:(re.search(r'\[\[package\]\]\nname = \"%s\"\nversion = \"([^\"]+)\"'%re.escape(n),s).group(1) if re.search(r'\[\[package\]\]\nname = \"%s\"\nversion = \"([^\"]+)\"'%re.escape(n),s) else None) for n in want};print(got);raise SystemExit(0 if got==want else 1)"` → exit 0, and the printed dict equals the wanted dict.
- [ ] **AC4** — the production install carries neither fastembed nor ONNX Runtime. Pass bar: `cd apps/ai && uv export --frozen --no-dev --no-hashes 2>/dev/null | grep -ci 'fastembed\|onnxruntime'` → exit 1, output `0`.
- [ ] **AC5** — `EMBEDDING_BACKEND` defaults to `vllm`, accepts `fastembed`, and repairs an unrecognised value to `vllm`. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_backend_defaults_to_vllm" "tests/test_embedding_fastembed.py::test_backend_selects_fastembed" "tests/test_embedding_fastembed.py::test_unknown_backend_falls_back_to_vllm" -q` → exit 0, `3 passed`.
- [ ] **AC6** — the fastembed backend serves a 768-dimension vector through `/v1/embeddings` with the OpenAI-shaped envelope. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_returns_768_dim_vector" -q` → exit 0, `1 passed`.
- [ ] **AC7** — the fastembed backend's `model_version` differs from the vLLM backend's and names the artifact it loaded. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_model_version_is_distinct_from_vllm" -q` → exit 0, `1 passed`.
- [ ] **AC8** — the fastembed backend sends the caller's raw text to the engine: no `query:` prefix and no bge instruction are added. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_sends_raw_text_without_prefix" -q` → exit 0, `1 passed`.
- [ ] **AC9** — the fastembed embed call does not block the event loop. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_does_not_block_the_event_loop" -q` → exit 0, `1 passed`.
- [ ] **AC10** — the fastembed backend refuses a vector whose width is not 768, with the same code the vLLM path uses for a wrong-width datum. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_rejects_wrong_dimension" -q` → exit 0, `1 passed`.
- [ ] **AC11** — `/readyz` reports the fastembed backend ready with no upstream process running. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_readyz_is_ready_without_upstream" -q` → exit 0, `1 passed`.
- [ ] **AC12** — the fastembed backend reports `engine-unavailable` (not a traceback) when fastembed cannot be imported. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_missing_engine_is_not_ready" -q` → exit 0, `1 passed`.
- [ ] **AC13** — the vLLM path is unchanged: the whole `apps/ai` suite passes, and TKT-106l's two source-scan guards stay green. Pass bar: `cd apps/ai && .venv/bin/python -m pytest -q` → exit 0, `N passed` with `N` at least 48 (the pre-change count) plus the new tests; and `rg -n 'from vllm|import vllm|AsyncLLMEngine|EngineArgs' apps/ai/src/ --glob '!src/gen/**'` → exit 1, zero hits; and `rg -n 'INSERT INTO|UPDATE .*SET|asyncpg|psycopg|sqlalchemy|create_async_engine|\.commit\(\)|StoreEmbeddings' apps/ai/src/ --glob '!src/gen/**'` → exit 1, zero hits.
- [ ] **AC14** — the model pin still occurs exactly once across `apps/ai/src/`, and that occurrence is in `embedding_service.py`. Pass bar: `rg -l 'BAAI/bge-base-en-v1\.5' apps/ai/src/ --glob '!src/gen/**'` → exit 0, exactly one path, and that path is `apps/ai/src/embedding_service.py`.
- [ ] **AC15** — the static gates are clean: `ruff` finds nothing and `mypy` (strict) reports no issues. Pass bar: `cd apps/ai && .venv/bin/python -m ruff check .` → exit 0, `All checks passed!`; `cd apps/ai && .venv/bin/python -m mypy src/` → exit 0, `Success: no issues found`.
- [ ] **AC16** — the license registry carries cleared rows for fastembed, onnxruntime, tokenizers, huggingface-hub and numpy. Pass bar: `for c in fastembed onnxruntime tokenizers huggingface-hub numpy; do grep -q "^| $c " docs/architecture/license-policy.md || exit 1; done` → exit 0.
- [ ] **AC17** — `apps/ai/env.example` and `apps/ai/scripts/dev.sh` document `EMBEDDING_BACKEND` and the four `EMBEDDING_FASTEMBED_*` knobs. Pass bar: `grep -c 'EMBEDDING_BACKEND' apps/ai/env.example` → exit 0, output ≥ 1; `grep -c 'EMBEDDING_FASTEMBED' apps/ai/env.example` → exit 0, output ≥ 4; `grep -c 'EMBEDDING_BACKEND' apps/ai/scripts/dev.sh` → exit 0, output ≥ 1.

## Verification

To be pasted by the implementing and testing lanes at close.

## Files touched (TKT-288)

To be completed by the implementer as the slice lands; each entry names the file, the change, and
the commit SHA that introduced it.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | — | — | — |

## Risks / open questions

- **The fastembed and vLLM vector spaces differ at the ~1e-3 level** (fp16 ONNX export versus
  fp32 HF weights; measured cosine between the two is ~0.999999 for the equivalent bge-small
  comparison, and this repository has no measurement of its own). A developer who switches
  backends **must re-run the ingest** (`cmd/sync`) so the stored provider vectors and the
  query-path vectors come from the same backend; the staleness flagging marks the other
  backend's rows stale but still serves them
  (`apps/core/internal/server/semantic_retrieval_grpc.go:44`). This is recorded as a usage
  instruction in `apps/ai/env.example`; a follow-up ticket may automate the switch, but this
  ticket does not.
- **No measured CPU inference p95 exists for either backend in this repository.** TKT-106l
  AC9 recorded the same gap for vLLM and left it a named follow-up. This ticket does not close
  it and does not claim a speed number.
- **fastembed's cache directory defaults to the platform temp dir** (`$FASTEMBED_CACHE_PATH`,
  else `<tempdir>/fastembed_cache`), which a tmpfs `/tmp` would keep in RAM and a container
  restart would wipe. `EMBEDDING_FASTEMBED_CACHE_DIR` is the escape hatch; it is documented,
  not defaulted to a repository path.
- **fastembed 0.8.1 renamed the cached model directories** to match the upstream repo id's
  casing, so a cache warmed by 0.8.x is not reused by 0.9.x and an offline run must re-warm.
  The pin is exact (`>=0.9.0,<0.10.0`) and `EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY=1` is the
  documented offline mode.
- **A dev-only engine in a module the production rule excludes** is a standing tension with
  TKT-106l AC7's intent. The departure is bounded and recorded (Decision log 2026-10-21,
  "IN-PROCESS, NOT A SERVER"): the vLLM backend is the default, the fastembed backend is
  reachable only through an explicit environment variable, and no production manifest, image
  or deployment references it.
