# Pytest configuration for AI service
import sys
from pathlib import Path

# Add src/gen to path for generated stubs (csprng.*, grpc_health.*)
sys.path.insert(0, str(Path(__file__).parent.parent / "src" / "gen"))
# Add src for application code
sys.path.insert(0, str(Path(__file__).parent.parent / "src"))

pytest_plugins = ["pytest_asyncio"]
