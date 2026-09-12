import {
  Body,
  Controller,
  Get,
  Headers,
  HttpCode,
  HttpException,
  HttpStatus,
  Logger,
  Param,
  Patch,
  Post,
} from '@nestjs/common';
import { randomUUID } from 'node:crypto';
import {
  validateCreateInvitation,
  validateCreateTenant,
  validatePatchTenant,
  validateSlugParam,
  type CompleteTenantResponse,
  type CreateInvitationRequest,
  type CreateTenantRequest,
  type ErrorEnvelope,
  type PatchTenantRequest,
} from './dto';
import { extractBearerToken } from './jwt-hook';
import {
  FORWARD_DEADLINE_MS,
  TenantJourneyService,
  toEnvelope,
  type ForwardContext,
} from './tenant-journey.service';

/**
 * Browser-facing tenant-journey REST surface (TKT-049, frozen contract).
 *
 * Mounted at `v1` so the served paths are `/api/v1/*` under the gateway's
 * global `api` prefix (see `main.ts`) — the frozen contract paths (`/v1/*`)
 * are preserved verbatim below that prefix (see Decision log).
 *
 * Thin-controller discipline: validate input at the boundary (400/409/422),
 * resolve request/caller context, delegate everything else to
 * `TenantJourneyService`. Success semantics per the frozen matrix:
 * POST create/invite → 201, POST complete/retry → 202, everything else → 200.
 */
@Controller('v1')
export class TenantJourneyController {
  private readonly logger = new Logger(TenantJourneyController.name);

  constructor(private readonly journey: TenantJourneyService) {}

  private context(
    requestIdHeader: string | undefined,
    authorization: string | undefined,
    idempotencyKey: string | undefined,
  ): ForwardContext {
    const requestId = requestIdHeader?.trim() || randomUUID();
    return {
      requestId,
      caller: extractBearerToken(authorization),
      idempotencyKey,
      deadlineMs: FORWARD_DEADLINE_MS,
    };
  }

  private fail(
    code: string,
    message: string,
    requestId: string,
    status: HttpStatus,
  ): never {
    this.logger.warn(`${code} request_id=${requestId}: ${message}`);
    const body: ErrorEnvelope = toEnvelope(code, message, requestId);
    throw new HttpException(body, status);
  }

  // -- Slug availability (public: fail-fast UX per ADR-011, no auth) --------

  @Get('slugs/:slug/available')
  getSlugAvailability(
    @Param('slug') slug: string,
    @Headers('x-request-id') requestIdHeader?: string,
  ) {
    const ctx = this.context(requestIdHeader, undefined, undefined);
    const failure = validateSlugParam(slug);
    if (failure) {
      this.fail(
        failure.code,
        failure.message,
        ctx.requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    return this.journey.getSlugAvailability(slug, ctx);
  }

  // -- Wizard session -------------------------------------------------------

  @Post('tenants')
  @HttpCode(201)
  createTenant(
    @Body() body: CreateTenantRequest,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('idempotency-key') idempotencyKey?: string,
  ) {
    const ctx = this.context(requestIdHeader, authorization, idempotencyKey);
    const failure = validateCreateTenant(body);
    if (failure) {
      this.fail(
        failure.code,
        failure.message,
        ctx.requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    return this.journey.createTenant(body, ctx);
  }

  @Get('tenants/:slug')
  getTenant(
    @Param('slug') slug: string,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ) {
    const ctx = this.context(requestIdHeader, authorization, undefined);
    const failure = validateSlugParam(slug);
    if (failure) {
      this.fail(
        failure.code,
        failure.message,
        ctx.requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    return this.journey.getTenant(slug, ctx);
  }

  @Patch('tenants/:slug')
  patchTenant(
    @Param('slug') slug: string,
    @Body() body: PatchTenantRequest,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('idempotency-key') idempotencyKey?: string,
  ) {
    const ctx = this.context(requestIdHeader, authorization, idempotencyKey);
    const slugFailure = validateSlugParam(slug);
    if (slugFailure) {
      this.fail(
        slugFailure.code,
        slugFailure.message,
        ctx.requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    const failure = validatePatchTenant(body);
    if (failure) {
      const status =
        failure.code === 'slug_locked'
          ? HttpStatus.CONFLICT
          : HttpStatus.UNPROCESSABLE_ENTITY;
      this.fail(failure.code, failure.message, ctx.requestId, status);
    }
    return this.journey.patchTenant(slug, body, ctx);
  }

  // -- Provisioning status / completion / retry ------------------------------

  @Get('tenants/:slug/status')
  getTenantStatus(
    @Param('slug') slug: string,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ) {
    const ctx = this.context(requestIdHeader, authorization, undefined);
    const failure = validateSlugParam(slug);
    if (failure) {
      this.fail(
        failure.code,
        failure.message,
        ctx.requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    return this.journey.getTenantStatus(slug, ctx);
  }

  @Post('tenants/:slug/complete')
  @HttpCode(202)
  completeTenant(
    @Param('slug') slug: string,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('idempotency-key') idempotencyKey?: string,
  ): Promise<CompleteTenantResponse> {
    const ctx = this.context(requestIdHeader, authorization, idempotencyKey);
    const failure = validateSlugParam(slug);
    if (failure) {
      this.fail(
        failure.code,
        failure.message,
        ctx.requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    return this.journey.completeTenant(slug, ctx);
  }

  @Post('tenants/:slug/retry')
  @HttpCode(202)
  retryTenant(
    @Param('slug') slug: string,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('idempotency-key') idempotencyKey?: string,
  ) {
    const ctx = this.context(requestIdHeader, authorization, idempotencyKey);
    const failure = validateSlugParam(slug);
    if (failure) {
      this.fail(
        failure.code,
        failure.message,
        ctx.requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    return this.journey.retryTenant(slug, ctx);
  }

  // -- Team invites (issue + list; accept is TKT-050) -------------------------

  @Post('tenants/:slug/invitations')
  @HttpCode(201)
  createInvitation(
    @Param('slug') slug: string,
    @Body() body: CreateInvitationRequest,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('idempotency-key') idempotencyKey?: string,
  ) {
    const ctx = this.context(requestIdHeader, authorization, idempotencyKey);
    const slugFailure = validateSlugParam(slug);
    if (slugFailure) {
      this.fail(
        slugFailure.code,
        slugFailure.message,
        ctx.requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    const failure = validateCreateInvitation(body);
    if (failure) {
      const status =
        failure.code === 'invalid_role'
          ? HttpStatus.BAD_REQUEST
          : HttpStatus.UNPROCESSABLE_ENTITY;
      this.fail(failure.code, failure.message, ctx.requestId, status);
    }
    return this.journey.createInvitation(slug, body, ctx);
  }

  @Get('tenants/:slug/invitations')
  listInvitations(
    @Param('slug') slug: string,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ) {
    const ctx = this.context(requestIdHeader, authorization, undefined);
    const failure = validateSlugParam(slug);
    if (failure) {
      this.fail(
        failure.code,
        failure.message,
        ctx.requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    return this.journey.listInvitations(slug, ctx);
  }
}
