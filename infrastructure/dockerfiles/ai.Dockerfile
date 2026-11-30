# Build stage
FROM python:3.12-slim AS builder
WORKDIR /app

# Install uv for fast package management
RUN pip install uv

# Copy requirements (README.md is a hatchling build input, pyproject.toml:5)
COPY pyproject.toml uv.lock README.md ./
RUN uv sync --frozen --no-dev

# Copy source
COPY src ./src

# Production stage
FROM python:3.12-slim AS production
WORKDIR /app

# Runtime config is supplied by the pod via envFrom (csprng-app-env,
# ai-config, ai-secrets) — no deployment ENV is baked into this image
# (TKT-428). The venv interpreter is addressed by absolute path so no
# PATH ENV is needed.

# Install runtime dependencies
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/*

COPY --from=builder /app/.venv /app/.venv
COPY --from=builder /app/src /app/src
COPY --from=builder /app/pyproject.toml /app/

EXPOSE 8082
EXPOSE 50053

# The absolute interpreter keeps this check working without a baked PATH;
# httpx is installed in the venv, not the system python.
HEALTHCHECK --interval=30s --timeout=10s --start-period=10s --retries=3 \
  CMD /app/.venv/bin/python -c "import httpx; httpx.get('http://localhost:8082/healthz').raise_for_status()" || exit 1

ENTRYPOINT ["/app/.venv/bin/python", "-m", "src"]
