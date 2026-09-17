import {
  Inject,
  Injectable,
  Logger,
  OnModuleDestroy,
  OnModuleInit,
} from '@nestjs/common';
import { Metadata, ServiceError, status } from '@grpc/grpc-js';
import { firstValueFrom, TimeoutError, timeout } from 'rxjs';
import type { ClientGrpc } from '@nestjs/microservices';
import {
  SIGNAL_SERVICE_NAME,
  type EnrichRequest,
  type EnrichResponse,
  type GraphQueryRequest,
  type GraphQueryResponse,
  type HealthCheckRequest,
  type HealthCheckResponse,
  type SignalClient,
} from '../proto/csprng/signal/v1/signal';

/** `ClientsModule` token for the Signal `Signal` gRPC client. */
export const SIGNAL_GRPC_CLIENT = 'SIGNAL_GRPC_CLIENT';

/** Default backend target when `SIGNAL_GRPC_URL` is unset (signal runtime default). */
export const DEFAULT_SIGNAL_GRPC_URL = 'localhost:61666';

/** Per-call deadline for proxied requests (fail fast, don't hang callers). */
const PROXY_DEADLINE_MS = 5000;

/**
 * Thin translating proxy to the signal runtime (TKT-059, hexagon-lite).
 *
 * The gateway owns NO domain: every `csprng.signal.v1.Signal` RPC is
 * forwarded verbatim to `SIGNAL_GRPC_URL` via the TKT-119 NestJS
 * (`ClientGrpc` + generated Observable `SignalClient`) transport. No silent
 * mocks — when the backend is unreachable the call fails with UNAVAILABLE
 * (see error mapping below), never with fabricated entities.
 *
 * Metadata parity note: the proxy sends empty per-call metadata, exactly as
 * the pre-NestJS adapter did — the server face drops inbound metadata and
 * the proxy invents none. Extending request-id propagation end-to-end is an
 * explicit follow-up, not part of this transport migration.
 */
@Injectable()
export class SignalProxyService implements OnModuleInit, OnModuleDestroy {
  private readonly logger = new Logger(SignalProxyService.name);
  private signal!: SignalClient;

  constructor(@Inject(SIGNAL_GRPC_CLIENT) private readonly grpc: ClientGrpc) {
    this.logger.log(
      `Signal backend target: ${process.env.SIGNAL_GRPC_URL || DEFAULT_SIGNAL_GRPC_URL}`,
    );
  }

  onModuleInit() {
    this.signal = this.grpc.getService<SignalClient>(SIGNAL_SERVICE_NAME);
  }

  onModuleDestroy() {
    this.grpc
      .getClientByServiceName<{ close(): void }>(SIGNAL_SERVICE_NAME)
      .close();
  }

  async enrich(request: EnrichRequest): Promise<EnrichResponse> {
    try {
      return await firstValueFrom(
        this.signal
          .enrich(request, new Metadata())
          .pipe(timeout({ each: PROXY_DEADLINE_MS })),
      );
    } catch (err) {
      throw mapProxyError('Enrich', normalizeProxyError(err));
    }
  }

  async query(request: GraphQueryRequest): Promise<GraphQueryResponse> {
    try {
      return await firstValueFrom(
        this.signal
          .query(request, new Metadata())
          .pipe(timeout({ each: PROXY_DEADLINE_MS })),
      );
    } catch (err) {
      throw mapProxyError('Query', normalizeProxyError(err));
    }
  }

  async healthCheck(request: HealthCheckRequest): Promise<HealthCheckResponse> {
    try {
      return await firstValueFrom(
        this.signal
          .healthCheck(request, new Metadata())
          .pipe(timeout({ each: PROXY_DEADLINE_MS })),
      );
    } catch (err) {
      throw mapProxyError('HealthCheck', normalizeProxyError(err));
    }
  }
}

/**
 * Normalize the Observable error channel to the `ServiceError` shape the
 * proxy mapping is written against. gRPC failures already arrive as
 * `ServiceError` (code preserved); only the client-side deadline fires as
 * rxjs `TimeoutError`, which is translated to `DEADLINE_EXCEEDED` so the
 * fail-fast distinction survives the NestJS deadline pattern (there is no
 * per-call deadline option on `ClientGrpc` service methods).
 */
function normalizeProxyError(err: unknown): ServiceError {
  if (err instanceof TimeoutError) {
    return Object.assign(
      new Error(`deadline exceeded after ${PROXY_DEADLINE_MS}ms`),
      { code: status.DEADLINE_EXCEEDED },
    ) as ServiceError;
  }
  return err as ServiceError;
}

/**
 * Proxy error mapping (TKT-059 decision): ANY backend failure —
 * connection refused, DNS, deadline exceeded, or a backend-returned error —
 * surfaces to the gateway caller as UNAVAILABLE with the original code and
 * message preserved in `details`. Reasoning: the gateway cannot distinguish
 * "backend down" from "backend errored" without owning domain semantics, and
 * a uniform UNAVAILABLE keeps the contract retry-safe (callers may retry;
 * no non-idempotent side effects are hidden behind an `ok` response).
 */
export function mapProxyError(method: string, err: ServiceError): ServiceError {
  const mapped = new Error(
    `signal backend unreachable (Signal/${method}): ${err.message}`,
  ) as ServiceError;
  mapped.code = status.UNAVAILABLE;
  mapped.details = `backend code=${status[err.code] ?? err.code} message=${err.message}`;
  mapped.metadata = err.metadata;
  return mapped;
}
