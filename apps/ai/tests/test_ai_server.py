# AI Service Tests (TKT-060, TKT-106b)
"""Pytest suite for AI HTTP+gRPC server.

Tests:
- HTTP health endpoints return 200 with correct body
- gRPC Health Check returns SERVING
- Signal proxy is wired (reachability tested against running backend)
- SemanticRetrieval proxy is wired (reachability tested against running backend)
"""

import asyncio
import os
import sys
from collections.abc import AsyncGenerator

import grpc
import pytest
import pytest_asyncio
from grpc_health.v1 import health_pb2, health_pb2_grpc

# Ensure src is on path for imports
sys.path.insert(0, os.path.join(os.path.dirname(__file__), "..", "src"))

from csprng.search.v1 import search_pb2, search_pb2_grpc
from csprng.signal.v1 import signal_pb2, signal_pb2_grpc

from src.app import app
from src.config import config
from src.grpc_server import create_grpc_server
from src.semantic_retrieval_proxy import SemanticRetrievalProxy
from src.signal_proxy import SignalProxy


@pytest.fixture(scope="session")
def event_loop():
    """Create event loop for async tests."""
    loop = asyncio.new_event_loop()
    yield loop
    loop.close()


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
    """HTTP health contract tests (platform parity)."""

    @pytest.mark.asyncio
    async def test_healthz(self):
        """GET /healthz → 200 'ok'."""
        from httpx import ASGITransport, AsyncClient

        async with AsyncClient(
            transport=ASGITransport(app=app), base_url="http://test"
        ) as client:
            response = await client.get("/healthz")
            assert response.status_code == 200
            assert response.text == "ok"
            assert response.headers["content-type"] == "text/plain; charset=utf-8"

    @pytest.mark.asyncio
    async def test_readyz(self):
        """GET /readyz → 200 'ok'."""
        from httpx import ASGITransport, AsyncClient

        async with AsyncClient(
            transport=ASGITransport(app=app), base_url="http://test"
        ) as client:
            response = await client.get("/readyz")
            assert response.status_code == 200
            assert response.text == "ok"
            assert response.headers["content-type"] == "text/plain; charset=utf-8"

    @pytest.mark.asyncio
    async def test_metrics(self):
        """GET /metrics → 200 Prometheus stub."""
        from httpx import ASGITransport, AsyncClient

        async with AsyncClient(
            transport=ASGITransport(app=app), base_url="http://test"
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
        """Retrieve reachability via gRPC: calls to core backend return UNAVAILABLE when backend down."""
        from grpc import StatusCode

        stub = search_pb2_grpc.SemanticRetrievalStub(grpc_channel)
        request = search_pb2.RetrieveRequest(
            envelope=search_pb2.StructuredEnvelope(
                service_type="math_tutoring",
                subject_tags=["algebra"],
                language="en",
                audience="children",
                urgency="immediate",
            ),
            int8_vector=[1, 2, 3, 4, 5],
            model_version="BAAI/bge-base-en-v1.5",
            tenant_id="t_test",
            top_n=10,
        )

        try:
            await stub.Retrieve(request, timeout=2.0)
            pytest.fail("Expected UNAVAILABLE when core backend is down")
        except grpc.RpcError as e:
            assert e.code() == StatusCode.UNAVAILABLE
            assert "core backend unreachable" in e.details()


class TestConfig:
    """Configuration tests."""

    def test_default_ports(self):
        """Default ports are collision-free (8081, 50053)."""
        assert config.http_port == 8081
        assert config.grpc_port == 50053

    def test_signal_grpc_url_default(self):
        """Default signal gRPC URL is localhost:50051."""
        assert config.signal_grpc_url == "localhost:50051"

    def test_core_grpc_url_default(self):
        """Default core gRPC URL is localhost:50052."""
        assert config.core_grpc_url == "localhost:50052"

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
