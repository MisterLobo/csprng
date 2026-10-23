import { Module } from '@nestjs/common';
import { ClientsModule, type ClientGrpc } from '@nestjs/microservices';
import { gatewayGrpcClientOptions } from '../grpc/grpc-options';
import {
  AVAILABILITY_SERVICE_NAME,
  protobufPackage as availabilityPackage,
} from '../proto/csprng/availability/v1/availability';
import { AvailabilityRouteHandler } from './availability.route-handler';
import {
  AVAILABILITY_GRPC_CHANNEL,
  AVAILABILITY_GRPC_CLIENT,
  type AvailabilityServiceClient,
} from './availability-grpc-tokens';

/** Default core endpoint (availability is served on core `:50051`). */
export const DEFAULT_AVAILABILITY_GRPC_URL =
  process.env.CORE_GRPC_URL || 'localhost:50051';

/**
 * DI shell for the availability translating layer (TKT-051a, ADR-039 D15).
 *
 * Registers the `AvailabilityService` gRPC client and the thin REST
 * controller. The URL resolves `AVAILABILITY_GRPC_URL` → `CORE_GRPC_URL` →
 * `localhost:50051`; the handler answers fail-closed (never a fabricated
 * slot) when the backend is unreachable.
 */
@Module({
  imports: [
    ClientsModule.registerAsync([
      {
        name: AVAILABILITY_GRPC_CHANNEL,
        useFactory: () =>
          gatewayGrpcClientOptions(
            availabilityPackage,
            ['csprng', 'availability', 'v1', 'availability.proto'],
            process.env.AVAILABILITY_GRPC_URL || DEFAULT_AVAILABILITY_GRPC_URL,
          ),
      },
    ]),
  ],
  controllers: [AvailabilityRouteHandler],
  providers: [
    {
      provide: AVAILABILITY_GRPC_CLIENT,
      useFactory: (grpc: ClientGrpc) =>
        grpc.getService<AvailabilityServiceClient>(AVAILABILITY_SERVICE_NAME),
      inject: [AVAILABILITY_GRPC_CHANNEL],
    },
  ],
  exports: [AVAILABILITY_GRPC_CLIENT],
})
export class AvailabilityModule {}
