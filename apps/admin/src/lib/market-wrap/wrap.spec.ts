/**
 * TKT-316r wrap.spec — the browser-side wrap ceremony pins.
 *
 * (i)  computeWrap returns byte-valid {ct, wrap_kid}: ct base64 for the
 *      RSA-OAEP-SHA256 ciphertext (one modulus wide — 512 bytes at
 *      rsa-4096), wrap_kid the pinned kid grammar.
 * (ii) round-trip — the fixture private key unwraps to the original
 *      plaintext bytes.
 * (iii) every refusal is a named typed `MarketWrapKeyRefusal` whose
 *      `reason` discriminant is distinct — compile-pinnable.
 * (iv) ct is never reused across pastes (re-paste re-encrypts under the
 *      SAME wrap_kid; RSA-OAEP-SHA256 is randomized).
 * (v)  the plaintext carrier is zeroized at call end.
 *
 * A fresh RSA-4096 keypair is minted per run; its SPKI DER public half is
 * the wrap target — never a committed key fixture.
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
const RSA_OAEP_CT_BYTES = 512; // rsa-4096 modulus — one block, OAEP padded

let spkiDer: Uint8Array<ArrayBuffer>;
let fixturePrivateKey: CryptoKey;

beforeAll(async () => {
  const pair = await crypto.subtle.generateKey(
    {
      name: 'RSA-OAEP',
      modulusLength: 4096,
      publicExponent: new Uint8Array([1, 0, 1]),
      hash: 'SHA-256',
    },
    true,
    ['encrypt', 'decrypt'],
  );
  spkiDer = new Uint8Array(
    await crypto.subtle.exportKey('spki', pair.publicKey),
  );
  fixturePrivateKey = pair.privateKey;
}, 30000);

beforeEach(() => {
  // Stable CSPRNG posture — node webcrypto only; no Math.random anywhere.
  jest.spyOn(crypto, 'getRandomValues');
});

afterEach(() => {
  jest.restoreAllMocks();
});

function base64ToBytes(b64: string): Uint8Array {
  return new Uint8Array(Buffer.from(b64, 'base64'));
}

test('computeWrap returns byte-valid {ct, wrap_kid} and round-trips', async () => {
  const carrier: PlaintextKey = toPlaintextKey(VALID_KEY);
  const keyBytes = new TextEncoder().encode(VALID_KEY);
  const result = await computeWrap(carrier, spkiDer, { tenantId: TENANT_ID });

  expect(result.ct.length % 4).toBe(0);

  const ctBytes = base64ToBytes(result.ct);
  expect(ctBytes.length).toBe(RSA_OAEP_CT_BYTES);

  expect(result.wrap_kid).toBe(`tenant/${TENANT_ID}/kek/market/v1`);
  expect(result.wrap_kid).toMatch(KID_PATTERN);

  // base64 output carries no whitespace and re-encodes byte-identically.
  expect(result.ct).toMatch(/^[A-Za-z0-9+/]+={0,2}$/);
  expect(bytesToBase64(base64ToBytes(result.ct))).toBe(result.ct);

  // Round-trip — the fixture private key unwraps to the original bytes.
  const unwrapped = await crypto.subtle.decrypt(
    { name: 'RSA-OAEP' },
    fixturePrivateKey,
    ctBytes,
  );
  expect(new Uint8Array(unwrapped)).toEqual(keyBytes);
});

test('ct never overlaps the plaintext bytes verbatim', async () => {
  const carrier: PlaintextKey = toPlaintextKey(VALID_KEY);
  const keyBytes = new TextEncoder().encode(VALID_KEY);
  const result = await computeWrap(carrier, spkiDer, { tenantId: TENANT_ID });
  const ctBytes = base64ToBytes(result.ct);
  const prefix = ctBytes.subarray(0, keyBytes.length);
  expect(Buffer.from(prefix).equals(Buffer.from(keyBytes))).toBe(false);
});

test('re-paste re-encrypts under the SAME wrap_kid with fresh ct', async () => {
  const first = await computeWrap(toPlaintextKey(VALID_KEY), spkiDer, {
    tenantId: TENANT_ID,
  });
  const second = await computeWrap(toPlaintextKey(VALID_KEY), spkiDer, {
    tenantId: TENANT_ID,
  });
  expect(second.wrap_kid).toBe(first.wrap_kid);
  // OAEP is randomized — an identical plaintext yields a fresh ct.
  expect(second.ct).not.toBe(first.ct);
});

test('live-class keys wrap under the same kid grammar', async () => {
  const result = await computeWrap(toPlaintextKey(LIVE_VALID_KEY), spkiDer, {
    tenantId: OTHER_TENANT_ID,
  });
  expect(result.wrap_kid).toMatch(KID_PATTERN);
});

test('computeWrap zeroizes the plaintext carrier at call end', async () => {
  const carrier: PlaintextKey = toPlaintextKey(VALID_KEY);
  await computeWrap(carrier, spkiDer, { tenantId: TENANT_ID });
  expect([...carrier].every((b) => b === 0)).toBe(true);
});

test('computeWrap zeroizes the carrier even when validation throws', async () => {
  const carrier: PlaintextKey = toPlaintextKey(VALID_KEY);
  await expect(
    computeWrap(carrier, spkiDer, { tenantId: 'not-a-uuid' }),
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
      computeWrap(toPlaintextKey(VALID_KEY), spkiDer, { tenantId: 'acme' }),
    ).rejects.toMatchObject({ reason: 'tenant_id_invalid' });
  });

  test('an unpinned kid version is refused', async () => {
    await expect(
      computeWrap(toPlaintextKey(VALID_KEY), spkiDer, {
        tenantId: TENANT_ID,
        version: 0,
      }),
    ).rejects.toMatchObject({ reason: 'version_invalid' });
    await expect(
      computeWrap(toPlaintextKey(VALID_KEY), spkiDer, {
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
