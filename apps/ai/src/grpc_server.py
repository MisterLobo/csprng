# gRPC Server Bootstrap
"""In-process gRPC server for AI service (TKT-060, TKT-106b).

Bootstrap choice: raw `grpc.aio.Server`, NOT a framework wrapper.
Reasoning: the TKT-058 grpcio-tools stubs already emit grpcio service
definitions (`HealthServicer`, `SignalServicer`, `EmbeddingServiceServicer`
with serialize/deserialize wired) that plug straight into
`server.add_service()`. A framework would add a second handler stack
without reusing those stubs.
"""

import logging
from collections.abc import AsyncGenerator

import grpc  # type: ignore[import-untyped]
from csprng.search.v1 import search_pb2_grpc  # type: ignore[import-not-found]
from csprng.signal.v1 import signal_pb2_grpc  # type: ignore[import-not-found]
from grpc import ServicerContext
from grpc_health.v1 import health_pb2, health_pb2_grpc  # type: ignore[import-untyped]

from .embedding_servicer import EmbeddingServicer
from .signal_proxy import SignalProxy

logger = logging.getLogger(__name__)


class HealthServicer(health_pb2_grpc.HealthServicer):  # type: ignore[misc]
    """gRPC Health Check service implementation (TKT-060)."""

    def Check(
        self, request: health_pb2.HealthCheckRequest, context: ServicerContext
    ) -> health_pb2.HealthCheckResponse:
        """Return SERVING for all services (static health, no transitions)."""
        return health_pb2.HealthCheckResponse(
            status=health_pb2.HealthCheckResponse.ServingStatus.SERVING
        )

    async def Watch(
        self, request: health_pb2.HealthCheckRequest, context: ServicerContext
    ) -> AsyncGenerator[health_pb2.HealthCheckResponse, None]:
        """Trivial Watch: emit one SERVING snapshot and close."""
        yield health_pb2.HealthCheckResponse(
            status=health_pb2.HealthCheckResponse.ServingStatus.SERVING
        )


async def create_grpc_server(
    signal_proxy: SignalProxy,
    embedding_servicer: EmbeddingServicer,
) -> grpc.aio.Server:
    """Build (but do not bind) the gRPC server with health + Signal + EmbeddingService."""
    server = grpc.aio.server(interceptors=[embedding_servicer.auth_interceptor])

    # Register Health service
    health_pb2_grpc.add_HealthServicer_to_server(HealthServicer(), server)

    # Register Signal service (proxy)
    signal_pb2_grpc.add_SignalServicer_to_server(signal_proxy, server)

    # Register EmbeddingService (the ADR-018b G->P embedding hop)
    search_pb2_grpc.add_EmbeddingServiceServicer_to_server(embedding_servicer, server)

    return server


async def start_grpc_server(
    signal_proxy: SignalProxy,
    embedding_servicer: EmbeddingServicer,
    port: int,
) -> grpc.aio.Server:
    """Bind server on port (0.0.0.0); rejects if the port cannot be bound."""
    server = await create_grpc_server(signal_proxy, embedding_servicer)
    bind_addr = f"0.0.0.0:{port}"
    server.add_insecure_port(bind_addr)
    await server.start()
    logger.info("gRPC server listening on %s", bind_addr)
    return server


async def stop_grpc_server(server: grpc.aio.Server | None) -> None:
    """Graceful drain: refuse new RPCs, wait for in-flight, then close."""
    if server is None:
        return
    try:
        await server.stop(grace=5.0)
        logger.info("gRPC server stopped gracefully")
    except Exception as e:
        logger.warning("gRPC graceful shutdown failed, forcing: %s", e)
        await server.stop(grace=0.0)
