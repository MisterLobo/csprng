import {
  All,
  Controller,
  Inject,
  Optional,
  Param,
  Req,
  Res,
} from '@nestjs/common';
import type { RawBodyRequest } from '@nestjs/common';
import type { Request, Response } from 'express';
import { SourceAddressRateLimiter } from './source-address-rate-limiter';

/**
 * TKT-316i (S3) — the Stripe Webhooks ingress at the gateway edge
 * (F-1/S-1/R1; ADR-039 D16/D16b; ADR-041 D11.2/D11.12).
 *
 * POST /api/v1/webhooks/stripe/<whp_uuid> — the ONLY webhook route at
 * this cut. The gateway does shape+abuse control only: cap the raw
 * body, keyed-by-source fixed-window limiter (fail-closed), then forward
 * the raw bytes UNPARSED to core with the edge-set lane pin. Verify
 * (Transit decrypt + HMAC) executes only in core — never here.
 *
 * Uniform refusal (R2/S-1): every pre-application failure — oversized
 * body, limiter refusal, limiter error, missing/invalid hint, missing
 * lane, upstream unreachable/timeout, method mismatch, any path shape
 * under the family — collapses onto ONE class: HTTP 403,
 * Content-Type: application/json, body bytes `{"error":"webhook_refused"}`.
 * Never 404, never a reason, never differential. Core answers with the
 * identical class bytes for its own failure classes, and the gateway
 * passes core's bytes through verbatim — the caller cannot tell which
 * layer refused.
 *
 * The lane pin (`X-Webhook-Lane: tenant`) is set from the route
 * constant ONLY — never from any client input; core reads it for lane
 * selection and refuses anything else byte-identically.
 */

export const WEBHOOK_LANE_TENANT = 'tenant';
export const WEBHOOK_MAX_BODY_BYTES = 64 * 1024;
export const UNIFORM_WEBHOOK_REFUSAL_BODY = Buffer.from(
  '{"error":"webhook_refused"}',
);
export const UNIFORM_WEBHOOK_REFUSAL_STATUS = 403;
export const UNIFORM_WEBHOOK_REFUSAL_CONTENT_TYPE = 'application/json';
export const CORE_WEBHOOK_UPSTREAM_URL = 'CORE_WEBHOOK_UPSTREAM_URL';
export const DEFAULT_CORE_WEBHOOK_UPSTREAM_URL = 'http://localhost:8080';
export const CORE_FORWARD_TIMEOUT_MS = 10_000;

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
  private readonly upstream: string;

  constructor(
    private readonly limiter: SourceAddressRateLimiter,
    @Optional() @Inject(CORE_WEBHOOK_UPSTREAM_URL) upstream?: string,
  ) {
    this.upstream = (
      upstream ??
      process.env.CORE_WEBHOOK_UPSTREAM_URL ??
      DEFAULT_CORE_WEBHOOK_UPSTREAM_URL
    ).replace(/\/+$/, '');
  }

  /** ALL methods on the single-segment route: non-POST answers the uniform class too. */
  @All(':whp_uuid')
  async handle(
    @Req() req: RawBodyRequest<Request>,
    @Res() res: Response,
    @Param('whp_uuid') hint: string,
  ): Promise<void> {
    // (0) Non-POST deliveries: no delivery began; the uniform class.
    if (req.method !== 'POST') {
      uniformRefusal(res);
      return;
    }
    // (1) Raw-body bound first — pre-parse, pre-forward (64 KiB; R3/S-2).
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
    // (3) Source-address fixed-window limiter — fail-closed (R3/S-3).
    const source = (req.ip ?? req.socket?.remoteAddress ?? '').trim();
    if (source === '' || this.limiter.check(source) !== 'allow') {
      uniformRefusal(res);
      return;
    }
    // (4) Forward the raw bytes verbatim; core verifies.
    const signature = req.header('Stripe-Signature');
    const headers: Record<string, string> = {
      'Content-Type': 'application/json',
      // edge-set lane pin from the route constant — never from client input
      'X-Webhook-Lane': WEBHOOK_LANE_TENANT,
    };
    if (signature !== undefined) {
      headers['Stripe-Signature'] = signature;
    }
    let upstreamResp: globalThis.Response;
    try {
      upstreamResp = await fetch(
        `${this.upstream}/api/v1/webhooks/stripe/${hint}`,
        {
          method: 'POST',
          headers,
          body: raw,
          signal: AbortSignal.timeout(CORE_FORWARD_TIMEOUT_MS),
        },
      );
      const body = Buffer.from(await upstreamResp.arrayBuffer());
      const contentType =
        upstreamResp.headers.get('content-type') ??
        UNIFORM_WEBHOOK_REFUSAL_CONTENT_TYPE;
      res
        .status(upstreamResp.status)
        .set('Content-Type', contentType)
        .send(body);
    } catch {
      // upstream unreachable/timeout/unreadable body ⇒ the uniform class
      uniformRefusal(res);
      return;
    }
  }

  /** Any other shape under the family (extra segments): the uniform class, never 404. */
  @All('{*path}')
  refuseRest(@Res() res: Response): void {
    uniformRefusal(res);
  }
}
