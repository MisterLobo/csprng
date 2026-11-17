/**
 * TKT-316r brands.spec — the `NotPlaintext` compile/runtime pins.
 *
 * - `Serialisable` (a `serialize()` member) must NOT be admitted on
 *   `NotPlaintext` — pinned at compile time by the `AdmitsSerialisable`
 *   conditional-type assertion below: if `serialize()` ever lands on the
 *   brand, `true` is assigned to a `false` literal and the suite stops
 *   compiling.
 * - `serialize` must not be present as a runtime property either.
 * - `JSON.stringify` on the carrier must throw — no serialisation seam
 *   ever carries plaintext bytes out of the paste path.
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

import { NOT_PLAINTEXT, toPlaintextKey } from './wrap';
import type { NotPlaintext, PlaintextKey } from './wrap';

/** The counter-example interface the brand must never admit. */
interface Serialisable {
  serialize(): string;
}

/** Compile-time pin: NotPlaintext must be assignable-free of Serialisable. */
type AdmitsSerialisable = NotPlaintext extends Serialisable ? true : false;
const admitsSerialisable: AdmitsSerialisable = false;

test('Serialisable is never admitted on NotPlaintext (compile pin)', () => {
  expect(admitsSerialisable).toBe(false);
});

test('serialize is absent from the carrier at runtime', () => {
  const carrier: PlaintextKey = toPlaintextKey(`rk_test_${'q'.repeat(40)}`);
  expect(
    (carrier as unknown as Record<string, unknown>).serialize,
  ).toBeUndefined();
  expect(Object.prototype.hasOwnProperty.call(carrier, 'serialize')).toBe(
    false,
  );
  expect(typeof (carrier as unknown as { toJSON?: unknown }).toJSON).toBe(
    'function',
  );
  expect(
    (carrier as unknown as Record<PropertyKey, unknown>)[NOT_PLAINTEXT],
  ).toBe('not-plaintext');
});

test('JSON.stringify throws on the plaintext carrier', () => {
  const carrier: PlaintextKey = toPlaintextKey(`rk_test_${'q'.repeat(40)}`);
  expect(() => JSON.stringify(carrier)).toThrow();
});

test('JSON.stringify throws even for a plain object wrapping the carrier', () => {
  const carrier: PlaintextKey = toPlaintextKey(`rk_test_${'q'.repeat(40)}`);
  expect(() => JSON.stringify({ key: carrier })).toThrow();
});
