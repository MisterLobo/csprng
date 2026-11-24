import { Injectable, Logger, Inject } from '@nestjs/common';
import { Metadata, status } from '@grpc/grpc-js';
import { firstValueFrom, timeout } from 'rxjs';
import type { ProviderReadServiceClient } from './provider-grpc-tokens';
import { PROVIDER_GRPC_CLIENT } from './provider-grpc-tokens';
import type {
  GetPublicProviderProfileRequest,
  GetPublicProviderProfileResponse,
} from '../proto/csprng/provider/v1/provider';

/** Per-call deadline for provider profile forwards (fail fast, don't hang callers). */
export const PROVIDER_FORWARD_DEADLINE_MS = 5000;

/** Default core endpoint (provider read is served on core `:50051`). */
export const DEFAULT_PROVIDER_GRPC_URL = 'localhost:50051';

/** Downstream provider read failure with the gRPC canonical code preserved. */
export class ProviderReadBackendError extends Error {
  readonly grpcCode: status;
  readonly detail: string;

  constructor(grpcCode: status, detail: string) {
    super(
      `provider read backend failed (code=${status[grpcCode] ?? grpcCode})`,
    );
    this.name = 'ProviderReadBackendError';
    this.grpcCode = grpcCode;
    this.detail = detail;
  }
}

/**
 * Thin provider-read proxy (public endpoint slice).
 *
 * The gateway dials Core's ProviderReadService over gRPC. The call is
 * tenant-scoped: when the subdomain context resolved a tenant_id it is
 * forwarded alongside the provider_id from the URL; otherwise the field
 * is omitted so Core can apply its dev-only default (TKT-396).
 */
@Injectable()
export class ProviderReadService {
  private readonly logger = new Logger(ProviderReadService.name);

  constructor(
    @Inject(PROVIDER_GRPC_CLIENT)
    private readonly client: ProviderReadServiceClient,
  ) {
    this.logger.log(
      `Provider read backend target: ${process.env.PROVIDER_GRPC_URL || process.env.CORE_GRPC_URL || DEFAULT_PROVIDER_GRPC_URL}`,
    );
  }

  async getPublicProviderProfile(
    providerId: string,
    tenantId: string | undefined,
    requestId: string,
  ): Promise<GetPublicProviderProfileResponse> {
    const started = Date.now();
    this.logger.log(
      `provider.read request_id=${requestId} provider_id=${providerId} tenant_id=${tenantId ?? 'absent'}`,
    );

    // TKT-396: omit tenant_id entirely when no tenant context was
    // resolved — Core applies its dev-only CSPRNG_DEFAULT_APP_SLUG default.
    // Never fabricate a value and never accept a client-supplied hint.
    // The generated TS type marks the proto3 scalar as required even though
    // the wire treats "" and absent identically, hence the narrow cast.
    const req = {
      providerId,
      ...(tenantId ? { tenantId } : {}),
    } as GetPublicProviderProfileRequest;

    try {
      const out = await firstValueFrom(
        this.client
          .getPublicProviderProfile(req, metadataFor(requestId))
          .pipe(timeout({ each: PROVIDER_FORWARD_DEADLINE_MS })),
      );
      this.logger.log(
        `provider.read request_id=${requestId} outcome=ok latency_ms=${Date.now() - started}`,
      );
      return out;
    } catch (err) {
      throw this.translate(requestId, err, started);
    }
  }

  private translate(
    requestId: string,
    err: unknown,
    started: number,
  ): ProviderReadBackendError {
    const grpcCode = grpcCodeOf(err);
    const codeName = status[grpcCode] ?? String(grpcCode);
    this.logger.warn(
      `provider.read request_id=${requestId} outcome=backend_error code=${codeName} latency_ms=${Date.now() - started}`,
    );
    const raw = err instanceof Error ? err.message : 'unknown error';
    return new ProviderReadBackendError(
      grpcCode,
      `GetPublicProviderProfile: ${raw}`,
    );
  }
}

function metadataFor(requestId: string): Metadata {
  const metadata = new Metadata();
  metadata.set('x-request-id', requestId);
  return metadata;
}

function grpcCodeOf(err: unknown): status {
  if (
    typeof err === 'object' &&
    err !== null &&
    'code' in err &&
    typeof (err as { code: unknown }).code === 'number'
  ) {
    return (err as { code: number }).code as status;
  }
  return status.UNAVAILABLE;
}
