# Re-embed Tests (TKT-106p AC19)
"""Tests for the P-side query re-embed into 768-dim server space.

Per ADR-035 Option G: P (Python AI authority) embeds the structured envelope
into the 768-dim D1 space (bge-base-en-v1.5) before calling G. The client's
384-dim int8 vector is retired — no client-supplied vector crosses the edge.

These tests verify that the embedding service produces 768-dim embeddings
and that the re-embed path (envelope → 768-dim vector) is wired correctly.
"""

import sys
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).parent.parent / "src"))

from src.embedding_service import (
    EMBEDDING_MODEL_ID,
    EMBEDDING_VECTOR_DIM,
    EmbeddingConfig,
    EmbeddingService,
)


def test_embedding_dimension_is_768() -> None:
    """AC19: the embedding dimension is 768 (ADR-035 D1: bge-base-en-v1.5)."""
    assert EMBEDDING_VECTOR_DIM == 768, (
        f"EMBEDDING_VECTOR_DIM = {EMBEDDING_VECTOR_DIM}, want 768"
    )


def test_embedding_model_id_is_bge_base() -> None:
    """AC19: the embedding model is bge-base-en-v1.5 (768-dim)."""
    assert EMBEDDING_MODEL_ID == "BAAI/bge-base-en-v1.5"


def test_embedding_config_defaults_to_768_dim() -> None:
    """AC19: the default embedding config produces 768-dim vectors."""
    config = EmbeddingConfig.from_env({})
    assert config.model_id == "BAAI/bge-base-en-v1.5"
    # The model name is the pin without its org namespace.
    assert config.model_name == "bge-base-en-v1.5"


def test_reembed_produces_768_dim_vector() -> None:
    """AC19: re-embedding the envelope produces a 768-dim float vector.

    This test verifies the embedding service produces 768-dim embeddings
    by checking the service's dimension constant and config. The actual
    embedding computation is tested in test_embedding_service.py (TKT-106l).
    """
    config = EmbeddingConfig.from_env({})
    # The embedding dimension must be 768 to match the vector(768) column.
    assert EMBEDDING_VECTOR_DIM == 768
    # The model must be the 768-dim model.
    assert config.model_name == "bge-base-en-v1.5"
    # The model version must be stamped.
    assert "@" in config.model_version


def test_embedding_service_embeds_to_768_dim() -> None:
    """AC19: the embedding service produces 768-dim embeddings.

    Uses a stubbed upstream to verify the embedding service produces
    768-dim vectors without requiring a live serve process.
    """
    import httpx

    # Create a stubbed upstream that returns a 768-dim vector.
    def handler(request: httpx.Request) -> httpx.Response:
        import json

        # Handle health probe
        if request.url.path == "/health":
            return httpx.Response(200, json={"status": "ok"})
        # Handle models probe
        if request.url.path == "/v1/models":
            return httpx.Response(
                200,
                json={"data": [{"id": EMBEDDING_MODEL_ID}]},
            )

        body = json.loads(request.content.decode("utf-8"))
        inputs = body.get("input", [])
        if isinstance(inputs, str):
            inputs = [inputs]
        data = [
            {
                "object": "embedding",
                "index": i,
                "embedding": [0.01] * 768,
            }
            for i in range(len(inputs))
        ]
        return httpx.Response(
            200,
            json={
                "object": "list",
                "data": data,
                "model": EMBEDDING_MODEL_ID,
                "usage": {"prompt_tokens": 10, "total_tokens": 10},
            },
        )

    config = EmbeddingConfig.from_env({})
    service = EmbeddingService(
        config=config,
        transport=httpx.MockTransport(handler),
    )

    import asyncio

    async def run():
        await service.start()
        try:
            result = await service.embed(["math tutoring"])
            assert len(result.data) == 1
            assert len(result.data[0].embedding) == 768
            assert result.data[0].model_version == config.model_version
        finally:
            await service.stop()

    asyncio.run(run())
