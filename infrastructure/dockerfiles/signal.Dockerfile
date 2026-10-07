# Build stage
FROM rust:1.94-alpine AS builder
WORKDIR /app

# Install build dependencies
RUN apk add --no-cache musl-dev pkgconfig openssl-dev python3 make g++

# Copy manifests
COPY Cargo.toml Cargo.lock ./
RUN mkdir src && echo "fn main() {}" > src/main.rs

# Cache dependencies
RUN cargo build --release && rm -rf src

# Copy source and build
COPY src ./src
RUN cargo build --release

# Development stage (used by Tilt for live update)
FROM alpine:3.20 AS development
WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /app/target/release/signal /app/signal
COPY src ./src
# Tilt recreates container on image rebuild (cargo build needed for source changes)

# Production stage
FROM alpine:3.20 AS production
WORKDIR /app
RUN apk add --no-cache ca-certificates tzdata
COPY --from=builder /app/target/release/signal /app/signal

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
  CMD wget -qO- http://localhost:8080/health || exit 1

ENTRYPOINT ["/app/signal"]
