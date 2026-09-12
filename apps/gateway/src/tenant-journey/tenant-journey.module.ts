import { Module } from '@nestjs/common';
import { TenantJourneyController } from './tenant-journey.controller';
import { TenantJourneyService } from './tenant-journey.service';

/**
 * DI shell for the tenant-journey translating layer (no domain, proxy only).
 *
 * No `TENANT_JOURNEY_BACKEND` provider is registered here on purpose: until
 * the core gRPC TenantJourney client lands (TODO TKT-049-step-3, separate
 * proto slice), the service fails forwards with 503 `upstream_unavailable`
 * rather than serving mock success.
 */
@Module({
  controllers: [TenantJourneyController],
  providers: [TenantJourneyService],
  exports: [TenantJourneyService],
})
export class TenantJourneyModule {}
