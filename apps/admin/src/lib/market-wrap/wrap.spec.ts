/**
 * TKT-316r wrap.spec — the browser-side wrap ceremony pins.
 *
 * (i)  computeWrap returns byte-valid {ct, nonce, wrap_kid}: ct base64
 *      (length multiple of 4), nonce exactly 12 bytes, wrap_kid the pinned
 *      kid grammar.
 * (ii) every refusal is a named typed `MarketWrapKeyRefusal` whose
 *      `reason` discriminant is distinct — compile-pinnable.
 * (iii) nonce/ct are never reused across pastes (re-paste re-encrypts
 *      under the SAME wrap_kid — the re-paste/overwrite backstop).
 * (iv) the plaintext carrier is zeroised at call end.
 */
import { webcrypto } from 'node:crypto';

import { TextEncoder as NodeTextEncoder } from 'node:util';

Object.defineProperty(globalThis, 'crypto', {
  configurable: true,
  value: webcrypto,
});
if (typeof globalThis.TextEncoder === 'undefined') {
  Object.defineProperty(globalThis, 'TextEncoder', {
    configurable: true,
    value: NodeTextEncoder,
  });
}

import {
  bytesToBase64,
  computeWrap,
  MarketWrapKeyRefusal,
  toPlaintextKey,
  type PlaintextKey,
} from './wrap';

const TENANT_ID = '123e4567-e89b-42d3-a456-426655440000';
const OTHER_TENANT_ID = 'fedcba98-7654-4321-ba98-76543210fedc';
const VALID_KEY = `rk_test_${'a'.repeat(40)}`;
const LIVE_VALID_KEY = `rk_live_${'b'.repeat(48)}`;
const KID_PATTERN =
  /^tenant\/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\/kek\/market\/v[1-9][0-9]{0,6}$/;

function base64ToBytes(b64: string): Uint8Array {
  return new Uint8Array(Buffer.from(b64, 'base64'));
}

beforeEach(() => {
  // Stable CSPRNG posture — node webcrypto only; no Math.random anywhere.
  jest.spyOn(crypto, 'getRandomValues');
});

afterEach(() => {
  jest.restoreAllMocks();
});

test('computeWrap returns byte-valid {ct, nonce, wrap_kid}', async () => {
  const carrier: PlaintextKey = toPlaintextKey(VALID_KEY);
  const result = await computeWrap(carrier, { tenantId: TENANT_ID });

  expect(result.ct.length % 4).toBe(0);
  expect(result.nonce.length % 4).toBe(0);

  const ctBytes = base64ToBytes(result.ct);
  // AES-GCM ct||tag — plaintext length + 16-byte tag; never shorter.
  expect(ctBytes.length).toBe(new TextEncoder().encode(VALID_KEY).length + 16);

  const nonceBytes = base64ToBytes(result.nonce);
  expect(nonceBytes.length).toBe(12);

  expect(result.wrap_kid).toBe(`tenant/${TENANT_ID}/kek/market/v1`);
  expect(result.wrap_kid).toMatch(KID_PATTERN);

  // base64 output carries no whitespace and re-encodes byte-identically.
  expect(result.ct).toMatch(/^[A-Za-z0-9+/]+={0,2}$/);
  expect(result.nonce).toMatch(/^[A-Za-z0-9+/]+={0,2}$/);
  expect(bytesToBase64(base64ToBytes(result.ct))).toBe(result.ct);
});

test('ct never overlaps the plaintext bytes verbatim', async () => {
  const carrier: PlaintextKey = toPlaintextKey(VALID_KEY);
  const keyBytes = new TextEncoder().encode(VALID_KEY);
  const result = await computeWrap(carrier, { tenantId: TENANT_ID });
  const ctBytes = base64ToBytes(result.ct);
  const prefix = ctBytes.subarray(0, keyBytes.length);
  expect(Buffer.from(prefix).equals(Buffer.from(keyBytes))).toBe(false);
});

test('re-paste re-encrypts under the SAME wrap_kid with fresh nonce/ct', async () => {
  const first = await computeWrap(toPlaintextKey(VALID_KEY), {
    tenantId: TENANT_ID,
  });
  const second = await computeWrap(toPlaintextKey(VALID_KEY), {
    tenantId: TENANT_ID,
  });
  expect(second.wrap_kid).toBe(first.wrap_kid);
  expect(second.nonce).not.toBe(first.nonce);
  expect(second.ct).not.toBe(first.ct);
});

test('live-class keys wrap under the same kid grammar', async () => {
  const result = await computeWrap(toPlaintextKey(LIVE_VALID_KEY), {
    tenantId: OTHER_TENANT_ID,
  });
  expect(result.wrap_kid).toMatch(KID_PATTERN);
});

test('computeWrap zeroises the plaintext carrier at call end', async () => {
  const carrier: PlaintextKey = toPlaintextKey(VALID_KEY);
  await computeWrap(carrier, { tenantId: TENANT_ID });
  expect([...carrier].every((b) => b === 0)).toBe(true);
});

test('computeWrap zeroises the carrier even when validation throws', async () => {
  const carrier: PlaintextKey = toPlaintextKey(VALID_KEY);
  await expect(
    computeWrap(carrier, { tenantId: 'not-a-uuid' }),
  ).rejects.toMatchObject({ reason: 'tenant_id_invalid' });
  expect([...carrier].every((b) => b === 0)).toBe(true);
});

describe('refusals — named typed errors, distinct discriminants', () => {
  test('full-access keys are refused with bad_prefix', () => {
    expect(() => toPlaintextKey(`sk_live_${'c'.repeat(40)}`)).toThrow(
      MarketWrapKeyRefusal,
    );
    try {
      toPlaintextKey(`sk_test_${'c'.repeat(40)}`);
      throw new Error('unreachable');
    } catch (err) {
      expect(err).toBeInstanceOf(MarketWrapKeyRefusal);
      expect((err as MarketWrapKeyRefusal).reason).toBe('bad_prefix');
      expect((err as MarketWrapKeyRefusal).name).toBe('MarketWrapKeyRefusal');
    }
  });

  test('restricted keys under the 32-byte floor are refused', () => {
    try {
      toPlaintextKey('rk_test_short');
      throw new Error('unreachable');
    } catch (err) {
      expect(err).toBeInstanceOf(MarketWrapKeyRefusal);
      expect((err as MarketWrapKeyRefusal).reason).toBe('too_short');
    }
  });

  test('restricted keys over the 256-byte cap are refused', () => {
    try {
      toPlaintextKey(`rk_test_${'d'.repeat(300)}`);
      throw new Error('unreachable');
    } catch (err) {
      expect(err).toBeInstanceOf(MarketWrapKeyRefusal);
      expect((err as MarketWrapKeyRefusal).reason).toBe('too_long');
    }
  });

  test('whitespace in the key is refused', () => {
    try {
      toPlaintextKey(`rk_test_${'e'.repeat(20)} ${'f'.repeat(20)}`);
      throw new Error('unreachable');
    } catch (err) {
      expect(err).toBeInstanceOf(MarketWrapKeyRefusal);
      expect((err as MarketWrapKeyRefusal).reason).toBe('bad_prefix');
    }
  });

  test('a non-UUID tenant id is refused', async () => {
    await expect(
      computeWrap(toPlaintextKey(VALID_KEY), { tenantId: 'acme' }),
    ).rejects.toMatchObject({ reason: 'tenant_id_invalid' });
  });

  test('an unpinned kid version is refused', async () => {
    await expect(
      computeWrap(toPlaintextKey(VALID_KEY), {
        tenantId: TENANT_ID,
        version: 0,
      }),
    ).rejects.toMatchObject({ reason: 'version_invalid' });
    await expect(
      computeWrap(toPlaintextKey(VALID_KEY), {
        tenantId: TENANT_ID,
        version: 10_000_000,
      }),
    ).rejects.toMatchObject({ reason: 'version_invalid' });
  });

  test('error messages never carry key bytes', () => {
    try {
      toPlaintextKey(`sk_live_${'g'.repeat(40)}`);
      throw new Error('unreachable');
    } catch (err) {
      expect((err as Error).message).not.toContain('g'.repeat(10));
    }
  });
});
