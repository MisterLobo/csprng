# Ticket: `000019_platform_audit_log` has no `.down.sql` — rollback orphans two tables and never purges their rows

- **Type:** bugfix
- **Priority:** P2
- **Tags:** database, backend
- **Status:** open
- **Responsible agent:** database-lead
- **Agents (lifecycle):** backend-lead (author/cutter); database-lead (implementer, pending); database-testing (testing, pending); database-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-06
- **Linked sessions:** `docs/sessions/2026-10-06.md`

## Goal

Every `.up.sql` in `apps/core/migrations/` has a matching `.down.sql`, so a complete
`migrate down` reverses every relation the chain created and the rollback floor carries nothing
but the runner's own bookkeeping. Today `000019_platform_audit_log.up.sql` has no rollback file,
so `public.platform_audit_log` and `public.platform_audit_log_outbox` — and every audit row in
them — survive a rollback that reports `rolled back N migration(s)` as if it had undone the
whole chain.

## Background / context

Found by TKT-232's implementer during its sweep of all `*.down.sql`, independently confirmed by
TKT-232's testing lane and by its static QA gate, and re-verified by `backend-lead` at close
(2026-10-06). It is a THIRD defect shape, distinct from the two TKT-232 fixed: not a ledger drop,
and not an intra-file ordering bug, but an absent file.

Measured at close, from the repo root:

```
$ ls apps/core/migrations/*.up.sql   | wc -l   ->  31
$ ls apps/core/migrations/*.down.sql | wc -l   ->  30
$ for f in apps/core/migrations/*.up.sql; do b=${f%.up.sql}; \
    [ -f "$b.down.sql" ] || echo "MISSING DOWN: $(basename $b)"; done
MISSING DOWN: 000019_platform_audit_log
```

One missing pair out of 31, and it is this one. (TKT-232 recorded `30 up / 29 down` when it ran;
`000031_l1_ciphertext_columns` has since landed for TKT-125a. The gap count is unchanged at
exactly one and the missing file is still 000019 — so **read `N` from your own run; never
hardcode a chain count in a probe.**)

Bun tolerates the absence rather than failing: `Rollback` skips a migration whose `Down` is
`nil` (`bun/migrate/migrator.go:326`, verified against module source by TKT-232's database-qa
gate). So the chain is not blocked — which is exactly why this sat unnoticed — and the two
relations are simply never reversed.

**Why this matters beyond tidiness.** `migrate down` is a DESTRUCTIVE rollback, and the chain's
sibling audit tables honour that:

```
$ cat apps/core/migrations/000015_audit_log.down.sql        # DROP INDEX x4; DROP TABLE audit_log
$ cat apps/core/migrations/000016_audit_log_outbox.down.sql  # DROP INDEX x2; DROP TABLE audit_log_outbox
```

`audit_log` and `audit_log_outbox` are PURGED by the same rollback that leaves
`platform_audit_log` and `platform_audit_log_outbox` fully intact. So the committed chain is
internally inconsistent about whether a rollback destroys audit history, and the runner's own
success message claims a completeness it does not have.

Measured consequence at the rollback floor (TKT-232 `## Verification` §6, venue
`csprngtest` @ 15432, re-confirmed by its testing gate):

```
$ psql … -Atc "select schemaname||'.'||tablename from pg_tables
             where schemaname not in ('pg_catalog','information_schema') order by 1;"
public.platform_audit_log
public.platform_audit_log_outbox
public.schema_migrations
public.schema_migrations_locks
```

Two of those four are 000019's orphans. The other two are the runner's own bookkeeping
(`schema_migrations` is the ledger and `schema_migrations_locks` is `m.Init`'s lock table) and
are supposed to survive — TKT-232 removed the ledger drop on exactly that argument, and this
ticket must not undo that. **This ticket's scope is the first two, never the last two.**

This is also a live violation of `docs/architecture/migration-policy.md` §1 — "**Every migration
file has a matching `.down.sql` rollback.**" (`migration-policy.md:26`, restated at `:53`) — and
it blocks TKT-232's AC-5, whose pass-bar queries pass while its own statement ("no orphaned
relation") is false. TKT-232 cannot close until this lands; see its Risks.

## Scope

- In scope:
  - Author `apps/core/migrations/000019_platform_audit_log.down.sql`: the exact reverse of
    000019's up, dropping both tables and all six of its indexes, with a WHY comment per
    `migration-policy.md` §1 that names the two relations and states that rolling back destroys
    their audit rows (the same disclosure `000015`/`000016` carry).
  - Correct the stale `migrate.go` line citations in
    `apps/core/migrations/000001_init.down.sql`'s WHY comment (`:184` → `:205`, `:182` → `:203`,
    `:451` → `:472`). Substance is already true; only the pointers moved when TKT-233's comment
    block shifted the file by 21 lines. See the decision log.
  - Prove the round trip on the sanctioned scratch venue and record the post-rollback relation
    list.
- Out of scope / non-goals:
  - Dropping the ledger or the lock table. `000001_init.down.sql` must keep its TKT-232 fix; the
    floor is SUPPOSED to carry `schema_migrations` and `schema_migrations_locks`.
  - Deleting or rewriting `000019_platform_audit_log.up.sql`. It is applied on real venues; the
    rollback path is missing, not the forward path.
  - Re-grouping the chain so `down` is not all-or-nothing. Open design question, deliberately
    not decided here (TKT-232 Risks records it).
  - `docs/architecture/schema-erd.md`. No schema change lands here — the two relations already
    exist and are already documented (`schema-erd.md:124,145,187,216`), and a `.down.sql` adds
    the reverse path, not a new shape. Policy §1's ERD refresh is triggered by a schema change.
  - The non-UTF8 venue-suite arm owed by TKT-233, and TKT-216's materialized-schema drift. Both
    are separate owners.

## Prerequisites

- WHAT infra: the sanctioned scratch Postgres —
  `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`, role
  `csprngtest_app`, database `csprngtest`, Tilt resource `pgtest`, asserted `NOSUPERUSER` +
  `NOBYPASSRLS`. It is disposable (pod-scoped `emptyDir`), so recreating the pod is the reset
  button. Never store anything there you would miss.
- HOW to reach it: from `apps/core`,
  `DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable&standard_conforming_strings=on&client_encoding=UTF8' go run ./cmd/migrate {fresh,down,status,up}`.
  Carry `standard_conforming_strings=on&client_encoding=UTF8`: the DSN params are load-bearing
  (`docs/house-rules.md:61`) and `cmd/migrate` opens pgx, which does not default the session to
  UTF8.
- WHO provisions it: the infra lane. `pgtest` already exists; nothing is provisioned inline.
- STOP LINE: if 15432 is unreachable, probe the port first (a closed port normally means the pod
  is unscheduled, not that the venue is gone), record the blocker, and stop. Port 15432, NEVER
  5432 — 5432 is the durable cluster and an assertion there is void. Never create a database on
  the durable cluster; `apps/core/scripts/provision-rls-venue.sh` is the only sanctioned way, and
  this ticket does not need it. Never hand-run SQL to work around the runner.

## Plan

1. database-lead: author `000019_platform_audit_log.down.sql` following the `000015` /
   `000016` convention (explicit `DROP INDEX IF EXISTS` for each of the six indexes, then
   `DROP TABLE IF EXISTS public.platform_audit_log_outbox`, then
   `DROP TABLE IF EXISTS public.platform_audit_log`), with a WHY comment.
2. database-lead: correct the three stale `migrate.go` line numbers in
   `apps/core/migrations/000001_init.down.sql`'s WHY comment.
3. database-lead: prove the round trip on `csprngtest` @ 15432 — `fresh` (record the applied
   count) → `down` (assert exit 0 and the post-rollback relation list) → `up` (assert the full
   count is back) → `down` again (assert the second rollback also completes).
4. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage
   (`go test ./cmd/migrate/ -count=1`, then `go test ./... -coverprofile=coverage.out` and
   `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in
   `## Audit`. Note the module-wide run writes to the durable 5432 cluster by design —
   `internal/journey`'s `TestBunAdapterIntegration` hardcodes a 5432 DSN with no skip guard —
   so record that venue fact honestly rather than claiming "never 5432".
5. devops-qa: doc-integrity gate (FINAL gate, read-only)
   `node scripts/gate-doc-integrity.mjs`; record in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited
   from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the
   same commit. On close, TKT-232's AC-5 becomes tickable — coordinate the tick with TKT-232's
   owner so the two records agree.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-06 | **The missing `.down.sql` was NOT added inside TKT-232 — it is this ticket.** TKT-232's implementer, testing lane and QA gate each found the gap and each recorded it rather than fixing it | Two independent reasons. (1) SCOPE: TKT-232 was scoped to two named defect shapes — a ledger drop and an intra-file ordering bug — and this is a THIRD (an absent file). Widening a bugfix to a third shape breaks the one-logical-change-per-commit rule the repo's commit protocol is built on. (2) AUTHORITY: adding `000019_platform_audit_log.down.sql` CHANGES WHAT `migrate down` DOES TO A COMMITTED CHAIN. It converts a rollback that silently preserves `platform_audit_log` into one that destroys it. That is a behaviour change on the shared rollback path, it needs its own proof on its own venue, and the closer — not an implementer working inside a two-defect ticket — owns chain-scope changes. The implementer recorded this reasoning in TKT-232's decision log and its Risks named backend-lead to cut the follow-up; this ticket is that discharge | Writing the down file inside TKT-232 (rejected: widens a gated commit's scope to a third defect shape and puts a chain-behaviour change in a commit already past its gates); ticking TKT-232's AC-5 and noting the residue in Risks (rejected: the AC statement demands "no orphaned relation" and two are orphaned — a tick is a verified claim, and this one would be false); leaving the gap undocumented and moving on (rejected: it is a live §1 violation, and an undocumented policy violation is worse than a tracked one) |
| 2026-10-06 | Priority **P2** | The README's P2 band is "Data-integrity risk in landed code — committed code can lose, corrupt, double-apply, or **fail to purge data**". This is the last clause, measured: `000015`/`000016`'s down files purge `audit_log` and `audit_log_outbox` on the same rollback that leaves 000019's two tables and all their rows intact, while the runner reports `rolled back N migration(s)`. Committed code under-reports what a destructive operation destroyed. It is also a live `migration-policy.md` §1 violation, which is a standing defect rather than a documentation nit | **P1** (rejected: no caller-facing path returns a wrong answer, and no tenant data is destroyed — the residue is audit rows in `public`, and `down` is an operator action, not a caller path); **P6** (rejected: P6 is record correctness — bookkeeping that changes no runtime behaviour. This changes runtime behaviour of the shared rollback path); **P5** (rejected: not an enabler — it is a defect in shipped migration files, which is what TKT-232 is) |
| 2026-10-06 | Fold the stale `migrate.go` citation correction into THIS ticket | Both edits are `apps/core/migrations/*.sql`, both are unblocking or correctness-of-record fixes to WHY comments, and both belong to `database-lead`'s slice. One lane, one commit, one `*.sql` touch — which also keeps AC-5 (zero drift) satisfiable as "exactly two migration paths". database-qa (TKT-232 F-2) and backend-doc (TKT-232) both escalated it as a LOW finding and named database-lead as the owner; TKT-232 is `in-progress` and blocked on this ticket, so routing it through TKT-232 would serialise two independent one-line fixes behind a scope question | A second ticket for three line numbers (rejected: ceremony out of proportion to a 3-digit correction, and it would scatter `*.sql` ownership across lanes); editing the `.sql` from a doc lane (rejected: `*.sql` is database-lead's, and an unrequested touch to another lane's gated commit's file is exactly how two lanes collide); leaving the stale numbers (rejected: a line citation is a claim about where to look; `184` and `451` now resolve to unrelated statements, and database-qa verified the substance is true while the pointers are not) |
| 2026-10-06 | The ACs target the FLOOR STATE, not a red `up` — because the round trip is not currently broken | Measured on `000019_platform_audit_log.up.sql`: every statement is `CREATE TABLE IF NOT EXISTS` / `CREATE INDEX IF NOT EXISTS` (6 indexes, all `IF NOT EXISTS`). So re-applying over the orphaned tables is a silent no-op, and `fresh → down → up → down` already exits 0 today. Asserting a currently-green `up` as an AC would be a vacuous bar: it would pass both before and after the fix, so it proves nothing about the change. AC-3 therefore asserts the orphan count at the floor, which is the thing that changes | Asserting `up` exits 0 as the headline AC (rejected: vacuous — green before and after, so it cannot discriminate); hand-`DROP`-ing the tables to force a red `up` for the proof (rejected: forbidden — never hand-run SQL to work around the runner); deleting `000019`'s up file to make the gap impossible (rejected: it is applied on real venues; the forward path is correct and the rollback path is missing) |
| 2026-10-06 | Drop the outbox table BEFORE `platform_audit_log`, even though no FK requires it | Measured: `000019_platform_audit_log.up.sql` contains no `REFERENCES` and no `FOREIGN KEY` — the outbox's `audit_log_id` is joined by a UNIQUE INDEX (`idx_platform_audit_outbox_audit_log_id`), and `schema-erd.md:187` records the relationship as "logical 1:1, UNIQUE, no FK". So today the order is free. Child-before-parent is the conventional order and it stays correct if a future migration ever adds a real FK, which the current file makes easy to add without noticing | Following the child-first order with no note (rejected: a reader cannot tell whether it is required, tested, or cargo-culted, and this repo's whole stance on `.sql` is that a WHY comment states the reason); dropping the parent first because nothing forbids it today (rejected: same, plus it makes a later FK addition a silent migration-time failure rather than a code-review catch) |

## Acceptance criteria

- [ ] A matching rollback file exists. Pass bar: `ls apps/core/migrations/000019_platform_audit_log.down.sql` prints the path and exits `0`.
- [ ] The file carries a WHY comment naming both relations and stating that rolling back destroys their audit rows. Pass bar: `grep -c 'platform_audit_log_outbox' apps/core/migrations/000019_platform_audit_log.down.sql` prints `>= 1` AND `grep -c '^-- ' apps/core/migrations/000019_platform_audit_log.down.sql` prints `>= 1`.
- [ ] Both tables are dropped, outbox before parent. Pass bar: `grep -nE 'DROP TABLE IF EXISTS public\.platform_audit_log(_outbox)?;' apps/core/migrations/000019_platform_audit_log.down.sql` prints the two lines with `_outbox` FIRST.
- [ ] All six of 000019's indexes are dropped explicitly, matching the `000015`/`000016` convention. Pass bar: `grep -c 'DROP INDEX IF EXISTS' apps/core/migrations/000019_platform_audit_log.down.sql` prints `6`.
- [ ] The rollback floor carries no relation from 000019. Pass bar: on the `pgtest` venue at **15432**, after `go run ./cmd/migrate fresh` (exit `0`) then `go run ./cmd/migrate down` (exit `0`), `select count(*) from pg_tables where schemaname='public' and tablename in ('platform_audit_log','platform_audit_log_outbox')` returns `0`. Both the exit codes and the query output are pasted in `## Verification`. **`schema_migrations` and `schema_migrations_locks` are NOT orphans** and are not part of this bar.
- [ ] The round trip is unbroken and not one-shot. Pass bar: `up` after the `down` exits `0` and prints `applied N migration(s)` where `N` is the SAME number the preceding `fresh` printed (read it from the same run — do not hardcode it), and a second `down` then exits `0` and prints `rolled back N migration(s)` again.
- [ ] Scoped suite green and the module static gate clean. Pass bar: `go test ./cmd/migrate/ -count=1` exits `0` and `go vet ./...` exits `0` with no output, both from `apps/core`.
- [ ] Zero drift outside the two migration files this ticket names. Pass bar: `git diff --stat HEAD -- apps/core/` names only `apps/core/migrations/000019_platform_audit_log.down.sql` and `apps/core/migrations/000001_init.down.sql`, and `git status --porcelain apps/core/migrations/` lists no third path.
- [ ] The `000001_init.down.sql` WHY comment cites the landed `migrate.go` lines. Pass bar: `grep -c 'migrate.go:205' apps/core/migrations/000001_init.down.sql` prints `>= 1` AND `grep -c 'migrate.go:203' …` prints `>= 1` AND `grep -c 'migrate.go:472' …` prints `>= 1` AND `grep -cE 'migrate\.go:(184|182|451)\b' …` prints `0`.

## Verification

Measured by `backend-lead` (the cutter) on 2026-10-06, from the repo root, against the landed tree.
These are the facts this ticket starts from; the implementer's own runs go in `## Audit`.

```
$ ls apps/core/migrations/*.up.sql   | wc -l   ->  31
$ ls apps/core/migrations/*.down.sql | wc -l   ->  30
$ for f in apps/core/migrations/*.up.sql; do b=${f%.up.sql}; [ -f "$b.down.sql" ] \
    || echo "MISSING DOWN: $(basename $b)"; done
MISSING DOWN: 000019_platform_audit_log
```

`000019_platform_audit_log.up.sql` — the exact reverse surface, in file order:

| # | Relation created | `IF NOT EXISTS`? | Note |
| - | ---------------- | ---------------- | ---- |
| 1 | `public.platform_audit_log` (table) | yes | 19 columns, `PK id UUID` |
| 2 | `public.platform_audit_log_outbox` (table) | yes | `audit_log_id UUID NOT NULL`, **no FK** |
| 3 | `idx_platform_audit_tenant_time` | yes | `(tenant_id, occurred_at DESC)` |
| 4 | `idx_platform_audit_action` | yes | `(action, occurred_at DESC)` |
| 5 | `idx_platform_audit_occurred_at` | yes | `(occurred_at DESC)` |
| 6 | `idx_platform_audit_resource` | yes | `(resource_type, resource_id)` |
| 7 | `idx_platform_audit_outbox_pending` | yes | partial, `WHERE processed = false` |
| 8 | `idx_platform_audit_outbox_audit_log_id` | yes | `UNIQUE (audit_log_id)` |

So: 2 tables, 6 indexes, zero foreign keys, every statement already guarded.

```
$ grep -niE 'references|foreign key' apps/core/migrations/000019_platform_audit_log.up.sql
(no output)
```

**Bun's tolerance of the gap** — `bun/migrate/migrator.go:326` is
`if !cfg.nop && migration.Down != nil`, so a migration with no `Down` is skipped by `Rollback`
rather than failing. TKT-232's database-qa gate read this from the module cache of `bun@v1.2.18`
and confirmed it; it is why the chain was never blocked and the residue went unnoticed.

**The TKT-231 venue suite is not affected.** `copyMigrationFiles`
(`apps/core/cmd/migrate/migrate_venue_test.go:97-113`) copies only the `.up.sql`/`.down.sql` pairs
it is explicitly given, and no test in that file names `000019` — the prefixes are `000001`/`000002`/
`000003`/`000099`. So `go test ./cmd/migrate/ -count=1` observes the same thing before and after
this change. (It is also strictly more robust afterwards: that helper `t.Fatalf`s on a missing
`.down.sql`, so any future test naming `000019` would fail today and will not after.)

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-06 | backend-lead | Cut (author/cutter) | Cut from `TEMPLATE.md` at TKT-232 close, discharging the "**Action: backend-lead to cut a follow-up ticket for `000019_platform_audit_log.down.sql`**" recorded in TKT-232's Risks and the three decision rows that reported it. Gap re-verified at cut, not inherited: `31 up / 30 down`, one missing pair, `000019_platform_audit_log`. Implementer, testing, QA, doc-integrity, closer all pending |
| — | database-testing | Scoped suite + coverage: `go test ./cmd/migrate/ -count=1`, `go test ./... -coverprofile=coverage.out` | pending |
| — | database-qa | Static gate: `go vet ./...` | pending |
| — | devops-qa | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | pending |
| — | backend-lead | Close verdict + commits | pending |

## Risks / open questions

- **Do not "fix" the ledger while you are in here.** `000001_init.down.sql` no longer drops
  `schema_migrations`, and that is deliberate (TKT-232 D1): the ledger is the runner's own
  bookkeeping. The floor is SUPPECTED to carry `schema_migrations` and `schema_migrations_locks`.
  A rollback that leaves nothing behind would be the regression, not the fix.
- **Dropping 000019's tables destroys audit rows.** That is the intended semantics of a
  destructive rollback and it is exactly what `000015_audit_log.down.sql` and
  `000016_audit_log_outbox.down.sql` already do for the sibling tables — but it is a real
  consequence on a real venue, so the WHY comment must say it plainly rather than let a reader
  infer a free undo. If a deployment has written `public.platform_audit_log` rows and someone
  runs `down`, that history goes; that is what they asked for, and the comment should make the
  price legible before they run it.
- **The chain is 31 `.up.sql` today and will not stay 31.** Do not hardcode a count in a probe or
  an AC; read `N` from the same run's `fresh` output. TKT-125a has already moved it once during
  this ticket's life.
- **`gofmt -l apps/core/migrations/` is a no-op bar.** That directory contains ZERO `.go` files
  (measured by TKT-232's database-qa gate), so the command inspects nothing and can say nothing
  about `.sql` formatting. Do not cite it as SQL verification. There is no `.sql` linter in the
  repo's gate chain; correctness here rests on the venue proof and on the QA gate's own review.
- **`internal/journey`'s `TestBunAdapterIntegration` writes to the durable 5432 cluster** on any
  module-wide run — hardcoded DSN, no skip guard, no arming env, and it INSERTs a `test-integ-%`
  tenant per run with no cleanup. Record that venue fact in `## Audit`; do not paper it as
  "never 5432", and do not delete the row it leaves (dropping rows on the durable cluster is
  itself a write).
- **This ticket unblocks TKT-232's AC-5, and TKT-232 cannot close until it does.** On close,
  the AC-5 tick and TKT-235's `done` should land together, or one of them will briefly assert
  something the other contradicts. TKT-232 is currently `in-progress`; see its Risks for the
  reasoning.
