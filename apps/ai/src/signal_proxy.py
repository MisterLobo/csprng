# Signal Proxy Service
"""Thin translating proxy to the Signal runtime (TKT-060).

The AI service owns NO domain: every `csprng.signal.v1.Signal` RPC is
forwarded verbatim to `SIGNAL_GRPC_URL` via the TKT-058 generated
grpcio client. No silent mocks — when the backend is unreachable the
call fails with UNAVAILABLE, never with fabricated entities.
"""

import grpc  # type: ignore[import-untyped]
from csprng.signal.v1 import signal_pb2, signal_pb2_grpc  # type: ignore[import-not-found]
from grpc import ServicerContext, StatusCode

from .config import config

# Per-call deadline for proxied requests (fail fast, don't hang callers).
PROXY_DEADLINE_SECONDS = 5.0


class SignalProxy(signal_pb2_grpc.SignalServicer):  # type: ignore[misc]
    """gRPC servicer that proxies Signal RPCs to the Signal runtime."""

    def __init__(self, target: str | None = None) -> None:
        self._target = target or config.signal_grpc_url
        self._channel: grpc.aio.Channel | None = None
        self._stub: signal_pb2_grpc.SignalStub | None = None

    async def start(self) -> None:
        """Initialize the gRPC channel and stub."""
        self._channel = grpc.aio.insecure_channel(self._target)
        self._stub = signal_pb2_grpc.SignalStub(self._channel)

    async def stop(self) -> None:
        """Close the gRPC channel."""
        if self._channel:
            await self._channel.close()
            self._channel = None
            self._stub = None

    def _deadline(self) -> float:
        """Return absolute deadline for the call."""
        import time

        return time.time() + PROXY_DEADLINE_SECONDS

    async def Enrich(
        self, request: signal_pb2.EnrichRequest, context: ServicerContext
    ) -> signal_pb2.EnrichResponse:
        """Enrich entities with additional context and relationships."""
        if not self._stub:
            await context.abort(StatusCode.UNAVAILABLE, "Signal proxy not initialized")

        try:
            return await self._stub.Enrich(  # type: ignore[union-attr]
                request,
                timeout=PROXY_DEADLINE_SECONDS,
            )
        except grpc.RpcError as e:
            # Map any backend failure to UNAVAILABLE with preserved details
            await context.abort(
                StatusCode.UNAVAILABLE,
                f"signal backend unreachable (Signal/Enrich): "
                f"{e.code().name} - {e.details()}",
            )

    async def Query(
        self, request: signal_pb2.GraphQueryRequest, context: ServicerContext
    ) -> signal_pb2.GraphQueryResponse:
        """Execute a graph query."""
        if not self._stub:
            await context.abort(StatusCode.UNAVAILABLE, "Signal proxy not initialized")

        try:
            return await self._stub.Query(  # type: ignore[union-attr]
                request,
                timeout=PROXY_DEADLINE_SECONDS,
            )
        except grpc.RpcError as e:
            await context.abort(
                StatusCode.UNAVAILABLE,
                f"signal backend unreachable (Signal/Query): "
                f"{e.code().name} - {e.details()}",
            )

    async def HealthCheck(
        self, request: signal_pb2.HealthCheckRequest, context: ServicerContext
    ) -> signal_pb2.HealthCheckResponse:
        """Health check for the signal service."""
        if not self._stub:
            await context.abort(StatusCode.UNAVAILABLE, "Signal proxy not initialized")

        try:
            return await self._stub.HealthCheck(  # type: ignore[union-attr]
                request,
                timeout=PROXY_DEADLINE_SECONDS,
            )
        except grpc.RpcError as e:
            await context.abort(
                StatusCode.UNAVAILABLE,
                f"signal backend unreachable (Signal/HealthCheck): "
                f"{e.code().name} - {e.details()}",
            )
