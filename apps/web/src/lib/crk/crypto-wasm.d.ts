/**
 * Ambient types for `@csprng/crypto-wasm` (TKT-125 Phase 1 frontend-dev slice).
 *
 * The bundler resolves this specifier via the `apps/web` `next.config.js`
 * alias to the gitignored crypto-only wasm-pack output
 * `crates/crypto/pkg/csprng_crypto.js` (rebuild with
 * `wasm-pack build crates/crypto --target web --features wasm --out-dir pkg` —
 * the output filenames are crate-derived (`csprng_crypto.js` / `csprng_crypto_bg.wasm`);
 * wasm-pack 0.14 `--out-dir` is broken on stable, so the out-dir step is a
 * file move; see the TKT-125 loader/coexistence decision row). When
 * `pkg/` exists, its own `.d.ts` provides the authoritative types at bundle
 * time; this declaration is what `tsc` uses (the alias keeps `tsc` from
 * pulling the pkg `*.js` under the `src` rootDir).
 *
 * It mirrors the crypto primitives from `crates/crypto` (`csprng-crypto`) only:
 * CSPRNG random-32B, stored-key X25519 (pub-from-priv + agree), HKDF-SHA256
 * → 32B, AES-256-GCM seal/open. `Uint8Array` in/out on every boundary.
 * There are no parser (`Model`) exits here — parser and crypto pkgs coexist
 * via separate out-dirs, never shared files.
 *
 * TKT-248a micro-slice (2026-10-08): three additive Ed25519 fns
 * (`crypto_ed25519_public_from_seed`, `crypto_ed25519_sign`,
 * `crypto_ed25519_verify`) over the `ed25519-dalek =2.2.0` parser `crypto`
 * feature (BSD-3-Clause GREEN, TKT-248a license row).
 */
declare module '@csprng/crypto-wasm' {
  const init: (moduleOrPath?: unknown) => Promise<unknown>;
  export default init;
  export function crypto_random_32(): Uint8Array;
  export function crypto_x25519_public_from_private(
    privkey: Uint8Array,
  ): Uint8Array;
  export function crypto_x25519_agree(
    my_privkey: Uint8Array,
    peer_pubkey: Uint8Array,
  ): Uint8Array;
  export function crypto_hkdf_sha256(
    salt: Uint8Array,
    ikm: Uint8Array,
    info: Uint8Array,
  ): Uint8Array;
  export function crypto_aead_seal(
    key: Uint8Array,
    nonce: Uint8Array,
    plaintext: Uint8Array,
    aad: Uint8Array,
  ): Uint8Array;
  export function crypto_aead_open(
    key: Uint8Array,
    nonce: Uint8Array,
    ciphertext_and_tag: Uint8Array,
    aad: Uint8Array,
  ): Uint8Array;
  export function crypto_ed25519_public_from_seed(seed: Uint8Array): Uint8Array;
  export function crypto_ed25519_sign(
    seed: Uint8Array,
    message: Uint8Array,
  ): Uint8Array;
  export function crypto_ed25519_verify(
    public_key: Uint8Array,
    message: Uint8Array,
    signature: Uint8Array,
  ): void;
}
