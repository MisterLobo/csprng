import { INestApplication } from '@nestjs/common';
import { Test } from '@nestjs/testing';
import { AddressInfo } from 'net';
import { AppModule } from '../app/app.module';

/**
 * HTTP platform-contract tests (TKT-059): the scaffold `api` prefix is kept,
 * while the probe paths serve at root with core/signal-matching bodies.
 */
describe('HTTP health contract', () => {
  let app: INestApplication;
  let baseUrl: string;

  beforeAll(async () => {
    const moduleRef = await Test.createTestingModule({
      imports: [AppModule],
    }).compile();
    app = moduleRef.createNestApplication();
    // Mirror main.ts: probes excluded from the global prefix.
    app.setGlobalPrefix('api', { exclude: ['healthz', 'readyz', 'metrics'] });
    await app.listen(0);
    const address = app.getHttpServer().address() as AddressInfo;
    baseUrl = `http://127.0.0.1:${address.port}`;
  });

  afterAll(async () => {
    await app.close();
  });

  it('GET /healthz returns 200 with body ok', async () => {
    const res = await fetch(`${baseUrl}/healthz`);
    expect(res.status).toBe(200);
    expect(await res.text()).toBe('ok');
  });

  it('GET /readyz returns 200 with body ok', async () => {
    const res = await fetch(`${baseUrl}/readyz`);
    expect(res.status).toBe(200);
    expect(await res.text()).toBe('ok');
  });

  it('GET /metrics returns 200 with a Prometheus stub', async () => {
    const res = await fetch(`${baseUrl}/metrics`);
    expect(res.status).toBe(200);
    const body = await res.text();
    expect(body).toContain('csprng_gateway_requests_total');
    expect(body).toContain('# TYPE csprng_gateway_requests_total counter');
  });

  it('keeps the scaffold route under the api prefix', async () => {
    const res = await fetch(`${baseUrl}/api`);
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ message: 'Hello API' });
  });
});
