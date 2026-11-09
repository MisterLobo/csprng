import {
  Body,
  Controller,
  Get,
  Headers,
  HttpCode,
  Param,
  Post,
} from '@nestjs/common';
import { randomUUID } from 'node:crypto';
import { ProviderInvitationService } from './provider-invitation.service';
import {
  FORWARD_DEADLINE_MS,
  type ProviderJourneyCallContext,
} from './provider-journey.service';

/**
 * Token-scoped invitation surface (TKT-331j wave-2 transport):
 * context GET, accept POST, decline POST.
 *
 * Mounted at `v1` so the served paths are `/api/v1/invitations/*`
 * under the gateway's global `api` prefix — matching the web
 * client's getInviteContext/acceptInvite/declineInvite paths
 * exactly.
 *
 * Anonymous (token-is-credential): the URL token is the credential;
 * no bearer is verified and none is forwarded as authority. The
 * bound email is resolved Core-side via ResolvePendingInvite and
 * never client-asserted; accept's record is the client OPAQUE
 * envelope from the request body (TKT-331i's `{ record }` shape).
 *
 * The gateway's tenant-journey lane is FROZEN (user directive
 * 2026-10-22), so this controller dials Core's TenantJourneyService
 * through the provider-journey module's own client
 * (`TenantInvitationGrpcBackend`) — no frozen path is touched
 * (this supersedes the ticket's original decline placement; see
 * the ticket's Decision log).
 *
 * Thin-controller discipline: resolve request context, delegate
 * everything else to `ProviderInvitationService`.
 */
@Controller('v1')
export class ProviderInvitationController {
  constructor(private readonly invitations: ProviderInvitationService) {}

  private context(
    requestIdHeader: string | undefined,
  ): ProviderJourneyCallContext {
    const requestId = requestIdHeader?.trim() || randomUUID();
    return {
      requestId,
      bearerToken: undefined,
      deadlineMs: FORWARD_DEADLINE_MS,
    };
  }

  @Get('invitations/:token')
  getInviteContext(
    @Param('token') token: string,
    @Headers('x-request-id') requestIdHeader?: string,
  ) {
    const ctx = this.context(requestIdHeader);
    return this.invitations.getInviteContext(token, ctx);
  }

  @Post('invitations/:token/accept')
  @HttpCode(200)
  acceptInvite(
    @Param('token') token: string,
    @Body() body: { record?: unknown } | undefined,
    @Headers('x-request-id') requestIdHeader?: string,
  ) {
    const ctx = this.context(requestIdHeader);
    const record = typeof body?.record === 'string' ? body.record : '';
    return this.invitations.acceptInvite(token, record, ctx);
  }

  @Post('invitations/:token/decline')
  @HttpCode(200)
  declineInvite(
    @Param('token') token: string,
    @Headers('x-request-id') requestIdHeader?: string,
  ) {
    const ctx = this.context(requestIdHeader);
    return this.invitations.declineInvite(token, ctx);
  }
}
