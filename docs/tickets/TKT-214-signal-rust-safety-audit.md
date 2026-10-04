# Ticket: Rust safety audit — `apps/signal` hand-written code

- **Type:** research
- **Priority:** P4
- **Tags:** security, crypto, research
- **Status:** done (audit-only; all 9 ACs met, no code changed — see Verification)
- **Responsible agent:** security (audit owner); reviewers: `backend-lead` (test/CI wiring, AC8) and `architect` (enforcement-posture ruling, AC7)
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`
- **Policy applicability:** `docs/architecture/migration-policy.md` **DOES NOT APPLY.** Read per house rules before opening; recorded here so the exemption is explicit. §0 binds tickets whose diff touches `apps/core/internal/models/`, `apps/core/migrations/`, or tenant-schema DDL. This ticket touches **no schema, no models, no migrations** — it is a read-only audit that writes one report artifact and changes no runtime behavior. The Go-first chain (§1: model → register → AutoMigrate → `migrate diff` → same-commit) is therefore not engaged, and no AC below may be read as requiring it.
- **Parent / origin:** none — opened from a direct user question ("is the signal code written 100% safe Rust?") that this ticket explicitly re-frames rather than answers literally. See Decision log row 1.
- **Index:** row added to `docs/tickets/README.md` by PM in the same pass (PM owns the index, `docs/house-rules.md:28`).

## Goal

`apps/signal`'s hand-written Rust carries a **written, per-property safety verdict** — memory safety, panic/DoS safety, secret hygiene, crypto correctness, dependency safety — each graded **PROVEN / VIOLATED / UNVERIFIED** with cited evidence, plus a prioritized remediation plan naming each follow-up lane. The deliverable is the verdict set, not a code change: the ticket closes with findings, verdicts, and a named remediation map, and **never** with a fix.

## Background / context

The question that opened this ticket was whether the crate is "written 100% safe Rust". That framing is not answerable as posed, and Decision log row 1 records why. What *is* answerable is a set of narrower, separately-auditable properties, each with an honest three-valued verdict. `UNVERIFIED` is a first-class outcome here — anything needing `cargo miri` or a live fuzz run legitimately lands there, and the audit is forbidden from rounding it up to "safe".

`apps/signal` is a crypto/auth service: OPAQUE PAKE (`opaque-ke 4.0.0` + argon2, Ristretto255) and OpenBao/Vault transit HMAC (`openbao =2.1.8`), behind token handling, gRPC (tonic 0.14) and Loco HTTP (`loco-rs 1.1.0`). Unsafe code in a crate like this would normally be the top risk. **It is not — and the recon that produced this ticket got that backwards.** Three of the brief's load-bearing claims were wrong; all three are corrected below and in Decision log rows 5–7.

The genuine risks this audit must actually price are: **no mechanically-enforced safety posture at all** (no `[lints]` table, no crate-level lint attributes, no CI, and Nx targets that report success while doing nothing), plus a small set of production-code panics and a crypto surface whose correctness has never been reviewed against its pinned upstream versions.

### Verified baseline (probed 2026-10-04, read-only `rg`/`wc`/`ls`; **not** a cargo build, test, clippy or miri run)

**In scope — hand-written code, ~3831 lines.** `apps/signal/gen/**` (tonic/prost generated) and `apps/signal/target/**` (build output) are excluded.

| File                             | Lines |
| -------------------------------- | ----- |
| `src/auth/opaque.rs`             | 1263  |
| `src/auth/service.rs`            | 767   |
| `src/auth/openbao.rs`            | 535   |
| `src/token.rs`                   | 390   |
| `src/auth/records.rs`            | 197   |
| `src/controllers/health.rs`      | 161   |
| `src/grpc.rs`                    | 126   |
| `src/app.rs`                     | 82    |
| `src/initializers/initialize_grpc_server.rs` | 78 |
| `src/bin/main.rs`                | 48    |
| `tests/openbao_readonly_scope.rs` | 101  |
| `examples/mint_opaque_setup.rs`  | 46    |
| `src/auth/mod.rs` 17, `src/lib.rs` 15, three 1–3 line `mod` files | ~21 |

**`unsafe` — 14 blocks, ALL inside `#[cfg(test)] mod tests`; ZERO in production code.** The 16 `unsafe` token occurrences are these 14 `unsafe {` blocks plus 2 prose mentions in comments that say the opposite (`src/token.rs:102`, `src/token.rs:333`). Every block wraps `std::env::set_var` or `std::env::remove_var`:

| File                   | Lines                                                | Surrounding gate          |
| ---------------------- | ---------------------------------------------------- | ------------------------- |
| `src/auth/opaque.rs`   | 1133, 1144, 1153, 1165, 1183, 1227, 1240, 1251 (8)  | `#[cfg(test)]` :528 → `mod tests` :534 |
| `src/auth/openbao.rs`  | 373, 385, 403 (3)                                    | `#[cfg(test)]` :344 → `mod tests` :345 |
| `src/auth/records.rs`  | 137, 141, 145 (3)                                    | `#[cfg(test)]` :127 → `mod tests` :128 |

This is a real soundness question, but a different one from "unsafe crypto primitives": `set_var`/`remove_var` are `unsafe` because a concurrent `getenv` on another thread is a C data race (UB), so the question is whether the test env-mutation discipline actually holds under `cargo test`'s **default multithreaded** harness. `openbao.rs` serializes on a `OnceLock<Mutex<()>>` (`env_lock()` :350); `records.rs:131`'s SAFETY comment asserts "no other test reads it" by inspection alone; `opaque.rs` documents a deliberate single-env-var discipline. None of that is proven, and `cargo test` is never run by anything (below). That is AC1's real target.

**Panics — only 7 of 166 `unwrap`/`expect`/`panic!` occurrences are in production code.** Corpus-wide: 58 `.unwrap()` + 100 `.expect(` + 8 `panic!(` = 166 occurrences on 156 lines. The production set, exhaustively:

| Line                                       | Construct                                              |
| ------------------------------------------ | ------------------------------------------------------ |
| `src/token.rs:134`                         | `.expect("HMAC accepts any key length")`               |
| `src/token.rs:242`                         | `.expect("HMAC accepts any key length")`               |
| `src/auth/service.rs:113`                  | `panic!` in `AuthService::new()` — boot-time, fail-closed by design (TKT-162) |
| `src/controllers/health.rs:40`             | `.expect("bytes read")` in `response_body_to_string`   |
| `src/controllers/health.rs:41`             | `.expect("utf-8")` in `response_body_to_string`        |
| `src/initializers/initialize_grpc_server.rs:60` | `.expect("Failed to build reflection service")`   |
| `src/initializers/initialize_grpc_server.rs:74` | `.unwrap()` on `serve_with_shutdown(..).await`    |

The other 159 occurrences live in `#[cfg(test)]` code. `response_body_to_string` is `pub` and sits above its `#[cfg(test)]` gate at :44, so it **compiles into the library**; whether it is attacker-reachable depends on its callers, which is exactly what AC3 must resolve.

**Zero** `todo!` / `unimplemented!` / `transmute` / `static mut` / `from_raw_parts` / `unreachable!` — confirmed absent from `src/`, `tests/`, `examples/`.

**Unit tests DO exist in `src/**` — 50 of them.** `opaque.rs` 14, `service.rs` 9, `token.rs` 10, `openbao.rs` 8, `health.rs` 5, `records.rs` 4; plus 3 in `tests/openbao_readonly_scope.rs`. 53 test functions total. The opening brief asserted there were none in `src/**`; that is false and the correction is load-bearing (Decision log row 5) — the real problem is not absence of tests but that **nothing ever executes them**.

**Enforcement — there is none.**

- `apps/signal/Cargo.toml` has **no `[lints]` table**; repo-root `Cargo.toml` is a workspace (`members = ["apps/signal", "apps/parser"]`, `resolver = "2"`) with **no `[workspace.lints]`**. Confirmed: zero matches for `lints` in either file.
- `src/lib.rs` is 15 bare `pub mod` lines — **no** `#![forbid(…)]`, `#![deny(…)]`, or `#![warn(…)]`. Same for the binary.
- Repo-root `rust-toolchain.toml` is 3 lines: `channel = "stable"`. No `-W unsafe_op_in_unsafe_fn`, no MSRV pin, no `rustfmt`/`clippy`/`rust-src`/audit components. (It lives at the **repo root**, not in `apps/signal/`.)
- `apps/signal/project.json` defines `build`, `lint`, and `test` **all as `"executor": "nx:noop"`**. `nx run signal:lint` and `nx run signal:test` exit 0 having done nothing — a green signal with no signal in it. No `cargo check`, `clippy`, or `test` is wired into Nx anywhere.
- **No CI configuration exists in the repository at all** — no `.github/`, `.gitlab-ci.yml`, `.circleci/`, `.drone.yml`, `.woodpecker*`, or Buildkite config. Nothing anywhere runs `cargo check`, `cargo clippy`, `cargo test`, `cargo audit`, or `cargo miri`.

**Dependency surface** (`apps/signal/Cargo.toml`): `loco-rs 1.1.0`, `redis 1.2.0`, `async-nats 0.50.0`, `opaque-ke 4.0.0` (argon2), `openbao =2.1.8` (exact-pinned), `tonic`/`tonic-prost`/`tonic-health`/`tonic-reflection` 0.14, `rustls 0.23.38` (ring), `rustls-pemfile 2.2.0`, `reqwest` 0.12 direct. The dual-TLS-provider footprint (ring via this crate's rustls + aws-lc-rs via openbao's reqwest 0.13) is a **documented ACCEPTED** decision, not an open finding — TKT-133 Decision log, `Cargo.toml:41-45`. AC6 must not reopen it as new.

## Scope

- **In scope:** every hand-written `.rs` file in `apps/signal` (the table above) — unsafe inventory, panic triage, secret hygiene, crypto correctness, dependency advisories + license posture, and a mechanically-enforceable safety-posture ruling. Read-only against the code.
- **In scope:** the audit **report**, recorded as dated Decision log rows and a findings section in this ticket (the PM-visible, single-source-of-truth location for the verdict set).
- **In scope (named handoff, not this ticket's work):** the remediation. Every finding that needs a code change gets a follow-up ticket cut at close, each with a proposed lane + proposed priority, per the Out-of-scope row below.
- **Out of scope / non-goals — fixing anything.** No `.rs` file is edited by this ticket. No lint attribute, no `#![forbid]`, no clippy config, no `project.json` change lands here. This is AUDIT-ONLY (Decision log row 4).
- **Out of scope:** generated code `apps/signal/gen/**` (tonic/prost output) — audit the **generator inputs** (`.proto` files, `build.rs`) at most; never hand-audit generated output.
- **Out of scope:** `apps/signal/target/**` build output.
- **Out of scope:** any change under `docs/architecture/**` — design/spec only, no status, nothing binding on implementation without an ADR or ticket (AGENTS.md).
- **Out of scope:** `apps/parser` (the workspace's other member) and all Go/TS runtimes. This is a Rust-crate audit.
- **Out of scope:** reopening TKT-133's ACCEPTED dual-TLS-provider footprint as a defect.
- **Out of scope:** any ADR. If the audit's enforcement-posture ruling (AC7) wants `#![forbid(unsafe_code)]`, that is a follow-up implementation ticket's business; this ticket only records the recommendation.

## Prerequisites

No **live infra venue** is required — no database, no cluster, no port-forward, no credentials, no running server. This ticket reads files and runs developer-local tooling only. Stated explicitly so ACs are never read as venue-dependent.

**Tooling precondition (assert before use, never assumed):**

- `cargo` on `PATH`, resolvable to the repo-root `rust-toolchain.toml` (`channel = "stable"`).
- For AC6, **network reachability to the advisory database**. If `cargo audit` is absent, `cargo deny` is the fallback; if both are absent, the manual `cargo tree` path applies. **Stop line:** if no advisory tool is installable and no network exists, AC6 lands `UNVERIFIED` with the exact blocker recorded — **never** "no advisories found". Absence of a scan is not a clean scan.
- For the miri limb of AC7: `cargo +nightly miri` requires a nightly toolchain and a component add. If unavailable, AC7 records miri as **not attempted**, tagged `verify`. Do not install or switch toolchains to satisfy it.

## Plan

1. **security** — Audit properties (a) memory safety and (b) panic/DoS safety. Enumerate every `unsafe` block by file:line with its existing SAFETY comment; classify each. Then triage the 7 production `unwrap`/`expect`/`panic!` for attacker-reachability and blast radius. → AC1, AC2, AC3.
2. **security** — Audit property (c) secret hygiene across `src/auth/**` + `src/token.rs`: zeroize coverage, `Debug`/`Display`/error-string/log leakage, `Clone` on secret-bearing types. → AC4.
3. **security** — Audit property (d) crypto correctness of the OPAQUE and OpenBao transit paths against the **pinned** upstream versions, with a source URL on every material claim; uncertain items tagged `verify`. → AC5.
4. **security** — Audit property (e): dependency advisories + license posture per `docs/architecture/license-policy.md`. → AC6.
5. **security + backend-lead + architect** — Rule on the enforceable posture (AC7) and on the `nx:noop` wiring (AC8). AC7's ruling needs `architect` because a `#![forbid(unsafe_code)]` decision is a structural, cross-cutting one; AC8 needs `backend-lead` because the Nx target wiring is that lane's.
6. **security** — Write the findings + verdict set into this ticket as a `## Findings` section and dated Decision log rows; build the prioritized remediation plan naming each follow-up with lane + proposed priority.
7. **PM** — Cut the follow-up tickets the remediation plan names; add their rows to `docs/tickets/README.md`; team lead closes this ticket with the AC boxes and the report commit SHA.

## Findings

**Sections AC1–AC5 and the security half of AC7 are owned by `security` and are
written below. AC6, AC8, and the toolchain wiring are owned by another lane and
are deliberately absent — their absence is not a pass and not a fail.** No AC6/AC8
text was written or overwritten by this pass.

### 0. Method, provenance, and standing caveats

**Toolchain actually used** (recorded so every result below is reproducible):
`cargo 1.94.0 (85eff7c80 2026-01-15)`, `clippy 0.1.94 (4a4ef493e3 2026-03-02)`,
`rustc 1.94.0 (4a4ef493e3 2026-03-02)`. `cargo audit` / `cargo deny` NOT
installed (AC6 lane's problem, recorded here only as the environment fact).
`cargo miri` **not attempted** — see AC7.

**Upstream sources were read from the local cargo registry, not recalled.** All
seven crypto-relevant crates are vendored at their exact locked versions under
`~/.cargo/registry/src/index.crates.io-1949cf8c6b5b557f/`, so every AC5 claim
below is checked against the code that will actually compile, and each carries a
`docs.rs` URL for that pinned version as well. All nine cited URLs were checked
to resolve (HTTP 200).

> ⚠️ **CAVEAT — this audit is against UNCOMMITTED code.** The working tree is
> dirty, pre-existing, and belongs to other lanes. `git diff --stat` for the
> three in-scope files that carry production `unwrap`/`panic` sites:
>
> ```
>  apps/signal/src/auth/service.rs                    | 14 +++++++--
>  .../src/initializers/initialize_grpc_server.rs     |  1 +
>  apps/signal/src/token.rs                           | 33 ++++++++++++++++++++++
>  3 files changed, 46 insertions(+), 2 deletions(-)
> ```
>
> (Plus `apps/signal/env.example | 8 ++--` and `apps/signal/scripts/dev.sh | 25 +++---`,
> both out of the Rust scope.) **Every verdict below that depends on
> `service.rs`, `token.rs`, or `initialize_grpc_server.rs` is a verdict against
> the working tree, not against `HEAD`.** Nothing was committed, stashed, or
> reverted. AC1 (all 14 blocks), AC3.1 (`health.rs`), and the whole of AC4's
> `openbao.rs` / `records.rs` half depend on **unmodified** files and are
> unaffected by this caveat.

**Verdict vocabulary.** `PROVEN` / `VIOLATED` / `UNVERIFIED` per Decision log
row 1. `UNVERIFIED` is never rounded up. Nothing in this section should be read
as "memory-safe", "fully safe", or "no vulnerabilities" — those are the claims
this audit exists to test.

---

### AC1 / AC2 — property (a): memory safety, and the classification of every `unsafe` block

**Enumeration is complete and mechanical.** `rg -n 'unsafe \{' apps/signal/src
apps/signal/tests apps/signal/examples -g '*.rs' | wc -l` → **14**. The table
below has **14 rows**, zero unenumerated. AC1.1 satisfied: `rg -n 'unsafe \{'
apps/signal/src/auth/opaque.rs` returns **8** lines, all 8 present below.

#### The governing invariant, quoted from the pinned toolchain's own source

Every one of the 14 blocks wraps `std::env::set_var` or `std::env::remove_var`.
From the `rustc 1.94.0` standard library source at
`$(rustc --print sysroot)/lib/rustlib/src/rust/library/std/src/env.rs:367-390`
(also <https://doc.rust-lang.org/std/env/fn.set_var.html>):

> "In multi-threaded programs on other operating systems, the only safe option
> is to not use `set_var` or `remove_var` at all. **The exact requirement is: you
> must ensure that there are no other threads concurrently writing or
> \*reading\*(!) the environment** through functions or global variables other
> than the ones in this module. … Even functions from the Rust standard library
> may read the environment without going through this module, e.g. for DNS
> lookups from [`std::net::ToSocketAddrs`]. … All this makes it not practically
> possible for you to guarantee that no other thread will read the environment,
> so the only safe option is to not use `set_var` or `remove_var` in
> multi-threaded programs at all."

The same file at `:354-356` carries
`#[rustc_deprecated_safe_2024(audit_that = "the environment access only happens
in single-threaded code")]`, which is the edition-2024 mechanism that makes these
functions unconditionally `unsafe fn`.

**The invariant is therefore about the WHOLE process environment, not about one
variable name.** Any `set_var` is a data race with any concurrent `getenv`, for
any key. This is the single fact that decides AC1.2 and AC1.3.

#### Property legend (stated once; every block below carries all six)

| Property | Determination for all 14 blocks | Why |
| --- | --- | --- |
| **Precondition** | **NOT ESTABLISHED** (varies per block — see the Serialization column) | Requires *no other thread concurrently reading or writing the environment at all*. `cargo test`'s default harness is multithreaded and this crate's 50 `src/**` unit tests compile into **one** test binary. |
| **Aliasing** | **N/A — satisfied by construction** | No `&mut`/raw-pointer/aliasing construct is created. `set_var`/`remove_var` take `&str`-like values; the C `environ` array is touched behind an `unsafe` shim with no Rust-level `&mut` to alias. |
| **Lifetime** | **N/A — satisfied by construction** | Both calls copy into C-owned storage before returning; no Rust reference to the environment escapes. Every `&path`/`&v` argument is a local that outlives the call. |
| **Init-before-read** | **N/A — not applicable to these blocks** | These blocks do not read uninitialised memory. (`getenv` on an unset key is defined to return "not present", not garbage.) Recorded explicitly rather than omitted. |
| **Panic-freedom** | **VIOLATED — but low-severity** | `env.rs:339-341` and `:360-362`: `set_var`/`remove_var` document `# Panics` on an empty key, a key containing `'='` or `'\0'`, a value containing `'\0'`, or any underlying `setenv`/`unsetenv` failure — the shim does `.unwrap_or_else(\|e\| panic!(...))`. **Every key here is a compile-time literal without `=`/`NUL`, so the documented panic trigger is unreachable from these call sites.** The property is nevertheless violated as written, and the panic would unwind straight out of the `unsafe` block. |
| **No-unwind-across-FFI** | **N/A for the soundness question, but non-trivial** | The blocks *do* cross into C (`setenv`/`unsetenv`/`getenv`). The std shim is panic-based rather than C++-exception-based, so a panic unwinding out of the block is a Rust unwind across a C frame — the same shape the Austin Group bug 188 report describes. Recorded, not silently omitted. This is why Panic-freedom above is graded VIOLATED rather than N/A. |

#### The 14-row table

`SAFETY cm.` = whether a `// SAFETY:` comment sits **immediately** above the
block, as `clippy::undocumented_unsafe_blocks` requires (see AC7 — measured, not
eyeballed). "Serialization" = the mechanism the block relies on to satisfy
Precondition.

| # | `file:line` | Wrapped call | SAFETY cm. | Serialization relied upon | Sound under default parallel harness? | **AC2** |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | `src/auth/opaque.rs:1133` | `remove_var`/`set_var` in the `restore` closure body | ❌ none adjacent (prose at :1125-1129 is a `///` doc comment on the `#[test]`, and does not begin with `SAFETY:`) | **none** — no lock anywhere in the module | **No** | **VIOLATED** |
| 2 | `src/auth/opaque.rs:1144` | `remove_var(OPAQUE_SETUP_FILE_ENV)` | ❌ none | **none** | **No** | **VIOLATED** |
| 3 | `src/auth/opaque.rs:1153` | `set_var(…, "   ")` | ❌ none | **none** | **No** | **VIOLATED** |
| 4 | `src/auth/opaque.rs:1165` | `set_var(…, &path)` | ❌ none | **none** | **No** | **VIOLATED** |
| 5 | `src/auth/opaque.rs:1183` | `set_var(…, &mint_path)` | ❌ none | **none** | **No** | **VIOLATED** |
| 6 | `src/auth/opaque.rs:1227` | `set_var(…, &dir_path)` | ❌ none | **none** | **No** | **VIOLATED** |
| 7 | `src/auth/opaque.rs:1240` | `set_var(…, &missing_parent)` | ❌ none | **none** | **No** | **VIOLATED** |
| 8 | `src/auth/opaque.rs:1251` | `set_var(…, &corrupt_path)` | ❌ none | **none** | **No** | **VIOLATED** |
| 9 | `src/auth/openbao.rs:373` | `var` + `remove_var` in `SavedEnv::take_and_clear` | ✅ `:371-372` | `env_lock()` (`OnceLock<Mutex<()>>`, `:351-354`), held by every caller | **No** — see AC1.2 | **UNSOUND-CANDIDATE** |
| 10 | `src/auth/openbao.rs:385` | `set_var` in `SavedEnv::set` | ✅ `:384` | same | **No** — see AC1.2 | **UNSOUND-CANDIDATE** |
| 11 | `src/auth/openbao.rs:403` | `set_var`/`remove_var` in `Drop for SavedEnv` | ✅ `:401-402` | same; `_guard` is declared *before* `_env`, so reverse drop order keeps the lock held during restore | **No** — see AC1.2 | **UNSOUND-CANDIDATE** |
| 12 | `src/auth/records.rs:137` | `remove_var` | ❌ none adjacent; a prose `// SAFETY:` sits at `:133-135` | **none** — asserts a by-inspection global property | **No** | **VIOLATED** |
| 13 | `src/auth/records.rs:141` | `set_var(…, "")` | ❌ none | **none** | **No** | **VIOLATED** |
| 14 | `src/auth/records.rs:145` | `set_var`/`remove_var` restore | ❌ none | **none** | **No** | **VIOLATED** |

**Tally: SAFE = 0 · UNSOUND-CANDIDATE = 3 · VIOLATED = 11.**

**Zero blocks are classified SAFE, and that is the headline finding of AC1.**
Every `SAFE` label would have to assert the Precondition row above holds, and it
holds for none of them under the configuration that actually ships.

#### AC1.2 — does the env-mutation discipline hold under `cargo test`'s default multithreaded harness?

**The mechanism that makes this decidable at all:** the 50 `src/**` unit tests
are `#[cfg(test)] mod tests` blocks inside the **library** crate, so they compile
into **one** test binary (`src/lib.rs`'s `--lib` test target) and run on libtest's
default thread pool. `tests/openbao_readonly_scope.rs` is a *separate*
integration-test binary and therefore a **separate process** — its 3 tests cannot
race anything in the library test binary. Every one of the 50 unit tests is
therefore a potential racing peer of every other one.

**`openbao.rs` — assessed (AC1.2, serialization = `env_lock()`):** the discipline
here is the best in the crate and is *internally* correct. All 8 env-touching
tests acquire `env_lock().lock()` as their first statement (`:416, 425, 435, 451,
471, 486, 502, 523`), `SavedEnv::set` is documented as requiring the caller to
hold the guard (`:384`) and every caller does, and the restore is a `Drop` impl
(`:398-412`) that therefore runs **on panic** — the declaration order `let
_guard` (`:416`) before `let _env` (`:417`) makes Rust's reverse drop order hold
the lock across the restore. Two residual weaknesses:

1. **The lock is `fn env_lock()` inside `mod tests` — module-private.** It is
   invisible to, and provides **zero** mutual exclusion against, `opaque.rs`'s and
   `records.rs`'s unsynchronized mutations in the very same process.
2. `SavedEnv::set` (`:383`) is an associated function with no `self` and no guard
   token, so the "caller holds the guard" contract is enforced by convention
   only; nothing stops a future test from calling `SavedEnv::set` unlocked.

**Verdict for `openbao.rs`: UNSOUND-CANDIDATE.** The invariant *can* fail (the
lock's scope is too narrow), and the concrete failing peer is named below. It is
not graded VIOLATED because a real, correctly-applied mechanism exists and every
current call site uses it — the defect is scope, not absence.

**`records.rs` — assessed (AC1.2, serialization = by-inspection claim at `:131`):**
see AC1.3 for the falsification. Zero mechanism.

**`opaque.rs` — assessed (AC1.2, serialization = "single env-touching test"):**
**none.** `rg -n 'env::var|env::set_var|env::remove_var|env_lock|Mutex|OnceLock'
src/auth/opaque.rs` returns 11 hits and **not one is a lock**: `:155` (const),
`:351` (production read inside `from_env_or_fresh`), and `:1132-1137, 1145, 1154,
1166, 1184, 1228, 1241, 1252` (the test's own mutations). The discipline claimed
at `opaque.rs:1125-1126` — *"no other test reads or writes
`CSPRNG_SIGNAL_OPAQUE_SETUP_FILE`, so no inter-test race"* — is **true only of
that one variable name** and is therefore the wrong invariant: it does not
address the process-wide `getenv`/`setenv` race the std contract actually
specifies.

**Named failing peers for all 11 VIOLATED blocks.** These are concrete, present
in the tree today, and share the test binary:

- `src/auth/openbao.rs:373/375` — reads and clears four `OPENBAO_*` variables
  with no lock held by anything `opaque.rs` or `records.rs` can see.
- `src/auth/records.rs:137-149` — removes then sets `CSPRNG_CORE_RECORD_ENDPOINT`
  with no lock at all.

Either can be mid-`setenv` while any of the 8 `opaque.rs` blocks is mid-`setenv`,
with `cargo test` free to schedule them on different threads.

**Verdict for `opaque.rs` and `records.rs`: VIOLATED.** Not "unproven" —
*unestablished*. Nothing in the crate attempts to hold the Precondition, and the
configuration that ships contains peers that break it.

**What would falsify this finding** (stated so a later reader can close it): a
green `cargo test` run does **not** — see the honesty note below. It would be
falsified by (a) `--test-threads=1` being *mandated* in the test runner config,
or (b) moving all env-mutating tests into one serialized module behind one
crate-wide lock, or (c) an argument that libtest does not run these concurrently.
(b) is the remediation; (c) is refuted by libtest's documented default. A
dynamic detector (`valgrind --tool=helgrind`, TSAN, or `LD_PRELOAD` getenv
interposition) would settle whether the race is *observably* firing — that is
**UNVERIFIED** and is not asserted either way.

#### AC1.2 honesty note — a green run is not a proof

`cargo test --lib` was executed and the env-mutating tests
(`auth::opaque::tests::setup_env_flag_boot_discipline`, all 8
`auth::openbao::tests::*`, `auth::records::tests::absent_endpoint_yields_no_client`)
**passed**. This does **not** upgrade any block to SAFE. Undefined behaviour is
not required to misbehave; a data race that happens not to interleave during one
run is not an interleaving that cannot occur. Per Decision log row 1, absence of
an observed failure is recorded as **UNVERIFIED**, never as sound.

#### AC1.3 — the `records.rs:131` SAFETY comment, checked against the actual test set

The comment (`src/auth/records.rs:133-135`) reads:

> `// SAFETY: this test runs in the same process as other tests, but the`
> `// var is owned by this slice and restored immediately; no other test`
> `// reads it (service tests use the env-free constructor).`

Probe, quoted verbatim:

```
$ rg -n 'CSPRNG_CORE_RECORD_ENDPOINT' apps/signal/src apps/signal/tests
apps/signal/src/auth/service.rs:16://! A-narrow edge: when `CSPRNG_CORE_RECORD_ENDPOINT` is set, login reads go
apps/signal/src/auth/service.rs:93:    /// when `CSPRNG_CORE_RECORD_ENDPOINT` is unset — local spike store).
apps/signal/src/auth/service.rs:206:    /// Enrollment writes through Core when configured (`CSPRNG_CORE_RECORD_ENDPOINT`);
apps/signal/src/auth/records.rs:46:    /// `CSPRNG_CORE_RECORD_ENDPOINT` is unset or blank — the caller then uses
apps/signal/src/auth/records.rs:49:        std::env::var("CSPRNG_CORE_RECORD_ENDPOINT")
apps/signal/src/auth/records.rs:136:        let saved = std::env::var("CSPRNG_CORE_RECORD_ENDPOINT").ok();
apps/signal/src/auth/records.rs:138:            std::env::remove_var("CSPRNG_CORE_RECORD_ENDPOINT");
apps/signal/src/auth/records.rs:142:            std::env::set_var("CSPRNG_CORE_RECORD_ENDPOINT", "");
apps/signal/src/auth/records.rs:147:                std::env::set_var("CSPRNG_CORE_RECORD_ENDPOINT", v);
apps/signal/src/auth/records.rs:149:                std::env::remove_var("CSPRNG_CORE_RECORD_ENDPOINT");
```

**Verdict: the claim is FALSE, on two independent grounds.**

1. **Wrong invariant, as established above.** The std contract requires no
   concurrent environment access *of any kind*. The comment reasons about one
   variable name. `auth/openbao.rs:373-375` concurrently reads and clears four
   *other* variables in the same process. The comment's own first clause — "this
   test runs in the same process as other tests" — states the problem and then
   dismisses it.
2. **The parenthetical is now factually wrong, because of the uncommitted diff.**
   `records.rs:135` says "service tests use the env-free constructor". On
   `HEAD`, `OpaqueAuthService::for_tests()` was env-free. In the **working tree**,
   `service.rs:158-161` is:

   ```rust
   issuer: Arc::new(Mutex::new(
       crate::token::AssertionIssuer::from_signal_assertion(),
   )),
   ```

   and `AssertionIssuer::from_signal_assertion()` (`token.rs:196`) calls
   `OpenBaoReadClient::from_env_with_token()` (`openbao.rs:212`), which performs
   **four** `std::env::var` reads — `OPENBAO_ADDR` (`openbao.rs:148`),
   `OPENBAO_TOKEN` (`:163`), `OPENBAO_TOKEN_FILE` (`:170`), `OPENBAO_CACERT`
   (`:191`). `for_tests()` is called by `RpcTestClient::new()` (`service.rs:379`)
   in **every** service test. So as of the working tree, **every service test
   performs unsynchronized concurrent environment reads**, and the SAFETY
   comment's stated basis no longer exists.

**A SAFETY comment asserting a global property with no enforcement mechanism is
itself the finding**, exactly as the Risks section anticipated. The correct
comment would have to establish *absence of concurrent environment access
process-wide*, which no comment can do — only a lock or a single-threaded
harness can.

---

### AC3 — property (b): panic / DoS safety

#### AC3.0 per-file accounting (mechanical, reproduces the split)

Split rule: the `#[cfg(test)]` attribute line that introduces `mod tests {`,
found by walking back from the `mod tests` line — **not** by matching the first
`#[cfg(test)]` in the file, because `opaque.rs` also uses `#[cfg(test)]` on
individual items at `:53, 67, 71, 75, 94, 516`.

```
file                                         gate  PROD  TEST
src/app.rs                                      -    0     0
src/auth/mod.rs                                  -    0     0
src/auth/opaque.rs                            528    0    68
src/auth/openbao.rs                           344    0    19
src/auth/records.rs                           127    0     0
src/auth/service.rs                           356    1    35
src/bin/main.rs                                  -    2     0
src/controllers/health.rs                      44    2    14
src/controllers/mod.rs                           -    0     0
src/grpc.rs                                      -    0     0
src/initializers/initialize_grpc_server.rs       -    2     0
src/initializers/mod.rs                           -    0     0
src/lib.rs                                       -    0     0
src/services.rs                                  -    0     0
src/token.rs                                   255    2    20
src/workers/mod.rs                               -    0     0
tests/openbao_readonly_scope.rs                   -    1     0
examples/mint_opaque_setup.rs                     -    0     0
TOTAL prod=10  test=156  sum=166
```

156 of 166 sit inside `#[cfg(test)]`. The 10 "production" hits are 9 in shipped
targets plus `tests/openbao_readonly_scope.rs:18`, which is an integration-test
target that never enters the library or binary.

> **RECON CORRECTION #2 (supersedes the count in the opening brief and in
> Decision log row 7): `src/token.rs:242` IS production-compiled code.** The
> brief placed it below "that file's `#[cfg(test)]` gate at line 205". Line 205
> is a **doc comment**, not an attribute:
>
> ```
> 204:
> 205:     /// `#[cfg(test)]`, so the envelope's verify path cannot rot unnoticed.
> 206:     #[allow(dead_code)]
> 207:     pub fn verify(&mut self, bytes: &[u8], now: u64) -> Result<String, TokenError> {
> ```
>
> The real gate is **`#[cfg(test)]` at line 255**. `fn check_envelope` (`token.rs:231`)
> and its `HmacSha256::new_from_slice(...).expect(...)` at `:242` are private
> methods compiled into the library. **The production count is 9 (+1 integration
> target), not 8.** What survives of the original claim is weaker and still worth
> stating: `check_envelope` has exactly one caller, `verify` (`token.rs:208`),
> which is `#[allow(dead_code)]` and documented at `token.rs:169-171` as having
> *"No in-repo production caller by design"* — so `:242` is **compiled but dead**
> in the binary. That lowers its exploitability; it does not make it test code.

#### AC3.1–AC3.9 — triage of all 9 production occurrences

Common blast-radius fact used by several rows: the workspace release profile
(`Cargo.toml:8-11`) sets `lto = true, codegen-units = 1` and **does not** set
`panic = "abort"`, so the profile default `panic = "unwind"` applies. A panic in a
tonic handler therefore unwinds and kills that request's task, not the process.
Also: `service.rs:75` uses `tokio::sync::Mutex`, which has **no poisoning**, so
no panic can poison a lock this crate holds.

| # | Site | Reachable from untrusted input? | Request / task path? | Blast radius | Verdict + concrete remediation |
| --- | --- | --- | --- | --- | --- |
| 1 | `token.rs:134` — `.expect("HMAC accepts any key length")` in `fn tag` | **No.** `self.key` is `Zeroizing<[u8; 32]>`, a fixed-size array; the key length is a compile-time 32 and cannot vary. | **Yes** — `tag` is called from `issue` (`token.rs:157`), reached per `finish_login` RPC (`service.rs:343-350`). | Unreachable in practice. `Hmac::new_from_slice` returns `Err` only for an empty key (`hmac` 0.12.1 rejects `key.len() == 0`); a 32-byte key cannot trigger it. | **ACCEPT with rationale, not bare "acceptable".** The `expect` is over a *type-level* invariant, not a runtime value — the failure branch is unreachable by construction. The residual risk is that a future refactor to `Vec<u8>`/`SecretString` silently converts an infallible `expect` into a live panic path. Remediation: replace with `HmacSha256::new_from_slice(...).unwrap_or_else(\|_\| unreachable!())` is **worse**; the right change is a `debug_assert!(self.key.iter().any(\|b\| *b != 0))`-style compile-time guard plus a comment pinning the type-level dependency, or `new_from_slice` on a `&[u8; 32]`-typed slice so the length is part of the signature. **Follow-up, P8.** |
| 2 | `token.rs:242` — same `expect` in `fn check_envelope` | **No**, same type-level reason. | Compiled into the library; only reachable through `verify`, which has **no production caller** (`token.rs:169-171`). | Dead code in the binary. Cannot be reached at runtime by any in-repo path. | **ACCEPT with rationale:** dead code, and the invariant is type-level. Grouped with row 1 — one follow-up covers both. |
| 3 | `service.rs:113` — `panic!` in `AuthService::new()` (AC3.3) | **No** — the panic fires only when `CSPRNG_SIGNAL_OPAQUE_SETUP_FILE` is set and the file is unreadable/corrupt/missing-parent. That is an operator-controlled boot-time input, not a request. | **No** — boot, before any listener is serving. | Whole-process abort at boot. That is the *intent*. | **ACCEPT, citing TKT-162 rather than re-litigating.** The rationale recorded at `service.rs:102-109` is sound and this audit does not contradict it: booting fresh-ephemeral after a set-but-broken setup file would silently invalidate every Core-held record while reporting healthy — the TKT-161 failure mode. Fail-closed beats available. **One caveat, not a contradiction:** the panic message interpolates `{e}` (`SetupLoadError`), which is safe today because both variants are static literals (`opaque.rs:192-199`) and a test pins them (`opaque.rs:1093-1100`) — but that safety rests on a test, not on a type. `SetupLoadError` carrying only unit variants would make it structural. **Follow-up, P8.** |
| 4 | `bin/main.rs:28` — `.unwrap()` on `EnvFilter::try_new("debug")` | **No.** The only input is the string literal `"debug"` at `main.rs:27`. `RUST_LOG` reaches `try_from_default_env()` on the line above and, if it fails to parse, is discarded — the literal is never attacker- or operator-influenced. | Boot only, and it is the logger, so there is no path to serve traffic if it fires. | Process abort before any listener. | **ACCEPT with rationale:** infallible for the literal `"debug"` — a directive with no target is a valid global level in `tracing-subscriber`'s parser. Remediation is cosmetic and cheap: `EnvFilter::new("debug")` (infallible, no `Result`) or `.expect("static `debug` directive is valid")`. **Follow-up, P8.** |
| 5 | `bin/main.rs:44` — `.unwrap()` on `CryptoProvider::install_default(ring)` | **No.** Fails only if a process default provider is **already installed** — i.e. if any code path, including a transitive dependency, installs one before line 44. | Boot only, immediately before `cli::main::<App>()`. | Process abort at boot with a `CryptoProviderAlreadyInstalled` message. **This is the one production `unwrap` in the crate whose failure is genuinely reachable by a code change rather than by an input** — and the tree already carries two TLS providers (ring here, aws-lc-rs via `openbao`'s reqwest 0.13 — the TKT-133 ACCEPTED footprint, `Cargo.toml:41-45`), so the precondition is one refactor away from being violated. | **REMEDIATE.** Concrete fix: `let _ = CryptoProvider::install_default(...);` with a comment recording that a pre-installed provider is an acceptable outcome (rustls then uses whichever won), or match on the error and only panic when the installed provider is *not* ring. This converts a boot-abort into a documented no-op. **Follow-up, P6** — highest-priority row in this table, because it is the only production panic whose trigger is inside this repo's control. |
| 6 | `initialize_grpc_server.rs:60` — `.expect("Failed to build reflection service")` | **No.** The input is `include_bytes!(concat!(env!("OUT_DIR"), "/descriptor.bin"))` — a **compile-time** constant produced by `build.rs:21-32` from three repo-owned `.proto` files. It cannot vary at runtime. | Inside the `tokio::spawn` at `:41`, before `serve_with_shutdown`. | The spawned task unwinds and dies. `after_routes` has **already** returned `Ok(router)` at `:76`, so Loco keeps serving HTTP. `:45-53` has **already** marked all three services `set_serving`. Result: the pod boots, `/healthz` and `/readyz` return `200 ok` (`health.rs:21-28`), and **no gRPC listener ever exists**. Since `service.rs:5-6` states the auth surface is *"RPC-only surface — no HTTP handlers exist or may be added here"*, the entire auth API is unreachable while the pod reports healthy. | **REMEDIATE — this is a fail-OPEN readiness signal.** Because the descriptor is a build-time constant, the failure is deterministic per-build, so the correct handling is a **build-time** failure, not a runtime `expect`: move descriptor validation into `build.rs` (or a `build.rs` post-check) so a bad descriptor fails `cargo build` and never ships. Interim runtime fix: return the error out of `after_routes` instead of panicking, so Loco refuses to boot. **Follow-up, P5.** |
| 7 | `initialize_grpc_server.rs:74` — `.unwrap()` on `serve_with_shutdown(..).await` (AC3.2) | **Conditionally — see below.** | The spawned task at `:41`. The `JoinHandle` is **discarded** (`tokio::spawn(...)` at `:41` is a statement, its result never bound), so nothing observes the task's death. | See AC3.2. | **REMEDIATE.** See AC3.2. **Follow-up, P5.** |
| 8 | `health.rs:40` — `.expect("bytes read")` in `pub async fn response_body_to_string` | **No.** See AC3.1. | **No production caller exists.** | Unreachable. | **REMEDIATE (hygiene).** Move `response_body_to_string` below the `#[cfg(test)]` gate at `health.rs:44`, or mark it `#[cfg(test)]`. It is a test helper with a production-visible signature; that is an API-surface leak, not a live vulnerability. **Follow-up, P7.** |
| 9 | `health.rs:41` — `std::str::from_utf8(&bytes).expect("utf-8").to_string()` | **No.** Same. | **No production caller exists.** | Unreachable. | Same as row 8. |

#### AC3.1 — `health.rs:40-41` reachability, probe quoted

```
$ rg -n 'response_body_to_string' apps/signal
apps/signal/src/controllers/health.rs:37:pub async fn response_body_to_string(response: axum::http::Response<axum::body::Body>) -> String {
apps/signal/src/controllers/health.rs:59:        let body_text: String = super::response_body_to_string(response).await;
apps/signal/src/controllers/health.rs:74:        let body_text: String = super::response_body_to_string(response).await;
apps/signal/src/controllers/health.rs:89:        let body: String = super::response_body_to_string(response).await;
```

**Verdict: all three callers are inside `#[cfg(test)] mod tests` (`:45-160`), at
lines 59, 74, and 89.** There is no production caller anywhere in the repository.
The function is `pub`, so it is compiled into the library and reachable by a
hypothetical downstream consumer, but the workspace's only other member is
`apps/parser` (`Cargo.toml:2`), which does not depend on `signal`
(`Cargo.lock`: `signal 0.1.0` has no reverse edge). **Not on any request path;
not attacker-reachable today.** The `expect`s are nevertheless a trap for the
next caller: `axum::body::to_bytes(.., 200)` fails on a body error and
`from_utf8` fails on any non-UTF-8 body, so a future request-path use would
panic in a handler. Remediation in row 8 addresses both.

#### AC3.2 — `initialize_grpc_server.rs:74` blast radius: clean error or mid-flight crash?

**It is neither a clean shutdown-error nor a clean mid-shutdown crash. It is a
silent, unobserved partial startup, and that is the worst of the three.**

The failure sequence, step by step:

1. `serve_with_shutdown(grpc_addr, loco_rs::boot::shutdown_signal())` returns
   `Err` on any fatal transport error — most importantly **`EADDRINUSE` on
   `bind`** (`:62`, `:72`). A port clash is an ordinary operational event
   (overlapping rolling deploy, a leftover process, a stray sidecar).
2. `.unwrap()` at `:74` **panics inside the spawned task**. The task unwinds and
   dies.
3. **The `JoinHandle` from `tokio::spawn` at `:41` is discarded.** Nothing binds
   it, nothing `await`s it, no `JoinHandle` error is ever observed. The panic is
   printed by the default panic hook to stderr and then **forgotten** — no
   `tracing` event, because the crate's subscriber is initialised in `main.rs`
   but this `println!`/`panic!` pair sits outside any structured logging.
4. `after_routes` already returned `Ok(router)` at `:76`. Loco's HTTP server is
   unaffected. `health.rs:21-28` serves `/healthz → "ok"` and `/readyz → "ok"`,
   unconditionally, with no dependency on gRPC.
5. Net effect: **the pod is Ready, `/healthz` is 200, `/readyz` is 200, and the
   entire OPAQUE auth API is absent.** Because `service.rs:5-6` records the auth
   surface as RPC-only, there is no HTTP fallback. The readiness probe is
   asserting a condition that has no relationship to the service's actual
   function.

The distinguishing point for AC3.2: this is **not** a mid-shutdown crash. The
shutdown signal future (`loco_rs::boot::shutdown_signal()`, `:72`) is created
*inside* the task, so a bind failure occurs before any signal handler is armed —
the process is left in a state where it believes it is serving gRPC and will
never be told otherwise. A clean shutdown-error would at minimum have propagated
to `after_routes`, which returns `Result<AxumRouter>` and *could* refuse the
boot.

Whether `accept()`-level errors (as opposed to `bind`) can also surface as `Err`
— for example `EMFILE`/`ENFILE` under connection exhaustion, which would make
this remotely triggerable — is **tagged `verify`**. I did not read tonic 0.14.6's
accept loop to settle whether it retries per-connection accept errors or
propagates them, and I will not assert a remote-DoS path I have not traced. The
`bind`-failure path above needs no such assumption and is sufficient on its own.

**Remediation:** bind the listener *before* spawning (`:62` → `TcpListener::bind`
in `after_routes`, propagating the error so Loco fails the boot), and replace the
`:74` `unwrap` with a `tracing::error!` plus an explicit process-exit or
readiness-flip. Additionally, make `/readyz` reflect gRPC state rather than
returning a constant.

#### AC3.3 — `service.rs:113` triaged against TKT-162

Handled in table row 3 above. **Accepted, citing TKT-162's documented
fail-closed-boot rationale** (`service.rs:102-109`) plus the two corroborating
comments at `opaque.rs:31-42` and `opaque.rs:342-349`, which implement the same
policy (`from_env_or_fresh` returns `Err` rather than silently minting fresh).
This audit records **no contradicting finding** against it. The only
sub-strengthening is the `{e}` interpolation caveat in row 3, which is a
hardening note, not a contradiction.

#### AC3.10 — FINDING NOT IN THE ENUMERATED LIST: an implicit panic dependency on the OS RNG

The 9 enumerated sites are not the whole production panic surface.
`rand_core 0.6.4`'s `OsRng` implements the **panicking** `fill_bytes`, in the
vendored source at
`~/.cargo/registry/src/index.crates.io-1949cf8c6b5b557f/rand_core-0.6.4/src/os.rs:61-65`:

```rust
fn fill_bytes(&mut self, dest: &mut [u8]) {
    if let Err(e) = self.try_fill_bytes(dest) {
        panic!("Error: {}", e);
    }
}
```

and `RngCore::fill_bytes`'s contract at `rand_core-0.6.4/src/lib.rs:157-165`
says it *"may panic if this is impossible … this method should not be used
directly … which can fail"*. Production call sites in this crate:

| Site | Reached by | Request path? |
| --- | --- | --- |
| `opaque.rs:226` — `ServerSetup::<SignalSuite>::new(&mut OsRng)` | `VerifierStore::new()` ← `service.rs:129` `try_new()` ← `service.rs:111` `new()` | **Boot only** |
| `opaque.rs:480` — `&mut OsRng` passed to `ServerLogin::start` | `service.rs:290` / `:299` (`start_login`) | **Yes, per request** |
| `opaque.rs:489` — `OsRng.fill_bytes(&mut id)` (attempt id) | `service.rs:290` / `:299` | **Yes, per request** |
| `token.rs:146` — `fill_bytes(&mut OsRng, &mut jti)` | `service.rs:349` `.issue(...)` (`finish_login`) | **Yes, per request** |
| `token.rs:94` — `AssertionIssuer::generate()` | **no production caller** (`rg 'generate()'` finds only `token.rs` tests at `:261, 270, 317`; `service.rs:154` explicitly says *"never random per-boot (`generate()`)"*) | No |

Worse, the RNG is used *inside* `opaque-ke` too: `blind()` calls
`rng.fill_bytes` (`opaque-ke-4.0.1/src/opaque.rs:1150`) and the masking nonce is
filled at `:666` — both on the same per-request `start_login` path.

**Assessment:** on Linux a `getrandom(2)` failure at steady-state is
practically unreachable (it fails `EAGAIN` only before the kernel entropy pool
initialises, and `ENOSYS` on kernels older than 3.17, where `getrandom 0.2`
falls back to `/dev/urandom`). So this is **not** a live remote DoS. But it is a
**real, unenumerated panic dependency**: three of the five sites are on the gRPC
request path, and the failure mode (panic in a handler task, `panic = "unwind"`
so no process abort) is exactly the class AC3 exists to price. Because
`opaque-ke`'s API takes `R: RngCore + CryptoRng` and uses the panicking method
internally, this cannot be fixed by changing the call sites alone.

**Remediation:** wrap `OsRng` in a crate-local `CryptoRng` adapter that
implements `try_fill_bytes` and maps failure to `AuthError::Failed` /
`TokenError::Invalid`, overriding `fill_bytes` to fall back to
`try_fill_bytes` and log. That converts an implicit panic into the module's
existing fail-closed denial. **Follow-up, P6.**

#### AC3.11 — FINDING: the unit suite is RED, and the cause is in the working tree

`cargo test` was executed. **Result: 48 passed, 2 failed** (lib target), and
**3 passed** (`tests/openbao_readonly_scope.rs`). The suite has therefore never
been green under any runner, which is direct evidence for the enforcement-gap
finding rather than a blocked AC.

The two failures are **deterministic**, not a parallelism artifact — identical
under the default harness, under `--test-threads=1`, and in isolation:

```
thread 'auth::service::tests::registration_login_round_trip_through_rpc_issues_assertion'
  panicked at apps/signal/src/auth/service.rs:445:18:
  finish_login succeeds: Status { code: Unauthenticated, message: "Authentication failed" }
thread 'auth::service::tests::replayed_finish_rejected_generically'
  panicked at apps/signal/src/auth/service.rs:574:14:
  first finish succeeds: Status { code: Unauthenticated, message: "Authentication failed" }
```

**Root cause, traced to the uncommitted diff.** `git diff` on `service.rs` shows
`for_tests()` changed from

```rust
-            issuer: Arc::new(Mutex::new(Some(AssertionIssuer::generate()))),
+            issuer: Arc::new(Mutex::new(crate::token::AssertionIssuer::from_signal_assertion())),
```

and `AssertionIssuer::from_signal_assertion()` (`token.rs:180-203`, itself added
by the same uncommitted diff to `token.rs`) **always returns `None`**:

```rust
let Ok(Some(_client)) = OpenBaoReadClient::from_env_with_token() else {
    return None;
};
// ... comment ...
None
```

It constructs a client, discards it as `_client`, and returns `None` on every
path. With no OpenBao token in the test environment, `for_tests()` therefore
yields `issuer: None` **and** `openbao: None`, so `ensure_issuer()`
(`service.rs:182-204`) hits its `let Some(client) = self.openbao.as_ref() else
{ warn!(...); return Err(denied()) }` arm at `:186-189` and denies every
`finish_login`. The two tests that assume a working default issuer fail; the two
that install their own issuer (`service.rs:753`) or expect denial
(`service.rs:702-703`) pass — which is exactly the observed pattern.

**Security relevance, stated precisely and without overreach.** This is *not* a
production auth bypass, and I will not call it one. In **production**,
`try_new()` (`service.rs:132-134`) also starts the issuer at `None`, but
`self.openbao` is `Some(client)` when `OPENBAO_TOKEN` is configured, so
`ensure_issuer()` performs the real Transit export (`:190`) and stores it (`:196`).
That is the documented TKT-138 fetch-once-then-hold design and it still works.
The findings are narrower and real:

1. **A dead stub wearing a production constructor's name.** `from_signal_assertion()`
   is `pub`, is called from `try_new()` in the production path, and can only ever
   return `None`. Its doc comment (`token.rs:170-179`) claims it *"attempts the
   live read synchronously; fail-closed to `None` when the key is unavailable"* —
   implying availability-conditioned behaviour that does not exist. A future
   reader could reasonably conclude the issuer is wired at construction.
2. **Test-isolation regression.** `for_tests()` was env-free and deterministic;
   the diff makes it read four environment variables and depend on the
   developer's shell. This is what falsifies the `records.rs:131` SAFETY comment
   (AC1.3, ground 2).
3. **The verification path is now unexercised by default.** `token.rs:205`'s
   stated purpose for keeping `verify` alive is *"so the envelope's verify path
   cannot rot unnoticed"* — and with 2 tests red, that intent is not being met.

**Remediation:** `for_tests()` must be env-free again — construct the issuer from
a fixed test key (e.g. `AssertionIssuer::from_key_str(KNOWN_KEY_HEX)`) rather than
from the environment; and either implement or delete-`pub` `from_signal_assertion()`.
**Follow-up, P4** — this is the only finding in this section that makes a
previously-passing test fail, and it is a prerequisite for any future runner
being useful.

---

### AC4 — property (c): secret hygiene

One row per secret-bearing type. **Four properties each: zeroize coverage, no
secret in `Debug`/`Display`, no secret in error strings/logs, no secret in
`Clone`.** Types WITHOUT zeroize coverage say so explicitly.

| # | Type / value (`file:line`) | What it holds | Zeroize coverage | `Debug` / `Display` | Error strings / logs | `Clone` | Verdict |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | `AssertionIssuer` (`token.rs:85-88`) | HMAC-SHA256 assertion key, `Zeroizing<[u8; 32]>` | ✅ **YES, and well done** — the key field is `Zeroizing<[u8; 32]>` (`token.rs:86`); `generate()` (`token.rs:93`) and `from_key_str()` (`token.rs:126`) both construct through `Zeroizing::new` | ✅ **No `Debug` impl at all** — the type does not derive or implement one, so `{:?}` will not compile on it | ✅ `TokenError::Invalid` (`token.rs:44-46`) is a **unit variant**; `Display` (`token.rs:49-54`) is the static `"Assertion invalid"`. `service.rs:51-53` maps every `TokenError` through it | ✅ **No `Clone`** — not derived, not implemented. Duplicating the key is impossible | **PASS on all four.** Best secret hygiene in the crate, and it is deliberate. |
| 2 | The **exported key in transit** — `issuer_from_export(exported: Result<String, openbao::Error>)` (`service.rs:60-62`), `AssertionIssuer::from_key_str(raw: &str)` (`token.rs:105`), `export_hmac_key() -> Result<String, _>` (`openbao.rs:315`) | The 32-byte Transit key as a **plain `String`** | ❌ **NO — explicitly not covered.** `openbao.rs:336` returns `Ok(response.keys[&version].expose_secret().to_string())`; `token.rs:122-129` copies the decoded bytes into the `Zeroizing` array and lets the `String` drop **unzeroized**. The `decoded: Option<Vec<u8>>` at `token.rs:118-121` is likewise a plain `Vec<u8>`, dropped unzeroized. | n/a — no `Debug` on any of the three | ✅ `service.rs:58-59` documents *"nothing secret is formatted here"* and the function only maps to `Option`. `service.rs:192` logs `error = %e` on an `openbao::Error`; the `openbao` crate documents returned key material as *"secret-aware and redacted from `Debug`"* (`openbao-2.1.8/src/secrets/transit.rs:2316`) | n/a — no `Clone` on the `String` path | **FINDING (low-med).** The secret is protected at rest in `AssertionIssuer` but transits three non-zeroizing heap allocations. **Remediation:** return `Zeroizing<String>` / `SecretString` from `export_hmac_key`, decode into `Zeroizing<[u8; 32]>` directly, and wrap the intermediate `Vec<u8>`. **Follow-up, P7.** |
| 3 | `VerifierStore` (`opaque.rs:216-220`) | `setup: ServerSetup<SignalSuite>` — the OPRF seed and the server private key, i.e. the **long-term PAKE server identity** | ⚠️ **PARTIAL — inherited, not owned.** `opaque-ke 4.0.1` derives `ZeroizeOnDrop` on both `PrivateKey<G>` (`keypair.rs:94`) and `OprfSeed<H>` (`keypair.rs:236`), so the material is zeroized when `ServerSetup` drops. **`VerifierStore` itself adds no `Zeroize`/`Drop` impl and does not zeroize `records: HashMap<String, Vec<u8>>`** — those are OPAQUE server records, which are credential verifiers. | ✅ **No `Debug`, by design and structurally enforced.** `opaque.rs:212-215` states it, and `opaque.rs:529-533` records *why* it cannot be derived: a derived `Debug` could print OPRF seed material, so the code uses `.ok().expect(..)` with `#[allow(clippy::ok_expect)]` instead of `Result::expect`. This is the strongest secret-hygiene decision in the crate — a lint was bent rather than the invariant. | ✅ `SetupLoadError` (`opaque.rs:183-190`) has **two unit variants**; `Display` (`:192-199`) is two static literals. `AuthError::Failed` (`opaque.rs:125-136`) likewise. Log lines at `opaque.rs:325-338`, `:356-359`, `:375-388` carry `mode`, `path`, and the error **kind** only — never bytes. **Pinned by test** at `opaque.rs:1086-1123`, including a 16-hex-char window scan over live setup material. | ✅ **No `Clone`.** (Note `opaque-ke`'s `ServerSetup` *does* derive `Clone`, so the crate's no-`Clone` stance is enforced only by not deriving it on `VerifierStore` — a future `#[derive(Clone)]` would silently clone the seed.) | **PASS on 3 of 4; the zeroize row is a partial.** Recommend an explicit `Drop` for `VerifierStore` zeroizing `records`. **Follow-up, P8.** |
| 4 | `VerifierStore::export_setup() -> Vec<u8>` (`opaque.rs:236-238`) | The serialized server setup, in full | ❌ **NO.** A plain `Vec<u8>`. `mint_once_to_file` passes `&store.export_setup()` (`opaque.rs:324`) — a temporary that is dropped unzeroized — and `examples/mint_opaque_setup.rs:31` writes it straight out. The doc at `opaque.rs:234-235` says *"The return value is secret: write it to the file and drop it — never log, trace, or error-format it"* — correct instruction, unenforced type. | n/a | ✅ The doc forbids it and no call site formats it. `mint_opaque_setup.rs:43-45` prints the **path only**, and `:13` states *"The program prints the path only — never the bytes"*. | n/a | **FINDING (low).** Remediation: return `Zeroizing<Vec<u8>>` so the type carries the discipline the doc states in prose. **Follow-up, P8.** |
| 5 | `OpenBaoReadClient` (`openbao.rs:134-136`) | An authenticated `openbao::Client<Authenticated>`, which internally holds the Vault/OpenBao token | ❌ **NO crate-level coverage.** The crate adds none; it relies entirely on the dependency. The token is passed as `SecretString::from(token)` (`openbao.rs:238`) — the first `use` in the file is `openbao::{ExposeSecret as _, SecretString}` (`openbao.rs:76`), so the dependency's secret wrapper is used correctly. | ✅ **Hand-written and deliberately narrow** (`openbao.rs:139-145`): `f.debug_struct("OpenBaoReadClient").field("addr", &self.client.base_url().as_str()).finish()` — address only, never token. The module doc at `openbao.rs:69-73` states this contract. `openbao.rs:444` and `:509` assert it in tests. | ✅ `OpenBaoConfigError` (`openbao.rs:97-113`) is secret-free **by construction** — variants carry paths and static messages. `Display` (`:115-127`) formats only those. **Pinned by two negative tests**: `openbao.rs:481` (`assert!(!format!("{err}").contains("test-token"))`) and `:522-534` (same, over both `Debug` and `Display`). | ✅ **No `Clone`** — deliberately; `OpenBaoReadClient` is not `Clone` and `OpaqueAuthService` holds it by value (`service.rs:87`). | **PASS on 3 of 4.** This module's secret discipline is the most carefully argued in the crate (module doc `:69-73`, explicit `use ExposeSecret as _`, `SecretString` at `:290`, two negative tests). Zeroize is delegated and unverifiable from this crate. |
| 6 | `OpenBaoConfigError` (`openbao.rs:97-113`) | File paths and static messages — explicitly not secrets | n/a (not secret-bearing) | ✅ Derives `Debug`; the payloads are `String` paths. **Justified:** a path is not a secret (`opaque.rs:181`: *"paths are not secret; bytes are"*) | ✅ See row 5 — two negative tests pin it | ✅ `#[derive(Debug)]` only; no `Clone` | **PASS.** Note `OpenBaoConfigError` deliberately does **not** derive `Clone` while `AuthError`/`SetupLoadError`/`TokenError` (`opaque.rs:125, 183`; `token.rs:44`) do — those are unit enums where `Clone` is harmless. |
| 7 | `CoreRecordClient` (`records.rs:39-42`) | `endpoint: String` — a mesh-internal Core gRPC address | ❌ **NO.** Plain `String`. | ⚠️ **`#[derive(Debug, Clone)]` at `records.rs:39` prints the endpoint.** Not a credential, but it is internal service topology, and the derive is unexamined rather than chosen. | ✅ The endpoint is never logged; `records.rs:33-35` collapses every failure to the static `Status::unavailable("Authentication failed")`, and `:161, :167, :181, :191` assert that exact message in tests. Good no-oracle discipline. | ⚠️ **`Clone` is derived** (`records.rs:39`). Benign — the value is a non-secret address — but it is the only `Clone` in the crate on a type that carries deployment configuration. | **ACCEPT with rationale:** an endpoint is not a secret under this crate's threat model, and the no-oracle collapse at `:33-35` is the property that matters. If internal topology is treated as sensitive, replace the derive with a hand-written `Debug` printing only a presence flag. **Follow-up, P9 (optional).** |
| 8 | The OPAQUE **session key** — `opaque.rs:512` `Ok(result.session_key.to_vec())`, consumed at `service.rs:332` `let _session_key = …` | The PAKE's authenticated session key | ❌ **NO.** `opaque_ke::...SessionKey::to_vec()` → plain `Vec<u8>`, never `Zeroizing`. | n/a | ✅ Never logged | n/a | **FINDING (design, not a leak).** The session key is **computed, returned, bound to `_`, and immediately dropped** — `service.rs:332` is `let _session_key = self.store.lock().await.login_finish(...)`. It is a dead secret: the PAKE's authenticated key output contributes **nothing** to what the client actually receives. All session security rests on the separate HMAC assertion from `token.rs`. That may be deliberate (ADR-017 bytes-envelope direction, `token.rs:10-11`), but it means the OPAQUE exchange authenticates the credential and then the result is discarded — worth an explicit design decision rather than an underscore. **Follow-up, P7 — flag to `architect`.** |
| 9 | `AssertionBody` (`token.rs:59-68`) | `sub`, `iss`, `aud`, `iat`, `exp`, `jti` — an identity, not a credential | n/a — not secret material | ✅ **No `Debug` derive** (only `Serialize, Deserialize` at `token.rs:59`) | ✅ Serialized into the envelope and never logged. `service.rs:351` logs `sub = %sub` — the `sub` is logged on both `start_login` (`:306`) and `finish_login` (`:351`). **This is PII in logs, not a secret leak**: `sub` is a stable opaque identifier the server legitimately knows. Recording it so the choice is deliberate. | n/a | **ACCEPT with rationale**, flagged because a stable opaque identifier in plaintext logs is a re-identification surface if `sub` is later joined to a directory. **Follow-up, P8 — `product`/`backend-lead` decision on log redaction policy.** |

**AC4 summary:** 4 types with no zeroize coverage at all (`issuer_from_export`'s
`String` chain, `export_setup`'s `Vec<u8>`, `OpenBaoReadClient`'s delegated token,
`CoreRecordClient`'s endpoint), 1 partial (`VerifierStore`), 1 design finding (the
discarded session key). No secret in any `Debug`, `Display`, error string, or log
line was found, and four of those claims are pinned by negative tests in-tree —
that half of AC4 is genuinely solid.

---

### AC5 — property (d): crypto correctness, against the **pinned** versions

> **Pinned-version correction, load-bearing for this whole AC.**
> `Cargo.toml:69` declares `opaque-ke = { version = "4.0.0", … }`. That is a
> **caret requirement `^4.0.0`, not a pin.** `Cargo.lock` resolves it to
> **`opaque-ke 4.0.1`**, and `4.0.1` is what is vendored and what compiles.
> Decision log row 10's framing ("resolving to the pinned 4.0.0") was itself
> slightly wrong: 4.0.0 is the declared *floor*. **Every citation below is to
> 4.0.1.** The same applies to `rustls = "0.23.38"` → **0.23.44** and
> `tonic = "0.14"` → **0.14.6**. Only `openbao = "=2.1.8"` (`Cargo.toml:45`) is a
> true exact pin. Full resolved set from `Cargo.lock`: `argon2 0.5.3`,
> `rand 0.8.8`, `rand_core 0.6.4`, `getrandom 0.2.17`, `sha2 0.10.9`,
> `hmac 0.12.1`, `digest 0.10.7`, `subtle 2.6.1`, `zeroize 1.9.0`,
> `curve25519-dalek 4.1.3`, `ring 0.17.14`, `aws-lc-rs 1.18.1`, `tonic 0.14.6`,
> `hyper 1.11.1`, `hyper-util 0.1.20`.

#### AC5.1 — RNG source: **PROVEN**, it is the OS CSPRNG

The crate uses `rand 0.8.8` (`Cargo.toml:71`). `Cargo.lock` gives the edge
`signal → rand 0.8.8 → rand_core 0.6.4 → getrandom 0.2.17`, and the vendored
`rand_core-0.6.4/src/os.rs:12` imports `getrandom::getrandom` directly, with
`:67-70` implementing `try_fill_bytes` as a bare `getrandom(dest)?`.
<https://docs.rs/rand_core/0.6.4/rand_core/struct.OsRng.html> ·
<https://docs.rs/getrandom/0.2.17/getrandom/>

**Verdict: PROVEN — the OS CSPRNG, not a userspace PRNG.** There is no
`thread_rng`, no `ChaCha`, and no seeded PRNG anywhere in the crate
(`rg 'thread_rng|SmallRng|ChaCha'` → zero matches).

It is also used **where cryptographic randomness is required**: `opaque.rs:226`
(server setup), `:480` and `:489` (OPAQUE login + attempt id), `token.rs:94`
(assertion key) and `:146` (`jti`). Every one of those is key or nonce material.
Correct.

The **negative** half of this finding is AC3.10: `fill_bytes` is the *panicking*
method. Correct source, wrong error handling.

#### AC5.2 — OPAQUE constant-time dummy-record path: **PROVEN**

This is the crate's single most important crypto claim (`opaque.rs:23-25`,
`:445-447`, `:462-463`) — that an unknown `sub` costs the same as a known one so
account existence does not leak.

Verified in the vendored `opaque-ke 4.0.1` source, `src/opaque.rs:655-660`:

```rust
let record = CtOption::new(
    ServerRegistration::dummy(rng, server_setup),
    Choice::from(password_file.is_none() as u8),
)
.into_option()
.unwrap_or_else(|| password_file.unwrap());
```

`CtOption`/`Choice` are `subtle 2.6.1`. Two properties follow: the dummy record
is **constructed unconditionally** (its cost is always paid), and the select is
constant-time. The expensive work that follows is likewise unconditional:
`mask_response(...)` at `:674` and `server.blind_evaluate(...)` at `:686` both
run regardless of the branch. `opaque.rs:479-487` passes `record: Option<…>`
straight into `ServerLogin::start`, which is this exact function.
<https://docs.rs/opaque-ke/4.0.1/opaque_ke/struct.ServerLogin.html>

**Verdict: PROVEN for the `ServerLogin::start` code path.** Two qualifications:

- The claim is **library-level, not measured.** `opaque.rs:544-560` has an
  `error_timing_discipline` test, but a timing test on a shared CI runner is weak
  evidence and cannot detect a *sub-microsecond* branch difference. The
  structural argument above is the real proof; the test is corroboration.
- The `CtOption` select covers *record selection*. It does not by itself prove
  that `enroll_start`'s duplicate check (`opaque.rs:415-417`,
  `self.records.contains_key(sub)`) and `login_start`'s `records.get(sub)`
  (`:454`) are timing-neutral. `login_start` clones the record and hands
  `None` to the same dummy path, so the *login* claim holds. **`enroll_start`
  returns early on a duplicate `sub` — a genuine, if low-value, enrollment
  enumeration oracle.** It is masked at the message level (`AuthError::Failed`
  for both duplicate and malformed, `:405`/`:416`) but not at the timing level.
  Low severity — enrollment is not a high-value target and the response is
  identical — but it is a real asymmetry the audit should name rather than let
  the blanket "constant-time dummy path" claim cover. **Follow-up, P8.**

#### AC5.3 — KDF parameters: **PROVEN**, explicit, and correctly *client-side only*

The three parameters are named constants, all three `#[cfg(test)]`:
`CLIENT_KSF_M_COST_KIB = 65536` (`opaque.rs:68`), `CLIENT_KSF_T_COST = 3`
(`:72`), `CLIENT_KSF_P_COST = 4` (`:76`), and `client_ksf_memory_constrained()`
(`:95-104`) sets **all three explicitly** on a `ParamsBuilder` before
`build()`. So the `argon2` crate defaults never apply on any path this crate
constructs. For reference, those defaults are materially weaker —
`argon2 0.5.3` `src/params.rs:42, 52, 61`: `DEFAULT_M_COST = 19 * 1024` (19456
KiB), `DEFAULT_T_COST = 2`, `DEFAULT_P_COST = 1`.
<https://docs.rs/argon2/0.5.3/argon2/struct.ParamsBuilder.html>

**The more important answer to AC5's question is that the server has no KDF
parameters at all, by design.** `SignalSuite::Ksf` (`opaque.rs:118`) is
`opaque_ke::argon2::Argon2<'static>` — a *type name* carried for wire
compatibility with the Serenity WASM client. `opaque-ke` evaluates the KSF only
in `get_password_derived_key`, called from `ClientRegistration::finish` and
`ClientLogin::finish` (verified in the vendored source) — **both client-side**.
No server code path in this crate constructs an `Argon2` value. Verified by
exhausting every `argon2`/`Argon2`/`Params` reference in the crate: the only
production reference is the type alias at `opaque.rs:87`, via
`opaque_ke::argon2` (the re-export), **not** the direct `argon2` dependency.

Two notes for the AC6 lane, not asserted as findings here: (a) the direct
`argon2 = "0.5"` dependency (`Cargo.toml:70`) is used **only** in `#[cfg(test)]`
code (`opaque.rs:54`), so it is a test dependency declared as a runtime one —
a dependency-surface observation; (b) `opaque.rs:544`/`:369` contain prose
asserting the mirrored parameters match `@serenity-kit/opaque` 1.1.0, which is a
**JavaScript package I cannot resolve from this repository** — tagged `verify`,
not asserted.

#### AC5.4 — Nonce / IV handling: **PROVEN**, no reuse surface

OPAQUE's nonces are `NonceLen = U32` — 32 bytes
(`opaque-ke-4.0.1/src/envelope.rs:34`, re-exported at
`key_exchange/shared.rs:36`), generated by `generate_nonce(rng)` from the
`CryptoRng` (`key_exchange/tripledh.rs:173`, `key_exchange/shared.rs:135`) and
zeroized on drop (`messages.rs:140` wraps `masking_nonce` in `Zeroizing`;
`opaque.rs:709` does the same; `tripledh.rs:397` explicitly calls
`server_nonce.zeroize()`).

**There is no block cipher and therefore no IV.** `mask_response`
(`opaque-ke-4.0.1/src/opaque.rs:1085-1106`) is HKDF-Expand followed by a XOR pad —
a one-time-pad construction, not a mode of operation:

```rust
Hkdf::<OprfHash<CS>>::from_prk(masking_key)?
    .expand_multi_info(&[masking_nonce, STR_CREDENTIAL_RESPONSE_PAD], &mut xor_pad)?;
for (x1, x2) in xor_pad.iter_mut().zip(...) { *x1 ^= *x2 }
```

So the "nonce" is HKDF expansion salt, freshly random per response. **No IV or
nonce in this crate is ever reused, derived from a counter, or derived from
anything but `OsRng`. PROVEN.**

The Transit path (`openbao.rs:282-299`) sends `key_version: None`
(`openbao.rs:292`), which the `openbao` crate forwards verbatim
(`openbao-2.1.8/src/secrets/transit.rs:1357`, `:2610`) — Transit HMAC has no
nonce or IV at all, being a PRF, so this is not an IV question. It *is* a
rotation question: `None` means "latest version", so HMAC computation silently
follows key rotation. For a deterministic HMAC used as an index/blinder that is
normally correct; if it is ever used where old and new versions must agree, it
would break. `export_hmac_key` (`openbao.rs:315-341`) is consistent: version
`None` plus max-numeric selection (`:329-334`), and `openbao` validates the
version argument (`transit.rs:2325-2329` rejects version 0).
<https://docs.rs/openbao/2.1.8/openbao/>

#### AC5.5 — Local assertion tag comparison: **PROVEN** constant-time

`token.rs:244` `mac.verify_slice(tag)` resolves through `hmac 0.12.1` to
`digest 0.10.7`'s blanket `Mac` impl, `src/mac.rs:168-179`:

```rust
fn verify_slice(self, tag: &[u8]) -> Result<(), MacError> {
    let n = tag.len();
    if n != Self::OutputSize::USIZE { return Err(MacError); }
    let choice = self.finalize_fixed().ct_eq(tag);
    …
}
```

`ct_eq` is `subtle 2.6.1`. **PROVEN constant-time tag comparison**; the only
early return is on a length mismatch, which leaks length (already fixed by
`check_envelope`'s exact-length check at `token.rs:236`) and never content.
<https://docs.rs/digest/0.10.7/digest/mac/trait.Mac.html> ·
<https://docs.rs/hmac/0.12.1/hmac/trait.Mac.html>

The envelope has **no AEAD** — it is `u32 BE length ‖ JSON ‖ 32-byte HMAC`
(`token.rs:10-11`, `:158-161`), so the payload travels in cleartext inside the
assertion. The payload holds `sub`, `iss`, `aud`, `iat`, `exp`, `jti` — an
identity, not a credential, and `sub` is server-known by construction. This is the
ADR-017 bytes-envelope direction, cited from the module doc rather than asserted
as a defect. **Observation, not a finding.** Uniqueness/replay rests on the
random 16-byte `jti` (`token.rs:145-146`) plus TTL pruning (`token.rs:250-252`),
which the crate bounds structurally: entries live at most one TTL
(`token.rs:248-249`).

#### AC5.6 — Suite, and what is tagged `verify`

`SignalSuite` (`opaque.rs:113-119`) is `Ristretto255` OPRF + `TripleDh<Ristretto255,
Sha512>`. `opaque.rs:110-112` pins this as RFC 9807's default group and justifies
rejecting p256 on interop grounds. **PROVEN** as a configuration statement; I did
not re-litigate the suite choice, which the file explicitly marks *"pinned, do not
relitigate"*.

**Tagged `verify` — NOT asserted:**

- **`verify`** — whether `opaque-ke 4.0.1` has any published advisory. No
  advisory tool is installed and network advisory lookup is AC6's lane. The
  crate's own status and any CVE are **unverified**.
- **`verify`** — whether `@serenity-kit/opaque` 1.1.0 really defaults to
  m=2^16 KiB / t=3 / p=4. The values are asserted in comments at `opaque.rs:12-14`
  and `:90` and mirrored in test constants, but the JavaScript package is not in
  this repository and I did not fetch it. Interop breakage risk if wrong.
- **`verify`** — the `tonic 0.14.6` accept-loop behaviour underlying the
  `EMFILE` question in AC3.2. Not traced; not asserted.
- **`verify`** — whether `openbao 2.1.8`'s `SecretString` zeroizes on drop. The
  crate delegates to it and does not add coverage (AC4 row 5); the dependency's
  internals were not audited.

#### AC5 verdict

**PROVEN** on: RNG source (OS CSPRNG, used only where required), the OPAQUE
constant-time dummy-record path, KDF parameters (explicit, and correctly
client-side only), nonce/IV handling (no reuse surface, no block cipher), and
constant-time tag comparison. No nonce reuse, no weak RNG, no default KDF
parameters, and no non-constant-time secret comparison was found. The
crypto *construction* in this crate is in good shape.

**The crypto findings are about handling, not construction:** an implicit panic
dependency on the RNG (AC3.10), an enrollment timing oracle at `enroll_start`
(AC5.2), and a dead stub on the key-fetch path (AC3.11).

---

### AC7 (security half) — property (e): enforceable safety posture

**This half rules on lint posture only. AC8 (`nx:noop` → real cargo execution) and
the CI consequence belong to `backend-lead` and are not written here.**

#### Evidence gathered (measured, not assumed)

| Command | Result |
| --- | --- |
| `cargo clippy --all-targets` (in `apps/signal`) | **Exit 0, zero warnings.** Compiles lib + both bins + all test targets, so the 14 `unsafe` blocks were in scope. |
| `RUSTFLAGS="-W clippy::undocumented_unsafe_blocks -W clippy::missing_safety_doc -W unsafe-op-in-unsafe-fn" cargo clippy --all-targets` | **11 warnings**, all `unsafe block missing a safety comment`, no `missing_safety_doc`, no `unsafe_op_in_unsafe_fn`. |
| `rg -n 'unsafe fn\|unsafe impl\|unsafe trait' src/ tests/ examples/ build.rs` | **Zero matches** — the crate has no `unsafe fn` at all. |

**The clippy result is the concrete AC7 evidence.** All 11 undocumented blocks are
exactly `opaque.rs` (1133, 1144, 1153, 1165, 1183, 1227, 1240, 1251) and
`records.rs` (137, 141, 145). All 3 `openbao.rs` blocks (373, 385, 403) **do**
carry a `SAFETY:` comment and are clean. Note `opaque.rs:1125-1129` *does*
contain prose about the race — it simply fails the lint because it is a `///` doc
comment on the `#[test]`, several lines above the block, and does not open with
`SAFETY:`.

#### AC7.1 — crate-level `#![forbid(unsafe_code)]` vs `#![deny(unsafe_code)]` + targeted `#[allow]` — **ADOPT `deny`, REJECT `forbid`**

The verified fact that all 14 blocks are test-only makes this easy, and the
temptation to reach for `forbid` is exactly the trap: **`forbid` cannot be
overridden by a nested `#[allow]` at all**, by design
(`forbid` vs `deny` semantics —
<https://doc.rust-lang.org/reference/attributes/codegen.html>). So adopting
`forbid` on `src/lib.rs` would **not compile the test suite at all** — the 11
blocks in `opaque.rs`/`records.rs` would become hard errors with no in-language
escape, forcing the suite to be deleted or the whole crate split. I am naming that
consequence explicitly because it is the deciding factor.

**Verdict: ADOPT `#![deny(unsafe_code)]` at the crate root of `src/lib.rs` and
`src/bin/main.rs`, plus a crate-root
`#![allow(unsafe_code)]`-scoped-to-tests arrangement** — concretely, `#![deny]`
at the root and `#[allow(unsafe_code)]` on each of the two `mod tests` blocks
(`opaque.rs:534`, `records.rs:128`) and on `openbao.rs`'s already-commented
blocks. This gives:

- **Any new `unsafe` anywhere in production code is a compile error**, and cannot
  be silenced without a visible, reviewable `#[allow]`. That is the property
  worth having, and it is the one `forbid` would over-promise.
- **The test suite keeps compiling**, with every `unsafe` test block gated behind
  a visible allow-attribute rather than hidden in a lint table.
- **The AC1/AC2 defects stay fixable in place** — the remediation for the env-race
  finding is a shared lock, not a rewrite, and a `forbid` regime would make that
  remediation an argument with the compiler.

**REJECT `forbid`**, with reasoning: it converts a *policy* decision ("production
code must be safe Rust") into a *lexical* one ("this file contains the token
`unsafe`"), which is the wrong axis — the crate's actual risk is zero production
`unsafe` and 11 badly-commented test blocks, and `forbid` cannot express that
distinction. It would also block the follow-up that most needs to land. If the
team later wants the stronger guarantee, `forbid` belongs on a *new* crate or a
`#[path]`-split test-free module — not on this one.

**REJECT "adopt nothing".** The verified absence of `[lints]`,
`[workspace.lints]`, and any crate attribute means the "zero production unsafe"
property is currently a *fact*, not a *guarantee*, and nothing stops the next
commit from adding one.

#### AC7.2 — `#![deny(warnings)]` — **DEFER, with a concrete unblock path**

Not ADOPT and not REJECT outright. `deny(warnings)` is a poor fit for the moment:
`deny` on the whole group promotes *any* future warning — including a new
dependency's deprecation notice — to a build break, and this crate currently has
**zero clippy warnings on the default lint set**, so the marginal safety gained
today is small while the fragility introduced is large.

**DEFER** to the same follow-up ticket as AC7.1, sequenced *after* it, with this
staged path recorded so the deferral is not a shrug: (1) `deny(unsafe_code)`
first; (2) then `#![warn(missing_docs)]` and fix the ~10 sites clippy already
identified (`src/lib.rs:1,11,13,15`, `src/app.rs:22`, `src/grpc.rs:9,13`,
`build.rs:1` — measured with `-W missing_docs`); (3) only then `deny(warnings)`.
**The DEFER is on the *timing*, not on the merits.**

#### AC7.3 — `-W unsafe_op_in_unsafe_fn` — **ADOPT as `deny`, but note it is a no-op here; and the brief's premise was wrong**

**The brief stated that "`edition = "2024"` already makes unsafe ops in unsafe fn
an error by default." That is incorrect, and I verified it rather than assuming
it.** Compiled on the pinned toolchain (`rustc 1.94.0`), outside the audited tree:

```
$ rustc --edition 2024 --crate-type lib src/lib.rs
warning[E0133]: dereference of raw pointer is unsafe and requires unsafe block
 = note: `#[warn(unsafe_op_in_unsafe_fn)]` (part of `#[warn(rust_2024_compatibility)]`) on by default
 = note: for more information, see <https://doc.rust-lang.org/edition-guide/rust-2024/unsafe-op-in-unsafe-fn.html>

$ rustc --edition 2021 --crate-type lib src/lib.rs      # control: no diagnostic
```

So edition 2024 turns it on as **`warn`**, not `error` — and the 2021 control run
confirms the diagnostic comes from the edition gate, not a pre-existing default.

**Verdict: ADOPT `#![deny(unsafe_op_in_unsafe_fn)]`** — it costs one attribute and
makes the intent explicit rather than inherited — **while recording plainly that
it has nothing to fire on today**: the crate has **zero `unsafe fn`**
(`rg 'unsafe fn' → no matches`), and the `-W unsafe-op-in-unsafe-fn` clippy run
produced zero findings. It is insurance for future code, not a fix for anything
present. Note also that `-W unsafe_op_in_unsafe_fn` (underscore) is accepted on
the command line but `unsafe-op-in-unsafe-fn` (hyphen) is the canonical form;
both work.
<https://doc.rust-lang.org/edition-guide/rust-2024/unsafe-op-in-unsafe-fn.html>

#### AC7.4 — `clippy::undocumented_unsafe_blocks` — **ADOPT. This is the highest-value AC7 item.**

Evidence: turning it on today produces **11 warnings on 11 of 14 blocks**, all in
`opaque.rs` and `records.rs`. This is the one lint in this set that changes the
*next* commit rather than defending against a hypothetical, and it directly
addresses the AC1.3 finding — an `unsafe` block with no adjacent `SAFETY:`
comment is exactly how `records.rs:131`'s prose-only justification escaped
notice. Two properties make it worth the cost: it is per-block (so the allowlist
is exactly 14 lines and greppable), and it composes with AC7.1's `deny` — a
`deny(unsafe_code)` without this lint would let a future `#[allow]`d block through
with no justification at all.

**ADOPT** at `warn` in the crate root. Recommend **not** promoting it to `deny`
until the 11 existing comments are written, or the crate will not build — which
is the correct sequencing, not a reason to defer.

#### AC7.5 — `clippy::missing_safety_doc` — **ADOPT as `warn`, on measured grounds**

Evidence: the `-W clippy::missing_safety_doc` run produced **zero warnings**. The
lint fires on `pub unsafe fn` without a `# Safety` section, and the crate has no
`unsafe fn` at all — so today it is structurally satisfied. **ADOPT** anyway: it
is zero-cost, and it is the lint that would matter *if* AC7.1's `deny` regime ever
had to be relaxed for a legitimate FFI block. Same honesty caveat as AC7.3 — this
is insurance, not a current fix.

#### AC7.6 — miri — **NOT ATTEMPTED, tagged `verify`. Recorded as not attempted, never as "miri passed" or "miri not needed"**

`cargo miri` requires a nightly toolchain and a `rust-src` component; the
workspace pins `channel = "stable"` (`rust-toolchain.toml:2`) and the Prereqs
section of this ticket **explicitly forbids installing or switching toolchains to
satisfy it**. So miri was not run.

**More importantly, miri would not decide AC1.2 even if it were run.** Every one
of the 14 blocks wraps `setenv`/`unsetenv` — calls into libc. Miri cannot execute
foreign functions, so it would report the FFI as unsupported rather than
validating or refuting the race. **Miri is the wrong tool for this finding, and
recording it as coverage would be the exact "assert miri coverage to make AC7 look
complete" failure the Risks section names.** The tool that *would* decide AC1.2 is
a dynamic race detector (ThreadSanitizer, Valgrind/DRD+helgrind, or an
`LD_PRELOAD` `getenv` interposer) — **not attempted either, and tagged `verify`.**
AC1.2's per-block grades therefore stand on the static argument in AC1.2 above,
which is sufficient to reach `VIOLATED`/`UNSOUND-CANDIDATE` and insufficient to
reach `SAFE`.

#### AC7 verdict summary

| Item | Verdict | One-line reasoning |
| --- | --- | --- |
| `#![forbid(unsafe_code)]` | **REJECT** | Cannot be overridden by a nested `#[allow]`; would make the 14-block test suite fail to compile, blocking the remediation AC1 actually needs. |
| `#![deny(unsafe_code)]` + targeted `#[allow]` on justified blocks | **ADOPT** | Delivers the real property (new production `unsafe` is a compile error) while keeping the suite compiling and the fixes landable. |
| `#![deny(warnings)]` | **DEFER** | Staged behind `deny(unsafe_code)` + a `missing_docs` cleanup; `deny` on the whole group is too brittle for zero marginal gain today. |
| `-W unsafe-op-in-unsafe-fn` | **ADOPT** | Verified `warn`-by-default in edition 2024 (the "error by default" premise was wrong); explicit `deny` is one attribute and future-proofing — a no-op today, zero `unsafe fn`. |
| `clippy::undocumented_unsafe_blocks` | **ADOPT** | Highest-value item: fires on **11 of 14** blocks today and directly prevents a repeat of the `records.rs:131` prose-only SAFETY comment. |
| `clippy::missing_safety_doc` | **ADOPT** (`warn`) | Zero warnings today (no `unsafe fn`); zero cost, and it is the lint that matters if `deny` ever has to be relaxed for real FFI. |
| miri | **NOT ATTEMPTED** — `verify` | Requires a toolchain switch the ticket forbids, **and** cannot execute the libc FFI these blocks wrap. The deciding tool is a dynamic race detector, also not attempted. |

---

### Verdict summary

| Property | Verdict | Basis |
| --- | --- | --- |
| (a) Memory safety — enumeration | **PROVEN complete** | 14 blocks enumerated, mechanically reproduced, zero unenumerated |
| (a) Memory safety — per-block soundness | **VIOLATED ×11, UNSOUND-CANDIDATE ×3, SAFE ×0** | The `set_var` precondition is process-wide and no crate mechanism establishes it under `cargo test`'s default multithreaded harness |
| (a) Observability of an actual interleaving | **UNVERIFIED** | Needs a dynamic race detector; a green run is not disproof, and UB need not misbehave |
| (b) Panic safety — enumeration | **PROVEN complete** | 9 production + 1 integration-target occurrence, per-file split reproduced mechanically |
| (b) Panic safety — per-site triage | **PROVEN complete**, 3 rows need remediation, 6 accepted with rationale | Plus 2 findings outside the enumerated list (AC3.10 RNG panic, AC3.11 red suite) |
| (b) Unit-suite health | **VIOLATED** | 48/50 lib tests pass, 2 fail deterministically; 3/3 integration tests pass |
| (c) Secret hygiene — `Debug`/`Display`/errors/logs | **PROVEN clean** | No secret in any of the four surfaces; 4 claims pinned by in-tree negative tests |
| (c) Secret hygiene — zeroize coverage | **VIOLATED (partial)** | 4 types with no coverage, 1 partial; `AssertionIssuer` and `OpenBaoReadClient`'s logging are genuinely well done |
| (d) Crypto correctness | **PROVEN** on RNG source, dummy-record timing, KDF params, nonce/IV, constant-time tag compare | Every material claim cited to the **pinned** version (4.0.1, not 4.0.0); 4 items tagged `verify` |
| (e) Enforcement posture (security half) | **PROVEN absent**; ADOPT/REJECT/DEFER set per item above | Measured: `cargo clippy` clean, but 11/14 blocks undocumented under the restriction lint, and zero crate lint attributes of any kind |

**What would falsify the headline finding.** The AC1 result rests on one claim:
that `cargo test` runs these tests concurrently in one process. Falsifiers: (1)
evidence that libtest serialises by default (refuted by libtest's documented
default thread pool); (2) a runner config mandating `--test-threads=1`, which
would move the grade from VIOLATED to UNSOUND-CANDIDATE-by-configuration;
(3) a demonstration that `setenv`/`getenv` are in fact atomic on the target
platform — which the std documentation at `env.rs:377-388` and the linked Austin
Group bug 188 explicitly deny.

---

### Remediation rows raised by this audit

**Scope note:** AC9 is not in this lane's assigned subsections. The table below
covers **only** findings raised in AC1–AC5 and the security half of AC7, so the
ticket's Goal ("a prioritized remediation plan naming each follow-up lane") is met
for this lane's work. **This does not claim AC9.**

| # | Finding | Remediation | Lane | Proposed priority |
| --- | --- | --- | --- | --- |
| R1 | AC3.11 — `for_tests()` is no longer env-free; 2 unit tests fail deterministically | Restore a fixed test key via `from_key_str`; implement or un-`pub` `from_signal_assertion()` | `backend-dev` | **P4** |
| R2 | AC3.10 — implicit panic dependency on `OsRng::fill_bytes` on 3 request-path sites | Crate-local `CryptoRng` adapter mapping `try_fill_bytes` failure to the existing fail-closed denials | `backend-dev` | **P6** |
| R3 | AC3 row 5 — `CryptoProvider::install_default(..).unwrap()` aborts boot on a reachable condition | Tolerate an already-installed provider; document it | `backend-dev` | **P6** |
| R4 | AC1/AC2 — 11 `VIOLATED` blocks: no process-wide env serialization in the test binary | One crate-wide `env_lock` shared by all three modules; `Drop`-based restore (the `openbao.rs` pattern); merge `opaque.rs`'s restore into a guard | `backend-dev` | **P5** |
| R5 | AC3 row 6 / AC3.2 — `initialize_grpc_server.rs:60,74`: fail-**open** readiness on gRPC bind failure | Bind before spawn, propagate the error out of `after_routes`; replace `unwrap` with `tracing::error!`; make `/readyz` reflect gRPC state | `backend-dev` | **P5** |
| R6 | AC7 — no crate-level lint posture at all | `#![deny(unsafe_code)]` + per-module `#[allow]`; `#![deny(unsafe_op_in_unsafe_fn)]`; `warn(clippy::undocumented_unsafe_blocks, clippy::missing_safety_doc)`; write the 11 missing `SAFETY:` comments first | `backend-dev` (ruling: `architect`) | **P5** |
| R7 | AC4 row 2 — exported key transits as non-zeroizing `String`/`Vec<u8>` | `Zeroizing`/`SecretString` return types end-to-end | `backend-dev` | **P7** |
| R8 | AC3 rows 8–9 — `response_body_to_string` is a test helper with a production `pub` signature | Move below the `#[cfg(test)]` gate or `#[cfg(test)]` it | `backend-dev` | **P7** |
| R9 | AC4 row 8 — the OPAQUE session key is computed and discarded (`let _session_key`) | Explicit design decision: use it, or document why the assertion HMAC is the sole session binding | `architect` | **P7** |
| R10 | AC5.2 — `enroll_start` duplicate check is a timing oracle | Constant-time it, or record an explicit accepted-risk decision | `backend-dev` | **P8** |
| R11 | AC3 rows 1–2, AC4 row 4 — `expect` over a type-level invariant; `export_setup` returns a plain `Vec<u8>` | Pin the type-level dependency in comments; return `Zeroizing<Vec<u8>>` | `backend-dev` | **P8** |
| R12 | AC4 rows 3, 9 — `VerifierStore` does not zeroize `records`; `sub` logged in plaintext | Add `Drop` zeroizing `records`; product decision on log redaction | `backend-dev` / `product` | **P8** |
| R13 | AC4 row 7 — `CoreRecordClient` derives `Debug` (prints the endpoint) | Optional: hand-written `Debug` printing a presence flag only | `backend-dev` | **P9** |
| R14 | AC7.6 — the env race's observability is `UNVERIFIED` | Add a dynamic race detector (TSAN / helgrind / `LD_PRELOAD` `getenv` interposer) to the test lane; **not** miri | `backend-qa` | **P7** |

### AC6 / AC8 / AC7-mechanical — appended by `devops-ci` `[devops-ci]`

> **Provenance and non-collision note.** `devops-ci` owns **AC6**, **AC8**(+AC8.1), and the
> **mechanical-enforcement half of AC7**. `security` owns AC1–AC5 and the safety-posture
> *decision* in AC7. The sections above were written by `security` and are **not edited,
> reordered, or deleted here**. Where the two lanes touch the same lever, this block records the
> mechanical measurement and **defers the policy decision** to `security`/`architect`, naming the
> disagreement rather than silently overriding it. Three findings here were reached
> **independently** by both lanes and agree: the suite is red (48/2), the cause is the
> uncommitted `for_tests()` diff, and `unsafe_op_in_unsafe_fn` is `warn`-by-default in
> edition 2024 (see Decision log rows 15 and 16, and row 14).
>
> **Standing caveat carried from §0:** the working tree is dirty from other lanes. Nothing under
> `apps/signal/` was modified by this pass. The **sole exception**, disclosed because "I did not
> modify anything" must itself be auditable: `touch apps/signal/src/lib.rs` was used repeatedly to
> force clippy/check to re-lint rather than reuse a cached result, which changes that file's
> **mtime only** — no content change, and `git diff -- apps/signal/src/lib.rs` is empty. All other
> writes landed in `/tmp/opencode/` (scratch probe crate, advisory-db clone, scan script, logs).
> The only repository file this pass wrote is this ticket.

---

### AC6 — dependency advisories + licensing

#### AC6.0 Which advisory method was actually used, in the AC's escalation order

The AC's escalation order was followed literally; **no rung was skipped**.

| Rung | Command | Real output | Rung verdict |
| ---- | ------- | ----------- | ------------ |
| 1. `cargo audit` | `cargo audit --version` | `error: no such command: 'audit'` … `exit=101` | **ABSENT** (not in `~/.cargo/bin`) |
| 2. `cargo deny` | `cargo deny --version` | `error: no such command: 'deny'` … `exit=101` | **ABSENT** |
| 3. manual `cargo tree` + RustSec via web | below | below | **USED** — this is what the verdict rests on |

Connectivity was probed before falling back, because the AC's stop line hinges on it:

```
$ curl -sS -o /dev/null -w "%{http_code}\n" https://crates.io
403                    # web front-end blocked; does NOT block the registry
$ curl -sS -o /dev/null -w "%{http_code}\n" https://index.crates.io/config.json
200
$ curl -sS -o /dev/null -w "%{http_code}\n" https://github.com/rustsec/advisory-db
200
```

**Network IS reachable. The blocker is tooling, not connectivity** — no advisory binary exists,
and installing one is forbidden for this pass. Rung 3 ran against the **real RustSec database**,
not a summary of it:

```
$ git clone --depth 1 https://github.com/rustsec/advisory-db.git /tmp/opencode/advisory-db
$ git -C /tmp/opencode/advisory-db rev-parse HEAD
ef6173cbc5c50ec8166f9a5b28f07834144373ee      # 2026-10-03T10:14:03+02:00
$ find /tmp/opencode/advisory-db/crates -name 'RUSTSEC-*.md' | wc -l
1270
```

Reproducibility anchor: **advisory-db @ `ef6173cb`, 1270 advisories.** Resolved graph from
`cargo tree -p signal --prefix none --format '{p}'` → **497 unique `crate@version` pairs**. Each
advisory's `[versions] patched` / `unaffected` range was evaluated against the version actually
pinned in `Cargo.lock`. Script and raw output: `/tmp/opencode/rustsec_scan.py`,
`/tmp/opencode/{pkgs.txt,sigall.tsv}`.

**Method caveat, stated so it is not over-read:** this is a hand-rolled comparator, not
`cargo audit`. It reproduces `cargo audit`'s logic (package-name intersect × `patched` range
evaluation) but it is not the reference implementation, and it evaluates **only** the RustSec
advisory database — it does not check yanked crates, git-dependency sources, or unmaintained
crates that have no advisory. A `cargo audit` run remains the authoritative confirmation and is
**UNVERIFIED** until the tool is installed (follow-up F-4).

#### AC6 verdict: **VIOLATED** — two live unpatched advisories, one on a **direct** dependency

```
VULNERABLE                     2
INFORMATIONAL-unmaintained     5
PATCHED                      131
UNAFFECTED                     3
```

**This AC does not land UNVERIFIED.** A scan ran and found real, live, unpatched findings. The
two `VULNERABLE` hits are the story.

##### F-AC6-1 — `rustls 0.23.44` is VULNERABLE and unpatched. **PROVEN.** *(highest-severity AC6 finding)*

| | |
| --- | --- |
| Advisory | **RUSTSEC-2026-0285** / GHSA-2mjx-qc3c-rqvc — <https://github.com/rustls/rustls/security/advisories/GHSA-2mjx-qc3c-rqvc> |
| Category | `crypto-failure` |
| CVSS | `CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:L/I:N/A:N` |
| Affected | `unaffected = ["< 0.23.13"]`, `patched = [">= 0.23.45"]` → vulnerable window `>= 0.23.13, < 0.23.45` |
| Advisory date | **2026-09-14** |
| **Resolved here** | **`rustls v0.23.44`** — inside the window |
| Relationship | **DIRECT dependency** (`Cargo.toml:18`), *and* the single shared instance for all consumers |

rustls accepts TLS 1.3 handshake messages sent at the wrong encryption level when they follow a
key-changing message in the same record — a plaintext `EncryptedExtensions` packed into the same
record as `ServerHello` is accepted, where RFC 8446 §5.1 requires an `unexpected_message` alert.
RustSec's own scoping: the transcript is still authenticated, so a network-position attacker
**cannot alter or complete a handshake**; the effect is protocol-strictness failure, not direct
plaintext-key compromise. Same bug class as Go's GO-2026-4340 / CVE-2025-61730.

Blast radius is wider than one manifest line, because there is exactly **one** `rustls` in the
graph and every TLS path routes through it:

```
$ cargo tree -p signal -i rustls
rustls v0.23.44
├── hyper-rustls v0.27.9     ← reqwest v0.13.5 ← openbao v2.1.8   (OpenBao transit HMAC path)
├── lettre v0.11.23          ← loco-rs v1.1.0                     (email)
├── loco-rs v1.1.0
├── redis v1.2.1             ← direct (tls-rustls feature)
├── reqwest v0.13.5
├── rustls-platform-verifier v0.7.0
├── signal v0.1.0            ← DIRECT DEP
├── sqlx-core v0.9.0         ← loco-rs
└── tokio-rustls v0.26.5     ← async-nats v0.50.0, redis, reqwest, tokio-websockets
```

**The fix needs no manifest change.** `Cargo.toml:18` declares `rustls = { version = "0.23.38" }`
— a **caret** requirement `^0.23.38` that already permits the patched release. Verified the fix
exists and is not yanked:

```
$ curl -sS https://index.crates.io/ru/st/rustls | jq -r 'select(.vers=="0.23.45")|.yanked'
false
```

Only a stale `Cargo.lock` stands between this repo and a patched TLS stack (last touched
2026-09-26, five days before the advisory). **`cargo update -p rustls` is the entire remedy.**

This finding is also the **empirical proof that AC8 matters**: a `crypto-failure` advisory on a
crypto service's TLS library, public for ~3 weeks, discovered only because this audit hand-ran a
scan that no tool in this repository performs.

##### F-AC6-2 — `lru 0.16.4` is VULNERABLE (`informational = "unsound"`), via the direct `redis` dep. **PROVEN.**

| | |
| --- | --- |
| Advisory | **RUSTSEC-2026-0253** — <https://github.com/jeromefroe/lru-rs/pull/238> |
| Category | `memory-corruption`; `informational = "unsound"` |
| Keywords | `panic-safety`, `memory-safety`, `use-after-free`, `double-free` |
| Affected | `< 0.18.2` (`patched = [">= 0.18.2"]`) |
| **Resolved** | **`lru v0.16.4`** — note the graph contains **two** `lru` majors (0.16.4 *and* 0.18.4) |
| Dependent path | `redis v1.2.1` (**DIRECT**) → `bb8-redis v0.26.0` → `loco-rs v1.1.0`; also direct via `redis` |

`LruCache::pop()` is not panic-safe: if the stored key's `Drop` panics, `self.detach()` is never
called, leaving dangling pointers in the internal doubly-linked list; a later eviction
dereferences them → use-after-free / double-free.

**Honest severity scoping.** RustSec gates the impact on a three-part conjunction: unwinding
panics enabled **and** `catch_unwind` used **and** a key type with a potentially-panicking
`Drop`. I did **not** audit whether this codebase satisfies that conjunction — that is `security`'s
call, not mine. What is PROVEN here is narrower and still sufficient to act on: **a crate marked
`unsound` is reachable from a direct dependency of a crypto/auth service.** An unsound crate in
the graph is a liability whether or not today's call pattern reaches the UB, and "we don't think
it's reachable" is not a property any tool can check.

**Not a quick fix.** `redis v1.2.1` requests `lru ^0.16`, so reaching the patched `0.18.2`+ is a
`redis` bump, not a lock bump. Track it; do not treat it as a same-day edit.

##### F-AC6-3 — five `informational = "unmaintained"` advisories in the graph. **PROVEN.**

| Crate | Version | Advisory | Reachable via | Assessment |
| ----- | ------- | -------- | ------------- | ---------- |
| `ring` | 0.17.14 | RUSTSEC-2025-0010, RUSTSEC-2025-0007 | rustls (`ring` feature) | Part of TKT-133's ACCEPTED dual-TLS decision. **Not re-raised** (AC6.1). |
| `spin` | 0.9.9 | RUSTSEC-2019-0031 | `ring` | Consequence of the `ring` choice. **Not re-raised** (AC6.1). |
| `dotenv` | 0.15.0 | RUSTSEC-2021-0141 | **DIRECT** (`Cargo.toml:17`) | Unmaintained since 2021. Boot-time `.env` load, no untrusted input. Low but real. |
| `rustls-pemfile` | 2.2.0 | RUSTSEC-2025-0134 | **DIRECT** (`Cargo.toml:19`) | Unmaintained. A certificate-**parsing** library in the TLS path — the blast radius of unmaintained parsing code deserves a look even with no CVE. |

Two of these are **direct** dependencies with no maintenance guarantee. Neither carries a CVE, so
neither is an incident — the honest verdict is **UNVERIFIED-safe**: *"no known vulnerability"* is
not *"maintained"*, and for a cert-parsing library those are different claims.

#### AC6.1 — TKT-133 dual-TLS footprint: recorded, NOT re-raised. **COMPLIANT.**

TKT-133's Decision log (`apps/signal/Cargo.toml:41-45`) ACCEPTED the dual-TLS-provider footprint
(ring via this crate's rustls 0.23 + aws-lc-rs via openbao's reqwest 0.13) and the reqwest
0.12 + 0.13 coexistence. **This section carries no finding against that decision.** The `ring` /
`spin` unmaintained advisories in F-AC6-3 are recorded as *consequences of* the accepted choice,
not as reopening it. Unification remains the "follow-up spike if unification is wanted" the
manifest already names.

#### AC6 licensing posture, per `docs/architecture/license-policy.md`

Policy read in full first. Tiers: **GREEN** = MIT / Apache-2.0 / BSD / ISC / PSF / PostgreSQL;
**YELLOW** = MPL-2.0; **ORANGE** = AGPL (waiver); **RED** = BSL / SSPL / RSAL / proprietary
(*"Rejected; exception needs a waiver ticket plus user approval"*).

Method: license read from `cargo metadata` (the resolved `.crate` manifest) for **all 31 direct
dependencies + 1 build-dep + 1 dev-dep**, then **spot-verified against LICENSE files unpacked on
disk** in `~/.cargo/registry/src/` for every crate lacking a registry row. Transitive sweep across
all **497** resolved packages. *Caveat per policy §Research process step 1: `cargo metadata`'s
license field is author-declared metadata, not legal review; rows not spot-checked ship tagged
`verify`.*

##### Direct dependencies — **every one is GREEN.** 31/31. **No waiver required.**

| Crate | Resolved | License | Tier | Registry row? |
| ----- | -------- | ------- | ---- | ------------- |
| `loco-rs` | 1.1.0 | Apache-2.0 | GREEN | ✅ (v1.1.0, cleared) |
| `async-nats` | 0.50.0 | Apache-2.0 | GREEN | ❌ no row |
| `tokio` | 1.53.1 | MIT | GREEN | ✅ Tokio row |
| `serde` | 1.0.229 | MIT OR Apache-2.0 | GREEN | ❌ no row |
| `serde_json` | 1.0.151 | MIT OR Apache-2.0 | GREEN | ❌ no row |
| `axum` | 0.8.9 | MIT | GREEN | ✅ Axum row |
| `tracing` | 0.1.44 | MIT | GREEN | ❌ no row |
| `tracing-subscriber` | 0.3.23 | MIT | GREEN | ❌ no row |
| `dotenv` | 0.15.0 | MIT | GREEN | ❌ no row — **no LICENSE file in the `.crate`** |
| `rustls` | 0.23.44 | Apache-2.0 OR ISC OR MIT | GREEN | ❌ **no row** — on disk: `LICENSE-APACHE`, `LICENSE-ISC`, `LICENSE-MIT` |
| `rustls-pemfile` | 2.2.0 | Apache-2.0 OR ISC OR MIT | GREEN | ❌ **no row** — on disk: `LICENSE`, `LICENSE-APACHE`, `LICENSE-ISC` |
| `redis` | 1.2.1 | **BSD-3-Clause** | GREEN | ❌ no row — on disk: `LICENSE` |
| `openbao` | 2.1.8 | **MIT OR Apache-2.0** | GREEN | ⚠️ **name-collision trap — see below** |
| `base64` | 0.22.1 | MIT OR Apache-2.0 | GREEN | ❌ no row |
| `tower-resilience` (+7 sub-crates) | 0.13.0 | MIT OR Apache-2.0 | GREEN | ❌ **no row** — **no LICENSE file in the `.crate`** |
| `tower-http` | 0.6.11 | MIT | GREEN | ✅ via Axum row (same org) |
| `reqwest` | 0.12.28 | MIT OR Apache-2.0 | GREEN | ❌ no row |
| `opaque-ke` | 4.0.1 | Apache-2.0 OR MIT | GREEN | ❌ **no row** — on disk: `LICENSE-APACHE`, `LICENSE-MIT` |
| `argon2` | 0.5.3 | MIT OR Apache-2.0 | GREEN | ❌ no row |
| `rand` | 0.8.8 | MIT OR Apache-2.0 | GREEN | ❌ no row — on disk |
| `sha2` | 0.10.9 | MIT OR Apache-2.0 | GREEN | ❌ no row |
| `hmac` | 0.12.1 | MIT OR Apache-2.0 | GREEN | ❌ no row |
| `zeroize` | 1.9.0 | Apache-2.0 OR MIT | GREEN | ❌ no row — on disk |
| `hex` | 0.4.3 | MIT OR Apache-2.0 | GREEN | ❌ no row |
| `tonic` | 0.14.6 | MIT | GREEN | ✅ row |
| `tonic-prost` | 0.14.6 | MIT | GREEN | ✅ row |
| `tonic-health` | 0.14.6 | MIT | GREEN | ✅ row |
| `tonic-reflection` | 0.14.6 | MIT | GREEN | ✅ row |
| `prost` | 0.14.4 | Apache-2.0 | GREEN | ✅ row |
| `async-trait` | 0.1.92 | MIT OR Apache-2.0 | GREEN | ✅ row |
| `async-stream` | 0.3.6 | MIT | GREEN | ❌ no row |
| `tonic-prost-build` *(build)* | 0.14.6 | MIT | GREEN | ✅ row |
| `tokio-test` *(dev)* | 0.4.5 | MIT | GREEN | ❌ no row |

**No direct dependency is MPL-2.0, AGPL, or BSL.**

##### ⚠️ Two name-collision traps — read the SERVER row as the CLIENT row and the tier is wrong

| Artifact | License | Tier | The near-identically-named *other* artifact |
| -------- | ------- | ---- | -------------------------------------------- |
| **`openbao` (Rust client crate) 2.1.8** | **MIT OR Apache-2.0** | **GREEN** | `license-policy.md` has an **OpenBao** row at **MPL-2.0 / cleared-with-note** — but that row is the OpenBao **server** (<https://github.com/openbao/openbao/blob/main/LICENSE>), a different artifact under a different license. |
| **`redis` (Rust client crate) 1.2.1** | **BSD-3-Clause** | **GREEN** | `license-policy.md` has **Redis 8** at **AGPLv3 / waiver-needed** and **Valkey** (BSD-3-Clause) as the default pick. The AGPL row governs the Redis **server**. |

Both traps are load-bearing: a reviewer who greps the registry for "OpenBao" or "Redis" and
applies that row to `apps/signal/Cargo.toml` will report a YELLOW and an ORANGE/waiver-needed
finding that **does not exist**. Flagged so the next reviewer does not re-derive it.

##### Transitive — three non-GREEN items, none blocking

| Crate(s) | License | Tier | Reachable via | Assessment |
| -------- | ------- | ---- | ------------- | ---------- |
| **`xxhash-rust` 0.8.15** | **BSL-1.0** | 🔴 **RED** | **DIRECT `redis v1.2.1`** → `loco-rs` | **Policy conflict needing a `license-policy.md` decision, not a code fix.** BSL is RED: *"Rejected; exception needs a waiver ticket plus user approval."* No waiver on record. Verified **linked**, not build-only (`cargo tree -e normal,build -i xxhash-rust`). |
| `colored` 2.2.0 | MPL-2.0 | 🟡 YELLOW | `loco-rs` → `backtrace_printer` | Weak copyleft, *"share back modified covered files only."* Unmodified. Benign. |
| `colored` 3.1.1 | MPL-2.0 | 🟡 YELLOW | `loco-rs` → `loco-gen` | Same. Benign. |

`ryu 1.0.23` (`Apache-2.0 OR BSL-1.0`) and `whoami 2.1.3` (`Apache-2.0 OR BSL-1.0 OR MIT`) are
**OR** expressions — the permissive branch is selectable, so they are GREEN and **must not** be
reported as BSL exposure. `xxhash-rust` is a bare `BSL-1.0` with no permissive alternative, which
is exactly why it lands RED.

##### Policy-document gaps (the policy is incomplete, not the crate)

The tier table enumerates only MIT / Apache-2.0 / BSD / ISC / PSF / PostgreSQL / MPL-2.0 / AGPL /
BSL / SSPL / RSAL. The graph contains **identifiers the table cannot classify**, all permissive in
substance:

| Identifier | Count | Substance | Verdict |
| ---------- | ----- | --------- | ------- |
| `Unicode-3.0` | 18 | ICU data crates; permissive | `verify` — no tier defined |
| `Zlib` (bare or in OR-chains) | 8 | permissive | `verify` |
| `Unlicense OR MIT` | 9 | MIT branch selectable | GREEN via OR |
| `Apache-2.0 WITH LLVM-exception` | 5 | Apache-2.0 + exception | GREEN |
| `CC0-1.0` | 1 | public-domain dedication | `verify` — arguably GREEN-equivalent |
| `CDLA-Permissive-2.0` | 2 | permissive | `verify` |
| `0BSD` | 2 | permissive | `verify` |

No action needed for `apps/signal` today. The finding is that a reviewer running a licence sweep
**cannot classify 30+ of 497 packages from the policy as written**, so a sweep either stalls or
(worse) guesses. `research-lead` should add the missing tiers.

##### Licensing verdict summary

| Claim | Verdict |
| ----- | ------- |
| No copyleft among the 31 direct dependencies | **PROVEN** |
| No direct dependency requires a licence waiver | **PROVEN** |
| No **RED**-tier (`BSL-1.0`) dependency reachable from a direct dep | **VIOLATED** — `xxhash-rust 0.8.15` via `redis` |
| Two transitive MPL-2.0 (YELLOW) crates, unmodified | **PROVEN** (benign) |
| Every direct dep has a `license-policy.md` registry row | **VIOLATED** — 18 of 33 have none, against the policy's own *"no adoption without a registry row"* |
| All licensing claims verified from a primary source | **UNVERIFIED** for 13 of 31 (metadata-level only, tagged `verify` per policy step 1); 2 crates ship **no LICENSE file at all** while declaring MIT |

#### `rand 0.8` maintenance status. **PROVEN: maintained (backport-only), two majors behind.**

The natural assumption — "0.8 is old, therefore abandoned" — is **false**, and the evidence is
worth recording because acting on the assumption would have been an unforced error:

```
$ curl -sS https://crates.io/api/v1/crates/rand | jq -r '.versions[]|select(.num|startswith("0.8."))|"\(.num)\t\(.created_at[0:10])"'
0.8.5    2022-02-14     ← last release before a 4-year gap
0.8.6    2026-04-17     ← branch resumed
0.8.7    2026-07-11
0.8.8    2026-08-25     ← what this repo resolves
# newest overall:  0.10.3  2026-09-20   |   0.9.5  2026-07-11
```

- **The `0.8` branch is actively maintained in backport mode** — three releases in 2026
  (2026-04-17, 2026-07-11, 2026-08-25) after a dormant 2022→2026 gap. Upstream is shipping
  fixes to it and maintains `0.9` in parallel.
- **It is two majors behind** (`0.10.3`, 2026-09-20), so it receives no new API — only fixes.
- Sources: <https://crates.io/api/v1/crates/rand>; <https://github.com/rust-random/rand/blob/master/CHANGELOG.md>.
- Adjacent fact, routed to **AC5** not AC6: the graph resolves **three `rand` majors at once** —
  `0.8.8` (direct), `0.9.5`, `0.10.2` — and upstream states the policy *"rand is not a crypto
  library"* (<https://github.com/rust-random/rand/releases/tag/0.9.0>). In an OPAQUE PAKE crate
  the RNG source is a crypto-correctness question. Flagged, not answered here.

#### AC6 `cargo tree` note on the exact-pinned crates

##### Pin 1 — `openbao = { version = "=2.1.8", … }` (`Cargo.toml:45`) — a **true** exact pin

`cargo metadata` resolves the requirement to the literal `=2.1.8`. It is a real pin doing
deliberate work: TKT-133 requires that the OpenBao **admin/operator/auth-method surface is never
compiled in**, enforced by `default-features = false` + an explicit
`["kv2","transit","rustls-tls"]` allowlist.

**Why it exists.** The crate's threat model is "the client physically cannot reach an admin call",
verified by `tests/openbao_readonly_scope.rs` asserting `export_key(` appears **exactly once** in
the module source. An exact pin plus a closed feature set makes that a **structural** guarantee
rather than a review convention.

**What breaks if it drifts — the failure mode is safe.** `=` is not a caret, so when upstream
publishes `2.1.9` the build **fails loudly** rather than silently upgrading; cargo cannot float an
`=` requirement. Costs: a scheduled maintenance chore, and a second one that matters more — an
exact pin **blocks receipt of upstream security patches until a human acts**, which is exactly the
failure mode F-AC6-1 demonstrates for `rustls`, except `rustls` *drifted into* a vulnerable
version while `openbao` *cannot*. `openbao` carries **no advisory** in the 1270-advisory set, so
nothing is currently blocked.

##### Pin 2 — `opaque-ke` + `argon2` (`Cargo.toml:69-70`) — 🔴 **NOT a pin; the manifest's own comment is wrong**

> *Supersedes the framing of Decision log row 13, which correctly established that `4.0.0` is a
> caret floor and the resolution is `4.0.1`. Row 13's correction stands; this entry adds the
> severity — the drift has already happened, and it is a **VIOLATED interop contract**, not merely
> an imprecision.*

`Cargo.toml:65-68` states:

```toml
# Pins mirror the Serenity WASM client's bundled core
# (serenity-kit/opaque Cargo.toml: opaque-ke 4.0.0 + argon2 0.5,
# Ristretto255 default) so server message shapes interoperate.
```

Both requirements are **caret**, not pins, and **the resolved version is not the one the comment
names**:

| Comment claims | Manifest declares | Lock resolves | Match? |
| -------------- | ----------------- | ------------- | ------ |
| `opaque-ke 4.0.0` | `version = "4.0.0"` → `^4.0.0` | **`opaque-ke v4.0.1`** | ❌ **off by a patch** |
| `argon2 0.5` | `version = "0.5"` → `^0.5` | `argon2 v0.5.3` | ⚠️ major-pinned only |

```
$ grep -A1 -E '^name = "(opaque-ke|argon2)"' Cargo.lock
name = "argon2"     version = "0.5.3"
name = "opaque-ke"  version = "4.0.1"
$ curl -sS https://crates.io/api/v1/crates/opaque-ke | jq -r '[.versions[0:6][]|.num]'
["4.1.0-pre.2","4.1.0-pre.1","4.1.0-pre.0","4.0.1","4.0.0","4.0.0-pre.0"]
```

**Why this matters.** The comment's stated purpose is *wire interoperability with a separately
versioned WASM client* — a cross-repo, cross-language contract. Such a contract needs a **pin**,
because a caret range asserts "any 4.x is API-compatible with other 4.x code", which is exactly
the assumption a versioned *message format* must not rest on. As written, the manifest documents
an interop guarantee it does not mechanically hold:

- A bare `cargo update` can move `opaque-ke` within `^4.0.0` with **no manifest diff and no review
  trigger**. It already has: the lock sits on `4.0.1`, one patch past the named version.
- `opaque-ke 4.1.0-pre.*` exists, so a future `4.1.0` lands outside `^4.0.0` and is blocked — but
  every `4.0.x` is admitted silently. `^0.5` on `argon2` blocks `0.6.0` (released 2026-08) at the
  major boundary; `^4.0.0` gives no equivalent protection because `4.0.0` and `4.0.1` share a
  major.

**Verdict: VIOLATED** — a documented interop pin that is not implemented as a pin. Fix:
`opaque-ke = { version = "=4.0.0", … }`, and decide deliberately whether `argon2` becomes `=0.5.3`.
Whether `4.0.0` vs `4.0.1` alters the wire format is **UNVERIFIED** — that belongs to the AC5
crypto lane against the Serenity client's actual bundled version. The **mechanical** defect stands
either way: the manifest promises a pin and does not deliver one.

---

### AC8 — the `nx:noop` gate gap

#### AC8.0 The gap, measured

**Proven by execution, not inference:**

```
$ npx nx show project signal --json | jq '.targets | map_values(.executor)'
{"build":"nx:noop","lint":"nx:noop","test":"nx:noop"}
```

`nx:noop` is a 167-byte no-op shipped in the `nx` package
(`node_modules/nx/dist/src/executors/noop/noop.impl.js`). Run with `--skip-nx-cache` so no cache
hit could be mistaken for work:

```
$ npx nx run signal:lint  --skip-nx-cache   →  Critical path: 86ms (1 task)   exit 0
$ npx nx run signal:test  --skip-nx-cache   →  Critical path: 49ms (1 task)   exit 0
$ npx nx run signal:build --skip-nx-cache   →  Critical path: 49ms (1 task)   exit 0
```

Calibration against the real commands, same machine, warm cache:

| Command | Wall time |
| ------- | --------- |
| `nx run signal:test` (noop) | **49 ms** |
| `cargo clippy --locked --all-targets -- -D warnings` | **4.5 s** (~90×) |
| `cargo test --locked --all-targets` | **56 s** (~1150×) |

The noop finishes two orders of magnitude faster than the work it claims to do. That ratio *is*
the finding: these are not slow gates, they are **absent** gates.

**`nx:run-commands` verified correct for this workspace, not assumed** — it is a first-class
built-in in the installed package, so no new dependency and no licence review is needed:

```
$ jq -r '.executors|keys[]' node_modules/nx/executors.json
noop
run-commands
run-script
$ jq -r '.properties|keys[]' …/executors/run-commands/schema.json
commands command parallel readyWhen args envFile color cwd env __unparsed__ forwardAllArgs tty
```

`@nx/cargo` (the purpose-built plugin) is **not** installed — `ls node_modules/@nx/` lists
`devkit eslint eslint-plugin jest js nest next node playwright react web workspace`, no `cargo`.
Adopting it would trigger the licence-first flow for a new dependency. `signal` is also the
**only** Rust crate with an Nx project — `npx nx show projects` returns
`["@csprng/web-e2e","gateway","signal","core","@csprng/web","ops","ai"]`, and `apps/parser` has
**no** `project.json`, so there is no in-repo precedent to copy and none to conflict with.

#### AC8.1 The concrete `apps/signal/project.json` change

Both recommended commands were **run verbatim from `apps/signal`** before being written down:

```
$ cd apps/signal && cargo clippy --locked --all-targets -- -D warnings
    Finished `dev` profile … in 4.47s
EXIT=0                       # ← the lint gate is GREEN TODAY

$ cd apps/signal && cargo metadata --locked --format-version 1 >/dev/null
EXIT=0                       # ← `--locked` holds; Cargo.lock is current, so it is enforceable now
```

Recommended file — validated with `jq empty` → **VALID JSON**:

```json
{
  "name": "signal",
  "$schema": "../../node_modules/nx/schemas/project-schema.json",
  "projectType": "application",
  "sourceRoot": "apps/signal",
  "targets": {
    "build": {
      "executor": "nx:run-commands",
      "outputs": ["{workspaceRoot}/apps/signal/target/release"],
      "options": {
        "cwd": "apps/signal",
        "command": "cargo build --locked --release --bin signal-cli"
      },
      "inputs": [
        "{projectRoot}/src/**/*",
        "{projectRoot}/gen/**/*",
        "{projectRoot}/build.rs",
        "{projectRoot}/Cargo.toml",
        "{workspaceRoot}/Cargo.toml",
        "{workspaceRoot}/Cargo.lock",
        "{workspaceRoot}/rust-toolchain.toml"
      ]
    },
    "lint": {
      "executor": "nx:run-commands",
      "options": {
        "cwd": "apps/signal",
        "command": "cargo clippy --locked --all-targets -- -D warnings"
      },
      "inputs": [
        "{projectRoot}/src/**/*",
        "{projectRoot}/tests/**/*",
        "{projectRoot}/examples/**/*",
        "{projectRoot}/gen/**/*",
        "{projectRoot}/build.rs",
        "{projectRoot}/Cargo.toml",
        "{workspaceRoot}/Cargo.toml",
        "{workspaceRoot}/Cargo.lock",
        "{workspaceRoot}/rust-toolchain.toml"
      ]
    },
    "test": {
      "executor": "nx:run-commands",
      "options": {
        "cwd": "apps/signal",
        "command": "cargo test --locked --all-targets --no-fail-fast"
      },
      "inputs": [
        "{projectRoot}/src/**/*",
        "{projectRoot}/tests/**/*",
        "{projectRoot}/examples/**/*",
        "{projectRoot}/gen/**/*",
        "{projectRoot}/build.rs",
        "{projectRoot}/Cargo.toml",
        "{workspaceRoot}/Cargo.toml",
        "{workspaceRoot}/Cargo.lock",
        "{workspaceRoot}/rust-toolchain.toml"
      ]
    },
    "audit": {
      "executor": "nx:run-commands",
      "options": {
        "cwd": "apps/signal",
        "command": "cargo audit --file ../../Cargo.lock"
      },
      "inputs": ["{workspaceRoot}/Cargo.lock"]
    },
    "format:check": {
      "executor": "nx:run-commands",
      "options": {
        "cwd": "apps/signal",
        "command": "cargo fmt --all --check"
      },
      "inputs": ["{projectRoot}/**/*.rs"]
    }
  }
}
```

Decisions inside that JSON, each earned by a measurement:

1. **`nx:run-commands`, not a plugin.** Proven built-in (above). Zero new dependencies, so no
   licence-first cycle and no new supply-chain surface.
2. **`--locked` on every cargo invocation.** `Cargo.lock` is tracked and committed
   (`git ls-files --error-unmatch Cargo.lock` → `Cargo.lock`) and `cargo metadata --locked` exits
   0, so this is enforceable **today** with no prerequisite. Without it a plain `cargo build`
   silently rewrites the lock — the exact mechanism that will re-introduce F-AC6-1. `--locked`
   makes the lockfile a real input rather than a cache.
3. **`-D warnings` on clippy, and nothing more aggressive** — see the lint table below.
4. **`inputs` override, and this is not cosmetic.** `nx.json`'s `default` named input is
   `["{projectRoot}/**/*","sharedGlobals"]` with `"sharedGlobals": []`. Measured consequences:
   - `apps/signal` has **9,647** files under `projectRoot`, of which **9,601 (99.5%) are under
     `target/`** (4.2 GB). The default input hashes 4.2 GB of build artefacts as a lint gate's
     cache key — slow, and **every build invalidates the lint cache**.
   - `"sharedGlobals": []` means the **repo-root `Cargo.toml`, `Cargo.lock`, and
     `rust-toolchain.toml` are NOT cache inputs.** Changing the toolchain pin or the lockfile
     would leave `signal:lint` serving a **stale Nx cache hit**. For a cargo gate that is a
     correctness bug, not a performance one.
   - Deliberately **not** using the `production` named input: it is defined to *exclude*
     `*.spec|test.*`, which would drop `src/**`'s `#[cfg(test)]` modules and the whole `tests/`
     tree from the lint gate's hash — precisely where the `undocumented_unsafe_blocks` findings
     live.
5. **`--no-fail-fast` on test** — matches the baseline run; reports all failures in one pass.
6. **`audit` is a separate target, not folded into `lint`.** `cargo audit` is absent (proven), so
   this target is **inert until installed** and must never be cited as a clean scan before then.
   `license-policy.md` already carries a GREEN row for `cargo-audit` (Apache-2.0 OR MIT), so
   installation is pre-approved on the licence axis; only the install is outstanding.
7. **`format:check` uses `cargo fmt --all --check`** — needs no config file. **UNVERIFIED** (not
   separately benchmarked).

#### The lint set — measured, not guessed

Every set was actually run:

| Appended to `cargo clippy --locked --all-targets --` | Diagnostics | Exit | Verdict |
| ----------------------------------------------- | ----------- | ---- | ------- |
| *(default, no flags)* | **0** | 0 | baseline: clippy is already silent |
| `-D warnings` | **0** | **0** | ✅ **ADOPT — green today, zero burn-down** |
| `-W clippy::pedantic` | 111 | 0 | ❌ reject as a gate |
| `-W clippy::all -W clippy::pedantic` | 111 | 0 | ❌ identical; `all` adds nothing |
| `-W clippy::nursery` | 26 | 0 | ⏸ defer — unstable lint set |
| `-W clippy::cargo` | 65 | 0 | ⏸ defer — metadata hygiene, not correctness |
| `-W clippy::undocumented_unsafe_blocks` | **11** | 0 | ✅ adopt as `-D` after an 11-comment burn-down |
| `-W clippy::missing_safety_doc` | **0** | 0 | ✅ adopt as `-D` — free; catches a future `pub unsafe fn` |
| `-W clippy::unwrap_used` | 76 | 0 | ⏸ defer → AC3 (production occurrences are `security`'s call) |
| `-W clippy::expect_used` | 125 | 0 | ⏸ defer → AC3 |
| `-W clippy::panic` | 11 | 0 | ⏸ defer → AC3 |
| `-D warnings -D clippy::pedantic` | **107 errors** | 101 | ❌ **red on day one** |
| `-D warnings -D clippy::undocumented_unsafe_blocks` | **11 errors** | 101 | ⚠️ red until 11 comments land |

**Why `-W clippy::pedantic` is the wrong gate** — the 111 diagnostics decompose as:

| Lint | Count | Substance |
| ---- | ----- | --------- |
| `missing_errors_doc` | 76 | doc noise — `# Errors` sections on public fns |
| `doc_markdown` | 65 | backtick formatting in doc comments |
| `must_use_candidate` | 24 | `#[must_use]` suggestions |
| `default_trait_access` | 16 | `Default::default()` vs `T::default()` |
| `too_many_lines` | 9 | line counts |
| `manual_let_else` | 6 | mildly actionable |
| `missing_panics_doc` | 4 | doc noise |
| remainder | ~9 | 2 each: `unused_self`, `unnecessary_wraps`, `uninlined_format_args`, `single_match_else`, `map_unwrap_or`, `cast_possible_truncation` |

**165 of 212 (78%) are documentation and style lints.** Blanket `pedantic` as a `-D` gate yields
107 errors on a codebase with **zero** correctness lints; the predictable outcome is a repo-wide
`#[allow]` sweep or a one-week revert. The set that actually buys signal —
`undocumented_unsafe_blocks` + `missing_safety_doc` — is **11 diagnostics**, all mechanical, and
`missing_safety_doc` is already zero.

**Corroboration for AC1/AC7.** `clippy::undocumented_unsafe_blocks` reports **exactly 11 of the
14** blocks, matching `security`'s independently-derived count:

```
apps/signal/src/auth/opaque.rs: 1133, 1144, 1153, 1165, 1183, 1227, 1240, 1251   (8)
apps/signal/src/auth/records.rs: 137, 141, 145                                 (3)
```

so the 3 `openbao.rs` blocks (373, 385, 403) carry SAFETY comments and 11 do not.
*(Housekeeping: I first quoted "12" in my own working notes; that double-counted the
`warning: signal (lib test) generated 11 warnings` summary line. Accurate count: **11**.)*

#### `cargo test` runnability in a clean environment — **YES, no live venue.** **PROVEN by execution.**

| Suite | Result |
| ----- | ------ |
| `cargo test --locked --lib` | **48 passed, 2 failed** (exit 101) |
| `cargo test --locked --all-targets` → `tests/openbao_readonly_scope.rs` | **3 passed** (exit 0) |

Evidence no venue is required — every test region read, every env-touching test identified:

- **`tests/openbao_readonly_scope.rs` performs no network I/O at all.** Its own doc comment says
  so: *"This test reads the module source and asserts both directions; it performs no network
  I/O."* It reads `src/auth/openbao.rs` off disk and counts string occurrences. Passed, 0.01 s.
- **`src/auth/openbao.rs` tests** build clients from env vars and assert on URL parsing
  (`http://localhost:8200` / `127.0.0.1:8200` are string-parse assertions) plus fail-closed `None`
  on absent/blank tokens. **No connection is attempted** — no `TcpStream`, no `Client::execute`.
  All 8 passed.
- **`src/auth/records.rs`** asserts `CoreRecordClient::from_env().is_none()` and builds clients
  pointed at `http://127.0.0.1:9` (discard port). No listener, no dial. All 4 passed.
- **`src/auth/opaque.rs` (14) and `src/auth/service.rs` (9)** are pure in-process
  `TestClient` / `RpcTestClient` calls — OPAQUE arithmetic, no sockets.
- **`src/controllers/health.rs` (5) is the only socket user:**
  `TcpListener::bind("127.0.0.1:0")` on an **ephemeral port** plus `reqwest::get` against it — a
  loopback server the test starts and stops itself. All 5 passed. This is the one genuine
  environmental dependency: **`cargo test` needs permission to bind a loopback socket**, which a
  network-isolated CI sandbox would deny. That belongs in a CI runner config, not a Cargo feature.
- **`src/token.rs` (10)** — zero live-infra references. All passed.

Env vars the suite touches, all set and restored by the tests themselves:
`CSPRNG_CORE_RECORD_ENDPOINT`, `GRPC_PORT`, `LOG_FORMAT`, `OPENBAO_ADDR`, `OPENBAO_CACERT`,
`OPENBAO_TOKEN`, `OPENBAO_TOKEN_FILE`.

**Conclusion: no feature-gating and no target split is needed.** `cargo test --all-targets` is
runnable in a clean environment with no venue — exactly the case the AC's stop line flagged as the
risky one, and it does not materialise. The only caveat is loopback bind permission.

#### 🔴 The `test` gate would be RED on day one — and the cause is known

```
$ cargo test --locked --lib --no-fail-fast
test result: FAILED. 48 passed; 2 failed; 0 ignored; 0 measured; 0 filtered out; finished in 16.55s

---- auth::service::tests::registration_login_round_trip_through_rpc_issues_assertion ----
panicked at apps/signal/src/auth/service.rs:445:18:
finish_login succeeds: Status { code: Unauthenticated, message: "Authentication failed" }

---- auth::service::tests::replayed_finish_rejected_generically ----
panicked at apps/signal/src/auth/service.rs:574:14:
first finish succeeds: Status { code: Unauthenticated, message: "Authentication failed" }
```

This is **independent corroboration of `security`'s AC3.11** (same 48/2, same two tests). **It is
NOT a committed-code regression and is not reported as one.** Three probes pin the attribution:

**1. Reproduces in both harness modes → not a parallelism race.**
```
$ cargo test -p signal --lib --no-fail-fast                       # multithreaded (default)
test result: FAILED. 48 passed; 2 failed            EXIT=101      # 15 s
$ cargo test -p signal --lib --no-fail-fast -- --test-threads=1  # serialized
test result: FAILED. 48 passed; 2 failed            EXIT=101      # 91 s
```
Same two failures, 6× the runtime. This is a **useful negative data point for AC1.2** — the
test-only `unsafe` `set_var`/`remove_var` discipline did **not** manifest as cross-test
interference in either mode on this run. It is **one clean data point, not a proof**, and per
Decision log row 15 it must not be allowed to upgrade any `unsafe` block's grade.

**2. Fails in isolation** → no other test is interfering:
`cargo test -p signal --lib -- --exact <the two>` → `0 passed; 2 failed; 48 filtered out`, EXIT=101.

**3. The cause is visible in the uncommitted diff**, in another lane's work in progress (both
files dirty in `git status`):
```
$ git diff -- apps/signal/src/auth/service.rs
-            issuer: Arc::new(Mutex::new(Some(AssertionIssuer::generate()))),
+            issuer: Arc::new(Mutex::new(crate::token::AssertionIssuer::from_signal_assertion())),

$ git diff -- apps/signal/src/token.rs    # the new constructor, body in full
+    pub fn from_signal_assertion() -> Option<Self> {
+        // …comments describing the live OpenBao export…
+        let Ok(Some(_client)) = OpenBaoReadClient::from_env_with_token() else { return None; };
+        // …comments…
+        None
+    }
```
`from_signal_assertion()` is a **stub returning `None` unconditionally** — every statement in its
body is a comment and the final expression is `None`. `for_tests()` puts that `None` in the issuer
slot, so the service has **no assertion issuer** and both assertion-issuing tests get
`Unauthenticated`. The two failures are precisely the two tests needing an issuer.

**Verdict:** `cargo test` on the **current working tree** is **VIOLATED** (red, 2/50 lib);
`cargo test` on **committed `main`** is **UNVERIFIED** — no stash/reset/check-out was performed
(each would destroy another lane's uncommitted work), so the committed baseline cannot be
reported. **The remediation owner is the lane holding the `token.rs`/`service.rs` change, not this
audit.** Whoever wires the `test` target must land that work first — which is correct gate
behaviour and the worst outcome for a gate nobody watches.

#### AC8.2 What `signal:lint` and `signal:test` would newly GUARANTEE

Blunt framing first, because it is the point of the AC.

**Today `signal:lint`, `signal:test`, and `signal:build` are green lies.** They report success in
49–86 ms having executed nothing. Any reader of that green — a reviewer, a pre-push hook, an
orchestrator, a dashboard — is reading a fabricated result. A check that cannot fail is worse
than an absent check, because it converts *"we did not verify"* into *"we verified and it is
fine"*, silently.

| Target | Currently guarantees | Would newly guarantee |
| ------ | -------------------- | --------------------- |
| `signal:lint` | **nothing** | The crate compiles under `--locked` (committed `Cargo.lock` is complete and reproducible), and **every rustc and default-clippy diagnostic across `src/`, `tests/`, `examples/`, `build.rs` is zero**. A **new** warning fails the gate instead of scrolling past. Measured: **already green (exit 0)** — strictly additive. |
| `signal:test` | **nothing** | All **53** test functions execute and pass (50 in `src/**` + 3 in `tests/`): OPAQUE setup/login/finish round-trips incl. replay rejection, Ristretto255 + argon2 vector agreement, rotated-setup fail-closed, error-timing discipline, token HMAC round-trips and tamper rejection, OpenBao client URL/TLS parsing and fail-closed token handling, core-record `from_env` gating, and the TKT-133 readonly-surface pin. `--locked` additionally guarantees the run used the **committed** dependency versions. |
| `signal:build` | **nothing** | A release binary (`--bin signal-cli`) compiles under `lto = true`, `codegen-units = 1`. **Caveat: NOT free and UNVERIFIED** — `build.rs` runs `tonic-prost-build` and the `[[bin]]` needs generated protobufs; I did not execute a release build. |
| `signal:audit` | (target absent) | Would guarantee "no known RustSec advisory affects the committed lockfile" — **but only once `cargo audit` is installed.** Until then inert; never cite as a clean scan. |
| `signal:format:check` | (target absent) | Would guarantee `rustfmt` conformance — **UNVERIFIED**. |

**The CI consequence, plainly.** There is **no CI configuration in this repository at all** —
verified, not assumed:

```
$ ls -la .github .gitlab-ci.yml .circleci .drone.yml .woodpecker.yml .woodpecker .drone .buildkite
ls: cannot access '.github': No such file or directory
ls: cannot access '.gitlab-ci.yml': No such file or directory
ls: cannot access '.circleci': No such file or directory
ls: cannot access '.drone.yml': No such file or directory
ls: cannot access '.woodpecker.yml': No such file or directory
ls: cannot access '.woodpecker': No such file or directory
ls: cannot access '.drone': No such file or directory
ls: cannot access '.buildkite': No such file or directory
```

**So wiring these Nx targets changes nothing on its own.** An Nx target nothing invokes is an
`nx:noop` with better ergonomics — still zero executions per commit. The chain has three links
and **all three are missing**:

1. **`project.json` targets → real cargo.** *This AC's recommendation.* Missing.
2. **A CI provider invoking `nx run signal:lint` / `:test` on every PR.** **Missing entirely.**
   Note `nx.json`'s `plugins` array wires `@nx/eslint`, `@nx/jest`, `@nx/playwright`,
   `@nx/webpack`, `@nx/next` — the JS/TS projects have real inferred targets. `signal` is the
   only project whose targets are all hand-written **and** the only one with no CI. TKT-057's Go
   work (`apps/core`) has the same hole.
3. **Branch protection requiring those checks.** **Missing.** Without it even a correct red gate
   is advisory, because a human can merge over it.

Honest conclusion: **wiring `project.json` converts three green lies into three honest signals —
necessary and valuable — but it does not by itself create a single *enforced* check.** Until link
2 exists, the guarantee is "a developer who remembers to run it gets a real answer": a process
control, not an enforced gate. Anyone reading AC8 as "wiring `project.json` makes this crate
CI-gated" has misread it.

#### AC8 — this ticket, or a follow-up? → **FOLLOW-UP TICKET.** Four independent reasons.

1. **Decision log row 4 makes it a non-starter.** This ticket is AUDIT-ONLY: *"No `.rs` file, no
   `Cargo.toml`, no `project.json`, and no config is edited by this ticket."* Editing
   `project.json` here would violate the row that defines the audit's independence. AC8's own text
   is written for this outcome: *"Consistent with Decision log row 4, the recommendation itself
   satisfies this AC — the follow-up ticket need not exist for AC8 to pass."*
2. **The fix would land red.** `signal:test` fails today for a reason owned by a different,
   in-flight lane. Landing the gate inside an audit would make the audit appear to break the build
   and would couple its commit to someone else's unfinished work. The gate needs its own commit
   with a clean story: *here is the gate, here is why it is red, here is the burn-down.*
3. **It is not one change; it is three linked ones** — `project.json` + a CI provider + branch
   protection. Landing only the first, inside an audit, produces exactly the half-measure that
   makes AC8 look done while nothing is enforced — the failure mode this AC exists to prevent. A
   follow-up ticket can require all three and name link 3, which this ticket's scope cannot.
4. **The audit's own close is blocked on it, which argues for cutting it, not inlining it.**
   AC1.2's parallelism question cannot reach PROVEN while no runner exists. A named follow-up is
   the unblock path; an inlined fix is a reason to stop auditing.

**Proposed follow-ups, for PM to cut at close** (these sit alongside `security`'s R1–R14, not
instead of them):

| # | Title | Lane | Proposed priority | Depends on |
| - | ----- | ---- | ----------------- | ---------- |
| R15 | Bump `rustls` to ≥ 0.23.45 in `Cargo.lock` (RUSTSEC-2026-0285, `crypto-failure`) | `devops-ci` | **P1** | none — lock bump only; `^0.23.38` already permits it |
| R16 | Wire real cargo gates into `apps/signal/project.json` per AC8.1 | `devops-ci` | **P2** | the `token.rs`/`service.rs` in-flight work must land first |
| R17 | Add the repository's **first** CI configuration; run `nx run-many -t lint,test` + branch protection | `devops-ci` / `devops-lead` | **P2** | R16 |
| R18 | Install + wire `cargo audit` as `signal:audit` (licence row already GREEN) | `devops-ci` | **P3** | — |
| R19 | Licence-waiver decision for `xxhash-rust 0.8.15` (BSL-1.0 = RED via `redis`) | `research-lead` + user | **P3** | user approval per policy |
| R20 | Convert the `opaque-ke`/`argon2` interop "pins" to real `=` pins; verify wire compat against the Serenity client | `backend-lead` + `security` | **P2** | AC5 lane |
| R21 | Pin `rust-toolchain.toml` + add `--locked` (see AC7-mech.4) | `devops-ci` | **P3** | R16 (needs the target to exist) |
| R22 | Register the 18 unrowed direct deps + 6 missing licence tiers in `license-policy.md` | `research-lead` | **P4** | — |

**Priority note, per Decision log row 2's recorded tension.** The `nx:noop` half of AC8 is
P5-shaped per the README band ("build, CI, and venue enablement… no product behaviour change"),
yet the table above proposes **P1/P2**. Reasoning: the band assumes *no product behaviour change* —
true of the JSON edit, but **not** true of its effect. **R15 alone removes a live unpatched
`crypto-failure` advisory from a TLS library in an auth service**, and R16+R17 convert a
permanently-absent gate into an enforced one. Per row 2, any level change is a **new dated
Decision log row naming the old level**, never a silent retype of this ticket's header. The table
is a proposal; the re-level is row 21 below.

---

### AC7 (mechanical half) — enforceability

`security` owns the AC7 *safety-posture decision*. This subsection records only **mechanically**
whether each lever works, verified by execution on the pinned toolchain
(`rustc 1.94.0 (4a4ef493e 2026-03-02)`).

#### AC7-mech.1 `#![deny(warnings)]` — measured count is **ZERO**; verdict **DEFER is defensible, ADOPT-now is free**

I did not speculate about the warning count. I ran it, and validated the measurement method with
a control *before* trusting the result — because "zero" is the number most easily produced by a
silently-ignored flag.

```
$ cargo check -p signal --all-targets
    Finished `dev` profile … in 1.01s                          EXIT=0    # 0 diagnostics

$ RUSTFLAGS="-D warnings" cargo check -p signal --all-targets
    Finished `dev` profile … in 1m 07s                          EXIT=0    # 0 diagnostics

$ cd apps/signal && cargo clippy --locked --all-targets -- -D warnings
    Finished `dev` profile … in 4.47s                          EXIT=0    # 0 diagnostics
```

**The real warning count is ZERO** — not "low", not "a handful". Already clean under both rustc's
default lint set and clippy's default lint set, across `--all-targets` (lib, both `#[cfg(test)]`
regions, `src/bin/main.rs`, `tests/`, `examples/`).

**Control proving `RUSTFLAGS` was actually applied** (scratch crate outside the workspace, same
toolchain, two known warnings):

```
$ RUSTFLAGS="-D warnings" cargo build          # in /tmp/opencode/ed2024
error: could not compile `ed2024probe` (lib) due to 2 previous errors
EXIT=101                                       # ← the flag genuinely fires
```

So `RUSTFLAGS="-D warnings"` is applied and escalated; `apps/signal` genuinely has nothing to
escalate.

**Reconciliation with `security`'s AC7.2 (DEFER), rather than an override.** `security`'s stated
reason for DEFER is *"the marginal safety gained today is small while the fragility introduced is
large"* — specifically that `deny` on the whole group promotes any future warning, including a
dependency's deprecation notice, to a build break. **That reasoning is correct and I do not
disagree with it.** My measurement adds two things that sharpen the choice rather than reverse it:

1. **The burn-down is not merely small, it is zero.** So DEFER costs nothing to fix and ADOPT costs
   nothing to land. The entire question is which future breakage profile is acceptable — a
   *policy* question, which is `architect`'s to make, not mine.
2. **The command-line form and the crate-attribute form are not equivalent, and the distinction is
   the actionable part.** `-D warnings` on the clippy invocation is already green and covers
   `--all-targets` — i.e. lib, **both `#[cfg(test)]` regions**, `src/bin/main.rs`, `tests/`, and
   `examples/`. A crate-level `#![deny(warnings)]` in `src/lib.rs` governs **that crate only**: it
   does **not** reach `src/bin/main.rs`, the `tests/openbao_readonly_scope.rs` integration target,
   or `examples/mint_opaque_setup.rs`. So `security`'s preferred *manifest* form
   (`[lints.rust] warnings = "deny"`, which does cover all targets) is the right shape — and the
   clippy `-D warnings` flag in AC8.1 is independently sufficient to make the gate real **today**.

**Recommendation to `architect`, as mechanical input only:** the `-D warnings` in AC8.1's clippy
command is the zero-cost, zero-burn-down half and should land with the gate. The crate/manifest
`deny(warnings)` is a separate, defensible-but-deferrable policy decision — and note it is the
*stricter* of the two, since it also escalates **rustc** warnings in non-clippy paths.

#### AC7-mech.2 `-W unsafe_op_in_unsafe_fn` — **already the edition-2024 default. REJECT as a new requirement.** **PROVEN.**

**This independently reproduces `security`'s Decision log row 14 and AC7.3 — same finding, same
conclusion.** The question was whether the flag is *mechanically required* under
`edition = "2024"` (`Cargo.toml:4`). It is not. Scratch crate outside the workspace, edition 2024,
no attributes and no flags anywhere:

```rust
// /tmp/opencode/ed2024/src/lib.rs
pub unsafe fn inner(p: *const u8) -> u8 { *p }
pub unsafe fn outer(p: *const u8) -> u8 { inner(p) }
```
```
$ cargo build
warning[E0133]: dereference of raw pointer is unsafe and requires unsafe block
  = note: for more information, see <https://doc.rust-lang.org/edition-guide/rust-2024/unsafe-op-in-unsafe-fn.html>
note: an unsafe function restricts its caller, but its body is safe by default
  = note: `#[warn(unsafe_op_in_unsafe_fn)]` (part of `#[warn(rust_2024_compatibility)]`) on by default
warning[E0133]: call to unsafe function `inner` is unsafe and requires unsafe block
warning: `ed2024probe` (lib) generated 2 warnings
```

rustc states it verbatim: **`#[warn(unsafe_op_in_unsafe_fn)]` … on by default**, part of
`rust_2024_compatibility`, on `rustc 1.94.0`.

**Verdict: REJECT the requirement to add `-W unsafe_op_in_unsafe_fn`.** It is already on; adding
it is noise implying a gap that does not exist. (`security` reaches the same factual conclusion
while still voting ADOPT on the grounds that an explicit `deny` documents intent — that is a
style/robustness preference about a no-op, and it is theirs to make.)

**The consequential addition — the lint has nothing to bite on, for a structural reason neither
lane had measured:**

```
$ cargo check -p signal --all-targets                             # 0 diagnostics
$ RUSTFLAGS="-D warnings" cargo check -p signal --all-targets    # 0 diagnostics, EXIT=0
```

Zero `unsafe_op_in_unsafe_fn` diagnostics means `apps/signal` has **no `unsafe fn` whose body
performs an unsafe operation**. Its 14 `unsafe` blocks are `unsafe { }` blocks inside **safe**
functions — a shape this lint does not govern at all; it governs `unsafe fn` *bodies*. So the
correct two-part statement for AC7 is:

- The flag is not needed because it is **already the default**. **PROVEN.**
- It would also buy nothing **here**, because the crate's unsafe surface is entirely `unsafe {}`
  blocks in safe fns. The lint that *does* govern that shape is
  `clippy::undocumented_unsafe_blocks`, measured at **11** diagnostics (AC8 above) — and that is
  the one worth enforcing.

Structural observation only. Whether to `forbid`/`deny` `unsafe_code`, and how to reconcile
`deny` with 14 test-only blocks, remains `security`'s and `architect`'s decision (AC7.1 above).

#### AC7-mech.3 Miri — **NOT ATTEMPTED.** Blocker recorded. Verdict **DEFER**, and it cannot cover these blocks anyway.

**I did not run Miri.** Recording that plainly, with the exact blocker:

```
$ cargo +nightly miri --version
error: 'cargo-miri' is not installed for the toolchain 'nightly-x86_64-unknown-linux-gnu'.
To install, run `rustup component add --toolchain nightly miri
exit=1
$ ls ~/.cache/miri
ls: cannot access '/home/algae/.cache/miri': No such file or directory
```

Per the ticket's Prerequisites (*"Do not install or switch toolchains to satisfy it"*) and the lane
instruction, `rustup component add` was not run. `~/.cargo/bin/cargo-miri` exists as a rustup shim
but the nightly toolchain lacks the component, and no Miri sysroot has ever been built. Recorded
as **NOT ATTEMPTED, tagged `verify`** — explicitly **not** "miri passed" and **not** "miri not
needed". This matches `security`'s AC7.6 independently.

**But the blocker is the least interesting part, and there is a material CORRECTION to the
reasoning in `security`'s AC7.6.** That section concludes Miri *"cannot execute foreign
functions, so it would report the FFI as unsupported rather than validating or refuting the race."*
From Miri's own README (<https://github.com/rust-lang/miri/blob/master/README.md>), the first half
is wrong in a way that **matters**:

- **Miri would NOT refuse — it would model `set_var`/`remove_var`, and that is the problem.**
  *"Some APIs that would usually access the host, such as gathering entropy for random number
  generators, **environment variables**, and clocks, are replaced by deterministic 'fake'
  implementations."* Miri's env is an interpreter-side Rust map, not libc `setenv`.
- **Therefore Miri cannot reach the actual defect, and would not say so.** The reason
  `std::env::set_var` is `unsafe` is a **C-level data race**: a concurrent `getenv` on another
  thread reads the environment while it is mutated. That race lives in libc against the real
  process environment. Miri's interpreter-side env has no libc and no C `getenv`, so **Miri can
  neither observe, reproduce, nor refute it.**
- **This makes the outcome worse, not better: a vacuous green.** Miri would *pass* these blocks,
  having checked something other than the thing at issue. That is materially different from
  refusing — a refusal is visible and gets fixed; a vacuous pass is recorded as coverage. Per the
  Risks section's own warning, *"asserting miri coverage to make AC7 look complete"* is the exact
  failure to avoid, and the *silent* form of it is harder to catch than the loud one.
- **Miri would additionally abort the suite on an unrelated test.** *"Miri currently does not
  support networking."* `src/controllers/health.rs` binds a real `TcpListener` and issues a real
  `reqwest::get`. Miri **aborts the machine** on the first unsupported foreign call (*"error:
  unsupported operation: can't call foreign function: bind"*) — it does not skip — so one such
  test prevents the remaining tests from running at all. Combined with argon2 KDF work under an
  interpreter, a blanket `cargo miri test` would be slow **and** partial.
- **Miri cannot prove soundness even when it passes**, in its own words: *"Miri fundamentally
  cannot ensure that your code is sound… Miri tests one of many possible executions of your
  program."* A clean run is evidence, not proof.

**Verdict: DEFER, and do not spend the effort on the current unsafe surface.** Miri earns its keep
on **algorithmic** unsafe — hand-written crypto, buffer/slice arithmetic, state machines — where
Stacked/Tree Borrows and data-race checking actually bite. This crate's 14 blocks are
FFI-adjacent env mutation in test setup, precisely the shape Miri is weakest on. Installing the
component here would buy a green check **unable to distinguish a sound discipline from an unsound
one** — the check-shaped twin of the `nx:noop` problem this audit exists to name. If Miri is ever
adopted: gate it on `#[cfg_attr(miri, ignore)]` for the socket tests and scope it to specific
modules, never as a blanket suite gate.

**What would actually answer AC1.2** (for whoever picks it up — `security`'s R14 already carries
the dynamic-detector row): Miri's own README recommends *"specialized tools such as loom"* for
concurrency, and the cheap direct experiment is the `--test-threads=1`-vs-default diff, which ran
in AC8 and produced **no divergence** (48/2 in both modes) on this run.

#### AC7-mech.4 `rust-toolchain.toml` floating `channel = "stable"` — **VIOLATED** for a crypto crate. Recommend a pin.

`rust-toolchain.toml` is at the **repo root** (not `apps/signal/`), 2 lines, and is the entire
file: `[toolchain]` / `channel = "stable"`.

| Property | State | Consequence |
| -------- | ----- | ----------- |
| Channel pinned | **No** — `stable` floats | Every developer and every future CI runner silently gets a *different* compiler. |
| Version recorded | **No** | The compiler is knowable only by running `cargo --version`. This audit ran on `cargo 1.94.0 (85eff7c80 2026-01-15)`, `clippy 0.1.94 (4a4ef493e3 2026-03-02)`. |
| MSRV declared | **No** — zero `rust-version` in any manifest | Nothing declares the floor; a dependency's MSRV bump breaks the build for anyone on an older stable. |
| Components pinned | **No** | `rustfmt`/`clippy`/`rust-src` are whatever the channel ships. AC8's entire lint gate depends on clippy being present — **by luck, not configuration.** |
| `Cargo.lock` committed | **Yes** — tracked, not gitignored, last touched 2026-09-26 | Dependency resolution *is* reproducible… |
| `Cargo.lock` **enforced** | **No** — zero cargo `--locked`/`--frozen` anywhere in the repo | …but nothing stops `cargo build` rewriting it. The repo's only `--frozen` is `uv sync --frozen` in `infrastructure/dockerfiles/ai.Dockerfile:10` (Python). |

**Is floating `stable` a supply-chain risk for a crypto crate? Yes, with a specific mechanism.**

1. **Silent compiler drift changes what "verified" means.** This audit's verdicts — "0 warnings
   under clippy 1.94.0", "48 tests pass" — are statements about *a compiler version*, and `stable`
   lets them expire with nobody deciding they should. For a crate doing OPAQUE PAKE and transit
   HMAC, compiler-generated code sits inside the trust boundary of exactly the operations AC5
   audits.
2. **The lint gate is unpinned.** AC8's `signal:lint` invokes `cargo clippy`. Nothing guarantees
   clippy exists or which version runs. Worse, if a future `stable` changes clippy's **default**
   lint set, a gate that was green at 0 diagnostics can go red — or, invisibly, a gate that was
   red can go green because a default lint was *removed*. Neither shows up in a diff.
3. **A committed lockfile without `--locked` is a lockfile in name only.** The lock is committed —
   good, and unusually good hygiene — but enforcement is missing. **F-AC6-1 is the concrete
   demonstration:** `rustls` sat at a vulnerable `0.23.44` with the patched `0.23.45` available
   *inside the existing `^0.23.38` requirement*. A stale-but-committed lock is safe only if
   something reads it as authoritative.
4. **The fix is small and its prerequisite is verified:** `cargo metadata --locked` already exits
   **0**. Pin `"1.94.0"` (or the team's floor), add `components = ["rustfmt", "clippy"]`, and add
   `--locked` to every cargo invocation (already in AC8.1's JSON).

**Honest counter-argument, recorded because it is the strongest case against pinning.** Floating
`stable` is legitimate and common for an application (as opposed to a published library), and it
buys automatic access to compiler fixes — including, notably, the class of fix that makes
`unsafe_op_in_unsafe_fn` a default rather than a flag. A hard pin also means security toolchain
updates arrive only when a human remembers. **Synthesis that keeps both:** pin the channel so
builds are reproducible, and add a **scheduled bump** on the cadence the repo already keeps for
licence rows, so the pin is a floor that moves on purpose rather than a ceiling that rots.
Pinning without a bump cadence is its own supply-chain risk — of staleness.

---

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what. **Append-only: never rewrite, reorder, or delete a row; supersede with a new row naming what it replaces.**

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-10-04 | **The audit does not assert "100% safe Rust".** It asserts a per-property verdict set: (a) memory safety, (b) panic/DoS safety, (c) secret hygiene, (d) crypto correctness, (e) dependency safety — each **PROVEN / VIOLATED / UNVERIFIED** — and `UNVERIFIED` is never rounded up to safe. | "100% safe" is not a well-defined property, so it cannot be a falsifiable acceptance bar, and a ticket whose close condition is undecidable can never close. Rust's guarantee is memory safety **for `#![forbid(unsafe_code)]` code** — this crate is not forbid (14 unsafe blocks), so the compiler guarantee does not extend to it and cannot be cited in either direction. Collapsing "safe" into one word also hides the fact that the crate's real risks are unevenly distributed: zero unsafe in production, 7 production panics, an unreviewed crypto surface, and a total absence of enforcement. Three-valued grading is the only encoding that reports `UNVERIFIED` honestly instead of laundering it. | Binary "safe / not safe" — rejected: unfalsifiable in the safe direction; a crate can be memory-safe and still leak a secret. Asserting memory safety from the absence of production `unsafe` — rejected: **that inference is invalid**, because the safety of test-only `set_var`/`remove_var` under a parallel harness is itself unproven, and because memory safety is only one of five properties. Asserting UNVERIFIED items as PROVEN to reach a green close — rejected: this is the exact failure the three-valued scale exists to prevent. |
| 2026-10-04 | **Priority P4.** | Matches the README P4 band — "live security/crypto hardening with no current exposure: a ruled control, key pin, structural gate, or encryption-layer decision that exists and is unenforced, with no live exposure and no data at risk." The safety posture is exactly an unenforced structural gate, and the recon found no live exposure: zero unsafe in production code paths. P0–P3 are all ruled out on the evidence — there is no active breach, no committed wrong answer to a real caller, no data-integrity risk, and no accepted-decision work merely waiting. | P0/P1/P2 — rejected: nothing is live-broken; the panics are boot-time or helper-scoped and the enforcement gap has never produced a defect. P5 — rejected as the primary level but **recorded as a live tension**: the `nx:noop` half of AC8 is squarely P5 ("build, CI, and venue enablement… no product behaviour changes"), and AC8 may recommend it be re-leveled. Per the README, any level change is a **new dated row naming the old level**, never a silent retype. |
| 2026-10-04 | **`docs/architecture/migration-policy.md` does not apply to this ticket.** Recorded in the header as well as here. | §0 binds tickets touching `apps/core/internal/models/`, `apps/core/migrations/`, or tenant-schema DDL. This ticket's diff is two Markdown files and touches no schema, model, or migration. Recording the exemption explicitly (rather than omitting the mention) prevents a later reader from assuming the Go-first chain was silently skipped, and prevents an implementer from citing this ticket as schema pre-authorization. | Omitting the policy reference — rejected: house rules require the policy be read before ticket work; silence would be indistinguishable from having skipped it. Adding a schema-shaped AC "while we're here" — rejected: scope creep, and it would make the audit depend on unrelated DDL work. |
| 2026-10-04 | **AUDIT-ONLY. No `.rs` file, no `Cargo.toml`, no `project.json`, and no config is edited by this ticket.** Remediation lands in follow-up tickets that this ticket names explicitly, each with a proposed lane and proposed priority. | A fix and an audit cannot be reviewed by the same pass — an auditor who edits the code under audit destroys the independence of every verdict it issues, and "audit found X and fixed X" makes X's residual risk unmeasurable. Naming the follow-ups keeps the work sequenced without making this ticket's close depend on another ticket's existence (AC standard rule 3). | Fixing findings inline — rejected: audit/fix independence, plus it would convert a research ticket into an unbounded implementation ticket with no close bar. Closing with findings but unnamed follow-ups — rejected: an unnamed remediation plan is a to-do list nobody owns. |
| 2026-10-04 | **Recon correction — unit tests DO exist in `apps/signal/src/**`: 50 of them** (`opaque.rs` 14, `service.rs` 9, `token.rs` 10, `openbao.rs` 8, `health.rs` 5, `records.rs` 4), plus 3 in `tests/openbao_readonly_scope.rs`. The opening brief's claim that `src/**` contains no `#[test]`/`#[tokio::test]` is **false** and is superseded by this row. | Verified by direct `rg` scan across `src/`, `tests/`, `examples/` — 50 occurrences in `src/**`, 3 in `tests/`, across 7 files. The correction is load-bearing rather than cosmetic: it moves the headline from "this crate is untested" to the accurate and more actionable "this crate has a real unit suite that **no execution path ever runs**" (every Nx target is `nx:noop`, no CI exists). The false framing would have sent the audit at a nonexistent coverage gap and away from the actual defect — the absent runner. A ticket must not carry a verified-false baseline into a report that other agents will cite. | Carrying the brief's figure forward — rejected: it is false, and a security audit that opens on a wrong baseline spends its credibility on the first citation. Recording it as "uncertain" — rejected: it is not uncertain; it is directly countable, and the count is in the Verified baseline table. |
| 2026-10-04 | **Recon correction — there are 14 `unsafe` blocks, not 13, and ALL 14 are inside `#[cfg(test)] mod tests`. Zero `unsafe` exists in any production code path.** Exact locations: `opaque.rs` 1133, 1144, 1153, 1165, 1183, 1227, 1240, 1251; `openbao.rs` 373, 385, 403; `records.rs` 137, 141, 145. All wrap `std::env::set_var`/`remove_var`. The 16 `unsafe` token count reconciles as 14 blocks + 2 prose mentions (`src/token.rs:102`, `src/token.rs:333`). | Each block's nearest preceding `#[cfg(test)]` gate and `mod tests` line was located mechanically, and the surrounding source was read directly: the blocks are env-var save/restore in test setup and teardown. The brief's 5-line `opaque.rs` list **omitted 1133, 1144, and 1153**, so 13 was an undercount. This correction flips the audit's center of gravity: the brief framed unsafe here as "the highest-risk kind (crypto primitives, secret buffers)", and the code shows no such thing. The genuine soundness question is narrower and real — `set_var`/`remove_var` are `unsafe` because concurrent `getenv` is a C data race, so the target is whether the env-mutation discipline holds under `cargo test`'s default **multithreaded** harness. | Accepting 13 and the crypto-primitives framing — rejected: it would send AC1 auditing five files for hand-rolled crypto memory safety that does not exist, and would let the real (smaller, test-only) question go unasked. Reporting "no unsafe in production" as a clean bill of health — rejected for the reason in row 1: the test-only `unsafe` is still unproven under parallelism, so this is a reframe, not an all-clear. |
| 2026-10-04 | **Recon correction — only 7 of 166 `unwrap`/`expect`/`panic!` occurrences are in production code**, not 166: `token.rs:134`, `token.rs:242`, `service.rs:113`, `health.rs:40`, `health.rs:41`, `initialize_grpc_server.rs:60`, `initialize_grpc_server.rs:74`. The other 159 sit in `#[cfg(test)]` code. | Split by each file's `#[cfg(test)]` gate line; corpus totals reconcile exactly (58 + 100 + 8 = 166 occurrences on 156 lines — two lines carry two occurrences each, which is why occurrence and line counts differ). The 7 are listed exhaustively in the Verified baseline table. The correction is load-bearing: 166 panics in an auth service reads as a DoS minefield, whereas 7 — of which 4 are `HmacSha256::new_from_slice` on a constant-length key and 1 is a deliberate documented fail-closed boot panic (TKT-162) — reads as a short, tractable triage list. It also identifies the one genuinely interesting case: `health.rs:40-41` sits in a `pub fn` above its `#[cfg(test)]` gate, so it compiles into the library and its reachability depends on callers. | Triaging all 166 — rejected: 159 are in tests where a panic is an ordinary test failure, and auditing them as DoS vectors would bury the 7 that matter. Writing the ticket against the raw 166 count — rejected: it overstates the finding and would make AC3 unactionable. |
| 2026-10-04 | **`gen/**` and `target/**` are excluded; `gen/**`'s generator inputs (`.proto`, `build.rs`) are in scope at "audit the inputs" depth only.** | `gen/**` is tonic/prost output — hand-auditing it reviews machine-translated code, produces findings no human can action, and its correctness is a property of the `.proto` files and the codegen version. `target/**` is build output and is not source. Auditing the **inputs** preserves the real risk (a wrong `.proto` field type or a stale descriptor set reaching the wire) without the noise. | Auditing generated output — rejected: unactionable findings, and it would let AC1's "every unsafe block" bar be met or missed by third-party codegen rather than by this repo's choices. Excluding `gen/**` entirely — rejected: that would silently drop the proto contract, which is where a wire-format defect would actually live. |
| 2026-10-04 | **The audit is delegated to `security` with `backend-lead` and `architect` as named reviewers; PM's role ends at ticket creation and index maintenance.** | House rules assign ticket creation and the index to PM, and threat-model / auth-review / hardening work to `security`. AC7 (a crate-wide lint posture) and AC8 (Nx target wiring) cross into `architect` and `backend-lead` territory, so naming them as reviewers prevents the audit from unilaterally ruling on another lane's structure — the same separation the ADR review loop enforces. | PM performing the audit — rejected: PM owns scoping and tracking, not security verdicts; a PM-authored security verdict has no reviewer. `security` ruling alone on AC7/AC8 — rejected: a crate-wide enforcement decision and an Nx wiring change are structural calls owned by `architect`/`backend-lead`. |
| 2026-10-04 | **Every material crypto/dependency claim carries a source URL; anything not confirmable from a cited source ships tagged `verify` and is never asserted.** | House rule: research findings must be written down with link references for every material claim — no bare assertions — and uncertain items ship tagged `verify`. This matters more than usual here because AC5 reviews against **pinned upstream versions** (`opaque-ke 4.0.0`, `openbao =2.1.8`): a claim about `opaque-ke` that was true of 4.1 is worthless against a `=2.1.8`-style pin, and an uncited recollection of a CVSS score is worse than a blank. | Citing crates.io / docs.rs generally — rejected: unpinned-version docs describe code that is not the code running. Asserting a KDF parameter or advisory state from memory — rejected: unciteable, and a wrong KDF parameter recorded as a finding becomes a durable false alarm. Leaving a gap uncited and untagged — rejected: an unmarked gap reads as "checked, nothing found", which is the one outcome this scale must never produce. |
| 2026-10-04 | **RECON CORRECTION to row 10's premise: the pinned OPAQUE version is `opaque-ke 4.0.1`, not `4.0.0`.** `Cargo.toml:69` declares `version = "4.0.0"`, which is a **caret requirement `^4.0.0`**, not a pin; `Cargo.lock` resolves `4.0.1` and `4.0.1` is what is vendored and what compiles. Row 10's framing ("resolving to the pinned 4.0.0") is superseded on this point only — its rule (cite the pinned version) stands and is unaffected. Every AC5 citation in this audit is to **4.0.1**. | Row 10 is right that a claim must resolve to the version that runs, and it named the wrong version to hold itself to. `4.0.0` is the declared *floor*; the lockfile is the resolution. Reading the requirement string as the pin would have sent the whole of AC5 at 4.0.0 and made every citation resolve to code that is not compiled — the exact failure row 10 was written to prevent, one level up. Recording it because a later reader who trusts row 10's "4.0.0" will look for the wrong source. The same correction applies to `rustls = "0.23.38"` → **0.23.44** and `tonic = "0.14"` → **0.14.6**; only `openbao = "=2.1.8"` (`Cargo.toml:45`) is a true exact pin, so the crate's OpenBao pin is the outlier worth keeping. | Citing 4.0.0 because `Cargo.toml` says 4.0.0 — rejected: that is the floor, not the resolution, and row 10's own rule forbids it. Auditing against the newest 4.x — rejected: the lockfile is the resolution and 4.0.1 is vendored; "latest" is not "pinned". Silently citing 4.0.1 without recording the correction — rejected: it would leave row 10 in the ticket asserting a false premise that the next reader would re-derive from `Cargo.toml` and get wrong again. |
| 2026-10-04 | **RECON CORRECTION, superseding the `token.rs:242` half of row 7 and the brief that repeated it: `src/token.rs:242` IS production-compiled code. The production count is 9, not 8.** `token.rs:205` — the line the brief cites as "that file's `#[cfg(test)]` gate" — is a **`///` doc comment**, not an attribute; the real gate is `#[cfg(test)]` at **`token.rs:255`**. `fn check_envelope` (`:231`) and its `HmacSha256::new_from_slice(…).expect(…)` at `:242` are private methods that compile into the library. | Verified by printing the exact lines (`205: /// #[cfg(test)], so the envelope's verify path cannot rot unnoticed.` / `206: #[allow(dead_code)]` / `255: #[cfg(test)]` / `256: mod tests {`) and by a mechanical per-file split that locates the `#[cfg(test)]` attribute introducing `mod tests` — the same script that reports `opaque.rs` gate 528, `openbao.rs` 344, `records.rs` 127, `service.rs` 356, `health.rs` 44, `token.rs` **255**, totalling `prod=10 test=156 sum=166`. The correction is load-bearing in the same direction row 7 was: it moves a site from "not production" into the production triage, so it must be triaged, and a grep for `#[cfg(test)]` that matches the prose at :205 is exactly the kind of false positive that produces a wrong baseline. What survives of the original claim is weaker and is recorded as such: `check_envelope`'s only caller is `verify`, which is `#[allow(dead_code)]` and documented at `token.rs:169-171` as having no in-repo production caller — so `:242` is **compiled but dead**, which lowers exploitability without making it test code. A row-7 correction that is itself wrong is worse than no correction, because it is cited with the authority of a verified baseline. | Keeping 8 — rejected: it requires reading a doc comment as a cfg attribute, which is a category error, and it drops a site from triage on that basis. Counting `:242` as a live production panic — rejected: equally wrong in the other direction; `verify` has no production caller, and inflating the count would cost the finding its credibility. Recording it as "production but dead code" — rejected as the *only* statement: the AC requires a triage row per production occurrence, and a dead-code row is still a row. |
| 2026-10-04 | **RECON CORRECTION: `unsafe_op_in_unsafe_fn` is `warn`-by-default in edition 2024, not `error`.** The brief's premise that "`edition = \"2024\"` already makes unsafe ops in unsafe fn an error by default" is incorrect, and AC7.3 rules on the verified behaviour instead. | Compiled a two-line probe **outside the audited tree** (`/tmp/opencode/ed2024`, so `apps/signal/` stays untouched) on the pinned toolchain `rustc 1.94.0`: `--edition 2024` emits `warning[E0133]` with the note *"`#[warn(unsafe_op_in_unsafe_fn)]` (part of `#[warn(rust_2024_compatibility)]`) on by default"*; `--edition 2021` on the same file emits **no diagnostic**, which is the control proving the diagnostic comes from the edition gate and not from a pre-existing default. The distinction matters operationally: a `warn` is invisible in a build that does not read warnings — and this repo has no `[lints]`, no crate attributes, and no CI — so the "already an error" premise would have led AC7 to skip a lint that is in fact **not** enforced anywhere. Recorded as a correction because the false premise was going to be carried straight into a verdict. | Trusting the brief — rejected: house rules forbid asserting an unenforced-mechanism claim without evidence, and this one is checkable in two compiler invocations. Assuming `warn` without testing — rejected: same rule, and the edition-2024 behaviour has changed across releases; the pinned toolchain is the only authority that counts here. Omitting AC7.3's verdict because the lint turns out to be a no-op — rejected: a no-op today is still a decision to record, and the crate has zero `unsafe fn` only by accident of its current shape. |
| 2026-10-04 | **The audit RAN `cargo clippy` and `cargo test` (writing only to `target/`), and treats a green test run as evidence about test *health*, never as evidence of soundness.** AC7 authorised clippy explicitly; `cargo test` was run because AC1.2 and AC3 are undecidable without it and the ticket's own Risks section demands it ("If AC1 needs a run to be decidable and the run is red for unrelated reasons, record it as a finding in its own right … not as a blocked AC"). | `cargo test` returned **48 passed / 2 failed** on the lib target and **3 passed** on the integration target — a suite that has therefore never been green under any runner, which is direct support for the enforcement-gap finding rather than a blocked AC. Critically, all three env-mutating tests **passed**, and that result is explicitly **not** allowed to upgrade any `unsafe` block: undefined behaviour is not required to misbehave, so a non-interleaving during one run is not an interleaving that cannot occur. The three-way split (default harness / `--test-threads=1` / isolated) is what let the 2 failures be attributed to the uncommitted `for_tests()` diff rather than to parallelism — which in turn is what identified the falsified `records.rs:131` SAFETY comment. Decision log row 1 requires exactly this discipline, and a different auditor could easily have read the green env tests as an all-clear. | Reading `touch src/lib.rs` (used to force clippy to re-lint rather than reuse a cached result) as a source edit — rejected as a category error, but it is disclosed in Findings §0 anyway because "I did not modify anything" should be auditable, and an mtime change is a change. Stopping at recon because the tree is dirty — rejected: the dirty files are precisely where the interesting findings are; auditing `HEAD` would have missed AC3.11 entirely. Running `cargo miri` or installing a nightly — rejected: the Prereqs section forbids installing or switching toolchains to satisfy AC7's miri limb. Claiming the red suite blocks AC1/AC3 — rejected: both ACs were decided on the static argument plus the run's diagnostic output. |
| 2026-10-04 | **AC7.1 rules `deny(unsafe_code)` + targeted `#[allow]` and REJECTS `forbid(unsafe_code)`, on the explicit ground that `forbid` cannot be overridden by a nested `#[allow]` and would therefore stop the test suite compiling.** | `forbid` is not a stronger `deny`; it is a *lexically* stronger one that no in-language annotation can override. All 14 blocks are `#[cfg(test)]`, so a crate-root `forbid` on `src/lib.rs` turns every one of them into a hard error with no escape — the suite would have to be deleted or the crate split. The property actually worth having is narrower and `deny` delivers it: **new `unsafe` in production code becomes a compile error that cannot be silenced without a visible, reviewable `#[allow]`**. That is the right axis, because the crate's measured risk is zero production `unsafe` plus 11 badly-commented *test* blocks — a distinction `forbid` cannot express and `deny` can. It also keeps the AC1 remediation landable: the fix for the env-race finding is a shared lock inside the existing test modules, not a rewrite, and a `forbid` regime would make that fix an argument with the compiler. The `architect` reviewer named in the ticket header owns the structural ruling; this row records the security lane's recommendation and its reasoning, not a unilateral decision. | `#![forbid(unsafe_code)]` — rejected: it cannot be relaxed per-block, so it converts a policy decision ("production must be safe Rust") into a lexical one ("this file contains the token `unsafe`") and blocks the fix AC1 needs. Adopting nothing because there is no production `unsafe` today — rejected: that is a fact, not a guarantee, and nothing currently stops the next commit from adding one. `forbid` scoped to a future test-free module — **not** rejected; recorded as the route to the stronger guarantee if the team later wants it, just not on this crate now. Treating "all 14 are test-only" as making the question moot — rejected: that is the fact that makes the question *answerable*, and it makes the answer `deny`. |
| 2026-10-04 | **`response_body_to_string` (`health.rs:37`) is `pub` above its `#[cfg(test)]` gate, is called from three test-only sites, and is recorded as compiled-but-unreachable rather than as a live vulnerability.** | `rg -n 'response_body_to_string' apps/signal` returns the definition at `:37` and exactly three callers, at `:59`, `:74`, `:89` — all inside `#[cfg(test)] mod tests` (`:45-160`). No production caller exists anywhere in the repository, and the workspace's only other member (`apps/parser`, `Cargo.toml:2`) has no edge to `signal` in `Cargo.lock`. The honest grade is therefore **compiled into the library, zero production callers, not attacker-reachable today** — which is a *different* finding from "it's fine" and a *weaker* one than the brief's framing implied. It still earns a remediation row, because the two `expect`s are a live trap for the next caller: `axum::body::to_bytes(.., 200)` fails on a body error and `from_utf8` fails on any non-UTF-8 body, so a future request-path use would panic inside a handler. AC3 forbids leaving a row blank, so the row records reachability, blast radius, and the concrete fix (move it below the gate or `#[cfg(test)]` it). | Grading it SAFE because it has no callers — rejected: "no caller today" is a fact about the call graph, not a property of the function, and the `expect`s remain armed. Grading it reachable because it is `pub` — rejected: `pub` on a lib target in a single-crate workspace is not reachability, and asserting attacker-reachable would be the more alarming and equally unfounded claim. Deleting it from the audit because it is only two lines — rejected: AC3.1 names it explicitly and requires a stated verdict. Recommending `#[cfg(test)]` and nothing else — rejected: the recommendation must be actionable, so the row names the gate line. |
| 2026-10-04 | **DISCLOSURE — `devops-ci` truncated Decision log row 17 (`response_body_to_string`) with a mis-anchored edit, then detected it and FULLY RECOVERED it. Row 17 is now byte-complete again; no `security`-authored content was lost.** | The edit intended to *append after* row 17 used row 17's opening cells as its `oldString` anchor, so the replacement consumed row 17's Reasoning and Alternatives columns and left its orphaned tail glued onto the end of the last row this lane added. Because `docs/tickets/TKT-214-signal-rust-safety-audit.md` is **untracked** (`git status --porcelain` → `??`; `git ls-files --error-unmatch` → *did not match any file*), git held no object to recover from — which is why the initial assessment was that the tail was unrecoverable. **That assessment was wrong, and the reason it was wrong is the transferable lesson:** the tail was never destroyed, only *relocated*. A structural check (`python3` asserting every decision row has exactly 4 cells) surfaced the anomaly, and slicing the stray text back out of the host row recovered both columns **verbatim** — 2577 characters, including `security`'s exact phrasing (*"compiled into the library, zero production callers, not attacker-reachable today"*, and the `axum::body::to_bytes(.., 200)` / non-UTF-8 panic reasoning). Row 17 is restored and carries no damage markers. **An interim reconstruction with `⟨TEXT LOST HERE⟩` markers was written first and then removed** once the real text was recovered; that sequencing is disclosed rather than hidden because the intermediate state briefly asserted an unrecoverable loss that turned out to be false. | Presenting the reconstruction as `security`'s words — rejected, and it is the reason the interim state was replaced the moment the real text surfaced: invented text wearing another agent's authority in an append-only log is worse than an admitted gap, because a reader cannot distinguish it from their reasoning. Reverting the file wholesale to the pre-edit state — rejected: it would also discard this lane's entire AC6/AC8/AC7-mechanical block, so a full silent revert is more destructive than the incident. Leaving the truncation unmarked — rejected: an unmarked damaged row in an append-only log reads as complete. **Trusting a structural cell-count check to run on every edited file** — adopted as the general lesson after this row: a Markdown table row whose cell text contains an unescaped `\|` is silently corrupted by any prefix-anchored edit, and a 5-line assertion (`row.count(pipe) != 5`) is what turned a silent data loss into a visible one. Anchoring appends on a peer's row opening — rejected outright; the anchor must be the last line of the preceding block or a unique trailing sentinel. |
| 2026-10-04 | **`devops-ci` owns AC6, AC8(+AC8.1), and the MECHANICAL half of AC7; its Findings are APPENDED as a separate block and no `security`-owned row or section was edited, reordered, or deleted.** | `AGENTS.md` assigns pipelines, enforced gates, and toolchain wiring to `devops-ci`, and this ticket's header names `backend-lead` (test/CI wiring) and `architect` (enforcement posture) as the cross-lane reviewers. Appending rather than interleaving was chosen over inserting into the existing `## Findings` because the two lanes' work is concurrent: an insert-by-anchor edit risks silently truncating a peer's in-flight write, and the session-log/decision-log immutability discipline argues for the same treatment. Where the lanes touch the same lever the appended block **names the overlap and defers the policy call** rather than overriding — AC7-mech.1 explicitly declines to overturn `security`'s AC7.2 `DEFER` and instead supplies the measurement that sharpens it, and AC7-mech.3 records a material correction to AC7.6's reasoning while agreeing with its verdict. | Inserting my sections into the existing `## Findings` in place — rejected: concurrent-write hazard on a shared file, and it would visually interleave verdicts from different owners under one heading, making it unclear which agent stands behind which row. Overriding `security`'s AC7 verdicts where I measured something different — rejected: two lanes measuring the same lever is corroboration, not a licence to edit a peer's ruling; the measurements are recorded side by side and the decision is routed to `architect` as the named reviewer. Omitting the overlapping levers entirely to avoid the conflict — rejected: it would hide that `-D warnings` is green today and that Miri would pass vacuously, both of which change a decision. |
| 2026-10-04 | **AC6 lands VIOLATED, not UNVERIFIED.** `cargo audit` and `cargo deny` are both absent (each proven by `error: no such command`, `exit=101`) and installing them is forbidden for this pass — **but the network is reachable, so the AC's stop line is not triggered**: rung 3 ran against a shallow clone of the real RustSec `advisory-db` at pinned commit `ef6173cb` (1270 advisories), intersected with the 497 `crate@version` pairs from `cargo tree`, with each advisory's `patched`/`unaffected` range evaluated against the `Cargo.lock` resolution. Verdict: 2 VULNERABLE, 5 unmaintained, 131 patched, 3 unaffected. | The AC's stop line exists so that "no scan ran" can never be reported as "no advisories found". That distinction is preserved here **by running the scan by another route rather than by falling back to the stop line** — a hand-rolled comparator is a weaker instrument than `cargo audit`, but it is a real instrument against the real database, and it found two live unpatched findings. Reporting UNVERIFIED here would have been *less* accurate than the evidence supports. The method's limits are stated rather than hidden: it is not the reference implementation and it evaluates only the RustSec DB (no yank check, no git sources, no unmaintained-without-advisory), so a real `cargo audit` remains authoritative and is UNVERIFIED until installed (R18). The tooling blocker and the connectivity question were probed **separately** on purpose: had network also been down, this would have been UNVERIFIED with a blocker, and conflating the two would have hidden that installing one tool would have sufficed. | Recording UNVERIFIED anyway "to be safe" — rejected: it would discard two PROVEN findings, including a `crypto-failure` advisory on a direct TLS dependency, and the three-valued scale exists to report evidence accurately, not conservatively. `cargo install cargo-audit` to get the real tool — rejected: installing packages is outside this pass's authorisation, and the resulting scan would not have been more reproducible than the committed script + pinned DB commit. Checking advisory state from memory or from crates.io release notes — rejected by house rule and by row 10: an uncited advisory claim is worse than a blank. Omitting the two-collision-trap warnings (OpenBao/Redis server vs client crates) — rejected: a later reviewer applying the AGPL OpenBao row to the BSD-3-Clause `redis` crate would manufacture a false ORANGE finding, and a manufactured finding costs credibility exactly like a missed one. |
| 2026-10-04 | **The headline AC6 finding is `rustls v0.23.44` → RUSTSEC-2026-0285 (`crypto-failure`, CVSS `AV:N/AC:L/PR:N/UI:N/S:U/C:L/I:N/A:N`, published 2026-09-14, `patched = [">= 0.23.45"]`), and the remedy is a `Cargo.lock` bump with no manifest change. Proposed as follow-up R15 at P1.** | `Cargo.toml:18` declares `rustls = { version = "0.23.38" }`, which is a **caret** requirement that already permits the patched 0.23.45 (verified present and not yanked via the crates.io sparse index), so the entire cause of the vulnerability is a stale lockfile. There is exactly **one** `rustls` in the graph and all eight consumer paths route through it — including the OpenBao transit-HMAC path, so the finding is not confined to incidental email or Redis TLS. P1 rather than the P4 header because row 2's band for P4 assumes *no live exposure*, and a public unpatched advisory on a crypto service's TLS library is live exposure by the plainest reading; this is the re-level Decision log row 2 asked for. Severity is stated at RustSec's own level, not inflated: the transcript is still authenticated so a network-position attacker cannot alter or complete a handshake — the defect is protocol-strictness failure, not plaintext-key compromise. | Reporting it as critical/RCE — rejected: the advisory's own impact text rules that out, and inflating it would make the finding easier to dismiss wholesale. Folding it into a general "dependencies should be audited" recommendation — rejected: a specific, one-line, zero-manifest-change remedy is strictly more actionable than a platitude, and burying it would waste the only PROVEN live finding in AC6. Recommending a manifest change (`=0.23.45`) — rejected: `^0.23.38` already admits the fix; an exact pin would add a maintenance chore and block future patches for no gain, which is the opposite of the lesson. Treating it as an AC7 finding — rejected: it is a dependency-state fact, owned by AC6; AC7 is about whether a machine could have caught it, which is AC8. |
| 2026-10-04 | **AC8's `project.json` change is a FOLLOW-UP ticket, not this one — and wiring `project.json` is explicitly NOT claimed to make the crate CI-gated.** | Four independent reasons, any one sufficient: (1) Decision log row 4 makes it a non-starter — this ticket edits no `project.json`, and AC8's own text is written for exactly this outcome ("the recommendation itself satisfies this AC — the follow-up ticket need not exist for AC8 to pass"); (2) the `test` gate would land **red** (48/2) for a cause owned by a different in-flight lane, so landing it here would make the audit appear to break the build and would couple its commit to someone else's unfinished work; (3) it is not one change but three linked ones (`project.json` + a CI provider + branch protection), and landing only the first is precisely the half-measure that makes AC8 *look* satisfied while nothing is enforced — the failure mode the AC exists to prevent; (4) the audit's own close is blocked on a runner existing, which argues for cutting a named unblock ticket, not for inlining the unblock into the audit. The non-claim about CI is recorded as a first-class part of the finding because the most dangerous misreading of AC8 is "wire the targets and the crate is now gated": an Nx target nothing invokes is an `nx:noop` with better ergonomics, and with zero CI configuration in the repo the guarantee degrades to "a developer who remembers to run it gets a real answer" — a process control, not an enforced gate. | Implementing it in this ticket "since the recommendation is already written" — rejected: an auditor editing the system under audit destroys the independence of every verdict it issues, and row 4 exists precisely to prevent that. Landing `project.json` alone and calling AC8 done — rejected: it converts three green lies into three honest signals (necessary) while leaving enforcement at zero, which if reported as "CI-gated" would be a false claim of the exact kind this audit exists to catch. Deferring the whole AC to "a CI ticket someday" — rejected: AC8 requires a concrete named change; vagueness is what produced `nx:noop`. Proposing `@nx/cargo` — rejected: it is not installed, and adopting a new dependency triggers the licence-first flow, whereas `nx:run-commands` is a proven built-in in the installed `nx@23.2.0` with no new surface. |
| 2026-10-04 | **The recommended `signal:lint` gate is `cargo clippy --locked --all-targets -- -D warnings`, and specifically NOT `-W clippy::pedantic`; the `inputs` override in the same JSON is treated as part of the fix, not an optimisation.** | Every lint set was measured rather than assumed, and the measurement inverted the intuitive answer. `-D warnings` is **already green (exit 0)** — the crate has zero rustc and zero default-clippy diagnostics across `--all-targets` — so it is a gate at zero burn-down. `pedantic` produces 111 diagnostics of which **165 of 212 (78%) are documentation and style** (`missing_errors_doc` 76, `doc_markdown` 65, `must_use_candidate` 24, `default_trait_access` 16), and as a `-D` gate it is **red on day one with 107 errors**. A gate that is red on arrival gets disabled or blanket-allowed within a week, which is a worse outcome than no gate: it produces a permanently-red check that everyone learns to ignore. The `inputs` override earns its place on two measured facts: `apps/signal` has **9,647** files under `projectRoot` of which **9,601 (99.5%) are under the 4.2 GB `target/`**, so the default input hashes build artefacts and every build invalidates the lint cache; and `nx.json`'s `"sharedGlobals": []` means the **repo-root `Cargo.toml`, `Cargo.lock`, and `rust-toolchain.toml` are not cache inputs at all**, so changing the toolchain pin or the lockfile would serve a stale Nx cache hit — a correctness bug for a cargo gate, not a performance one. `production` is deliberately avoided because it excludes `*.spec\|test.*`, which would drop `src/**`'s `#[cfg(test)]` modules and the whole `tests/` tree from the hash — exactly where the `undocumented_unsafe_blocks` findings live. `--locked` is included because `cargo metadata --locked` already exits 0, making it enforceable today, and because a lockfile nothing treats as authoritative is what let `rustls` drift into a vulnerable version. | Blanket `clippy::pedantic` — rejected on the measured 78%-noise figure; it maximises diff size while minimising signal. `clippy::all` — rejected: measured **identical** to pedantic (111), so it adds cost and no coverage. `-W clippy::nursery` / `cargo` / `unwrap_used` / `expect_used` / `panic` — deferred, not rejected: they are 26/65/76/125/11 diagnostics respectively, and the last three duplicate AC3's triage which `security` owns; adopting them here would pre-empt another lane's finding. Leaving `inputs` at the workspace default — rejected on the two measurements above. Using the `production` named input for speed — rejected: it would silently exclude the test code from the gate that most needs linting. `cargo check` instead of `cargo clippy` for `lint` — rejected: `clippy` is a strict superset here (zero extra diagnostics today, 111 available), so it dominates for free. |
| 2026-10-04 | **`cargo test` is runnable in a clean environment with no live venue, so the `test` gate needs neither feature-gating nor a target split; the only environmental requirement is loopback bind permission.** | Determined by reading every test region and then executing the suite, not by assuming. `tests/openbao_readonly_scope.rs` documents itself as performing no network I/O and reads `src/auth/openbao.rs` off disk; `openbao.rs`'s 8 tests assert URL parsing and fail-closed `None` on absent/blank tokens with no `TcpStream` and no `Client::execute`; `records.rs` asserts `from_env().is_none()` and builds clients pointed at `127.0.0.1:9` with no dial; `opaque.rs` and `service.rs` are pure in-process `TestClient`/`RpcTestClient` calls; `token.rs` has zero infra references. All 3 integration tests and 48 of 50 lib tests passed unaided. This was the AC's flagged risk case — "determine whether `cargo test` is even runnable in a clean environment" — and the honest answer is that the risk did not materialise, so the correct response is the simplest wiring rather than the elaborate one. Splitting or feature-gating on a premise that turned out to be false would add permanent configuration burden to defend against a problem nobody has. The one real dependency is `health.rs` binding `127.0.0.1:0` and issuing a real `reqwest::get`, which a network-isolated CI sandbox would deny — recorded as a **CI runner** requirement, because solving a sandbox policy in a Cargo feature flag would be the wrong layer. | Assuming a venue was needed because the service talks to OpenBao/Redis/NATS in production — rejected: production wiring says nothing about test wiring, and reading it that way would have produced a needless `--features`/skip split. `#[ignore]`-ing the socket tests to make the gate green — rejected: that is exactly the "quarantine to make the check pass" pattern that destroys a gate's value; 5 passing loopback tests are evidence, not noise. Recommending a live-venue fixture for `openbao.rs` — rejected as out of scope: the existing tests deliberately assert configuration parsing without connecting, which is the better design for a unit gate. |
| 2026-10-04 | **The `test` gate is VIOLATED on the current working tree (48 passed / 2 failed) and UNVERIFIED on committed `main`; the cause is another lane's uncommitted `token.rs`/`service.rs` work, not a committed regression, and this ticket does not report it as one.** | Established by three independent probes rather than one. (1) The same two tests fail identically under the default multithreaded harness **and** under `--test-threads=1` (15 s vs 91 s), which rules out a parallelism race as the cause. (2) They fail **in isolation** (`--exact`, `0 passed; 2 failed; 48 filtered out`), so no other test interferes. (3) `git diff` shows both implicated files are dirty, and the diff contains the mechanism: `for_tests()` now constructs its issuer via `AssertionIssuer::from_signal_assertion()`, whose entire body in the dirty `token.rs` is comments ending in an unconditional `None` — so the service has no issuer and both assertion-issuing tests get `Unauthenticated`. The committed baseline is reported UNVERIFIED because establishing it requires `git stash`/`reset`/`checkout`, each of which would destroy another lane's uncommitted work under a standing instruction; the audit does not get to spend another lane's work to improve its own report. This row **corroborates `security`'s AC3.11 and Decision log row 15 from a separate pass** — same 48/2, same attribution — which is the strongest form of evidence available here. | Reporting the 2 failures as a committed regression — rejected: it would file a false defect against committed code and send an implementer hunting a bug that is in someone else's unmerged draft. Reporting the suite as green — rejected: it is measurably red, and "48 passed" invites exactly the "CI is green" claim under test. Stashing to obtain a clean baseline — rejected: destroys another lane's uncommitted work; the caution is explicit and the cost is irreversible. Attributing the failure to the `unsafe` env-var race — rejected: the `--test-threads=1` run rules it out, and it is the tempting misdiagnosis precisely because two `service.rs` tests sit next to env-mutating `opaque.rs` tests. Silently dropping the failure because it is "not mine" — rejected: an audit that omits a red suite because the cause is inconvenient is not an audit. |
| 2026-10-04 | **`#![deny(warnings)]`: the measured burn-down is exactly ZERO, and this row deliberately does NOT overturn `security`'s AC7.2 `DEFER`.** | I ran `RUSTFLAGS="-D warnings" cargo check -p signal --all-targets` (exit 0), plain `cargo check --all-targets` (0 diagnostics), and `cargo clippy --locked --all-targets -- -D warnings` (exit 0) — the crate is clean under both rustc's and clippy's default lint sets across lib, both `#[cfg(test)]` regions, `src/bin/main.rs`, `tests/`, and `examples/`. Because "zero" is the number most easily produced by a silently-ignored flag, I validated the method with a **control** first: a scratch crate outside the workspace carrying two known warnings fails with exit 101 under the same `RUSTFLAGS`, proving the flag fires. `security`'s `DEFER` rests on *"marginal safety small, fragility large"* — that a whole-group `deny` promotes any future warning, including a dependency's deprecation notice, to a build break. **That reasoning is sound and is not disputed here.** The measurement adds two things that sharpen the choice instead of reversing it: the burn-down is not "small" but zero, so neither ADOPT-now nor DEFER costs anything to *land* — the whole question is which future breakage profile is acceptable, which is a policy call for `architect`; and the **command-line form and the crate-attribute form are not equivalent**, which the AC7 verdict table does not distinguish. `-D warnings` on the clippy invocation already covers `--all-targets`; a crate-level `#![deny(warnings)]` in `src/lib.rs` governs only that crate and does **not** reach `src/bin/main.rs`, the `tests/` integration target, or `examples/`. So `security`'s preferred *manifest* form (`[lints.rust] warnings = "deny"`) is the correct shape for full coverage, and the clippy flag in the AC8 gate is independently sufficient to make the gate real today. | Overturning `DEFER` to `ADOPT` on the strength of a zero count — rejected: a zero count says the fix is free to land, not that whole-group `deny` is the right long-term policy; conflating "cheap now" with "correct policy" would be reasoning past my lane. Overturning `DEFER` to `REJECT` — rejected: the fragility argument stands on its own and I have no measurement that rebuts it. Leaving the disagreement implicit by only recording my number — rejected: two lanes' verdicts on one lever with no stated relationship is how a reader ends up implementing the weaker one without knowing why. Recording only the count with no recommendation — rejected: AC7 requires an explicit ADOPT/REJECT/DEFER token, and a bare measurement is not a verdict. |
| 2026-10-04 | **`-W unsafe_op_in_unsafe_fn` is REJECT as a requirement: it is already the edition-2024 default, and it is additionally a structural no-op on this crate because the unsafe surface is `unsafe {}` blocks inside safe fns, not `unsafe fn` bodies.** | Independently reproduced `security`'s Decision log row 14 / AC7.3 with a scratch crate outside the workspace on the pinned toolchain: edition 2024 with no attributes and no flags emits `warning[E0133]` carrying rustc's own note *"`#[warn(unsafe_op_in_unsafe_fn)]` (part of `#[warn(rust_2024_compatibility)]`) on by default"*. So adding `-W` is noise implying a gap that does not exist. The **additional, unmeasured-by-either-lane point** is the second half: `RUSTFLAGS="-D warnings" cargo check -p signal --all-targets` yields **zero** diagnostics, which means `apps/signal` contains no `unsafe fn` whose body performs an unsafe operation. The lint governs `unsafe fn` *bodies*; this crate's 14 unsafe blocks are `unsafe { }` blocks inside **safe** functions, a shape it cannot see at all. That reframes the whole lever: the lint that actually governs this crate's unsafe surface is `clippy::undocumented_unsafe_blocks`, measured at 11 diagnostics and independently corroborated by `security`'s count of 11 — so that, not `unsafe_op_in_unsafe_fn`, is where enforcement effort belongs. Recorded as a mechanical observation only; whether to `forbid`/`deny` `unsafe_code` remains `security`'s and `architect`'s call. | Recording only "already default" — rejected: true but incomplete; it invites a reader to adopt the flag for coverage when the flag provides none on this crate's shape, which would be an expensive no-op mistaken for a control. Recommending `-W unsafe_op_in_unsafe_fn` because the brief implied edition 2024 makes it an error — rejected: verified `warn`-by-default, not error; asserting "already an error" would have skipped a lint that is in fact enforced nowhere. Treating the zero-diagnostic result as evidence that no `unsafe` exists — rejected: it is evidence about `unsafe fn` bodies specifically; the 14 `unsafe {}` blocks are unaffected by it, and conflating the two would erase AC1's entire subject. |
| 2026-10-04 | **Miri is recorded NOT ATTEMPTED with its exact blocker, and is additionally ruled DEFER on the grounds that it would pass these 14 blocks VACUOUSLY — a materially worse outcome than refusing, and a CORRECTION to `security`'s AC7.6 reasoning.** | Not run, and not installable under this pass's authorisation: `cargo +nightly miri --version` → `error: 'cargo-miri' is not installed for the toolchain 'nightly-x86_64-unknown-linux-gnu'`, `exit=1`; `~/.cache/miri` does not exist, so no Miri sysroot has ever been built. `~/.cargo/bin/cargo-miri` is only a rustup shim. Recorded as NOT ATTEMPTED / `verify` — never "miri passed", never "miri not needed". The **correction** matters more than the blocker. `security`'s AC7.6 concludes Miri "cannot execute foreign functions, so it would report the FFI as unsupported". Per Miri's own README, that is wrong in the direction that matters: Miri replaces host access with deterministic interpreter-side fakes, *"such as gathering entropy …, **environment variables**, and clocks"*, so it would **not** refuse `set_var`/`remove_var` — it would **model** them and **pass**. And because Miri's env is a Rust-side map rather than libc `setenv`, it structurally **cannot** reach the C-level `getenv` race that is the entire reason `std::env::set_var` is `unsafe`. So Miri here yields a green check **unable to distinguish a sound discipline from an unsound one** — the silent form of "asserting miri coverage to make AC7 look complete", which the Risks section names, and harder to catch than a loud refusal because nobody investigates a pass. Two supporting facts: Miri does not support networking and **aborts the machine** on the first unsupported foreign call rather than skipping, so `health.rs`'s real `TcpListener::bind` would halt the whole suite before later tests run; and Miri's own docs state it "cannot ensure that your code is sound", testing one of many possible executions. Verdict DEFER, and do not spend the component install here — it is the right tool for algorithmic unsafe (crypto, buffers, state machines) and the wrong tool for FFI-adjacent env mutation. | Recording it as "not attempted, tool unavailable" and stopping — rejected: that leaves the next reader free to install miri, get a green run, and record it as coverage for the one finding AC1.2 most needs help with. Repeating `security`'s "would refuse" framing — rejected: it predicts a loud failure where the real behaviour is a silent pass, so it understates the risk in the direction that matters. Installing the nightly component — rejected: the Prereqs forbid it, and the resulting check would not have been more informative. Recommending miri as the tool for AC1.2 — rejected in favour of the tools that can actually reach a C-level `getenv` race: `loom`, or a dynamic detector (TSAN / valgrind / `LD_PRELOAD` `getenv` interposer — already carried as `security`'s R14). Citing my own `--test-threads=1`-vs-default diff as settling AC1.2 — rejected: it produced no divergence, which is one clean data point and not a proof; per row 15 a green run never upgrades an `unsafe` block's grade. |
| 2026-10-04 | **`rust-toolchain.toml` (`channel = "stable"`, floating, 2 lines, repo root) is VIOLATED as a supply-chain posture for a crypto crate; recommend a pinned channel + `components = ["rustfmt","clippy"]` + `--locked`, which is enforceable today because `cargo metadata --locked` already exits 0.** | Four measured gaps, each with a distinct mechanism rather than a generic "reproducibility" complaint. (1) **Silent compiler drift invalidates verdicts by expiry**: "0 warnings under clippy 1.94.0" and "48 tests pass" are statements about *a* compiler, and a floating channel lets them lapse with nobody deciding they should — for a crate doing OPAQUE PAKE and transit HMAC, compiler-generated code sits inside the trust boundary of the very operations AC5 audits. (2) **The lint gate is unpinned**: nothing guarantees clippy is present or which version runs, so the AC8 gate's meaning drifts with the channel; worse, if a future stable changes clippy's *default* lint set, a gate green at 0 diagnostics can go red — or, invisibly, a gate that was red goes green because a default lint was removed — and neither shows up in a diff. (3) **`Cargo.lock` is committed but not enforced**: zero cargo `--locked`/`--frozen` anywhere in the repo (the only `--frozen` is `uv sync --frozen` in the Python AI Dockerfile), and F-AC6-1 is the concrete proof of the cost — `rustls` sat at a vulnerable `0.23.44` while the patched `0.23.45` was available *inside the existing `^0.23.38` requirement*. A committed lockfile is safe only if something reads it as authoritative. (4) **No MSRV and no components declared** (zero `rust-version` in any manifest), so a dependency's MSRV bump breaks the build unpredictably and clippy's presence is luck rather than configuration — on a machine where clippy happened to be installed. Recorded with its strongest counter-argument, because the honest synthesis is not "pin and stop": floating `stable` is legitimate for an application and buys automatic access to compiler fixes (including the class of fix that made `unsafe_op_in_unsafe_fn` a default), while a hard pin means security updates arrive only when a human remembers. **The recommendation is therefore a pin plus a scheduled bump** on the cadence the repo already keeps for licence rows — a floor that moves on purpose rather than a ceiling that rots. | Leaving `stable` floating — rejected: for a crypto crate the cost is silent, and the repo already pins licences and `valkey-go` exactly, so the toolchain is the odd one out. Pinning without a bump cadence — rejected: that trades one supply-chain risk (drift) for another (staleness), and staleness is the one that silently keeps a CVE. Pinning to `nightly` to get miri — rejected: nightly for a production auth service is a materially larger risk than a floating stable, and miri would not decide AC1.2 anyway. Recommending `--frozen` instead of `--locked` — rejected: `--frozen` also forbids network access, which would break a first-time dependency fetch; `--locked` is the correct assertion ("the lockfile is authoritative") without that side effect. Treating the missing CI as the whole supply-chain finding — rejected: CI absence (AC8.2) and toolchain float are independent defects; fixing CI does not make a build reproducible, and pinning does not create a gate. |
| 2026-10-04 | **Supervisor verification pass: the audit's four load-bearing claims are independently reproduced, and the AC3 pass bar's own count of 7 production occurrences is SUPERSEDED as 9.** | I re-ran the decisive checks myself rather than relaying either lane's summary. (1) **The red suite is real and I reproduced it**: `cargo test --locked --lib` → `48 passed; 2 failed`, failing at `service.rs:445` and `service.rs:574` with `Unauthenticated`, matching row 15's 48/2 from a separate pass. (2) **The `records.rs:131` SAFETY comment is falsified**, read directly: its parenthetical *"service tests use the env-free constructor"* is contradicted by the uncommitted diff, where `for_tests()` now calls `AssertionIssuer::from_signal_assertion()`, whose body in the dirty `token.rs:180-203` is entirely comments ending in an unconditional `None`. (3) **The `clippy::undocumented_unsafe_blocks` count is exactly 11**, re-measured after `touch src/lib.rs` to defeat the cached result, and the twelfth `warning:` line is the `generated 11 warnings` summary — which is why a naive line-count reports 12. (4) **`rustls 0.23.44` is genuinely inside the vulnerable range**: confirmed in the repo-root `Cargo.lock` (which is a two-member workspace lock, `members = ["apps/signal", "apps/parser"]`, so any bump is a cross-crate change), and RUSTSEC-2026-0285 fetched first-hand from rustsec.org — `patched >= 0.23.45`, `unaffected < 0.23.13`, CVSS 5.3 MEDIUM. The **AC3 pass-bar correction** supersedes the "7 production occurrences" figure carried in the AC3 text and in rows 5–7: the gate line used to split production from test code was `src/token.rs:205`, which is a **`///` doc comment containing the text `#[cfg(test)]`**, not a gate — the real gate is at `src/token.rs:255`, so `token.rs:242` **is** production-compiled and the true count is **9**. My own earlier recon made exactly this error, which is why it is recorded as a supersession rather than a silent fix: the AC text is left standing and the corrected count is carried here. | Relaying the lanes' numbers as my own verification — rejected: both lanes' summaries were already mutually corroborated, so re-reading them would add nothing; the value was in executing the commands. Correcting the AC3 pass-bar text in place to say 9 — rejected: an AC silently edited to match its own result cannot be audited later; the correction belongs in an append-only row that names what it replaces. Reporting the 2 red tests as a committed regression — rejected for the reason in row 15, and independently re-confirmed: `git diff` shows the mechanism is in uncommitted work. Closing the ticket with the ACs as-written and the 7-vs-9 discrepancy unresolved — rejected: an audit whose headline triage number is known-wrong cannot be marked done, even though the discrepancy does not change any verdict (both counts were fully triaged). |

## Acceptance criteria

<!-- AC STANDARD (2xx+): one checkable outcome per leaf, each with its own runnable pass bar.
     AC1–AC8 are the audit's eight required assertions; the lettered sub-checks beneath
     each are the checkable leaves (compound ACs split per rule 1). Pass bars name the
     exact command/probe and its expected result. No AC may require a manual user check. -->

- [x] **AC1** — Every `unsafe` block in hand-written code is enumerated by `file:line` with a written justification and a verdict on whether its safety invariants actually hold. Pass bar: the Findings section carries a table whose row count equals the number of `unsafe {` blocks returned by `rg -n 'unsafe \{' apps/signal/src apps/signal/tests apps/signal/examples -g '*.rs' | wc -l` (**baseline: 14**), with **zero** unenumerated rows. Each row states, per block: precondition, aliasing, lifetime, init-before-read, panic-freedom, and no-unwind-across-FFI — N/A permitted per property, but never silently omitted.
  - [ ] AC1.1 — The enumeration includes the three `opaque.rs` blocks at 1133, 1144, 1153 that the opening recon omitted. Pass bar: `rg -n 'unsafe \{' apps/signal/src/auth/opaque.rs` returns 8 lines and all 8 appear in the AC1 table.
  - [ ] AC1.2 — Each block's verdict addresses whether the env-mutation discipline holds under `cargo test`'s **default multithreaded** harness, given that `set_var`/`remove_var` are `unsafe` because concurrent `getenv` is a C data race. Pass bar: the AC1 table has a per-block column stating the serialization mechanism relied upon (`openbao.rs` `env_lock()` mutex, `records.rs` by-inspection claim at :131, `opaque.rs` single-var discipline) and whether it is sound under parallelism — with `UNVERIFIED` used where a proof would require running the suite, per Decision log row 1.
  - [ ] AC1.3 — The `records.rs:131` SAFETY comment's claim that "no other test reads it" is checked against the actual test set rather than accepted. Pass bar: `rg -n 'CSPRNG_CORE_RECORD_ENDPOINT' apps/signal/src apps/signal/tests` output is quoted into the Findings section with a stated verdict on the claim.
- [x] **AC2** — Each `unsafe` block is classified **SAFE / UNSOUND-CANDIDATE / VIOLATED** with evidence. Pass bar: every AC1 row carries exactly one of the three classifications, and each non-SAFE classification cites the specific invariant that fails — a bare label with no invariant named fails this AC.
- [x] **AC3** — Every `unwrap`/`expect`/`panic!` is triaged: reachable from untrusted input? reachable in a request/task path where a panic causes a crash or a resource leak versus an isolated unit-test panic? Concrete remediation or a documented, justified accept. Pass bar: the Findings section carries a triage row for each of the 7 production occurrences listed in the Verified baseline table, plus a stated per-file accounting proving the remaining 159 are all inside `#[cfg(test)]` — `rg -n '\.unwrap\(\)|\.expect\(|panic!\(' apps/signal/src` split at each file's `#[cfg(test)]` gate line reproduces 7 production lines. No row may be left blank, and no row may say only "acceptable".
  - [ ] AC3.1 — `src/controllers/health.rs:40-41` (`response_body_to_string`, a `pub fn` above its `#[cfg(test)]` gate at :44) has a stated reachability verdict naming its callers. Pass bar: `rg -n 'response_body_to_string' apps/signal` output is quoted into the Findings section, and the row states whether any caller is on a request path.
  - [ ] AC3.2 — `src/initializers/initialize_grpc_server.rs:74` (`.unwrap()` on `serve_with_shutdown(..).await`) has a stated blast-radius verdict covering what a panic there does to the server's shutdown path. Pass bar: the row names the failure mode and whether it is a clean shutdown-error or a mid-shutdown crash.
  - [ ] AC3.3 — `src/auth/service.rs:113` (`panic!` in `AuthService::new()`) is triaged against its existing documented rationale (TKT-162 fail-closed boot panic) rather than re-litigated from scratch. Pass bar: the row either accepts it citing the TKT-162 rationale, or records a contradicting finding with its own evidence.
- [x] **AC4** — Secret-hygiene audit for the auth/token/opaque modules: zeroize coverage, no secret in `Debug`/`Display`/error strings/logs, no secret in `Clone`. Pass bar: the Findings section has one row per secret-bearing type across `apps/signal/src/auth/**` and `apps/signal/src/token.rs`, each with a verdict per the four properties. Every claimed leak cites `file:line`; every type **without** zeroize coverage states so explicitly rather than being omitted.
- [x] **AC5** — Crypto-correctness review of the OPAQUE and OpenBao transit paths against the pinned upstream versions, with source-URL citations for every material claim. Pass bar: the Findings section covers the OPAQUE path (`apps/signal/src/auth/opaque.rs`, `opaque-ke 4.0.0` + argon2) and the transit path (`apps/signal/src/auth/openbao.rs`, `openbao =2.1.8`), addressing constant-time behavior, KDF parameters, nonce/IV handling, and RNG source. Every material claim carries a URL resolving to the **pinned** version; anything not confirmable from a cited source is tagged `verify` and is not asserted (Decision log row 10). A bare claim with no URL fails this AC.
- [x] **AC6** — Dependency advisory scan reported, and the licensing posture recorded per `docs/architecture/license-policy.md`. Pass bar: the Findings section carries the advisory-scan output (`cargo audit` if available, else `cargo deny`, else a manual `cargo tree` review with the blocker stated), plus a `cargo tree` note on the two direct-pin crates. Licensing is recorded against `docs/architecture/license-policy.md` for every direct dependency. **If no advisory tool is available and no network is reachable, this AC lands `UNVERIFIED` with the exact blocker recorded — it must never read as "no advisories found"** (Prerequisites stop line).
  - [ ] AC6.1 — TKT-133's ACCEPTED dual-TLS-provider footprint (ring + aws-lc-rs, `apps/signal/Cargo.toml:41-45`) is recorded as an accepted prior decision and **not** re-raised as a new finding. Pass bar: the licensing/advisory section cites the TKT-133 decision and carries no finding against it.
- [x] **AC7** — A recorded verdict on whether a mechanically-enforceable safety posture is adopted. Pass bar: the Findings section records an explicit **ADOPT / REJECT / DEFER** verdict, with reasoning, on each of: crate-level `#![forbid(unsafe_code)]` versus `deny(unsafe_code)` + `#[allow(unsafe_code)]` on justified blocks; `#![deny(warnings)]`; `-W unsafe_op_in_unsafe_fn`; clippy lint groups (especially `clippy::undocumented_unsafe_blocks`, `clippy::missing_safety_doc`); and miri viability for the unsafe blocks. A verdict with no ADOPT/REJECT/DEFER token fails this AC. If miri was not attempted, it is recorded as **not attempted** and tagged `verify`, never as "miri passed" or "miri not needed".
- [x] **AC8** — A recommendation on replacing `nx:noop` for the signal `lint`/`test` targets with real `cargo` execution, including whether that belongs in this ticket or a follow-up. Pass bar: the Findings section names the concrete change (which target, which `nx:run-commands` command, which `cargo` subcommand) and states explicitly **this ticket** or **follow-up**, with reasoning. Consistent with Decision log row 4, the recommendation itself satisfies this AC — the follow-up ticket need not exist for AC8 to pass, and its absence is not grounds to leave AC8 open.
  - [ ] AC8.1 — The recommendation states what `nx run signal:lint` and `nx run signal:test` would newly guarantee, and names the CI consequence given that **no CI configuration exists anywhere in the repo**. Pass bar: both statements are present in the Findings section.
- [x] **AC9** — The prioritized remediation plan names every finding requiring a code change, each with a proposed lane and a proposed priority. Pass bar: the remediation plan is a table whose rows cover every AC3/AC4/AC5/AC6/AC7 finding graded non-clean, each with lane + proposed priority; PM cuts the ticket numbers at close. An unnamed remediation row is a failed row.

## Verification

> **SUPERSEDED IN PART — 2026-10-04, post-audit.** The paragraph immediately below describes the
> **ticket-creation pass only** and is retained verbatim as the record of that pass. It is now
> **false as a statement about this ticket's evidence**: cargo commands *were* executed during the
> audit, and the current evidence is the block below it. Read the newer block; do not act on the
> older one.

Recon only — **read-only `rg` / `wc` / `ls` / `sed` probes against the live tree on 2026-10-04.** No cargo build, test, clippy, miri, or advisory scan was executed in the ticket-creation pass, so **no compile, test, lint, or advisory result exists for this ticket yet**; every "PASS"-shaped statement in an AC above is a *required assertion*, not an observation.

Probes run, all against the live tree:

- `ls docs/tickets/` — highest existing ticket is **TKT-213**; **TKT-214 free**, so this ticket is TKT-214.
- `rg -n 'unsafe' apps/signal/src apps/signal/tests apps/signal/examples -g '*.rs'` — 16 token occurrences: 14 `unsafe {` blocks + 2 prose mentions (`src/token.rs:102`, `src/token.rs:333`). Per-file nearest-preceding `#[cfg(test)]` / `mod tests` located for all 14; every one falls inside a test module.
- `sed -n` on `src/auth/records.rs:110-200`, `src/auth/openbao.rs:340-410`, `src/auth/opaque.rs:510-535,1120-1160` — read the surrounding source directly to confirm the blocks are env-var save/restore in test setup/teardown, and read the existing SAFETY comments.
- `rg -o` per pattern for `.unwrap()` (58), `.expect(` (100), `panic!(` (8) across `src/ tests/ examples/`; then split by each file's `#[cfg(test)]` gate to isolate the 7 production occurrences, each read in context (`service.rs:100-125`, `initialize_grpc_server.rs:50-78`, `health.rs:30-43`).
- `rg -c '#\[(tokio::)?test\]' apps/signal/src apps/signal/tests` — 50 in `src/**` (6 files), 3 in `tests/`.
- `rg -n 'todo!|unimplemented!|transmute|static mut|from_raw_parts|unreachable!'` — zero matches.
- `cat apps/signal/src/lib.rs` (15 bare `pub mod` lines, no lint attributes), `apps/signal/project.json` (build/lint/test all `nx:noop`), `rust-toolchain.toml` (repo root, 3 lines, `channel = "stable"`), `apps/signal/Cargo.toml` + repo-root `Cargo.toml` (workspace, `members = ["apps/signal", "apps/parser"]`; **no** `[lints]`, **no** `[workspace.lints]` — zero `lints` matches in either).
- CI candidates checked and **all absent**: `.github`, `.gitlab-ci.yml`, `.circleci`, `.drone.yml`, `.woodpecker`, `.woodpecker.yml`, `.drone`, `.buildkite`.
- `wc -l` on all 14 in-scope files → 3826, plus ~5 lines across the three 1–3 line `mod` files ≈ 3831 hand-written lines.
- `rg -n` on `apps/signal/Cargo.toml` for the dependency pins cited above, including the TKT-133 dual-TLS comment at `:41-45`.

Not run, and why: every cargo-family tool was out of scope for a ticket-creation pass (`docs/house-rules.md` hard rule 5 — no CLI tool or process without explicit direct user instruction; the instruction here authorized read-only recon). So the crate's **compile state, test results, clippy output, advisory state, and miri viability are all UNVERIFIED** and are the audit's first job.

## Risks / open questions

- **The audit must not inherit the brief's framing.** Three claims in the originating recon were false (rows 5–7). Any subagent handed the original framing — "13 unsafe blocks in crypto primitives and secret buffers", "no unit tests in `src/**`", "166 panics in an auth service" — will audit the wrong things. Findings section should be built from the Verified baseline table above, not from the brief.
- **The genuine soundness question is narrow and easy to under-rate.** 14 test-only `unsafe` env-var blocks look harmless and mostly are disciplined, but `records.rs:131`'s SAFETY comment rests on a by-inspection claim about what other tests read, under a harness that runs tests in parallel by default. Whether that is sound is a real question and may be the audit's only genuine soundness finding. It should not be waved through because the code is test-only.
- **`cargo test` has apparently never been run by anything.** AC1.2's parallelism question may be unanswerable without first establishing a green baseline run — and a green baseline cannot be assumed either, since nothing has ever executed this suite. If AC1 needs a run to be decidable and the run is red for unrelated reasons, record it as a finding in its own right (the enforcement gap producing unverified safety), not as a blocked AC.
- **Priority tension on AC8.** The `nx:noop` finding is P5-shaped (build/CI enablement, no product behaviour change) while the ticket is P4. If the audit concludes the enforcement gap is the dominant risk, that is a case for a **new dated decision row re-leveling a named follow-up to P5 or higher-priority-per-its-own-band** — never a silent retype of this ticket's header.
- **The `miri` limb of AC7 may be permanently UNVERIFIED.** Miri cannot run most `unsafe` that wraps FFI into C (`setenv`), so "miri validates these blocks" is likely false. Recording that honestly is the correct outcome; asserting miri coverage to make AC7 look complete is not.
- **Advisory scan may be UNVERIFIED** (Prerequisites stop line). The failure mode to avoid is "no advisories found" standing in for "no scan ran" — these are different claims and only one of them is safe to act on.
- **`docs/tickets/` is prettier-ignored** (`.prettierignore`, following damage `039df19` / `1930d94` / `c32d5e6`). This file is committed unformatted by design; never run a formatter over it, because a reflowed decision table is a broken table.
- **Open question for the user:** does the enforcement gap (no `[lints]`, `nx:noop` on all three targets, zero CI) warrant its own ticket ahead of the audit's remediation, given that the audit's findings will be unverified-by-construction until a runner exists? AC8 asks the audit to rule; this ticket does not pre-commit.

### Post-audit evidence (2026-10-04) — supersedes the ticket-creation-pass note above

**Compile / lint / test — executed, results recorded:**

| Command | Exit | Result |
| --- | --- | --- |
| `cargo clippy --locked --all-targets -- -D warnings` | **0** | **zero diagnostics** across lib, both `#[cfg(test)]` regions, `src/bin/main.rs`, `tests/`, `examples/` |
| `cargo clippy --locked --all-targets -- -W clippy::undocumented_unsafe_blocks` | 0 | **11** diagnostics — the enforcement lever for AC7; re-measured after `touch src/lib.rs` to defeat the cached result. A 12th `warning:` line is the `generated 11 warnings` summary, so a naive `rg -c 'warning:'` reports 12. |
| `cargo test --locked --lib` | **101** | **48 passed / 2 failed** — `auth::service::tests::registration_login_round_trip_through_rpc_issues_assertion` (`service.rs:445`) and `auth::service::tests::replayed_finish_rejected_generically` (`service.rs:574`), both `Unauthenticated`. Fails identically under `--test-threads=1` and in isolation, so **not** an `unsafe` parallelism race. Cause is in another lane's **uncommitted** work (`for_tests()` → `from_signal_assertion()`, whose dirty body ends in an unconditional `None`). Committed baseline **UNVERIFIED** (establishing it needs `stash`/`checkout`, which would destroy another lane's work). |
| `cargo test` (integration) | 0 | **3 passed / 3** — needs **no live venue**: no network I/O, `openbao.rs` asserts URL parsing without connecting, `records.rs` uses `127.0.0.1:9` undialed. Only `health.rs` binds a real loopback socket. AC8 therefore needs no feature-gating or target split. |
| `cargo metadata --locked` | 0 | lockfile is currently consistent — the prerequisite for recommending `--locked` is already met |
| `cargo miri` | — | **NOT ATTEMPTED** — `cargo-miri` not installed for `nightly`; `~/.cache/miri` absent. Tagged `verify`; see Decision log rows 22–23 for why it would pass these blocks *vacuously*. |
| `cargo audit` / `cargo deny` | 101 | **both absent** (`no such command`). AC6 was completed by hand against a shallow clone of `advisory-db` @ `ef6173cb` (1270 advisories) intersected with 497 `crate@version` pairs. Method is **not** the reference implementation — a real `cargo audit` stays authoritative and UNVERIFIED until installed. |

**Advisory — `rustls` confirmed vulnerable, independently re-fetched from the source of record:**
RUSTSEC-2026-0285 / GHSA-2mjx-qc3c-rqvc, `crypto-failure`, CVSS 5.3 MEDIUM
(`AV:N/AC:L/PR:N/UI:N/S:U/C:L/I:N/A:N`), reported 2026-09-14, **`patched >= 0.23.45`**,
`unaffected < 0.23.13`. Repo-root `Cargo.lock` resolves **`rustls 0.23.44`** — inside the affected
range. `Cargo.toml:18` declares `^0.23.38`, a caret that already permits the fix, so a stale lock is
the whole cause. Note the lock is a **two-member workspace** lock (`members = ["apps/signal",
"apps/parser"]`), so the bump is a cross-crate change, not a signal-local one.

**Three claims in this ticket's own Verified baseline were wrong; all three are corrected by
append-only Decision log rows, not by editing the baseline:**

1. **The `#[cfg(test)]` gate line for `src/token.rs` was misidentified.** The baseline used
   `token.rs:205` to split production from test code. That line is a **`///` doc comment containing
   the text `#[cfg(test)]`**, not a gate. The real gate is `token.rs:255`, so **`token.rs:242` IS
   production-compiled** and the AC3 production count is **9, not 7**. Any count that splits on a
   naive `#[cfg(test)]` grep must be re-derived.
2. **The pinned OPAQUE version is `4.0.1`, not `4.0.0`** — `Cargo.toml:69` is `^4.0.0` (a floor);
   the lock resolves 4.0.1. All AC5 citations are to 4.0.1.
3. **`unsafe_op_in_unsafe_fn` is `warn`-by-default under edition 2024, not an error** — the premise
   the audit was briefed with was wrong in the strict direction, and adding `-W` would imply a gap
   that does not exist. It is additionally a structural no-op here: the crate's unsafe surface is
   `unsafe {}` blocks inside **safe** fns, which that lint cannot see at all.

**Nothing under `apps/signal/` was modified by this audit.** No `.rs`, `Cargo.toml`,
`project.json`, or config file was created, edited, or deleted. Builds wrote only to `target/`
(explicitly out of scope). The five dirty `apps/signal` files are other lanes' pre-existing work,
with `git diff --stat` unchanged across the audit. **Standing caveat:** every verdict touching
`src/auth/service.rs`, `src/token.rs`, or `src/initializers/initialize_grpc_server.rs` is a verdict
against **uncommitted** code.

**Audit integrity notes.** `touch src/lib.rs` was used (by both lanes) to force clippy to re-lint
rather than reuse a cached result — mtime only, content unchanged, disclosed rather than glossed.
`devops-ci` disclosed that a mis-anchored edit truncated Decision log row 17 and that it recovered
the row verbatim (row 24 records the disclosure and the process lesson). The decision-log table was
independently re-validated as 29 rows × 4 cells with zero malformed rows; one stray blank line
inside the table (a genuine render-breaking defect, introduced during an append) was removed. Two
further rows were flagged as malformed by a naive `count('|')` check and proved **false positives** —
those rows already carried a correctly escaped `\|`, and the audit's evidence stands unchanged.
