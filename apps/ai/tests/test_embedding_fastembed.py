# fastembed Embedding Backend Tests (TKT-288)
"""In-process tests for the dev-only fastembed embedding backend.

Every test drives the FastAPI `app` object through `httpx.ASGITransport` with
the engine stubbed at the OBJECT level (see `fastembed_stubs.py`) and injected
through `FastEmbedService`'s `model=` parameter. No server is started, no
weights are loaded, no socket is opened and nothing is downloaded from the
Hugging Face Hub — house rule 5.

The ten tests named by the ticket's acceptance criteria are deliberately plain
module-level functions, not methods of a class: the ticket's pass bars address
them by node ID
(`tests/test_embedding_fastembed.py::test_fastembed_returns_768_dim_vector`),
and a method node ID would not resolve. Everything else stays grouped in
classes.

* AC5 `test_backend_defaults_to_vllm`
* AC5 `test_backend_selects_fastembed`
* AC5 `test_unknown_backend_falls_back_to_vllm`
* AC6 `test_fastembed_returns_768_dim_vector`
* AC7 `test_fastembed_model_version_is_distinct_from_vllm`
* AC8 `test_fastembed_sends_raw_text_without_prefix`
* AC9 `test_fastembed_does_not_block_the_event_loop`
* AC10 `test_fastembed_rejects_wrong_dimension`
* AC11 `test_fastembed_readyz_is_ready_without_upstream`
* AC12 `test_fastembed_missing_engine_is_not_ready`
"""

import asyncio
import contextlib
import sys
import threading
from collections.abc import AsyncGenerator
from pathlib import Path
from typing import Any

import httpx
import pytest
import pytest_asyncio

sys.path.insert(0, str(Path(__file__).parent.parent / "src"))

import fastembed_stubs

from src.app import app
from src.embedding_fastembed import FASTEMBED_ARTIFACT_REPO, FastEmbedService
from src.embedding_service import (
    EMBEDDING_MODEL_ID,
    EMBEDDING_VECTOR_DIM,
    EmbeddingConfig,
    EmbeddingService,
    ModelNotReadyError,
    UpstreamContractError,
)

# Services installed on the app by `install`, stopped by the fixture that owns
# the request client. One async fixture per test keeps pytest-asyncio orderly.
_INSTALLED: list[FastEmbedService] = []


@pytest_asyncio.fixture
async def http_client() -> AsyncGenerator[httpx.AsyncClient, None]:
    """An in-process ASGI client, with the app state restored afterwards."""
    previous = getattr(app.state, "embedding_service", None)
    async with httpx.AsyncClient(
        transport=httpx.ASGITransport(app=app), base_url="http://test"
    ) as client:
        yield client
    app.state.embedding_service = previous
    for service in _INSTALLED:
        await service.stop()
    _INSTALLED.clear()


async def install(engine: Any, **overrides: Any) -> FastEmbedService:
    """Install a stubbed fastembed backend on the app, already started."""
    service = FastEmbedService(
        config=fastembed_stubs.stub_config(**overrides),
        model=engine,
    )
    await service.start()
    app.state.embedding_service = service
    _INSTALLED.append(service)
    return service


async def _post(client: httpx.AsyncClient, body: dict[str, Any]) -> httpx.Response:
    return await client.post("/v1/embeddings", json=body)


class _MissingFastEmbedFinder:
    """Makes `import fastembed` fail — the AC12 injection seam.

    The finder sits at the front of `sys.meta_path`, so the lazy import
    inside `FastEmbedService.start()` raises before it can reach the real
    package. Nothing is downloaded, no socket is opened and no process
    starts: the import simply fails.
    """

    def find_spec(self, fullname: str, path: Any = None, target: Any = None) -> Any:
        if fullname == "fastembed" or fullname.startswith("fastembed."):
            raise ImportError("fastembed is not importable (test seam)")
        return None


def _fake_text_embedding(**kwargs: Any) -> Any:
    """A stand-in for `fastembed.TextEmbedding` — no weights, no download."""
    return fastembed_stubs.StubFastEmbedEngine()


# ---------------------------------------------------------------------------
# The ticket's acceptance-criteria bars (module-level so the node IDs resolve)
# ---------------------------------------------------------------------------


def test_backend_defaults_to_vllm() -> None:
    """AC5: `EMBEDDING_BACKEND` defaults to the vLLM HTTP client."""
    assert EmbeddingConfig.from_env({}).backend == "vllm"


def test_backend_selects_fastembed() -> None:
    """AC5: `EMBEDDING_BACKEND=fastembed` selects the in-process backend."""
    config = EmbeddingConfig.from_env({"EMBEDDING_BACKEND": "fastembed"})
    assert config.backend == "fastembed"


def test_unknown_backend_falls_back_to_vllm() -> None:
    """AC5: an unrecognised backend is repaired to `vllm`."""
    config = EmbeddingConfig.from_env({"EMBEDDING_BACKEND": "not-a-backend"})
    assert config.backend == "vllm"


@pytest.mark.asyncio
async def test_fastembed_returns_768_dim_vector(http_client: httpx.AsyncClient) -> None:
    """AC6: the fastembed backend serves a 768-dimension vector."""
    await install(fastembed_stubs.StubFastEmbedEngine())
    response = await _post(http_client, {"input": "math tutoring"})
    assert response.status_code == 200
    body = response.json()
    assert body["object"] == "list"
    assert body["model"] == EMBEDDING_MODEL_ID
    data = body["data"]
    assert len(data) == 1
    assert data[0]["object"] == "embedding"
    assert data[0]["index"] == 0
    assert len(data[0]["embedding"]) == EMBEDDING_VECTOR_DIM == 768
    assert all(isinstance(value, float) for value in data[0]["embedding"])


@pytest.mark.asyncio
async def test_fastembed_model_version_is_distinct_from_vllm() -> None:
    """AC7: the fastembed stamp differs from the vLLM one and names the artifact."""
    vllm = EmbeddingService(config=EmbeddingConfig.from_env({}))
    fast = FastEmbedService(
        config=fastembed_stubs.stub_config(),
        model=fastembed_stubs.StubFastEmbedEngine(),
    )
    assert fast.model_version != vllm.model_version
    assert FASTEMBED_ARTIFACT_REPO in fast.model_version
    # The `/` is what makes the collision impossible: an HF revision has none.
    assert "/" in fast.model_version.partition("@")[2]
    assert fast.load_state().model_version == fast.model_version
    assert fast.load_state().model_version != vllm.model_version


@pytest.mark.asyncio
async def test_fastembed_sends_raw_text_without_prefix() -> None:
    """AC8: the caller's raw text reaches the engine undecorated."""
    engine = fastembed_stubs.StubFastEmbedEngine()
    service = await install(engine)
    await service.embed(["math tutoring"])
    assert engine.last_call == ["math tutoring"]
    for text in engine.last_call:
        assert not text.startswith("query:")
        assert "Represent this sentence for searching relevant passages" not in text


@pytest.mark.asyncio
async def test_fastembed_does_not_block_the_event_loop() -> None:
    """AC9: the engine call runs in a worker thread, not on the event loop."""
    engine = fastembed_stubs.StubFastEmbedEngine(delay_seconds=0.2)
    service = await install(engine)
    loop_thread = threading.get_ident()
    ticks = 0

    async def ticker() -> None:
        nonlocal ticks
        while True:
            ticks += 1
            await asyncio.sleep(0.01)

    ticker_task = asyncio.create_task(ticker())
    try:
        await service.embed(["math tutoring"])
    finally:
        ticker_task.cancel()
        with contextlib.suppress(asyncio.CancelledError):
            await ticker_task

    assert engine.thread_ids, "the stub engine was never called"
    assert loop_thread not in engine.thread_ids
    # An inline call would have blocked the loop for the whole 200 ms, so the
    # ticker would never have woken a second time.
    assert ticks >= 2, "the event loop was blocked for the whole engine call"


@pytest.mark.asyncio
async def test_fastembed_rejects_wrong_dimension() -> None:
    """AC10: a wrong-width vector is refused with the vLLM path's own code."""
    service = await install(fastembed_stubs.StubFastEmbedEngine(dim=1024))
    with pytest.raises(UpstreamContractError) as excinfo:
        await service.embed(["math tutoring"])
    assert excinfo.value.code == "upstream_contract_violation"
    assert excinfo.value.status_code == 502


@pytest.mark.asyncio
async def test_fastembed_readyz_is_ready_without_upstream(
    http_client: httpx.AsyncClient,
) -> None:
    """AC11: `/readyz` is ready with no upstream process running."""
    await install(fastembed_stubs.StubFastEmbedEngine())
    response = await http_client.get("/readyz")
    assert response.status_code == 200
    assert response.text == "ok"
    healthz = await http_client.get("/healthz")
    assert healthz.status_code == 200
    assert healthz.text == "ok"


@pytest.mark.asyncio
async def test_fastembed_missing_engine_is_not_ready(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    """AC12: an unimportable fastembed is a reason string, never a traceback."""
    monkeypatch.delitem(sys.modules, "fastembed", raising=False)
    monkeypatch.setattr(sys, "meta_path", [_MissingFastEmbedFinder(), *sys.meta_path])
    # Belt and braces: even if the import seam ever failed to bite, the
    # construction could not reach the network.
    service = FastEmbedService(
        config=fastembed_stubs.stub_config(fastembed_local_files_only=True)
    )
    state = await service.start()
    assert state.ready is False
    assert state.reason == "engine-unavailable"
    assert service.load_state().reason == "engine-unavailable"
    # The IMPORT failed — the module never made it into `sys.modules`. Without
    # this the assertion above could also be satisfied by a failed download.
    assert "fastembed" not in sys.modules
    with pytest.raises(ModelNotReadyError):
        await service.embed(["math tutoring"])
    await service.stop()


# ---------------------------------------------------------------------------
# The config surface beyond the AC5 bar
# ---------------------------------------------------------------------------


class TestConfigSurface:
    """Guards for the knobs the ticket fixes beside the backend selector."""

    def test_backend_value_is_trimmed_and_case_insensitive(self) -> None:
        """The selector is matched case-insensitively after it is trimmed."""
        config = EmbeddingConfig.from_env({"EMBEDDING_BACKEND": "  FastEmbed  "})
        assert config.backend == "fastembed"

    def test_fastembed_knob_defaults(self) -> None:
        """The asserted defaults of the four fastembed knobs."""
        config = EmbeddingConfig.from_env({})
        assert config.fastembed_threads is None
        assert config.fastembed_batch_size == 256
        assert config.fastembed_cache_dir is None
        assert config.fastembed_local_files_only is False

    def test_fastembed_knobs_are_read(self) -> None:
        """Each fastembed knob reads its own `EMBEDDING_FASTEMBED_*` variable."""
        config = EmbeddingConfig.from_env(
            {
                "EMBEDDING_FASTEMBED_THREADS": "4",
                "EMBEDDING_FASTEMBED_BATCH_SIZE": "32",
                "EMBEDDING_FASTEMBED_CACHE_DIR": "fastembed-cache",
                "EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY": "yes",
            }
        )
        assert config.fastembed_threads == 4
        assert config.fastembed_batch_size == 32
        assert config.fastembed_cache_dir == "fastembed-cache"
        assert config.fastembed_local_files_only is True

    def test_unusable_fastembed_knobs_are_repaired(self) -> None:
        """An unusable value is repaired, never raised."""
        config = EmbeddingConfig.from_env(
            {
                "EMBEDDING_FASTEMBED_THREADS": "0",
                "EMBEDDING_FASTEMBED_BATCH_SIZE": "0",
                "EMBEDDING_FASTEMBED_CACHE_DIR": "   ",
                "EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY": "maybe",
            }
        )
        assert config.fastembed_threads is None
        assert config.fastembed_batch_size == 256
        assert config.fastembed_cache_dir is None
        assert config.fastembed_local_files_only is False

    @pytest.mark.parametrize(
        "raw", ["1", "true", "TRUE", "Yes", "on", " 1 "]
    )
    def test_bool_env_truthy_vocabulary(self, raw: str) -> None:
        """The truthy vocabulary is the one the ticket fixes."""
        config = EmbeddingConfig.from_env({"EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY": raw})
        assert config.fastembed_local_files_only is True

    @pytest.mark.parametrize("raw", ["0", "false", "FALSE", "No", "off", " 0 "])
    def test_bool_env_falsy_vocabulary(self, raw: str) -> None:
        """The falsy vocabulary is the one the ticket fixes."""
        config = EmbeddingConfig.from_env({"EMBEDDING_FASTEMBED_LOCAL_FILES_ONLY": raw})
        assert config.fastembed_local_files_only is False


# ---------------------------------------------------------------------------
# The backend's own surface
# ---------------------------------------------------------------------------


class TestFastEmbedService:
    """Guards for the seam, the envelope and the lifecycle."""

    @pytest.mark.asyncio
    async def test_load_state_carries_the_fastembed_stamp(self) -> None:
        """`load_state()` reports this backend's stamp, never the vLLM one."""
        service = FastEmbedService(
            config=fastembed_stubs.stub_config(),
            model=fastembed_stubs.StubFastEmbedEngine(),
        )
        await service.start()
        state = service.load_state()
        assert state.ready is True
        assert state.reason == "ready"
        assert state.model_id == EMBEDDING_MODEL_ID
        assert state.model_version == service.model_version
        assert FASTEMBED_ARTIFACT_REPO in state.model_version

    @pytest.mark.asyncio
    async def test_the_batch_size_knob_reaches_the_engine(self) -> None:
        """The batch-size knob is the one the engine is asked for."""
        engine = fastembed_stubs.StubFastEmbedEngine()
        service = FastEmbedService(
            config=fastembed_stubs.stub_config(fastembed_batch_size=16),
            model=engine,
        )
        await service.start()
        await service.embed(["math tutoring", "algebra for children"])
        assert engine.batch_sizes == [16]
        assert engine.last_call == ["math tutoring", "algebra for children"]

    @pytest.mark.asyncio
    async def test_usage_reports_the_batch_token_count(self) -> None:
        """Both usage fields carry the batch's total token count."""
        service = FastEmbedService(
            config=fastembed_stubs.stub_config(),
            model=fastembed_stubs.StubFastEmbedEngine(token_count=11),
        )
        await service.start()
        result = await service.embed(["math tutoring"])
        assert result.usage.prompt_tokens == 11
        assert result.usage.total_tokens == 11

    @pytest.mark.asyncio
    async def test_usage_is_zero_without_a_token_count(self) -> None:
        """An engine with no token count reports zero in both usage fields."""
        service = FastEmbedService(
            config=fastembed_stubs.stub_config(),
            model=fastembed_stubs.StubFastEmbedEngineWithoutTokenCount(),
        )
        await service.start()
        result = await service.embed(["math tutoring"])
        assert result.usage.prompt_tokens == 0
        assert result.usage.total_tokens == 0

    @pytest.mark.asyncio
    async def test_stop_drops_the_engine_and_records_the_stop(self) -> None:
        """`stop()` leaves the backend not-ready, and raises nothing."""
        service = FastEmbedService(
            config=fastembed_stubs.stub_config(),
            model=fastembed_stubs.StubFastEmbedEngine(),
        )
        await service.start()
        assert service.is_ready is True
        await service.stop()
        assert service.is_ready is False
        assert service.load_state().reason == "service-stopped"
        with pytest.raises(ModelNotReadyError):
            await service.embed(["math tutoring"])

    @pytest.mark.asyncio
    async def test_refresh_is_a_local_state_check(self) -> None:
        """`refresh()` is not on the shared seam and probes nothing."""
        service = FastEmbedService(
            config=fastembed_stubs.stub_config(),
            model=fastembed_stubs.StubFastEmbedEngine(),
        )
        await service.start()
        state = await service.refresh()
        assert state.ready is True
        assert state.reason == "ready"

    def test_the_service_is_an_embedding_backend(self) -> None:
        """The route's `isinstance` check accepts either backend."""
        from src.embedding_service import EmbeddingBackend

        service = FastEmbedService(
            config=fastembed_stubs.stub_config(),
            model=fastembed_stubs.StubFastEmbedEngine(),
        )
        assert isinstance(service, EmbeddingBackend)

    @pytest.mark.asyncio
    async def test_embed_before_start_is_refused(self) -> None:
        """A backend that was never started serves nothing."""
        service = FastEmbedService(
            config=fastembed_stubs.stub_config(),
            model=fastembed_stubs.StubFastEmbedEngine(),
        )
        with pytest.raises(ModelNotReadyError):
            await service.embed(["math tutoring"])

    @pytest.mark.asyncio
    async def test_start_builds_the_engine_in_the_background(
        self, monkeypatch: pytest.MonkeyPatch
    ) -> None:
        """`start()` returns `loading` and builds the engine off the loop.

        The `fastembed.TextEmbedding` CLASS is replaced by a stand-in, so the
        lazy import is exercised without a download: nothing is fetched, no
        socket is opened and no process starts. Only the class is replaced, not
        the package: the backend also imports `fastembed.common.types` (the
        CUDA `Device` enum) while it builds the engine, and faking the whole
        package would hide that submodule.
        """
        import fastembed

        monkeypatch.setattr(fastembed, "TextEmbedding", _fake_text_embedding)

        service = FastEmbedService(config=fastembed_stubs.stub_config())
        state = await service.start()
        assert state.reason == "loading"
        assert state.ready is False

        for _ in range(100):
            await asyncio.sleep(0.01)
            if service.is_ready:
                break
        assert service.is_ready is True
        assert service.load_state().reason == "ready"
        await service.stop()
