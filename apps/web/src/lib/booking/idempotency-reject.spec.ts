import { isValidIdempotencyKey, assertIdempotencyKey } from './idempotency';

const cases = [
  'consumer_' + '123-booking-foo',
  'user@example.com-foo',
  'user-' + '42-foo',
  'tenant-' + 'acme-foo',
  '550e8400-e29b-41d4-a716-446655440000',
  'A'.repeat(42),
];

describe('idempotency-reject (TKT-155c)', () => {
  for (const c of cases) {
    it(`rejects: ${c.slice(0, 24)}...`, () => {
      expect(isValidIdempotencyKey(c)).toBe(false);
      expect(() => assertIdempotencyKey(c)).toThrow('IDEMPOTENCY_KEY_INVALID');
    });
  }
});
