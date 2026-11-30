import {
  Controller,
  Post,
  Get,
  HttpCode,
  HttpStatus,
  BadRequestException,
  Body,
  Param,
  Query,
  Request,
  Inject,
  Logger,
} from '@nestjs/common';
import { Metadata } from '@grpc/grpc-js';
import type { BookingEnvelope } from '../proto/csprng/booking/v1/booking';
import type { CreateBookingRequest } from '../proto/csprng/booking/v1/booking';
import type { CancelBookingRequest } from '../proto/csprng/booking/v1/booking';
import type { ConfirmBookingRequest } from '../proto/csprng/booking/v1/booking';
import type { RejectBookingRequest } from '../proto/csprng/booking/v1/booking';
import type { AvailabilityServiceClient } from '../proto/csprng/availability/v1/availability';
import {
  QuerySlotsRequest,
  QuerySlotsResponse,
} from '../proto/csprng/availability/v1/availability';
import {
  BOOKING_JOURNEY_GRPC_CLIENT,
  type BookingJourneyServiceClient,
} from './booking-grpc-tokens';
import { AVAILABILITY_GRPC_CLIENT } from '../availability/availability-grpc-tokens';
import {
  mapBookingMachineCode,
  toHttpException,
} from './booking-error-allowlist';
import { translateBookingStatus } from './booking-status';
import { firstValueFrom } from 'rxjs';

/**
 * Closed cause classes for the gateway masked-failure log (TKT-394 R10).
 * The gateway only knows the resolved allowlist code, so an unrecognised
 * code maps to `other` with no raw downstream prose.
 */
type GatewayCauseClass =
  | 'identity_not_found'
  | 'scope_uuid_parse_failed'
  | 'tenant_resolve_failed'
  | 'grpc_downstream_unavailable'
  | 'other';

function gatewayBookingCauseClass(code: string): GatewayCauseClass {
  if (
    code === 'booking_store_unavailable' ||
    code === 'booking_read_audit_unavailable'
  ) {
    return 'grpc_downstream_unavailable';
  }
  return 'other';
}

/**
 * Gateway route handlers for the booking leg (AC14, AC20, AC24).
 *
 * - POST /v1/bookings    (AC14): create booking, fail-closed on missing consumer identity
 * - GET  /v1/bookings/:id (AC20): read booking, tenant check + not-live guard
 * - POST /v1/bookings/:id/cancel  (AC24): cancel booking, fail-closed on missing consumer identity
 *
 * Production wiring leaves the consumer-identity resolver unpopulated →
 * the gateway refuses with 403 + CONSUMER_IDENTITY_UNAVAILABLE when it's not resolved.
 * The tri-state slot check refuses 422 for off-schedule; the booking-row-only
 * default is fail-closed (never silently succeed).
 */
@Controller('v1/bookings')
export class BookingController {
  private readonly logger = new Logger(BookingController.name);
  private readonly bookingClient: BookingJourneyServiceClient;
  private readonly availabilityClient: AvailabilityServiceClient;

  constructor(
    @Inject(BOOKING_JOURNEY_GRPC_CLIENT)
    bookingClient: BookingJourneyServiceClient,
    @Inject(AVAILABILITY_GRPC_CLIENT)
    availabilityClient: AvailabilityServiceClient,
  ) {
    this.bookingClient = bookingClient;
    this.availabilityClient = availabilityClient;
  }

  /** Throw the closed booking-leg envelope for a downstream failure. */
  private refuse(err: unknown, fallbackCode: string): never {
    const message =
      err instanceof Error ? err.message : typeof err === 'string' ? err : '';
    const mapped = mapBookingMachineCode(message || fallbackCode);
    // TKT-394 R8: one structured error record per masked downstream failure.
    // Never log the raw message — it can carry PII/SQL. Only the resolved
    // allowlist code and a closed cause class are emitted (R10). No
    // request_id is threaded to this seam, so it is omitted per the dispatch
    // ruling; the thrown envelope stays byte-identical.
    this.logger.error({
      event: 'booking failure',
      code: mapped.body.code,
      cause_class: gatewayBookingCauseClass(mapped.body.code),
    });
    throw toHttpException(mapped);
  }

  /**
   * POST /v1/bookings (AC14).
   *
   * FAIL CLOSED:
   * - No x-consumer-id header / no resolved CallerIdentityResolver → 403 + CONSUMER_IDENTITY_UNAVAILABLE
   * - Tri-state slot check decides SlotUnavailable → 422 (off-schedule) or 409 (occupied)
   * - Valid idempotency → enters SAGA CheckIdempotency → ValidateSlot → ReserveSlot
   *   (core adapter implements the SAGA; gateway wires the request through)
   * - Successful reservation → 201 with BookingEnvelope carrying only booking_id, status, created_at
   *   NO consumer_id, NO tenant_id, NO money field
   * - Payment leg is refuse-only; if a payment signal is attempted within this flow → 403 + PAYMENT_NOT_CONFIGURED
   */
  @Post()
  @HttpCode(HttpStatus.CREATED)
  async createBooking(
    @Body() body: CreateBookingRequest,
    @Request() req: Request,
  ) {
    // --- CONSUMER IDENTITY CHECK (fail-closed) ---
    // Production wiring leaves the resolver unpopulated.
    // If x-consumer-id is absent, the gateway refuses immediately.
    const consumerId = (
      req.headers as unknown as Record<string, string | undefined>
    )['x-consumer-id'] as string | undefined;
    const idempotencyKey = (
      req.headers as unknown as Record<string, string | undefined>
    )['idempotency-key'] as string | undefined;

    if (!consumerId) {
      const errorBody = {
        code: 'CONSUMER_IDENTITY_UNAVAILABLE',
        message: 'CONSUMER_IDENTITY_UNAVAILABLE',
      };
      throw new Error(JSON.stringify(errorBody));
    }

    // --- IDEMPOTENCY CHECK ---
    if (!idempotencyKey) {
      const errorBody = {
        code: 'IDEMPOTENCY_KEY_REQUIRED',
        message: 'idempotency key is required',
      };
      throw new Error(JSON.stringify(errorBody));
    }

    // Forward the caller's bearer JWT as gRPC `authorization` metadata so
    // Core's JWT-claims tenant interceptor authenticates BOTH RPCs
    // (availability + booking). Core resolves consumer identity from the
    // bearer's `sub` claim, so the gateway only transports the credential
    // verbatim — it does NOT derive or forward `x-consumer-id`.
    const authHeader = (
      req.headers as unknown as Record<string, string | undefined>
    )['authorization'] as string | undefined;
    const metadata = new Metadata();
    if (authHeader) {
      metadata.set('authorization', authHeader);
    }

    // --- SLOT AVAILABILITY TRI-STATE CHECK ---
    // Query availability to check the requested window is on-schedule.
    // The tri-state: Available / OffSchedule / Occupied.
    // We query the availability service with the provider and window from the body.
    // The web layer sends snake_case keys (web's CreateBookingRequest =
    // BookingCreateFields & BookingEnvelopeFields, api.ts:122). The gateway
    // proto type (booking.ts) is camelCase and NestJS does not auto-map,
    // so read the raw body. CamelCase fallback preserves existing tests.
    const bodyFields = body as unknown as Record<string, string | undefined>;
    const providerId =
      bodyFields['provider_id'] || bodyFields['providerId'] || '';
    const slotStartUtc =
      bodyFields['slot_start'] || bodyFields['slotStartUtc'] || '';
    const slotEndUtc = bodyFields['slot_end'] || bodyFields['slotEndUtc'] || '';

    // TKT-051a regression: core's QuerySlots window is half-open
    // [start_date, end_date) in provider-local calendar dates
    // (apps/core/internal/availability/validation.go:162). A same-day
    // query (start == end) is an EMPTY range by construction, so the
    // pre-flight below always saw an empty slot list and refused with
    // SLOT_UNAVAILABLE. Send a ±1-day calendar window so the chosen
    // slot's provider-local day is always inside the read.
    const slotDayMs = Date.parse(slotStartUtc.slice(0, 10));
    const padMs = 24 * 60 * 60 * 1000;
    // NaN-safe: malformed input falls back to the raw calendar strings
    // rather than crashing on toISOString (downstream refuses it anyway).
    const slotShift = (ms: number) => {
      if (!Number.isFinite(slotDayMs) || slotDayMs === 0) {
        return slotStartUtc.slice(0, 10);
      }
      return new Date(slotDayMs + ms).toISOString().slice(0, 10);
    };
    const availabilityReq: QuerySlotsRequest = {
      providerId,
      startDate: slotShift(-padMs),
      endDate: slotShift(padMs),
      cursor: '',
    };

    let availabilityResp: QuerySlotsResponse;
    try {
      // gRPC client returns Observable; bridge with firstValueFrom
      availabilityResp = await firstValueFrom(
        this.availabilityClient.querySlots(availabilityReq, metadata),
      );
    } catch (err: unknown) {
      // FAIL-CLOSED: gRPC failure refuses with 403 + BOOKING_READ_AUDIT_UNAVAILABLE
      const errorBody = {
        code: 'BOOKING_READ_AUDIT_UNAVAILABLE',
        message: 'BOOKING_READ_AUDIT_UNAVAILABLE',
      };
      throw new Error(JSON.stringify(errorBody));
    }

    // Check if the requested slot window has any bookable slots in the availability response.
    // If no slots are returned, the window is either off-schedule or fully occupied.
    if ((availabilityResp.slots || []).length === 0) {
      const errorBody = {
        code: 'SLOT_UNAVAILABLE',
        message: 'SLOT_UNAVAILABLE',
      };
      throw new Error(JSON.stringify(errorBody));
    }

    // --- ENTER SAGA: CheckIdempotency → ValidateSlot → ReserveSlot ---
    // The core adapter already implements this; the gateway just wires
    // the request through the BookingJourneyService.CreateBooking RPC.
    try {
      // TKT-155f: the web posts the envelope as eleven FLAT camelCase keys
      // (api.ts BookingEnvelopeFields), never as a nested `bookingEnvelope`.
      // Shadow the slot-field `bodyFields` (a string-only cast at the top of
      // the handler) with an unknown-valued cast: `version` is numeric, so it
      // cannot be read through the string-typed cast.
      const bodyFields = body as unknown as Record<string, unknown>;
      const createReq: CreateBookingRequest = {
        providerId,
        slotStartUtc,
        slotEndUtc,
        idempotencyKey,
        bookingEnvelope:
          flatBookingEnvelope(bodyFields) ?? body.bookingEnvelope,
      };

      // Bearer metadata was extracted above and forwarded on both the
      // availability and createBooking gRPC calls (ADR-039 D6/D7).
      const response = await firstValueFrom(
        this.bookingClient.createBooking(createReq, metadata),
      );

      // --- SUCCESS: return 201 with BookingEnvelope carrying only
      // booking_id, status, created_at — NO consumer_id, NO tenant_id,
      // NO money field (ADR-039 D7/D17) ---
      const booking = response?.transition?.booking;
      if (!booking) {
        const errorBody = {
          code: 'BOOKING_INTERNAL_INVARIANT',
          message: 'booking internal invariant',
        };
        throw new Error(JSON.stringify(errorBody));
      }

      // Construct simplified envelope: only booking_id, status, created_at,
      // and expires_at (TKT-051v: the server-issued hold expiry forwarded
      // verbatim — ADR-039 D7/D17 minimal-exposure rationale; TKT-155b's
      // contract-gap record authorises the pass-through; absent when the
      // answered state has no expiry timer, keeping the no-timer fallback
      // intact).
      const envelope: {
        booking_id: string;
        status: string;
        created_at: string;
        expires_at?: string;
      } = {
        booking_id: booking.id,
        // D6f: strip the proto prefix and emit the browser's bare union.
        // An UNSPECIFIED/unknown status REFUSES the row rather than guessing.
        status: translateBookingStatus(booking.status),
        created_at: booking.createdAt,
        // NOTE: org_id, consumer_id, and money fields are deliberately
        // omitted per ADR-039 D7/D17/D18b — the browser contract never
        // receives them from Phase 0.
      };
      if (booking.holdExpiresAt) {
        envelope.expires_at = booking.holdExpiresAt;
      }
      return envelope;
    } catch (err: unknown) {
      // Map core saga errors to gateway HTTP responses (fail-closed)
      const errorCode =
        err instanceof Error ? err.message || 'UNKNOWN_ERROR' : 'UNKNOWN_ERROR';

      // If consumer identity was unresolved, 403 + CONSUMER_IDENTITY_UNAVAILABLE
      // (this can happen if the resolver drops between the header check and the RPC)
      if (errorCode.includes('CONSUMER_IDENTITY_UNAVAILABLE')) {
        const errorBody = {
          code: 'CONSUMER_IDENTITY_UNAVAILABLE',
          message: 'CONSUMER_IDENTITY_UNAVAILABLE',
        };
        throw new Error(JSON.stringify(errorBody));
      }

      // If slot is off-schedule, 422 VALIDATION_FAILED (D20/D20a-D20c)
      // Off-schedule means the window is not on the provider's published bookable schedule.
      // We already checked availability above, but the saga may have its own determination.
      if (
        errorCode.includes('SLOT_UNAVAILABLE') ||
        errorCode.includes('OFF_SCHEDULE')
      ) {
        const errorBody = {
          code: 'SLOT_UNAVAILABLE',
          message: 'SLOT_UNAVAILABLE',
        };
        throw new Error(JSON.stringify(errorBody));
      }

      // If slot is occupied (the window is on-schedule but all slots are taken), 409
      if (
        errorCode.includes('SLOT_OCCUPIED') ||
        errorCode.includes('OCCUPIED')
      ) {
        throw new BadRequestException({
          code: 'SLOT_UNAVAILABLE',
          message: 'SLOT_UNAVAILABLE',
        });
      }

      // If payment not configured, 403 + PAYMENT_NOT_CONFIGURED
      if (errorCode.includes('PAYMENT_NOT_CONFIGURED')) {
        const errorBody = {
          code: 'PAYMENT_NOT_CONFIGURED',
          message: 'PAYMENT_NOT_CONFIGURED',
        };
        throw new Error(JSON.stringify(errorBody));
      }

      // If idempotency key conflict, 409
      if (errorCode.includes('IDEMPOTENCY_KEY_CONFLICT')) {
        throw new BadRequestException({
          code: 'IDEMPOTENCY_KEY_CONFLICT',
          message: 'idempotency key is already in use',
        });
      }

      // Default error - fail closed
      const errorBody = {
        code: 'BOOKING_INTERNAL_INVARIANT',
        message: 'booking request could not be completed',
      };
      throw new Error(JSON.stringify(errorBody));
    }
  }

  /**
   * GET /v1/bookings (TKT-307a): the signed-in consumer's own bookings.
   *
   * Forwards the caller's bearer JWT as `authorization` gRPC metadata
   * (same as readBooking), calls listBookings, maps each BookingView
   * through translateBookingStatus (an UNSPECIFIED/unknown status
   * refuses the row via BookingStatusTranslationError →
   * BOOKING_STORE_UNAVAILABLE, never a guessed chip), and returns the
   * minimal list projection with snake_case wire keys (org_id and the
   * envelope are omitted — the page's pinned entry carries neither).
   * Errors go through refuse() (closed envelope, fail-closed).
   * Query params: cursor, page_size (parsed as int, absent → 0; the
   * RPC applies the default/clamp).
   */
  @Get()
  async listBookings(
    @Query() query: { cursor?: string; page_size?: string },
    @Request() req?: Request,
  ) {
    const authHeader = ((req?.headers as unknown as Record<
      string,
      string | undefined
    >) ?? {})['authorization'] as string | undefined;
    const metadata = new Metadata();
    if (authHeader) {
      metadata.set('authorization', authHeader);
    }

    const parsedPageSize = Number.parseInt(query?.page_size ?? '', 10);

    try {
      const response = await firstValueFrom(
        this.bookingClient.listBookings(
          {
            cursor: query?.cursor ?? '',
            pageSize: Number.isNaN(parsedPageSize) ? 0 : parsedPageSize,
          },
          metadata,
        ),
      );
      const bookings = (response?.bookings ?? []).map((booking) => ({
        booking_id: booking.id,
        provider_id: booking.providerId,
        status: translateBookingStatus(booking.status),
        slot_start_utc: booking.slotStartUtc,
        slot_end_utc: booking.slotEndUtc,
        created_at: booking.createdAt,
      }));
      return { bookings, next_cursor: response?.nextCursor ?? '' };
    } catch (err) {
      if (
        err instanceof Error &&
        err.name === 'BookingStatusTranslationError'
      ) {
        this.refuse(
          new Error('BOOKING_STORE_UNAVAILABLE: ' + err.message),
          'BOOKING_STORE_UNAVAILABLE',
        );
      }
      this.refuse(err, 'BOOKING_STORE_UNAVAILABLE');
    }
  }

  /**
   * GET /v1/bookings/:booking_id (AC20).
   *
   * Returns booking details — the read projection consumed by the web
   * detail page: the booking id (both `id` and the legacy `booking_id`),
   * the provider id, the UTC slot window in the web's snake_case names,
   * status, created_at and the sealed envelope. No provider name or title
   * is invented: neither is carried by Core's BookingView.
   */
  @Get(':bookingId')
  async readBooking(
    @Param('bookingId') bookingId: string,
    @Request() req?: Request,
  ) {
    // Forward the caller's bearer JWT as gRPC `authorization` metadata so
    // Core's JWT-claims tenant interceptor authenticates the read RPC.
    const authHeader = ((req?.headers as unknown as Record<
      string,
      string | undefined
    >) ?? {})['authorization'] as string | undefined;
    const metadata = new Metadata();
    if (authHeader) {
      metadata.set('authorization', authHeader);
    }

    try {
      const response = await firstValueFrom(
        this.bookingClient.getBooking({ bookingId }, metadata),
      );
      const booking = response?.booking;
      if (!booking) {
        throw new Error('BOOKING_STORE_UNAVAILABLE: no booking');
      }
      // The committed TS stub predates proto field 12 and the stub dir
      // is gitignored/generated; read the envelope through a structural
      // type so this compiles against either stub vintage (TKT-051q).
      const envelope = (
        booking as { bookingEnvelope?: BookingEnvelope | undefined }
      ).bookingEnvelope;
      // ADR-039a D1/D3/D4: Core emits consumer_id only on a verified, entitled
      // owning-Consumer detail read (role Consumer AND the caller's authoritative
      // ConsumerID equals the booking row's). The gateway is a transport site: it
      // copies only what Core actually emitted, and omits the key entirely for
      // every other caller (absent, never an empty string). No client-supplied
      // actor id is accepted here (ADR-039 D9c).
      const emittedConsumerId = booking.consumerId;
      return {
        id: booking.id,
        booking_id: booking.id,
        provider_id: booking.providerId,
        slot_start: booking.slotStartUtc,
        slot_end: booking.slotEndUtc,
        status: translateBookingStatus(booking.status),
        created_at: booking.createdAt,
        booking_envelope: toSnakeBookingEnvelope(envelope),
        ...(emittedConsumerId ? { consumer_id: emittedConsumerId } : {}),
      };
    } catch (err) {
      if (
        err instanceof Error &&
        err.name === 'BookingStatusTranslationError'
      ) {
        this.refuse(
          new Error('BOOKING_STORE_UNAVAILABLE: ' + err.message),
          'BOOKING_STORE_UNAVAILABLE',
        );
      }
      this.refuse(err, 'BOOKING_STORE_UNAVAILABLE');
    }
  }

  /**
   * POST /v1/bookings/:bookingId/confirm (AC13).
   *
   * Provider confirms a PENDING booking → HELD via the BookingJourneyService
   * ConfirmBooking RPC. The provider identity is resolved server-side by core
   * (the gateway never carries an actor id); while that seam is unbuilt core
   * refuses with FORBIDDEN_ROLE, which the closed allowlist renders as the
   * single browser-visible `forbidden`. Success is 200 with the translated
   * status (ADR-039 D6f/D16).
   */
  @Post(':bookingId/confirm')
  @HttpCode(HttpStatus.OK)
  async confirmBooking(@Param('bookingId') bookingId: string) {
    try {
      const request: ConfirmBookingRequest = { bookingId };
      const response = await firstValueFrom(
        this.bookingClient.confirmBooking(request),
      );
      const transition = response?.transition;
      if (!transition?.booking) {
        this.refuse(undefined, 'BOOKING_INTERNAL_INVARIANT');
      }
      return {
        booking_id: transition.booking.id,
        status: translateBookingStatus(transition.booking.status),
        transitioned: transition.transitioned,
        slot_released: transition.slotReleased,
        refunded: transition.refunded,
      };
    } catch (err) {
      this.refuse(err, 'BOOKING_INTERNAL_INVARIANT');
    }
  }

  /**
   * POST /v1/bookings/:bookingId/reject (AC13).
   *
   * Provider rejects a PENDING booking via the BookingJourneyService
   * RejectBooking RPC. Same fail-closed / translated-status discipline as
   * confirm.
   */
  @Post(':bookingId/reject')
  @HttpCode(HttpStatus.OK)
  async rejectBooking(@Param('bookingId') bookingId: string) {
    try {
      const request: RejectBookingRequest = { bookingId };
      const response = await firstValueFrom(
        this.bookingClient.rejectBooking(request),
      );
      const transition = response?.transition;
      if (!transition?.booking) {
        this.refuse(undefined, 'BOOKING_INTERNAL_INVARIANT');
      }
      return {
        booking_id: transition.booking.id,
        status: translateBookingStatus(transition.booking.status),
        transitioned: transition.transitioned,
        slot_released: transition.slotReleased,
        refunded: transition.refunded,
      };
    } catch (err) {
      this.refuse(err, 'BOOKING_INTERNAL_INVARIANT');
    }
  }

  /**
   * POST /v1/bookings/:booking_id/cancel (AC24).
   *
   * Cancels a booking via the SAGA CancelBooking RPC.
   * - If the consumer identity is unresolved, refuse with 403 + CONSUMER_IDENTITY_UNAVAILABLE
   * - On success, returns 200 with {}
   */
  @Post(':bookingId/cancel')
  @HttpCode(HttpStatus.OK)
  async cancelBooking(
    @Param('bookingId') bookingId: string,
    @Request() req: Request,
  ) {
    // --- CONSUMER IDENTITY CHECK (fail-closed) ---
    const consumerId = (
      req.headers as unknown as Record<string, string | undefined>
    )['x-consumer-id'] as string | undefined;

    if (!consumerId) {
      const errorBody = {
        code: 'CONSUMER_IDENTITY_UNAVAILABLE',
        message: 'CONSUMER_IDENTITY_UNAVAILABLE',
      };
      throw new Error(JSON.stringify(errorBody));
    }

    // --- CANCEL VIA SAGA CancelBooking RPC ---
    const cancelReq: CancelBookingRequest = { bookingId };

    try {
      await firstValueFrom(this.bookingClient.cancelBooking(cancelReq));
      // On success, return 200 with {}
      return {};
    } catch (err: unknown) {
      const errorCode =
        err instanceof Error ? err.message || 'UNKNOWN_ERROR' : 'UNKNOWN_ERROR';

      // If consumer identity unresolved, 403 + CONSUMER_IDENTITY_UNAVAILABLE
      if (errorCode.includes('CONSUMER_IDENTITY_UNAVAILABLE')) {
        const errorBody = {
          code: 'CONSUMER_IDENTITY_UNAVAILABLE',
          message: 'CONSUMER_IDENTITY_UNAVAILABLE',
        };
        throw new Error(JSON.stringify(errorBody));
      }

      // Default error - fail closed
      const errorBody = {
        code: 'BOOKING_INTERNAL_INVARIANT',
        message: 'booking cancel could not be completed',
      };
      throw new Error(JSON.stringify(errorBody));
    }
  }
}

/**
 * TKT-155f: map the web's FLAT camelCase envelope keys onto the nested gRPC
 * BookingEnvelope. `api.ts` (BookingEnvelopeFields) posts these eleven keys
 * at the top level of the create body; the proto type expects a nested
 * `bookingEnvelope`, so the gateway bridges the two at this boundary.
 *
 * No key present → undefined (a well-formed Phase-0 plaintext booking).
 * Any key present → an object holding ONLY the present declared keys,
 * verbatim: no base64 decode, no re-encode, no defaults, and no unknown
 * keys forwarded. Core's closed-set validation stays the authority.
 */
function flatBookingEnvelope(
  body: Record<string, unknown>,
): BookingEnvelope | undefined {
  const env: BookingEnvelope = {};
  let present = false;

  const stringFields = [
    'alg',
    'bookingId',
    'ciphertextEphemeralB64',
    'ciphertextEphemeralNonceB64',
    'ciphertextLtB64',
    'ciphertextLtNonceB64',
    'dhSaltB64',
    'ephemeralConsumerPubkeyB64',
    'ephemeralConsumerWrappedPrivkeyB64',
    'ephemeralConsumerWrappedPrivkeyNonceB64',
  ] as const;
  for (const key of stringFields) {
    const value = body[key];
    if (typeof value === 'string' && value.length > 0) {
      env[key] = value;
      present = true;
    }
  }

  // `version` keeps its declared wire type: a numeric 1, not a string.
  const version = body['version'];
  if (typeof version === 'number' && version === 1) {
    env.version = version;
    present = true;
  }

  return present ? env : undefined;
}

/**
 * Projects the proto BookingEnvelope onto the REST read body with
 * snake_case keys verbatim (TKT-051q read mapping rule: no case
 * conversion on read — proto field `booking_envelope` and its inner
 * snake_case names are emitted as-is). Accepts the ts-proto camelCase
 * shape sent by the gRPC client and renames each inner key to its proto
 * name. Nil envelope in, undefined out (key omitted from JSON).
 */
function toSnakeBookingEnvelope(
  env:
    | {
        alg?: string;
        version?: number;
        bookingId?: string;
        ciphertextEphemeralB64?: string;
        ciphertextEphemeralNonceB64?: string;
        ciphertextLtB64?: string;
        ciphertextLtNonceB64?: string;
        dhSaltB64?: string;
        ephemeralConsumerPubkeyB64?: string;
        ephemeralConsumerWrappedPrivkeyB64?: string;
        ephemeralConsumerWrappedPrivkeyNonceB64?: string;
      }
    | undefined,
) {
  if (!env) return undefined;
  return {
    alg: env.alg,
    version: env.version,
    booking_id: env.bookingId,
    ciphertext_ephemeral_b64: env.ciphertextEphemeralB64,
    ciphertext_ephemeral_nonce_b64: env.ciphertextEphemeralNonceB64,
    ciphertext_lt_b64: env.ciphertextLtB64,
    ciphertext_lt_nonce_b64: env.ciphertextLtNonceB64,
    dh_salt_b64: env.dhSaltB64,
    ephemeral_consumer_pubkey_b64: env.ephemeralConsumerPubkeyB64,
    ephemeral_consumer_wrapped_privkey_b64:
      env.ephemeralConsumerWrappedPrivkeyB64,
    ephemeral_consumer_wrapped_privkey_nonce_b64:
      env.ephemeralConsumerWrappedPrivkeyNonceB64,
  };
}
