import {
  HttpException,
  HttpStatus,
  Inject,
  Injectable,
  Logger,
  Optional,
} from '@nestjs/common';
import type {
  CompleteTenantResponse,
  CreateInvitationRequest,
  CreateInvitationResponse,
  CreateTenantRequest,
  CreateTenantResponse,
  ErrorEnvelope,
  ListInvitationsResponse,
  PatchTenantRequest,
  RetryTenantResponse,
  SlugAvailabilityResponse,
  TenantDetail,
  TenantStatusResponse,
} from './dto';
import type { CallerContext } from './jwt-hook';

/**
 * DI token for the core TenantJourney gRPC backend.
 *
 * TODO(TKT-049-step-3): the `.proto` source has landed in the parallel slice
 * (`proto/csprng/tenant/v1/tenant.proto`, `TenantJourneyService` with RPCs
 * mirroring the frozen REST matrix), but no grpc-js client is generated into
 * `apps/gateway/src/proto` yet — generation (`buf generate`) is that slice's
 * scope and is deliberately untouched here. When the stubs land, provide a
 * `TenantJourneyBackend` adapter built on the generated client — following
 * the existing `SignalProxyService` pattern (`ChannelCredentials`, per-call
 * deadline, Metadata, UNAVAILABLE mapping) — and register it under this
 * token. The controller stays untouched; only this module's providers change.
 * Forward `method` strings below already match the proto RPC names so the
 * adapter is a mechanical translation.
 */
export const TENANT_JOURNEY_BACKEND = 'TENANT_JOURNEY_BACKEND';

/** Per-call deadline for forwarded requests (fail fast, don't hang callers). */
export const FORWARD_DEADLINE_MS = 5000;

/** Forward context attached to every backend invocation. */
export interface ForwardContext {
  requestId: string;
  caller: CallerContext;
  /** Raw Idempotency-Key header (undefined when the client omitted it). */
  idempotencyKey: string | undefined;
  deadlineMs: number;
}

/**
 * Backend seam: one generic invoke per journey operation. The real adapter
 * will translate (method, payload) pairs into typed core gRPC calls.
 */
export interface TenantJourneyBackend {
  invoke<T>(method: string, payload: unknown, ctx: ForwardContext): Promise<T>;
}

/** Build an `ErrorEnvelope` failure for `HttpException`. */
export function toEnvelope(
  code: string,
  message: string,
  requestId: string,
): ErrorEnvelope {
  return { code, message, request_id: requestId };
}

/**
 * Thin translating proxy to the core TenantJourney runtime (TKT-049).
 *
 * The gateway owns NO domain: validation above is boundary-only (fail fast
 * with 4xx), and every state decision lives in core. No silent mocks — while
 * no backend is provided, every forward fails with 503 `upstream_unavailable`
 * (never a fabricated entity), mirroring the Signal-proxy UNAVAILABLE
 * discipline.
 */
@Injectable()
export class TenantJourneyService {
  private readonly logger = new Logger(TenantJourneyService.name);

  constructor(
    @Optional()
    @Inject(TENANT_JOURNEY_BACKEND)
    private readonly backend: TenantJourneyBackend | null = null,
  ) {
    if (!backend) {
      this.logger.warn(
        'No TenantJourneyBackend provided (TODO TKT-049-step-3): ' +
          'all forwards fail with 503 upstream_unavailable until the ' +
          'generated TenantJourney gRPC client is wired.',
      );
    }
  }

  private forward<T>(
    method: string,
    payload: unknown,
    ctx: ForwardContext,
  ): Promise<T> {
    this.logger.log(
      `forward ${method} request_id=${ctx.requestId} ` +
        `auth=${ctx.caller.hasCredentials ? 'bearer' : 'none'} ` +
        `idempotency=${ctx.idempotencyKey ? 'present' : 'absent'}`,
    );
    if (!this.backend) {
      throw new HttpException(
        toEnvelope(
          'upstream_unavailable',
          `core TenantJourney backend unreachable (${method}): gRPC client not yet wired (TODO TKT-049-step-3)`,
          ctx.requestId,
        ),
        HttpStatus.SERVICE_UNAVAILABLE,
      );
    }
    return this.backend.invoke<T>(method, payload, ctx);
  }

  getSlugAvailability(
    slug: string,
    ctx: ForwardContext,
  ): Promise<SlugAvailabilityResponse> {
    return this.forward('SlugAvailable', { slug }, ctx);
  }

  createTenant(
    body: CreateTenantRequest,
    ctx: ForwardContext,
  ): Promise<CreateTenantResponse> {
    return this.forward('CreateTenant', body, ctx);
  }

  getTenant(slug: string, ctx: ForwardContext): Promise<TenantDetail> {
    return this.forward('GetTenant', { slug }, ctx);
  }

  patchTenant(
    slug: string,
    body: PatchTenantRequest,
    ctx: ForwardContext,
  ): Promise<TenantDetail> {
    return this.forward('PatchTenant', { slug, ...body }, ctx);
  }

  getTenantStatus(
    slug: string,
    ctx: ForwardContext,
  ): Promise<TenantStatusResponse> {
    return this.forward('GetStatus', { slug }, ctx);
  }

  completeTenant(
    slug: string,
    ctx: ForwardContext,
  ): Promise<CompleteTenantResponse> {
    return this.forward('Complete', { slug }, ctx);
  }

  retryTenant(slug: string, ctx: ForwardContext): Promise<RetryTenantResponse> {
    return this.forward('Retry', { slug }, ctx);
  }

  createInvitation(
    slug: string,
    body: CreateInvitationRequest,
    ctx: ForwardContext,
  ): Promise<CreateInvitationResponse> {
    return this.forward('CreateInvitation', { slug, ...body }, ctx);
  }

  listInvitations(
    slug: string,
    ctx: ForwardContext,
  ): Promise<ListInvitationsResponse> {
    return this.forward('ListInvitations', { slug }, ctx);
  }
}
