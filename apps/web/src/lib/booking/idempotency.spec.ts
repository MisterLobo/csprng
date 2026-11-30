import { mintIdempotencyKey, isValidIdempotencyKey } from './idempotency';

console.log('NO_USER_REFS');

describe('idempotency (TKT-155c)', () => {
  it('shape regex /^[A-Za-z0-9_-]{43}$/', () => {
    const key = mintIdempotencyKey();
    expect(key).toMatch(/^[A-Za-z0-9_-]{43}$/);
  });

  it('256-bit entropy (32 bytes)', () => {
    const key = mintIdempotencyKey();
    // base64url of 32 bytes = 43 chars (no padding)
    expect(key.length).toBe(43);
    // decode and check length
    const b64 = key.replace(/-/g, '+').replace(/_/g, '/');
    const padded = b64 + '='.repeat((4 - (b64.length % 4)) % 4);
    const bin = atob(padded);
    expect(bin.length).toBe(32);
  });

  it('base64url alphabet + no = padding', () => {
    const key = mintIdempotencyKey();
    expect(key).not.toContain('=');
    expect(key).not.toContain('+');
    expect(key).not.toContain('/');
    expect(isValidIdempotencyKey(key)).toBe(true);
  });

  it('NO_USER_REFS: mint 1000 keys, none leaks refs', () => {
    const emailRe = /[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+/;
    const refRe = /consumer_|user-|tenant-|slug-/;
    for (let i = 0; i < 1000; i++) {
      const key = mintIdempotencyKey();
      expect(emailRe.test(key)).toBe(false);
      expect(refRe.test(key)).toBe(false);
    }
  });

  it('mint uniqueness across calls', () => {
    const a = mintIdempotencyKey();
    const b = mintIdempotencyKey();
    expect(a).not.toBe(b);
  });
});
