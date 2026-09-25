# Ticket: Wire real Nx executors for Go/Rust targets and add CI

- **Type:** bugfix
- **Tags:** devops, dx
- **Status:** draft
- **Responsible agent:** devops-ci
- **Created:** 2026-09-25
- **Related:** TKT-148/TKT-154 (model≡SQL gate wiring depends on a real test target), TKT-153 (manual `go test` gates only), TKT-058 (proto pipeline; `buf` never ran in automation)
- **Linked sessions:** `docs/sessions/2026-09-25.md`

## Goal

`nx run <project>:<target>` actually executes the underlying tool, and a CI pipeline runs the affected graph — so a broken Go test, a broken Rust build, or a proto compile error fails automatically instead of passing silently.

## Background / context

Found 2026-09-25 while executing TKT-153. Two facts, both verified:

1. **No CI exists.** There is no `.github/workflows/` directory — no pipeline runs at all.
2. **The targets that would run tests are no-ops.** `apps/core/project.json` sets `build`, `lint`, and `test` to `executor: nx:noop`; `apps/signal/project.json` has **3 of 3** targets as no-op; `apps/gateway` has 1 of 5. So `nx run core:test` exits 0 without running a single Go test.

**This is not theoretical drift — it explains escaped defects.** `group.proto:85` has referenced a message without an import since commit `216d5e2` (2026-09-21) and no `buf` job ever failed. TKT-153's Bun `DATE`-as-`string` scan bug passed unnoticed behind `MemoryStore` tests. Both survived because nothing executed the real toolchain.

**It also puts agents in direct conflict with house rules.** `AGENTS.md` mandates running tasks through Nx ("never use the underlying tools directly"), but for `core` and `signal` that mandate runs nothing. Every gate in the 2026-09-24/25 sessions therefore had to bypass Nx and invoke `go test`/`go vet` directly — the correct call to get real evidence, and a violation of the stated rule. That contradiction cannot stand.

## Scope

- In scope:
  - Replace `nx:noop` with real executors: Go (`build`, `test`, `vet`/`lint`) and Rust (`cargo build`, `cargo test`, `clippy`) via `nx:run-commands` or a dedicated Go/Rust plugin. Targets must fail on non-zero exit.
  - Add the missing `buf build` + `buf lint` step for `proto/` (ADR-022 D7 specifies this gate; it has never been wired).
  - A CI workflow running `nx affected -t build,test,lint` (or equivalent) on push/PR, with caching.
  - Document the known-red baseline honestly: `core:test` will initially fail on the pre-existing authz/journey/models/server failures. Either quarantine them explicitly or fix them first — do NOT ship a gate that is silently green, and do not disable the whole target.
- Out of scope / non-goals:
  - Fixing the pre-existing failing tests themselves (owned by their slices).
  - Migrating build systems or restructuring the workspace.
  - Full-coverage enforcement thresholds (TKT-148's `model≡SQL` gate wires into this once it exists).

## Plan

1. Replace no-op executors with real ones; verify each target actually executes and propagates failure.
2. Add `buf` build/lint to the proto path.
3. Add the CI workflow with Nx caching.
4. Resolve the baseline-red question explicitly (quarantine list vs fix-first), and record which.

## Decision log (reasoning required)

| Date       | Decision                                                         | Reasoning                                                                                                                                                                       | Alternatives rejected (and why)                                                                                                                                 |
| ---------- | ---------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-25 | File as a bugfix with CI creation in scope, not a docs-only note | A no-op test target is worse than a missing one: it produces green signals that later agents and reviewers trust. Shipping the fix without CI leaves the same escape route open | Docs-only ticket (rejected: leaves the trap armed) / fixing the baseline reds first (rejected: separate concern; gate wiring must not wait on unrelated slices) |

## Acceptance criteria

- [ ] `nx run core:test` executes Go tests and exits non-zero on a deliberately broken test; same for `core:build`, `core:lint`, `signal:test`, `signal:build`.
- [ ] `buf build` + `buf lint` run in automation and currently fail on the known `group.proto:85` missing import (proving the gate is live), with that failure tracked for TKT-154/post-acceptance reconciliation.
- [ ] A CI workflow runs the affected graph on push/PR and reports results.
- [ ] The pre-existing baseline-red situation is resolved explicitly and recorded (quarantined with reasons, or fixed) — no silent pass.

## Verification

Not yet run (this ticket exists because the standard verification path does not work).

## Risks / open questions

- Turning on `core:test` will make CI red immediately; decide quarantine-vs-fix before enabling, or the first push after this lands is a red pipeline.
- Nx Go/Rust plugin availability and licensing must be checked before adoption (`nx:run-commands` needs no new dependency and is the safe default).
- Agents currently bypass Nx for core/signal; once targets are real, the house rule and actual practice realign — update any guidance that encoded the workaround.
