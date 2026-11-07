import { Module } from '@nestjs/common';
import { ClientsModule } from '@nestjs/microservices';
import {
  DEFAULT_PROVIDER_JOURNEY_GRPC_URL,
  PROVIDER_JOURNEY_GRPC_CLIENT,
  ProviderJourneyGrpcBackend,
} from './backends';
import { ProviderJourneyController } from './provider-journey.controller';
import { ProviderJoinEvidenceController } from './provider-join-evidence.controller';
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
    ]),
  ],
  controllers: [ProviderJourneyController, ProviderJoinEvidenceController],
  providers: [
    ProviderJourneyService,
    {
      provide: PROVIDER_JOURNEY_BACKEND,
      useClass: ProviderJourneyGrpcBackend,
    },
  ],
  exports: [ProviderJourneyService],
})
export class ProviderJourneyModule {}
