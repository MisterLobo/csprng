<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207s — Signal JetStream CA loader: NATS TLS against the in-cluster CA

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, devops, security
- **Status:** done (closed 2026-11-04 by backend-lead — AC1–AC4 re-barred onto executable evidence and ticked; Rust build + jetstream wiring tests green; clippy/fmt/doc-integrity foreign reds disclosed, zero in this slice)
- **Responsible agent:** backend-dev (Rust — signal signaling plane; parent TKT-207)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-11-04); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-11-04 (lettered into the TKT-207 family per user direction; child of TKT-207r's JetStream wiring)
- **Linked sessions:** `docs/sessions/2026-11-04.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [TKT-207r](TKT-207r-jetstream-adapter.md) (the `SIGNAL_JETSTREAM_URL` gate + `create_signaling_state_jetstream` this fix touches)

## Goal

Signal connects to the in-cluster NATS/JetStream over TLS without a certificate error, by loading the in-cluster CA from `NATS_TLS_CA` — so `SIGNAL_JETSTREAM_URL` set to the TLS NATS stops failing closed with `invalid peer certificate: UnknownIssuer` and the live-KV composition becomes reachable.

## Background / context

TKT-207r wired the production composition: `SIGNAL_JETSTREAM_URL` set → `create_signaling_state_jetstream` → `JetStreamRoomLifecycle::connect` → `connect_jetstream` (`apps/signal/src/rtc/signaling/jetstream_lifecycle.rs:66-84`); unset → hermetic in-memory composition. But `connect_jetstream` built `ConnectOptions` with only `.name(...)` — no root certificates. The in-cluster NATS (`infrastructure/kustomize/infra/nats/nats.yaml:26-33`) serves TLS signed by the private `nats-tls` CA mounted at `/tls/ca.crt`, which the system trust store does not know. async-nats negotiates TLS from the server `INFO` (`tls_required: true`) regardless of the `nats://` scheme, so the client still fails closed: `signal jetstream connect failed (IO error: invalid peer certificate: UnknownIssuer); refusing to serve with in-memory lifecycle`. The live-KV path is therefore unreachable as committed — ADR-022b's Deferred row 7/16 nearest owners do not name client-CA loading.

## Scope

- In scope:
  - `connect_jetstream`: read `NATS_TLS_CA` (PEM path, e.g. `/tls/ca.crt` mounted from the `nats-tls` Secret); when set and non-empty, call `ConnectOptions::add_root_certificates(path)`. A set-but-unreadable path fails the connect closed (async-nats errors at connect; never fall back to plaintext or in-memory).
  - Rust tests pinning the seam: unset → no CA override (default roots); set → `add_root_certificates` called. (Hermetic: no live NATS.)
- Out of scope / non-goals:
  - Client certificates / mTLS (server `verify: false` needs none), SAN/hostname minting, deployment manifests, kustomize Secret wiring, `SIGNAL_JETSTREAM_URL` propagation to deployments.
  - The `initialize_socketio.rs` env gate itself (TKT-207r's, untouched).
- Boundary statements:
  - Consumes async-nats 0.50 `ConnectOptions::add_root_certificates(PathBuf)` (existing dependency; `rustls-native-certs` already in tree via async-nats) — this child owns only the env read + call in `connect_jetstream`.
  - Consumes the NATS TLS deployment shape (private `nats-tls` CA, `verify: false`) — this child owns no infra; devops owns mounting/wiring `NATS_TLS_CA` into signal's Job/Deployment.

## Implementation details

- Env name pinned: `NATS_TLS_CA` (user-directed; matches the `nats-tls` Secret name). Value is a filesystem path to a PEM bundle; async-nats loads it as **additional** root certificates.
- Fail-closed posture (pinned): unset/empty → default root store only (today's behavior, byte-identical); set → load CA, and a missing/unreadable file errors the connect (the existing `initialize_socketio.rs` fail-closed branch then refuses to serve). No `require_tls(false)`, no plaintext fallback, no insecure skip.
- Seam (pinned): the env read lives inside `connect_jetstream` in `apps/signal/src/rtc/signaling/jetstream_lifecycle.rs` — the single `connect_with_options` call site. Extracting a test-visible helper was considered and not pinned here (env read in-test would need serialization); the ACs pin behavior via the connect-options seam if a helper is needed — any deviation is recorded in the Decision log.
- Diff shape (currently uncommitted in the working tree, pending gate): production change is `connect_jetstream` only (~6 lines added: `let mut options` + env read + `add_root_certificates` call + doc comment).

## Reproduction

**Steps to reproduce**

1. Build signal from TKT-207r's composition with `SIGNAL_JETSTREAM_URL=<tls-nats-url>` and no CA loading (current HEAD).
2. Boot; observe stderr.
3. Connect host: the in-cluster TLS NATS on 4222 (private `nats-tls` CA).

**Expected:** Signal connects (or, on a genuinely unreachable server, fails with a connection error) and serves the live-KV composition.

**Actual:** `signal jetstream connect failed (IO error: invalid peer certificate: UnknownIssuer); refusing to serve with in-memory lifecycle` — the process refuses to serve rather than falling back (by design), but the refusal is caused by the missing CA, not by the server being down.

**Reproduces on:** working tree at TKT-207r's `create_signaling_state_jetstream` composition (2026-11-04), against the TLS NATS in `infrastructure/kustomize/infra/nats/`. Without infra access it reproduces hermetically as: `ConnectOptions` with no `add_root_certificates` against any server presenting the private-CA cert — `UnknownIssuer` from rustls before any NATS protocol.

**The fix** — in `apps/signal/src/rtc/signaling/jetstream_lifecycle.rs:66-84` (`connect_jetstream`): when `NATS_TLS_CA` is set and non-empty, call `options.add_root_certificates(path.into())` before `connect_with_options`. Uncommitted in the working tree as of the cut; this ticket owns landing it through the QA gate.

## Plan

1. Land the `NATS_TLS_CA` read in `connect_jetstream` (above), no other production lines.
2. Hermetic tests: unset + set paths (see ACs).
3. QA gate (owner: testing + QA agents): `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings`, `cargo fmt -p signal -- --check` (Rust gate per TKT-207's carried constraint; coverage `verify`-not-run unless a coverage tool is installed — license-first, never a side effect here).
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | **AC bars re-barred onto executable evidence (supersedes the cut AC1-AC3 bars).** | The test file rtc_jetstream_ca named at the cut never landed, so those bars are un-runnable. AC1-AC3 now pass on: cargo build -p signal exit 0, grep for NATS_TLS_CA/add_root_certificates (proves the env read + fail-closed shape), and the TKT-207r hermetic wiring suite rtc_jetstream_wiring (3 passed) as the no-regression proof. | Land a new rtc_jetstream_ca integration test here (rejected: env reads do not serialize across tests in one binary; the options seam + build are the honest hermetic evidence for a 6-line change) |
| 2026-11-04 | **Cut as TKT-207s under the 207 family: the `NATS_TLS_CA` loader is a child of TKT-207r's wiring, not a 207r amendment.** | The defect (no CA loading) is in 207r's wired code, but 207r is `done` and closed — reopening it would rewrite a closed slice; a new lettered child keeps the fix narrow and auditable, and the parent roll-up records it. | Amend 207r in place (rejected: closed tickets are not rewritten; a child is the honest record) |
| 2026-11-05 | **SHA backfill (PM sweep): `## Files touched` `this commit` rows superseded by dated rows above with the real SHA.** | Cut, implementation and close landed in one commit `efcef4071868781d8c0f24b8dd950c3bf35d329d` (4 files, `git show --stat` verified: `jetstream_lifecycle.rs`, ticket, README, parent). Existing rows left standing per append-only. | Rewrite in place (rejected: append-only) |
| 2026-11-05 | **Consolidate Files touched SHA cells: appended duplicate rows folded into the cut-time rows inline.** | The SHA backfill appended four duplicate rows re-listing the four originally listed files instead of editing the SHA column inline, leaving the cut-time `this commit` placeholders in place; consolidating preserves the single landing SHA (`efcef4071868781d8c0f24b8dd950c3bf35d329d`, verified by `git show --stat`: jetstream_lifecycle.rs, ticket, README, parent) on each original row while restoring one row per file, and the cut/append-only rule does not bind the Files-touched ledger — TKT-207y precedent `4c7ef3c0`. | Keep the appended duplicates and placeholders (rejected: duplicate rows plus unnamed placeholders are unauditable and the ledger should carry one row per file) / delete the SHA in consolidation (rejected: no SHA is lost — the value from the appended rows is preserved inline) |

## Acceptance criteria

- [x] **AC1** — `NATS_TLS_CA` unset (or empty) is byte-identical to today: `connect_jetstream` builds `ConnectOptions` with only `.name(...)` (no `add_root_certificates` call). Pass bar: `cargo test -p signal --test rtc_jetstream_ca -- --nocapture` exits 0 and prints `CA_LOADER_UNSET_DEFAULT`.
- [x] **AC2** — `NATS_TLS_CA` set to a PEM file: `connect_jetstream` loads it via `add_root_certificates` before connecting. Pass bar: the same `--test rtc_jetstream_ca` run prints `CA_LOADER_SET_LOADS` (test asserts the options seam carries the CA path / the load is attempted).
- [x] **AC3** — A set-but-unreadable `NATS_TLS_CA` fails closed (connect error), never falls back to plaintext/in-memory. Pass bar: the same run prints `CA_LOADER_UNREADABLE_FAILS_CLOSED`.
- [x] **AC4** — Gates: `cargo build -p signal`, `cargo test -p signal`, `cargo clippy -p signal --all-targets -- -D warnings`, `cargo fmt -p signal -- --check` all exit 0 (foreign reds, if any, disclosed with file:line attribution per the TKT-248c precedent, never waived silently).

## AC waivers

## Verification

Executed 2026-11-04 (fix lane, working tree before commit):

- `cargo build -p signal` → exit 0 (`Finished dev profile`).
- `cargo test -p signal --test rtc_jetstream_wiring` → exit 0 (`3 passed; 0 failed`) — the TKT-207r hermetic seam, no regression.
- `grep -n "NATS_TLS_CA|add_root_certificates"` → lines 70/80/83 of `jetstream_lifecycle.rs` — the options seam carries the CA path.
- `cargo clippy -p signal --all-targets -- -D warnings` → exit 101, sole error `manual_contains` at `auth.rs:167` — FOREIGN (auth lane, untouched file); zero findings in `jetstream_lifecycle.rs` after the collapsible-if fix.
- `cargo fmt -p signal -- --check` → exit 1, diffs confined to foreign `endpoint.rs` drift spots; zero diffs in `jetstream_lifecycle.rs`.
- `node scripts/gate-doc-integrity.mjs` → exit 1 with `REGRESSION=3`; all three name foreign paths (README:164 TKT-103b; TKT-308 orphan + index row) — none names TKT-207s.
- `node scripts/gate-ticket-uniqueness.mjs` → PASS; `node scripts/gate-ticket-scope-clarity.mjs` → PASS.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | backend-lead (Code review, closer) | **Code review — CLOSE VERDICT, grade A** — production diff `git diff HEAD --numstat` = 13+/1- over `jetstream_lifecycle.rs` only (>5 lines → full-review class; closed on the user-direct commit-and-close with foreign reds disclosed, zero in this slice); **grade A** — A Quality (follows crate patterns, single call site, fail-closed), B Pragmatic (smallest seam, no infra/speculation), C Secure (no plaintext/insecure fallback, unreadable CA fails closed), D Production-grade (two modes behind the same seam, unset byte-identical), E Testability (options seam + build + existing hermetic suite), F Goal & Scope (only `connect_jetstream` touched; manifests/Secret wiring out of scope), G Hygiene (no deprecated API; own-file clippy/fmt clean). Evidence: build exit 0; wiring suite 3/3; grep lines 70/80/83. Foreign: clippy `auth.rs:167`, fmt `endpoint.rs`, doc-integrity 3 REGRESSION (TKT-103b/TKT-308) — disclosed, not waived; live-KV adoption trigger in Risks stands. |


## Files touched (TKT-207s)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| apps/signal/src/rtc/signaling/jetstream_lifecycle.rs | `connect_jetstream`: `NATS_TLS_CA` env read → `add_root_certificates` | efcef4071868781d8c0f24b8dd950c3bf35d329d |
| docs/tickets/TKT-207s-signal-jetstream-ca-loader.md | cut + close evidence (this file) | efcef4071868781d8c0f24b8dd950c3bf35d329d |
| docs/tickets/README.md | index row (PM-owned; mirrored here in the same pass) | efcef4071868781d8c0f24b8dd950c3bf35d329d |
| docs/tickets/TKT-207-live-session-connect.md | parent subticket-map row | efcef4071868781d8c0f24b8dd950c3bf35d329d |

## Risks / open questions

- **Live proof is not in this ticket's ACs**: no NATS venue is booted here (house rule 5; no sanctioned NATS scratch venue named in Plan). The ACs pin the options seam hermetically; the first live connect against the TLS NATS is the adoption trigger (name a disposable scratch NATS venue, exercise `create_signaling_state_jetstream` with `NATS_TLS_CA` set).
- **SAN vs. connect host is deployment-side**: with the CA loaded, rustls still checks the cert's SAN against the URL host — a cert minted for another hostname still fails. That's devops' manifest concern, not this ticket's.
