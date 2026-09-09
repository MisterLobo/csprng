import { Injectable, Logger, OnModuleDestroy } from '@nestjs/common';
import {
  ChannelCredentials,
  Metadata,
  ServiceError,
  status,
} from '@grpc/grpc-js';
import {
  EnrichRequest,
  EnrichResponse,
  GraphQueryRequest,
  GraphQueryResponse,
  HealthCheckRequest,
  HealthCheckResponse,
  SignalClient,
} from '../proto/csprng/signal/v1/signal';

/** Default backend target when `SIGNAL_GRPC_URL` is unset (signal runtime default). */
export const DEFAULT_SIGNAL_GRPC_URL = 'localhost:50051';

/** Per-call deadline for proxied requests (fail fast, don't hang callers). */
const PROXY_DEADLINE_MS = 5000;

/**
 * Thin translating proxy to the signal runtime (TKT-059, hexagon-lite).
 *
 * The gateway owns NO domain: every `csprng.signal.v1.Signal` RPC is
 * forwarded verbatim to `SIGNAL_GRPC_URL` via the TKT-058 generated
 * grpc-js client. No silent mocks — when the backend is unreachable the
 * call fails with UNAVAILABLE (see error mapping below), never with
 * fabricated entities.
 */
@Injectable()
export class SignalProxyService implements OnModuleDestroy {
  private readonly logger = new Logger(SignalProxyService.name);
  private readonly client: SignalClient;

  constructor() {
    const target = process.env.SIGNAL_GRPC_URL || DEFAULT_SIGNAL_GRPC_URL;
    this.logger.log(`Signal backend target: ${target}`);
    this.client = new SignalClient(target, ChannelCredentials.createInsecure());
  }

  onModuleDestroy() {
    this.client.close();
  }

  enrich(request: EnrichRequest): Promise<EnrichResponse> {
    return new Promise((resolve, reject) => {
      this.client.enrich(
        request,
        new Metadata(),
        { deadline: deadline() },
        (err, response) => {
          if (err) {
            reject(mapProxyError('Enrich', err));
            return;
          }
          resolve(response);
        },
      );
    });
  }

  query(request: GraphQueryRequest): Promise<GraphQueryResponse> {
    return new Promise((resolve, reject) => {
      this.client.query(
        request,
        new Metadata(),
        { deadline: deadline() },
        (err, response) => {
          if (err) {
            reject(mapProxyError('Query', err));
            return;
          }
          resolve(response);
        },
      );
    });
  }

  healthCheck(request: HealthCheckRequest): Promise<HealthCheckResponse> {
    return new Promise((resolve, reject) => {
      this.client.healthCheck(
        request,
        new Metadata(),
        { deadline: deadline() },
        (err, response) => {
          if (err) {
            reject(mapProxyError('HealthCheck', err));
            return;
          }
          resolve(response);
        },
      );
    });
  }
}

function deadline(): Date {
  return new Date(Date.now() + PROXY_DEADLINE_MS);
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
