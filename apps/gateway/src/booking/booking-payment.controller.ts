import {
  Body,
  Controller,
  HttpException,
  HttpStatus,
  Inject,
  NotFoundException,
  Param,
  Post,
  Request,
} from '@nestjs/common';
import { Metadata } from '@grpc/grpc-js';
import { firstValueFrom } from 'rxjs';
import {
  CONSUMER_PAYMENT_GRPC_CLIENT,
  type ConsumerPaymentServiceClient,
} from './booking-payment-grpc-tokens';
import {
  BOOKING_JOURNEY_GRPC_CLIENT,
  type BookingJourneyServiceClient,
} from './booking-grpc-tokens';

/**
 * C-side payment forwarding (TKT-307c). Two routes under the bookings family:
 *
 *   POST /v1/bookings/:bookingId/payment/setup-intent
 *   POST /v1/bookings/:bookingId/payment/save-method
 *
 * Both forward to Core's ConsumerPaymentService — CreatePaymentSetupIntent
 * and SavePaymentMethod. The consumer id and tenant are NEVER read from the
 * request: Core derives them from the validated bearer `sub` and tenant
 * claim. This controller transports the caller's bearer verbatim as gRPC
 * `authorization` metadata (the pattern in booking.controller.ts) and
 * ignores any client-supplied `x-consumer-id`.
 *
 * ADR-008: Stripe-only. Card data stays in Stripe iframes; only a mask-only
 * pm_ ref and a client secret cross this boundary. Neither is logged.
 */

type HeaderBag = Record<string, string | string[] | undefined>;

function header(
  req: { headers?: HeaderBag },
  name: string,
): string | undefined {
  const raw = req.headers?.[name.toLowerCase()];
  return Array.isArray(raw) ? raw[0] : raw;
}

/** One generic downstream envelope — no token echo, no provider prose. */
function paymentUnavailable(): never {
  throw new HttpException(
    {
      code: 'payment_unavailable',
      message: 'Payment is not available for this booking',
    },
    HttpStatus.FORBIDDEN,
  );
}

/**
 * TKT-156g: the simulation affordance is an explicit opt-in and refuses every
 * production-shaped environment. Anything other than the literal dev token,
 * or any production env marker, fails closed before a row is touched.
 */
function simulatePaymentEnabled(): boolean {
  if (process.env['CSPRNG_BOOKING_PAYMENT_NOOP'] !== '1') return false;
  for (const key of ['APP_ENV', 'CSPRNG_ENV', 'ENV']) {
    const value = (process.env[key] ?? '').trim().toLowerCase();
    if (value === 'prod' || value === 'production') return false;
  }
  return true;
}

@Controller('v1/bookings')
export class BookingPaymentController {
  private readonly client: ConsumerPaymentServiceClient;
  private readonly bookingClient: BookingJourneyServiceClient | undefined;

  constructor(
    @Inject(CONSUMER_PAYMENT_GRPC_CLIENT) client: ConsumerPaymentServiceClient,
    @Inject(BOOKING_JOURNEY_GRPC_CLIENT)
    bookingClient?: BookingJourneyServiceClient,
  ) {
    this.client = client;
    this.bookingClient = bookingClient;
  }

  /** Forward the caller's bearer verbatim; never derive or stamp an identity. */
  private metadata(req: { headers?: HeaderBag }): Metadata {
    const md = new Metadata();
    const bearer = header(req, 'authorization');
    if (bearer) {
      md.set('authorization', bearer);
    }
    return md;
  }

  /** POST /v1/bookings/:bookingId/payment/setup-intent */
  @Post(':bookingId/payment/setup-intent')
  async setupIntent(
    @Param('bookingId') bookingId: string,
    @Request() req: { headers?: HeaderBag },
  ) {
    const idempotencyKey = header(req, 'idempotency-key');
    if (!bookingId || !idempotencyKey) {
      throw new HttpException(
        { code: 'invalid_payment_request', message: 'invalid payment request' },
        HttpStatus.BAD_REQUEST,
      );
    }
    try {
      // CreatePaymentSetupIntent is the Core RPC behind this route.
      return await firstValueFrom(
        this.client.createPaymentSetupIntent(
          {
            bookingId,
            idempotencyKey,
          },
          this.metadata(req),
        ),
      );
    } catch {
      return paymentUnavailable();
    }
  }

  /** POST /v1/bookings/:bookingId/payment/save-method */
  @Post(':bookingId/payment/save-method')
  async saveMethod(
    @Param('bookingId') bookingId: string,
    @Body() body: Record<string, unknown>,
    @Request() req: { headers?: HeaderBag },
  ) {
    const idempotencyKey = header(req, 'idempotency-key');
    // Canonical key is `payment_method_id` (what the real web adapter sends at
    // apps/web/src/lib/booking/checkout.ts:274, and Stripe/FA-lane naming).
    // The two legacy keys stay accepted so no existing client breaks: the
    // cross-boundary contract spec pins every accepted shape (TKT-307c reopen).
    const rawRef =
      body?.['payment_method_id'] ??
      body?.['payment_method_ref'] ??
      body?.['paymentMethodRef'];
    const paymentMethodRef = typeof rawRef === 'string' ? rawRef : '';
    if (!bookingId || !idempotencyKey || !paymentMethodRef) {
      throw new HttpException(
        { code: 'invalid_payment_request', message: 'invalid payment request' },
        HttpStatus.BAD_REQUEST,
      );
    }
    try {
      // SavePaymentMethod is the Core RPC behind this route. A mask-only
      // pm_ ref is asserted again in Core before the Stripe port is called.
      await firstValueFrom(
        this.client.savePaymentMethod(
          {
            bookingId,
            paymentMethodRef,
            idempotencyKey,
          },
          this.metadata(req),
        ),
      );
      return { saved: true };
    } catch {
      return paymentUnavailable();
    }
  }

  /**
   * Dev-only: POST /v1/bookings/:bookingId/payment/simulate.
   * Returns 404 unless the explicit dev flag is on and no production-shaped
   * env marker is present. Core receives only the path id and the caller's
   * verbatim bearer — nothing else crosses this boundary.
   */
  @Post(':bookingId/payment/simulate')
  async simulatePayment(
    @Param('bookingId') bookingId: string,
    @Request() req: { headers?: HeaderBag },
  ) {
    if (!simulatePaymentEnabled() || !this.bookingClient) {
      throw new NotFoundException();
    }
    try {
      return await firstValueFrom(
        this.bookingClient.simulateBookingPayment(
          { bookingId },
          this.metadata(req),
        ),
      );
    } catch {
      return paymentUnavailable();
    }
  }
}
