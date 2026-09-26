/**
 * Crypto-only WASM loader (TKT-125 Phase 1 frontend-dev slice, 2026-09-26).
 *
 * Thin loading layer over the `@csprng/crypto-wasm` pkg (the `crypto`
 * feature build of `apps/parser` — `crypto_*` fns only, zero parser code).
 * Mirrors the `wasm-parser.ts` consumption shape: an injectable pkg importer
 * (used by Jest to load the `--target nodejs` build, and by the browser via
 * the `next.config.js` alias to the `--target web` build), a cached
 * singleton backend, and no top-level side effects (SSR-safe).
 *
 * Fallback discipline: there is deliberately NO JS fallback implementation
 * here (Option C rejected for now; parity harness is a separate follow-up).
 * The `CryptoBackend` interface is the plug-in point a future fallback (or a
 * WebCrypto-backed backend) implements — callers depend on the interface, so
 * a fallback lands without touching ceremony code. Until then, loader
 * failure throws a generic error (never key material, never a partial key).
 *
 * Byte contract: `Uint8Array` in/out on every fn, mirroring the Rust
 * `&[u8] ↔ Uint8Array` boundary. Length guards live in Rust (bad lengths →
 * generic errors, no oracle); this module performs no crypto, only loading.
 */

export interface CryptoBackend {
  random32(): Uint8Array;
  x25519PublicFromPrivate(privkey: Uint8Array): Uint8Array;
  x25519Agree(myPrivkey: Uint8Array, peerPubkey: Uint8Array): Uint8Array;
  hkdfSha256(salt: Uint8Array, ikm: Uint8Array, info: Uint8Array): Uint8Array;
  aeadSeal(
    key: Uint8Array,
    nonce: Uint8Array,
    plaintext: Uint8Array,
    aad: Uint8Array,
  ): Uint8Array;
  aeadOpen(
    key: Uint8Array,
    nonce: Uint8Array,
    ciphertextAndTag: Uint8Array,
    aad: Uint8Array,
  ): Uint8Array;
}

/** Minimal structural view of the wasm-pack `--target web` crypto pkg. */
export interface CryptoWasmPkg {
  default: (moduleOrPath?: unknown) => Promise<unknown>;
  crypto_random_32(): Uint8Array;
  crypto_x25519_public_from_private(privkey: Uint8Array): Uint8Array;
  crypto_x25519_agree(
    my_privkey: Uint8Array,
    peer_pubkey: Uint8Array,
  ): Uint8Array;
  crypto_hkdf_sha256(
    salt: Uint8Array,
    ikm: Uint8Array,
    info: Uint8Array,
  ): Uint8Array;
  crypto_aead_seal(
    key: Uint8Array,
    nonce: Uint8Array,
    plaintext: Uint8Array,
    aad: Uint8Array,
  ): Uint8Array;
  crypto_aead_open(
    key: Uint8Array,
    nonce: Uint8Array,
    ciphertext_and_tag: Uint8Array,
    aad: Uint8Array,
  ): Uint8Array;
}

function defaultImportPkg(): Promise<CryptoWasmPkg> {
  return import('@csprng/crypto-wasm') as unknown as Promise<CryptoWasmPkg>;
}

let importer: () => Promise<CryptoWasmPkg> = defaultImportPkg;

/** Cached singleton backend (one WASM init per page lifetime). */
let backendPromise: Promise<CryptoBackend> | null = null;

function adaptPkg(pkg: CryptoWasmPkg): CryptoBackend {
  return {
    random32: () => pkg.crypto_random_32(),
    x25519PublicFromPrivate: (privkey) =>
      pkg.crypto_x25519_public_from_private(privkey),
    x25519Agree: (myPrivkey, peerPubkey) =>
      pkg.crypto_x25519_agree(myPrivkey, peerPubkey),
    hkdfSha256: (salt, ikm, info) => pkg.crypto_hkdf_sha256(salt, ikm, info),
    aeadSeal: (key, nonce, plaintext, aad) =>
      pkg.crypto_aead_seal(key, nonce, plaintext, aad),
    aeadOpen: (key, nonce, ciphertextAndTag, aad) =>
      pkg.crypto_aead_open(key, nonce, ciphertextAndTag, aad),
  };
}

/**
 * Load (and init) the crypto WASM backend, cached across calls.
 *
 * The `--target web` init fetches `parser_bg.wasm` relative to the module
 * URL at runtime; callers MUST await this before any ceremony step. Failure
 * throws a generic error — never key material, never a partial key — so a
 * future fallback backend can catch it at exactly this boundary.
 */
export function loadCryptoBackend(): Promise<CryptoBackend> {
  if (!backendPromise) {
    backendPromise = (async (): Promise<CryptoBackend> => {
      let pkg: CryptoWasmPkg;
      try {
        pkg = await importer();
        await pkg.default();
      } catch {
        backendPromise = null;
        throw new Error('crk: crypto backend unavailable');
      }
      const backend = adaptPkg(pkg);
      // Smoke-guard: the backend must produce 32 fresh bytes or it is not a
      // conforming `crypto_*` pkg (e.g. a stale parser-only build aliased by
      // mistake). This fails closed before any key material is derived.
      try {
        const probe = backend.random32();
        if (!(probe instanceof Uint8Array) || probe.length !== 32) {
          throw new Error('shape');
        }
      } catch {
        backendPromise = null;
        throw new Error('crk: crypto backend unavailable');
      }
      return backend;
    })();
  }
  return backendPromise;
}

/** Test-only: inject a stub or real `pkg` importer. */
export function __setCryptoWasmImporterForTests(
  fn: (() => Promise<CryptoWasmPkg>) | null,
): void {
  importer = fn ?? defaultImportPkg;
}

/** Test-only: clear the cached backend between cases. */
export function __resetCryptoBackendForTests(): void {
  backendPromise = null;
}
