// TKT-215: `forbid`, not `deny` — production `unsafe` is un-overridable here.
// `cfg_attr(not(test))` is load-bearing: all 14 `unsafe` blocks in this crate
// are inside `#[cfg(test)]` modules (TKT-214 measured zero in production), and
// a bare `forbid` cannot be relaxed by `#[allow]`, so it would break
// `cargo test` outright. `#[cfg(test)]` code is not compiled in a normal build,
// and `cargo test` compiles this crate twice — once without `cfg(test)` (test
// modules absent, so zero unsafe, passes) and once with it (attribute not
// applied, so the env-mutating test blocks still compile).
//
// Successor: once those 14 blocks move onto the existing DI seam
// (`service.rs::for_tests()`), this becomes a bare `forbid` on the unsafe-code
// lint with no `cfg_attr` and no exceptions anywhere in the tree.
//
// Note for auditors: this comment deliberately spells the lint as
// "unsafe-code" so that grepping the crate for the lint name yields exactly one
// hit — the attribute below. TKT-214 found prose comments asserting the absence
// of unsafe code and counting as hits for it; do not reintroduce that.
#![cfg_attr(not(test), forbid(unsafe_code))]

pub mod app;

pub mod grpc;

pub mod token;

pub mod auth;

pub mod controllers;

pub mod dh_transport;

pub mod initializers;

pub mod rtc;

pub mod services;

pub mod workers;
