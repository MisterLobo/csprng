import type { AvailabilityServiceClient } from '../proto/csprng/availability/v1/availability';

/**
 * DI tokens for the availability gRPC seam.
 *
 * `AVAILABILITY_GRPC_CHANNEL` is the raw Nest `ClientGrpc` proxy; the module
 * maps it onto `AVAILABILITY_GRPC_CLIENT`, the typed
 * `AvailabilityServiceClient` the thin controller consumes.
 */
export const AVAILABILITY_GRPC_CHANNEL = 'AVAILABILITY_GRPC_CHANNEL';
export const AVAILABILITY_GRPC_CLIENT = 'AVAILABILITY_GRPC_CLIENT';

export type { AvailabilityServiceClient };
