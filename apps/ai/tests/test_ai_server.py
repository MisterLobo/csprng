# AI Service Tests (TKT-060, TKT-106b, TKT-106l)
"""Pytest suite for AI HTTP+gRPC server.

Tests:
- HTTP health endpoints return the model-load state contract (TKT-106l AC8)
- gRPC Health Check returns SERVING
- Signal proxy is wired (reachability tested against running backend)
- SemanticRetrieval proxy is wired (reachability vs a dead target; error-code
  pass-through vs a fake core aborting non-transport codes — TKT-106q)
- Configuration defaults are read from an explicit environment, never from an
  ambient `.env` (TKT-106l: the local `.env` sets PORT=8082)
"""

import os
import sys
from collections.abc import AsyncGenerator

import grpc
import httpx
import pytest
import pytest_asyncio
from grpc_health.v1 import health_pb2, health_pb2_grpc

# Ensure src is on path for imports
sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "src"))

import embedding_stubs
from csprng.search.v1 import search_pb2, search_pb2_grpc
from csprng.signal.v1 import signal_pb2, signal_pb2_grpc

from src.app import app
from src.config import Config
from src.embedding_service import EmbeddingService
from src.grpc_server import create_grpc_server
from src.semantic_retrieval_proxy import SemanticRetrievalProxy
from src.signal_proxy import SignalProxy


@pytest_asyncio.fixture(scope="function")
async def embedding_service() -> AsyncGenerator[EmbeddingService, None]:
    """Embedding service with a ready stubbed upstream, installed on the app."""
    previous = getattr(app.state, "embedding_service", None)
    service = embedding_stubs.make_service(embedding_stubs.healthy_handler)
    await service.start()
    app.state.embedding_service = service
    try:
        yield service
    finally:
        app.state.embedding_service = previous
        await service.stop()


@pytest_asyncio.fixture(scope="function")
async def signal_proxy() -> AsyncGenerator[SignalProxy, None]:
    """Signal proxy fixture (connects to SIGNAL_GRPC_URL or default)."""
    proxy = SignalProxy()
    await proxy.start()
    yield proxy
    await proxy.stop()


@pytest_asyncio.fixture(scope="function")
async def semantic_retrieval_proxy() -> AsyncGenerator[SemanticRetrievalProxy, None]:
    """SemanticRetrieval proxy fixture (connects to CORE_GRPC_URL or default)."""
    proxy = SemanticRetrievalProxy()
    await proxy.start()
    yield proxy
    await proxy.stop()


@pytest_asyncio.fixture(scope="function")
async def grpc_server(
    signal_proxy: SignalProxy,
    semantic_retrieval_proxy: SemanticRetrievalProxy,
) -> AsyncGenerator[grpc.aio.Server, None]:
    """In-process gRPC server fixture."""
    server = await create_grpc_server(signal_proxy, semantic_retrieval_proxy)
    port = server.add_insecure_port("[::]:0")
    await server.start()
    # Store port for test access
    server._test_port = port
    yield server
    await server.stop(grace=1.0)


@pytest_asyncio.fixture(scope="function")
async def grpc_channel(grpc_server: grpc.aio.Server) -> AsyncGenerator[grpc.aio.Channel, None]:
    """gRPC channel to the test server."""
    port = getattr(grpc_server, "_test_port", 50053)
    channel = grpc.aio.insecure_channel(f"localhost:{port}")
    yield channel
    await channel.close()


class TestHttpHealth:
    """HTTP health contract tests (platform parity + model-load state)."""

    @pytest.mark.asyncio
    async def test_healthz_not_loaded(self):
        """GET /healthz → 503 while the pinned model is not loaded."""
        async with httpx.AsyncClient(
            transport=httpx.ASGITransport(app=app), base_url="http://test"
        ) as client:
            response = await client.get("/healthz")
            assert response.status_code == 503
            assert response.text == "model-unavailable"
            assert response.headers["content-type"] == "text/plain; charset=utf-8"

    @pytest.mark.asyncio
    async def test_healthz(self, embedding_service: EmbeddingService):
        """GET /healthz → 200 'ok' once the model is loaded."""
        async with httpx.AsyncClient(
            transport=httpx.ASGITransport(app=app), base_url="http://test"
        ) as client:
            response = await client.get("/healthz")
            assert response.status_code == 200
            assert response.text == "ok"
            assert response.headers["content-type"] == "text/plain; charset=utf-8"

    @pytest.mark.asyncio
    async def test_readyz_not_loaded(self):
        """GET /readyz → 503 while the pinned model is not loaded."""
        async with httpx.AsyncClient(
            transport=httpx.ASGITransport(app=app), base_url="http://test"
        ) as client:
            response = await client.get("/readyz")
            assert response.status_code == 503
            assert response.text == "model-unavailable"
            assert response.headers["content-type"] == "text/plain; charset=utf-8"

    @pytest.mark.asyncio
    async def test_readyz(self, embedding_service: EmbeddingService):
        """GET /readyz → 200 'ok' once the model is loaded."""
        async with httpx.AsyncClient(
            transport=httpx.ASGITransport(app=app), base_url="http://test"
        ) as client:
            response = await client.get("/readyz")
            assert response.status_code == 200
            assert response.text == "ok"
            assert response.headers["content-type"] == "text/plain; charset=utf-8"

    @pytest.mark.asyncio
    async def test_metrics(self):
        """GET /metrics → 200 Prometheus stub."""
        async with httpx.AsyncClient(
            transport=httpx.ASGITransport(app=app), base_url="http://test"
        ) as client:
            response = await client.get("/metrics")
            assert response.status_code == 200
            assert "csprng_ai_requests_total" in response.text
            assert response.headers["content-type"] == "text/plain; version=0.0.4; charset=utf-8"


class TestGrpcHealth:
    """gRPC Health Check tests."""

    @pytest.mark.asyncio
    async def health_check_serving(
        self, grpc_channel: grpc.aio.Channel
    ) -> None:
        """Health/Check returns SERVING."""
        stub = health_pb2_grpc.HealthStub(grpc_channel)
        request = health_pb2.HealthCheckRequest(service="")
        response = await stub.Check(request)
        assert response.status == health_pb2.HealthCheckResponse.ServingStatus.SERVING

    @pytest.mark.asyncio
    async def health_check_service_serving(
        self, grpc_channel: grpc.aio.Channel
    ) -> None:
        """Health/Check for specific service returns SERVING."""
        stub = health_pb2_grpc.HealthStub(grpc_channel)
        request = health_pb2.HealthCheckRequest(service="csprng.signal.v1.Signal")
        response = await stub.Check(request)
        assert response.status == health_pb2.HealthCheckResponse.ServingStatus.SERVING

    @pytest.mark.asyncio
    async def health_watch_serving(
        self, grpc_channel: grpc.aio.Channel
    ) -> None:
        """Health/Watch emits one SERVING snapshot then closes."""
        stub = health_pb2_grpc.HealthStub(grpc_channel)
        request = health_pb2.HealthCheckRequest(service="")
        call = stub.Watch(request)
        response = await call.read()
        assert response is not None
        assert response.status == health_pb2.HealthCheckResponse.ServingStatus.SERVING
        # Next read should return None (stream closed)
        next_response = await call.read()
        assert next_response is None


class TestSignalProxy:
    """Signal proxy wiring tests."""

    @pytest.mark.asyncio
    async def test_proxy_initialized(self, signal_proxy: SignalProxy):
        """Signal proxy can be initialized."""
        assert signal_proxy._stub is not None
        assert signal_proxy._channel is not None

    @pytest.mark.asyncio
    async def test_enrich_method_exists(self, signal_proxy: SignalProxy):
        """Signal proxy has Enrich method wired."""
        assert hasattr(signal_proxy, "Enrich")
        import inspect
        assert inspect.iscoroutinefunction(signal_proxy.Enrich)

    @pytest.mark.asyncio
    async def test_query_method_exists(self, signal_proxy: SignalProxy):
        """Signal proxy has Query method wired."""
        assert hasattr(signal_proxy, "Query")
        import inspect
        assert inspect.iscoroutinefunction(signal_proxy.Query)

    @pytest.mark.asyncio
    async def test_health_check_method_exists(self, signal_proxy: SignalProxy):
        """Signal proxy has HealthCheck method wired."""
        assert hasattr(signal_proxy, "HealthCheck")
        import inspect
        assert inspect.iscoroutinefunction(signal_proxy.HealthCheck)

    @pytest.mark.asyncio
    async def test_proxy_reachability_via_grpc(
        self, grpc_channel: grpc.aio.Channel
    ) -> None:
        """Proxy reachability via gRPC: calls to signal backend return UNAVAILABLE when backend down."""
        from grpc import StatusCode

        stub = signal_pb2_grpc.SignalStub(grpc_channel)
        request = signal_pb2.HealthCheckRequest()

        try:
            await stub.HealthCheck(request, timeout=2.0)
            pytest.fail("Expected UNAVAILABLE when signal backend is down")
        except grpc.RpcError as e:
            assert e.code() == StatusCode.UNAVAILABLE
            assert "signal backend unreachable" in e.details()


class TestSemanticRetrievalProxy:
    """SemanticRetrieval proxy wiring tests (TKT-106b)."""

    @pytest.mark.asyncio
    async def test_proxy_initialized(self, semantic_retrieval_proxy: SemanticRetrievalProxy):
        """SemanticRetrieval proxy can be initialized."""
        assert semantic_retrieval_proxy._stub is not None
        assert semantic_retrieval_proxy._channel is not None

    @pytest.mark.asyncio
    async def test_retrieve_method_exists(self, semantic_retrieval_proxy: SemanticRetrievalProxy):
        """SemanticRetrieval proxy has Retrieve method wired."""
        assert hasattr(semantic_retrieval_proxy, "Retrieve")
        import inspect
        assert inspect.iscoroutinefunction(semantic_retrieval_proxy.Retrieve)

    @pytest.mark.asyncio
    async def test_retrieve_reachability_via_grpc(
        self, grpc_channel: grpc.aio.Channel
    ) -> None:
        """Retrieve reachability via gRPC: VERBATIM pass-through (TKT-106q).

        A dead core target surfaces UNAVAILABLE — but only because the
        client transport error itself is UNAVAILABLE and passes through
        verbatim. (The old "core backend unreachable" string assertion was
        removed: it turned green even when core ANSWERED — e.g. a masked
        UNAUTHENTICATED — and therefore certified the flattening instead
        of the contract.)
        """
        from grpc import StatusCode

        proxy, port, server = await self._serve_proxy_with_target("localhost:1")
        try:
            channel = grpc.aio.insecure_channel(f"localhost:{port}")
            stub = search_pb2_grpc.SemanticRetrievalStub(channel)
            request = search_pb2.RetrieveRequest(
                envelope=search_pb2.StructuredEnvelope(
                    service_type="math_tutoring",
                    subject_tags=["algebra"],
                    language="en",
                    audience="children",
                    urgency="immediate",
                ),
                model_version="BAAI/bge-base-en-v1.5",
                tenant_id="t_test",
                top_n=10,
            )
            try:
                await stub.Retrieve(request, timeout=2.0)
                pytest.fail("Expected UNAVAILABLE when core backend is down")
            except grpc.RpcError as e:
                assert e.code() == StatusCode.UNAVAILABLE
            finally:
                await channel.close()
        finally:
            await proxy.stop()
            await server.stop(grace=0.5)

    # ------------------------------------------------------------------
    # TKT-106q pass-through harness: fake CORE upstream + proxy under test.
    # ------------------------------------------------------------------

    @staticmethod
    async def _serve_proxy_with_target(
        target: str,
    ) -> tuple[SemanticRetrievalProxy, int, grpc.aio.Server]:
        """Serve a SemanticRetrievalProxy pointed at `target` on a scratch port."""
        proxy = SemanticRetrievalProxy(target=target)
        await proxy.start()
        server = grpc.aio.server()
        search_pb2_grpc.add_SemanticRetrievalServicer_to_server(proxy, server)
        port = server.add_insecure_port("[::]:0")
        await server.start()
        return proxy, port, server

    @staticmethod
    async def _serve_fake_core(
        code: "grpc.StatusCode", message: str
    ) -> tuple[int, grpc.aio.Server]:
        """Serve a fake core that aborts every RPC with (code, message)."""
        from grpc import ServicerContext

        class _FakeCore(search_pb2_grpc.SemanticRetrievalServicer):
            def __init__(self) -> None:
                self._code = code
                self._message = message

            async def Search(
                self, request: search_pb2.SearchRequest, context: ServicerContext
            ) -> search_pb2.SearchResponse:
                await context.abort(self._code, self._message)

            async def Retrieve(
                self, request: search_pb2.RetrieveRequest, context: ServicerContext
            ) -> search_pb2.RetrieveResponse:
                await context.abort(self._code, self._message)

        server = grpc.aio.server()
        search_pb2_grpc.add_SemanticRetrievalServicer_to_server(_FakeCore(), server)
        port = server.add_insecure_port("[::]:0")
        await server.start()
        return port, server

    @classmethod
    async def _passthrough_harness(
        cls, code: "grpc.StatusCode", message: str
    ) -> tuple[grpc.aio.Channel, SemanticRetrievalProxy, grpc.aio.Server]:
        """Channel → P (proxy under test) → fake core aborting with (code, message)."""
        core_port, core_server = await cls._serve_fake_core(code, message)
        proxy, proxy_port, proxy_server = await cls._serve_proxy_with_target(
            f"localhost:{core_port}"
        )
        channel = grpc.aio.insecure_channel(f"localhost:{proxy_port}")
        return channel, proxy, core_server, proxy_server

    @staticmethod
    async def _teardown_harness(
        teardown: tuple[
            grpc.aio.Channel, SemanticRetrievalProxy, grpc.aio.Server, grpc.aio.Server
        ],
    ) -> None:
        channel, proxy, core_server, proxy_server = teardown
        await channel.close()
        await proxy.stop()
        await core_server.stop(grace=0.5)
        await proxy_server.stop(grace=0.5)

    @classmethod
    async def _assert_passthrough(
        cls,
        method: str,
        code: "grpc.StatusCode",
        message: str,
    ) -> None:
        """Drive (method, code) through the harness and assert verbatim arrival."""
        harness = await cls._passthrough_harness(code, message)
        channel = harness[0]
        try:
            stub = search_pb2_grpc.SemanticRetrievalStub(channel)
            if method == "Search":
                request = search_pb2.SearchRequest(top_n=5)
                request.envelope.service_type = "tutoring"
                request.model_version = "test"
            else:
                request = search_pb2.RetrieveRequest(top_n=5)
                request.envelope.service_type = "tutoring"
                request.model_version = "test"
            rpc = (
                stub.Search(request, timeout=5.0, metadata=())
                if method == "Search"
                else stub.Retrieve(request, timeout=5.0, metadata=())
            )
            try:
                await rpc
                pytest.fail(f"Expected {code.name} to pass through verbatim")
            except grpc.RpcError as e:
                assert e.code() == code, (
                    f"expected {code.name}, got {e.code().name} ({e.details()})"
                )
                assert message in e.details(), (
                    f"inner details lost: {e.details()!r}"
                )
        finally:
            await cls._teardown_harness(harness)

    @pytest.mark.asyncio
    async def test_search_passes_through_unauthenticated(self) -> None:
        """Search: core's UNAUTHENTICATED arrives at the caller verbatim (TKT-106q AC1)."""
        from grpc import StatusCode

        await self._assert_passthrough(
            "Search",
            StatusCode.UNAUTHENTICATED,
            "tenant context required",
        )

    @pytest.mark.asyncio
    async def test_retrieve_passes_through_invalid_argument(self) -> None:
        """Retrieve: core's INVALID_ARGUMENT arrives verbatim (TKT-106q AC2, second code)."""
        from grpc import StatusCode

        await self._assert_passthrough(
            "Retrieve",
            StatusCode.INVALID_ARGUMENT,
            "bad envelope",
        )

    @pytest.mark.asyncio
    async def test_retrieve_passes_through_unauthenticated(self) -> None:
        """Retrieve: core's UNAUTHENTICATED arrives verbatim (TKT-106q AC2, auth negative)."""
        from grpc import StatusCode

        await self._assert_passthrough(
            "Retrieve",
            StatusCode.UNAUTHENTICATED,
            "session rejected",
        )


class TestConfig:
    """Configuration tests.

    Every default assertion reads `Config.from_env({})`: an explicit, empty
    environment. Reading the module-level `config` instead would let the local
    `.env` (PORT=8082) decide what a "default" is, which is the hermeticity
    defect TKT-106l fixed here.
    """

    def test_default_ports(self):
        """Default ports are collision-free (8081, 50053)."""
        defaults = Config.from_env({})
        assert defaults.http_port == 8081
        assert defaults.grpc_port == 50053

    def test_signal_grpc_url_default(self):
        """Default signal gRPC URL is localhost:50051."""
        assert Config.from_env({}).signal_grpc_url == "localhost:50051"

    def test_core_grpc_url_default(self):
        """Default core gRPC URL is localhost:50052."""
        assert Config.from_env({}).core_grpc_url == "localhost:50052"

    def test_env_overrides_are_honoured(self):
        """An explicit environment overrides the defaults."""
        from_env = Config.from_env({"PORT": "9090", "GRPC_PORT": "50060"})
        assert from_env.http_port == 9090
        assert from_env.grpc_port == 50060

    def test_parse_port_valid(self):
        """parse_port accepts valid ports."""
        from src.config import parse_port

        assert parse_port("8081", 8080) == 8081
        assert parse_port("50053", 50051) == 50053

    def test_parse_port_invalid_fallback(self):
        """parse_port falls back on invalid input."""
        from src.config import parse_port

        assert parse_port("invalid", 8081) == 8081
        assert parse_port("", 8081) == 8081
        assert parse_port(None, 8081) == 8081
        assert parse_port("99999", 8081) == 8081
        assert parse_port("-1", 8081) == 8081
