import { Module } from '@nestjs/common';
import { ClientsModule } from '@nestjs/microservices';
import {
  DEFAULT_PROVIDER_JOURNEY_GRPC_URL,
  PROVIDER_JOURNEY_GRPC_CLIENT,
  ProviderJourneyGrpcBackend,
} from './backends';
import { ProviderJourneyController } from './provider-journey.controller';
import { ProviderInvitationController } from './provider-invitation.controller';
import { ProviderInvitationService } from './provider-invitation.service';
import { ProviderProfileController } from './provider-profile.controller';
import {
  TENANT_INVITATION_GRPC_CLIENT,
  DEFAULT_TENANT_INVITATION_GRPC_URL,
  TenantInvitationGrpcBackend,
} from './tenant-invitation-backend';
import { ProviderJoinEvidenceController } from './provider-join-evidence.controller';
import { ProviderRedemptionController } from './provider-redemption.controller';
import {
  PROVIDER_JOURNEY_BACKEND,
  ProviderJourneyService,
} from './provider-journey.service';
import {
  GATEWAY_GRPC_PACKAGES,
  gatewayGrpcClientOptions,
} from '../grpc/grpc-options';

/**
 * DI shell for the provider-journey translating layer (no domain, proxy only).
 *
 * Registers the `ProviderJourneyGrpcBackend` adapter under the
 * `PROVIDER_JOURNEY_BACKEND` seam: live provider traffic forwards to
 * Core `ProviderJourneyService` (`PROVIDER_JOURNEY_GRPC_URL` →
 * `CORE_GRPC_URL` → `localhost:50051`). Endpoint verification is
 * fail-closed at call time — an unreachable Core surfaces as
 * `UNAVAILABLE` / `DEADLINE_EXCEEDED` and the service translates that
 * to 503 `upstream_unavailable` (never mock success). The generic
 * `invoke` seam is the only contract — no typed per-RPC service methods.
 */
@Module({
  imports: [
    ClientsModule.registerAsync([
      {
        name: PROVIDER_JOURNEY_GRPC_CLIENT,
        useFactory: () =>
          gatewayGrpcClientOptions(
            GATEWAY_GRPC_PACKAGES.provider,
            ['csprng', 'provider', 'v1', 'provider.proto'],
            process.env.PROVIDER_JOURNEY_GRPC_URL ||
              process.env.CORE_GRPC_URL ||
              DEFAULT_PROVIDER_JOURNEY_GRPC_URL,
          ),
      },
      {
        // TKT-331j: token-scoped invitation client — the SAME Core
        // mesh endpoint and tenant package the frozen
        // tenant-journey lane dials (TENANT_JOURNEY_GRPC_URL →
        // CORE_GRPC_URL → localhost:50051). The tenant-journey
        // lane is FROZEN (user directive 2026-10-22), so this
        // ticket dials through its own client here instead of
        // editing the frozen module.
        name: TENANT_INVITATION_GRPC_CLIENT,
        useFactory: () =>
          gatewayGrpcClientOptions(
            GATEWAY_GRPC_PACKAGES.tenantJourney,
            ['csprng', 'tenant', 'v1', 'tenant.proto'],
            process.env.TENANT_JOURNEY_GRPC_URL ||
              process.env.CORE_GRPC_URL ||
              DEFAULT_TENANT_INVITATION_GRPC_URL,
          ),
      },
    ]),
  ],
  controllers: [
    ProviderJourneyController,
    ProviderJoinEvidenceController,
    ProviderRedemptionController,
    ProviderProfileController,
    ProviderInvitationController,
  ],
  providers: [
    ProviderJourneyService,
    ProviderInvitationService,
    TenantInvitationGrpcBackend,
    {
      provide: PROVIDER_JOURNEY_BACKEND,
      useClass: ProviderJourneyGrpcBackend,
    },
  ],
  exports: [ProviderJourneyService],
})
export class ProviderJourneyModule {}
