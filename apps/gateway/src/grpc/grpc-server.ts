import { createRequire } from 'node:module';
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

/**
 * The `RpcException` class that the *installed* microservice exception filter
 * gates on, resolved through `@nestjs/core` exactly the way the framework
 * resolves it (`@nestjs/core` loads it via `loadPackage`, i.e. a `require`
 * from its own directory).
 *
 * Reasoning: `BaseRpcExceptionFilter.catch` decides whether a rejection keeps
 * its canonical code with `exception instanceof RpcException`. `@nestjs/core`
 * declares `@nestjs/microservices` as an *optional peer*, so a package manager
 * using an isolated store (bun's `.bun` layout does) may materialise one
 * instantiation for the workspace's direct dependency and a second one nested
 * under `@nestjs/core`. Same version, different module objects. The gate then
 * fails closed: the filter takes its `handleUnknownError` branch, and every
 * backend-down reaches the caller as `UNKNOWN` (2) with the literal details
 * `"Internal server error"` — the backend's real code and message are both
 * discarded, and the caller's retry policy sees a non-retriable code where the
 * contract is retriable `UNAVAILABLE` (14). Measured on this tree: the
 * backend-down pin received 2.
 *
 * Resolving through the same directory `@nestjs/core` resolves from makes the
 * identity hold in a deduplicated tree (both sides are one module) *and* in a
 * duplicated one. If that resolution ever fails, fall back to the statically
 * imported class: that is the previous behaviour, and it is still correct
 * whenever the tree holds a single instantiation.
 */
function resolveFilterRpcException(): typeof RpcException {
  try {
    const coreEntry = createRequire(__filename).resolve(
      '@nestjs/core/package.json',
    );
    const required = createRequire(coreEntry)('@nestjs/microservices') as {
      RpcException?: typeof RpcException;
    };
    return typeof required.RpcException === 'function'
      ? required.RpcException
      : RpcException;
  } catch {
    return RpcException;
  }
}

const FilterRpcException = resolveFilterRpcException();

/** Translate a proxy failure to the wire error the gRPC server forwards.
 *  The proxy rejects with a `ServiceError` (code-preserving mapping); the
 *  controller must surface it as an `RpcException`, because the NestJS `RpcProxy`
 *  maps any other rejection to `UNKNOWN` (verified against
 *  `@nestjs/microservices` 11.0.0 `rpc-proxy.js` /
 *  `base-rpc-exception-filter.js` + grpc-js `serverErrorToStatus`). Unknown
 *  shapes fall back to `INTERNAL`, mirroring the old raw-server `toCallback`
 *  rebuild. The instance is built from `FilterRpcException`, not from the
 *  statically imported `RpcException`, so the filter's `instanceof` gate holds
 *  even when the install tree holds more than one copy of
 *  `@nestjs/microservices` — see `resolveFilterRpcException`. */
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
    return new FilterRpcException({
      code: err.code,
      details,
      message,
      ...('metadata' in err ? { metadata: err.metadata } : {}),
    });
  }
  const message = err instanceof Error ? err.message : 'unknown error';
  return new FilterRpcException({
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
