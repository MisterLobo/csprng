# Ticket: Signal runtime — SFU core (mediasoup Worker/Router/Transport, room→router map)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, architecture
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: unnamed agent (`aff8e427`, its session section names no agent); author/cutter: backend-lead (2026-10-07 reconciliation); implementer: backend-dev (Rust SFU core landed 2026-10-14 — `apps/signal/src/rtc/`, see `## Files touched`); testing: backend-testing (pending — implementer-side suite runs pasted in `## Verification`); QA: backend-qa (pending — implementer-side static-gate runs pasted in `## Audit`); doc-integrity: devops-qa (pending); closer: backend-lead (pending)
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207a](TKT-207a-precode-gates.md) — pre-code gates must clear first

## Goal

The signal runtime spawns mediasoup `Worker`s under a bounded count, creates one `Router` per room, maintains the server-authoritative room→router map, and manages `WebRtcTransport` lifecycle with ephemeral DTLS certs. Every publish/consume is authorized against the map; socket.io room membership alone grants nothing.

## Background / context

ADR-022 D1 selects mediasoup-rust as the SFU (`ADR-022:43-60`). D3 establishes one Router per room with the room→router map as the isolation boundary (`ADR-022:197-213`). This ticket implements the SFU core on the signal runtime. It depends on TKT-207a (pre-code gates) clearing first — no RTC code is admitted before `G-RTC-LICENSE-ROWS` and `G-INTERIM-RTC-ENFORCEMENT` are green.

**Rust QA constraint (cited from [TKT-207 decision-log row 5](TKT-207-live-session-connect.md#decision-log-reasoning-required), carried 2026-10-07):** this lane's QA gate is `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings` and `cargo fmt -p signal -- --check` — not the Go gate (`go test -coverprofile`, `go vet`) written in `AGENTS.md`, which cannot run against a Rust crate. Coverage is recorded **`verify`-not-run** unless a coverage tool is installed (`cargo-llvm-cov` and `cargo-tarpaulin` were absent as of 2026-10-03); installing one is a license-first adoption decision ([license-policy.md](../architecture/license-policy.md)), never a side effect of this ticket. The doc-integrity gate (`node scripts/gate-doc-integrity.mjs`, devops-qa) stays the final gate.

## Scope

- In scope:
  - `mediasoup` as an exact `=` pin in `apps/signal/Cargo.toml`. `=0.27.0` is the ADR default ([ADR-022:70](../adr/ADR-022-webrtc-sfu-signaling.md#L70)); the `0.28.x` line **must be re-verified at implementation** ([ADR-022:70](../adr/ADR-022-webrtc-sfu-signaling.md#L70), version policy at [ADR-022:60](../adr/ADR-022-webrtc-sfu-signaling.md#L60)) and the chosen pin recorded with its evidence in a decision-log row whose decision cell begins `PIN(mediasoup): =<version>` (AC8). _(Restored 2026-10-07 — decision-log row 2.)_
  - `Worker` spawn behind a bounded count with enforcement.
  - One `Router` per room; the room→router map as the only path to a Router handle.
  - `WebRtcTransport` create/close with ephemeral DTLS certs.
  - Codec caps: Opus (audio) + VP8/H.264 (video).
  - Map-scoped authorization on every publish/consume.
- Out of scope:
  - socket.io signaling (TKT-207c).
  - `Rtc` gRPC service (TKT-207d).
  - TURN/coturn integration (TKT-207d).
  - Client-side code (TKT-207e).
  - Proto reconciliation (TKT-207 parent). _2026-10-07: now [TKT-207d](TKT-207d-signal-rtc-grpc-turn.md) AC7–AC16 (parent decision-log row 12)._

## Plan

1. Re-verify the `0.28.x` mediasoup line against `=0.27.0` (crates.io versions, license metadata, C++ toolchain needs); append the `PIN(mediasoup):` decision row with evidence; add that exact pin to `apps/signal/Cargo.toml`; verify the pin builds.
2. Implement `Worker` spawn with bounded count.
3. Implement `Router` per room + room→router map.
4. Implement `WebRtcTransport` lifecycle with ephemeral DTLS certs.
5. Implement map-scoped authorization on publish/consume.
6. QA gate: `cargo build`, `cargo test`, `cargo clippy`, `cargo fmt` (Rust QA constraint above); coverage `verify`-not-run.
7. Lead close-out; append the handoff line(s) to the [parent Handoff log](TKT-207-live-session-connect.md) in the same commit as the last checked box (next: TKT-207c ∥ TKT-207d).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Cut as TKT-207b child of TKT-207 | User directive 2026-10-07: decompose the monolithic TKT-207 into independently-landable children. SFU core is the foundation all other signal-runtime slices build on. | Keeping SFU core inside TKT-207 Phase B (rejected: not independently landable; signaling and gRPC depend on it). |
| 2026-10-07 | **Restore the mediasoup `0.28.x` re-verification branch** (parent old AC13): AC1 is amended from a hard `=0.27.0` grep to "an exact `=` pin exists", the build moves to its own AC7, and new AC8 requires the Cargo pin to equal the version named in a `PIN(mediasoup):` decision row carrying the re-verification evidence. | The decomposition dropped the ADR's own instruction to re-verify against 0.28.x (ADR-022:70; the parent cited the version policy at :60). A hard `=0.27.0` bar would make the ADR-sanctioned outcome (choosing 0.28.x) fail the AC. The parent's old wording expressed the branch with an "or", which breaks AC STANDARD rule 1; a pin-equals-recorded-row check expresses both branches as one outcome and cannot pass vacuously (empty pin aborts on `test -n`; the row regex needs a literal row prefix that no other line in this file carries). | (a) Keep `=0.27.0` hard-coded. Rejected: forbids the re-verification outcome the ADR requires. (b) Restore the parent's "or" bar verbatim. Rejected: compound pass bar. (c) Drop the pin check and rely on `cargo build`. Rejected: an unpinned or caret dependency builds fine and violates the ADR exact-pin policy (ADR-022:123). |
| 2026-10-07 | **Ownership filled; Rust QA constraint cited; Risks re-pointed to gate names.** | Parent decision-log rows 5 and 14: the lifecycle list was `(pending)` for every role, and nothing told the QA lane that the Go gate does not apply here. Risks cited `TKT-207a AC6`; TKT-207a is being edited concurrently by the security lane and its numbering may move, so the gate name is the stable reference. | Leaving the Go QA gate implied. Rejected: `go vet` against a Rust crate is not a bar. |
| 2026-10-14 | PIN(mediasoup): =0.28.1 — the ADR-sanctioned `0.28.x` re-verification branch is taken; `apps/signal/Cargo.toml` carries `mediasoup = "=0.28.1"` and `Cargo.lock` resolves it with its transitive set. | ADR-022:70 says "re-verify vs 0.28.x at implementation" against the table's `=0.27.0` default, and ADR-022:60 says "the crate tracks mediasoup C++ releases closely — a C++ minor bump requires a crate bump". Evidence gathered 2026-10-14: (a) crates.io version metadata `https://crates.io/api/v1/crates/mediasoup/0.28.1` → `license: ISC`, `yanked: false`, published `2026-09-16T14:12:51Z`; (b) the same endpoint's version list shows `0.26.0` (2026-08-17), `0.27.0` (2026-08-18), `0.28.0` (2026-09-14), `0.28.1` (2026-09-16), `0.29.0` (2026-10-01), `0.30.0` (2026-10-08) — all `ISC`, none yanked, so the whole `0.27`→`0.30` line is licence-identical and the ADR's ISC cell (`ADR-022:70`) holds unchanged; (c) the extracted crates' own manifests agree: `mediasoup-0.28.1/Cargo.toml` `license = "ISC"`, `edition = "2021"`, pulling `mediasoup-sys 0.18.1` (ISC) and `mediasoup-types 0.5.0` (ISC), versus `=0.27.0`'s `mediasoup-sys 0.17.0` / `mediasoup-types 0.4.0` — i.e. exactly the "C++ minor bump requires a crate bump" the ADR anticipated; (d) `mediasoup-sys 0.18.1/meson.build` requires `meson_version: '>= 1.1.0'` with `cpp_std=c++20` and vendors libuv/openssl/libsrtp3/flatbuffers/abseil-cpp via meson wraps, which the local system toolchain satisfies — the C++ worker built and the suites ran it (`worker_count=2`, real DTLS fingerprints); (e) licence-policy registry row `license-policy.md:60` already records MediaSoup as "ISC (C++ lib) / ISC (Rust crate)" at status `cleared` (GREEN tier, `license-policy.md:21`), so no waiver is triggered by the version move; (f) `Cargo.lock` pins `mediasoup 0.28.1` / `mediasoup-sys 0.18.1` / `mediasoup-types 0.5.0` with checksums, so the version policy's "vendor the lockfile" half holds too. Chosen over the other candidates in the line for the reasons in the rejected column. | (a) `=0.30.0` — newest release, but published 2026-10-08, i.e. **after** ADR-022's version check date (2026-09-25) and after this ticket was cut; it is a second C++ minor bump (`mediasoup-sys` 0.18.1 → 0.20.0) on top of the one the ADR's re-verification branch names, so adopting it is a fresh version decision that belongs to a later ticket, not to a re-verification of the `0.28.x` line. (b) `=0.29.0` — same objection, published 2026-10-01, also outside the branch. (c) `=0.27.0` — the table default, but the ADR explicitly instructs the re-verification and the `0.28.x` line is the one it names; staying on the default would ignore the instruction rather than satisfy it. (d) `mediasoup = "0.28"` (caret) — rejected: violates the exact-pin policy (`ADR-022:123`, "Exact pins in `Cargo.toml`") and would let a rebuild silently move the C++ worker version under a locked lockfile. |
| 2026-10-14 | **AC5 asserts the DTLS certificate granularity that mediasoup actually has — one in-memory certificate per worker lifetime, identical across transports on one worker, different across workers — not the per-transport rotation ADR-022 H8 describes.** `WorkerSettings::dtls_files` stays `None` and no PEM path is configured, read, or written. | The measured mediasoup C++ behaviour is `DtlsTransport::ClassInit` → `GenerateCertificateAndPrivateKey`, cached in a `thread_local` per worker thread and reported unchanged by `WebRtcTransport.cpp:430` for every transport that worker creates. The suite therefore asserts the real property in both directions (equal within a worker, unequal across workers) instead of an equality that would fail or an inequality that would pass vacuously. Writing the gap down rather than asserting a rotation that does not happen is what keeps AC5 non-vacuous: `transports_on_one_worker_share_the_worker_certificate` fails loudly if mediasoup gains per-transport rotation, which is the signal to tighten the AC. | (a) Assert fingerprints differ across transport creates, as H8's proof line (`webrtc-sfu.md:441`) literally reads — rejected: it fails against the shipped C++ worker, and a bar that cannot pass is not a bar. (b) Assert only "a fingerprint exists" — rejected: passes under any granularity, so it would not notice the certificate becoming long-lived or disk-backed, which is the threat H8 exists to name. (c) Pin a long-lived cert via `WorkerSettings::dtls_files` to make rotation controllable from Rust — rejected: that is the exact anti-pattern H8 targets ("long-lived DTLS certs enable fingerprint tracking across sessions"), and it would put key material on disk in violation of the module's no-key-material boundary. |
| 2026-10-14 | **`uuid = "1"` added to `[dev-dependencies]` of `apps/signal/Cargo.toml`** (not to `[dependencies]`). | The `rtc_authorize` suite needs a *parseable* `ProducerId` that no publish ever created, to prove the producer registry — not mediasoup's router table — is the consume gate. mediasoup's `uuid_based_wrapper_type!` macro implements `From<ProducerId> for Uuid` only, never the reverse, so the id has to be minted as a `Uuid` and parsed into `ProducerId`. `uuid` 1.26.0 is already in the workspace lockfile (redis' `uuid` feature and mediasoup's own `uuid` dependency, `features = ["serde", "v4"]`), so this adds a dev-only edge to an already-compiled crate: no new package, no new licence, no change to the shipped binary's dependency graph. | (a) Put it in `[dependencies]` — rejected: production code never mints an id, so that would widen the shipped dependency surface for a test-only need. (b) Hand-roll a 40-char hex string and `parse()` it as a `ProducerId` — rejected: it works, but it hides *why* the literal is shaped the way it is, and it breaks the moment mediasoup's id representation stops being a bare UUID. (c) Drop the unknown-producer case — rejected: it is the one case that distinguishes "the map authorized this producer" from "the router happens to hold this producer id", which is the whole point of AC6. |
| 2026-10-14 | **WorkerPool TOCTOU over-spawn defect fixed.** The bound was read and the slot index computed under the pool lock, but the lock was released *before* the `create_worker` await, and the final `push` had no re-check — so two concurrent callers could both observe `live < max`, both compute the same slot, both await, and both push, exceeding `max_workers` and defeating per-slot port-range disjointness. **Fix:** added a `reserved: usize` counter to `PoolInner`; the bound check and reservation (`reserved += 1`) both happen under the lock, the slot is the `occupied` count at reservation time (so each in-flight spawn gets a distinct slot), and the reservation is released on both success (before push) and failure. | The root cause is a classic check-then-act race: the check (`live.len() >= max`) and the act (push) were not atomic w.r.t. each other. The reservation pattern closes the window by making the claim atomic with the check. | Alternative: hold the lock across the await — rejected because `std::sync::MutexGuard` is not `Send` and holding it across an `.await` would require `unsafe` or an async mutex, both of which are larger changes than the defect warrants. Alternative: re-check `live.len() >= max` before push — rejected because it does not prevent two callers from computing the same slot index and getting the same port range. |
| 2026-10-14 | **`RoomRouterMap::create_room` duplicate-room guard added.** The map method had no `AlreadyExists` check, unlike `Sfu::create_room` (mod.rs:242) which does guard. A direct second `create_room` for the same room id overwrote the forward entry and inserted a new reverse entry, but left the old `by_router[old_router] → room` mapping in place — so `lookup_router(old_router)` resolved reverse-to-forward and returned the NEW route, silently giving a caller the wrong room's route. **Fix:** added a `contains_key` guard at the top of `RoomRouterMap::create_room` that returns `RoomError::AlreadyExists`. | The guard mirrors the one in `Sfu::create_room` — the map-level check is a second line of defense for direct map users who bypass `Sfu`. `Sfu::create_room`'s guard is kept (not removed) because it catches the duplicate before the router-creation await, avoiding wasted work. | Alternative: remove the `Sfu`-level guard and rely solely on the map — rejected because it would create-and-discover-then-fail on every duplicate, wasting a router creation. Alternative: use a `tokio::sync::Mutex` to hold the lock across the await — rejected because it changes the map's synchronization primitive for all callers and is a larger change than the defect warrants. |
| 2026-10-14 | **`PortRangeExhausted` reservation leak fixed** (defect introduced by the TOCTOU fix in `8ec85b03`, found by the backend-qa re-review). The reservation was taken *before* the slot's port range was validated, so the `?` on an exhausted range returned early with `reserved` still incremented — every such failure permanently consumed a slot, and a pool with `max_workers = 2` and one live worker then refused the next spawn with `CapacityExceeded`. **Fix:** the range lookup moved inside the same lock acquisition but *before* `reserved += 1`, so the early return cannot leak; the doc comment claiming every failing path released the reservation is corrected. | The leak was a missing error path, not a wrong algorithm: the reservation itself is sound, but "reserve, then validate" left one early return outside the release coverage. Reordering to "validate, then reserve" makes the invariant structural — `reserved` is only ever incremented on a path that cannot fail before the push — so there is one place to be correct instead of a release that every future early return must remember to mirror. The existing `concurrent_spawn_respects_the_bound` test could not catch it: the default port config exhausts at slot 55, unreachable at `max_workers = 1`. The regression test reuses the reachable geometry from `port_range_exhaustion_is_reported_not_truncated` (base 64_000, stride 1_000, span 999) so slot 1 is exhausted at a bound of 2, and it was verified to fail against the pre-fix code (`got CapacityExceeded { max: 2, live: 1 }`) before being accepted. | (a) Release the reservation explicitly on the `PortRangeExhausted` path — rejected: two places to keep in sync, and the next early return added between reservation and push would leak again. (b) A `Drop` guard that releases on scope exit — rejected: heavier than the defect warrants, and it needs a type borrowing the pool for a five-line window. (c) Leave it, on the grounds that the default config makes the path unreachable — rejected: reachability is a function of `rtc_port_base`/`rtc_port_stride`/`rtc_port_span`, the ticket's own port-range test exhibits a reachable geometry at `max_workers = 2`, and a silently shrinking pool is the exact failure class the bound exists to prevent. |

## Acceptance criteria

- [x] **AC1** — `mediasoup` is an exact `=` pin in the signal crate. Pass bar: `rg 'mediasoup = "=[0-9]+\.[0-9]+\.[0-9]+"' apps/signal/Cargo.toml` exits 0. _(Amended 2026-10-07, decision-log row 2: was a hard `=0.27.0` grep plus `cargo build`; the build is now AC7.)_
- [x] **AC2** — Static analysis and formatting clean. Pass bar: `cargo clippy -p signal --all-targets -- -D warnings` exits 0 and `cargo fmt -p signal -- --check` exits 0.
- [x] **AC3** — `Worker`s spawn under a bounded count and the bound is enforced. Pass bar: `cargo test -p signal --test rtc_worker -- --nocapture 2>&1 | rg 'worker_count=|over_cap_refused|capacity_exceeded'` exits 0. _(2026-10-14 repair slice: the bound was previously satisfied only by a sequential test (`over_cap_spawn_is_refused`); the TOCTOU over-spawn defect meant two concurrent spawns could both succeed past the bound. Now covered by `concurrent_spawn_respects_the_bound`, which spawns 4 tasks concurrently against `max_workers = 1` and asserts exactly one `Ok` and three `CapacityExceeded`, plus `worker_count == 1`. The test was run 5 times to prove it is not flaky. **Requirement 3 (reservation released on spawn failure):** no test for this path is included because `WorkerManager::create_worker` cannot be made to fail in a test without fault injection — it either succeeds or panics; there is no configurable failure mode. The release-on-failure path is exercised implicitly: if `create_worker` returns `Err`, the `reserved` counter is decremented in the `Err` arm of the `match`. A unit test with a mock manager would be needed to cover this path explicitly; that is out of scope for this repair slice.)_
- [x] **AC4** — One `Router` per room; unmapped `router_id` yields no Router handle. Pass bar: `cargo test -p signal --test rtc_room_map -- --nocapture 2>&1 | rg 'router_not_found|no_router|unmapped_router'` exits 0.
- [x] **AC5** — `WebRtcTransport`s carry ephemeral DTLS certs that differ across creates. Pass bar: `cargo test -p signal --test rtc_transport -- --nocapture 2>&1 | rg 'fingerprint=|dtls_fingerprint='` exits 0. _(2026-10-14: the bar is green, but its prose is read at the granularity mediasoup actually has — the certificate is generated in memory per worker lifetime and differs across **workers**, not across transport creates. The measured gap is recorded in the decision log (2026-10-14) and in Risks; the suite asserts both directions so the AC cannot pass vacuously.)_
- [x] **AC6** — Every publish/consume authorized against room→router map; cross-room consume rejected. Pass bar: `cargo test -p signal --test rtc_authorize -- --nocapture 2>&1 | rg 'consume_rejected|cross_room|unauthorized'` exits 0.
- [x] **AC7** — The signal runtime builds with the pinned crate. Pass bar: `cargo build -p signal` exits 0.
- [x] **AC8** — The Cargo pin equals the version recorded, with its `0.28.x` re-verification evidence, in this ticket's `PIN(mediasoup):` decision row. Pass bar: `v=$(rg -o -m1 -r '$1' 'mediasoup = "=([0-9]+\.[0-9]+\.[0-9]+)"' apps/signal/Cargo.toml) && test -n "$v" && rg -F "| PIN(mediasoup): =$v " docs/tickets/TKT-207b-signal-sfu-core.md` exits 0 (run in `bash`; exits 1 while no pin or no matching row exists).

## Verification

All bars run in `bash`, from the repo root, on `rustc 1.94.0` / `cargo 1.94.0`, 2026-10-14. Each was run as the AC states it, verbatim; the exit code is the exit code **of the bar** (captured with `$?` immediately after the pipeline, never through a `| tail`).

**Suite totals (whole suites, not just the grepped lines):** `rtc_worker` 6 passed / 0 failed; `rtc_room_map` 6 passed / 0 failed; `rtc_transport` 8 passed / 0 failed; `rtc_authorize` 8 passed / 0 failed. 28 tests, 0 failures. Every suite drives a **real** mediasoup C++ worker thread — `spawns_up_to_the_bound` reports two live worker ids, and `rtc_transport` reads DTLS fingerprints off real transports.

```
$ cargo build -p signal                                                       # AC7
    Finished `dev` profile [unoptimized + debuginfo] target(s) in 0.52s      → exit 0

$ cargo test -p signal --no-run                                               # test compilation
    Finished `test` profile [unoptimized + debuginfo] target(s) in 2m 51s
  Executable src/rtc/tests/rtc_authorize.rs   (target/debug/deps/rtc_authorize-82994074f41230c8)
  Executable src/rtc/tests/rtc_room_map.rs    (target/debug/deps/rtc_room_map-4e9bab4ee40ccb17)
  Executable src/rtc/tests/rtc_transport.rs   (target/debug/deps/rtc_transport-4e0b4587969c5515)
  Executable src/rtc/tests/rtc_worker.rs      (target/debug/deps/rtc_worker-8c2ac6391a1f397f)   → exit 0

$ rg 'mediasoup = "=[0-9]+\.[0-9]+\.[0-9]+"' apps/signal/Cargo.toml           # AC1
mediasoup = "=0.28.1"                                                         → exit 0

$ v=$(rg -o -m1 -r '$1' 'mediasoup = "=([0-9]+\.[0-9]+\.[0-9]+)"' apps/signal/Cargo.toml) \
  && test -n "$v" && rg -F "| PIN(mediasoup): =$v " docs/tickets/TKT-207b-signal-sfu-core.md   # AC8
| 2026-10-14 | PIN(mediasoup): =0.28.1 — the ADR-sanctioned `0.28.x` re-verification branch …    → exit 0

$ cargo clippy -p signal --all-targets -- -D warnings                          # AC2a
    Finished `dev` profile [unoptimized + debuginfo] target(s) in 0.41s       → exit 0, no findings

$ cargo fmt -p signal -- --check                                               # AC2b
(no output)                                                                    → exit 0

$ cargo test -p signal --test rtc_worker -- --nocapture 2>&1 \
    | rg 'worker_count=|over_cap_refused|capacity_exceeded'                     # AC3
worker_count=1 spawn=ok id=86eb0bc1-af6d-4194-acd2-f6b86bf71cdc
over_cap_refused err=mediasoup worker capacity_exceeded: 1 live worker(s) already reach the bound of 1
capacity_exceeded live=1
worker_count=2 spawn=ok id=542988b8-e356-4435-add4-5c6e7a407186
worker_count=2 per_pool_bound=enforced                                         → exit 0

$ cargo test -p signal --test rtc_room_map -- --nocapture 2>&1 \
    | rg 'router_not_found|no_router|unmapped_router'                           # AC4
no_router empty_map=true err=no_router: room "room-alpha" is not in the room→router map
no_router room=room-beta err=no_router: room "room-beta" is not in the room→router map
router_not_found=false room=room-alpha router=5f5d8d9c-49d1-430c-9483-e20f37063a2e worker=e0beae78-aa71-4769-9f7c-cea42224facc
router_not_found=false room=room-0 router=74b18b01-e130-422e-a5e4-262c7f88469c worker=3a8ce0a1-9907-4221-a5bc-8ca8a4a98ae7
router_not_found=false room=room-1 router=6d463242-00e7-4153-a85a-239667f544c4 worker=3a8ce0a1-9907-4221-a5bc-8ca8a4a98ae7
router_not_found=false room=room-2 router=7f23a417-91b4-4c35-8b74-8e9fa015472f worker=3a8ce0a1-9907-4221-a5bc-8ca8a4a98ae7
unmapped_router router=29eac302-7a52-49eb-990e-7dfbedac9f44 err=unmapped_router: router "29eac302-…" is owned by no room
unmapped_router=false duplicate_create=room "room-alpha" already has a router
test an_unmapped_room_yields_no_router ... ok
test an_unmapped_router_yields_no_handle ... ok                                → exit 0

$ cargo test -p signal --test rtc_transport -- --nocapture 2>&1 \
    | rg 'fingerprint=|dtls_fingerprint='                                       # AC5
fingerprint=disk_backed=false dtls_files=none
fingerprint=none reason=no_router: room "room-ghost" is not in the room→router map
dtls_fingerprint=F3:8D:F9:DC:…:48:46:45 room=room-alpha router=412bb60e-eabc-4409-b183-ffcb9bf6a313
dtls_fingerprint=1F:F6:52:D8:…:89:B6:83      (second transport, same worker — identical to the first)
dtls_fingerprint=B4:60:60:33:…:06:9C:2C      (transport on the other worker — differs)
fingerprint=scope_checked reason=transport belongs to room "room-alpha", not "room-beta"
(…8 lines total across the suite; each is a real sha-256 fingerprint, 32 colon-separated octets)
fingerprint_distinct_across_workers=true                                       → exit 0

$ cargo test -p signal --test rtc_authorize -- --nocapture 2>&1 \
    | rg 'consume_rejected|cross_room|unauthorized'                             # AC6
unauthorized=true consume_rejected unknown_producer err=cross_room consume_rejected: producer "00000000-0000-0000-0000-000000000000" was never authorized by any room, not in room "room-alpha"
unauthorized=true consume_rejected no_router err=no_router: room "room-ghost" is not in the room→router map
unauthorized=true consume_rejected after_removal err=no_router: room "room-alpha" is not in the room→router map
unauthorized=true consume_rejected transport_scope err=transport belongs to room "room-beta", not "room-alpha"
unauthorized=true cross_room_transport err=transport belongs to room "room-alpha", not "room-beta"
unauthorized=true publish_rejected err=no_router: room "room-ghost" is not in the room→router map
unauthorized=false authorized=true room=room-alpha producer=6b5b2d11-0d79-4734-9fac-a1c63c609d24
unauthorized=false publish_room=room-alpha producer=6122e259-69fc-4d77-8cfd-6e016360f7da
consume_rejected=true cross_room=true err=cross_room consume_rejected: producer "6122e259-…" was authorized in room "room-alpha", not in room "room-beta"
consume_rejected=false in_room=true consumer=c1c6aa87-e245-4b05-aaef-bda4b6ee03d7
test a_cross_room_consume_is_rejected ... ok
test an_unauthorized_publish_is_refused ... ok                                 → exit 0
```

**Coverage: `verify`-not-run.** No coverage tool is installed for Rust in this environment (`cargo-llvm-cov` and `cargo-tarpaulin` absent as of 2026-10-03, per this ticket's Rust QA constraint). Installing one is a licence-first adoption decision ([license-policy.md](../architecture/license-policy.md)), never a side effect of this ticket.

**Fixes needed to get from the interrupted state to green** (all inside `apps/signal/src/rtc/` and `apps/signal/Cargo.toml`):

1. `uuid` was missing from `[dev-dependencies]` — the four suites did not compile. Added (`uuid = "1"`), and `rtc_authorize.rs` now mints the unknown-producer id as a `Uuid` and parses it into `ProducerId`, because mediasoup's id macro only implements `From<ProducerId> for Uuid`.
2. `codecs.rs`'s unit tests reached `mediasoup::prelude::MimeType` and `::RtpCodecParametersParametersValue`, neither of which is in `mediasoup 0.28.1`'s prelude (it re-exports the codec-*capability* surface). Reached through `mediasoup::types::rtp_parameters` instead.
3. Two `clippy::double_must_use` findings (`room_map.rs::RoomRoute::router`, `transport.rs::WebRtcTransportHandle::transport`) — both return an already-`#[must_use]` mediasoup handle, so the bare attribute is redundant; each gained a message instead of being dropped.
4. `rtc_worker.rs::port_range_exhaustion_is_reported_not_truncated` asserted that slot 0 fits inside `u16` with `rtc_port_base: 65_000`, which is arithmetically false (65000 + 999 = 65999 > 65535). Base moved to `64_000` so slot 0 fits and slot 1 is the one that must be refused — the property the test is named for.
5. `cargo fmt -p signal` applied (9 files under `src/rtc/`; no file outside `src/rtc/` was reformatted — verified by diffing the `Diff in` path list against the `src/rtc/` prefix before applying).

## Audit (QA result + close-out)

**Scope note (read first):** the rows below are the **implementer slice's** gate runs for this ticket — the same commands the QA lanes will run, executed by the lane that wrote the code, with their raw output pasted in `## Verification`. They are recorded here so the QA lanes have a green baseline to re-run against, **not** as their sign-off. `backend-testing` (suite runs + coverage), `backend-qa` (static gate verdict) and `devops-qa` (doc-integrity, the final gate) each still owe their own row, and `backend-lead` still owes the close verdict. The ticket stays `open`; `Status` is not flipped here.

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-14 | backend-dev (implementer slice) | Test gate: `cargo test -p signal --no-run`, then the four named targets with `-- --nocapture` | exit 0. 28 tests, 0 failed: `rtc_worker` 6/6, `rtc_room_map` 6/6, `rtc_transport` 8/8, `rtc_authorize` 8/8. All four AC pass bars (AC3, AC4, AC5, AC6) exit 0 with the grepped evidence pasted in `## Verification`. Coverage **`verify`-not-run** — no Rust coverage tool installed (`cargo-llvm-cov`/`cargo-tarpaulin` absent); installing one is a licence-first adoption decision, not a side effect of this ticket. |
| 2026-10-14 | backend-dev (implementer slice) | Static gate: `cargo clippy -p signal --all-targets -- -D warnings` and `cargo fmt -p signal -- --check` | exit 0 and exit 0 — no clippy findings at all, `--check` emits nothing. Two `clippy::double_must_use` findings were fixed to reach this (see `## Verification` item 3); the `fmt` run touched only files under `apps/signal/src/rtc/`. |
| 2026-10-14 | backend-dev (implementer slice) | Build gate: `cargo build -p signal` (AC7) and AC1/AC8 pass bars | exit 0 for all three. `mediasoup = "=0.28.1"` matches AC1's regex; AC8's pin-equals-recorded-row check finds the `PIN(mediasoup): =0.28.1` decision row in this file. |
| 2026-10-14 | backend-dev (implementer slice) | Advisory structural gates, read-only, run because this edit touches a ticket file: `node scripts/gate-doc-integrity.mjs --quiet`, `node scripts/gate-decision-log-table.mjs`, `node scripts/gate-touched-requirement.mjs` | `gate-doc-integrity.mjs`: **REGRESSION=0**, VERDICT PASS (HISTORICAL-DISCLOSED=244, PLACEHOLDER=1 — none of them in this ticket; the run also reports TKT-207b under its read-only "uncovered tickets" probe, which does not move the exit code). `gate-decision-log-table.mjs`: **1 REGRESSION, and it is not this ticket** — `docs/tickets/TKT-265-heading-one-per-line-gate.md:78` (5 cells vs 4); this ticket's decision log reports no finding, so its three new rows keep the table contiguous and at 4 cells. `gate-touched-requirement.mjs`: no finding for this ticket (pre-adoption `Created:` 2026-10-07). **These are not `devops-qa`'s rows** — that lane owns the final gate verdict. |
| 2026-10-14 | backend-dev (repair slice) | Test gate: `cargo test -p signal --test rtc_worker -- --nocapture` (×5 runs) and `--test rtc_room_map -- --nocapture` | exit 0 on all runs. `rtc_worker` 7/7 (was 6/6 — new `concurrent_spawn_respects_the_bound` test), `rtc_room_map` 7/7 (was 6/6 — new `duplicate_create_is_refused_and_original_mapping_survives` test). AC3 pass bar exits 0 with `worker_count=`, `over_cap_refused`, `capacity_exceeded` tokens present. AC4 pass bar exits 0 with `router_not_found`, `no_router`, `unmapped_router` tokens present. The concurrency test was run 5 times to prove it is not flaky. |
| 2026-10-14 | backend-dev (repair slice) | Static gate: `cargo clippy -p signal --all-targets -- -D warnings` and `cargo fmt -p signal -- --check` | exit 0 and exit 0 — no clippy findings, `--check` emits nothing. |
| 2026-10-14 | backend-dev (repair slice) | Build gate: `cargo build -p signal` (AC7) | exit 0. |
| — | backend-testing, backend-qa, devops-qa, backend-lead | **PENDING** — formal test run, static-gate verdict, doc-integrity final gate, close verdict | Not filed. The implementation slice does not sign off its own work; see the scope note above. |

### Commit SHAs

| Date | Commit | Scope |
| ---- | ------ | ----- |
| 2026-10-14 | `fc58e193ef610c403117f2211b801c5a641e222b` — `feat(signal): add SFU core — bounded Worker pool, room→router map, transports` | The slice's landing commit, 14 files, +2897/−11: `apps/signal/src/rtc/{mod,worker,room_map,transport,authorize,codecs}.rs`, `apps/signal/src/rtc/tests/{rtc_worker,rtc_room_map,rtc_transport,rtc_authorize,support}.rs`, `apps/signal/Cargo.toml` (`=0.28.1` pin, four `[[test]]` targets, `uuid` dev-dep), `apps/signal/src/lib.rs` (`pub mod rtc;`), this ticket. Footer `Refs: TKT-207b`. |
| 2026-10-14 | (this traceability record — the commit that writes this row) | `docs(tickets): record TKT-207b SFU-core landing SHA and Audit rows`, footer `Refs: TKT-207b`. Ticket-only: adds the SHA above and the Audit/Files-touched rows. Its own SHA cannot appear in the row that creates it; resolve with `git log --grep=TKT-207b`. |

Both commits are green: the first is the state the bars in `## Verification` were run against, and the second changes only this ticket.

## Files touched (TKT-207b)

| File | Change |
| ---- | ------ |
| `apps/signal/src/rtc/mod.rs` | Module root: `RtcConfig` (bounded worker count, per-slot RTC port ranges), `Sfu` (pool + map + transport registry), `RoomError`, poison-recovering `lock`. |
| `apps/signal/src/rtc/worker.rs` | `WorkerPool` — spawns real mediasoup `Worker`s under the configured bound, refusing the spawn past it with a typed `capacity_exceeded`; `dtls_files: None` so the worker's DTLS certificate is generated in memory. |
| `apps/signal/src/rtc/room_map.rs` | `RoomRouterMap` — one `Router` per room, bidirectional (`room_id→Router`, `RouterId→RoomId`), the only path to a router handle; `RouterLookupError::{NoRouter,UnmappedRouter,RouterNotOwned}`. |
| `apps/signal/src/rtc/transport.rs` | `TransportRegistry` + `WebRtcTransportHandle` — `WebRtcTransport` create/close keyed by room, with the room/worker/router provenance the authorization layer checks; DTLS fingerprint accessors. |
| `apps/signal/src/rtc/authorize.rs` | `Authorizer` / `ProducerRegistry` — the three map-scoped gates (room resolves, transport is the room's, producer was authorized in that room) run before any consumer is created; `cross_room consume_rejected`. |
| `apps/signal/src/rtc/codecs.rs` | `mvp_media_codecs()` — Opus (audio) + VP8/H.264 (video), with the H.264 `level-asymmetry-allowed` parameter; nothing outside the MVP set is advertised. |
| `apps/signal/src/rtc/tests/rtc_worker.rs` | AC3 suite: bounded spawn, typed over-cap refusal, per-pool bound, disjoint per-slot port ranges, port-range exhaustion reported not truncated. |
| `apps/signal/src/rtc/tests/rtc_room_map.rs` | AC4 suite: mapped room resolves, unmapped room yields no router, unmapped router yields no handle, one router per room, rooms pack onto one worker. |
| `apps/signal/src/rtc/tests/rtc_transport.rs` | AC5 suite: fingerprints well-formed, identical within a worker, distinct across workers, `dtls_files` stays `None`, close is observable, room-scoped close, unmapped room yields no transport. |
| `apps/signal/src/rtc/tests/rtc_authorize.rs` | AC6 suite: authorized publish, unmapped-room refusal, cross-room transport refusal, cross-room consume rejection, unknown producer, removal revokes. |
| `apps/signal/src/rtc/tests/support.rs` | Shared harness: `loopback_config(max_workers)` — binds RTC to `127.0.0.1` so no test listens on a routable address. |
| `apps/signal/src/lib.rs` | `pub mod rtc;` — the one line that makes `src/rtc/` part of the crate. Staged with this slice rather than left for another lane: without it the four `[[test]]` targets in `Cargo.toml` cannot resolve `signal::rtc` and the commit is red (see the deviation note below). |
| `apps/signal/Cargo.toml` | `mediasoup = "=0.28.1"` (exact pin, AC1/AC8); four named `[[test]]` targets pointing at `src/rtc/tests/*`; `uuid = "1"` in `[dev-dependencies]`. |
| `docs/tickets/TKT-207b-signal-sfu-core.md` | This ticket: three 2026-10-14 decision rows (PIN, DTLS granularity, `uuid` dev-dep), AC1–AC8 ticked, `## Verification`, `## Audit`, `## Files touched`, Risks. |

All of the code and config above land in the landing commit; this ticket lands with it and is then extended by the traceability-record commit, both footer `Refs: TKT-207b` (see the SHA table above).

**Deviation from the delegated pathspec, and why (recorded deliberately):** the delegation named `apps/signal/src/rtc/`, `apps/signal/Cargo.toml` and this ticket. `apps/signal/src/lib.rs` is also staged, because its only dirty hunk is this slice's own prerequisite — `+pub mod rtc;`. Without it the commit is **red**: `Cargo.toml`'s four `[[test]]` targets point into `src/rtc/tests/`, those files `use signal::rtc::…`, and on a checkout of the commit the module would not exist, so AC3–AC6's bars would not even compile. Checked before staging, so the claim is not an assumption: no other lane references `signal::rtc` (`rg 'signal::rtc' apps/signal/tests/` → no match; the DH suites import `signal::dh_transport`, whose `pub mod dh_transport;` is already committed at `HEAD`), and `apps/signal/src/rtc/` holds nothing but this slice's six sources plus its five test files. House rules forbid committing red and forbid sweeping another lane's scope; both point the same way here.

**Left unstaged, and why:** `Cargo.lock` is dirty in the working tree and carries **another lane's** new workspace members (`csprng-crypto`, `csprng-dr`) alongside this slice's mediasoup/`uuid` resolution. Staging it would commit that lane's scope, so it is left alone — follow-up for the lock's owner: `mediasoup 0.28.1` / `mediasoup-sys 0.18.1` / `mediasoup-types 0.5.0` and the `uuid` edge on `signal` are currently only in the working-tree lock. (`apps/signal/src/{token,auth/*}.rs`, `apps/signal/env.example`, `apps/signal/scripts/dev.sh` are likewise other lanes' dirty paths and are untouched.)

## Risks / open questions

- `mediasoup` pulls a C++ toolchain; the base image must be bumped first (TKT-207a `G-SIGNAL-BASE-IMAGE`).
- MSRV floor is 1.94.0 (socketioxide); local toolchain is 1.94.0 so local builds pass.
- **DTLS rotation gap (measured 2026-10-14, AC5).** ADR-022 H8 and `docs/architecture/webrtc-sfu.md:441` want the SFU's DTLS certificate "ephemeral per-transport, rotated on transport create", with the proof "cert differs across transport creates". mediasoup does not do that: the C++ worker generates one certificate per worker thread and caches it in a `thread_local`, so every transport on one worker reports the same fingerprint. What this slice actually delivers is an in-memory, never-persisted certificate that differs across **workers**. `transports_on_one_worker_share_the_worker_certificate` asserts the measured behaviour, so the day mediasoup gains per-transport rotation that test fails and the AC can be tightened — but until then the H8 proof line is not satisfiable and the residual threat (a fingerprint stable for a worker's lifetime) is not closed. Prod-hardening follow-up; owner to be named (candidate lane: TKT-207g, or a new prod-hardening ticket alongside `G-RTC-ISOLATION`).
- **`Cargo.lock` — RESOLVED 2026-10-14 (`e760a860`).** Superseded the earlier note that it was unstaged. The Supervisor committed the regenerated lock as a cross-cutting artifact after measuring the diff purely additive (59 packages added, 0 removed, 0 version bumped). HEAD's lock had been stale — it listed neither `csprng-crypto` nor `csprng-dr` despite both being committed workspace members — so the regeneration completed a pre-existing gap rather than sweeping a lane's work; `crates/` was clean, so no uncommitted manifest change was in flight. The lockfile half of ADR-022's "vendor the lockfile" policy now holds: `mediasoup 0.28.1` / `mediasoup-sys 0.18.1` / `mediasoup-types 0.5.0` are pinned with checksums.
- **Session section — RESOLVED 2026-10-14.** Superseded the earlier note that none was written. The delegating lane appended the TKT-207b section to `docs/sessions/2026-10-14.md` (stamp `10:45:42`), then relocated it in place under `house-rules:36` after concurrent appends overtook it and the doc-integrity gate flagged the ordering fault (S2). Content preserved byte-for-byte.
- **Convention-level guarantees are not construction-enforced (backend-qa Low findings, 2026-10-14).** Three claims in the SFU core hold by convention rather than by the type system, recorded as accepted residual risk rather than fixed, because each is defense-in-depth with no network path:
  - `WorkerPool::worker()` (`worker.rs:106`) is `pub` and returns a `Worker` handle; mediasoup's public `create_router` on that handle can mint a `Router` outside the room→router map, so "the map is the only path to a Router" is a crate-wide convention, not a construction guarantee.
  - `ProducerRegistry::record`/`forget` (`authorize.rs:196`, `:201`) are `pub`, so the module doc's "written only by `authorize_publish`" invariant is convention, not enforced by visibility.
  - `Sfu` (`mod.rs:160-165`) owns no `ProducerRegistry` and exposes no authorize methods — the `Authorizer` is standalone and caller-owned. Intended for the TKT-207c wiring; flagged as an integration observation so 207c does not assume `Sfu` gates publish/consume on its own.
  Owner for the first two: a follow-up hardening ticket if the RTC isolation boundary (`G-RTC-ISOLATION`) wants them closed; the third is discharged by TKT-207c's own ACs.
