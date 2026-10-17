# Semantic Retrieval Proxy Service (TKT-106b, TKT-106p)
"""gRPC proxy for the SemanticRetrieval service.

Python (P runtime) is the gRPC CLIENT. Go/core is the gRPC SERVER that
owns the database connection and runs the ANN query over pgvector.

This proxy forwards SemanticRetrieval RPCs to Go/core, following
the same pattern as SignalProxy. No silent mocks — when the backend is
unreachable the call fails with UNAVAILABLE, never with fabricated results.

Privacy contract (ADR-018 D2, search-pipeline.md Stage 4):
  - Server receives ONLY {envelope, int8_vector, model_version}
  - Zero free-form text crosses the wire
  - Tenant predicate applied at query time (Go/core sets search_path)
  - Per-tenant pgvector index; no cross-tenant bleed
"""

import grpc  # type: ignore[import-untyped]
from csprng.search.v1 import search_pb2, search_pb2_grpc  # type: ignore[import-not-found]
from grpc import ServicerContext, StatusCode

from .config import config

# Per-call deadline for proxied requests (fail fast, don't hang callers).
PROXY_DEADLINE_SECONDS = 5.0


class SemanticRetrievalProxy(search_pb2_grpc.SemanticRetrievalServicer):  # type: ignore[misc]
    """gRPC servicer that proxies SemanticRetrieval RPCs to Go/core."""

    def __init__(self, target: str | None = None) -> None:
        self._target = target or config.core_grpc_url
        self._channel: grpc.aio.Channel | None = None
        self._stub: search_pb2_grpc.SemanticRetrievalStub | None = None

    async def start(self) -> None:
        """Initialize the gRPC channel and stub."""
        self._channel = grpc.aio.insecure_channel(self._target)
        self._stub = search_pb2_grpc.SemanticRetrievalStub(self._channel)

    async def stop(self) -> None:
        """Close the gRPC channel."""
        if self._channel:
            await self._channel.close()
            self._channel = None
            self._stub = None

    async def Retrieve(
        self, request: search_pb2.RetrieveRequest, context: ServicerContext
    ) -> search_pb2.RetrieveResponse:
        """Retrieve top-N provider candidates by semantic similarity.

        Forwards the request to Go/core, which owns the database connection
        and runs the ANN query over pgvector. The request carries only
        {envelope, int8_vector, model_version} — zero free-form text.
        """
        if not self._stub:
            await context.abort(StatusCode.UNAVAILABLE, "SemanticRetrieval proxy not initialized")

        try:
            return await self._stub.Retrieve(  # type: ignore[union-attr]
                request,
                timeout=PROXY_DEADLINE_SECONDS,
            )
        except grpc.RpcError as e:
            # Map any backend failure to UNAVAILABLE with preserved details
            await context.abort(
                StatusCode.UNAVAILABLE,
                f"core backend unreachable (SemanticRetrieval/Retrieve): "
                f"{e.code().name} - {e.details()}",
            )

    async def Search(
        self, request: search_pb2.SearchRequest, context: ServicerContext
    ) -> search_pb2.SearchResponse:
        """Search is the composed pipeline RPC (TKT-106p).

        Forwards the composed Search request to Go/core, which runs the
        full pipeline: semantic retrieval → availability filter → graph
        enrichment → rubric ranking. The request carries the envelope,
        model version, and top_n — a caller-chosen tenant field is
        forbidden; the tenant is derived from the verified session
        context on the Go side.
        """
        if not self._stub:
            await context.abort(StatusCode.UNAVAILABLE, "SemanticRetrieval proxy not initialized")

        try:
            return await self._stub.Search(  # type: ignore[union-attr]
                request,
                timeout=PROXY_DEADLINE_SECONDS,
            )
        except grpc.RpcError as e:
            await context.abort(
                StatusCode.UNAVAILABLE,
                f"core backend unreachable (SemanticRetrieval/Search): "
                f"{e.code().name} - {e.details()}",
            )
