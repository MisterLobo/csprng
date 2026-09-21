import {
  HttpException,
  HttpStatus,
  Inject,
  Injectable,
  Logger,
  Optional,
} from '@nestjs/common';
import { status } from '@grpc/grpc-js';
import {
  AUDIT_FORWARD_DEADLINE_MS,
  AuditBackend,
  AuditBackendError,
  type AuditCallContext,
} from './backends';
import type { CallerContext } from '../tenant-journey/jwt-hook';
import { extractBearerToken } from '../tenant-journey/jwt-hook';
import { toAuditEnvelope } from './dto';
import type { AuditListResponse, AuditVerifyResponse } from './dto';

/**
 * DI token for the Core `AuditService` backend seam.
 */
export const AUDIT_BACKEND = 'AUDIT_BACKEND';

/**
 * Thin audit proxy (TKT-126 Phase 3).
 *
 * Proxy-only: no local audit state, no signature verification, no DB access.
 * Every leg is a single backend call with no retry. No caching: responses
 * are forwarded and dropped. Logs carry request_id, route, outcome, latency,
 * and the backend code name only — never record contents.
 */

/** Caller-scoped forward context (request id + optional bearer + deadline). */
export interface AuditForwardContext {
  requestId: string;
  caller: CallerContext;
  deadlineMs: number;
}

export function auditContext(
  requestId: string,
  caller: CallerContext,
): AuditForwardContext {
  return { requestId, caller, deadlineMs: AUDIT_FORWARD_DEADLINE_MS };
}

function backendContext(ctx: AuditForwardContext): AuditCallContext {
  return {
    requestId: ctx.requestId,
    bearerToken: ctx.caller.bearerToken,
    deadlineMs: ctx.deadlineMs,
  };
}

@Injectable()
export class AuditProxyService {
  private readonly logger = new Logger(AuditProxyService.name);

  constructor(
    @Optional()
    @Inject(AUDIT_BACKEND)
    private readonly backend: AuditBackend | null = null,
  ) {
    if (!backend) {
      this.logger.warn(
        'Audit backend not wired: ' +
          'all forwards fail with 503 upstream_unavailable until the ' +
          'AuditService gRPC adapter is registered.',
      );
    }
  }

  private unavailable(
    route: string,
    ctx: AuditForwardContext,
    detail: string,
  ): never {
    this.logger.warn(
      `${route} request_id=${ctx.requestId} outcome=unavailable`,
    );
    throw new HttpException(
      toAuditEnvelope('upstream_unavailable', detail, ctx.requestId),
      HttpStatus.SERVICE_UNAVAILABLE,
    );
  }

  /**
   * Translate a downstream `AuditBackendError` to a generic upstream HTTP error.
   * The downstream code + machine detail ride along as `cause` while the HTTP
   * body is always generic (no oracle, no envelope internals echoed).
   */
  private translate(
    route: string,
    ctx: AuditForwardContext,
    err: AuditBackendError,
    latencyMs: number,
  ): never {
    const codeName = status[err.grpcCode] ?? String(err.grpcCode);
    this.logger.warn(
      `${route} request_id=${ctx.requestId} outcome=backend_error ` +
        `code=${codeName} latency_ms=${latencyMs}`,
    );
    const requestId = ctx.requestId;
    switch (err.grpcCode) {
      case status.UNAUTHENTICATED:
        throw new HttpException(
          toAuditEnvelope(
            'invalid_or_expired',
            'Authentication failed',
            requestId,
          ),
          HttpStatus.UNAUTHORIZED,
          { cause: err },
        );
      case status.PERMISSION_DENIED:
        throw new HttpException(
          toAuditEnvelope(
            'permission_denied',
            'Insufficient permissions',
            requestId,
          ),
          HttpStatus.FORBIDDEN,
          { cause: err },
        );
      case status.NOT_FOUND:
        throw new HttpException(
          toAuditEnvelope('not_found', 'Audit record not found', requestId),
          HttpStatus.NOT_FOUND,
          { cause: err },
        );
      case status.INVALID_ARGUMENT:
        throw new HttpException(
          toAuditEnvelope(
            'invalid_argument',
            'Invalid audit request',
            requestId,
          ),
          HttpStatus.BAD_REQUEST,
          { cause: err },
        );
      case status.UNAVAILABLE:
      case status.DEADLINE_EXCEEDED:
        throw new HttpException(
          toAuditEnvelope(
            'upstream_unavailable',
            'Audit backend unreachable',
            requestId,
          ),
          HttpStatus.SERVICE_UNAVAILABLE,
          { cause: err },
        );
      default:
        throw new HttpException(
          toAuditEnvelope('upstream_error', 'Audit backend error', requestId),
          HttpStatus.BAD_GATEWAY,
          { cause: err },
        );
    }
  }

  /**
   * List audit records (filterable, paginated, admin-only).
   * Delegates to Core `AuditService.ListAuditRecords`.
   */
  async listAuditRecords(
    input: {
      action: string[];
      actor_id: string;
      resource_type: string;
      from: string;
      to: string;
      page_size: number;
      page_token: string;
    },
    requestId: string,
    authorization?: string,
  ): Promise<AuditListResponse> {
    const ctx = auditContext(requestId, extractBearerToken(authorization));
    const started = Date.now();
    this.logger.log(`audit.list request_id=${ctx.requestId}`);
    if (!this.backend) {
      this.unavailable(
        'audit.list',
        ctx,
        'Core Audit backend unreachable (ListAuditRecords): gRPC client not wired',
      );
    }
    try {
      const out = await this.backend!.listAuditRecords(
        {
          action: input.action,
          actorId: input.actor_id,
          resourceType: input.resource_type,
          from: input.from,
          to: input.to,
          pageSize: input.page_size,
          pageToken: input.page_token,
        },
        backendContext(ctx),
      );
      this.logger.log(
        `audit.list request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return {
        records: (out.records ?? []).map((r) => ({
          id: r.id,
          occurred_at: r.occurredAt,
          version: r.version,
          action: r.action,
          actor_type: r.actorType,
          actor_id: r.actorId,
          actor_ip_hash: r.actorIpHash,
          session_id: r.sessionId,
          resource_type: r.resourceType,
          resource_id: r.resourceId,
          outcome: r.outcome,
          failure_reason: r.failureReason,
          envelope_hash: r.envelopeHash,
          rubric_version: r.rubricVersion,
          stage: r.stage,
          metadata: r.metadata,
          signature: r.signature,
          signer_kid: r.signerKid,
        })),
        next_page_token: out.nextPageToken,
      };
    } catch (err) {
      if (err instanceof AuditBackendError) {
        this.translate('audit.list', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }

  /**
   * Verify a record's signature against the stored canonical form.
   * Delegates to Core `AuditService.VerifyAuditRecord`.
   */
  async verifyAuditRecord(
    id: string,
    requestId: string,
    authorization?: string,
  ): Promise<AuditVerifyResponse> {
    const ctx = auditContext(requestId, extractBearerToken(authorization));
    const started = Date.now();
    this.logger.log(`audit.verify request_id=${ctx.requestId}`);
    if (!this.backend) {
      this.unavailable(
        'audit.verify',
        ctx,
        'Core Audit backend unreachable (VerifyAuditRecord): gRPC client not wired',
      );
    }
    try {
      const out = await this.backend!.verifyAuditRecord(
        { id },
        backendContext(ctx),
      );
      this.logger.log(
        `audit.verify request_id=${ctx.requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return {
        valid: out.valid,
        signed_at: out.signedAt,
        signer_kid: out.signerKid,
      };
    } catch (err) {
      if (err instanceof AuditBackendError) {
        this.translate('audit.verify', ctx, err, Date.now() - started);
      }
      throw err;
    }
  }
}
