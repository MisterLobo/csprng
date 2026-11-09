import {
  Inject,
  Injectable,
  Logger,
  OnModuleDestroy,
  OnModuleInit,
} from '@nestjs/common';
import { Metadata, status } from '@grpc/grpc-js';
import { firstValueFrom, TimeoutError, timeout } from 'rxjs';
import type { ClientGrpc } from '@nestjs/microservices';
import type { Timestamp } from '../proto/google/protobuf/timestamp';
import {
  TENANT_JOURNEY_SERVICE_NAME,
  type AcceptInvitationRequest,
  type DeclineInvitationRequest,
  type ResolvePendingInviteRequest,
  type TenantJourneyServiceClient,
} from '../proto/csprng/tenant/v1/tenant';
import type { ProviderJourneyCallContext } from './provider-journey.service';

/**
 * Token-scoped invitation backend (TKT-331j wave-2 transport).
 *
 * The Resolve/Accept/Decline RPCs live on Core's
 * TenantJourneyService (`csprng.tenant.v1`), and the gateway's
 * tenant-journey lane is FROZEN (user directive 2026-10-22 —
 * `apps/gateway/src/tenant-journey/` is the oracle under a
 * commit-time freeze), so this ticket's gateway slice dials the
 * SAME Core endpoint through its own client in the provider-journey
 * module instead of editing the frozen lane. Same endpoint env
 * (`TENANT_JOURNEY_GRPC_URL` → `CORE_GRPC_URL` → `localhost:50051`),
 * same insecure mesh credentials, same per-call deadline and
 * code-preserving errors as the frozen adapter.
 *
 * Anonymous by design: the URL token is the credential. Only
 * `x-request-id` travels as metadata — never an authorization
 * header, and the token never leaves the RPC request.
 */

/** `ClientsModule` token for this slice's TenantJourney gRPC client. */
export const TENANT_INVITATION_GRPC_CLIENT = 'TENANT_INVITATION_GRPC_CLIENT';

/** Default Core endpoint (journey RPCs served mesh-internally on `:50051`). */
export const DEFAULT_TENANT_INVITATION_GRPC_URL = 'localhost:50051';

/** Downstream failure with the gRPC canonical code preserved. */
export class TenantInvitationBackendError extends Error {
  readonly grpcCode: status;
  readonly detail: string;

  constructor(grpcCode: status, detail: string) {
    super(
      `tenant invitation backend failed (code=${status[grpcCode] ?? grpcCode})`,
    );
    this.name = 'TenantInvitationBackendError';
    this.grpcCode = grpcCode;
    this.detail = detail;
  }
}

/** Resolved pending invite (bound email decrypted Core-side). */
export interface ResolvedInvite {
  tenantId: string;
  tenantName: string;
  role: string;
  email: string;
  expiresAt?: string;
}

function grpcCodeOf(err: unknown): status {
  if (
    typeof err === 'object' &&
    err !== null &&
    'code' in err &&
    typeof err.code === 'number'
  ) {
    return err.code as status;
  }
  return status.UNAVAILABLE;
}

function toBackendError(
  method: string,
  ctx: ProviderJourneyCallContext,
  err: unknown,
): TenantInvitationBackendError {
  if (err instanceof TimeoutError) {
    return new TenantInvitationBackendError(
      status.DEADLINE_EXCEEDED,
      `${method}: deadline exceeded after ${ctx.deadlineMs}ms`,
    );
  }
  const raw = err instanceof Error ? err.message : 'unknown error';
  return new TenantInvitationBackendError(grpcCodeOf(err), `${method}: ${raw}`);
}

/** Proto `Timestamp` → ISO-8601 string; absent stays absent. */
function timestampToIso(value: Timestamp | undefined): string | undefined {
  if (value === undefined) {
    return undefined;
  }
  const seconds = Number(value.seconds ?? 0);
  const nanos = Number(value.nanos ?? 0);
  if (!Number.isFinite(seconds) || !Number.isFinite(nanos)) {
    return undefined;
  }
  return new Date(seconds * 1000 + Math.floor(nanos / 1e6)).toISOString();
}

@Injectable()
export class TenantInvitationGrpcBackend
  implements OnModuleInit, OnModuleDestroy
{
  private readonly logger = new Logger(TenantInvitationGrpcBackend.name);
  private journey!: TenantJourneyServiceClient;

  constructor(
    @Inject(TENANT_INVITATION_GRPC_CLIENT) private readonly grpc: ClientGrpc,
  ) {
    const endpoint =
      process.env.TENANT_JOURNEY_GRPC_URL ||
      process.env.CORE_GRPC_URL ||
      DEFAULT_TENANT_INVITATION_GRPC_URL;
    this.logger.log(`Tenant invitation backend target: ${endpoint}`);
  }

  onModuleInit() {
    this.journey = this.grpc.getService<TenantJourneyServiceClient>(
      TENANT_JOURNEY_SERVICE_NAME,
    );
  }

  onModuleDestroy() {
    this.grpc
      .getClientByServiceName<{ close(): void }>(TENANT_JOURNEY_SERVICE_NAME)
      .close();
  }

  private metadata(ctx: ProviderJourneyCallContext): Metadata {
    const metadata = new Metadata();
    metadata.set('x-request-id', ctx.requestId);
    return metadata;
  }

  async resolvePendingInvite(
    token: string,
    ctx: ProviderJourneyCallContext,
  ): Promise<ResolvedInvite> {
    const request: ResolvePendingInviteRequest = { token };
    try {
      const response = await firstValueFrom(
        this.journey
          .resolvePendingInvite(request, this.metadata(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      const expiresAt = timestampToIso(response.expiresAt);
      return {
        tenantId: response.tenantId,
        tenantName: response.tenantName,
        role: response.role,
        email: response.email,
        ...(expiresAt ? { expiresAt } : {}),
      };
    } catch (err) {
      throw toBackendError('ResolvePendingInvite', ctx, err);
    }
  }

  async acceptInvitation(
    token: string,
    email: string,
    record: string,
    ctx: ProviderJourneyCallContext,
  ): Promise<{ accepted: boolean }> {
    const request: AcceptInvitationRequest = {
      token,
      email,
      // The OPAQUE record arrives base64 on the REST edge and is
      // decoded to bytes here (same edge framing as the auth slice).
      record: record ? Buffer.from(record, 'base64') : new Uint8Array(0),
    };
    try {
      const response = await firstValueFrom(
        this.journey
          .acceptInvitation(request, this.metadata(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return { accepted: response.status === 'accepted' };
    } catch (err) {
      throw toBackendError('AcceptInvitation', ctx, err);
    }
  }

  async declineInvitation(
    token: string,
    email: string,
    ctx: ProviderJourneyCallContext,
  ): Promise<{ declined: boolean }> {
    const request: DeclineInvitationRequest = { token, email };
    try {
      const response = await firstValueFrom(
        this.journey
          .declineInvitation(request, this.metadata(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return { declined: response.declined };
    } catch (err) {
      throw toBackendError('DeclineInvitation', ctx, err);
    }
  }
}
