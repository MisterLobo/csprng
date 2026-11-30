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

# Runtime env (TKT-425) is supplied by the POD via ConfigMap csprng-app-env
# (envFrom in base/core.yaml), not baked into this image. Secrets stay in
# Secrets. The dev CA (CN=csprng-dev-CA) is still copied from the Kaniko
# context so OPENBAO_CACERT / VALKEY_TLS_CA paths resolve inside the image.

# Development stage (used by Tilt for live update)
FROM alpine:3.20 AS development
WORKDIR /app
RUN apk add --no-cache ca-certificates git
COPY --from=builder /core /app/core
COPY certs/dev-ca.crt /app/certs/dev-ca.crt
# Live update syncs source here; for Go, a restart is needed after sync
COPY . .

# Production stage
FROM scratch AS production
WORKDIR /app
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /core /app/core
COPY certs/dev-ca.crt /app/certs/dev-ca.crt

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
  CMD wget -qO- http://localhost:8080/health || exit 1

ENTRYPOINT ["/app/core"]
