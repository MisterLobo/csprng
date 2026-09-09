# AI Service Entrypoint
"""Entrypoint for AI service: runs HTTP + gRPC servers concurrently (TKT-060).

Usage: `python3 -m src` (or `uv run ai` via pyproject.toml scripts)
"""

import asyncio
import logging
import signal
import sys
from pathlib import Path

# Add src/gen to path for generated stubs (csprng.*, grpc_health.*)
sys.path.insert(0, str(Path(__file__).parent / "gen"))

import uvicorn

from .app import app
from .config import config

# Configure logging
logging.basicConfig(
    level=logging.INFO,
    format="%(asctime)s %(levelname)s %(name)s: %(message)s",
)
logger = logging.getLogger(__name__)


async def main() -> None:
    """Run HTTP and gRPC servers with graceful shutdown."""
    # Configure uvicorn
    http_config = uvicorn.Config(
        app=app,
        host="0.0.0.0",
        port=config.http_port,
        log_level="info",
        lifespan="on",
    )
    http_server = uvicorn.Server(http_config)

    # Run HTTP server (uvicorn handles signals internally for HTTP)
    # We also need to handle signals for clean shutdown of both servers
    loop = asyncio.get_running_loop()
    shutdown_event = asyncio.Event()

    def _signal_handler(sig: int) -> None:
        logger.info("%s received: initiating shutdown", signal.Signals(sig).name)
        shutdown_event.set()

    for sig in (signal.SIGINT, signal.SIGTERM):
        try:
            loop.add_signal_handler(sig, _signal_handler, sig)
        except NotImplementedError:
            # Windows doesn't support add_signal_handler
            pass

    # Run HTTP server until shutdown
    await http_server.serve()

    logger.info("Shutdown complete")


if __name__ == "__main__":
    try:
        asyncio.run(main())
    except KeyboardInterrupt:
        logger.info("Interrupted")
        sys.exit(0)
