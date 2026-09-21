import {
  Controller,
  Get,
  Headers,
  HttpException,
  HttpStatus,
  Logger,
  Param,
  Query,
} from '@nestjs/common';
import { randomUUID } from 'node:crypto';
import { AuditProxyService } from './audit.service';
import {
  parseAuditListQuery,
  parseVerifyIdParam,
  toAuditEnvelope,
  type AuditErrorEnvelope,
  type AuditListResponse,
  type AuditVerifyResponse,
} from './dto';

/**
 * Browser-facing audit REST surface (TKT-126 Phase 3, proxy only).
 *
 * Mounted at `v1/audit` so the served paths are `/api/v1/audit/*` under the
 * gateway's global `api` prefix (see `main.ts`).
 *
 * Thin-controller discipline: boundary validation only (400), extract caller
 * context via the shared TKT-052 JWT hook seam (`extractBearerToken` —
 * extract-only, reused here for downstream metadata, never trusted for
 * authorization), everything else delegated to `AuditProxyService`.
 *
 * Admin-only: enforced by requiring org:admin or platform:admin role at
 * the guard/middleware level. The gateway authorizes nothing locally.
 *
 * Tenant-scoped: the Core backend resolves tenant from the forwarded
 * JWT metadata and a tenant-scoped DB session.
 */
@Controller('v1/audit')
export class AuditController {
  private readonly logger = new Logger(AuditController.name);

  constructor(private readonly audit: AuditProxyService) {}

  private fail(
    code: string,
    message: string,
    requestId: string,
    status: HttpStatus,
  ): never {
    this.logger.warn(`${code} request_id=${requestId}`);
    const body: AuditErrorEnvelope = toAuditEnvelope(code, message, requestId);
    throw new HttpException(body, status);
  }

  @Get()
  async list(
    @Query() query: Record<string, unknown>,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<AuditListResponse> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const parsed = parseAuditListQuery(query);
    if ('failure' in parsed) {
      this.fail(
        parsed.failure.code,
        parsed.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    return this.audit.listAuditRecords(parsed.input, requestId, authorization);
  }

  @Get('verify/:id')
  async verify(
    @Param('id') id: string,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<AuditVerifyResponse> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const parsed = parseVerifyIdParam(id);
    if ('failure' in parsed) {
      this.fail(
        parsed.failure.code,
        parsed.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    return this.audit.verifyAuditRecord(parsed.id, requestId, authorization);
  }
}
