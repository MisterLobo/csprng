# Build stage
FROM mcr.microsoft.com/dotnet/sdk:10.0 AS builder
WORKDIR /src

# Copy solution and project files first for caching
COPY CsPrng.Ops.csproj ./
RUN dotnet restore

# Copy source and build
COPY . .
RUN dotnet publish -c Release -o /app/publish --no-restore

# Development stage (used by Tilt)
FROM mcr.microsoft.com/dotnet/sdk:10.0 AS development
WORKDIR /app
COPY --from=builder /app/publish .
# For hot reload: dotnet watch run, or let Tilt rebuild image on source change

# Production stage
FROM mcr.microsoft.com/dotnet/runtime:10.0 AS production
WORKDIR /app

RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates \
    && rm -rf /var/lib/apt/lists/*

COPY --from=builder /app/publish .

EXPOSE 8083
EXPOSE 50054

HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
  CMD curl -f http://localhost:8083/healthz || exit 1

ENTRYPOINT ["dotnet", "CsPrng.Ops.dll"]
