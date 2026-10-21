# FastAPI Application
"""FastAPI HTTP server for AI service (TKT-060, TKT-106b, TKT-106l).

Platform health contract parity with gateway/signal:
- GET /healthz → "ok" (text/plain) — 503 once the embedding model is not loaded
- GET /readyz → "ok" (text/plain) — 503 until the model is loaded
- GET /metrics → Prometheus stub (text/plain; version=0.0.4)

All endpoints are unauthenticated and mounted at root (no prefix); the two
probes answer 200 only while the model is loaded.

Health semantics (TKT-106l AC8): the app is an HTTP client of a separately
launched serve process, so "is the model loaded" is a real question for this
runtime and both probes answer it. `/healthz` answers 503 while the model is
unavailable rather than reporting a liveness the process cannot back up.
Operational caveat carried to TKT-254 (the deployment-probe mismatch ticket):
a liveness probe pointed at `/healthz` will restart the pod while the serve
process is still loading weights, so liveness and readiness must not share a
path when that ticket wires the probes.
"""

from collections.abc import AsyncGenerator
from contextlib import asynccontextmanager

from fastapi import FastAPI, Request, Response
from fastapi.responses import PlainTextResponse

from .config import config
from .embedding_fastembed import FastEmbedService
from .embedding_service import (
    EmbeddingBackend,
    EmbeddingConfig,
    EmbeddingService,
    service_from,
)
from .embedding_service import (
    router as embedding_router,
)
from .embedding_servicer import EmbeddingServicer, EmbeddingServicerConfig
from .grpc_server import start_grpc_server, stop_grpc_server
from .signal_proxy import SignalProxy

# Module-level state for lifespan management
_grpc_server = None
_signal_proxy = None

# Composition root: one embedding client for the process lifetime. Built AFTER
# `.config` has been imported (it loads `.env` into the environment), so the
# env-overridable knob surface sees the same values the rest of the app does.
embedding_config = EmbeddingConfig.from_env()
if embedding_config.backend == "fastembed":
    # The dev-only in-process backend (TKT-288). Reachable only through
    # `EMBEDDING_BACKEND=fastembed`; the vLLM HTTP client stays the default.
    embedding_service: EmbeddingBackend = FastEmbedService(embedding_config)
else:
    embedding_service = EmbeddingService(embedding_config)

# The ADR-018b G->P embedding hop's server-side adapter. Composed at module
# scope because the servicer owns NO lifecycle: it dials nothing and holds no
# channel, so there is nothing to start or stop.
embedding_servicer = EmbeddingServicer(
    embedding_service=embedding_service,
    config=EmbeddingServicerConfig.from_env(),
)


def _embedding_ready(request: Request) -> tuple[bool, str]:
    """Model-load state for the health probes, safe when nothing composed one."""
    service = service_from(request)
    if service is None:
        return False, "not-configured"
    state = service.load_state()
    return state.ready, state.reason


@asynccontextmanager
async def lifespan(app: FastAPI) -> AsyncGenerator[None, None]:
    """Application lifespan: start/stop gRPC server, proxies and embedding client."""
    global _grpc_server, _signal_proxy

    # Initialize and start Signal proxy
    _signal_proxy = SignalProxy()
    await _signal_proxy.start()

    # Start the embedding client and probe the serve process. A failure to
    # reach it must not stop the app from booting: /readyz reports it instead.
    await embedding_service.start()

    # Start gRPC server
    _grpc_server = await start_grpc_server(
        _signal_proxy, embedding_servicer, config.grpc_port
    )

    yield

    # Shutdown: stop gRPC server, proxies, then the embedding client
    await stop_grpc_server(_grpc_server)
    await embedding_service.stop()
    await _signal_proxy.stop()


app = FastAPI(
    title="CSPRNG AI Authority",
    version="0.1.0",
    lifespan=lifespan,
    docs_url=None,  # No OpenAPI generation from protos per requirements
    redoc_url=None,
    openapi_url=None,
)

# The embedding route lives on its own router so the module stays testable.
app.include_router(embedding_router)
app.state.embedding_service = embedding_service


@app.get("/healthz")
async def healthz(request: Request) -> Response:
    """Liveness - 200 'ok' while serving, 503 once the model is not loaded."""
    ready, reason = _embedding_ready(request)
    if ready:
        return PlainTextResponse("ok")
    return PlainTextResponse(
        "model-unavailable", status_code=503, headers={"X-CSPRNG-Model-Reason": reason}
    )


@app.get("/readyz")
async def readyz(request: Request) -> Response:
    """Readiness - 200 'ok' only once the pinned model is loaded upstream."""
    ready, reason = _embedding_ready(request)
    if ready:
        return PlainTextResponse("ok")
    return PlainTextResponse(
        "model-unavailable", status_code=503, headers={"X-CSPRNG-Model-Reason": reason}
    )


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
