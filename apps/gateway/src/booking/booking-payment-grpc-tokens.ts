import { Metadata } from '@grpc/grpc-js';
import type { Observable } from 'rxjs';

export const CONSUMER_PAYMENT_GRPC_CHANNEL = 'CONSUMER_PAYMENT_GRPC_CHANNEL';
export const CONSUMER_PAYMENT_GRPC_CLIENT = 'CONSUMER_PAYMENT_GRPC_CLIENT';

/** Values pinned by `consumer-payment.proto` (ts-proto would generate these). */
export const CONSUMER_PAYMENT_PACKAGE = 'csprng.booking.v1';
export const CONSUMER_PAYMENT_SERVICE_NAME = 'ConsumerPaymentService';

/**
 * Thin typed surface of the additive gRPC client. The wire contract lives in
 * the sibling `consumer-payment.proto` the transport loads at runtime; this
 * interface only gives the Nest `ClientGrpc` proxy its compile-time shape, so
 * no generated stub is committed (apps/gateway/.gitignore).
 */
export interface ConsumerSetupIntentRequest {
  bookingId: string;
  idempotencyKey: string;
}

export interface ConsumerSetupIntentResponse {
  clientSecret: string;
}

export interface ConsumerSaveMethodRequest {
  bookingId: string;
  paymentMethodRef: string;
  idempotencyKey: string;
}

export interface ConsumerSaveMethodResponse {
  saved: boolean;
}

export interface ConsumerPaymentServiceClient {
  createPaymentSetupIntent(
    request: ConsumerSetupIntentRequest,
    metadata?: Metadata,
  ): Observable<ConsumerSetupIntentResponse>;
  savePaymentMethod(
    request: ConsumerSaveMethodRequest,
    metadata?: Metadata,
  ): Observable<ConsumerSaveMethodResponse>;
}
