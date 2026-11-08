import { Body, Controller, Get, Headers, HttpCode, Post } from '@nestjs/common';
import { randomUUID } from 'node:crypto';
import type { SubmitEvidenceRequest } from './dto';
import {
  FORWARD_DEADLINE_MS,
  ProviderJourneyService,
  type ProviderJourneyCallContext,
} from './provider-journey.service';

/**
 * Browser-facing deferred provider self-join evidence REST surface
 * (TKT-293e, parent contract 16).
 *
 * Mounted at `v1` so the served path is `/api/v1/providers/join/evidence`
 * under the gateway's global `api` prefix (see `main.ts`) — the plural
 * `providers` is the client's contract path. A separate controller from
 * `ProviderJourneyController` (`v1/provider`) because a route there
 * would serve `/api/v1/provider/providers/join/evidence`.
 *
 * Auth: none. The contract is the no-token solo intake (TKT-050a): no
 * bearer is required, no token is verified, and the `Authorization`
 * header — present or not — is never consulted as authority; the
 * forwarded context carries `bearerToken: undefined` so the adapter
 * omits `authorization` metadata entirely. `x-request-id` is resolved
 * (`headers['x-request-id']?.trim() || randomUUID()`) and forwarded as
 * gRPC metadata `x-request-id`, the existing controllers' rule.
 *
 * Thin-controller discipline: resolve request context, delegate
 * everything else to `ProviderJourneyService`. On failure the service's
 * landed `mapError` envelope applies (no route-local table); a missing
 * backend is 503 `upstream_unavailable`, never a fabricated
 * `membership_id`.
 */
@Controller('v1')
export class ProviderJoinEvidenceController {
  constructor(private readonly journey: ProviderJourneyService) {}

  @Post('providers/join/evidence')
  @HttpCode(200)
  submitEvidence(
    @Body() dto: SubmitEvidenceRequest,
    @Headers() headers: Record<string, string>,
  ) {
    const ctx: ProviderJourneyCallContext = {
      requestId: headers['x-request-id']?.trim() || randomUUID(),
      bearerToken: undefined,
      deadlineMs: FORWARD_DEADLINE_MS,
    };
    return this.journey.submitEvidence({ evidence: dto.evidence }, ctx);
  }

  /**
   * GET /api/v1/providers/join/evidence (TKT-293i): read the
   * platform-default intake requirement list for the
   * unauthenticated provider-join page.
   *
   * Auth: none, mirroring the POST — no bearer required, none
   * verified, the `Authorization` header never consulted as
   * authority (`bearerToken: undefined`). `x-request-id` is
   * resolved and forwarded as gRPC metadata. Thin controller:
   * resolve context, delegate to
   * `ProviderJourneyService.getIntakeRequirements`; the landed
   * `mapError` envelope applies on failure, and a missing
   * backend is 503 `upstream_unavailable`. No request body, no
   * query params.
   */
  @Get('providers/join/evidence')
  @HttpCode(200)
  getIntakeRequirements(@Headers() headers: Record<string, string>) {
    const ctx: ProviderJourneyCallContext = {
      requestId: headers['x-request-id']?.trim() || randomUUID(),
      bearerToken: undefined,
      deadlineMs: FORWARD_DEADLINE_MS,
    };
    return this.journey.getIntakeRequirements(ctx);
  }
}
