# Build stage — the Kaniko context is a tarball of the local apps/signal tree
# plus the repo-root proto/ contracts (build.rs:7-10 anchors ../../proto on
# CARGO_MANIFEST_DIR, so proto/ must be present at /proto in the builder).
# No lockfile exists in apps/signal (the workspace lock is at repo root):
# Cargo resolves inside the builder and there is no dummy-main cache trick.
FROM rust:1.95-alpine AS builder
WORKDIR /app

# Install build dependencies
ENV PIP_ROOT_USER_ACTION=ignore
RUN apk add --no-cache musl-dev pkgconfig openssl-dev python3 make g++ py3-pip linux-headers \
    && rustup component add rustfmt \
    && python3 -m pip install --no-cache-dir --break-system-packages invoke

# Copy manifests, shared contracts and source, then build directly
COPY Cargo.toml Cargo.lock build.rs ./
COPY config ./config
COPY src ./src
COPY proto /proto
RUN cargo update -p engineioxide --precise 0.17.7 \
    && cargo build --release

# Runtime env (TKT-427) is supplied by the POD via envFrom (csprng-app-env,
# signal-config, signal-secrets), never baked into this image. The dev CA
# BYTES are likewise supplied by the POD: ConfigMap csprng-dev-ca is mounted
# at /app/certs, so OPENBAO_CACERT / NATS_TLS_CA paths resolve without any
# cert material in the image or the Kaniko context. ca-certificates is kept
# for the system trust store.
#
# The only binary is `signal-cli` (Cargo.toml:255-258, src/bin/main.rs);
# it is copied to /app/signal to keep the established ENTRYPOINT stable.

# Development stage (retained for non-Kaniko reuse; Kaniko builds production)
FROM alpine:3.20 AS development
WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /app/target/release/signal-cli /app/signal
COPY config ./config

# Production stage — the stage Kaniko builds and pushes
FROM alpine:3.20 AS production
WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /app/target/release/signal-cli /app/signal
COPY config ./config

EXPOSE 58088
EXPOSE 61666

HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
  CMD wget -qO- http://localhost:58088/healthz || exit 1

ENTRYPOINT ["/app/signal"]
