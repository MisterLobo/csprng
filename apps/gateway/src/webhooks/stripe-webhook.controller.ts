import { Controller, Inject, Param, Post, Req, Res } from '@nestjs/common';
import type { RawBodyRequest } from '@nestjs/common';
import type { Request, Response } from 'express';
import { firstValueFrom } from 'rxjs';
import type { WebhookIngressServiceClient } from '../proto/csprng/webhook/v1/webhook';

/**
 * TKT-316i (S3) — the Stripe Webhooks edge at this cut.
 *
 * POST /api/v1/webhooks/stripe/<whp_uuid> — the ONLY webhook route, POST-only
 * as a standard webhook endpoint, `@Public` (Stripe delivers without a
 * tenant JWT; the route is open by design at this cut). The gateway does
 * shape+abuse control only: 256 KiB raw-body bound, source-address
 * fail-closed fixed-window limiter, grammar-typed hint — then forwards the
 * raw bytes verbatim to core over the mesh-internal gRPC service
 * `csprng.webhook.v1.WebhookIngressService` (core :50051). Verify
 * (Transit decrypt + HMAC) executes only in core.
 *
 * Uniform refusal (R2/S-1/F-2): every pre-application failure —
 * oversized body, limiter refusal, limiter error, missing/invalid hint,
 * missing `Stripe-Signature`, upstream failure/timeout/unreadable
 * envelope, or a core refusal — collapses onto ONE class: HTTP 403,
 * `Content-Type: application/json`, body `{"error":"webhook_refused"}`.
 * Never 404, never a reason, never differential. Core answers with
 * byte-identical class bytes; the gateway passes core's bytes through
 * verbatim — the caller cannot tell which layer refused.
 */
import { Public } from '../auth/decorators';
import { WEBHOOK_INGRESS_GRPC_CLIENT } from './webhook-ingress-tokens';
import { SourceAddressRateLimiter } from './source-address-rate-limiter';

export const WEBHOOK_LANE_TENANT = 'tenant';
export const WEBHOOK_MAX_BODY_BYTES = 256 * 1024;
export const UNIFORM_WEBHOOK_REFUSAL_BODY = Buffer.from(
  '{"error":"webhook_refused"}',
);
export const UNIFORM_WEBHOOK_REFUSAL_STATUS = 403;
export const UNIFORM_WEBHOOK_REFUSAL_CONTENT_TYPE = 'application/json';

const WHP_HINT_RE =
  /^whp_[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;

function uniformRefusal(res: Response): void {
  res
    .status(UNIFORM_WEBHOOK_REFUSAL_STATUS)
    .set('Content-Type', UNIFORM_WEBHOOK_REFUSAL_CONTENT_TYPE)
    .send(UNIFORM_WEBHOOK_REFUSAL_BODY);
}

@Controller('v1/webhooks/stripe')
export class StripeWebhookController {
  constructor(
    private readonly limiter: SourceAddressRateLimiter,
    @Inject(WEBHOOK_INGRESS_GRPC_CLIENT)
    private readonly ingress: WebhookIngressServiceClient,
  ) {}

  @Post(':whp_uuid')
  @Public()
  async handle(
    @Req() req: RawBodyRequest<Request>,
    @Res() res: Response,
    @Param('whp_uuid') hint: string,
  ): Promise<void> {
    // (1) Raw-body bound first — pre-parse, pre-forward (256 KiB; R3/S-2).
    const raw = req.rawBody;
    if (!raw || raw.length > WEBHOOK_MAX_BODY_BYTES) {
      uniformRefusal(res);
      return;
    }
    // (2) Hint grammar — shape control; a malformed segment never egresses.
    if (typeof hint !== 'string' || !WHP_HINT_RE.test(hint)) {
      uniformRefusal(res);
      return;
    }
    // (3) Stripe-Signature fail-fast — any falsy shape refuses.
    const signature = req.header('Stripe-Signature');
    if (!signature) {
      uniformRefusal(res);
      return;
    }
    // (4) Source-address fixed-window limiter — fail-closed (R3/S-3).
    const source = (req.ip ?? '').trim();
    if (source === '' || this.limiter.check(source) !== 'allow') {
      uniformRefusal(res);
      return;
    }
    // (5) Forward via the mesh-internal RPC; core verifies; core's bytes
    //     pass through verbatim; any upstream failure refuses uniformly.
    try {
      const resp = await firstValueFrom(
        this.ingress.handleStripeWebhookIngress({
          lane: WEBHOOK_LANE_TENANT,
          hint,
          rawBody: raw,
          stripeSignatureHeader: signature,
        }),
      );
      const rc = resp?.statusCode;
      if (rc !== 200 && rc !== 403) {
        uniformRefusal(res);
        return;
      }
      const contentType =
        typeof resp.contentType === 'string' && resp.contentType.length > 0
          ? resp.contentType
          : UNIFORM_WEBHOOK_REFUSAL_CONTENT_TYPE;
      res
        .status(rc)
        .set('Content-Type', contentType)
        .send(Buffer.from(resp.body ?? UNIFORM_WEBHOOK_REFUSAL_BODY));
      return;
    } catch {
      uniformRefusal(res);
    }
  }
}
