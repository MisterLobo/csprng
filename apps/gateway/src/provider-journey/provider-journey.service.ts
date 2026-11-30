import {
  HttpException,
  HttpStatus,
  Inject,
  Injectable,
  Logger,
  Optional,
} from '@nestjs/common';
import { status } from '@grpc/grpc-js';
import { ProviderJourneyBackendError } from './backends';
import type {
  CreateAvailabilityBlockRequest,
  CreateAvailabilityOverrideRequest,
  DeleteAvailabilityBlockResponse,
  DeleteAvailabilityOverrideResponse,
  ErrorEnvelope,
  GetAvailabilityBlockResponse,
  GetProviderSettingsResponse,
  ListAvailabilityResponse,
  PutProviderSettingsRequest,
  PutProviderSettingsResponse,
  SubmitEvidenceRequest,
  SubmitEvidenceResponse,
  AcceptRedemptionResponse,
  GetIntakeRequirementsResponse,
  ProviderProfile,
  UpdateAvailabilityBlockRequest,
  UpdateAvailabilityOverrideRequest,
} from './dto';

/**
 * DI token for the Core ProviderJourney gRPC backend (TKT-293a).
 *
 * Mirrors `TENANT_JOURNEY_BACKEND`: the generated stubs carry
 * `ProviderJourneyService` (`csprng.provider.v1`), and
 * `ProviderJourneyGrpcBackend` (`backends.ts`) is registered under this
 * token in `ProviderJourneyModule`. Forward `method` strings match the
 * proto RPC names so the adapter stays a mechanical translation. The seam
 * stays generic `invoke(method, payload, ctx)` — no typed per-RPC service
 * methods, same discipline as the tenant-journey surface.
 */
export const PROVIDER_JOURNEY_BACKEND = 'PROVIDER_JOURNEY_BACKEND';

/** Per-call deadline for forwarded requests (fail fast, don't hang callers). */
export const FORWARD_DEADLINE_MS = 5000;

/**
 * Auth/metadata carried to every backend invocation (TKT-293a §3).
 *
 * `bearerToken` travels as downstream `authorization` metadata (never
 * verified locally — Core decides). `x-app-slug`,
 * `x-invite-token`, `x-idempotency-key` are carried even though the
 * wave-1 routes do not yet set them, so the seam stays uniform.
 * (The former `x-enroll-audience` forwarding was removed by TKT-335:
 * Core derives the principal role from the tenant-local membership
 * row, never from a client-presented hint.)
 * The token value is never logged.
 */
export interface ProviderJourneyCallContext {
  requestId: string;
  bearerToken: string | undefined;
  /** Middleware-resolved tenant UUID for `x-tenant-id` (TKT-331c, ADR-040 D2a). Never a caller value. */
  tenantId?: string | undefined;
  /** Host-derived tenant slug for `x-tenant-slug` (TKT-332). Never a caller value. */
  tenantSlug?: string | undefined;
  appSlug?: string | undefined;
  inviteToken?: string | undefined;
  idempotencyKey?: string | undefined;
  deadlineMs: number;
}

/**
 * Backend seam: one generic invoke per provider-journey operation. The
 * gRPC adapter translates (method, payload) pairs into typed Core calls.
 */
export interface ProviderJourneyBackend {
  invoke<T>(
    method: string,
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ): Promise<T>;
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
 * Thin translating proxy to Core `ProviderJourneyService` (TKT-293a).
 *
 * The gateway owns NO domain: every state decision (role, membership
 * state, vertical, eligibility, bookability) lives in Core. No silent
 * mocks — while no backend is provided, every forward fails with
 * 503 `upstream_unavailable` (never a fabricated entity), mirroring
 * the tenant-journey precedent (`tenant-journey.service.ts:119-128`).
 *
 * Downstream bodies are never relayed: every failure is normalized to
 * the gateway envelope `{code, message, request_id?}` via the §3 status
 * table. Downstream code + detail ride along as `cause` (preserved
 * distinctly) while the HTTP body stays generic.
 */
@Injectable()
export class ProviderJourneyService {
  private readonly logger = new Logger(ProviderJourneyService.name);

  constructor(
    @Optional()
    @Inject(PROVIDER_JOURNEY_BACKEND)
    private readonly backend: ProviderJourneyBackend | null = null,
  ) {
    if (!backend) {
      this.logger.warn(
        'No ProviderJourneyBackend provided: ' +
          'all forwards fail with 503 upstream_unavailable until a ' +
          'ProviderJourneyBackend is wired under PROVIDER_JOURNEY_BACKEND.',
      );
    }
  }

  private forward<T>(
    method: string,
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ): Promise<T> {
    const started = Date.now();
    this.logger.log(
      `forward ${method} request_id=${ctx.requestId} ` +
        `auth=${ctx.bearerToken ? 'bearer' : 'none'} ` +
        `idempotency=${ctx.idempotencyKey ? 'present' : 'absent'}`,
    );
    if (!this.backend) {
      throw new HttpException(
        toEnvelope(
          'upstream_unavailable',
          `core ProviderJourney backend unreachable (${method}): no backend wired under PROVIDER_JOURNEY_BACKEND`,
          ctx.requestId,
        ),
        HttpStatus.SERVICE_UNAVAILABLE,
      );
    }
    try {
      const out = this.backend.invoke<T>(method, payload, ctx);
      return out.catch((err: unknown) => {
        throw this.mapError(method, ctx, err, started);
      });
    } catch (err) {
      throw this.mapError(method, ctx, err, started);
    }
  }

  /**
   * Fail-closed status mapping (TKT-293a §3). A downstream body is never
   * relayed: every branch returns a generic gateway envelope. Anything
   * outside the table (incl. INTERNAL/DATA_LOSS/unknown codes and
   * transport failures without a code) maps to 502 `upstream_error`.
   */
  private mapError(
    method: string,
    ctx: ProviderJourneyCallContext,
    err: unknown,
    started: number,
  ): unknown {
    if (!(err instanceof ProviderJourneyBackendError)) {
      throw err;
    }
    const codeName = status[err.grpcCode] ?? String(err.grpcCode);
    this.logger.warn(
      `forward ${method} request_id=${ctx.requestId} outcome=backend_error ` +
        `code=${codeName} latency_ms=${Date.now() - started}`,
    );
    const requestId = ctx.requestId;
    switch (err.grpcCode) {
      case status.UNAUTHENTICATED:
        throw new HttpException(
          toEnvelope('invalid_or_expired', 'Authentication failed', requestId),
          HttpStatus.UNAUTHORIZED,
          { cause: err },
        );
      case status.PERMISSION_DENIED:
        throw new HttpException(
          toEnvelope('permission_denied', 'Permission denied', requestId),
          HttpStatus.FORBIDDEN,
          { cause: err },
        );
      case status.INVALID_ARGUMENT:
        throw new HttpException(
          toEnvelope(
            'invalid_argument',
            'Invalid provider journey request',
            requestId,
          ),
          HttpStatus.BAD_REQUEST,
          { cause: err },
        );
      case status.NOT_FOUND:
        throw new HttpException(
          toEnvelope('not_found', 'Not found', requestId),
          HttpStatus.NOT_FOUND,
          { cause: err },
        );
      case status.ALREADY_EXISTS:
        throw new HttpException(
          toEnvelope('already_exists', 'Already exists', requestId),
          HttpStatus.CONFLICT,
          { cause: err },
        );
      case status.ABORTED:
        throw new HttpException(
          toEnvelope('conflict', 'Conflict', requestId),
          HttpStatus.CONFLICT,
          { cause: err },
        );
      case status.FAILED_PRECONDITION:
        throw new HttpException(
          toEnvelope('unprocessable', 'Unprocessable', requestId),
          HttpStatus.UNPROCESSABLE_ENTITY,
          { cause: err },
        );
      case status.UNAVAILABLE:
      case status.DEADLINE_EXCEEDED:
        throw new HttpException(
          toEnvelope(
            'upstream_unavailable',
            'ProviderJourney backend unreachable',
            requestId,
          ),
          HttpStatus.SERVICE_UNAVAILABLE,
          { cause: err },
        );
      default:
        throw new HttpException(
          toEnvelope(
            'upstream_error',
            'ProviderJourney backend error',
            requestId,
          ),
          HttpStatus.BAD_GATEWAY,
          { cause: err },
        );
    }
  }

  listAvailability(
    ctx: ProviderJourneyCallContext,
  ): Promise<ListAvailabilityResponse> {
    return this.forward('ListAvailability', {}, ctx);
  }

  getProviderSettings(
    ctx: ProviderJourneyCallContext,
  ): Promise<GetProviderSettingsResponse> {
    return this.forward('GetProviderSettings', {}, ctx);
  }

  putProviderSettings(
    body: PutProviderSettingsRequest,
    ctx: ProviderJourneyCallContext,
  ): Promise<PutProviderSettingsResponse> {
    return this.forward('PutProviderSettings', body, ctx);
  }

  createAvailabilityBlock(
    body: CreateAvailabilityBlockRequest,
    ctx: ProviderJourneyCallContext,
  ): Promise<{ block: GetAvailabilityBlockResponse['block'] }> {
    return this.forward('CreateAvailabilityBlock', body, ctx);
  }

  getAvailabilityBlock(
    id: string,
    ctx: ProviderJourneyCallContext,
  ): Promise<GetAvailabilityBlockResponse> {
    return this.forward('GetAvailabilityBlock', { id }, ctx);
  }

  updateAvailabilityBlock(
    id: string,
    body: UpdateAvailabilityBlockRequest,
    ctx: ProviderJourneyCallContext,
  ): Promise<GetAvailabilityBlockResponse> {
    return this.forward('UpdateAvailabilityBlock', { id, ...body }, ctx);
  }

  deleteAvailabilityBlock(
    id: string,
    ctx: ProviderJourneyCallContext,
  ): Promise<DeleteAvailabilityBlockResponse> {
    return this.forward('DeleteAvailabilityBlock', { id }, ctx);
  }

  createAvailabilityOverride(
    body: CreateAvailabilityOverrideRequest,
    ctx: ProviderJourneyCallContext,
  ): Promise<{ override: import('./dto').AvailabilityOverride }> {
    return this.forward('CreateAvailabilityOverride', body, ctx);
  }

  updateAvailabilityOverride(
    id: string,
    body: UpdateAvailabilityOverrideRequest,
    ctx: ProviderJourneyCallContext,
  ): Promise<{ override: import('./dto').AvailabilityOverride }> {
    return this.forward('UpdateAvailabilityOverride', { id, ...body }, ctx);
  }

  deleteAvailabilityOverride(
    id: string,
    ctx: ProviderJourneyCallContext,
  ): Promise<DeleteAvailabilityOverrideResponse> {
    return this.forward('DeleteAvailabilityOverride', { id }, ctx);
  }

  /**
   * Submit the no-token intake evidence bundle (TKT-293e).
   *
   * Forwards exactly the `{evidence}` map on the generic `invoke` seam —
   * extra top-level body keys never reach the backend (the controller
   * already narrows the body; this picks the map again so the seam's
   * payload is exactly `{evidence}` regardless of caller). The caller's
   * context carries `bearerToken: undefined` (no bearer on this route),
   * so the adapter sets `x-request-id` and omits `authorization`
   * entirely. No policy lives here: which keys are required is Core's.
   */
  submitEvidence(
    body: SubmitEvidenceRequest,
    ctx: ProviderJourneyCallContext,
  ): Promise<SubmitEvidenceResponse> {
    return this.forward(
      'SubmitEvidence',
      { email: body.email, evidence: body.evidence },
      ctx,
    );
  }

  /**
   * Redeem one provider redemption token (TKT-331i).
   *
   * Forwards `{token, record}` on the generic `invoke` seam — the
   * bare token travels only in the path-derived argument and the
   * OPAQUE record only in the body; neither is ever logged (the
   * service log records the method + request id only). The
   * caller's context carries `bearerToken: undefined`
   * (token-as-credential, anonymous branch). Success is
   * `{accepted: true}`; Core's generic refusal passes through
   * `mapError` as the one generic shape.
   */
  acceptRedemption(
    token: string,
    record: string,
    ctx: ProviderJourneyCallContext,
  ): Promise<AcceptRedemptionResponse> {
    return this.forward('AcceptRedemption', { token, record }, ctx);
  }

  /**
   * Read the platform-default intake requirement list (TKT-293i).
   *
   * No query params, no gateway-side policy, no second error
   * parser: the `{}` payload carries no caller-supplied tenancy
   * or vertical, and the landed `mapError` envelope applies on
   * failure (a missing backend is 503 `upstream_unavailable`
   * via `forward`). The caller's context carries
   * `bearerToken: undefined` (no bearer on this route), so the
   * adapter sets `x-request-id` and omits `authorization`.
   */
  getIntakeRequirements(
    ctx: ProviderJourneyCallContext,
  ): Promise<GetIntakeRequirementsResponse> {
    return this.forward('GetIntakeRequirements', {}, ctx);
  }

  /**
   * Read the caller's own provider profile (TKT-331j wave-2
   * transport). Authenticated: tenant + provider derived Core-side
   * from the bearer; the gateway forwards the bearer as metadata
   * and never supplies a tenant or provider id.
   */
  getProfile(ctx: ProviderJourneyCallContext): Promise<ProviderProfile> {
    return this.forward('GetProviderProfile', {}, ctx);
  }

  /**
   * Upsert the caller's own provider profile (TKT-331j; session price
   * added by TKT-293k).
   *
   * TKT-293k P10: the JSON null -> wire clear-flag translation and the
   * integer/range guard run HERE, before `forward`/`backend.invoke`, so a
   * refusal makes NO upstream call and is observable by the controller
   * spec (which mocks `backend.invoke`). The guard is load-bearing: the
   * gateway's protobufjs int32 encoding (`d.prop | 0`) would otherwise
   * wrap 4294967296 to 0 = FREE (a money fail-open) and truncate floats.
   */
  saveProfile(
    body: ProviderProfile,
    ctx: ProviderJourneyCallContext,
  ): Promise<ProviderProfile> {
    const price = body.session_price_minor;
    const payload: Record<string, unknown> = { ...body };
    if (price === null) {
      // Explicit unset: the request-only clear flag carries it (proto3
      // optional scalars collapse JSON null at the proto-loader boundary).
      delete payload['session_price_minor'];
      payload['unset_session_price'] = true;
    } else if (price !== undefined) {
      if (
        typeof price !== 'number' ||
        !Number.isInteger(price) ||
        price < 0 ||
        price > 2147483647
      ) {
        throw new HttpException(
          toEnvelope(
            'invalid_argument',
            'session_price_minor must be an integer between 0 and 2147483647',
            ctx.requestId,
          ),
          HttpStatus.BAD_REQUEST,
        );
      }
    }
    return this.forward('SaveProviderProfile', payload, ctx);
  }
}
