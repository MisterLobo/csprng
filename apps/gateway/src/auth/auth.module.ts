import { Module } from '@nestjs/common';
import { AuthController } from './auth.controller';
import { AuthProxyService } from './auth.service';
import {
  CORE_AUTH_BACKEND,
  CoreAuthGrpcBackend,
  SIGNAL_AUTH_BACKEND,
  SignalOpaqueGrpcBackend,
} from './backends';

/**
 * DI shell for the thin auth proxy (TKT-070 Phase 3, no domain).
 *
 * Registers the grpc-js adapters under the backend seams following the
 * TKT-049 adapter pattern: the controller/service stay untouched if the
 * dial changes — only these providers do. Backends dial lazily (grpc-js
 * connects on first call), so an unreachable Signal/Core surfaces as
 * 503 `upstream_unavailable` at call time, never as mock success.
 */
@Module({
  controllers: [AuthController],
  providers: [
    AuthProxyService,
    { provide: SIGNAL_AUTH_BACKEND, useClass: SignalOpaqueGrpcBackend },
    { provide: CORE_AUTH_BACKEND, useClass: CoreAuthGrpcBackend },
  ],
  exports: [AuthProxyService],
})
export class AuthModule {}
