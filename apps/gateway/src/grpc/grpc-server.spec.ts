import { createRequire } from 'node:module';
import { Controller, INestApplication } from '@nestjs/common';
import { Test, TestingModule } from '@nestjs/testing';
import { status } from '@grpc/grpc-js';
import { ClientsModule, type ClientGrpc } from '@nestjs/microservices';
import { firstValueFrom } from 'rxjs';
import { createServer } from 'net';
import {
  HealthCheckResponse_ServingStatus,
  type HealthCheckResponse,
  type HealthClient,
} from '../proto/grpc/health/v1/health';
import {
  SignalControllerMethods,
  type EnrichResponse,
  type GraphQueryResponse,
  type HealthCheckResponse as SignalHealthCheckResponse,
  type SignalClient,
  type SignalController,
} from '../proto/csprng/signal/v1/signal';
import {
  GATEWAY_GRPC_PACKAGES,
  gatewayGrpcClientOptions,
  gatewayGrpcServerOptions,
} from './grpc-options';
import { toRpcException } from './grpc-server';
import { GrpcModule } from './grpc.module';

/** Bind an ephemeral port, close it, and hand the number back. */
async function freePort(): Promise<number> {
  const srv = createServer();
  await new Promise<void>((resolve) => srv.listen(0, '127.0.0.1', resolve));
  const port = (srv.address() as { port: number }).port;
  await new Promise<void>((resolve) => srv.close(() => resolve()));
  return port;
}

/**
 * Fake signal backend speaking the real wire contract (NestJS microservice).
 * Proves the gateway proxy against protobuf on the wire — never an in-process
 * stub of the proxy itself.
 */
@Controller()
@SignalControllerMethods()
class FakeSignalController implements SignalController {
  enrich(request: { query: string; entityIds: string[] }): EnrichResponse {
    return {
      entities: request.entityIds.map((id: string) => ({
        id,
        type: 'entity',
        attributes: { enriched: 'true' },
        score: 0.95,
      })),
    };
  }

  query(): GraphQueryResponse {
    return { results: [], totalCount: 0 };
  }

  healthCheck(): SignalHealthCheckResponse {
    return { healthy: true, message: 'backend ok' };
  }
}

async function startFakeBackend(port: number): Promise<INestApplication> {
  const moduleRef = await Test.createTestingModule({
    controllers: [FakeSignalController],
  }).compile();
  const app = moduleRef.createNestApplication();
  app.connectMicroservice(
    gatewayGrpcClientOptions(
      GATEWAY_GRPC_PACKAGES.signal,
      ['csprng', 'signal', 'v1', 'signal.proto'],
      `127.0.0.1:${port}`,
    ),
  );
  await app.init();
  await app.startAllMicroservices();
  return app;
}

/** Gateway under test: real proxy + NestJS gRPC face, backend via env. */
async function startGateway(
  backendTarget: string,
  port: number,
): Promise<INestApplication> {
  const prev = process.env.SIGNAL_GRPC_URL;
  process.env.SIGNAL_GRPC_URL = backendTarget;
  try {
    const moduleRef = await Test.createTestingModule({
      imports: [GrpcModule],
    }).compile();
    const app = moduleRef.createNestApplication();
    await app.init();
    app.connectMicroservice(gatewayGrpcServerOptions(`127.0.0.1:${port}`));
    await app.startAllMicroservices();
    return app;
  } finally {
    if (prev === undefined) {
      delete process.env.SIGNAL_GRPC_URL;
    } else {
      process.env.SIGNAL_GRPC_URL = prev;
    }
  }
}

const GATEWAY_SIGNAL_TEST_CLIENT = 'GATEWAY_SIGNAL_TEST_CLIENT';
const GATEWAY_HEALTH_TEST_CLIENT = 'GATEWAY_HEALTH_TEST_CLIENT';

/** Test driver: NestJS gRPC clients against the gateway face. */
async function startTestClients(gatewayPort: number): Promise<{
  moduleRef: TestingModule;
  signal: SignalClient;
  health: HealthClient;
}> {
  const moduleRef = await Test.createTestingModule({
    imports: [
      ClientsModule.register([
        {
          name: GATEWAY_SIGNAL_TEST_CLIENT,
          ...gatewayGrpcClientOptions(
            GATEWAY_GRPC_PACKAGES.signal,
            ['csprng', 'signal', 'v1', 'signal.proto'],
            `127.0.0.1:${gatewayPort}`,
          ),
        },
        {
          name: GATEWAY_HEALTH_TEST_CLIENT,
          ...gatewayGrpcClientOptions(
            GATEWAY_GRPC_PACKAGES.health,
            ['grpc', 'health', 'v1', 'health.proto'],
            `127.0.0.1:${gatewayPort}`,
          ),
        },
      ]),
    ],
  }).compile();
  const signal = moduleRef
    .get<ClientGrpc>(GATEWAY_SIGNAL_TEST_CLIENT)
    .getService<SignalClient>('Signal');
  const health = moduleRef
    .get<ClientGrpc>(GATEWAY_HEALTH_TEST_CLIENT)
    .getService<HealthClient>('Health');
  return { moduleRef, signal, health };
}

async function closeTestClients(moduleRef: TestingModule): Promise<void> {
  moduleRef
    .get<ClientGrpc>(GATEWAY_SIGNAL_TEST_CLIENT)
    .getClientByServiceName<{ close(): void }>('Signal')
    .close();
  moduleRef
    .get<ClientGrpc>(GATEWAY_HEALTH_TEST_CLIENT)
    .getClientByServiceName<{ close(): void }>('Health')
    .close();
  await moduleRef.close();
}

describe('gRPC server (health + Signal proxy)', () => {
  /**
   * The class-identity invariant behind code preservation, pinned directly so
   * a regression is named rather than surfacing as a mystery `UNKNOWN` on the
   * wire. `BaseRpcExceptionFilter.catch` keeps a rejection's canonical code
   * only when it passes `exception instanceof RpcException` against the
   * `@nestjs/microservices` that `@nestjs/core` itself resolved. An isolated
   * package-manager store may nest a second instantiation under `@nestjs/core`
   * (it is an optional peer), in which case the gateway's statically imported
   * class is a different object and the gate fails closed.
   *
   * This resolves the class the same way the framework does, independently of
   * the production code path, so it fails if either side drifts. It is not a
   * lock-in on the workaround: in a deduplicated tree both resolutions are the
   * same module and this still passes.
   */
  it('toRpcException builds the exception class the installed filter gates on', () => {
    const coreEntry = createRequire(__filename).resolve(
      '@nestjs/core/package.json',
    );
    const { RpcException: FilterRpcException } = createRequire(coreEntry)(
      '@nestjs/microservices',
    ) as { RpcException: new (e: unknown) => Error };

    const translated = toRpcException({
      code: status.UNAVAILABLE,
      message: 'backend down',
    });

    expect(translated).toBeInstanceOf(FilterRpcException);
    // And the payload the filter re-throws is the one grpc-js reads the code
    // from, so the translation is not lost between filter and wire.
    expect(
      (translated as unknown as { getError(): { code: number } }).getError()
        .code,
    ).toBe(status.UNAVAILABLE);
  });

  it('Health/Check returns SERVING', async () => {
    const gatewayPort = await freePort();
    const gateway = await startGateway(
      `127.0.0.1:${await freePort()}`,
      gatewayPort,
    );
    const clients = await startTestClients(gatewayPort);
    try {
      const res: HealthCheckResponse = await firstValueFrom(
        clients.health.check({ service: '' }),
      );
      expect(res.status).toBe(HealthCheckResponse_ServingStatus.SERVING);
    } finally {
      await closeTestClients(clients.moduleRef);
      await gateway.close();
    }
  });

  it('Health/Watch emits a SERVING snapshot', async () => {
    const gatewayPort = await freePort();
    const gateway = await startGateway(
      `127.0.0.1:${await freePort()}`,
      gatewayPort,
    );
    const clients = await startTestClients(gatewayPort);
    try {
      const first: HealthCheckResponse = await firstValueFrom(
        clients.health.watch({ service: '' }),
      );
      expect(first.status).toBe(HealthCheckResponse_ServingStatus.SERVING);
    } finally {
      await closeTestClients(clients.moduleRef);
      await gateway.close();
    }
  });

  it('Signal proxy forwards to the backend (reachability)', async () => {
    const backendPort = await freePort();
    const backend = await startFakeBackend(backendPort);
    const gatewayPort = await freePort();
    const gateway = await startGateway(`127.0.0.1:${backendPort}`, gatewayPort);
    const clients = await startTestClients(gatewayPort);
    try {
      const enriched = await firstValueFrom(
        clients.signal.enrich({ query: 'q', entityIds: ['e1'], context: {} }),
      );
      expect(enriched.entities).toHaveLength(1);
      expect(enriched.entities[0].id).toBe('e1');

      const health: SignalHealthCheckResponse = await firstValueFrom(
        clients.signal.healthCheck({ service: '' }),
      );
      expect(health.healthy).toBe(true);
      expect(health.message).toBe('backend ok');
    } finally {
      await closeTestClients(clients.moduleRef);
      await gateway.close();
      await backend.close();
    }
  });

  it('Signal proxy maps backend-down to UNAVAILABLE (no silent mocks)', async () => {
    const gatewayPort = await freePort();
    const gateway = await startGateway(
      `127.0.0.1:${await freePort()}`,
      gatewayPort,
    );
    const clients = await startTestClients(gatewayPort);
    try {
      const err = await firstValueFrom(
        clients.signal.enrich({ query: 'q', entityIds: ['e1'], context: {} }),
      ).then(
        () => null,
        (e: { code?: unknown }) => e,
      );
      expect(err).not.toBeNull();
      expect(err?.code).toBe(status.UNAVAILABLE);
    } finally {
      await closeTestClients(clients.moduleRef);
      await gateway.close();
    }
  }, 15000);
});
