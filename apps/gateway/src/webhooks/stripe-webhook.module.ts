import { Module } from '@nestjs/common';
import { ClientsModule, type ClientGrpc } from '@nestjs/microservices';

import { gatewayGrpcClientOptions } from '../grpc/grpc-options';
import {
  WEBHOOK_INGRESS_SERVICE_NAME,
  protobufPackage as webhookPackage,
} from '../proto/csprng/webhook/v1/webhook';
import { SourceAddressRateLimiter } from './source-address-rate-limiter';
import { StripeWebhookController } from './stripe-webhook.controller';
import {
  WEBHOOK_INGRESS_CHANNEL,
  WEBHOOK_INGRESS_GRPC_CLIENT,
} from './webhook-ingress-tokens';

/**
 * TKT-316i (S3) — the Stripe Webhooks ingress module at the gateway edge.
 * One route family (`POST /api/v1/webhooks/stripe/<whp_uuid>`), one
 * source-address fail-closed limiter (closed constants — no env knobs; a
 * mis-pinned limiter throws at construction in every posture, so production
 * never boots into a fail-open edge). The delivery forwards to core via the
 * mesh-internal gRPC service `csprng.webhook.v1.WebhookIngressService`
 * (core :50051) — never via HTTP into the frozen fiber :8080; the edge
 * does shape+abuse control only and never parses the body. No other
 * webhook route exists at this cut.
 */
@Module({
  imports: [
    ClientsModule.registerAsync([
      {
        name: WEBHOOK_INGRESS_CHANNEL,
        useFactory: () =>
          gatewayGrpcClientOptions(
            webhookPackage,
            ['csprng', 'webhook', 'v1', 'webhook.proto'],
            process.env.WEBHOOK_INGRESS_GRPC_URL ||
              process.env.CORE_GRPC_URL ||
              'localhost:50051',
          ),
      },
    ]),
  ],
  controllers: [StripeWebhookController],
  providers: [
    SourceAddressRateLimiter,
    {
      provide: WEBHOOK_INGRESS_GRPC_CLIENT,
      useFactory: (grpc: ClientGrpc) =>
        grpc.getService<WebhookIngressClientForModule>(
          WEBHOOK_INGRESS_SERVICE_NAME,
        ),
      inject: [WEBHOOK_INGRESS_CHANNEL],
    },
  ],
  exports: [WEBHOOK_INGRESS_GRPC_CLIENT],
})
export class StripeWebhookModule {}

type WebhookIngressClientForModule =
  import('../proto/csprng/webhook/v1/webhook').WebhookIngressServiceClient;
