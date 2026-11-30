import { join } from 'node:path';
import { Transport, type GrpcOptions } from '@nestjs/microservices';
import { protobufPackage as authPackage } from '../proto/csprng/auth/v1/auth';
import { protobufPackage as auditPackage } from '../proto/csprng/audit/v1/audit';
import { protobufPackage as healthPackage } from '../proto/grpc/health/v1/health';
import { protobufPackage as opaquePackage } from '../proto/csprng/signal/v1/opaque';
import { protobufPackage as providerPackage } from '../proto/csprng/provider/v1/provider';
import { protobufPackage as signalPackage } from '../proto/csprng/signal/v1/signal';
import { protobufPackage as searchPackage } from '../proto/csprng/search/v1/search';
import { protobufPackage as tenantPackage } from '../proto/csprng/tenant/v1/tenant';

/**
 * Shared gRPC transport options for the gateway thin proxy (TKT-119).
 *
 * Every gateway client (`ClientGrpc` via `ClientsModule`) and the gateway
 * server (`Transport.GRPC` microservice) load the same `.proto` sources the
 * TypeScript stubs are generated from, so the transport can never drift from
 * the checked-in contracts. Loader options are pinned explicitly rather than
 * inherited from `@grpc/proto-loader` defaults:
 * - `keepCase: false` — field names arrive camelCased, matching the ts-proto
 *   interfaces the mappers are written against;
 * - `enums: Number` — enums arrive numeric, matching the ts-proto numeric
 *   enums (`toRestStatus` and friends compare numbers);
 * - `longs: Number` — int64s (notably `Timestamp.seconds`) arrive numeric;
 *   epoch seconds fit `Number` safely;
 * - `defaults: true` — absent scalars/repeated decode to zero values/`[]`,
 *   reproducing the static-stub decode semantics the mappers rely on;
 * - `oneofs: true` — oneof members stay readable as plain fields.
 */
const GATEWAY_GRPC_LOADER = {
  keepCase: false,
  longs: Number,
  enums: Number,
  defaults: true,
  oneofs: true,
};

/** Proto package names, sourced from the generated stubs (no magic strings). */
export const GATEWAY_GRPC_PACKAGES = {
  signal: signalPackage,
  health: healthPackage,
  opaqueAuth: opaquePackage,
  auth: authPackage,
  tenantJourney: tenantPackage,
  audit: auditPackage,
  search: searchPackage,
  provider: providerPackage,
};

/** Repo-root `proto/` directory (dev `src/`, test, and compiled `dist/` share depth). */
export function gatewayProtoRoot(): string {
  return join(__dirname, '..', '..', '..', '..', 'proto');
}

/** Absolute path to one `.proto` source under the repo-root `proto/` tree. */
export function gatewayProtoPath(...segments: string[]): string {
  return join(gatewayProtoRoot(), ...segments);
}

/** `.proto` sources served by the gateway gRPC face (health + Signal proxy). */
export function gatewayGrpcServerProtoPaths(): string[] {
  return [
    gatewayProtoPath('csprng', 'signal', 'v1', 'signal.proto'),
    gatewayProtoPath('grpc', 'health', 'v1', 'health.proto'),
  ];
}

/** Microservice options for the gateway gRPC face (used by `main.ts`). */
export function gatewayGrpcServerOptions(url: string): GrpcOptions {
  return {
    transport: Transport.GRPC,
    options: {
      url,
      package: [GATEWAY_GRPC_PACKAGES.signal, GATEWAY_GRPC_PACKAGES.health],
      protoPath: gatewayGrpcServerProtoPaths(),
      loader: GATEWAY_GRPC_LOADER,
    },
  };
}

/**
 * Client options for one backend package (used by `ClientsModule`
 * `registerAsync` factories — evaluated at module init so the `*_GRPC_URL`
 * env reads keep constructor-time semantics for tests and deploys alike).
 */
export function gatewayGrpcClientOptions(
  pkg: string,
  protoRel: string[],
  url: string,
): GrpcOptions {
  return {
    transport: Transport.GRPC,
    options: {
      url,
      package: pkg,
      protoPath: [gatewayProtoPath(...protoRel)],
      loader: GATEWAY_GRPC_LOADER,
    },
  };
}
