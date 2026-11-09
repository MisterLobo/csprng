import {
  Body,
  Controller,
  Get,
  Headers,
  HttpCode,
  Post,
  Request,
} from '@nestjs/common';
import { randomUUID } from 'node:crypto';
import type { Request as ExpressRequest } from 'express';
import type { SubmitEvidenceRequest } from './dto';
import {
  FORWARD_DEADLINE_MS,
  ProviderJourneyService,
  type ProviderJourneyCallContext,
} from './provider-journey.service';

/**
 * Browser-facing deferred provider self-join evidence REST surface
 * (TKT-293e, parent contract 16; forced tenancy in TKT-331c).
 *
 * Mounted at `v1` so the served path is `/api/v1/providers/join/evidence`
 * under the gateway's global `api` prefix (see `main.ts`) — the plural
 * `providers` is the client's contract path. A separate controller from
 * `ProviderJourneyController` (`v1/provider`) because a route there
 * would serve `/api/v1/provider/providers/join/evidence`.
 *
 * Auth (TKT-331c, ADR-040 D1/D2a): the contract stays the no-token solo
 * intake (TKT-050a) — no browser bearer is required, no token is
 * verified, and the caller's `Authorization` header — present or not —
 * is never consulted as authority. The gateway presents no service
 * identity downstream either (the TKT-293j `ServiceIdentityProvider`
 * acquisition is removed from this path; the provider/env surface is
 * TKT-331d's removal). Tenancy is forced by the gateway origin instead:
 * this controller takes the Host-derived `req.tenantSlug` written by
 * `SubdomainMiddleware` (validated by `TenantContextMiddleware`),
 * threads it through `ProviderJourneyCallContext`, and the adapter
 * merges it as `x-tenant-slug` last — the value is always set from the
 * Host-derived slug and any caller-supplied `x-tenant-slug` is never
 * read. Core resolves slug → tenant id in-process and fails closed
 * generically on an unknown slug (TKT-332), so the controller never
 * 403s for a merely-unresolved slug. `x-request-id` is
 * resolved (`headers['x-request-id']?.trim() || randomUUID()`) and
 * forwarded as gRPC metadata `x-request-id`, the existing controllers'
 * rule.
 *
 * Thin-controller discipline: resolve request context, delegate
 * everything else to `ProviderJourneyService`. On failure the service's
 * landed `mapError` envelope applies (no route-local table); a missing
 * backend is 503 `upstream_unavailable`, never a fabricated
 * `submission_id`.
 */
@Controller('v1')
export class ProviderJoinEvidenceController {
  constructor(private readonly journey: ProviderJourneyService) {}

  @Post('providers/join/evidence')
  @HttpCode(200)
  async submitEvidence(
    @Body() dto: SubmitEvidenceRequest,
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
    return this.journey.submitEvidence(
      { email: dto.email, evidence: dto.evidence },
      ctx,
    );
  }

  /**
   * GET /api/v1/providers/join/evidence (TKT-293i, TKT-331k):
   * read the Host-derived tenant's intake requirement list for
   * the unauthenticated provider-join page.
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
  getIntakeRequirements(
    @Headers() headers: Record<string, string>,
    @Request() req: ExpressRequest,
  ) {
    const rawSlug = (req as unknown as Record<string, unknown>)['tenantSlug'];
    const tenantSlug = typeof rawSlug === 'string' ? rawSlug : undefined;
    const ctx: ProviderJourneyCallContext = {
      requestId: headers['x-request-id']?.trim() || randomUUID(),
      bearerToken: undefined,
      tenantSlug,
      deadlineMs: FORWARD_DEADLINE_MS,
    };
    return this.journey.getIntakeRequirements(ctx);
  }
}
