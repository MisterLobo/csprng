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
import type { Request } from 'express';
import { tenantMetadataFor } from '../tenant-context.middleware';
import {
  PROVIDER_JOURNEY_SERVICE_NAME,
  type AvailabilityBlock as ProtoAvailabilityBlock,
  type AvailabilityOverride as ProtoAvailabilityOverride,
  type CreateAvailabilityBlockRequest as ProtoCreateBlockRequest,
  type CreateAvailabilityBlockResponse as ProtoCreateBlockResponse,
  type CreateAvailabilityOverrideRequest as ProtoCreateOverrideRequest,
  type CreateAvailabilityOverrideResponse as ProtoCreateOverrideResponse,
  type DeleteAvailabilityBlockRequest as ProtoDeleteBlockRequest,
  type DeleteAvailabilityBlockResponse as ProtoDeleteBlockResponse,
  type DeleteAvailabilityOverrideRequest as ProtoDeleteOverrideRequest,
  type DeleteAvailabilityOverrideResponse as ProtoDeleteOverrideResponse,
  type GetAvailabilityBlockRequest as ProtoGetBlockRequest,
  type GetAvailabilityBlockResponse as ProtoGetBlockResponse,
  type ProviderJourneyServiceClient,
  type ProviderSettings as ProtoProviderSettings,
  type PutProviderSettingsRequest as ProtoPutSettingsRequest,
  type PutProviderSettingsResponse as ProtoPutSettingsResponse,
  type SubmitEvidenceRequest as ProtoSubmitEvidenceRequest,
  type SubmitEvidenceResponse as ProtoSubmitEvidenceResponse,
  type AcceptRedemptionRequest as ProtoAcceptRedemptionRequest,
  type AcceptRedemptionResponse as ProtoAcceptRedemptionResponse,
  type GetIntakeRequirementsResponse as ProtoGetIntakeRequirementsResponse,
  type GetProviderProfileRequest as ProtoGetProfileRequest,
  type ProviderProfileResponse as ProtoProviderProfileResponse,
  type SaveProviderProfileRequest as ProtoSaveProfileRequest,
  type UpdateAvailabilityBlockRequest as ProtoUpdateBlockRequest,
  type UpdateAvailabilityBlockResponse as ProtoUpdateBlockResponse,
  type UpdateAvailabilityOverrideRequest as ProtoUpdateOverrideRequest,
  type UpdateAvailabilityOverrideResponse as ProtoUpdateOverrideResponse,
} from '../proto/csprng/provider/v1/provider';
import type {
  AvailabilityBlock,
  AvailabilityOverride,
  ProviderProfile,
  ProviderSettings,
  SubmitEvidenceRequest,
  SubmitEvidenceResponse,
  AcceptRedemptionResponse,
  GetIntakeRequirementsResponse,
} from './dto';
import type { ProviderJourneyCallContext } from './provider-journey.service';

/**
 * ProviderJourney gRPC backend seam (TKT-293a).
 *
 * Mirrors the `TenantJourneyGrpcBackend` adapter pattern on the generated
 * `ProviderJourneyService` Observable stub: insecure mesh-internal
 * credentials, per-call 5s deadline, `x-request-id`/bearer `Metadata`,
 * code-preserving errors. Proxy-only: no policy, no JWT state, no local
 * verification — the presented bearer is forwarded as downstream
 * `authorization` metadata verbatim and Core decides.
 *
 * Where the endpoint is unreachable the call still fails closed —
 * transport failures map to `UNAVAILABLE` and the service translates
 * that to 503 `upstream_unavailable`, never mock success.
 */

/** `ClientsModule` token for the Core `ProviderJourneyService` gRPC client. */
export const PROVIDER_JOURNEY_GRPC_CLIENT = 'PROVIDER_JOURNEY_GRPC_CLIENT';

/** Default Core endpoint (journey RPCs served mesh-internally on `:50051`). */
export const DEFAULT_PROVIDER_JOURNEY_GRPC_URL = 'localhost:50051';

/**
 * Downstream failure with the gRPC canonical code and the backend's
 * machine detail preserved distinctly. The service chains this as the
 * `cause` of the generic upstream HTTP error, so HTTP bodies stay
 * generic while the downstream distinction is never collapsed.
 */
export class ProviderJourneyBackendError extends Error {
  readonly grpcCode: status;
  readonly detail: string;

  constructor(grpcCode: status, detail: string) {
    super(
      `provider journey backend failed (code=${status[grpcCode] ?? grpcCode})`,
    );
    this.name = 'ProviderJourneyBackendError';
    this.grpcCode = grpcCode;
    this.detail = detail;
  }
}

/**
 * Downstream gRPC metadata for one forwarded call. The bearer is attached
 * when present and omitted entirely when absent (never an empty header).
 * Request-id travels as `x-request-id`; the companion keys travel when
 * present. No local verification happens here.
 *
 * Forced tenancy (TKT-331c, ADR-040 D2a): the resolved tenant is merged
 * via `tenantMetadataFor` LAST, immediately before return, so the
 * resolved value always wins. `tenantMetadataFor` reads only
 * `req.tenantId` — never a caller-supplied `x-tenant-id` header — so a
 * caller value can never survive this seam. When no typed request is
 * threaded through, the validated `ctx.tenantId` is the fallback source;
 * a missing resolved tenant yields no `x-tenant-id` at all (Core denies
 * generically, never forwards a partial tenancy).
 */
export function metadataForProviderJourney(
  ctx: ProviderJourneyCallContext,
  req?: Request,
): Metadata {
  const metadata = new Metadata();
  metadata.set('x-request-id', ctx.requestId);
  if (ctx.bearerToken) {
    metadata.set('authorization', `Bearer ${ctx.bearerToken}`);
  }
  if (ctx.appSlug) {
    metadata.set('x-app-slug', ctx.appSlug);
  }
  if (ctx.inviteToken) {
    metadata.set('x-invite-token', ctx.inviteToken);
  }
  if (ctx.idempotencyKey) {
    metadata.set('x-idempotency-key', ctx.idempotencyKey);
  }
  const tenantEntries = req
    ? tenantMetadataFor(req)
    : tenantMetadataFor({ tenantId: ctx.tenantId } as unknown as Request);
  for (const [key, value] of Object.entries(tenantEntries)) {
    metadata.set(key, value);
  }
  // TKT-332: the Host-derived slug travels on its own key, set
  // LAST (overwrite-last) from ctx.tenantSlug only — never from a
  // caller header, which is never read here.
  if (ctx.tenantSlug) {
    metadata.set('x-tenant-slug', ctx.tenantSlug);
  }
  return metadata;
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

function toProviderJourneyBackendError(
  method: string,
  ctx: ProviderJourneyCallContext,
  err: unknown,
): ProviderJourneyBackendError {
  if (err instanceof TimeoutError) {
    return new ProviderJourneyBackendError(
      status.DEADLINE_EXCEEDED,
      `${method}: deadline exceeded after ${ctx.deadlineMs}ms`,
    );
  }
  const raw = err instanceof Error ? err.message : 'unknown error';
  return new ProviderJourneyBackendError(grpcCodeOf(err), `${method}: ${raw}`);
}

function asString(value: unknown): string {
  return typeof value === 'string' ? value : '';
}

function asNumber(value: unknown): number {
  return typeof value === 'number' ? value : 0;
}

function asBoolean(value: unknown): boolean {
  return typeof value === 'boolean' ? value : false;
}

function asOptionalString(value: unknown): string | undefined {
  return typeof value === 'string' ? value : undefined;
}

function toRestBlock(block: ProtoAvailabilityBlock): AvailabilityBlock {
  return {
    id: block.id,
    name: block.name,
    day_of_week: block.dayOfWeek,
    start_local: block.startLocal,
    end_local: block.endLocal,
    timezone: block.timezone,
    buffer_minutes: block.bufferMinutes,
    is_active: block.isActive,
  };
}

function toRestOverride(ov: ProtoAvailabilityOverride): AvailabilityOverride {
  return {
    id: ov.id,
    start_date: ov.startDate,
    end_date: ov.endDate,
    ...(ov.startLocal ? { start_local: ov.startLocal } : {}),
    ...(ov.endLocal ? { end_local: ov.endLocal } : {}),
    timezone: ov.timezone,
    is_blocking: ov.isBlocking,
    ...(ov.reason ? { reason: ov.reason } : {}),
  };
}

function toRestSettings(s: ProtoProviderSettings): ProviderSettings {
  return {
    slot_duration_minutes: s.slotDurationMinutes,
    booking_pending_timeout_minutes: s.bookingPendingTimeoutMinutes,
    confirmation_timeout_hours: s.confirmationTimeoutHours,
    timezone: s.timezone,
  };
}

/** Proto profile response -> REST ProviderProfile (avatar_url <-> Avatar). */
function toRestProfile(p: ProtoProviderProfileResponse): ProviderProfile {
  return {
    display_name: p.displayName,
    bio: p.bio,
    avatar_url: p.avatarUrl,
    service_types: p.serviceTypes ?? [],
    timezone: p.timezone,
    // TKT-293k: an absent response field is unset (null); a present 0
    // stays 0 = free. The distinction is the R2/R9 money contract.
    session_price_minor: p.sessionPriceMinor ?? null,
  };
}

/**
 * Tot-inform for the service-layer generic `invoke` dispatch. Kept for the
 * adapter below; service `forward` maps method strings to this dispatch.
 */
export function providerJourneyMethodNames(): string[] {
  return [
    'ListAvailability',
    'GetProviderSettings',
    'PutProviderSettings',
    'CreateAvailabilityBlock',
    'GetAvailabilityBlock',
    'UpdateAvailabilityBlock',
    'DeleteAvailabilityBlock',
    'CreateAvailabilityOverride',
    'UpdateAvailabilityOverride',
    'DeleteAvailabilityOverride',
    'SubmitEvidence',
    'AcceptRedemption',
    'GetIntakeRequirements',
    'GetProviderProfile',
    'SaveProviderProfile',
  ];
}

/**
 * NestJS adapter for Core `ProviderJourneyService`. Method strings match
 * the proto RPC names; responses are translated from proto (camelCase)
 * to the REST DTOs (snake_case).
 */
@Injectable()
export class ProviderJourneyGrpcBackend
  implements OnModuleInit, OnModuleDestroy
{
  private readonly logger = new Logger(ProviderJourneyGrpcBackend.name);
  private journey!: ProviderJourneyServiceClient;

  constructor(
    @Inject(PROVIDER_JOURNEY_GRPC_CLIENT) private readonly grpc: ClientGrpc,
  ) {
    const endpoint =
      process.env.PROVIDER_JOURNEY_GRPC_URL ||
      process.env.CORE_GRPC_URL ||
      DEFAULT_PROVIDER_JOURNEY_GRPC_URL;
    this.logger.log(`ProviderJourney backend target: ${endpoint}`);
  }

  onModuleInit() {
    this.journey = this.grpc.getService<ProviderJourneyServiceClient>(
      PROVIDER_JOURNEY_SERVICE_NAME,
    );
  }

  onModuleDestroy() {
    this.grpc
      .getClientByServiceName<{ close(): void }>(PROVIDER_JOURNEY_SERVICE_NAME)
      .close();
  }

  invoke<T>(
    method: string,
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ): Promise<T> {
    switch (method) {
      case 'ListAvailability':
        return this.listAvailability(payload, ctx) as Promise<T>;
      case 'GetProviderSettings':
        return this.getProviderSettings(payload, ctx) as Promise<T>;
      case 'PutProviderSettings':
        return this.putProviderSettings(payload, ctx) as Promise<T>;
      case 'CreateAvailabilityBlock':
        return this.createAvailabilityBlock(payload, ctx) as Promise<T>;
      case 'GetAvailabilityBlock':
        return this.getAvailabilityBlock(payload, ctx) as Promise<T>;
      case 'UpdateAvailabilityBlock':
        return this.updateAvailabilityBlock(payload, ctx) as Promise<T>;
      case 'DeleteAvailabilityBlock':
        return this.deleteAvailabilityBlock(payload, ctx) as Promise<T>;
      case 'CreateAvailabilityOverride':
        return this.createAvailabilityOverride(payload, ctx) as Promise<T>;
      case 'UpdateAvailabilityOverride':
        return this.updateAvailabilityOverride(payload, ctx) as Promise<T>;
      case 'DeleteAvailabilityOverride':
        return this.deleteAvailabilityOverride(payload, ctx) as Promise<T>;
      case 'SubmitEvidence':
        return this.submitEvidence(payload, ctx) as Promise<T>;
      case 'AcceptRedemption':
        return this.acceptRedemption(payload, ctx) as Promise<T>;
      case 'GetIntakeRequirements':
        return this.getIntakeRequirements(payload, ctx) as Promise<T>;
      case 'GetProviderProfile':
        return this.getProviderProfile(payload, ctx) as Promise<T>;
      case 'SaveProviderProfile':
        return this.saveProviderProfile(payload, ctx) as Promise<T>;
      default:
        throw new ProviderJourneyBackendError(
          status.INTERNAL,
          `invoke: unknown provider journey method ${method}`,
        );
    }
  }

  private async call<R>(
    method: string,
    ctx: ProviderJourneyCallContext,
    action: (metadata: Metadata) => Promise<R>,
  ): Promise<R> {
    try {
      return await action(metadataForProviderJourney(ctx));
    } catch (err) {
      if (err instanceof ProviderJourneyBackendError) {
        throw err;
      }
      throw toProviderJourneyBackendError(method, ctx, err);
    }
  }

  private async listAvailability(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ) {
    void payload;
    return this.call('ListAvailability', ctx, async (metadata) => {
      const response = await firstValueFrom(
        this.journey
          .listAvailability({}, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        blocks: (response.blocks ?? []).map(toRestBlock),
        overrides: (response.overrides ?? []).map(toRestOverride),
        ...(response.settings
          ? { settings: toRestSettings(response.settings) }
          : {}),
      };
    });
  }

  private async getProviderSettings(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ) {
    void payload;
    return this.call('GetProviderSettings', ctx, async (metadata) => {
      const response = await firstValueFrom(
        this.journey
          .getProviderSettings({}, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      if (!response.settings) {
        throw new ProviderJourneyBackendError(
          status.INTERNAL,
          'GetProviderSettings: backend returned no settings',
        );
      }
      return { settings: toRestSettings(response.settings) };
    });
  }

  private async putProviderSettings(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ) {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: ProtoPutSettingsRequest = {
      slotDurationMinutes: asNumber(body['slot_duration_minutes']),
      bookingPendingTimeoutMinutes: asNumber(
        body['booking_pending_timeout_minutes'],
      ),
      confirmationTimeoutHours: asNumber(body['confirmation_timeout_hours']),
      timezone: asString(body['timezone']),
    };
    return this.call('PutProviderSettings', ctx, async (metadata) => {
      const response: ProtoPutSettingsResponse = await firstValueFrom(
        this.journey
          .putProviderSettings(request, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      if (!response.settings) {
        throw new ProviderJourneyBackendError(
          status.INTERNAL,
          'PutProviderSettings: backend returned no settings',
        );
      }
      return { settings: toRestSettings(response.settings) };
    });
  }

  private async createAvailabilityBlock(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ) {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: ProtoCreateBlockRequest = {
      name: asString(body['name']),
      dayOfWeek: asNumber(body['day_of_week']),
      startLocal: asString(body['start_local']),
      endLocal: asString(body['end_local']),
      timezone: asString(body['timezone']),
      bufferMinutes: asNumber(body['buffer_minutes']),
      isActive: asBoolean(body['is_active']),
    };
    return this.call('CreateAvailabilityBlock', ctx, async (metadata) => {
      const response: ProtoCreateBlockResponse = await firstValueFrom(
        this.journey
          .createAvailabilityBlock(request, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      if (!response.block) {
        throw new ProviderJourneyBackendError(
          status.INTERNAL,
          'CreateAvailabilityBlock: backend returned no block',
        );
      }
      return { block: toRestBlock(response.block) };
    });
  }

  private async getAvailabilityBlock(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ) {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: ProtoGetBlockRequest = { blockId: asString(body['id']) };
    return this.call('GetAvailabilityBlock', ctx, async (metadata) => {
      const response: ProtoGetBlockResponse = await firstValueFrom(
        this.journey
          .getAvailabilityBlock(request, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      if (!response.block) {
        throw new ProviderJourneyBackendError(
          status.INTERNAL,
          'GetAvailabilityBlock: backend returned no block',
        );
      }
      return { block: toRestBlock(response.block) };
    });
  }

  private async updateAvailabilityBlock(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ) {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: ProtoUpdateBlockRequest = {
      blockId: asString(body['id']),
      name: asString(body['name']),
      dayOfWeek: asNumber(body['day_of_week']),
      startLocal: asString(body['start_local']),
      endLocal: asString(body['end_local']),
      timezone: asString(body['timezone']),
      bufferMinutes: asNumber(body['buffer_minutes']),
      isActive: asBoolean(body['is_active']),
    };
    return this.call('UpdateAvailabilityBlock', ctx, async (metadata) => {
      const response: ProtoUpdateBlockResponse = await firstValueFrom(
        this.journey
          .updateAvailabilityBlock(request, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      if (!response.block) {
        throw new ProviderJourneyBackendError(
          status.INTERNAL,
          'UpdateAvailabilityBlock: backend returned no block',
        );
      }
      return { block: toRestBlock(response.block) };
    });
  }

  private async deleteAvailabilityBlock(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ) {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: ProtoDeleteBlockRequest = { blockId: asString(body['id']) };
    return this.call('DeleteAvailabilityBlock', ctx, async (metadata) => {
      const response: ProtoDeleteBlockResponse = await firstValueFrom(
        this.journey
          .deleteAvailabilityBlock(request, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return { deleted: response.deleted };
    });
  }

  private async createAvailabilityOverride(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ) {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: ProtoCreateOverrideRequest = {
      startDate: asString(body['start_date']),
      endDate: asString(body['end_date']),
      startLocal: asOptionalString(body['start_local']),
      endLocal: asOptionalString(body['end_local']),
      timezone: asString(body['timezone']),
      isBlocking: asBoolean(body['is_blocking']),
      reason: asOptionalString(body['reason']),
    };
    return this.call('CreateAvailabilityOverride', ctx, async (metadata) => {
      const response: ProtoCreateOverrideResponse = await firstValueFrom(
        this.journey
          .createAvailabilityOverride(request, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      if (!response.override) {
        throw new ProviderJourneyBackendError(
          status.INTERNAL,
          'CreateAvailabilityOverride: backend returned no override',
        );
      }
      return { override: toRestOverride(response.override) };
    });
  }

  private async updateAvailabilityOverride(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ) {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: ProtoUpdateOverrideRequest = {
      overrideId: asString(body['id']),
      startDate: asString(body['start_date']),
      endDate: asString(body['end_date']),
      startLocal: asOptionalString(body['start_local']),
      endLocal: asOptionalString(body['end_local']),
      timezone: asString(body['timezone']),
      isBlocking: asBoolean(body['is_blocking']),
      reason: asOptionalString(body['reason']),
    };
    return this.call('UpdateAvailabilityOverride', ctx, async (metadata) => {
      const response: ProtoUpdateOverrideResponse = await firstValueFrom(
        this.journey
          .updateAvailabilityOverride(request, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      if (!response.override) {
        throw new ProviderJourneyBackendError(
          status.INTERNAL,
          'UpdateAvailabilityOverride: backend returned no override',
        );
      }
      return { override: toRestOverride(response.override) };
    });
  }

  private async deleteAvailabilityOverride(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ) {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: ProtoDeleteOverrideRequest = {
      overrideId: asString(body['id']),
    };
    return this.call('DeleteAvailabilityOverride', ctx, async (metadata) => {
      const response: ProtoDeleteOverrideResponse = await firstValueFrom(
        this.journey
          .deleteAvailabilityOverride(request, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return { deleted: response.deleted };
    });
  }

  /**
   * `SubmitEvidence` on `csprng.provider.v1` (TKT-293e, renamed in
   * TKT-331c): forwards exactly the `{evidence}` map and converts the
   * generated proto response field `submissionId` → REST
   * `submission_id`, mirroring `toRestBlock`/`toRestSettings`. The
   * caller's context carries no bearer, so
   * `metadataForProviderJourney` sets `x-request-id` plus the forced
   * `x-tenant-id` and omits `authorization` entirely.
   */
  private async submitEvidence(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ): Promise<SubmitEvidenceResponse> {
    const body = (payload ?? {}) as SubmitEvidenceRequest;
    const request: ProtoSubmitEvidenceRequest = {
      email: body.email,
      evidence: body.evidence ?? {},
    };
    return this.call('SubmitEvidence', ctx, async (metadata) => {
      const response: ProtoSubmitEvidenceResponse = await firstValueFrom(
        this.journey
          .submitEvidence(request, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        submission_id: response.submissionId,
        // Auto-release only (user ruling, TKT-331 parent): the
        // minted token rides the same response; empty on the
        // general path, so the field is omitted there and that
        // response is byte-unchanged.
        ...(response.redemptionToken
          ? { redemption_token: response.redemptionToken }
          : {}),
      };
    });
  }

  /**
   * `AcceptRedemption` on `csprng.provider.v1` (TKT-331i): forwards
   * the bare token from the path and the OPAQUE record from the
   * body. The record arrives base64-framed on the REST edge and is
   * decoded to bytes here (same edge framing as the auth slice and
   * the tenant-journey accept); an absent/empty record decodes to
   * zero bytes so Core's record-less refusal applies unchanged.
   * The token is never logged — the caller's context carries
   * `bearerToken: undefined` (token-as-credential, anonymous
   * branch), so the adapter sets `x-request-id` plus the forced
   * `x-tenant-slug` and omits `authorization` entirely. Success is
   * the single `{accepted}` shape; every refusal passes through
   * the service layer's generic envelope.
   */
  private async acceptRedemption(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ): Promise<AcceptRedemptionResponse> {
    const body = (payload ?? {}) as Record<string, unknown>;
    const record = asString(body['record']);
    const request: ProtoAcceptRedemptionRequest = {
      redemptionToken: asString(body['token']),
      record: record ? Buffer.from(record, 'base64') : new Uint8Array(0),
    };
    return this.call('AcceptRedemption', ctx, async (metadata) => {
      const response: ProtoAcceptRedemptionResponse = await firstValueFrom(
        this.journey
          .acceptRedemption(request, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return { accepted: response.accepted };
    });
  }

  /**
   * `GetIntakeRequirements` on `csprng.provider.v1` (TKT-293i):
   * forwards `{}` (no caller-supplied tenancy or vertical) and
   * converts the proto response verbatim to the snake_case
   * `GetIntakeRequirementsResponse` DTO — no key inspection,
   * rename, or filter beyond the adapter's existing
   * camelCase field mapping (the proto fields are already
   * snake_case names in ts-proto output).
   */
  private async getIntakeRequirements(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ): Promise<GetIntakeRequirementsResponse> {
    void payload;
    return this.call('GetIntakeRequirements', ctx, async (metadata) => {
      const response: ProtoGetIntakeRequirementsResponse = await firstValueFrom(
        this.journey
          .getIntakeRequirements({}, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return {
        vertical: response.vertical,
        requirements: (response.requirements ?? []).map((r) => ({
          key: r.key,
          label: r.label,
          expires: r.expires,
        })),
        missing: response.missing ?? [],
        attached: response.attached,
      };
    });
  }

  /**
   * Profile GET (TKT-331j wave-2 transport). No tenant/provider id
   * is sent: both are derived Core-side from the bearer. The
   * bearer travels as metadata (never verified here).
   */
  private async getProviderProfile(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ): Promise<ProviderProfile> {
    void payload;
    return this.call('GetProviderProfile', ctx, async (metadata) => {
      const request: ProtoGetProfileRequest = {};
      const response: ProtoProviderProfileResponse = await firstValueFrom(
        this.journey
          .getProviderProfile(request, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return toRestProfile(response);
    });
  }

  /**
   * Profile PUT (TKT-331j). The body is the client ProviderProfile
   * field-for-field; a client-supplied provider_id/tenant_id is
   * never read (Core derives both from the bearer).
   */
  private async saveProviderProfile(
    payload: unknown,
    ctx: ProviderJourneyCallContext,
  ): Promise<ProviderProfile> {
    const body = (payload ?? {}) as Record<string, unknown>;
    const request: ProtoSaveProfileRequest = {
      displayName: asString(body['display_name']),
      bio: asString(body['bio']),
      avatarUrl: asString(body['avatar_url']),
      serviceTypes: Array.isArray(body['service_types'])
        ? (body['service_types'] as unknown[]).filter(
            (v): v is string => typeof v === 'string',
          )
        : [],
      timezone: asString(body['timezone']),
    };
    // TKT-293k: read the two presence signals the service normalized in
    // saveProfile. A present rendered price (including 0 = free) rides
    // field 6; the request-only clear flag rides field 7 with the price
    // omitted. An absent price + absent flag preserves the stored value
    // Core-side (the service leaves the key absent in that case).
    if (body['unset_session_price'] === true) {
      request.unsetSessionPrice = true;
    } else if (
      Object.prototype.hasOwnProperty.call(body, 'session_price_minor') &&
      typeof body['session_price_minor'] === 'number'
    ) {
      request.sessionPriceMinor = body['session_price_minor'] as number;
    }
    return this.call('SaveProviderProfile', ctx, async (metadata) => {
      const response: ProtoProviderProfileResponse = await firstValueFrom(
        this.journey
          .saveProviderProfile(request, metadata)
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return toRestProfile(response);
    });
  }
}
