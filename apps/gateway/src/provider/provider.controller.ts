import {
  Controller,
  Get,
  HttpCode,
  HttpStatus,
  Param,
  Headers,
  Request,
  Logger,
  HttpException,
} from '@nestjs/common';
import { randomUUID } from 'node:crypto';
import type { Request as ExpressRequest } from 'express';
import { Public } from '../auth/decorators';
import { ProviderReadService } from './provider.service';
import { AuthProxyService, authContext } from '../auth/auth.service';
import { extractBearerToken } from '../tenant-journey/jwt-hook';
import type { GetPublicProviderProfileResponse } from '../proto/csprng/provider/v1/provider';

/** Frozen error body shape (all endpoints, all 4xx/5xx). */
interface ErrorEnvelope {
  code: string;
  message: string;
  request_id?: string;
}

function toEnvelope(
  code: string,
  message: string,
  requestId: string,
): ErrorEnvelope {
  return { code, message, request_id: requestId };
}

/**
 * Browser-facing public provider-profile REST surface.
 *
 * Mounted at `v1/providers/:provider_id/public` so the served path is
 * `/api/v1/providers/:provider_id/public` under the gateway's global
 * `api` prefix (see `main.ts`).
 *
 * This endpoint is intentionally unauthenticated (@Public): it serves
 * only the non-sensitive fields a consumer needs to populate the
 * booking-page summary card (display_name, service_types, avatar_url,
 * slot_duration_minutes). No key material, KYC status, org_id, or
 * credentials are ever emitted on this wire.
 *
 * Tenant scope is resolved server-side from the subdomain (the
 * SubdomainMiddleware + TenantContextMiddleware pair). When no tenant
 * can be resolved, no tenant_id is forwarded and Core applies its
 * dev-only CSPRNG_DEFAULT_APP_SLUG default (TKT-396); Core fails closed
 * when that default is unset (production).
 */
@Controller('v1/providers')
export class ProviderController {
  private readonly logger = new Logger(ProviderController.name);

  constructor(
    private readonly providerRead: ProviderReadService,
    private readonly auth: AuthProxyService,
  ) {}

  /**
   * GET /v1/providers/:provider_id/public → 200 with the public profile.
   *
   * - Reads tenant_id from the resolved subdomain context (req.tenantId).
   * - Forwards provider_id and the resolved tenant_id (when present) to
   *   Core's ProviderReadService over gRPC.
   * - Projects only display_name, service_types, avatar_url,
   *   slot_duration_minutes; price is omitted (reserved for future use).
   * - Unauthenticated: no Authorization header required or accepted.
   */
  @Get(':providerId/public')
  @Public()
  @HttpCode(HttpStatus.OK)
  async getPublicProviderProfile(
    @Param('providerId') providerId: string,
    @Headers('x-request-id') requestIdHeader: string | undefined,
    @Request() req: ExpressRequest,
  ): Promise<GetPublicProviderProfileResponse> {
    const requestId = requestIdHeader?.trim() || randomUUID();

    // Resolve tenant from the subdomain context (set by middleware). When
    // absent (e.g. localhost dev without a subdomain), forward with no
    // tenant_id so Core can apply its dev-only CSPRNG_DEFAULT_APP_SLUG
    // default (TKT-396). Core still fails closed when neither source is
    // available. No client-supplied tenant hint is ever read here.
    const tenantId = (req as unknown as Record<string, unknown>)['tenantId'] as
      | string
      | undefined;
    if (!tenantId) {
      this.logger.warn(
        `provider.read request_id=${requestId} outcome=no_tenant_context (deferring to Core dev default)`,
      );
    }

    try {
      const out = await this.providerRead.getPublicProviderProfile(
        providerId,
        tenantId,
        requestId,
      );
      return {
        providerId: out.providerId,
        displayName: out.displayName,
        serviceTypes: out.serviceTypes ?? [],
        avatarUrl: out.avatarUrl ?? '',
        slotDurationMinutes: out.slotDurationMinutes ?? 60,
        price: undefined,
      };
    } catch (err: unknown) {
      // Map gRPC backend errors to HTTP responses.
      const errorCode =
        err instanceof Error
          ? err.message || 'PROVIDER_READ_UNAVAILABLE'
          : 'PROVIDER_READ_UNAVAILABLE';

      if (errorCode.includes('NotFound') || errorCode.includes('not found')) {
        throw new HttpException(
          toEnvelope('provider_not_found', 'Provider not found', requestId),
          HttpStatus.NOT_FOUND,
        );
      }

      if (
        errorCode.includes('Unavailable') ||
        errorCode.includes('unavailable')
      ) {
        throw new HttpException(
          toEnvelope(
            'upstream_unavailable',
            'Provider read service is temporarily unavailable',
            requestId,
          ),
          HttpStatus.SERVICE_UNAVAILABLE,
        );
      }

      this.logger.error(
        `provider.read request_id=${requestId} error=${errorCode}`,
      );
      throw new HttpException(
        toEnvelope(
          'provider_read_error',
          'Provider profile could not be loaded',
          requestId,
        ),
        HttpStatus.BAD_GATEWAY,
      );
    }
  }

  /**
   * TKT-125v: `GET /v1/providers/:providerId/pubkey` — return the provider's
   * long-term X25519 public key as `{ pubkey: "<base64>" }`. Authenticated:
   * the bearer is forwarded to Core, which resolves the tenant from its
   * binding. Generic 401 on bad/missing bearer, generic 404 on miss, generic
   * 503 on Core outage. No oracle on cause.
   */
  @Get(':providerId/pubkey')
  @HttpCode(HttpStatus.OK)
  async getProviderPubkey(
    @Param('providerId') providerId: string,
    @Headers('x-request-id') requestIdHeader: string | undefined,
    @Headers('authorization') authorization: string | undefined,
  ): Promise<{ pubkey: string }> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const bearer = extractBearerToken(authorization);
    if (!bearer.hasCredentials) {
      throw new HttpException(
        toEnvelope('invalid_or_expired', 'Invalid or expired token', requestId),
        HttpStatus.UNAUTHORIZED,
      );
    }
    const ctx = authContext(requestId, bearer);
    try {
      const out = await this.auth.fetchProviderPubkey({ providerId }, ctx);
      return { pubkey: out.pubkey.toString('base64') };
    } catch (err: unknown) {
      // AuthProxyService already maps BackendError -> HttpException for the
      // other thin-proxy legs; rethrow those verbatim (map once).
      if (err instanceof HttpException) {
        throw err;
      }
      // A raw BackendError reaching here (e.g. a controller-level unit
      // harness stubbing AuthProxyService directly) is mapped a single time
      // by its gRPC code — no message-sniffing fallback, no second pass.
      const grpcCode =
        err instanceof Error && 'grpcCode' in err
          ? (err as { grpcCode: number }).grpcCode
          : undefined;
      if (grpcCode === 5) {
        throw new HttpException(
          toEnvelope('provider_not_found', 'Provider not found', requestId),
          HttpStatus.NOT_FOUND,
        );
      }
      if (grpcCode === 16 || grpcCode === 7) {
        throw new HttpException(
          toEnvelope(
            'invalid_or_expired',
            'Invalid or expired token',
            requestId,
          ),
          HttpStatus.UNAUTHORIZED,
        );
      }
      throw new HttpException(
        toEnvelope('upstream_unavailable', 'Upstream unavailable', requestId),
        HttpStatus.SERVICE_UNAVAILABLE,
      );
    }
  }
}
