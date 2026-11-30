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
import { BookingPaymentController } from './booking-payment.controller';
import { BookingHttpExceptionFilter } from './booking-exception.filter';
import {
  BOOKING_GRPC_CHANNEL,
  BOOKING_JOURNEY_GRPC_CLIENT,
  type BookingJourneyServiceClient,
} from './booking-grpc-tokens';
import {
  CONSUMER_PAYMENT_GRPC_CHANNEL,
  CONSUMER_PAYMENT_GRPC_CLIENT,
  CONSUMER_PAYMENT_PACKAGE,
  CONSUMER_PAYMENT_SERVICE_NAME,
  type ConsumerPaymentServiceClient,
} from './booking-payment-grpc-tokens';

/** Default core endpoint (booking is served on core `:50051`). */
export const DEFAULT_BOOKING_GRPC_URL =
  process.env.CORE_GRPC_URL || 'localhost:50051';

/**
 * TKT-307c: the additive consumer-payment contract is runtime-local to this
 * app until backend-lead upserts it into the shared `proto/` module. The
 * leading `..` climbs out of the shared proto root into this app's own
 * `src/booking` tree; gatewayGrpcClientOptions resolves it to the same absolute
 * file in dev (src/grpc) and compiled (dist/grpc) layouts.
 */
const CONSUMER_PAYMENT_PROTO_REL = [
  '..',
  'apps',
  'gateway',
  'src',
  'booking',
  'consumer-payment.proto',
];

/**
 * DI shell for the booking translating layer (TKT-051a, ADR-039 D15/D16).
 *
 * Registers the `BookingJourneyService` client and the thin booking controller
 * (create / read / confirm / reject / cancel). The Stripe webhook ingress is
 * the integrations lane's (TKT-316i, `/api/v1/webhooks/stripe/<whp_uuid>`),
 * not this module's — the tenant-agnostic payment webhook stub was retired
 * under TKT-354 (user ruling 2026-11-12). `AvailabilityModule` supplies the
 * consumer-projected slots client the create path consults. The URL resolves
 * `BOOKING_GRPC_URL` → `CORE_GRPC_URL` → `localhost:50051`.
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
      {
        name: CONSUMER_PAYMENT_GRPC_CHANNEL,
        useFactory: () =>
          gatewayGrpcClientOptions(
            CONSUMER_PAYMENT_PACKAGE,
            CONSUMER_PAYMENT_PROTO_REL,
            process.env.BOOKING_GRPC_URL || DEFAULT_BOOKING_GRPC_URL,
          ),
      },
    ]),
  ],
  controllers: [BookingController, BookingPaymentController],
  providers: [
    {
      provide: BOOKING_JOURNEY_GRPC_CLIENT,
      useFactory: (grpc: ClientGrpc) =>
        grpc.getService<BookingJourneyServiceClient>(
          BOOKING_JOURNEY_SERVICE_NAME,
        ),
      inject: [BOOKING_GRPC_CHANNEL],
    },
    {
      provide: CONSUMER_PAYMENT_GRPC_CLIENT,
      useFactory: (grpc: ClientGrpc) =>
        grpc.getService<ConsumerPaymentServiceClient>(
          CONSUMER_PAYMENT_SERVICE_NAME,
        ),
      inject: [CONSUMER_PAYMENT_GRPC_CHANNEL],
    },
    { provide: APP_FILTER, useClass: BookingHttpExceptionFilter },
  ],
})
export class BookingModule {}
