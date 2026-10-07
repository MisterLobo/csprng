# AI Service Configuration
import os
from dataclasses import dataclass

from dotenv import load_dotenv

load_dotenv()


def parse_port(raw: str | None, fallback: int) -> int:
    """Parse port from environment variable with fallback."""
    try:
        parsed = int(raw) if raw is not None else fallback
        if 0 < parsed <= 65535:
            return parsed
    except (ValueError, TypeError):
        pass
    return fallback


@dataclass(frozen=True)
class Config:
    """Application configuration from environment."""

    http_port: int
    grpc_port: int
    signal_grpc_url: str
    core_grpc_url: str

    @classmethod
    def from_env(cls) -> "Config":
        return cls(
            http_port=parse_port(os.getenv("PORT"), 8081),
            grpc_port=parse_port(os.getenv("GRPC_PORT"), 50053),
            signal_grpc_url=os.getenv("SIGNAL_GRPC_URL", "localhost:50051"),
            core_grpc_url=os.getenv("CORE_GRPC_URL", "localhost:50052"),
        )


config = Config.from_env()
