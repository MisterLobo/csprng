import type { BookingJourneyServiceClient } from '../proto/csprng/booking/v1/booking';

/**
 * DI tokens for the booking journey gRPC seam.
 *
 * `BOOKING_GRPC_CHANNEL` is the raw Nest `ClientGrpc` proxy; the module maps
 * it onto `BOOKING_JOURNEY_GRPC_CLIENT`, the typed
 * `BookingJourneyServiceClient` the thin controllers consume.
 */
export const BOOKING_GRPC_CHANNEL = 'BOOKING_GRPC_CHANNEL';
export const BOOKING_JOURNEY_GRPC_CLIENT = 'BOOKING_JOURNEY_GRPC_CLIENT';

export type { BookingJourneyServiceClient };
