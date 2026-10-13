import { Module } from '@nestjs/common';
import { AppController } from './app.controller';
import { AppService } from './app.service';
import { HealthController } from '../health/health.controller';
import { GrpcModule } from '../grpc/grpc.module';
import { TenantJourneyModule } from '../tenant-journey/tenant-journey.module';
import { AuthModule } from '../auth/auth.module';
import { AuditModule } from '../audit/audit.module';
import { DiscoveryModule } from '../discovery/discovery.module';

@Module({
  imports: [
    GrpcModule,
    TenantJourneyModule,
    AuthModule,
    AuditModule,
    DiscoveryModule,
  ],
  controllers: [AppController, HealthController],
  providers: [AppService],
})
export class AppModule {}
