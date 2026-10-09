# Embedding Test Stubs (TKT-106l)
"""In-process stub of the separately-launched embedding serve process.

House rule 5 bars starting a server, and this lane must not load weights, so the
upstream is stubbed at the `httpx` transport layer: `httpx.MockTransport` answers
the routes the real serve process exposes, and `EmbeddingService` is pointed at it
through its transport parameter. Every embedding assertion therefore runs
in-process against the FastAPI app object, with no socket, no server and no
`vllm serve` process anywhere in the path.

The stubbed routes mirror what vLLM 0.10.0 actually serves:

* `GET /health`         — 200 only once the engine reports healthy
                          (`vllm/entrypoints/openai/api_server.py:419-424`)
* `GET /v1/models`      — `{"object": "list", "data": [{"id": ...}]}`
                          (`vllm/entrypoints/openai/protocol.py:103-116`)
* `POST /v1/embeddings` — OpenAI envelope with per-datum float vectors
                          (`vllm/entrypoints/openai/protocol.py:1466-1478`,
                           `serving_embedding.py:96-130`)
"""

import dataclasses
import json
from collections.abc import Callable
from typing import Any

import httpx

from src.embedding_service import (
    EMBEDDING_MODEL_ID,
    EMBEDDING_VECTOR_DIM,
    EmbeddingConfig,
    EmbeddingService,
)

# Reserved `.test` TLD: never resolvable, never a cluster service name. With
# `MockTransport` it is not even dialled — it exists to prove the app takes its
# upstream address from configuration rather than from a hardcoded default.
STUB_UPSTREAM_BASE_URL = "http://vllm-embedding.test"

# A well-formed HF commit SHA shape, so `model_version` assertions are exact.
STUB_REVISION = "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678"

Handler = Callable[[httpx.Request], httpx.Response]


def _stub_vector() -> list[float]:
    """A deterministic 768-float vector."""
    return [float(index) for index in range(EMBEDDING_VECTOR_DIM)]


def _requested_inputs(request: httpx.Request) -> list[Any]:
    """The `input` field of a stubbed embeddings request, normalised to a list."""
    body: Any = json.loads(request.content.decode("utf-8"))
    raw: Any = body.get("input") if isinstance(body, dict) else None
    return list(raw) if isinstance(raw, list) else [raw]


def _embeddings_payload(
    request: httpx.Request, embedding: list[float] | None = None
) -> dict[str, Any]:
    vector = _stub_vector() if embedding is None else embedding
    items = _requested_inputs(request)
    return {
        "id": "embd-stub",
        "object": "list",
        "created": 0,
        "model": EMBEDDING_MODEL_ID,
        "data": [
            {"index": index, "object": "embedding", "embedding": vector}
            for index in range(len(items))
        ],
        "usage": {"prompt_tokens": 3, "total_tokens": 3},
    }


def healthy_handler(request: httpx.Request) -> httpx.Response:
    """A serve process that is up and serving the pinned model."""
    if request.url.path == "/health":
        return httpx.Response(200, json={"status": "ok"})
    if request.url.path == "/v1/models":
        return httpx.Response(
            200,
            json={
                "object": "list",
                "data": [
                    {
                        "id": EMBEDDING_MODEL_ID,
                        "object": "model",
                        "owned_by": "vllm",
                        "max_model_len": 512,
                    }
                ],
            },
        )
    if request.url.path == "/v1/embeddings":
        return httpx.Response(200, json=_embeddings_payload(request))
    return httpx.Response(404, json={"error": {"message": "stub: no such route"}})


def loading_handler(request: httpx.Request) -> httpx.Response:
    """A serve process that is up but has not finished loading the weights."""
    if request.url.path == "/health":
        return httpx.Response(503, json={"detail": "engine still initialising"})
    return healthy_handler(request)


def wrong_model_handler(request: httpx.Request) -> httpx.Response:
    """A serve process serving a different model — the space-mismatch guard."""
    if request.url.path == "/v1/models":
        return httpx.Response(
            200,
            json={
                "object": "list",
                "data": [{"id": "other/other-embedding-model", "object": "model"}],
            },
        )
    return healthy_handler(request)


def wrong_dim_handler(request: httpx.Request) -> httpx.Response:
    """A serve process returning vectors of the wrong width."""
    if request.url.path == "/v1/embeddings":
        return httpx.Response(200, json=_embeddings_payload(request, [0.5] * 1024))
    return healthy_handler(request)


def upstream_error_handler(request: httpx.Request) -> httpx.Response:
    """A serve process that rejects the batch with a server-side failure."""
    if request.url.path == "/v1/embeddings":
        return httpx.Response(503, json={"error": {"message": "engine busy"}})
    return healthy_handler(request)


def malformed_envelope_handler(request: httpx.Request) -> httpx.Response:
    """A serve process answering with something that is not its own contract."""
    if request.url.path == "/v1/embeddings":
        return httpx.Response(200, json={"object": "list", "data": "not-a-list"})
    return healthy_handler(request)


def stub_config(**overrides: Any) -> EmbeddingConfig:
    """The config surface an embedding test uses: stub URL plus a stub revision."""
    base = EmbeddingConfig(
        vllm_base_url=STUB_UPSTREAM_BASE_URL, model_revision=STUB_REVISION
    )
    if not overrides:
        return base
    return dataclasses.replace(base, **overrides)


def make_service(handler: Handler) -> EmbeddingService:
    """An embedding service whose upstream is the given stub handler."""
    return EmbeddingService(config=stub_config(), transport=httpx.MockTransport(handler))
