/**
 * Browser-side wrap for the tenant market restricted key (TKT-316r).
 * Mirrors the `apps/web` CryptoBackend discipline byte-for-byte in shape,
 * never in dependency. The module owns the plaintext for the shortest
 * possible window and zeroizes it at call end; any serialization attempt
 * on the carrier throws by construction, and no source map or error
 * surface ever carries plaintext bytes.
 *
 * Construction (pinned by user ruling 2026-11-18; supersedes and strikes
 * the 2026-11-17 dispatch fold this module previously implemented):
 *
 *   ct = RSA-OAEP-SHA256 encrypt of the restricted-key plaintext bytes
 *        directly against the FETCHED OpenBao Transit exported public
 *        half, which arrives as DER SPKI octet-stream bytes and is
 *        imported in-memory via WebCrypto:
 *
 *          subtle.importKey('spki', der,
 *            { name: 'RSA-OAEP', hash: 'SHA-256' }, false, ['encrypt'])
 *          subtle.encrypt({ name: 'RSA-OAEP' }, pubkey, plaintextBytes)
 *
 *   No content-encryption key, no key derivation step, no hybrid
 *   construction, no per-message initialization bytes anywhere.
 *   RSA-OAEP-SHA256 is randomized by construction; it carries no other
 *   randomness.
 *
 *   wrap_kid = `tenant/<tid>/kek/market/v{n}` (v{n} = 1 unless a dedicated
 *   key-rotation ruling bumps it — never at paste time).
 *
 * Custody fact: the fetched public key is used once and never persisted,
 * never re-encoded, never re-imported outside the single wrap call, and
 * never reaches any storage or log surface. The pubkey material is DER
 * SPKI — WebCrypto-compatible bytes consumed as-is.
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

/** Brand marker — presence proves the carrier is plaintext-class. */
export const NOT_PLAINTEXT: unique symbol = Symbol('market-wrap/not-plaintext');

/**
 * The plaintext boundary brand. `Serializable` (a `serialize()` member) is
 * deliberately NOT part of this interface and must never be admitted to
 * it; the only serialization seam (`toJSON`) exists to THROW.
 */
export interface NotPlaintext {
  readonly [NOT_PLAINTEXT]: 'not-plaintext';
  /** Any attempted JSON serialization of the carrier throws. */
  readonly toJSON: () => never;
}

/** A paste-time plaintext carrier — branded, never serializable. */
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
          'market-wrap: the plaintext carrier never serializes',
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
 * Wrap the pasted restricted key against the fetched Transit exported
 * public half. `derBytes` is the DER SPKI octet-stream as read from the
 * pubkey endpoint — imported in-memory, used once, never persisted, never
 * re-encoded. The plaintext carrier is zeroized before this function
 * returns — success and failure alike. `bump` supplies the kid mint (the
 * tid is not readable on the pubkey wire at HEAD — see the module header).
 */
export async function computeWrap(
  key: PlaintextKey,
  derBytes: Uint8Array<ArrayBuffer>,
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
    // DER SPKI, in-memory only — import fails closed on any non-SPKI bytes.
    const pubkey = await crypto.subtle.importKey(
      'spki',
      derBytes,
      { name: 'RSA-OAEP', hash: 'SHA-256' },
      false,
      ['encrypt'],
    );
    const ct = await crypto.subtle.encrypt({ name: 'RSA-OAEP' }, pubkey, key);
    return {
      ct: bytesToBase64(new Uint8Array(ct)),
      wrap_kid: wrapKidStore.kid,
    };
  } finally {
    key.fill(0);
  }
}
