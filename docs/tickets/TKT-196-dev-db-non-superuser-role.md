# Ticket: Dev PostgreSQL role — a non-superuser app role, declared and durable

- **Type:** feature
- **Tags:** database, devops, security
- **Status:** open
- **Responsible agent:** devops-deploy (DRI, acceptor)
- **Contributors:** database-lead (role-migration mechanics + verification venue); backend-dev (the unscoped-path pre-work); backend-testing (gate runs + mutation evidence)
- **Created:** 2026-09-27
- **Linked sessions:** `docs/sessions/2026-09-27.md` (surrounding TKT-192 / TKT-194 lane context — **not** the demotion research; see Background, "Evidence base")
- **Refs:** TKT-129 (`docs/tickets/TKT-129-rls-enforcement.md:127` — the open requirement this ticket discharges: _"Superuser bypass: PostgreSQL superusers bypass RLS — ensure Core doesn't use superuser role"_), TKT-194 (the venue dependency: this ticket is the venue whose qualified state TKT-194's Plan 1 / Plan 3 evidence was measured against, and whose activation makes TKT-194's RLS suite stop skipping), TKT-195 B4 (`docs/tickets/TKT-195-head-does-not-build.md:124` — the superuser guard must **refuse, not skip**), TKT-174 (owns the mark-on-success runner fix this ticket makes a PREREQUISITE; same DRI), TKT-085 (`:59` — the backup runbook deferral this ticket must discharge before touching anything), TKT-071 (tilt-down data survival — the PVCs that make the change non-destructive), TKT-086 (Core dev AutoMigrate — why dev is disqualified as close-grade evidence), TKT-090 (`EnsureTenantSchema` / tenant tables), TKT-192 (S3b sets A / B), TKT-193 (S3c part 2)
- **House pattern:** single DRI + Contributors, per TKT-192:6-7 and TKT-193:6-7. One acceptor; the three contributor surfaces are genuinely different work (DB mechanics, unscoped write paths, gate execution) and none of them arbitrates the venue.

## Goal

The dev PostgreSQL app role is a **declared, non-superuser, non-`BYPASSRLS` owner** of the
database it serves, so that on the dev venue PostgreSQL actually evaluates the RLS policies
instead of waving them through — turning TKT-129:127 from a note into a state. End state: the
live dev dataset is **untouched** (byte-identical `oid` / `relfilenode`, unchanged row counts)
across the change; every client — the app DSN, the ops DSNs, pgAdmin's `.pgpass`, the RLS
suite's own DSN and the ~19 sites that name the role — points at the app role; `CheckRLSVenue`
reports **qualified** on the dev venue and is **wired at startup** with a test, so an
unqualified venue fails loud instead of skipping; the RLS suite stops skipping on the isolation
path and a superuser venue **refuses** to run it; a **fresh chain build completes 27/27** with a
ledger that cannot lie (mark-on-success landed first); the role's shape is **reproducible from a
committed artifact** so an IaC re-apply cannot silently re-create a superuser; a **`pg_dump` of
the current dataset exists** and its path is recorded; and a **rollback procedure is written and
rehearsed** — so the change is a state with an owner, not a manual `ALTER` someone remembers.

## Background / context

### Evidence base

This Background is the transcription of **two research slices run for this ticket on
2026-09-27**, measured against the dev cluster, a throwaway cluster mirrored to dev's shape,
and the live repository. They are recorded here verbatim in substance; they are **not** yet in
a session log, so this section is their only written form until the slice owners log them.

**The two slices disagreed on the one-liner, and the tie broke on measurement.** One slice
read the IaC and concluded the dev role could simply be altered in place. The other read the
same IaC and concluded it could not. The disagreement was settled by running it: on a cluster
mirrored to dev's shape (`initdb -U csprng`, so OID 10),
`ALTER ROLE csprng NOSUPERUSER` → `ERROR: permission denied to alter role / DETAIL: The
bootstrap superuser must have the SUPERUSER attribute.` **Measurement won**, and the shape of
the work is the second slice's. Everything below is stated as measured, with its citation; no
item is softened and nothing is re-derived here.

**Citation caveat:** `apps/core/internal/db/rls.go` and
`apps/core/internal/db/rls_integration_test.go` carry **another lane's uncommitted TKT-195 B4
diff** (TKT-194:190 records this collision), so line numbers cited from those two files are
against the **working tree** as of 2026-09-27, not HEAD.

### The measured answer to the question this ticket exists to answer

**"Can the dev PostgreSQL role be made non-superuser without destroying the live dev data?"**
**Yes — the change is catalog-only and the data survives.** The strongest form of that answer
is not the reasoning, it is the measurement: `ALTER ROLE … NOSUPERUSER NOBYPASSRLS` and
`REASSIGN OWNED` both left `oid` / `relfilenode` **byte-identical with unchanged row counts** —
no rewrite, no `ACCESS EXCLUSIVE` lock, no `VACUUM FULL`.

### 1. The data is persistent, and there is 110 tenants' worth of it to lose

- `postgres-data` PVC **Bound since 2026-09-10** on the same PV UUID;
  `min(public.tenants.created_at)` = **2026-09-21** readable under a postmaster started
  **2026-09-27** — i.e. it survived a `tilt down` (TKT-071) and a host restart (TKT-085).
- PVCs are **deliberately outside Tilt's wipe set** (`Tiltfile:30-35`: _"WARNING (TKT-071):
  Tilt deletes everything it applies on `tilt down`. Never add a PVC to this Tilt-managed
  kustomize set … ALL PVCs live in `infrastructure/kustomize/data/`"_).
- Live volume at the time of research: **110 tenants, 55 users, 53 memberships, 53
  `opaque_records`, 163 invitations, 1 `b1_admin`, 13 tenant schemas, 186 tenant tables of which
  0 have RLS** (the tenant-table non-RLS posture is `ADR-004:26`, and stays out of scope).

### 2. The one-liner is REFUSED — the role is OID 10

`csprng` is created by `initdb --username="$POSTGRES_USER"` from
`infrastructure/kustomize/infra/percona/deployment.yaml:74-75`. There is **no `ALTER ROLE`, no
init SQL, no second role, and no `/docker-entrypoint-initdb.d` anywhere in the repo**. On a
mirrored cluster the demotion one-liner is refused: the guard is keyed on
**`BOOTSTRAP_SUPERUSERID` (OID 10)**, not on attributes. This is the single most important
fact in the ticket — it is why the plan is a **second role plus a per-database ownership move**,
and not an attribute flip.

### 3. `NOBYPASSRLS` alone is INERT — partial demotion buys nothing

`rolsuper = t` bypasses RLS **regardless** of `rolbypassrls`. Measured: a superuser owner with
`bypassrls = false` **still saw rows through a `USING(false)` policy**; `NOSUPERUSER` +
no-bypass + owner + FORCE → **0**. So a "cheap" `NOBYPASSRLS`-only change produces a role that
still bypasses RLS, and a ticket that reads as done.

### 4. RECOVERY LANDMINE — a zero-superuser cluster is unrecoverable at SQL level

`csprng` is the **only** superuser in the cluster and **no `postgres` role exists**; it also
owns `template0` / `template1` and **all 8 databases**. Demoting it leaves zero superusers and
SQL-level recovery impossible: `ALTER ROLE`, `CREATE ROLE` and `SET SESSION AUTHORIZATION` are
all denied. The only recovery path measured to work is **`postgres --single` with the server
stopped**, which requires shell access inside the Percona pod. A catalog-DML bypass exists
(PG ≥ 12 permits DML on `pg_authid`) and is **explicitly NOT recommended**.

### 5. The two working shapes, and their traps

- **(A) second role + `REASSIGN OWNED` per database.** `ALTER TABLE … OWNER TO` needs only SET
  ROLE membership + `CREATE` on the schema — **not** superuser.
- **(B) for fresh / CI databases**, a **time-boxed `BYPASSRLS` window** around `migrate up`
  (proven: 27/27 migrations, ownership lands on the app role, then `ALTER ROLE … NOBYPASSRLS`).
  This ticket takes **(A)** for the live dev venue.

Traps in (A), all measured:

- `REASSIGN OWNED` is **cluster-scoped for DATABASES** — one call moved 4 DBs, and it **will
  move `template0` / `template1`**. A new database created from a moved template is owned by the
  moved owner, so this is the precondition to guard, not a detail.
- Object reassignment is **database-scoped**: 188 objects were still owned elsewhere afterwards,
  so it **must run once per database — 8 times on dev**.
- The old role is left with **0 objects and no ACLs**, so the app DSN plus every client
  (pgAdmin `.pgpass`, ops DSNs, **~19 sites**) must move.
- **Third-party grants do NOT carry over** — e.g. `csprng_rls_test`'s `arwdDxtm` must be
  re-granted.
- `ALTER DEFAULT PRIVILEGES` is **per-creating-role**.

### 6. What breaks, in measured order

- **Temporal's `job-schema-setup.yaml:32,34`** runs `CREATE DATABASE` as `csprng` →
  `permission denied to create database`. Owning `template1` **does not substitute** (measured).
- `CREATE DATABASE` / `CREATE ROLE` / `ALTER SYSTEM` / `pg_read_file` / `COPY … PROGRAM` — all
  denied. `CREATE EXTENSION` works for **`trusted`** extensions (pgcrypto, uuid-ossp, citext,
  btree_gin verified) and fails for non-trusted (`pg_stat_statements`; `pg_tde` / `pgvector` /
  `age` status on the Percona image **untested** — control files live in an unreachable
  container filesystem). **Nothing in the repo creates an extension**, so this is currently moot.
  Only `gen_random_uuid()` is used, and it is **core**, not pgcrypto.
- Bun uses a locks **TABLE**, not `pg_advisory_lock`.

### 7. The migration chain HARD-BREAKS — and the rollback tool is what dies first

`000014:23` is an unscoped `DELETE FROM public.opaque_records` → `42704 unrecognized
configuration parameter "app.current_tenant"` under an enforced venue, because the policies call
`current_setting` **without** `missing_ok` (`000011_rls_enforcement.up.sql:62, :95, :134`).
Bun runs non-`.tx` files statement-by-statement on one pooled `*sql.Conn` with **NO transaction
wrapper** (`bun@v1.2.18/migrate/migration.go:121-133`), so the fix is **`set_config(…, true)` as
the file's first statements** — exactly the pattern `000027_opaque_records_demotion_erasure.up.sql:55-56`
already uses.

**Consequence, and it is the counter-intuitive one: after the swap a FRESH dev DB cannot be
built.** The thing anyone reaches for first when a change goes wrong is the thing this change
removes. That is why a backup (Plan 1) and a rehearsed rollback (Plan 8) are prerequisites, not
niceties.

### 8. A latent Bun LEDGER bug, ACTIVATED by this change

Bun marks a migration applied **before** running it
(`bun@v1.2.18/migrate/migrator.go:215-219`; `cmd/migrate/migrate.go:134-136` never passes
`WithMarkAppliedOnSuccess(true)`). Dormant while the chain never fails. Under an enforced venue
`000014` failed **AND appeared in `schema_migrations`**, and the re-run **SKIPPED** it while
applying 000015→000027 — leaving a **silently half-migrated DB** (`users.email` still present,
`email_lookup` still nullable). Reproduced with the real CLI. The half-migrated state is
indistinguishable from a healthy one by reading the ledger, which is what makes it worse than a
loud failure.

### 9. App blast radius — measured, ordered, and mostly empty

- **All 12 production `RunInTxWithRLS` sites are correctly scoped**, so **no request path
  changes**: `authz/bun_records.go:136,167,194`; `authz/bun_repo.go:340,378,586,615,671,728`;
  `journey/store_bun_adapter.go:177,185,204`.
- The **only** superuser-only capability in the tree is **`CREATE DATABASE` in two TEST files**
  (`authz/tenant_identity_bun_integration_test.go:106,111`;
  `server/record_put_allowlist_integration_test.go:115,120`) — and **`CREATEDB` is an
  independent role attribute that survives demotion**, so these keep working.
- **~15 statements in 6 files are unscoped** and would newly fail with `42704`: the RLS test's
  own 6 seeds / cleanups (`rls_integration_test.go:143,151,210,219,292,304`), two other test
  probes (`tenant_identity_bun_integration_test.go:446`;
  `record_put_allowlist_integration_test.go:279,298,308`), the seeder
  (`internal/seed/store.go:159,232,235`), and `cmd/backfill-pii` (6 statements).
- Also latent: `journey/store_bun_adapter_integration_test.go:69` sets a **RANDOM** tenant
  context while inserting `inv.TenantID = testTenantID` — the tree's only genuine
  `42501 new row violates row-level security policy` site, **hidden today by the bypass**.

### 10. TWO policy gaps — reachable ONLY on an enforced venue, so **escalated, not fixed here**

- The policies have **no `WITH CHECK` clause**, so the app role can insert a **world-readable
  NULL-tenant record with no tenant context** (proven: inserted unscoped, read back from tenant A).
- **`TRUNCATE` is not RLS-aware** — no policy can stop the app role emptying `opaque_records`
  (proven: wiped all rows). Needs `REVOKE TRUNCATE` or a `BEFORE TRUNCATE` trigger.

Both belong to **TKT-129** (policy surface), per TKT-194's own hardened coordination AC
(TKT-194:220) — a policy diff lands in TKT-129's history with its owner's sign-off, and **no
parallel policy land** is permitted from this ticket. Recorded here as escalations.

### 11. DURABILITY — the demotion is declared nowhere in IaC

`POSTGRES_USER` is consumed **once at `initdb`**; editing it has **ZERO effect** on a non-empty
PGDATA (the entrypoint skips initialization), so it only bites on `--recreate` — the
**destructive** path. Re-applying the PVC overlay **from scratch** re-runs `initdb` and
**silently recreates `csprng` as a superuser with no drift detection**. A **role-declaration
artifact** (init script or a `setup-local.sh` step) is required for the state to be
reproducible — and it must land **before** anyone trusts the state.

### 12. BACKUP — there is none

No `pg_dump` of the current dataset has **ever** been taken. TKT-085:59 records the search hit
only an **aspirational doc**; the backup runbook was deferred. TDE is on
(`shared_preload_libraries = pg_tde`), so a dump/restore **rehearsal** needs Percona tooling and
was **NOT tested**.

### 13. In-flight behavior of the change itself

Role-attribute changes **hit open transactions**: a transaction read **1** cross-tenant row at
T+0 and **0** at T+4 with the `ALTER` at T+1 — **no reconnect, no pool drain**. Exceptions:
`is_superuser` and `SET ROLE` are read at connect / on `SET ROLE` respectively. So a request in
flight can legitimately see a different answer before and after the flip, which is why the swap
belongs in a window.

### 14. Dev is DISQUALIFIED as close-grade evidence — the venue is the deliverable

Two independent reasons, both load-bearing:

- The **RLS test harness hand-writes `public.users` WITH the dropped `email` column** and
  applies only 000011 / 000012, so it tests a schema that does not exist in prod (TKT-194 F1/F2:
  `opaque_records` there has no `updated_at`, `invitations` no `email_lookup` /
  `encrypted_email`, 0 FKs / 0 CHECKs, no ledger).
- **Dev itself is AutoMigrate-built, not chain-built** — `bun_migrations` = 20 `*_public_auto`
  rows, **no `schema_migrations`** (TKT-086; TKT-141 follow-up 16).

TKT-194 therefore requires chain-built scratch evidence and **disqualifies dev as close-grade
evidence**. This ticket's success is therefore **the VENUE** — a non-superuser role for which
RLS is actually evaluated — and **not** the isolation proof. Isolation numbers taken on dev are
**venue artifacts**, exactly as TKT-194's scratch-venue AC labels them.

### 15. BLOCKING DEPENDENCY (named, not fixed here)

`000001_init.up.sql:87` (`CREATE SCHEMA IF NOT EXISTS public.tenant_template;`) and
`000017_audit_template.up.sql:23` (`CREATE TABLE IF NOT EXISTS public.tenant_template.audit_log (`)
use **three-part names** and **DO NOT APPLY** (measured on stock PG 18.6). Every clean chain
build — including the fresh 27/27 build this ticket's Plan 3 and ACs require — needs a
**scratch-only mechanical patch**. **No lane owns this** (TKT-194's **O3**). It is recorded here
as a **blocking dependency for chain-built venues**; the committed files stay untouched by this
ticket.

## Scope

- In scope:
  - **The role shape** on the dev venue: a second, declared, **NOSUPERUSER / NOBYPASSRLS /
    CREATEDB** app role that owns the database objects, with per-database `REASSIGN OWNED` (8
    databases on dev) — shape (A), **not** shape (B)'s permanent window.
  - **The `template0` / `template1` guard** as a named precondition of the `REASSIGN OWNED` call
    (it is cluster-scoped for DATABASES and will move them).
  - **The DSN move**: the app DSN, the ops DSNs, pgAdmin's `.pgpass`, the RLS suite's own DSN
    (`internal/db/rls_integration_test.go:37`, which names the superuser role — see Plan 3) and
    every one of the ~19 sites that name the role. Third-party grants (`csprng_rls_test`'s
    `arwdDxtm`) re-granted; `ALTER DEFAULT PRIVILEGES` re-declared for the app role.
  - **The enumerated unscoped-path pre-work** (Backend-dev): the ~15 statements in 6 files —
    `internal/db/rls_integration_test.go:143,151,210,219,292,304`;
    `internal/authz/tenant_identity_bun_integration_test.go:446`;
    `internal/server/record_put_allowlist_integration_test.go:279,298,308`;
    `internal/seed/store.go:159,232,235`; `cmd/backfill-pii` (6 statements); and the latent
    random-tenant-context insert at `internal/journey/store_bun_adapter_integration_test.go:69`.
  - **The migration-chain pre-work** (Database-lead): `set_config(…, true)` prefixed onto
    `000014` (and any other chain statement touching the three protected tables), following
    `000027:55-56`.
  - **The Bun ledger fix** — `WithMarkAppliedOnSuccess(true)` — as a **PREREQUISITE**, owned by
    **TKT-174** (same DRI), landing before the swap.
  - **The durability artifact**: the role's shape declared in a committed artifact (init script
    or a `setup-local.sh` step), with drift detection named, reproducing the state after a
    re-apply.
  - **The backup**: a `pg_dump` of the current dev dataset, its path recorded, **before anything
    else is touched**.
  - **The venue proof via `CheckRLSVenue`** (`apps/core/internal/db/rls.go:279`): reports
    qualified on the dev venue, **wired at startup** with a test for both arms, and the RLS
    suite's superuser-venue path **REFUSES** rather than skipping (TKT-195 B4, TKT-194's
    split-AC default branch).
  - **The rehearsalable rollback procedure**, written and rehearsed, and the post-swap backup.
- Out of scope / non-goals:
  - **TKT-129's policy gaps** — the missing `WITH CHECK` clause and `TRUNCATE` not being
    RLS-aware. Escalated to TKT-129 (TKT-194:220's hardened coordination AC); **no parallel
    policy land** from this ticket.
  - **Production roles.** Everything here is the dev venue. This ticket records no production
    role state and changes no production IaC.
  - **Tenant-table RLS.** 186 tenant tables, 0 RLS-enabled, stays that way (`ADR-004:26`).
  - **O3 — the `000001:87` / `000017:23` three-part-name bug.** A **blocking dependency** for
    chain-built venues, owned by no lane (TKT-194 O3). Named here; **not fixed here**; the
    committed migration files stay untouched.
  - **TKT-192 migration set B (`000027`) and TKT-193 part 2.** Their landing order and gates
    are TKT-194 / TKT-192's to run.
  - **TKT-192 S3b code set A's dev-login impact.** Set A already landed
    (`8ff87b9`, TKT-192:202); whatever it does to the dev login flow is **that ticket's state**,
    and this ticket does not diagnose, fix, or re-order it. It is named here only so nobody
    attributes a dev-login change to the role swap.
  - **The isolation proof itself** (TKT-194's zero-row negatives on chain-built scratch).
    This ticket makes the venue; TKT-194 proves isolation on it.
  - **`CREATE EXTENSION` for non-trusted extensions** (`pg_stat_statements`, `pg_tde`,
    `pgvector`, `age`). Untested on the Percona image and moot — nothing in the repo creates an
    extension.

## Plan

1. **BACKUP FIRST — before anything else, including before any code change.**
   Take a `pg_dump` of the current dev dataset, record its path and its row counts, and record
   explicitly whether a **restore rehearsal** is possible (TDE is on via
   `shared_preload_libraries = pg_tde`, so the rehearsal needs Percona tooling and is **not
   yet proven**). Do not proceed past this step without a dump on disk. There is currently **no
   backup of any kind** (TKT-085:59).
2. **Prerequisite — the ledger must stop lying (TKT-174 step 1, DRI `devops-deploy`).** Land
   `WithMarkAppliedOnSuccess(true)` and prove it with a deliberately failing migration: the
   failed migration must **not** appear in `schema_migrations`. Rationale in one line: after the
   swap a fresh chain build is no longer a rollback tool (Background §7), so the one remaining
   rebuild path must not be able to produce a silently half-migrated DB (§8).
3. **Pre-work on the chain (Database-lead).** Prefix `set_config(…, true)` onto
   `000014_pii_column_cleanup.up.sql:23` and onto any other chain statement that touches
   `public.memberships` / `public.invitations` / `public.opaque_records`, following
   `000027:55-56`. Prove a **FRESH chain build completes 27/27** with a clean ledger, and that
   the half-migrated shape of §8 (`users.email` present, `email_lookup` nullable) is now
   impossible. This uses the **O3 scratch-only mechanical patch** and touches no committed
   migration file (Background §15).
4. **Pre-work on the unscoped paths (Backend-dev).** RLS-scope every statement enumerated in
   Scope — each inside the tenant context it claims, per `internal/db`'s existing
   `WithTenantContext` / `RunInTxWithRLS` contract. **This step must be complete and proven on a
   chain-built scratch venue before the swap**, for the reason named in Risks: the swap
   **activates** the currently-skipped RLS suite, so anything still unscoped goes red **on the
   swap day**, not before it.
5. **Declare the role shape (devops-deploy) — BEFORE the swap, so the state is reproducible when
   the swap happens.** Land the **durability artifact**: the app role declared in a committed
   artifact (init script or a `setup-local.sh` step — see Risks, the mechanism is not yet
   decided) with **drift detection named**, so an IaC re-apply from scratch re-creates the
   non-superuser role instead of silently re-creating a superuser (Background §11). The role is
   created with `NOSUPERUSER NOBYPASSRLS CREATEDB` and is the target of the ownership move.
6. **MAINTENANCE WINDOW — the swap.** This is a window, not a rolling change: role-attribute
   changes **hit open transactions** and a request in flight can legitimately see a different
   answer across the flip (§13). In order, inside the window, with the app quiesced:
   1. **Named precondition — the `template0` / `template1` guard.** `REASSIGN OWNED` is
      cluster-scoped for DATABASES and **will move `template0` / `template1`**. Before running
      it, record the current owners of both templates, and confirm the target role is an
      acceptable owner for them (every database subsequently created is cloned from a moved
      template and inherits its ownership). Do not run the call before this is recorded.
   2. Per-database `REASSIGN OWNED` — **once per database, 8 times on dev** (object
      reassignment is database-scoped; a single call left 188 objects owned elsewhere).
   3. Re-grant the third-party grants that did **not** carry over (`csprng_rls_test`'s
      `arwdDxtm`) and re-declare `ALTER DEFAULT PRIVILEGES` for the app role (it is
      per-creating-role).
   4. Move the DSNs: app DSN, ops DSNs, pgAdmin `.pgpass`, **and
      `internal/db/rls_integration_test.go:37`** — the RLS suite's own DSN names the superuser
      role, and moving it is what makes the suite stop skipping.
   5. Leave the bootstrap role **in place, superuser, for ops** (Decision log). It is never
      demoted and never dropped, so the zero-superuser window never opens.
   6. Restart the app; the window closes.
7. **Verify the venue (Database-lead + Backend-testing).** `CheckRLSVenue` reports
   `Qualified()` on the dev venue with the role name, `rolsuper` / `rolbypassrls` and
   `tableowner` recorded. `CheckRLSVenue` is **wired at startup** so an unqualified venue fails
   loud, with a test exercising both arms. Run the RLS suite and record: it **no longer skips**
   on the isolation path; a **forced superuser venue REFUSES** (observed output, not narrated);
   cross-tenant reads are **0** and the B1 read is **1** in a recorded probe; `CREATE DATABASE`
   still works for both suites (`rolcreatedb` asserted); Temporal's `job-schema-setup.yaml` Job
   completes. These dev numbers are **venue artifacts** (Background §14), not isolation
   evidence.
8. **Rehearse the rollback and refresh the backup.** Write the procedure, **rehearse it**, and
   record the rehearsal output — the rehearsal must not be the first time anyone tries it. Take
   a post-swap `pg_dump` and record that path too. (The rehearsal's own hazards are in Risks:
   `postgres --single` with the server stopped needs shell access inside the Percona pod; the
   `pg_authid` DML bypass is **not** recommended.)
9. **Durability re-check, then close.** Re-apply the PVC overlay from scratch and confirm
   `pg_roles` still shows the app role `NOSUPERUSER` / `NOBYPASSRLS` — observed, with the
   artifact's path recorded. Then Database-lead's (Backend-testing's gate runs +
   mutation evidence) handoff to the **DRI for acceptance with the commit SHA** recorded.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-09-27 | **The bootstrap role (OID 10) is NEVER demoted.** The plan adds a second role and moves ownership to it; `csprng` stays as it is. | `ALTER ROLE csprng NOSUPERUSER` is **REFUSED** on dev's shape: the guard is keyed on `BOOTSTRAP_SUPERUSERID` (OID 10), not on attributes — measured, `ERROR: permission denied to alter role / DETAIL: The bootstrap superuser must have the SUPERUSER attribute.` It is not a permission problem to be solved, it is a hard refusal; the role is created by `initdb --username="$POSTGRES_USER"` (`percona/deployment.yaml:74-75`) so it is OID 10 by construction. Any plan premised on demoting it in place is unexecutable, and one premised on "just create a fresh cluster" is the destructive `--recreate` path. | **Demote OID 10 in place** (rejected: refused by the server; not a matter of privilege). **Recreate the cluster with a different bootstrap user** (rejected: `--recreate` destroys the PVC's contents — 110 tenants, 55 users, 163 invitations — and the whole ticket is premised on the data surviving). **Alter the attribute by catalog DML on `pg_authid`** (rejected as unsafe and explicitly not recommended by the evidence base; it also leaves the bootstrap role without the attribute PostgreSQL requires of it). |
| 2026-09-27 | **`NOBYPASSRLS` alone is never accepted as "done", and is never the plan.** | Measured: `rolsuper = t` bypasses RLS **regardless** of `rolbypassrls` — a superuser owner with `bypassrls = false` **still saw rows through a `USING(false)` policy**, while `NOSUPERUSER` + no-bypass + owner + FORCE read **0**. So the cheap change produces a role that still bypasses RLS, plus a ticket that reads as complete. This is the same class of defect as TKT-195 B4: a control that reports a state it never exercised. | **`ALTER ROLE csprng NOBYPASSRLS` and call it a day** (rejected: measured to be inert while `rolsuper = t`; it changes an attribute nobody reads). **Belt-and-braces: set both and verify** (rejected as a *plan*, accepted as an *assertion*: both attributes are verified post-swap, but the plan's substance is the role swap). |
| 2026-09-27 | **Shape (A) — second role + per-database `REASSIGN OWNED` — is the plan for the live dev venue, with the `template0` / `template1` guard as a NAMED PRECONDITION of the call.** | `ALTER TABLE … OWNER TO` needs only SET ROLE membership + `CREATE` on the schema, **not** superuser, so a real non-superuser owner is achievable on the live venue. Two measured facts make it a careful plan rather than a one-liner: object reassignment is **database-scoped** (188 objects were still owned elsewhere afterwards, so the call must run **once per database — 8 on dev**), and `REASSIGN OWNED` is **cluster-scoped for DATABASES** (one call moved 4 DBs, and it **will move `template0` / `template1`**). Because the templates move, every database created afterwards inherits the moved owner — so the templates are a precondition to check, not a footnote. The call is also catalog-only: `oid` / `relfilenode` byte-identical, no rewrite, no `ACCESS EXCLUSIVE` lock, no `VACUUM FULL`. | **A permanent `BYPASSRLS` window for everything** (rejected: it is shape (B), which the evidence base proves for **fresh / CI** databases only; on a venue with live data it leaves the dev DB permanently unenforced, i.e. it satisfies the ticket's title and none of its intent). **Cluster-wide single `REASSIGN OWNED` and assume it covered everything** (rejected: measured — 188 objects still owned elsewhere, and the DATABASES half is cluster-scoped while the objects half is not, so one call is simultaneously too broad and too narrow). **Demote after moving only the app's own tables** (rejected: 53 `opaque_records` / 53 memberships / 163 invitations / 1 `b1_admin` are not "the app's own tables" in any sense that survives contact with the isolation claim). |
| 2026-09-27 | **The superuser role is KEPT for ops — not dropped, and not demoted.** | `csprng` is the **only** superuser in the cluster and **no `postgres` role exists**; it also owns `template0` / `template1` and all 8 databases. Demoting or dropping it leaves **zero** superusers and SQL-level recovery becomes **impossible** — `ALTER ROLE`, `CREATE ROLE` and `SET SESSION AUTHORIZATION` are all denied, and the only measured way back is `postgres --single` with the server **stopped**, requiring shell access inside the Percona pod. Keeping it means the app never holds the capability and an operator still can. | **Drop `csprng` after the swap** (rejected: converts any later mistake into a pod-shell recovery, and the ticket would then have destroyed its own escape hatch). **Demote it to `NOSUPERUSER`** (rejected: refused by the server, and it is the same zero-superuser outcome if it ever succeeded). **Leave a `postgres` superuser instead of `csprng`** (rejected as scope creep: it changes who ops authenticates as, on a cluster whose role set this ticket otherwise leaves intact, for no isolation gain). |
| 2026-09-27 | **Bun's `WithMarkAppliedOnSuccess(true)` is a PREREQUISITE of the swap, not a nice-to-have — and it is TKT-174's step 1, not a new lane.** | Bun marks a migration applied **before** running it (`bun@v1.2.18/migrate/migrator.go:215-219`; `cmd/migrate/migrate.go:134-136` never passes the option). Under an enforced venue `000014` failed **and appeared in `schema_migrations`**, the re-run **skipped** it while applying 000015→000027, and the DB was left **silently half-migrated** — `users.email` still present, `email_lookup` still nullable — reproduced with the real CLI. It is dormant only while the chain never fails, and this change is precisely what makes the chain fail. Compounding it: after the swap a fresh dev DB **cannot be built** (§7), so the rebuild path is the one path that must be trustworthy. TKT-174 (`docs/tickets/TKT-174-migration-runner-safety.md`, `draft`, DRI `devops-deploy`) already owns mark-on-success and already names the "prove with a deliberately failing migration" proof, so this is a sequencing dependency between two tickets with the same DRI — not a second implementation. | **Landing the swap first and fixing the runner after** (rejected: the first failed migration after the swap is then recorded as applied, and the resulting DB is indistinguishable from a healthy one by reading the ledger). **Treating "the chain is short, it'll work"** (rejected: measured, not assumed). **Re-implementing mark-on-success inside this ticket** (rejected: TKT-174 owns it, same DRI, and a second implementation of the runner's ledger semantics is how two ledgers end up disagreeing). |
| 2026-09-27 | **All pre-work lands BEFORE the swap — and the counter-intuitive consequence is recorded: the swap ACTIVATES the currently-skipped suite, so unscoped seeds go RED on the swap day, not before it.** | The ~15 unscoped statements in 6 files are green today **only because they are skipped**: PostgreSQL never evaluates a policy on a `rolsuper` connection, and the RLS suite's guard `t.Skipf`s on it. Move the role and every one of those statements starts raising `42704 unrecognized configuration parameter "app.current_tenant"` on the day of the swap — including the seeds at `rls_integration_test.go:143,151,210,219,292,304` and the `t.Cleanup` DELETEs, which today are swallowed. So the red arrives **because the control started working**, and a team that discovers this on swap day will read it as a regression and roll back the isolation work. Pre-work proven on a **chain-built scratch** venue first turns the swap day into a non-event. The latent random-tenant-context insert at `journey/store_bun_adapter_integration_test.go:69` is in the same set: it is the tree's only genuine `42501` site and the bypass is the only reason it has never fired. | **Swap first, fix the reds afterwards** (rejected: the swap day becomes the moment a working isolation posture is judged broken, which is the most likely way this ticket gets rolled back for the wrong reason). **Accepting the reds as the ticket's evidence** (rejected: they are unscoped writes, not a measurement of anything; TKT-194 already measured that a column-only seed fix still fails). **Treating the red-on-swap-day as out of scope** (rejected: it is the predictable consequence of the ticket's own change, so it is in scope by construction). |
| 2026-09-27 | **A `pg_dump` is taken BEFORE anything is touched, and its path is recorded — and a dump/restore rehearsal is attempted rather than assumed.** | **No `pg_dump` of this dataset has ever been taken**: TKT-085:59 records the search hit only an **aspirational doc**, and the backup runbook was deferred. Every subsequent step in this plan is destructive in the sense that matters — not to the rows (they are catalog-only changes) but to the **ability to rebuild**: after the swap a fresh chain build fails on `000014:23`, so the operator's instinctive response to a bad swap is a rebuild, and the rebuild is precisely what the change removes. TDE is on (`shared_preload_libraries = pg_tde`), so a restore may need Percona tooling; the evidence base did **not** test it, which is a reason to find out **before** the window rather than during it. | **Rely on the PVC + Tilt's wipe exclusion** (rejected: that is a statement about `tilt down` not wiping it, not a copy; a lost node, a re-created PV or a bad overlay still takes the data, and TKT-085 exists because the durability question was asked the hard way once already). **Take the backup after the pre-work** (rejected: the pre-work includes code and migration changes whose reversal is exactly what you would want the pre-change state for). **Assume the dump restores without rehearsal** (rejected: TDE is enabled and the evidence base records the rehearsal as untested — untested is not available). |
| 2026-09-27 | **The durability artifact is REQUIRED, and it lands before the demotion — because an IaC re-init silently reverts the state with no drift detection.** | `POSTGRES_USER` is consumed **once at `initdb`**; editing it has **ZERO effect** on a non-empty PGDATA (the entrypoint skips initialization), so it only bites on `--recreate` — the **destructive** path. Re-applying the PVC overlay **from scratch** re-runs `initdb` and **silently recreates `csprng` as a superuser**. So a ticket that changes the role in the live cluster and declares nothing produces a state that is unreproducible, undetectable, and reverts itself the next time someone rebuilds infra. The artifact is what makes the change a **state** rather than a `psql` session someone remembers. | **Editing `POSTGRES_USER` in the deployment and calling it done** (rejected: measured to have zero effect on a non-empty PGDATA; it only bites on the destructive path). **Documenting the `ALTER`s in a runbook** (rejected: a runbook records intent, it does not re-establish state after a re-init, and it produces no drift detection). **Deferring the artifact to a follow-up** (rejected: the window between the swap and the artifact is exactly the window in which a re-apply silently restores a superuser, and nothing would notice). |
| 2026-09-27 | **The two policy gaps — no `WITH CHECK`, and `TRUNCATE` not being RLS-aware — are ESCALATED to TKT-129 and are NOT fixed here, even though both are only reachable once this change lands.** | Both are **proven on an enforced venue**: the policies carry no `WITH CHECK`, so the app role inserted a **world-readable NULL-tenant record with no tenant context** and read it back from tenant A; and `TRUNCATE` bypasses RLS entirely, so the app role **wiped all rows** of `opaque_records`. Neither is a role problem — both are policy-surface problems, and TKT-129 owns that surface. TKT-194's hardened coordination AC requires a policy diff to land in TKT-129's history with its owner's sign-off recorded in both tickets, and **bans a parallel policy land**; a `WITH CHECK` clause authored here would be attributed to whichever lane's diff it rides, which is the exact failure that AC exists to prevent. Escalating is also the honest move: this ticket's success is the **venue**, and TKT-129's is the policy. | **Adding `WITH CHECK` here** (rejected: TKT-129's surface, and banned by the coordination AC — a "temporary" clause in a migration authored under this ticket's name is the named failure mode). **`REVOKE TRUNCATE` from the app role here** (rejected on the same ownership ground — although it is the cheaper of the two mitigations, it is a grant change to a protected-table surface, so it is TKT-129's call; recorded here so the option is not lost). **Leaving them unrecorded because they are TKT-129's** (rejected: they are *newly reachable* because of this change, and an unrecorded newly-reachable data-loss path is the kind of thing that is discovered in production-shaped prose rather than in a ticket). |
| 2026-09-27 | **Dev stays DISQUALIFIED as close-grade evidence. This ticket's success is the VENUE, not the isolation proof.** | Two independent reasons. The RLS harness **hand-writes** `public.users` **with the dropped `email` column** and applies only 000011 / 000012, so it tests a schema that does not exist in prod (TKT-194 F1/F2: no `updated_at` on `opaque_records`, no `email_lookup` / `encrypted_email` on `invitations`, 0 FKs / 0 CHECKs, no ledger). And **dev itself is AutoMigrate-built, not chain-built** — 20 `*_public_auto` rows, no `schema_migrations` (TKT-086; TKT-141 follow-up 16). TKT-194 therefore requires chain-built scratch evidence and disqualifies dev. Accepting dev as close-grade would let a green here be read as isolation proven — the exact substitution that produced the historical RED. | **Run the isolation proof on dev and close both tickets on it** (rejected: an AutoMigrate venue with a hand-written fixture cannot distinguish "the policy is correct" from "the policy was never created here"). **Rebuild dev from the chain as part of this ticket** (rejected: it is not this ticket's job, it would touch live data, and TKT-194's scratch-venue AC already provides the chain-built venue the proof needs). **Label dev numbers as evidence with a caveat** (rejected: TKT-194's AC already requires them labelled **venue artifacts**; a caveated "evidence" label is how the caveat stops being read). |
| 2026-09-27 | **O3 is recorded as a BLOCKING DEPENDENCY for chain-built venues and is not fixed here; the scratch-only mechanical patch is used, and the committed migration files stay untouched.** | `000001_init.up.sql:87` and `000017_audit_template.up.sql:23` use **three-part-name** `CREATE SCHEMA` / `CREATE TABLE` and **DO NOT APPLY** (measured on stock PG 18.6). This ticket's Plan 3 and its fresh-27/27 AC both need a clean chain build, so O3 is a **hard** dependency here, not a background note — and it has **no owning lane** (TKT-194 O3), so nothing else will clear it. It is still not this ticket's file to fix: this ticket's change is a **role** change with a DB-mechanics core, and a committed-migration edit in a ticket about roles is a change whose owner cannot be inferred from the ticket. | **Fixing `000001` / `000017` in this ticket** (rejected: two committed migration files in a dev-roles ticket; every lane that later builds a chain needs a separate change with its own owner and its own review). **Depending on the scratch-only patch silently** (rejected: that is the silent divergence TKT-194's reconciliation row forbids, one level up — the next chain build would look impossible for the wrong reason). **Blocking on an O3 fix before starting** (rejected: it would park the whole ticket on an unowned item; the patch is a known, recorded, scoped accommodation, so the plan proceeds with it and records it as a dependency). |
| 2026-09-28 | **TDE is NOT a blocker for Plan 1: the library is loaded but was never enabled, so no Percona tooling is required to dump OR to restore.** | Measured on the dev cluster: `shared_preload_libraries = pg_tde` is confirmed, but the **`pg_tde` extension is not installed in any of the 6 databases** (only `plpgsql`, plus `btree_gin` in `temporal_visibility`), `pg_tde.enforce_encryption = off`, `pg_tde.wal_encrypt = off`, and zero relations match `%tde%`. The `pg_tde.on=1` server arg (`percona/deployment.yaml:80-84`) is a loaded library with nothing configured — not encryption in effect. The dump is plain human-readable SQL, verified by reading `COPY public.tenants` rows out of the archive in cleartext. The logical reason is the load-bearing part: **`pg_dump` reads through SQL and buffer management, so a storage-layer cipher would never have blocked a logical dump anyway** — if TDE had been live it would only have put *plaintext* into the archive, which is a backup-runbook concern rather than a restore blocker. Background §12 recorded TDE as the open risk and the rehearsal as untested; that is now settled by measurement instead of assumption. | **Percona `xbstream` / physical-backup tooling for the dump** (rejected: unnecessary — nothing is encrypted, and a physical restore would additionally pin the target to the Percona image, which is strictly worse for a dev floor). **Treating "TDE is on" as a blocker and parking the ticket on it** (rejected: the risk was recorded as untested, not as measured-blocking, and the measurement says the concern does not exist). **Leaving the plaintext-archive consequence unrecorded** (rejected: it is the one real consequence of TDE, so if TDE is ever switched on the runbook must say the archive is unencrypted at rest). |
| 2026-09-28 | **The backup only counts as a rollback floor because the rehearsal was re-run at OWNERSHIP + ACL fidelity; and the floor's four non-coverages are recorded rather than implied.** | The first rehearsal pass restored with `--no-owner --no-privileges`, which is the **wrong fidelity for this ticket specifically**: the change being made **is** an ownership change, so a rehearsal that discards owners and grants does not exercise the property the ticket depends on. Pass 2 was therefore re-run without those flags and measured **ownership identical across all 241 tables** (sole owner `csprng`), role attributes identical, and **ACLs identical at 1484 `role_table_grants` rows on both sides**, including `csprng_rls_test`'s `arwdDxtm` on the three protected tables. The four non-coverages are recorded because an unstated limit is indistinguishable from coverage: the dump does **not** undo a wrong `REASSIGN OWNED` in place (restore is a whole-cluster replace into a fresh cluster; in-place recovery is `REASSIGN OWNED` reversed, which is not mechanical, and `template0` / `template1` are the named hazard); does **not** undo the role's own attributes in place (repair is `ALTER ROLE` as the still-superuser `csprng`); does **not** restore a chain-built venue (dev has 20 `*_public_auto` rows and no `schema_migrations`, so a restore reproduces the AutoMigrate-built state and disqualifies itself as close-grade evidence per Background §14); and does **not** cover anything created after the dump timestamp, so it must be re-taken post-swap. | **`pg_restore` with `--no-owner --no-privileges` and calling the floor proven** (rejected: measured to be insufficient for an ownership change — it would have produced a green rehearsal that never touched the property the swap depends on). **Recording the non-coverages in a runbook rather than in the ticket** (rejected: a runbook is not read at the moment someone needs to know what a backup does not buy them). **A physical `basebackup` floor instead of a logical one** (rejected: pins the target to the Percona image and the exact PGDATA layout, for a dev venue where a sub-second logical restore is the actual requirement). |
| 2026-09-28 | **The `globals.sql` dump is the load-bearing artifact for THIS ticket specifically, and it is credential-equivalent: it must never be committed or pasted into a ticket.** | Per-database `pg_dump` does **not** capture `pg_roles`, so a set of six per-database dumps restores the *data* and leaves the *role set* — including the third-party `csprng_rls_test` and `csprngtest_app` roles the DSN-move AC depends on — to be re-invented. For a ticket whose entire subject is a role change, that omission would have made the backup useless for the one thing it exists to protect. The file contains the **SCRAM-SHA-256 verifier for `csprng`**, which is credential-equivalent; it is stored `0600` in a `0700` directory **outside** the repository, and the constraint is recorded here so a later session does not helpfully `git add` it or inline it into a ticket. | **Per-database dumps only** (rejected: restores rows and schema but no roles — the exact gap that matters here). **Committing the globals dump as a "reference"** (rejected: a committed password verifier in the repo is a credential leak that outlives the ticket). **Storing the verifier in the backup runbook** (rejected: the same leak by another route). |
| 2026-09-28 | **The durability artifact is TWO layers, because no single mechanism covers both failure modes the role state has to survive.** | Measured on the live image: `/entrypoint.sh` line 306 runs `docker_process_init_files /docker-entrypoint-initdb.d/*` inside the empty-PGDATA branch (lines 292-311), and that directory is **empty in the live pod** — which is exactly what made it look inert — while being mountable (`0777 postgres:postgres`); PID 1 is `postgres` only because the entrypoint `exec`s it after init. So the init-script mechanism **is** honoured. But it is gated on `DATABASE_ALREADY_EXISTS` being empty, and it runs against a temp server where `temporal` / `temporal_visibility` do not exist yet. Hence **L1** (durability): a ConfigMap-mounted `*.sql` init script — the only mechanism coupled to `initdb` itself, so it fires on precisely the from-scratch re-apply that silently re-creates a superuser, atomically with that `initdb` before anything can connect — able to declare the cluster-scoped role but **not** able to do the per-database `REASSIGN OWNED` for the Temporal databases. And **L2** (live re-assertion and drift): a step in `infrastructure/scripts/setup-local.sh` **after step 6** (`setup-local.sh:212-213`, the first point where the postgres Deployment exists), waiting on readiness and running the same idempotent SQL. One mechanism cannot do both jobs, and declaring the role without both means a re-apply silently reverts the state the swap exists to create. | **A single init script** (rejected: does not re-assert on a live cluster, so it cannot correct drift and cannot run once Temporal's databases exist). **A single `setup-local.sh` step** (rejected: not invoked on `tilt up`, so it does not cover the from-scratch re-apply that is the named failure mode in Background §11). **Declaring the role in IaC only, with no live re-assertion** (rejected: reproduces the Background §11 defect under a new name — a declaration that cannot re-establish itself after a re-init is not a state). |
| 2026-09-28 | **The init artifact is a ConfigMap mounted by `subPath` as a `*.sql` file — not a directory mount, and not a `*.sh` script.** | `subPath` so the image's own `/docker-entrypoint-initdb.d` is **shadowed-over rather than replaced**; a whole-directory mount would replace a directory the entrypoint creates and manages, which is not a risk worth carrying for a dev artifact. And `*.sql` over `*.sh` because `docker_process_init_files` runs `.sql` through `psql -v ON_ERROR_STOP=1` (**fail-loud**, no `chmod +x` needed, since ConfigMap files default to `0644`), whereas a non-executable `.sh` is **sourced** rather than executed — sourced means it inherits the entrypoint's shell state and cannot fail the init on its own terms. Insertion points: new `infrastructure/kustomize/infra/percona/role-init.sql` plus its ConfigMap added to `infrastructure/kustomize/infra/kustomization.yaml:16-25`, and a `volumes:` / `volumeMounts:` entry on the postgres container (`percona/deployment.yaml:94-107`). | **Mounting the ConfigMap at the whole `/docker-entrypoint-initdb.d` directory** (rejected: replaces an image-managed directory; `subPath` gives the same effect with none of that coupling). **A `*.sh` init script** (rejected: ConfigMap `0644` means it would be sourced, not run, and it forfeits `ON_ERROR_STOP=1`'s fail-loud behaviour). **A `*.sh` made executable via `defaultMode: 0755`** (rejected: it works, but it adds an exec bit and a shebang to carry logic that a `DO` block in plain SQL carries natively, and it is one more thing that can be silently non-executable). |
| 2026-09-28 | **A Job alone is rejected as the durability mechanism: its re-run is time-dependent, and anything in the Tilt-managed set is deleted by `tilt down`.** | The repo already has the right convention — `infra/temporal/job-schema-setup.yaml` and `job-namespace-setup.yaml` both carry `ttlSecondsAfterFinished: 300` and both rely on the TTL controller deleting them and Tilt resyncing to bring them back. That makes a Job's re-run a function of **elapsed time and a resync**, not a guarantee: an apply or a Tilt sync inside the TTL window is a **no-op** on an existing completed Job, so a role declaration delivered only that way can be silently skipped on the one run that mattered. Worse for this purpose, the Tiltfile's own warning (lines 30-35) records that Tilt deletes everything it applies on `tilt down`, so a Job in the `infra/` set does not survive a down/up cycle as a durable record. A Job remains a reasonable **optional** L2 implementation alongside the `setup-local.sh` step because it re-runs on a cadence; it is not a guarantee. | **Job alone as the durability artifact** (rejected: time-dependent, and deleted by `tilt down` — a declaration that may be skipped is the Background §11 defect with extra moving parts). **Dropping `ttlSecondsAfterFinished` so the Job persists** (rejected: worse — a persisted completed Job never re-runs at all, and it is indistinguishable from a fresh one by reading the cluster). **`tilt up` as the trigger** (rejected: the from-scratch re-apply the ticket must survive is a `kubectl apply -k` / `--recreate` path, not necessarily a Tilt path at all). |
| 2026-09-28 | **Drift detection must assert the APP role's attributes and the protected tables' owners — never the absence of a superuser, because a superuser is retained for ops by design.** | The 2026-09-27 decision retains `csprng` as a superuser for ops, so a check of the form "does a superuser exist?" is **permanently red by design** and would train every reader to ignore the red — a control that is always firing is not a control. The three layers are: (1) **primary, the app boot check** — `CheckRLSVenue` (`apps/core/internal/db/rls.go:279`) wired at startup, the detector that actually protects the isolation claim because it fires on every boot; (2) **ops, `infrastructure/scripts/postgres-role-status.sh`** — read-only, matching the existing `openbao-status.sh` convention, wired as a Tilt `local_resource` beside `openbao-token` (`Tiltfile:62`) so the Tilt UI goes red on drift; (3) **CI, a `pg_roles` assertion** in a preflight step. The asserted predicate is the app role's `rolsuper=f` **and** `rolbypassrls` **and** `rolcreatedb`, plus the `relowner` of the three protected tables. Note that the durability artifact and the drift detector are **the same subsystem** — landing one and calling the durability AC done would be exactly the "a declaration that was never re-applied" failure the AC names. | **"No superuser exists" as the drift signal** (rejected: permanently red by design, per the retained-superuser decision; it also contradicts this ticket's own Plan 6.5, which keeps the bootstrap role in place). **Drift detection in the runbook only** (rejected: a runbook records intent, it does not fail anything). **Relying on the startup check alone** (rejected: it protects the app but tells an operator nothing before the app is restarted, and it is silent about a manual `ALTER` on a venue with no app running). |
| 2026-09-28 | **Plan 4's per-table scope choice is B1 where the policy HAS a B1 arm and tenant scope elsewhere — driven by the vacuity measurement, not by preference.** | `opaque_records` is the one protected table whose policy **has** a B1 arm (`000011_rls_enforcement.up.sql:131-135`), so `server/record_put_allowlist_integration_test.go:279,298,308` were scoped B1 via a new `allowlistB1Scope(ctx)` (`uuid.Nil, true`) through `RunInTxWithRLS`, and the same for `cmd/backfill-pii`'s two `opaque_records` statements. B1 is correct there because a tenant scope would **hide any row a bug attached to a real tenant**, and the by-name absence assertion exists to protect exactly that property — a tenant-scoped read returns 0 both for a correct result and for the bug it exists to catch. `internal/seed/store.go`'s `insertSeedRows` and `InsertMemberships` are tenant-scoped because they are tenant-scoped work by construction, with Go-side refusals where a row's `TenantID` contradicts the claimed tenant (a `42501` on an enforced venue and a silent land on a bypassed one). Contrast `public.memberships`, which has **no** cross-tenant arm at all: B1 scope there returns **0 against 53 rows**, measured. The governing principle is that a scope must be **non-vacuous** — a scope that returns nothing proves nothing, and a test built on one is a test that cannot fail for the right reason. | **A uniform B1 scope everywhere** (rejected: vacuous on `memberships` — 0 against 53 rows, so it would have produced a green that means nothing). **A uniform tenant scope everywhere** (rejected: wrong for `opaque_records`' B1 arm, where it would hide the very defect the assertion hunts). **Defaulting to tenant scope wherever the call site knows a tenant** (rejected as a blanket rule rather than a per-table judgement: right for the seeder, wrong for the by-name absence assertions, which are about global absence by definition). |
| 2026-09-28 | **`cmd/backfill-pii`'s four `invitations` statements stay UNSCOPED as an accepted, in-code-recorded refusal — and a premise behind that refusal was corrected by measurement: an empty result set does NOT buy a free refusal.** | The four `invitations` statements (`:173, :200, :229, :267`) need **all-tenant visibility**, and `invitations`' policy has **no B1 arm**, so no scope both runs them and preserves their meaning; scoping them would print `invitations=0/0` and **exit 0** — a false success, which is worse than an honest refusal. Recorded in-code rather than silently omitted. The corrected premise: the candidate SELECT returning **0 rows does not** let an unscoped write proceed safely, because the policy qual is evaluated **per physical row**, so an empty write set still raises `42704` as a **hard `os.Exit(1)`** rather than a clean refusal — while the same statement B1-scoped returns 0 cleanly. So "it will not match anything anyway" is not an argument for leaving a statement unscoped, and the refusal stands on the all-tenant-visibility ground, not on an emptiness argument. Also corrected: 42704 is confirmed on **all three** protected tables when unscoped, not only the ones this ticket's Background named. | **Scoping the `invitations` statements and accepting `0/0`** (rejected: a false success that exits 0 while having checked nothing). **Leaving them unscoped with no in-code record** (rejected: an unrecorded refusal is indistinguishable from an oversight, and the next lane will "fix" it into a false green). **Refusing to run the CLI at all when the tenant set cannot be scoped globally** (rejected: it removes a working operational path in order to correct a reporting defect; an honest `0/0`-but-refused behaviour is preferable). |
| 2026-09-28 | **`public.memberships` has NO cross-tenant arm, so two Plan 4 items are STOPPED pending a ruling — escalated to TKT-129 as the policy-surface owner, not fixed and not shipped as a vacuous green.** | Measured: B1 scope on `public.memberships` returns **0 against 53 rows**. So a genuinely global "no shared B2 row anywhere" assertion, and an orphan-reap contract of "no membership ANYWHERE", are both **silently wrong** in the same way: a **tenant** scope passes on the very defect the assertion exists to catch (it cannot see another tenant's rows), and a **B1** scope is vacuous and unsatisfiable (it can never see anything). Neither was shipped. The two stopped items are `authz/tenant_identity_bun_integration_test.go:446` and the `seed:235` orphan reap, both with the gap recorded in-code. This is a **policy-surface** question — whether `memberships` should carry a cross-tenant arm at all is TKT-129's call — and per the 2026-09-27 coordination decision a policy diff may only land in TKT-129's history with its owner's sign-off, and no parallel policy land is permitted from this ticket. It is therefore recorded as a **ruling request**, not a fix and not a deferral: the assertion stays unwritten because the predicate it would assert does not currently exist. | **Writing the assertion under tenant scope anyway** (rejected: it would be green on the defect it exists to catch — the same class of "control that reports a state it never exercised" as TKT-195 B4). **Writing it under B1 scope** (rejected: vacuous and unsatisfiable against 53 rows; unsatisfiable is not a test). **Adding a cross-tenant arm to `memberships` here** (rejected: TKT-129's surface, and a parallel policy land is banned from this ticket). **Dropping both items from the AC silently** (rejected: an assertion quietly omitted is the failure mode this ticket exists to prevent). |
| 2026-09-28 | **SECURITY DRI RULING — answering the ruling request above: `public.memberships` and `public.invitations` get **NO** B1 arm. The blocker is a CONTRACT question, not a policy defect, and the committed `000011:61-62` / `:94-95` predicates stay byte-identical.** | Measured on the dev venue as `csprng_rls_test` (`NOSUPERUSER`, `rolbypassrls = f`, `row_security = on`), 2026-09-28: B1 scope (`uuid.Nil`, `is_b1_admin = true`) returns **0 of 53** `memberships` rows and **0 of 170** `invitations` rows (**E1**), while `opaque_records` under the same scope returns **53 of 53** — non-vacuous — and a tenant-A scope on `memberships` returns **38 of 38** (**E2**), also non-vacuous. **The deciding evidence is E3, not the layering argument the tickets currently make:** `SELECT set_config('app.is_b1_admin','true',false)` issued from a **bare** `NOSUPERUSER` non-`BYPASSRLS` connection — no application code, no tenant in context, no `b1_admins` identity for the session — **succeeds**, and that same connection then reads **all 53** `opaque_records`. The B1 arm is therefore a **data-visibility mode, not an authorization check: the connecting role sets it for itself.** Adding it to the two tables TKT-129 deliberately left strict would be net-new cross-tenant exposure in the very ticket whose Goal (`TKT-129:13`) is to *"prevent cross-tenant data leakage at the database layer — even if application logic has bugs or SQL injection exists"*; an `app.is_b1_admin` arm and that sentence are mutually exclusive. **Security consequence of each choice, stated separately because they are not equivalent:** narrowing the contracts leaves a **proof gap, not an isolation hole** — nothing becomes readable that was not already readable, and the app role still cannot see tenant B's `memberships`; adding the arm creates a **real and new** cross-tenant read for any connection able to execute one `set_config`. Exploitability today assessed **LOW**: no injectable sink found **in the RLS lane** (`rls.go:91`'s `Sprintf` takes a `uuid.UUID` and a bool literal, and `CheckRLSVenueFor` validates identifiers at `rls.go:296-307` and `:414-435`) — and that is deliberately stated as *"none found in the RLS lane"*, **not** "none exists", because it is a bounded check rather than a tree-wide audit. **Impact if a sink is ever found: TOTAL.** `invitations` must be ruled together with `memberships` — same predicate, same header rationale (`000011:18-23`) — or the next agent opens one and not the other. | **Adding an `app.is_b1_admin` arm to `memberships` (and to `invitations`)** (rejected, ruled by E3: the flag is self-assertable by the very role that would carry the arm, so the arm is a cross-tenant read waiting for one injectable statement; it also contradicts TKT-129's own Goal sentence. TKT-129's recorded rationale — operator access resolved at the application layer — is correct, but it is not the load-bearing reason and the stronger reason should be on the record). **Keeping the arm on `opaque_records` and treating the question as settled** (rejected: escalated below as the NEW LEAD TKT-129 item, because E3 measures it to be a mode switch and this ticket's Plan 6 swap makes it **live for the first time**). **A dedicated `BYPASSRLS` ops role as the cross-tenant mechanism** (rejected **for these two contracts**: it is materially better than a flag arm, since `BYPASSRLS` on a role the app connection cannot assume is not a boolean any SQL can flip, but it is a **grants** decision with its own blast radius and it is not what a bounded assertion and a dev-tool reap need. Recorded as a USER call, not adopted here). **Treating the blocker's disappearance as evidence the policy is fine** (rejected: E1 measures two of the three protected tables to have no reachable cross-tenant arm at all, which is a capability fact and not a clearance). |
| 2026-09-28 | **The accepted contract for `internal/authz/tenant_identity_bun_integration_test.go:446` is a CLOSED-WORLD ENUMERATION with a PINNED DENOMINATOR and a SAME-SCOPE POSITIVE CONTROL — the invariant is preserved exactly, not narrowed.** | The reasoning is that the fixture's world is closed: `openScratchTenantDB` provisions `public.users` + `public.tenants` and applies only `000026`, and `newScratchTenant` creates **exactly one** tenant. So "no membership for U in any tenant" **is** "no membership for U in the fixture's only tenant", which **is** one tenant-scoped query — a restatement, not a weakening. Accepted shape: **(1)** enumerate the fixture's tenant set; **(2)** for each tenant `T`, open `WithTenantContext(T, false)` and run the **key-only** `SELECT count(*) FROM public.memberships WHERE user_id = ?` for the accepted B2 identity, asserting **0**; **(3) PIN THE DENOMINATOR** — assert the enumerated set is exactly the fixture's tenant set, because a per-tenant enumeration *without* a pinned denominator is precisely the vacuity hole, and a future second tenant would make step (2) silently vacuous; **(4)** a **same-scope positive control**: a sentinel `memberships` row at `T` for a different user must be visible in the *same* scope — the natural anchor is already in the file, `tenantRoles(...)` at `:441`, which asserts exactly one grant through that scope and is a positive control that is simply not labelled as one; **(5)** keep the existing `does not exist` branch and record it as the census over a table that was never created, labelled as a proof **for that path only**. **Mutation-check, both must FAIL: M-a1** — reintroduce a `memberships` write into the accept path at the fixture's own tenant, so step (2) returns **1**; **M-a2** — flip step (2)'s scope to B1, so the sentinel control returns **0**, meaning the assertion fails on the **VACUITY rather than the value**. | **A whole-table count under the app role** (rejected: inexpressible — E1 measures B1 scope at 0 of 53 — and any "fix" for it is a vacuous B1 scope, which is the outcome the implementer was right to refuse). **B1 scope** (rejected: vacuous and unsatisfiable against 53 rows; unsatisfiable is not a test). **`WHERE user_id = ? AND tenant_id = ?`** (rejected: TKT-194 F6, measured unfalsifiable — the conjunct excludes tenant B's own row in plain SQL, so RLS is never the filter and the pin passes with the predicate loosened to `USING (true)` and on a `BYPASSRLS` connection). **A per-tenant enumeration WITHOUT a pinned denominator and WITHOUT a positive control** (rejected: indistinguishable from the vacuous B1 scope, which is the substance of M-a2 and the reason per-tenant enumeration alone is not enough). **Dropping the assertion and leaving a comment in its place** (rejected: silently retires a security property; the closed-world argument is the whole point of keeping the assertion at all). |
| 2026-09-28 | **The seeder's orphan reap at `internal/seed/store.go:235` is NOT narrowed — per-tenant narrowing is DESTRUCTIVE rather than merely weaker, so the reach is instead made EXPLICIT (preferred: a named census connection; fallback: a named refusal).** | Forced by **E11**: `public.memberships` carries **no foreign key on `user_id`** — measured `pg_constraint` shows only the NOT NULL checks and the composite PK `(user_id, tenant_id, role)`. Narrowing the reap to "no membership in this tenant" would therefore delete a `public.users` row that another tenant's `memberships` row still names, and **nothing in the database complains**: a dangling membership naming a deleted user, silently, with no FK to raise a foreign-key violation. The docstring's promise at `store.go:275-277` — synthetic users "are reaped only when they hold no membership anywhere else, so a user shared with another tenant survives" — exists to prevent exactly that, so narrowing **inverts** the invariant the code documents. The contract is therefore kept verbatim and the **reach** is made explicit. **(1) PREFERRED — a named census connection for the reap only:** `CleanTenant` keeps the app role for the tenant-table truncates and the already-scoped tenant memberships `DELETE` (`:315-321`), and takes an **explicitly configured, whole-table-visible handle** for the reap alone, where that handle is a **required input that REFUSES BY NAME when absent**, so a misconfigured run fails loudly instead of silently reaping per-tenant. Available today because the 2026-09-27 decision retains `csprng` superuser for ops, and this is precisely the capability the tool had before the swap. **(2) FALLBACK — a named refusal:** under a tenant scope `CleanTenant` REFUSES with the reason spelled out ("this reap's contract is cross-tenant; under a tenant scope it would delete users still granted elsewhere") and the reap is recorded as un-provisioned on an enforced venue — roughly twenty lines, no policy change, no new role, and the correct terminal state until TKT-129 rules. **Either way the guard must be a REFUSAL and it must be falsifiable**, because the dangerous failure mode is a future agent "fixing" the `42704` by scoping the reap per-tenant: that produces a silent, unrecoverable integrity break which no test in the tree would catch, since `internal/seed` has no live-DB test (see the AC 4 row). **Mutations: M-b1** — remove the refusal guard and scope per-tenant, with a `seed-`-prefixed user that also holds a membership in a second tenant, and the assertion fails because the user is deleted while the second-tenant membership is left dangling; **M-b2** — unset the census handle, and `CleanTenant` must return the refusal error rather than a zero-row success; **M-b3** — swap the refusal for a tenant-scoped delete, which fails on the same fixture as M-b1. | **Per-tenant narrowing of the reap** (rejected on **E11**: with no FK from `memberships.user_id`, it converts a documented safety property into a silent referential break. This is the option the in-code comment currently presents as the safe one — see the strike row below). **B1 scope for the reap** (rejected: E1 measures it vacuous on this table and the consequence runs in the destructive direction — `id NOT IN ()` is true for every candidate, so the reap **deletes all of them**; the existing comment's analysis of this is correct and stands). **Deleting the reap with a note** (rejected: orphaned seed-prefixed users accumulate silently, and the note is invisible to the next reader). **Adding a cross-tenant arm to `memberships`** (rejected per the ruling above, on E3). **A hard FK from `memberships.user_id` to `public.users` as the fix** (rejected as out of scope and not this ticket's surface: it is a schema change on a protected table, and it would only convert a silent dangling row into a loud failure *after* the delete has already been attempted. Worth TKT-129's attention as a separate integrity item; recorded there, not here). |
| 2026-09-28 | **AC 4 ("The enumerated unscoped statements are RLS-scoped") is UNSATISFIABLE as written and is a latent FALSE GREEN with two distinct defects — AMENDED below to a three-way split. The box remains UNCHECKED, and the old and new text are quoted verbatim in this row so the change is auditable and the owner can revert it in one edit.** | **Defect 1 (the clause is unsatisfiable).** "Each … is issued **inside the tenant context it claims**" cannot be satisfied for `internal/authz/tenant_identity_bun_integration_test.go:446` or for `internal/seed/store.go:235`, because **no such context exists** under the committed policies: E1 measures B1 scope on `memberships` at 0 of 53, and a tenant scope cannot express a cross-tenant contract at all. A fully conformant implementer can therefore only ship a vacuous B1 scope or an unsatisfiable assertion, and both are the defect class `TKT-195 B4:124` exists to name — so the AC as written cannot be met honestly by anyone. **Defect 2 (the pass bar does not cover the files the AC enumerates).** The bar runs `go test ./internal/db/ ./internal/authz/ ./internal/server/ ./internal/journey/ -count=1`, but measured: `internal/seed` has **no live-DB test at all** (`seed_test.go` drives a `fakeStore`; the only database reference is a DSN-validation test at `seed_test.go:666-694`), and `cmd/backfill-pii/main_test.go` contains **only** the four `backfillOpaqueRecords` tests. So **two of the six enumerated files are exercised by no test this AC runs**, and `seed/store.go:235` will `42704` for real on an enforced venue while the suite stays green. Checked specifically, because it looks worse than it is: `openScratchTenantDB` applies only `000026` and never creates `public.memberships`, so `:446` takes the `does not exist` branch and does **not** red today — it becomes a live red the moment that harness is chain-built or pointed at a chain venue, which is a gate reading green for a reason unrelated to isolation. **Classification: a CORRECTION OF A DEFECTIVE GATE, the same class as TKT-194's F6 memberships reshape** — the reasoning is F6's, that a gate which cannot be satisfied invites either a vacuous green or a faked one, and a gate reading green for an unrelated reason is worse than either. It is **NOT a deferral of a security claim**: the two underlying invariants — no shared B2 membership row anywhere, and no membership ANYWHERE — remain **unproven**, and the amendment says so rather than retiring them. **OLD TEXT, verbatim:** "**The enumerated unscoped statements are RLS-scoped.** Each of the ~15 statements in 6 files (`internal/db/rls_integration_test.go:143,151,210,219,292,304`; `internal/authz/tenant_identity_bun_integration_test.go:446`; `internal/server/record_put_allowlist_integration_test.go:279,298,308`; `internal/seed/store.go:159,232,235`; `cmd/backfill-pii`'s 6 statements) is issued **inside the tenant context it claims**, and the latent random-tenant-context insert at `internal/journey/store_bun_adapter_integration_test.go:69` is corrected. Pass bar: on a **chain-built scratch** venue with a `NOSUPERUSER` non-`BYPASSRLS` owner and both GUCs set, `go test ./internal/db/ ./internal/authz/ ./internal/server/ ./internal/journey/ -count=1` is green with **zero** `42704` occurrences in the output — proven **before** the swap, so the swap day introduces no new red." **NEW TEXT, verbatim:** "**The enumerated unscoped statements are RLS-scoped — a THREE-WAY SPLIT, because two of them have no tenant context to be issued inside.** (i) **Scoped:** every enumerated statement whose contract is satisfiable inside the tenant context it claims is issued inside it, exactly as before. (ii) **Accepted refusal, named by name:** every enumerated statement whose contract is **cross-tenant by construction** — `internal/authz/tenant_identity_bun_integration_test.go:446` (no shared B2 membership row anywhere) and `internal/seed/store.go:235` (the orphan reap, no membership ANYWHERE) — is EITHER re-expressed in the shape the security-DRI ruling of 2026-09-28 accepts, OR left loudly unscoped with a **recorded accepted refusal** naming why no scope exists. It is never satisfied by a vacuous B1 scope. (iii) **Pass bar:** on a **chain-built scratch** venue with a `NOSUPERUSER` non-`BYPASSRLS` owner and both GUCs set, `go test ./internal/db/ ./internal/authz/ ./internal/seed/ ./internal/server/ ./internal/journey/ ./cmd/backfill-pii/ -count=1` is green with **zero** `42704` on the named set (i) **and a named loud failure — not a skip, and not a zero-row success — on the named set (ii)**, proven **before** the swap so the swap day introduces no new red. The package list is **extended** to `internal/seed` and `cmd/backfill-pii`, and a **live-DB test is required** for the seeder's orphan reap and for the backfill's `invitations` legs: neither has one today, and without them this AC reads green on two of the six files it enumerates. The latent random-tenant-context insert at `internal/journey/store_bun_adapter_integration_test.go:69` is corrected. The two invariants behind set (ii) are **unproven, not retired**, until TKT-129 rules on the policy surface." | **Checking AC 4 as written** (rejected: unsatisfiable, so the only conformant outcomes are a vacuous green or a faked one — the exact pair this ticket exists to prevent). **Deleting the two statements from the AC silently** (rejected: an assertion quietly omitted is the failure mode; the invariants stay enumerated and their unproven state is stated). **Narrowing both contracts to per-tenant, as `store.go:322-348` offers** (rejected: for `:446` the closed-world argument makes it exact, but for the reap it is destructive — see the reap row and E11). **Amending only the pass bar and leaving the clause** (rejected: the clause is the unsatisfiable half; the pass bar is the half that hides the failure). **Rewriting this AC without recording old and new** (rejected by this ticket's own rules — amending a gate that gates a fix is the move that must never be made quietly; `TKT-194:191` sets the precedent and is exactly why both texts are quoted here). |
| 2026-09-28 | **AC 8 ("The recorded probe shows cross-tenant reads 0 and the B1 read 1") is satisfiable ONLY if "the B1 read" is pinned to `public.opaque_records` — AMENDED below. The box remains UNCHECKED, and old and new text are quoted verbatim in this row.** | **E1** measures the B1 arm across the three protected tables: `memberships` **0 of 53**, `invitations` **0 of 170**, `opaque_records` **53 of 53**. On the two strict tables a B1 read is **0 by construction**, because their policy never reads `app.is_b1_admin` (`000011:61-62`, `:94-95`) — so `want 1` is unsatisfiable there, and as written the AC permits a green that measured the B1 arm on a table where it is **provably vacuous**, which is the precise failure mode this whole ruling exists to name. The amendment is not a relaxation; it requires **more** than the old text, namely that the recorded probe state **for each of the three tables which scope is non-vacuous, with measured row counts in BOTH directions** — a 0 alone is not evidence. That is the discipline this ticket's own evidence base already follows, since the 53-of-53 measurement and E2's 38-of-38 on tenant A are positive controls rather than absences. One limit is recorded so AC 5 is not read as a substitute: `CheckRLSVenue` measures **role and table posture** from `pg_roles` and `pg_class` only (`rls.go:318-323`), so by construction it **cannot** detect scope vacuity, and a qualified venue is not evidence that any given scope saw anything. **OLD TEXT, verbatim:** "**The recorded probe shows cross-tenant reads 0 and the B1 read 1.** On the dev venue, with the connection role named and both GUCs set, a tenant-A-scoped read returns **0** tenant-B rows and the B1 context reads its expected row. Pass bar: the numbers are in Verification with the role name attached, and they are **labelled venue artifacts, not isolation evidence** (dev is AutoMigrate-built with no ledger; TKT-194's isolation proof lives on chain-built scratch)." **NEW TEXT, verbatim:** "**The recorded probe shows cross-tenant reads 0, and the B1 read is taken on `public.opaque_records` — the ONE protected table whose policy carries a B1 arm.** On the dev venue, with the connection role named and both GUCs set: a tenant-A-scoped read returns **0** tenant-B rows; and the B1 context (`app.is_b1_admin = true`) reads its expected row **on `public.opaque_records`**. The B1 read is **NOT** taken on `public.memberships` or `public.invitations`, which have no B1 arm (`000011:61-62`, `:94-95`) and where a B1 read is **0 by construction** — measured 0 of 53 and 0 of 170 — so a `want 1` there is unsatisfiable and a 0 there is vacuous. Pass bar: the numbers are in Verification with the role name attached; for **each of the three tables** the probe records **which scope is non-vacuous, with measured row counts in both directions**; and they are **labelled venue artifacts, not isolation evidence** (dev is AutoMigrate-built with no ledger; TKT-194's isolation proof lives on chain-built scratch)." | **Amending the wording to require the B1 read on all three tables** (rejected: unsatisfiable on two of them by the committed policy, per E1). **Dropping the B1 arm from the AC because `opaque_records` alone satisfies it** (rejected: the per-table clause is what stops a future change from quietly removing or widening an arm; the point of the pin is to keep the arms **visible per table**, not to reduce the tables covered). **Relying on AC 5's qualified venue as the non-vacuity evidence** (rejected: `rls.go:318-323` reads only `pg_roles` and `pg_class` — it measures posture and cannot see a scope that sees nothing). **Leaving the ambiguity in place** (rejected: the ambiguity is exactly how a vacuous arm gets recorded as a passing B1 read). |
| 2026-09-28 | **AC 13 (mutation evidence) gains one row for the accepted-refusal set — AMENDED below. The box remains UNCHECKED, and old and new text are quoted verbatim in this row.** | Without it, a pass bar written as an **absence** can be satisfied by statements that never execute: a skipped, unrun, or vacuously-scoped statement produces no `42704` at all. The new row makes the accepted refusals falsifiable in both directions — the mutation that must make a refusal **stop refusing** (its removal), and the mutation that must make a **scoped replacement** fail (substituting a vacuous scope, which must be caught by that assertion's same-scope positive control rather than read as a zero). It is deliberately the same shape as TKT-194's per-change-class mutation table, for the same reason: "mutation-checked" satisfied by mutating anything and pasting the output is the weak form these ACs exist to exclude. **OLD TEXT, verbatim:** "**Mutation evidence recorded (Backend-testing).** Each pin above is shown to be falsifiable, with the failing mutation named: dropping the `set_config` prefix from `000014` → the fresh build fails 27/27; removing the startup wiring of `CheckRLSVenue` → the unqualified-arm test fails; forcing a superuser connection → the RLS suite **refuses** rather than skipping; removing the app role from the DSN list → the RLS suite skips again and the recorded probe's numbers change. Pass bar: mutation evidence is **observed output**, produced by the testing agent rather than the dev agent." **NEW TEXT, verbatim:** "**Mutation evidence recorded (Backend-testing).** Each pin above is shown to be falsifiable, with the failing mutation named: dropping the `set_config` prefix from `000014` → the fresh build fails 27/27; removing the startup wiring of `CheckRLSVenue` → the unqualified-arm test fails; forcing a superuser connection → the RLS suite **refuses** rather than skipping; removing the app role from the DSN list → the RLS suite skips again and the recorded probe's numbers change; **and, for every statement in the recorded accepted-refusal set of AC 4(ii) — (a) the mutation that must make it FAIL LOUDLY is the REMOVAL of its recorded refusal, since a silent unscoped run is a failure and not a pass; and (b) the mutation that must make a SCOPED replacement fail is a vacuous-scope substitution — B1 scope at `uuid.Nil`, measured at 0 of 53 on `memberships` — which must be caught by that assertion's same-scope positive control rather than read as a zero.** Pass bar: mutation evidence is **observed output**, produced by the testing agent rather than the dev agent." | **Leaving AC 13 as it is** (rejected: an absence-shaped pass bar is satisfied by statements that never execute, which is the "control that reports a state it never exercised" class named at `TKT-195 B4:124`). **Requiring a mutation for the seeder's reap alone** (rejected: the set has two members and a third is coming — `cmd/backfill-pii`'s `invitations` legs — and a per-member rule generalises where a one-off rule does not). **Requiring the accepted refusals to fail loudly in their delivered state** (rejected: inverted — a refusal is the pass condition; the mutation must make it stop refusing). |
| 2026-09-28 | **`cmd/backfill-pii`'s four `invitations` statements: the accepted refusal recorded 2026-09-28 is CORRECT as written and must not be "fixed" by scoping — but it is NOT the terminal state. The sanctioned path is a PER-TENANT LOOP, available today with no policy change, and it is required BEFORE the swap rather than after.** | The refusal's ground is confirmed by measurement and must not be re-litigated: **E8** — the unscoped `SELECT … FROM public.invitations` aborts `42704 unrecognized configuration parameter "app.current_tenant"` **even though its result set is empty**, because the policy qual is evaluated **per physical row** during the scan. So an empty result set buys no free refusal, and symmetrically a 0-row result under B1 scope is not a cheap pass (E1: 0 against 170). Both directions of "no rows" are untrustworthy on this table, which is precisely why any scope used here must be one **measured** to be non-vacuous. **What is wrong is stopping there.** A permanently-`42704`-ing tool is a dead code path: the first operator who runs it after the swap gets a failure on a leg the file itself records as genuinely blocked, and a comment that documents two exits while taking neither has converted a decision into a deferral. **The per-tenant loop is available today — E9:** under `withRLSScope(tenantID, false)` the `invitations` candidates for that tenant are visible, the tenant's own `UPDATE` succeeds (`UPDATE 1`), and a cross-tenant `UPDATE` is refused (`UPDATE 0`), so both `backfillInvitations` and the `invitations` leg of `backfillEncryptedEmail` become fully runnable using the same per-tenant buffer-then-write shape `backfillOpaqueRecords` already uses (`main.go:464-467` explains why the buffer is load-bearing and why `--dry-run` must equal the live count). **E10:** `public.tenants` is **not** RLS-protected (`ProtectedTables()`, `rls.go:147-153`) and measured readable both unscoped and tenant-scoped (117 rows both ways), so the tool can enumerate the tenant list at run time from a table that carries no policy. **The write set is preserved exactly:** the union over tenants of `{invitations where tenant_id = T}` is the whole table, because `tenant_id` is `NOT NULL` and every value is a real tenant — nothing is narrowed, enforcement is *added*, and the summary line becomes honest, with per-tenant counts summed so `invitations=N/N` is backed rather than vacuous. **This is not a capability escalation:** the tool's capability today is read/write every invitation row through a superuser connection, and a per-tenant loop **preserves** that capability under enforcement — the capability lives in the *code*, not in the credential, and the credential gets stronger (non-superuser). | **Leaving it loudly `42704` as the final state** (rejected as the terminal answer: a dead code path, with a comment naming both exits and taking neither. It remains correct as the *interim* state until the loop lands, which is why the in-code refusal stays unchanged). **Scoping the `invitations` statements and accepting `0/0`** (rejected: a false success that exits 0 having checked nothing — already recorded in the 2026-09-28 row above and unchanged here). **A documented ops role with `BYPASSRLS` for the whole-tenant backfill** (rejected **as this tool's fix**: legitimate and materially better than a flag arm for a genuinely **repeatable** all-tenant ops need, since `BYPASSRLS` on a role the app connection cannot assume is not a boolean any SQL can flip — but a **grants** decision with its own blast radius, not what a bounded one-shot needs, and a whole-table-visible role must not ride in on a role-swap ticket. If ops later wants a repeatable all-tenant backfill, that is its own TKT-129 item argued on its own merits; recorded as a USER call below). **Scoping to one tenant at a time over a hard-coded tenant list** (rejected: a stale list silently skips tenants; the enumeration must come from `public.tenants` at run time, per E10). |
| 2026-09-28 | **Measurement-drift note for the `backfill-pii` accepted-refusal comments: the recorded `163` invitations is now `170` (measured 2026-09-28), so the comment should cite the measurement date and role rather than a bare count.** | E1 measured `public.invitations` at **170** rows on the dev venue, while the accepted-refusal comment at `backfillInvitations` and this ticket's own Background/AC row counts carry **163**. The number is a **venue artifact that will drift again** — the table is live and the dev dataset is still growing — so a bare count in a refusal comment is a number that will be wrong without anything having changed. This is recorded as a **note for the next legitimate touch of that file**, not a defect and not a code change made here: the security DRI's mandate on this pass is this ticket, and `main.go` carries a concurrent lane's diff per Plan 4's record. The correction is to record something in the shape "170 rows, `csprng_rls_test`, 2026-09-28" rather than an unanchored integer, so the next reader can tell a stale count from a wrong one. | **Rewriting the count in `main.go` during this pass** (rejected: it is another lane's in-flight file per Plan 4's record and the security DRI does not own it; recorded here so the correction travels with the next legitimate edit instead). **Leaving the drift unrecorded** (rejected: a refusal comment whose stated facts are stale is exactly the comment that stops being trusted). **Treating the drift as evidence the refusal itself is wrong** (rejected: row count and policy reachability are unrelated; E1's 0-of-170 is a vacuity measurement, not a row-count one). |
| 2026-09-28 | **The two 2026-09-27 escalations are REGROUPED as ONE TKT-129 item in two tracks, with a CHANGED LEAD ITEM and one CORRECTED PREMISE: a missing `WITH CHECK` on `memberships` / `invitations` is hardening and NOT a hole, and `TRUNCATE` is a GRANTS problem rather than a policy one.** | **Corrected premise, measured: E12** — `pg_policies.with_check` is `NULL` on all three policies — and **E4**: with **no** explicit `WITH CHECK`, a `memberships` INSERT naming a foreign `tenant_id` under a tenant-A scope is **REFUSED**, `ERROR: new row violates row-level security policy for table "memberships"`. PostgreSQL uses the `USING` expression as the **implied** check when `WITH CHECK` is omitted, `tenant_id` is `NOT NULL` on both tables, and the predicate fully determines visibility. So on the two strict tables the missing clause is **hardening plus fragility** — today's safety rests on an implication, so a future `USING` loosening would silently widen inserts as well — and it is a **clause to state, not a defect to close**. It is therefore **not** a third inexpressible-contract problem in the same family as the two stopped Plan 4 items. **Where the missing `WITH CHECK` genuinely costs something is `opaque_records`, and it is real: E6** — the implied check *is* the `USING`, and the `USING` contains `OR tenant_id IS NULL`, so a plain tenant-scoped, **non-B1** session INSERTs a NULL-tenant `opaque_records` row that is then **readable from every tenant** (measured: visible under tenant B's scope). That is a tenant minting a world-visible "platform" record. The asymmetry that keeps the two families apart is recorded explicitly: the two stopped items are **inexpressible because the policy is too tight** (no cross-tenant reach), while this one is **inexpressible because the policy is too loose** (a test cannot assert "a NULL-tenant insert is refused" while the policy permits it), so its contract becomes expressible only *after* the policy changes. **`TRUNCATE` is a different family: E7** — `csprng_rls_test` holds `TRUNCATE` on **all three** protected tables today, no policy can stop it, and `REVOKE TRUNCATE` is a one-line grant change that does **not** break the seeder, whose `NewTruncateTable()` calls (`store.go:301`) touch only tenant-schema tables that carry no policy. It should stop being described as a "policy gap". **Grouping:** #1, #2 and #5 below are one predicate review of the same three policies, by one reviewer, fixed by one policy diff — and #1 without #2, or #2 without #1, is a partial fix. #3 must **not** ride inside that migration, because bundling a grant change into a policy migration is exactly the lane-ambiguity `TKT-194:220`'s coordination AC exists to prevent. #4 belongs to the same diff as a stated clause. **The sub-items, in one escalation with two tracks:** **#1 — NEW LEAD, raised BY this ticket: `app.is_b1_admin` is self-assertable, so the `opaque_records` B1 arm is not a control (E3).** Exploitability today **LOW** (no injectable sink found in the RLS lane — stated as a bounded check, not an exhaustive one), impact if reached **TOTAL** (every `opaque_record`, including platform rows). Fix shape: the arm must require a **DB-verified principal**, for example an `EXISTS` conjunct against `public.b1_admins` requiring an unrevoked row, so the flag alone is insufficient. **#2** — NULL-tenant `opaque_records` insert admitted from a tenant scope (E6): an explicit `WITH CHECK` on `opaque_records` that does not inherit the NULL arm for non-B1 sessions. **#3** — `TRUNCATE` reachable by the app role (E7): `REVOKE TRUNCATE`, or a `BEFORE TRUNCATE` trigger — **grants track, separate commit**. **#4** — no explicit `WITH CHECK` on `memberships` / `invitations`: state the clause so the implied check stops being load-bearing. **#5 — NEW: `user_id` is unconstrained by the `memberships` policy** (E5: a tenant-A session ADMITTED a membership row naming a tenant-B `user_id`, at the scope tenant). Pre-existing, orthogonal to the two stopped items, and **unaffected by adding or removing a B1 arm**; exploitability depends on how `DeriveTenancy` / `RequireRole` resolve user to tenant, which is the application layer. Same predicate diff as #1. **Effect on the rest of this ruling: only the urgency of #1.** It does not change the direction — the arm still does not go on `memberships` — but it means **this ticket's Plan 6 swap is what makes that arm live for the first time**, because today the superuser bypass makes the whole predicate moot. The same "newly reachable" test the 2026-09-27 escalation row already applies applies here, so **the swap is not pure venue-construction**: it activates an existing policy weakness whose severity rises from masked to real. | **Keeping the two escalations as separate items** (rejected: #1 and #2 are one predicate review of the same three policies, and a fix landing #1 without #2 leaves a tenant able to mint the very world-visible row that #1 lets it read). **Bundling `REVOKE TRUNCATE` into the policy migration** (rejected: it is a grants change to a protected-table surface, and the bundle is the attribution failure `TKT-194:220` exists to prevent; it is also the cheapest of the mitigations, which is precisely why it is the one most likely to be bundled by accident). **Recording the missing `WITH CHECK` on the strict tables as a third escalation of equal weight** (rejected on E4: it is not a hole; recording it as one inflates the escalation count, hides #1 and #2 inside noise, and would send a reviewer hunting for exposure where the measurement shows a refusal). **Fixing any of it here** (rejected: TKT-129's surface, and a parallel policy land is banned from this ticket by `TKT-194:220`). **Leaving the `user_id` gap unrecorded because it is pre-existing** (rejected: same predicate and same diff as #1, so it is free to fix there and expensive to rediscover). |
| 2026-09-28 | **FINDING against `internal/seed/store.go:322-348`, recorded here and NOT edited: the in-code comment offers the seeder's owner two exits — "either a cross-tenant arm on memberships, **or** this reap's contract is narrowed to 'no membership in this tenant' IN WRITING, with the general invariant retired" — and the second option must be STRUCK.** | The first option is ruled out by **E3** (see the B1-arm ruling above). The second is worse than merely wrong: **E11** measures that `public.memberships` has **no foreign key on `user_id`**, so "narrowed to no membership in this tenant" would delete a `public.users` row that another tenant's `memberships` row still names, and **no constraint fires** — a dangling membership naming a deleted user, silently. The comment is the seeder owner's file and the seeder owner's decision, which is exactly why this is recorded as a **finding** and not an edit. It is recorded because the option is currently presented as one of two safe-looking resolutions and it is the destructive one: an agent choosing either option from that sentence has a substantial chance of shipping a silent referential-integrity break, and the sentence's own framing — narrowed, with the general invariant retired — makes the weakening sound like tidiness. The accepted resolutions are the census connection (preferred) or the named refusal (fallback), both recorded in the reap row. | **Editing the comment during this pass** (rejected: the security DRI's mandate is this ticket, and `store.go` carries a concurrent lane's diff per Plan 4's record; a foreign edit to another lane's file inside the same Plan 4 turn is how two lanes end up owning one line). **Recording nothing because the comment already documents the gap** (rejected: it documents the gap and simultaneously supplies the wrong remedy; silence there reads as endorsement of both options). **Recording it as a live blocking defect in the seeder** (rejected: it is a documentation hazard on correct current behaviour, not a live defect — nothing is wrong today, because the statement is unscoped and loudly red rather than quietly wrong). |
| 2026-09-28 | **THREE ITEMS REQUIRE THE USER'S CALL, not the security DRI's — recorded as open decisions with a recommendation on each, and deliberately NOT recorded as rulings.** | These are the points where the security answer and the operational answer diverge, and where proceeding on the security answer alone would either expand a privilege surface or foreclose a tool the business needs. **(1) Is the PII backfill a ONE-SHOT that may be re-expressed per-tenant, or a REPEATABLE runbook that requires a whole-table-visible ops credential?** *Recommendation: the one-shot, re-expressed per-tenant.* E9 and E10 measure the loop as available today with the write set preserved exactly and no new privilege, and the capability already exists in the code. But if ops needs a repeatable all-tenant backfill, the answer is a sanctioned whole-table-visible role — a real grants decision with its own blast radius, to be argued and owned on its own rather than inherited from a role-swap ticket. **(2) May the B1-admin mechanism remain a SELF-ASSERTABLE GUC?** E3 measures that the role sets the flag for itself, so the B1 arm is a data-visibility mode rather than an authorization check, and this ticket's swap makes it live for the first time. *Recommendation: no — require a DB-verified principal in the policy, which is escalation sub-item #1.* But replacing the flag with a verified-principal conjunct changes B1-admin behaviour platform-wide, so it is an architecture decision with an owner, not a policy tweak this ticket may make. **(3) May dev keep a superuser at all?** Already an open question in this ticket's Risks. *This ruling adds a dependency to it:* the seeder's census connection (the preferred reap form) and any census-class assertion need a whole-table-visible role, and on a **zero-superuser** dev venue that role must be a sanctioned `BYPASSRLS` role — a real grants decision that interacts directly with (2), because (2)'s answer determines whether a whole-table-visible credential can be scoped to one role without becoming the request-path bypass. | **Deciding all three as the security DRI** (rejected: (1) is a tool-shape and ops-ownership decision, (2) is an architecture decision with platform-wide behaviour change, (3) is a venue-policy decision already flagged as the user's — each has a legitimate answer the other way, and none of the three is derivable from the measurements). **Leaving them unrecorded until asked** (rejected: (3) is already an open Risk and (1) blocks completion of Plan 4's `cmd/backfill-pii` leg; an unrecorded open decision is decided by whoever happens to implement next). **Deciding (1) as a per-tenant loop unilaterally** (rejected: if ops genuinely needs a repeatable all-tenant capability, a per-tenant loop is a workaround that will be outgrown into a re-granted bypass, which is worse than asking now). |
| 2026-09-28 | **The seeder's orphan reap takes form (2) — the NAMED REFUSAL — and form (1) is recorded as an OPEN DEPENDENCY on the user's grants decision, not as an implementation detail. The destructive option in the in-code comment is STRICKEN BY NAME.** | The contract stays verbatim and the **reach** is made explicit, which is the ruling's own shape: `store.go`'s interface doc (`:44-50`) and the method doc (`:284-289`) now say the reach is a property this code checks rather than one inherited from whichever connection answers, and a new `requireWholeTableCensus(ctx, slug)` (`:306-311`, `:412-453`) runs **before the first destructive step**, so a refused `--clean` is a no-op rather than a half-cleaned tenant with the reap missing. Three refusals, all computed from **measured** `coredb.CheckRLSVenueFor` values: venue unprobeable, census table absent, policy evaluated. `reapCensusTable = "public.memberships"` (`:406-410`) names the one table, so widening the census is a deliberate edit to a constant rather than a search. `000003_rbac_membership.up.sql:180-190` is cited as the **in-repo statement** of the missing FK and `pg_constraint` as its measurement. **Why form (1) is NOT taken now, recorded as a dependency in its own right:** it needs the census credential's **configuration surface** — a `--census-dsn` flag, a `CSPRNG_CENSUS_DSN` env var, or a new `internal/config` key — *and* a decision on whether it is a **distinct** credential, which is the whole substance: on today's dev venue the app DSN **is** the `csprng` superuser, so a census handle fed from it would be unfalsifiable (always present, never proving anything). That is exactly the grants decision the security DRI booked as **the user's call** ("may dev keep a superuser"), so implementing form (1) unilaterally would pre-decide it. Form (1) drops into the existing `Census == nil && enforced` branch the moment it is provisioned. **Net behaviour:** on the dev venue (superuser) the reap runs exactly as before; on an enforced venue `CleanTenant` refuses up front instead of `42704`ing at the last statement. | **Form (1) implemented now** (rejected: it requires a configuration surface this file does not own and a distinctness decision that is the user's; shipping a census handle fed from the app superuser DSN would produce a control that can never fail). **Narrowing the contract to "no membership in THIS tenant"** (rejected and now **struck by name in the comment at `:339-395`**: `memberships` has no FK on `user_id`, so this deletes a `public.users` row another tenant's membership still names and nothing complains — a silent referential break that **inverts** the invariant the docstring makes. The old comment offered it as one of two safe-looking exits, which is why it is struck rather than merely omitted). **B1 scope for the reap** (rejected: vacuous on this table — the policy never reads `app.is_b1_admin`, the subquery returns the empty set, `id NOT IN ()` is true for every candidate, and the reap deletes **all** of them). **Refusing only on an unqualified venue** (rejected: refuses on every venue, including the dev one where the reach is genuinely available and the contract holds as written). |
| 2026-09-28 | **The reap's refusal is computed from MEASURED venue values and PostgreSQL's own conditions — it does NOT quote `RLSVenue.Reasons()`, and the refusal reports facts rather than a verdict.** | `reapVenuePosture` / `membershipsPolicyEvaluated` (`store.go:456-521`) restate the conditions PostgreSQL itself applies — role, `rolsuper`, `rolbypassrls`, the census table's `relowner`, whether RLS is **enabled and forced** on that table — and the gate decides on those measurements. The code note at `:456-468` records the load-bearing reason: for a **NON-OWNER** it is `FORCE` that makes the policy apply, not the owner's own reach, so the guard's reason text (`NotOwned` phrasing, `FORCE` semantics) is written for the owner case and would put **off-topic evidence** into a refusal whose whole value is that an operator can act on it. A refusal that quotes another component's verdict is a refusal that goes stale when that component's wording changes, and an operator who reads a wrong-sounding reason stops trusting the refusal. | **Pasting `venue.Reasons()` into the refusal** (rejected: off-topic for a non-OWNER, and it makes the refusal's correctness depend on another package's prose — see the `NotOwned` wording finding recorded below). **Deciding the gate from the venue's `Qualified()` boolean** (rejected: too coarse — it measures the venue, not whether *this* table's policy is evaluated *for this* connection, so it would refuse on a venue where the census table has no policy at all). **Matching on role or table-owner strings** (rejected: a name is an identity, not a measurement; the same role on a policy-less table must not refuse). |
| 2026-09-28 | **The `memberships` census instrument gets its OWN real-DB fixture, because at `:446` the table is never created — so the ruling's mutation M-a1 is UNOBSERVABLE there, and that is recorded rather than papered over.** | `tenant_identity_bun_integration_test.go:444-496` now calls `censusSharedMemberships(t, ctx, s.Platform, []uuid.UUID{tenant.Channel.TenantID}, ident.UserID, uuid.Nil)` + `assertCensusClean`, and the comment records the accepted shape, both rejected scopes, and — the honest part — that `openScratchTenantDB` creates `public.users` + `public.tenants` and applies only `000026`, so **this fixture never creates `public.memberships`**, and the census therefore takes its `does not exist` branch, which is a proof for **that path only, not a policy measurement**. That branch is now emitted as a `t.Logf` so it is **visible in output** rather than existing only in prose, because a labelled-but-invisible branch is one line of reading away from being read as a pass. **The consequence is accepted rather than worked around:** the literal M-a1 (reintroduce a `memberships` write into the accept path at the fixture's own tenant) cannot be observed at `:446` at all, which is why the instrument carries its own fixture in a new file — `internal/authz/memberships_census_bun_integration_test.go` — where M-a1 **is** covered in-test (the census must return `TargetRows == 1` once a grant is written, in the same test). A ruling whose falsifiability lives in a different fixture than its call site is still falsifiable; a ruling with no falsifiability is not, and the alternative was a test that could not fail for the right reason. | **Proving M-a1 at `:446` itself** (rejected: impossible without making the accept-path fixture chain-built, which is a harness change belonging to the harness's owner and would import O3 into this item). **Leaving the absent-table branch as a silent pass** (rejected: it is indistinguishable from a measured zero in the output, which is precisely the reading the amendment exists to prevent). **Keeping the single unscoped `SELECT count(*)`** (rejected: inexpressible on an enforcing venue, and it is the statement the whole ruling was about). **Proving the census's non-vacuity from a real-DB test that does not also pin the denominator** (rejected: the pinned denominator is what makes the per-tenant loop a restatement rather than a narrowing, and the mutation that grows the fixture's tenant set is the one that would silently reopen the hole). |
| 2026-09-28 | **`cmd/backfill-pii`'s `invitations` legs become the sanctioned PER-TENANT LOOP — the refusal's GROUND is kept, its resolution is replaced — and the `users` leg is left unscoped with its statement text BYTE-UNCHANGED.** | The comment at `main.go:263-303` becomes "RE-EXPRESSED AS A PER-TENANT LOOP" and **keeps the refusal's ground** rather than deleting it: no B1 arm, 0 of 170, and an unscoped read `42704`s **even with a non-empty result set**. What replaces it is `listBackfillTenants` (`:383-410`, an unscoped read of `public.tenants`, which carries no policy — and which **refuses a `uuid.Nil` tenant id**, because a nil scope would silently under-count and under-write), `invitationLeg` (`:413-449`) carrying **literal SQL per leg** with no interpolation, with **both** the candidate SELECT and the write carrying the `tenant_id` predicate — the same boundary twice, so a candidate that escaped the read would also be refused by the write — and `scopedInvitationCandidates` / `scopedInvitationWrite` (`:456-520`) both under `withRLSScope(tenantID, false)`. The loop (`:333-378`) buffers candidates in **one** scoped tx, does each Transit round trip **outside every tx**, and writes in **its own** scoped tx, summing `RowsAffected`. The exactness argument is in the comment: `tenant_id` NOT NULL + FK ⇒ the union over tenants is the whole table, so the loop is a **restatement**, not a narrowing. `users` is left unscoped **on purpose** and with its text byte-unchanged, because it has no tenant predicate to scope by and the file header now states the two scopes in use so a future reader is not left to infer them. | **Scoping the legs with `b1Scope()`** (rejected: the mutation is on record — `InvitationsScanned=0 InvitationsUpdated=0, want 3/3`, i.e. the `invitations=0/0` **false success** made visible, plus `writes = 0, want one per candidate (3)` and an `is_b1_admin="false"` pin). **A stale or hard-coded tenant list** (rejected: the mutation is on record — `InvitationsScanned=2 InvitationsUpdated=2, want 3/3` and `candidate SELECTs = 1, want one per enumerated tenant (2)`; a backfill that processes a remembered subset is the exact failure a one-shot operator tool must not have). **A whole-table-visible ops credential for a repeatable all-tenant run** (rejected as **riding in on this ticket**: it is the user's open decision #1, it is a real grants decision with its own blast radius, and a repeatable tool is a different deliverable from a one-shot). **Scoping the `users` leg too** (rejected: no tenant predicate exists on it; a scope there would be a no-op that reads as a fix). |
| 2026-09-28 | **The backfill's row count is re-anchored as "170 rows across 117 tenants, measured as `csprng_rls_test` on 2026-09-28" — this DISCHARGES the 2026-09-28 measurement-drift note above, and the anchor is a measurement + role + date rather than a bare integer.** | That note recorded that the accepted-refusal comment's `163` had drifted to `170` and asked for the correction to be made in the shape "a measurement and a role, not a bare number", at the next legitimate touch of the file. This pass is that touch: the `invitations` legs were being re-expressed anyway, and a refusal comment whose stated facts are stale is the comment that stops being trusted. The anchor names the **role** it was measured under and the **date** it was measured on, so the next reader can tell a stale count from a wrong one, and the comment says in its own text that the figure is a venue artifact that will drift again. | **Leaving the count alone** (rejected: the note would have no landing point, and the drift is already on record as a fact about the venue). **Rewriting it as a bare `170`** (rejected: that is the same defect the note named — a number with nothing anchoring it). **Correcting it to today's count and calling the drift closed** (rejected: the table is live; a correction that asserts permanence is a correction that will be wrong again). |
| 2026-09-28 | **The venue for this pass is a PRIVATE SCRATCH `DATABASE` PER TEST against the dev server — not a private throwaway cluster — because this machine has no PostgreSQL server binaries at all.** | Measured: `initdb`, `pg_ctl` and `postgres` are all **absent**; only the client tools `psql` and `pg_isready` are installed. The private-cluster convention used earlier in this ticket's Plan 1 (port 55432) is therefore unavailable **on this host**, and a fallback that quietly reuses a shared database would put every destructive test — including the reap, which deletes rows — into the same namespace. Per test, `TEMPLATE template0 ENCODING 'UTF8'`, dropped in `t.Cleanup`: the isolation unit for RLS is the **database** (policies and roles are per-database), and a private one gives a venue where the enforced role's grants exist **only** inside a database that is then destroyed. **Teardown verified after the run:** `select datname … like 'csprng_tkt%'` returns nothing (only the pre-existing `csprngtest` / `csprngtest_app`); the cluster role set is **unchanged** — `csprng` (`rolsuper=t`), `csprng_rls_test` (`f/f/f`), `csprngtest_app` (`f/f/t`), no role created or altered; and the dev database shows **0** dangling memberships and `max(granted_at) = 2026-09-23`, i.e. the runs wrote nothing there. The **`csprng` database was never a target** — not a schema, not a row, not a role. | **A private throwaway cluster on port 55441** (rejected: not possible — no server binaries on this host; the port convention exists but the server does not). **Using the dev `csprng` database as the target** (rejected: it is the live dev dataset, and the reap's statement is destructive by construction). **One shared scratch database per package** (rejected: tests within a package run in the same process and a shared database makes one test's grants visible to another's census, which is exactly the vacuity this work is about). **Recording the run as unverified for lack of a private cluster** (rejected: the isolation unit here is the database, and a private one is available). |
| 2026-09-28 | **The amended AC 4's pass bar is NOT met, its box stays UNCHECKED, and the bar is amended again to state the `internal/seed` package's new live-DB precondition — because a pass bar that cannot be run honestly is the defect this ticket exists to prevent.** | The bar requires **zero `42704` on set (i)** — met: 0 occurrences across all four packages, 0 skips — **and a NAMED LOUD FAILURE on set (ii)**. Set (ii) is the problem: both members have been **re-expressed**, and what remains is `internal/db`'s own isolation suite, whose 6 unscoped seeds are **TKT-194's closure edit** (landing separately) and whose venue is blocked by a committed-migration defect with **no owner** (O3). So the accepted-refusal set is now effectively **empty** except for items blocked elsewhere, and a bar written as "a named loud failure on set (ii)" has nothing left to point at — which means either the bar passes vacuously or it must be restated. **It is not passed, and it is not rewritten to pass.** The honest state is recorded instead: the scoped set is green and the refusal set is discharged, but the AC's own precondition (a **chain-built scratch** venue) does not exist yet. **The precondition is also newly load-bearing:** `internal/seed` now requires a **local PostgreSQL** under the repo's live-suite contract ("loud failure, never a skip"), which **changes what `go test ./internal/seed/` does on a machine without a database** — it now fails rather than passing vacuously — and the bar must say so, or a reader will run it on a bare CI box, get a red, and read the red as a regression in the isolation work. | **Checking AC 4 on the scoped set alone** (rejected: the AC's own second clause is unmet and its venue precondition does not exist; a box checked on half a bar is the "control that reports a state it never exercised" class this ruling names). **Rewriting the bar so set (ii) is satisfied by its own absence** (rejected: a bar satisfied by having nothing to check is a bar that will stay green if set (ii) is ever re-populated). **Deleting set (ii) now that both items are re-expressed** (rejected: the reap's form (1) is an open dependency, and deleting the clause would retire a requirement that is merely **un-provisioned**, not met). |
| 2026-09-28 | **The seeder fixture applies `000003`'s users shape and the resulting `42703` is recorded IN THE TEST HEADER as a pre-existing, separate open item — so a green here is not read as "the reap works on a current chain".** | The reap's predicate is `email LIKE 'seed-<slug>-%'` and **`000014` dropped `public.users.email`**, so on a chain-built **post-`000014`** venue that statement is a **`42703`** (undefined column) — loudly, and **before** this guard it was a `42704`. The fixture therefore applies `000003`'s shape, and what these tests prove is the reap's **reach contract** (cross-tenant, and the refusal where reach is impossible), not the post-`000014` column set. This is a pre-existing defect with its own owner and it is **not** fixed here: `000014` is TKT-194's Plan 3 file, currently untracked, and this work must not touch it. The limit is written into the file header rather than left for a reader to infer, because a green on a post-`000014` claim is exactly the substitution this ticket's whole evidence discipline exists to prevent. | **Applying the full chain to the fixture** (rejected: `000014` is another lane's in-flight file, and O3 still blocks a clean chain build). **Fixing the predicate to drop `email`** (rejected: changes what the reap matches — a seed user's identity predicate — which is a seeder semantics decision and would silently alter which users are reaped). **Leaving the limitation out of the file** (rejected: an unstated venue limit is indistinguishable from coverage). |
| 2026-09-28 | **FOUR WITNESS LIMITS are recorded rather than resolved, because a test that proves less than it appears to must say so in the file.** | **(i)** The hermetic backfill witness sees **which statements and in what order**; it cannot see a policy, so it can never prove the scope **filters** — which is why the live tests exist rather than being redundant. **(ii)** The live backfill test's real `backfillInvitations` uses a **faked Transit**, so it proves reach, ordering and accounting, and **not** digests — a run that computed the wrong blind index would pass it. **(iii)** The census at `:446` **cannot distinguish "no shared row" from "no table"**; that branch is a proof for the absent-table path only, and the instrument's real proof lives in its own fixture. **(iv)** The seeder fixture's `42703` post-`000014` (previous row). All four are stated because each is a place where a future reader could otherwise take a green as more than it is, and the cost of stating a limit is a paragraph while the cost of leaving it implicit is a wrong conclusion drawn from a passing test. | **Strengthening the hermetic witness to assert filtering** (rejected: it has no database — the assertion would be a comment with an `if`). **Using a real Transit service in the live test** (rejected: it needs an OpenBao instance and a live key, which makes the test an integration-with-a-dependency test rather than a scope test; the digest is `internal/authz`'s and `backfillOpaqueRecords`' subject, not this one's). **Collapsing (iii) into a pass** (rejected: the branch is a real, distinct code path and labelling it is one line). |
| 2026-09-28 | **`RLSVenue.Reasons()`'s `NotOwned` wording is a WORDING FINDING for TKT-194's owner and is NOT fixed here — `internal/db` is that surface and it has already landed.** | The reap's guard reads **measured** venue values, and building that guard surfaced a fact about the surface it reads: for a **NON-OWNER**, `FORCE` is what makes the policy apply — the owner's own reach is governed by `FORCE`'s absence — so a reason string framed around `NotOwned` is describing a different situation from the one a non-owner caller is in. The refusal therefore does not quote it (previous row), and the wording is recorded as a finding rather than corrected, for two reasons: `internal/db` has already landed (it is not this pass's file, and the same coordination ground that kept the policy diff in TKT-129's history applies to a committed `internal/db` surface), and the wording is **not wrong**, only off-topic at the call site — which is a reader's problem, so it belongs with the owner of the reader. | **Editing `internal/db` from this pass** (rejected: another lane's landed surface, and the DRI's mandate on this pass is this ticket's Plan 4; a foreign edit inside the same turn is how two lanes end up owning one line). **Patching the refusal to special-case the wording** (rejected: the refusal would then be correct only while the other package's prose is unchanged). **Recording nothing** (rejected: it is a live misreading waiting to happen at the next non-owner call site). |
| 2026-10-06 | **C2 mirror row for the TKT-128:249 acceptance — filed LATE, as a recorded late satisfaction, NOT as a contemporaneous one.** `000014_pii_column_cleanup` landed at commit `361d94e8` on 2026-10-06 in its ACCEPTED (GUC-prefix-amended) shape: up-file = pin `1a4849fcdfd0c30cfd8186ee75f2a8c9c720685d9570c9eda0cb86d0ea70f483` (87 lines) plus the accepted 14-line insertion, down-file byte-identical to pin `c11f0508…`. Condition C2 required this row to be filed BEFORE landing; it was NOT — this ticket's decision log ended at 2026-09-28 when the landing proceeded, and this row is filed at TKT-231 close-out, after the fact. The landing proceeded under the user's explicit ruling ("land … only in its ACCEPTED shape"). | The gap is recorded as a gap rather than papered over: C2 was the **only** one of C1–C4 not satisfied at the moment of landing, and its deferral carried **no technical risk** because every other condition was already met and PROVEN against the file while it was in place. **C1** — the WHY comment is present in committed `000014.up.sql:20-30` naming `42704`, `FORCE-RLS`, `TKT-196` and `TKT-128`, and the two `set_config` lines are byte-verbatim to the pattern source `000027:56-57` (`diff` exit 0). **C3** — a fresh-build proof was re-taken post-landing on a NEW GUC-preset-less venue with an independent negative control (amended chain exit 0, 30 ledger rows, max id 30 / max name `000030`; the bare 87-line pin reconstruction exits 1 at `SQLSTATE 42704` with the ledger stopped at 13 rows and 000014 ABSENT), never on the patched-tree scratch copy. **C4** — the landing is its own atomic commit owning only the two 000014 files. C2 is the only condition about RECORD-KEEPING rather than about the artefact's correctness, so while the file was provably correct in its committed form an unfiled mirror row could not have changed a byte of it, could not have invalidated C1/C3/C4, and could not have caused a bad fresh build. Filing it late therefore satisfies C2's substance — the mirror exists, and the reasoning that accompanied the deferred condition is on record — while leaving the fact of the deferral visible. What a late filing cannot repair is the ORDERING C2 asked for, which is why it is labelled late here and in TKT-231 rather than presented as pre-landing. | Filing it now with a backdated or undated row (rejected: the append-only rule forbids rewriting history, and the whole point of the condition is that a reader can tell WHEN a condition was satisfied — presenting a late filing as a pre-landing one would destroy exactly the traceability C2 exists to provide); rewording or reordering this ticket's existing 2026-09-28 rows to mention the landing (rejected: decision logs are append-only; existing rows are never reworded, reordered or deleted); amending or un-landing `361d94e8` so the ordering matches (rejected: the bytes are proven correct by the strip-to-pin proof — rewriting a correct landed artefact to satisfy a bookkeeping ordering would destroy real evidence to fix a paper gap); leaving C2 permanently unfiled and closing TKT-231 around it (rejected: a condition attached to an accepted-with-conditions landing that is never satisfied is a permanently dangling obligation, and the mirror is the cheapest possible artefact to produce) |

## Acceptance criteria

- [ ] **Backup first.** A `pg_dump` of the **current** dev dataset exists on disk **before any
      other change in this plan**, its path is recorded in Verification, and its row counts
      (110 tenants / 55 users / 53 memberships / 53 `opaque_records` / 163 invitations / 1
      `b1_admin` at the time of the dump) are recorded alongside it. A **restore rehearsal** is
      attempted and its outcome recorded — including, explicitly, whether TDE
      (`shared_preload_libraries = pg_tde`) prevents a plain restore and Percona tooling was
      required. Pass bar: the dump exists at a recorded path AND the rehearsal result (success
      **or** a named blocker) is written down. "We know the PVC is persistent" does not satisfy
      this AC.
- [ ] **Ledger prereq landed (TKT-174 step 1).** `cmd/migrate/migrate.go` passes
      `WithMarkAppliedOnSuccess(true)`, and a **deliberately failing** migration leaves **no** row
      in `schema_migrations` while the migrations after it do not run. Pass bar: the failing
      migration's name is absent from the ledger in the recorded output. Marked as TKT-174's
      commit SHA, not re-implemented here.
- [ ] **Chain statements are RLS-scoped.** `000014_pii_column_cleanup.up.sql:23` — and any other
      chain statement touching `public.memberships` / `public.invitations` /
      `public.opaque_records` — is prefixed with `set_config(…, true)` for **both** GUCs, the
      pattern `000027_opaque_records_demotion_erasure.up.sql:55-56` already uses. Pass bar: a
      **FRESH chain build completes 27/27** (every migration applied, in order) **with no ledger
      corruption**, and the §8 half-migrated shape is **absent**: `public.users.email` is gone
      **and** `email_lookup` is `NOT NULL`. The O3 scratch-only mechanical patch is used and no
      committed migration file is modified.
- [ ] **The enumerated unscoped statements are RLS-scoped — a THREE-WAY SPLIT, because two of
      them have no tenant context to be issued inside.** (Text amended 2026-09-28 by the security
      DRI: the previous wording was unsatisfiable and read green for an unrelated reason; old and
      new text are quoted verbatim in that day's Decision-log row, and this box is NOT checked.)
      (i) **Scoped:** every enumerated statement whose contract is satisfiable inside the tenant
      context it claims is issued inside it, exactly as before. (ii) **Accepted refusal, named by
      name:** every enumerated statement whose contract is **cross-tenant by construction** —
      `internal/authz/tenant_identity_bun_integration_test.go:446` (no shared B2 membership row
      anywhere) and `internal/seed/store.go:235` (the orphan reap, no membership ANYWHERE) — is
      EITHER re-expressed in the shape the security-DRI ruling of 2026-09-28 accepts, OR left
      loudly unscoped with a **recorded accepted refusal** naming why no scope exists. It is never
      satisfied by a vacuous B1 scope. (iii) **Pass bar:** on a **chain-built scratch** venue with
      a `NOSUPERUSER` non-`BYPASSRLS` owner and both GUCs set,
      `go test ./internal/db/ ./internal/authz/ ./internal/seed/ ./internal/server/ ./internal/journey/ ./cmd/backfill-pii/ -count=1`
      is green with **zero** `42704` on the named set (i) **and a named loud failure — not a skip,
      and not a zero-row success — on the named set (ii)**, proven **before** the swap so the swap
      day introduces no new red. The package list is **extended** to `internal/seed` and
      `cmd/backfill-pii`, and a **live-DB test is required** for the seeder's orphan reap and for
      the backfill's `invitations` legs: neither has one today, and without them this AC reads
      green on two of the six files it enumerates. The latent random-tenant-context insert at
      `internal/journey/store_bun_adapter_integration_test.go:69` is corrected. The two invariants
      behind set (ii) are **unproven, not retired**, until TKT-129 rules on the policy surface.
      **(Pass bar precondition added 2026-09-28 by the DRI, `devops-deploy`, after the Plan 4
      remainder; the box is still NOT checked, and no clause above was altered.)** The bar above now
      **REQUIRES A LOCAL POSTGRESQL**: `internal/seed` carries real-DB tests under the repo's
      live-suite contract ("loud failure, never a skip"), so `go test ./internal/seed/` **fails
      rather than skipping** on a machine without a database. That is the intended behaviour and it
      is a real change to what the command does, so it is stated here rather than left for the next
      reader to rediscover: a bare CI box will go **red** on that package, and the red means
      "precondition absent", **not** "an isolation regression". **`internal/seed` is NOT in the
      gate's green set until a chain-built scratch venue exists**, and the bar is **NOT met** as of
      2026-09-28: set (i) is green (0 `42704`, 0 skips across the four packages run), but set (ii)'s
      named loud failure has nothing left to point at because both its members are re-expressed, and
      what remains — `internal/db`'s own 6 unscoped seeds and an unowned committed-migration defect
      (O3) blocking its venue — belongs to TKT-194. See the Plan 4 REMAINDER entry in Verification.
- [ ] **The venue is proven by `CheckRLSVenue`, and wired.** On the dev venue,
      `apps/core/internal/db/rls.go:279` `CheckRLSVenue` returns a venue with
      `Qualified() == true`, and Verification records the role name, `rolsuper`, `rolbypassrls`
      and the `tableowner` of each protected table. It is then **wired at startup**: a Core boot
      against an unqualified venue fails loud rather than proceeding or skipping, and a test
      exercises **both** arms (qualified → pass, unqualified → error). Pass bar: the unqualified
      arm's test fails when the check is disabled (mutation evidence), i.e. the check is not
      decorative.
- [ ] **The RLS suite no longer skips on the isolation path, and a superuser venue REFUSES.**
      `go test ./internal/db/ -run 'TestRLS' -count=1` on the dev venue **executes** the three
      isolation tests (no `t.Skipf` on the isolation path), **and** a run forced onto a
      superuser connection is **observed to fail / refuse** — the refusal's output is pasted
      into Verification, not narrated. Pass bar: a narrated "the guard refuses" is explicitly
      insufficient (TKT-195 B4, `TKT-195:124`; TKT-194's split-AC **default** branch).
- [ ] **`CREATE DATABASE` still works, for both suites and for Temporal.** `CREATEDB` is
      asserted true on the app role (`rolcreatedb` in the recorded output), and
      `internal/authz/tenant_identity_bun_integration_test.go:106` and
      `internal/server/record_put_allowlist_integration_test.go:115` still pass — `CREATEDB` is an
      independent attribute that survives demotion, and this AC is where that claim is proven
      rather than assumed. Separately, Temporal's `job-schema-setup.yaml:32,34` Job is re-run and
      **completes**. Pass bar: both suites green **and** the Temporal Job's successful completion
      recorded.
- [ ] **The recorded probe shows cross-tenant reads 0, and the B1 read is taken on
      `public.opaque_records` — the ONE protected table whose policy carries a B1 arm.** (Text
      amended 2026-09-28 by the security DRI: a B1 read on `public.memberships` or
      `public.invitations` is 0 **by construction** and therefore vacuous, so the old wording
      permitted a green measured on a table where the arm provably does nothing; old and new text
      are quoted verbatim in that day's Decision-log row, and this box is NOT checked.) On the dev
      venue, with the connection role named and both GUCs set: a tenant-A-scoped read returns **0**
      tenant-B rows; and the B1 context (`app.is_b1_admin = true`) reads its expected row **on
      `public.opaque_records`**. The B1 read is **NOT** taken on `public.memberships` or
      `public.invitations`, which have no B1 arm (`000011:61-62`, `:94-95`) and where a B1 read is
      **0 by construction** — measured 0 of 53 and 0 of 170 — so a `want 1` there is unsatisfiable
      and a 0 there is vacuous. Pass bar: the numbers are in Verification with the role name
      attached; for **each of the three tables** the probe records **which scope is non-vacuous,
      with measured row counts in both directions** (a 0 alone is not evidence); and they are
      **labelled venue artifacts, not isolation evidence** (dev is AutoMigrate-built with no
      ledger; TKT-194's isolation proof lives on chain-built scratch). Note that AC 5's
      `CheckRLSVenue` is **not** a substitute for this: it measures role and table posture from
      `pg_roles` / `pg_class` only (`rls.go:318-323`) and by construction cannot detect scope
      vacuity.
- [ ] **Every client moved off the bootstrap role.** The app DSN, the ops DSNs, pgAdmin's
      `.pgpass`, and all ~19 sites that name the role now name the app role — **including
      `internal/db/rls_integration_test.go:37`**, the RLS suite's own DSN. Pass bar: a repo-wide
      search for the bootstrap role name returns only the **deliberate** ops references, the
      count is recorded, and each remaining hit is individually justified. Third-party grants
      (`csprng_rls_test`'s `arwdDxtm`) are re-granted to the app role and
      `ALTER DEFAULT PRIVILEGES` is re-declared for it (per-creating-role).
- [ ] **The durability artifact reproduces the role state.** The role's shape is declared in a
      **committed artifact**, and re-applying the PVC overlay **from scratch** yields
      `pg_roles` showing the app role `NOSUPERUSER` / `NOBYPASSRLS`. Pass bar: the re-apply was
      actually performed and the resulting `pg_roles` row is recorded; the artifact's path is
      recorded; and the drift detection is named. A declaration that was never re-applied does
      not satisfy this AC — the failure mode it exists to prevent is the one that only appears
      on a re-apply.
- [ ] **The rollback procedure is written AND rehearsed.** The procedure's output from a real
      rehearsal is in Verification, including the preconditions it needs (server stopped, shell
      access inside the Percona pod, `postgres --single`). Pass bar: a **rehearsal**, not a
      description. The `pg_authid` DML bypass is **not** part of the procedure — it is explicitly
      not recommended, and its absence is noted rather than left ambiguous.
- [ ] **Gates.** `gofmt -l` clean on every touched file; `go vet` clean on the touched packages;
      the scoped test runs above green. **Measurement caveat:** the whole-module lines
      (`go vet ./...`, `go test ./...`, coverage) are **deferred to TKT-195 B1**, because
      `internal/server` does not build at HEAD and takes those commands down with it. That is a
      measurement gate, not an ordering change.
- [ ] **Mutation evidence recorded (Backend-testing).** (Text amended 2026-09-28 by the security
      DRI: without a row for the accepted-refusal set, an absence-shaped pass bar is satisfied by
      statements that never execute; old and new text are quoted verbatim in that day's
      Decision-log row, and this box is NOT checked.) Each pin above is shown to be
      falsifiable, with the failing mutation named: dropping the `set_config` prefix from
      `000014` → the fresh build fails 27/27; removing the startup wiring of `CheckRLSVenue` →
      the unqualified-arm test fails; forcing a superuser connection → the RLS suite **refuses**
      rather than skipping; removing the app role from the DSN list → the RLS suite skips again
      and the recorded probe's numbers change; **and, for every statement in the recorded
      accepted-refusal set of AC 4(ii) — (a) the mutation that must make it FAIL LOUDLY is the
      REMOVAL of its recorded refusal, since a silent unscoped run is a failure and not a pass;
      and (b) the mutation that must make a SCOPED replacement fail is a vacuous-scope
      substitution — B1 scope at `uuid.Nil`, measured at 0 of 53 on `memberships` — which must be
      caught by that assertion's same-scope positive control rather than read as a zero.** Pass
      bar: mutation evidence is **observed output**, produced by the testing agent rather than the
      dev agent.
- [ ] **DRI acceptance.** `devops-deploy` accepts as DRI, verifying every AC above, all commits
      landed in their owners' commits (no batched cross-lane commit), and the **commit SHAs
      recorded in this ticket** — including TKT-174's mark-on-success SHA.

## Verification

Recorded by `devops-deploy` (DRI) on 2026-09-28. No AC is checked by this section; the
gates above remain the bar. Plan 4's entry was produced by a **concurrent `backend-dev`**
and is transcribed as reported, not re-run or re-derived here.

### Plan 1 — BACKUP: gate MET

**Dump on disk, outside the repository: `/tmp/opencode/tkt196-backup/`** (directory `0700`,
files `0600`), **624 KB** total. Six dumps plus a globals dump, named
`tkt196-20260928T010115-<db>.dump` for `csprng`, `csprngtest`, `csprngtest_app`, `postgres`,
`temporal`, `temporal_visibility`. **Zero stderr** on every one; all six parse via
`pg_restore --list` (757 TOC entries for `csprng`).

**Row counts** — full TSV at `row-counts-SOURCE.tsv`, **241 tables**:

| database | tables | non-empty | total rows |
| -------- | ------ | ---------- | ---------- |
| `csprng` | 199 | 14 | 545 |
| `csprngtest` | 5 | 0 | 0 |
| `temporal` | 34 | 16 | 1036 |
| `temporal_visibility` | 3 | 3 | 38 |

Protected tables **match the AC exactly**: `tenants` 110 · `users` 55 · `memberships` 53 ·
`opaque_records` 53 · `invitations` 163 · `b1_admins` 1 · `idempotency_records` 83 ·
`bun_migrations` 20; plus 185 tenant-schema tables across 13 schemas (5 non-empty);
**3 tables with RLS enabled AND forced**.

**`temporal` + `temporal_visibility` were included** because their **contents are not
regenerable** (30 workflow executions, 316 history nodes, 386 task queues) even though their
schema is — a dump covering 6 of 8 databases would leave a hole in the floor Plan 1 exists
to provide.

**`globals.sql` contains the SCRAM-SHA-256 verifier for `csprng` — credential-equivalent.** It
is `0600` and outside the repo and must **NEVER** be committed or pasted into a ticket. It is
the load-bearing artifact for this ticket specifically: per-database `pg_dump` does not
capture `pg_roles`.

**TDE is NOT a blocker: the library is loaded but was never enabled.**
`shared_preload_libraries = pg_tde` confirmed, but the **`pg_tde` extension is not installed
in any of the 6 databases** (only `plpgsql`, plus `btree_gin` in `temporal_visibility`),
`pg_tde.enforce_encryption = off`, `pg_tde.wal_encrypt = off`, and zero relations match
`%tde%`. The `pg_tde.on=1` server arg is a loaded library with nothing configured. The dump
is plain human-readable SQL (verified by reading `COPY public.tenants` rows out of the
archive in cleartext). **No Percona tooling is needed to dump or restore.** Logical reason: a
storage-layer cipher never blocks a logical dump — it would only have put plaintext in the
archive, a concern to note in a backup runbook if TDE is ever switched on.

**Restore rehearsal performed TWICE, both passed.** Target deliberately hostile: a stock
PostgreSQL 18.6 cluster with `initdb -U csprng` (so `csprng` is OID 10 exactly as on dev) and
`shared_preload_libraries=''` (no `pg_tde` at all).

- **Pass 1** (schema + data, `-j 4`): all 6 restored, **0 errors, 0.42s total**, 241/241 table
  counts identical, RLS posture survived (3 `relrowsecurity`, 3 `relforcerowsecurity`),
  `btree_gin 1.3` restored.
- **Pass 2** (re-run at higher fidelity **without** `--no-owner --no-privileges`, because the
  change this ticket makes **is** an ownership change): **ownership identical across all 241
  tables** (sole owner `csprng`), role attributes identical, **ACLs identical — 1484
  `role_table_grants` rows on both sides**, including `csprng_rls_test`'s `arwdDxtm` on the
  three protected tables.

The only error in either pass: `ERROR: role "csprng" already exists` from globals, because
`initdb` already made it the bootstrap superuser — benign, and it is the genuine recovery
sequence.

**Rollback story, including its limits.** The dump rolls back to the exact schema, data, role
attributes and ACLs of dev as of **2026-09-28 01:01 local**, restorable onto any stock
PostgreSQL >= 18.4 in under a second, proven twice; the 241 table counts are the verifiable
restore target. It does **NOT**:

1. undo a wrong `REASSIGN OWNED` in place — restore is a whole-cluster replace into a fresh
   cluster, not an in-place repair; in-place recovery is `REASSIGN OWNED` reversed, which is
   not mechanical, and `template0` / `template1` are the named hazard;
2. undo the role's own attributes in place — repair is `ALTER ROLE` as the still-superuser
   `csprng`, which the Decision log deliberately retains;
3. restore a chain-built venue — dev has 20 `*_public_auto` rows and no `schema_migrations`,
   so a restore reproduces the AutoMigrate-built state and disqualifies itself as close-grade
   evidence;
4. cover anything created after 01:01 — re-take post-swap.

**Dev untouched:** all 241 row counts identical before the dump and after both rehearsals,
role attributes unchanged, no restart (`pg_postmaster_start_time` unchanged). Throwaway torn
down (server stopped, port 55432 closed, data dir removed). Repo: zero writes.

### Plan 5 — reconnaissance only (read-only; the artifact is NOT yet written)

**The open question is now answered with evidence: the image honours init scripts.**
`/entrypoint.sh` line 306 runs `docker_process_init_files /docker-entrypoint-initdb.d/*`
inside the empty-PGDATA branch (lines 292-311), and that directory is empty in the live pod
(which is what made it look inert) and is mountable (`0777 postgres:postgres`); PID 1 is
`postgres` because the entrypoint `exec`s it after init.

**Two layers, because one mechanism cannot cover both cases.**

- **L1 (durability — the failure mode this ticket names):** a ConfigMap-mounted `*.sql` init
  script. New `infrastructure/kustomize/infra/percona/role-init.sql` + ConfigMap added to
  `infrastructure/kustomize/infra/kustomization.yaml:16-25`, mounted **by `subPath`** at
  `/docker-entrypoint-initdb.d/10-app-role.sql` via a `volumes:` / `volumeMounts:` entry on
  the postgres container (`deployment.yaml:94-107`), so the image's own directory is
  shadowed-over rather than replaced. `*.sql` not `*.sh`, because `docker_process_init_files`
  runs `.sql` via `psql -v ON_ERROR_STOP=1` (fail-loud, no chmod needed) and a
  non-executable `.sh` would be **sourced** not run. L1 is the only mechanism coupled to
  `initdb` itself, so it fires on exactly the from-scratch re-apply that silently re-creates a
  superuser, atomically with that `initdb` before anything can connect. **Its limit:** it runs
  only on empty PGDATA, and against a temp server where `temporal` / `temporal_visibility` do
  not exist yet — so L1 may declare the **role** (cluster-scoped, fine) but **cannot** do the
  per-database `REASSIGN OWNED` for the Temporal DBs.
- **L2 (live re-assertion + drift):** a new step in `infrastructure/scripts/setup-local.sh`
  **after step 6** (`setup-local.sh:212-213`, the first point where the postgres Deployment
  exists), waiting on readiness and running the same idempotent SQL; optionally a Job beside
  `job-schema-setup.yaml` (the repo's established SQL-running convention).

Mechanism comparison — init script survives from-scratch re-apply **only**; `setup-local.sh`
step survives from-scratch re-apply and re-asserts live but is not invoked on `tilt up`; a
Tilt-managed Job is recreated on `tilt up` but `ttlSecondsAfterFinished: 300` makes re-runs
time-dependent, and anything in the Tilt-managed `infra/` set is deleted by `tilt down`. **A
Job alone was rejected as not a guarantee.**

**Drift detection, three layers, and a trap.** (1) **Primary: the app boot check** —
`CheckRLSVenue` (`apps/core/internal/db/rls.go:279`) wired at startup, which is the detector
that actually protects the isolation claim; the durability artifact and the drift detector are
the same subsystem, so do not land one and call it done. (2) **Ops:**
`infrastructure/scripts/postgres-role-status.sh`, read-only, matching the existing
`openbao-status.sh` convention, wired as a Tilt `local_resource` next to `openbao-token`
(`Tiltfile:62`) so the Tilt UI goes red on drift. (3) **CI:** a `pg_roles` assertion in a
preflight step. **The trap:** per the Decision log `csprng` **stays** superuser for ops, so a
naive "does a superuser exist" check is **permanently red by design** and would train
everyone to ignore it — drift detection must assert the **app** role's attributes
(`rolsuper=f` AND `rolbypassrls` AND `rolcreatedb`) and the `relowner` of the three protected
tables, never the absence of a superuser.

**Two facts that make Plan 6 cheaper than feared:** the pgAdmin `.pgpass` is a **committed
plain manifest** (`pgadmin/deployment.yaml:37`, hardcoded host/port/`csprng`/`csprng-dev`) — a
one-line edit, no Secret plumbing; and the ticket's "~19 sites" client count is a **measured
23 files** matching `csprng-dev`, of which 4 are docs/tickets and some are legitimate
deliberate ops references.

### Plan 4 — PARTIAL (recorded by a concurrent `backend-dev`; transcribed as reported)

**Done — five items:**

1. **`internal/seed/store.go`** — `insertSeedRows` gained a `tenantID` param, Non-Nil routed
   through `RunInTxWithRLS` with the GUCs as the tx's first statement, two new pre-flight
   refusals (no scope on ctx; ctx scope != claimed tenant); `InsertMemberships` is now
   `(ctx, tenantID, memberships)` and rejects any row whose `TenantID != tenantID` in Go,
   because such a row is a `42501` on an enforced venue and a silent land on a bypassed one;
   the `CleanTenant` memberships DELETE is inside `RunInTxWithRLS` under the tenant scope with
   a new `uuid.Nil` refusal (a Nil scope is legal input to `SetRLSInTx`, would match nothing,
   and would still report success). A count assertion was **deliberately NOT made** — a
   re-run on a clean tenant legitimately deletes 0, `CleanTenant` returns only `error` and
   `Summary` has no clean-count field.
2. **`journey/store_bun_adapter_integration_test.go:69`** — context changed from a random
   `uuid.New()` to `testTenantID`; this removed the tree's only genuine `42501` site.
3. **`server/record_put_allowlist_integration_test.go:279,298,308`** — all three now go through
   a new `allowlistB1Scope(ctx)` (`uuid.Nil, true`) via `RunInTxWithRLS`; B1 is correct because
   `opaque_records` is the one protected table whose policy **has** a B1 arm
   (`000011:131-135`) so the scope is non-vacuous, and a tenant scope would hide any row a bug
   attached to a real tenant — the property the by-name absence assertion exists to protect.
   Also tightened `:298` so only `sql.ErrNoRows` reads as "absent" (previously ANY error,
   including a 42704, read as proof of absence).
4. **`cmd/backfill-pii/main.go`** — the two `opaque_records` statements (`:326, :371`) scoped as
   B1 in scoped transactions, with a new `withRLSScope` / `rlsScopeSQL` mirroring `SetRLSInTx`
   statement-for-statement (this CLI is `database/sql`), candidates buffered inside the scoped
   tx so no tx is held across a Transit round-trip; **TKT-192's fence left byte-identical and
   its pin re-verified to still fail** (mutated to confirm, then restored byte-for-byte). The
   four `invitations` statements (`:173, :200, :229, :267`) were left unscoped as an
   **accepted refusal** recorded in-code, because they need all-tenant visibility and
   `invitations`' policy has **no B1 arm**, so no scope both runs them and preserves their
   meaning — scoping them would print `invitations=0/0` and exit 0, a false success.

**STOPPED, pending a ruling — two items:** `authz/tenant_identity_bun_integration_test.go:446`
and the `seed:235` orphan reap, both with the gap recorded in-code. **The reason is the
load-bearing finding of this turn: `public.memberships` has NO cross-tenant arm — B1 scope
returns 0 against 53 rows, measured.** So a genuinely global "no shared B2 row anywhere" count,
and an orphan-reap contract of "no membership ANYWHERE", are both **silently wrong**: tenant
scope passes on the very defect the assertion exists to catch, and B1 scope is vacuous and
unsatisfiable. Neither was shipped as a vacuous green. Escalated as a **ruling request to
TKT-129** (policy surface) rather than fixed here.

**Also measured, correcting two premises:** 42704 is confirmed on **all three** protected
tables when unscoped; and the candidate SELECT's result set being 0 rows does **NOT** buy a
free refusal — the policy qual is evaluated **per physical row**, so an empty write set still
42704s (a hard `os.Exit(1)`, not a clean refusal), while the same statement B1-scoped returns
0 cleanly. And `internal/server` is **not** HEAD-red in the way this ticket's Background
assumed: HEAD does not build (missing generated `grpc/pb/.../tenant/v1`), but the working tree
**does** build because of another lane's untracked availability files — so the package could
be vetted and tested.

**Verification:** `gofmt` empty on 8 touched files; `go vet` exit 0 for 6 packages;
`internal/seed` 34 PASS, `internal/journey` 82, `internal/authz` 332, `cmd/backfill-pii` 6,
`cmd/admin` 22, all 0 FAIL. `internal/server`: 246 PASS / 8 failing top-level tests, all
**pre-existing and proven so** by reverting only their file to HEAD and re-running (identical
failure set) — they live in `record_grpc_test.go`, `enrollment_pii_test.go`,
`tenant_channel_wire_test.go`. One test passed live against a real scratch DB (0.72s).

**Not verified, and stated as such:** no chain-built venue (O3 still blocks the chain build),
and the live suites create their tables from Bun models so they have no RLS at all — the
scopes are correct by the separate raw-SQL measurement, not by those tests exercising
policies.

### Security DRI ruling pass (2026-09-28) — read-only; the venue is unchanged

Recorded by the **security DRI** (agent, `security`) in answer to the STOPPED-items escalation
above. Read-only or rolled back throughout; **no migration, no policy, no role and no file in
`apps/` was changed by this pass.** The DSN role was `csprng_rls_test`
(`NOSUPERUSER`, `rolbypassrls = f`, `row_security = on`), which is the venue's own enforced role,
so the policies were genuinely evaluated rather than waved through.

**Venue, and its integrity afterwards:** `localhost:5432`, database `csprng`. Starting state
`memberships=53 / invitations=170 / opaque_records=53` (superuser-side read). Ending state
**byte-identical** — same three counts, **0** rows matching any `sec-probe` prefix, the one
committed probe row deleted and the deletion itself verified. Every write probe was issued inside
`BEGIN` … `ROLLBACK`, or committed and immediately removed and re-counted.

**The twelve measurements, which are the evidence base for the 2026-09-28 decision rows:**

| # | Probe | Result |
| - | ----- | ------ |
| **E1** | B1 scope (`uuid.Nil`, `is_b1_admin = true`) counts on the three protected tables | `memberships` **0 of 53**, `invitations` **0 of 170**, `opaque_records` **53 of 53** — the blocker, reproduced, and the one non-vacuous B1 arm |
| **E2** | Tenant-A scope, `is_b1_admin = false` | `memberships` **38 of 38** for tenant A, `opaque_records` 38 — the tenant arm is **non-vacuous**, so a tenant scope is a usable instrument, not a broken one |
| **E3** | `SELECT set_config('app.is_b1_admin','true',false)` from a **bare** non-superuser, non-`BYPASSRLS` connection — no application code, no tenant in context, no `b1_admins` identity for the session | **succeeds**, and that connection then reads **all 53** `opaque_records`. **The B1 arm is self-asserted by the connecting role** |
| **E4** | `memberships` INSERT naming a **foreign `tenant_id`**, with **no** explicit `WITH CHECK` | **`ERROR: new row violates row-level security policy for table "memberships"`** — the implied check is live, so the missing `WITH CHECK` is not a hole on the strict tables |
| **E5** | `memberships` INSERT naming a **foreign `user_id`** at the scope tenant | **ADMITTED** (`INSERT 0 1`, then visible in scope) — the policy constrains `tenant_id` only |
| **E6** | `opaque_records` INSERT of a **NULL-tenant** row from a tenant-scoped, **non-B1** session | **ADMITTED**, and the row is then **visible from another tenant** — a tenant minting a world-visible "platform" record |
| **E7** | `has_table_privilege('csprng_rls_test', …, 'TRUNCATE')` | **true** on all three protected tables — a grants fact, unreachable by any policy |
| **E8** | Unscoped `SELECT … FROM public.invitations` | **`42704`**, with an **empty result set** — the qual is evaluated per physical row, so emptiness buys no free refusal |
| **E9** | Per-tenant scope on `invitations`: candidates visible; own-row `UPDATE`; cross-tenant `UPDATE` | **visible / `UPDATE 1` / `UPDATE 0`** — the per-tenant loop is runnable under enforcement today |
| **E10** | `public.tenants` readable unscoped **and** under a tenant scope | **117 rows both ways** — the enumeration source for a per-tenant loop carries no policy |
| **E11** | `pg_constraint` on `public.memberships` | NOT NULL checks and the composite PK `(user_id, tenant_id, role)` only — **no foreign key on `user_id`**, which is what makes per-tenant narrowing of the orphan reap destructive |
| **E12** | `pg_policies.with_check` | **`NULL`** on all three policies |

**Exploitability caveat, recorded so it is not over-read:** E3 measures that the *role* can assert
the flag. It does **not** measure a reachable injection. A bounded check of the RLS lane found
none — `rls.go:91`'s `Sprintf` takes a `uuid.UUID` and a bool literal, and `CheckRLSVenueFor`
validates identifiers at `rls.go:296-307` and `:414-435` — and that is stated as **"none found in
the RLS lane", not "none exists"**. Ranking is therefore exploitability **LOW** today, impact
**TOTAL** if a sink is ever found, which is what makes sub-item #1 of the TKT-129 escalation a
lead rather than a footnote.

**The ruling, in one line:** the `memberships` blocker is a **contract** question, not a policy
defect — E1 shows two of three protected tables have no cross-tenant reach, and E3 shows that
adding reach by GUC arm would be adding a bypass the connecting role owns. The two stopped Plan 4
items are therefore re-expressible or explicitly refused, and the escalation is regrouped with a
changed lead. The full reasoning, the accepted contract shapes with their mutation-checks, the
three AC amendments with old and new text quoted, and the three items requiring the user's call
are in the 2026-09-28 Decision-log rows above.

### Plan 4 — REMAINDER (2026-09-28): the two STOPPED items and the `invitations` refusal are DISCHARGED

Recorded by `devops-deploy` (DRI). Produced by a **concurrent `backend-dev`** and transcribed as
reported; the DRI re-ran the gates and the teardown checks below independently and their numbers
are reproduced here. **No AC box is checked by this section, and no status changes.**
**Nothing is committed.**

**1. The seeder's orphan reap — form (2), the NAMED REFUSAL, built; form (1) STOPPED and reported.**

`internal/seed/store.go`: the interface doc (`:44-50`) and the method doc (`:284-289`, which keeps
the cross-tenant promise **verbatim**) now state the reach is **explicit** rather than inherited
from the connection's privileges. A new `requireWholeTableCensus(ctx, slug)` gate (`:306-311`)
runs **before the first destructive step**, so a refused `--clean` is a **no-op** rather than a
half-cleaned tenant with the reap missing. `reapCensusTable = "public.memberships"` (`:406-410`)
names the one table, so widening the census is a deliberate edit to a constant rather than a
search. `requireWholeTableCensus` (`:412-453`) gives **three refusals** — venue unprobeable /
census table absent / policy evaluated — all computed from **measured**
`coredb.CheckRLSVenueFor` values, with a message naming the contract, the destructive alternative,
the absent FK and the un-provisioned state. `reapVenuePosture` / `membershipsPolicyEvaluated`
(`:456-521`) restate **PostgreSQL's own conditions** so the guard decides on measurements and
reports facts rather than pasting `RLSVenue.Reasons()`, with a code note at `:456-468` explaining
why (for a **NON-OWNER**, `FORCE` is not what makes the policy apply, so quoting the guard's reason
text would put off-topic evidence in the refusal).

**The comment at `:339-395` was rewritten and the "narrow the reap's contract in writing" option is
now STRICKEN BY NAME.** The old comment offered two exits, one of which was the destructive one
dressed as tidiness. The new comment names **both** scopes as wrong — B1 is **vacuous** (`id NOT IN
()` is true for every candidate, so the reap deletes ALL of them) and a tenant scope is
**destructive**, citing `000003_rbac_membership.up.sql:180-190` as the in-repo statement of the
missing FK and `pg_constraint` as the measurement — and records form (1) as un-provisioned with its
reason and form (2) as implemented.

**Net behaviour:** on the dev venue (superuser) the reap still runs exactly as before; on an
enforced venue `CleanTenant` refuses up front instead of `42704`ing at the last statement.

**Why form (1) was NOT chosen — recorded as the DRI's own OPEN DEPENDENCY, not an implementation
detail:** it needs the census credential's **configuration surface** (a `--census-dsn` flag? a
`CSPRNG_CENSUS_DSN` env var? a new `internal/config` key?) **and** a decision on whether it is a
**DISTINCT** credential — which is the whole point, because on today's dev venue the app DSN is the
`csprng` superuser, so a census handle fed from it would be **unfalsifiable** (always present, never
proving anything). That is the grants decision the security DRI booked as **the user's call**
("may dev keep a superuser"), on which this ruling makes the census handle a dependency. Form (1)
drops into the existing `Census == nil && enforced` branch once provisioned.

**Mutation evidence:** removing the guard and narrowing the reap per tenant, with a `seed-<slug>–*`
user holding a membership in a **SECOND** tenant → **BOTH** tests red with the exact messages
("the seed user … holds a membership in tenant … (a different tenant) and was reaped ANYWAY: the
reap's contract is cross-tenant and a per-tenant narrowing inverts it" and "membership rows naming a
deleted user = 1, want 0: the reap left a dangling reference, and public.memberships has no FK on
`user_id` to report it"); with the census capability unset on an enforced venue → the **named
refusal** fires with rows untouched.

**Two new real-DB tests in `internal/seed/store_integration_test.go`:**
`TestCleanTenantOrphanReapSpansEveryTenant` (a shared `seed-` user granted in a second tenant
**SURVIVES**, an unshared one is reaped, a non-`seed-` user is untouched, 0 membership rows name a
deleted user; it also measures the **E11 premise** — no FK on `user_id` — and symmetrically that the
unscoped read really does see 2 of 2 rows on that handle) and
`TestCleanTenantRefusesTheOrphanReapOnAnEnforcedVenue` (measured non-superuser/non-`BYPASSRLS` role,
measured **42704** unscoped / 1 in-tenant / 0 out-of-tenant for the same grant, then `CleanTenant`
refuses **BY NAME** — the message must contain `REFUSING`, `cross-tenant`, `no membership in THIS
tenant`, `public.memberships` — and leaves the tenant's user and both tenants' grants untouched).

**2. The `:446` contract, re-expressed.**
`internal/authz/tenant_identity_bun_integration_test.go:444-496`: the single unscoped
`SELECT count(*) FROM public.memberships` is replaced by `censusSharedMemberships(t, ctx,
s.Platform, []uuid.UUID{tenant.Channel.TenantID}, ident.UserID, uuid.Nil)` + `assertCensusClean`;
the comment records the accepted shape, the two rejected scopes, and that this fixture takes the
`does not exist` branch as "the census over a table that was never created — **a proof for that path
only, not a policy measurement**" — now emitted as a **`t.Logf`** so it is visible in output, not
only in prose.

New file `internal/authz/memberships_census_bun_integration_test.go` holds the instrument and its
proofs: tenant enumeration from `public.tenants` through the tenant model, a **PIN** against the
caller's set (`:137-146`), a per-tenant **KEY-ONLY** count through `coredb.RunInTxWithRLS` (`:182`),
a same-scope **SENTINEL CONTROL** counted per tenant (`:150-161`), and the `TableExists=false` branch
**labelled** (`:211-227`). **NO B1 scope is used for the census**; B1 appears only as a
**MEASUREMENT of its own vacuity** (`:426-433`). New real-DB test
`TestSharedMembershipCensusIsClosedWorldAndNonVacuous` proves exactness (the completeness premise
measured: `tenant_id` NOT NULL + FK), non-vacuity (sentinel visible at its own tenant, invisible from
the other), that the scope **FILTERS**, that B1 is 0-of-rows, the **pinned denominator**, and that the
census **CAN report 1**.

**Mutations:** flipping the census scope to B1 → **FAILS on the VACUITY** with `positive control
rows = 0, want 1: the same scope that reports 0 for the target must see the sentinel's grant` — the
point of the control; a fixture growing an unpinned tenant → the **denominator pin** fires, naming
both sets (`PINNED DENOMINATOR: the enumerated tenant set is [90cd1896-…, da58b29c-…], want exactly
[90cd1896-…]`).

**One honest limitation, recorded explicitly:** the literal **M-a1** (reintroduce a `memberships`
write into the accept path at the fixture's own tenant) is **UNOBSERVABLE at `:446` itself**, because
that fixture never creates `public.memberships` — which is why the instrument needed its own fixture,
where M-a1 is covered in-test (the census must return `TargetRows == 1` when a grant is written).

**3. `cmd/backfill-pii`'s `invitations` legs — the sanctioned per-tenant loop, replacing the accepted
refusal.** `main.go`: the comment (`:263-303`) becomes "RE-EXPRESSED AS A PER-TENANT LOOP" and
**KEEPS the refusal's GROUND** (no B1 arm; 0 of 170; an unscoped read `42704`s **EVEN with a
non-empty result set**), re-anchors the count as "**170 rows across 117 tenants, measured as
`csprng_rls_test` on 2026-09-28**" — a venue artifact cited by **measurement + role + date**,
re-verified the same day — and adds the loop's exactness argument (`tenant_id` NOT NULL + FK ⇒ the
union over tenants is the whole table) plus why a repeatable all-tenant tool is a **separate grants
decision** that must not ride in here. New: `listBackfillTenants` (`:383-410`, an unscoped read of
`public.tenants` which carries no policy, with a **refusal on a `uuid.Nil` id** because a nil scope
would silently under-count); `invitationLeg` (`:413-449`) carrying **LITERAL SQL per leg** — no
interpolation, candidates and write **both** carry the `tenant_id` predicate, the same boundary
twice; `scopedInvitationCandidates` / `scopedInvitationWrite` (`:456-520`) both under
`withRLSScope(tenantID, false)`; the loop (`:333-378`) buffers candidates in **ONE** scoped tx, does
each Transit round trip **OUTSIDE every tx**, and writes in **its OWN** scoped tx, summing
`RowsAffected`. The **`users` leg was extracted with its statement text BYTE-UNCHANGED** and still
unscoped. The file header now states the two scopes in use (B1 for `opaque_records`, per-tenant for
`invitations`, none for `users`).

**Mutations:** scoping the legs with `b1Scope()` → **FAILS** with
`InvitationsScanned=0 InvitationsUpdated=0, want 3/3` — the `invitations=0/0` **FALSE SUCCESS** made
visible — plus `writes = 0, want one per candidate (3)` and an `is_b1_admin="false"` pin; walking a
**PARTIAL** tenant list (the rejected stale/hard-coded list) → **FAILS** with
`InvitationsScanned=2 InvitationsUpdated=2, want 3/3` and `candidate SELECTs = 1, want one per
enumerated tenant (2)`.

**TKT-192's fence and its four tests are untouched and still pass.** Recorded precisely, because
`main_test.go` **is** modified in the working tree: the change is the **prior** Plan-4 pass's
transaction-harness work (a no-op `Begin` / `witnessTx` so scoped statements are emitted at all,
plus `scopeStatementPrefix`), and the DRI verified that the three TKT-192 statement constants —
including `wantUserIDWrite`, the fence — have **no `-`/`+` line in the diff at all**. All four tests
in `main_test.go` pass.

**Three new tests in two new files** (`invitations_scope_test.go` hermetic,
`invitations_integration_test.go` real-DB): `TestBackfillInvitationsIsAPerTenantLoop` (emitted
statements and order: one unscoped enumeration; one scoped candidate SELECT per enumerated tenant;
one scoped write per candidate carrying `tenant_id = $3`; `is_b1_admin` must be `"false"` everywhere
as the anti-vacuity for the 0-of-170 arm; scope count == candidate SELECTs + writes; exact order
`enumerate → (scope, candidates, (scope, write)*)` so no tx spans a Transit round-trip),
`TestBackfillInvitationsCountsWhatLanded`, `TestBackfillInvitationsRefusesAnImpossibleTenant` (a
zero-UUID tenant id is refused with counters untouched),
`TestBackfillInvitationsPerTenantLoopOnAnEnforcedVenue` (through the **REAL** `backfillInvitations`
on a policy-enforcing venue: unscoped = 42704; B1 = 0 of 3; tenant scopes see exactly their own; union
over tenants = the whole table (3) with the premise measured; a **CROSS-TENANT WRITE IS REFUSED** (0
rows, row unchanged) while the own-tenant write lands; a live run writes all 3 with `3/3`; a re-run is
`0/0`), and `TestBackfillEncryptedEmailLegIsScopedPerTenant` (the second invitations leg on the same
venue: per-tenant candidates, own write 1, cross-tenant write 0, the other tenant's row untouched,
idempotent re-run).

**Four witness limits, recorded verbatim in substance:** **(i)** the hermetic witness sees **WHICH
statements and IN WHAT ORDER**; it cannot see a policy, so it can never prove the scope **filters** —
that is why the live tests exist; **(ii)** the live backfill test's real `backfillInvitations` uses a
**faked Transit**, so it proves reach, ordering and accounting, **NOT** digests; **(iii)** the census
at `:446` cannot distinguish "no shared row" from "no table" — that branch is a proof for the
absent-table path only, and the instrument's real proof lives in its own fixture; **(iv)** the seeder
fixture applies `000003`'s users shape because the reap's `email LIKE …` predicate predates `000014`,
so on a post-`000014` chain that statement is a **42703** — a **pre-existing separate open item**,
now stated in the test header so a green here is not read as "works on a current chain".

**4. Venue used — and why it differs from the ticket's norm.** This machine has **NO PostgreSQL
server binaries** (`initdb` / `pg_ctl` / `postgres` absent; only `psql` / `pg_isready`), so a private
throwaway cluster on port 55441 was **not available**. Instead the tests use the dev server's own
established convention: a **private scratch `DATABASE` PER TEST** (`TEMPLATE template0 ENCODING
'UTF8'`, dropped in `t.Cleanup`), **NEVER** the `csprng` database.

**Teardown verified by the DRI after the run:** `select datname … like 'csprng_tkt%'` returns
**nothing** (only the pre-existing `csprngtest` / `csprngtest_app`); the cluster role set is
**UNCHANGED** — `csprng` (`rolsuper=t`), `csprng_rls_test` (`f/f/f`), `csprngtest_app` (`f/f/t`), **no
role created or altered**, and the enforced role's grants exist only inside a dropped scratch DB; the
dev database shows **0 dangling memberships** and **0** memberships granted in the last 3 hours
(`max(granted_at) = 2026-09-23`), i.e. the runs wrote nothing there.

**The `memberships` count discrepancy, recorded honestly:** it reads **58** there against the DRI's
**53** (Plan 1's dump, and the security DRI's starting count). This is a **live-dataset artifact**,
**not** a write from this session — `max(granted_at)` is five days old and the dangling-reference
count is 0, so nothing this pass did landed in the dev database.

**5. Gates.** `gofmt -l` **empty** on all **7** touched files; `go vet` **exit 0** for
`internal/seed`, `internal/authz`, `cmd/backfill-pii`, `cmd/admin`; `go build ./...` **exit 0**.

| package | result |
| ------- | ------ |
| `internal/seed` | **36 PASS / 0 FAIL** (34 + 2 new) |
| `internal/authz` | **333 / 0** (332 + 1) |
| `cmd/backfill-pii` | **14 / 0** (6 + 8, 7 new tests) |
| `cmd/admin` | **22 / 0** |

**Zero `42704` occurrences and zero skips in all four** (DRI re-counted: `0` and `0`).

`internal/server` shows **246 PASS / 8 failing top-level tests** — **byte-for-byte the pre-existing
set cataloged by TKT-193 part 2**, in files this work did not touch (`record_grpc_test.go`,
`enrollment_pii_test.go`, `tenant_channel_wire_test.go`; the DRI re-confirmed the count and the file
placement, and the catalog itself is the Plan 4 PARTIAL entry above). Six files in `internal/authz`
are **unformatted IN HEAD** — pre-existing (`authz_test.go`, `b1_bootstrap.go`,
`b1_bootstrap_test.go`, `bootstrap.go`, `doc.go`, `membership_test.go`), left alone.

**The amended AC 4's pass bar is still NOT met, and precisely why.** It requires **zero `42704` on the
scoped set** — met — **and a NAMED LOUD FAILURE on the accepted-refusal set.** The accepted-refusal
set is now **EMPTY except for the items blocked elsewhere**: both members are re-expressed, and what
remains is `internal/db`'s own isolation suite, whose **6 unscoped seeds are TKT-194's closure
edit** (landing separately) and whose **venue is blocked by a committed-migration defect with no
owner** (O3). The AC's own precondition — a **chain-built scratch** venue — therefore does not exist.
The box stays **unchecked**.

**6. Two follow-ups that belong to the DRI, recorded as such.**

- **(a) `internal/seed` now REQUIRES a local PostgreSQL.** This is the repo's live-suite contract
  ("loud failure, never a skip") and it **CHANGES what `go test ./internal/seed/` does on a machine
  without a database** — it now fails rather than passing vacuously. Recorded in the amended AC 4's
  pass bar so the gate is honest about its precondition rather than surprising the next reader on a
  bare CI box.
- **(b) `RLSVenue.Reasons()`'s `NotOwned` wording is off-topic for a non-OWNER** (`FORCE` governs
  the owner's reach only). That is `internal/db`'s surface, already landed, **not editable from
  here**. Recorded as a **wording finding for TKT-194's owner**.

## Risks / open questions

- **The zero-superuser window.** `csprng` is the **only** superuser and **no `postgres` role
  exists**. Any variant that demotes or drops it — including a well-meaning "clean up the
  bootstrap role after we no longer need it" — leaves a cluster with **zero** superusers and
  **no SQL-level recovery**: `ALTER ROLE`, `CREATE ROLE` and `SET SESSION AUTHORIZATION` are all
  denied, and the only measured way back is `postgres --single` with the server **stopped**,
  requiring shell access inside the Percona pod. This plan's answer is that the bootstrap role is
  never demoted and never dropped (Decision log), so the window does not open — but the risk is
  the one that turns a demotion typo into an outage.
- **`template0` / `template1` move.** `REASSIGN OWNED` is **cluster-scoped for DATABASES** and
  **will move the templates**; every database created from then on inherits the moved owner.
  Hence the named precondition in Plan 6.1. A swap that gets this wrong does not fail loudly —
  it fails later, at the next `CREATE DATABASE`, which for this cluster is Temporal's Job.
- **`REASSIGN OWNED` is cluster-scoped for DATABASES but database-scoped for objects.** One call
  moved 4 DBs while leaving 188 objects owned elsewhere. The two halves have different scopes,
  so "I ran it" is not a sufficient record; per-database counts belong in Verification.
- **A re-init silently reverts the demotion.** `POSTGRES_USER` is initdb-only; editing it does
  nothing to a non-empty PGDATA and only bites on the destructive `--recreate`, while a
  from-scratch overlay re-apply re-creates a superuser **with no drift detection**. The state is
  therefore only as durable as the artifact, and the artifact is why Plan 5 precedes Plan 6.
- **In-flight transactions flip mid-flight.** Role-attribute changes hit open transactions: a
  transaction read **1** cross-tenant row at T+0 and **0** at T+4 with the `ALTER` at T+1 — no
  reconnect, no pool drain. So a request in flight can legitimately see a different answer
  before and after the flip. This is why the swap is a maintenance window and not a rolling
  change.
- **There is no backup until one is taken.** No `pg_dump` of this dataset has ever been taken
  (TKT-085:59), and the plan's instinctive rollback — rebuild the database — is removed by this
  very change (a fresh chain build fails on `000014:23`). Until Plan 1 lands, the change has no
  floor.
- **Temporal needs `CREATEDB` to create its own databases.** `job-schema-setup.yaml:32,34` runs
  `CREATE DATABASE` as the connecting role; owning `template1` **does not substitute** (measured).
  If `CREATEDB` is missed, the Temporal schema Job fails at the worst possible moment — during a
  dev outage, when provisioning is the thing being exercised.
- **The counter-intuitive red-on-swap-day.** The swap **activates** the currently-skipped suite.
  Statements that are green today only because they are skipped will start raising `42704` on the
  swap day, including the seeds and the swallowed `t.Cleanup` DELETEs at
  `rls_integration_test.go:143,151,210,219,292,304`, and the latent genuine `42501` at
  `journey/store_bun_adapter_integration_test.go:69`. This is the control **starting to work**,
  and it is the single most likely reason this ticket gets rolled back for the wrong reason. Plan
  4 exists to make sure it never arrives unannounced.
- **O3 blocks every chain-built venue, and no lane owns it.** `000001:87` and `000017:23` do not
  apply (three-part names), so this ticket's fresh-27/27 AC and any comparable venue carry a
  scratch-only mechanical patch. If O3 is fixed in parallel, this ticket's chain evidence must be
  re-taken on the fixed chain — recorded here so the re-run is not skipped.
- **The dev login state is separately affected by TKT-192 set A landing.** S3b code set A already
  landed (`8ff87b9`, TKT-192:202). Whatever it does to the dev login flow is **that ticket's
  state**. This ticket changes the role the dev DSN names, so a login regression observed around
  the swap has two candidate causes and must be attributed by evidence, not by proximity.
- **OPEN QUESTION — not measured by the evidence base: does the app role retain `CREATE` on
  `public` and on each of the 13 tenant schemas after the ownership move?** `REASSIGN OWNED` moves
  ownership of **existing** objects, and tenant-schema provisioning creates **new** ones
  (`EnsureTenantSchema` / `TenantModels()`, TKT-090) — so a venue can pass every AC above and
  still be unable to provision a tenant. Measure the app role's `CREATE` privilege on `public`
  and on the tenant schemas before the swap, and add a `CREATE SCHEMA` / `CREATE TABLE` smoke
  step to the swap-day checks. This is recorded as a question, not a finding.
- **OPEN QUESTION — the durability artifact's mechanism is undecided and the obvious choice may
  not work on this image.** The evidence base records that control files live in an
  **unreachable container filesystem** and that `pg_tde` / `pgvector` / `age` status on the
  Percona image was **untested**; the same unverified surface is what determines whether an
  init-script mechanism is honoured. Decide init script vs. a `setup-local.sh` step **before**
  Plan 5, and state the evidence for the choice in the AC.
- **OPEN QUESTION for the user / devops: is keeping a superuser role on the dev venue
  acceptable at all?** This plan keeps `csprng` superuser for ops on the grounds that removing the
  last superuser makes the cluster unrecoverable at SQL level. If the answer is that dev should
  have **no** superuser, then the recovery path (`postgres --single`, stopped server, pod shell)
  must be scripted and rehearsed as part of this ticket rather than assumed — which is a
  materially larger change to Plan 6, and the DRI should record the answer before the window.
- **The backup contains a credential verifier and must never be committed.**
  `/tmp/opencode/tkt196-backup/tkt196-20260928T010115-globals.sql` contains the SCRAM-SHA-256
  verifier for `csprng` — credential-equivalent. It is `0600` inside a `0700` directory
  **outside** the repository, and it must never be `git add`ed, inlined into this ticket, or
  attached to a review. It is nonetheless the load-bearing piece for this ticket, because
  per-database `pg_dump` does not capture `pg_roles`; if the role set is ever lost, prefer
  regenerating it from the known dev password over recovering this file. Note also that the
  backup lives in `/tmp`, so it is **not** a durable retention location — a copy to durable
  storage is a follow-up, and the ticket does not claim otherwise.
- **Plan 6 has NOT started, and remains blocked on three prerequisites.** (a) **Plan 2** —
  TKT-174's `WithMarkAppliedOnSuccess(true)`, owned by the same DRI but not yet landed.
  (b) **Plan 3** — the `000014` `set_config` prefix, owned by `database-lead`; note
  `000014_pii_column_cleanup.up.sql` is currently **UNTRACKED in the working tree**, i.e. it
  is another lane's in-flight file, so this ticket must not touch it and must not assume its
  content is settled.   (c) **Plan 4's two stopped items** — `authz/tenant_identity_bun_integration_test.go:446`
  and the `seed:235` orphan reap — which need the TKT-129 ruling recorded in the Decision log
  before they can be written at all. The role was **not** changed, no code was edited by this
  DRI, and nothing was committed.
- **ESCALATION 1 — the two 2026-09-27 policy escalations are REGROUPED as ONE TKT-129 item in two
  tracks, with a changed lead item (security DRI, 2026-09-28).** Owner: **TKT-129**, per
  `TKT-194:220`'s hardened coordination AC, which requires a policy diff to land in TKT-129's
  history with its owner's sign-off in **both** tickets and bans a parallel policy land from this
  ticket. Escalated, **not fixed here**; nothing under this bullet was changed by the security DRI
  and no policy diff rides on this ticket's name. **TRACK A — predicate diff, one reviewer, one
  migration:**
  - **#1 LEAD, raised BY this ticket: `app.is_b1_admin` is self-assertable, so the
    `opaque_records` B1 arm is a data-visibility mode and not an authorization check (E3).** The
    connecting role sets the flag for itself. **Newly reachable at this ticket's swap** — today
    the superuser bypass makes the whole predicate moot, so the Plan 6 window is what makes this
    arm load-bearing for the first time, which is the same "newly reachable" test the 2026-09-27
    row already applies. Exploitability **LOW** (none found in the RLS lane, bounded check), impact
    if reached **TOTAL**. Fix shape: the arm must require a **DB-verified principal** — an
    `EXISTS` conjunct against `public.b1_admins` for an unrevoked row — so the flag alone is
    insufficient. **This is a USER call** (see the three open items below), because it changes
    B1-admin behaviour platform-wide.
  - **#2: a NULL-tenant `opaque_records` INSERT is admitted from a plain tenant-scoped, non-B1
    session and is then readable from every tenant (E6).** Fix shape: an explicit `WITH CHECK` on
    `opaque_records` that does not inherit the `OR tenant_id IS NULL` arm for non-B1 sessions.
  - **#4: no explicit `WITH CHECK` on `memberships` / `invitations`.** **Corrected premise: this is
    NOT a hole** — E4 measures a foreign-`tenant_id` INSERT refused under the implied check, and
    E12 measures `with_check` NULL on all three. It is hardening plus fragility (a future `USING`
    loosening would silently widen inserts too), so it is a clause to **state** in the same diff,
    not a defect to close. Recorded as a lower-weight sub-item precisely so it does not mask #1
    and #2.
  - **#5 NEW: `user_id` is unconstrained by the `memberships` policy** — E5 measured a tenant-A
    session ADMITTING a membership row naming a tenant-B `user_id`. Pre-existing, orthogonal to the
    two stopped items, and **unaffected by adding or removing a B1 arm**. Exploitability depends on
    how `DeriveTenancy` / `RequireRole` resolve user to tenant (application layer). Same diff as
    #1, and a separate integrity follow-up for the **missing FK on `memberships.user_id`** (E11) is
    TKT-129's to own.
  **TRACK B — grants change, a SEPARATE COMMIT, and deliberately not bundled into Track A:** **#3
  `TRUNCATE` is reachable by the app role on all three protected tables (E7)**, no policy can stop
  it, and `REVOKE TRUNCATE` is a one-line grant change that does **not** break the seeder, whose
  `NewTruncateTable()` calls (`store.go:301`) touch only tenant-schema tables carrying no policy.
  It is recorded here as a **grants** item rather than a policy gap, and it is kept out of the
  predicate migration because bundling a grant change into a policy diff is exactly the attribution
  failure `TKT-194:220` exists to prevent — and because it is the cheapest mitigation, which makes
  it the one most likely to be bundled by accident.
- **ESCALATION 2 — the `memberships` cross-tenant reachability gap is RULED, and the residual is
  named (security DRI, 2026-09-28).** Owner: **TKT-129** for the policy surface; the two contracts
  themselves are **not** TKT-129's to rewrite. The ruling: `memberships` and `invitations` get **no
  B1 arm**, because E3 measures the arm to be a flag the connecting role owns — so the committed
  `000011:61-62` / `:94-95` predicates stay byte-identical and the fix is in the contracts. **The
  residual, stated rather than closed:** the invariants behind both stopped items — "no shared B2
  membership row anywhere" and "no membership ANYWHERE" — are **unproven, not retired**, on any
  enforced venue. They become provable again either by the accepted contract shapes recorded in the
  Decision log (a closed-world enumeration with a pinned denominator and a same-scope positive
  control for `:446`; a named census connection or a named refusal for the reap) or, if the
  business genuinely needs a repeatable whole-tenant capability, by a TKT-129 decision that is
  explicitly **not** a GUC arm. This is a **proof gap, not an isolation hole** — nothing becomes
  readable that was not already readable.
- **THREE ITEMS REQUIRE THE USER'S CALL, not the security DRI's (2026-09-28).** Each has a
  recommendation recorded, and none is derivable from the measurements. **(1) Is the PII backfill a
  one-shot that may be re-expressed per-tenant, or a repeatable runbook needing a
  whole-table-visible ops credential?** *Recommendation: the one-shot.* E9 and E10 measure the
  per-tenant loop as available today, write-set-preserving, and privilege-neutral; the alternative
  is a real grants decision that must be owned on its own rather than inherited from a role swap.
  **(2) May the B1-admin mechanism remain a self-assertable GUC?** *Recommendation: no — require a
  DB-verified principal* (escalation #1), but that is platform-wide B1 behaviour and therefore an
  architecture decision with an owner. **(3) May dev keep a superuser at all?** Already an open
  question above; this ruling **adds a dependency** to it, because the seeder's census connection
  and any census-class assertion need a whole-table-visible role, and on a zero-superuser venue
  that role must be a sanctioned `BYPASSRLS` role — a grants decision that interacts directly with
  (2).
- **OPEN DEPENDENCY (DRI, 2026-09-28) — the seeder's census CREDENTIAL is un-provisioned, so form (1)
  of the reap is not built and the reap REFUSES on an enforced venue.** `internal/seed`'s orphan reap
  now takes form (2) of the 2026-09-28 ruling: `CleanTenant` refuses **by name, before the first
  destructive step** on a venue that evaluates the `memberships` policy, and runs unchanged on one
  that does not. Form (1) needs a **distinct** whole-table-visible handle, and "distinct" is the
  substance: on today's dev venue the app DSN is the `csprng` superuser, so a census handle fed from
  it would be unfalsifiable. Three things are undecided and all three are the user's, not the DRI's:
  the **configuration surface** (a `--census-dsn` flag, a `CSPRNG_CENSUS_DSN` env var, or a new
  `internal/config` key); **whether the credential is distinct** at all; and whether dev keeps a
  superuser (the ticket's standing open question). It drops into the existing
  `Census == nil && enforced` branch once provisioned.
- **OPEN DEPENDENCY (DRI, 2026-09-28) — `go test ./internal/seed/` now REQUIRES a local PostgreSQL,
  and AC 4's pass bar still cannot be met.** The seeder's two new live-DB tests follow the repo's
  live-suite contract ("loud failure, never a skip"), so the package **fails rather than skipping**
  on a machine without a database — a real change to what that command does, and one the amended
  AC 4's pass bar must state so a bare CI box is not read as an isolation regression. AC 4's box
  stays **unchecked**: the accepted-refusal set is now empty except for items blocked elsewhere,
  `internal/db`'s own 6 unscoped seeds are TKT-194's closure edit, and its venue is blocked by the
  unowned O3 migration defect, so the AC's chain-built-scratch precondition does not exist.
  `internal/server` remains 246 PASS / 8 FAIL on the byte-for-byte pre-existing TKT-193 part 2 set,
  in files this work did not touch; six `internal/authz` files are unformatted **in HEAD** and were
  left alone.
- **WORDING FINDING (DRI, 2026-09-28) — for TKT-194's owner: `RLSVenue.Reasons()`'s `NotOwned`
  framing is off-topic for a NON-OWNER caller.** `FORCE` is what makes a policy apply to a non-owner;
  the owner's own reach is governed by `FORCE`'s *absence*. A reason string written around
  `NotOwned` therefore describes a different situation from the one a non-owner is in, which is why
  the seeder's guard decides on **measured** `CheckRLSVenueFor` values and restates PostgreSQL's own
  conditions rather than quoting it. `internal/db` has already landed and is not editable from this
  ticket, so this is recorded for its owner rather than fixed here.
| 2026-09-28 | **CORRECTION, SUPERSEDING BY ADDITION: the "`000001:87` / `000017:23` three-part-name defect has NO OWNING LANE" wording in this ticket is WRONG, and the error was the SUPERVISOR's — supplied on the assumption that no ticket claimed it. TKT-174 already did. The defect is now owned TWICE over, on a recorded seam, and this ticket's Plan 3 and venue ACs depend on BOTH owners.** | **The claim being superseded, named so a reader can find and distrust it — NOT edited, NOT deleted, per the append-only rule:** Background **§15** at `:232` ("**No lane owns this** (TKT-194's **O3**)"); the **Scope** out-of-scope bullet at `:276-277` ("owned by no lane (TKT-194 O3)"); the **2026-09-27 Decision-log row** at `:378` ("it has **no owning lane** (TKT-194 O3), so nothing else will clear it"); and the **Risks** bullet at `:1050` ("**O3 blocks every chain-built venue, and no lane owns it.**"). This DRI's own Plan 4 REMAINDER record repeats the defect at `:468-469`, `:995` and `:1179` ("an unowned committed-migration defect (O3)"), so those are superseded here too and were mine to catch. **The correction, verified by reading:** `docs/tickets/TKT-174-migration-runner-safety.md:30` already places _"fix or explicitly quarantine the `000001`/`000017` three-part-name defect, and stop the comparator from normalizing a known-broken spelling into apparent validity"_ in its **Scope**, and `:41` makes it its **Plan step 2** ("Decide and implement the three-part-name resolution; remove the comparator's masking normalization"). The premise was inferred from a **search returning nothing**, which is absence of a search hit, not absence of a claim. **Correct dependency shape for this ticket:** Plan 3 (the `000014` chain scoping plus the fresh build) and every chain-built-scratch **venue** AC depend on **two** tickets and neither is a nameless backlog item — **TKT-197** (`docs/tickets/TKT-197-migration-chain-fresh-build-defect.md`, newly cut, `draft`) owns the **migration content and the fix shape**, and **TKT-174** keeps the **runner-side consequences** (`ddlparity`'s blind/masking match, mark-on-success, the round-trip proof at its Plan 4). That seam is recorded in TKT-197's own 2026-09-28 decision row and is the **Supervisor's to ratify or re-cut**; this ticket adopts it as recorded rather than re-cutting a third split. **TKT-196's own `000014` `set_config` work is UNAFFECTED** and remains its own Plan step — it is a different file, a different defect, and does not wait on either owner. | **Editing or deleting the superseded rows** (rejected: this log is append-only, and a silent rewrite of a load-bearing premise is the TKT-195 B4 class of defect — the reader loses the ability to see that a claim changed and why). **Correcting only the wording and leaving the shape** (rejected: the shape was the error. "Blocking dependency with no owner" invites a lane to build a workaround; "blocking dependency with two named owners on a recorded seam" is schedulable). **Naming TKT-174 alone as the owner** (rejected: TKT-174 is `devops`-tagged and its Plan 2 is one of four steps in a ticket whose substrate is the **runner**; the migration-content half is a different deliverable, and naming only the runner-side owner would leave the content unowned again). **Declaring TKT-174's claim void** (rejected: not this ticket's to void, and its `ddlparity` item remains real either way). |
| 2026-09-28 | **TWO FINDINGS from TKT-197's authoring that change what this ticket may CLAIM, both verified here by reading, and one of them CORRECTS the number this row was handed: the committed chain is 25 at HEAD — not 26 and not 27.** | **(a) The `.down.sql` files carry the SAME defect, so a rollback that only walks the `.up.sql` side has a hole.** Measured in `apps/core/migrations/`: `000017_audit_template.down.sql` has **8** three-part occurrences (`:7-14`, all `DROP INDEX`/`DROP TABLE … public.tenant_template.…`). `000001_init.down.sql` has **5** three-part occurrences (`:8, :10, :13, :18, :23`) **plus** `DROP SCHEMA IF EXISTS public.tenant_template;` at **`:25`**, so 6 lines name the schema but only 5 are three-part — the report's "6 three-part occurrences" is transcribed here as the verified split rather than as a single number. **The related precision note, because it is the same claim at line level:** `up:87` is `CREATE SCHEMA IF NOT EXISTS public.tenant_template;`, a **two-part** name, and `down:25`'s `DROP SCHEMA` is the same two-part spelling — the genuine three-part forms are the `CREATE TABLE` / `CREATE INDEX` statements that follow (`000001` `:90`+, `000017` `:23`). §15's attribution of the non-application to `:87` is therefore imprecise; the defect is real and TKT-197's to fix, and **§15 is not edited here**. **This does NOT put this ticket's Plan 1 at risk, and that is stated explicitly because a reader would otherwise assume the recorded green rehearsal is broken:** the Plan 1 restore rehearsal was restored from a **`pg_dump`**, not from the chain, so the `.down.sql` side was never on its path. Nothing in Plan 1's evidence changes. **(b) The committed chain at `HEAD` is 25 migrations, not 26 and not 27** — `git ls-tree -r HEAD -- apps/core/migrations/` returns **25** `.up.sql` files, the highest being `000026`, and **27** exist on disk because `000014_pii_column_cleanup.up.sql` **and** `000027_opaque_records_demotion_erasure.up.sql` are **BOTH untracked**. The count handed to this row was "26, not 27"; that is wrong in the other direction too, and the honest number is **25 with a numbering gap at `000014`**. **Consequence, recorded because AC 3 and §15's prose both still say "27/27" and that number is now known to be wrong:** any fresh-build AC must state the claimed number **and** require it to **match `HEAD` at proof time**, reported as a `git ls-tree` count rather than as a filename tally — the two disagree by 2 right now, and a filename tally is exactly the measurement that would have produced the "26". The AC 3 text is **not edited by this row** (amending an AC's number is its owner's step); this is a **finding against it**. | **Transcribing "26" as given** (rejected: it is a filename tally presented as a `HEAD` count, and it is wrong by one in the direction that makes a proof look closer to complete than it is — the TKT-195 B4 shape). **Saying the chain is "26 or 27, roughly"** (rejected: a build count is a measurement or it is not a measurement). **Amending AC 3's number from this row** (rejected: this ticket's ACs are amended in their owner's rows with old and new text quoted, per the 2026-09-28 amendment precedent; a silent number change inside a correction row is the move that precedent exists to prevent). **Treating the `.down.sql` defect as a Plan 1 regression** (rejected and explicitly false: the rehearsal restored from a `pg_dump`, so the chain's down side was never exercised). **Recording the `:87` line-level imprecision as grounds to doubt the defect itself** (rejected: the three-part `CREATE TABLE`s are measured and real; the defect stands, only the cited line is imprecise). |
| 2026-09-28 | **TKT-197 records `docs/architecture/migration-policy.md` as SILENT on amending a COMMITTED migration — so TKT-196's Plan 3 must not be executed on an invented rule, and if the fix shape is still undecided when Plan 3 runs, PLAN 3 WAITS.** | The policy is 78 lines with sections 0-5 (Scope, Go-first migration policy, Dev AutoMigrate, Production migrations, The pgx + Bun split, Anti-patterns) and a read in full returns **no** occurrence of amending, immutability, or editing a committed migration. TKT-197's own 2026-09-28 row records this as an **open question, not a decision**, and names the arbiter (Supervisor + `database-lead` + the owner of `migration-policy.md`) — and notes that if the ruling is "committed migrations are immutable", the answer is a **policy amendment plus a forward-only shape**, which is TKT-197's first deliverable. The binding constraints that hold under **every** reading are also recorded there: §1 "SQL migrations are autogenerated, never handwritten" (and `migrate diff` is itself `unknown command "diff"`, TKT-174:32), §1 + §3 the `.down.sql` pairing requirement, and §5's rejection of hand-written SQL. **The consequence for this ticket is a sequencing rule, not a blocker on everything:** Plan 3's `000014` `set_config` prefix is a **content** change to a file that is **untracked**, so it is not an amendment of a committed migration and is unaffected — but Plan 3's **fresh-27/27 proof** (now a conditional 25-at-`HEAD` proof) cannot be taken while the fix shape for `000001`/`000017` is undecided, because the shape determines whether the answer is a `sed` on copies or a forward-only migration. So Plan 3 runs **up to** the fresh-build proof, and **waits** for the shape. | **Executing Plan 3's fresh-build proof now, under the scratch-only `sed` workaround** (rejected: the `sed` is a venue workaround recorded as one, and if the ruling is forward-only then the proof would be taken against a chain shape this ticket has no authority to assume). **Inferring permission from the policy's silence** (rejected: silence is neither permission nor prohibition, and an inferred rule is a fabricated authority in a doc `AGENTS.md` declares a source of truth). **Inferring prohibition from §1's "autogenerated, never handwritten"** (rejected as TKT-197 rejected it: that constrains the **origin** of SQL, not its amendment). **Parking all of Plan 3** (rejected: the `000014` prefix and the venue scoping are unaffected and unblocked; only the fresh-build proof waits). |
- **CORRECTED 2026-09-28 (DRI) — the `000001`/`000017` three-part-name defect is NOT unowned, and this ticket's own Background §15 / Scope / 2026-09-27 O3 row / Risks bullet were WRONG about that.** The wording came from the **Supervisor**, on the assumption that no ticket claimed it; `docs/tickets/TKT-174-migration-runner-safety.md:30` (Scope) and `:41` (Plan step 2) already claim it. Those rows are **superseded by addition, not edited**. A new ticket, **TKT-197** (`docs/tickets/TKT-197-migration-chain-fresh-build-defect.md`, `draft`), is cut for the migration-content half on a seam the Supervisor is ratifying: **TKT-197 owns the migration content and the fix shape; TKT-174 keeps the runner-side consequences** (`ddlparity`'s masking match, mark-on-success, the round-trip proof). So this ticket's Plan 3 and its chain-built-scratch venue ACs depend on **two** named tickets, not on a nameless backlog item. **TKT-196's own `000014` `set_config` work is unaffected** and remains its own Plan step.
- **CORRECTED 2026-09-28 (DRI) — the committed chain is 25 at `HEAD`, not 26 and not 27, and AC 3's "27/27" is a KNOWN-STALE NUMBER recorded here as a finding rather than silently amended.** `git ls-tree -r HEAD -- apps/core/migrations/` returns **25** `.up.sql` files (highest `000026`); 27 exist on disk because `000014` **and** `000027` are **both untracked**. Any fresh-build proof must report a `git ls-tree` count taken **at proof time** and must match it. Separately: the **`.down.sql` files carry the same defect** (`000017` down: 8 three-part occurrences; `000001` down: 5, plus `DROP SCHEMA IF EXISTS public.tenant_template;` at `:25`), so a rollback walking only the `.up.sql` side has a hole — **Plan 1 is NOT affected**, because its restore rehearsal was restored from a `pg_dump` and never exercised the chain's down side. And TKT-197 records `docs/architecture/migration-policy.md` as **silent** on amending a committed migration: if the fix shape is still undecided when Plan 3 reaches its fresh-build proof, **Plan 3 waits** rather than running on an invented rule.

