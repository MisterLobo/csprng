/**
 * Gateway-local fixed-window rate limiter for the payment webhook
 * (TKT-051a AC20, ADR-039 D16c).
 *
 * The gateway has no throttler dependency, so this is a NEW, deliberately
 * small capability. It is keyed by the SOURCE ADDRESS — never by the tenant
 * and never by the host, because a tenant-keyed limiter would itself be a
 * tenant-existence oracle on an unauthenticated route.
 *
 * FAIL-CLOSED: any limiter error refuses the request. A distributed limiter
 * is explicitly NOT claimed (no shared-counter client exists today).
 */

export interface WebhookRateLimitDecision {
  allowed: boolean;
  /** Seconds the caller should wait before retrying (0 when allowed). */
  retryAfterSeconds: number;
  /** Diagnostic only; never returned to the caller. */
  reason?: 'ok' | 'window_exhausted' | 'limiter_error';
}

export interface WebhookRateLimiterOptions {
  /** Burst allowance per fixed window (default 20). */
  max?: number;
  /** Fixed window size in milliseconds (default 60s). */
  windowMs?: number;
  /** Injectable clock so the fail-closed path is testable. */
  now?: () => number;
}

interface WindowState {
  startedAt: number;
  count: number;
}

export const WEBHOOK_RATE_LIMIT_MAX = 20;
export const WEBHOOK_RATE_LIMIT_WINDOW_MS = 60_000;

export class WebhookRateLimiter {
  private readonly windows = new Map<string, WindowState>();
  private readonly max: number;
  private readonly windowMs: number;
  private readonly now: () => number;

  constructor(options: WebhookRateLimiterOptions = {}) {
    this.max = options.max ?? WEBHOOK_RATE_LIMIT_MAX;
    this.windowMs = options.windowMs ?? WEBHOOK_RATE_LIMIT_WINDOW_MS;
    this.now = options.now ?? Date.now;
  }

  /** Consume one slot for `key`. Every internal failure denies. */
  consume(key: string): WebhookRateLimitDecision {
    try {
      const now = this.now();
      if (!Number.isFinite(now)) {
        return this.deny(this.windowSeconds(), 'limiter_error');
      }

      const current = this.windows.get(key);
      if (!current || now - current.startedAt >= this.windowMs) {
        this.windows.set(key, { startedAt: now, count: 1 });
        return { allowed: true, retryAfterSeconds: 0, reason: 'ok' };
      }

      if (current.count >= this.max) {
        const remainingMs = current.startedAt + this.windowMs - now;
        return this.deny(
          Math.max(1, Math.ceil(remainingMs / 1000)),
          'window_exhausted',
        );
      }

      current.count += 1;
      return { allowed: true, retryAfterSeconds: 0, reason: 'ok' };
    } catch {
      // FAIL-CLOSED: a limiter that cannot decide must refuse.
      return this.deny(this.windowSeconds(), 'limiter_error');
    }
  }

  private deny(
    retryAfterSeconds: number,
    reason: WebhookRateLimitDecision['reason'],
  ): WebhookRateLimitDecision {
    return { allowed: false, retryAfterSeconds, reason };
  }

  private windowSeconds(): number {
    return Math.max(1, Math.ceil(this.windowMs / 1000));
  }
}
