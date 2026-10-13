import {
  Body,
  Controller,
  Get,
  Headers,
  HttpCode,
  HttpException,
  HttpStatus,
  Logger,
  Post,
} from '@nestjs/common';
import { randomUUID } from 'node:crypto';
import type { RetrieveRequest } from '../proto/csprng/search/v1/search';
import { extractBearerToken } from '../tenant-journey/jwt-hook';
import { DiscoveryService, SEARCH_FORWARD_DEADLINE_MS } from './backends';
import {
  toEnvelope,
  toProviderCard,
  toRetrieveRequest,
  validateRankedPayload,
  type ErrorEnvelope,
  type ProviderCard,
  type ProvidersResponse,
  type RankedProvidersResponse,
} from './dto';

/**
 * Browser-facing discovery REST surface (TKT-106o, proxy only).
 *
 * Mounted at `v1/discovery` so the served paths are
 * `/api/v1/discovery/ranked` and `/api/v1/discovery/providers` under the
 * gateway's global `api` prefix (see `main.ts`), matching the TKT-106m
 * caller contract (`apps/web/src/app/page-pipeline-demo.tsx:37-38`).
 *
 * Thin-controller discipline: boundary validation only (400), tenant from
 * the verified session (never the body), everything else delegated to
 * `DiscoveryService`. Privacy (ADR-018 D2): `PIIFilteredText` is accepted,
 * shape-checked, and dropped — `toRetrieveRequest` is the only builder of
 * the outbound message and carries no text field by construction.
 */
@Controller('v1/discovery')
export class DiscoveryController {
  private readonly logger = new Logger(DiscoveryController.name);

  constructor(private readonly discovery: DiscoveryService) {}

  private fail(
    code: string,
    message: string,
    requestId: string,
    status: HttpStatus,
  ): never {
    this.logger.warn(`${code} request_id=${requestId}: ${message}`);
    const body: ErrorEnvelope = toEnvelope(code, message, requestId);
    throw new HttpException(body, status);
  }

  /**
   * POST /v1/discovery/ranked → 200 with the mapped candidate list.
   *
   * Accepts the TKT-106a `PipelinePayload`, drops `PIIFilteredText`, and
   * forwards {envelope, int8_vector, model_version, session tenant, top_n}
   * to core `SemanticRetrieval.Retrieve`. Malformed body → 400; core down
   * → 503 `upstream_unavailable` (never 200 with invented candidates).
   */
  @Post('ranked')
  @HttpCode(200)
  async ranked(
    @Body() body: unknown,
    @Headers('x-request-id') requestIdHeader?: string,
    @Headers('authorization') authorization?: string,
  ): Promise<RankedProvidersResponse> {
    const requestId = requestIdHeader?.trim() || randomUUID();
    const parsed = validateRankedPayload(body);
    if ('failure' in parsed) {
      this.fail(
        parsed.failure.code,
        parsed.failure.message,
        requestId,
        HttpStatus.BAD_REQUEST,
      );
    }
    // Tenant binding comes from the verified session — the body cannot
    // choose it (a foreign `tenant_id` in the payload is ignored).
    const caller = extractBearerToken(authorization);
    const tenantId = this.discovery.tenantFor(caller, requestId);
    const request: RetrieveRequest = toRetrieveRequest(parsed.input, tenantId);
    const out = await this.discovery.retrieve(
      request,
      requestId,
      authorization,
    );
    const providers: ProviderCard[] = out.candidates.map(toProviderCard);
    return { providers };
  }

  /**
   * GET /v1/discovery/providers → 200 direct-supply fallback list.
   *
   * The TKT-051 direct-supply view: a browse list carrying no query at
   * all. No gRPC dependency (no core call), no tenant scope needed — the
   * page renders whatever well-formed cards come back and its own empty
   * state when the list is empty.
   */
  @Get('providers')
  providers(): ProvidersResponse {
    return { providers: [] };
  }
}

export { SEARCH_FORWARD_DEADLINE_MS };
