# Ticket: Restore `public.bootstrap_sessions` — model registration + uncommitted migration

- **Type:** bugfix
- **Tags:** database, backend, security
- **Status:** done — closed by Supervisor 2026-09-27, commit `554255b`
- **Responsible agent:** database-modeling (fix), backend-testing + backend-qa (QA gate)
- **Created:** 2026-09-26
- **Linked sessions:** `docs/sessions/2026-09-26.md`

## Goal

`public.bootstrap_sessions` has no creation path in any git-derived database. Its Bun model was never
registered in `PublicModels()`, and its only versioned migration (`000008`) was never committed. Restore
both, and add a structural guard so the class of defect cannot recur silently.

## Background / context

Reported as "removed from live db." It was never removed — **it was never created** on any
git-derived database. Two independent defects, either sufficient:

**Defect 1 — the model was never registered.** `PublicModels()`
(`apps/core/internal/models/public.go:96-113`) has no `BootstrapRecordBun` entry.
`git log --all -S'BootstrapRecordBun' -- apps/core/internal/models/public.go` returns **empty** — it was
never on the list, so dev AutoMigrate (`runDevAutoMigrate`, `server.go:684-712`, which passes
`PublicModels()` via `WithModel(...)`) has never created the table.

**Defect 2 — the only versioned migration is uncommitted.** `git status` shows
`?? apps/core/migrations/000008_bootstrap_registry.{up,down}.sql`. 47 tracked migration files, 51 on
disk. `git check-ignore` proves it is not ignored — it was simply never `git add`ed. And
`000009_pii_blind_indexes.up.sql:63,66` (tracked) does `ALTER TABLE public.bootstrap_sessions ADD
COLUMN`, so **the committed migration set depends on a file that is not in the commit.**

**This is the same defect that was found and fixed for a different table one day earlier.**
Commit `96e288c` (2026-09-25), verbatim: _"PublicModels omitted IdempotencyRecordBun since 654b09c, so
AutoMigrate DBs lack public.idempotency_records and the journey integration reds. Adds registration, pk
tags matching 000007, guard test, self-setup DDL. Refs: TKT-176"_ Identical cause, identical symptom,
different table.

**Known since 2026-09-14 and never actioned.** TKT-086: _"Only `000008_bootstrap_registry.{up,down}.sql`
untracked — legitimate versioned migration, TKT-080 content, another slice's file."_ TKT-128
(2026-09-21): _"`000008` still untracked (TKT-080)"_ with follow-up _"commit/triage `000008` via TKT-080
owner."_ TKT-080 is `done` with the file still uncommitted.

### Why this is security-relevant, not cosmetic

`BootstrapRegistry.lookup` (`authz/bootstrap.go:643-673`) is **deliberately fail-open**:

```go
if r.db != nil {
    if err := r.db.NewSelect()…Scan(…); err == nil {
        if dbRec.Revoked    { return "", ErrBootstrapRevoked }   // unreachable without the table
        if dbRec.Sub != sub { return "", …ErrInvalidBootstrap }  // unreachable without the table
        return dbRec.BoundTenant, nil                            // unreachable without the table
    }
}
// falls through to the in-memory map, then:
return "", nil   // ← ALLOW
```

The function's own comment states the doctrine: _"Unknown jtis pass — the signature is the mint
authority; only tracked state can deny."_ So the table's job is to be the thing that says **no**. With
it missing, a Postgres error is indistinguishable from "no row exists" — both fall through. No error
surfaces, no metric is emitted, nothing is logged.

Consequence — three of the table's four roles are **deny-paths** that silently stop existing:

| Role                                                    | Missing-table behaviour                              |
| ------------------------------------------------------- | ---------------------------------------------------- |
| Mint registration (`jti → sub`)                         | subject-mismatch check unreachable — fail-open       |
| Tenant binding (`jti → bound_tenant`, exactly one)      | "one credential → one tenant" unenforced — fail-open |
| Revocation (`revoked` flag)                             | **revocation unenforceable** — fail-open             |
| Founder fact (`SubjectForTenant`, `bound_tenant → sub`) | reports `false`, caller denies — **fail-closed**     |

Plus **replay protection is lost**: TKT-086 ruled that _"a Postgres PK enforces uniqueness exactly once
via its backing unique btree — one `jti` yields at most one row, which is the entire semantic the
registry needs."_ No table → no PK → dedup falls back to the per-process in-memory map, which dies on
restart and is not shared across replicas.

**Blast radius is scoped:** only `server/journey_grpc.go:138` (`NewBootstrapRegistry(db)`) consults the
table. `server.go:432` (`NewBootstrapRegistry()`, no DB handle) never did and is unaffected. The affected
path is **tenant provisioning / the journey service**.

## Scope

- In scope:
  - Register `(*BootstrapRecordBun)(nil)` in `PublicModels()`.
  - Commit `000008_bootstrap_registry.{up,down}.sql` **byte-for-byte unchanged**.
  - Add a structural guard test asserting membership in `PublicModels()`.
- Out of scope / non-goals:
  - **The six discarded errors** at `authz/bootstrap.go:532,586,611,634,654,715` (`_, _ =`).
    Deliberately excluded: surfacing them can reveal pre-existing failures in unrelated paths and is a
    behaviour change, not a restoration. Tracked as a follow-up below.
  - `000014_pii_column_cleanup.{up,down}.sql` — also untracked, same class, different defect. See Risks.
  - Any change to `000008`'s SQL content.
  - Any change to the six call sites, the registry logic, or the TTL semantics.

## Plan

1. `database-modeling`: add the registration entry + a guard test modelled on
   `idempotency_bun_test.go`.
2. Commit `000008` verbatim alongside it, per `migration-policy.md` §1 stage 5 (model + migration in the
   same atomic commit).
3. `backend-testing`: full suite + coverage (≥60% for `internal/`).
4. `backend-qa`: `go vet ./...`.
5. Supervisor: verify hashes unchanged, commit, close.

## Decision log (reasoning required)

| Date       | Decision                                                                                                               | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | Alternatives rejected (and why)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              |
| ---------- | ---------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-26 | **Commit `000008` byte-for-byte; do not regenerate it**                                                                | Bun keys applied-migrations on the **full basename**. Any live DB that recorded `000008_bootstrap_registry` as applied will re-apply a rewritten file as a new pending migration, or fail. `000008` also predates `migrate diff` availability in this toolchain, so regenerating would also change the file for no correctness gain.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             | Regenerate via `migrate diff` per `migration-policy.md` §1 stage 4 (rejected: unsafe against an already-migrated DB, and `migrate diff` has no diff subcommand in this toolchain — `rating-and-reviews.md` §5.5 step 4 records this as `verify`). Rewrite the SQL (rejected: gratuitous risk, zero benefit).                                                                                                                                                                                                                                                                 |
| 2026-09-26 | **Do both** registration and migration commit, not either                                                              | Registration alone leaves production (which uses `core migrate up`, never AutoMigrate) still missing the table. The migration alone leaves dev AutoMigrate still missing it. This is exactly the two-part shape of the `96e288c` fix.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            | Registration only (rejected: fixes dev, leaves prod broken). Migration only (rejected: fixes prod/dev-migrated, leaves AutoMigrate DBs broken).                                                                                                                                                                                                                                                                                                                                                                                                                              |
| 2026-09-26 | **Exclude the error-swallowing fix**                                                                                   | `_, _ =` at six call sites is why a 12-day-old defect was invisible. But making those errors fatal can surface pre-existing failures in unrelated paths, and that is a behaviour change requiring its own investigation. Bundling it would make this commit's blast radius unpredictable and could block the restore.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                            | Fix the errors in the same commit (rejected: mixes a restoration with a behaviour change; risks unrelated red tests and muddies the revert path). Leave it unrecorded (rejected: the invisibility is the reason this recurred — it must be tracked).                                                                                                                                                                                                                                                                                                                         |
| 2026-09-26 | **Add a guard test, not just a registration**                                                                          | `bootstrap_registry_bun_test.go:56` registers the model **locally inside the test** (`db.RegisterModel((*BootstrapRecordBun)(nil))`), so it asserts the model is well-formed and passes while the production list stays empty. That is precisely why the existing test never caught this. Mirroring `TestPublicModelsIncludesIdempotency` converts a well-formedness test into a registration guard.                                                                                                                                                                                                                                                                                                                                                                                                                                                                             | Registration only, no guard (rejected: `96e288c` added a guard for exactly this reason, and three sibling guards already exist — `TestPublicModelsIncludesMembership`, `TestPublicModelsIncludesIdempotency`, `TestPendingAdminInviteRegistered`). Rewrite the existing test (rejected: it has value as a shape/uniqueness test; add a second test instead).                                                                                                                                                                                                                 |
| 2026-09-26 | **Recorded: model ≡ SQL parity already holds, so no ERD/migration amendment is needed**                                | `000008` creates 6 columns (`jti, sub, bound_tenant, revoked, expiry, created_at`); `000009:63,66` adds `sub_lookup` + `encrypted_sub`; `BootstrapRecordBun` has exactly those 8. The chain converges, so `schema-erd.md` and `table-schemas.md` need no change for this ticket.                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 | Regenerating DDL to match (rejected: parity already holds; a change would be gratuitous). Amending the ERD (rejected: nothing changed in the model or the SQL).                                                                                                                                                                                                                                                                                                                                                                                                              |
| 2026-09-27 | **Place `(*BootstrapRecordBun)(nil)` directly after `IdempotencyRecordBun`, with a WHY comment block above the entry** | `IdempotencyRecordBun` is the same _kind_ of entry — a single-table credential/record model added long after the original list was written, whose registration had to be bolted back on by a later ticket (TKT-176). Adjacent placement puts the two "registration restored by a follow-up ticket" entries together, so the next reader sees the pattern rather than having to infer it. The comment is a block above the entry (the `PendingAdminInvite` style) rather than a trailing line because the reason is three sentences — revocation and tenant binding silently disabled, never-registered rather than removed, fail-open lookup — which does not compress into a single trailing `//` without losing the causal chain. A block above also keeps the entry visually distinct from `PendingAdminInvite`, whose explanatory block must stay attached to its own entry. | Appending at the very end, after `PendingAdminInvite` (rejected: separates the two same-class entries and pushes the new entry below an unrelated 4-line comment block that would then read as its own). A single trailing comment line (rejected: would need ~250 chars, and the existing trailing-line convention is used only for one-clause reasons). Editing `IdempotencyRecordBun`'s existing comment (rejected: out of scope, and its TKT-176 wording is still accurate).                                                                                             |
| 2026-09-27 | **Guard test appended to the existing `bootstrap_registry_bun_test.go`, not a new file**                               | The guard is one DB-free function needing only `testing`; a second file for the same model would duplicate the filename stem (`bootstrap_registry_*_test.go`) for no added surface. It also matches how the other two existing registration guards are housed — `TestPublicModelsIncludesMembership` in `membership_test.go`, `TestPendingAdminInviteRegistered` in `pending_admin_invite_test.go` — i.e. the guard lives with the model's own test. `typeNameOf` was reused from `helpers_test.go:7` rather than redefined, so all four guards share one type-name implementation. Body and failure string are copied verbatim from `idempotency_bun_test.go` so the twins read identically.                                                                                                                                                                                    | New file `bootstrap_registry_public_models_test.go` mirroring `idempotency_bun_test.go` exactly (rejected: the `96e288c` precedent created a _new_ file only because no test file for that model existed; here one does, so a new file would be gratuitous). Adding a `case` to the existing `TestBootstrapRecordBunJTIUniquenessSingleSource` (rejected: that test calls `db.RegisterModel((*BootstrapRecordBun)(nil))` locally — asserting membership there would need the assertion before the local registration and would blur a shape test into a registration guard). |

## Acceptance criteria

- [x] `(*BootstrapRecordBun)(nil)` is present in `PublicModels()`.
- [x] A guard test `TestPublicModelsIncludesBootstrapRecord` exists, asserts membership, and is
      proven to **fail** when the registration is removed (a guard that cannot fail is not a guard).
- [x] `000008_bootstrap_registry.up.sql` sha256 is still
      `4937ca47fe17cbed046b4ec70564229dc4134c91cf46343650bcb6975b86f36c`
- [x] `000008_bootstrap_registry.down.sql` sha256 is still
      `60dc4b9fef9d1574d762d36e8cbb9ee2e595d051b411234ba98775b93bfac239`
- [x] `bootstrap_registry_bun.go` sha256 is still
      `7750d9b27bed30f288801184f761ddb178644209c9033c01f31ef77f11f5323f`
- [x] `go vet ./...` clean.
- [x] Full `go test ./...` green; `internal/` coverage ≥ 60% — **scoped PASS** (see Verification note).
- [x] Model ≡ SQL parity re-verified: 8 columns across `000008` + `000009` ≡ the model struct.

## Verification

- Baseline hashes captured pre-change (above ACs). `git check-ignore` confirms 000008 is not ignored,
  i.e. untracked rather than filtered.
- `git log --all -S'BootstrapRecordBun' -- models/public.go` → empty, proving never-registered rather
  than removed.
- Column parity traced: 000008 (6) + 000009 (2) = 8 = model.
- Commands run by the QA agents and their output recorded below on completion.

### QA gate results (2026-09-27)

| Gate                              | Agent           | Result                                                                                             |
| --------------------------------- | --------------- | -------------------------------------------------------------------------------------------------- |
| `go build ./...`                  | backend-testing | exit 0                                                                                             |
| `go test ./... -count=1`          | backend-testing | exit 0 — green 3/3 runs (2 in-repo, 1 isolated baseline)                                           |
| `go vet ./...`                    | backend-qa      | exit 0, zero diagnostics; confirmed not a silent no-op (27 packages; targeted `models` vet also 0) |
| `gofmt -l` on the 2 touched files | backend-qa      | 0 unformatted                                                                                      |
| Hash-pinned files                 | backend-qa      | all three byte-identical, pre- and post-commit                                                     |
| Commit scope                      | backend-qa      | 5 paths staged exactly; verified before commit                                                     |

**Coverage — scoped verdict, with the reasoning recorded rather than hidden:**

- Total **61.5%**, unchanged by this change (**0.0pp delta**). Measured via an isolated `/tmp` copy
  restored to HEAD rather than `git stash`, because the working tree carries 6 modified + ~20 untracked
  Go files from other slices; a tracked-only stash would have reverted the former while leaving the
  latter and almost certainly broken the build. The only differing profile line is the
  `PublicModels()` block shifting 97–113 → 97–124, same single covered statement.
- `internal/models` (this ticket's package) **81.5% — PASS.**
- Repo-wide, `internal/audit` (48.3%) and `internal/audit/relay` (16.2%) are below the 60% house gate,
  and the 4 generated `internal/grpc/pb/**` packages report 0.0% (a measurement artifact — no
  `-coverpkg`, and no test files exist for generated code). **All six are identical at baseline with
  this change fully reverted**, so they are pre-existing debt and not a TKT-190 regression. They need
  their own ticket; a strict per-package reading of the house rule would block on `main` with this
  change absent.

**Two pre-existing flakes found while stress-testing, proven not ours:**
`TestExchangeAssertionEchoDeniesGeneric/tampered` (`internal/server`) and
`TestWireProvisioningSettleErrorHook` (`internal/journey`). Both surface only under `-count>1`, never
under the mandated `-count=1`, and both failed at a comparable-or-higher rate with the fix reverted.

**Root-cause-relevant coverage gap (found by QA, not fixed here):**
`server.go:999 runDevAutoMigrate` — the _only_ consumer of `PublicModels()` — sits at **0.0%**
coverage. That is precisely why this defect survived 12 days, and it means the new guard test is
currently the only thing protecting this wiring.

**Commit:** `554255b` — `fix(models): register bootstrap model and commit its migration`.
5 files, 252 insertions, nothing else swept in. The working tree carried 33 unrelated modified tracked
files, 1 deleted tracked file, and 96 untracked entries at commit time (other slices' work); all were
confirmed still present and unstaged afterwards. Not pushed.

### Guard proven-fail evidence (database-modeling, 2026-09-27)

Method: the `(*BootstrapRecordBun)(nil)` entry was temporarily commented out in `public.go`, the single
guard test run, then the file restored from a pre-change copy (restored `public.go` sha256
`96f43ddac86f4212869ba77bf396cebca9d11074ecb64b8bd979d7aa9ea15897`, byte-identical to the
pre-disable state).

Registration **removed** — test FAILS:

```
=== RUN   TestPublicModelsIncludesBootstrapRecord
    bootstrap_registry_bun_test.go:140: PublicModels() missing "BootstrapRecordBun" — AutoMigrate would skip the table
--- FAIL: TestPublicModelsIncludesBootstrapRecord (0.00s)
FAIL
FAIL	github.com/csprng/core/internal/models	0.005s
FAIL
```

Registration **restored** — test PASSES:

```
=== RUN   TestPublicModelsIncludesBootstrapRecord
--- PASS: TestPublicModelsIncludesBootstrapRecord (0.00s)
PASS
ok  	github.com/csprng/core/internal/models	0.004s
```

Also observed during the disabled run, and the reason the guard had to be added rather than trusting
existing coverage: `TestPublicModelsRegisterWithBun` (`models_test.go:157`) **still PASSED** with the
registration removed. It enumerates `PublicModels()` to build its own subtests
(`models_test.go:168-170`), so a removed entry simply stops being tested — it is a
well-formedness test, not a registration test, and is structurally incapable of failing here. Same for
`TestBootstrapRecordBunJTIUniquenessSingleSource`, which registers the model locally
(`bootstrap_registry_bun_test.go:62`). Both passed in the disabled run. The new guard is the only
test in the package that fails when the entry is missing.

Build + package suite after restore: `go build ./...` clean;
`go test ./internal/models/...` → `ok  github.com/csprng/core/internal/models  2.463s`.
`gofmt -l internal/models/` lists neither `public.go` nor `bootstrap_registry_bun_test.go`
(pre-existing unformatted files in the package, including the hash-protected
`bootstrap_registry_bun.go`, were deliberately left untouched).

## Risks / open questions

1. **`000014_pii_column_cleanup.{up,down}.sql` is untracked by the same mechanism** and is _not_ fixed
   by this ticket. It is PII-relevant: its header references
   `bootstrap_sessions.sub` as a plaintext column (`:81`), and TKT-128's whole scope is PII-at-rest. Any
   live DB is therefore still holding plaintext `bootstrap_sessions.sub`. **Separate ticket required —
   recommend high priority, and flag to `security`.**
2. **The live DB state is unverified.** It is unknown whether `000008` was ever applied there (i.e. the
   table existed and was later dropped by `000008_bootstrap_registry.down.sql:3`) or whether it was
   never created there. Both are consistent with the evidence. A read-only check against the live DB
   (`SELECT to_regclass('public.bootstrap_sessions')` and the `schema_migrations` ledger) would
   distinguish them and is **not** part of this ticket.
3. **Replica count on live is unverified.** This decides whether the revocation/replay degradation is
   "per-process" or "completely absent". Relevant to the severity of the incident, not to this fix.
4. **The fail-open doctrine itself is a separate question.** `lookup` is fail-open _by design_ and the
   comment says so. That design is only safe when the table reliably exists. Once it does, the doctrine
   stands — but the invisibility property should be raised with `security` separately, because a
   deny-path that fails silently is a class of defect beyond this table.
5. **Naming trap worth fixing in a later cleanup:** `public.bootstrap_sessions` collides conceptually
   with `tenant.sessions` (a _tutoring_ session: `booking_id`, `provider_id`, `lobby|live|ended`).
   Reading the name as journey state is likely part of why this was deprioritized for 12 days.
   A rename is a migration and is **not** in scope here.
   | 2026-09-27 | **Scope the 60% coverage gate to this ticket's package; record the repo-wide shortfall as pre-existing debt rather than blocking** | The house gate reads "minimum 60% for `internal/` packages", which strictly would block on `internal/audit` (48.3%) and `internal/audit/relay` (16.2%) plus four generated pb packages at 0.0%. QA proved all six are **byte-identical at baseline with this change fully reverted** and that TKT-190's coverage delta is exactly **0.0pp** — the change adds one element to a slice literal (no new statements) plus a test reading an already-exercised list. Blocking here would mean the gate is decided by debt that predates the ticket and that the ticket cannot fix, and it would train the gate to be waived routinely. Recording the numbers instead keeps them visible and gives the debt an owner. | Blocking the ticket on pre-existing debt (rejected: the change introduces no coverage regression, and the shortfall needs its own ticket, not a waiver here). Waiving the gate silently (rejected: the numbers are published in Verification so the debt is attributable). Adding tests for `internal/audit*` inside this ticket (rejected: out of scope, and it would muddy the revert path of a restoration commit). |
   | 2026-09-27 | **Commit path-scoped by explicit path list, after a dirty-tree warning from QA** | The working tree held 33 unrelated modified tracked files, 1 **deleted** tracked file, and 96 untracked entries from other slices (gateway auth, Rust signal/parser, Next.js web, availability RLS). `git add -A` would have swept all of it into the commit, breaching atomicity and destroying the `96e288c`-style revert path this ticket depends on. The five required paths were staged explicitly and `git diff --cached --name-only` was verified to list exactly five before committing; all other work confirmed still unstaged afterwards. | `git add -A` / `git commit -a` (rejected: would sweep 34 unrelated paths including a deletion). Splitting the migration into a second commit (rejected: `migration-policy.md` §1 stage 5 requires model code + migration in the **same atomic commit**). Committing the ticket doc separately (rejected: the ticket is the change's own record and `Refs: TKT-190` should resolve). Leaving the commit to the Supervisor (rejected: `AGENTS.md` assigns commit ownership to the agent that made the change, gated on QA being green). |
