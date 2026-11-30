import { Logger } from '@nestjs/common';
import { NestFactory } from '@nestjs/core';
import { randomUUID } from 'node:crypto';
import { AppModule } from './app/app.module';
import { SubdomainMiddleware } from './subdomain.middleware';
import { AuthMiddleware } from './auth/auth.middleware';
import {
  TenantContextMiddleware,
  type TenantResolver,
} from './tenant-context.middleware';
import {
  TenantJourneyService,
  FORWARD_DEADLINE_MS as TENANT_FORWARD_DEADLINE_MS,
} from './tenant-journey/tenant-journey.service';
import { gatewayGrpcServerOptions } from './grpc/grpc-options';

import { installAppBodyParser } from './body-parser.util';

const DEFAULT_HTTP_PORT = 3001;
export const DEFAULT_GRPC_PORT = 55005;

export function parsePort(raw: string | undefined, fallback: number): number {
  const parsed = Number.parseInt(raw ?? '', 10);
  return Number.isSafeInteger(parsed) && parsed > 0 ? parsed : fallback;
}

async function bootstrap() {
  // Raw bytes are captured onto req.rawBody by the shared rawBody-aware
  // parser registered below (ADR-039 D16b): the provider signature covers
  // the bytes, so the route forwards `req.rawBody` unparsed.
  const app = await NestFactory.create(AppModule, { bodyParser: false });
  installAppBodyParser(
    app as unknown as Parameters<typeof installAppBodyParser>[0],
  );
  const globalPrefix = 'api';
  // Platform probe paths stay at root (core/signal parity); everything else
  // keeps the scaffold `api` prefix.
  app.setGlobalPrefix(globalPrefix, {
    exclude: ['healthz', 'readyz', 'metrics'],
  });

  // Subdomain extractor middleware (TKT-070 Gateway A): reads Host header,
  // extracts slug, attaches tenantSlug to request for DeriveTenancy hook.
  const subdomainMiddleware = new SubdomainMiddleware();
  app.use(subdomainMiddleware.use.bind(subdomainMiddleware));

  // CORS: the web app runs on a different origin in native dev
  // (:3000 vs gateway :3001), so browsers block wizard fetches without
  // explicit allow-headers. Allowlist comes from CORS_ORIGIN
  // (comma-separated, default http://localhost:3000); same-origin prod
  // needs no entry. Credentials off — auth travels as Bearer metadata,
  // never cookies — so no preflight credential surface.
  const corsOrigins = (process.env.CORS_ORIGIN ?? 'http://localhost:3000')
    .split(',')
    .map((o) => o.trim())
    .filter((o) => o.length > 0);
  app.enableCors({
    origin: corsOrigins,
    methods: 'GET,HEAD,POST,PUT,PATCH,DELETE,OPTIONS',
    allowedHeaders:
      'Content-Type,Authorization,Idempotency-Key,x-request-id,x-invite-token',
    maxAge: 86400,
  });

  // Auth middleware (TKT-289d): verifies Bearer tokens via Valkey RS256
  // when CSPRNG_MINT_TRANSIT=1, falls back to HS256 when unarmed. Runs
  // AFTER CORS so preflight OPTIONS responses carry Access-Control-Allow-Origin.
  const authMiddleware = new AuthMiddleware();
  app.use(authMiddleware.use.bind(authMiddleware));

  // Tenant context middleware (TKT-129 Gateway B): resolves tenantSlug to
  // tenantId via Core (Core stays tenant authority — no local table/cache)
  // and attaches it for downstream x-tenant-id gRPC metadata. Registered
  // AFTER SubdomainMiddleware so tenantSlug is populated first. The
  // Core-backed TENANT_RESOLVER (TKT-331c) resolves slug → tenant UUID
  // via Core TenantJourney GetTenant on every request — no local table,
  // no cache. It never throws: resolution failure leaves tenantId
  // undefined and the evidence route fails closed with a generic denial
  // (fail-closed throughout).
  const tenantJourney = app.get(TenantJourneyService);
  const tenantResolver: TenantResolver = {
    resolveSlugToId: async (slug: string) => {
      try {
        const tenant = await tenantJourney.getTenant(slug, {
          requestId: randomUUID(),
          caller: { bearerToken: undefined, hasCredentials: false },
          idempotencyKey: undefined,
          deadlineMs: TENANT_FORWARD_DEADLINE_MS,
        });
        return tenant.id;
      } catch {
        return undefined;
      }
    },
  };
  const tenantContextMiddleware = new TenantContextMiddleware(tenantResolver);
  app.use(tenantContextMiddleware.use.bind(tenantContextMiddleware));

  const port = parsePort(process.env.PORT, DEFAULT_HTTP_PORT);
  const grpcPort = parsePort(process.env.GRPC_PORT, DEFAULT_GRPC_PORT);

  // Fail fast if the gRPC port cannot be bound — a gateway serving HTTP
  // without its gRPC face would silently break the dual-server contract.
  // `startAllMicroservices` rejects when the bind fails.
  app.connectMicroservice(gatewayGrpcServerOptions(`0.0.0.0:${grpcPort}`));
  await app.startAllMicroservices();

  await app.listen(port);
  Logger.log(
    `🚀 Application is running on: http://localhost:${port}/${globalPrefix}`,
  );
  Logger.log(`🔌 gRPC server is running on: 0.0.0.0:${grpcPort}`);

  // Clean shutdown for BOTH servers: refuse new work, drain in-flight,
  // then exit. `app.close()` drains the HTTP server and every connected
  // microservice. `once` avoids double-close on rapid SIGINT+SIGTERM.
  const shutdown = async (signal: string) => {
    Logger.log(`${signal} received: draining HTTP + gRPC`, 'Bootstrap');
    await app.close();
    Logger.log('Shutdown complete', 'Bootstrap');
  };
  process.once('SIGINT', () => void shutdown('SIGINT'));
  process.once('SIGTERM', () => void shutdown('SIGTERM'));
}

void bootstrap();
