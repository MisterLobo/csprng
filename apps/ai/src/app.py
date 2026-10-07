# FastAPI Application
"""FastAPI HTTP server for AI service (TKT-060, TKT-106b).

Platform health contract parity with gateway/signal:
- GET /healthz → "ok" (text/plain)
- GET /readyz → "ok" (text/plain)
- GET /metrics → Prometheus stub (text/plain; version=0.0.4)

All endpoints return 200, unauthenticated, mounted at root (no prefix).
"""

from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager

from fastapi import FastAPI, Response
from fastapi.responses import PlainTextResponse

from .config import config
from .grpc_server import start_grpc_server, stop_grpc_server
from .semantic_retrieval_proxy import SemanticRetrievalProxy
from .signal_proxy import SignalProxy

# Module-level state for lifespan management
_grpc_server = None
_signal_proxy = None
_semantic_retrieval_proxy = None


@asynccontextmanager
async def lifespan(app: FastAPI) -> AsyncGenerator[None, None]:
    """Application lifespan: start/stop gRPC server and proxies."""
    global _grpc_server, _signal_proxy, _semantic_retrieval_proxy

    # Initialize and start Signal proxy
    _signal_proxy = SignalProxy()
    await _signal_proxy.start()

    # Initialize and start SemanticRetrieval proxy
    _semantic_retrieval_proxy = SemanticRetrievalProxy()
    await _semantic_retrieval_proxy.start()

    # Start gRPC server
    _grpc_server = await start_grpc_server(
        _signal_proxy, _semantic_retrieval_proxy, config.grpc_port
    )

    yield

    # Shutdown: stop gRPC server then proxies
    await stop_grpc_server(_grpc_server)
    await _semantic_retrieval_proxy.stop()
    await _signal_proxy.stop()


app = FastAPI(
    title="CSPRNG AI Authority",
    version="0.1.0",
    lifespan=lifespan,
    docs_url=None,  # No OpenAPI generation from protos per requirements
    redoc_url=None,
    openapi_url=None,
)


@app.get("/healthz", response_class=PlainTextResponse)
async def healthz() -> str:
    """Liveness probe - always returns ok."""
    return "ok"


@app.get("/readyz", response_class=PlainTextResponse)
async def readyz() -> str:
    """Readiness probe - returns ok (no downstream dependency probes yet)."""
    return "ok"


@app.get(
    "/metrics",
    response_class=PlainTextResponse,
    responses={200: {"content": {"text/plain; version=0.0.4": {}}}},
)
async def metrics() -> Response:
    """Prometheus metrics stub mirroring signal's shape."""
    content = (
        "# HELP csprng_ai_requests_total Total requests.\n"
        "# TYPE csprng_ai_requests_total counter\n"
    )
    return Response(content=content, media_type="text/plain; version=0.0.4")
