# fastembed CUDA Selection Tests (TKT-288)
"""Tests for the CUDA selection of the dev-only fastembed backend (TKT-288).

The four tests named by the ticket's acceptance criteria are deliberately plain
module-level functions, not methods of a class: the ticket's pass bars address
them by node ID
(`tests/test_embedding_fastembed_cuda.py::test_cuda_knob_defaults_to_auto`),
and a method node ID would not resolve — pytest exits 4 for a node ID naming a
test that does not exist.

Nothing here downloads weights, needs a GPU, opens a socket or starts a server
(house rule 5): the engine is a stub, and the only fastembed import is the
`Device` enum the mapping produces.
"""

import asyncio

import fastembed_stubs
import pytest

from src.embedding_fastembed import FastEmbedService
from src.embedding_service import EmbeddingConfig

#: The three accepted settings of `EMBEDDING_FASTEMBED_CUDA`.
_CUDA_SELECTIONS = ("auto", "true", "false")


def test_cuda_knob_defaults_to_auto() -> None:
    """AC18: `EMBEDDING_FASTEMBED_CUDA` defaults to `auto`."""
    assert EmbeddingConfig.from_env({}).fastembed_cuda == "auto"


def test_cuda_knob_accepts_the_three_values() -> None:
    """AC18: the three values, trimmed and matched case-insensitively."""
    for raw in ("auto", "true", "false", "AUTO", "True", "FALSE", "  auto  "):
        config = EmbeddingConfig.from_env({"EMBEDDING_FASTEMBED_CUDA": raw})
        assert config.fastembed_cuda == raw.strip().lower()


def test_unknown_cuda_knob_falls_back_to_auto() -> None:
    """AC18: an unrecognised value is repaired to `auto`."""
    config = EmbeddingConfig.from_env({"EMBEDDING_FASTEMBED_CUDA": "gpu-please"})
    assert config.fastembed_cuda == "auto"


@pytest.mark.asyncio
async def test_the_configured_cuda_value_reaches_the_engine(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    """AC19: the engine is handed the MAPPED `Device` for the setting.

    `auto` → `Device.AUTO`, `true` → `Device.CUDA`, `false` → `Device.CPU`.

    The engine CLASS is replaced by a recording stub, so the assertion is made
    on the construction arguments the backend actually hands the engine — no
    weights, no download, no GPU and no socket anywhere in the path.
    """
    import fastembed
    from fastembed.common.types import Device

    expected = {
        "auto": Device.AUTO,
        "true": Device.CUDA,
        "false": Device.CPU,
    }

    for setting in _CUDA_SELECTIONS:
        factory = fastembed_stubs.StubFastEmbedEngineFactory()
        monkeypatch.setattr(fastembed, "TextEmbedding", factory)

        service = FastEmbedService(
            config=fastembed_stubs.stub_config(fastembed_cuda=setting)
        )
        state = await service.start()
        assert state.reason == "loading"
        for _ in range(100):
            await asyncio.sleep(0.01)
            if service.is_ready:
                break
        assert service.is_ready is True
        assert factory.kwargs["cuda"] is expected[setting]
        await service.stop()

        # The `model=` injection seam is untouched by the amendment: the very
        # engine the backend built is the one it serves from, and it is the
        # stub — never a real fastembed engine.
        injected = FastEmbedService(
            config=fastembed_stubs.stub_config(fastembed_cuda=setting),
            model=factory.engine,
        )
        await injected.start()
        assert injected.load_state().ready is True
        await injected.stop()
