# Docker Buildx Bake configuration for multi-platform builds
# Usage: docker buildx bake -f infrastructure/docker-bake.hcl

variable "REGISTRY" {
  default = "localhost:5000"
}

group "default" {
  targets = ["gateway", "core", "signal", "ai", "ops"]
}

group "linux-amd64" {
  targets = ["gateway-linux-amd64", "core-linux-amd64", "signal-linux-amd64", "ai-linux-amd64", "ops-linux-amd64"]
}

target "gateway" {
  context = "./apps/gateway"
  dockerfile = "infrastructure/dockerfiles/gateway.Dockerfile"
  platforms = ["linux/amd64", "linux/arm64"]
  tags = ["${REGISTRY}/csprng/gateway:latest"]
}

target "core" {
  context = "."
  dockerfile = "infrastructure/dockerfiles/core.Dockerfile"
  platforms = ["linux/amd64", "linux/arm64"]
  tags = ["${REGISTRY}/csprng/core:latest"]
  args = {
    BUILDKIT_CONTEXT_KEEP=1
  }
}

target "signal" {
  context = "."
  dockerfile = "infrastructure/dockerfiles/signal.Dockerfile"
  platforms = ["linux/amd64", "linux/arm64"]
  tags = ["${REGISTRY}/csprng/signal:latest"]
}

target "ai" {
  context = "./apps/ai"
  dockerfile = "infrastructure/dockerfiles/ai.Dockerfile"
  platforms = ["linux/amd64", "linux/arm64"]
  tags = ["${REGISTRY}/csprng/ai:latest"]
}

target "ops" {
  context = "./apps/ops"
  dockerfile = "infrastructure/dockerfiles/ops.Dockerfile"
  platforms = ["linux/amd64", "linux/arm64"]
  tags = ["${REGISTRY}/csprng/ops:latest"]
}

# Linux amd64 specific targets
target "gateway-linux-amd64" {
  inherits = ["gateway"]
  platforms = ["linux/amd64"]
}

target "core-linux-amd64" {
  inherits = ["core"]
  platforms = ["linux/amd64"]
}

target "signal-linux-amd64" {
  inherits = ["signal"]
  platforms = ["linux/amd64"]
}

target "ai-linux-amd64" {
  inherits = ["ai"]
  platforms = ["linux/amd64"]
}

target "ops-linux-amd64" {
  inherits = ["ops"]
  platforms = ["linux/amd64"]
}
