import { Body, Controller, Get, Headers, Put } from '@nestjs/common';
import { randomUUID } from 'node:crypto';
import type { ProviderProfile } from './dto';
import {
  FORWARD_DEADLINE_MS,
  ProviderJourneyService,
  type ProviderJourneyCallContext,
} from './provider-journey.service';

/**
 * Browser-facing provider-profile surface (TKT-331j wave-2 transport).
 *
 * Mounted at `v1/provider` so the served paths are
 * `/api/v1/provider/profile` (GET/PUT) under the gateway's global
 * `api` prefix — matching the web client's getProfile/saveProfile
 * paths exactly.
 *
 * Authenticated (the opposite posture to the anonymous invitation
 * paths): the caller's Bearer travels as downstream `authorization`
 * metadata; Core derives tenancy (JWT-claims TenantContext) and the
 * provider row (subject binding) and decides. No bypass anywhere —
 * this controller adds no public entry.
 *
 * Thin-controller discipline: resolve request/caller context,
 * delegate everything else to `ProviderJourneyService`.
 */
@Controller('v1/provider')
export class ProviderProfileController {
  constructor(private readonly journey: ProviderJourneyService) {}

  private context(
    requestIdHeader: string | undefined,
    authorization: string | undefined,
  ): ProviderJourneyCallContext {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const bearerToken = authorization
      ? /^Bearer (.+)$/.exec(authorization.trim())?.[1]
      : undefined;
    return {
      requestId,
      bearerToken,
      appSlug: undefined,
      enrollAudience: undefined,
      inviteToken: undefined,
      idempotencyKey: undefined,
      deadlineMs: FORWARD_DEADLINE_MS,
    };
  }

  @Get('profile')
  getProfile(
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ) {
    const ctx = this.context(requestIdHeader, authorization);
    return this.journey.getProfile(ctx);
  }

  @Put('profile')
  saveProfile(
    @Body() body: ProviderProfile,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ) {
    const ctx = this.context(requestIdHeader, authorization);
    return this.journey.saveProfile(body, ctx);
  }
}
