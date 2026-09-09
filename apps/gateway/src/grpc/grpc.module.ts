import { Module } from '@nestjs/common';
import { SignalProxyService } from './signal-proxy.service';

/** DI shell for the gRPC translating layer (no domain, proxy only). */
@Module({
  providers: [SignalProxyService],
  exports: [SignalProxyService],
})
export class GrpcModule {}
