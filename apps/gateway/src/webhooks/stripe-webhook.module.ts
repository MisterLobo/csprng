import { Module } from '@nestjs/common';
import { SourceAddressRateLimiter } from './source-address-rate-limiter';
import { StripeWebhookController } from './stripe-webhook.controller';

/**
 * TKT-316i (S3) — the Stripe Webhooks ingress module at the gateway
 * edge. One route family (`POST /api/v1/webhooks/stripe/<whp_uuid>`),
 * one source-address fail-closed limiter (closed constants — no env
 * knobs; a mis-pinned limiter throws at construction in every posture,
 * so production never boots into a fail-open edge). No other webhook
 * route exists at this cut.
 */
@Module({
  controllers: [StripeWebhookController],
  providers: [SourceAddressRateLimiter],
})
export class StripeWebhookModule {}
