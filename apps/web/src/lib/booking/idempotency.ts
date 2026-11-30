/**
 * Client-side idempotency key contract (TKT-155c).
 *
 * Opaque random keys: 32 CSPRNG bytes, base64url without padding (256-bit
 * entropy), matching the engine lane's `NewIdempotencyToken()` in
 * `apps/core/internal/booking/ids.go`. The helper takes NO arguments so there
 * is no input surface through which PII/refs/slugs could leak.
 *
 * Retry semantics are a CALLER contract, not tracked here: mint once per user
 * intent, reuse the minted key across retries, mint a fresh key for a new
 * intent. See `contract.md`.
 */

function base64UrlEncode(bytes: Uint8Array): string {
  let binary = '';
  for (let i = 0; i < bytes.length; i++) {
    binary += String.fromCharCode(bytes[i]);
  }
  // btoa is available in jsdom/node; fall back to Buffer if not.
  let b64: string;
  if (typeof btoa === 'function') {
    b64 = btoa(binary);
  } else {
    b64 = Buffer.from(bytes).toString('base64');
  }
  return b64.replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
}

/**
 * Mirror of `apps/core/internal/booking/ids.go` `looksLikeUUID`: canonical
 * 8-4-4-4-12 hex shape. Exported for callers/tests that need the check.
 */
export function looksLikeUUID(s: string): boolean {
  const groups = [8, 4, 4, 4, 12];
  let pos = 0;
  for (let i = 0; i < groups.length; i++) {
    if (i > 0) {
      if (pos >= s.length || s[pos] !== '-') return false;
      pos++;
    }
    const want = groups[i];
    if (pos + want > s.length) return false;
    for (let j = 0; j < want; j++) {
      const c = s[pos + j];
      const isHex =
        (c >= '0' && c <= '9') ||
        (c >= 'a' && c <= 'f') ||
        (c >= 'A' && c <= 'F');
      if (!isHex) return false;
    }
    pos += want;
  }
  return pos === s.length;
}

export function mintIdempotencyKey(): string {
  const bytes = new Uint8Array(32);
  crypto.getRandomValues(bytes);
  return base64UrlEncode(bytes);
}

export function isValidIdempotencyKey(key: string): boolean {
  if (typeof key !== 'string') return false;
  if (!/^[A-Za-z0-9_-]{43}$/.test(key)) return false;
  if (looksLikeUUID(key)) return false;
  return true;
}

export function assertIdempotencyKey(key: string): void {
  if (!isValidIdempotencyKey(key)) {
    throw new Error('IDEMPOTENCY_KEY_INVALID');
  }
}
