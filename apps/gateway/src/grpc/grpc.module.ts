import { Module } from '@nestjs/common';
import { ClientsModule } from '@nestjs/microservices';
import {
  gatewayGrpcClientOptions,
  GATEWAY_GRPC_PACKAGES,
} from './grpc-options';
import { HealthGrpcController, SignalGrpcController } from './grpc-server';
import {
  DEFAULT_SIGNAL_GRPC_URL,
  SIGNAL_GRPC_CLIENT,
  SignalProxyService,
} from './signal-proxy.service';

/**
 * DI shell for the gRPC translating layer (no domain, proxy only).
 *
 * Registers the Signal `Signal` client (TKT-119 NestJS transport) and the
 * gateway gRPC-face controllers (health + Signal proxy): live traffic
 * forwards to `SIGNAL_GRPC_URL`, and the microservice is attached in
 * `main.ts` via `connectMicroservice`.
 */
@Module({
  imports: [
    ClientsModule.registerAsync([
      {
        name: SIGNAL_GRPC_CLIENT,
        useFactory: () =>
          gatewayGrpcClientOptions(
            GATEWAY_GRPC_PACKAGES.signal,
            ['csprng', 'signal', 'v1', 'signal.proto'],
            process.env.SIGNAL_GRPC_URL || DEFAULT_SIGNAL_GRPC_URL,
          ),
      },
    ]),
  ],
  controllers: [HealthGrpcController, SignalGrpcController],
  providers: [SignalProxyService],
  exports: [SignalProxyService],
})
export class GrpcModule {}
