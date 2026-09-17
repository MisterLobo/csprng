import { Module } from '@nestjs/common';
import { ClientsModule } from '@nestjs/microservices';
import {
  DEFAULT_TENANT_JOURNEY_GRPC_URL,
  TENANT_JOURNEY_GRPC_CLIENT,
  TenantJourneyGrpcBackend,
} from './backends';
import { TenantJourneyController } from './tenant-journey.controller';
import {
  TENANT_JOURNEY_BACKEND,
  TenantJourneyService,
} from './tenant-journey.service';
import {
  GATEWAY_GRPC_PACKAGES,
  gatewayGrpcClientOptions,
} from '../grpc/grpc-options';

/**
 * DI shell for the tenant-journey translating layer (no domain, proxy only).
 *
 * Registers the `TenantJourneyGrpcBackend` NestJS adapter (TKT-080) under
 * the `TENANT_JOURNEY_BACKEND` seam (Slice C): live wizard traffic forwards
 * to Core `TenantJourneyService` (`TENANT_JOURNEY_GRPC_URL` → `CORE_GRPC_URL`
 * → `localhost:50051`) instead of failing with the interim "client not
 * wired" 503. Endpoint verification is fail-closed at call time — an
 * unreachable Core surfaces as `UNAVAILABLE` / `DEADLINE_EXCEEDED` and the
 * service translates that to 503 `upstream_unavailable` (never mock
 * success). The generic `invoke` seam is unchanged — no typed per-RPC
 * service methods.
 */
@Module({
  imports: [
    ClientsModule.registerAsync([
      {
        name: TENANT_JOURNEY_GRPC_CLIENT,
        useFactory: () =>
          gatewayGrpcClientOptions(
            GATEWAY_GRPC_PACKAGES.tenantJourney,
            ['csprng', 'tenant', 'v1', 'tenant.proto'],
            process.env.TENANT_JOURNEY_GRPC_URL ||
              process.env.CORE_GRPC_URL ||
              DEFAULT_TENANT_JOURNEY_GRPC_URL,
          ),
      },
    ]),
  ],
  controllers: [TenantJourneyController],
  providers: [
    TenantJourneyService,
    { provide: TENANT_JOURNEY_BACKEND, useClass: TenantJourneyGrpcBackend },
  ],
  exports: [TenantJourneyService],
})
export class TenantJourneyModule {}
