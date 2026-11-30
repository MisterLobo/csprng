import type { ProviderReadServiceClient } from '../proto/csprng/provider/v1/provider';

/**
 * DI tokens for the provider-read gRPC seam.
 *
 * `PROVIDER_GRPC_CHANNEL` is the raw Nest `ClientGrpc` proxy; the module
 * maps it onto `PROVIDER_GRPC_CLIENT`, the typed
 * `ProviderReadServiceClient` the thin controller consumes.
 */
export const PROVIDER_GRPC_CHANNEL = 'PROVIDER_GRPC_CHANNEL';
export const PROVIDER_GRPC_CLIENT = 'PROVIDER_GRPC_CLIENT';

export type { ProviderReadServiceClient };
