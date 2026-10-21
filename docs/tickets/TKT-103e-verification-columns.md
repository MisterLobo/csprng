<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-103e — Verification columns on `public.memberships` (the schema half TKT-103a held)

- **Type:** feature
- **Priority:** P3
- **Tags:** database, backend
- **Status:** draft
- **Responsible agent:** database-lead
- **Agents (lifecycle):** supervisor (author/cutter); database-lead (implementer, pending); database-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`
- **Parent:** [TKT-103 Vertical-keyed entry policy + provider approval workflow](TKT-103-vertical-policy-approval.md) (`open`) — this is `TKT-103e`, a lettered child of that parent, cut from the schema half that TKT-103a explicitly held for a follow-on.
- **Depends on:** nothing. The Go-first chain is self-contained: Bun model → registration → render-and-transcribe → reviewed SQL → parity gate.
- **Blocks:** [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) writes through these columns; [TKT-103b](TKT-103b-console-inbox.md) reads them.

## Goal

Land the five nullable verification columns on `public.memberships` — `verification_status`, `verified_at`, `verification_expires_at`, `verified_by`, `rejection_reason` — through the repo's Go-first migration chain, with a model that matches the SQL exactly and a hermetic gate that proves it, so the tenant-scoped verification state has somewhere to live. Today it has nowhere: `policy.VerificationState` mirrors a column set that does not exist.

## Background / context

- **The shape is already ruled and must not be re-decided.** [TKT-103a's 2026-10-13 decision row](TKT-103a-policy-core.md) fixes the persistence shape: five NULLABLE columns on `public.memberships`, current-state only, no separate table — because the membership PK `(user_id, tenant_id, role)` is already the tenant-scoped key and the row already sits under the `tenant_isolation_memberships` predicate, so the columns inherit tenant isolation with zero new policy. The same row fixes the migration consequence: *"Additive nullable columns on an already-registered PublicModels member, so the chain must produce one ALTER TABLE ADD COLUMN up plus down pair, committed atomically with the Bun model change, backward compatible with no backfill lock."*
- **Nothing has landed.** Measured 2026-10-22: `apps/core/internal/models/membership.go:119-129` declares `Membership{UserID, TenantID, Role, GrantedAt, GrantedBy, RevokedAt, RevokedBy}` and nothing else; `grep -rn "verification" apps/core/internal/models/ apps/core/migrations/` → **0 hits**. The latest migration is `000038_provider_embeddings_dimension`; the next free number is `000039`.
- **The blocker recorded against this work was FALSE, and is being corrected rather than repeated.** [TKT-103a's 2026-10-13 "Schema half HELD" row](TKT-103a-policy-core.md) held the schema half on two premises: *"no diff generator exists in the tree (cmd/migrate offers only up down fresh status one up-to) and the pgtest venue at 15432 is unscheduled (port closed), so there is nothing to diff against."* Measured 2026-10-22:
  - the **venue is up** — `pg_isready -h localhost -p 15432` → `localhost:15432 - accepting connections`, and `psql -h localhost -p 15432 -U csprngtest_app -d csprngtest` connects (`server_encoding SQL_ASCII`); the database is pristine (no `schema_migrations`, no user tables);
  - the **encoding gate is gone** — `9ff22419 fix(migrate): open pgx so cmd/migrate runs on SQL_ASCII venues` (2026-10-06) replaced Bun's pgdriver with pgx; `apps/core/cmd/migrate/migrate.go:20-60` records the measured reason (pgdriver refuses `client_encoding != UTF8` at `pgdriver@v1.2.18/proto.go:1140-1166`; pgx does not, and `migrate up` now runs on these clusters). **`AGENTS.md`'s "cmd/migrate cannot apply the chain on this cluster" is stale**;
  - the **absence of a `diff` subcommand was never the blocker** — `apps/core/cmd/migrate/main.go:44-75` still registers only `up`, `down`, `fresh`, `status`, `one`, `up-to`, but the ADJUDICATED chain (TKT-149's close-out, 2026-09-23) is *"Bun models → `TenantModels()` → disclosed render-and-transcribe from single-sourced Go → reviewed `.up.sql` / `.down.sql`"*, and every migration `000020`–`000038` was produced that way. `docs/architecture/migration-policy.md` §1 stage 4 still naming `migrate diff` is TKT-149's **disclosed open follow-up** (the policy names a subcommand the binary lacks) — a wording artifact, not an engineering blocker. This ticket therefore uses the render-and-transcribe chain and says so, rather than prescribing a subcommand that does not exist.
- **The column-parity gate that exists does not cover this table.** `TestTenantModelsParityWithTenantTemplate` (`apps/core/internal/provision/tenant_tables_test.go:193`) walks `models.TenantModels()`. `Membership` is a **PUBLIC** model — registered in `PublicModels()` (`apps/core/internal/models/public.go:100`), not in `TenantModels()` — so adding columns to `public.memberships` is **not** covered by that gate. The hermetic `ddlparity` helper (`apps/core/internal/testutil/ddlparity/catalog.go:41,244,286`) can compare any Bun model against parsed SQL, and `apps/core/internal/models/availability_test.go` is the in-tree precedent for using it on a specific table. This ticket must add that coverage for `public.memberships` rather than assume it.
- **The parity gate is hermetic** — `tenant_tables_test.go:194-200` opens a deliberately unreachable DSN (`postgres://invalid:invalid@127.0.0.1:1/invalid`) so no network I/O occurs and the comparison is made against the migration FILES. This ticket's gate can be hermetic too: **no live database is required**.

## Scope

- In scope:
  - The Bun model change: five nullable columns on `Membership`.
  - The migration pair: `000039_membership_verification_columns.up.sql` + `.down.sql`, with a WHY comment on each, produced by render-and-transcribe from the single-sourced Go.
  - A hermetic model≡SQL parity gate covering `public.memberships` (the existing tenant-model parity gate does not cover a public table).
  - The registration assertion that `Membership` stays in `PublicModels()` (no new model, so no new registration).
  - The RLS non-interference assertion: the migration adds no policy and no grant — the columns inherit `tenant_isolation_memberships`.
  - The stale-blocker correction, recorded in this ticket's Decision log (the HELD premise was false).
- Out of scope / non-goals:
  - **Any policy or engine change** — [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) owns the release decision and the audit; this ticket only makes the state storable.
  - **Any write path or reader** — no writer ships here beyond the model; the writers are TKT-103d's and TKT-103b's.
  - **The `public.memberships` composite-PK or tenant-isolation changes** — untouched. The PK stays `(user_id, tenant_id, role)`; the new columns are current-state only, exactly as TKT-103a ruled.
  - **The tenancy's DECLARED VERTICAL** — it does NOT live on `public.memberships` and adds no column here. It lives on `public.tenants.industry`, whose DOMAIN changes from free text to the closed catalogue key under [TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md) (the catalogue, the CHECK constraint and the tenancy-bound engine land there). This ticket's five-column set is unchanged by that work: the requirement set is the tenancy's configuration, and the verification state is the per-(provider, tenancy) row ([ADR-038](../adr/ADR-038-vertical-policy-subject.md) D2).
  - **A `verification_records` table, a `verified` boolean, or a provider-level flag** — all three were ruled out in TKT-103a's 2026-10-13 row and are not re-opened here.
  - **A `migrate diff` subcommand** — TKT-149's open follow-up; this ticket does not add tooling.
  - **Applying the chain to a live cluster as a gate** — see Prerequisites. The gate is hermetic; a live apply is an optional extra under the venue lane's own wiring.
  - **`docs/architecture/schema-erd.md`** — the migration-policy requires an ERD refresh in the same commit for schema changes; this ticket owns that refresh for these five columns.

### Boundary rule for every interface this ticket consumes

| Interface | This ticket's half | The owning ticket's half |
| --------- | ------------------ | -------------------------- |
| `models.Membership` (`apps/core/internal/models/membership.go:119`) | adds the five nullable columns | TKT-052 owns the table's existing columns and the composite PK; nothing here changes them |
| `models.PublicModels()` (`apps/core/internal/models/public.go:100`) | asserts `Membership` stays registered | TKT-052 owns the public placement decision |
| The `ddlparity` helper (`apps/core/internal/testutil/ddlparity/`) | consumes it as-is | TKT-149 owns the helper; this ticket adds a caller, never a helper change |
| `policy.VerificationState` (`apps/core/internal/policy/verification.go:36-42`) | the columns mirror it field-for-field | TKT-103a owns the Go-side state type; this ticket transcribes it, never re-designs it |
| The tenant-isolation RLS predicate on `memberships` | inherits it; adds no policy | TKT-052 / migration `000011` own the predicate |

## Implementation details

The details this ticket COMMITS TO.

### 1. The Bun model change

`apps/core/internal/models/membership.go`, on the existing `Membership` struct (`:119-129`), gains five fields, appended after `RevokedBy`:

```go
// Verification state (TKT-103e; the shape ruled by TKT-103a 2026-10-13).
// Current-state only: the transition history rides the audit trail, not a
// second table. All five are NULLABLE — a membership that predates
// verification, or whose vertical never required it, carries no value.
// The vocabulary lives in apps/core/internal/policy/verification.go; the
// field is a plain string so the models package does not depend on policy.
VerificationStatus      *string    `bun:"verification_status,nullzero"`
VerifiedAt              *time.Time `bun:"verified_at,nullzero"`
VerificationExpiresAt   *time.Time `bun:"verification_expires_at,nullzero"`
VerifiedBy              *uuid.UUID `bun:"verified_by,nullzero"`
RejectionReason         *string    `bun:"rejection_reason,nullzero"`
```

- `VerificationStatus` is a `*string` (not `string`), so "no verification state" and "an empty state" are distinguishable at the storage layer — a `NULL` column means the provider has never been through the gate, which is different from a state that says so.
- The column names are exactly the five named in TKT-103a's ruling: `verification_status`, `verified_at`, `verification_expires_at`, `verified_by`, `rejection_reason`. The Go field `VerificationExpiresAt` maps to the column `verification_expires_at` (the column keeps the `verification_` prefix; the Go field follows the same word order as the other two `verification_*` columns).
- The vocabulary is `policy.VerificationStatus` (`registered`, `evidence_submitted`, `pending_review`, `verified`, `rejected` — `apps/core/internal/policy/verification.go:17-33`). The model does not import `policy`; the conversion belongs to the writing layer.

### 2. The migration pair

- `apps/core/migrations/000039_membership_verification_columns.up.sql` — one `ALTER TABLE public.memberships` with five `ADD COLUMN` statements, every column nullable, **no default**, no backfill, no index in this slice.
- `apps/core/migrations/000039_membership_verification_columns.down.sql` — the matching `DROP COLUMN` statements in reverse order.
- Both files carry a **WHY comment** (the migration-policy's standing requirement) naming: the columns mirror `policy.VerificationState`; they are current-state only; the transition history rides the audit trail; they inherit the `tenant_isolation_memberships` predicate because the membership row is already tenant-scoped by its PK; and they are nullable so the migration is backward compatible with no backfill lock.
- The files are produced by **render-and-transcribe from the single-sourced Go** (TKT-149's adjudicated chain): the Go struct above is the source of truth for the column set, the SQL is the transcribed rendering, and the parity gate in §3 proves the two agree. The file is NOT hand-invented — it is the rendering of the model, and the gate is what makes that checkable.
- The migration adds **no** `POLICY`, `GRANT` or `REVOKE` statement: the columns inherit the predicate that already governs the table.
- **The column names must be exactly the identifiers the read-path predicate reads.** The shipped predicate clause reads `verification_state = 'verified'` (`apps/core/internal/policy/predicate.go:14`) while the ruled column set is `verification_status` (`TKT-103a` 2026-10-13) — a contract that names a column the schema will never have. This ticket lands `verification_status`; **the correction of the predicate string itself belongs to [TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md)**, and the two are paired by the parity bars in AC2 so they cannot drift apart again.

### 3. The parity gate (new — the existing one does not cover a public table)

A new hermetic test in `apps/core/internal/models/` (file placement: alongside `membership_test.go`, in the `models` package so it can read `Membership` and `PublicModels()` directly), using the `ddlparity` helper in the shape of `apps/core/internal/models/availability_test.go`:
- build the model catalog from the Bun model via `ddlparity.FromBun(db, (*Membership)(nil))` against an unreachable DSN (`postgres://invalid:invalid@127.0.0.1:1/invalid?sslmode=disable`) — **no network I/O**;
- build the SQL catalog from the parsed migration files via `ddlparity.Apply` (the same statement-parsing path `apps/core/internal/provision/tenant_tables_test.go` uses);
- assert `ddlparity.Compare(modelCatalog, sqlCatalog)` reports **no difference** for `public.memberships`.

The test is hermetic and needs **no database**.

## Prerequisites

- **No live infrastructure is required.** Every bar below is a hermetic Go test or a scoped `go vet`; the parity gate parses the migration FILES. This ticket deliberately does not require a venue, so it cannot be blocked by one.
- **Optional extra (NOT gating):** applying `000039` on a live Postgres. The pgtest venue at 15432 is reachable and `cmd/migrate` now runs on `SQL_ASCII` venues since `9ff22419` (2026-10-06), but `apps/core/cmd/migrate/migrate_venue_test.go:11-48` states the migrate venue must be a scratch venue named by `CSPRNG_MIGRATE_TEST_DATABASE_URL` and **never** the `csprngtest` venue, whose owner is the RLS suite. If a live apply is wanted, provision a scratch venue (`apps/core/scripts/provision-rls-venue.sh`) and record the DSN in the Verification block — or skip it and say so.

## Plan

1. **database-lead:** add the five nullable columns to the Bun `Membership` model, with the WHY comments in §1.
2. **database-lead:** render-and-transcribe the migration pair `000039_membership_verification_columns.{up,down}.sql` from that model, with the WHY comments in §2.
3. **database-lead:** add the hermetic parity gate for `public.memberships` (§3) and the registration assertion that `Membership` stays in `PublicModels()`.
4. **database-lead:** refresh `docs/architecture/schema-erd.md` for the five columns, in the same commit as the model + SQL (the migration-policy requires the ERD refresh in the same commit).
5. **database-qa / backend-testing:** run the scoped gates below; record the results in `## Audit`.
6. **devops-qa:** the doc-integrity gate — the FINAL gate, read-only.
7. **Lead close-out (owner: team lead):** verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-22 | Cut as a separate child (`TKT-103e`) rather than reopening [TKT-103a](TKT-103a-policy-core.md), whose schema half it discharges | TKT-103a is `done` with its schema half explicitly HELD for a follow-on; it owns the policy core, not the schema. Reopening a closed ticket's close bar for a database-lane change is the churn the decomposition rule exists to prevent, and the schema half is a different lane (database) from the policy lane (backend-auth). A separate child gives the schema its own close bar and its own parity gate. | Reopen TKT-103a and un-hold the schema (rejected: it reopens a `done` ticket's bar and mixes two lanes under one bar); fold the schema into TKT-103d (rejected: TKT-103d is the policy/entry slice — one ticket, one lane, one close bar) |
| 2026-10-22 | The blocker recorded against this work is CORRECTED as false, and the render-and-transcribe chain is used | TKT-103a's HELD row rested on "no diff generator … and the pgtest venue at 15432 is unscheduled (port closed), so there is nothing to diff against". Measured 2026-10-22: the venue accepts connections, and the encoding gate was removed by `9ff22419` (2026-10-06) when pgx replaced pgdriver — so `migrate up` runs on these clusters. The absence of a `diff` subcommand (`apps/core/cmd/migrate/main.go:44-75`) is real but was never the blocker: TKT-149's adjudicated chain — Bun model → registration → render-and-transcribe from single-sourced Go → reviewed SQL — is how every migration `000020`–`000038` was produced. The ticket therefore prescribes the chain that exists. | Prescribing `migrate diff` as the pass bar (rejected: it names a subcommand the binary does not have, so the AC would be unfalsifiable by construction — the exact defect TKT-208b's 2026-10-11 correction row fixed); hand-writing the ALTER without the model (rejected: model≠SQL drift by construction, which the migration-policy forbids); waiting on TKT-149 to build the subcommand (rejected: the adjudicated chain needs no subcommand, and blocking here re-creates the false blocker) |
| 2026-10-22 | A NEW hermetic parity gate for `public.memberships` is added rather than relying on `TestTenantModelsParityWithTenantTemplate` | That gate walks `models.TenantModels()` (`apps/core/internal/provision/tenant_tables_test.go:203-211`). `Membership` is registered in `PublicModels()` (`apps/core/internal/models/public.go:100`), so the tenant-model gate cannot see it and a column change to `public.memberships` would land with **no** model≡SQL check — the drift the migration-policy calls a bug. The `ddlparity` helper is generic and hermetic, and `apps/core/internal/models/availability_test.go` is the precedent for using it against one table. | Extend the tenant-model parity gate to walk `PublicModels()` (rejected: that gate compares TENANT models against the TENANT TEMPLATE — a public table has no template counterpart, so folding it in changes what the gate means); rely on `TestMembershipRegistered`-style registration tests (rejected: registration is not column parity); add a live-DB column comparison (rejected: the chain is hermetic by design and a live gate would make this ticket venue-dependent — the dependency it just escaped) |
| 2026-10-22 | `verification_status` is a nullable `*string`, and the model does not import `policy` | A NULL column means "never went through the gate", which is materially different from a state that says so — the same distinction `policy.VerificationStatus` (`registered` … `rejected`) makes. Keeping the model field a plain `*string` avoids a `models` → `policy` dependency for a vocabulary that the writing layer already owns; the conversion belongs where the state is written, not where the row is shaped. | A non-nullable `string` with a zero-value default (rejected: it cannot distinguish "never verified" from "verified as empty", and it forces a backfill — the migration-policy forbids the backfill lock here); a `policy.VerificationStatus` typed field (rejected: adds a package dependency for one column's vocabulary, and the models package is the lowest layer in the tree) |
| 2026-10-22 | The migration adds no RLS policy and no grant | The membership row is already tenant-scoped by its composite PK and already governed by `tenant_isolation_memberships` (TKT-103a's 2026-10-13 ruling), so the columns inherit the predicate by construction. A new policy would be a second rule to keep in sync — and TKT-103a explicitly chose "columns inherit that predicate with zero new policy". | Adding a policy for the new columns (rejected: redundant policy on a table whose rows are already tenant-isolated, and a new rule that can drift); a column-level grant (rejected: grants are table-level here, and the existing privilege model already covers the table) |
| 2026-10-22 | No index is added in this slice | The five columns are read on the booking/discovery gate path, which today reads a single membership row by its tenant-scoped PK (`policy.PredicateClause` is a single-row read — `apps/core/internal/policy/predicate.go:5-13`). An index on `verification_status` would not be used by that access path, and adding one pre-empts a query plan that has not been measured against real data. | Add an index on `verification_status` (rejected: no access path in this slice reads it by that column; an unmeasured index is speculative); add a composite index on `(tenant_id, verification_status)` (rejected: same — the PK already scopes the read) |

## Acceptance criteria

- [ ] **AC1 — the model carries the five columns.** Pass bar: `cd apps/core && go test ./internal/models/ -run 'TestMembership' -count=1` → exit 0; *(new)* `TestMembershipVerificationColumnsExist` asserts the Bun model exposes `verification_status`, `verified_at`, `verification_expires_at`, `verified_by` and `rejection_reason`, each NULLABLE (no `notnull` tag).
- [ ] **AC2 — model ≡ SQL, hermetically.** Pass bar: `cd apps/core && go test ./internal/models/ -run 'TestMembershipVerificationColumnsMatchSQL' -count=1` → exit 0; the test builds the Bun catalog for `public.memberships` via `ddlparity.FromBun` against the unreachable DSN, builds the SQL catalog from the parsed migration files via `ddlparity.Apply`, and asserts `ddlparity.Compare` reports **zero** differences for the table. The test opens NO database connection.
- [ ] **AC3 — the column names match the predicate contract.** Pass bar: `grep -ci "verification_state" apps/core/migrations/000039_membership_verification_columns.up.sql` → exit 0, output **0** (the migration names the columns the schema lands, not the stale predicate string). Pass bar: `grep -c "verification_status" apps/core/migrations/000039_membership_verification_columns.up.sql` → exit 0, output ≥ 1. The predicate's own correction is TKT-103g's; these bars pin the schema side of that pair.
- [ ] **AC4 — the migration pair exists with a WHY on each.** Pass bar: `test -f apps/core/migrations/000039_membership_verification_columns.up.sql && test -f apps/core/migrations/000039_membership_verification_columns.down.sql && echo PAIR_EXISTS` → exit 0, output `PAIR_EXISTS`. Pass bar: `grep -c "WHY" apps/core/migrations/000039_membership_verification_columns.up.sql` → exit 0, output ≥ 1; the same on the `.down.sql`.
- [ ] **AC5 — the columns are nullable and additive, with no default and no backfill.** Pass bar: `grep -cE "ADD COLUMN" apps/core/migrations/000039_membership_verification_columns.up.sql` → exit 0, output exactly 5; `grep -ciE "DEFAULT|UPDATE |INSERT INTO" apps/core/migrations/000039_membership_verification_columns.up.sql` → exit 0, output 0; `grep -ciE "NOT NULL" apps/core/migrations/000039_membership_verification_columns.up.sql` → exit 0, output 0.
- [ ] **AC6 — no new policy, no new grant, no new index.** Pass bar: `grep -ciE "CREATE POLICY|GRANT |REVOKE |CREATE INDEX" apps/core/migrations/000039_membership_verification_columns.up.sql` → exit 0, output 0.
- [ ] **AC7 — the model stays registered in `PublicModels()`.** Pass bar: `cd apps/core && go test ./internal/models/ -run 'TestMembership.*PublicModels|TestMembershipRegistered' -count=1` → exit 0; *(new)* `TestMembershipStillInPublicModels` asserts `Membership` is in `PublicModels()` and that no new model type was added to either model registry.
- [ ] **AC8 — the ERD is refreshed in the same commit.** Pass bar: `grep -ci "verification_status" docs/architecture/schema-erd.md` → exit 0, output ≥ 1.
- [ ] **AC9 — scoped static + test gates, and the doc-integrity gate.** Pass bar: `cd apps/core && go vet ./internal/models/ ./internal/provision/` → exit 0, no diagnostics. Pass bar: `cd apps/core && go test ./internal/models/ -count=1 -coverprofile=coverage.out; go tool cover -func=coverage.out` → ≥60% statement coverage on the touched `internal/` package, and no `--- FAIL` line outside the foreign live-DB integration set named in [TKT-050's AC8](TKT-050-provider-journey-impl.md). Pass bar: `node scripts/gate-doc-integrity.mjs` → exit 0 for this ticket's own findings.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```bash
cd apps/core && go vet ./internal/models/ ./internal/provision/
cd apps/core && go test ./internal/models/ -run 'TestMembership' -count=1
cd apps/core && go test ./internal/models/ -count=1 -coverprofile=coverage.out
cd apps/core && go tool cover -func=coverage.out
test -f apps/core/migrations/000039_membership_verification_columns.up.sql && test -f apps/core/migrations/000039_membership_verification_columns.down.sql && echo PAIR_EXISTS
grep -c "WHY" apps/core/migrations/000039_membership_verification_columns.up.sql
grep -ciE "CREATE POLICY|GRANT |REVOKE |CREATE INDEX" apps/core/migrations/000039_membership_verification_columns.up.sql
grep -ci "verification_status" docs/architecture/schema-erd.md
node scripts/gate-doc-integrity.mjs
```

## Files touched (TKT-103e)

| File | Change | Commit |
| ---- | ------ | ------ |
| (filled at close, with the 40-char SHAs) | | |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (QA rows in gate order: test → static → doc integrity → close) | | | |

## Risks / open questions

- **The stale-blocker doc debt this ticket exposes** (recorded here; the corrections belong to the lanes that own those files, not to this ticket): `apps/core/internal/policy/doc.go:12-15` still says the verification columns wait on "no diff tooling exists in the tree and the pgtest venue at 15432 is unscheduled"; `AGENTS.md`'s "Test database venues" section still says `cmd/migrate` cannot apply the chain on these clusters (pre-10-06 driver); `docs/architecture/migration-policy.md` §1 stage 4 still prescribes `migrate diff`, a subcommand the binary does not have (TKT-149's disclosed open follow-up). Session logs are append-only, so those corrections go in new sections.
- **The parity gate for public tables does not exist yet — this ticket creates it.** Until AC2 lands, `public.memberships` has no model≡SQL check of any kind. This ticket's gate is the first one for a public table; it is deliberately scoped to `Membership` rather than generalised to every public model, and the generalisation is a follow-up if the public schema grows.
- **The migration number is a race, and one competitor is named.** `000039` is the next free number at the time of cutting (the chain ends at `000038_provider_embeddings_dimension`). [TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md) lands a `public.tenants` migration (the controlled `tenants.industry`) and takes the next free number **after** `000039`; if another lane lands a migration first, the implementer takes the next free number and records the substitution here — the number is not load-bearing, the parity gate is.
- **The chain's application to a live cluster is not gated here** (see Prerequisites). The hermetic gate proves the FILES agree; it does not prove the chain applies cleanly on a live database. If a live apply is wanted, it belongs to the venue lane's own wiring (`CSPRNG_MIGRATE_TEST_DATABASE_URL`, a scratch venue, never the `csprngtest` venue) and its result goes in this ticket's Verification block.
- **The workspace is dirty with other lanes' work; stage only owned files** (path-scoped `git add`, never a swept index).
