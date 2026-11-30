/**
 * TKT-316i (S3) — gateway-local fixed-window rate limiter for the Stripe
 * Webhooks ingress, keyed by the SOURCE ADDRESS only (R3/S-3).
 *
 * Pins:
 * - Keyed by the source socket address and NOTHING else — never tid,
 *   never host, never account, never any header (a tenant-keyed limiter
 *   is an oracle; a host-keyed one pins vhosts, not abuse).
 * - Fixed window; a burst beyond the bound is refused, never queued.
 * - Fail-closed everywhere: a limiter error, a missing/empty source
 *   address, or memory exhaustion ⇒ refuse (the uniform refusal class
 *   at the call site), never allow.
 * - APP_ENV=production refuses any fail-open posture at construction:
 *   the window and the bound are closed constants — there is no env
 *   knob to mis-pin, no "disable" switch, no fail-open flag; a mis-pin
 *   (non-finite or non-positive window or bound) throws at
 *   construction, so a production process with a bad limiter refuses
 *   to boot rather than fail open at the edge.
 * - Bounds live memory: at most MAX_BUCKETS source buckets; insert
 *   beyond the bound refuses (fail-closed).
 */
export type RateLimitOutcome = 'allow' | 'refuse';

export const WEBHOOK_LIMITER_WINDOW_MS = 60_000;
export const WEBHOOK_LIMITER_MAX_REQUESTS = 100;

const MAX_BUCKETS = 10_000;

export class SourceAddressRateLimiter {
  private readonly buckets = new Map<
    string,
    { windowStart: number; count: number }
  >();
  private sweepCounter = 0;

  constructor(
    private readonly windowMs: number = WEBHOOK_LIMITER_WINDOW_MS,
    private readonly maxRequests: number = WEBHOOK_LIMITER_MAX_REQUESTS,
    private readonly now: () => number = Date.now,
  ) {
    if (
      !Number.isFinite(windowMs) ||
      !Number.isFinite(maxRequests) ||
      windowMs <= 0 ||
      maxRequests <= 0
    ) {
      throw new Error(
        'refusing to build: webhook source-address limiter requires a positive, finite window and bound',
      );
    }
  }

  /** Fail-closed check: any internal error resolves to 'refuse'. */
  check(source: string): RateLimitOutcome {
    try {
      const key = (source ?? '').trim();
      if (key === '') {
        return 'refuse';
      }
      const now = this.now();
      const windowStart = Math.floor(now / this.windowMs);
      this.maybeSweep(now);
      const bucket = this.buckets.get(key);
      if (!bucket || bucket.windowStart !== windowStart) {
        if (this.buckets.size >= MAX_BUCKETS && !this.buckets.has(key)) {
          return 'refuse'; // memory bound exhausted: fail closed, never evict silently
        }
        this.buckets.set(key, { windowStart, count: 1 });
        return 'allow';
      }
      if (bucket.count >= this.maxRequests) {
        return 'refuse';
      }
      bucket.count += 1;
      return 'allow';
    } catch {
      return 'refuse';
    }
  }

  /** Opportunistic sweep of stale windows to bound memory growth. */
  private maybeSweep(now: number): void {
    this.sweepCounter += 1;
    if (this.sweepCounter < 1024) {
      return;
    }
    this.sweepCounter = 0;
    const currentWindow = Math.floor(now / this.windowMs);
    for (const [key, bucket] of this.buckets) {
      if (bucket.windowStart !== currentWindow) {
        this.buckets.delete(key);
      }
    }
  }
}
