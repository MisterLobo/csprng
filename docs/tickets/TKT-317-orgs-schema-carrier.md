<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Orgs schema carrier — orgs table, uuid.Nil sentinel, providers.org_id FK, OrgID guard removal

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, database, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** architect (author/cutter); backend-lead (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`

## Goal

When this ticket is done, the amendment decided by ADR-038a is buildable from a single carrier: the tenant-local `orgs` table exists with `id` TEXT and the `uuid.Nil` sentinel mapping enforced by a database CHECK, `providers.org_id` references `orgs.id` with `ON DELETE SET NULL`, org deletion forces status re-evaluation plus a tenancy-level audit entry, and both OrgID guards (`saga.go:1006`, `service.go:491`) admit independents with `status = 'active'` while still refusing inactive providers.

## Background / context

ADR-038a (`docs/adr/ADR-038a-vertical-policy-subject.review-backend-r15.md`) amends ADR-038 D4 and the bound-dependency product ruling: independents are C-side actors inside a marketplace tenancy and are bookable; the `ind_` schema is retired; the org-as-tenant vs non-tenant-org distinction is decided at org-creation time and carried by a tenant-local `orgs` table with a sentinel convention (D7–D9). ADR-038a is `draft` pending both halves' ACCEPT (backend REQUEST-CHANGES round 15 being fixed; security PENDING), so this ticket is `draft` and no implementation starts until ADR-038a is `accepted` (the user's decision alone). At HEAD both booking guards are still active: `apps/core/internal/booking/saga.go:1006` reads `if !provider.Active || provider.OrgID == ""` and `apps/core/internal/booking/service.go:491` refuses on `provider.OrgID == ""`. No `orgs` table exists yet; `providers.org_id` already carries TEXT type (`apps/core/internal/models/tenant.go:217`). Parent ticket: [TKT-103](TKT-103-vertical-policy-approval.md). ADR: [ADR-038a](../adr/ADR-038a-vertical-policy-subject.review-backend-r15.md).

## Scope

- In scope:
  - The `orgs` table Go-first chain (Bun model with `id` TEXT, `TenantModels()` registration, `migrate diff` SQL, parity-list entry, ERD update) — one atomic commit, owner backend-lead.
  - The sentinel: exhaustive mapping (NULL = non-tenant org, `uuid.Nil` = org-as-tenant, any other UUID forbidden), the CHECK on `tenant_id`, and the door rule (a handle resolving `uuid.Nil` refused; never a join key to `public.tenants`).
  - The `providers.org_id` FK to `orgs.id` with `ON DELETE SET NULL`; org deletion detaches providers, writes a tenancy-level audit entry naming the detached providers and actor, and forces status re-evaluation (detached providers leave the active set until the marketplace release re-decides).
  - Removal/relaxation of the OrgID clause at `apps/core/internal/booking/saga.go:1006` and the `service.go:491` refusal, refusing on `!provider.Active` only.
  - The ADR-038a AC pass bars: parity, FK SET NULL plus audit plus re-evaluation, sentinel-only-for-org-as-tenants, CHECK rejects a third value, no-org-without-row, independent bookable at both booking layers, inactive refused.
- Out of scope / non-goals:
  - Vertical resolution, requirement sets, and the release decision itself — owned by TKT-103d; this ticket consumes the release decision's output (`providers.status`) but does not write it.
  - The ADR-036 public tenant directory side of the `ind_` retirement — ADR-036 (draft) owns it.
  - Promotion of a non-tenant org to org-as-tenant (autonomy) — ADR-038a D5 defers it; this ticket does not design or implement it.
  - Onboarding UX — the onboarding flow's decision is consumed as the write path for the `orgs` row; the flow's UI is not this ticket's.
- Scope boundary (consumed interfaces):
  - `providers.org_id` column — this ticket owns the FK to `orgs.id`; the `providers` model (owner: backend model lane) owns the column's TEXT type, which this ticket only references.
  - Tenant-model parity harness (`TestTenantModelsParityWithTenantTemplate`) — this ticket adds the `orgs` entry; the harness itself is owned by the provision lane and is not modified beyond the entry.
  - Booking gates (`saga.go` ReserveSlot, `service.go` booking service) — this ticket relaxes the OrgID clause at both layers; TKT-103d owns vertical resolution, not these gates.
  - `public.tenants` — consumed only as a forbidden join target for the sentinel; this ticket does not read or write it.

## Prerequisites

- WHAT infra: the sanctioned scratch Postgres venue (`pgtest`, port 15432) for the migration/FK test bars; DSN `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`, env var `CSPRNG_RLS_TEST_DATABASE_URL`.
- HOW to reach it: `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` (the parity test itself uses a deliberately unreachable DSN and needs no network).
- WHO provisions it: the `pgtest` Tilt resource; nothing else may depend on it.
- STOP LINE: if 15432 is closed, probe the venue, record the closed port in `## Verification`, and stop — never improvise a role, database, or port, and never point a test at 5432.

## Implementation details

- `orgs` Bun model (committed): `ID string` with `bun:"id,pk,type:text"`; `TenantID *uuid.UUID` with `bun:"tenant_id,nullzero,type:uuid"` (`tenant_id` UUID nullable — the repo's established nullable-UUID shape, e.g. `apps/core/internal/models/audit_bun.go:27`; a `*string` spelling is not used) carrying only NULL or `'00000000-0000-0000-0000-000000000000'`; `CreatedAt time.Time` with default `now()`. No other columns — in particular no `kind` column (ADR-038a rejected it; the sentinel plus CHECK carry the distinction).
- CHECK (committed, emitted from the single-source `TableCheck` descriptor, never hand-written): `CHECK (tenant_id IS NULL OR tenant_id = '00000000-0000-0000-0000-000000000000')`. Bun cannot render CHECKs from struct tags (no `check:` option in `schema/table.go` — `apps/core/internal/models/availability.go:20`); the descriptor is consumed by the `migrate diff` migration SQL and by `tenantExtraChecks()` at runtime and is pinned by a parity test, following the `AvailabilityChecks` pattern (`apps/core/internal/models/availability.go:153`).
- Detach seam (committed): the org-deletion service path (the service that deletes the `orgs` row) — in one transaction it deletes the org (DB `ON DELETE SET NULL` detaches providers), writes the tenancy-level audit entry, and forces status re-evaluation. A database trigger is explicitly NOT the seam — the audit writer and release-decision seam are service-layer.
- FK (committed): `providers.org_id` TEXT, nullable, `REFERENCES orgs(id) ON DELETE SET NULL`, same-schema (`tenant_{tid}`).
- Detach audit record (committed shape): a tenancy-level audit entry per org deletion, recording the deleted org id, the actor, and every detached provider id. No new event types, no new RPCs, no gateway changes — the seam is the database row plus the existing audit writer.
- Booking gate (committed): both `saga.go` ReserveSlot and `service.go` refuse iff `!provider.Active`; `OrgID == ""` is admitted as the legitimate independent state.
- Row location (committed): one `orgs` row per schema participation — a row in the org's own tenant schema with `uuid.Nil` for org-as-tenant identity, a row in each participating tenancy's schema with NULL for that participation; no cross-schema resolution.
- Interfaces consumed: `providers.org_id` (boundary above), parity harness (boundary above), `public.tenants` as forbidden join target (boundary above).

## Plan

1. Add the `orgs` Bun model (`id` TEXT, `tenant_id` UUID nullable as `*uuid.UUID`, `created_at`) and register it in `TenantModels()` (`apps/core/internal/models/tenant.go:371`); declare the sentinel CHECK as a single-source `TableCheck` descriptor, generate migration SQL with `migrate diff`, add the parity-list entry for `orgs` in `TestTenantModelsParityWithTenantTemplate` (`apps/core/internal/provision/tenant_tables_test.go:193`), and update `docs/architecture/schema-erd.md` — model and SQL in one atomic commit (owner: backend-lead).
2. Add the `providers.org_id` FK (`ON DELETE SET NULL`) and the sentinel CHECK in the same migration; wire org deletion on the org-deletion service path (the seam; not a database trigger) to write the tenancy-level audit entry (deleted org id, actor, detached provider ids) and to force status re-evaluation of detached providers (owner: backend-lead with security review of the door rule).
3. Remove/relax the OrgID clause at `apps/core/internal/booking/saga.go:1006` and the `service.go:491` refusal so both layers refuse on `!provider.Active` only (owner: backend-auth).
4. Add the test bars per acceptance criterion below (owner: backend-testing; venue per `## Prerequisites`).
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Cut TKT-317 as the single carrier for ADR-038a's D7–D9 artifacts plus the guard removal and test bars; status `draft`, blocked on ADR-038a reaching `accepted` (the user's decision alone). | ADR-038a Deferred items 1–5 named no carrier ("no ticket exists yet"); rubric criterion C makes a rule with no carrier unreachable. One carrier keeps D8's ship-together atomic unit in one lane and one close bar. The draft status follows the ADR acceptance gate — `reviewed` is never sufficient to start implementation. | Splitting the carrier per Deferred item — rejected: D8 requires the artifacts to ship together or not at all. Surfacing the guard work on TKT-103d — rejected: TKT-103d owns vertical resolution, and the ADR-038a fix set rules one carrier. |
| 2026-11-06 | Priority P4. | The band reflects ruled controls that exist and are unenforced with no live exposure: the sentinel guard, the detach fail-closed rule, and the FK are decided by ADR-038a but unbuilt, and no `orgs` table exists so nothing is live today. Ordering follows the ADR acceptance gate above priority in every case. | P3 (enabling work on an accepted decision) — rejected: ADR-038a is `draft`, not `accepted`, so the P3 premise does not hold. P6 (record correctness) — rejected: this ticket builds schema, not bookkeeping. |
| 2026-11-06 | Round-16 fix (detach seam): named the org-deletion service path as the detach seam (Implementation details; Plan step 2; ADR-038a D9/Deferred 5); a database trigger is explicitly not the seam. The rule is unchanged — audit AND re-evaluation, fail-closed. | The ticket required audit + re-evaluation but the seam was unnamed, so the implementer could not tell which path to wire. The service path is the only seam that can write the audit entry and drive the release re-evaluation in the same transaction. | Database trigger — rejected: the audit writer and release-decision seam are service-layer. |
| 2026-11-06 | Round-16 fix (CHECK mechanism): the sentinel CHECK is emitted from the single-source `TableCheck` descriptor, consumed by migration SQL and `tenantExtraChecks()`, pinned by a parity test (following `AvailabilityChecks`). Bun cannot render CHECKs from struct tags — there is no `check:` option in `schema/table.go` (`apps/core/internal/models/availability.go:20`), so a tag would implement nothing. | A CHECK with no emitter is unenforceable text; the `TableCheck` pattern is the tree's proven single-source path and keeps the migration shape and the runtime shape from drifting. | Bun tag — rejected: no such option exists. Hand-written CHECK only — rejected: no drift pin. |
| 2026-11-06 | Round-16 fix (`orgs.tenant_id` Go type): aligned to `*uuid.UUID` `tenant_id` UUID nullable (Implementation details; Plan step 1; ADR-038a D8), matching the repo's established nullable-UUID shape (audit_bun.go:27). | The prior `*string` + `type:uuid` spelling is not the shape the repo's nullable-UUID fields carry, and ADR-038a and this ticket disagreed. One shape, stated both places. | `*string` — rejected: not the established shape. |
| 2026-11-06 | Round-16 fix (ERD file): the ERD update now names `docs/architecture/schema-erd.md` (Plan step 1; Files touched). The migration policy §1 names this file as the one schema changes refresh in the same commit; the Files-touched row previously pointed at the ADR file. | An unnamed ERD step is an unfindable step. | Leaving the ADR reference — rejected: the ERD lives in schema-erd.md. |
| 2026-11-06 | Round-16 verdicts recorded: security ACCEPT B (3 non-blocking notes — Deferred-6 revisit trigger, detach seam, `*uuid.UUID` wording), backend REQUEST-CHANGES B− (5 findings, all fixed this pass); ADR-038a's superseding round-16 rubric and dated verdict rows carry the grades. | The ticket's Background still described ADR-038a as awaiting both halves; the security half's verdict and the backend findings must be visible to anyone picking this ticket up. | — |

## Acceptance criteria

- [ ] AC1 — DDL parity: the tenant-template parity test covers `orgs` and passes. Bar: `cd apps/core && go test ./internal/provision/ -run TestTenantModelsParityWithTenantTemplate -count=1 -v` → exit 0, `--- PASS: TestTenantModelsParityWithTenantTemplate`.
- [ ] AC2 — FK SET NULL: deleting an org detaches its providers instead of deleting them. Bar: `cd apps/core && go test ./internal/models/ -run TestOrgsFKSetNull -count=1 -v` → exit 0, `--- PASS: TestOrgsFKSetNull`.
- [ ] AC3 — Detach audit: org deletion writes a tenancy-level audit entry naming the actor and every detached provider id. Bar: `cd apps/core && go test ./internal/models/ -run TestOrgsDetachAudit -count=1 -v` → exit 0, `--- PASS: TestOrgsDetachAudit`.
- [ ] AC4 — Detach re-evaluation (fail-closed): detached providers leave the active set and are refused by the booking gate until the marketplace release re-decides. Bar: `cd apps/core && go test ./internal/models/ -run TestOrgsDetachReevaluatesStatus -count=1 -v` → exit 0, `--- PASS: TestOrgsDetachReevaluatesStatus`.
- [ ] AC5 — Sentinel only for org-as-tenants: a test asserts `uuid.Nil` appears only on org-as-tenant rows and NULL on every other org row. Bar: `cd apps/core && go test ./internal/models/ -run TestOrgsSentinelOnlyForOrgAsTenants -count=1 -v` → exit 0, `--- PASS: TestOrgsSentinelOnlyForOrgAsTenants`.
- [ ] AC6 — CHECK rejects a third value: inserting an org row with a non-nil, non-sentinel `tenant_id` fails. Bar: `cd apps/core && go test ./internal/models/ -run TestOrgsTenantIDCheckRejectsThirdValue -count=1 -v` → exit 0, `--- PASS: TestOrgsTenantIDCheckRejectsThirdValue`.
- [ ] AC7 — No org without a row: org creation writes an `orgs` row in every schema the org participates in. Bar: `cd apps/core && go test ./internal/models/ -run TestOrgsNoOrgWithoutRow -count=1 -v` → exit 0, `--- PASS: TestOrgsNoOrgWithoutRow`.
- [ ] AC8 — Independent bookable at both booking layers: a test admits an independent (`org_id = NULL`, `status = 'active'`) at the saga layer and at the service layer. Bar: `cd apps/core && go test ./internal/booking/ -run TestIndependentBookableAtBothLayers -count=1 -v` → exit 0, `--- PASS: TestIndependentBookableAtBothLayers`.
- [ ] AC9 — Inactive refused: a test refuses an inactive provider regardless of org affiliation at both booking layers. Bar: `cd apps/core && go test ./internal/booking/ -run TestInactiveRefusedRegardlessOfOrg -count=1 -v` → exit 0, `--- PASS: TestInactiveRefusedRegardlessOfOrg`.
- [ ] AC10 — Door rule: a handle resolving `tenant_id = uuid.Nil` is refused as a cross-tenant read and the sentinel is never a join key to `public.tenants`. Bar: `cd apps/core && go test ./internal/models/ -run TestOrgsSentinelDoorRefused -count=1 -v` → exit 0, `--- PASS: TestOrgsSentinelDoorRefused`.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- ADR-038a is `draft`: implementation is blocked on both halves returning ACCEPT and on the user's `accepted` decision; this ticket cannot close before then.
- The uncommitted worktree diff to `saga.go` (removing the :1006 OrgID clause) overlaps Plan step 3 — it must be landed or reverted by its owner, never cited as tree state.
- The dual-role org's per-participation rows (ADR-038a D7) mean onboarding must write every participation row atomically; a partial write leaves an org without a row in some schema (AC7).

## Files touched (TKT-317)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| `apps/core/internal/models/` (new `orgs` Bun model) | New model struct (`id` TEXT, `tenant_id` UUID nullable, `created_at`), registered in `TenantModels()` | (pending) |
| `apps/core/migrations/` (new `migrate diff` migration) | `orgs` table, sentinel CHECK, `providers.org_id` FK `ON DELETE SET NULL` | (pending) |
| `apps/core/internal/provision/tenant_tables_test.go` | Parity-list entry for `orgs` in `TestTenantModelsParityWithTenantTemplate` | (pending) |
| `apps/core/internal/booking/saga.go` | OrgID clause relaxed at :1006 (refuse on `!provider.Active` only) | (pending) |
| `apps/core/internal/booking/service.go` | OrgID refusal relaxed at :491 (refuse on `!provider.Active` only) | (pending) |
| `apps/core/internal/models/` and `apps/core/internal/booking/` tests | AC1–AC10 test bars | (pending) |
| `docs/architecture/schema-erd.md` | ERD update naming `orgs` and the `providers.org_id` FK | (pending) |
