# fastembed Test Stubs (TKT-288)
"""In-process stub of the fastembed engine (TKT-288).

House rule 5 bars starting a server, and this lane must not load weights, so
the engine is stubbed at the OBJECT level: `FastEmbedService` is handed a
stand-in through its `model=` parameter — the counterpart of
`EmbeddingService`'s `transport=` parameter. Every embedding assertion
therefore runs in-process against the FastAPI app object, with no socket, no
server, no model download and no Hugging Face Hub call anywhere in the path.

The stub mirrors the surface `FastEmbedService` uses:

* `embed(documents, batch_size=...)` — an iterable of 768-component float
  sequences, one per document
* `token_count(documents)` — the batch's total token count, which fastembed
  reports as ONE number for the whole batch

It also RECORDS the texts it was given, so the "no prefix" property — the
caller's raw strings reach the engine undecorated — is assertable rather than
assumed.
"""

import dataclasses
import threading
import time
from collections.abc import Sequence
from typing import Any

from src.embedding_service import EMBEDDING_VECTOR_DIM, EmbeddingConfig


def stub_vectors(dim: int, count: int) -> list[list[float]]:
    """Deterministic float vectors — one per document."""
    return [[float(index) for index in range(dim)] for _ in range(count)]


class StubFastEmbedEngine:
    """A fake fastembed engine: no weights, no socket, no process.

    `delay_seconds` makes the (blocking) `embed()` call slow enough for a
    test to prove that the event loop stayed responsive while it ran.
    """

    def __init__(
        self,
        *,
        dim: int = EMBEDDING_VECTOR_DIM,
        token_count: int = 3,
        delay_seconds: float = 0.0,
    ) -> None:
        self._dim = dim
        self._token_count = token_count
        self._delay_seconds = delay_seconds
        #: Every batch the engine was given, in call order.
        self.calls: list[list[str]] = []
        #: The batch size each call asked for, in call order.
        self.batch_sizes: list[int] = []
        #: The thread each call ran on — the engine call must NOT be on the
        #: event loop's thread.
        self.thread_ids: list[int] = []

    @property
    def last_call(self) -> list[str]:
        """The texts of the most recent call (empty when never called)."""
        return self.calls[-1] if self.calls else []

    def embed(self, documents: Sequence[str], batch_size: int = 256) -> list[list[float]]:
        """Return one deterministic vector per document."""
        self.calls.append(list(documents))
        self.batch_sizes.append(batch_size)
        self.thread_ids.append(threading.get_ident())
        if self._delay_seconds:
            time.sleep(self._delay_seconds)
        return stub_vectors(self._dim, len(documents))

    def token_count(self, documents: Sequence[str]) -> int:
        """The batch's total token count — one number for the whole batch."""
        return self._token_count


class StubFastEmbedEngineWithoutTokenCount:
    """An engine that exposes NO token count — both usage fields must be 0."""

    def __init__(self, *, dim: int = EMBEDDING_VECTOR_DIM) -> None:
        self._dim = dim
        #: Every batch the engine was given, in call order.
        self.calls: list[list[str]] = []

    def embed(self, documents: Sequence[str], batch_size: int = 256) -> list[list[float]]:
        """Return one deterministic vector per document."""
        self.calls.append(list(documents))
        return stub_vectors(self._dim, len(documents))


class StubFastEmbedEngineFactory:
    """Stands in for `fastembed.TextEmbedding` and RECORDS its constructor kwargs.

    fastembed's `TextEmbedding.__init__` takes the engine's construction
    arguments — `model_name`, `threads`, `cache_dir`, `local_files_only` and
    `cuda` — so this stub records exactly what the backend hands the engine.
    It builds no weights, opens no socket and starts no process.
    """

    def __init__(self, *, engine: StubFastEmbedEngine | None = None) -> None:
        #: The construction arguments the backend handed the engine.
        self.kwargs: dict[str, Any] = {}
        #: The engine the factory built — the stub, never a real one.
        self.engine = engine if engine is not None else StubFastEmbedEngine()

    def __call__(self, **kwargs: Any) -> StubFastEmbedEngine:
        self.kwargs = dict(kwargs)
        return self.engine


def stub_config(**overrides: Any) -> EmbeddingConfig:
    """The config surface a fastembed test uses: the fastembed backend."""
    base = EmbeddingConfig(backend="fastembed")
    if not overrides:
        return base
    return dataclasses.replace(base, **overrides)
