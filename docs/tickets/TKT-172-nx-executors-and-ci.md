# Ticket: Wire real Nx executors for Go/Rust targets and add CI

- **Type:** bugfix
- **Tags:** devops, dx
- **Status:** open
- **Responsible agent:** devops-ci
- **Created:** 2026-09-25
- **Updated:** 2026-09-29 (increment 1 landed — `core:test` only; see §Increment 1)
- **Related:** TKT-148/TKT-154 (model≡SQL gate wiring depends on a real test target), TKT-153 (manual `go test` gates only), TKT-058 (proto pipeline; `buf` never ran in automation), TKT-194 (the RLS lane this gate has to provision a venue for)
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

## Increment 1 — 2026-09-29 — `core:test` is a real, hermetic, single-command gate

**Scope of this increment: `core:test` only.** `core:build`, `core:lint`, `signal:*`, `buf` and the CI
workflow are untouched, so **AC :53 stays unchecked** — it covers five targets and one is done.
ACs :54, :55, :56 untouched.

### What changed

| File                                                                          | Change                                                                                                                                                             |
| ----------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `apps/core/project.json`                                                       | `test`: `nx:noop` → `nx:run-commands`, `cache: false`, `command: bash scripts/test.sh`                                                                              |
| `apps/core/scripts/provision-rls-venue.sh` (new)                               | CREATE-only, idempotent provisioning of the RLS venue: a `NOSUPERUSER NOBYPASSRLS LOGIN` role and a database it owns. Prints `created=N found=M`.                    |
| `apps/core/scripts/test.sh` (new)                                             | Provisions, arms the lane, then `exec env -i … go test ./... -count=1`. The exit code is the suite's.                                                                |

### The gate was RED before this and is GREEN after it — measured, not asserted

- **Before:** `go test ./... -count=1` at a clean shell, no env → **exit 1**, 1 package FAIL
  (`internal/db`). Four RLS tests refuse with `no RLS venue named — refusing to run, and NOTHING was
  applied`. The lane has no default venue by design (TKT-194 removed it), so a bare `go test` could not
  be green on any machine. That is why `core:test` being `nx:noop` was not a small thing.
- **After:** `npx nx run core:test` → **exit 0**, **21 packages ok, 0 FAIL**, ~19 s.
- `go vet ./...` → exit 0 (the other half of the `AGENTS.md:123-130` gate).

### Proof the gate is live (AC :53's own test, run against `core:test` alone)

- Green on the current tree: `npx nx run core:test` → exit 0, `NX Successfully ran target test for project core`.
- **Deliberately broken** — a scratch `TestTKT172DeliberateFailureScaffold` added to
  `internal/config`, then removed: exit **1**, and the run names it —
  `--- FAIL: TestTKT172DeliberateFailureScaffold (0.00s)` /
  `zz_tkt172_scratch_test.go:12: deliberate failure for TKT-172 proof: got 4, want 5` /
  `Failed tasks: - core:test`. The scratch file was never committed; `git status` for that path is empty.
- **Idempotency:** two consecutive `npx nx run core:test` runs → both exit 0, both
  `created=0 found=2`; the second run performed no creation.
- **Requirement 5, exercised:** with the admin DSN pointed at a dead port, provisioning exits 1 and
  prints `VENUE PROVISIONING DID NOT COMPLETE`; the Go suite **still runs** (25 package result lines)
  and the RLS lane emits its own refusal; `core:test` exits **1**. No skip, no fallback DSN, no
  "tests disabled" branch, and `CSPRNG_ALLOW_RLS_UNQUALIFIED_VENUE` is never set by the gate.

### NEW FINDING — the gate was not reproducible until this, because Nx loads `apps/core/.env`

The first wired `npx nx run core:test` **failed**, and not on anything in this ticket:

```
--- FAIL: TestProvisionValkeyPrefixTLSSuccess
    valkey tls ca: VALKEY_TLS_CA: read ../../infrastructure/certs/dev-ca.crt: no such file or directory
```

Nx loads `.env` files into every task (29-file precedence list, nx.dev), and `apps/core/.env` is
developer-local — untracked, mode 0600, ignored by root `.gitignore:56`. So the gate inherited a
dev-**runtime** config that `go test` at a clean shell never sees. `VALKEY_TLS_CA`'s value is a path
relative to `apps/core`, which resolves from the project root and **not** from a package directory —
which is where `go test` runs each package. Same commit, green on a machine without that file, red on
one with it.

Fix: `test.sh` runs the suite under `env -i` with an explicit **allowlist** (9 vars in practice:
`PATH HOME` + the RLS pair + whatever toolchain vars are present). An allowlist, not a denylist,
because a denylist falls behind the thing it guards — the same defect
`rls_integration_test.go` calls out about hand-written table lists. This keeps `npx nx run core:test` a
single command (Nx's own `NX_LOAD_DOT_ENV_FILES=false` works for `nx run` in 23.2.0 but would make
this a two-part command and would leave `run-many` / `affected` / CI still loading `.env`), and leaves
every other target's dotenv behaviour untouched.

Second, unrelated-looking failure in the same run: `TestEnrollmentWiringStaleGlobalRecordDoesNotBlockTenantEnrollment`
(`rpc error: code = Unavailable desc = Authentication failed`). It did not recur in 4 subsequent clean
runs, so it is most likely the same `.env` dependency, but it is **not confirmed** and is not claimed
as fixed. If it recurs without `.env`, it is a flake and belongs on the quarantine list with a
tracking issue (AC :56's territory), not in this increment.

### Verification limit — stated, not papered over

The `CREATE` branches are **not executed** on this dev cluster, because the venue already exists and
proving them for real means creating a second role and database, which cannot then be dropped (no
`DROP` in this work) and would leave litter on a shared cluster. What is proven instead, with zero
litter: both exact statements were issued against the already-taken names and the server answered
`role "csprngtest_app" already exists` (42710) and `database "csprngtest_app" already exists` (42P04)
— i.e. valid syntax, sufficient privileges, would have succeeded on a free name. `CREATE ROLE ... LOGIN
NOSUPERUSER NOBYPASSRLS` was additionally executed for real inside `BEGIN … ROLLBACK` and left nothing
behind (`CREATE DATABASE` cannot run in a transaction block; that is PostgreSQL, not a choice). The
first person to run this on a fresh machine gets the create path for real.

## Decision log (reasoning required)

| Date       | Decision                                                         | Reasoning                                                                                                                                                                       | Alternatives rejected (and why)                                                                                                                                 |
| ---------- | ---------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-25 | File as a bugfix with CI creation in scope, not a docs-only note | A no-op test target is worse than a missing one: it produces green signals that later agents and reviewers trust. Shipping the fix without CI leaves the same escape route open | Docs-only ticket (rejected: leaves the trap armed) / fixing the baseline reds first (rejected: separate concern; gate wiring must not wait on unrelated slices) |
| 2026-09-29 | **Promote to `open` and land `core:test` alone; leave AC :53 unchecked** | AC :53 names five targets (`core:test`, `core:build`, `core:lint`, `signal:test`, `signal:build`). Ticking it on one of five would make the ticket's own acceptance record a lie, and the ticket exists because a green signal nobody earned is the defect. Recording the fraction done is strictly more useful than a checkbox that overstates it. | Tick AC :53 and note the partial state in prose (rejected: the box is the artifact people read; a ticked box reads as "done") / wire all five now (rejected: `signal:*` is Rust, a different toolchain and a different risk profile, and `core:build`+`core:lint` are AC :53's remaining half — one increment, one measured change) |
| 2026-09-29 | **Provisioning is CREATE-only, and refuses rather than repairs** | The RLS lane applies a chain with six irreversible steps (`censusNonEmptyTables` enumerates them). A provisioning step that could `ALTER` an existing role, or `DROP`/`TRUNCATE` anything, would be able to destroy a database nobody named — which is the accident TKT-194 is a postmortem of. The verb set is therefore closed: `SELECT` and `CREATE`, and the script greps clean of `drop\|truncate\|alter\|delete\|revoke` outside comments. A misconfigured venue is refused with a message and the lane's own guard refuses with the full measured diagnosis, which is more informative than a silent repair. | `ALTER ROLE` to force the role to NOSUPERUSER/NOBYPASSRLS (rejected: a mutation of a possibly-shared role, and it would launder a real posture problem into a green run) / `DROP DATABASE` then re-`CREATE` to guarantee a clean venue (rejected: the single most destructive option available, and it is the exact failure the brief and TKT-194 both forbid) |
| 2026-09-29 | **Add a reserved-database-name guard (`csprng`, `csprngtest`, `postgres`, `temporal`, `temporal_visibility`, templates)** | A prior session applied the migration chain to the shared `csprngtest` by accident and it is an open item. A create-only script is already safe from data loss, but it could still create a scratch database *over a name that is in use* if an environment variable were set carelessly. The guard is three lines and it makes "never destructive" true by construction rather than by convention. | Rely on the operator not setting the variable (rejected: the whole class of bug this ticket exists to prevent is a correct-looking command hitting the wrong target) |
| 2026-09-29 | **Provisioning failure is NON-fatal to the run; the lane's own refusal is the reported failure** | Three shapes were possible: abort the target, skip the suite, or run the suite and let the lane refuse. Aborting would replace `rls_integration_test.go`'s precise diagnosis (venue named, measured reasons, the six destructive steps, the remediation) with this script's vaguer one — strictly less information about the thing that actually failed. Skipping would be a silent pass. So: provisioning prints loudly and exits non-zero, `test.sh` prints a banner and runs the suite anyway, and the suite's exit code is the gate's. Measured: with a dead admin DSN the gate exits 1 with the lane's own `no RLS venue named` refusal, 25 package results emitted. | Abort on provisioning failure (rejected: loses the diagnosis, and makes a green venue unreachable through a bad admin DSN indistinguishable from a broken one) / `continue-on-error` on the RLS package (rejected: that is a skip, and the brief forbids it) |
| 2026-09-29 | **`"cache": false` on `core:test`, and `-count=1` inside it** | The suite is a measurement of a live PostgreSQL cluster — its result is a function of that cluster's role attributes, RLS posture and applied migration chain. Nx's input model is a file hash and cannot see any of that, so a cache hit would return a verdict measured against a venue the hash knows nothing about. `-count=1` does the same job one layer down against Go's own test cache. The cost is honest and bounded (~19 s, 21 packages); the alternative is a green tick that is a lie. | `"cache": true` (rejected: a cached result here is a result from somewhere else — the brief's own objection, and this is a QA gate, not an artifact) / `"cache": true` with a hand-rolled input set naming the venue DSN (rejected: the DSN is not the venue's state; the same DSN can be a poisoned venue or a clean one, and the ledger is exactly the thing `rls_integration_test.go` refuses to trust) |
| 2026-09-29 | **Run the suite under `env -i` with an explicit allowlist, rather than requiring `NX_LOAD_DOT_ENV_FILES=false` as a prefix** | Measured: Nx loads `apps/core/.env` into the task, so the first wired run was red on three `internal/provision` tests for a reason that had nothing to do with the code. A gate whose verdict flips on an untracked, gitignored local file is not a gate. `NX_LOAD_DOT_ENV_FILES=false` does work for `nx run` in 23.2.0 (verified), but requiring it as a prefix breaks the single-command requirement and leaves `run-many`/`affected`/CI still loading `.env`. Sanitising at the point of execution is per-target, so no other target's dotenv behaviour changes. Allowlist over denylist so the failure mode is "absent and loudly failing" rather than "present and silently wrong". | Require the flag as a command prefix (rejected: two-part command; the brief names `npx nx run core:test` and the CI lane will not remember a prefix) / set `NX_LOAD_DOT_ENV_FILES=false` in the root `.env` (rejected: Nx reads the root env file and then unloads task-specific values from it — community-confirmed as unreliable, and it would change every target in the workspace) / fix the three `internal/provision` tests to not read a cwd-relative dev var (rejected: that is a different slice's test file, and it would leave the gate non-hermetic for the next variable added) |

## Acceptance criteria

- [ ] `nx run core:test` executes Go tests and exits non-zero on a deliberately broken test; same for `core:build`, `core:lint`, `signal:test`, `signal:build`.
  - **2026-09-29 — 1 of 5 DONE, box deliberately left unticked.** `core:test` is real, hermetic and
    propagates failure (both halves demonstrated, see §Increment 1). **Remaining: `core:build`,
    `core:lint`, `signal:test`, `signal:build`.** `core:build` and `core:lint` are still `nx:noop` and
    still `cache: true`; `apps/signal` still has 3 of 3 targets as no-ops. The box cannot be ticked
    until all five are demonstrated.
- [ ] `buf build` + `buf lint` run in automation and currently fail on the known `group.proto:85` missing import (proving the gate is live), with that failure tracked for TKT-154/post-acceptance reconciliation.
  - **2026-09-29 — untouched by increment 1.**
- [ ] A CI workflow runs the affected graph on push/PR and reports results.
  - **2026-09-29 — untouched by increment 1. There is still no CI at all:** no `.github/workflows/`
    directory exists in this repo, and none was added. The gate this increment landed is therefore
    enforced by **convention and by `core:test` being run**, not by a pipeline. That is the single
    largest remaining hole and it is why AC :55 is the next one worth taking.
- [ ] The pre-existing baseline-red situation is resolved explicitly and recorded (quarantined with reasons, or fixed) — no silent pass.
  - **2026-09-29 — PARTIALLY advanced, deliberately not closed.** The baseline that AC :56 refers to
    (`core:test` initially red on authz/journey/models/server) turned out **not to exist** on the
    current tree: with a qualified venue, `go test ./...` is 21/21 green and `go vet ./...` is clean.
    So there is nothing to quarantine and nothing to fix. What the increment did do is close the
    *mechanism* that would have made a red result invisible: the target can no longer report green
    without running anything. Two real candidates for a future quarantine list were seen and are
    recorded rather than suppressed: the three `internal/provision` TLS tests that only fail when a
    developer's `.env` is loaded (fixed here by hermeticity, not by quarantine), and
    `TestEnrollmentWiringStaleGlobalRecordDoesNotBlockTenantEnrollment`, which failed once and did not
    reproduce in 4 clean runs — unconfirmed, needs a tracking issue if it recurs.

## Verification

Run 2026-09-29, all through `npx nx` (never a global `nx`), on the dev cluster:

| Check                                              | Result                                                                                                                                                    |
| -------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `npx nx run core:test` (current tree)              | **exit 0** — 21 packages `ok`, 0 `FAIL`, `Successfully ran target test for project core`                                                                 |
| `npx nx run core:test` (deliberately broken test)  | **exit 1** — `--- FAIL: TestTKT172DeliberateFailureScaffold` … `got 4, want 5`; `Failed tasks: - core:test`. Scratch file removed, never committed.        |
| `npx nx run core:test` × 2, back to back          | **exit 0, exit 0** — both `created=0 found=2`; the second run created nothing                                                                            |
| `npx nx run core:test`, admin DSN on a dead port   | **exit 1** — provisioning refuses, suite still runs (25 package result lines), RLS lane emits `no RLS venue named`, `Failed tasks: - core:test`            |
| `go test ./... -count=1`, no env (the old default) | **exit 1** — `internal/db` FAIL ×4, `no RLS venue named` — i.e. the gate was red before this increment                                              |
| `go vet ./...`                                     | **exit 0**                                                                                                                                                 |
| `git diff HEAD -- apps/core/internal/db/rls_integration_test.go` | **0 bytes** — untouched (TKT-194's file, `0bd1a81`)                                                                        |
| `grep -nEi 'drop\|truncate\|alter\|delete\|revoke' apps/core/scripts/provision-rls-venue.sh` | matches only comment prose and refusal messages — no executable destructive statement                                             |
| Provisioning guards                                | reserved name `csprngtest` → exit 2; unsafe identifier `x"; DROP DATABASE csprng; --` → exit 2; non-postgres DSN → exit 2; DSN with no user → exit 2; dead host → exit 1 |
| `git status` for the scratch path                  | empty                                                                                                                                                       |

Not run (out of this increment's scope): `core:build`, `core:lint`, `signal:*`, `buf`, any CI workflow.

## Risks / open questions

- **There is still no CI.** `core:test` is real and green, but nothing runs it automatically. Until
  AC :55 lands, the gate is a convention. Highest-value next increment.
- **Venue credentials on a fresh machine are not solved.** The role is created with no password, which
  is correct for the trust-auth dev venue and insufficient for a server that requires
  `scram-sha-256`. The script deliberately does not put a credential on a command line, so on a fresh
  CI box the lane will fail loudly with its own `ping the named RLS test DB` refusal. Wiring this is
  CI-environment work and belongs with AC :55.
- **The `.env` finding probably generalises.** Other Nx targets in this workspace still inherit
  `apps/*/.env`. For build/lint targets that is usually harmless, but any future gate that must be
  reproducible needs the same `env -i` treatment. Worth a decision when the CI slice lands rather than
  per-target improvisation.
- Turning on `core:test` will make CI red immediately; decide quarantine-vs-fix before enabling, or the first push after this lands is a red pipeline. — **Partly answered:** the baseline is currently green, so the first pipeline should not be red from this. The `group.proto:85` proto error (AC :54) is the known one.
- Nx Go/Rust plugin availability and licensing must be checked before adoption (`nx:run-commands` needs no new dependency and is the safe default). — **Confirmed safe for this increment:** `nx:run-commands` is Nx's own built-in executor; no new dependency, no new licence.
- Agents currently bypass Nx for core/signal; once targets are real, the house rule and actual practice realign — update any guidance that encoded the workaround. — **Partly done:** `core` is now exempt from the workaround; `signal` (3/3 no-ops) is not. TKT-174's `docs/tickets/TKT-174-*.md` note that records "`core:test` is `nx:noop`" is now **stale** and should be corrected by its owner.
- `docs/tickets/README.md` (the ticket index) is PM-owned and carries unrelated uncommitted edits in
  the working tree, so this increment did not touch it. TKT-172's index row still needs its status
  moved `draft` → `open` by the PM agent.

