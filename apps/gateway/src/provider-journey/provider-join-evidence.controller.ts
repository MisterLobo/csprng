import { Body, Controller, Headers, HttpCode, Post } from '@nestjs/common';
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
}
