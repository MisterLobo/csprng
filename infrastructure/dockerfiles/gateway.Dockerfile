# Build stage — bun/bunx only (TKT-426). Root context carries bun.lock and the
# workspace manifests declared by package.json:78-80.
FROM oven/bun:1.3-alpine AS builder
WORKDIR /app

# bun --frozen-lockfile resolves every workspace in bun.lock, so all five
# apps/*/package.json files must be in the context, not just the gateway's.
COPY package.json bun.lock ./
COPY apps/admin/package.json apps/admin/package.json
COPY apps/admin-e2e/package.json apps/admin-e2e/package.json
COPY apps/gateway/package.json apps/gateway/package.json
COPY apps/web/package.json apps/web/package.json
COPY apps/web-e2e/package.json apps/web-e2e/package.json
RUN mkdir -p apps/gateway/node_modules && bun install --frozen-lockfile

# tsconfig.app.json:2 extends ../../tsconfig.base.json; :4 emits to dist
# relative to apps/gateway/, i.e. /app/apps/gateway/dist. The base sets
# emitDeclarationOnly: true (tsconfig.base.json:5), so flip it to emit JS —
# the exact tsc invocation proven by apps/gateway/scripts/dev.sh:103-108,127.
COPY tsconfig.base.json ./
COPY apps/gateway/tsconfig.app.json apps/gateway/tsconfig.app.json
COPY apps/gateway/src ./apps/gateway/src
RUN bunx tsc -p apps/gateway/tsconfig.app.json --emitDeclarationOnly false

# Production stage — unchanged Node 22 runtime; no build tooling in the image.
FROM node:22-alpine AS production
WORKDIR /app

ENV NODE_ENV=production

RUN addgroup -g 1001 -S nodejs && adduser -S nestjs -u 1001

# Root deps plus the gateway workspace's own node_modules (ioredis and
# jsonwebtoken are linked there, not at the root).
COPY --from=builder --chown=nestjs:nodejs /app/node_modules ./node_modules
COPY --from=builder --chown=nestjs:nodejs /app/apps/gateway/node_modules ./apps/gateway/node_modules
COPY --from=builder --chown=nestjs:nodejs /app/apps/gateway/package.json ./apps/gateway/package.json
COPY --from=builder --chown=nestjs:nodejs /app/apps/gateway/dist ./apps/gateway/dist

USER nestjs

# 3000 is the IN-CLUSTER port: base/kustomization.yaml:25 sets PORT=3000 and
# base/gateway.yaml:25,41,47,67 bind/probe/forward it. 3001 is only the native
# dev default (main.ts:19, apps/gateway/scripts/dev.sh:6,62).
EXPOSE 3000

# The app serves /healthz (health/health.controller.ts:14). The manifest's
# /health probes are pre-existing drift, recorded in TKT-426 (out of scope).
HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
  CMD wget -qO- http://localhost:3000/healthz || exit 1

ENTRYPOINT ["node", "apps/gateway/dist/main.js"]
