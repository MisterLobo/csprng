import { Module } from '@nestjs/common';
import { ClientsModule, type ClientGrpc } from '@nestjs/microservices';
import {
  DEFAULT_PROVIDER_JOURNEY_GRPC_URL,
  PROVIDER_JOURNEY_GRPC_CLIENT,
  ProviderJourneyGrpcBackend,
} from './backends';
import { ProviderJourneyController } from './provider-journey.controller';
import { ProviderInvitationController } from './provider-invitation.controller';
import { ProviderInvitationService } from './provider-invitation.service';
import { ProviderProfileController } from './provider-profile.controller';
import {
  TENANT_INVITATION_GRPC_CLIENT,
  DEFAULT_TENANT_INVITATION_GRPC_URL,
  TenantInvitationGrpcBackend,
} from './tenant-invitation-backend';
import { ProviderJoinEvidenceController } from './provider-join-evidence.controller';
import { ProviderRedemptionController } from './provider-redemption.controller';
import {
  PROVIDER_JOURNEY_BACKEND,
  ProviderJourneyService,
} from './provider-journey.service';
import {
  SERVICE_IDENTITY_MINT_CLIENT,
  ServiceIdentityProvider,
  type ServiceIdentityConfig,
} from './service-identity';
import { DEFAULT_CORE_AUTH_GRPC_URL } from '../auth/backends';
import {
  GATEWAY_GRPC_PACKAGES,
  gatewayGrpcClientOptions,
} from '../grpc/grpc-options';

/**
 * Service-identity mint parameters from the environment (TKT-293j §2,
 * §6). All are env-driven; NOTHING is a code literal here. An unset
 * issuer/subject/tenant/roles leaves the provider unconfigured and it
 * fails closed (no token presented). The issuer carries the SAME
 * value as Core's CSPRNG_SUBMIT_EVIDENCE_SERVICE_ISSUERS allowlist
 * entry; a mismatch is a deployment configuration error and surfaces
 * as fail-closed denial at Core's interceptor, never as a literal on
 * either side.
 */
function serviceIdentityConfigFromEnv(): ServiceIdentityConfig {
  const subject = (process.env.PROVIDER_JOURNEY_SERVICE_SUBJECT ?? '').trim();
  const tenantId = (
    process.env.PROVIDER_JOURNEY_SERVICE_TENANT_ID ?? ''
  ).trim();
  const roles = (process.env.PROVIDER_JOURNEY_SERVICE_ROLES ?? '')
    .split(',')
    .map((r) => r.trim())
    .filter((r) => r !== '');
  return {
    // The configured service-identity name (the issuer Core's
    // SubmitEvidence allowlist expects) — env only, never a literal.
    issuer: (process.env.PROVIDER_JOURNEY_SERVICE_IDENTITY ?? '').trim(),
    subject,
    tenantId,
    roles,
  };
}

/**
 * DI shell for the provider-journey translating layer (no domain, proxy only).
 *
 * Registers the `ProviderJourneyGrpcBackend` adapter under the
 * `PROVIDER_JOURNEY_BACKEND` seam: live provider traffic forwards to
 * Core `ProviderJourneyService` (`PROVIDER_JOURNEY_GRPC_URL` →
 * `CORE_GRPC_URL` → `localhost:50051`). Endpoint verification is
 * fail-closed at call time — an unreachable Core surfaces as
 * `UNAVAILABLE` / `DEADLINE_EXCEEDED` and the service translates that
 * to 503 `upstream_unavailable` (never mock success). The generic
 * `invoke` seam is the only contract — no typed per-RPC service methods.
 */
@Module({
  imports: [
    ClientsModule.registerAsync([
      {
        name: PROVIDER_JOURNEY_GRPC_CLIENT,
        useFactory: () =>
          gatewayGrpcClientOptions(
            GATEWAY_GRPC_PACKAGES.provider,
            ['csprng', 'provider', 'v1', 'provider.proto'],
            process.env.PROVIDER_JOURNEY_GRPC_URL ||
              process.env.CORE_GRPC_URL ||
              DEFAULT_PROVIDER_JOURNEY_GRPC_URL,
          ),
      },
      {
        // Service-identity mint client (TKT-293j §6): the SAME Core
        // mesh endpoint (CORE_GRPC_URL) — no new channel, no channel
        // TLS change; the `csprng.auth.v1` package is the MintServiceIdentity
        // surface. The mint-endpoint env read
        // (PROVIDER_JOURNEY_SERVICE_MINT_URL) falls back to the
        // existing CORE_GRPC_URL so both halves name the same
        // deployment endpoint.
        name: SERVICE_IDENTITY_MINT_CLIENT,
        useFactory: () =>
          gatewayGrpcClientOptions(
            GATEWAY_GRPC_PACKAGES.auth,
            ['csprng', 'auth', 'v1', 'auth.proto'],
            process.env.PROVIDER_JOURNEY_SERVICE_MINT_URL ||
              process.env.CORE_GRPC_URL ||
              DEFAULT_CORE_AUTH_GRPC_URL,
          ),
      },
      {
        // TKT-331j: token-scoped invitation client — the SAME Core
        // mesh endpoint and tenant package the frozen
        // tenant-journey lane dials (TENANT_JOURNEY_GRPC_URL →
        // CORE_GRPC_URL → localhost:50051). The tenant-journey
        // lane is FROZEN (user directive 2026-10-22), so this
        // ticket dials through its own client here instead of
        // editing the frozen module.
        name: TENANT_INVITATION_GRPC_CLIENT,
        useFactory: () =>
          gatewayGrpcClientOptions(
            GATEWAY_GRPC_PACKAGES.tenantJourney,
            ['csprng', 'tenant', 'v1', 'tenant.proto'],
            process.env.TENANT_JOURNEY_GRPC_URL ||
              process.env.CORE_GRPC_URL ||
              DEFAULT_TENANT_INVITATION_GRPC_URL,
          ),
      },
    ]),
  ],
  controllers: [
    ProviderJourneyController,
    ProviderJoinEvidenceController,
    ProviderRedemptionController,
    ProviderProfileController,
    ProviderInvitationController,
  ],
  providers: [
    ProviderJourneyService,
    ProviderInvitationService,
    TenantInvitationGrpcBackend,
    {
      provide: PROVIDER_JOURNEY_BACKEND,
      useClass: ProviderJourneyGrpcBackend,
    },
    // The named service-identity seam (TKT-293j §3, §6): acquires the
    // Core service JWT for the SubmitEvidence route only.
    {
      provide: ServiceIdentityProvider,
      useFactory: (mintClient: ClientGrpc) =>
        new ServiceIdentityProvider(mintClient, serviceIdentityConfigFromEnv()),
      inject: [SERVICE_IDENTITY_MINT_CLIENT],
    },
  ],
  exports: [ProviderJourneyService, ServiceIdentityProvider],
})
export class ProviderJourneyModule {}
