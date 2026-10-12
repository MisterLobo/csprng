# Ticket: TKT-262 — pre-000037 tenant schemas lack the 125r KEK-identity columns, so every birth store fails closed; the WARN carries no error

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, database
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter)
- **Created:** 2026-10-12
- **Linked sessions:** `docs/sessions/2026-10-12.md`
- **Refs:** [TKT-125r](TKT-125r-kekidentity-leg-storage-transport.md) (writer 5→7 + 000037 template-only), [TKT-125s](TKT-125s-rootkek-random-genesis.md) (birth now sends 7 positions), [ADR-026](../adr/ADR-026-recording-key-hierarchy.md) (pins unaffected), [migration-policy §1](../architecture/migration-policy.md#1-go-first-migration-policy) (Go-first; 000037 already satisfied model→SQL — this ticket is runtime convergence, no new model fields, no chain migration owed)

## Goal

Pre-000037 tenant schemas converge to the model shape without data loss or re-provisioning, and the next store failure of this class is diagnosable from the log line.

## Background / context

**Symptom (user log 2026-10-12T10:26:02+0800).** `WARN server/handlers.go:249 auth grpc store: tenant write failed`, from `StoreWrappedKeys` at `apps/core/internal/server/auth_grpc.go:754`. That WARN fires ONLY on error from `authz.UpdateTenantUserWrappedKeys` (`auth_grpc.go:752-756`); the missing-row path (`rows == 0`, `auth_grpc.go:757-763`) returns `grpcAuthDenied` silently. So the row exists; the UPDATE errors. (Cut-lane verification: `handlers.go:249` is the shared `authLogWarn` helper's `log.Warn` call at `apps/core/internal/server/handlers.go:247-251` — every auth WARN carries that caller, so log attribution never identifies the call site; one more reason the message text must carry the error.)

**Mechanism (all cites re-verified in-tree by the cut lane).** [TKT-125r](TKT-125r-kekidentity-leg-storage-transport.md) grew `updateTenantUserWrappedKeysSQL` from 5 to 7 columns, unconditionally referencing `"wrapped_kek_identity"` / `"wrapped_kek_identity_nonce"` (`apps/core/internal/authz/tenant_identity_bun.go:147-157`). Migration 000037 adds them ONLY to `tenant_template.users` (`apps/core/migrations/000037_l1_kek_identity_columns.up.sql:109-110`). `EnsureTenantSchema` (`apps/core/internal/models/tenant.go:533-541`) builds tables via `CREATE TABLE ... IF NOT EXISTS` — a no-op for existing schemas — and its only follow-ups are the TKT-154 type conversion plus CHECKs/indexes/EXCLUDEs registries (`tenant.go:547-569`); there is NO additive-column pass. Callers are provision-time (`apps/core/internal/provision/provisioner.go:513` `ensureTenantTables`) and seed-time (`apps/core/internal/seed/store.go:147`) only — never per-request, never for already-provisioned tenants. Net: every tenant schema born before the 125r deploy lacks both columns, and every birth store against one fails closed with `column "wrapped_kek_identity" of relation "users" does not exist` → this WARN → `Unavailable: internal error` to the gateway. Fresh tenants (converged shape at creation) work. Second defect: the WARN at `auth_grpc.go:754` logs no error field (`authLogWarn("auth grpc store: tenant write failed")` — contrast `auth_grpc.go:702` / `:707`, which at least log a fingerprint), so the failure is undiagnosable from logs by design.

## Scope

- In scope:
  - (a) Idempotent additive-column convergence for existing tenant schemas, model-sourced (derive from `TenantModels()`, never a hand-listed column pair), transaction-scoped inside `EnsureTenantSchema` like the checks/indexes/exclusions registries (`tenant.go:550-569` precedent). The TRIGGER for already-provisioned tenants is explicitly lane-owned (provision-time vs ensure-on-open for the addressed schema vs migrate-CLI tenant pass vs startup reconcile — decide with a dated decision row WITH reasoning; constraints: no per-request DDL unless ruled unavoidable, no cross-tenant iteration without ruling per the AutoMigrate policy precedent, no data loss, re-runs are no-ops).
  - (b) The `auth_grpc.go:754` WARN carries the underlying error (e.g. `zap.Error`); same for the sibling store WARNs if the lane rules them in scope (decision row either way).
- Out of scope / non-goals:
  - New model fields or chain migrations (000037 landed).
  - Backfilling or dropping any data.
  - Touching the 125r COALESCE semantics or the fetch gate.
  - Gateway/web changes.

## Prerequisites

Live infra for AC1/AC2 proof: the sanctioned scratch venue at `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest` (role `csprngtest_app`, database `csprngtest`, port 15432 — never 5432). Probe 15432 before use; if unreachable, record the missing path and stop (never improvise a venue, never fall back to the durable cluster). No new role, database, or port for test work. Owner lane: backend-lead (implementation lane provisions/asserts inline — this ticket's proof needs infra it does not otherwise provision, but no prereq subticket is cut: the venue already exists and assertion is one probe).

## Plan

1. Reproduce on the sanctioned 15432 venue: a tenant users table at the pre-000037 shape (5 columns) fails the store path today (capture the WARN/error), proving the diagnosis before any change.
2. Implement idempotent additive-column convergence, model-sourced from `TenantModels()`, transaction-scoped inside `EnsureTenantSchema` (`tenant.go:550-569` precedent); decide and record the already-provisioned-tenant TRIGGER with a dated decision row WITH reasoning, observing the Scope constraints.
3. Carry the underlying error on the `auth_grpc.go:754` WARN; rule the sibling store WARNs in or out with a decision row either way.
4. Prove AC1–AC4 (failing-shape repro + byte-equal store/fetch with rows intact; idempotent re-run; parity + coverage; error-bearing log line).
5. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-12 | Cut TKT-262 on the Supervisor's live-verified diagnosis (condensed): the `auth grpc store: tenant write failed` WARN at `auth_grpc.go:754` fires only on UPDATE error (`:752-756`), never on missing row (`:757-763` silent denial) — so the row exists and the UPDATE errors; TKT-125r's 5→7 writer references identity columns that migration 000037 added only to `tenant_template.users`, while `EnsureTenantSchema` has no additive-column pass and runs only at provision/seed time — so every pre-125r tenant schema fails every birth store closed. | All file:line cites re-verified in-tree by the cut lane before writing; the chain from WARN to missing column has no gap (WARN exclusivity, unconditional 7-column UPDATE, template-only migration, no-op CREATE TABLE IF NOT EXISTS, provision/seed-only callers), so a ticket is owed, not a question. | Treating as transient/infra flake (rejected: the failure is deterministic per schema shape — fresh tenants work, pre-125r tenants fail every birth). |
| 2026-10-12 | Provisional Priority P1 (`verify`; product DRI ratifies via an append-only re-level row). | A committed store path returns `Unavailable` to a real caller on every birth for pre-125r tenants — the live-path correctness defect band; fail-closed with no data loss and no security/money consequence, so not P0/P2. | P3 rejected: this is not enabling work — a landed path is red, not waiting. P0/P2 rejected: nothing is exposed, lost, or moved; the failure is closed, not corrupting. |
| 2026-10-12 | Promote TKT-262 draft to open: scope agreed as cut (diagnosis plus AC1-AC5 plus the trigger-lane-owned constraint set), Supervisor dispatch as the agreement, no changes requested. | Dispatch states the ACs, names backend-lead as owner, and accepts the cut scope without findings; a bugfix with a settled in-tree-verified mechanism carries no review-loop gate, so promotion records the agreement and opens the ticket for the implementation lane. | Holding in draft for further review (rejected: no open findings exist and the mechanism cites are already re-verified in-tree). Re-cutting scope at promotion (rejected: append-only — any later scope change lands as a new dated row, not a rewrite). |
| 2026-10-12 | TRIGGER (scope-a, lane-owned): error-gated converge-once-retry-once on the addressed schema's COLUMNS ONLY, on both the store and fetch legs, plus the same pass inside `EnsureTenantSchema`'s transaction for the provision/seed doors. Happy path issues zero added statements; probe (`TenantSchemaNeedsColumnConvergence`: all `TenantModels()` tables present AND some model column missing) and retry run only after a statement already failed; missing-table shapes and non-canonical slug→schema mappings stay loud (never converge-by-ambiguity, never create a stray schema). | Provision-time-only leaves already-provisioned tenants broken (the defect itself). Migrate-CLI tenant pass and startup reconcile both iterate all tenants (migration-policy §5 rejects O(tenants)) and are operator-/restart-gated, so live births keep failing until someone runs them. Per-request full `EnsureTenantSchema` needs CREATE-on-database for extensions (fails closed NOSUPERUSER — measured `permission denied to create extension "vector"` on 15432) and couples emergency convergence to the unrelated TKT-154 preflight. Columns-only ALTER is least-privilege, additive (no data loss), idempotent (probe false forever after), single-schema. Fetch-leg mirror required: the model SELECT names the same columns, so a stale-shape fetch fails where a converged schema would miss — residual errors keep the generic-miss/no-oracle contract. | Provision-time-only (rejected: the defect). CLI tenant pass / startup reconcile (rejected: O(tenants), gated). Per-request full `EnsureTenantSchema` (rejected: extension privilege, preflight coupling, cost). |
| 2026-10-12 | Sibling store WARNs ruled OUT (scope-b): only the `auth grpc store: tenant write failed` line gains the error field (`zap.Error`); denial/wiring WARNs (`credential denied`, `untrusted issuer`, `subject mismatch`, `tenant unusable`, `no tenant directory/opener wired`, `tenant handle failed`) unchanged. | The diagnosed undiagnosable line is the storage-failure WARN exclusively. The siblings fire on auth decisions and wiring state, carry fingerprints by the no-enumeration contract, and attaching raw errors risks leaking token/tenant-existence signals past the generic-denial mapping — change beyond the defect class with oracle risk. (Cut-lane deviation noted: the brief's `:747` fingerprint claim was already corrected at cut — `tenant handle failed` carries no fields; this ruling covers it too.) | Carrying errors on all store WARNs (rejected: oracle/leak surface beyond the defect, review burden without diagnostic gain). |
| 2026-10-12 | AC3 cut-lane flag RESOLVED: `TestTenantModelsParityWithTenantTemplate` EXISTS (`apps/core/internal/provision/tenant_tables_test.go:193`, landed pre-ticket in the TKT-125r commit) and runs green — the cut note claiming no such name was a grep miss, not a gap. | The all-tenant half of the TKT-154 model≡SQL gate applies the reviewed chain including 000037 and compares every `TenantModels()` table bidirectionally; convergence draws its inventory from the identical `ddlparity.FromBun`-over-`TenantModels()` call, so the runtime target and the gate cannot drift — no second gate is owed. | Cutting a new parity test (rejected: duplicate gate). Treating AC3 as blocked (rejected: flag factually wrong — test predates the ticket). |
| 2026-10-12 | Adopted-lane fallout fix in FIXTURE, not implementation: `TestEnsureTenantSchemaConvergesLegacyTextEntityIDsLive` regressed (23502 on `bookings.created_by`) because the general column pass cannot ADD a NOT NULL-without-default model column onto a populated table — no lossless spelling exists in Postgres. Added the 000001-era historically-mandatory columns the fixture omitted (`providers.slug/display_name/status`, `consumers.display_name`, `bookings.org_id/created_by`, `sessions.status`) with seed values; test intent (TEXT-id conversion, UUID round-trip, pkey plan, idempotent re-run) unchanged. | Backfill values would be invented data (out of scope: no backfilling); skipping un-addable columns would leave silent drift and incoherent probe/retry semantics. Every real populated table has carried these columns since 000001, so the sparse fixture modeled a shape no migration ever created — its own TKT-213 comment states exactly this principle. Full `models` suite green after (76.8%), `server` green (77.5%), `provision` green, `go vet` exit 0. | Weakening the pass to skip un-addable columns (rejected: silent drift). Zero-value defaults (rejected: data fabrication). Changing test expectations (rejected: weakening a green test). |

## Acceptance criteria

- [ ] AC1 Failing-shape reproduction on the sanctioned 15432 venue (`postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest`) — a tenant users table at the pre-000037 shape (5 columns) fails the store path today (reproduce the WARN/error) and stores + fetches byte-equal after the fix with pre-existing rows intact. Pass bar: the lane's repro test/script run with pasted output — pre-fix run shows the UPDATE error (`column "wrapped_kek_identity" of relation "users" does not exist`) surfacing as `Unavailable: internal error`; post-fix run shows store + fetch byte-equal and pre-existing rows intact.
- [ ] AC2 Convergence idempotence — second run is a no-op (row counts + pg_constraint/catalog diff empty) and covers all TenantModels tables, not just users. Pass bar: re-run command with pasted output showing zero row-count delta and empty catalog diff.
- [ ] AC3 No-regression — touched `internal/` packages green with coverage ≥60% + `TestTenantModelsParityWithTenantTemplate` green + fresh-tenant provision path unchanged. Pass bar: `go test ./... -coverprofile=coverage.out` exit 0 with `go tool cover -func=coverage.out` ≥60% on touched `internal/` packages + the named parity test green. (Cut-lane flag: no test by that exact name exists at cut — nearest are `TestAvailabilityModelSQLParity` and `TestBookingSlotExclusionMigrationIsRegisteredInParityChain`; the lane resolves the actual parity gate, names it in a decision row, and pastes its green run.)
- [ ] AC4 Observability — failing store emits the underlying error in the log (observer/zaptest proof or code+test as the lane rules, recorded). Pass bar: the lane's recorded proof (observer/zaptest output or the ruled code+test) showing the error field on the failing-store line.
- [ ] AC5 Static — `go vet ./...` (apps/core) exit 0. Pass bar: `go vet ./...` run in `apps/core` with pasted exit 0.

## AC waivers

<!-- Only for unticked ACs on a `done` ticket. Every row's AC cell must name
an AC whose box is unticked AND marked inline (see the block above). Leave
the table out entirely when there are no waivers — a row that names no
unticked box is a finding. -->

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

None yet — cut lane; ticket-doc + index only, no code written, no suite run.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- Per-request-DDL cost if the convergence trigger lands on the request path (the Scope constraints require ruling per-request DDL unavoidable first).
- O(tenants) shape of any iterating trigger (migration-policy §5 rejects AutoMigrate iterating all tenants; any tenant-iterating trigger needs the same ruling discipline).
- The concluding sentence of `apps/core/internal/provision/provisioner.go:490-491` ("Pre-existing empty schemas converge ... re-runs are no-ops") is TRUE for empty schemas only and must not be read as covering populated ones — the CREATE TABLE IF NOT EXISTS no-op is exactly this ticket's defect.
- Open question for the lane (trigger choice, lane-owned): provision-time vs ensure-on-open for the addressed schema vs migrate-CLI tenant pass vs startup reconcile — decide with a dated decision row WITH reasoning.
