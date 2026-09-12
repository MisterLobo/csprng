import { Module } from '@nestjs/common';
import { AppController } from './app.controller';
import { AppService } from './app.service';
import { HealthController } from '../health/health.controller';
import { GrpcModule } from '../grpc/grpc.module';
import { TenantJourneyModule } from '../tenant-journey/tenant-journey.module';

@Module({
  imports: [GrpcModule, TenantJourneyModule],
  controllers: [AppController, HealthController],
  providers: [AppService],
})
export class AppModule {}
