# Embedding Service Tests (TKT-106l)
"""In-process tests for the embedding service.

Every test drives the FastAPI `app` object through `httpx.ASGITransport` with the
upstream serve process stubbed by `httpx.MockTransport` (see `embedding_stubs.py`).
No server is started, no weights are loaded, no socket is opened — house rule 5.

The five tests named by the ticket's acceptance criteria are deliberately plain
module-level functions, not methods of a class: the ticket's pass bars address
them by node ID (`tests/test_embedding_service.py::test_openai_envelope_shape`),
and a method node ID would not resolve. Everything else stays grouped in classes.

* AC4 `test_openai_envelope_shape`
* AC5 `test_vector_is_768_dim`
* AC6 `test_model_version_is_pinned_with_commit_sha`
* AC8 `test_readyz_reflects_model_load_state`
* AC9 `test_resource_knob_defaults`

The remaining tests are guards: they keep the architecture bars (AC3, AC7, AC10)
true inside the suite rather than only in a reviewer's shell.
"""

import json
import re
import sys
from collections.abc import AsyncGenerator
from pathlib import Path
from typing import Any

import httpx
import pytest
import pytest_asyncio
from starlette.requests import Request

sys.path.insert(0, str(Path(__file__).parent.parent / "src"))

import embedding_stubs

from src.app import app
from src.embedding_service import (
    EMBEDDING_MODEL_ID,
    EMBEDDING_VECTOR_DIM,
    EmbeddingConfig,
    EmbeddingService,
    ModelLoadState,
    ModelNotReadyError,
    service_from,
)

SRC_DIR = Path(__file__).parent.parent / "src"

# AC3: the pin occurs exactly once across apps/ai/src.
_MODEL_PIN_RE = re.compile(r"BAAI/bge-base-en-v1\.5")
# AC7: the app hosts no in-process engine.
_ENGINE_RE = re.compile(r"from vllm|import vllm|AsyncLLMEngine|EngineArgs")
# AC10: no database anywhere in the embedding path.
_DB_RE = re.compile(
    r"INSERT INTO|UPDATE .*SET|asyncpg|psycopg|sqlalchemy|"
    r"create_async_engine|\.commit\(\)|StoreEmbeddings"
)
_COMMIT_SHA_RE = re.compile(r"^[0-9a-f]{40}$")

STUB_MODEL_VERSION = f"bge-base-en-v1.5@{embedding_stubs.STUB_REVISION}"


# Services installed on the app by `install`, closed by the fixture that owns the
# request client. One async fixture per test keeps pytest-asyncio orderly.
_INSTALLED: list[EmbeddingService] = []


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


async def install(stubs: embedding_stubs.Handler, **overrides: Any) -> EmbeddingService:
    """Install a stubbed-upstream service on the app, already probed."""
    service = EmbeddingService(
        config=embedding_stubs.stub_config(**overrides),
        transport=httpx.MockTransport(stubs),
    )
    await service.start()
    app.state.embedding_service = service
    _INSTALLED.append(service)
    return service


async def _post(client: httpx.AsyncClient, body: dict[str, Any]) -> httpx.Response:
    return await client.post("/v1/embeddings", json=body)


# ---------------------------------------------------------------------------
# The ticket's acceptance-criteria bars (module-level so the node IDs resolve)
# ---------------------------------------------------------------------------


@pytest.mark.asyncio
async def test_openai_envelope_shape(http_client: httpx.AsyncClient) -> None:
    """AC4: the response carries the OpenAI embedding envelope keys."""
    await install(embedding_stubs.healthy_handler)
    response = await _post(http_client, {"input": "math tutoring"})
    assert response.status_code == 200
    body = response.json()
    assert set(body) == {"object", "data", "model", "usage"}
    assert body["object"] == "list"
    assert body["model"] == EMBEDDING_MODEL_ID
    assert isinstance(body["data"], list) and body["data"]
    assert set(body["data"][0]) == {"object", "index", "embedding", "model_version"}
    assert body["data"][0]["object"] == "embedding"
    assert set(body["usage"]) == {"prompt_tokens", "total_tokens"}
    assert body["usage"]["prompt_tokens"] > 0


@pytest.mark.asyncio
async def test_vector_is_768_dim(http_client: httpx.AsyncClient) -> None:
    """AC5: every datum carries a 768-element float vector."""
    await install(embedding_stubs.healthy_handler)
    response = await _post(
        http_client, {"input": ["math tutoring", "algebra for children"]}
    )
    assert response.status_code == 200
    data = response.json()["data"]
    assert len(data) == 2
    for index, datum in enumerate(data):
        vector = datum["embedding"]
        assert datum["index"] == index
        assert len(vector) == EMBEDDING_VECTOR_DIM == 768
        assert all(isinstance(value, float) for value in vector)


@pytest.mark.asyncio
async def test_model_version_is_pinned_with_commit_sha(
    http_client: httpx.AsyncClient,
) -> None:
    """AC6: model_version is the pin rendered as <name>@<hf-commit-sha>."""
    await install(embedding_stubs.healthy_handler)
    response = await _post(http_client, {"input": "math tutoring"})
    assert response.status_code == 200
    model_version = response.json()["data"][0]["model_version"]
    name, separator, revision = model_version.partition("@")
    assert separator == "@"
    assert name == "bge-base-en-v1.5"
    assert _COMMIT_SHA_RE.match(revision), f"not an hf commit sha: {revision!r}"
    assert model_version == STUB_MODEL_VERSION


@pytest.mark.asyncio
async def test_readyz_reflects_model_load_state(http_client: httpx.AsyncClient) -> None:
    """AC8: not-ready before the model loads, ready once it has."""
    unloaded = await install(embedding_stubs.loading_handler)
    before = await http_client.get("/readyz")
    assert before.status_code == 503
    assert before.text == "model-unavailable"
    assert before.headers["x-csprng-model-reason"] == "upstream-unhealthy"

    await unloaded.stop()
    loaded = await install(embedding_stubs.healthy_handler)

    state = loaded.load_state()
    assert isinstance(state, ModelLoadState)
    assert state.ready is True
    assert state.reason == "ready"
    assert state.model_id == EMBEDDING_MODEL_ID
    assert state.model_version == STUB_MODEL_VERSION
    after = await http_client.get("/readyz")
    assert after.status_code == 200
    assert after.text == "ok"
    healthz = await http_client.get("/healthz")
    assert healthz.status_code == 200
    assert healthz.text == "ok"


def test_resource_knob_defaults() -> None:
    """AC9: the asserted defaults of the one env-overridable config surface."""
    config = EmbeddingConfig.from_env({})
    assert config.model_id == "BAAI/bge-base-en-v1.5"
    assert config.model_revision == "unknown"
    assert config.vllm_base_url == "http://localhost:8000"
    assert config.max_model_len == 512
    assert config.max_num_seqs == 8
    assert config.max_num_batched_tokens == 8192
    assert config.dtype == "auto"
    assert config.client_pool_size == 8
    assert config.request_timeout_seconds == 30.0
    assert config.probe_timeout_seconds == 5.0
    assert config.max_inputs_per_request == 32
    assert config.max_input_chars == 8192
    assert config.model_name == "bge-base-en-v1.5"
    assert config.model_version == "bge-base-en-v1.5@unknown"


# ---------------------------------------------------------------------------
# Health probes beyond the AC8 bar
# ---------------------------------------------------------------------------


class TestHealthProbes:
    """AC8 guards: the wrong model is not readiness, and nothing fails open."""

    @pytest.mark.asyncio
    async def test_readyz_503_when_upstream_serves_another_model(
        self, http_client: httpx.AsyncClient
    ) -> None:
        """A different model on the far side is not readiness."""
        await install(embedding_stubs.wrong_model_handler)
        response = await http_client.get("/readyz")
        assert response.status_code == 503
        assert response.headers["x-csprng-model-reason"] == "model-not-served"
        denied = await _post(http_client, {"input": "math tutoring"})
        assert denied.status_code == 503
        assert denied.json()["error"]["code"] == "model_not_ready"

    @pytest.mark.asyncio
    async def test_probe_fails_closed_without_a_service(
        self, http_client: httpx.AsyncClient
    ) -> None:
        """With no service composed, both probes report not-ready."""
        app.state.embedding_service = None
        for path in ("/healthz", "/readyz"):
            response = await http_client.get(path)
            assert response.status_code == 503
            assert response.headers["x-csprng-model-reason"] == "not-configured"


# ---------------------------------------------------------------------------
# The config surface beyond the AC9 bar
# ---------------------------------------------------------------------------


class TestResourceKnobs:
    """AC9 guards: overrides, repairs, and no cluster service name."""

    def test_resource_knobs_are_env_overridable(self) -> None:
        """Every knob is overridable through the environment."""
        config = EmbeddingConfig.from_env(
            {
                "EMBEDDING_BASE_URL": "http://elsewhere.test:9000/",
                "EMBEDDING_MODEL_REVISION": "deadbeef" * 5,
                "EMBEDDING_MAX_MODEL_LEN": "256",
                "EMBEDDING_MAX_NUM_SEQS": "4",
                "EMBEDDING_MAX_NUM_BATCHED_TOKENS": "2048",
                "EMBEDDING_DTYPE": "bfloat16",
                "EMBEDDING_CLIENT_POOL_SIZE": "16",
                "EMBEDDING_REQUEST_TIMEOUT_SECONDS": "12.5",
                "EMBEDDING_PROBE_TIMEOUT_SECONDS": "1.5",
                "EMBEDDING_MAX_INPUTS_PER_REQUEST": "4",
                "EMBEDDING_MAX_INPUT_CHARS": "1024",
            }
        )
        assert config.vllm_base_url == "http://elsewhere.test:9000"
        assert config.model_revision == "deadbeef" * 5
        assert config.max_model_len == 256
        assert config.max_num_seqs == 4
        assert config.max_num_batched_tokens == 2048
        assert config.dtype == "bfloat16"
        assert config.client_pool_size == 16
        assert config.request_timeout_seconds == 12.5
        assert config.probe_timeout_seconds == 1.5
        assert config.max_inputs_per_request == 4
        assert config.max_input_chars == 1024

    def test_unusable_env_values_fall_back_to_the_default(self) -> None:
        """A broken override degrades to the asserted default, with a log."""
        config = EmbeddingConfig.from_env(
            {
                "EMBEDDING_MAX_MODEL_LEN": "not-a-number",
                "EMBEDDING_MAX_NUM_SEQS": "0",
                "EMBEDDING_CLIENT_POOL_SIZE": "",
            }
        )
        assert config.max_model_len == 512
        assert config.max_num_seqs == 8
        assert config.client_pool_size == 8

    def test_batch_budget_is_never_below_the_model_length(self) -> None:
        """An inconsistent pair is repaired, not silently accepted."""
        config = EmbeddingConfig.from_env(
            {
                "EMBEDDING_MAX_MODEL_LEN": "4096",
                "EMBEDDING_MAX_NUM_BATCHED_TOKENS": "1024",
            }
        )
        assert config.max_num_batched_tokens == 4096

    def test_no_default_names_a_cluster_service(self) -> None:
        """The only hardcoded address is loopback."""
        default = EmbeddingConfig.from_env({})
        assert "localhost" in default.vllm_base_url
        assert "cluster.local" not in default.vllm_base_url
        assert ".svc" not in default.vllm_base_url

    def test_serve_args_are_derived_from_the_surface(self) -> None:
        """The serve command is generated, never hand-written twice."""
        command = "vllm serve " + " ".join(EmbeddingConfig.from_env({}).serve_args())
        assert command == (
            "vllm serve "
            "--model BAAI/bge-base-en-v1.5 "
            "--served-model-name BAAI/bge-base-en-v1.5 "
            "--task embed "
            "--dtype auto "
            "--max-model-len 512 "
            "--max-num-seqs 8 "
            "--max-num-batched-tokens 8192 "
            "--port 8000"
        )


# ---------------------------------------------------------------------------
# Architecture guards kept green inside the suite
# ---------------------------------------------------------------------------


def _source_files() -> list[Path]:
    """Every Python file under src/, generated stubs excluded."""
    return sorted(
        path
        for path in SRC_DIR.rglob("*.py")
        if "gen" not in path.relative_to(SRC_DIR).parts
    )


def _pin_occurrences() -> list[tuple[str, int]]:
    found: list[tuple[str, int]] = []
    for path in _source_files():
        for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
            if _MODEL_PIN_RE.search(line):
                found.append((str(path.relative_to(SRC_DIR)), number))
    return found


def _scan(pattern: re.Pattern[str]) -> list[tuple[str, int, str]]:
    hits: list[tuple[str, int, str]] = []
    for path in _source_files():
        for number, line in enumerate(path.read_text(encoding="utf-8").splitlines(), 1):
            if pattern.search(line):
                hits.append((str(path.relative_to(SRC_DIR)), number, line.strip()))
    return hits


class TestArchitectureGuards:
    """Bars the suite keeps green so a future edit cannot quietly break them."""

    def test_no_in_process_engine(self) -> None:
        """AC7: the app is an HTTP client, never an in-process engine."""
        assert _scan(_ENGINE_RE) == []

    def test_no_database_in_the_embedding_path(self) -> None:
        """AC10: no database driver, statement or write anywhere in src/."""
        assert _scan(_DB_RE) == []

    def test_model_pin_occurs_exactly_once(self) -> None:
        """AC3: the pinned model is written exactly once across apps/ai/src."""
        occurrences = _pin_occurrences()
        assert len(occurrences) == 1, f"pin occurrences: {occurrences}"
        assert occurrences[0][0] == "embedding_service.py"

    def test_app_resolves_the_service_from_app_state(self) -> None:
        """The route reads the service the app composed, not a private global."""
        service = EmbeddingService(
            config=embedding_stubs.stub_config(),
            transport=httpx.MockTransport(embedding_stubs.healthy_handler),
        )
        app.state.embedding_service = service
        scope = {"type": "http", "method": "GET", "path": "/v1/models", "app": app}
        assert service_from(Request(scope)) is service


# ---------------------------------------------------------------------------
# Error discipline
# ---------------------------------------------------------------------------


class TestErrorDiscipline:
    """Failures come back structured, and the fault lands on the right side."""

    @pytest.mark.asyncio
    async def test_upstream_failure_is_structured_not_a_traceback(
        self, http_client: httpx.AsyncClient
    ) -> None:
        """An upstream 5xx becomes a gateway envelope, never a stack trace."""
        await install(embedding_stubs.upstream_error_handler)
        response = await _post(http_client, {"input": "math tutoring"})
        assert response.status_code == 502
        body = response.json()
        assert set(body) == {"error"}
        assert body["error"]["code"] == "upstream_error"
        assert body["error"]["type"] == "upstream_error"
        assert "HTTP 503" in body["error"]["message"]

    @pytest.mark.asyncio
    async def test_wrong_vector_width_is_refused(
        self, http_client: httpx.AsyncClient
    ) -> None:
        """AC5 guard: a wrong-width vector is refused, never truncated or stored."""
        await install(embedding_stubs.wrong_dim_handler)
        response = await _post(http_client, {"input": "math tutoring"})
        assert response.status_code == 502
        assert response.json()["error"]["code"] == "upstream_contract_violation"

    @pytest.mark.asyncio
    async def test_malformed_envelope_is_refused(
        self, http_client: httpx.AsyncClient
    ) -> None:
        """The upstream envelope is untrusted input and is validated."""
        await install(embedding_stubs.malformed_envelope_handler)
        response = await _post(http_client, {"input": "math tutoring"})
        assert response.status_code == 502
        assert response.json()["error"]["code"] == "upstream_contract_violation"

    @pytest.mark.asyncio
    async def test_embeddings_503_when_model_not_loaded(
        self, http_client: httpx.AsyncClient
    ) -> None:
        """A not-loaded model fails the request rather than inventing vectors."""
        await install(embedding_stubs.loading_handler)
        response = await _post(http_client, {"input": "math tutoring"})
        assert response.status_code == 503
        assert response.json()["error"]["code"] == "model_not_ready"

    @pytest.mark.asyncio
    async def test_blank_input_is_rejected(self, http_client: httpx.AsyncClient) -> None:
        """A blank input is a caller error (4xx), not an upstream call."""
        await install(embedding_stubs.healthy_handler)
        response = await _post(http_client, {"input": "   "})
        assert response.status_code == 422

    @pytest.mark.asyncio
    async def test_empty_input_list_is_rejected(
        self, http_client: httpx.AsyncClient
    ) -> None:
        """An empty batch is a caller error (4xx)."""
        await install(embedding_stubs.healthy_handler)
        response = await _post(http_client, {"input": []})
        assert response.status_code == 422

    @pytest.mark.asyncio
    async def test_base64_encoding_format_is_rejected(
        self, http_client: httpx.AsyncClient
    ) -> None:
        """The boundary contract emits float vectors only."""
        await install(embedding_stubs.healthy_handler)
        response = await _post(
            http_client, {"input": "math tutoring", "encoding_format": "base64"}
        )
        assert response.status_code == 422

    @pytest.mark.asyncio
    async def test_too_many_inputs_is_rejected(
        self, http_client: httpx.AsyncClient
    ) -> None:
        """The batch cap is enforced before the upstream is called."""
        await install(embedding_stubs.healthy_handler)
        response = await _post(http_client, {"input": ["text"] * 33})
        assert response.status_code == 400
        assert response.json()["error"]["code"] == "too_many_inputs"

    @pytest.mark.asyncio
    async def test_overlong_input_is_rejected(
        self, http_client: httpx.AsyncClient
    ) -> None:
        """The per-input length cap is enforced before the upstream is called."""
        await install(embedding_stubs.healthy_handler, max_input_chars=8)
        response = await _post(http_client, {"input": "x" * 9})
        assert response.status_code == 400
        assert response.json()["error"]["code"] == "input_too_long"


# ---------------------------------------------------------------------------
# Service unit behaviour (no HTTP at all)
# ---------------------------------------------------------------------------


class TestServiceUnit:
    """The service's own logic, exercised without the route in the middle."""

    @pytest.mark.asyncio
    async def test_start_probes_and_stop_forgets(self) -> None:
        """`start` records the load state; `stop` revokes it."""
        service = embedding_stubs.make_service(embedding_stubs.healthy_handler)
        assert service.is_ready is False
        state = await service.start()
        assert state.ready is True
        assert service.model_version == STUB_MODEL_VERSION
        await service.stop()
        assert service.is_ready is False
        assert service.load_state().reason == "service-stopped"

    @pytest.mark.asyncio
    async def test_embed_forwards_the_pinned_model(self) -> None:
        """The upstream is asked for the pinned model and nothing else."""
        seen: list[dict[str, Any]] = []

        def recording(request: httpx.Request) -> httpx.Response:
            if request.url.path == "/v1/embeddings":
                seen.append(json.loads(request.content.decode("utf-8")))
            return embedding_stubs.healthy_handler(request)

        service = EmbeddingService(
            config=embedding_stubs.stub_config(),
            transport=httpx.MockTransport(recording),
        )
        await service.start()
        try:
            result = await service.embed(["alpha", "beta"])
            assert result.model == EMBEDDING_MODEL_ID
            assert [datum.index for datum in result.data] == [0, 1]
            assert [datum.model_version for datum in result.data] == [
                STUB_MODEL_VERSION,
                STUB_MODEL_VERSION,
            ]
            assert len(seen) == 1
            assert seen[0]["model"] == EMBEDDING_MODEL_ID
            assert seen[0]["input"] == ["alpha", "beta"]
            assert seen[0]["encoding_format"] == "float"
        finally:
            await service.stop()

    @pytest.mark.asyncio
    async def test_embed_before_load_refuses(self) -> None:
        """A service that has never probed refuses instead of guessing."""
        service = embedding_stubs.make_service(embedding_stubs.healthy_handler)
        with pytest.raises(ModelNotReadyError) as excinfo:
            await service.embed(["alpha"])
        assert excinfo.value.code == "model_not_ready"
        assert excinfo.value.status_code == 503

    @pytest.mark.asyncio
    async def test_unreachable_upstream_is_a_probe_reason_not_a_crash(self) -> None:
        """A transport failure becomes the upstream-unreachable load state."""

        def refusing(request: httpx.Request) -> httpx.Response:
            raise httpx.ConnectError("connection refused", request=request)

        service = EmbeddingService(
            config=embedding_stubs.stub_config(),
            transport=httpx.MockTransport(refusing),
        )
        state = await service.start()
        assert state.ready is False
        assert state.reason == "upstream-unreachable"
        assert service.is_ready is False
        with pytest.raises(ModelNotReadyError):
            await service.embed(["alpha"])
        await service.stop()
