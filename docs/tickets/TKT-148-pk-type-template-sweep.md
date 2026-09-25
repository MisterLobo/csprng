# Ticket: PK-type + template-sync sweep

- **Type:** patch
- **Tags:** database, backend, design
- **Status:** done (supervisor close-out 2026-09-25: 4/4 design ACs satisfied; handoff to TKT-154 verified and triggered same day — AC1 reworded to design scope because its post-sweep clause belonged to TKT-154 AC1, where it already lives)
- **Responsible agent:** database-lead
- **Created:** 2026-09-22
- **Linked sessions:** `docs/sessions/2026-09-22.md`, `docs/sessions/2026-09-25.md`
- **Build:** TKT-154-pk-sweep-execution (type changes, template sync, model≡SQL gate)

## Goal

PK/FK types converge on one rule across booking, availability, `provider_schedules`, and template
tables; provider-schedule/template definitions are synced; and a `model≡SQL` gate prevents
re-drift — with the TKT-106h factory refresh noted, not silently absorbed.

## Background / context

The ADR-007 audit follow-up flagged UUID-vs-TEXT divergence (`availability_*` UUID PKs vs
`provider_id` TEXT refs, template tables unaligned) and `provider_schedules`/template drift, with
TKT-106h factories at risk of re-diverging after any convergence. Related: ADR-007 §7,
TKT-106h, TKT-142 (normative shape input — this sweep applies the type rule once TKT-142 lands the
shape).

## Scope

- In scope:
  - Type inventory (PK/FK columns across booking/availability/schedule/template tables) + convergence rule (UUID vs TEXT per column class, with reasoning).
  - `provider_schedules`/template sync to the rule (specified here; applied in TKT-154).
  - TKT-106h factory refresh note (explicit checklist so factories match the converged types).
  - `model≡SQL` gate: the check that fails CI (or review) on model/SQL type drift (defined here; wired in TKT-154).
- Out of scope / non-goals:
  - Shape choice itself (TKT-142 decides; this ticket converges types within the chosen shape).
  - Data backfill execution if type changes require it (separate migration ticket if heavy).

## Plan

1. Inventory PK/FK types with file:line; propose the convergence rule.
2. Specify `provider_schedules`/template sync; refresh-note the 106h factories — sync execution in TKT-154.
3. Define the `model≡SQL` gate (automated check or explicit manual gate with owner) — wiring in TKT-154.
4. Sequence after/in parallel with TKT-142; record the dependency explicitly.

## Design specification (database-lead, 2026-09-25)

This section is the TKT-154 handoff. It specifies work only; no model, migration,
factory, query, or template DDL was changed here.

### Evidence boundary and type inventory

`Logical FK` means a typed relationship by name/documentation; it does **not**
claim an enforced PostgreSQL `FOREIGN KEY`. The reviewed template migrations
contain no `REFERENCES` clauses for this inventory, so constraint rollout is not
smuggled into this type-only sweep. `Current` records both the Bun field/rendered
shape and template SQL where they differ. Untagged Go `string` renders as
`VARCHAR`; retained-TEXT fields therefore also need an explicit `type:text` tag
for exact model≡SQL parity.

Path aliases below are full-file evidence: `tenant.go` =
`apps/core/internal/models/tenant.go`; `availability.go` =
`apps/core/internal/models/availability.go`; `audit_bun.go` =
`apps/core/internal/models/audit_bun.go`; `000001` =
`apps/core/migrations/000001_init.up.sql`; `000017` =
`apps/core/migrations/000017_audit_template.up.sql`; `000020` =
`apps/core/migrations/000020_availability_ddl.up.sql`; `table-schemas.md` =
`docs/architecture/table-schemas.md`.

#### Implemented tenant models and template tables

| Table.column (role)                                                     | Current type/evidence                                                                                                           | Intended                       | Violation status                 |
| ----------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- | ------------------------------ | -------------------------------- |
| `bookings.id` (PK)                                                      | `uuid.UUID` — `apps/core/internal/models/tenant.go:60`; `UUID` — `apps/core/migrations/000001_init.up.sql:91`                   | `UUID`                         | OK                               |
| `bookings.org_id` (logical org scope)                                   | `string`/Bun `VARCHAR` — `tenant.go:61`; `TEXT` — `000001_init.up.sql:92`                                                       | `TEXT` natural-key exception   | Class OK; exact tag drift        |
| `bookings.provider_id` (logical FK → `providers.id`)                    | `string`/Bun `VARCHAR` — `tenant.go:62`; `TEXT` — `000001_init.up.sql:93`                                                       | `UUID`                         | VIOLATION                        |
| `bookings.consumer_id` (logical FK → `consumers.id`)                    | `string`/Bun `VARCHAR` — `tenant.go:63`; `TEXT` — `000001_init.up.sql:94`                                                       | `UUID`                         | VIOLATION                        |
| `bookings.session_id` (logical FK → `sessions.id`)                      | `uuid.UUID` — `tenant.go:64`; `UUID` — `000001_init.up.sql:95`                                                                  | `UUID`                         | OK; FK unenforced                |
| `bookings.created_by` (polymorphic user/system actor, not an entity FK) | `string`/Bun `VARCHAR` — `tenant.go:72`; `TEXT` — `000001:103`                                                                  | `TEXT` polymorphic exception   | Class OK; exact tag drift        |
| `sessions.id` (PK)                                                      | `uuid.UUID` — `tenant.go:83`; `UUID` — `000001_init.up.sql:116`                                                                 | `UUID`                         | OK                               |
| `sessions.booking_id` (logical FK → `bookings.id`)                      | `uuid.UUID` — `tenant.go:84`; `UUID` — `000001_init.up.sql:117`                                                                 | `UUID`                         | OK; FK unenforced                |
| `sessions.provider_id` (logical FK → `providers.id`)                    | `string`/Bun `VARCHAR` — `tenant.go:85`; `TEXT` — `000001_init.up.sql:118`                                                      | `UUID`                         | VIOLATION                        |
| `sessions.consumer_id` (logical FK → `consumers.id`)                    | `string`/Bun `VARCHAR` — `tenant.go:86`; `TEXT` — `000001_init.up.sql:119`                                                      | `UUID`                         | VIOLATION                        |
| `providers.id` (PK)                                                     | `uuid.UUID` — `tenant.go:111`; `TEXT` — `000001_init.up.sql:138`                                                                | `UUID`                         | VIOLATION (model/template drift) |
| `providers.org_id` (logical org scope)                                  | `*string`/Bun `VARCHAR NULL` — `tenant.go:113`; `TEXT NULL` — `000001_init.up.sql:139`                                          | `TEXT` natural-key exception   | Class OK; exact tag drift        |
| `providers.default_schedule_id` (logical FK → `provider_schedules.id`)  | `*uuid.UUID NULL` — `tenant.go:120`; template column absent after `000001_init.up.sql:145`                                      | `UUID` while coexistence lasts | MISSING template                 |
| `consumers.id` (PK)                                                     | `uuid.UUID` — `tenant.go:131`; `TEXT` — `000001_init.up.sql:153`                                                                | `UUID`                         | VIOLATION (model/template drift) |
| `provider_schedules.id` (PK)                                            | `uuid.UUID` — `tenant.go:144`; template table absent                                                                            | `UUID`                         | MISSING template                 |
| `provider_schedules.provider_id` (logical FK → `providers.id`)          | `uuid.UUID` — `tenant.go:145`; template table absent                                                                            | `UUID`                         | MISSING template                 |
| `org_settings.id` (PK)                                                  | `uuid.UUID` — `tenant.go:167`; `UUID` — `000001_init.up.sql:162`                                                                | `UUID`                         | OK                               |
| `org_settings.org_id` (logical org scope)                               | `string`/Bun `VARCHAR` — `tenant.go:168`; `TEXT` — `000001_init.up.sql:163`                                                     | `TEXT` natural-key exception   | Class OK; exact tag drift        |
| `availability_blocks.id` (PK)                                           | `uuid.UUID` — `apps/core/internal/models/availability.go:50`; `UUID` — `apps/core/migrations/000020_availability_ddl.up.sql:60` | `UUID`                         | OK                               |
| `availability_blocks.provider_id` (logical FK → `providers.id`)         | `string type:text` — `availability.go:51`; `TEXT` — `000020_availability_ddl.up.sql:61`                                         | `UUID`                         | VIOLATION                        |
| `availability_overrides.id` (PK)                                        | `uuid.UUID` — `availability.go:74`; `UUID` — `000020_availability_ddl.up.sql:86`                                                | `UUID`                         | OK                               |
| `availability_overrides.provider_id` (logical FK → `providers.id`)      | `string type:text` — `availability.go:75`; `TEXT` — `000020_availability_ddl.up.sql:87`                                         | `UUID`                         | VIOLATION                        |
| `provider_settings.provider_id` (PK + logical FK → `providers.id`)      | `string type:text` — `availability.go:96`; `TEXT` — `000020_availability_ddl.up.sql:107`                                        | `UUID`                         | VIOLATION                        |
| `org_booking_policies.org_id` (natural PK / logical org scope)          | `string type:text` — `availability.go:112`; `TEXT` — `000020_availability_ddl.up.sql:122`                                       | `TEXT` natural-key exception   | OK                               |
| `audit_log.actor_id` (polymorphic actor, not an entity FK)              | `*string`/Bun `VARCHAR NULL` — `audit_bun.go:25`; `TEXT NULL` — `000017:27`                                                     | `TEXT` polymorphic exception   | Class OK; exact tag drift        |
| `audit_log.resource_id` (polymorphic resource, not an entity FK)        | `string`/Bun `VARCHAR` — `audit_bun.go:32`; `TEXT` — `000017:36`                                                                | `TEXT` polymorphic exception   | Class OK; exact tag drift        |
| `audit_log.id` (PK)                                                     | `uuid.UUID` — `apps/core/internal/models/audit_bun.go:20`; `UUID` — `apps/core/migrations/000017_audit_template.up.sql:24`      | `UUID`                         | OK                               |
| `audit_log.session_id` (nullable logical FK → `sessions.id`)            | `*uuid.UUID` — `audit_bun.go:27`; `UUID NULL` — `000017_audit_template.up.sql:31`                                               | `UUID`                         | OK; FK unenforced                |
| `audit_log_outbox.id` (PK)                                              | `uuid.UUID` — `audit_bun.go:49`; `UUID` — `000017_audit_template.up.sql:49`                                                     | `UUID`                         | OK                               |
| `audit_log_outbox.audit_log_id` (unique logical FK → `audit_log.id`)    | `uuid.UUID` — `audit_bun.go:50`; `UUID` — `000017_audit_template.up.sql:50`                                                     | `UUID`                         | OK; FK unenforced                |
| `audit_log_outbox.tenant_id` (routing key, not a `tenants.id` FK)       | `string`/Bun `VARCHAR` — `audit_bun.go:51`; `TEXT` — `000017_audit_template.up.sql:51`                                          | `TEXT` routing exception       | Class OK; exact tag drift        |

#### Booking/search specifications not implemented as models or SQL

These rows are specifications, not executable drift. TKT-154 must update the
stale type spellings when their owners implement them; they may not be used to
justify keeping implemented UUID keys as TEXT.

| Table.column (role)                            | Current type/evidence                                                                    | Intended | Status         |
| ---------------------------------------------- | ---------------------------------------------------------------------------------------- | -------- | -------------- |
| `slots.id` (PK)                                | `UUID` — `docs/architecture/table-schemas.md:186`                                        | `UUID`   | Spec OK        |
| `slots.provider_id` (logical FK)               | `TEXT` — `table-schemas.md:187`                                                          | `UUID`   | Spec violation |
| `holds.id` (PK)                                | `UUID` — `table-schemas.md:206`                                                          | `UUID`   | Spec OK        |
| `holds.slot_id` (logical FK)                   | `UUID` — `table-schemas.md:207`                                                          | `UUID`   | Spec OK        |
| `holds.booking_id` (nullable logical FK)       | `UUID` — `table-schemas.md:208`                                                          | `UUID`   | Spec OK        |
| `holds.provider_id` (logical FK)               | `TEXT` — `table-schemas.md:209`                                                          | `UUID`   | Spec violation |
| `holds.consumer_id` (logical FK)               | `TEXT` — `table-schemas.md:210`                                                          | `UUID`   | Spec violation |
| `holds.org_id` (logical org scope)             | `TEXT` — `table-schemas.md:211`                                                          | `TEXT`   | Spec OK        |
| `payments.id` (PK)                             | `UUID` — `table-schemas.md:225`                                                          | `UUID`   | Spec OK        |
| `payments.booking_id` (logical FK)             | `UUID` — `table-schemas.md:226`                                                          | `UUID`   | Spec OK        |
| `payments.consumer_id` (logical FK)            | `TEXT` — `table-schemas.md:227`                                                          | `UUID`   | Spec violation |
| `payments.org_id` (logical org scope)          | `TEXT` — `table-schemas.md:228`                                                          | `TEXT`   | Spec OK        |
| `payouts.id` (PK)                              | `UUID` — `table-schemas.md:248`                                                          | `UUID`   | Spec OK        |
| `payouts.provider_id` (logical FK)             | `TEXT` — `table-schemas.md:249`                                                          | `UUID`   | Spec violation |
| `payouts.org_id` (logical org scope)           | `TEXT` — `table-schemas.md:250`                                                          | `TEXT`   | Spec OK        |
| `payouts.payment_id` (logical FK)              | `UUID` — `table-schemas.md:251`                                                          | `UUID`   | Spec OK        |
| `provider_embeddings.id` (PK)                  | `UUID` — `docs/tickets/TKT-106h-search-db-schema.md:39`; `UUID` — `table-schemas.md:290` | `UUID`   | Spec OK        |
| `provider_embeddings.provider_id` (logical FK) | `UUID` — `TKT-106h-search-db-schema.md:40`; conflicting `TEXT` — `table-schemas.md:291`  | `UUID`   | Spec drift     |

### Convergence rule (one rule, per-class reasoning)

**Every model-backed entity key is UUID: surrogate `id` PKs and every logical
FK to such a PK use the same PostgreSQL `UUID` type. Only keys intentionally
detached from a UUID-backed entity stay `TEXT`: natural/business org keys,
tenant/audit routing keys, polymorphic actor/resource keys, slugs, and opaque
idempotency keys.**

- Provider and consumer entity refs (`provider_id`, `consumer_id`) are UUID
  because `providers.id` and `consumers.id` are server-generated UUID PKs
  (`tenant.go:111,131`); this also makes every provider predicate/join
  type-native and B-tree-indexable.
- Booking/session/schedule/outbox refs (`session_id`, `booking_id`,
  `default_schedule_id`, `audit_log_id`) stay UUID because their target PKs
  are UUID. `provider_schedules.id/provider_id` stay UUID.
- `org_id` stays TEXT because this repository has no canonical
  organization UUID PK; `org_booking_policies.org_id` is therefore the
  explicit natural-PK exception. Outbox `tenant_id`, audit
  actor/resource IDs, slugs, and opaque idempotency keys are not FKs to the
  UUID entity class and stay TEXT.
- Wire/API IDs remain strings only at the boundary, parsed/validated as UUID
  text before database access. A product slug is resolved through the unique
  `providers.slug` index to `providers.id`; availability queries must not
  join slug text to UUID storage.

### Direction, cost, and migration safety

**Ruling: converge implementation/template TEXT entity refs and the stale
TEXT provider/consumer template PKs to UUID (TEXT/UUID → UUID), not UUID →
TEXT.** The runtime model, `provider_schedules`, and TKT-106h embeddings already
establish UUID as the provider identity; slug remains a separate lookup key.
This does not reopen ADR-007 §7: TKT-142 decision (e)/R7 explicitly transferred
the provider-id type spelling to TKT-148. After rollout TKT-153 can bind the
parsed UUID and use
`p.id = ab.provider_id` / `ps.provider_id = p.id` directly, so both the UUID
PK and provider-leading availability indexes remain usable
(`apps/core/internal/availability/bun_store.go:45-86,155-160,227-277`).

The rejected UUID→TEXT direction is mechanically cheaper for an already-UUID
value (`uuid::text` is lossless), but it rewrites the canonical provider and
consumer ID form, discards database-level UUID validation, contradicts the
runtime model and existing UUID consumers, and leaves `provider_schedules`
needing a reverse rewrite. Both same-type joins are indexable; the ruling is
for canonical typed identity, not because TEXT joins are inherently unindexed.

TEXT→UUID is **not** an `ALTER ... USING id::uuid` cleanup. Before TKT-154 can
apply anything, inventory every tenant schema for malformed/non-UUID values,
orphans, duplicate `provider_settings` keys, and schedule references; take a
restored backup; and assess lock/rewrite duration. Empty or fully valid tables
may use the generated paired `ALTER ... TYPE UUID` up/down. Non-empty,
high-volume tables use batched backfill plus an expand/migrate/contract plan.
Any non-UUID value blocks the contract phase: TKT-154 must open a separately
reviewed identity-reconciliation/backfill ticket rather than discard or guess
an identity. Rollback from a UUID column to canonical TEXT is lossless, but
requires the matching down migration, index rebuild/verification, and proof
that deployed callers still accept the text form. `CREATE TABLE IF NOT
EXISTS` in `EnsureTenantSchema` creates correct new schemas; it does **not**
retype existing columns.

### `provider_schedules` and template sync specification (TKT-154 only)

1. Keep the TKT-142 decision (a) unchanged: blocks + overrides are the
   normative write model; slots are derived. TKT-149 deferred R5 contract, so
   TKT-154 may synchronize the coexistence table but must not invent a
   backfill format, drop it, or remove `providers.default_schedule_id`.
2. Change the model-backed fields in the Go-first order required by
   `docs/architecture/migration-policy.md`: `provider_id`/`consumer_id` and
   the three availability provider columns become `uuid.UUID` with
   `type:uuid`; retained TEXT fields receive `type:text`; all models remain in
   `TenantModels()`; generate the versioned up/down SQL; keep model + SQL in
   one commit.
3. Make the effective `tenant_template` match `TenantModels()`: provider and
   consumer PKs are UUID; booking/session entity refs are UUID; the missing
   `provider_schedules` table and all currently missing provider columns are
   represented; availability/provider-settings provider keys are UUID;
   `org_id`/routing/polymorphic keys stay TEXT. The template entry is
   explicitly coexistence-only and retirement-bound; it is not a second shape
   decision.
4. Keep `availability_blocks`/overrides without `org_id`, preserve
   `(provider_id, is_active)` and `(provider_id, start_date, end_date)`, and
   update `table-schemas.md` plus `docs/architecture/schema-erd.md` in the
   build commit. Do not edit applied migration history merely to make a static
   test green; the gate must compare the effective post-migration state.
5. TKT-153 removes SQL-side `::text` casts only after every target tenant
   schema is UUID and old/new application compatibility is proven. A
   representative `EXPLAIN` must show the UUID PK/provider-leading index path,
   not a sequential provider scan.

### TKT-106h factory refresh handoff

The checklist is filed on TKT-106h as well as specified here:

- Re-consume the TKT-154 Bun model; do not copy its current TEXT snippets.
  TKT-106h already uses UUID for `provider_embeddings.provider_id` (`:40`),
  so availability `provider_id` becomes UUID too.
- Generate provider fixtures once with `uuid.New()` and pass IDs as bound
  parameters; keep `p_scope` only as `Provider.Slug`, never as `Provider.ID`.
- Exercise `NewTenantDB`, empty-schema `EnsureTenantSchema`, and re-run
  convergence. Separately prove the versioned migration handles a
  pre-existing TEXT schema; `IfNotExists` alone is not conversion.
- Refresh templates, DDL docs, query fixtures, and indexes together; a
  factory change without schema parity is incomplete.
- Run both existing parity tests plus the live UUID round-trip and indexed
  provider lookup in TKT-154.

### `model≡SQL` gate definition

Extend the existing TKT-149 tests; do not add a third checker:

- `TestAvailabilityModelSQLParity`
  (`apps/core/internal/models/availability_test.go:201-241`) currently compares
  column names only. Extend it to compare normalized PostgreSQL base type,
  nullability, default, and PK membership in both directions for the four
  availability models and the effective generated template migration.
- `TestTenantModelsParityWithTenantTemplate`
  (`apps/core/internal/provision/tenant_tables_test.go:180-302`) currently
  checks a hard-coded one-way model column map. Replace that expectation with
  the effective template/catalog shape for every in-scope `TenantModels()`
  table, including audit and coexistence tables; compare table/column sets,
  normalized type, nullability, default, PK, and any explicitly declared FK
  target/type. Logical FKs absent from SQL remain an explicit inventory fact,
  not synthetic constraints invented by the test.

Any missing/extra table or column, type/default/nullability/PK mismatch, or
declared-FK target/type mismatch is a non-zero test error naming
`table.column expected/actual`; review/CI fails. The gate is database-lead
owned; TKT-154 wires and proves it. It runs in `apps/core` through
`make test` / `go test ./...` and is a required TKT-154 gate. The resolved Nx
`core:test` target is currently `nx:noop`, so TKT-154 must either wire that
target to the real Go test or cite CI evidence that invokes the Makefile;
calling the current Nx target a passing gate is false.

### Models baseline-red assessment

Convergence alone does **not** retire either model test:

- `TestEnsureTenantSchemaIdempotentAndConvergesEmptySchema` inserts `'p_itest'`
  at `tenant_integration_test.go:197`; a UUID provider column will still reject
  it. TKT-154 must bind a generated UUID and include the now-required `slug`.
- `TestNewTenantDBRuntimeScoping` already inserts `uuid.New()` at `:291`; its
  failure is the later predicate `id = 'p_scope'` at `:318`, which confuses
  slug with ID. It must query by `prov.ID`.

With the required fixture refresh and a live green run, TKT-154 can retire both
failures (nominally 7 baseline reds → 5), but the schema conversion by itself
cannot and must not be credited with doing so.

### TKT-142 dependency

Satisfied. TKT-142 is `done` (`TKT-142-availability-schema-reconciliation.md:5`,
commit `324bf65`); its decision (e) explicitly hands type deltas to TKT-148.
This ticket applies that type-only handoff and does not reopen or duplicate the
TKT-142 shape decisions.

## Decision log (reasoning required)

| Date       | Decision                                                                                               | Reasoning                                                                                                                                                                                                                                                                                                     | Alternatives rejected (and why)                                                                                                                                                                           |
| ---------- | ------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as draft patch, sequenced on TKT-142's shape decision                                              | Type convergence inside an undecided shape risks rework; patch scope (no behavior change) keeps it review-light                                                                                                                                                                                               | Converging types before the shape lands (rejected: shape change could void the sweep)                                                                                                                     |
| 2026-09-25 | **Rule:** model-backed entity PKs and FKs are UUID; detached natural/routing/polymorphic keys are TEXT | Provider/consumer/session/booking/schedule/outbox targets are server-generated UUID PKs; exact target-type equality is a schema contract. No organization UUID entity exists, so `org_id` and audit routing/polymorphic keys remain TEXT; slugs and opaque idempotency keys are not PK/FKs                    | All-text identity (rejected: discards the established runtime UUID contract); converting `org_id` speculatively (rejected: no canonical target PK)                                                        |
| 2026-09-25 | **Direction:** TEXT/UUID → UUID, not UUID → TEXT                                                       | Runtime models, `provider_schedules`, and TKT-106h embeddings already make UUID the provider identity; a same-type join is B-tree-indexable and retains slug as a separate lookup. UUID→TEXT is cheaper for valid values but rewrites canonical IDs, weakens validation, and forces reverse model/query churn | UUID→TEXT (rejected: canonical identity and wider blast radius); keeping casts/type-agnostic joins (rejected: current `p.id::text` path can scan the provider PK)                                         |
| 2026-09-25 | Gate TEXT→UUID on per-tenant preflight, backup, and a reversible staged plan                           | A cast can fail on non-UUID live values or lock/rewrite a hot table. Inventory, restore proof, lock budget, and malformed/orphan handling are required; non-UUID data gets a separate reconciliation ticket rather than guessed or discarded                                                                  | Blind `USING ...::uuid` (rejected: unsafe/fails on live data); automatic UUID invention (rejected: breaks referential meaning); heavy backfill hidden in this design slice (rejected: scope and rollback) |
| 2026-09-25 | Synchronize `provider_schedules` as coexistence-only; do not execute TKT-142 R5 contract here          | TKT-142 made blocks+overrides normative and TKT-149 deliberately deferred schedule backfill/drop. Template parity must describe current coexistence without reopening shape or guessing the unspecced weekly JSON                                                                                             | Dropping/redefining schedules in TKT-154 (rejected: duplicates TKT-142 shape and needs a data runbook); omitting the table from parity (rejected: leaves known template drift)                            |
| 2026-09-25 | Extend the two TKT-149 parity tests into the sole model≡SQL gate                                       | The availability test has only bidirectional column names; the tenant-template test has only a hard-coded one-way model column map. Extending the named tests preserves ownership and catches table, type, nullability, default, PK, and declared-FK drift                                                    | A third checker (rejected: parallel policy); manual-only review (rejected: not regression-proof); trusting `core:test` now (rejected: resolved Nx target is `nx:noop`)                                    |
| 2026-09-25 | Do not credit type convergence alone with retiring the two model reds; TKT-154 refreshes both fixtures | `'p_itest'` remains an invalid UUID insert, and the scoping test's UUID row is queried using slug `'p_scope'`. Valid generated UUID fixtures can retire both, but only as separately verified test work                                                                                                       | Calling malformed fixtures schema failures (rejected: hides test bugs); weakening providers to TEXT (rejected: violates the canonical rule)                                                               |
| 2026-09-25 | TKT-142 dependency is satisfied; consume its type handoff only                                         | TKT-142 is done at commit `324bf65`, and decision (e) explicitly transferred the type deltas to TKT-148 after the shape landed                                                                                                                                                                                | Reopening ADR-007/TKT-142 shape (rejected: accepted decision and no current ambiguity); time-boxed competing interim rule (rejected: no longer needed)                                                    |

## Acceptance criteria

- [x] Convergence rule recorded with per-class reasoning; inventory complete with per-column current/intended type and violation status. (Post-sweep zero-violations verification is TKT-154's AC1, where it already lived — this design ticket does not execute the sweep.)
- [x] `provider_schedules`/template sync specified; 106h factory refresh note filed against TKT-106h (`TKT-106h:190`); sync execution tracked in TKT-154.
- [x] `model≡SQL` gate defined — extends TKT-149's `TestAvailabilityModelSQLParity` + `TestTenantModelsParityWithTenantTemplate` (bidirectional table/column presence, type, nullability, default, PK, declared FKs) rather than forking a parallel mechanism; owner database-lead; wiring tracked in TKT-154 (blocked on TKT-172 — `core:test` is currently `nx:noop`).
- [x] TKT-142 dependency recorded; no shape decision duplicated here.

## Verification

Design-slice evidence (2026-09-25; no test runner or migration command run):

- Re-read the complete TKT-148 ticket and migration policy first, then current
  Bun models, `000001`/`000017`/`000020`, TKT-106h, TKT-142, TKT-149, TKT-153,
  TKT-154, both named parity tests, and the two live model tests cited above.
- Resolved Nx project evidence: `core:test` currently has `nx:noop`; therefore
  the future gate requires real Make/Go execution or Nx wiring, not a green
  no-op claim.
- Targeted `git diff --check` for the ticket/handoff/session files: clean.
- No models, migrations, DDL, factories, queries, or `migrate diff` were edited
  or executed; no commit or push.

## Risks / open questions

- TEXT→UUID (or reverse) alters existing columns — needs a migration-safety callout if any live data exists.
- If TKT-142 stalls, this ticket stalls with it; consider a time-boxed interim rule.

### TKT-154 risks carried forward (2026-09-25)

- The TKT-142 stall risk is discharged; the migration-safety risk is addressed
  by preflight + expand/migrate/contract, but live row counts and malformed IDs
  remain unknown and can force a separate backfill ticket.
- `EnsureTenantSchema`'s `CREATE TABLE IF NOT EXISTS` only converges empty/new
  schemas. Existing TEXT columns require the versioned/per-tenant path.
- TKT-149 already found `000001`/`000017` three-part template names
  non-executable. TKT-154 cannot claim an effective catalog parity gate until
  that template-migration blocker is resolved; it must not bypass the gate by
  editing historical SQL solely to satisfy a string matcher.
- Removing TKT-153's casts is a rollout step, not part of the column ALTER.
  Prove old/new caller compatibility and an indexed `EXPLAIN` plan first.
