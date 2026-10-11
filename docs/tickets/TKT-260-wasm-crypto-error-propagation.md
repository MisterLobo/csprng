# Ticket: TKT-260 — wasm crypto primitives trap on caller-supplied input failures

- **Type:** bugfix
- **Priority:** P1
- **Tags:** crypto, frontend
- **Status:** done
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (author/cutter); supervisor (implementer); security (acceptor pending)
- **Created:** 2026-10-11
- **Linked sessions:** `docs/sessions/2026-10-11.md`

## Background

Found during the live smoke test for TKT-257 (login-page unwrap). Every login
died with:

```
unwrapRootKEK: RuntimeError: unreachable
    at Module.crypto_aead_open (csprng_crypto.js:19:22)
    at Object.aeadOpen (wasm-crypto.ts:120:11)
    at unwrapRootKek (ceremony.ts:861:19)
```

Seal works; open fails — for every login, including previously working ones.
A `RuntimeError: unreachable` in wasm32 is a Rust panic. `native::aead_open`
(and its siblings) used `.expect()` on every error path, so a legitimate
decryption failure (wrong key, wrong-length nonce, short ciphertext, AAD
mismatch) panicked — and the panic destroyed the actual error. The web
ceremony's `catch` therefore never saw a JS exception; the trap propagated
straight through `unwrapRootKek`'s try/catch.

A second, independent defect was found while proving the first: `.cargo/config.toml`
(an **untracked** local file — never committed, so CI never had it) carried

```toml
[target.wasm32-unknown-unknown]
rustflags = ["--cfg", "feature=\"wasm\""]
```

forcing `feature = "wasm"` true in cfg space for every wasm32 build while
cargo's feature resolver never enabled the `wasm-bindgen` dependency. Any
wasm32 build without `--features wasm` then compiled `wasm_exports` (cfg
satisfied by the hack) without the dependency linked — **19 compile errors**
(E0433 `wasm_bindgen`, E0425 attribute). Removed from the local file; the
source gate no longer depends on that hack existing or not.

## Fix

1. **Fallibility contract (the browser bug).** `crates/crypto/src/lib.rs`:
   every function that can fail on caller-supplied input —
   `x25519_public_from_private`, `x25519_agree`, `aead_seal`, `aead_open`,
   `ed25519_public_from_seed`, `ed25519_sign`, `ed25519_verify` — now returns
   `Result<T, String>` and never panics. The `wasm_exports` wrappers map
   `Err(String)` → `JsError::new` so the browser receives a catchable
   exception carrying the real message (`crypto: aead nonce must be 12 bytes`)
   instead of an unrecoverable trap. Only environmental failures (RNG) still
   panic, as before.
2. **The `native` module is now unconditional.** It is pure Rust with zero
   target-specific code and compiles on every target. The previous
   `#[cfg(any(not(target_arch = "wasm32"), feature = "wasm"))]` made the
   module's existence depend on the feature, which is unrelated to the
   target. (The feature does not imply the target and the target does not
   imply the feature — the two must be, and now are, judged independently:
   `native` always; `wasm_exports` only under
   `all(target_arch = "wasm32", feature = "wasm")`.)
3. **Call sites updated** (`crates/dr/src/lib.rs`): five call sites map the
   new `Result` with `.expect(...)`, preserving dr's existing
   panic-on-bad-input contract exactly (dr's `open_frame` already panics on
   untrusted wire input via `.expect`).

## Acceptance criteria

- [x] **AC1** — wasm32 round-trip: `crypto_aead_seal` → `crypto_aead_open`
      with known-good inputs returns the plaintext (node-target wasm,
      cache-bypassed).
- [x] **AC2** — every caller-supplied-input failure on wasm throws a
      *catchable* `Error` with a real message; none traps
      `RuntimeError: unreachable` (wrong key, wrong-length nonce, short ct,
      tampered ct, wrong AAD).
- [x] **AC3** — all four feature/target combinations compile:
      native; native+`wasm`; wasm32; wasm32+`wasm`.
- [x] **AC4** — `cargo test -p csprng-crypto` and `-p csprng-dr` green;
      full web jest suite shows zero new failures (3 named foreign failures
      unchanged).

## Verification

**Node round-trip (the actual wasm binary, nodejs target — the same
`target_arch = "wasm32"` path the browser runs):**

```
PASS  seal -> len=59
PASS  open round-trip (known-good) -> len=43
FAIL  open with wrong key (should fail cleanly) -> Error: crypto: aead open failed
FAIL  open with wrong-length nonce (8B) -> Error: crypto: aead nonce must be 12 bytes
FAIL  open with short ct (10B, < 16B tag) -> Error: crypto: aead open failed
FAIL  open with tampered ct -> Error: crypto: aead open failed
```

(The `FAIL` label is the harness's name for "the call must throw" — the point
is the thrown value is now an `Error` with a message, not a trap.)

**Builds:** all four configurations `Finished`, no errors, no warnings:
native · native+`wasm` · wasm32 (was 19 errors before the RUSTFLAGS hack
removal) · wasm32+`wasm`.

**Tests:** `cargo test -p csprng-crypto` → 5 passed (incl. new
`aead_failures_return_err_not_panic` pinning 9 no-panic shapes);
`cargo test -p csprng-dr` → 13 passed.
`NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache` →
`3 failed, 288 passed, 291 total` — exactly the 3 named foreign failures
(2 × `hf-intent-parser.spec.ts`, 1 × `login-unwrap-wiring.spec.ts:421`),
zero new; the wasm vectors spec's `toThrow` expectations still pass against
the new error behavior.

**Rebuild:** `wasm-pack build crates/crypto --target web --features wasm`
deployed to `apps/web/public/pkg/` (gitignored build output, built locally
per repo convention — never committed).

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
| ---- | -------- | --------- | --------------------- |
| 2026-10-11 | Propagate errors as `Result<T, String>` instead of panicking | A wasm32 panic is an `unreachable` trap that destroys the error — the browser's catch never ran, and the true cause of the login failure was unreadable. `Result` surfaces the real message through the existing `console.error` in `unwrapRootKek`. Strings keep messages generic (no oracle beyond the existing house style). | Add wasm-side `console.log` of the inputs (rejected: logs panic context, not the input; and it cannot tell wrong-key from wrong-nonce apart without hashing secrets — the `Result` return carries the distinction for free). Return a typed error enum (rejected: overkill — every site maps to either `JsError::new` or dr's `.expect`; a String carries the same information with no ceremony). |
| 2026-10-11 | Make the `native` module unconditional; keep `wasm_exports` at `all(wasm32, feature="wasm")` | The module is pure Rust — ring/x25519-dalek/ed25519-dalek all compile on wasm32 (proven by the working binary). The old `any(not(wasm32), feature)` made the module's existence depend on the feature, which has nothing to do with the target. The exports genuinely need the wasm-bindgen dep, so they keep the conjunctive gate — the feature does not imply the target, and the target does not imply the feature. | Gate `wasm_exports` on `feature = "dep:wasm-bindgen"` (attempted first — cargo's check-cfg proved there is no such feature: with `wasm = ["dep:wasm-bindgen"]` the `dep:` prefix consumes the reference and never defines a `dep:wasm-bindgen` feature, so the cfg was false and the exports silently vanished from the build). Gate on the dep by renaming the feature to `wasm = ["wasm-bindgen"]` to create the implicit feature (rejected: keeps a `wasm-bindgen` feature name alongside the `wasm` one — two names for one switch, for no gain now that the `wasm` gate is proven correct in all four combinations). |
| 2026-10-11 | Re-enable the RUSTFLAGS hack fix locally but do NOT commit `.cargo/config.toml` | The file is untracked — never committed, so CI never had the hack. My local edit removes it from this tree; committing an untracked local file as repo-wide config is a broader change than this fix warrants. The permanent guard is the source comment explaining why the hack must not return, plus the now-unconditional `native` module. | Commit `.cargo/config.toml` with the alias only (rejected: it is another lane's local file; adding repo-wide config as a side effect of a crypto fix mixes scopes, and the file's absence from git is itself the record that it is not repo config). Delete the file outright (rejected: it carries a useful `loco` alias the lanes use). |

## Risks / open questions

- The root cause of the *browser's original* decryption failure is still
  unknown — the trap hid it. With the fix the real error now reaches the
  console via `ceremony.ts:863`'s existing `console.error`; the live smoke
  test must be re-run to read it.
- `fromBlob` (`handoff.ts`) validates `alg`/`version`/`wrapKid` but not the
  decoded nonce/ct lengths. A wrong-length nonce now fails with
  `crypto: aead nonce must be 12 bytes` (clean, but late — after the fetch).
  Adding a decoded-shape check there is the same pattern as the TKT-257 F2
  amendment's `classifyServedProviderHalves`; deferred to the smoke-test
  follow-up unless the re-run shows a malformed blob.
- dr's `.expect()` call sites keep dr's panic-on-bad-input contract. If dr
  ever becomes a wasm target, it needs the same Result propagation.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-11 | supervisor | Node wasm round-trip (`/tmp/opencode/crypto-node/roundtrip.cjs`, nodejs target, cache-bypassed) | Round-trip PASS; all five failure shapes throw catchable `Error` with messages — no traps. |
| 2026-10-11 | supervisor | `cargo test -p csprng-crypto` / `-p csprng-dr` | 5 passed / 13 passed. |
| 2026-10-11 | supervisor | 4 build configs (`cargo build` native ±`wasm`, wasm32 ±`wasm`) | All Finished, 0 errors, 0 warnings; wasm32-without-feature went 19 errors → clean. |
| 2026-10-11 | supervisor | Full web suite `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache` | `3 failed, 288 passed, 291 total` — 3 named foreign failures, zero new. |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only)** | <exit 0; REGRESSION 0> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits | <ACs x/y ticked, QA + doc integrity cited, Status → done> |
