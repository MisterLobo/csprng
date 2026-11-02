import { Module } from '@nestjs/common';
import { APP_FILTER } from '@nestjs/core';
import { ClientsModule, type ClientGrpc } from '@nestjs/microservices';
import { gatewayGrpcClientOptions } from '../grpc/grpc-options';
import {
  BOOKING_JOURNEY_SERVICE_NAME,
  protobufPackage as bookingPackage,
} from '../proto/csprng/booking/v1/booking';
import { AvailabilityModule } from '../availability/availability.module';
import { BookingController } from './booking.controller';
import { BookingHttpExceptionFilter } from './booking-exception.filter';
import { PaymentWebhookController } from './payment-webhook.controller';
import { WebhookRateLimiter } from './webhook-rate-limiter';
import {
  BOOKING_GRPC_CHANNEL,
  BOOKING_JOURNEY_GRPC_CLIENT,
  type BookingJourneyServiceClient,
} from './booking-grpc-tokens';

/** Default core endpoint (booking is served on core `:50051`). */
export const DEFAULT_BOOKING_GRPC_URL =
  process.env.CORE_GRPC_URL || 'localhost:50051';

/**
 * DI shell for the booking translating layer (TKT-051a, ADR-039 D15/D16).
 *
 * Registers the `BookingJourneyService` client, the thin booking controller
 * (create / read / confirm / reject / cancel) and the tenant-agnostic payment
 * webhook. `AvailabilityModule` supplies the consumer-projected slots client
 * the create path consults. The URL resolves `BOOKING_GRPC_URL` →
 * `CORE_GRPC_URL` → `localhost:50051`.
 */
@Module({
  imports: [
    AvailabilityModule,
    ClientsModule.registerAsync([
      {
        name: BOOKING_GRPC_CHANNEL,
        useFactory: () =>
          gatewayGrpcClientOptions(
            bookingPackage,
            ['csprng', 'booking', 'v1', 'booking.proto'],
            process.env.BOOKING_GRPC_URL || DEFAULT_BOOKING_GRPC_URL,
          ),
      },
    ]),
  ],
  controllers: [BookingController, PaymentWebhookController],
  providers: [
    {
      provide: BOOKING_JOURNEY_GRPC_CLIENT,
      useFactory: (grpc: ClientGrpc) =>
        grpc.getService<BookingJourneyServiceClient>(
          BOOKING_JOURNEY_SERVICE_NAME,
        ),
      inject: [BOOKING_GRPC_CHANNEL],
    },
    WebhookRateLimiter,
    { provide: APP_FILTER, useClass: BookingHttpExceptionFilter },
  ],
})
export class BookingModule {}
