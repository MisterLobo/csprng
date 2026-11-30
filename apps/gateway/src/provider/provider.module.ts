import { Module } from '@nestjs/common';
import { ClientsModule, type ClientGrpc } from '@nestjs/microservices';
import { gatewayGrpcClientOptions } from '../grpc/grpc-options';
import {
  PROVIDER_READ_SERVICE_NAME,
  protobufPackage as providerPackage,
} from '../proto/csprng/provider/v1/provider';
import { ProviderController } from './provider.controller';
import { ProviderReadService } from './provider.service';
import {
  PROVIDER_GRPC_CHANNEL,
  PROVIDER_GRPC_CLIENT,
  type ProviderReadServiceClient,
} from './provider-grpc-tokens';

/** Default core endpoint (provider read is served on core `:50051`). */
export const DEFAULT_PROVIDER_GRPC_URL =
  process.env.CORE_GRPC_URL || 'localhost:50051';

/**
 * DI shell for the provider-read translating layer.
 *
 * Registers the `ProviderReadService` gRPC client and the thin public
 * REST controller. The URL resolves `PROVIDER_GRPC_URL` → `CORE_GRPC_URL`
 * → `localhost:50051`. The handler answers fail-closed (never fabricates
 * a profile) when the backend is unreachable.
 */
@Module({
  imports: [
    ClientsModule.registerAsync([
      {
        name: PROVIDER_GRPC_CHANNEL,
        useFactory: () =>
          gatewayGrpcClientOptions(
            providerPackage,
            ['csprng', 'provider', 'v1', 'provider.proto'],
            process.env.PROVIDER_GRPC_URL || DEFAULT_PROVIDER_GRPC_URL,
          ),
      },
    ]),
  ],
  controllers: [ProviderController],
  providers: [
    ProviderReadService,
    {
      provide: PROVIDER_GRPC_CLIENT,
      useFactory: (grpc: ClientGrpc) =>
        grpc.getService<ProviderReadServiceClient>(PROVIDER_READ_SERVICE_NAME),
      inject: [PROVIDER_GRPC_CHANNEL],
    },
  ],
  exports: [PROVIDER_GRPC_CLIENT],
})
export class ProviderModule {}
