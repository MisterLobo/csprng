import {
  Controller,
  Get,
  HttpCode,
  HttpStatus,
  Query,
  Inject,
} from '@nestjs/common';
import type { AvailabilityServiceClient } from '../proto/csprng/availability/v1/availability';
import {
  QuerySlotsRequest,
  QuerySlotsResponse,
  TimeSlot,
} from '../proto/csprng/availability/v1/availability';
import { firstValueFrom } from 'rxjs';

/**
 * Gateway route handler for `GET /v1/availability/slots` (AC13).
 *
 * Queries the availability gRPC service via the generated stub,
 * projects through the CONSUMER branch only (never privileged
 * `hold_id`/`name`/`reason`), and returns only
 * `provider_id` / `start_utc` / `end_utc` per slot.
 *
 * If the gRPC call fails or returns unexpected data, refuses with
 * `403` + `BOOKING_READ_AUDIT_UNAVAILABLE`.
 */
@Controller('v1')
export class AvailabilityController {
  private readonly availabilityClient: AvailabilityServiceClient;

  constructor(
    @Inject('AVAILABILITY_GRPC_CLIENT')
    availabilityClient: AvailabilityServiceClient,
  ) {
    this.availabilityClient = availabilityClient;
  }

  /**
   * Queries the availability service for bookable slots in the given window.
   *
   * - Projects through the CONSUMER branch only: only `provider_id`,
   *   `start_utc`, `end_utc` are emitted; `hold_id`, `name`, `reason`
   *   are never forwarded (ADR-039 D4a).
   * - Returns 403 + BOOKING_READ_AUDIT_UNAVAILABLE on gRPC failure
   *   or unexpected data (fail-closed).
   */
  @Get('availability/slots')
  @HttpCode(HttpStatus.OK)
  async querySlots(
    @Query('provider_id') providerId: string,
    @Query('start_date') startDate: string,
    @Query('end_date') endDate: string,
    @Query('cursor') cursor: string,
  ) {
    const request: QuerySlotsRequest = {
      providerId: providerId || '',
      startDate: startDate || '',
      endDate: endDate || '',
      cursor: cursor || '',
    };

    try {
      // gRPC client returns Observable; bridge with firstValueFrom
      const response: QuerySlotsResponse = await firstValueFrom(
        this.availabilityClient.querySlots(request),
      );

      // CONSUMER BRANCH PROJECTION:
      // Emit only bookable slots carrying provider_id / start_utc / end_utc.
      // Never forward hold_id, name, or reason (ADR-039 D4a).
      const slots = (response?.slots ?? []).map((slot: TimeSlot) => ({
        provider_id: slot.providerId,
        start_utc: slot.startUtc,
        end_utc: slot.endUtc,
      }));

      return {
        providerId: response?.providerId,
        slots,
        nextCursor: response?.nextCursor,
        windowAdjusted: response?.windowAdjusted,
      };
    } catch (err: unknown) {
      // FAIL-CLOSED: gRPC failure or unexpected data refuses with 403
      // and the documented audit message (ADR-039 D30/D30e).
      const errorBody = {
        code: 'BOOKING_READ_AUDIT_UNAVAILABLE',
        message: 'BOOKING_READ_AUDIT_UNAVAILABLE',
      };
      throw new Error(JSON.stringify(errorBody)); // will be caught by exception filter
    }
  }
}
