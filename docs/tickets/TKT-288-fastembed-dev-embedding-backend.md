<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-288 — fastembed as a dev-only embedding backend for the Python AI service

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, dx
- **Status:** done
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** supervisor (author/cutter; pass-1, pass-2 and pass-4 fix sets; the CUDA amendment and the Supervisor's own amendment corrections); backend-lead (technical pre-flight review, pass 1-5; closer, both cycles); backend-qa (lifecycle pre-flight review, pass 1-5; QA, both cycles); backend-dev (fix sets, pass 1-3; implementer); backend-testing (testing, both cycles); devops-qa (doc-integrity, both cycles); backend-lead (closer)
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
([`apps/ai/src/embedding_service.py`](../../apps/ai/src/embedding_service.py) module docstring;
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
  `get_pooling_config()` derives — no pooling divergence. The pooling authority is
  [ADR-019 §D1](../adr/ADR-019-server-semantic-retrieval.md#d1--embedding-model-selection-server-side-resolves-tkt-105-deferred-1)
  **as corrected by** [ADR-035's D1 correction](../adr/ADR-035-query-embedding-server-side-envelope.md#decision):
  the HuggingFace model card specifies **CLS** pooling. `ADR-019:29` still reads "It uses
  mean pooling" — a known defect ADR-035 records and assigns to the ADR owner
  (`ADR-035:54`), **not** to this ticket; the technical claim here is unchanged and correct;
- it has **no server mode**: no `[project.scripts]`, no `entry_points.txt`, and **no HTTP server
  code** — the package is an in-process library, so adopting it means the engine moves *into*
  the Python process. It does contain HTTP **client** code —
  `fastembed/common/model_management.py` imports `requests` and `httpx` — which it uses to
  download the model from the Hugging Face Hub; that is the download the Prerequisites
  describe, not a serve mode;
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
| `EmbeddingService` (vLLM HTTP client), `EmbeddingConfig`, `EmbeddingResponse`, `ModelLoadState`, `ModelNotReadyError`, `UpstreamContractError` | TKT-106l (`apps/ai/src/embedding_service.py`) | **Consumes** them read-only. This ticket adds a sibling backend and a shared abstract base class; it does **not** change the vLLM client's behaviour, its error codes, or its `serve_args()`. Its **pre-existing** vLLM knobs — their names, types, defaults, env vars and repair rules — are unchanged, and the `EmbeddingService` class body is unchanged apart from the base-class token. **The one thing that DOES grow is the shared `EmbeddingConfig` class itself**: §2 adds six fields to it (`backend` plus the five `fastembed_*` knobs) and six `EMBEDDING_*` env vars (`EMBEDDING_BACKEND`, `EMBEDDING_FASTEMBED_THREADS`, `EMBEDDING_FASTEMBED_BATCH_SIZE`, `EMBEDDING_FASTEMBED_CACHE_DIR`, `EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY`, `EMBEDDING_FASTEMBED_CUDA`). Those six are read by the **fastembed** backend only, and every one of them defaults to the pre-existing vLLM behaviour — so the vLLM path's *effective* env surface is unchanged even though the class's field list is not. |
| `/v1/embeddings` route, `service_from()` | TKT-106l | **Consumes** the route; widens `service_from()`'s type check from the concrete `EmbeddingService` to the shared base class so either backend resolves. The route's request validation, status codes and error envelope are unchanged. |
| gRPC `csprng.search.v1.EmbeddingService/EmbedQuery` servicer | TKT-106z (`apps/ai/src/embedding_servicer.py`) | **Consumes** the servicer; widens its constructor's annotation from `EmbeddingService` to the shared base class. Its error→status mapping, its auth interceptor and its deadline behaviour are unchanged. |
| The `model_version` stamp and the staleness flagging it keys | TKT-106n (`apps/core/internal/server/provider_embeddings_writer.go`) | **Consumes** the stamp semantics. This ticket emits a *different* stamp for the fastembed space; it does **not** change the writer, the column, or the flagging query. |
| The model pin and its dimensionality | ADR-019 §D1 | **Consumes** the pin verbatim (`EMBEDDING_MODEL_ID`), reusing the same constant — the pin must not be re-declared. |

## Implementation details

The implementer builds the following. Every item is fixed by this ticket; a detail not fixed
here is free to drift.

### 1. The shared seam — `apps/ai/src/embedding_service.py`

Add an abstract base class **in `embedding_service.py`** (not a new module — it references
`EmbeddingConfig`, `EmbeddingResponse` and `ModelLoadState`, which live there), and add
`import abc` to the module's imports:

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

**Placement is load-bearing:** the ABC is declared **after** `ModelLoadState` and **before**
`class EmbeddingService`. It annotates `EmbeddingConfig` and `ModelLoadState` in its
signatures, and Python resolves those annotations when the class body is executed. A placement
**before `EmbeddingConfig`** raises `NameError: name 'EmbeddingConfig' is not defined`; a
placement **between `EmbeddingConfig` (`embedding_service.py:139-140`) and `ModelLoadState`
(`embedding_service.py:387-388`)** raises `NameError: name 'ModelLoadState' is not defined`
(the reviewer reproduced it). The operative rule is unaffected by which of the two names a
misplacement trips first: after `ModelLoadState`, before `class EmbeddingService`.

`EmbeddingService` becomes `class EmbeddingService(EmbeddingBackend):` — **no other change to
that class**. It already implements all seven members, and the shared surface is exactly
those seven (§3).

Also in `embedding_service.py`:

- `service_from(request)` changes its type check from `isinstance(candidate, EmbeddingService)`
  to `isinstance(candidate, EmbeddingBackend)`. Its **return annotation** also changes, from
  `-> EmbeddingService | None` to `-> EmbeddingBackend | None`; without that the change is
  red by construction under `mypy` (AC15 — the reviewer reproduced it:
  `error: Incompatible return value type (got "EmbeddingBackend | None", expected "EmbeddingService | None")`).
  Nothing else in that function changes — the body is one `getattr` and one `isinstance`.
- Two new closed-vocabulary load-state reasons are added alongside the existing ones
  (`_REASON_NOT_PROBED`, `_REASON_STOPPED`, `_REASON_UPSTREAM_UNREACHABLE`,
  `_REASON_UPSTREAM_UNHEALTHY`, `_REASON_MODEL_NOT_SERVED`, `_REASON_CONFIG_ERROR`,
  `_REASON_READY`):
  `_REASON_ENGINE_UNAVAILABLE: Final[str] = "engine-unavailable"` (the fastembed engine cannot
  be constructed) and `_REASON_LOADING: Final[str] = "loading"` (the fastembed engine is still
  being constructed in the background).
- The module docstring's "This module holds NO inference engine" sentence is amended to state
  the production rule and the dev-only exception, and to name the new module. The amendment
  must say that the vLLM path (the default) still holds no engine, and that the fastembed
  backend is a dev-only, explicitly-selected alternative. **The amended docstring must not
  contain any of the four literals `from vllm`, `import vllm`, `AsyncLLMEngine` or
  `EngineArgs`.** AC13's source-scan guard and the in-suite `test_no_in_process_engine` guard
  both grep `apps/ai/src/` for that set, so a natural phrasing such as "never imports vllm"
  turns AC13 red for a purely cosmetic edit. The amendment refers to the serve process as
  "the separately-launched `vllm serve` process" or as "vLLM" — neither contains a forbidden
  token (the current docstring's "`vllm serve`" already passes).

### 2. The backend knob — `EmbeddingConfig`

`EmbeddingConfig` gains one field and five fastembed-specific fields. All read from the
`EMBEDDING_` prefix (the docstring's single-surface rule).

| Field | Type | Default | Env var | Repair rule |
| --- | --- | --- | --- | --- |
| `backend` | `Literal["vllm", "fastembed"]` | `"vllm"` | `EMBEDDING_BACKEND` | An unrecognised value falls back to `"vllm"` with a `logger.warning`, matching the repo's `_str_env` repair pattern. The value is case-insensitive and trimmed. |
| `fastembed_threads` | `int \| None` | `None` | `EMBEDDING_FASTEMBED_THREADS` | `None` means "let ONNX Runtime decide". A supplied value below 1 is repaired to `None` with a warning. |
| `fastembed_batch_size` | `int` | `256` | `EMBEDDING_FASTEMBED_BATCH_SIZE` | fastembed's own default. Below 1 is repaired to `256` with a warning. |
| `fastembed_cache_dir` | `str \| None` | `None` | `EMBEDDING_FASTEMBED_CACHE_DIR` | `None` means fastembed's own default (`$FASTEMBED_CACHE_PATH`, else the platform temp dir). A blank value is treated as unset. |
| `fastembed_local_files_only` | `bool` | `False` | `EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY` | Parsed by a **new `_bool_env` helper** added to `embedding_service.py` — that module has `_int_env`, `_float_env` and `_str_env` but **no** `_bool_env`, so "the same repair-and-warn pattern" named a helper that does not exist. The helper's accepted **truthy** set is `{"1", "true", "yes", "on"}` and its accepted **falsy** set is `{"0", "false", "no", "off"}`; both sets are matched **case-insensitively** and the value is **trimmed** first. Any other value falls back to `False` with a `logger.warning`. |
| `fastembed_cuda` | `Literal["auto", "true", "false"]` | `"auto"` | `EMBEDDING_FASTEMBED_CUDA` | **Added by the CUDA amendment (2026-10-21).** Case-insensitive and trimmed. `"auto"` / `"true"` / `"false"` are accepted; **any other value falls back to `"auto"`** with a `logger.warning`. `"auto"` maps to fastembed's own `Device.AUTO`, which uses CUDA when the installed ONNX Runtime offers the CUDA execution provider and a device is usable, and falls back to the CPU otherwise; `"true"` maps to `Device.CUDA`, which makes the CUDA provider **request** explicit — fastembed raises when the provider is absent from the installed runtime's provider list (a **build-level** fact), and the backend then reports `engine-unavailable`; `"false"` maps to `Device.CPU` (never CUDA). **Precision (recorded by the QA lane, 2026-10-21):** `Device.CUDA` makes the provider *request* explicit, not CUDA *execution* mandatory — on the mandated GPU build the provider is listed even with no device visible, and ONNX Runtime then falls back to the CPU itself, so the backend records `ready` rather than `engine-unavailable`. |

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

- `config=None` means **`EmbeddingConfig.from_env()`** — the same convention
  `EmbeddingService.__init__` uses (`apps/ai/src/embedding_service.py:414-415`), so a
  `FastEmbedService()` built with no argument reads the same `EMBEDDING_*` environment
  surface the vLLM client reads, and the composition root may pass an explicit config (as
  it does) or let the service read the environment itself.

- `model` is the **test injection seam**, the counterpart of `EmbeddingService`'s `transport`
  seam. When it is supplied, `start()` uses it as-is and never imports fastembed. When it is
  not, `start()` imports fastembed lazily.
- **fastembed is imported lazily, inside `start()`** — never at module import time. This is
  what keeps the production image (installed with `uv sync --frozen --no-dev`, which does not
  carry fastembed) working, and it keeps `apps/ai/src/app.py` importable without fastembed.
- **The lazy `import fastembed` happens synchronously inside `start()`, BEFORE the background
  task is scheduled.** Importing the fastembed *package* is cheap — it performs no model
  download; the download happens inside `TextEmbedding.__init__`, which is the construction the
  background task performs. Therefore:
  - if the import raises `ImportError`, `start()` records `reason="engine-unavailable"` and
    returns immediately — **no background task is scheduled**;
  - if the import succeeds, `start()` schedules the construction (the download plus the ONNX
    session load) on the background task and returns `reason="loading"`.
  This is what makes AC12 **deterministic**: `await service.start()` has already recorded the
  import failure by the time it returns, so `test_fastembed_missing_engine_is_not_ready` has an
  observation point that does not depend on the background task's timing. Under the other
  reading — the import performed *inside* the background task — `start()` would return
  `loading` and the `ImportError` would surface later, with no deterministic point at which the
  test could assert `engine-unavailable`.
- **The shared surface is exactly the seven members of the `EmbeddingBackend` ABC** (§1):
  `config`, `model_version`, `is_ready`, `load_state`, `start`, `stop`, `embed`.
  **`refresh()` is NOT a member of the ABC.** `EmbeddingService.refresh()` remains a vLLM-path
  method (its two upstream HTTP probes); `FastEmbedService.refresh()` is a local state check
  (`ready` iff the engine object exists, else `reason="not-probed"`) and is **not** part of
  the shared surface. Nothing outside `EmbeddingService.start()` calls `refresh()` on that
  surface — the FastAPI lifespan calls `start()` (`apps/ai/src/app.py:79`).
  **`FastEmbedService.refresh()` returns a `ModelLoadState`** — built exactly as
  `load_state()` does (the same four fields: `ready`, `reason`, `model_id`,
  `model_version`, and the fastembed stamp, never the vLLM one). The vLLM path's
  `refresh()` returns a `ModelLoadState` too (`embedding_service.py:464`, which returns
  `self.load_state()`), so the two backends agree on the return type even though
  `refresh()` is not on the shared ABC surface.
- `load_state()` returns
  `ModelLoadState(ready=self.is_ready, reason=self._reason, model_id=self._config.model_id, model_version=self.model_version)`
  — the **fastembed** stamp, **never** the vLLM one. `ModelLoadState` carries `model_id` and
  `model_version`, and the vLLM path fills them from its own config
  (`apps/ai/tests/test_embedding_service.py:172-173` asserts them), so a `load_state()` that
  reported the vLLM stamp would satisfy AC7's stated property while producing exactly the
  collision the stamp exists to prevent.
- `start()` **never blocks the app**:
  - If an engine was injected through the `model=` test seam, it is used as-is and `start()`
    returns `ready` synchronously — **no import is attempted**.
  - Otherwise `start()` performs the lazy `import fastembed` **synchronously** (above); an
    `ImportError` there is recorded as `reason="engine-unavailable"` and `start()` returns
    immediately, **without scheduling any background task**.
  - If the import succeeded, `start()` **schedules** the construction on a background asyncio
    task and **returns immediately** with `reason="loading"`. The background task performs the
    blocking construction via `asyncio.to_thread` — ONNX Runtime releases the GIL during
    compute, so the event loop stays responsive. This is why the FastAPI lifespan does not
    stall on a cold model cache: `TextEmbedding.__init__` eagerly downloads ~208 MB and loads
    the ONNX session, and `apps/ai/src/app.py:79` awaits `embedding_service.start()` inside the
    FastAPI lifespan, so an inline construction would leave uvicorn serving **nothing** — not
    even `/readyz` — for the whole first-run download.
  - The construction itself is:
    `TextEmbedding(model_name=EMBEDDING_MODEL_ID, threads=config.fastembed_threads, cache_dir=config.fastembed_cache_dir, local_files_only=config.fastembed_local_files_only, cuda=_cuda_device(config.fastembed_cuda))`.
    `EMBEDDING_MODEL_ID` is **imported from `embedding_service.py`** — the pin is not
    re-declared here.
    **`cuda=_cuda_device(config.fastembed_cuda)` is added by the CUDA amendment (2026-10-21).** It
    passes fastembed's **own** `cuda` parameter — `Device.AUTO` / `Device.CUDA` / `Device.CPU`
    — rather than re-implementing device detection here. `Device.AUTO` is fastembed's default
    behaviour and already means *"use CUDA when the runtime offers it"*: fastembed asks
    `ort.get_available_providers()` and, when the CUDA execution provider is present, requests
    it; ONNX Runtime then falls back to the CPU if the device cannot be initialised. The
    `cuda` value is derived from `config.fastembed_cuda` by a small mapping
    (`"auto"` → `Device.AUTO`, `"true"` → `Device.CUDA`, `"false"` → `Device.CPU`); the
    `Device` enum is imported from `fastembed.common.types` **inside** the function that uses
    it, so this module stays importable without fastembed installed.
  - The **reason mapping** is closed, and it is exactly:
    - fastembed not importable (`ImportError`) → `reason="engine-unavailable"`.
    - the engine construction failed for **any** other reason — including a Hugging Face Hub
      download failure (fastembed raises `ValueError("Could not load model … from any
      source.")` after its internal retry ladder, so a Hub outage is **not** an `ImportError`)
      → `reason="engine-unavailable"`.
    - the fastembed backend **never** uses `config-error`; that reason stays the vLLM path's
      "unusable upstream base URL" case.
    - construction succeeded → `reason="ready"` — the existing `_REASON_READY` constant,
      imported from `embedding_service.py`.
    - the engine is still being constructed in the background → `reason="loading"` — the new
      closed-vocabulary reason `_REASON_LOADING: Final[str] = "loading"`, declared alongside
      `_REASON_ENGINE_UNAVAILABLE: Final[str] = "engine-unavailable"` in `embedding_service.py`
      (§1).
  - A construction failure is **not** propagated to the caller — an operator sees a reason
    string, never a traceback.
- `stop()` cancels the background construction task if it is still pending, **awaits** it with
  `asyncio.CancelledError` suppressed — a cancelled task must **not** raise out of `stop()` —
  and only then drops the engine reference and sets `reason="service-stopped"`.
- `model_version` is `f"{config.model_name}@fastembed/{FASTEMBED_ARTIFACT_REPO}"` where
  `FASTEMBED_ARTIFACT_REPO` is the module constant `"Qdrant/bge-base-en-v1.5-onnx-Q"`.
  The rendered stamp is `bge-base-en-v1.5@fastembed/Qdrant/bge-base-en-v1.5-onnx-Q`.
  It is **guaranteed distinct** from the vLLM stamp (`bge-base-en-v1.5@<revision>`) because it
  contains a `/`, which a revision cannot.
  The constant string `Qdrant/bge-base-en-v1.5-onnx-Q` must **not** contain the substring
  `BAAI/bge-base-en-v1.5` — the pin-occurrence guard (AC14) depends on that.
- `embed(inputs)`:
  1. If the state is `loading` — or is otherwise not ready — raise
     `ModelNotReadyError(f"embedding model is not loaded ({self._reason})")`, the existing
     not-ready path. The route then answers **503 `model_not_ready`** rather than blocking on
     a construction that has not finished.
  2. Call the engine **off the event loop**: `await asyncio.to_thread(self._embed_blocking, list(inputs))`.
     `TextEmbedding.embed()` is synchronous and blocking; ONNX Runtime releases the GIL during
     compute, so a worker thread keeps the event loop responsive.
  3. `_embed_blocking` calls `list(self._model.embed(inputs, batch_size=self._config.fastembed_batch_size))`
     — **`embed()`, never `query_embed()` or `passage_embed()`**, so that **no prefix is added**
     to the text. fastembed's own documentation recommends a `"query:"` prefix for retrieval
     and its `query_embed`/`passage_embed` helpers exist, which is why the rule is written
     down rather than assumed — but the helpers are **not** a prefix source: `OnnxTextEmbedding`
     does not override them, and `TextEmbeddingBase.query_embed`/`passage_embed` simply
     delegate to `embed()`, so fastembed itself adds no prefix. The rule stands on the vLLM
     parity ground: the vLLM path sends raw text (`embedding_service.py:550-556`) and the
     stored provider vectors live in that space, so any prefix the fastembed backend added
     itself would move the dev space away from the production space. The bge instruction
     (`"Represent this sentence for searching relevant passages: "`) is likewise never added —
     vLLM does not add it either.
  4. Each returned vector must have exactly `EMBEDDING_VECTOR_DIM` (768) components; a vector
     of any other width raises `UpstreamContractError` — the same class, code and status the
     vLLM path raises for a wrong-width datum, so the gRPC servicer needs no new branch.
  5. The response is the same `EmbeddingResponse` envelope the vLLM path returns, with one
     `EmbeddingDatum` per input, in input order, each stamped with this backend's
     `model_version`. The envelope's `model` is **`self._config.model_id`** — the same value
     the vLLM path sets (`BAAI/bge-base-en-v1.5`): the envelope's `model` names the model and
     the per-datum `model_version` names the artifact, so a caller reading either field sees
     the same model name on both backends. `usage.prompt_tokens` **and** `usage.total_tokens`
     are **both** set to `self._model.token_count(inputs)` — the batch's total token count, the
     **same number in both fields**. The reason there is no split: fastembed's `token_count()`
     returns **one int for the whole batch** (its own docstring in fastembed 0.9.0's
     `fastembed/text/text_embedding.py`: "Returns the number of tokens in the texts. … int: Sum
     of number of tokens in the texts."), and a single-tokenizer batch has no separate
     prompt/completion split to report. When the engine exposes **no** `token_count`, **both**
     fields are `0`.

### 4. The composition root — `apps/ai/src/app.py`

The module-scope composition becomes backend-dependent:

```python
from .embedding_fastembed import FastEmbedService

embedding_config = EmbeddingConfig.from_env()
if embedding_config.backend == "fastembed":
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
  **AMENDED 2026-10-21 (the CUDA amendment):** the distribution is **`fastembed-gpu>=0.9.0,<0.10.0`**,
  in the same two blocks and nowhere else. The CPU `fastembed` distribution depends on the CPU
  `onnxruntime` build, which has **no CUDA execution provider at all** — so with the CPU
  distribution the CUDA path is unreachable however the engine is constructed. `fastembed-gpu`
  0.9.0 provides the same `fastembed/` package and depends on `onnxruntime-gpu` instead; the two
  `fastembed` distributions **cannot coexist** (they install the same files), so the GPU
  distribution **replaces** the CPU one rather than joining it. The string
  `fastembed>=0.9.0,<0.10.0` must appear **nowhere** in the file.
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
  | `loguru` | absent | `0.7.3` (added) |
  | `mmh3` | absent | `5.3.1` (added) |
  | `py-rust-stemmers` | absent | `0.1.8` (added) |
  | `flatbuffers` | absent | present (added; version resolved by `uv lock`) |
  | `win32-setctime` | absent | present (added; version resolved by `uv lock`) |
  | `httpx2` | `2.13.1` | absent (removed) |
  | `httpcore2` | `2.13.1` | absent (removed) |
  | `httpx2-jsfetch` | `1.0` | absent (removed) |
  | `truststore` | `0.10.4` | absent (removed) |
  | `vllm` | `0.10.0` | `0.10.0` (unchanged) |
  | `transformers` | `5.19.0` | `5.19.0` (unchanged) |
  | `tokenizers` | `0.23.3` | `0.23.3` (unchanged) |
  | `numpy` | `2.2.6` | `2.2.6` (unchanged) |
  | `pydantic` | `2.10.6` | `2.10.6` (unchanged) |

  **AMENDED 2026-10-21 (the CUDA amendment):** the two CUDA rows above become
  `fastembed` → **`fastembed-gpu` 0.9.0** and `onnxruntime` → **`onnxruntime-gpu` 1.31.0**, and
  the CPU `fastembed` and CPU `onnxruntime` are **absent** from the regenerated lock. Every
  other row is unchanged — measured by running `uv lock` against a copy of the current
  `pyproject.toml` + `uv.lock` with the single substitution: two removals, two additions, and
  **no other move** (`vllm`, `transformers`, `tokenizers`, `numpy`, `pydantic` and
  `huggingface-hub` all unmoved).

  The `huggingface-hub` downgrade is required by fastembed's own pin
  (`huggingface-hub>=0.20,<2.0`) and is accepted by both `vllm` and `transformers` — uv's
  resolver confirms the resolution is satisfiable. The four removals
  (`httpx2 2.13.1`, `httpcore2 2.13.1`, `httpx2-jsfetch 1.0`, `truststore 0.10.4`) are dropped
  **by that downgrade** — the `huggingface-hub` 2.x → 1.x move takes its HTTP stack and its
  `truststore` dependency with it — so they are an expected consequence, not a separate
  resolution change. The `requires-python` narrowing to `">=3.12,<3.14"` additionally
  **prunes every cp314/cp315 wheel from the lock** — a direct, expected consequence of the
  narrowing, not a separate resolution change. If the regenerated lock moves any of the
  "unchanged" rows above, **stop and report it** rather than accepting it: that is a
  different resolution than the one this ticket reasoned about.

### 7. The stub and the test file — `apps/ai/tests/fastembed_stubs.py` and `apps/ai/tests/test_embedding_fastembed.py` (new)

A fake engine object implementing the surface `FastEmbedService` uses: `embed(documents,
batch_size=...)` returning an iterable of 768-component float sequences, and optionally
`token_count(documents)`. It records the texts it was given so the "no prefix" property can be
asserted. It loads **no weights, opens no socket and starts no process** — the same
constraint `apps/ai/tests/embedding_stubs.py` states for the vLLM stub.

The test file is **`apps/ai/tests/test_embedding_fastembed.py`**.

The **AC-named tests are plain module-level functions, NOT methods of a class.** AC5 names
three distinct node IDs (`test_backend_defaults_to_vllm`, `test_backend_selects_fastembed`,
`test_unknown_backend_falls_back_to_vllm`) and AC6–AC12 name one each — **ten** AC-named
node IDs in total. The reason is mechanical: the AC pass bars address them by node ID
(`tests/test_embedding_fastembed.py::test_fastembed_returns_768_dim_vector`), and a method node
ID would not resolve — `pytest` exits **4** for a node ID naming a test that does not exist,
so a class-method layout would turn all eight bars (AC5–AC12) red even though every test
exists and passes. The precedent is `apps/ai/tests/test_embedding_service.py:8-11`, which
states the same rule for the same reason.

Any further tests the implementer writes **beyond** the ten AC-named node IDs may live in
classes.

**The AC12 test's `ImportError` injection mechanism.** The assertion is pinned; the technique
is the implementer's choice, as long as the **lazy import inside `start()`** is what fails.
The standard technique is to make `fastembed` **unimportable** for the duration of the test
— install a sentinel entry in `sys.modules` whose import raises `ImportError` (or monkeypatch
the module's import hook) — so the `from fastembed import TextEmbedding` **inside `start()`**
raises. The test then asserts that `load_state().ready is False` and that
`load_state().reason == "engine-unavailable"`, and that **no exception escaped `start()`**.
It must not download weights, open a socket or start a process — the same constraint the
stub section states.

### 8. Documentation

- `apps/ai/env.example` gains `EMBEDDING_BACKEND` (with the two accepted values and the
  `vllm` default), the five `EMBEDDING_FASTEMBED_*` knobs, and a comment marking the fastembed
  backend **development-only**. It must also carry the **re-run-the-ingest instruction** — the
  mitigation for this ticket's first Risk: a developer who switches backends must re-run
  `cmd/sync` so the stored provider vectors and the query-path vectors come from the same
  backend, because the staleness flagging marks the other backend's rows stale but still
  serves them. Without that sentence in `env.example`, the mitigation is droppable with every
  acceptance criterion green.
- `apps/ai/scripts/dev.sh`'s usage text lists `EMBEDDING_BACKEND` and the four
  `EMBEDDING_FASTEMBED_*` variables in its existing `Env` block, **one variable per line**, as
  the block's existing style already does — AC17 counts lines there, so a compressed
  one-line layout would satisfy this bullet and fail the bar. The script's behaviour is
  otherwise unchanged.
- [`docs/architecture/license-policy.md`](../architecture/license-policy.md) gains **five**
  registry rows — the license-first rule requires a registry row before an adoption:
  - The **first cell** of each row is exactly `fastembed`, `onnxruntime`, `tokenizers`,
    `huggingface-hub` and `numpy` — the convention precedent is `| pgvector |`,
    `| percona-helm-charts |`, `| pg_tde |`.
  - Each row carries the **version resolved in `apps/ai/uv.lock`**, the **upstream repo**, and
    — in the **Status** column — the registry's own vocabulary value **`cleared`**. The
    GREEN/YELLOW/ORANGE/RED **tier goes in the Notes column**: the registry table has no tier
    column, and the tiers live in a separate table at `license-policy.md:19-24`. **Do not write
    "GREEN" in the Status column.**
  - A **dated `## Changelog` entry** in `license-policy.md` naming the adoption. The policy
    states "Every registry change lands in the changelog below", and that sentence currently
    has no enforcement point — this row is it.
  - The `fastembed` row covers the **Python package `fastembed` 0.9.0** from
    `https://github.com/qdrant/fastembed`. The **Rust crate `fastembed` `7`**, already
    vendored at `apps/parser/Cargo.toml:126` (with `ort` and `tokenizers`), is a **different
    artefact** at a different version and upstream; its pre-existing registry gap is **NOT**
    closed by this ticket.
  - **AMENDED 2026-10-21 (the CUDA amendment):** the registry gains **two further** rows —
    `fastembed-gpu` (Apache-2.0, 0.9.0, `https://github.com/qdrant/fastembed`) and
    `onnxruntime-gpu` (MIT, 1.31.0, `https://github.com/microsoft/onnxruntime`) — for the two
    distributions actually installed by the CUDA amendment, each with the version resolved in
    `apps/ai/uv.lock`, the upstream repo, `cleared` in the Status column and the tier in the
    Notes column, plus a dated `## Changelog` entry naming the adoption. **The five rows above
    are edited in no way**, so this ticket's own AC16 bar stays green; the registry catalogues
    components and both upstream projects keep the same permissive licences, so the CPU
    distributions' rows stay true.
- [`docs/architecture/tech-stacks.md`](../architecture/tech-stacks.md) §P gains one line
  recording the dev-only alternative backend, so the next reader of "serving self-hosted
  inference (vLLM)" learns that a development-only fastembed path exists.
- **AMENDED 2026-10-21 (the CUDA amendment):** `apps/ai/env.example` and
  `apps/ai/scripts/dev.sh` also document `EMBEDDING_FASTEMBED_CUDA` — its three accepted
  values, the `auto` default, and the fact that `auto` uses CUDA when the runtime offers it and
  a device is usable. `apps/ai/src/embedding_service.py`'s **module docstring** records the GPU
  posture accurately: the **production** path keeps its CPU posture, and the **dev-only**
  fastembed backend uses a CUDA device when one is present. The docstring's current sentence —
  *"no GPU exists anywhere in this tree"* — is true of the production deployment and false of
  the development host, which carries an NVIDIA RTX 4070; the amendment replaces that sentence
  rather than leaving a false one beside a true one.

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

This stop line is consistent with §3's reason mapping: a Hub outage surfaces as a **model-load
`ValueError`** ("Could not load model … from any source."), **not** an `ImportError`, and the
fastembed backend treats **any** construction failure as `engine-unavailable` — so the
Prerequisites' promise is exactly what the code does. The app keeps serving and never
crashes, and the failure is recorded as a **reason string, never a traceback**.

## Plan

1. Cut the ticket with the full decision log (supervisor, this file).
2. Promotion pre-flight: the two read-only review lanes of
   `.hermes/skills/productivity/nx-workflow/references/ticket-promotion-review.md` §1, until
   ACCEPT (max 10 passes). The ticket is already `open`: pass 1 returned HOLD, and its fix set
   landed at `7a404352`, carrying the `Status` `draft` → `open` flip together with the index
   **status and priority cell** mirror in `docs/tickets/README.md` (the index row itself was
   added earlier still, at `d35cc87e`, with status `draft`). Pass 2 returned HOLD, and its
   fix set landed at `8841917c`. Pass 3 returned HOLD on the technical lane (the lifecycle lane
   ACCEPTed), and its fix set landed at `12dbbb36`; the Supervisor's own pass-4 fix set, which
   closed the last blocker and the advisories, landed at `ce387e62`. Implementation is
   dispatched after the loop returns ACCEPT.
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
| 2026-10-21 | The fastembed backend's **reason mapping is closed**: fastembed not importable (`ImportError`) → `reason="engine-unavailable"`; the engine construction failed for **any** other reason, including a Hugging Face Hub download failure → `reason="engine-unavailable"`; construction succeeded → `reason="ready"`; the engine is still being constructed in the background → `reason="loading"`. The fastembed backend **never** uses `config-error` — that reason stays the vLLM path's "unusable upstream base URL" case. | fastembed raises `ValueError("Could not load model … from any source.")` after its internal retry ladder, so a Hub outage is **not** an `ImportError`; mapping it to `config-error` would contradict the Prerequisites' promise that an unreachable Hub reports `engine-unavailable` on `/readyz`, and would label a transient network outage as a configuration fault. The `loading` reason is new because `start()` returns before the construction finishes (§3). | Mapping a non-`ImportError` failure to `config-error` (rejected: it contradicts the Prerequisites' stop line and mislabels a Hub outage); a distinct `model-download-failed` reason (rejected: it widens the closed reason vocabulary for a case that is already an engine-availability failure); propagating the exception to the caller (rejected: an operator sees a reason string, never a traceback). |
| 2026-10-21 | The number `TKT-288` was **previously used and freed**: the camera-preview slice was cut as `TKT-288` and re-lettered [TKT-207m](../tickets/TKT-207m-camera-preview-autoplay.md) on 2026-10-21, so `git log --grep='Refs: TKT-288'` returns commits from **both** slices. The `## Files touched (TKT-288)` manifest and the Audit SHA list cover **only** commits whose subject and paths belong to the fastembed slice; the three camera-preview commits — `db0a66a2` (cut), `f7672285` (promotion), `fd53a810` (pass-3 fix set) — are **excluded**. | The freed number is reused inside the same corpus, so the footer grep is not a slice filter: the camera-preview cut, its promotion and its pass-3 fix set all carry `Refs: TKT-288` while belonging to the frontend slice. A manifest that copied them would attribute another slice's commits to this backend ticket and destroy the traceability the SHA list exists for. | Listing all five `Refs: TKT-288` commits (rejected: three of them are another slice's work and would be filed as this slice's); a narrower grep (rejected: the `Refs:` footer is the only machine-readable link between a commit and a ticket, and narrowing it per slice would need a convention the corpus does not have). |
| 2026-10-21 | **No coverage bar** is written for this ticket. | `pytest-cov` is not a declared dependency of `apps/ai` — it is absent from both `[project.optional-dependencies].dev` and `[tool.uv] dev-dependencies` — so no `--cov` bar is written; and the Go-shaped 60% `internal/` coverage floor does not apply to a Python service. The premise still holds at the cut commit. The precedent is [TKT-106l](../tickets/TKT-106l-vllm-embedding-service.md):117, which states the same exemption in the same form. | Adding `pytest-cov` to the dev extra and writing a `--cov` bar (rejected: the dependency is not declared, so the bar would fail on a clean tree, and adding the dependency plus its lock entry is outside this ticket's scope — a follow-up for the implementing lane); writing a Go-shaped 60% floor (rejected: this slice changes zero `internal/` packages, so the floor would be vacuously green and would assert nothing). |
| 2026-10-21 | The ticket's priority is re-leveled from **P5** to **P3**. | The band table (`docs/tickets/README.md:42`) defines P3 as "enabling work on an accepted decision — the repo has decided and this ticket builds it while other work waits, but nothing is currently broken", and P5 as "build, CI, and venue enablement … no product behaviour changes". This ticket is an **application feature in a runtime service** — a new backend module, a new ABC seam, a widened `EmbeddingConfig` env surface, a changed composition root, a re-annotated servicer, a dependency change and a `requires-python` narrowing — and every sibling precedent in the same service and class is P3: [TKT-272](../tickets/TKT-272-ai-dev-hot-restart-watcher.md) (the closest analogue — a dev-tooling ticket in the same service), [TKT-106l](../tickets/TKT-106l-vllm-embedding-service.md), [TKT-106z](../tickets/TKT-106z-adr018b-p-side-embedding-service.md), [TKT-106n](../tickets/TKT-106n-provider-embeddings-ingest-writer.md) and [TKT-106o](../tickets/TKT-106o-discovery-http-endpoints.md). Every P5 *feature* in the index ([TKT-206](../tickets/TKT-206-rate-limit-counter-dimensions.md), [TKT-206b](../tickets/TKT-206b-counter-dimension-port-build.md), [TKT-211](../tickets/TKT-211-gate-pristine-script.md), [TKT-219](../tickets/TKT-219-concurrent-atomic-commit-protocol.md), [TKT-219b](../tickets/TKT-219b-commit-time-enforcement-gate.md), [TKT-233](../tickets/TKT-233-migrate-cli-pgx-driver.md), [TKT-251](../tickets/TKT-251-pgtest-age-image.md), [TKT-266](../tickets/TKT-266-pgtest-vector-ext-init.md)) is infra, gate or venue work, never an application feature. | Keeping P5 (rejected: it files an application feature as venue enablement, which mis-states what the ticket delivers and orders it behind infra work it does not depend on); a silent retype (rejected: `docs/tickets/README.md:51` requires a dated decision-log row naming the old level, with the header line and the index cell following in the same commit). |
| 2026-10-21 | **Supersedes** the 2026-10-21 row whose decision reads "The `query:` / passage prefixes fastembed's documentation recommends are **never** applied". That row's **reason was false**: `OnnxTextEmbedding` does not override `query_embed`/`passage_embed` and `TextEmbeddingBase.query_embed`/`passage_embed` simply delegate to `embed()`, so **fastembed adds no prefix** (verified against fastembed 0.9.0's source). The **operative rule is unchanged**: drive `embed()` with the caller's raw text and **never add a prefix yourself**. | The rule rests on vLLM parity, not on fastembed's behaviour: the vLLM path sends raw text (`embedding_service.py:550-556`) and the stored provider vectors live in that space, so any prefix the fastembed backend added itself would move the dev space away from the production space. fastembed's own documentation recommends a `"query:"` prefix for retrieval and its helpers exist, which is why the rule must be **written down** rather than assumed — the risk is this side of the repo adding one, not fastembed. The bge instruction prohibition is unchanged: vLLM does not add it either. | Editing the superseded row in place (rejected: the decision log is append-only — a superseded row is replaced by a new dated row, never rewritten); dropping the prefix rule because fastembed adds no prefix (rejected: `embed()` with the raw text is the only construction that cannot acquire a prefix silently); using `query_embed()`/`passage_embed()` (rejected: their prefixing behaviour is documentation-driven rather than contract-driven, so a future fastembed release could add one and the dev space would drift from the production space with no change on this side of the repo). |
| 2026-10-21 | The **Go test and static gates are DISCLAIMED** for this Python-only slice: `go test ./...`, `go vet ./...` and the 60 % `internal/` coverage floor do not apply here — they are **disclaimed, not passed**. | This slice changes **zero** Go files: it adds a Python module under `apps/ai/src/`, widens the Python `EmbeddingConfig` env surface, and edits documentation. A Go gate run against an unchanged Go tree asserts nothing about this slice, so filing it as this ticket's pass evidence would be a vacuous green. The sibling precedent disclaims both halves for a Python-only slice in the same form — [TKT-106z](../tickets/TKT-106z-adr018b-p-side-embedding-service.md)'s F22 states that "the Go static gate (`go vet ./...`) and the 60 % `internal/` floor are DISCLAIMED by F22, NOT PASSED". The **coverage** half is disclaimed separately, in this log's "No coverage bar" row (2026-10-21); this row disclaims the **static and test** gates. | Running the Go gates and filing them as this ticket's pass evidence (rejected: they would be vacuous evidence for a slice that touches no Go file, and a vacuous green is worse than an honest disclaimer); adding Go-side code so the gates would have something to check (rejected: the Go side is explicitly out of scope — "Anything in `apps/core`, `apps/gateway` or `apps/web`"); folding the disclaimer into the existing coverage row (rejected: that row records the coverage half alone and is append-only, and the two halves are separate gates that the corpus precedent disclaims in a row of their own). |
| 2026-10-21 | **Corrects the supporting evidence of the 2026-10-21 "IN-PROCESS, NOT A SERVER" row. That row's decision — fastembed has no serve mode, so the engine is hosted inside the Python process — STANDS and is not reopened; what is superseded is one clause of its reasoning: "no HTTP code in the package".** | Verified against the published fastembed **0.9.0** wheel: it contains **no** `entry_points.txt` and **no** HTTP **server** framework, so the decision's premise holds — but `fastembed/common/model_management.py` does `import requests` and `import httpx`, i.e. HTTP **client** code, used to download the model from the Hugging Face Hub. The earlier clause was over-stated; the corrected statement is the one that is true: **no HTTP server code and no console script** — the package is an in-process library. The Background now carries the corrected clause, and the HTTP client code is exactly the model download the Prerequisites describe. | Retiring the whole "IN-PROCESS, NOT A SERVER" row (rejected: the decision itself is verified true — fastembed ships no serve mode, and this ticket's whole shape depends on it); keeping the over-stated clause because it reads well (rejected: a reviewer who greps the wheel for `import requests` and finds it must not be able to call this ticket's evidence false); writing "no HTTP **client** code" instead (rejected: the opposite error — the wheel does import `requests` and `httpx`). |
| 2026-10-21 | **Corrects two particulars of the 2026-10-21 "priority re-leveled from P5 to P3" row. The DECISION — P5 → P3 — STANDS and is not reopened**; what is superseded is (i) the band citation and (ii) the "every P5 feature in the index" enumeration. | (i) The band table's **P3** row is `docs/tickets/README.md:40`; `docs/tickets/README.md:42` is the **P5** row — so the earlier row cited the wrong line for its P3 half (its P5 half cited `:42` correctly, and that half stands). (ii) The earlier enumeration ("TKT-206, 206b, 211, 219, 219b, 233, 251, 266") was **not** the set of P5 *feature* rows: it omitted TKT-236 (a `feature`-typed P5 row — the standalone decision-log table structure gate) and it included three rows that are not `feature`-typed (TKT-211 is a `bugfix`; TKT-219 and TKT-233 are `patch` rows). The complete `feature`-typed P5 set is **TKT-206, TKT-206b, TKT-219b, TKT-236, TKT-251, TKT-266** — and the earlier characterisation of them as "never an application feature" is **false** of TKT-206 and TKT-206b, which are live-path product behaviour in `apps/core` (TKT-206's Goal charges every rate-limit dimension per caller and per (caller, provider target)). The decision's **primary** support is therefore the sibling-P3 argument, which is verified and unaffected: TKT-272, TKT-106l, TKT-106z, TKT-106n and TKT-106o are all P3 in the index, and each is an application-side slice in the same service and class as this one. | Keeping the false enumeration (rejected: it names rows that are not P5 features, omits one that is, and characterises two live-path product tickets as "never an application feature" — a reader checking the index would find it false); keeping only the citation error and dropping the enumeration (rejected: the accurate six-row set is short, verifiable and belongs in the record, and the decision does not rest on it — the sibling-P3 argument does); re-opening the P5 → P3 decision itself (rejected: the sibling-P3 argument stands on its own and the priority is unchanged). |
| 2026-10-21 | **Corrects the commit count of the 2026-10-21 Refs-provenance row** (the row recording that the number `TKT-288` was previously used and freed). The **disambiguation rule is carried forward verbatim**: the `## Files touched (TKT-288)` manifest and the Audit SHA list cover **only** commits whose subject and paths belong to the fastembed slice; the three camera-preview commits — `db0a66a2` (cut), `f7672285` (promotion), `fd53a810` (pass-3 fix set) — are **excluded**. What is superseded is the count: there are now **seven** `Refs: TKT-288` commits, not five — the four fastembed commits `d4640e5e` (cut), `d35cc87e` (index row), `7a404352` (pass-1 fix set), `37758362` (Supervisor corrections), plus the three excluded camera-preview commits named above. | `git log --grep='Refs: TKT-288'` returns seven commits today. The earlier row's count of five was accurate when it was written and went stale as the fastembed slice landed its own doc commits — the freed number is reused inside the same corpus, so the footer grep is not a slice filter, and its result grows with every commit the slice lands. | Listing all seven `Refs: TKT-288` commits in the manifest (rejected: three of them are another slice's work and would be filed as this slice's — the disambiguation rule this row carries forward); narrowing the grep (rejected: the `Refs:` footer is the only machine-readable link between a commit and a ticket, and narrowing it per slice would need a convention the corpus does not have); reworded the earlier row's count in place (rejected: the decision log is append-only — a stale count is superseded by a new dated row, never reworded). |
| 2026-10-21 | **Supersedes the commit COUNT of the 2026-10-21 "Corrects the commit count of the 2026-10-21 Refs-provenance row" row. The disambiguation rule is carried forward verbatim and STANDS: the `## Files touched (TKT-288)` manifest and the Audit SHA list cover **only** commits whose subject and paths belong to the fastembed slice; the three camera-preview commits — `db0a66a2` (cut), `f7672285` (promotion), `fd53a810` (pass-3 fix set) — are **excluded**. What is superseded is the stored NUMBER: the census is a LIVE QUERY, not a count — `git log --grep='Refs: TKT-288' --format='%H %s'` — and this slice's commits are selected from that query's output BY PATH AND SUBJECT (the doc commits are the ones whose subject and paths belong to the fastembed slice). NO COUNT IS ASSERTED.** | The earlier row's tally of **seven** went stale for the very reason the row existed to fix: it superseded a stale count of five and re-staled as soon as `8841917c` and `4908bb5b` landed. A count of a set that grows with every doc commit — **including the commit that would record the correction** — is false the moment that commit lands, so a stored count can never be kept true by the very append-only mechanism that would repair it. The **query** is always true; the **count** is true only until the next commit. Naming the three excluded camera-preview commits fixes the only part of the set that is genuinely fixed: their set will never grow, because the number `TKT-288` was re-lettered to [TKT-207m](../tickets/TKT-207m-camera-preview-autoplay.md) and no further camera-preview commit will carry it. | Recording the census as a number again (rejected: it re-creates the defect this row supersedes — the count would be stale again by the next commit, and the commit that records the correction is itself the one that falsifies it); dropping the count and naming nothing (rejected: a reader needs both the live query and the fixed part of the set — the query alone does not say which commits are another slice's, and the three named exclusions do); narrowing the grep (rejected: the `Refs:` footer is the only machine-readable link between a commit and a ticket, and narrowing it per slice would need a convention the corpus does not have — the selection is by path and subject, not by a narrower footer). |
| 2026-10-21 | **SUPPLEMENTS — and does not change — the 2026-10-21 "`requires-python` is narrowed to `">=3.12,<3.14"` and fastembed is pinned to `>=0.9.0,<0.10.0` as a **dev-only** dependency" row. That row's DECISION and its two named consequences STAND exactly as written; this row adds the one consequence it does not name: the fastembed 0.7.x alternative also downgrades `huggingface-hub` from `2.2.0` to `0.36.2` — a LARGER downgrade than the `transformers` and `tokenizers` moves the earlier row cites. The alternative was re-resolved during the pass-3 pre-flight and the outcome is unchanged.** | The pass-3 pre-flight re-ran the experiment the earlier row describes — `fastembed>=0.7.0,<0.8.0` in the dev extra with `requires-python = ">=3.12"` unchanged and `vllm>=0.10.0` unchanged — and the resolver reported: `Updated tokenizers 0.23.3 -> 0.22.2`, `Updated transformers 5.19.0 -> 4.57.6`, `Updated huggingface-hub 2.2.0 -> v0.36.2`, `Updated pillow 12.3.0 -> v11.3.0`. So the earlier row's two cited consequences are CONFIRMED verbatim, and the third is larger than either: `huggingface-hub` crosses two major versions (2.x → 0.x), a wider blast radius than the earlier row records. The DECISION — fastembed 0.9.0 plus the `requires-python` narrowing — is unchanged and is NOT reopened; this row records the alternative's full consequence set, so the rejection rests on the evidence it actually carries. | Rewriting the earlier row's rejected-alternative cell (rejected: the decision log is append-only — a supplemented row is recorded by a new dated row, never reworded in place); dropping the earlier row's two cited versions (rejected: the re-resolution confirms them exactly — `transformers` 5.19.0 → 4.57.6 and `tokenizers` 0.23.3 → 0.22.2 both occur); re-opening the fastembed-0.9.0 pin or the `requires-python` narrowing (rejected: the alternative's larger blast radius reinforces the decision rather than unsettling it — the decision stands and this row does not touch it). |
| 2026-10-21 | **Corrects one clause of the 2026-10-21 "`requires-python` is narrowed to `">=3.12,<3.14"` and fastembed is pinned to `>=0.9.0,<0.10.0` as a **dev-only** dependency" row's reasoning. The DECISION — the narrowing to `">=3.12,<3.14"` and the pin at `>=0.9.0,<0.10.0` — STANDS and is not reopened. What is superseded is the clause "0.9.0 is the release whose Python 3.14 behaviour is what the narrowing accounts for": the Python-3.14 marker is common to fastembed **0.8.0 and later**, so the narrowing is required for ANY fastembed in that range — it is NOT 0.9.0-specific.** | Verified against PyPI metadata: fastembed **0.8.0, 0.8.1 and 0.9.0** all declare `numpy>=2.3.0; python_version >= "3.14"`. The narrowing therefore accounts for fastembed's Python-3.14 marker — a property shared by the whole 0.8.0-and-later range — not for a property of 0.9.0 alone. fastembed is pinned at 0.9.0 for the OTHER stated reason, which is unaffected: versions 0.6.1–0.8.x returned float64 for mean-pooled models (upstream #754), fixed in 0.9.0. The earlier clause was over-stated in a way a reader could act on — it implied that a fastembed below 0.9.0 would not have forced the narrowing, which is false of every release from 0.8.0 up. | Rewriting the earlier row's reasoning clause in place (rejected: the decision log is append-only — a corrected clause is superseded by a new dated row, never reworded); changing the pin to 0.8.x so that the narrowing clause would read true (rejected: the pin's stated reason — the float64 defect fixed in 0.9.0 — would then be unmet, and the decision would change for a documentation reason); dropping the Python-3.14 marker from the narrowing's reasoning (rejected: the marker is real and is what forces `numpy>=2.3.0` against this project's `numpy<2.3` — only its attribution to 0.9.0 specifically was wrong). |
| 2026-10-21 | **SUPPLEMENTS — and does not change — the 2026-10-21 "SUPPLEMENTS — and does not change — the `requires-python` narrowing" row.** That row's DECISION and its four cited resolver moves STAND exactly as written; this row adds the **fifth** move the resolver reports for the same rejected alternative, `mlx-lm 0.32.0 -> 0.29.1`. The fastembed 0.7.x route therefore downgrades **five** packages, not four. The DECISION — fastembed 0.9.0 plus the `requires-python` narrowing — is unchanged and is NOT reopened; a wider blast radius for the rejected alternative reinforces it. | The pass-4 pre-flight re-ran the same experiment a third time — `fastembed>=0.7.0,<0.8.0` in the dev extra with `requires-python = ">=3.12"` unchanged and `vllm>=0.10.0` unchanged — and the resolver reported `Added fastembed v0.7.3`, `Updated huggingface-hub 2.2.0 -> v0.36.2`, `Updated mlx-lm v0.32.0 -> v0.29.1`, `Updated pillow 12.3.0 -> v11.3.0`, `Updated tokenizers 0.23.3 -> 0.22.2`, `Updated transformers 5.19.0 -> 4.57.6`. The earlier row said it recorded the alternative's "**full** consequence set"; it named four of the five. | Rewriting the earlier row's quoted output in place (rejected: the decision log is append-only — a supplemented enumeration is recorded by a new dated row, never reworded); dropping the "full consequence set" phrasing from the earlier row (rejected: the earlier row stands as written, and this row records the fifth move, so the record as a whole is complete); re-opening the pin or the narrowing (rejected: the alternative's blast radius is now larger, which strengthens the decision rather than unsettling it). |
| 2026-10-21 | **Records the shared-index race that landed the §P note of `docs/architecture/tech-stacks.md` in a CONCURRENT lane's commit (`ce789187`, `Refs: TKT-207o`) instead of a TKT-288 commit. The line's CONTENT STANDS in HEAD, byte-identical to the implementing lane's draft; no history was rewritten and the line was NOT reverted and re-committed.** | The implementing lane staged the §P hunk with `git add -p` — the file carries another lane's uncommitted Temporal change, so a blanket add was never an option — and the frontend-dev lane's `git commit` absorbed the whole shared index at that instant. The race is the one this repo has already recorded twice (the TKT-207m race and the frontend-dev lane's own incident note of 2026-10-21); the foreign content is intact, and the other lane's further edit to the same file is still unstaged in the working tree. The repair the other lane identified — `git reset --soft HEAD~1` plus `git commit --only -- <path>` — is only legal while the polluted commit is HEAD-and-mine; by the time this slice's next commit landed on top of it, HEAD was no longer that commit, so any repair would have rewritten ANOTHER lane's commit, which `AGENTS.md` forbids ("never amend or rebase anything that is not HEAD-and-yours"). The `## Files touched (TKT-288)` manifest therefore names `ce789187` as the SHA that introduced the line. | Reverting the line and re-adding it under a TKT-288 commit (rejected: it churns a file two lanes are editing for no content gain, and it cannot undo the other lane's commit — the line's introduction stays recorded under `ce789187` either way); rewriting the other lane's commit (rejected: history rewriting of a commit that is not HEAD-and-yours is forbidden, and the other lane reached the same conclusion for the same reason); leaving the provenance unrecorded (rejected: an unrecorded misattribution is exactly the defect the next lane rediscovers — the manifest row and this row are the record). |
| 2026-10-21 | **Records the one correction in this ticket's history that was made in prose rather than by a superseding row: the `## Risks` cache-rename bullet was re-scoped in place.** The bullet now says a cache warmed by fastembed **0.8.0 or earlier** is not reused by 0.8.1+ (the cache directory name follows the repo id's casing), while a cache warmed by **0.8.1** shares the repo id with 0.9.0 and **is** reused. The operational consequence — re-warm the cache on a version bump — is unchanged, and `EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY=1` remains the documented offline mode. | The cut-time wording — "a cache warmed by 0.8.x is not reused by 0.9.x" — was **false**: the rename was a 0.8.0 → 0.8.1 migration, so a cache warmed by 0.8.1 *is* reused by 0.9.0. `docs/house-rules.md:28` binds the **Decision log**, and neither `house-rules.md` nor `AGENTS.md` mentions the `## Risks` section — there is no append-only property to preserve there, so restoring a false sentence would make the ticket wrong rather than disciplined, and an implementer reading it would be misled about offline-cache behaviour. The change is recorded here so the ticket is self-describing, matching its own convention for every other correction. | Restoring the cut-time wording (rejected: it is false, and no append-only rule binds the Risks section — restoring it would preserve a defect, not a discipline); re-scoping the bullet a second time to mention the 0.8.0 → 0.8.1 transition (rejected: the current wording already states the scoping, the directory-name mechanism and the unchanged mitigation); leaving the change unrecorded (rejected: every other correction in this ticket got a dated row, and an unrecorded correction is the defect the next lane rediscovers). |
| 2026-10-21 | **Corrects the WORDING of the `## Scope boundary` table's first row ("interfaces this ticket consumes").** That cell claimed the ticket "does **not** change the vLLM client's behaviour, its env surface, its error codes, or its `serve_args()`". The **behaviour** claim was never wrong; the **"env surface"** clause was over-stated as written, because `EmbeddingConfig` IS the vLLM client's config surface and §2 adds five fields and five `EMBEDDING_*` env vars to that class. The cell now says what is true: the vLLM client's **pre-existing** knobs are unchanged (name, type, default, env var, repair rule) and its class body is unchanged apart from the base-class token, while the shared `EmbeddingConfig` class **grows** by five fields (`backend` plus the four `fastembed_*` knobs) and five env vars (`EMBEDDING_BACKEND`, `EMBEDDING_FASTEMBED_THREADS`, `EMBEDDING_FASTEMBED_BATCH_SIZE`, `EMBEDDING_FASTEMBED_CACHE_DIR`, `EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY`) — all five read by the **fastembed** backend only, and all five defaulting to the pre-existing vLLM behaviour, so the vLLM path's **effective** env surface is unchanged even though the class's field list is not. | The closer re-measured both halves before editing, rather than taking the QA lane's word for either. `git diff d4640e5e HEAD -- apps/ai/src/embedding_service.py` has **EIGHT** hunks, and the ONLY one touching `class EmbeddingService` is the class statement itself (`class EmbeddingService:` → `class EmbeddingService(EmbeddingBackend):`) — the class body is byte-identical otherwise. And the pre-existing `EmbeddingConfig` field list is identical before and after, with the five new fields **appended** (`backend`, `fastembed_threads`, `fastembed_batch_size`, `fastembed_cache_dir`, `fastembed_local_files_only`). So the defect is one of READABILITY, not of truth: a reviewer checking that table alone would read "its env surface" as "the `EmbeddingConfig` class did not grow", file a false scope finding against a slice whose §2 grows it by five fields, and have to re-derive that the vLLM knobs are the unchanged part. The `## Scope` In-scope/Out-of-scope lists already name the widened env surface, so the ticket was never internally contradictory — only this one cell was ambiguous — but this cell is the table a scope reviewer reads FIRST. The correction is a one-line wording edit to a non-decision-log section (the same treatment this ticket's `## Risks` cache-rename bullet got, and for the same reason: no append-only property binds that section), recorded here so the ticket stays self-describing. | Rewording the cell to keep "its env surface" unchanged (rejected: it is not unchanged at the class level — `EmbeddingConfig` grew by five fields and five env vars, and the whole point of the correction is that the wording must not deny a change the diff plainly shows); deleting the clause without replacing it (rejected: the replacement carries the real, useful fact — the vLLM path's *effective* env surface is unchanged because every new field defaults to the vLLM behaviour — and dropping it would leave a gap a reviewer cannot fill); re-opening the vLLM path's scope (rejected: nothing about the vLLM path's behaviour, defaults, error codes or `serve_args()` moved, and §9 plus the QA lane's own consumed-contract verification already established that); rewriting the decision log's existing rows to match (rejected: the decision log is APPEND-ONLY — a corrected wording is recorded by a NEW dated row, never by an edit, and this row IS that record). |
| 2026-10-21 | **The CUDA amendment (user directive, 2026-10-21): the fastembed backend uses CUDA when a usable device is present.** Two changes. (1) The dev dependency becomes `fastembed-gpu` (and, transitively, `onnxruntime-gpu`) **in place of** `fastembed`/`onnxruntime`. (2) The engine is constructed with fastembed's own `cuda` parameter, driven by a new `EMBEDDING_FASTEMBED_CUDA` knob (`auto`/`true`/`false`, default `auto`). **AC1 and AC3 are superseded by this row** — their substance was the distribution's name. | The directive is *fastembed must use CUDA if available*. The CPU `onnxruntime` build has **no CUDA execution provider at all**, so with the CPU distribution the directive is unreachable however the engine is constructed; `fastembed-gpu` 0.9.0 provides the same `fastembed/` package and depends on `onnxruntime-gpu` instead, and because the two `fastembed` distributions install the same files they **cannot coexist** — the GPU one replaces the CPU one. **Measured on the development host** (NVIDIA RTX 4070, CUDA UMD 13.4, `libcudnn.so.9`): `fastembed-gpu` + `onnxruntime-gpu` gives a session whose own provider list is `['CUDAExecutionProvider', 'CPUExecutionProvider']` — CUDA genuinely in use — and a three-text embed takes **1.4 ms** against the CPU build's **38.6 ms**, about **27×**. fastembed's `cuda=Device.AUTO` already *means* "use CUDA when available" (it asks `ort.get_available_providers()` and requests CUDA when the provider is present), so the knob **delegates the detection to the library** rather than reimplementing it: `get_available_providers()` is a *build-level* fact — measured, it still lists `CUDAExecutionProvider` with `CUDA_VISIBLE_DEVICES=""` and no device — and ONNX Runtime then falls back to the CPU on its own (*"Falling back to ['CPUExecutionProvider'] and retrying"*, measured), with fastembed emitting a warning. The knob makes that choice **explicit and checkable** without a second, divergent answer to the same question. The `model_version` stamp stays **device-free**: the two providers agree to cosine `0.9999984503` / `0.9999980927` / `0.9999967217` on the same artifact (max absolute difference `3.079e-4`) — about **three times smaller** than the ~1e-3 fastembed-versus-vLLM divergence this ticket already treats as a space boundary — so a device in the stamp would churn a developer's vectors between a GPU box and a laptop for a difference that does not move an ANN result. AC1 and AC3 are superseded because the distribution's name **is** their substance: no implementation of the directive leaves them green, and the repo's mechanism for that is a new dated row naming what it replaces, never a rewrite of the closed verdict. | Keeping `fastembed` (CPU) and asking the operator to swap it by hand (rejected: the directive says the service must use CUDA when available, not that it may be enabled by an undocumented manual step — and the CPU distribution's ONNX Runtime has no CUDA provider to enable); adding `fastembed-gpu` as a second extra alongside the CPU one (rejected: the two distributions install the same files, so uv cannot resolve both and the extra would be unsatisfiable); reimplementing device detection here with a `ctypes` probe of `libcuda.so.1` (rejected: fastembed's own `Device.AUTO` already does the detection, and a probe would be a second, divergent answer to the same question — the fallback it was meant to avoid is a warning ONNX Runtime emits, not a failure); making CUDA a production dependency (rejected: the production path is the vLLM HTTP client; the fastembed backend is dev-only and the production image must carry neither fastembed nor ONNX Runtime); putting the device in the `model_version` stamp (rejected: see the reasoning — the difference is three times smaller than the boundary this ticket already draws, and the stamp would become a function of the deployment rather than of the model); cutting a separate ticket for the amendment (rejected: the user directed that it belong under this ticket — it is the same backend and the same module, and AC1/AC3 are the pins it moves). |
| 2026-10-21 | **AMENDS the pass bar of AC17** — the distinct-`EMBEDDING_FASTEMBED_*` count in `apps/ai/env.example` moves from `4` to `5`. The AC's other four bars are unchanged, and the four pre-amendment knobs it names keep their names, their defaults and their repair rules; the fifth knob is the amendment's own `EMBEDDING_FASTEMBED_CUDA`. | The two bars were mutually unsatisfiable as written. AC21 requires `EMBEDDING_FASTEMBED_CUDA` to appear in `apps/ai/env.example`, and AC17's own regex `EMBEDDING_FASTEMBED_[A-Z_]+` matches that name — so documenting the fifth knob, which §8 of the CUDA amendment requires, takes the distinct count from four to five. The proof is two greps over the same file: `grep -c 'EMBEDDING_FASTEMBED_CUDA' apps/ai/env.example` returns `1` (AC21) and `grep -oE 'EMBEDDING_FASTEMBED_[A-Z_]+' apps/ai/env.example \| sort -u \| wc -l` returns `5`, never `4`. The bar is amended rather than left red, because a bar no implementation can satisfy is not a check. | Leaving the bar at `4` and letting the close fail it (rejected: it would report a defect in an implementation that is correct, and would send the next lane hunting for a knob to remove); documenting the CUDA knob somewhere other than `env.example` (rejected: it breaks AC21 and §8, and `env.example` is where every other fastembed knob is documented); weakening the bar to `≥ 4` (rejected: the bar's value is its exactness — a count of four pinned the knob set exactly, and `≥ 4` would stay green if a knob were dropped). |

## Acceptance criteria

- [x] **AC1** — `apps/ai/pyproject.toml` declares `fastembed-gpu>=0.9.0,<0.10.0` exactly once in the `[project.optional-dependencies].dev` block and exactly once in the `[tool.uv] dev-dependencies` block, and does **not** declare it in `[project] dependencies`. Pass bar: `cd apps/ai && grep -c 'fastembed-gpu>=0.9.0,<0.10.0' pyproject.toml` → exit 0, output `2`; `cd apps/ai && awk '/^\[project\]/,/^\[project.optional-dependencies\]/' pyproject.toml | grep -c 'fastembed'` → exit 1, output `0`; `cd apps/ai && grep -c 'fastembed>=0.9.0,<0.10.0' pyproject.toml` → exit 1, output `0`. **AMENDED 2026-10-21 (the CUDA amendment):** the distribution is `fastembed-gpu` rather than `fastembed` — the CPU distribution's ONNX Runtime has no CUDA execution provider at all, and the two `fastembed` distributions install the same files and cannot coexist.
- [x] **AC2** — `apps/ai/pyproject.toml` sets `requires-python = ">=3.12,<3.14"`. Pass bar: `cd apps/ai && grep -c 'requires-python = ">=3.12,<3.14"' pyproject.toml` → exit 0, output `1`.
- [x] **AC3** — `apps/ai/uv.lock` resolves `fastembed-gpu` to `0.9.0` and `onnxruntime-gpu` to `1.31.0`, contains neither `fastembed` nor `onnxruntime`, and leaves `vllm`, `transformers`, `tokenizers`, `numpy`, `pydantic` and `huggingface-hub` at their pre-change versions (`0.10.0`, `5.19.0`, `0.23.3`, `2.2.6`, `2.10.6`, `1.33.0`). Pass bar: `cd apps/ai && python3 -c "import pathlib,re;s=pathlib.Path('uv.lock').read_text();want={'fastembed-gpu':'0.9.0','onnxruntime-gpu':'1.31.0','vllm':'0.10.0','transformers':'5.19.0','tokenizers':'0.23.3','numpy':'2.2.6','pydantic':'2.10.6','huggingface-hub':'1.33.0'};got={n:(re.search(r'\[\[package\]\]\nname = \"%s\"\nversion = \"([^\"]+)\"'%re.escape(n),s).group(1) if re.search(r'\[\[package\]\]\nname = \"%s\"\nversion = \"([^\"]+)\"'%re.escape(n),s) else None) for n in want};print(got);raise SystemExit(0 if got==want else 1)"` → exit 0, and the printed dict equals the wanted dict; plus `cd apps/ai && grep -cE '^name = "(fastembed|onnxruntime)"$' uv.lock` → exit 1, output `0`. **AMENDED 2026-10-21 (the CUDA amendment):** the two CUDA distributions replace their CPU counterparts; every other row is unchanged (measured by re-locking a copy — two removals, two additions, no other move).
- [x] **AC4** — the production install carries neither fastembed nor ONNX Runtime. Pass bar: `cd apps/ai && out="$(uv export --locked --no-dev --no-hashes)" && ! printf '%s' "$out" | grep -qi 'fastembed\|onnxruntime'` → exit 0. (`--locked` verifies that the lock matches `pyproject.toml`. The bar **chains uv's own exit status**: the export must succeed **and** carry neither fastembed nor onnxruntime, so a **failed** export fails the bar instead of reading green. The earlier `uv export … | grep -ci 'fastembed\|onnxruntime'` form took `grep`'s exit status, not uv's — a failed export produced an empty pipeline whose `grep -c` printed `0` and exited 1, the **same reading** as a successful export, so the bar could not tell a failed export from a clean one. The command carries no absolute temporary path on purpose: `scripts/gate-path-leak.mjs` flags machine-local absolute paths.)
- [x] **AC5** — `EMBEDDING_BACKEND` defaults to `vllm`, accepts `fastembed`, and repairs an unrecognised value to `vllm`. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_backend_defaults_to_vllm" "tests/test_embedding_fastembed.py::test_backend_selects_fastembed" "tests/test_embedding_fastembed.py::test_unknown_backend_falls_back_to_vllm" -q` → exit 0, `3 passed`.
- [x] **AC6** — the fastembed backend serves a 768-dimension vector through `/v1/embeddings` with the OpenAI-shaped envelope. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_returns_768_dim_vector" -q` → exit 0, `1 passed`.
- [x] **AC7** — the fastembed backend's `model_version` differs from the vLLM backend's and names the artifact it loaded. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_model_version_is_distinct_from_vllm" -q` → exit 0, `1 passed`.
- [x] **AC8** — the fastembed backend sends the caller's raw text to the engine: no `query:` prefix and no bge instruction are added. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_sends_raw_text_without_prefix" -q` → exit 0, `1 passed`.
- [x] **AC9** — the fastembed embed call does not block the event loop. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_does_not_block_the_event_loop" -q` → exit 0, `1 passed`.
- [x] **AC10** — the fastembed backend refuses a vector whose width is not 768, with the same code the vLLM path uses for a wrong-width datum. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_rejects_wrong_dimension" -q` → exit 0, `1 passed`.
- [x] **AC11** — `/readyz` reports the fastembed backend ready with no upstream process running. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_readyz_is_ready_without_upstream" -q` → exit 0, `1 passed`.
- [x] **AC12** — the fastembed backend reports `engine-unavailable` (not a traceback) when fastembed cannot be imported. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_missing_engine_is_not_ready" -q` → exit 0, `1 passed`.
- [x] **AC13** — the vLLM path is unchanged: the whole `apps/ai` suite passes, and TKT-106l's two source-scan guards stay green. Pass bar: `cd apps/ai && .venv/bin/python -m pytest -q` → exit 0, reporting **at least 66 passed** — 56 at the cut commit `d4640e5e` plus the ten AC-named tests (AC5 names three distinct node IDs, AC6–AC12 name one each). The 56 is the suite's count at the cut commit, and it is also the count [TKT-106z](../tickets/TKT-106z-adr018b-p-side-embedding-service.md)'s gate row records (`56 passed`), so a reader can check it against either; and `rg -n 'from vllm|import vllm|AsyncLLMEngine|EngineArgs' apps/ai/src/ --glob '!**/src/gen/**'` → exit 1, zero hits; and `rg -n 'INSERT INTO|UPDATE .*SET|asyncpg|psycopg|sqlalchemy|create_async_engine|\.commit\(\)|StoreEmbeddings' apps/ai/src/ --glob '!**/src/gen/**'` → exit 1, zero hits. (The `--glob` pattern is `!**/src/gen/**`, not `!src/gen/**`: ripgrep matches a `--glob` against the path relative to the CWD, so `src/gen/**` never matches `apps/ai/src/gen/` and the exclusion was inert.)
- [x] **AC14** — the model pin still occurs exactly once across `apps/ai/src/`, and that occurrence is in `embedding_service.py`. Pass bar: `rg -l 'BAAI/bge-base-en-v1\.5' apps/ai/src/ --glob '!**/src/gen/**'` → exit 0, exactly one path, and that path is `apps/ai/src/embedding_service.py`.
- [x] **AC15** — the static gates are clean: `ruff` finds nothing and `mypy` (strict) reports no issues. Pass bar: `cd apps/ai && .venv/bin/python -m ruff check .` → exit 0, `All checks passed!`; `cd apps/ai && .venv/bin/python -m mypy src/` → exit 0, `Success: no issues found in 9 source files` (the file count is 8 today plus the one new module).
- [x] **AC16** — the license registry carries the five cleared rows the adoption needs, the adoption lands in the policy's changelog, and the `fastembed` row's scope is explicit. The five rows' **first cell** is exactly `fastembed`, `onnxruntime`, `tokenizers`, `huggingface-hub` and `numpy`; each row carries the version resolved in `apps/ai/uv.lock`, the upstream repo, and the registry's own vocabulary value `cleared` in the **Status** column, with the GREEN/YELLOW/ORANGE/RED **tier in the Notes column** — the registry table has no tier column (the tiers live in a separate table at `license-policy.md:19-24`), and "GREEN" must not appear in the Status column. The `fastembed` row covers the **Python package `fastembed` 0.9.0** from `https://github.com/qdrant/fastembed`; the **Rust crate `fastembed` `7`** already vendored at `apps/parser/Cargo.toml:126` is a **different artefact** at a different version and upstream, and its pre-existing registry gap is **NOT** closed by this ticket. A **dated `## Changelog` entry** in `license-policy.md` names the adoption. Pass bar: `for c in fastembed onnxruntime tokenizers huggingface-hub numpy; do grep -q "^| $c " docs/architecture/license-policy.md || exit 1; done` → exit 0; `for c in fastembed onnxruntime tokenizers huggingface-hub numpy; do grep -q "^| $c " docs/architecture/license-policy.md || exit 1; grep "^| $c " docs/architecture/license-policy.md | awk -F'|' '{s=$5; gsub(/[ \t]/,"",s); if (s!="cleared") exit 1}' || exit 1; done` → exit 0; `for c in fastembed onnxruntime tokenizers huggingface-hub numpy; do grep -q "^| $c " docs/architecture/license-policy.md || exit 1; grep "^| $c " docs/architecture/license-policy.md | awk -F'|' '{if ($8 !~ /GREEN/) exit 1}' || exit 1; done` → exit 0; `grep -E '^- [0-9]{4}-[0-9]{2}-[0-9]{2}:.*fastembed' docs/architecture/license-policy.md` → exit 0, at least one hit; `grep '^| fastembed ' docs/architecture/license-policy.md | grep -q '0\.9\.0'` → exit 0; `grep '^| fastembed ' docs/architecture/license-policy.md | grep -q 'https://github.com/qdrant/fastembed'` → exit 0. (Each of the two `awk` iterations carries a `grep -q … || exit 1` guard **inside** the loop: `awk` over zero matching rows reads zero records and exits 0, so without the guard either loop, run on its own, would read green on a **missing** row. The conjunction with the first check was already sound; the guards make each iteration fail on its own as well.)
- [x] **AC17** — `apps/ai/env.example` and `apps/ai/scripts/dev.sh` document `EMBEDDING_BACKEND` and the `EMBEDDING_FASTEMBED_*` knobs, and `env.example` carries the re-run-the-ingest instruction. Pass bar: `grep -c 'EMBEDDING_BACKEND' apps/ai/env.example` → exit 0, output ≥ 1; `grep -oE 'EMBEDDING_FASTEMBED_[A-Z_]+' apps/ai/env.example | sort -u | wc -l` → exit 0, output `5`; `grep -c 'EMBEDDING_BACKEND' apps/ai/scripts/dev.sh` → exit 0, output ≥ 1; `grep -c 'EMBEDDING_FASTEMBED' apps/ai/scripts/dev.sh` → exit 0, output ≥ 4; `grep -qiE 're-run|re-embed|cmd/sync' apps/ai/env.example` → exit 0, at least one hit. **AMENDED 2026-10-21 (the CUDA amendment):** the count is `5`, not `4` — the amendment adds the fifth knob `EMBEDDING_FASTEMBED_CUDA` to `env.example` (AC21), and the two bars cannot both hold as they stood: AC17's own regex `EMBEDDING_FASTEMBED_[A-Z_]+` matches the new knob's name, so documenting it — which §8 of the amendment requires — takes the distinct count from four to five. The four pre-amendment knobs keep their names, their defaults and their repair rules, and the AC's other four bars are unchanged. See the Decision log row of 2026-10-21, "AMENDS the pass bar of AC17".

### The CUDA amendment's acceptance criteria (added 2026-10-21)

The four tests below live in `apps/ai/tests/test_embedding_fastembed_cuda.py` and are **plain
module-level functions**, not methods of a class — the same rule the rest of this ticket's
acceptance criteria use, because the bars address them by node ID.

- [x] **AC18** — `EMBEDDING_FASTEMBED_CUDA` defaults to `auto`, accepts `auto`/`true`/`false` case-insensitively, and repairs an unrecognised value to `auto`. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed_cuda.py::test_cuda_knob_defaults_to_auto" "tests/test_embedding_fastembed_cuda.py::test_cuda_knob_accepts_the_three_values" "tests/test_embedding_fastembed_cuda.py::test_unknown_cuda_knob_falls_back_to_auto" -q` → exit 0, `3 passed`.
- [x] **AC19** — the backend passes the **mapped** `cuda` value to the engine: `auto` → `Device.AUTO`, `true` → `Device.CUDA`, `false` → `Device.CPU`. Pass bar: `cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed_cuda.py::test_the_configured_cuda_value_reaches_the_engine" -q` → exit 0, `1 passed`.
- [x] **AC20** — the license registry carries cleared rows for `fastembed-gpu` and `onnxruntime-gpu`, with `cleared` in the Status column, the tier in the Notes column, the resolved version and the upstream repo; a dated Changelog entry names the adoption; and **this ticket's five existing rows are untouched**. Pass bar: `for c in fastembed-gpu onnxruntime-gpu; do grep -q "^| $c " docs/architecture/license-policy.md || exit 1; grep "^| $c " docs/architecture/license-policy.md | awk -F'|' '{s=$5; gsub(/[ \t]/,"",s); if (s!="cleared") exit 1}' || exit 1; grep "^| $c " docs/architecture/license-policy.md | awk -F'|' '{if ($8 !~ /GREEN/) exit 1}' || exit 1; done` → exit 0; `grep -E '^- [0-9]{4}-[0-9]{2}-[0-9]{2}:.*fastembed-gpu' docs/architecture/license-policy.md` → exit 0, at least one hit; `grep '^| fastembed-gpu ' docs/architecture/license-policy.md | grep -q '0\.9\.0'` → exit 0; `grep '^| onnxruntime-gpu ' docs/architecture/license-policy.md | grep -q '1\.31\.0'` → exit 0; **and** `for c in fastembed onnxruntime tokenizers huggingface-hub numpy; do grep -q "^| $c " docs/architecture/license-policy.md || exit 1; done` → exit 0 (this ticket's own AC16 bar, still green).
- [x] **AC21** — `apps/ai/env.example` and `apps/ai/scripts/dev.sh` document `EMBEDDING_FASTEMBED_CUDA` and its three values. Pass bar: `grep -c 'EMBEDDING_FASTEMBED_CUDA' apps/ai/env.example` → exit 0, output ≥ 1; `grep -c 'EMBEDDING_FASTEMBED_CUDA' apps/ai/scripts/dev.sh` → exit 0, output ≥ 1.
- [x] **AC22** — `apps/ai/src/embedding_service.py`'s module docstring records the GPU posture accurately: the production path keeps its CPU posture, the dev-only fastembed backend uses CUDA when a device is present, and the superseded *"no GPU exists anywhere in this tree"* sentence is gone. Pass bar: `grep -qi 'no GPU exists anywhere in this tree' apps/ai/src/embedding_service.py` → exit 1; `grep -ci 'cuda' apps/ai/src/embedding_service.py` → exit 0, output ≥ 1.
- [x] **AC23** — the vLLM path is unchanged and the whole `apps/ai` suite passes after the amendment: the suite exits 0 reporting **at least 95 passed** (the 91 at this ticket's first close, plus the four AC-named CUDA tests), and this ticket's two source-scan guards stay green. Pass bar: `cd apps/ai && .venv/bin/python -m pytest -q` → exit 0, reporting at least 95 passed; `rg -n 'from vllm|import vllm|AsyncLLMEngine|EngineArgs' apps/ai/src/ --glob '!**/src/gen/**'` → exit 1, zero hits; `rg -n 'INSERT INTO|UPDATE .*SET|asyncpg|psycopg|sqlalchemy|create_async_engine|\.commit\(\)|StoreEmbeddings' apps/ai/src/ --glob '!**/src/gen/**'` → exit 1, zero hits.

## Verification

**Testing gate run — backend-testing, 2026-10-21 (the CUDA amendment cycle; non-author verifier — the
implementation was written by `backend-dev`).** Every bar below is the ticket's OWN command, run
verbatim against the working tree at HEAD `f9f347b1` (which carries the amendment's six commits:
`7c4164e5` the distribution swap, `23b2f5cd` the CUDA-aware backend, `a60faed7` the tests,
`6e2f4cea` the docs, `2ea9cac1` the license registry, `4e4d1ce9` the manifest rows, and `4c8ab8c2`
the amendment commit itself). **VERDICT: GREEN** — the suite is green at 95 passed, all
TWENTY-THREE acceptance-criteria pass bars pass, the house-rule-5 constraints hold, and the CUDA
mapping is pinned by a mutation harness (four mutants, four kills). The coverage assessment at the
end of this section records SEVEN branches the amendment's tests do not pin; those are TEST gaps,
not code defects, and none of them makes an AC bar red.

*(This section replaces the first cycle's gate evidence. That cycle's record is preserved in the
`## Audit` table's `backend-testing` row (`b48e25e7`) and in the close-verdict row beneath it — no
evidence is lost by the replacement.)*

### The suite — `cd apps/ai && .venv/bin/python -m pytest -q`

```
$ cd apps/ai && .venv/bin/python -m pytest -q
........................................................................ [ 75%]
.......................                                                  [100%]
95 passed in 1.54s
exit=0
```

**95 passed — exactly the AC23 floor** (the 91 at this ticket's first close, plus the four AC-named
CUDA tests). Three further runs of the same command produced `95 passed in 1.51s`, `95 passed in
1.52s` and `95 passed in 1.54s`: byte-identical apart from the timing line, so the green is
deterministic, not a flake.

### The CUDA module, per test — `cd apps/ai && .venv/bin/python -m pytest tests/test_embedding_fastembed_cuda.py -v`

```
$ cd apps/ai && .venv/bin/python -m pytest tests/test_embedding_fastembed_cuda.py -v
============================= test session starts ==============================
platform linux -- Python 3.13.1, pytest-8.3.5, pluggy-1.6.0 -- <repo-root>/apps/ai/.venv/bin/python
cachedir: .pytest_cache
rootdir: <repo-root>/apps/ai
configfile: pyproject.toml
plugins: anyio-4.15.1, asyncio-0.23.8
asyncio: mode=Mode.STRICT
collecting ... collected 4 items

tests/test_embedding_fastembed_cuda.py::test_cuda_knob_defaults_to_auto PASSED [ 25%]
tests/test_embedding_fastembed_cuda.py::test_cuda_knob_accepts_the_three_values PASSED [ 50%]
tests/test_embedding_fastembed_cuda.py::test_unknown_cuda_knob_falls_back_to_auto PASSED [ 75%]
tests/test_embedding_fastembed_cuda.py::test_the_configured_cuda_value_reaches_the_engine PASSED [100%]

============================== 4 passed in 1.05s ===============================
exit=0
```

(The interpreter path and `rootdir` in the session header are machine-local and are redacted; every
COMMAND, EXIT CODE and verdict below is verbatim.)

### The new module and the vLLM client, together — `cd apps/ai && .venv/bin/python -m pytest tests/test_embedding_fastembed.py tests/test_embedding_service.py -q`

```
$ cd apps/ai && .venv/bin/python -m pytest tests/test_embedding_fastembed.py tests/test_embedding_service.py -q
................................................................         [100%]
64 passed in 1.42s
exit=0
```

### AC1 — the CUDA-enabled distribution, in the two dev blocks and never in `[project] dependencies`

```
$ cd apps/ai && grep -c 'fastembed-gpu>=0.9.0,<0.10.0' pyproject.toml
2
exit=0

$ cd apps/ai && awk '/^\[project\]/,/^\[project.optional-dependencies\]/' pyproject.toml | grep -c 'fastembed'
0
exit=1

$ cd apps/ai && grep -c 'fastembed>=0.9.0,<0.10.0' pyproject.toml
0
exit=1
```

All three bars match the amended AC1's pins exactly (`2`, then `0`/exit `1`, then `0`/exit `1`).

### AC2 — the `requires-python` narrowing

```
$ cd apps/ai && grep -c 'requires-python = ">=3.12,<3.14"' pyproject.toml
1
exit=0
```

### AC3 — the `uv.lock` resolution

```
$ cd apps/ai && python3 -c "import pathlib,re;s=pathlib.Path('uv.lock').read_text();want={'fastembed-gpu':'0.9.0','onnxruntime-gpu':'1.31.0','vllm':'0.10.0','transformers':'5.19.0','tokenizers':'0.23.3','numpy':'2.2.6','pydantic':'2.10.6','huggingface-hub':'1.33.0'};got={n:(re.search(r'\[\[package\]\]\nname = \"%s\"\nversion = \"([^\"]+)\"'%re.escape(n),s).group(1) if re.search(r'\[\[package\]\]\nname = \"%s\"\nversion = \"([^\"]+)\"'%re.escape(n),s) else None) for n in want};print(got);raise SystemExit(0 if got==want else 1)"
{'fastembed-gpu': '0.9.0', 'onnxruntime-gpu': '1.31.0', 'vllm': '0.10.0', 'transformers': '5.19.0', 'tokenizers': '0.23.3', 'numpy': '2.2.6', 'pydantic': '2.10.6', 'huggingface-hub': '1.33.0'}
exit=0

$ cd apps/ai && grep -cE '^name = "(fastembed|onnxruntime)"$' uv.lock
0
exit=1
```

The printed dict EQUALS the wanted dict, and the CPU `fastembed` and CPU `onnxruntime` are absent.
`git diff 670a60d2 HEAD -- apps/ai/uv.lock` shows the amendment's lock delta as **exactly two
removals and two additions** (`fastembed` → `fastembed-gpu`, `onnxruntime` → `onnxruntime-gpu`) and
**no other move** — `vllm`, `transformers`, `tokenizers`, `numpy`, `pydantic` and `huggingface-hub`
are not in the diff at all.

### AC4 — the production install carries neither fastembed nor ONNX Runtime

```
$ cd apps/ai && out="$(uv export --locked --no-dev --no-hashes)" && ! printf '%s' "$out" | grep -qi 'fastembed\|onnxruntime'
warning: The `tool.uv.dev-dependencies` field (used in `pyproject.toml`) is deprecated and will be removed in a future release; use `dependency-groups.dev` instead
Resolved 161 packages in 19ms
exit=0
```

The export itself SUCCEEDED (161 packages resolved) — the bar chains uv's own exit status, so this
is a clean export, not an empty one. **Non-vacuity check:** the same export WITH the dev extra
carries 16 `fastembed|onnxruntime` lines, so the negative is a real absence and not an inert
pattern. The GPU distribution is **dev-only**: the production image (`uv sync --frozen --no-dev`)
still carries neither fastembed nor ONNX Runtime.

### AC5 — the backend selector

```
$ cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_backend_defaults_to_vllm" "tests/test_embedding_fastembed.py::test_backend_selects_fastembed" "tests/test_embedding_fastembed.py::test_unknown_backend_falls_back_to_vllm" -q
...                                                                      [100%]
3 passed in 0.55s
exit=0
```

### AC6 — the 768-dimension vector through `/v1/embeddings`

```
$ cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_returns_768_dim_vector" -q
.                                                                        [100%]
1 passed in 0.54s
exit=0
```

### AC7 — the `model_version` stamp is distinct from the vLLM one

```
$ cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_model_version_is_distinct_from_vllm" -q
.                                                                        [100%]
1 passed in 0.53s
exit=0
```

### AC8 — the caller's raw text reaches the engine undecorated

```
$ cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_sends_raw_text_without_prefix" -q
.                                                                        [100%]
1 passed in 0.56s
exit=0
```

### AC9 — the embed call does not block the event loop

```
$ cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_does_not_block_the_event_loop" -q
.                                                                        [100%]
1 passed in 0.75s
exit=0
```

### AC10 — a wrong-width vector is refused with the vLLM path's own code

```
$ cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_rejects_wrong_dimension" -q
.                                                                        [100%]
1 passed in 0.54s
exit=0
```

### AC11 — `/readyz` is ready with no upstream process running

```
$ cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_readyz_is_ready_without_upstream" -q
.                                                                        [100%]
1 passed in 0.55s
exit=0
```

### AC12 — an unimportable fastembed is a reason string, never a traceback

```
$ cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed.py::test_fastembed_missing_engine_is_not_ready" -q
.                                                                        [100%]
1 passed in 0.54s
exit=0
```

### AC13 — the vLLM path is unchanged: the whole suite plus the two source-scan guards

```
$ cd apps/ai && .venv/bin/python -m pytest -q
........................................................................ [ 75%]
.......................                                                  [100%]
95 passed in 1.52s
exit=0

$ rg -n 'from vllm|import vllm|AsyncLLMEngine|EngineArgs' apps/ai/src/ --glob '!**/src/gen/**'
exit=1
(zero hits)

$ rg -n 'INSERT INTO|UPDATE .*SET|asyncpg|psycopg|sqlalchemy|create_async_engine|\.commit\(\)|StoreEmbeddings' apps/ai/src/ --glob '!**/src/gen/**'
exit=1
(zero hits)
```

`95 passed` clears the ticket's `≥ 66` floor. Both source-scan guards exit `1` with ZERO hits, as
the ticket pins.

### AC14 — the model pin occurs exactly once, in `embedding_service.py`

```
$ rg -l 'BAAI/bge-base-en-v1\.5' apps/ai/src/ --glob '!**/src/gen/**'
apps/ai/src/embedding_service.py
exit=0
```

EXACTLY ONE path, and it is the expected one.

### AC15 — the static gates

```
$ cd apps/ai && .venv/bin/python -m ruff check .
warning: The top-level linter settings are deprecated in favour of their counterparts in the `lint` section. Please update the following options in `pyproject.toml`:
  - 'ignore' -> 'lint.ignore'
  - 'select' -> 'lint.select'
All checks passed!
exit=0

$ cd apps/ai && .venv/bin/python -m mypy src/
Success: no issues found in 9 source files
exit=0
```

The file count is `9` — the 8 the ticket predicts plus the one new module (`embedding_fastembed.py`).

### AC16 — the license registry: SIX checks

```
$ for c in fastembed onnxruntime tokenizers huggingface-hub numpy; do grep -q "^| $c " docs/architecture/license-policy.md || exit 1; done
exit=0

$ for c in fastembed onnxruntime tokenizers huggingface-hub numpy; do grep -q "^| $c " docs/architecture/license-policy.md || exit 1; grep "^| $c " docs/architecture/license-policy.md | awk -F'|' '{s=$5; gsub(/[ \t]/,"",s); if (s!="cleared") exit 1}' || exit 1; done
exit=0

$ for c in fastembed onnxruntime tokenizers huggingface-hub numpy; do grep -q "^| $c " docs/architecture/license-policy.md || exit 1; grep "^| $c " docs/architecture/license-policy.md | awk -F'|' '{if ($8 !~ /GREEN/) exit 1}' || exit 1; done
exit=0

$ grep -E '^- [0-9]{4}-[0-9]{2}-[0-9]{2}:.*fastembed' docs/architecture/license-policy.md
- 2026-10-21: **fastembed dev-only embedding backend (TKT-288)** — added five registry rows for the adoption: `fastembed` 0.9.0 (Apache-2.0), `onnxruntime` 1.31.0 (MIT), `tokenizers` 0.23.3 (Apache-2.0), `huggingface-hub` 1.33.0 (Apache-2.0) and `numpy` 2.2.6 (BSD-3-Clause). Every tier GREEN, no waiver. fastembed is pinned `fastembed>=0.9.0,<0.10.0` in the `apps/ai` dev extra ONLY, so the production image (`uv sync --frozen --no-dev`) carries neither fastembed nor ONNX Runtime. The lock takes `huggingface-hub` from 2.2.0 to 1.33.0 (fastembed's own `>=0.20,<2.0` pin) and leaves `vllm` 0.10.0, `transformers` 5.19.0, `tokenizers` 0.23.3, `numpy` 2.2.6 and `pydantic` 2.10.6 at their pre-change versions. The artefact adopted here is the PYTHON package `fastembed` 0.9.0; the Rust crate `fastembed` 7 already vendored at `apps/parser/Cargo.toml:126` is a different artefact and its pre-existing registry gap is NOT closed by TKT-288.
- 2026-10-21: **fastembed-gpu and onnxruntime-gpu — the CUDA-enabled distributions (TKT-288's CUDA amendment)** — added two registry rows for the two distributions the CUDA amendment actually installs: `fastembed-gpu` 0.9.0 (Apache-2.0) and `onnxruntime-gpu` 1.31.0 (MIT). Every tier GREEN, no waiver. `fastembed-gpu` provides the same `fastembed/` package as the `fastembed` row above but depends on `onnxruntime-gpu`, whose ONNX Runtime build carries the CUDA execution provider — the CPU `onnxruntime` build carries none — and the two `fastembed` distributions install the same files, so the GPU one REPLACES the CPU one in the `apps/ai` dev extra. The lock delta is exactly two removals and two additions: `fastembed` 0.9.0 and `onnxruntime` 1.31.0 are absent, `fastembed-gpu` 0.9.0 and `onnxruntime-gpu` 1.31.0 are present, and `vllm` 0.10.0, `transformers` 5.19.0, `tokenizers` 0.23.3, `numpy` 2.2.6, `pydantic` 2.10.6 and `huggingface-hub` 1.33.0 stay where they were. Both distributions stay dev-only, so the production image (`uv sync --frozen --no-dev`) still carries neither fastembed nor ONNX Runtime. The five rows the first adoption added are edited in NO way.
exit=0

$ grep '^| fastembed ' docs/architecture/license-policy.md | grep -q '0\.9\.0'
exit=0

$ grep '^| fastembed ' docs/architecture/license-policy.md | grep -q 'https://github.com/qdrant/fastembed'
exit=0
```

All SIX exit `0`. The third bar is the one that proves the tier is in the NOTES column and not the
Status column: field `$5` is `cleared` and field `$8` carries `GREEN`, so the two cannot be
confused. The changelog bar now returns **two** dated entries — the first adoption's and the CUDA
amendment's.

### AC17 — the knob's documentation: FIVE checks (the distinct count is `5`, amended)

```
$ grep -c 'EMBEDDING_BACKEND' apps/ai/env.example
2
exit=0

$ grep -oE 'EMBEDDING_FASTEMBED_[A-Z_]+' apps/ai/env.example | sort -u | wc -l
5
exit=0
(the five: EMBEDDING_FASTEMBED_BATCH_SIZE, EMBEDDING_FASTEMBED_CACHE_DIR,
 EMBEDDING_FASTEMBED_CUDA, EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY,
 EMBEDDING_FASTEMBED_THREADS)

$ grep -c 'EMBEDDING_BACKEND' apps/ai/scripts/dev.sh
1
exit=0

$ grep -c 'EMBEDDING_FASTEMBED' apps/ai/scripts/dev.sh
6
exit=0

$ grep -qiE 're-run|re-embed|cmd/sync' apps/ai/env.example
exit=0
```

All FIVE exit `0`, and the distinct count is `5` — the AMENDED pin, the fifth knob being
`EMBEDDING_FASTEMBED_CUDA` the amendment adds. The `dev.sh` count rose from `4` to `6` because the
amendment's entry is two lines (a comment line naming the knob plus the variable itself); the bar's
pin is `≥ 4`, so it stays green.

### AC18 — the CUDA knob's default, its three values, and the repair rule

```
$ cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed_cuda.py::test_cuda_knob_defaults_to_auto" "tests/test_embedding_fastembed_cuda.py::test_cuda_knob_accepts_the_three_values" "tests/test_embedding_fastembed_cuda.py::test_unknown_cuda_knob_falls_back_to_auto" -q
...                                                                      [100%]
3 passed in 0.52s
exit=0
```

### AC19 — the mapped `Device` reaches the engine

```
$ cd apps/ai && .venv/bin/python -m pytest "tests/test_embedding_fastembed_cuda.py::test_the_configured_cuda_value_reaches_the_engine" -q
.                                                                        [100%]
1 passed in 0.92s
exit=0
```

### AC20 — the license registry's two GPU rows, and the five original rows untouched

```
$ for c in fastembed-gpu onnxruntime-gpu; do grep -q "^| $c " docs/architecture/license-policy.md || exit 1; grep "^| $c " docs/architecture/license-policy.md | awk -F'|' '{s=$5; gsub(/[ \t]/,"",s); if (s!="cleared") exit 1}' || exit 1; grep "^| $c " docs/architecture/license-policy.md | awk -F'|' '{if ($8 !~ /GREEN/) exit 1}' || exit 1; done
exit=0

$ grep -E '^- [0-9]{4}-[0-9]{2}-[0-9]{2}:.*fastembed-gpu' docs/architecture/license-policy.md
- 2026-10-21: **fastembed-gpu and onnxruntime-gpu — the CUDA-enabled distributions (TKT-288's CUDA amendment)** — added two registry rows for the two distributions the CUDA amendment actually installs: `fastembed-gpu` 0.9.0 (Apache-2.0) and `onnxruntime-gpu` 1.31.0 (MIT). Every tier GREEN, no waiver. `fastembed-gpu` provides the same `fastembed/` package as the `fastembed` row above but depends on `onnxruntime-gpu`, whose ONNX Runtime build carries the CUDA execution provider — the CPU `onnxruntime` build carries none — and the two `fastembed` distributions install the same files, so the GPU one REPLACES the CPU one in the `apps/ai` dev extra. The lock delta is exactly two removals and two additions: `fastembed` 0.9.0 and `onnxruntime` 1.31.0 are absent, `fastembed-gpu` 0.9.0 and `onnxruntime-gpu` 1.31.0 are present, and `vllm` 0.10.0, `transformers` 5.19.0, `tokenizers` 0.23.3, `numpy` 2.2.6, `pydantic` 2.10.6 and `huggingface-hub` 1.33.0 stay where they were. Both distributions stay dev-only, so the production image (`uv sync --frozen --no-dev`) still carries neither fastembed nor ONNX Runtime. The five rows the first adoption added are edited in NO way.
exit=0

$ grep '^| fastembed-gpu ' docs/architecture/license-policy.md | grep -q '0\.9\.0'
exit=0

$ grep '^| onnxruntime-gpu ' docs/architecture/license-policy.md | grep -q '1\.31\.0'
exit=0

$ for c in fastembed onnxruntime tokenizers huggingface-hub numpy; do grep -q "^| $c " docs/architecture/license-policy.md || exit 1; done
exit=0
```

All FIVE exit `0` — the two new rows carry `cleared` in the Status column and `GREEN` in the Notes
column, the changelog names the adoption, both resolved versions match the lock, and the five
original rows are still present (the amendment's own registry diff is three added lines and no
edited line).

### AC21 — `EMBEDDING_FASTEMBED_CUDA` is documented in both places

```
$ grep -c 'EMBEDDING_FASTEMBED_CUDA' apps/ai/env.example
1
exit=0

$ grep -c 'EMBEDDING_FASTEMBED_CUDA' apps/ai/scripts/dev.sh
2
exit=0
```

### AC22 — the module docstring's GPU posture

```
$ grep -qi 'no GPU exists anywhere in this tree' apps/ai/src/embedding_service.py
exit=1
(the superseded sentence is gone)

$ grep -ci 'cuda' apps/ai/src/embedding_service.py
18
exit=0
```

The first bar exits `1` (the sentence is absent) and the second exits `0` with 18 hits. The
replacement paragraph states both halves: the **production** path keeps its CPU posture, and the
**dev-only** fastembed backend selects a CUDA device when the runtime offers one and a device is
usable.

### AC23 — the whole suite plus the two source-scan guards, after the amendment

```
$ cd apps/ai && .venv/bin/python -m pytest -q
........................................................................ [ 75%]
.......................                                                  [100%]
95 passed in 1.57s
exit=0

$ rg -n 'from vllm|import vllm|AsyncLLMEngine|EngineArgs' apps/ai/src/ --glob '!**/src/gen/**'
exit=1
(zero hits)

$ rg -n 'INSERT INTO|UPDATE .*SET|asyncpg|psycopg|sqlalchemy|create_async_engine|\.commit\(\)|StoreEmbeddings' apps/ai/src/ --glob '!**/src/gen/**'
exit=1
(zero hits)
```

`95 passed` — exactly the `≥ 95` floor, and `95 = 91 + 4` (the first close's 91 plus the four
AC-named CUDA tests).

### Mutation assessment — is the CUDA mapping really pinned, or is the green a tautology?

The `model=` seam injects a **built** engine, so it cannot observe constructor arguments. The
amendment's fourth test therefore drives the **public `start()` path** with the engine **class**
replaced by a recording stub (`StubFastEmbedEngineFactory` in `apps/ai/tests/fastembed_stubs.py`),
asserts `factory.kwargs["cuda"] is Device.AUTO / Device.CUDA / Device.CPU`, and then re-injects the
built stub through the `model=` seam. That mechanism is sound **only if it is sensitive** — so it
was measured, not assumed.

Fourteen mutants were applied to an **out-of-repo scratch copy** of `apps/ai` (the repo tree was
never edited; the harness lives outside the repo and the copy is restored to pristine after every
run). Each mutant rewrites one mapping expression and re-runs the CUDA test file. A mutant is
**KILLED** when the suite goes red.

```
=== BASELINE (unmutated scratch copy) ===
....                                                                     [100%]
4 passed in 0.99s
exit=0

=== MUTANT M1 always-AUTO -> KILLED (exit=1) ===
E           AssertionError: assert <Device.AUTO: 'auto'> is <Device.CUDA: 'cuda'>
tests/test_embedding_fastembed_cuda.py:81: AssertionError
1 failed, 3 passed in 1.07s

=== MUTANT M2 always-CUDA -> KILLED (exit=1) ===
E           AssertionError: assert <Device.CUDA: 'cuda'> is <Device.AUTO: 'auto'>
tests/test_embedding_fastembed_cuda.py:81: AssertionError
1 failed, 3 passed in 1.01s

=== MUTANT M3 true/false swapped -> KILLED (exit=1) ===
E           AssertionError: assert <Device.CPU: 'cpu'> is <Device.CUDA: 'cuda'>
tests/test_embedding_fastembed_cuda.py:81: AssertionError
1 failed, 3 passed in 1.04s

=== MUTANT M4 cuda kwarg dropped -> KILLED (exit=1) ===
E           KeyError: 'cuda'
tests/test_embedding_fastembed_cuda.py:81: KeyError
1 failed, 3 passed in 1.01s

=== AC19 test alone, per mutant ===
--- M1 always-AUTO: KILLED (exit=1)      --- M2 always-CUDA: KILLED (exit=1)
--- M3 true/false swapped: KILLED (exit=1)  --- M4 cuda kwarg dropped: KILLED (exit=1)
```

**The four mutants the brief named are all KILLED, and each is killed by the AC19 test ALONE** —
so the kill is carried by the mapping assertion, not by a neighbouring test. The mapping is
genuinely pinned.

The three config-level CUDA tests are **real, not tautologies** — each is killed by a mutant that
breaks only its own property:

```
--- M5  _cuda_env always returns 'auto' (the whitelist is ignored) -> KILLED (exit=1)
    FAILED tests/test_embedding_fastembed_cuda.py::test_cuda_knob_accepts_the_three_values
--- M6  _cuda_env does not repair an unknown value                   -> KILLED (exit=1)
    FAILED tests/test_embedding_fastembed_cuda.py::test_unknown_cuda_knob_falls_back_to_auto
--- M7  _cuda_env does not case-fold                                  -> KILLED (exit=1)
    FAILED tests/test_embedding_fastembed_cuda.py::test_cuda_knob_accepts_the_three_values
--- M10 the from_env fallback is 'false' instead of 'auto'            -> KILLED (exit=1)
    FAILED tests/test_embedding_fastembed_cuda.py::test_cuda_knob_defaults_to_auto
    FAILED tests/test_embedding_fastembed_cuda.py::test_unknown_cuda_knob_falls_back_to_auto
--- M13 the config-level 'true'/'false' entries are swapped           -> KILLED (exit=1)
    FAILED tests/test_embedding_fastembed_cuda.py::test_cuda_knob_accepts_the_three_values
--- M14 'false' is dropped from the config whitelist                  -> KILLED (exit=1)
    FAILED tests/test_embedding_fastembed_cuda.py::test_cuda_knob_accepts_the_three_values
```

TWO mutants SURVIVE, and they are recorded in the coverage assessment below (G1 and G2) — they are
**test gaps, not code defects**: the shipped `_cuda_env` trims and the shipped dataclass default is
`"auto"`, so the shipped code is right on both counts.

### The changed pre-existing test — `test_start_builds_the_engine_in_the_background`

The amendment replaced the whole `fastembed` module with a `types.ModuleType` stand-in; the new
`from fastembed.common.types import Device` import inside the backend's construction made that
stand-in insufficient (a fake module is not a package, so it hid the submodule). The amendment
therefore replaced **only the `TextEmbedding` class**:

```
-        fake_module = types.ModuleType("fastembed")
-        fake_module.TextEmbedding = _fake_text_embedding  # type: ignore[attr-defined]
-        monkeypatch.setitem(sys.modules, "fastembed", fake_module)
+        import fastembed
+
+        monkeypatch.setattr(fastembed, "TextEmbedding", _fake_text_embedding)
```

**No assertion was changed** — the diff touches the import, the monkeypatch and the docstring only.
The test still asserts exactly what it claimed: `state.reason == "loading"` and
`state.ready is False` immediately after `await service.start()` returns, then a bounded poll for
`service.is_ready`, then `load_state().reason == "ready"`.

**It did not lose its teeth — measured, not argued.** Two mutants were applied to the background
construction in the scratch copy:

```
--- M11 the background construction is moved INLINE (start() would return 'ready') -> KILLED (exit=1)
    FAILED tests/test_embedding_fastembed.py::TestFastEmbedService::test_start_builds_the_engine_in_the_background
    (AssertionError at test_embedding_fastembed.py:447 — the `state.reason == "loading"` assertion)
--- M12 the construction runs INLINE on the event loop (no asyncio.to_thread)       -> SURVIVED (exit=0)
```

M11 is the property the test exists to protect — the build is in the **background**, not inline —
and the amended test still kills it. M12 survives: the test proves the build is **deferred**, but
does not assert that it ran on a **worker thread**. That assertion never existed (it is a
pre-existing gap, not a loss from the amendment), and it is recorded below as G7.

One behavioural consequence of the amendment's change is worth stating plainly: the amended test
imports the **real** `fastembed` package (at call time, inside the test function — not at
collection time), so it now requires the dev extra to be installed. That is the correct trade for
a test whose whole point is to exercise the real `fastembed.common.types` import path, and it costs
no download: the real `TextEmbedding` class is never constructed, the patched class is.

### The vLLM path — unchanged by the amendment

Verified against the tree, not inferred:

```
$ git diff --stat 670a60d2 HEAD -- apps/ai docs/architecture
 apps/ai/env.example                            |  7 ++
 apps/ai/pyproject.toml                         | 12 ++--
 apps/ai/scripts/dev.sh                         |  3 +
 apps/ai/src/embedding_fastembed.py             | 40 ++++++++++-
 apps/ai/src/embedding_service.py               | 57 ++++++++++++++--
 apps/ai/tests/fastembed_stubs.py               | 20 ++++++
 apps/ai/tests/test_embedding_fastembed.py      | 16 +++--
 apps/ai/tests/test_embedding_fastembed_cuda.py | 93 ++++++++++++++++
 apps/ai/uv.lock                                | 38 +++++------
 docs/architecture/license-policy.md            |  3 +
 10 files changed, 252 insertions(+), 37 deletions(-)
```

`apps/ai/tests/test_embedding_service.py` — the vLLM client's own test file — is **not** in the
diff. The `embedding_service.py` diff is **only** the docstring's GPU paragraph, the new
`EmbeddingCudaName` type, the `_EMBEDDING_CUDA_SELECTIONS` map, the `_cuda_env` helper, the new
`fastembed_cuda` dataclass field and the one new `from_env` line. Measured:

- `class EmbeddingService(EmbeddingBackend):`'s **body is byte-identical** to the pre-amendment
  commit — 8632 bytes on both sides, `IDENTICAL: True`;
- `serve_args()`, `_probe_health()` and the `EMBEDDING_MODEL_ID` pin are byte-identical;
- the vLLM path's own env knobs are unchanged — the new field is read by the **fastembed** backend
  only, and it defaults to `auto`, which the vLLM path never reads.

### House rule 5 — no server, no socket, no weights, no Hub call, no GPU

```
$ PYTHONPATH=<scratch-dir> .venv/bin/python -m pytest -p nosock -q
........................................................................ [ 75%]
.......................                                                  [100%]
95 passed in 1.56s
exit=0
```

The `nosock` plugin replaces `socket.socket.connect` / `connect_ex` / `socket.create_connection`
with functions that RAISE. The WHOLE suite — 95 tests, including all four of the amendment's — is
GREEN with every outbound socket blocked, so no test opens a socket, no test reaches the Hugging
Face Hub and no test downloads weights.

```
$ diff <fastembed-cache-before> <fastembed-cache-after>   # file list + size + mtime
IDENTICAL — diff exit 0

$ diff <hf-hub-cache-before> <hf-hub-cache-after>
IDENTICAL — diff exit 0

$ ls -d <home>/.cache/huggingface/hub/*Qdrant*
zsh: no matches found: <home>/.cache/huggingface/hub/*Qdrant*
```

Both caches are **byte-for-byte unchanged** across the run, and the Hugging Face hub cache contains
**no** `Qdrant/bge-base-en-v1.5-onnx-Q` artefact at all. The fastembed cache directory (the
platform temp dir) *does* hold that artefact — but every file in it carries an mtime of
**13:15:22**, which is the **implementing lane's own** earlier measurement (the amendment's
commits land at 13:35 and later). It pre-dates this gate and was not touched by it: the cache
snapshot taken immediately before this run and the one taken immediately after it are identical.

**No GPU is required** — the suite is green with the device hidden:

```
$ CUDA_VISIBLE_DEVICES="" .venv/bin/python -m pytest -q
........................................................................ [ 75%]
.......................                                                  [100%]
95 passed in 1.65s
exit=0
```

**No server is started**: the suite drives the FastAPI object in-process through
`httpx.ASGITransport`, and a grep for `subprocess`, `Popen`, `uvicorn.run` and `socket.` across
`apps/ai/src/` and `apps/ai/tests/` returns no process starter at all.

**The fastembed import is still genuinely lazy**, proven two ways:

```
$ grep -n '^import fastembed\|^from fastembed' src/*.py
exit=1
(zero module-level imports — the only two are inside functions:
 src/embedding_fastembed.py:98  `from fastembed.common.types import Device`
 src/embedding_fastembed.py:171 `from fastembed import TextEmbedding`)

$ PYTHONPATH=src/gen .venv/bin/python -c "import src.app; print('fastembed' in sys.modules, 'onnxruntime' in sys.modules)"
src.app imported OK
False False
```

Importing the composition root — which imports `embedding_fastembed` at module scope, exactly as
the ticket's §4 requires — pulls in NEITHER `fastembed` NOR `onnxruntime`.

### Coverage assessment — what the amendment's four tests pin, and what they do not

**What they genuinely pin.** The `Device` mapping is pinned in all three directions (M1, M2, M3,
M4, and the two config-level mutants M13, M14); the knob's default, its three values, its
case-insensitivity and its repair rule are pinned (M5, M6, M7, M10); the `cuda` **kwarg name** is
pinned (M4 — a renamed or dropped kwarg is a `KeyError`); and the `model=` injection seam is proven
untouched by the amendment (the test re-injects the stub it built and asserts the service comes up
`ready`).

**SEVEN gaps — stated plainly, as TEST gaps rather than claims of coverage.** None of them makes an
AC bar red, and a read-only check confirms the **shipped** code is correct on every one of them.

| # | The gap | Evidence | The shipped code |
| - | ------ | -------- | ---------------- |
| G1 | The knob's **trimming** is not pinned: a whitespace-padded `"  true  "` is repaired to `auto` rather than accepted as `true`, and the test cannot tell the two apart. | Mutant M8 (drop `.strip()`) **SURVIVES** — the repair masks the branch, the same shape as the first cycle's V5. | `_cuda_env` does `raw.strip().lower()`, so `"  true  "` → `true`. Correct. |
| G2 | The **dataclass field default** (`EmbeddingConfig().fastembed_cuda`) is not pinned: `from_env` always supplies the value, so the field default is unobservable. | Mutant M9 (`= "auto"` → `= "false"`) **SURVIVES**. | The field default is `"auto"`. Correct. |
| G3 | **The constructor's other kwargs are not asserted.** `model_name` — the model **pin** — `threads`, `cache_dir` and `local_files_only` are recorded by the stub but never checked. | Mutant M16 hands the engine the **wrong, 384-dimension** `BAAI/bge-small-en-v1.5` and the **whole 95-test suite stays green**; M17, M18 and M19 (dropping `threads`, dropping `cache_dir`, forcing `local_files_only=True`) also survive. | The construction passes `model_name=EMBEDDING_MODEL_ID` and the three knobs verbatim. Correct — but the suite would not notice if it stopped. |
| G4 | The claim "`providers` is never passed" (the module docstring's, and fastembed's own mutual-exclusion warning) is **not asserted**. | Mutant M15 (passing `providers=["CUDAExecutionProvider"]` as well) **SURVIVES** the whole suite. | The construction passes no `providers`. Correct — and fastembed's `OnnxModel.__init__` warns only when `providers` is passed *together with* an explicit `Device.CUDA`, so a future edit could pass both unnoticed. |
| G5 | The **CUDA-required failure path** — `EMBEDDING_FASTEMBED_CUDA=true` on a host whose ONNX Runtime has no CUDA execution provider — is **not driven** by any test. The stub never fails, so `engine-unavailable` on that path is unasserted. | No test constructs a failing engine; the only `engine-unavailable` scenario in the suite is the `ImportError` half (AC12). | fastembed raises `ValueError("Provider CUDAExecutionProvider is not available …")`, which the backend's construction-failure branch maps to `engine-unavailable`. Correct — but unasserted. |
| G6 | Nothing checks that the **real** `fastembed.TextEmbedding` accepts a `cuda` kwarg — the stub takes `**kwargs`, so a future fastembed release that renames or drops the parameter would break production silently. | The stub's `__call__(self, **kwargs)` accepts anything. | Verified out-of-band against the installed fastembed 0.9.0: `TextEmbedding.__init__(..., providers=None, cuda: bool \| Device = Device.AUTO, ...)` and `OnnxModel.__init__(..., cuda: bool \| Device = Device.AUTO)`, and `cuda == Device.AUTO` selects `["CUDAExecutionProvider"]` only when `ort.get_available_providers()` contains it. Correct today — unasserted. |
| G7 | The construction's **worker thread** is not asserted. | Mutant M12 (replacing `asyncio.to_thread` with an inline call) **SURVIVES**. | The construction runs through `asyncio.to_thread`. Correct — and this gap is **pre-existing**, not introduced by the amendment. |

**What the amendment's four tests do NOT cover at all**, beyond the seven rows above: the real
ONNX Runtime's provider list and whether CUDA is genuinely in use (by design — no weights, no GPU
in the suite; the provider list was measured out-of-band: `['TensorrtExecutionProvider',
'CUDAExecutionProvider', 'CPUExecutionProvider']` for `onnxruntime-gpu` 1.31.0, and it is a
**build-level** fact — it lists CUDA even with `CUDA_VISIBLE_DEVICES=""` and no device); the
performance claim (the ticket's Decision log records a measured 1.4 ms against 38.6 ms on the
development host, but the suite asserts no timing, and cannot); the `fastembed`/`onnxruntime-gpu`
**distribution swap** at runtime (AC1/AC3/AC4 pin it statically, in the manifest and the lockfile);
and the vLLM path, which the amendment does not touch at all.

**Negative cases.** A wrong-width vector — COVERED (AC10). A missing engine — COVERED for the
`ImportError` half (AC12), UNCOVERED for the construction-failure half (G5) and for the
CUDA-required half (G5). An unknown `EMBEDDING_BACKEND` — COVERED (AC5). An unknown
`EMBEDDING_FASTEMBED_CUDA` — COVERED (AC18). A wrong-width **count** of vectors, the datum order,
the `not-probed` reason, the `stop()`-while-pending branch and the repair warnings as **logging**
behaviour — UNCOVERED, exactly as the first cycle recorded (that cycle's V1–V5 and its two smaller
gaps all still stand, and the amendment neither closes nor worsens them).

**The repo tree was not modified by this gate.** `git status --porcelain -- apps/ai/` reports only
`M apps/ai/scripts/dev.sh` (a **concurrent** lane's `CORE_GRPC_URL` change — the diff shows it
adding `CORE_GRPC_URL=dns://localhost:50051` to the `Env` block, with the amendment's own
`EMBEDDING_FASTEMBED_CUDA` lines already committed and visible as context) plus the untracked
`apps/ai/.coverage` and the `__pycache__` directories. No file under `apps/ai/**` was created,
edited or deleted by the testing lane; every mutation ran against a scratch copy **outside** the
repo, which was restored to pristine after the run.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-21 | backend-testing | TKT-288 TESTING GATE (the test half of the pipeline) — run from the repo root at HEAD `670a60d2` (the tree carrying the six implementation commits `16244013`, `1e8a7b13`, `65e837f4`, `98b1b4e6`, `b81bda88`, `670a60d2`): `cd apps/ai && .venv/bin/python -m pytest -q`, then the per-file run `cd apps/ai && .venv/bin/python -m pytest tests/test_embedding_fastembed.py -v` | **GREEN — both commands exit `0`; no failing test and no red AC bar in this slice.** (a) The full suite → exit **0**, stdout `91 passed in 1.15s` — clearing AC13's `≥ 66` floor; the 91 decompose as **56** (the pre-existing suite, unchanged: `91 − 35 = 56`) + **35** (the new `tests/test_embedding_fastembed.py`), so **35 of the 91 are the new module's**. (b) The per-file run → exit **0**, stdout `35 passed in 0.98s`, every test individually PASSED; the first ten node IDs are the AC-named module-level functions the ticket's §7 requires, so every AC bar's node ID resolves. **All SEVENTEEN AC pass bars pass** (AC5 `3 passed`, AC6–AC12 `1 passed` each, AC13 `91 passed` plus both `rg` source-scan guards exit `1` with ZERO hits) — every command, exit code and verbatim output is in this ticket's `## Verification`. House rule 5 proven: the same 91 tests pass with every outbound socket blocked (`pytest -p nosock`), the Hugging Face cache is byte-for-byte unchanged across the run, and the `fastembed`/`onnxruntime` imports are provably lazy. **The by-hand coverage assessment in `## Verification` records FIVE vacuous greens (V1–V5) as TEST GAPS, not code defects — none of them makes an AC bar red.** **Refs:** the gate's session commit `55a80db6` (`docs(tickets): record TKT-288's testing gate evidence` — its only path is this ticket's `## Verification` section); this lane's session section was SPLIT across `55a80db6` and the concurrent frontend-qa lane's `118d6f71` by a shared-index race, and that split is DISCLOSED and recorded at `62c1f105` (`docs(sessions): record the TKT-288 shared-index race and the no-rewrite decision`) — the closer must therefore cite BOTH `55a80db6` and `118d6f71` for this slice. |
| 2026-10-21 | backend-qa | TKT-288 STATIC GATE (the QA gate's static half) — run from the repo root at HEAD `670a60d2` (the tree carrying the six implementation commits `16244013`, `1e8a7b13`, `65e837f4`, `98b1b4e6`, `b81bda88`, `670a60d2`): `cd apps/ai && .venv/bin/python -m ruff check .` then `cd apps/ai && .venv/bin/python -m mypy src/` | **GREEN — both commands exit `0`; no static finding of any kind in this slice.** (a) `ruff check .` → exit **0**, stdout `All checks passed!`, preceded by the repo's PRE-EXISTING `tool.ruff` deprecation warning (`The top-level linter settings are deprecated in favour of their counterparts in the `lint` section` — `'ignore' -> 'lint.ignore'`, `'select' -> 'lint.select'`): that warning is the repo's existing config, NOT a finding in this slice. (b) `mypy src/` → exit **0**, stdout `Success: no issues found in 9 source files` — the count is the cut-commit's 8 plus the new `embedding_fastembed.py`, exactly as AC15 predicts; the project's `mypy` config is strict (`apps/ai/pyproject.toml:60-68`: `strict = true`, `warn_return_any`, `disallow_untyped_defs`, `disallow_incomplete_defs`, `check_untyped_defs`). No machine-local path appears in either command's output, so nothing needed redacting in this row. |
| 2026-10-21 | backend-qa | TKT-288 IMPLEMENTATION-DETAIL GRADE — the ticket's `## Implementation details` §1–§9, graded against the LANDED code at `670a60d2` (`apps/ai/src/embedding_fastembed.py` read in full, plus the diffs of `embedding_service.py`, `app.py`, `embedding_servicer.py`, `pyproject.toml`, `uv.lock`, `env.example`, `scripts/dev.sh`, `license-policy.md`, the new stub and the new test file) | **GRADE: A−** (scale A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F; the floor is B− — this ticket is ABOVE the floor and needs no request-changes). **Criterion 1 SUFFICIENCY — A.** Every contract decision an implementer needed is fixed by the ticket: §1 the `EmbeddingBackend` ABC's seven members with their exact signatures AND the placement rule (after `ModelLoadState`, before `class EmbeddingService`), `EmbeddingService` inheriting it with no other change, `service_from()`'s type-check widening TOGETHER WITH its return-annotation widening (with the exact mypy error text), the two new closed-vocabulary reason constants with their exact strings, and the docstring amendment's four forbidden literals; §2 the five-knob config table (field, type, default, env var, repair rule) and the `_bool_env` truthy/falsy vocabulary with its case-folding and trimming; §3 the lazy-import-BEFORE-the-background-task rule, the CLOSED reason mapping (including the explicit prohibition of `config-error`), `stop()`'s cancel-then-await-then-drop ordering, `refresh()`'s return contract and its deliberate NON-membership in the ABC, `load_state()`'s four fields, the `model_version` template and its collision-proof `/`, the five-step `embed()` pipeline with the 768 guard and the both-fields usage mapping, and the exact `TextEmbedding(...)` construction kwargs; §4 the composition-root code block; §5 the servicer re-annotation; §6 the dependency placement in BOTH dev blocks, the `requires-python` narrowing with its resolution-based reason, and the lock-delta table with its stop-and-report rule; §7 the stub's surface and its house-rule-5 constraints, the test file path, and the plain-module-level-function rule with its MECHANICAL reason (a method node ID would not resolve, so pytest exits `4`); §8 the documentation requirements with their acceptance-visible details (the four `EMBEDDING_FASTEMBED_*` knobs, the re-run-the-ingest sentence, the one-variable-per-line `dev.sh` layout because AC17 counts lines, the five registry rows with `cleared` in the Status column and the tier in the Notes column, the dated changelog entry); §9 the vLLM negative list. The landed code matches §1–§9 on every one of those points — the implementer invented NO contract decision (the free choices were helper names, log texts, the `float` coercion in `_embed_blocking`, the vector-count guard and the dataclass field order — all inside the ticket's own "a detail not fixed here is free to drift"). **Criterion 2 BOUNDARY TRUTHFULNESS — A−.** Rows 2–5 of the `## Scope boundary` table are literally TRUE and were verified by diff and grep: `service_from()`'s widening, with the `EmbeddingRequest` model, `_error`, `_as_inputs` and the whole `create_embeddings` handler BYTE-IDENTICAL; the servicer's file byte-identical after normalising the one annotation; the Go writer, the column and the flagging query untouched; the pin re-used and never re-declared (exactly ONE occurrence across `apps/ai/src/`, at `embedding_service.py:63`). Row 1's vLLM-client claim is TRUE for behaviour, error codes and `serve_args()` — the whole `EmbeddingService` class body is byte-identical apart from the base-class token — but its summary wording is LOOSER than the tree: the row says `EmbeddingConfig` is "**Consumes** them read-only" and that the client's "env surface" is unchanged, while the SAME ticket's §2 adds five fields and five `EMBEDDING_*` variables to that class (the vLLM knobs' names, defaults, types and repair rules are byte-identical, so no vLLM behaviour moved). The extension is disclosed and specified in §2, so no implementer or consumer is misled — only the one-line summary is imprecise, and that costs this criterion its top mark. **Criterion 3 AC/DETAIL AGREEMENT — A.** All SEVENTEEN AC bars agree with §1–§9 and with the landed code; I re-ran the machine-checkable ones (AC1 `2` and `0`, AC2 `1`, AC3's eight resolved versions, AC4 exit `0` plus a non-vacuity check, AC13's two source-scan guards exit `1`, AC14 one path, AC15 both static commands, AC16's five rows plus the changelog entry, AC17's five counts). Two benign drifts: §3 writes `_embed_blocking` as `list(self._model.embed(...))` while the landed code additionally coerces every component to `float` (a superset that is what §7's own stub contract — "768-component float sequences" — asks for, and it cannot change a value), and AC13's "at least 66 passed" is a FLOOR against the actual 91. **RESIDUAL, NAMED FOR THE CLOSER (neither blocks the close):** (i) the boundary-table wording described in criterion 2 — a one-line table edit or a superseding decision-log row, neither of which is this lane's to make; (ii) the ticket's line citations are CUT-TIME (`app.py:79` is now `:87`; `embedding_service.py:387-388` is now `:505-516`; the cut-time anchors were verified TRUE at `d4640e5e`) — the CLAIMS they support remain true. |
| 2026-10-21 | backend-qa | TKT-288 CONSUMED-CONTRACT + SCOPE VERIFICATION — the `EmbeddingBackend` ABC's seven members and signatures, the `EmbeddingConfig` fields, env vars and repair rules, the `_bool_env` vocabulary, the closed reason mapping, the lazy-import rule, `stop()`, `refresh()`, `load_state()`, the `model_version` stamp, the `embed()` pipeline, the composition root, the servicer re-annotation, the dependency placement, the lockfile delta and the stub's constraints, each read against the tree; the testing lane's FIVE surviving mutants RE-VERIFIED by a read-only probe (a script OUTSIDE the repo driving the SHIPPED modules — `apps/ai/**` NEVER modified) | **THE CONSUMED CONTRACT IS TRUE OF THE TREE AS LANDED, and the FIVE surviving mutants are TEST GAPS, NOT CODE DEFECTS — no defect found.** (a) The ABC's seven members match §1 exactly; `EmbeddingService` satisfies all seven unchanged; `FastEmbedService` implements all seven PLUS a `refresh()` that is deliberately off-seam. (b) The five knobs carry the ticket's env vars, defaults and repair rules; the `_bool_env` truthy set is `{1, true, yes, on}` and the falsy set `{0, false, no, off}`, both case-folded and trimmed, anything else repaired to `False` with a warning; `fastembed_threads` below 1 → `None`, `fastembed_batch_size` below 1 → `256`, a blank cache dir → unset. (c) The reason vocabulary is CLOSED and as specified: `ready` / `loading` / `engine-unavailable` / `service-stopped` / `not-probed`; the fastembed module never references `config-error`. (d) The lazy import happens INSIDE `start()` and BEFORE the background task; importing the composition root pulls in NEITHER `fastembed` NOR `onnxruntime` (measured). (e) `stop()` cancels, awaits with `CancelledError` suppressed, then drops the engine and records `service-stopped`; `refresh()` returns a `ModelLoadState`; `load_state()` carries the four fields and the fastembed stamp. (f) The stamp is `bge-base-en-v1.5@fastembed/Qdrant/bge-base-en-v1.5-onnx-Q` — distinct from the vLLM stamp and collision-proof by its `/`. (g) The `embed()` pipeline, the usage mapping (BOTH fields = the batch token count, `0` when the engine exposes none) and the envelope's `model` (`BAAI/bge-base-en-v1.5`) are as §3 fixes. (h) The composition root, the servicer re-annotation, the dependency placement (both dev blocks, NEVER `[project] dependencies`), the `requires-python` narrowing and the lockfile delta are all as §6 fixes. (i) The stub loads no weights, opens no socket and starts no process, and the ten AC-named node IDs are plain module-level functions, as §7 requires. **THE FIVE SURVIVING MUTANTS — RE-VERIFIED, ALL FIVE CORRECT IN THE SHIPPED CODE:** V1 a construction failure → the shipped `_build_in_background` catches `Exception` and records `engine-unavailable` (probe: `reason='engine-unavailable' ready=False`); V2 `stop()` during a pending construction → probe: `escaped=False reason='service-stopped' task_cancelled=True`; V3 `refresh()` with no engine → probe: `reason='not-probed' ready=False`; V4 the datum ORDER → probe with a per-document distinguishable engine: `[(0, 0.0), (1, 1.0), (2, 2.0)]`, i.e. input order preserved; V5 `_bool_env` → probe with `fallback=True`: `'off'` → `False` (RECOGNISED as falsy, NOT the fallback) while `'maybe'` → `True` (the fallback). **CLASSIFICATION: (b) TEST GAPS the ticket's ACs do not require** — none of the five is a defect, and none makes an AC bar red. The residual surface is **(c) named follow-ups**: the `config` member of the seam (never asserted directly on `FastEmbedService`, though the route reads `service.config` on every request, so it is exercised indirectly), the repair `logger.warning`s (asserted as values, never as logging), the vector-count-mismatch guard, the two defensive `model is None` guards, the `token_count`-raises branch (probe: both usage fields `0`), and the datum ordering — a stub that varies its vector per input would pin the last of these. **SCOPE COMPLIANCE — VERIFIED ITEM BY ITEM, NO VIOLATION:** the vLLM client's behaviour, error codes and `serve_args()` are unchanged (the whole `EmbeddingService` class body is byte-identical apart from the base-class token); the route's validation, status codes and envelope are unchanged (the `EmbeddingRequest` model, `_error`, `_as_inputs` and the handler are byte-identical); the servicer's four `except` clauses, interceptor, deadline and response shape are unchanged (the file is byte-identical after normalising the one annotation); NOTHING in `apps/core`, `apps/gateway`, `apps/web`, `infrastructure/` or any deployment manifest is touched — the six slice commits' COMPLETE path set is `apps/ai/**` plus `docs/architecture/license-policy.md` plus this ticket; the model pin occurs EXACTLY ONCE across `apps/ai/src/` (at `embedding_service.py:63`); the production install carries NEITHER fastembed NOR ONNX Runtime (`uv export --locked --no-dev --no-hashes` exit `0`, and the same export WITH the dev extra carries 16 matching lines, so the negative is a real absence and not an inert pattern). **ONE DISCLOSED PROVENANCE NOTE (not a scope violation):** the `docs/architecture/tech-stacks.md` §P note landed in a CONCURRENT lane's commit `ce789187` (`Refs: TKT-207o`), which this ticket's `## Files touched` manifest and Decision log already record; the line's content is in-scope and intact in HEAD, and no history was rewritten. |
| 2026-10-21 | devops-qa | TKT-288 DOC-INTEGRITY GATE (the FINAL gate of the QA pipeline) — the authoritative gate `node scripts/gate-doc-integrity.mjs` and `node scripts/gate-doc-integrity.mjs --quiet`, run from the repo root over the working tree, plus the supporting gates `node scripts/gate-session-stamp-order.mjs`, `node scripts/gate-session-stamp-future.mjs`, `node scripts/gate-session-stamp-same-date.mjs`, `node scripts/gate-ticket-uniqueness.mjs`, `node scripts/gate-ticket-scope-clarity.mjs`, `node scripts/gate-audit-placeholder.mjs`, `node scripts/gate-done-ac-ticked.mjs` and the ADVISORY `node scripts/gate-decision-log-table.mjs`; READ-ONLY — the gate has no `--fix` path and no code path that opens a file under `docs/` for writing, and this lane wrote nothing under `docs/` either apart from this one Audit row and its session section | **GREEN — exit `0`; REGRESSION `0`; HISTORICAL-DISCLOSED `260`; THE CLOSE MAY PROCEED on the doc-integrity gate.** Verbatim from `node scripts/gate-doc-integrity.mjs`: `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=260  PLACEHOLDER=1  UNDATED=0` and `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` — the `--quiet` run prints the same two lines and also exits `0`, and the per-check REGRESSION column is `0` on ALL thirteen checks (S1 0, S2 0, S3 0, D1 0, D2 0, D3 0, L1 0, L2 0, L3 0, L4 0, L5 0, L6 0, L7 0). The single PLACEHOLDER is `docs/sessions/TEMPLATE.md` — the template's own placeholder text, not a defect. **READ THE TOTALS, NOT JUST THE VERDICT — the gate is green BY CONSTRUCTION at adoption:** every pre-existing lifecycle defect is pinned in `LIFECYCLE_BASELINE` and classifies HISTORICAL-DISCLOSED, so the value of this gate from adoption forward is catching NEW drift, not re-reporting what is already disclosed. **NO FINDING NAMES THIS SLICE:** a grep of the FULL gate output for `TKT-288` returns EMPTY (grep exit `1`) — no REGRESSION and no HISTORICAL-DISCLOSED finding names TKT-288, its ticket file, or anything this slice appended. **THE ADVISORY-vs-CANONICAL DISTINCTION (this lane's finding):** the ADVISORY `scripts/gate-decision-log-table.mjs` reports 2 REGRESSION findings — `docs/tickets/TKT-106n-provider-embeddings-ingest-writer.md:110` and `docs/tickets/TKT-265-heading-one-per-line-gate.md:78` — and the CANONICAL gate raises NEITHER: its D2 REGRESSION count is `0`, and its three D2 findings are HISTORICAL-DISCLOSED at `docs/tickets/TKT-073-production-openbao-deployment.md:79`, `docs/tickets/TKT-110-spike-finishlogin-undefined.md:54` and `docs/tickets/TKT-192-channel-scoped-verifier-read.md:194` — a DISJOINT set. Re-counted with the authoritative splitter's own rules, BOTH advisory rows are 4 cells against 4-cell headers (the naive counts are 5 and 6): the extra pipes sit INSIDE backtick code spans — a shell alternation in TKT-106n's row and pipe literals in TKT-265's own rule text — and the advisory carries the pre-`db4dd739` splitter that counts a code span's pipe as a cell delimiter. So under the canonical gate both rows are NEITHER REGRESSION nor HISTORICAL-DISCLOSED: they are simply NOT findings there. BOTH ARE FOREIGN: TKT-106n is TRACKED and CLEAN in the working tree, and `docs/tickets/TKT-265-heading-one-per-line-gate.md` is another lane's UNTRACKED file. The binding gate is the single authoritative script (`docs/house-rules.md` → "Documentation Integrity Gate" → one script, no duplicated logic); the focused script is ADVISORY in the pre-commit hook and never gates the close. **FOREIGN baseline, reported and NOT rewritten:** `docs/sessions/2026-09-27.md:975` — the same-date gate's single FAIL (exit `1`, `TOTAL: 1152 stamps across 48 file(s), 1 violation(s)`), a pre-rule file; the authoritative gate classifies it HISTORICAL-DISCLOSED under S3, and this slice's own file `docs/sessions/2026-10-21.md` PASSES that gate (54 stamps, same date). **LIFECYCLE SOUNDNESS (L1–L7) — SOUND:** L1 `- **Status:**` is `open` (`:8`), inside the TEMPLATE.md:6 vocabulary; L2 the index row RESOLVES and MIRRORS — `docs/tickets/README.md:450` reads `[TKT-288](TKT-288-fastembed-dev-embedding-backend.md) … feature / backend, dx / open / P3`, its status cell `open` mirroring the header and its Priority cell `P3` mirroring `- **Priority:** P3` (`:6`); L3 the `- **Agents (lifecycle):**` field is PRESENT (`:10`) beside the retained dispatch pointer `- **Responsible agent:**` (`:9`); L4 `## Acceptance criteria` is PRESENT (`:558`); L5 `## Decision log (reasoning required)` is PRESENT (`:530`); L6 the Priority line is PRESENT (`:6`); L7 `## Audit` is PRESENT (`:976`). **DECISION LOG (D1 / D2 / D3) — SOUND:** the table is CONTIGUOUS (header `:532`, separator `:533`, rows `:534`–`:556`); re-measured with the gate's own escape-aware, code-span-aware splitter, ALL 23 data rows are exactly 4 cells against the 4-cell header, every row carries BOTH a Reasoning clause and an "Alternatives rejected (and why)" clause, and every row is dated `2026-10-21` — NON-DECREASING, with superseding rows appended rather than edited in place. **AUDIT ROW ORDER:** this row is FIFTH — after `backend-testing`'s TESTING GATE and `backend-qa`'s STATIC GATE, IMPLEMENTATION-DETAIL GRADE and CONSUMED-CONTRACT + SCOPE VERIFICATION rows — so the order test → static → doc integrity → close holds and the closer's close-verdict row lands directly beneath this one. **ACCEPTANCE CRITERIA:** 17 boxes, AC1–AC17, ALL UNTICKED — EXPECTED at this stage, the ticket is not `done` and `gate-done-ac-ticked.mjs` binds only to `done` tickets (its verdict is PASS, REGRESSION=0); the `## AC waivers` question is settled in the ticket's favour by TEMPLATE.md:288–292 ("Leave the table out entirely when there are no waivers"), so the ABSENCE of that section is CORRECT and raises no L4 finding. **`## Files touched (TKT-288)`:** the manifest is well-formed — 16 data rows, each exactly 3 cells (File / Change / Commit), each naming a SHA — but it carries NO row for the four post-implementation doc commits (`55a80db6`, `62c1f105`, `c1d3ce88`, `b48e25e7`) nor for this lane's own two; the closer owns those rows and this lane did NOT touch the manifest. **REDACTION:** the gate's output line 2 prints the corpus root as an ABSOLUTE path, and `scripts/gate-path-leak.mjs` refuses machine-local absolute paths (repo root, home directory, temp and mount prefixes) in committed files; every absolute path quoted in this row is REDACTED to `<repo-root>` and no temp dir, home dir or repo-root path appears here — no command, exit code, count or verdict was altered by the redaction. **Refs:** this gate's session commit `e7e8ca7d` (`docs(sessions): record TKT-288's doc-integrity gate section (devops-qa)` — its only path is `docs/sessions/2026-10-21.md`); the ticket commit that carries this row lands directly on top of it. **NOT WAIVED BY THIS ROW:** the 17 AC ticks, the `Status` flip to `done`, the index-row mirror, the `## Files touched` rows and the `## Agents (lifecycle)` line's `devops-qa (doc-integrity, pending)` → owner's-and-date update are backend-lead's to make in the close commit. |
| 2026-10-21 | backend-lead | TKT-288 CLOSE VERDICT (the team's close — `## Plan` step 7) — EVERY AC bar RE-RUN VERBATIM by the closer from the repo root on the working tree, each printed value compared against the ticket's own pin, the commit census re-run as a LIVE query, and the three gates cited from the `## Audit` rows above | **CLOSE VERDICT: ACCEPTED — TKT-288 is `done`. 17/17 ACs ticked, 17/17 AC bar groups GREEN on their pinned printed values, 0 blocking findings across the three gates, every commit of the slice landed and correctly scoped, and the QA lane's boundary-table wording finding CORRECTED in THIS close commit (ticket text only — the code needed no change and was not touched).** **AC-BY-AC, re-run by the closer (each bar's PRINTED VALUE and EXIT CODE, against the ticket's pin):** AC1 `grep -c 'fastembed>=0.9.0,<0.10.0' pyproject.toml` → `2` (pin `2`, exit `0`); the same file's `[project]`→`[project.optional-dependencies]` window piped to `grep -c 'fastembed'` → `0` (pin `0`, exit `1`) · AC2 `grep -c 'requires-python = ">=3.12,<3.14"'` → `1` (pin `1`, exit `0`) · AC3 the lock-dict probe prints `{'fastembed': '0.9.0', 'onnxruntime': '1.31.0', 'vllm': '0.10.0', 'transformers': '5.19.0', 'tokenizers': '0.23.3', 'numpy': '2.2.6', 'pydantic': '2.10.6'}` — EQUAL to the wanted dict, exit `0` · AC4 `uv export --locked --no-dev --no-hashes` resolved 161 packages and the chained `! grep -qi 'fastembed\|onnxruntime'` guard exited `0`; the NON-VACUITY probe (the same export WITH the dev extra) prints `16` matching lines, so the negative is a real absence and not an inert pattern · AC5 the three node IDs → `3 passed`, exit `0` · AC6 `test_fastembed_returns_768_dim_vector` → `1 passed`, exit `0` · AC7 `test_fastembed_model_version_is_distinct_from_vllm` → `1 passed`, exit `0` · AC8 `test_fastembed_sends_raw_text_without_prefix` → `1 passed`, exit `0` · AC9 `test_fastembed_does_not_block_the_event_loop` → `1 passed`, exit `0` · AC10 `test_fastembed_rejects_wrong_dimension` → `1 passed`, exit `0` · AC11 `test_fastembed_readyz_is_ready_without_upstream` → `1 passed`, exit `0` · AC12 `test_fastembed_missing_engine_is_not_ready` → `1 passed`, exit `0` · AC13 the whole suite → `91 passed` (pin `≥ 66`; `91 − 35 = 56` pre-existing + `35` new), exit `0`, and BOTH source-scan guards exit `1` with ZERO hits · AC14 `rg -l 'BAAI/bge-base-en-v1\.5' apps/ai/src/ --glob '!**/src/gen/**'` prints exactly ONE path — `apps/ai/src/embedding_service.py` — exit `0` · AC15 `ruff check .` → `All checks passed!`, exit `0`; `mypy src/` → `Success: no issues found in 9 source files`, exit `0` · AC16 all SIX registry bars exit `0` (the five rows exist; field `$5` is `cleared`; field `$8` carries `GREEN`; the dated changelog entry names the adoption; the `fastembed` row carries `0.9.0`; the `fastembed` row carries `https://github.com/qdrant/fastembed`) · AC17 all FIVE bars exit `0` (`EMBEDDING_BACKEND` count `2` in `env.example`; the four distinct `EMBEDDING_FASTEMBED_*` names; `EMBEDDING_BACKEND` count `1` in `scripts/dev.sh`; `EMBEDDING_FASTEMBED` count `4` in `scripts/dev.sh`; the re-run-the-ingest instruction at `apps/ai/env.example:53`). **NO BAR DISAGREED WITH ITS PIN — the close is not conditional.** **HOUSE RULE 5, re-proven by the closer:** the whole 91-test suite passes with every outbound socket blocked (`pytest -p nosock` → `91 passed`, exit `0`); `grep -rn '^import fastembed\|^from fastembed\|^import onnxruntime\|^from onnxruntime' apps/ai/src/` exits `1` with ZERO hits, and the only `from fastembed import TextEmbedding` in the tree is at `apps/ai/src/embedding_fastembed.py:140`, INSIDE `start()`; importing the composition root prints `False False` for `('fastembed' in sys.modules, 'onnxruntime' in sys.modules)`; and the Hugging Face cache holds NO `Qdrant/bge-base-en-v1.5-onnx-Q` artefact. **THE THREE GATES, cited from the rows above (same dates, same owners):** `backend-testing`, 2026-10-21 — the TESTING GATE **GREEN** (the suite, the per-file run, all seventeen AC bars verbatim, the house-rule-5 proof; the by-hand coverage assessment in `## Verification` records FIVE surviving mutants as TEST GAPS, not code defects) · `backend-qa`, 2026-10-21 — the STATIC GATE **GREEN** (`ruff check .` exit `0`, `mypy src/` exit `0`) plus the IMPLEMENTATION-DETAIL GRADE **A−** (floor B−) and the CONSUMED-CONTRACT + SCOPE VERIFICATION, which re-verified the five mutants and found no defect · `devops-qa`, 2026-10-21 — the DOC-INTEGRITY GATE (the FINAL gate) **GREEN**, exit `0`, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=260 PLACEHOLDER=1 UNDATED=0`, `VERDICT: PASS`, no finding of any class naming TKT-288. **THE COMMIT CENSUS — every landing commit of this slice, by FULL 40-char SHA, selected from the LIVE query `git log --grep='Refs: TKT-288' --format='%H %s'` BY PATH AND SUBJECT (NO COUNT IS ASSERTED):** `d4640e5e7346db917a0a2543e190c836cbe44c88` — the cut (the ticket with its implementation details, decision log and seventeen mechanically-executable ACs) · `d35cc87e8a57babbd7d494ef84b4943190ca983e` — the index row · `7a404352229e6e08c3decbd0988538755fc776db` — the pass-1 pre-flight fix set (28 settled rulings) and five new decision-log rows · `3775836238b0cd1766ea76ec66b59df5e7d32ae1` — the Supervisor's three pass-1 corrections (the staleness citation, §4's code block, the index tag mirror) · `8841917cfd1f5ab6e8108bdf4c16bfc21da82e4e` — the pass-2 pre-flight fix set (16 settled rulings) and four new decision-log rows · `4908bb5b255c35cd088a020dffe9017e2d45a253` — the Supervisor's pass-2 corrections (the manifest row; `backend-qa`'s pending QA role restored) · `12dbbb36ee178f1a0727026e5056bc4c54e20a4f` — the pass-3 pre-flight fix set (13 settled rulings) · `4ede23190900238236e8bed6c8733513a3845804` — the session section for the cut and the three pre-flight passes · `ce387e6274681d2ed8741094cd3ab71fda399921` — the pass-4 pre-flight fix set (the last blocker and the advisories) · `d2d12522f944345570ff5d7f6e76603a465785b1` — the pass-5 bookkeeping (the Risks cache-rename correction and its decision-log row) · `162440134deeb343b005a15c7438f5ea1268d705` — the implementation (the `EmbeddingBackend` seam, the two new closed-vocabulary reasons, the `EMBEDDING_BACKEND` knob with its four fastembed knobs and the `_bool_env` helper, the new `embedding_fastembed` module, the backend-dependent composition root, the servicer re-annotation) · `1e8a7b1325af0b87afdfa66172b61bc58bc6c55b` — fastembed as a DEV-ONLY dependency in both dev blocks and the `requires-python` narrowing, with the regenerated lock · `65e837f4840a7eed1605f0a7a6a034cd94c9fc78` — the stub engine (no weights, no socket, no process) and the ten AC-named tests plus the seam's guards · `98b1b4e6c209a26a4af38562ba3740c8a797b56e` — the knob's documentation (`env.example`, `scripts/dev.sh`, the dev-only marking, the re-run-the-ingest instruction) · `b81bda880757d9b0638c9f75c1a23f32e36a7860` — the five cleared license-registry rows, the dated changelog entry and the primary-source citations · `670a60d2c925f5ac2f03b9932e80cc39fbc8daea` — the implementing lane's manifest rows and the `tech-stacks.md` shared-index-race decision-log row · `55a80db662739e34a41e8d24e9a70cfcb060c308` — the testing lane's `## Verification` (its only path is this ticket) · `62c1f105ea5ef46d987b5da83f63bd1ce08caf32` — the shared-index-race disclosure (the testing lane's session section carried into a concurrent lane's commit; no rewrite) · `c1d3ce88b7122b06ec8c3e239832389132aeaaf2` — the QA lane's verdict (the static gate, the grade A−, the consumed-contract + scope verification) and its session section · `b48e25e746f202dea760b911b47499475a7adbf9` — the testing lane's `## Audit` row · `e7e8ca7d1925e5a6ae61fbd3f674546889c359eb` — the doc-integrity lane's session section · `f8971b061fe193b0d7d6041126de7a17ebf302d7` — the doc-integrity lane's `## Audit` row · **plus this close commit** (`TBD (this commit — the close)` — a commit cannot carry its own SHA). **TWO PROVENANCE ROWS — the CONTENT is this slice's, the SHA is a CONCURRENT lane's, and both are KEPT so the misattribution is on the record rather than rediscovered:** `118d6f71787ec3659222bac4c8b105b4be54f79b` — the frontend-qa lane's TKT-207o commit that ABSORBED the testing lane's TKT-288 session section (shared-index race; the split is disclosed at `62c1f105`) · `ce7891875c05ce84a75486c09050872af0bf198a` — the frontend-dev lane's TKT-207o commit that ABSORBED the `docs/architecture/tech-stacks.md` §P dev-only note this ticket required (the content is intact in HEAD; the Decision log row of 2026-10-21 records the race and the no-rewrite decision). **THREE COMMITS EXCLUDED, by the ticket's own disambiguation rule (the number `TKT-288` was used, freed and reused inside the same corpus, so the footer grep is NOT a slice filter):** `db0a66a26b8c3e06e2215625e2db6c0f9e528532` (the camera-preview cut), `f767228558f986d96e455d7841d3ea6cb1bb7694` (the camera-preview promotion) and `fd53a810229cfcd7243119f9518432c39d7eac69` (the camera-preview pass-3 fix set) — all three belong to the frontend camera-preview slice (re-lettered [TKT-207m](../tickets/TKT-207m-camera-preview-autoplay.md)) and touch only that ticket and the index; they are NOT filed as this slice's. **STATUS FLIP, in THIS commit:** `- **Status:**` `open` → `done`, and the index row `docs/tickets/README.md:450`'s STATUS cell `open` → `done` (its title, type, tags and priority cells left byte-identical). **THE QA LANE'S BOUNDARY-TABLE WORDING FINDING — CLOSER'S VERDICT: FIXED, in prose, in THIS close commit (ticket text only; `apps/ai/**` was NOT touched).** The finding was TRUE, and the closer re-measured both halves rather than taking the lane's word for either: `git diff d4640e5e HEAD -- apps/ai/src/embedding_service.py` has EIGHT hunks and the only one touching `class EmbeddingService` is the class statement itself (`class EmbeddingService:` → `class EmbeddingService(EmbeddingBackend):`), and the pre-existing `EmbeddingConfig` field list is identical before and after with the five new fields APPENDED — so no behaviour moved, but the `## Scope boundary` first row's clause "its env surface" WAS over-stated, because `EmbeddingConfig` IS the vLLM client's config surface and §2 grows that class by five fields and five env vars. The cell now states exactly what is true (the vLLM client's PRE-EXISTING knobs and its class body are unchanged apart from the base-class token; the shared `EmbeddingConfig` class grows by five fields and five env vars, all five read by the fastembed backend only and all five defaulting to the pre-existing vLLM behaviour, so the vLLM path's EFFECTIVE env surface is unchanged). The correction is recorded by a NEW dated Decision-log row — the decision log is APPEND-ONLY and no existing row was rewritten. **THE RESIDUAL SURFACE — RECORDED, NOT WAIVED, AND NOT A DEFECT:** the testing lane's mutation assessment left FIVE surviving mutants (V1 the construction-failure reason mapping, V2 the `stop()` cancel of a pending construction, V3 `refresh()`'s `not-probed` reason, V4 the datum ORDER, V5 the `off` half of `_bool_env`'s falsy vocabulary), which QA classified as **TEST GAPS, not code defects** and which QA re-verified independently by a read-only probe driving the SHIPPED modules — the shipped code is correct on all five. The named uncovered surface, stated so that a future reader does not read this gate's green as a claim that those branches are pinned: the `config` member of the seven-member seam (never asserted directly), the repair `logger.warning`s (the repaired VALUES are asserted; the warnings are not), the count-mismatch guard, the two `model is None` guards, the `token_count`-raises branch, and the datum ordering (a stub varying its vector per input would pin it). **THE FOREIGN BASELINE, REPORTED AND NOT FIXED (none of it is this slice's):** `docs/sessions/2026-09-27.md:975` — the same-date gate's single FAIL, a pre-rule file, HISTORICAL-DISCLOSED by the authoritative gate (`docs/sessions/2026-10-21.md` PASSES that gate) · `docs/tickets/TKT-106n-provider-embeddings-ingest-writer.md:110` and `docs/tickets/TKT-265-heading-one-per-line-gate.md:78` — raised ONLY by the ADVISORY `scripts/gate-decision-log-table.mjs`, whose pre-`db4dd739` splitter counts a pipe inside a backtick code span as a cell delimiter; the CANONICAL gate's own escape-aware, code-span-aware splitter counts both rows as 4 cells against 4-cell headers, so they are NOT findings there. **NO FILE UNDER `apps/ai/**` WAS CREATED, EDITED OR DELETED BY THIS CLOSE.** |
| 2026-10-21 | supervisor | TKT-288 REOPENED for the CUDA amendment (the user's directive: *fastembed must use CUDA if available*) | `Status` `done` → `in-progress`; the index status cell mirrored in the same commit. The first close verdict above stands as the record of what was verified then; this amendment re-opens the ticket for the CUDA change and re-runs the pipeline (testing → static → doc integrity → close). The amendment's two changes and the supersession of AC1/AC3 are recorded in the Decision log (2026-10-21, *The CUDA amendment*); the amendment's own acceptance criteria are AC18–AC23. Evidence for the re-open: the development host carries an NVIDIA RTX 4070 (CUDA UMD 13.4, `libcudnn.so.9`), and `fastembed-gpu` 0.9.0 + `onnxruntime-gpu` 1.31.0 were measured there — session providers `['CUDAExecutionProvider', 'CPUExecutionProvider']`, three-text embed **1.4 ms** against the CPU build's **38.6 ms**. The ticket's first close verdict is not edited or removed — it is the record of what was verified at that close, and the second cycle appends its own rows. Cutting a separate ticket was considered and rejected: the user directed that the change belong under this one, and this ticket's AC1/AC3 pin the very distribution the change swaps. |
| 2026-10-21 | backend-testing | TKT-288 TESTING GATE (the CUDA-amendment cycle — the test half of the pipeline) — run from the repo root at HEAD `9bf36145` (the tree carrying the amendment's commits `4c8ab8c2`, `7c4164e5`, `23b2f5cd`, `a60faed7`, `6e2f4cea`, `2ea9cac1`, `4e4d1ce9` and `f9f347b1`): `cd apps/ai && .venv/bin/python -m pytest -q`, then the per-file run `cd apps/ai && .venv/bin/python -m pytest tests/test_embedding_fastembed_cuda.py -v` and the run `cd apps/ai && .venv/bin/python -m pytest tests/test_embedding_fastembed.py tests/test_embedding_service.py -q` | **GREEN — every command exits `0`; no failing test and no red AC bar in this slice.** (a) The full suite → exit **0**, stdout `95 passed in 1.54s` — exactly the AC23 floor of 95, which is the **91** at this ticket's first close plus the **four** AC-named CUDA tests; three further reruns of the same command printed `95 passed` byte-identical apart from the timing line, so the green is deterministic, not a flake. (b) The CUDA file → exit **0**, stdout `4 passed in 1.05s`, all four node IDs individually PASSED. (c) The new module plus the vLLM client's own file → exit **0**, stdout `64 passed in 1.42s`. (d) **All TWENTY-THREE AC pass bars are GREEN** — every command, exit code and verbatim output is in this ticket's `## Verification`. (e) **House rule 5 confirmed:** the same **95** pass with every outbound socket blocked (`pytest -p nosock` → exit **0**) — no test opens a socket, no test reaches the Hugging Face Hub and **no weights are downloaded**; the fastembed and Hugging Face caches are byte-for-byte unchanged across the run and the Hub cache holds no `Qdrant/bge-base-en-v1.5-onnx-Q` artefact at all; and **no GPU is needed** — `CUDA_VISIBLE_DEVICES="" .venv/bin/python -m pytest -q` → exit **0**, `95 passed`. (f) **Mutation: 4/4 of the CUDA mapping's mutants are KILLED** — always-AUTO, always-CUDA, the true/false swap and the dropped `cuda` kwarg each turn the suite red (exit **1**), and each is killed by the AC19 test ALONE, so the mapping is genuinely pinned rather than a tautology. **Refs:** this lane's gate evidence is the `## Verification` section committed at `9bf36145`; the session section for this cycle is the `13:55:56` entry in `docs/sessions/2026-10-21.md`. |
| 2026-10-21 | backend-qa | TKT-288 STATIC GATE (the CUDA-amendment cycle — the QA gate's static half) — run from the repo root at HEAD `9bf36145` (the tree carrying the amendment's commits `4c8ab8c2` the amendment itself, `7c4164e5` the distribution swap, `23b2f5cd` the CUDA-aware backend, `a60faed7` the tests, `6e2f4cea` the docs, `2ea9cac1` the license registry, `4e4d1ce9` the manifest rows, `f9f347b1` the Supervisor's construction-expression correction, and `9bf36145` the testing lane's `## Verification`): `cd apps/ai && .venv/bin/python -m ruff check .` then `cd apps/ai && .venv/bin/python -m mypy src/` | **GREEN — both commands exit `0`; no static finding of any kind in this slice.** (a) `ruff check .` → exit **0**, stdout `All checks passed!`, preceded by the repo's PRE-EXISTING `tool.ruff` deprecation warning (`The top-level linter settings are deprecated in favour of their counterparts in the `lint` section` — `'ignore' -> 'lint.ignore'`, `'select' -> 'lint.select'`): that warning is the repo's existing config, NOT a finding in this slice, and it is byte-identical to the one the first cycle's static gate recorded. (b) `mypy src/` → exit **0**, stdout `Success: no issues found in 9 source files` — the count is the cut-commit's 8 plus the new `embedding_fastembed.py`, exactly as AC15 predicts; the project's `mypy` config is strict (`apps/ai/pyproject.toml`: `strict = true`, `warn_return_any`, `disallow_untyped_defs`, `disallow_incomplete_defs`, `check_untyped_defs`), and every line the amendment added (`EmbeddingCudaName`, `_EMBEDDING_CUDA_SELECTIONS`, `_cuda_env`, the `fastembed_cuda` field, `_cuda_device`, the `cuda=` argument) sits inside that strict scope. **REDACTION: no machine-local path appears in either command's output, so nothing needed redacting in this row; no repo-root, home-directory, temp or mount path is quoted here.** |
| 2026-10-21 | backend-qa | TKT-288 IMPLEMENTATION-DETAIL GRADE (the CUDA amendment) — the amendment's `## Implementation details` §2, §3, §6 and §8 as amended, graded against the LANDED code at `9bf36145`: `apps/ai/src/embedding_fastembed.py` read in full; the `embedding_service.py`, `embedding_fastembed.py`, `pyproject.toml`, `uv.lock`, `env.example`, `scripts/dev.sh`, `license-policy.md`, `fastembed_stubs.py`, `test_embedding_fastembed.py` and `test_embedding_fastembed_cuda.py` diffs read; the SHIPPED modules driven by a read-only probe OUTSIDE the repo (`apps/ai/**` NEVER modified) | **GRADE: B+** (scale A+ · A · A− · B+ · B · B− · C+ · C · C− · D+ · D · D− · F; the floor is B− — **this ticket is ABOVE the floor and is ACCEPTED**, with the ONE criterion-2 defect named below, its exact locations and its one-cell fix). The grade is set by criterion 2 and by the comparison with the FIRST cycle's A− on the same ticket: the amendment re-staled the very scope cell that close corrected, so this is a REGRESSION in the ticket's own bookkeeping, not in the code. **CRITERION 1 — SUFFICIENCY: A.** Every contract decision the amendment needed is fixed by the ticket, so an implementer could build it from the ticket alone: §2's `fastembed_cuda` row fixes the field's TYPE as the string `Literal["auto", "true", "false"]` (so the config holds a STRING, never the enum), its default `"auto"`, its env var `EMBEDDING_FASTEMBED_CUDA`, and its repair rule (trimmed, case-insensitive, three accepted values, any other → `auto` with a `logger.warning`); §3 fixes the construction — the exact expression `TextEmbedding(model_name=EMBEDDING_MODEL_ID, threads=config.fastembed_threads, cache_dir=config.fastembed_cache_dir, local_files_only=config.fastembed_local_files_only, cuda=_cuda_device(config.fastembed_cuda))` — the mapping table (`"auto"` → `Device.AUTO`, `"true"` → `Device.CUDA`, `"false"` → `Device.CPU`), and **WHERE the mapping lives**: §3 places it in `apps/ai/src/embedding_fastembed.py` and requires the `fastembed.common.types` import to happen INSIDE the function that uses it, so that module stays importable without fastembed — and §1's existing lazy-import rule ("keeps `apps/ai/src/app.py` importable without fastembed") closes the other door, so no implementer can put the mapping in `embedding_service.py` without breaking a rule the ticket states; §6 fixes the dependency placement (BOTH dev blocks, never `[project] dependencies`), the distribution swap and the lock delta; §8 fixes the two registry rows, the dated Changelog entry and the documentation set. Verified against the shipped code: `_cuda_device` lives in `embedding_fastembed.py` and imports `Device` inside the function; the shipped `EmbeddingCudaName` is exactly the ticket's `Literal`; the shipped `_cuda_env` trims, case-folds and repairs to `auto`; the shipped construction passes the five kwargs the ticket names and no sixth. **CRITERION 2 — BOUNDARY TRUTHFULNESS: B.** The amendment's own boundaries are TRUE of the tree and every scope item checks out item by item: the vLLM client's behaviour, error codes and `serve_args()` are unchanged — `class EmbeddingService`'s BODY is byte-identical across the cut commit `d4640e5e`, the pre-amendment `670a60d2` and HEAD (8372 bytes, one sha256, measured by extracting the class body from each revision; only the class STATEMENT's base-class token differs, and that token was introduced in the FIRST cycle, not by the amendment), so `serve_args()` is inside that byte-identical body; the route is unchanged (`git diff d4640e5e HEAD -- apps/ai/src/embedding_routes.py` is EMPTY); the servicer's four `except` clauses (lines 412, 418, 428 and 445), its auth interceptor, its deadline and its response shape are unchanged — the file's ONLY diff is the import and the constructor annotation, both re-annotations; NOTHING in `apps/core`, `apps/gateway`, `apps/web`, `infrastructure/` or any deployment manifest is touched — the amendment's EIGHT commits' complete path set is `apps/ai/**`, `docs/architecture/license-policy.md`, this ticket and the index row; the model pin occurs EXACTLY ONCE across `apps/ai/src/` (one path, one occurrence, in `embedding_service.py`) and `EMBEDDING_VECTOR_DIM` is still `768`; the production install still carries NEITHER fastembed NOR ONNX Runtime (`uv export --locked --no-dev --no-hashes` exits `0` with no match, while the same export WITH the dev extra carries 16 matching lines, so the negative is a real absence and not an inert pattern); the `model_version` stamp is DEVICE-FREE (`f"{model_name}@fastembed/{FASTEMBED_ARTIFACT_REPO}"` carries no device token), which is the amendment Decision log's own reasoning, measured there as a max absolute difference of `3.079e-4` between the two providers against the ~1e-3 fastembed-versus-vLLM boundary this ticket already draws; the five pre-existing license-registry rows are UNTOUCHED (the registry diff is three ADDED lines — two rows and one Changelog entry — and no edited line), so AC16's bar stays green; and the two new rows carry `cleared` in the Status column (field `$5`) and the tier in the Notes column (field `$8`, `Tier GREEN.`), which the two cannot be confused. **THE ONE DEFECT (criterion 2): the `## Scope boundary` table's first row — the cell the FIRST close corrected for exactly this class of error — is now FALSE of the tree.** It says "§2 adds five fields to it (`backend` plus the four `fastembed_*` knobs) and five `EMBEDDING_*` env vars" and enumerates five env vars ending at `EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY`; the amendment added a SIXTH field and a SIXTH env var (`EMBEDDING_FASTEMBED_CUDA`), so the cell's enumeration is now incomplete — `EmbeddingConfig` gains SIX fields and SIX `EMBEDDING_*` env vars. The cell's CONCLUSION survives (the new knob defaults to `auto` and is read by the fastembed backend only: `rg -n fastembed_cuda apps/ai/src/` finds the field and its one `from_env` line in `embedding_service.py` and its ONE read in `embedding_fastembed.py`, so the vLLM path's effective env surface is still unchanged), but the count and the list are wrong. TWO SMALLER INSTANCES of the same slip: §2's opening sentence still reads "gains one field and four fastembed-specific fields" (it gains one field and FIVE), contradicting §2's OWN table six lines below it (six rows), and §8's first bullet still says `env.example` gains "the four `EMBEDDING_FASTEMBED_*` knobs" (five) — though §8's later amendment paragraph does cover the fifth knob, so §8 as a whole is complete. NONE of the three breaks an AC bar, misstates a code contract, or moves a boundary the implementer acted on: each is the ticket's own bookkeeping of a fifth knob and each is a one-cell wording fix. **CRITERION 3 — AC / DETAIL AGREEMENT: A−.** AC18–AC23 describe the same shape the amended §2, §3, §6 and §8 fix: the knob's default and repair rule ↔ §2's `fastembed_cuda` row; the mapped `Device` reaching the engine ↔ §3's construction expression; the two registry rows with `cleared` in Status and the tier in Notes plus "this ticket's five existing rows untouched" ↔ §8's amended paragraph; the knob documented in both places ↔ §8's amended paragraph; the docstring's GPU posture ↔ §1's amended paragraph; the whole suite still green with the two source-scan guards ↔ AC23. AC1 and AC3 were superseded by a dated row naming what it replaces (their substance was the distribution's name), and the tree matches their amended text: `fastembed-gpu` appears twice in the dev blocks and never in `[project] dependencies`, and the lock resolves `fastembed-gpu` 0.9.0 and `onnxruntime-gpu` 1.31.0 with NEITHER `fastembed` nor `onnxruntime` present — and the lock delta is exactly TWO removals and TWO additions with **no version line changed anywhere in the lock diff**, which is §6's "no other move" claim confirmed more strongly than the ticket states. **THE AC17 SUPERSESSION — JUDGED CORRECTLY; IT IS NOT A SILENT BAR-WEAKENING.** The implementer found AC17 and AC21 mutually unsatisfiable, amended AC17's exact count from `4` to `5`, and recorded the supersession in a dated Decision-log row that names what it replaces, carries the unsatisfiability proof (two greps over the same file), and states the rejected alternative of weakening the bar to `≥ 4`. It is the right call on the merits: AC21 and §8 REQUIRE `EMBEDDING_FASTEMBED_CUDA` in `env.example`, and AC17's own regex `EMBEDDING_FASTEMBED_[A-Z_]+` matches that name, so the two bars could not both hold as written — a bar no implementation can satisfy is not a check, and leaving it at `4` would report a defect in a correct implementation and send the next lane hunting for a knob to remove. It is recorded the way the repo requires: a NEW dated row, never a rewrite; the FIRST cycle's close-verdict row is byte-IDENTICAL between the close commit `d6779ed1` and HEAD (12589 characters, compared byte for byte), so the closed verdict was NOT touched; and the amendment was made while the ticket was REOPENED (`in-progress`), never on a closed ticket. And the count is TRUE OF THE TREE, not merely convenient: `grep -oE 'EMBEDDING_FASTEMBED_[A-Z_]+' apps/ai/env.example` yields exactly FIVE distinct names — `EMBEDDING_FASTEMBED_BATCH_SIZE`, `EMBEDDING_FASTEMBED_CUDA`, `EMBEDDING_FASTEMBED_CACHE_DIR`, `EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY`, `EMBEDDING_FASTEMBED_THREADS` — and the four pre-amendment knobs kept their names, their defaults and their repair rules (the `embedding_service.py` diff adds the fifth field and one `from_env` line and edits nothing else). **THE TESTING LANE'S SEVEN GAPS (G1–G7) — RE-VERIFIED BY THIS LANE: ALL SEVEN ARE TEST GAPS, NOT DEFECTS.** A read-only probe outside the repo drove the SHIPPED modules (18 checks, 18 passed) and confirms the shipped code is correct on every one: G1 the knob IS trimmed (`"  true  "` → `true`, `"\tFALSE\n"` → `false` — `_cuda_env` does `raw.strip().lower()`); G2 the dataclass field default IS `"auto"`; G3 the construction DOES pass `model_name=EMBEDDING_MODEL_ID` (the pin), `threads`, `cache_dir` and `local_files_only` — the probe recorded exactly those five kwargs; G4 `providers` is NOT passed (the recorded kwarg set is `cache_dir`, `cuda`, `local_files_only`, `model_name`, `threads`); G5 the CUDA-required failure path IS mapped to `engine-unavailable` — a factory raising fastembed's own `ValueError("Provider CUDAExecutionProvider is not available …")` produced `reason='engine-unavailable'`, `ready=False`, with no exception escaping; G6 the REAL `fastembed.TextEmbedding.__init__` does accept a `cuda` parameter (typed `bool` or `Device`, defaulting to `Device.AUTO`), and `_cuda_device` maps `auto`/`true`/`false` onto `Device.AUTO`/`Device.CUDA`/`Device.CPU`; G7 the construction DOES run through `asyncio.to_thread` (the probe recorded the call). **MATERIALITY OF G5 — A REAL GAP, BUT NOT A MATERIAL ONE FOR THIS SLICE, AND NOT A DEFECT.** It is a gap because the suite never drives a failing engine (the only `engine-unavailable` scenario asserted is the `ImportError` half of AC12), so the whole construction-failure branch — which is also the branch the Prerequisites promise for a Hugging Face Hub outage — is unasserted; but it is not material HERE because (i) the shipped code is CORRECT on that path (proved above, not assumed), (ii) the path is reachable only when the CUDA execution provider is ABSENT FROM THE BUILD'S PROVIDER LIST, and the amendment mandates the GPU build, whose list carries CUDA — measured on this host: `onnxruntime` 1.31.0 lists `['TensorrtExecutionProvider', 'CUDAExecutionProvider', 'CPUExecutionProvider']`, and it STILL lists CUDA with the device hidden — so on the mandated configuration `Device.CUDA` never raises; and (iii) the failure it would catch is a one-off configuration error, surfaced on `/readyz` as a reason string with the app still serving, which is exactly the contract §3 promises. **WHAT THE CLOSER MUST KNOW (three items; none blocks the close):** (1) the `## Scope boundary` cell and the two smaller counts are stale and should be corrected in the close commit, each recorded by a dated Decision-log row as this ticket's own convention requires — the first close corrected the same cell the same way; (2) a PRECISION NOTE on the knob's `"true"` semantics, for the record rather than as a blocker: `Device.CUDA` makes the CUDA provider REQUEST explicit, it does not make CUDA EXECUTION mandatory. fastembed raises `ValueError("Provider CUDAExecutionProvider is not available …")` only when the provider is absent from `ort.get_available_providers()` — a BUILD-level fact — and on the mandated GPU build the provider is present even with no device, so ONNX Runtime falls back to the CPU itself and fastembed emits a `RuntimeWarning`; the backend then records `ready`, not `engine-unavailable`. §2's row and `env.example` say "true requires CUDA (the backend then reports engine-unavailable when the provider is absent)", which is literally TRUE of fastembed's build-level check and NOT a device-level guarantee; the amendment's own Decision log states the mechanism correctly ("`get_available_providers()` is a build-level fact … ONNX Runtime then falls back to the CPU on its own"), so the ticket is self-consistent in its reasoning and only that one phrase in §2 and `env.example` is loose — the closer may want to tighten it; (3) the AC17 count of `5` is TRUE of the tree and its supersession is properly recorded, so the close can tick AC18–AC23 on their own bars and cite this row together with the static-gate row. **REDACTION:** no absolute repo-root, home-directory, temp or mount path is quoted in this row; the probe ran from a scratch directory outside the repository and `apps/ai/**` was NEVER modified — no file under `apps/ai/**` was created, edited or deleted by this lane. |
| 2026-10-21 | devops-qa | TKT-288 DOC-INTEGRITY GATE (the FINAL gate of the QA pipeline — the CUDA-amendment cycle) — the authoritative gate `node scripts/gate-doc-integrity.mjs` and `node scripts/gate-doc-integrity.mjs --quiet`, run from the repo root over the working tree at HEAD `27564dfa`, plus the supporting gates `node scripts/gate-session-stamp-order.mjs`, `node scripts/gate-session-stamp-future.mjs`, `node scripts/gate-session-stamp-same-date.mjs`, `node scripts/gate-ticket-uniqueness.mjs`, `node scripts/gate-ticket-scope-clarity.mjs`, `node scripts/gate-audit-placeholder.mjs`, `node scripts/gate-done-ac-ticked.mjs` and the ADVISORY `node scripts/gate-decision-log-table.mjs`; READ-ONLY — the gate has no `--fix` path and no code path that opens a file under `docs/` for writing, and this lane wrote nothing under `docs/` either apart from this one Audit row and its session section | **GREEN — exit `0`; REGRESSION `0`; HISTORICAL-DISCLOSED `260`; PLACEHOLDER `1`; UNDATED `0`; THE CLOSE MAY PROCEED on the doc-integrity gate.** Verbatim from `node scripts/gate-doc-integrity.mjs`: `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=260  PLACEHOLDER=1  UNDATED=0` and `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` — the `--quiet` run prints the same two lines and also exits `0`, and the per-check REGRESSION column is `0` on ALL THIRTEEN checks (S1 0, S2 0, S3 0, D1 0, D2 0, D3 0, L1 0, L2 0, L3 0, L4 0, L5 0, L6 0, L7 0). The single PLACEHOLDER is `docs/sessions/TEMPLATE.md:5` — the template's own placeholder line, not a defect. **READ THE TOTALS, NOT JUST THE VERDICT:** the gate is green BY CONSTRUCTION at adoption — every pre-existing lifecycle defect is pinned in `LIFECYCLE_BASELINE` and classifies HISTORICAL-DISCLOSED — so its value from adoption forward is catching NEW drift, and the `0` is the number that matters. **NO FINDING NAMES THIS SLICE:** a grep of the FULL gate output for `TKT-288` returns EMPTY (grep exit `1`) — no REGRESSION and no HISTORICAL-DISCLOSED finding names TKT-288, its ticket file, or anything this slice appended. **THE ADVISORY vs THE CANONICAL GATE (re-measured today, not inherited):** the ADVISORY `scripts/gate-decision-log-table.mjs` exits `1` with `Decision-log table gate — 17 finding(s), 2 REGRESSION` at `docs/tickets/TKT-106n-provider-embeddings-ingest-writer.md:110` and `docs/tickets/TKT-265-heading-one-per-line-gate.md:78`; the CANONICAL gate raises NEITHER — its D2 REGRESSION count is `0` and its three D2 findings are HISTORICAL-DISCLOSED at `docs/tickets/TKT-073-production-openbao-deployment.md:79`, `docs/tickets/TKT-110-spike-finishlogin-undefined.md:54` and `docs/tickets/TKT-192-channel-scoped-verifier-read.md:194` — a DISJOINT set. Re-counted with the canonical splitter's own rules, BOTH advisory rows are 4 cells against 4-cell headers (the naive counts are 5 and 5): the extra pipe sits INSIDE a backtick code span, and the advisory carries the pre-`db4dd739` splitter that counts a code span's pipe as a cell delimiter. So under the canonical gate both rows are NEITHER REGRESSION nor HISTORICAL-DISCLOSED: they are simply NOT findings there. BOTH ARE FOREIGN: TKT-106n is TRACKED and CLEAN in the working tree, and `docs/tickets/TKT-265-heading-one-per-line-gate.md` is another lane's UNTRACKED file. **FOREIGN baseline, reported and NOT rewritten:** `docs/sessions/2026-09-27.md:975` — the same-date gate's single FAIL (exit `1`, `TOTAL: 1164 stamps across 48 file(s), 1 violation(s)`), a pre-rule file the canonical gate classifies HISTORICAL-DISCLOSED under S3; this slice's own `docs/sessions/2026-10-21.md` PASSES that gate. **THE TWO-CYCLE AUDIT TABLE (measured with the canonical escape-aware, code-span-aware splitter):** the table is CONTIGUOUS (header and separator at 4 cells, 9 data rows before this one) and each cycle reads test → static → doc integrity → close, the second cycle's rows sitting below the first cycle's close-verdict row — which is BYTE-FOR-BYTE UNCHANGED: all six first-cycle rows were extracted from `d6779ed1` and from HEAD and compared by sha256, and EVERY PAIR IS IDENTICAL (the close-verdict row is 12589 characters, one sha256 on both sides), so the second cycle APPENDS and no closed verdict was rewritten. **ONE STRUCTURAL FINDING, REPORTED AND NOT REWRITTEN:** the Supervisor's re-open row is a FIVE-cell row in a FOUR-column table — it splits the single `Result + refs` column into two — and it is the ONLY cell-count malformation in the table (the other eight rows are exactly 4 cells). The canonical gate does NOT raise it, and the reason is measured rather than assumed: the gate's D2 cell-count check runs on DECISION-LOG tables only, while the Audit table is covered by L7, which asserts only that the `## Audit` section is PRESENT, so no cell-count rule binds it. This lane did not edit it — rewriting another lane's row is outside this slice, and the house rules bar this gate from normalising anything under `docs/` — and it is reported here for its owner. **THE REST OF THE TICKET'S DOCUMENTATION STATE:** the `## Decision log` is CONTIGUOUS with 26 data rows, EVERY one of them exactly 4 cells against the 4-cell header, dates non-decreasing (all `2026-10-21`), and every row carrying both a substantive reasoning cell and a rejected-alternatives clause; its last two rows are the amendment's own — the CUDA-amendment row superseding AC1/AC3 and the row AMENDING AC17's distinct-knob count from `4` to `5` with the unsatisfiability proof. The `## Acceptance criteria` carry 23 boxes — AC1–AC17 ticked, AC18–AC23 UNTICKED, which is CORRECT at this stage because the ticket is `in-progress` and `gate-done-ac-ticked.mjs` binds only to `done` tickets (its verdict is PASS, REGRESSION `0`) — and AC1, AC3 and AC17 each carry their own dated `AMENDED 2026-10-21 (the CUDA amendment)` marker in the box text. The `## AC waivers` section is ABSENT, which is CORRECT: `docs/tickets/TEMPLATE.md` directs that the table be left out entirely when there are no waivers, and this ticket has none. The `## Files touched (TKT-288)` manifest is 3 cells throughout across 34 data rows, each naming a SHA. The `## Scope boundary` table is 3 cells throughout and its first row now enumerates SIX `EmbeddingConfig` fields and SIX `EMBEDDING_*` env vars including `EMBEDDING_FASTEMBED_CUDA` — the stale five-counts the QA lane named were corrected by the Supervisor in `07fe459d`. **REDACTION:** the gate's own report line prints the corpus root as an ABSOLUTE path; it is REDACTED here to `<repo-root>`, and no temp dir, home dir, mount point or repo-root path appears in this row — no command, exit code, count or verdict was altered by the redaction. **Refs:** this gate's session commit `e572948c` (`docs(sessions): record TKT-288's CUDA amendment doc-integrity gate section (devops-qa)` — its only path is `docs/sessions/2026-10-21.md`); the ticket commit that carries this row lands directly on top of it. |
| 2026-10-21 | backend-lead | TKT-288 CLOSE VERDICT (the CUDA amendment's close — the team's close, `## Plan` step 7, run on the CLOSED corpus) — EVERY one of the TWENTY-THREE AC pass bars RE-RUN VERBATIM by the closer from the repo root on the working tree at HEAD `09bed0dd`, each printed value and exit code compared against the ticket's own pin; the three gates cited from the `## Audit` rows above and re-run on the corpus this commit produces; the commit census re-run as a LIVE query | **CLOSE VERDICT: ACCEPTED — TKT-288 is `done`. 23/23 AC boxes ticked (AC1–AC17 with AC1, AC3 and AC17 amended, plus the amendment's AC18–AC23), 23/23 AC bar groups GREEN on their pinned printed values, 0 blocking findings across the three gates, every commit of both cycles landed and correctly scoped, and NO file under `apps/ai/**` was created, edited or deleted by this close.** **AC-BY-AC, RE-RUN BY THE CLOSER (each bar's PRINTED VALUE and EXIT CODE, against the ticket's pin):** AC1 `grep -c 'fastembed-gpu>=0.9.0,<0.10.0' pyproject.toml` → `2` (pin `2`, exit `0`); the `[project]`→`[project.optional-dependencies]` window piped to `grep -c 'fastembed'` → `0` (pin `0`, exit `1`); `grep -c 'fastembed>=0.9.0,<0.10.0'` → `0` (pin `0`, exit `1`) · AC2 `grep -c 'requires-python = ">=3.12,<3.14"'` → `1` (pin `1`, exit `0`) · AC3 the lock-dict probe prints `{'fastembed-gpu': '0.9.0', 'onnxruntime-gpu': '1.31.0', 'vllm': '0.10.0', 'transformers': '5.19.0', 'tokenizers': '0.23.3', 'numpy': '2.2.6', 'pydantic': '2.10.6', 'huggingface-hub': '1.33.0'}` — EQUAL to the wanted dict, exit `0`; `grep -cE '^name = "(fastembed\|onnxruntime)"$' uv.lock` → `0` (pin `0`, exit `1`) · AC4 `uv export --locked --no-dev --no-hashes` resolved 161 packages and the chained `! grep -qi 'fastembed\|onnxruntime'` guard exited `0`; the NON-VACUITY probe (the same export WITH the dev extra) prints `16` matching lines, so the negative is a real absence and not an inert pattern · AC5 the three node IDs → `3 passed`, exit `0` · AC6 `test_fastembed_returns_768_dim_vector` → `1 passed`, exit `0` · AC7 `test_fastembed_model_version_is_distinct_from_vllm` → `1 passed`, exit `0` · AC8 `test_fastembed_sends_raw_text_without_prefix` → `1 passed`, exit `0` · AC9 `test_fastembed_does_not_block_the_event_loop` → `1 passed`, exit `0` · AC10 `test_fastembed_rejects_wrong_dimension` → `1 passed`, exit `0` · AC11 `test_fastembed_readyz_is_ready_without_upstream` → `1 passed`, exit `0` · AC12 `test_fastembed_missing_engine_is_not_ready` → `1 passed`, exit `0` · AC13 the whole suite → `95 passed`, exit `0`, and BOTH source-scan guards exit `1` with ZERO hits · AC14 `rg -l 'BAAI/bge-base-en-v1\.5' apps/ai/src/ --glob '!**/src/gen/**'` prints exactly ONE path — `apps/ai/src/embedding_service.py` — exit `0` · AC15 `ruff check .` → `All checks passed!`, exit `0`; `mypy src/` → `Success: no issues found in 9 source files`, exit `0` · AC16 all SIX registry bars exit `0` (the five rows exist; field `$5` is `cleared`; field `$8` carries `GREEN`; the dated changelog entry names the adoption; the `fastembed` row carries `0.9.0`; the `fastembed` row carries `https://github.com/qdrant/fastembed`) · AC17 all FIVE bars exit `0` (`EMBEDDING_BACKEND` count `2` in `env.example`; the distinct `EMBEDDING_FASTEMBED_*` count `5` — the AMENDED count — and the five distinct names are `EMBEDDING_FASTEMBED_BATCH_SIZE`, `EMBEDDING_FASTEMBED_CACHE_DIR`, `EMBEDDING_FASTEMBED_CUDA`, `EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY`, `EMBEDDING_FASTEMBED_THREADS`; `EMBEDDING_BACKEND` count `1` in `scripts/dev.sh`; `EMBEDDING_FASTEMBED` count `6` in `scripts/dev.sh` (pin ≥ 4); the re-run-the-ingest instruction present in `env.example`) · AC18 the three CUDA-knob node IDs → `3 passed`, exit `0` · AC19 `test_the_configured_cuda_value_reaches_the_engine` → `1 passed`, exit `0` · AC20 all FIVE registry bars exit `0` (the two GPU rows exist with `cleared` in Status and `GREEN` in Notes; the dated changelog entry names the `fastembed-gpu` adoption; the `fastembed-gpu` row carries `0.9.0`; the `onnxruntime-gpu` row carries `1.31.0`; this ticket's own five rows are still present) · AC21 `grep -c 'EMBEDDING_FASTEMBED_CUDA' apps/ai/env.example` → `1` (pin ≥ 1, exit `0`); the same grep on `apps/ai/scripts/dev.sh` → `2` (pin ≥ 1, exit `0`) · AC22 `grep -qi 'no GPU exists anywhere in this tree' apps/ai/src/embedding_service.py` → exit `1` (the superseded sentence is GONE); `grep -ci 'cuda' apps/ai/src/embedding_service.py` → `18` (pin ≥ 1, exit `0`) · AC23 the whole suite → `95 passed` (pin ≥ 95), exit `0`, and BOTH source-scan guards exit `1` with ZERO hits. **NO BAR DISAGREED WITH ITS PIN — the close is not conditional.** **THE THREE GATES, CITED FROM THE ROWS ABOVE (same dates, same owners, same commit SHAs):** `backend-testing`, 2026-10-21 — the CUDA-amendment TESTING GATE **GREEN**, its evidence committed at `9bf36145d3f7382e0602716c1429783a3e5ffb62` and its `## Audit` row at `09bed0dd926308d1986438595d2ba42faa285b7b`: the suite at `95 passed` (the 91 at the first close plus the four AC-named CUDA tests), the per-file CUDA run at `4 passed`, the new module plus the vLLM client's own file at `64 passed`, ALL TWENTY-THREE AC bars green, house rule 5 proven (95 pass with every outbound socket blocked, no weights downloaded, **no GPU needed** — `CUDA_VISIBLE_DEVICES="" pytest -q` also passes), and the CUDA mapping pinned by a mutation harness (4/4 mutants killed, each by the AC19 test ALONE) · `backend-qa`, 2026-10-21 — the CUDA-amendment STATIC GATE **GREEN** and the IMPLEMENTATION-DETAIL GRADE **B+**, committed at `db2c85459b78baf363a9d0a44aec1023d1cc4a32`: `ruff check .` exit `0` (`All checks passed!`), `mypy src/` exit `0` (`Success: no issues found in 9 source files`) · `devops-qa`, 2026-10-21 — the CUDA-amendment DOC-INTEGRITY GATE (the FINAL gate) **GREEN**, its session section at `e572948c4ab77d6fb170148a9defea8ae1babe1e` and its `## Audit` row at `aa8c5828996305d72a1bbbfe2d801d4fc72db492`: exit `0`, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=260 PLACEHOLDER=1 UNDATED=0`, `VERDICT: PASS`, no finding of any class naming TKT-288. **THE QA LANE'S GRADE — B+ (floor B−), ABOVE THE FLOOR, ACCEPTED.** The grade is set by criterion 2 (boundary truthfulness) and by the comparison with the FIRST cycle's A− on this same ticket: the amendment re-staled the very scope cell the first close had corrected, so the B+ is a REGRESSION IN THE TICKET'S OWN BOOKKEEPING, NOT IN THE CODE. The QA lane's criterion 1 (sufficiency) is **A** and its criterion 3 (AC/detail agreement) is **A−**. **THE QA LANE'S JUDGEMENT ON THE AC17 SUPERSESSION — JUDGED CORRECTLY; IT IS NOT A SILENT BAR-WEAKENING:** AC21 and §8 REQUIRE `EMBEDDING_FASTEMBED_CUDA` in `env.example`, and AC17's own regex `EMBEDDING_FASTEMBED_[A-Z_]+` matches that name, so AC17 and AC21 were MUTUALLY UNSATISFIABLE as written — a bar no implementation can satisfy is not a check — and the amendment moved the count from `4` to `5` by a NEW dated Decision-log row (never a rewrite), carried the unsatisfiability proof (two greps over the same file) and stated the rejected alternative of weakening the bar to `≥ 4`. The closer RE-MEASURED the count against the tree rather than taking the lane's word for it: the distinct-name probe over `apps/ai/env.example` prints `5`, and the five names are listed above, so the amended bar is TRUE of the tree. **THE COMMIT CENSUS — EVERY LANDING COMMIT OF BOTH CYCLES, BY FULL 40-char SHA, SELECTED FROM THE LIVE QUERY `git log --grep='Refs: TKT-288' --format='%H %s'` BY PATH AND SUBJECT (NO COUNT IS ASSERTED — a stored count of a set that grows with every doc commit is false the moment it is written):** `d4640e5e7346db917a0a2543e190c836cbe44c88` — the cut (the ticket with its implementation details, decision log and seventeen mechanically-executable ACs) · `d35cc87e8a57babbd7d494ef84b4943190ca983e` — the index row · `7a404352229e6e08c3decbd0988538755fc776db` — the pass-1 pre-flight fix set (28 settled rulings) and five new decision-log rows · `3775836238b0cd1766ea76ec66b59df5e7d32ae1` — the Supervisor's three pass-1 corrections (the staleness citation, §4's code block, the index tag mirror) · `8841917cfd1f5ab6e8108bdf4c16bfc21da82e4e` — the pass-2 pre-flight fix set (16 settled rulings) and four new decision-log rows · `4908bb5b255c35cd088a020dffe9017e2d45a253` — the Supervisor's pass-2 corrections (the manifest row; `backend-qa`'s pending QA role restored) · `12dbbb36ee178f1a0727026e5056bc4c54e20a4f` — the pass-3 pre-flight fix set (13 settled rulings) · `4ede23190900238236e8bed6c8733513a3845804` — the session section for the cut and the three pre-flight passes · `ce387e6274681d2ed8741094cd3ab71fda399921` — the pass-4 pre-flight fix set (the last blocker and the advisories) · `d2d12522f944345570ff5d7f6e76603a465785b1` — the pass-5 bookkeeping (the `## Risks` cache-rename correction and its decision-log row) · `162440134deeb343b005a15c7438f5ea1268d705` — the implementation (the `EmbeddingBackend` seam, the two new closed-vocabulary reasons, the `EMBEDDING_BACKEND` knob with its four fastembed knobs and the `_bool_env` helper, the new `embedding_fastembed` module, the backend-dependent composition root, the servicer re-annotation) · `1e8a7b1325af0b87afdfa66172b61bc58bc6c55b` — fastembed as a DEV-ONLY dependency in both dev blocks and the `requires-python` narrowing, with the regenerated lock · `65e837f4840a7eed1605f0a7a6a034cd94c9fc78` — the stub engine (no weights, no socket, no process) and the ten AC-named tests plus the seam's guards · `98b1b4e6c209a26a4af38562ba3740c8a797b56e` — the knob's documentation (`env.example`, `scripts/dev.sh`, the dev-only marking, the re-run-the-ingest instruction) · `b81bda880757d9b0638c9f75c1a23f32e36a7860` — the five cleared license-registry rows, the dated changelog entry and the primary-source citations · `670a60d2c925f5ac2f03b9932e80cc39fbc8daea` — the implementing lane's manifest rows and the `tech-stacks.md` shared-index-race decision-log row · `55a80db662739e34a41e8d24e9a70cfcb060c308` — the testing lane's cycle-1 `## Verification` · `62c1f105ea5ef46d987b5da83f63bd1ce08caf32` — the shared-index-race disclosure (the testing lane's session section carried into a concurrent lane's commit; no rewrite) · `c1d3ce88b7122b06ec8c3e239832389132aeaaf2` — the QA lane's cycle-1 verdict (the static gate, the grade A−, the consumed-contract + scope verification) and its session section · `b48e25e746f202dea760b911b47499475a7adbf9` — the testing lane's cycle-1 `## Audit` row · `e7e8ca7d1925e5a6ae61fbd3f674546889c359eb` — the doc-integrity lane's cycle-1 session section · `f8971b061fe193b0d7d6041126de7a17ebf302d7` — the doc-integrity lane's cycle-1 `## Audit` row · `d6779ed1b34a1468b02e6ac4440d927bf2431f13` — the FIRST close by backend-lead (the ticket's `Status` → `done`, the seventeen AC ticks, the first close-verdict row) · `4c8ab8c215fcbf38ef3dbbc37900be8be65e4b55` — the RE-OPEN for the CUDA amendment (`Status` `done` → `in-progress`, the index status cell mirrored in the same commit, the amendment's Decision-log row and its AC18–AC23) · `7c4164e5c7f332af88553dcef73f9fc032709428` — the CUDA-enabled distribution (`fastembed-gpu` in both dev blocks in place of the CPU `fastembed`, with the regenerated lock) · `23b2f5cdcc55f28809744584ec4e4b7b7e018b2f` — the CUDA-aware backend (the `EMBEDDING_FASTEMBED_CUDA` knob, the `Device` mapping, the `cuda=` argument, the corrected GPU posture in the module docstring) · `a60faed7dbfd56b2464c602f62d9fbe87caa54ec` — the four AC-named CUDA tests and the recording engine stub · `6e2f4ceaf7f97b90c8c3bbb1507e69e4ccf02616` — the CUDA knob's documentation (`env.example` and `scripts/dev.sh`) · `2ea9cac10bbc8e41d926b2ef7319b21d7c217866` — the two GPU license-registry rows and the dated `## Changelog` entry · `4e4d1ce9bb92695736679a7378b4318efd501709` — the CUDA amendment's manifest rows and the Decision-log row recording the AC17 pass bar's necessary amendment · `f9f347b1b6fb32c93ceca248d8fe4378fbd63807` — the Supervisor's correction of the stale CUDA construction expression · `9bf36145d3f7382e0602716c1429783a3e5ffb62` — the testing lane's cycle-2 `## Verification` and its session section · `db2c85459b78baf363a9d0a44aec1023d1cc4a32` — the QA lane's cycle-2 verdict (the static gate and the grade B+) and its session section · `07fe459d9dc000b99eadf4f6edf6a5e4b1252473` — the Supervisor's three stale knob counts · `27564dfad2cecab1e2c0d64f50bde6ba64a844dd` — the Supervisor's precision on the knob's `"true"` CUDA semantics · `e572948c4ab77d6fb170148a9defea8ae1babe1e` — the doc-integrity lane's cycle-2 session section · `aa8c5828996305d72a1bbbfe2d801d4fc72db492` — the doc-integrity lane's cycle-2 `## Audit` row · `07ee6bf60448e983cb08d8fd641d5428a66ab23f` — the Supervisor's fold of the re-open `## Audit` row into the table's four columns · `09bed0dd926308d1986438595d2ba42faa285b7b` — the testing lane's cycle-2 `## Audit` row · **plus this close commit** (`TBD (this commit — the close)` — a commit cannot carry its own SHA). **TWO PROVENANCE ROWS — the CONTENT is this slice's, the SHA is a CONCURRENT lane's, and both are KEPT so the misattribution stays on the record rather than being rediscovered:** `118d6f71787ec3659222bac4c8b105b4be54f79b` — the frontend-qa lane's TKT-207o commit that ABSORBED the testing lane's cycle-1 TKT-288 session section (shared-index race; the split is disclosed at `62c1f105`) · `ce7891875c05ce84a75486c09050872af0bf198a` — the frontend-dev lane's TKT-207o commit that ABSORBED the `docs/architecture/tech-stacks.md` §P dev-only note this ticket required (the content is intact in HEAD; the Decision-log row of 2026-10-21 records the race and the no-rewrite decision). **THREE COMMITS EXCLUDED, BY THE TICKET'S OWN DISAMBIGUATION RULE (the number `TKT-288` was USED, FREED and REUSED inside the same corpus, so the footer grep is NOT a slice filter):** `db0a66a26b8c3e06e2215625e2db6c0f9e528532` (the camera-preview cut), `f767228558f986d96e455d7841d3ea6cb1bb7694` (the camera-preview promotion) and `fd53a810229cfcd7243119f9518432c39d7eac69` (the camera-preview pass-3 fix set) — all three belong to the frontend camera-preview slice (re-lettered [TKT-207m](../tickets/TKT-207m-camera-preview-autoplay.md)), touch only that ticket and the index, and are NOT filed as this slice's. **STATUS FLIP, IN THIS COMMIT:** `- **Status:**` `in-progress` → `done`, and the index row `docs/tickets/README.md:450`'s STATUS cell `in-progress` → `done` (its title, type, tags and priority cells left byte-identical); the 23 AC boxes ticked (AC18–AC23 newly ticked in this commit; AC1–AC17 were ticked at the first close); the `## AC waivers` section remains ABSENT, which is correct — there are NO waived ACs, and `docs/tickets/TEMPLATE.md` directs that the table be left out entirely when there are no waivers. **THE RESIDUAL SURFACE — RECORDED, NOT WAIVED, AND NOT A DEFECT.** The testing lane's cycle-2 coverage assessment names SEVEN behaviours the suite does not pin, and the QA lane re-verified every one of them, by a read-only probe driving the SHIPPED modules outside the repository, as **TEST GAPS, NOT CODE DEFECTS** — the shipped code is CORRECT on all seven: G1 the knob's **trimming** is unobservable (a whitespace-padded value is repaired rather than accepted, and the test cannot tell the two apart; the shipped `_cuda_env` does `raw.strip().lower()`) · G2 the **dataclass field default** (`EmbeddingConfig().fastembed_cuda`) is unobservable because `from_env` always supplies the value (the shipped default is `"auto"`) · G3 the **constructor's other kwargs are never asserted**, so a mutant handing the engine the wrong 384-dimension model would leave the WHOLE 95-test suite green — the shipped construction does pass `model_name=EMBEDDING_MODEL_ID` plus `threads`, `cache_dir` and `local_files_only` verbatim, but the suite would not notice if it stopped · G4 the claim "`providers` is never passed" is **unasserted** (the shipped construction passes no `providers`, and fastembed warns only when `providers` is passed together with an explicit `Device.CUDA`) · G5 the **CUDA-required failure path** is **never driven** (the stub never fails, so `engine-unavailable` on that path is unasserted; the shipped code maps fastembed's own `ValueError("Provider CUDAExecutionProvider is not available …")` to `engine-unavailable`, with no exception escaping) · G6 nothing checks that the **real `fastembed.TextEmbedding` accepts a `cuda` kwarg** (the stub takes `**kwargs`; verified out-of-band against the installed fastembed 0.9.0 — `TextEmbedding.__init__` takes a `cuda` parameter typed `bool` or `Device`, defaulting to `Device.AUTO`) · G7 the construction's **worker thread** is unasserted (a mutant replacing `asyncio.to_thread` with an inline call SURVIVES) — a **pre-existing** gap, not one the amendment introduced. The CYCLE-1 five surviving mutants (V1 the construction-failure reason mapping, V2 the `stop()` cancel of a pending construction, V3 `refresh()`'s `not-probed` reason, V4 the datum ORDER, V5 the `off` half of `_bool_env`'s falsy vocabulary) ALSO still stand — the amendment neither closed nor worsened them — and the QA lane re-verified all five as correct on the shipped code. **MATERIALITY OF G5 (the CUDA-required path gap) — A REAL GAP, BUT NOT A MATERIAL ONE FOR THIS SLICE, AND NOT A DEFECT.** It is a gap because the suite never drives a failing engine (the only `engine-unavailable` scenario asserted is the `ImportError` half of AC12), so the whole construction-failure branch — which is also the branch the Prerequisites promise for a Hugging Face Hub outage — is unasserted. It is NOT material HERE because (i) the shipped code is CORRECT on that path, proved rather than assumed; (ii) the path is reachable only when the CUDA execution provider is ABSENT FROM THE BUILD'S PROVIDER LIST, and the amendment MANDATES the GPU build, whose list carries CUDA — measured on the development host, `onnxruntime` 1.31.0 lists `['TensorrtExecutionProvider', 'CUDAExecutionProvider', 'CPUExecutionProvider']`, and it STILL lists CUDA with the device hidden, so on the mandated configuration `Device.CUDA` never raises; and (iii) the failure it would catch is a one-off configuration error, surfaced on `/readyz` as a REASON STRING with the app still serving, which is exactly the contract §3 promises. **THE FOREIGN BASELINE, REPORTED AND NOT FIXED (none of it is this slice's):** `docs/sessions/2026-09-27.md:975` — the same-date gate's single FAIL, a pre-rule file, HISTORICAL-DISCLOSED by the authoritative gate (`docs/sessions/2026-10-21.md` PASSES that gate) · `docs/tickets/TKT-106n-provider-embeddings-ingest-writer.md:110` and `docs/tickets/TKT-265-heading-one-per-line-gate.md:78` — raised ONLY by the ADVISORY `scripts/gate-decision-log-table.mjs`, whose pre-`db4dd739` splitter counts a pipe inside a backtick code span as a cell delimiter; the CANONICAL gate's own escape-aware, code-span-aware splitter counts both rows as 4 cells against 4-cell headers, so they are NOT findings there. **REDACTION:** no machine-local absolute path (repo root, home directory, temp or mount prefix) is quoted in this row; every path that would have been machine-local is written as a repo-relative path. |

## Files touched (TKT-288)

The doc commits that cut, reviewed and corrected this ticket are recorded below; the
application slice is next, and the implementing lane appends its own rows — each naming the
file, the change and the commit SHA that introduced it — as its commits land.

| File | Change | Commit |
| --- | --- | --- |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the ticket — cut with the full implementation details, decision log and 17 mechanically-executable acceptance criteria | `d4640e5e` |
| `docs/tickets/README.md` | the index row for TKT-288 | `d35cc87e` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` + `docs/tickets/README.md` | the pass-1 pre-flight fix set (28 settled rulings) and the five new decision-log rows | `7a404352` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` + `docs/tickets/README.md` | the Supervisor's three pass-1 corrections (the staleness citation, §4's code block, the index tag mirror) | `37758362` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the pass-2 pre-flight fix set (16 settled rulings) and the four new decision-log rows | `8841917c` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the Supervisor's pass-2 corrections (the Files-touched manifest row for the pass-2 fix set; `backend-qa`'s pending QA role restored in the roster) | `4908bb5b` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the pass-3 pre-flight fix set (13 settled rulings): the live-query census row, the fastembed-0.7.x supplemental row, the Python-3.14-marker correction, and the five implementation-detail closures 5(a)–(e) | `12dbbb36` |
| `docs/sessions/2026-10-21.md` | the session section for this slice — the cut, the three pre-flight passes, the decisions and their reasoning, the resolution evidence, and the two technical-lane findings the Supervisor rejected by re-running them | `4ede2319` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the pass-4 pre-flight fix set — the two manifest rows, the fifth-package supplement row, the `env.example` re-run-the-ingest requirement with its new AC17 check, and the Plan and roster corrections | `ce387e62` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the pass-5 bookkeeping commit — the Risks cache-rename correction and its decision-log row | `d2d12522` |
| `apps/ai/src/embedding_fastembed.py` + `apps/ai/src/embedding_service.py` + `apps/ai/src/app.py` + `apps/ai/src/embedding_servicer.py` | the fastembed embedding backend — the `EmbeddingBackend` seam and the two new closed-vocabulary reasons, the `EMBEDDING_BACKEND` knob with the four fastembed config knobs and the `_bool_env` helper, the new `embedding_fastembed` module, the backend-dependent composition root, and the servicer re-annotation | `16244013` |
| `apps/ai/pyproject.toml` + `apps/ai/uv.lock` | fastembed as a dev-only dependency (`fastembed>=0.9.0,<0.10.0` in both dev blocks, never in `[project] dependencies`) and the `requires-python` narrowing to `">=3.12,<3.14"`, with the regenerated lock | `1e8a7b13` |
| `apps/ai/tests/fastembed_stubs.py` + `apps/ai/tests/test_embedding_fastembed.py` | the stub engine (no weights, no socket, no process) and the ten AC-named tests, plus the seam's own guards | `65e837f4` |
| `apps/ai/env.example` + `apps/ai/scripts/dev.sh` | the knob's documentation — the two accepted backend values with the `vllm` default, the four fastembed knobs one per line, the development-only marking, and the re-run-the-ingest instruction | `98b1b4e6` |
| `docs/architecture/tech-stacks.md` | the §P note recording the dev-only alternative backend — **this line was introduced by a CONCURRENT lane's commit, not by a TKT-288 commit**: the implementing lane staged the hunk with `git add -p` (the file carries another lane's uncommitted Temporal change) and the frontend-dev lane's `git commit` absorbed the shared index at that instant, landing the line under `Refs: TKT-207o`. The content is intact in HEAD and no history was rewritten; see the Decision log row of 2026-10-21 | `ce789187` |
| `docs/architecture/license-policy.md` | the five cleared registry rows (`fastembed`, `onnxruntime`, `tokenizers`, `huggingface-hub`, `numpy`), the dated `## Changelog` entry naming the adoption, and the five primary-source citations | `b81bda88` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the implementing lane's manifest rows for the five implementation commits, and the decision-log row recording the `docs/architecture/tech-stacks.md` shared-index race | `670a60d2` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the TESTING lane's gate evidence — the whole `## Verification` section (the suite, the per-file run, all seventeen AC pass bars verbatim, the house-rule-5 proof and the by-hand coverage assessment with the five surviving mutants). **This commit's only path is this ticket's `## Verification` section** | `55a80db6` |
| `docs/sessions/2026-10-21.md` | the TESTING lane's session section for TKT-288 (the suite, the seventeen AC bars, the house-rule-5 proof, the coverage assessment) — **this content is THIS SLICE's, but the SHA is NOT**: a shared-index race carried the section into a CONCURRENT lane's commit, the frontend-qa lane's `docs(sessions): record TKT-207o QA gate section (frontend-qa)`. No history was rewritten and the section is intact in HEAD; the split is disclosed by the Decision log row of 2026-10-21 and by the session commit `62c1f105` | `118d6f71` |
| `docs/sessions/2026-10-21.md` | the shared-index-race disclosure — the testing lane's session section was carried into a concurrent lane's commit, and why no repair was attempted (no data lost, no history rewritten) | `62c1f105` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` + `docs/sessions/2026-10-21.md` | the QA lane's verdict — the static gate, the implementation-detail grade **A−** (floor B−), and the consumed-contract + scope verification with the five-mutant re-verification; plus the QA lane's session section | `c1d3ce88` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the testing lane's `## Audit` row — the TESTING GATE verdict, filed under the ticket's own `## Audit` table | `b48e25e7` |
| `docs/sessions/2026-10-21.md` | the doc-integrity lane's session section — the authoritative verdict, the REGRESSION classification, the advisory-vs-canonical finding and the close-proceed statement | `e7e8ca7d` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the doc-integrity lane's `## Audit` row — the FINAL gate's verdict, filed under the ticket's own `## Audit` table (the row the closer's close-verdict row sits directly beneath) | `f8971b06` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the FIRST CLOSE landed 2026-10-21 by backend-lead: `Status` → `done`; all seventeen AC boxes ticked (17/17); the `## Scope boundary` first row's wording corrected with its dated Decision-log row; the close-verdict `## Audit` row (every AC bar re-run verbatim, the residual surface recorded, the commit census); the `## Files touched` rows filed; the `**Agents (lifecycle):**` roster completed — the SHA below is filled in by the SECOND close, which resolved this row's own `TBD` placeholder | `d6779ed1` |
| `docs/tickets/README.md` | the index row for TKT-288: the STATUS cell `open` → `done` (title, type, tags and priority cells left byte-identical) — landed with the FIRST close | `d6779ed1` |
| `docs/sessions/2026-10-21.md` | the closer's session section for the FIRST close (the seventeen AC bars re-run verbatim, the house-rule-5 re-proof, the boundary-table wording correction, the commit census and the close verdict) — landed with the FIRST close | `d6779ed1` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` + `docs/tickets/README.md` | the CUDA AMENDMENT — the ticket reopened for the amendment (`Status` `done` → `in-progress`, the index status cell mirrored in the same commit), the Decision log row recording the amendment's two changes and the AC1/AC3 supersession, and the amendment's own acceptance criteria AC18–AC23 | `4c8ab8c2` |
| `apps/ai/pyproject.toml` + `apps/ai/uv.lock` | the CUDA-enabled distribution — `fastembed-gpu>=0.9.0,<0.10.0` in BOTH dev blocks in place of the CPU `fastembed` (the two distributions install the same files and cannot coexist), with the regenerated lock: `fastembed` and `onnxruntime` absent, `fastembed-gpu` 0.9.0 and `onnxruntime-gpu` 1.31.0 present, and every other row unmoved | `7c4164e5` |
| `apps/ai/src/embedding_service.py` + `apps/ai/src/embedding_fastembed.py` + `apps/ai/tests/test_embedding_fastembed.py` | the CUDA-aware backend — the `EMBEDDING_FASTEMBED_CUDA` knob with its repair-and-warn rule, the `Device` mapping and the `cuda=` argument the engine is constructed with, the module docstring's corrected GPU posture, and the one-hunk adjustment to the existing background-construction test that the new `fastembed.common.types` import made necessary | `23b2f5cd` |
| `apps/ai/tests/test_embedding_fastembed_cuda.py` + `apps/ai/tests/fastembed_stubs.py` | the four AC-named CUDA tests and the recording engine stub that captures the construction arguments the backend hands the engine | `a60faed7` |
| `apps/ai/env.example` + `apps/ai/scripts/dev.sh` | the knob's documentation — its three values, the `auto` default, and what `auto` means (CUDA when the runtime offers it and a device is usable, the CPU otherwise) | `6e2f4cea` |
| `docs/architecture/license-policy.md` | the two cleared registry rows (`fastembed-gpu` 0.9.0 Apache-2.0, `onnxruntime-gpu` 1.31.0 MIT) and the dated `## Changelog` entry naming the adoption | `2ea9cac1` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the CUDA amendment's manifest rows, the Decision log row recording the AC17 pass bar's necessary amendment, and the AC17 bar's amended count — the SHA below is filled in by the second close, which resolved this row's own `TBD` placeholder | `4e4d1ce9` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the Supervisor's correction of the CUDA amendment's stale construction expression — the code block named a `config.fastembed_cuda_device` property that does not exist, and it now names the module-local `_cuda_device()` helper the landed implementation actually uses | `f9f347b1` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` + `docs/sessions/2026-10-21.md` | the TESTING lane's gate evidence for the CUDA-amendment cycle — the ticket's whole `## Verification` section replaced by this cycle's evidence (the suite at 95 passed, all twenty-three AC bars verbatim, the four-mutant CUDA-mapping harness, the house-rule-5 proof and the seven-gap coverage assessment), plus the testing lane's session section for this cycle | `9bf36145` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` + `docs/sessions/2026-10-21.md` | the QA lane's verdict for the CUDA-amendment cycle — the static gate row (`ruff check .` and `mypy src/`, both exit `0`) and the IMPLEMENTATION-DETAIL GRADE **B+** (floor B−) — plus the QA lane's session section for this cycle | `db2c8545` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the Supervisor's three stale knob counts — the `## Scope boundary` first row, §2's opening sentence and §8's first bullet all still said five `EmbeddingConfig` fields and five `EMBEDDING_*` env vars, and the amendment added a sixth of each | `07fe459d` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the Supervisor's precision note on the knob's `"true"` semantics — `Device.CUDA` makes the CUDA provider **request** explicit, not CUDA **execution** mandatory; on the mandated GPU build the provider is listed even with no device visible and ONNX Runtime falls back to the CPU itself | `27564dfa` |
| `docs/sessions/2026-10-21.md` | the doc-integrity lane's session section for the CUDA-amendment cycle — the authoritative verdict, the REGRESSION classification, the advisory-versus-canonical distinction re-measured, the two-cycle Audit-table assessment and the close-proceed statement | `e572948c` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the doc-integrity lane's `## Audit` row for the CUDA-amendment cycle — the FINAL gate's verdict, filed under the ticket's own `## Audit` table (the row the second close-verdict row sits directly beneath) | `aa8c5828` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the Supervisor's fold of the re-open `## Audit` row into the table's four columns — the row had split the single `Result + refs` column into two | `07ee6bf6` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the TESTING lane's cycle-2 `## Audit` row — the CUDA-amendment TESTING GATE verdict, filed under the ticket's own `## Audit` table | `09bed0dd` |
| `docs/tickets/TKT-288-fastembed-dev-embedding-backend.md` | the SECOND CLOSE landed 2026-10-21 by backend-lead: `Status` `in-progress` → `done`; all twenty-three AC boxes ticked (23/23, AC1–AC17 plus the amendment's AC18–AC23); the second close-verdict `## Audit` row (every AC bar re-run verbatim, the QA rows cited with their dates, owners and commit SHAs, the residual surface recorded, the commit census with the two provenance rows and the three excluded camera-preview commits); the `## Files touched` rows filed for the second cycle's commits; the `**Agents (lifecycle):**` roster completed for both cycles | `TBD (this commit — the close)` |
| `docs/tickets/README.md` | the index row for TKT-288: the STATUS cell `in-progress` → `done` (title, type, tags and priority cells left byte-identical) | `TBD (this commit — the close)` |
| `docs/sessions/2026-10-21.md` | the closer's session section for the second close (all twenty-three AC bars re-run verbatim with their printed values and exit codes, the three gates re-run on the closed corpus, the commit census, the residual surface and the close verdict) | `TBD (this commit — the close)` |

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
  casing, so a cache warmed by **fastembed 0.8.0 or earlier** is not reused by 0.8.1+ (the
  directory name changed with the repo id's casing: `models--qdrant--bge-*-onnx-q` became
  `models--Qdrant--bge-*-onnx-Q`) and an offline run must re-warm the cache on that version
  bump. A cache warmed by **0.8.1** shares the repo id with 0.9.0
  (`Qdrant/bge-base-en-v1.5-onnx-Q`) and **is** reused. The pin is exact
  (`>=0.9.0,<0.10.0`) and `EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY=1` is the documented offline
  mode.
- **A dev-only engine in a module the production rule excludes** is a standing tension with
  TKT-106l AC7's intent. The departure is bounded and recorded (Decision log 2026-10-21,
  "IN-PROCESS, NOT A SERVER"): the vLLM backend is the default, the fastembed backend is
  reachable only through an explicit environment variable, and no production manifest, image
  or deployment references it.
