import {
  Body,
  Controller,
  Delete,
  Get,
  Headers,
  HttpCode,
  Param,
  Patch,
  Post,
  Put,
} from '@nestjs/common';
import { randomUUID } from 'node:crypto';
import type {
  CreateAvailabilityBlockRequest,
  CreateAvailabilityOverrideRequest,
  PutProviderSettingsRequest,
  UpdateAvailabilityBlockRequest,
  UpdateAvailabilityOverrideRequest,
} from './dto';
import {
  FORWARD_DEADLINE_MS,
  ProviderJourneyService,
  type ProviderJourneyCallContext,
} from './provider-journey.service';

/**
 * Browser-facing provider-journey REST surface (TKT-293a).
 *
 * Mounted at `v1/provider` so the served paths are
 * `/api/v1/provider/*` under the gateway's global `api` prefix
 * (see `main.ts`). Exactly the ten wave-1 routes; deliberately no
 * `GET availability/overrides/:id` (wave-2).
 *
 * Thin-controller discipline: resolve request/caller context, delegate
 * everything else to `ProviderJourneyService`. Auth travels as Bearer
 * metadata; `x-request-id` is resolved (generated) when absent.
 */
@Controller('v1/provider')
export class ProviderJourneyController {
  constructor(private readonly journey: ProviderJourneyService) {}

  private context(
    requestIdHeader: string | undefined,
    authorization: string | undefined,
    appSlug: string | undefined,
    enrollAudience: string | undefined,
    inviteToken: string | undefined,
    idempotencyKey: string | undefined,
  ): ProviderJourneyCallContext {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const bearerToken = authorization
      ? /^Bearer (.+)$/.exec(authorization.trim())?.[1]
      : undefined;
    return {
      requestId,
      bearerToken,
      appSlug,
      enrollAudience,
      inviteToken,
      idempotencyKey,
      deadlineMs: FORWARD_DEADLINE_MS,
    };
  }

  @Get('availability')
  listAvailability(
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('x-app-slug') appSlug?: string,
    @Headers('x-enroll-audience') enrollAudience?: string,
    @Headers('x-invite-token') inviteToken?: string,
    @Headers('x-idempotency-key') idempotencyKey?: string,
  ) {
    const ctx = this.context(
      requestIdHeader,
      authorization,
      appSlug,
      enrollAudience,
      inviteToken,
      idempotencyKey,
    );
    return this.journey.listAvailability(ctx);
  }

  @Get('settings')
  getProviderSettings(
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('x-app-slug') appSlug?: string,
    @Headers('x-enroll-audience') enrollAudience?: string,
    @Headers('x-invite-token') inviteToken?: string,
    @Headers('x-idempotency-key') idempotencyKey?: string,
  ) {
    const ctx = this.context(
      requestIdHeader,
      authorization,
      appSlug,
      enrollAudience,
      inviteToken,
      idempotencyKey,
    );
    return this.journey.getProviderSettings(ctx);
  }

  @Put('settings')
  putProviderSettings(
    @Body() body: PutProviderSettingsRequest,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('x-app-slug') appSlug?: string,
    @Headers('x-enroll-audience') enrollAudience?: string,
    @Headers('x-invite-token') inviteToken?: string,
    @Headers('x-idempotency-key') idempotencyKey?: string,
  ) {
    const ctx = this.context(
      requestIdHeader,
      authorization,
      appSlug,
      enrollAudience,
      inviteToken,
      idempotencyKey,
    );
    return this.journey.putProviderSettings(body, ctx);
  }

  @Post('availability/blocks')
  @HttpCode(201)
  createAvailabilityBlock(
    @Body() body: CreateAvailabilityBlockRequest,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('x-app-slug') appSlug?: string,
    @Headers('x-enroll-audience') enrollAudience?: string,
    @Headers('x-invite-token') inviteToken?: string,
    @Headers('x-idempotency-key') idempotencyKey?: string,
  ) {
    const ctx = this.context(
      requestIdHeader,
      authorization,
      appSlug,
      enrollAudience,
      inviteToken,
      idempotencyKey,
    );
    return this.journey.createAvailabilityBlock(body, ctx);
  }

  @Get('availability/blocks/:id')
  getAvailabilityBlock(
    @Param('id') id: string,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('x-app-slug') appSlug?: string,
    @Headers('x-enroll-audience') enrollAudience?: string,
    @Headers('x-invite-token') inviteToken?: string,
    @Headers('x-idempotency-key') idempotencyKey?: string,
  ) {
    const ctx = this.context(
      requestIdHeader,
      authorization,
      appSlug,
      enrollAudience,
      inviteToken,
      idempotencyKey,
    );
    return this.journey.getAvailabilityBlock(id, ctx);
  }

  @Patch('availability/blocks/:id')
  updateAvailabilityBlock(
    @Param('id') id: string,
    @Body() body: UpdateAvailabilityBlockRequest,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('x-app-slug') appSlug?: string,
    @Headers('x-enroll-audience') enrollAudience?: string,
    @Headers('x-invite-token') inviteToken?: string,
    @Headers('x-idempotency-key') idempotencyKey?: string,
  ) {
    const ctx = this.context(
      requestIdHeader,
      authorization,
      appSlug,
      enrollAudience,
      inviteToken,
      idempotencyKey,
    );
    return this.journey.updateAvailabilityBlock(id, body, ctx);
  }

  @Delete('availability/blocks/:id')
  deleteAvailabilityBlock(
    @Param('id') id: string,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('x-app-slug') appSlug?: string,
    @Headers('x-enroll-audience') enrollAudience?: string,
    @Headers('x-invite-token') inviteToken?: string,
    @Headers('x-idempotency-key') idempotencyKey?: string,
  ) {
    const ctx = this.context(
      requestIdHeader,
      authorization,
      appSlug,
      enrollAudience,
      inviteToken,
      idempotencyKey,
    );
    return this.journey.deleteAvailabilityBlock(id, ctx);
  }

  @Post('availability/overrides')
  @HttpCode(201)
  createAvailabilityOverride(
    @Body() body: CreateAvailabilityOverrideRequest,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('x-app-slug') appSlug?: string,
    @Headers('x-enroll-audience') enrollAudience?: string,
    @Headers('x-invite-token') inviteToken?: string,
    @Headers('x-idempotency-key') idempotencyKey?: string,
  ) {
    const ctx = this.context(
      requestIdHeader,
      authorization,
      appSlug,
      enrollAudience,
      inviteToken,
      idempotencyKey,
    );
    return this.journey.createAvailabilityOverride(body, ctx);
  }

  @Patch('availability/overrides/:id')
  updateAvailabilityOverride(
    @Param('id') id: string,
    @Body() body: UpdateAvailabilityOverrideRequest,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('x-app-slug') appSlug?: string,
    @Headers('x-enroll-audience') enrollAudience?: string,
    @Headers('x-invite-token') inviteToken?: string,
    @Headers('x-idempotency-key') idempotencyKey?: string,
  ) {
    const ctx = this.context(
      requestIdHeader,
      authorization,
      appSlug,
      enrollAudience,
      inviteToken,
      idempotencyKey,
    );
    return this.journey.updateAvailabilityOverride(id, body, ctx);
  }

  @Delete('availability/overrides/:id')
  deleteAvailabilityOverride(
    @Param('id') id: string,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
    @Headers('x-app-slug') appSlug?: string,
    @Headers('x-enroll-audience') enrollAudience?: string,
    @Headers('x-invite-token') inviteToken?: string,
    @Headers('x-idempotency-key') idempotencyKey?: string,
  ) {
    const ctx = this.context(
      requestIdHeader,
      authorization,
      appSlug,
      enrollAudience,
      inviteToken,
      idempotencyKey,
    );
    return this.journey.deleteAvailabilityOverride(id, ctx);
  }
}
