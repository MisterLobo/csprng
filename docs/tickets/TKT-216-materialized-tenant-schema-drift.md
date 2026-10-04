# Ticket: Detect + remediate materialized tenant schemas that predate the committed constraint chain

- **Type:** bugfix
- **Priority:** P2 (provisional, tagged `verify` — the product DRI ratifies; see the priority decision-log row)
- **Tags:** database, backend
- **Status:** open
- **Responsible agent:** database-lead
- **Acceptor:** database-modeling
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`

## Goal

A tenant schema materialized before a committed constraint existed will be
**detectable** without a human counting schemas, and **remediable** through the
existing `EnsureTenantSchema` convergence path, so that the single-winner slot
invariant is a property of every tenant and not only of every tenant created
after `000030` landed.

## Background / context

Cut from the TKT-213 close, which recorded this as an open residual with a named
owner rather than moving an AC (`docs/tickets/TKT-213-bookings-slot-exclusion-constraint.md:267`,
`:356-374`, `:1288-1303`).

**This is drift between the migration chain and already-materialized tenant
schemas. It is not a defect in migration `000030`.** `000030` is correct: it
declares the constraint on `tenant_template`, and the Go descriptor
`models.BookingSlotExclusions` is applied by `EnsureTenantSchema` to every
materialized per-tenant schema. The gap is *when* that applier runs.

`EnsureTenantSchema` is invoked at provision/seed time
(`internal/provision/provisioner.go:503` via `ensureTenantTables`;
`internal/seed/store.go:151`) and **not per tenant on every startup**. A tenant
materialized before the descriptor shipped therefore keeps its old shape
indefinitely, and nothing re-runs the applier for it.

### Independent verification (run 2026-10-04, by this lane, not on trust)

Queried the shared dev database `csprng` at `localhost:5432` directly:

```sql
SELECT n.nspname AS schema,
       count(*) FILTER (WHERE c.contype='x') AS excl_constraints,
       string_agg(DISTINCT c.conname, ', ') FILTER (WHERE c.contype='x') AS names
FROM pg_namespace n
JOIN pg_class t ON t.relname='bookings' AND t.relnamespace=n.oid
LEFT JOIN pg_constraint c ON c.conrelid = t.oid
WHERE n.nspname LIKE 'tenant%'
GROUP BY 1 ORDER BY 1;
```

Result — nine schemas carry a materialized `bookings` table, **eight carry
`bookings_slot_no_overlap` and `tenant_ggez` carries zero exclusion
constraints**:

| schema | exclusion constraints |
| --- | --- |
| `tenant_123456`, `tenant_a`, `tenant_a1-b2-c3`, `tenant_ab`, `tenant_alphabetic`, `tenant_my-tenant`, `tenant_tenant-123`, `tenant_test-slug` | 1 (`bookings_slot_no_overlap`) |
| **`tenant_ggez`** | **0** |

`tenant_ggez` has all three slot columns (`slot_start`, `slot_end`, `status`),
so it is shape-compatible and simply predates the change. The TKT-213 claim is
confirmed.

**A second, independent fact this lane measured that TKT-213 did not record:**
the dev `csprng` database has **no migration ledger content from the committed
chain at all**. Its ledger table is `bun_migrations` and holds 20 rows, every
one a `*_public_auto` entry dated 2026-09-21 → 2026-09-26 (dev AutoMigrate). No
`000030*` row is present, and the `tenant_template` schema does not exist in
this database. Two consequences:

1. On this database the constraint arrives **only** through
   `EnsureTenantSchema`, which is precisely why eight tenants have it (they
   were provisioned/seeded after the descriptor shipped) and `tenant_ggez`
   does not.
2. **The dev `csprng` database is therefore the wrong venue to measure
   chain-vs-materialized drift**, because the chain is not present on it at
   all. It is the right venue to measure *code-vs-materialized* drift. AC 6
   exists because of this.

Note the dev role `csprng` is `SUPERUSER` with `BYPASSRLS`. That does not
weaken this verification: the facts asserted are `pg_constraint` catalog
entries, which are read the same regardless of RLS bypass. It would matter for
any isolation claim, and none is made here.

### Venues — read before choosing a proof target

- The shared dev database `csprng` on **5432 is NOT the disposable venue.** It
  is durable and shared; other lanes depend on its contents.
- The disposable venue is **`csprngtest` on port 15432** (role
  `csprngtest_app`, `NOSUPERUSER` + `NOBYPASSRLS`). Its data is a pod-scoped
  `emptyDir`
  (`infrastructure/kustomize/infra/pgtest/pgtest.yaml:110`), so **recreating
  the pod is the reset button** and wipes everything. Never keep anything there
  you would miss. See `AGENTS.md` → "Test database venues".
- `cmd/migrate` **cannot** apply the chain on the 15432 cluster — every
  database there reports `SQL_ASCII` and the driver refuses
  `client_encoding != UTF8`. Do **not** "fix" cluster encoding as a side
  quest. A venue that must carry the committed chain therefore comes from
  `apps/core/scripts/provision-rls-venue.sh` with a unique
  `CSPRNG_RLS_TEST_ROLE`/`CSPRNG_RLS_TEST_DATABASE`, cleaned up after.

## Scope

- In scope:
  - A **detector**: enumerate every materialized tenant schema in a target
    database and report each one that lacks a constraint the committed chain
    declares for that table.
  - The detector's **anti-vacuity proof** — it must be shown to report
    non-conforming when non-conforming, not only to report clean.
  - A **convergence sweep**: an operator-runnable path that re-invokes the
    existing `EnsureTenantSchema` for a named list of tenant slugs, so a stale
    schema converges without new DDL logic.
  - The proof that the detector **would have caught `tenant_ggez`**.
- Out of scope / non-goals:
  - **No backfill migration, and no chain migration of any kind.** See the
    remediation decision-log row for the weighing; this is a decision, not an
    oversight.
  - **Do not re-provision `tenant_ggez` on the shared dev database.** TKT-213
    considered and rejected exactly this ("it would fix the symptom on one dev
    database and destroy the evidence that the gap is real for every existing
    tenant", `TKT-213:267`). `tenant_ggez` is the standing control for AC 2
    and is preserved deliberately. The remediation proof runs on a disposable
    venue instead.
  - Changing `000030`, `models.BookingSlotExclusions`, or the exclusion
    semantics. TKT-213 closed those.
  - Fixing `tenant_template` being absent from the dev database — that is a
    separate observation recorded in Verification for whoever owns dev-venue
    provisioning, not this ticket's bar.
  - Any change to `internal/audit`, booking seams, or TKT-141/TKT-150 scope.

## Prerequisites

Live Postgres is required for every AC. Per `AGENTS.md` → "Test database
venues", use the sanctioned venues and **probe 15432 before concluding it is
down** — a closed port normally means the pod is not scheduled.

- **Disposable venue (AC 3, 4, 5):** `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`,
  Tilt resource `pgtest`. Owner: devops lane. **Stop line:** if 15432 does not
  answer, record the missing path and stop — do not fall back to the durable
  5432 cluster, where pointing an isolation or drift test asserts nothing about
  a disposable venue and where a careless write destroys shared state.
- **Chain-carrying venue (AC 6):** a database created by
  `apps/core/scripts/provision-rls-venue.sh` with a unique role/database name,
  cleaned up afterwards. Owner: devops lane, script already exists. **Stop
  line:** if the script cannot provision, record it and run AC 6 against the
  best available chain-carrying venue with the substitution stated in
  Verification — never assert AC 6 green against a database whose chain is
  absent, which is the exact vacuity AC 6 exists to prevent.
- **Shared dev database (AC 2 only, read-only):** `csprng` on 5432, catalog
  queries only.

## Plan

1. Write the detector as a committed, runnable artifact (a Go test or a
   `cmd` subcommand — the lane's choice, recorded) that enumerates tenant
   schemas and diffs their constraints against the chain's declarations.
2. Prove it non-vacuous in both directions before trusting a clean result.
3. Implement the convergence sweep over the existing applier.
4. Prove remediation on a disposable venue with a deliberately-stale tenant.
5. Prove the detector green on a chain-carrying venue.
6. Hand the sweep's invocation shape to devops for operator documentation; the
   detector's exit code becomes the CI/venue gate this ticket asks for.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-04 | **Type `bugfix`, not `feature`.** | The deliverable restores a guarantee that TKT-213's own migration comment and the TKT-143/TKT-150 matrix state as absolute ("single-winner is a property of the table that every writer inherits for free"). AC1 and AC2 of TKT-213 measured the *template*; neither claimed already-materialized tenants. A tenant silently lacking the invariant is landed behavior that does not match its stated contract, which is the `bugfix` band. | `feature` (rejected: nothing new is being built — the DDL and the applier both exist; what is missing is convergence and visibility, which is a defect in the guarantee, not a capability); `docs` (rejected: the finding needs a runnable detector and an executable remediation, not a write-up); `research` (rejected: the question is settled and measured, so there is no decision left to inform). |
| 2026-10-04 | **Priority P2, provisional, tagged `verify` for the product DRI.** | The README's P2 band reads, verbatim: "a shipped-but-unapplied migration chain leaving tenant state known-wrong". That is this ticket's subject, clause for clause. Consistency with the sibling is decisive: TKT-213 was cut at the same band for the same class of finding and closed at it with the level left provisional pending exactly this ratification, so setting a different level here would split one class of risk across two levels. | P1 (rejected: the band requires a committed product path returning a wrong answer to a real caller *today*; the booking surface is not HTTP-reachable — TKT-188a's close disclosure 1, cited in `TKT-213`'s close — and the stale schema is on a dev database, so no real caller is served a wrong answer); P3 (rejected: the band requires "nothing is currently broken", and tenant state here is **known**-wrong, which is stronger than unproven); P0 (rejected on the band's own terms: no data is exposed, destroyed, or moved now, and no credential/key/isolation exposure exists — a P0 claim would need an unmitigated live breach, which is not what was measured); P5 (rejected: this is not venue enablement; the venue already exists and works); P7 (rejected: this prevents a *present* known-wrong state, which is above a hygiene sweep). **Left provisional on purpose:** TKT-213's close records that the P2 band was realised by a *prospective* exposure, and the product DRI is the only party that can weigh that against the retained sample here. |
| 2026-10-04 | **Remediation = the existing `EnsureTenantSchema` applier, driven by an operator convergence sweep. NOT a backfill migration. This is the load-bearing decision of the ticket.** | **For the sweep:** (1) `EnsureTenantSchema` is *already* an idempotent converger — `ensureTenantExclusions` (`internal/models/tenant.go:580-592`) probes for the named constraint and issues the `ADD CONSTRAINT` only when absent, which is the same code path that produced the eight correct tenants; re-provisioning is therefore not a bespoke script, it is the designed behavior being asked to do its job. (2) The real gap is **trigger**, not mechanism: the applier runs at provision/seed, so what is missing is a way to run it on demand over an existing tenant list. A sweep supplies exactly that and nothing more. **Against a migration:** (3) `migration-policy.md` §1 states "Tenant tables are materialized via `EnsureTenantSchema`, never via iterating AutoMigrate across tenants", with the cost named at §"Ragged edges" — `O(tenants)` per restart. A migration that loops over tenant schemas reintroduces precisely the per-tenant iteration the policy routes through the on-demand applier, and it would do so inside the versioned chain where the cost is paid by every future database, forever. (4) Structural, and decisive on its own: `ADD CONSTRAINT` validates every existing row (000030's own "FAIL LOUDLY, NO REMEDIATION SQL" note). On a tenant that already holds two overlapping occupying rows the statement **fails**, and inside a chain migration there is no per-tenant transaction — so one bad tenant leaves a half-applied chain and a ledger row that does not describe what happened. A sweep fails per tenant, loudly, with the other tenants still converged. (5) `000030` was scoped to `tenant_template` with the reason recorded in-file; widening the chain now would contradict a decision that was documented rather than accidental. | **Backfill migration walking existing tenant schemas** (rejected: policy §1 as above; unbounded chain cost; no per-tenant transaction so a single violating tenant corrupts the chain state; contradicts 000030's recorded scoping). **Hand-written remediation SQL** (rejected twice over: forbidden for dev by `migration-policy.md`'s Go-first rule, and it would create a second source of truth for a DDL shape that `models.BookingSlotExclusions` already owns — the duplication TKT-213 deliberately accepted and pinned with a red-on-drift test, not extended). **Do nothing and re-provision `tenant_ggez` by hand** (rejected: TKT-213:267 rejected it for the same reason — it destroys the evidence and fixes one database). **A migration that only ADDs the constraint when the tenant is already stale** (rejected: same transaction and policy problems, plus it needs a detection query inside the chain, which is this ticket's AC 1 relocated somewhere it does not belong). |
| 2026-10-04 | **The honest counter-argument, recorded because it is partly right: a dev fixture with one stale schema does not justify a migration — and it does not justify a ticket either, unless the detector is the deliverable.** | Stated plainly so the reasoning is falsifiable: one stale tenant on a shared dev database, on a surface that is not HTTP-reachable, is thin. It would be reasonable to close this as "re-provision the fixture" and move on. The reason not to is that the *mechanism* is what generalizes, not the instance: nothing re-runs the applier for an existing tenant, so the same gap will appear on a real tenant the moment one is created before a constraint ships and the booking surface becomes reachable. A one-off re-provision leaves that entirely unobserved, which is the specific failure TKT-213's close calls out — "a data-integrity gap that is invisible until someone counts". So the ticket's value is the **detector** (AC 1–3, 6); the sweep (AC 4–5) is the cheap remediation that reuses machinery already present. If the product DRI rules the exposure too thin to fund, the correct disposition is `closed` with this reasoning attached — not a silent merge into TKT-213. | Filing a migration for one dev fixture (rejected: ruled against above, on policy and transaction-structure grounds, independent of how thin the instance is); treating thinness as a reason to file nothing and re-provision by hand (rejected: that is the invisibility this ticket exists to remove); filing nothing at all (rejected here, and the DRI may still rule otherwise — the reasoning is recorded so that ruling is easy to make). |
| 2026-10-04 | **AC 2 preserves `tenant_ggez`; AC 4 remediates on a disposable venue instead.** | AC 2 is the historical control — it is the only assertion that ties this ticket to a real measured instance, and it is worth exactly nothing if the instance is repaired before the detector runs. AC 4 still has to prove remediation works, and proving it on the shared durable dev database would be the same evidence-destroying move TKT-213 rejected. Splitting them across two venues gives both claims without either cost. | Proving remediation on `tenant_ggez` itself (rejected: TKT-213:267; it also makes AC 2 unrunnable afterward); proving remediation only on a freshly-provisioned tenant (rejected: a fresh tenant is already conformant, so nothing is remediated and AC 4 would be vacuous — it must start deliberately stale). |
| 2026-10-04 | **AC 6 exists because the dev `csprng` database cannot discharge it.** | Measured: dev `csprng` has 20 `*_public_auto` ledger rows, no `000030*` row, and no `tenant_template` schema. A detector run there compares materialized tenants against a chain that is not applied, so it can never be green for the right reason. Without AC 6 the ticket could close on a detector proven only against a database where the thing being detected is absent from one side — the same vacuity class TKT-194 was reopened for. | Dropping AC 6 as redundant with AC 1 (rejected: AC 1 proves the detector *runs*; only AC 6 proves it reports clean on a venue where both sides of the comparison exist); using the 15432 venue for AC 6 (rejected: `cmd/migrate` cannot apply the chain there — `SQL_ASCII` encoding refusal, per `AGENTS.md` — so it would be the same one-sided comparison in a disposable wrapper). |

## Acceptance criteria

- [ ] **AC 1 — a detector exists and runs.** It enumerates every materialized
      tenant schema in a target database and prints one row per schema missing a
      constraint that the committed chain declares for that table. Pass bar:
      run the committed command with the target DSN; exit 0; output is one row
      per non-conforming schema and no other text. Paste the command and the
      output in Verification.
- [ ] **AC 2 — the detector catches the historical instance.** Run against the
      shared dev database `csprng` (read-only), it reports `tenant_ggez` and
      no other schema. Pass bar: output lists exactly `tenant_ggez`; `tenant_ggez`
      still carries zero exclusion constraints afterwards (the instance is
      preserved, not repaired — see the AC 4/5 venue decision).
- [ ] **AC 3 — the detector is not vacuously green.** On the disposable 15432
      venue, with a tenant schema present that lacks the constraint, the
      detector reports it; with the constraint added, it does not. Both
      directions are shown by dropping/adding inside a transaction that is then
      rolled back, so no state persists. Pass bar: two runs, opposite results,
      zero persisted change.
- [ ] **AC 4 — the convergence sweep remediates a deliberately-stale tenant.**
      On the disposable 15432 venue, a tenant schema materialized without the
      constraint gains `bookings_slot_no_overlap` after the sweep runs. Pass
      bar: AC 1's detector reports the schema before the sweep and reports
      nothing after.
- [ ] **AC 5 — the sweep is idempotent.** A second sweep run against the same
      tenant adds nothing and exits 0. Pass bar: second run exit 0; constraint
      count unchanged at 1.
- [ ] **AC 6 — the detector is green where both sides of the comparison exist.**
      On a chain-carrying venue provisioned by `provision-rls-venue.sh`, with
      the committed chain applied and a tenant materialized through
      `EnsureTenantSchema`, the detector reports zero non-conforming schemas.
      Pass bar: exit 0, zero rows, with the venue DSN and the chain-application
      command pasted in Verification. If a substitute venue is used, the
      substitution and its reason are recorded — never a silent swap.

## Verification

Recorded by this lane at **ticket-cut time** (project-manager, 2026-10-04). No
implementation has run; the numbers below are the measurements the ACs are built
on, not a gate result.

- Dev `csprng` constraint census: the query in Background returns nine
  schemas with a materialized `bookings` table; eight carry
  `bookings_slot_no_overlap`, `tenant_ggez` carries zero exclusion
  constraints. Confirms `TKT-213:267` independently.
- `tenant_ggez` columns include `slot_start`, `slot_end`, `status` — shape
  compatible, predates the change.
- Dev `csprng` ledger: table `bun_migrations`, 20 rows, all `*_public_auto`
  (2026-09-21 → 2026-09-26); no `000030*` row; `tenant_template` schema absent.
  Basis for the AC 6 split.
- Code read: `internal/models/tenant.go:428-480` (registry wiring),
  `:499-504` (`exclusionConstraintSQL`), `:569-592` (`ensureTenantExclusions`
  probe-then-add, the idempotent converger the sweep relies on);
  `internal/provision/provisioner.go:490-508` and `internal/seed/store.go:143-156`
  (the provision/seed trigger points, and the reason an existing tenant is
  never revisited); `apps/core/migrations/000030_bookings_slot_exclusion.up.sql`
  (template-scoped by design; fail-loudly note).
- `apps/core/internal/db/rls_integration_test.go:1917` — existing precedent for
  a chain-vs-ledger census assertion, the closest thing in the tree to AC 1 and
  the natural host if the detector lands as a test.

## Risks / open questions

- **The detector's home is undecided** — Go test vs `cmd` subcommand. A `cmd`
  subcommand is operable by a human and by CI; a test is gated by the existing
  QA flow. The lane picks and records it; AC 1's pass bar is written so either
  satisfies it.
- **AC 6's chain-carrying venue is not free.** `provision-rls-venue.sh`
  creates a database that must be cleaned up afterwards, and `cmd/migrate`
  cannot apply the chain on the 15432 cluster. If the script's path breaks, AC 6
  is the AC at risk — its stop line requires recording the substitution, not
  quietly weakening the assertion.
- **The sweep needs a tenant list.** `EnsureTenantSchema` takes one slug at a
  time. Where the authoritative "all tenants" list comes from (the `tenants`
  table vs an operator-supplied list) is an open question for the lane; an
  operator-supplied list is the conservative default because it makes the blast
  radius explicit.
- **Adding the constraint to a stale tenant can fail on existing data** — by
  design (000030's fail-loudly note). The sweep must therefore report per-tenant
  failure and continue, not abort the whole sweep, and must never delete or
  rewrite a booking row to make the sweep pass. That is the data loss the
  invariant exists to prevent.
- **Pre-existing observation, not this ticket's bar:** the dev `csprng`
  database has no `tenant_template` schema and no chain ledger rows at all. Who
  owns dev-venue provisioning should decide whether the shared dev database is
  supposed to carry the committed chain. Recorded here so it is not lost; not
  claimed as a defect of `000030`.
- **Open for the product DRI:** whether this class of drift is worth funding at
  all, given the exposure is a dev database and a not-yet-reachable surface. The
  priority row and the "honest counter-argument" row are both written so that
  ruling can be made without re-deriving the facts.