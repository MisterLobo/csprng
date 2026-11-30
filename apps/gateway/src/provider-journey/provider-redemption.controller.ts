import {
  Body,
  Controller,
  Headers,
  HttpCode,
  Param,
  Post,
  Request,
} from '@nestjs/common';
import { randomUUID } from 'node:crypto';
import type { Request as ExpressRequest } from 'express';
import type { AcceptRedemptionRequest } from './dto';
import {
  FORWARD_DEADLINE_MS,
  ProviderJourneyService,
  type ProviderJourneyCallContext,
} from './provider-journey.service';

/**
 * Browser-facing provider redemption REST surface (TKT-331i).
 *
 * Mounted at `v1` so the served path is
 * `/api/v1/invitations/:token/accept` under the gateway's global
 * `api` prefix (see `main.ts`). A separate controller from
 * `ProviderJourneyController` (`v1/provider`) because a route
 * there would serve `/api/v1/provider/invitations/...`.
 *
 * Auth (TKT-331i, ADR-040 D7 Step 1): token-as-credential. The
 * bare redemption token in the path is the claim proof; no
 * browser bearer is required, none is verified, and the caller's
 * `Authorization` header — present or not — is never consulted as
 * authority (`bearerToken: undefined`, mirroring the no-token
 * intake controller). Core's `AcceptRedemption` joins the same
 * anonymous tenancy branch as `SubmitEvidence`: tenancy is forced
 * by the gateway origin instead — this controller takes the
 * Host-derived `req.tenantSlug` written by `SubdomainMiddleware`
 * (validated by `TenantContextMiddleware`), threads it through
 * `ProviderJourneyCallContext`, and the adapter merges it as
 * `x-tenant-slug` last. Any caller-supplied `x-tenant-slug` is
 * never read. `x-request-id` is resolved
 * (`headers['x-request-id']?.trim() || randomUUID()`) and
 * forwarded as gRPC metadata `x-request-id`, the existing
 * controllers' rule. The token and the record are never logged.
 *
 * Thin-controller discipline: resolve request context, delegate
 * everything else to `ProviderJourneyService.acceptRedemption`.
 * On failure the service's landed `mapError` envelope applies
 * (no route-local table); a missing backend is 503
 * `upstream_unavailable`, never a fabricated `{accepted: true}`.
 */
@Controller('v1')
export class ProviderRedemptionController {
  constructor(private readonly journey: ProviderJourneyService) {}

  @Post('invitations/:token/accept')
  @HttpCode(200)
  async acceptRedemption(
    @Param('token') token: string,
    @Body() dto: AcceptRedemptionRequest,
    @Headers() headers: Record<string, string>,
    @Request() req: ExpressRequest,
  ) {
    const requestId = headers['x-request-id']?.trim() || randomUUID();
    const rawSlug = (req as unknown as Record<string, unknown>)['tenantSlug'];
    const tenantSlug = typeof rawSlug === 'string' ? rawSlug : undefined;
    const ctx: ProviderJourneyCallContext = {
      requestId,
      bearerToken: undefined,
      tenantSlug,
      deadlineMs: FORWARD_DEADLINE_MS,
    };
    return this.journey.acceptRedemption(token, dto.record ?? '', ctx);
  }
}
