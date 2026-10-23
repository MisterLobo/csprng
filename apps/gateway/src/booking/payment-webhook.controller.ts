import {
  Controller,
  HttpCode,
  HttpStatus,
  Inject,
  Post,
  Request,
  type RawBodyRequest,
} from '@nestjs/common';
import { Metadata } from '@grpc/grpc-js';
import type { Request as ExpressRequest } from 'express';
import {
  BOOKING_JOURNEY_GRPC_CLIENT,
  type BookingJourneyServiceClient,
} from './booking-grpc-tokens';
import {
  collapsePaymentFailure,
  toHttpException,
} from './booking-error-allowlist';
import { translateBookingStatus } from './booking-status';
import { firstValueFrom } from 'rxjs';
import { WebhookRateLimiter } from './webhook-rate-limiter';

/**
 * Payment webhook route (TKT-051a AC20, ADR-039 D16/D16b/D16c/D16d/D10b).
 *
 * TENANT-AGNOSTIC PATH: `/api/v1/webhooks/payment` carries no tenant segment
 * (a URL is logged and cached, so a path tenant would be an unauthenticated
 * tenant assertion). The tenant travels as the `x-payment-tenant` routing
 * hint, parsed as the opaque tid (a UUID) and refused BEFORE any lookup if it
 * is malformed.
 *
 * RAW BODY: the signature covers the exact bytes, so the body is captured
 * byte-for-byte (`rawBody: true` at bootstrap) and forwarded UNPARSED. The
 * size bound is enforced on the raw bytes BEFORE any parsing.
 *
 * ONE REFUSAL: every attacker-reachable failure — malformed hint, resolver
 * miss, unconfigured verifier, bad signature, oversized body, rate-limited,
 * limiter error — collapses to the same 403. The timestamp refusal stays
 * distinct because it is reachable only after a valid signature.
 *
 * ONE TENANT SOURCE: the downstream hop forwards ONLY `x-payment-tenant`.
 * It never forwards the host-derived `x-tenant-id`, a client
 * `authorization`, or a client `x-tenant-id`.
 */

export const PAYMENT_TENANT_HEADER = 'x-payment-tenant';
export const PAYMENT_SIGNATURE_HEADER = 'x-payment-signature';

/** Raw-body bound, enforced before any parse (ADR-039 D10d/D16c). */
export const MAX_PAYMENT_WEBHOOK_BYTES = 64 * 1024;

/** The opaque tenant id (tenants.id) is a UUID. */
const OPAQUE_TID_RE =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/**
 * Parse the `x-payment-tenant` hint as the opaque tid. A non-UUID is refused
 * fail-closed BEFORE any lookup, so an arbitrary string never reaches a
 * secret resolver (D10b(b)).
 */
export function parsePaymentTenantHint(
  raw: string | string[] | undefined | null,
): string | undefined {
  const value = Array.isArray(raw) ? raw[0] : raw;
  if (typeof value !== 'string') return undefined;
  const candidate = value.trim();
  return OPAQUE_TID_RE.test(candidate) ? candidate : undefined;
}

function headerValue(
  raw: string | string[] | undefined | null,
): string | undefined {
  const value = Array.isArray(raw) ? raw[0] : raw;
  if (typeof value !== 'string') return undefined;
  const trimmed = value.trim();
  return trimmed.length > 0 ? trimmed : undefined;
}

function sourceAddress(req: ExpressRequest): string {
  return req.ip ?? req.socket?.remoteAddress ?? 'unknown';
}

function rawBodyOf(req: RawBodyRequest<ExpressRequest>): Buffer | undefined {
  if (Buffer.isBuffer(req.rawBody)) return req.rawBody;
  // A raw-body middleware may present the Buffer on `body`; accept it as the
  // same unparsed bytes, never a parsed object.
  if (Buffer.isBuffer(req.body)) return req.body;
  return undefined;
}

/** The single internal refusal; the catch maps it to the collapsed body. */
function refuse(): never {
  throw new Error('payment signal signature is not valid');
}

@Controller('v1/webhooks/payment')
export class PaymentWebhookController {
  constructor(
    @Inject(BOOKING_JOURNEY_GRPC_CLIENT)
    private readonly bookingClient: BookingJourneyServiceClient,
    private readonly limiter: WebhookRateLimiter,
  ) {}

  @Post()
  @HttpCode(HttpStatus.OK)
  async handlePaymentWebhook(@Request() req: RawBodyRequest<ExpressRequest>) {
    try {
      // 1. Rate limit by source address; the limiter itself is fail-closed.
      const decision = this.limiter.consume(sourceAddress(req));
      if (!decision.allowed) refuse();

      // 2. Parse the tenant hint as the opaque tid — before any lookup.
      const tenant = parsePaymentTenantHint(req.headers[PAYMENT_TENANT_HEADER]);
      if (!tenant) refuse();

      // 3. Capture the exact signed bytes; bound them before any parsing.
      const raw = rawBodyOf(req);
      if (!raw || raw.length === 0 || raw.length > MAX_PAYMENT_WEBHOOK_BYTES) {
        refuse();
      }

      const signature = headerValue(req.headers[PAYMENT_SIGNATURE_HEADER]);
      if (!signature) refuse();

      // 4. Forward ONLY `x-payment-tenant` (D16d). The host-derived
      //    `x-tenant-id`, client `authorization` and client `x-tenant-id`
      //    never ride this hop.
      const metadata = new Metadata();
      metadata.set(PAYMENT_TENANT_HEADER, tenant);

      const response = await firstValueFrom(
        this.bookingClient.applyPaymentSignal(
          { rawBody: raw, signature },
          metadata,
        ),
      );

      const booking = response?.booking;
      return {
        booking_id: booking?.id,
        status: booking ? translateBookingStatus(booking.status) : undefined,
        applied: response?.applied,
        duplicate: response?.duplicate,
      };
    } catch (err) {
      // The FOUR attacker-reachable causes are indistinguishable; the
      // timestamp refusal keeps its own code (D10b(d)).
      throw toHttpException(collapsePaymentFailure(err));
    }
  }
}
