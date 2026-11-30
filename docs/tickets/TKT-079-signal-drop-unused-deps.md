# Ticket: Drop unused backoff + governor from signal manifest

- **Type:** patch
- **Tags:** backend
- **Status:** done
- **Responsible agent:** supervisor
- **Created:** 2026-09-13
- **Linked sessions:** `docs/sessions/2026-09-13.md`

## Goal

Remove the unused `backoff` + `governor` dependencies from `apps/signal/Cargo.toml` (plus lockfile), keeping `tower-resilience` as the single resilience vocabulary per TKT-078.

## Background / context

TKT-078 verdict (done, 2026-09-13): all three crates unwired; tower superset; `backoff` unmaintained (RUSTSEC-2025-0012); governor 0.6 stale; all GREEN. User authorized implementation ("proceed"). Direct supervisor execution (trivially small: 2 manifest lines + comment + lockfile).

## Scope

- In scope: `apps/signal/Cargo.toml` (drop 2 lines), `src/bin/main.rs:7` comment (no longer true), root `Cargo.lock` (regenerated entries)
- Out of scope: wiring tower layers (future slice), Dockerfile/bake/Tilt (infra ticket)

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-09-13 | TKT-079 opened; supervisor executes directly | 2-line manifest change authorized by user; trivially small per delegation exceptions | Subagent slice (rejected: overhead exceeds the change) |

## Acceptance criteria

- [x] `backoff`/`governor` gone from signal manifest; no `use` references (already zero)
- [x] `cargo test -p signal` passes; clippy `-D warnings` clean; fmt clean
- [x] One commit, manifest + lockfile + comment only, `Refs: TKT-079`; not pushed

## Verification

- `cargo check -p signal --offline` → ok; lock grep `backoff|governor` → 0 hits
- `cargo test -p signal` → 24 passed, 0 failed; `cargo clippy -p signal --all-targets -- -D warnings` → clean; `cargo fmt --check -p signal` → clean
- Commit SHA: `d9b15af` — `chore(signal): drop unused backoff and governor deps` (3 files: `apps/signal/Cargo.toml`, `apps/signal/src/bin/main.rs`, `Cargo.lock` — lock churn from pruned transitive deps). Not pushed.

## Risks / open questions

- Lockfile is workspace-root (`Cargo.lock`); staged alongside as same logical change
