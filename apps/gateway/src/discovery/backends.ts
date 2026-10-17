import {
  HttpException,
  HttpStatus,
  Inject,
  Injectable,
  Logger,
  OnModuleDestroy,
  OnModuleInit,
  Optional,
} from '@nestjs/common';
import { Metadata, status } from '@grpc/grpc-js';
import { firstValueFrom, TimeoutError, timeout } from 'rxjs';
import type { ClientGrpc } from '@nestjs/microservices';
import {
  SEMANTIC_RETRIEVAL_SERVICE_NAME,
  type SearchRequest,
  type SearchResponse,
  type SemanticRetrievalClient,
} from '../proto/csprng/search/v1/search';
import type { CallerContext } from '../tenant-journey/jwt-hook';
import { extractBearerToken } from '../tenant-journey/jwt-hook';
import { toEnvelope, type ErrorEnvelope } from './dto';

/**
 * Discovery backend seams (TKT-106o, TKT-106p gateway thin-proxy slice).
 *
 * Mirrors the audit/auth adapter pattern: one injectable seam per backend,
 * a NestJS adapter built on the generated Observable stubs (`ClientGrpc`
 * service lookup, `firstValueFrom` bridges, per-call `Metadata`, client-side
 * deadline, code-preserving error mapping). No silent mocks — an
 * unreachable backend surfaces as UNAVAILABLE and the service translates that
 * to 503, never a fabricated candidate list.
 *
 * TKT-106p: the gateway now dials the Python AI authority (P) over gRPC,
 * NOT the Go core (P is the SemanticRetrieval server from N's perspective;
 * P proxies to G over gRPC using the composed Search RPC).
 */

/** `ClientsModule` token for the AI `SemanticRetrieval` gRPC client. */
export const SEARCH_GRPC_CLIENT = 'SEARCH_GRPC_CLIENT';

/** DI token for the AI SemanticRetrieval backend seam. */
export const SEARCH_BACKEND = 'SEARCH_BACKEND';

/** Per-call deadline for search forwards (fail fast, don't hang callers). */
export const SEARCH_FORWARD_DEADLINE_MS = 5000;

/** Default AI endpoint (`SemanticRetrieval` served by P on `:50053`). */
export const DEFAULT_SEARCH_GRPC_URL = 'localhost:50053';

/** Forward context attached to every backend invocation. */
export interface SearchCallContext {
  requestId: string;
  /** Raw bearer token, forwarded as downstream metadata only when present. */
  bearerToken: string | undefined;
  deadlineMs: number;
}

/** Downstream search failure with the gRPC canonical code preserved. */
export class SearchBackendError extends Error {
  readonly grpcCode: status;
  readonly detail: string;

  constructor(grpcCode: status, detail: string) {
    super(`search backend failed (code=${status[grpcCode] ?? grpcCode})`);
    this.name = 'SearchBackendError';
    this.grpcCode = grpcCode;
    this.detail = detail;
  }
}

/** AI `SemanticRetrieval` seam — composed Search RPC (TKT-106p). */
export interface SearchBackend {
  /**
   * Run the composed search pipeline (Stages 4→7) through P.
   *
   * P re-embeds the query and calls G's composed `Search` RPC;
   * G runs the full orchestrator and returns the ranked result set.
   */
  search(input: SearchRequest, ctx: SearchCallContext): Promise<SearchResponse>;
}

function metadataForSearch(ctx: SearchCallContext): Metadata {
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
    typeof (err as { code: unknown }).code === 'number'
  ) {
    return (err as { code: number }).code as status;
  }
  // Transport failures may carry no code — fail closed as UNAVAILABLE.
  return status.UNAVAILABLE;
}

function toSearchBackendError(
  method: string,
  ctx: SearchCallContext,
  err: unknown,
): SearchBackendError {
  if (err instanceof TimeoutError) {
    return new SearchBackendError(
      status.DEADLINE_EXCEEDED,
      `${method}: deadline exceeded after ${ctx.deadlineMs}ms`,
    );
  }
  const raw = err instanceof Error ? err.message : 'unknown error';
  return new SearchBackendError(grpcCodeOf(err), `${method}: ${raw}`);
}

/**
 * NestJS adapter for P's `SemanticRetrieval.Search` composed RPC (TKT-106p).
 *
 * Insecure mesh-internal credentials, per-call deadline, request-id/bearer
 * metadata, code-preserving errors, client closed on module destroy.
 * The `SearchRequest` it receives is built exclusively by `toSearchRequest` —
 * no text field ever crosses this seam.
 */
@Injectable()
export class SearchGrpcBackend
  implements SearchBackend, OnModuleInit, OnModuleDestroy
{
  private readonly logger = new Logger(SearchGrpcBackend.name);
  private searchClient!: SemanticRetrievalClient;

  constructor(@Inject(SEARCH_GRPC_CLIENT) private readonly grpc: ClientGrpc) {
    this.logger.log(
      `Search backend target: ${process.env.SEARCH_GRPC_URL || process.env.AI_GRPC_URL || DEFAULT_SEARCH_GRPC_URL}`,
    );
  }

  onModuleInit() {
    this.searchClient = this.grpc.getService<SemanticRetrievalClient>(
      SEMANTIC_RETRIEVAL_SERVICE_NAME,
    );
  }

  onModuleDestroy() {
    this.grpc
      .getClientByServiceName<{
        close(): void;
      }>(SEMANTIC_RETRIEVAL_SERVICE_NAME)
      .close();
  }

  async search(
    input: SearchRequest,
    ctx: SearchCallContext,
  ): Promise<SearchResponse> {
    try {
      return await firstValueFrom(
        this.searchClient
          .search(input, metadataForSearch(ctx))
          .pipe(timeout({ each: ctx.deadlineMs })),
      );
    } catch (err) {
      throw toSearchBackendError('Search', ctx, err);
    }
  }
}

/**
 * TKT-106o: read the caller's tenant id off the presented core JWT,
 * server-side — TRANSCRIPTION, NOT VERIFICATION, exactly the `sub`
 * discipline of `readCallerSubject` (jwt-hook.ts): the gateway holds no
 * signing key and core is the sole JWT authority (ADR-017 §0/§3), so this
 * reads the `tenant_id` claim so the outbound `SearchRequest` can carry
 * it, and core re-validates the token and cross-checks the tenant on
 * arrival. The value is NEVER taken from the request body and never
 * derived from anything the caller chooses. Fail-closed: an absent bearer,
 * a non-JWT value, or a payload with no string `tenant_id` yields
 * `undefined`, which the service treats as the generic denial. Never logs
 * the token, and never logs the id.
 */
export function readCallerTenantId(
  bearerToken: string | undefined,
): string | undefined {
  if (!bearerToken) return undefined;
  const segments = bearerToken.split('.');
  if (segments.length !== 3) return undefined;
  const payload = segments[1];
  if (!payload) return undefined;
  let claims: unknown;
  try {
    claims = JSON.parse(Buffer.from(payload, 'base64url').toString('utf8'));
  } catch {
    return undefined;
  }
  if (typeof claims !== 'object' || claims === null) return undefined;
  const tenantId = (claims as Record<string, unknown>)['tenant_id'];
  return typeof tenantId === 'string' && tenantId.length > 0
    ? tenantId
    : undefined;
}

/**
 * Thin discovery proxy (TKT-106o, TKT-106p): no domain, no local state.
 * The ranked leg binds the tenant from the verified session (401 fail-closed
 * when the credential carries none), forwards the privacy-contracted
 * `SearchRequest` to P over gRPC, and maps candidates to the C2 card shape.
 * P down surfaces as generic 503 `upstream_unavailable` — never a
 * fabricated list.
 */
@Injectable()
export class DiscoveryService {
  private readonly logger = new Logger(DiscoveryService.name);

  constructor(
    @Optional()
    @Inject(SEARCH_BACKEND)
    private readonly backend: SearchBackend | null = null,
  ) {
    if (!backend) {
      this.logger.warn(
        'No SearchBackend provided: ' +
          'all ranked forwards fail with 503 upstream_unavailable until a ' +
          'SearchBackend is wired under SEARCH_BACKEND.',
      );
    }
  }

  /** Resolve the session tenant or fail closed with the generic denial. */
  tenantFor(caller: CallerContext, requestId: string): string {
    const tenantId = readCallerTenantId(caller.bearerToken);
    if (!tenantId) {
      const body: ErrorEnvelope = toEnvelope(
        'invalid_or_expired',
        'Authentication failed',
        requestId,
      );
      throw new HttpException(body, HttpStatus.UNAUTHORIZED);
    }
    return tenantId;
  }

  async search(
    input: SearchRequest,
    requestId: string,
    authorization?: string,
  ): Promise<SearchResponse> {
    const caller = extractBearerToken(authorization);
    const tenantId = this.tenantFor(caller, requestId);
    if (!this.backend) {
      this.logger.warn(
        `discovery.ranked request_id=${requestId} outcome=unavailable`,
      );
      const body: ErrorEnvelope = toEnvelope(
        'upstream_unavailable',
        'AI SemanticRetrieval backend unreachable',
        requestId,
      );
      throw new HttpException(body, HttpStatus.SERVICE_UNAVAILABLE);
    }
    const ctx: SearchCallContext = {
      requestId,
      bearerToken: caller.bearerToken,
      deadlineMs: SEARCH_FORWARD_DEADLINE_MS,
    };
    const started = Date.now();
    this.logger.log(`discovery.ranked request_id=${requestId}`);
    try {
      // The session tenant overrides anything the caller-side mapper put in
      // the request — the body can never choose the tenant scope.
      const out = await this.backend.search(
        { ...input, consumerId: tenantId },
        ctx,
      );
      this.logger.log(
        `discovery.ranked request_id=${requestId} outcome=ok ` +
          `latency_ms=${Date.now() - started}`,
      );
      return out;
    } catch (err) {
      throw this.translate(requestId, err, started);
    }
  }

  /**
   * Translate a downstream `SearchBackendError` to a generic upstream HTTP
   * error (the audit/tenant-journey discipline): the downstream code rides
   * along as `cause` while the HTTP body stays generic (no oracle, no
   * envelope internals echoed, no token value logged).
   */
  private translate(requestId: string, err: unknown, started: number): unknown {
    if (!(err instanceof SearchBackendError)) {
      throw err;
    }
    const codeName = status[err.grpcCode] ?? String(err.grpcCode);
    this.logger.warn(
      `discovery.ranked request_id=${requestId} outcome=backend_error ` +
        `code=${codeName} latency_ms=${Date.now() - started}`,
    );
    const fail = (
      code: string,
      message: string,
      httpStatus: HttpStatus,
    ): never => {
      const body: ErrorEnvelope = toEnvelope(code, message, requestId);
      throw new HttpException(body, httpStatus, { cause: err });
    };
    switch (err.grpcCode) {
      case status.UNAUTHENTICATED:
      case status.PERMISSION_DENIED:
        return fail(
          'invalid_or_expired',
          'Authentication failed',
          HttpStatus.UNAUTHORIZED,
        );
      case status.INVALID_ARGUMENT:
        return fail(
          'invalid_argument',
          'Invalid discovery request',
          HttpStatus.BAD_REQUEST,
        );
      case status.UNAVAILABLE:
      case status.DEADLINE_EXCEEDED:
        return fail(
          'upstream_unavailable',
          'AI SemanticRetrieval backend unreachable',
          HttpStatus.SERVICE_UNAVAILABLE,
        );
      default:
        return fail(
          'upstream_error',
          'AI SemanticRetrieval backend error',
          HttpStatus.BAD_GATEWAY,
        );
    }
  }
}
