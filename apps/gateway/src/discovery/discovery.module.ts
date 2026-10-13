import { Module } from '@nestjs/common';
import { ClientsModule } from '@nestjs/microservices';
import {
  GATEWAY_GRPC_PACKAGES,
  gatewayGrpcClientOptions,
} from '../grpc/grpc-options';
import {
  DEFAULT_SEARCH_GRPC_URL,
  SEARCH_BACKEND,
  SEARCH_GRPC_CLIENT,
  DiscoveryService,
  SearchGrpcBackend,
} from './backends';
import { DiscoveryController } from './discovery.controller';

/**
 * DI shell for the discovery translating layer (TKT-106o, no domain, proxy
 * only). Registers the `SearchGrpcBackend` NestJS adapter under the
 * `SEARCH_BACKEND` seam: live ranked traffic forwards to core
 * `SemanticRetrieval` (`SEARCH_GRPC_URL` → `CORE_GRPC_URL` →
 * `localhost:50051`). An unreachable core surfaces as UNAVAILABLE /
 * DEADLINE_EXCEEDED and the service translates that to 503
 * `upstream_unavailable` (never mock success). The direct-supply GET needs
 * no backend at all.
 */
@Module({
  imports: [
    ClientsModule.registerAsync([
      {
        name: SEARCH_GRPC_CLIENT,
        useFactory: () =>
          gatewayGrpcClientOptions(
            GATEWAY_GRPC_PACKAGES.search,
            ['csprng', 'search', 'v1', 'search.proto'],
            process.env.SEARCH_GRPC_URL ||
              process.env.CORE_GRPC_URL ||
              DEFAULT_SEARCH_GRPC_URL,
          ),
      },
    ]),
  ],
  controllers: [DiscoveryController],
  providers: [
    DiscoveryService,
    { provide: SEARCH_BACKEND, useClass: SearchGrpcBackend },
  ],
  exports: [DiscoveryService],
})
export class DiscoveryModule {}
