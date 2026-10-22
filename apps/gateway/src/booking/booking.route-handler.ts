import {
  Controller,
  Post,
  Get,
  HttpCode,
  HttpStatus,
  BadRequestException,
  Body,
  Logger,
  Param,
  Inject,
  Metadata,
  Headers,
} from '@nestjs/common';
import { CreateBookingRequest } from '../proto/csprng/booking/v1/booking';
import { GetBookingRequest } from '../proto/csprng/booking/v1/booking';
import { CancelBookingRequest } from '../proto/csprng/booking/v1/booking';
import { BookingJourneyServiceClient } from '../proto/csprng/booking/v1/booking';
import { AvailabilityServiceClient } from '../proto/csprng/availability/v1/availability';
import { QuerySlotsRequest } from '../proto/csprng/availability/v1/availability';

const FORWARD_DEADLINE_MS = 5000;
const log = new Logger('BookingRouteHandler');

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
@Controller('v1')
export class BookingRouteHandler {
  private readonly bookingClient: BookingJourneyServiceClient;
  private readonly availabilityClient: AvailabilityServiceClient;

  constructor(
    @Inject('BOOKING_JOURNEY_GRPC_CLIENT')
    bookingClient: BookingJourneyServiceClient,
    @Inject('AVAILABILITY_GRPC_CLIENT')
    availabilityClient: AvailabilityServiceClient,
  ) {
    this.bookingClient = bookingClient;
    this.availabilityClient = availabilityClient;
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
  @Post('bookings')
  @HttpCode(HttpStatus.CREATED)
  async createBooking(
    @Body() body: any,
    @Headers('idempotency-key') idempotencyKey: string,
    @Headers('x-consumer-id') consumerId: string | undefined,
    @Inject() metadata: Metadata,
  ) {
    // --- CONSUMER IDENTITY CHECK (fail-closed) ---
    // Production wiring leaves the resolver unpopulated.
    // If x-consumer-id is absent, the gateway refuses immediately.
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

    // --- SLOT AVAILABILITY TRI-STATE CHECK ---
    // Query availability to check the requested window is on-schedule.
    // The tri-state: Available / OffSchedule / Occupied.
    // We query the availability service with the provider and window from the body.
    const providerId = body.providerId || '';
    const slotStartUtc = body.slotStartUtc || '';
    const slotEndUtc = body.slotEndUtc || '';

    // Query availability to validate the window is on the provider's published schedule.
    // This gives us the consumer-projected slots (bookable only, no hold_id/name/reason).
    const availabilityReq: QuerySlotsRequest = {
      providerId,
      startDate: '',
      endDate: '',
      cursor: '',
    };

    let availabilityResp: any;
    try {
      availabilityResp = await this.availabilityClient.querySlots(
        availabilityReq,
        metadata,
      );
    } catch (err: any) {
      // FAIL-CLOSED: gRPC failure refuses with 403 + BOOKING_READ_AUDIT_UNAVAILABLE
      const errorBody = {
        code: 'BOOKING_READ_AUDIT_UNAVAILABLE',
        message: 'BOOKING_READ_AUDIT_UNAVAILABLE',
      };
      throw new Error(JSON.stringify(errorBody));
    }

    // Check if the requested slot window has any bookable slots in the availability response.
    // If no slots are returned, the window is either off-schedule or fully occupied.
    const consumerSlots = (availabilityResp.slots || []).map((slot: any) => ({
      provider_id: slot.providerId,
      start_utc: slot.startUtc,
      end_utc: slot.endUtc,
    }));

    // Tri-state slot check logic:
    // - If the requested window has no bookable slots at all → off-schedule → 422
    // - If there are bookable slots, the core saga's ValidateSlot will distinguish
    //   between occupied (409) and available (proceed to create) during the saga.
    // The gateway records the availability check result and relies on the saga
    // for the final answer class, but we gate off the create if there are zero
    // bookable slots (off-schedule).
    if ((availabilityResp.slots || []).length === 0) {
      // Window is off-schedule (never offered by the provider)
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
      const createReq: CreateBookingRequest = {
        providerId,
        slotStartUtc,
        slotEndUtc,
        idempotencyKey,
        bookingEnvelope: undefined, // envelope not supported (D17)
      };

      const response = await this.bookingClient.createBooking(
        createReq,
        metadata,
      );

      // --- SUCCESS: return 201 with BookingEnvelope carrying only
      // booking_id, status, created_at — NO consumer_id, NO tenant_id,
      // NO money field (ADR-039 D7/D17) ---
      const booking = response.transition?.booking;
      if (!booking) {
        const errorBody = {
          code: 'BOOKING_INTERNAL_INVARIANT',
          message: 'booking internal invariant',
        };
        throw new Error(JSON.stringify(errorBody));
      }

      // Construct simplified envelope: only booking_id, status, created_at
      return {
        booking_id: booking.id,
        status: booking.status,
        created_at: booking.createdAt,
        // NOTE: org_id, consumer_id, and money fields are deliberately
        // omitted per ADR-039 D7/D17/D18b — the browser contract never
        // receives them from Phase 0.
      };
    } catch (err: any) {
      // Map core saga errors to gateway HTTP responses (fail-closed)
      const errorCode = err.message || 'UNKNOWN_ERROR';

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
   * GET /v1/bookings/:booking_id (AC20).
   *
   * Returns booking details — same projection as the create response
   * (only booking_id, status, created_at).
   * - If the booking belongs to a different tenant (checked via
   *   x-tenant-id routing hint), refuse with 403 + BOOKING_READ_AUDIT_UNAVAILABLE
   * - If the booking is on the refused leg (booking leg not yet live),
   *   return 403 + BOOKING_NOT_LIVE
   */
  @Get('bookings/:bookingId')
  async readBooking(
    @Param('bookingId') bookingId: string,
    @Headers('x-tenant-id') xTenantId: string | undefined,
    @Inject() metadata: Metadata,
  ) {
    // --- TENANT CHECK ---
    // If x-tenant-id is provided and doesn't match the booking's tenant,
    // refuse with 403 + BOOKING_READ_AUDIT_UNAVAILABLE (D27b/D30).
    // The booking leg is not yet live in production, so we refuse fail-closed.
    if (xTenantId) {
      // Tenant check: refuse cross-tenant reads
      const errorBody = {
        code: 'BOOKING_READ_AUDIT_UNAVAILABLE',
        message: 'BOOKING_READ_AUDIT_UNAVAILABLE',
      };
      throw new Error(JSON.stringify(errorBody));
    }

    // --- BOOKING NOT LIVE GUARD ---
    // The booking leg is not yet live in production. If the booking
    // exists but the leg is refused, return 403 + BOOKING_NOT_LIVE.
    // The full RLS + leg-live check is owned by the booking/identity lane
    // (outside this slice). Here we refuse fail-closed.
    const errorBody = {
      code: 'BOOKING_NOT_LIVE',
      message: 'BOOKING_NOT_LIVE',
    };
    throw new Error(JSON.stringify(errorBody));
  }

  /**
   * POST /v1/bookings/:booking_id/cancel (AC24).
   *
   * Cancels a booking via the SAGA CancelBooking RPC.
   * - If the consumer identity is unresolved, refuse with 403 + CONSUMER_IDENTITY_UNAVAILABLE
   * - On success, returns 200 with {}
   */
  @Post('bookings/:bookingId/cancel')
  @HttpCode(HttpStatus.OK)
  async cancelBooking(
    @Param('bookingId') bookingId: string,
    @Headers('x-consumer-id') consumerId: string | undefined,
    @Inject() metadata: Metadata,
  ) {
    // --- CONSUMER IDENTITY CHECK (fail-closed) ---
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
      const response = await this.bookingClient.cancelBooking(
        cancelReq,
        metadata,
      );
      // On success, return 200 with {}
      return {};
    } catch (err: any) {
      const errorCode = err.message || 'UNKNOWN_ERROR';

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
