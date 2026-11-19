import { json, type Application, type Request } from 'express';

/**
 * Shared rawBody-aware body-parser setup (TKT-316i ruling 2026-11-19).
 *
 * Nest's default JSON parser admits 100 KiB, which would refuse bodies the
 * webhook ingress byte-class contract (R2/S-2) is required to answer with
 * the uniform refusal (byte-identical 403) instead of a 413. The override
 * registered here admits up to RAW_BODY_BYTE_LIMIT bytes and captures the
 * exact request bytes onto `req.rawBody` in `verify`, replacing the role
 * `rawBody: true` used to carry on the NestFactory options.
 *
 * Applied at both the production bootstrap (apps/gateway/src/main.ts) and
 * the Stripe-webhook module spec harness so the two stay in lockstep. Any
 * route arriving as application/json inherits the raised cap; every other
 * media type falls through unparsed as elsewhere on the gateway.
 */

/** Raw-body bound: 256 KiB. Mirrors WEBHOOK_MAX_BODY_BYTES at the edge. */
export const RAW_BODY_BYTE_LIMIT = 256 * 1024;

/** Install the shared rawBody-aware JSON parser on the Express app. */
export function installAppBodyParser(app: Application): void {
  app.use(
    json({
      limit: RAW_BODY_BYTE_LIMIT,
      verify: (req: Request & { rawBody?: Buffer }, _res, buf) => {
        req.rawBody = Buffer.from(buf);
      },
    }),
  );
}
