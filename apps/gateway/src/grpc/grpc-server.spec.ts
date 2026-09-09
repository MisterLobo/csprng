import {
  ChannelCredentials,
  Server,
  ServerCredentials,
  ServiceError,
  status,
} from '@grpc/grpc-js';
import { createServer } from 'net';
import {
  HealthCheckResponse_ServingStatus,
  HealthClient,
} from '../proto/grpc/health/v1/health';
import {
  EnrichRequest,
  EnrichResponse,
  HealthCheckResponse as SignalHealthCheckResponse,
  SignalClient,
  SignalService,
} from '../proto/csprng/signal/v1/signal';
import { startGrpcServer, stopGrpcServer } from './grpc-server';
import { SignalProxyService } from './signal-proxy.service';

/** Bind an ephemeral port, close it, and hand the number back. */
async function freePort(): Promise<number> {
  const srv = createServer();
  await new Promise<void>((resolve) => srv.listen(0, '127.0.0.1', resolve));
  const port = (srv.address() as { port: number }).port;
  await new Promise<void>((resolve) => srv.close(() => resolve()));
  return port;
}

function checkAsync(
  client: HealthClient,
): Promise<{ status: HealthCheckResponse_ServingStatus }> {
  return new Promise((resolve, reject) => {
    client.check({ service: '' }, (err, res) => {
      if (err) {
        reject(err);
        return;
      }
      resolve(res);
    });
  });
}

function enrichAsync(
  client: SignalClient,
  request: EnrichRequest,
): Promise<EnrichResponse> {
  return new Promise((resolve, reject) => {
    client.enrich(request, (err, res) => {
      if (err) {
        reject(err);
        return;
      }
      resolve(res);
    });
  });
}

function healthCheckAsync(
  client: SignalClient,
): Promise<SignalHealthCheckResponse> {
  return new Promise((resolve, reject) => {
    client.healthCheck({ service: '' }, (err, res) => {
      if (err) {
        reject(err);
        return;
      }
      resolve(res);
    });
  });
}

const OLD_ENV = process.env.SIGNAL_GRPC_URL;

describe('gRPC server (health + Signal proxy)', () => {
  afterEach(() => {
    if (OLD_ENV === undefined) {
      delete process.env.SIGNAL_GRPC_URL;
    } else {
      process.env.SIGNAL_GRPC_URL = OLD_ENV;
    }
  });

  it('Health/Check returns SERVING', async () => {
    process.env.SIGNAL_GRPC_URL = `127.0.0.1:${await freePort()}`;
    const proxy = new SignalProxyService();
    const port = await freePort();
    const server = await startGrpcServer(proxy, port);
    try {
      const client = new HealthClient(
        `127.0.0.1:${port}`,
        ChannelCredentials.createInsecure(),
      );
      const res = await checkAsync(client);
      expect(res.status).toBe(HealthCheckResponse_ServingStatus.SERVING);
      client.close();
    } finally {
      await stopGrpcServer(server);
      proxy.onModuleDestroy();
    }
  });

  it('Health/Watch emits a SERVING snapshot', async () => {
    process.env.SIGNAL_GRPC_URL = `127.0.0.1:${await freePort()}`;
    const proxy = new SignalProxyService();
    const port = await freePort();
    const server = await startGrpcServer(proxy, port);
    try {
      const client = new HealthClient(
        `127.0.0.1:${port}`,
        ChannelCredentials.createInsecure(),
      );
      const first = await new Promise<{ status: number }>((resolve, reject) => {
        const stream = client.watch({ service: '' });
        stream.on('data', (msg) => {
          stream.cancel();
          resolve(msg);
        });
        stream.on('error', reject);
      });
      expect(first.status).toBe(HealthCheckResponse_ServingStatus.SERVING);
      client.close();
    } finally {
      await stopGrpcServer(server);
      proxy.onModuleDestroy();
    }
  });

  it('Signal proxy forwards to the backend (reachability)', async () => {
    // Fake signal backend speaking the real wire contract.
    const backend = new Server();
    backend.addService(SignalService, {
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      enrich: (call: any, callback: any) =>
        callback(null, {
          entities: call.request.entityIds.map((id: string) => ({
            id,
            type: 'entity',
            attributes: { enriched: 'true' },
            score: 0.95,
          })),
        }),
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      query: (call: any, callback: any) =>
        callback(null, { results: [], totalCount: 0 }),
      // eslint-disable-next-line @typescript-eslint/no-explicit-any
      healthCheck: (_call: any, callback: any) =>
        callback(null, { healthy: true, message: 'backend ok' }),
    });
    const backendPort = await freePort();
    await new Promise<void>((resolve, reject) =>
      backend.bindAsync(
        `127.0.0.1:${backendPort}`,
        ServerCredentials.createInsecure(),
        (err) => (err ? reject(err) : resolve()),
      ),
    );

    process.env.SIGNAL_GRPC_URL = `127.0.0.1:${backendPort}`;
    const proxy = new SignalProxyService();
    const gatewayPort = await freePort();
    const gateway = await startGrpcServer(proxy, gatewayPort);
    try {
      const client = new SignalClient(
        `127.0.0.1:${gatewayPort}`,
        ChannelCredentials.createInsecure(),
      );
      const enriched = await enrichAsync(client, {
        query: 'q',
        entityIds: ['e1'],
        context: {},
      });
      expect(enriched.entities).toHaveLength(1);
      expect(enriched.entities[0].id).toBe('e1');

      const health = await healthCheckAsync(client);
      expect(health.healthy).toBe(true);
      expect(health.message).toBe('backend ok');
      client.close();
    } finally {
      await stopGrpcServer(gateway);
      proxy.onModuleDestroy();
      await new Promise<void>((resolve) =>
        backend.tryShutdown(() => resolve()),
      );
    }
  });

  it('Signal proxy maps backend-down to UNAVAILABLE (no silent mocks)', async () => {
    process.env.SIGNAL_GRPC_URL = `127.0.0.1:${await freePort()}`;
    const proxy = new SignalProxyService();
    const gatewayPort = await freePort();
    const gateway = await startGrpcServer(proxy, gatewayPort);
    try {
      const client = new SignalClient(
        `127.0.0.1:${gatewayPort}`,
        ChannelCredentials.createInsecure(),
      );
      const err = await enrichAsync(client, {
        query: 'q',
        entityIds: ['e1'],
        context: {},
      }).then(
        () => null,
        (e: ServiceError) => e,
      );
      expect(err).not.toBeNull();
      expect(err?.code).toBe(status.UNAVAILABLE);
      client.close();
    } finally {
      await stopGrpcServer(gateway);
      proxy.onModuleDestroy();
    }
  }, 15000);
});
