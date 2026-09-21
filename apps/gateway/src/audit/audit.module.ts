import { Module } from '@nestjs/common';
import { ClientsModule } from '@nestjs/microservices';
import { AuditController } from './audit.controller';
import { AuditProxyService } from './audit.service';
import {
  AUDIT_GRPC_CLIENT,
  DEFAULT_AUDIT_GRPC_URL,
  AuditGrpcBackend,
} from './backends';
import { AUDIT_BACKEND } from './audit.service';
import {
  GATEWAY_GRPC_PACKAGES,
  gatewayGrpcClientOptions,
} from '../grpc/grpc-options';

/**
 * DI shell for the thin audit proxy (TKT-126 Phase 3, no domain).
 *
 * Registers the NestJS adapter under the backend seam following the
 * TKT-049 adapter pattern: the controller/service stay untouched if the
 * dial changes — only these providers do. Client options resolve at module
 * init, so an unreachable Core surfaces as 503 `upstream_unavailable` at
 * call time, never as mock success.
 */
@Module({
  imports: [
    ClientsModule.registerAsync([
      {
        name: AUDIT_GRPC_CLIENT,
        useFactory: () =>
          gatewayGrpcClientOptions(
            GATEWAY_GRPC_PACKAGES.audit,
            ['csprng', 'audit', 'v1', 'audit.proto'],
            process.env.AUDIT_GRPC_URL ||
              process.env.CORE_GRPC_URL ||
              DEFAULT_AUDIT_GRPC_URL,
          ),
      },
    ]),
  ],
  controllers: [AuditController],
  providers: [
    AuditProxyService,
    { provide: AUDIT_BACKEND, useClass: AuditGrpcBackend },
  ],
  exports: [AuditProxyService],
})
export class AuditModule {}
