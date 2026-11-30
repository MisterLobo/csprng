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

# Runtime env (TKT-425) is supplied by the POD via ConfigMaps/Secrets
# (envFrom in base/core.yaml), not baked into this image. The dev CA BYTES
# are likewise supplied by the POD: ConfigMap csprng-dev-ca is mounted at
# /app/certs, so OPENBAO_CACERT / VALKEY_TLS_CA paths resolve without any
# cert material in the image or the Kaniko context. ca-certificates is kept
# for the system trust store.

# Development stage (used by Tilt for live update)
FROM alpine:3.20 AS development
WORKDIR /app
RUN apk add --no-cache ca-certificates git
COPY --from=builder /core /app/core
# Live update syncs source here; for Go, a restart is needed after sync
COPY . .

# Production stage
FROM scratch AS production
WORKDIR /app
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /core /app/core

EXPOSE 8080
EXPOSE 50051

HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
  CMD wget -qO- http://localhost:8080/healthz || exit 1

ENTRYPOINT ["/app/core"]
