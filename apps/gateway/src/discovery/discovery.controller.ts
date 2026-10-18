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
import type { SearchRequest } from '../proto/csprng/search/v1/search';
import {
  extractBearerToken,
  readCallerSubject,
} from '../tenant-journey/jwt-hook';
import { DiscoveryService, SEARCH_FORWARD_DEADLINE_MS } from './backends';
import {
  toEnvelope,
  toProviderCard,
  toSearchRequest,
  validateRankedPayload,
  type ErrorEnvelope,
  type ProviderCard,
  type ProvidersResponse,
  type RankedProvidersResponse,
} from './dto';

/**
 * Browser-facing discovery REST surface (TKT-106o, TKT-106p proxy only).
 *
 * Mounted at `v1/discovery` so the served paths are
 * `/api/v1/discovery/ranked` and `/api/v1/discovery/providers` under the
 * gateway's global `api` prefix (see `main.ts`), matching the TKT-106m
 * caller contract (`apps/web/src/app/page-pipeline-demo.tsx:37-38`).
 *
 * Thin-controller discipline: boundary validation only (400), tenant from
 * the verified session (never the body), everything else delegated to
 * `DiscoveryService`. Privacy (ADR-018 D2): `PIIFilteredText` is accepted,
 * shape-checked, and dropped — `toSearchRequest` is the only builder of
 * the outbound message and carries no text field by construction.
 *
 * TKT-106p: the ranked endpoint drives the composed N→P→G path via the
 * `Search` RPC. P re-embeds the query and calls G's composed `Search` RPC;
 * G runs the full orchestrator (Stages 4→7) and returns the ranked result.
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
   * to P over gRPC via the composed `Search` RPC. P re-embeds and calls G;
   * G runs the full pipeline and returns the ranked result set.
   * Malformed body → 400; P down → 503 `upstream_unavailable` (never 200
   * with invented candidates).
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
    this.discovery.tenantFor(caller, requestId);
    const sub = readCallerSubject(caller.bearerToken);
    if (!sub) {
      this.fail(
        'invalid_or_expired',
        'Authentication failed',
        requestId,
        HttpStatus.UNAUTHORIZED,
      );
    }
    const request: SearchRequest = toSearchRequest(parsed.input, sub);
    const out = await this.discovery.search(request, requestId, authorization);
    const providers: ProviderCard[] = out.ranked.map(toProviderCard);
    return { providers };
  }

  /**
   * GET /v1/discovery/providers → 200 direct-supply fallback list.
   *
   * DEV-ONLY STUB (TKT-106p): the proto has no `ListProviders` RPC, so
   * there is no server-side read to call. This returns an empty list —
   * the page renders whatever well-formed cards come back and its own
   * empty state when the list is empty. A future ticket that adds a
   * provider-listing RPC to the proto will replace this stub with a real
   * read. The stub is explicitly documented here so it is never mistaken
   * for a production read.
   */
  @Get('providers')
  providers(): ProvidersResponse {
    return { providers: [] };
  }
}

export { SEARCH_FORWARD_DEADLINE_MS };
