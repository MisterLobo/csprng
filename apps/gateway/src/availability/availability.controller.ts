import {
  Controller,
  Get,
  HttpCode,
  HttpStatus,
  Headers,
  Query,
  Inject,
} from '@nestjs/common';
import { Metadata } from '@grpc/grpc-js';
import type { AvailabilityServiceClient } from '../proto/csprng/availability/v1/availability';
import {
  QuerySlotsRequest,
  QuerySlotsResponse,
  TimeSlot,
} from '../proto/csprng/availability/v1/availability';
import {
  mapAvailabilityMachineCode,
  toHttpException,
} from './availability-error-allowlist';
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
 * the availability leg's fail-closed `403` + `forbidden` envelope.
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
   * - Returns 403 + `forbidden` on gRPC failure or unexpected data
   *   (fail-closed, availability leg).
   */
  @Get('availability/slots')
  @HttpCode(HttpStatus.OK)
  async querySlots(
    @Query('provider_id') providerId: string,
    @Query('start_date') startDate: string,
    @Query('end_date') endDate: string,
    @Query('cursor') cursor: string,
    @Headers('authorization') authHeader?: string,
  ) {
    const request: QuerySlotsRequest = {
      providerId: providerId || '',
      startDate: startDate || '',
      endDate: endDate || '',
      cursor: cursor || '',
    };

    // Forward the caller's bearer verbatim as gRPC `authorization` metadata.
    // Core resolves tenant and consumer identity from the bearer's claims;
    // the gateway sends no derived identity metadata (ADR-039 D9a).
    const metadata = new Metadata();
    if (authHeader) {
      metadata.set('authorization', authHeader);
    }

    try {
      // gRPC client returns Observable; bridge with firstValueFrom
      const response: QuerySlotsResponse = await firstValueFrom(
        this.availabilityClient.querySlots(request, metadata),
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
      // FAIL-CLOSED: map the downstream machine code through the availability
      // leg's closed allowlist (ADR-039 D30/D30e). Never leak raw downstream
      // prose to the browser.
      const msg = err instanceof Error ? err.message : String(err);
      throw toHttpException(mapAvailabilityMachineCode(msg));
    }
  }
}
