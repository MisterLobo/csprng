/**
 * Browser-side envelope wrap for the tenant market restricted key
 * (TKT-316r). Mirrors the `apps/web` CryptoBackend discipline byte-for-byte
 * in shape, never in dependency: hkdfSha256 → AES-256-GCM seal with a fresh
 * 96-bit nonce, GCM tagLength 128. The module owns the plaintext for the
 * shortest possible window and zeroises it at call end; any serialisation
 * attempt on the carrier throws by construction.
 *
 * Construction (pinned by the TKT-316r dispatch fold "cipher triple
 * collapsed to AES-256-GCM+HKDF-SHA256", 2026-11-17):
 *
 *   info   = SHA-256("csprng-market-wrap-v1")   // 32 info bytes
 *   base   = HKDF-SHA256(IKM = plaintext bytes; salt = empty Uint8Array
 *                         (RFC 5869 §2.2 zero-salt default — the dispatch
 *                         pin names no salt; anything else b'd be invented);
 *                         info; hash = SHA-256)
 *   aesKey = 32-byte AES-GCM key derived via HKDF deriveKey
 *   nonce  = 12 fresh CSPRNG bytes (never derived, never reused)
 *   ct     = AES-GCM(aesKey, iv = nonce, tagLength = 128, plaintext)
 *
 *   wrap_kid = `tenant/<tid>/kek/market/v{n}` (v{n} = 1 unless a dedicated
 *   key-rotation ruling bumps it — never at paste time).
 *
 * HEAD truth (73bb0c8dc) that bounds this module: the pubkey endpoint
 * serves DER octet-stream bytes — no tid, no kid on the wire — so the
 * caller resolves the tid from the already-frozen `getTenant` contract
 * (`TenantDetail.id`, same-origin session-bound GET, the onboarding
 * family's hydration precedent) and passes it in `bump`. There is no
 * second source for the kid mint; the version stays 1 pending the
 * TKT-316s KEK-backfill ruling (the mint is fail-closed at HEAD).
 *
 * Refusal discipline: every reject names a typed `MarketWrapKeyRefusal`
 * (`reason`) — never the offending bytes, never a raw platform error.
 */

import type { WrapResult } from './types';

const MARKET_WRAP_LABEL = 'csprng-market-wrap-v1';

/** Brand marker — presence proves the carrier is plaintext-class. */
export const NOT_PLAINTEXT: unique symbol = Symbol('market-wrap/not-plaintext');

/**
 * The plaintext boundary brand. `Serialisable` (a `serialize()` member) is
 * deliberately NOT part of this interface and must never be admitted to
 * it; the only serialisation seam (`toJSON`) exists to THROW.
 */
export interface NotPlaintext {
  readonly [NOT_PLAINTEXT]: 'not-plaintext';
  /** Any attempted JSON serialisation of the carrier throws. */
  readonly toJSON: () => never;
}

/** A paste-time plaintext carrier — branded, never serialisable. */
export type PlaintextKey = Uint8Array<ArrayBuffer> & NotPlaintext;

/** Named typed refusal — the `reason` discriminant is compile-pinnable. */
export class MarketWrapKeyRefusal extends Error {
  readonly reason:
    | 'bad_prefix'
    | 'too_short'
    | 'too_long'
    | 'tenant_id_invalid'
    | 'version_invalid';

  constructor(reason: MarketWrapKeyRefusal['reason'], message: string) {
    super(message);
    this.name = 'MarketWrapKeyRefusal';
    this.reason = reason;
  }
}

const RESTRICTED_KEY_PATTERN = /^rk_(test|live)_[^\s]+$/;
const MIN_KEY_BYTES = 32;
const MAX_KEY_BYTES = 256;
/** Canonical lowercase UUID — the only tid grammar `wrap_kid` admits. */
const TENANT_ID_PATTERN =
  /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const MAX_KID_VERSION = 9999999; // kid grammar: v[1-9][0-9]{0,6}

const encoder = (): TextEncoder => new TextEncoder();

/** base64 (RFC 4648) — no platform dependency, no whitespace. */
export function bytesToBase64(bytes: Uint8Array): string {
  const alphabet =
    'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';
  let out = '';
  for (let i = 0; i < bytes.length; i += 3) {
    const b0 = bytes[i];
    const b1 = i + 1 < bytes.length ? bytes[i + 1] : 0;
    const b2 = i + 2 < bytes.length ? bytes[i + 2] : 0;
    const n = (b0 << 16) | (b1 << 8) | b2;
    out += alphabet[(n >>> 18) & 63] + alphabet[(n >>> 12) & 63];
    out += i + 1 < bytes.length ? alphabet[(n >>> 6) & 63] : '=';
    out += i + 2 < bytes.length ? alphabet[n & 63] : '=';
  }
  return out;
}

/** Mint the branded plaintext carrier (validated; bytes in hand only). */
function brandPlaintext(bytes: Uint8Array<ArrayBuffer>): PlaintextKey {
  const carrier = bytes as PlaintextKey;
  Object.defineProperties(carrier, {
    [NOT_PLAINTEXT]: { value: 'not-plaintext', enumerable: false },
    toJSON: {
      value: () => {
        throw new MarketWrapKeyRefusal(
          'bad_prefix',
          'market-wrap: the plaintext carrier never serialises',
        );
      },
      enumerable: false,
    },
  });
  return carrier;
}

/**
 * Validate a pasted restricted key and mint the branded carrier.
 * Rejects anything that is not `^rk_(test|live)_[^\s]+$` with 32–256 bytes,
 * full-access `sk_*` classes included, with a named typed refusal. Never
 * echoes any byte of the input in the error.
 */
export function toPlaintextKey(raw: string): PlaintextKey {
  if (typeof raw !== 'string' || !RESTRICTED_KEY_PATTERN.test(raw)) {
    throw new MarketWrapKeyRefusal(
      'bad_prefix',
      'Only restricted access keys are accepted here.',
    );
  }
  const bytes = encoder().encode(raw);
  if (bytes.length < MIN_KEY_BYTES) {
    throw new MarketWrapKeyRefusal(
      'too_short',
      'The pasted key is too short to be a restricted access key.',
    );
  }
  if (bytes.length > MAX_KEY_BYTES) {
    throw new MarketWrapKeyRefusal(
      'too_long',
      'The pasted key is too long to be a restricted access key.',
    );
  }
  return brandPlaintext(bytes);
}

/** The kid mint bound for one wrap — tid is the row's opaque tenant id. */
export interface WrapBump {
  /** `public.tenants.id` — canonical lowercase UUID (kid tid segment). */
  tenantId: string;
  /** The `{n}` in `kek/market/v{n}`. Defaults to 1; bumps never at paste. */
  version?: number;
}

/**
 * Encrypt the pasted restricted key against the tenant's wrap binding.
 * The plaintext carrier is zeroised before this function returns —
 * success and failure alike. `bump` supplies the kid mint (the tid is not
 * readable on the pubkey wire at HEAD — see the module header).
 */
export async function computeWrap(
  key: PlaintextKey,
  bump: WrapBump,
): Promise<WrapResult> {
  const wrapKidStore = { kid: '' };
  try {
    if (
      !bump ||
      typeof bump.tenantId !== 'string' ||
      !TENANT_ID_PATTERN.test(bump.tenantId)
    ) {
      throw new MarketWrapKeyRefusal(
        'tenant_id_invalid',
        'The tenant wrap binding could not be resolved for this key.',
      );
    }
    const version = bump.version ?? 1;
    if (
      !Number.isInteger(version) ||
      version < 1 ||
      version > MAX_KID_VERSION
    ) {
      throw new MarketWrapKeyRefusal(
        'version_invalid',
        'The market KEK version is outside the pinned grammar.',
      );
    }
    wrapKidStore.kid = `tenant/${bump.tenantId}/kek/market/v${version}`;
    const labelBytes = encoder().encode(MARKET_WRAP_LABEL);
    // SHA-256("csprng-market-wrap-v1") — the pinned 32 info bytes.
    const info = await crypto.subtle.digest('SHA-256', labelBytes);
    const baseKey = await crypto.subtle.importKey(
      'raw',
      key,
      { name: 'HKDF' },
      false,
      ['deriveKey'],
    );
    const aesKey = await crypto.subtle.deriveKey(
      { name: 'HKDF', hash: 'SHA-256', salt: new Uint8Array(0), info },
      baseKey,
      { name: 'AES-GCM', length: 256 },
      false,
      ['encrypt'],
    );
    const nonce = crypto.getRandomValues(new Uint8Array(12));
    const ct = await crypto.subtle.encrypt(
      { name: 'AES-GCM', iv: nonce, tagLength: 128 },
      aesKey,
      key,
    );
    return {
      ct: bytesToBase64(new Uint8Array(ct)),
      nonce: bytesToBase64(nonce),
      wrap_kid: wrapKidStore.kid,
    };
  } finally {
    key.fill(0);
  }
}
