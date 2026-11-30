# fastembed Embedding Backend (TKT-288)
"""The dev-only, in-process embedding backend (TKT-288).

`apps/ai` is, by default, an HTTP *client* of a separately-launched
`vllm serve` process — `embedding_service.py` owns that production path. This
module is the SECOND backend: it hosts the pinned model IN-PROCESS through
fastembed (ONNX Runtime), so a developer can run the service without
launching, warming and waiting on a separate engine process.

Two rules make the backend safe to exist at all:

* **fastembed is imported lazily, inside `start()`.** The production image is
  installed with `uv sync --frozen --no-dev`, which carries neither fastembed
  nor ONNX Runtime, and `apps/ai/src/app.py` must stay importable without
  them. Importing the fastembed *package* is cheap — it downloads nothing;
  the model download happens inside the engine's construction, which is the
  background task's job.
* **The import happens BEFORE the background task is scheduled.** An
  `ImportError` there is recorded as `reason="engine-unavailable"` and
  `start()` returns immediately, so the failure is observable at a
  deterministic point instead of surfacing later out of a background task.

The reason vocabulary is closed and shared with `embedding_service.py`:

* fastembed not importable → `engine-unavailable`
* the engine construction failed for any other reason — including a Hugging
  Face Hub outage, which fastembed reports as a `ValueError`, not an
  `ImportError` → `engine-unavailable`
* the engine is still being built in the background → `loading`
* the engine was built → `ready`

A construction failure never propagates to the caller: an operator sees a
reason string, never a traceback.

The device is fastembed's own. `EMBEDDING_FASTEMBED_CUDA` (default `auto`)
selects `Device.AUTO` — CUDA when the installed ONNX Runtime offers the CUDA
execution provider and a device is usable, the CPU otherwise — `Device.CUDA`
(CUDA required) or `Device.CPU` (never CUDA). The mapping lives HERE, not in
`embedding_service.py`, because `fastembed.common.types` is importable only
where fastembed is installed.

The `model_version` stamp is this backend's OWN. fastembed's entry for the
pinned model resolves to a different Hugging Face repo
(`FASTEMBED_ARTIFACT_REPO`) holding an fp16 ONNX export of the same model, so
the two vector spaces differ at the ~1e-3 level. The stamp carries a `/`,
which an HF revision cannot, so the two spaces can never collide in the
stored `vector(768)` column the staleness flagging keys on.
"""

import asyncio
import contextlib
import logging
from collections.abc import Sequence
from typing import Any, Final

from .embedding_service import (
    _REASON_ENGINE_UNAVAILABLE,
    _REASON_LOADING,
    _REASON_NOT_PROBED,
    _REASON_READY,
    _REASON_STOPPED,
    EMBEDDING_MODEL_ID,
    EMBEDDING_VECTOR_DIM,
    EmbeddingBackend,
    EmbeddingConfig,
    EmbeddingDatum,
    EmbeddingResponse,
    EmbeddingUsage,
    ModelLoadState,
    ModelNotReadyError,
    UpstreamContractError,
)

logger = logging.getLogger(__name__)

#: The Hugging Face repo fastembed's entry for the pinned model resolves to.
#: It is a DIFFERENT artefact from the fp32 weights the serve process loads —
#: an fp16 ONNX export of the same model — so this backend's vectors live in
#: their own space and carry their own stamp.
FASTEMBED_ARTIFACT_REPO: Final[str] = "Qdrant/bge-base-en-v1.5-onnx-Q"


def _cuda_device(value: str) -> Any:
    """Map the config's CUDA selection onto fastembed's own `Device` enum.

    `auto` → `Device.AUTO`, `true` → `Device.CUDA`, `false` → `Device.CPU`.

    The enum is imported HERE, inside the function, and never at module scope:
    `fastembed` is importable only where it is installed (the dev extra), and
    this module must stay importable without it — the production image carries
    neither fastembed nor ONNX Runtime.

    fastembed's `Device.AUTO` already means "use CUDA when the runtime offers
    it": fastembed asks ONNX Runtime for its available providers and requests
    the CUDA execution provider when it is compiled in, and ONNX Runtime falls
    back to the CPU on its own when no usable device answers.
    """
    from fastembed.common.types import Device

    return {
        "auto": Device.AUTO,
        "true": Device.CUDA,
        "false": Device.CPU,
    }.get(value, Device.AUTO)


class FastEmbedService(EmbeddingBackend):
    """The in-process embedding backend (TKT-288).

    `config=None` means `EmbeddingConfig.from_env()` — the same convention
    `EmbeddingService` uses — so a backend built with no argument reads the
    same `EMBEDDING_*` surface the vLLM client reads.

    `model` is the test-injection seam, the counterpart of
    `EmbeddingService`'s `transport` seam: an engine supplied there is used
    as-is, and `start()` never imports fastembed at all.
    """

    def __init__(
        self,
        config: EmbeddingConfig | None = None,
        *,
        model: Any | None = None,
    ) -> None:
        self._config = config if config is not None else EmbeddingConfig.from_env()
        self._model = model
        self._reason: str = _REASON_NOT_PROBED
        self._task: asyncio.Task[None] | None = None

    @property
    def config(self) -> EmbeddingConfig:
        return self._config

    @property
    def model_version(self) -> str:
        """`bge-base-en-v1.5@fastembed/<artifact-repo>` — this backend's stamp.

        Distinct from the vLLM stamp by construction: the `/` it carries
        cannot appear in an HF revision, so the two spaces can never be
        mistaken for one another.
        """
        return f"{self._config.model_name}@fastembed/{FASTEMBED_ARTIFACT_REPO}"

    @property
    def is_ready(self) -> bool:
        return self._reason == _REASON_READY

    def load_state(self) -> ModelLoadState:
        """Snapshot for the health endpoints — carrying THIS backend's stamp."""
        return ModelLoadState(
            ready=self.is_ready,
            reason=self._reason,
            model_id=self._config.model_id,
            model_version=self.model_version,
        )

    async def start(self) -> ModelLoadState:
        """Bring the engine up without ever blocking the app's boot.

        An injected engine is used as-is. Otherwise fastembed is imported
        HERE — synchronously, before any background task is scheduled — so an
        `ImportError` is already recorded when `start()` returns, and the
        blocking construction (the artifact download plus the ONNX session
        load) is scheduled on a background task instead of run inline.
        """
        if self._model is not None:
            self._reason = _REASON_READY
            return self.load_state()

        try:
            from fastembed import TextEmbedding
        except ImportError as exc:
            logger.warning("embedding: fastembed is not importable: %s", exc)
            self._reason = _REASON_ENGINE_UNAVAILABLE
            return self.load_state()

        self._reason = _REASON_LOADING
        self._task = asyncio.create_task(self._build_in_background(TextEmbedding))
        return self.load_state()

    async def _build_in_background(self, text_embedding: Any) -> None:
        """Build the engine off the event loop and record the outcome.

        The construction downloads the ONNX artifact and loads the ONNX
        session — both blocking — so it runs in a worker thread. ONNX Runtime
        releases the GIL during compute, so the event loop stays responsive
        while the model loads.
        """
        try:
            engine = await asyncio.to_thread(self._build_engine, text_embedding)
        except Exception as exc:
            # Any construction failure is an engine-availability failure: the
            # operator sees a reason string, never a traceback.
            logger.warning("embedding: fastembed engine construction failed: %s", exc)
            self._reason = _REASON_ENGINE_UNAVAILABLE
            return
        self._model = engine
        self._reason = _REASON_READY

    def _build_engine(self, text_embedding: Any) -> Any:
        """Construct the fastembed engine (blocking: it downloads the artifact).

        `cuda` is fastembed's OWN parameter — the mapped `Device` enum, not a
        hand-rolled provider list — so the library keeps ownership of the
        detection and the fallback. `providers` is never passed: the two are
        mutually exclusive in fastembed, and passing both would warn.
        """
        return text_embedding(
            model_name=EMBEDDING_MODEL_ID,
            threads=self._config.fastembed_threads,
            cache_dir=self._config.fastembed_cache_dir,
            local_files_only=self._config.fastembed_local_files_only,
            cuda=_cuda_device(self._config.fastembed_cuda),
        )

    async def stop(self) -> None:
        """Cancel a pending construction, drop the engine, record the stop.

        A cancelled task must not raise out of `stop()`: the shutdown path
        has nothing to do with the construction's fate.
        """
        task, self._task = self._task, None
        if task is not None:
            if not task.done():
                task.cancel()
            with contextlib.suppress(asyncio.CancelledError):
                await task
        self._model = None
        self._reason = _REASON_STOPPED

    async def refresh(self) -> ModelLoadState:
        """Local state check — there is no upstream to probe (TKT-288).

        Deliberately NOT part of the `EmbeddingBackend` seam: the vLLM path's
        `refresh()` performs two HTTP probes against the serve process, and
        this one only looks at whether the engine object exists.
        """
        self._reason = _REASON_READY if self._model is not None else _REASON_NOT_PROBED
        return self.load_state()

    async def embed(self, inputs: Sequence[str]) -> EmbeddingResponse:
        """Embed the batch in-process and return the stamped envelope."""
        if not self.is_ready:
            raise ModelNotReadyError(f"embedding model is not loaded ({self._reason})")
        if self._model is None:
            self._reason = _REASON_NOT_PROBED
            raise ModelNotReadyError("embedding engine is not started")

        batch = list(inputs)
        vectors = await asyncio.to_thread(self._embed_blocking, batch)
        if len(vectors) != len(batch):
            raise UpstreamContractError(
                f"engine returned {len(vectors)} vectors for {len(batch)} inputs"
            )

        data: list[EmbeddingDatum] = []
        for index, vector in enumerate(vectors):
            if len(vector) != EMBEDDING_VECTOR_DIM:
                # A vector of the wrong width would poison every future
                # comparison, so the batch is refused instead of truncated.
                raise UpstreamContractError(
                    f"upstream datum {index} returned {len(vector)} dimensions, "
                    f"expected {EMBEDDING_VECTOR_DIM}"
                )
            data.append(
                EmbeddingDatum(
                    index=index,
                    embedding=vector,
                    model_version=self.model_version,
                )
            )

        total_tokens = self._token_count(batch)
        return EmbeddingResponse(
            data=data,
            model=self._config.model_id,
            usage=EmbeddingUsage(prompt_tokens=total_tokens, total_tokens=total_tokens),
        )

    def _embed_blocking(self, inputs: list[str]) -> list[list[float]]:
        """Call the engine off the event loop (it is synchronous and blocking).

        `embed()`, never `query_embed()` or `passage_embed()`: the vLLM path
        forwards the caller's raw strings and the stored provider vectors live
        in that space, so this backend adds no prefix of its own — neither
        fastembed's recommended `query:` prefix nor the model's instruction.
        """
        model = self._model
        if model is None:
            raise ModelNotReadyError("embedding engine is not started")
        vectors = model.embed(inputs, batch_size=self._config.fastembed_batch_size)
        return [[float(value) for value in vector] for vector in vectors]

    def _token_count(self, inputs: list[str]) -> int:
        """The batch's token count; 0 when the engine does not expose one.

        fastembed's `token_count()` returns ONE number for the whole batch
        (its own docstring: "Sum of number of tokens in the texts"), and a
        single-tokenizer batch has no separate prompt/completion split to
        report — so the same number fills both usage fields.
        """
        model = self._model
        token_count = getattr(model, "token_count", None)
        if token_count is None:
            return 0
        try:
            return int(token_count(inputs))
        except Exception as exc:
            logger.warning("embedding: token count unavailable: %s", exc)
            return 0
