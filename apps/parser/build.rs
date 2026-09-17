// Intentionally a no-op (TKT-106a compilation-only slice, 2026-09-17): no
// wasm-target wiring is required here. In particular, the ort prebuilt-fetch
// build script must NOT run for wasm — it doesn't, because `ort` is gated to
// `cfg(not(target_arch = "wasm32"))` in Cargo.toml and is therefore absent
// from the wasm unit graph entirely.
fn main() {}
