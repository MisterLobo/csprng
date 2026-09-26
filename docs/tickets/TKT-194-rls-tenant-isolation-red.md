# Ticket: Restore RLS tenant isolation on the three protected `public` tables

- **Type:** bugfix
- **Tags:** database, backend, security
- **Status:** draft
- **Responsible agent:** backend-dev, database-lead
- **Created:** 2026-09-27
- **Linked sessions:** `docs/sessions/2026-09-27.md`
- **Related:** [TKT-129](TKT-129-rls-enforcement.md) (`in-progress`) — owns the RLS feature,
  the policies, and the `internal/db` RLS lane. **Coordinate, do not duplicate** — see
  Background.
- **Refs:** TKT-129 (RLS lane), TKT-141 (the testing gate that surfaced this red)

## Goal

`internal/db`'s three red RLS integration tests are green, and tenant isolation on
`public.memberships`, `public.invitations` and `public.opaque_records` is **proven** rather
than asserted: a tenant-A-scoped transaction provably reads zero rows belonging to tenant B,
on all three tables, with the stale seeds fixed so the assertions actually execute.

## Background / context

The 2026-09-27 TKT-141 testing gate returned RED on `internal/db`: three RLS integration
tests fail, in two distinct ways.

**1 — an ACTUAL isolation violation.** `TestRLSInvitationsTenantIsolation`
(`apps/core/internal/db/rls_integration_test.go:200`) fails at `:243`:

```
tenantA scoped query: got 1 rows for emailB (tenantB) — RLS isolation violated! want 0
```

A transaction scoped to tenant A read a row belonging to tenant B. The assertion is the
requirement, not a stale expectation: `db.ProtectedTables()` (rls.go:145) lists
`public.memberships`, `public.invitations`, `public.opaque_records` as the RLS-protected
set, and this is the lane whose whole purpose is that a tenant cannot read another tenant's
rows.

**2 — two seeds that cannot run.** `TestRLSMembershipsTenantIsolation` (`:131`) and
`TestRLSOpaqueRecordsTenantIsolationAndB1Exemption` (`:255`) both seed the anchor table as
`INSERT INTO public.users (id, email, created_at, updated_at)` (`:155`, `:269`), and
`000014_pii_column_cleanup.up.sql:28` dropped that column
(`ALTER TABLE public.users DROP COLUMN IF EXISTS email`). Both die with
`column "email" of relation "users" does not exist` — so for these two tables the isolation
assertion never executes at all. The fix for (1) is meaningless on a lane where two of three
assertions do not run.

**Pre-existing, and still a red.** TKT-141's gate verdict records these as byte-identical at
the parent commit (proven via pristine detached worktrees), so they are not a TKT-141
regression — and TKT-141 did not fix them either. They therefore sit as a background condition
on every full-suite gate, which is exactly how a real isolation violation becomes normalized.
It gets its own ticket, with its own owner and its own acceptance bar.

**Two connections worth carrying into the fix.** TKT-141 records that these same RLS tests
SKIP on a superuser connection, so the lane can read green in one run and red in another —
the detection gap is part of the defect. And TKT-192 (TKT-141 S3b) demotes
`public.opaque_records` to operator verifiers at the code-path level; if the invitations
violation turns out to need operator-scope semantics, the two owners coordinate rather than
each "fixing" the table's isolation their own way.

## Scope

- In scope:
  - **Restore tenant isolation** on the three protected `public` tables so a tenant-A-scoped
    transaction cannot read tenant B's rows: diagnose the invitations violation at the
    policy / transaction / session-variable level (`app.current_tenant`, `app.is_b1_admin`,
    the `SET LOCAL` scoping, or the read path) and fix the actual defect.
  - **Fix the stale seeds**: both `public.users` seeds use the post-000014 anchor shape
    (`email_lookup` / `encrypted_email`), never the dropped `email` column. Seeds run against
    the real schema — no hand-written DDL copy of a versioned migration.
  - **The negative test that proves isolation**: cross-tenant reads return **zero** rows on
    all three tables, asserted as zero (not as "the count we expected").
  - **The detection half**: the RLS suite must not read green without having run — see the
    skip decision below.
  - Mutation checks for every change: removing or loosening the thing each pin guards makes
    that pin fail, recorded in Verification.
- Out of scope / non-goals:
  - New RLS-protected tables, new roles, or policy design beyond restoring the three. That is
    TKT-129's lane.
  - Tenant tables' non-RLS posture (`ADR-004:26`) — they are deliberately not RLS-protected.
  - TKT-141 S3b's code-path demotion of `public.opaque_records` (`internal/authz`), and S3c's
    gates: TKT-192 / TKT-193.
  - Backfilling or repairing legacy `public.opaque_records` rows (TKT-141 S5 owns the
    brownfield rows; follow-up 16 records the 14 dev `vault:v1:` rows).

## Plan

1. backend-dev/database-lead: reproduce all three reds against a **non-superuser** role and
   record the exact failures (the superuser path skips and hides the lane).
2. Fix the seeds first — two of the three tests must be able to run before anything else is
   measurable.
3. Diagnose the invitations violation: is it the policy predicate, the session-variable
   scoping, the read path, or the `is_b1_admin` exemption?
4. Fix the actual defect; add the zero-row negative across all three tables.
5. Mutation-check every pin; run the gates; record evidence.

## Decision log (reasoning required)

| Date       | Decision                                                                                 | Reasoning                                                                                                                                                                                                                                                                           | Alternatives rejected (and why)                                                                                                                                                 |
| ---------- | ---------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-27 | The RED moves out of TKT-141's gate footnote into its own ticket                         | TKT-141's verdict already establishes it as pre-existing and byte-identical at the parent, so it is not a TKT-141 regression — but a real isolation violation sitting on every full-suite gate trains readers to ignore red security output. It needs an owner, an AC, and a close. | Leaving it as a TKT-141 background condition (rejected: a background condition on a slice ticket is not a deadline, and TKT-141's scope is identity re-scoping, not RLS policy) |
| 2026-09-27 | The acceptance bar is the RED itself, plus a zero-row negative                           | A green suite that no longer proves isolation is not a fix. Stating the bar up front removes the "the test was wrong" exit.                                                                                                                                                         | "Update the assertion to match current behavior" (rejected: 1 row for tenant B under a tenant-A context is the defect); adding a skip (rejected: hides it behind green)         |
| 2026-09-27 | Both seed failures are fixed in the SAME ticket as the isolation violation               | They are one lane failing for two reasons, and a seed that cannot run means the isolation assertion never executes. Fixing only the violation would leave two of the three tables unproven, and no ticket could close honestly.                                                     | Two tickets (rejected: the seed fix blocks the proof of the violation; neither closes alone)                                                                                    |
| 2026-09-27 | TKT-129 coordination is a gate, not a courtesy                                           | TKT-129 owns the RLS feature and the policies. If the invitations violation is a policy defect, the fix belongs in that lane's history and must not be re-landed in parallel.                                                                                                       | Independent fix with no coordination (rejected: two owners editing the same policy is how a "fix" lands twice with different predicates)                                        |
| 2026-09-27 | The suite's silent-skip path is treated as part of the defect, not as a separate cleanup | TKT-141 records that these tests skip on a superuser connection, so the lane can read green in one run and red in another. Tightening it is the difference between a red that gets fixed and a red that gets inherited.                                                             | Leaving the skip and fixing only the failures (rejected: the next red would hide the same way; detection is the half of the defect that let this sit)                           |

## Acceptance criteria

- [ ] `go test ./internal/db/ -run 'TestRLS' -count=1` is green: all three previously-red tests pass, and the whole `internal/db` package is green.
- [ ] `TestRLSInvitationsTenantIsolation` holds the zero: a tenant-A-scoped transaction reads 0 rows for tenant B's invitation, mutation-checked (loosening the policy, or dropping the `SET LOCAL` tenant context, fails this test).
- [ ] `TestRLSMembershipsTenantIsolation` and `TestRLSOpaqueRecordsTenantIsolationAndB1Exemption` seed `public.users` through the post-000014 anchor shape and pass; no `email` column reference remains in the test file.
- [ ] A negative test proves cross-tenant reads return **zero** rows on all three protected tables — the zero asserted, not inferred from a passing count.
- [ ] The suite cannot read green without having run: if it cannot connect as a non-superuser role, it FAILS (or the skip is narrowed to the exact precondition, printed, and recorded) — no silent skip on the isolation path.
- [ ] Every change is mutation-checked; each pin's failing mutation is recorded in Verification with its output.
- [ ] The fix is diagnosed, not tuned: the Verification names WHY a tenant-A context could read a tenant-B row (policy predicate, session-variable scoping, read path, or the B1 exemption).
- [ ] Gates: `gofmt -l` clean on every touched file; `go vet ./...` clean; `go test ./internal/db/ -count=1` green; `internal/` coverage ≥60% (these tests only add); a live run against a non-superuser role as evidence.
- [ ] TKT-129 is updated with what this ticket changed (or a pointer to this ticket), so the two owners' records agree.
- [ ] Any new TKT-141 interaction is recorded in TKT-141 by its owner, not here.

## Verification

<Not started — this ticket is `draft`. The gates above are the bar; evidence goes here when
run.>

## Risks / open questions

- **The invitations violation may be a policy defect** in a table TKT-129 has already changed;
  the fix could have a wider blast radius than "one predicate" — escalate to TKT-129's owner
  before landing if the diagnosis reaches past the invitations table.
- **The dev DB is AutoMigrate-managed with no `schema_migrations` ledger** (TKT-141
  follow-up 16), so dev policy/migration state may not match the committed chain. Verify
  against a scratch database before concluding a policy is simply missing.
- **Fixing the seeds may surface more failures** that the seed error was hiding. The close
  requires the whole package green, so budget for that rather than treating new reds as scope
  creep.
- The two lane-visible states (superuser skip vs non-superuser red) mean "the suite is green"
  is not a fact about this ticket. The close must state which connection the evidence came
  from.
