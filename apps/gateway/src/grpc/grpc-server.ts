import { Controller } from '@nestjs/common';
import { status } from '@grpc/grpc-js';
import { RpcException } from '@nestjs/microservices';
import { Observable, of } from 'rxjs';
import {
  HealthCheckResponse_ServingStatus,
  HealthControllerMethods,
  type HealthCheckResponse,
  type HealthController,
} from '../proto/grpc/health/v1/health';
import {
  SignalControllerMethods,
  type EnrichRequest,
  type EnrichResponse,
  type GraphQueryRequest,
  type GraphQueryResponse,
  type HealthCheckRequest,
  type HealthCheckResponse as SignalHealthCheckResponse,
  type SignalController,
} from '../proto/csprng/signal/v1/signal';
import { SignalProxyService } from './signal-proxy.service';

/**
 * Gateway gRPC face (TKT-059 server, TKT-119 NestJS transport).
 *
 * Bootstrap choice: `@nestjs/microservices` `Transport.GRPC` with
 * `@GrpcMethod` controllers (wired by the ts-proto-generated
 * `*ControllerMethods()` decorators), served alongside HTTP via
 * `connectMicroservice`/`startAllMicroservices` in `main.ts`. The handlers
 * stay a thin translating proxy: health is answered locally (static SERVING
 * — the gateway has no serving-state transitions to stream), every `Signal`
 * RPC delegates to `SignalProxyService`, and proxy failures travel back with
 * their code/details preserved: the NestJS `RpcProxy` converts any
 * non-`RpcException` rejection to `UNKNOWN`, so the controllers translate
 * the proxy `ServiceError` to `RpcException({code, details, message})`,
 * which the gRPC server forwards verbatim (`serverErrorToStatus`).
 */

/** gRPC health face: static SERVING answers, no backend involved. */
@Controller()
@HealthControllerMethods()
export class HealthGrpcController implements HealthController {
  check(): HealthCheckResponse {
    return { status: HealthCheckResponse_ServingStatus.SERVING };
  }

  /**
   * Trivial Watch: emit one SERVING snapshot and close. Reasoning: the gateway
   * has no serving-state transitions to stream (its health is static; backend
   * health is per-RPC via the proxy, not a watchable feed), so a single-shot
   * snapshot satisfies the contract without pretending to push updates.
   */
  watch(): Observable<HealthCheckResponse> {
    return of({ status: HealthCheckResponse_ServingStatus.SERVING });
  }
}

/** Translate a proxy failure to the wire error the gRPC server forwards.
 * The proxy rejects with a `ServiceError` (code-preserving mapping); the
 * controller must surface it as `RpcException`, because the NestJS `RpcProxy`
 * maps any other rejection to `UNKNOWN` (verified against
 * `@nestjs/microservices` 11.0.0 `rpc-proxy.js` /
 * `base-rpc-exception-filter.js` + grpc-js `serverErrorToStatus`). Unknown
 * shapes fall back to `INTERNAL`, mirroring the old raw-server `toCallback`
 * rebuild. */
export function toRpcException(err: unknown): RpcException {
  if (
    err !== null &&
    typeof err === 'object' &&
    'code' in err &&
    typeof err.code === 'number'
  ) {
    const message = err instanceof Error ? err.message : 'backend error';
    const details =
      'details' in err && typeof err.details === 'string'
        ? err.details
        : message;
    return new RpcException({
      code: err.code,
      details,
      message,
      ...('metadata' in err ? { metadata: err.metadata } : {}),
    });
  }
  const message = err instanceof Error ? err.message : 'unknown error';
  return new RpcException({
    code: status.INTERNAL,
    details: message,
    message,
  });
}

/** Signal translating face: every RPC forwards verbatim to the backend. */
@Controller()
@SignalControllerMethods()
export class SignalGrpcController implements SignalController {
  constructor(private readonly proxy: SignalProxyService) {}

  async enrich(request: EnrichRequest): Promise<EnrichResponse> {
    try {
      return await this.proxy.enrich(request);
    } catch (err) {
      throw toRpcException(err);
    }
  }

  async query(request: GraphQueryRequest): Promise<GraphQueryResponse> {
    try {
      return await this.proxy.query(request);
    } catch (err) {
      throw toRpcException(err);
    }
  }

  async healthCheck(
    request: HealthCheckRequest,
  ): Promise<SignalHealthCheckResponse> {
    try {
      return await this.proxy.healthCheck(request);
    } catch (err) {
      throw toRpcException(err);
    }
  }
}
