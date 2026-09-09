import { Controller, Get, Header } from '@nestjs/common';

/**
 * Platform health contract (TKT-059).
 *
 * Same path/body semantics as core and signal: `GET /healthz` → `ok`,
 * `GET /readyz` → `ok`, `GET /metrics` → Prometheus stub, all 200.
 * Mounted WITHOUT the global `api` prefix (see `main.ts` exclude list) so
 * probe tooling hits the platform-standard root paths. Unauthenticated by
 * design — same as core/signal probes.
 */
@Controller()
export class HealthController {
  @Get('healthz')
  @Header('Content-Type', 'text/plain')
  healthz(): string {
    return 'ok';
  }

  @Get('readyz')
  @Header('Content-Type', 'text/plain')
  readyz(): string {
    // No downstream dependency probes yet (no NATS/DB/Temporal clients in
    // the gateway). Returns `ok` like signal's stub; per-dependency
    // readiness is a follow-up once clients land.
    return 'ok';
  }

  @Get('metrics')
  @Header('Content-Type', 'text/plain; version=0.0.4')
  metrics(): string {
    // Prometheus stub mirroring signal's shape (HELP + TYPE lines for the
    // runtime request counter). A real registry lands with OTel wiring.
    return (
      '# HELP csprng_gateway_requests_total Total requests.\n' +
      '# TYPE csprng_gateway_requests_total counter\n'
    );
  }
}
