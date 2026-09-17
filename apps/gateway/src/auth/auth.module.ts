import { Module } from '@nestjs/common';
import { ClientsModule } from '@nestjs/microservices';
import { AuthController } from './auth.controller';
import { AuthProxyService } from './auth.service';
import {
  CORE_AUTH_BACKEND,
  CORE_AUTH_GRPC_CLIENT,
  CoreAuthGrpcBackend,
  DEFAULT_CORE_AUTH_GRPC_URL,
  DEFAULT_SIGNAL_AUTH_GRPC_URL,
  SIGNAL_AUTH_BACKEND,
  SIGNAL_OPAQUE_GRPC_CLIENT,
  SignalOpaqueGrpcBackend,
} from './backends';
import {
  GATEWAY_GRPC_PACKAGES,
  gatewayGrpcClientOptions,
} from '../grpc/grpc-options';

/**
 * DI shell for the thin auth proxy (TKT-070 Phase 3, no domain).
 *
 * Registers the NestJS adapters under the backend seams following the
 * TKT-049 adapter pattern: the controller/service stay untouched if the
 * dial changes — only these providers do. Client options resolve at module
 * init, so an unreachable Signal/Core surfaces as 503
 * `upstream_unavailable` at call time, never as mock success.
 */
@Module({
  imports: [
    ClientsModule.registerAsync([
      {
        name: SIGNAL_OPAQUE_GRPC_CLIENT,
        useFactory: () =>
          gatewayGrpcClientOptions(
            GATEWAY_GRPC_PACKAGES.opaqueAuth,
            ['csprng', 'signal', 'v1', 'opaque.proto'],
            process.env.SIGNAL_GRPC_URL || DEFAULT_SIGNAL_AUTH_GRPC_URL,
          ),
      },
      {
        name: CORE_AUTH_GRPC_CLIENT,
        useFactory: () =>
          gatewayGrpcClientOptions(
            GATEWAY_GRPC_PACKAGES.auth,
            ['csprng', 'auth', 'v1', 'auth.proto'],
            process.env.CORE_GRPC_URL || DEFAULT_CORE_AUTH_GRPC_URL,
          ),
      },
    ]),
  ],
  controllers: [AuthController],
  providers: [
    AuthProxyService,
    { provide: SIGNAL_AUTH_BACKEND, useClass: SignalOpaqueGrpcBackend },
    { provide: CORE_AUTH_BACKEND, useClass: CoreAuthGrpcBackend },
  ],
  exports: [AuthProxyService],
})
export class AuthModule {}
