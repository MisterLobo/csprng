import {
  HttpException,
  HttpStatus,
  Inject,
  Injectable,
  Logger,
} from '@nestjs/common';
import { status } from '@grpc/grpc-js';
import {
  TenantInvitationBackendError,
  TenantInvitationGrpcBackend,
} from './tenant-invitation-backend';
import {
  toEnvelope,
  type ProviderJourneyCallContext,
} from './provider-journey.service';

/**
 * Token-scoped invitation orchestration (TKT-331j wave-2 transport):
 * context / accept / decline.
 *
 * Email source: the bound email from ResolvePendingInvite
 * (server-side decrypted) — never client-asserted. Record source
 * (accept only): the client OPAQUE envelope from the request body
 * (TKT-331i's `{ record }` shape). Downstream denial collapses via
 * the generic map below (Core already collapses denial to
 * InvalidArgument; the body never relays downstream detail).
 */
@Injectable()
export class ProviderInvitationService {
  private readonly logger = new Logger(ProviderInvitationService.name);

  constructor(
    @Inject(TenantInvitationGrpcBackend)
    private readonly backend: TenantInvitationGrpcBackend,
  ) {}

  private mapError(
    method: string,
    ctx: ProviderJourneyCallContext,
    err: unknown,
  ): unknown {
    if (!(err instanceof TenantInvitationBackendError)) {
      throw err;
    }
    const codeName = status[err.grpcCode] ?? String(err.grpcCode);
    this.logger.warn(
      `forward ${method} request_id=${ctx.requestId} outcome=backend_error ` +
        `code=${codeName}`,
    );
    switch (err.grpcCode) {
      case status.INVALID_ARGUMENT:
        throw new HttpException(
          toEnvelope(
            'invalid_argument',
            'Invalid invitation request',
            ctx.requestId,
          ),
          HttpStatus.BAD_REQUEST,
          { cause: err },
        );
      case status.NOT_FOUND:
        throw new HttpException(
          toEnvelope('not_found', 'Not found', ctx.requestId),
          HttpStatus.NOT_FOUND,
          { cause: err },
        );
      case status.UNAVAILABLE:
      case status.DEADLINE_EXCEEDED:
        throw new HttpException(
          toEnvelope(
            'upstream_unavailable',
            'Tenant invitation backend unreachable',
            ctx.requestId,
          ),
          HttpStatus.SERVICE_UNAVAILABLE,
          { cause: err },
        );
      default:
        throw new HttpException(
          toEnvelope(
            'upstream_error',
            'Tenant invitation backend error',
            ctx.requestId,
          ),
          HttpStatus.BAD_GATEWAY,
          { cause: err },
        );
    }
  }

  /** Context: tenant name (server-side) + role + optional expiry. */
  async getInviteContext(
    token: string,
    ctx: ProviderJourneyCallContext,
  ): Promise<{ tenant_name: string; role: string; expires_at?: string }> {
    try {
      const resolved = await this.backend.resolvePendingInvite(token, ctx);
      return {
        tenant_name: resolved.tenantName,
        role: resolved.role,
        ...(resolved.expiresAt ? { expires_at: resolved.expiresAt } : {}),
      };
    } catch (err) {
      throw this.mapError('ResolvePendingInvite', ctx, err);
    }
  }

  /** Accept: bound email from ResolvePendingInvite + client record. */
  async acceptInvite(
    token: string,
    record: string,
    ctx: ProviderJourneyCallContext,
  ): Promise<{ accepted: boolean }> {
    try {
      const resolved = await this.backend.resolvePendingInvite(token, ctx);
      return await this.backend.acceptInvitation(
        token,
        resolved.email,
        record,
        ctx,
      );
    } catch (err) {
      throw this.mapError('AcceptInvitation', ctx, err);
    }
  }

  /** Decline: bound email from ResolvePendingInvite, no record. */
  async declineInvite(
    token: string,
    ctx: ProviderJourneyCallContext,
  ): Promise<{ declined: boolean }> {
    try {
      const resolved = await this.backend.resolvePendingInvite(token, ctx);
      return await this.backend.declineInvitation(token, resolved.email, ctx);
    } catch (err) {
      throw this.mapError('DeclineInvitation', ctx, err);
    }
  }
}
