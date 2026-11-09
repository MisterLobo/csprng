# Build stage
FROM golang:1.23-alpine AS builder
WORKDIR /app

# Install build dependencies
RUN apk add --no-cache git ca-certificates

# Install Go modules
COPY go.mod go.sum ./
RUN go mod download

# Copy source and build
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s" -o /core ./cmd/core && \
    CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s" -o /provider-sync ./cmd/provider-sync

# Development stage (used by Tilt for live update)
FROM alpine:3.20 AS development
WORKDIR /app
RUN apk add --no-cache ca-certificates git
COPY --from=builder /app/core /app/core
COPY --from=builder /app/provider-sync /app/provider-sync
# Live update syncs source here; for Go, a restart is needed after sync
COPY . .

# Production stage
FROM scratch AS production
WORKDIR /app
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /app/core /app/core
COPY --from=builder /app/provider-sync /app/provider-sync

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
  CMD wget -qO- http://localhost:8080/health || exit 1

ENTRYPOINT ["/app/core"]
