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
  TenantStatus,
  type CompleteRequest,
  type CompleteResponse,
  type CreateInvitationRequest,
  type CreateInvitationResponse,
  type CreateTenantRequest as ProtoCreateTenantRequest,
  type CreateTenantResponse as ProtoCreateTenantResponse,
  type GetStatusRequest,
  type GetStatusResponse,
  type GetTenantRequest,
  type InvitationView as ProtoInvitationView,
  type ListInvitationsRequest,
  type ListInvitationsResponse,
  type ProvisioningStep as ProtoProvisioningStep,
  type RetryRequest,
  type RetryResponse,
  type SlugAvailableRequest,
  type SlugAvailableResponse,
  type TenantDetail as ProtoTenantDetail,
  type TenantJourneyServiceClient,
} from '../proto/csprng/tenant/v1/tenant';
import type {
  CompleteTenantResponse,
  CreateInvitationResponse as RestCreateInvitationResponse,
  CreateTenantResponse as RestCreateTenantResponse,
  ListInvitationsResponse as RestListInvitationsResponse,
  RetryTenantResponse,
  SlugAvailabilityResponse as RestSlugAvailabilityResponse,
  TenantDetail as RestTenantDetail,
  TenantStatus as RestTenantStatus,
  TenantStatusResponse as RestTenantStatusResponse,
} from './dto';
import type {
  ForwardContext,
  TenantJourneyBackend,
} from './tenant-journey.service';

/**
 * TenantJourney gRPC backend seam (TKT-080 gateway slice).
 *
 * Mirrors the TKT-070 Phase 3 `auth/backends.ts` adapter pattern on the
 * generated `TenantJourneyService` Observable stub: insecure mesh-internal
 * credentials, per-call 5s deadline, `x-request-id`/bearer `Metadata`,
 * code-preserving errors. Proxy-only: no minting, no JWT state, no local
 * verification — the presented bootstrap bearer (`tenant-bootstrap`
 * registration-session token per TKT-070) is forwarded as downstream
 * `authorization` metadata verbatim and Core decides (TKT-052 hook fills
 * gateway verification later). The token value is never logged; only its
 * presence is (see `tenant-journey.service.ts` forward logging).
 *
 * The adapter IS registered in `TenantJourneyModule` under
 * `TENANT_JOURNEY_BACKEND`: live wizard traffic forwards where backends
 * exist. Where the endpoint is unreachable the call still fails closed —
 * transport failures map to `UNAVAILABLE` (`toJourneyBackendError`) and the
 * service translates that to 503 `upstream_unavailable`, never mock success.
 */

/** `ClientsModule` token for the Core `TenantJourneyService` gRPC client. */
export const TENANT_JOURNEY_GRPC_CLIENT = 'TENANT_JOURNEY_GRPC_CLIENT';

/** Default Core endpoint (journey RPCs served mesh-internally on `:50051`). */
export const DEFAULT_TENANT_JOURNEY_GRPC_URL = 'localhost:50051';

/** Forward context attached to every journey backend invocation. */
export interface JourneyCallContext {
  requestId: string;
  /** Raw bootstrap bearer, forwarded as downstream metadata only when present. */
  bearerToken: string | undefined;
  /** Raw Idempotency-Key header (undefined when the client omitted it). */
  idempotencyKey: string | undefined;
  deadlineMs: number;
}

/**
 * Downstream journey failure with the gRPC canonical code and the backend's
 * machine-code detail preserved distinctly (e.g. Core reuse-vs-revoked
 * machine codes stay distinguishable downstream). The service chains this
 * as the `cause` of the generic upstream HTTP error, so HTTP bodies stay
 * generic while the downstream distinction is never collapsed (TKT-070
 * Phase 3 cause-chain discipline, unchanged).
 */
export class JourneyBackendError extends Error {
  readonly grpcCode: status;
  readonly detail: string;

  constructor(grpcCode: status, detail: string) {
    super(`journey backend failed (code=${status[grpcCode] ?? grpcCode})`);
    this.name = 'JourneyBackendError';
    this.grpcCode = grpcCode;
    this.detail = detail;
  }
}

/**
 * Downstream gRPC metadata for one forwarded call. The bootstrap bearer is
 * attached when present and omitted entirely when absent (never an empty
 * header — Core sees as-absent and denies generically). No local
 * verification happens here: any string the extract-only hook produced is
 * forwarded untouched, except for the base64 framing (see below).
 *
 * Edge framing: HTTP carries the credential base64-encoded (mint RPC returns
 * opaque `bytes`; JSON renders them base64, and the UI stores them verbatim),
 * while Core parses a raw JWT string. The gateway therefore base64-decodes
 * at its edge — the same bytes/base64 discipline as the auth slice
 * (`auth.service.ts` login legs). A non-base64 input fails closed downstream
 * (Core denies generically), never with a gateway-invented error.
 */
export function metadataForJourney(ctx: JourneyCallContext): Metadata {
  const metadata = new Metadata();
  metadata.set('x-request-id', ctx.requestId);
  if (ctx.bearerToken) {
    metadata.set('authorization', `Bearer ${edgeDecode(ctx.bearerToken)}`);
  }
  return metadata;
}

/** Base64 (standard or URL-safe) → UTF-8 JWT string; non-base64 passes through. */
export function edgeDecode(bearer: string): string {
  const normalized = bearer.replace(/-/g, '+').replace(/_/g, '/');
  const padded = normalized + '='.repeat((4 - (normalized.length % 4)) % 4);
  if (!/^[A-Za-z0-9+/=]*$/.test(padded) || padded.length === 0) return bearer;
  let decoded: string;
  try {
    decoded = Buffer.from(padded, 'base64').toString('utf8');
  } catch {
    return bearer;
  }
  // Round-trip guard: real base64 re-encodes to itself; incidental strings
  // ('sentinel-bootstrap-token') decode to binary garbage that must NOT be
  // forwarded (grpc-js rejects illegal metadata characters). Verbatim keeps
  // them failing closed downstream instead of crashing the forward.
  if (Buffer.from(decoded, 'utf8').toString('base64') !== padded) {
    return bearer;
  }
  return decoded;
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
  // Transport failures may carry no code — fail closed as UNAVAILABLE.
  return status.UNAVAILABLE;
}

function toJourneyBackendError(
  method: string,
  ctx: JourneyCallContext,
  err: unknown,
): JourneyBackendError {
  // No per-call deadline option exists on `ClientGrpc` service methods, so
  // the deadline is enforced with rxjs `timeout`: a `TimeoutError` is the
  // client-side equivalent of a grpc-js deadline-exceeded failure.
  if (err instanceof TimeoutError) {
    return new JourneyBackendError(
      status.DEADLINE_EXCEEDED,
      `${method}: deadline exceeded after ${ctx.deadlineMs}ms`,
    );
  }
  const raw = err instanceof Error ? err.message : 'unknown error';
  return new JourneyBackendError(grpcCodeOf(err), `${method}: ${raw}`);
}

function asString(value: unknown): string {
  return typeof value === 'string' ? value : '';
}

function asOptionalString(value: unknown): string | undefined {
  return typeof value === 'string' ? value : undefined;
}

/**
 * Proto `Timestamp` → ISO-8601 string. The transport delivers plain
 * `{seconds, nanos}` objects (never `Date`), so the mapping is explicit
 * rather than a `.toISOString()` call on a mistyped value. Absent stays
 * absent (`''`, preserving the previous `?? ''` REST semantics); a
 * non-finite value fails closed to `''` rather than throwing inside a mapper.
 */
function timestampToIso(value: Timestamp | undefined): string {
  if (value === undefined) {
    return '';
  }
  const seconds =
    typeof value.seconds === 'number' ? value.seconds : Number(value.seconds);
  const nanos =
    typeof value.nanos === 'number' ? value.nanos : Number(value.nanos);
  if (!Number.isFinite(seconds) || !Number.isFinite(nanos)) {
    return '';
  }
  return new Date(seconds * 1000 + nanos / 1_000_000).toISOString();
}

function toRestStatus(statusValue: TenantStatus): RestTenantStatus {
  switch (statusValue) {
    case TenantStatus.TENANT_STATUS_WIZARD_IN_PROGRESS:
      return 'wizard_in_progress';
    case TenantStatus.TENANT_STATUS_PROVISIONING:
      return 'provisioning';
    case TenantStatus.TENANT_STATUS_ACTIVE:
      return 'active';
    case TenantStatus.TENANT_STATUS_PROVISIONING_FAILED:
      return 'provisioning_failed';
    case TenantStatus.TENANT_STATUS_SUSPENDED:
      return 'suspended';
    case TenantStatus.TENANT_STATUS_DELETED:
      return 'deleted';
    case TenantStatus.TENANT_STATUS_ABANDONED:
      return 'abandoned';
    default:
      throw new JourneyBackendError(
        status.INTERNAL,
        `mapStatus: unexpected TenantStatus ${statusValue as number}`,
      );
  }
}

function toRestTenantDetail(tenant: ProtoTenantDetail): RestTenantDetail {
  return {
    id: tenant.id,
    slug: tenant.slug,
    name: tenant.name,
    status: toRestStatus(tenant.status),
    plan: tenant.plan,
    industry: tenant.industry || undefined,
    timezone: tenant.timezone || undefined,
    currency: tenant.currency || undefined,
    website: tenant.website || undefined,
    schema_name: tenant.schemaName,
    created_at: timestampToIso(tenant.createdAt),
    updated_at: timestampToIso(tenant.updatedAt),
  };
}

function toRestStep(step: ProtoProvisioningStep): {
  name: string;
  status: string;
  error?: string;
} {
  return {
    name: step.name,
    status: step.status,
    ...(step.error ? { error: step.error } : {}),
  };
}

function toRestInvitationView(view: ProtoInvitationView): {
  id: string;
  email: string;
  role: string;
  status: string;
  expires_at: string;
  created_at: string;
} {
  return {
    id: view.id,
    email: view.email,
    role: view.role,
    status: view.status,
    expires_at: timestampToIso(view.expiresAt),
    created_at: timestampToIso(view.createdAt),
  };
}

/**
 * NestJS adapter for Core `TenantJourneyService` (TKT-049 adapter pattern:
 * insecure mesh-internal credentials, per-call deadline, request-id/bearer
 * metadata, code-preserving errors, client closed on module destroy).
 *
 * The generic `invoke` dispatch keeps `TenantJourneyService` (and the
 * controller above it) untouched: method strings already match the proto
 * RPC names. Responses are translated from proto (camelCase, numeric
 * status enum) to the frozen REST DTOs (snake_case, wire status strings).
 */
@Injectable()
export class TenantJourneyGrpcBackend
  implements TenantJourneyBackend, OnModuleInit, OnModuleDestroy
{
  private readonly logger = new Logger(TenantJourneyGrpcBackend.name);
  private journey!: TenantJourneyServiceClient;

  constructor(
    @Inject(TENANT_JOURNEY_GRPC_CLIENT) private readonly grpc: ClientGrpc,
  ) {
    const endpoint =
      process.env.TENANT_JOURNEY_GRPC_URL ||
      process.env.CORE_GRPC_URL ||
      DEFAULT_TENANT_JOURNEY_GRPC_URL;
    this.logger.log(`TenantJourney backend target: ${endpoint}`);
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

  invoke<T>(method: string, payload: unknown, ctx: ForwardContext): Promise<T> {
    // Flatten the service-level context to the wire-level call context: the
    // bearer travels as gRPC metadata, never as a payload field.
    const flat: JourneyCallContext = {
      requestId: ctx.requestId,
      bearerToken: ctx.caller.bearerToken,
      idempotencyKey: ctx.idempotencyKey,
      deadlineMs: ctx.deadlineMs,
    };
    switch (method) {
      case 'SlugAvailable':
        return this.slugAvailable(payload, flat) as Promise<T>;
      case 'CreateTenant':
        return this.createTenant(payload, flat) as Promise<T>;
      case 'GetTenant':
        return this.getTenant(payload, flat) as Promise<T>;
      case 'PatchTenant':
        return this.patchTenant(payload, flat) as Promise<T>;
      case 'GetStatus':
        return this.getStatus(payload, flat) as Promise<T>;
      case 'Complete':
        return this.complete(payload, flat) as Promise<T>;
      case 'Retry':
        return this.retry(payload, flat) as Promise<T>;
      case 'CreateInvitation':
        return this.createInvitation(payload, flat) as Promise<T>;
      case 'ListInvitations':
        return this.listInvitations(payload, flat) as Promise<T>;
      default:
        throw new JourneyBackendError(
          status.INTERNAL,
          `invoke: unknown journey method ${method}`,
        );
    }
  }

  private async slugAvailable(
    payload: unknown,
    ctx: JourneyCallContext,
  ): Promise<RestSlugAvailabilityResponse> {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: SlugAvailableRequest = { slug: asString(body['slug']) };
    try {
      const response: SlugAvailableResponse = await firstValueFrom(
        this.journey
          .slugAvailable(request, metadataForJourney(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        slug: response.slug,
        available: response.available,
        ...(response.reservedUntil
          ? { reserved_until: timestampToIso(response.reservedUntil) }
          : {}),
        reservation_ttl: response.reservationTtl,
      };
    } catch (err) {
      throw toJourneyBackendError('SlugAvailable', ctx, err);
    }
  }

  private async createTenant(
    payload: unknown,
    ctx: JourneyCallContext,
  ): Promise<RestCreateTenantResponse> {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: ProtoCreateTenantRequest = {
      name: asString(body['name']),
      slug: asString(body['slug']),
      adminEmail: asString(body['admin_email']),
      industry: asString(body['industry']),
      timezone: asString(body['timezone']),
      currency: asString(body['currency']),
      website: asString(body['website']),
      idempotencyKey: ctx.idempotencyKey ?? '',
      // No local verification in this slice: the gateway never derives the
      // creator identity itself (TKT-052 hook fills that later), so the
      // JWT-derived `actor_user_id` travels empty and Core decides on the
      // forwarded bearer metadata alone.
      actorUserId: '',
    };
    try {
      const response: ProtoCreateTenantResponse = await firstValueFrom(
        this.journey
          .createTenant(request, metadataForJourney(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        id: response.id,
        slug: response.slug,
        name: response.name,
        status: toRestStatus(response.status),
      };
    } catch (err) {
      throw toJourneyBackendError('CreateTenant', ctx, err);
    }
  }

  private async getTenant(
    payload: unknown,
    ctx: JourneyCallContext,
  ): Promise<RestTenantDetail> {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: GetTenantRequest = { slug: asString(body['slug']) };
    try {
      const response = await firstValueFrom(
        this.journey
          .getTenant(request, metadataForJourney(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      if (!response.tenant) {
        throw new JourneyBackendError(
          status.INTERNAL,
          'GetTenant: backend returned no tenant',
        );
      }
      return toRestTenantDetail(response.tenant);
    } catch (err) {
      if (err instanceof JourneyBackendError) {
        throw err;
      }
      throw toJourneyBackendError('GetTenant', ctx, err);
    }
  }

  private async patchTenant(
    payload: unknown,
    ctx: JourneyCallContext,
  ): Promise<RestTenantDetail> {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request = {
      slug: asString(body['slug']),
      name: asOptionalString(body['name']),
      industry: asOptionalString(body['industry']),
      timezone: asOptionalString(body['timezone']),
      currency: asOptionalString(body['currency']),
      website: asOptionalString(body['website']),
      plan: asOptionalString(body['plan']),
    };
    try {
      const response = await firstValueFrom(
        this.journey
          .patchTenant(request, metadataForJourney(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      if (!response.tenant) {
        throw new JourneyBackendError(
          status.INTERNAL,
          'PatchTenant: backend returned no tenant',
        );
      }
      return toRestTenantDetail(response.tenant);
    } catch (err) {
      if (err instanceof JourneyBackendError) {
        throw err;
      }
      throw toJourneyBackendError('PatchTenant', ctx, err);
    }
  }

  private async getStatus(
    payload: unknown,
    ctx: JourneyCallContext,
  ): Promise<RestTenantStatusResponse> {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: GetStatusRequest = { slug: asString(body['slug']) };
    try {
      const response: GetStatusResponse = await firstValueFrom(
        this.journey
          .getStatus(request, metadataForJourney(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        id: response.id,
        slug: response.slug,
        status: toRestStatus(response.status),
        ...(response.steps?.length
          ? { steps: response.steps.map(toRestStep) }
          : {}),
      };
    } catch (err) {
      throw toJourneyBackendError('GetStatus', ctx, err);
    }
  }

  private async complete(
    payload: unknown,
    ctx: JourneyCallContext,
  ): Promise<CompleteTenantResponse> {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: CompleteRequest = {
      slug: asString(body['slug']),
      idempotencyKey: ctx.idempotencyKey ?? '',
    };
    try {
      const response: CompleteResponse = await firstValueFrom(
        this.journey
          .complete(request, metadataForJourney(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        id: response.id,
        slug: response.slug,
        status: toRestStatus(response.status),
      };
    } catch (err) {
      throw toJourneyBackendError('Complete', ctx, err);
    }
  }

  private async retry(
    payload: unknown,
    ctx: JourneyCallContext,
  ): Promise<RetryTenantResponse> {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: RetryRequest = {
      slug: asString(body['slug']),
      idempotencyKey: ctx.idempotencyKey ?? '',
    };
    try {
      const response: RetryResponse = await firstValueFrom(
        this.journey
          .retry(request, metadataForJourney(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        id: response.id,
        slug: response.slug,
        status: toRestStatus(response.status),
      };
    } catch (err) {
      throw toJourneyBackendError('Retry', ctx, err);
    }
  }

  private async createInvitation(
    payload: unknown,
    ctx: JourneyCallContext,
  ): Promise<RestCreateInvitationResponse> {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: CreateInvitationRequest = {
      slug: asString(body['slug']),
      email: asString(body['email']),
      role: asString(body['role']),
      idempotencyKey: ctx.idempotencyKey ?? '',
    };
    try {
      const response: CreateInvitationResponse = await firstValueFrom(
        this.journey
          .createInvitation(request, metadataForJourney(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      if (!response.invitation) {
        throw new JourneyBackendError(
          status.INTERNAL,
          'CreateInvitation: backend returned no invitation',
        );
      }
      return { invitation: toRestInvitationView(response.invitation) };
    } catch (err) {
      if (err instanceof JourneyBackendError) {
        throw err;
      }
      throw toJourneyBackendError('CreateInvitation', ctx, err);
    }
  }

  private async listInvitations(
    payload: unknown,
    ctx: JourneyCallContext,
  ): Promise<RestListInvitationsResponse> {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: ListInvitationsRequest = { slug: asString(body['slug']) };
    try {
      const response: ListInvitationsResponse = await firstValueFrom(
        this.journey
          .listInvitations(request, metadataForJourney(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        invitations: (response.invitations ?? []).map(toRestInvitationView),
      };
    } catch (err) {
      throw toJourneyBackendError('ListInvitations', ctx, err);
    }
  }
}
