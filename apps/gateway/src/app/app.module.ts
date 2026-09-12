import { Module } from '@nestjs/common';
import { AppController } from './app.controller';
import { AppService } from './app.service';
import { HealthController } from '../health/health.controller';
import { GrpcModule } from '../grpc/grpc.module';
import { TenantJourneyModule } from '../tenant-journey/tenant-journey.module';
import { AuthModule } from '../auth/auth.module';

@Module({
  imports: [GrpcModule, TenantJourneyModule, AuthModule],
  controllers: [AppController, HealthController],
  providers: [AppService],
})
export class AppModule {}
