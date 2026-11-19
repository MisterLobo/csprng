import {
  MiddlewareConsumer,
  Module,
  NestModule,
  RequestMethod,
} from '@nestjs/common';
import { AppController } from './app.controller';
import { AppService } from './app.service';
import { HealthController } from '../health/health.controller';
import { GrpcModule } from '../grpc/grpc.module';
import { TenantJourneyModule } from '../tenant-journey/tenant-journey.module';
import { AvailabilityModule } from '../availability/availability.module';
import { BookingModule } from '../booking/booking.module';
import { StripeWebhookModule } from '../webhooks/stripe-webhook.module';
import { AuthModule } from '../auth/auth.module';
import { AuditModule } from '../audit/audit.module';
import { DiscoveryModule } from '../discovery/discovery.module';
import { ProvisionalModule } from '../provisional/provisional.module';
import { ProviderModule } from '../provider/provider.module';
import { ProviderJourneyModule } from '../provider-journey/provider-journey.module';
import {
  ORACLE_DEPRECATION_ROUTE,
  OracleDeprecationMiddleware,
} from '../oracle-deprecation/oracle-deprecation.middleware';

@Module({
  imports: [
    GrpcModule,
    TenantJourneyModule,
    AvailabilityModule,
    BookingModule,
    StripeWebhookModule,
    AuthModule,
    AuditModule,
    DiscoveryModule,
    ProvisionalModule,
    ProviderModule,
    ProviderJourneyModule,
  ],
  controllers: [AppController, HealthController],
  providers: [AppService],
})
export class AppModule implements NestModule {
  /**
   * The oracle's lifecycle responder (TKT-277i).
   *
   * Registered for every request under the gateway's global prefix; the
   * responder itself decides which requests are oracle requests, warns on
   * them, and — once `CSPRNG_ORACLE_RETIRED` is switched ON — answers them
   * with 410 instead of serving them. The registration is deliberately broad
   * so it keeps working when the oracle's own route table changes, or when
   * the oracle is eventually deleted.
   */
  configure(consumer: MiddlewareConsumer): void {
    consumer.apply(OracleDeprecationMiddleware).forRoutes({
      path: ORACLE_DEPRECATION_ROUTE,
      method: RequestMethod.ALL,
    });
  }
}
