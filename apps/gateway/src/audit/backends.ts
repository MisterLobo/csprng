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
import {
  AUDIT_SERVICE_NAME,
  type AuditServiceClient,
  type ListAuditRecordsRequest,
  type ListAuditRecordsResponse,
  type VerifyAuditRecordRequest,
  type VerifyAuditRecordResponse,
} from '../proto/csprng/audit/v1/audit';

/**
 * Audit backend seams (TKT-126 Phase 3, Gateway thin proxy).
 *
 * Mirrors the TKT-070 `auth/backends.ts` pattern: one injectable seam
 * per backend, NestJS adapter built on the generated Observable stubs
 * (`ClientGrpc` service lookup, `firstValueFrom` bridges, per-call
 * `Metadata`, client-side deadline, code-preserving error mapping).
 */

/** `ClientsModule` token for the Core `AuditService` gRPC client. */
export const AUDIT_GRPC_CLIENT = 'AUDIT_GRPC_CLIENT';

/** Per-call deadline for audit forwards (fail fast, don't hang callers). */
export const AUDIT_FORWARD_DEADLINE_MS = 5000;

/** Default Core endpoint (AuditService served mesh-internally on `:50051`). */
export const DEFAULT_AUDIT_GRPC_URL = 'localhost:50051';

/** Forward context attached to every backend invocation. */
export interface AuditCallContext {
  requestId: string;
  /** Raw bearer token, forwarded as downstream metadata only when present. */
  bearerToken: string | undefined;
  deadlineMs: number;
}

/**
 * Downstream audit failure with the gRPC canonical code and the backend's
 * machine-code detail preserved distinctly.
 */
export class AuditBackendError extends Error {
  readonly grpcCode: status;
  readonly detail: string;

  constructor(grpcCode: status, detail: string) {
    super(`audit backend failed (code=${status[grpcCode] ?? grpcCode})`);
    this.name = 'AuditBackendError';
    this.grpcCode = grpcCode;
    this.detail = detail;
  }
}

/** Core `AuditService` seam (read + verify only). */
export interface AuditBackend {
  listAuditRecords(
    input: ListAuditRecordsRequest,
    ctx: AuditCallContext,
  ): Promise<ListAuditRecordsResponse>;
  verifyAuditRecord(
    input: VerifyAuditRecordRequest,
    ctx: AuditCallContext,
  ): Promise<VerifyAuditRecordResponse>;
}

function metadataForAudit(ctx: AuditCallContext): Metadata {
  const metadata = new Metadata();
  metadata.set('x-request-id', ctx.requestId);
  if (ctx.bearerToken) {
    metadata.set('authorization', `Bearer ${ctx.bearerToken}`);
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
  // Transport failures may carry no code — fail closed as UNAVAILABLE.
  return status.UNAVAILABLE;
}

function toAuditBackendError(
  method: string,
  ctx: AuditCallContext,
  err: unknown,
): AuditBackendError {
  if (err instanceof TimeoutError) {
    return new AuditBackendError(
      status.DEADLINE_EXCEEDED,
      `${method}: deadline exceeded after ${ctx.deadlineMs}ms`,
    );
  }
  const raw = err instanceof Error ? err.message : 'unknown error';
  return new AuditBackendError(grpcCodeOf(err), `${method}: ${raw}`);
}

/**
 * NestJS adapter for Core `AuditService` (TKT-049 adapter pattern:
 * insecure mesh-internal credentials, per-call deadline, request-id/bearer
 * metadata, code-preserving errors, client closed on module destroy).
 */
@Injectable()
export class AuditGrpcBackend
  implements AuditBackend, OnModuleInit, OnModuleDestroy
{
  private readonly logger = new Logger(AuditGrpcBackend.name);
  private audit!: AuditServiceClient;

  constructor(@Inject(AUDIT_GRPC_CLIENT) private readonly grpc: ClientGrpc) {
    this.logger.log(
      `Audit backend target: ${process.env.AUDIT_GRPC_URL || process.env.CORE_GRPC_URL || DEFAULT_AUDIT_GRPC_URL}`,
    );
  }

  onModuleInit() {
    this.audit = this.grpc.getService<AuditServiceClient>(AUDIT_SERVICE_NAME);
  }

  onModuleDestroy() {
    this.grpc
      .getClientByServiceName<{ close(): void }>(AUDIT_SERVICE_NAME)
      .close();
  }

  async listAuditRecords(
    input: ListAuditRecordsRequest,
    ctx: AuditCallContext,
  ): Promise<ListAuditRecordsResponse> {
    try {
      const response = await firstValueFrom(
        this.audit
          .listAuditRecords(input, metadataForAudit(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return response;
    } catch (err) {
      throw toAuditBackendError('ListAuditRecords', ctx, err);
    }
  }

  async verifyAuditRecord(
    input: VerifyAuditRecordRequest,
    ctx: AuditCallContext,
  ): Promise<VerifyAuditRecordResponse> {
    try {
      const response = await firstValueFrom(
        this.audit
          .verifyAuditRecord(input, metadataForAudit(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
      return response;
    } catch (err) {
      throw toAuditBackendError('VerifyAuditRecord', ctx, err);
    }
  }
}
