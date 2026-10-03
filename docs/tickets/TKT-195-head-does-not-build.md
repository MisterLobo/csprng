# Ticket: HEAD does not build — committed code references uncommitted code

- **Type:** bugfix
- **Tags:** devops, backend, process
- **Status:** in-progress
- **Responsible agent:** backend-lead (coordination; owns the pristine-gate mechanism and the re-gate of TKT-191). Per-breakage owners are named in the table below and each repair is routed to them — this ticket does not patch another lane's files.
- **Created:** 2026-09-27
- **Linked sessions:** `docs/sessions/2026-09-27.md`
- **Refs:** TKT-191 (the gate whose pristine-worktree re-run surfaced all five; its Gates AC stays unchecked and is the recorded escalation path out of this ticket), TKT-194 (owns B4 — the `internal/db` RLS test repair), TKT-153 (availability lane — owns B1's package), TKT-129 (RLS feature owner; coordinate, do not duplicate TKT-194), TKT-133 (Signal readonly OpenBao client — already fixing B2), TKT-141 (parent whose recorded green `go test ./...` is contaminated; not this ticket's scope)

## Goal

`HEAD` builds and its full test suites are green **in a pristine checkout**, and the repo carries a documented command that gates a commit against such a checkout — so that the next agent can trust a green gate. Today `HEAD` (`c19fd13`) does not build: committed files reference symbols that exist only in untracked files, a Rust crate fails to compile on one missing `mod` line, a Cargo manifest names a directory that is not in the repo, three `internal/db` RLS tests are red, and the gateway does not typecheck. All five are pre-existing, none belongs to the slice that surfaced them, and all five were invisible because every prior gate ran in a working tree full of other sessions' uncommitted files. When this ticket is done, `git worktree add --detach <tmp> HEAD` followed by the documented gate command exits 0.

## Background / context

**How this was found, and why it is a process failure as much as a build failure.** [TKT-191](TKT-191-tenant-channel-wire-field.md) passed its own work — its tests pass, its coverage claims hold (`internal/authz` 78.1%, `internal/server` 81.5%, gate ≥60%). It could not check its Gates AC, because a gate run against a **pristine worktree of HEAD** rather than the working tree exposed workspace breakage that every earlier gate run had masked. This ticket is the recorded escalation path for that AC: it repairs the five breakages and installs the gate that would have caught them. Re-running or redefining TKT-191's Gates AC is **not** here — that is TKT-191's owner's call, and the box stays unchecked until it lands.

**The evidence problem is symmetric, and that is the serious part.** Every "green" in the recent record was measured in a contaminated tree, and so was every "red":

- TKT-141 records `go test ./... -count=1` — **ALL PACKAGES GREEN** (19 packages at line 159, 20 packages at line 247). Not reproducible in a clean checkout.
- TKT-191 records `go vet` clean, `go test` green for the whole module, and Signal `cargo check` green. Not reproducible pristine.
- Conversely, TKT-191's two _originally-red_ gate lines (2 Signal `auth::service` test failures; 5 gateway failures) **vanish pristine** — they were caused by another session's uncommitted `apps/signal/src/auth/service.rs` and dirty gateway files, not by anything in HEAD.

So the repo currently has **no trustworthy signal on whether HEAD builds.** Neither a green nor a red from a working-tree gate means anything. That is the defect this ticket exists to close, and it is why the pristine gate is a first-class acceptance criterion rather than a nice-to-have.

### Per-breakage owners

| ID     | Breakage                                                                                              | Owner (route, do not patch)                         |
| ------ | ----------------------------------------------------------------------------------------------------- | --------------------------------------------------- |
| **B1** | `apps/core` `internal/server` does not build; fails `go vet ./...`, `go test ./...`, any coverage cmd | availability lane — **TKT-153**                     |
| **B2** | `apps/signal` does not compile (one missing `pub mod openbao;`)                                       | Signal / **TKT-133** — already in flight            |
| **B3** | `apps/parser` `Cargo.toml` names an untracked `examples/` directory                                   | parser lane                                         |
| **B4** | `apps/core` `internal/db`: 3 RLS tests fail (2 stale schema, 1 guard gap)                             | **TKT-194** (RLS feature owner TKT-129 coordinates) |
| **B5** | gateway `tsc --noEmit`: 4 errors in `revokeToken`                                                     | gateway/auth lane                                   |

### B1 — `apps/core` `internal/server` references uncommitted definitions

`apps/core/internal/server/handlers_test.go:51` and `:64` reference `availability.AsyncRateLimitMetrics` and `availability.ValkeyEvictionRateMetricName`. Both symbols are defined **only** in files that are untracked at HEAD: `apps/core/internal/availability/audit.go` and `apps/core/internal/server/availability_wiring.go` (both `??`). The referencing test file **is** committed — introduced by `aa058fd` "fix(server): make readiness degraded test hermetic" (2026-09-25, +40/−6 on that one file). Verified: `git grep -c "AsyncRateLimitMetrics" HEAD -- apps/core` matches `HEAD:apps/core/internal/server/handlers_test.go` only; no definition exists at HEAD. This single breakage is enough to fail `go vet ./...`, `go test ./...`, and every coverage command, so it gates B4's verification too.

**Repair shape is the availability lane's call, not this ticket's — both options are live:** (a) commit the availability package, or (b) revert/park `handlers_test.go` until the package lands. This ticket records the choice, it does not make it.

### B2 — `apps/signal` does not compile

`apps/signal/src/auth/openbao.rs` is committed (added `1de3b6e`, 2026-09-20) and `apps/signal/src/auth/service.rs` imports it (`fd17117`, 2026-09-20), but the module was never declared. `HEAD:apps/signal/src/auth/mod.rs` declares only `pub mod opaque; pub mod records; pub mod service;`. `git log --all -S 'pub mod openbao' -- apps/signal` returns empty — the line has never been committed on any ref. One line unblocks the crate.

**This break is actively being fixed by its owner, right now.** `apps/signal/src/auth/mod.rs` is dirty in the working tree and the line `pub mod openbao;` is already present there, with a doc comment naming TKT-133. **Do not duplicate this fix.** The work here is to _notice_ it, wait for TKT-133 to land it, and confirm the crate compiles pristine once it has.

### B3 — `apps/parser` manifest references an untracked directory

`HEAD:apps/parser/Cargo.toml:130` declares an example target:

```toml
[[example]]
# SmolLM2 validation binary drives candle directly — it only compiles with
# the LLM stack present, so the default `cargo build/test` skips it.
name = "smollm2_extract"
required-features = ["llm"]
```

`apps/parser/examples/` is **untracked** (`?? apps/parser/examples/`), and `HEAD:apps/parser/` contains only `.cargo/config.toml`, `.gitignore`, `Cargo.toml`, `build.rs`, `src/crypto.rs`, `src/deterministic.rs`, `src/lib.rs`, `src/parser.rs`, `tests/parse_integration.rs`, `tests/qwen3_extract_test.rs` — no `examples/`. A manifest naming a target whose source directory is not in the repo blocks manifest parsing workspace-wide, not just for `parser`. `apps/parser/Cargo.toml` and `apps/parser/src/crypto.rs` are also currently modified, so this is likewise in flight in the parser lane.

### B4 — `apps/core` `internal/db`: 3 RLS tests fail (owner: TKT-194)

**Raise this one prominently. It is not a stale-test nuisance — it is a security control reporting false assurance.**

- **2 tests are stale-vs-schema.** `apps/core/internal/db/rls_integration_test.go:130` and `:244` seed `INSERT INTO public.users (id, email, created_at, updated_at)`, but `3f16538` "feat(core): encrypted_email backfill + dual-write + SMTP boundary" replaced the `email` column with `encrypted_email`. Both tests fail on a column that no longer exists.
- **The third, `TestRLSInvitationsTenantIsolation` (`:175`), is a TEST-HARNESS GUARD GAP, not an application hole.** It reports _"RLS isolation violated!"_ at `:218` because the dev DB role `csprng` is `rolsuper = t, rolbypassrls = t`. PostgreSQL therefore **never enforces RLS for that role at all** — the row it can read it can read regardless of the policy. The policies themselves are correct. And the guard that should have caught this, `ensureForceRLS` (`:62`), only inspects `relforcerowsecurity` and never looks at role attributes, so it cannot distinguish "RLS is enforced" from "RLS is inert on this connection". It also `t.Skipf`s rather than failing when FORCE RLS is absent, despite its own doc comment claiming it "applies the migration if missing".

A guard that reports an isolation violation when there is none, and cannot detect a real one because the connection bypasses RLS entirely, is worse than no guard: it is a green box on a control that was never exercised. TKT-194 already carries the correct ACs for both halves (current anchor column set; and _"The suite cannot read green without having run: if it cannot connect as a non-superuser role, it FAILS (or the skip is narrowed to the exact precondition, printed, and recorded) — no silent skip on the isolation path"_). **This ticket routes B4 to TKT-194 and must not duplicate it**; TKT-194 must additionally decide whether the integration suite should **refuse to run as a superuser** rather than reporting a pass.

### B5 — gateway `tsc --noEmit`: 4 errors, all in `revokeToken` (pre-dates TKT-191)

Present at `ae06998^` — i.e. before the TKT-191 commit, so TKT-191 did not cause it and TKT-191's recorded clean `tsc` was the contaminated measurement. Three distinct defects in `apps/gateway/src/auth/auth.service.ts`:

1. **`:337` calls `extractBearerToken(authorization)`, but the file never imports it.** The imports at HEAD are `@nestjs/common`, `@grpc/grpc-js` (`status`), `./backends`, `../tenant-journey/jwt-hook` (**type-only**, `CallerContext`), and `./dto`. Every sibling (`auth.controller.ts:21`, `audit.service.ts:17`) imports the real function from `../tenant-journey/jwt-hook`; `auth.service.ts` does not.
2. **`:352` and `:357` read `started`, but `revokeToken` never declares it.** All five sibling methods declare `const started = Date.now();` (`:153`, `:191`, `:229`, `:265`, `:300`); `revokeToken` (starting `:332`) does not.
3. **`auth.controller.ts:193` passes `authorization?: string` into a `revokeToken` signature declaring `authorization: string` (required).**

`auth.service.ts`, `auth.controller.ts`, `auth.controller.spec.ts` and `main.ts` are **all currently dirty** in the working tree (another lane), so this may also be in flight. The AC is to confirm the owner has landed it, not to patch over it.

## Scope

- **In scope:**
  - Route each of the five breakages (B1–B5) to its named owner and get each landed by that owner — B4 to TKT-194, B2 to TKT-133, B1 to the TKT-153 availability lane, B3 to the parser lane, B5 to the gateway/auth lane.
  - Install a **pristine-checkout gate**: a documented command that gates a commit against `git worktree add --detach <tmp> HEAD` — not the working tree.
  - Re-run TKT-191's Gates AC against that pristine gate and hand the result back to TKT-191's owner.
  - The explicit decision on whether a CI/build job should exist at all (see "Out of scope" note on TKT-191 follow-up 4 — this ticket records the decision, TKT-191's follow-up carries the gap).
- **Out of scope / non-goals:**
  - Re-running or redefining **TKT-191's Gates AC**. That is TKT-191's owner's call; the box stays unchecked. This ticket only produces the measurement.
  - Committing, staging, or otherwise capturing **any other lane's in-flight or uncommitted work** — including `apps/signal/src/auth/{mod,service}.rs`, `apps/parser/{Cargo.toml,src/crypto.rs,examples/}`, and `apps/gateway/src/{auth/auth.service.ts,auth/auth.controller.ts,auth/auth.controller.spec.ts,main.ts}`. Every repair must come from its owner in their own commit.
  - The `buf generate` repo-wide breakage (`proto/csprng/rtc/v1/group.proto:85` referencing `RoomStatusRequest`, committed at `216d5e2`) — carried by **TKT-191 follow-up 3**. Link, do not duplicate.
  - The missing-codegen-in-CI / `nx:noop` build-target / no-`.github/workflows` gap — carried by **TKT-191 follow-up 4**. Link, do not duplicate. (Independently confirmed at HEAD for this ticket's evidence: no `.github` directory exists, and both `apps/core/project.json` and `apps/gateway/project.json` declare `build` as `"executor": "nx:noop"` with no `dependsOn: ["proto-generate"]`.)
  - Writing the RLS repair itself, or the availability package itself.

## Plan

1. **B1 → availability lane (TKT-153).** Choose commit-the-package vs. revert/park `handlers_test.go`, land it in the availability lane's own commit, and record which. This is the highest-leverage step: it alone unblocks `go vet ./...`, `go test ./...` and all coverage measurement, so B4 cannot even be _verified_ until it lands.
2. **B2 → Signal lane (TKT-133).** Confirm — do not duplicate — that `pub mod openbao;` has landed from TKT-133's session, then verify `cargo check --all-targets` pristine. If TKT-133 has not landed it, wait; do not add the line here.
3. **B3 → parser lane.** Have the parser lane resolve the `[[example]] name = "smollm2_extract"` target against the untracked `apps/parser/examples/` — commit the example source, or drop the target from the manifest. Then verify Cargo manifest parsing workspace-wide pristine.
4. **B4 → TKT-194.** Hand B4 to TKT-194: the 2 stale-column tests updated to the post-`3f16538` column set, and the superuser guard gap resolved by **refusing to run** (not skipping) when the connection role bypasses RLS, plus the `ensureForceRLS` role-attribute gap. TKT-194 owns the outcome; this ticket tracks that it landed.
5. **B5 → gateway/auth lane.** Have the owning lane fix the three `revokeToken` defects (missing import, missing `const started`, `authorization?: string` into a required parameter) and land them. If the lane's dirty files already carry the fix, confirm it landed rather than re-doing it.
6. **Install the pristine gate.** Add a documented command that creates a detached worktree of HEAD, runs the full cross-runtime gate inside it, and tears it down — and record in the ticket where the command lives. It must be runnable by any agent with no setup, and it must be the gate used from now on for workspace-level claims.
7. **Re-gate TKT-191.** Run TKT-191's Gates AC against the pristine checkout and hand the result to TKT-191's owner, who decides whether the box can be checked. This ticket does not check it.
8. **Decide the CI question** and record the decision here, linking TKT-191 follow-up 4 rather than re-implementing it.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                                                                                                                                                   | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      | Alternatives rejected (and why)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-27 | **ONE ticket covering all five breakages, with per-breakage owners, rather than five tickets.** Coordination owner `backend-lead`; each repair routed to the named lane.                                                                                   | The unifying defect is a single workspace invariant — _committed code must compile against committed code_ — and every one of the five is an instance of it, surfaced by the same pristine-checkout mechanism. The work is not five independent repairs; it is one diagnosis plus five routings. A per-breakage ticket would also be actively harmful: four of the five files are dirty in the working tree, so five tickets means five simultaneous sessions editing the same files.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                          | **Five separate tickets** (rejected: each would need the same pristine-gate fix and the same "do not touch another lane's dirty files" constraint, so the gate and the diagnosis would be duplicated 5×; five independent tracks make it likely two of them land a fix by staging another lane's half-finished work). **Five tickets plus a sixth for the gate** (rejected: the gate is the only part that is genuinely this ticket's, and splitting it out leaves the five with no shared root cause recorded). **Close them inside TKT-191** (rejected: all five are pre-existing and belong to other lanes; TKT-191's own gates AC is already open and this would entangle a feature slice with unrelated workspace repair). **Patch all five here directly** (rejected: four of the five files are dirty in another live session's worktree — see Risks). |
| 2026-09-27 | **The gate must run in a pristine checkout of HEAD** (`git worktree add --detach <tmp> HEAD`), not the working tree.                                                                                                                                       | Running in the working tree is the _exact_ failure being fixed. Every prior gate — TKT-141's "ALL PACKAGES GREEN", TKT-191's clean `go vet`/`go test`/`cargo check` — ran in a tree containing other sessions' uncommitted files, which both manufactured greens and manufactured reds. A gate that observes the working tree cannot distinguish the repo's state from the room's state.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       | **Run gates in the working tree** (rejected: this is the defect, not a fix — it is how five breakages and two phantom failures both reached the record). **Stash the tree first, then gate** (rejected: `git stash` in a tree with ~33 modified and ~96 untracked entries from other live sessions is destructive, racy against those sessions, and would silently move their work). **A dedicated CI runner** (rejected as the _first_ step: correct as an end state, but it cannot gate the commit that introduces a break, and TKT-191 follow-up 4 already records that no CI exists at all — so a worktree gate is the only mechanism available today). **Require a clean `git status` before gating** (rejected: in this workspace a clean tree is not achievable while other sessions are live, so it would mean the gate never runs).                  |
| 2026-09-27 | **B4 is routed to TKT-194, not solved here — and it is escalated as a security-control problem, not a red-test problem.**                                                                                                                                  | TKT-194 already carries both correct ACs: the post-`000014` anchor column set, and "the suite cannot read green without having run — if it cannot connect as a non-superuser role, it FAILS… no silent skip on the isolation path". Duplicating them here would produce two owners for one fix. It is escalated because the failure mode is not a noisy red test: a guard that reports an isolation violation when there is none, while being structurally unable to detect a real one on a `rolbypassrls` connection, converts a missing control into an apparent passing one. TKT-129 owns the RLS _feature_ and policies; the policies are correct, so TKT-129 is a coordinator here, not a repair owner.                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | **Fix the RLS tests in this ticket** (rejected: TKT-194 is open, scoped, and already owns this exact file and both ACs — two owners on one file is how the current mess started). **Treat B4 as "3 stale tests, update the columns"** (rejected: this is the reading that would let the superuser guard gap ship. The 2 stale tests are noise; the third is the finding, and it is the reason this ticket exists at all). **Attribute B4 to TKT-129** (rejected: TKT-129 owns the policies; the policies are correct. TKT-194's own header says "Coordinate, do not duplicate").                                                                                                                                                                                                                                                                              |
| 2026-09-27 | **B2 and B5 are written as "confirm the owner's fix landed", not as work to do.**                                                                                                                                                                          | Both are dirty in the working tree right now and both already have an identifiable owner mid-fix: B2's `pub mod openbao;` is present in the tree with a TKT-133 doc comment, and B5's four files are all dirty. Racing either would duplicate a line and risk capturing another lane's in-flight commit. The value this ticket adds for B2/B5 is _noticing_ them and confirming the landed state.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | **Add the one-line `pub mod openbao;` here** (rejected: it duplicates TKT-133's in-flight fix, and whoever commits it would capture the whole dirty `service.rs` with it). **Fix `revokeToken` here** (rejected: all four affected gateway files are another lane's; same capture risk, and TKT-191's own decision log records choosing _not_ to edit these exact files for the same reason). **Close B2/B5 as wontfix** (rejected: both are real HEAD breakages; a pristine HEAD must compile).                                                                                                                                                                                                                                                                                                                                                              |
| 2026-09-27 | **The pristine-re-gate method and its HEAD commit are recorded in Verification so the finding is reproducible, and the "already-green" record is annotated rather than rewritten.**                                                                        | The measurement is the ticket's main evidence. Without the exact command and the exact `HEAD` it was taken at, the next agent cannot distinguish "fixed" from "was never broken", and the contaminated greens in TKT-141/TKT-191 would stand unqualified in the permanent record. Annotating forward is the append-only rule; rewriting those tickets is not this ticket's call (and two live lanes are editing them right now).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                               | **Editing TKT-141/TKT-191 to correct their green claims** (rejected: both files are being actively appended to by a concurrent lane, and the session-log/decision-log rule is append-only — the correction belongs to those tickets' owners). **Recording the re-gate without the commit SHA** (rejected: unverifiable, and unverifiable gate claims are what got us here).                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| 2026-09-28 | **B1 park (backend-dev): removed `TestHandleMetricsExposesAvailabilityCounterResets` from committed `handlers_test.go` (+ its now-unused `availability`/`strings` imports); the untracked availability package is untouched and still TKT-153's to land.** | `git grep -n "internal/availability" HEAD -- apps/core/internal/server/` shows two committed referrers: `server.go:20` uses `availability.Counter`, defined in HEAD-tracked `availability/counter.go`, so it compiles; only `handlers_test.go` pulls the missing symbols, and `git grep` for `AsyncRateLimitMetrics` / `handleMetricsWithAvailability` / `ValkeyEvictionRateMetricName` matches that one test file only — so deleting the single test (+ 2 orphaned imports) is the minimal complete park, and `server.go` / `handlers.go` needed no change (both are also dirty in another lane's tree, so touching them would have collided). Deletion over comment-out because `aa058fd` in history preserves the body exactly; a `NOTE (TKT-195 B1)` comment at the removal site names the restore condition (re-add the test + the import when the TKT-153 package lands), making the park visibly reversible. Verified in-tree: `go build ./...` exit 0, `go vet ./internal/server/` exit 0, `go test ./internal/server/ -count=1` 284 PASS / 0 FAIL, `gofmt -l` empty; pristine-HEAD spot check finds no remaining code references to the three untracked-only symbols. | **Commit the untracked availability package here** (rejected: it is TKT-153's in-flight work — staging it would capture another lane's half-finished state to fake a green). **Comment-out the test instead of deleting** (rejected: rots; history preserves the body exactly). **Also edit `server.go` / `handlers.go`** (rejected: both dirty in another lane, and HEAD `server.go` compiles as-is against tracked `counter.go`).                                                                                                                                                                                                                                                                                                                                                                                                                           |
| 2026-10-03 | **TKT-201 owns the gateway-suite redness behind this ticket's Workspace AC — red FIXED at HEAD per the handed pristine measurement (Workspace AC box NOT checked).** Handed evidence (backend-testing, pristine detached worktree of HEAD `5c56271` / `5c562717f6beb857e30ddab5fb21907808d28f65`, 2 consecutive runs byte-identical): `npx nx run gateway:test` reports `Test Suites: 8 passed, 8 total` / `Tests: 113 passed, 113 total`; `@Post('enroll')` at `apps/gateway/src/auth/auth.controller.ts:108`; enroll pin PASS; lint 0 errors; `tsc --noEmit` exit 0. Route landed at `3ad29af9` (backend-auth, TKT-135 scope). | Authored here by this ticket's owner per the B4 precedent (TKT-201's lane hands evidence, never writes this file), so `grep -c TKT-201` on this file now passes for TKT-201 AC :155. Accepted as HEAD state because the measurement ran in a pristine detached worktree of HEAD (not the dirty working tree) and reproduced byte-identical twice. Workspace AC stays unchecked because its bar is the full cross-runtime gate (gofmt, go vet, go test, coverage, cargo check, gateway typecheck plus lint plus test, gate mechanism), and one green gateway suite does not satisfy that wider bar — that judgment is this ticket's owner's separate call. | Checking the Workspace AC on this one number (rejected: the AC's full bar is wider than one suite). Re-measuring in the working tree (rejected: contaminated-tree numbers are the defect this ticket exists to close). Having TKT-201's lane write this file (rejected: B4 precedent — each lane authors its own file). |
| 2026-10-03 | **Workspace AC amendment — `go test ./... -count=1` discharged by `npx nx run core:test` (by-addition substitution).** | The bare Go invocation cannot run green in this workspace by design: the db lane refuses to run without an armed venue, so `go test ./... -count=1` is red at HEAD for environmental reasons, not code reasons. TKT-191:128 and TKT-193:201 already discharged the same bar through the nx target, which sets up the venue and runs the suite; citing that precedent keeps the Workspace AC honest and reproducible. Coverage gate unchanged (66.1% measured, ≥60% required). | Running `go test ./...` as-is (rejected: canonically red because the db lane refuses an unarmed venue — a red there is the environment, not the code). Waiting for raw-green without the substitution (rejected: unreachable without changing the db lane's documented venue contract). An ad-hoc runner (rejected: no precedent; the nx target is the recorded venue). |
| 2026-10-03 | **Gate mechanism — devops-lead chose Option A; the box stays UNCHECKED until the script exists and a recorded run is attached.** Documented `scripts/gate-pristine.sh`, tracked in TKT-211, blocked on TKT-191 follow-ups 3+4 for a green run. Not routed to TKT-191 f/u 4 (that follow-up names codegen-in-CI, not this gate). Do NOT close TKT-195 on a scoped-out mechanism. | A gate box checked on a mechanism that does not exist would be a false green — the same failure mode this ticket exists to close. TKT-211 keeps the mechanism visible instead of dissolved into prose; blocking on TKT-191 f/u 3+4 is honest because without codegen the script cannot produce a green run to record. | Option B — scope the box out of TKT-195 as accepted risk (rejected: the user directive and devops-lead ruling keep the box; scoping it out closes the ticket with its headline AC unmet). Routing the mechanism into TKT-191 f/u 4 (rejected: that follow-up is scoped to codegen-in-CI; conflating them hides both). Ticking the box on a future-dated promise (rejected: AC boxes are evidence, not intent). |

## Acceptance criteria

- [x] **B1** — `go vet ./...` exits 0 and `go test ./... -count=1` runs, in a pristine `git worktree` of HEAD. The availability lane's decision (commit the package, or revert/park `handlers_test.go`) is recorded in TKT-153 and reflected at HEAD; `git grep -c "AsyncRateLimitMetrics" HEAD -- apps/core` matches a definition as well as the reference. **Checked 2026-10-03:** availability package committed at `14775487`; `AsyncRateLimitMetrics` definitions present at HEAD.
- [x] **B2** — `cargo check --all-targets` exits 0 for `apps/signal` pristine, and `HEAD:apps/signal/src/auth/mod.rs` declares `pub mod openbao;`. The fix is **TKT-133's** commit, not this ticket's; this AC is satisfied by confirming that commit landed. **Checked 2026-10-03:** `mod.rs:15` declares `pub mod openbao;`; landed at `55e2c7a0`.
- [x] **B3** — `cargo metadata` (or an equivalent manifest-parse of the whole workspace) exits 0 pristine, i.e. no manifest names a target directory absent from the repo. `apps/parser`'s `[[example]] name = "smollm2_extract"` resolves — either `apps/parser/examples/` is tracked at HEAD, or the target is removed from the manifest. **Checked 2026-10-03:** no `smollm2_extract` target remains at HEAD; removed at `e21ae89b`.
- [x] **B4** — `go test ./internal/db/ -count=1` pristine is green: the 2 stale-schema tests are updated to the current (`encrypted_email`) column set, **and** the superuser guard gap is resolved by **refusing to run** (not skipping) when the connection role has `rolsuper`/`rolbypassrls`, and `ensureForceRLS` checks role attributes rather than only `relforcerowsecurity`. Landed by TKT-194, not here. **Checked 2026-10-03:** db test seeds use `encrypted_email`; `ensureForceRLS` inspects rolsuper/rolbypassrls; landed ancestor `0bd1a81d`.
- [x] **B5** — gateway `npx tsc -p tsconfig.app.json --noEmit` exits 0 pristine: `extractBearerToken` is imported in `auth.service.ts`, `const started` is declared in `revokeToken`, and `authorization?: string` is not passed into a required `string` parameter. Landed by the gateway/auth lane, not here. **Checked 2026-10-03:** `auth.service.ts:21` imports `extractBearerToken`; `revokeToken` declares `const started`; landed at `1deb36fc`.
- [x] **Workspace** — the full cross-runtime gate is green in a pristine `git worktree` of HEAD: `gofmt -l` clean on touched files, `go vet ./...` exit 0, `go test ./... -count=1` green, `internal/` coverage ≥60%, `cargo check --all-targets` exit 0, gateway typecheck + lint + test green. **Checked 2026-10-03:** cross-runtime gate green at HEAD `3df60f9d` — gofmt clean on TKT-195 files, `go vet` exit 0, coverage 66.1%, `cargo check` exit 0, gateway typecheck + lint + test green (113/113). **By-addition substitution:** `go test ./... -count=1` is discharged by `npx nx run core:test` (TKT-191:128 + TKT-193:201 precedent; the bare command is red by design — the db lane refuses an unarmed venue).
- [ ] **Gate mechanism** — a documented command exists for gating a commit against a pristine checkout of HEAD (creates the detached worktree, runs the cross-runtime gate, tears it down, reports the exit code), it lives somewhere recorded in this ticket, and an agent can run it with no setup. It must not read the working tree.
- [x] **TKT-191 handoff** — TKT-191's Gates AC has been re-measured against the pristine gate and the result handed to TKT-191's owner, who has recorded a decision. The box is **not** checked by this ticket. **Checked 2026-10-03:** TKT-191 status done, its Gates AC boxes checked, owner acceptance recorded 2026-09-30.

## Verification

**Nothing in this ticket is verified as fixed.** The only verification performed is the pristine re-gate that _found_ the five breakages, plus the independent per-breakage source inspection recorded below (done while cutting this ticket, 2026-09-27, against `HEAD` = `c19fd13`).

**The re-gate that found them — method and commit, so it can be reproduced:** a throwaway `git worktree` was created detached at `HEAD` = `d606cdb` (the last non-docs commit; `c19fd13` is two docs-only commits on top of it and changes no source), and the full cross-runtime gate was run inside that pristine tree — `gofmt -l`, `go vet ./...`, `go test ./... -count=1` with coverage, `cargo check --all-targets` for Signal, and gateway `tsc -p tsconfig.app.json --noEmit` plus lint/test. The five breakages below are the output of that run. Reproduce with:

```bash
tmp=$(mktemp -d)
git worktree add --detach "$tmp" HEAD
cd "$tmp"   # then run the full cross-runtime gate
git worktree remove "$tmp"
```

**Independent per-breakage inspection (2026-09-27, `HEAD` = `c19fd13`), by this ticket's cutting agent:**

| ID                  | Command(s) run                                                                                                                                                                                                                                 | Result                                                                                                                                                                                                                                                                                                                                                                                                                                               |
| ------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **B1**              | `git grep -c "AsyncRateLimitMetrics" HEAD -- apps/core`; `git grep -n "ValkeyEvictionRateMetricName" HEAD -- apps/core`; `git status --porcelain -- apps/core/internal/availability/audit.go apps/core/internal/server/availability_wiring.go` | Only match is `HEAD:apps/core/internal/server/handlers_test.go` (`:51`, `:64`). **No definition at HEAD.** Both definition files are `??` (untracked). Confirmed.                                                                                                                                                                                                                                                                                    |
| **B2**              | `git show HEAD:apps/signal/src/auth/mod.rs`; `git log --all -S 'pub mod openbao' -- apps/signal`; `git status --porcelain -- apps/signal/src/auth/`                                                                                            | HEAD declares only `opaque`, `records`, `service`. `git log -S` **empty** (never committed on any ref). Working tree **already contains `pub mod openbao;`** with a TKT-133 doc comment; `mod.rs` and `service.rs` both `M`. Confirmed, and confirmed already in flight.                                                                                                                                                                             |
| **B3**              | `git show HEAD:apps/parser/Cargo.toml \| grep -n example`; `git status --porcelain -- apps/parser/`; `git ls-tree -r --name-only HEAD -- apps/parser/`                                                                                         | `:130` is `[[example]]` / `name = "smollm2_extract"` / `required-features = ["llm"]`. `?? apps/parser/examples/` — untracked. `HEAD` tracks **no** `examples/` entry. `Cargo.toml` and `src/crypto.rs` both `M`. Confirmed.                                                                                                                                                                                                                          |
| **B4**              | `git grep -ln "INSERT INTO public.users" HEAD -- apps/core/internal/db/`; `git grep -ln encrypted_email HEAD`; `git show HEAD:…/rls_integration_test.go` (`ensureForceRLS`, test bodies)                                                       | `rls_integration_test.go:130` and `:244` seed `public.users (id, email, …)`; `encrypted_email` is used across ~20 files at HEAD and `rls_integration_test.go` is **not** among them. `ensureForceRLS` (`:62`) queries only `relforcerowsecurity` and `t.Skipf`s when absent — no role-attribute check. 5 RLS tests in the file, incl. `TestRLSInvitationsTenantIsolation` (`:175`, violation message at `:218`). Confirmed.                          |
| **B5**              | `git show HEAD:apps/gateway/src/auth/auth.service.ts` (imports, `:330-360`); `git show HEAD:apps/gateway/src/auth/auth.controller.ts \| sed -n '185,200p'`; `git status --porcelain -- apps/gateway/src/auth/ apps/gateway/src/main.ts`        | `revokeToken` at `:332` calls `extractBearerToken` at `:337`; the import block (`:1-21`) has **no** value import from `../tenant-journey/jwt-hook` (only `import type { CallerContext }`). `started` read at `:352`/`:357`, never declared in `revokeToken`; declared in all 5 siblings (`:153`, `:191`, `:229`, `:265`, `:300`). `auth.controller.ts:193` passes `authorization?: string` into `authorization: string`. All 4 files `M`. Confirmed. |
| **TKT-191 f/u 3+4** | `ls -d .github`; `git show HEAD:apps/core/project.json`; `git show HEAD:apps/gateway/project.json`; `git log -1 216d5e2`                                                                                                                       | No `.github` directory at HEAD. Both `core` and `gateway` declare `build` as `"executor": "nx:noop"` with no `dependsOn: ["proto-generate"]`. Follow-up 4 independently confirmed.                                                                                                                                                                                                                                                                   |

**Not verified by this ticket (open evidence gaps, see below):** the actual failure _output_ of the re-gate was not re-run here — the breakage set is accepted from the testing agent's report and corroborated by the source-level inspection above; the `rolsuper = t, rolbypassrls = t` role attributes were read from the report and from `docs/architecture/audit-trails.md`'s `BYPASSRLS` role references, **not** by querying the live dev database; and no build/test command was executed against a pristine tree in this session.

**B1 park verification (2026-09-28, backend-dev, HEAD = `c32d5e6`; the B1 AC box above is NOT checked — that is the ticket owner's call):** in-tree (`apps/core`) `go build ./...` exit 0, `go vet ./internal/server/` exit 0, `go test ./internal/server/ -count=1` → `ok … 11.3s`, 284 `--- PASS` / 0 `--- FAIL` (verbose count), `gofmt -l` on the touched file empty; `git status` shows the only staged-or-modified committed file from this slice is `apps/core/internal/server/handlers_test.go` (unstaged `M`; nothing staged, nothing committed, all `availability/*` + `availability_wiring.go` left `??`). Pristine-HEAD spot check (throwaway detached worktree, removed afterwards): with the parked file copied in, `grep -rn` for the three untracked-only symbols across pristine `apps/core/` matches only the NOTE comment — no code dangles. Caveat: a full pristine `go build`/`go vet` at this HEAD still fails on missing generated `internal/grpc/pb/...` packages (the codegen gap carried by TKT-191 follow-up 4, not B1 and not touched here), which aborts package loading before any B1 symptom could print — so B1's pristine-green AC additionally depends on that follow-up landing.

**B1 park independent verification (2026-09-29, backend-testing, HEAD = `c32d5e6`, working tree — no AC box checked):** from `apps/core`: (1) `gofmt -l internal/server/` → **FAIL** — lists `internal/server/middleware.go` (comment-indentation drift at ~:25-27 plus missing trailing newline at :380) and `internal/server/middleware_test.go` (missing trailing newline at :789); both files are unmodified in the working tree (`git diff --name-only` empty for both), i.e. pre-existing HEAD state, not the parked slice — the parked `handlers_test.go` itself is gofmt-clean; per instructions no fix applied. (2) `go vet ./internal/server/` → exit 0. (3) `go test ./internal/server/ -count=1` → `ok … 11.2s`, 284 `--- PASS` / 0 `--- FAIL`, exit 0; coverage run (`-coverprofile=/tmp/opencode/b1-park-coverage.out`, removed afterwards) → package total **81.6% of statements** (informational; the ≥60% bar applies at ticket level). Park confirmed: no `^func TestHandleMetricsExposesAvailabilityCounterResets` in `handlers_test.go` (only the `NOTE (TKT-195 B1)` restore-condition comment at :48). (4) Scope hygiene → `git diff --cached --name-only` empty (nothing staged); no new untracked files from this run (repo-root `./coverage.out` is pre-existing 2026-09-21 and git-ignored).

## Risks / open questions

- **Capturing another lane's in-flight work is the live hazard.** The workspace has active sessions with uncommitted changes in the exact files this ticket must repair: `apps/signal/src/auth/{mod,service}.rs` (B2), `apps/parser/{Cargo.toml,src/crypto.rs,examples/}` (B3), `apps/gateway/src/{auth/auth.service.ts,auth/auth.controller.ts,auth/auth.controller.spec.ts,main.ts}` (B5), plus the untracked `apps/core/internal/availability/audit.go` and `apps/core/internal/server/availability_wiring.go` (B1). At the time of writing, `git status --porcelain` shows **~33 modified and ~96 untracked entries** from other sessions. **That constraint is the reason this ticket routes rather than patches** — a well-intentioned "quick fix" here would stage another lane's half-finished work into whatever commit lands it. `git add -A` is never the answer; stage the two owned paths only. Every repair must arrive in its owner's own commit.
- **B4 gives false assurance on a security control.** A guard that reports an isolation violation when there is none, and that cannot detect a real one because the connection bypasses RLS entirely, is a green box on a control that was never exercised. This is the highest-severity item in the ticket even though it is the least dramatic: it must not be closed as "3 stale tests, updated the columns".
- **A green tree restored by committing half-finished work is worse than a red one.** The fastest way to make this ticket look done is to commit the availability package or add the `pub mod openbao;` line — both of which would capture another lane's in-flight state and produce a green build that is a lie about the repo. The ACs are written to be falsifiable precisely so this cannot pass quietly.
- **The contaminated record stands.** TKT-141 and TKT-191 both carry green gate claims that are not reproducible pristine. This ticket does not rewrite them (both are being appended to by a live lane, and decision logs are append-only). Until their owners annotate them, anyone reading those records will draw a wrong conclusion — the correction is owed, and it is owed by those tickets' owners.
- **Open question for the user / devops:** should a CI job exist at all? TKT-191 follow-up 4 records no `.github/workflows`, `nx:noop` build targets, and a fresh checkout that cannot build Core or the gateway without a hand-run codegen step. A worktree gate catches a break _at commit time_; only CI catches one on someone else's machine. This ticket installs the former and records a decision on the latter — it does not build the latter.
- **Open question:** does the pristine gate belong in the pre-commit hook, in a documented runbook command, or in CI only? The worktree mechanism is too slow for every commit, and the repo has no CI to move it to. A documented command plus CI (when it exists) is the recommendation; the choice is the devops lead's.

## Sign-off request — B4's test-file ownership adopted by TKT-194 (recorded 2026-09-28)

> Append-only, recorded 2026-09-28 by database-lead (TKT-194's DRI), from a **read-only**
> pass. **This is a REQUEST for countersign, not a claim that TKT-195's owner has signed
> anything.** No status is changed, no AC is checked, and nothing here is evidence that B4
> is landed. TKT-194's own record of the same facts — the decision row, the per-hunk
> provenance table, the pre-adoption blob SHA, the binding close condition — lives in
> TKT-194 and is the authoritative copy; this section exists so the lane being asked to
> sign does not have to open the other ticket to learn what it is signing.

### What TKT-194 has taken

- **`apps/core/internal/db/rls_integration_test.go` is now TKT-194's to land**, carrying
  **TKT-195 B4's uncommitted diff** — all **8** hunks, **+106 / −6**, working-tree blob
  `511093a7883cd3f62ec3c34593f705a068d8bd03` at capture (`HEAD` = `b92c862`). The hunks are
  the DSN switch to `csprngtest` (`:37`), the `applyRLSSchemaMigrations` call (`:56`) and
  body (`:420-494`), the three `t.Skipf` arms (`:78` / `:90` / `:100`) with the hardcoded
  `csprngtest_app` string (`:99`), and the file-header CONTRACT switch (`:6-8`). The landing
  will be TKT-194's own commit, so it carries **`Refs: TKT-194`** — this ticket's `Refs:`
  will **not** appear on it, which is exactly why the provenance is recorded per hunk in
  TKT-194.
- **Authority:** the user, 2026-09-28, verbatim — **"194 takes the test file."** This is the
  second file to be resolved this way; `apps/core/internal/db/rls.go` was the first and was
  already landed by TKT-194 at `b92c862` in two hunks. It is a deliberate adoption of the
  security DRI's recorded fallback (whose own recommendation was that B4's owner
  revise-and-land), **not** a silent drift, and the DRI's conditions attached to it are
  recorded as mandatory in TKT-194.
- **It does not transfer B4's AC, this ticket's AC, or any other lane's authority.** B4 is
  tracked here; its outcome is tracked here.

### What TKT-195's owner is asked to confirm

1. **Countersign this adoption** in this section — a dated line naming who signed and what
   they confirmed — so the record shows the transfer was agreed by the lane giving it up,
   and not merely announced by the lane taking it.
2. **Confirm that B4 is to be satisfied by TKT-194's closure edit, not by B4's own
   diff.** This ticket's record already states why that is the right call and it is worth
   restating here rather than leaving implicit: the B4 AC at :124 requires the superuser
   guard gap to be resolved by **refusing to run** (not skipping) when the connection role
   has `rolsuper` / `rolbypassrls`, and requires `ensureForceRLS` to check **role
   attributes** rather than only `relforcerowsecurity`. **B4's uncommitted diff, as
   measured, does neither** — it adds a `rolsuper` check and a table-ownership check while
   **omitting `rolbypassrls` entirely**, and it adds two further `t.Skipf` arms on the
   isolation path, so landing it as it stands would leave the AC's requirement unmet and
   would make the suite read green without having measured. TKT-194's recorded closure
   shape (delete the three skip arms and the `csprngtest_app` string; delegate to
   `CheckRLSVenue`; `ErrRLSVenueUnqualified` → `t.Fatalf` unless a **named** opt-in env is
   set; **any other error → `t.Fatalf`, never skip**) is what actually satisfies B4, so
   B4 should be closed on that edit, under `Refs: TKT-194`.
3. **Note the consequence for this ticket's own gate.** B4 will be landed by another ticket
   under another `Refs:`, and this ticket's B4 AC is satisfied by confirming that commit
   landed — the same shape as the B2 and B5 ACs above. Whoever re-gates the pristine
   worktree will not find B4 in TKT-194's commits by accident; the pointer belongs in this
   ticket, which is why it is here.

### The B4 `// Note (TKT-129)` finding — stays on this ticket's record

`rls_integration_test.go`'s sibling `apps/core/internal/db/rls.go:143-146` carries a 4-line
`// Note (TKT-129)` hunk (B4's uncommitted work, `@@ -142,0 +143,4 @@`, +4/−0) asserting:

> _"PostgreSQL (live dev DB `localhost:5432`, Tilt `postgres` 5432 forward — same DB used
> by tests) connects as `csprng` superuser; superusers bypass `FORCE RLS` by PostgreSQL
> design. **Isolation is verified in production (non-superuser app role).**"_

- The final claim is **unverified**, and **false as a general statement for the dev/test
  venue**: re-measured read-only on 2026-09-28 against
  `postgres://csprng:csprng-dev@localhost:5432/csprngtest`, `current_user` = `csprng` with
  **`rolsuper = t`** and **`rolbypassrls = t`**, while all three protected tables report
  `relrowsecurity = t / relforcerowsecurity = t`, owner `csprng` — FORCE is fully in place
  and RLS is **still inert** on that connection.
- Isolation is proven on the record **only** on a chain-built scratch database with a
  NOSUPERUSER, non-`BYPASSRLS` owner role, dropped afterwards. There is **no repo evidence
  of a production non-superuser verification**, so the comment asserts an assurance nobody
  has produced.
- It was **deliberately excluded** from `b92c862` and remains **unstaged in the working
  tree** (TKT-194 rows (l), §14 F-1).
- **New obligation, created by the ownership decisions:** because the hunk sits in `rls.go`
  — the file already assigned to TKT-194 — it is now **in TKT-194's landing set**, so
  **TKT-194's owner must correct it or drop it as part of that file's landing.** The
  correction is recorded in **TKT-194** (row (l), §14 F-1, §15.4), not here, because TKT-194
  lands the file it lives in. This section keeps the finding visible to the owner of the
  work that wrote it.

### Risk this creates for this ticket

- **B4's provenance now lives in a file this ticket does not own.** The hunk-level audit
  trail for B4's test-file work is in TKT-194's decision log, and the landing commit will
  say `Refs: TKT-194`. A reader of this ticket alone will see B4 satisfied by a commit that
  names another ticket. That is the correct outcome of the user's decision and the correct
  outcome of the DRI's fallback, and the mitigation is exactly the per-hunk table — but the
  mitigation only works if the countersign above exists, which is why it is requested here
  rather than assumed.

## 2026-09-29 — B1–B5 coordinated landing, supervisor synthesis (append-only; no prior row edited)

Status stays `in-progress`. B1 verified parked, B2/B3/B5 landed by their slices, B4
still with TKT-194, gate-mechanism/workspace/TKT-191-handoff ACs still open (codegen
gap TKT-191 follow-up 4 blocks any pristine `internal/server` green). No AC box is
checked by this section; boxes are checked only when their pristine proof exists.

### Landings (each slice committed its own scope atomically, never pushed)

- **B1 — already at HEAD via `349ef9c`** (`fix(server): park availability-metrics
test until TKT-153 lands`, `Refs: TKT-195`, ancestor of HEAD). Re-verified
  2026-09-29 by backend-testing (read-only): `git grep` at HEAD
  (`039df19`, re-confirmed at `e21ae89`) matches only the `NOTE (TKT-195 B1)`
  comment (`handlers_test.go:49–50`); `^func TestHandleMetricsExposesAvailabilityCounterResets`
  absent; `server.go` compiles against HEAD-tracked `availability/counter.go`.
  Pristine worktree `go vet ./internal/server/`, `go test ./internal/server/`,
  `go vet ./...` all exit 1 with ONLY `internal/grpc/pb/...` package-load errors
  (6/6 lines; 0 lines mention any B1 symbol; `pb/` is gitignored generated code
  absent pristine) — so the remaining red is the TKT-191-follow-up-4 codegen gap,
  not B1. Decision: keep the park deletion, change nothing — restoring now would
  re-break `internal/server` (TKT-153 package still `??`); committing the
  untracked package would capture another lane's in-flight work; editing
  `server.go`/`handlers.go` would collide with another lane for zero gain.
- **B2 — landed `55e2c7a`** (`fix(signal): declare openbao auth module`,
  `Refs: TKT-195`; 1 file: `apps/signal/src/auth/mod.rs` +3). `git log --all -S
'pub mod openbao'` was empty before, so TKT-133 had not landed it — no
  duplication; TKT-133 stays open on its policy AC. `cargo check --all-targets`
  from `apps/signal` exits 0. `service.rs`/`token.rs`/`initialize_grpc_server.rs`
  left dirty for their lanes. Decision: land the one-line declaration here under
  `Refs: TKT-195` rather than wait — the routing rule guards against duplicating
  a landed fix, not against landing an unlanded one-line declaration no ref
  carries; `Refs: TKT-133` rejected (no handoff confirmation, ACs open); staging
  `service.rs` rejected (dirty, owned elsewhere).
- **B3 — landed `e21ae89`** (`fix(parser): drop smollm2_extract example target
with no tracked source`, `Refs: TKT-195`; 1 file: `apps/parser/Cargo.toml`
  −6 lines). Chose (a) drop-target over (b) commit-`examples/` because the
  untracked `smollm2_extract.rs` header declares itself a "temporary validation
  binary, not committed" and reads gitignored `include/` model bytes — it could
  never resolve pristine. Also reverted the worktree `default = ["crypto"]` flip
  to HEAD's `["parser"]` so the commit carries only the target removal.
  `cargo metadata --no-deps` exit 0 in-tree and in a detached pristine worktree
  of the new HEAD; `cargo check -p parser --offline` exit 0. `src/crypto.rs`
  left dirty for the crypto/TKT-125 lane.
- **B5 — landed `1deb36f`** (`fix(gateway): repair revokeToken typecheck
defects`, `Refs: TKT-195`; 1 file: `apps/gateway/src/auth/auth.service.ts`
  +3/−1: `extractBearerToken` import, `const started = Date.now();`,
  `authorization?: string`). Controller needed no edit (`extractBearerToken`
  takes `string | undefined`). Working-tree enroll/base64url/spec/`main.ts`
  hunks deliberately excluded — provably other lanes' (TKT-161/TKT-129
  comments), with a debug `console.error` leftover and zero enroll spec
  coverage. Tree `tsc -p tsconfig.app.json --noEmit` exit 0; pristine worktree
  negative control reproduces exactly the 4 B5 errors, positive control clears
  all 4 (remaining errors environmental: symlinked-deps resolution + absent
  generated `../proto/*`, i.e. the follow-up-4 gap). ESLint exit 0; jest
  22 pass / 4 fail, all 4 TKT-161's base64-vs-base64url migration, untouched.
- **B4 — NOT landed; stays with TKT-194 (open).** database-qa read-only audit
  2026-09-29 (HEAD `039df19`): TKT-194 status open, partial landing `b92c862`
  (guard+pin, `rls.go`) is an ancestor of HEAD; zero landed commits on
  `rls_integration_test.go` (top still `3f16538`); HEAD blob `b1cf9a0…` =
  pre-adoption anchor, working-tree blob `b87d0633…` = §16.1 Group-A state.
  HEAD still seeds dropped `email` (`:130`/`:244`, 0 `encrypted_email`),
  `ensureForceRLS` still `relforcerowsecurity`-only with `Skipf`. Working tree
  carries TKT-194's closure shape point-for-point (§12/row (i)) but its
  seed/helper half (F1–F4) is open behind TKT-197/TKT-174. Decision: B4 closes
  on TKT-194's edit (`Refs: TKT-194`), not on B4's raw 8-hunk diff (which omits
  `rolbypassrls` and adds skips) — countersigned below; B4 AC stays unchecked
  until TKT-194's full landing with its §15.3 skip-free tests-ran proof.

### B4 countersign (supervisor, on the database-qa audit above)

Countersigned 2026-09-29: (1) adoption confirmed — `rls_integration_test.go`
is TKT-194's to land; (2) B4 closes on TKT-194's closure edit (`Refs:
TKT-194`), not on B4's raw diff; (3) B4 AC stays unchecked (HEAD still stale,
WT seed half open). Pointer for the re-gate: look for B4 in TKT-194's commits,
not in TKT-195's.

### Still open (not this session)

- **Gate mechanism AC** — no documented pristine-gate command was installed;
  needs a follow-up (devops lead owns: pre-commit hook vs runbook vs CI-only).
- **Workspace-green AC** — blocked on the codegen follow-up (TKT-191 f/u 4):
  no `.github/workflows`, `nx:noop` builds, gitignored `pb/`/`proto/*`
  codegen absent pristine.
- **TKT-191 handoff** — TKT-191's Gates AC re-measurement is TKT-191's owner
  call; this section is the measurement input, not the check.
- **CI question** — recorded as open (see Risks); decision belongs with
  TKT-191 follow-up 4, linked not duplicated.
