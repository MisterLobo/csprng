# Build stage
FROM golang:1.26-alpine AS builder
WORKDIR /app

# Install build dependencies
RUN apk add --no-cache git ca-certificates

# Install Go modules
COPY go.mod go.sum ./
RUN go mod download

# Copy source and build
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s" -o /core ./cmd/core

# In-cluster runtime env (TKT-425): the SET exported by
# apps/core/scripts/dev.sh:98-151, translated from localhost -> in-cluster
# Service DNS. Baked into the image so a pod needs no per-app env file;
# deployment-time overrides stay in infrastructure/kustomize/base/core.yaml.
# OPENBAO_TOKEN is deliberately NOT set here (hand-delivered at runtime).
# This block is repeated in `development` and `production` because the Kaniko
# Job has no --target, so Kaniko builds the final stage (`production`); an
# ENV in `development` alone would not reach the delivered image.
# The dev CA (CN=csprng-dev-CA) is copied from the Kaniko context (the hook
# tars it in), matching dev.sh's OPENBAO_CACERT / VALKEY_TLS_CA defaults.

# Development stage (used by Tilt for live update)
FROM alpine:3.20 AS development
WORKDIR /app
RUN apk add --no-cache ca-certificates git
COPY --from=builder /core /app/core
ENV PORT=8080 \
    GRPC_PORT=50051 \
    DATABASE_URL=postgres://csprng:csprng-dev@postgres:5432/csprng?sslmode=require&standard_conforming_strings=on&client_encoding=UTF8 \
    NATS_URL=nats://nats:4222 \
    OPENBAO_ADDR=https://openbao:8200 \
    OPENBAO_CACERT=/app/certs/dev-ca.crt \
    VALKEY_ADDR=valkey:6380 \
    VALKEY_URL=rediss://default:valkey-dev-password@valkey:6380 \
    VALKEY_TLS_CA=/app/certs/dev-ca.crt \
    OTEL_EXPORTER_OTLP_ENDPOINT=otel-collector:4317 \
    OTEL_SERVICE_NAME=csprng-core \
    TEMPORAL_ADDRESS=temporal:7233
COPY certs/dev-ca.crt /app/certs/dev-ca.crt
# Live update syncs source here; for Go, a restart is needed after sync
COPY . .

# Production stage
FROM scratch AS production
WORKDIR /app
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /core /app/core
ENV PORT=8080 \
    GRPC_PORT=50051 \
    DATABASE_URL=postgres://csprng:csprng-dev@postgres:5432/csprng?sslmode=require&standard_conforming_strings=on&client_encoding=UTF8 \
    NATS_URL=nats://nats:4222 \
    OPENBAO_ADDR=https://openbao:8200 \
    OPENBAO_CACERT=/app/certs/dev-ca.crt \
    VALKEY_ADDR=valkey:6380 \
    VALKEY_URL=rediss://default:valkey-dev-password@valkey:6380 \
    VALKEY_TLS_CA=/app/certs/dev-ca.crt \
    OTEL_EXPORTER_OTLP_ENDPOINT=otel-collector:4317 \
    OTEL_SERVICE_NAME=csprng-core \
    TEMPORAL_ADDRESS=temporal:7233
COPY certs/dev-ca.crt /app/certs/dev-ca.crt

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
  CMD wget -qO- http://localhost:8080/health || exit 1

ENTRYPOINT ["/app/core"]
