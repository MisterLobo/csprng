import { Logger } from '@nestjs/common';
import {
  Server,
  ServerCredentials,
  ServerUnaryCall,
  ServerWritableStream,
  ServiceError,
  handleUnaryCall,
  status,
} from '@grpc/grpc-js';
import {
  HealthCheckRequest,
  HealthCheckResponse,
  HealthCheckResponse_ServingStatus,
  HealthService,
} from '../proto/grpc/health/v1/health';
import {
  EnrichRequest,
  EnrichResponse,
  GraphQueryRequest,
  GraphQueryResponse,
  HealthCheckRequest as SignalHealthCheckRequest,
  HealthCheckResponse as SignalHealthCheckResponse,
  SignalService,
} from '../proto/csprng/signal/v1/signal';
import { SignalProxyService } from './signal-proxy.service';

const logger = new Logger('GrpcServer');

/**
 * In-process gRPC server (TKT-059).
 *
 * Bootstrap choice: raw `@grpc/grpc-js` Server, NOT `@nestjs/microservices`.
 * Reasoning: the TKT-058 ts-proto stubs already emit grpc-js service
 * definitions (`HealthService`, `SignalService` with serialize/deserialize
 * wired) that plug straight into `server.addService()`. `@nestjs/microservices`
 * would add a second client/handler stack (its own decorator model plus a new
 * `@nestjs/microservices` dependency) without reusing those stubs — more
 * surface, no gain for a thin translating proxy.
 */

type HealthCheckCall = ServerUnaryCall<HealthCheckRequest, HealthCheckResponse>;
type HealthWatchCall = ServerWritableStream<
  HealthCheckRequest,
  HealthCheckResponse
>;

function check(
  _call: HealthCheckCall,
  callback: (err: ServiceError | null, res?: HealthCheckResponse) => void,
): void {
  callback(null, { status: HealthCheckResponse_ServingStatus.SERVING });
}

/**
 * Trivial Watch: emit one SERVING snapshot and close. Reasoning: the gateway
 * has no serving-state transitions to stream (its health is static; backend
 * health is per-RPC via the proxy, not a watchable feed), so a single-shot
 * snapshot satisfies the contract without pretending to push updates.
 */
function watch(call: HealthWatchCall): void {
  call.write({ status: HealthCheckResponse_ServingStatus.SERVING });
  call.end();
}

function toCallback<T>(
  promise: Promise<T>,
  callback: (err: ServiceError | null, res?: T) => void,
): void {
  promise.then(
    (res) => callback(null, res),
    (err: ServiceError) =>
      callback(
        {
          name: err.name ?? 'Error',
          message: err.message,
          code: err.code ?? status.INTERNAL,
          details: err.details ?? err.message,
          metadata: err.metadata,
        } as ServiceError,
        undefined,
      ),
  );
}

/** Build (but do not bind) the gRPC server with health + Signal proxy. */
export function createGrpcServer(proxy: SignalProxyService): Server {
  const server = new Server();

  server.addService(HealthService, {
    check,
    watch,
  });

  const enrich: handleUnaryCall<EnrichRequest, EnrichResponse> = (
    call,
    callback,
  ) => toCallback(proxy.enrich(call.request), callback);
  const query: handleUnaryCall<GraphQueryRequest, GraphQueryResponse> = (
    call,
    callback,
  ) => toCallback(proxy.query(call.request), callback);
  const healthCheck: handleUnaryCall<
    SignalHealthCheckRequest,
    SignalHealthCheckResponse
  > = (call, callback) => toCallback(proxy.healthCheck(call.request), callback);

  server.addService(SignalService, { enrich, query, healthCheck });

  return server;
}

/** Bind `server` on `port` (0.0.0.0); rejects if the port cannot be bound. */
export function startGrpcServer(
  proxy: SignalProxyService,
  port: number,
): Promise<Server> {
  const server = createGrpcServer(proxy);
  return new Promise((resolve, reject) => {
    server.bindAsync(
      `0.0.0.0:${port}`,
      ServerCredentials.createInsecure(),
      (err, boundPort) => {
        if (err) {
          logger.error(`gRPC bind failed on :${port}: ${err.message}`);
          reject(err);
          return;
        }
        logger.log(`gRPC server listening on :${boundPort}`);
        resolve(server);
      },
    );
  });
}

/** Graceful drain: refuse new RPCs, wait for in-flight, then close. */
export function stopGrpcServer(server: Server): Promise<void> {
  return new Promise((resolve) => {
    server.tryShutdown((err) => {
      if (err) {
        logger.warn(`gRPC graceful shutdown failed, forcing: ${err.message}`);
        server.forceShutdown();
      }
      resolve();
    });
  });
}
