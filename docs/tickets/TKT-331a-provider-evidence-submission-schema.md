<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331a — ProviderEvidenceSubmission pending record (Go-first)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database, security
- **Status:** draft
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

`SubmitEvidence` diligence persists to a new tenant-scoped table `tenant_template.provider_evidence_submissions` (Bun model `models.ProviderEvidenceSubmission`) created via the Go-first chain, so TKT-331b has a reviewable record that is not a membership row.

## Background / context

[ADR-040 D3](../adr/ADR-040-unauthenticated-provider-intake.md#L57) pins the entity: tenant schema (never `public`, isolation by `search_path`, never RLS — `docs/architecture/migration-policy.md` chain mandatory), no `tenant_id` column, value-absence structural. Verified at HEAD 2026-11-09: `grep -rn 'ProviderEvidenceSubmission' apps/core --include='*.go'` → zero hits; highest migration is `000044_tenant_industry_controlled`; `TenantModels()` at `apps/core/internal/models/tenant.go:371` with order pinned by `models_test.go` `TestQualifiedTenantTableNames` (`:104`); parity list at `apps/core/internal/provision/tenant_tables_test.go:214-235` ending at `000043_membership_verification_columns.up.sql` (`:236`). Parent: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md).

## Scope

- In scope:
  - `models.ProviderEvidenceSubmission` Bun struct + `TenantModels()` registration + `models_test.go` order list entry.
  - Rendered `migrate diff` up/down SQL at slot **next free ≥ 000045** (verify free at cut time; if taken, take next free and record it here), parity-list entry in `tenant_tables_test.go`, ERD refresh.
  - Columns per D3 schema table below (including round-9 email columns, no `UNIQUE` on `email_lookup`, `status` default `pending_review`, no `released` value).
  - Unit tests: model registration, parity, nullability/absence invariants (no `tenant_id`, no `evidence_ref`, no `user_id`).
- Out of scope / non-goals:
  - No handler/read/write path (TKT-331b owns consumption).
  - No admin view / email decrypt (TKT-331f).
  - No RLS, no `public` table, no TTL.

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| Bun model + SQL shape | Model, registration, SQL, parity, tests | TKT-331b reads columns by name; any column rename is a change to this ticket, recorded here |
| `TenantModels()` order list | Entry placement + `models_test.go` update | TKT-331e adds its own entry; neither ticket reorders the other's |
| Migration slot | Claims next-free ≥ 000045 at implementation start | TKT-331e takes the next free after this one; slot claim is by landing commit, not by ticket number |

## Implementation details

- **Model (committed):** `ProviderEvidenceSubmission`, `bun:"table:provider_evidence_submissions"`, fields: `ID uuid pk default:gen_random_uuid()`; `SubmissionKey text notnull unique` (`bun:"submission_key"`); `EmailLookup *string nullzero` (no UNIQUE); `EncryptedEmail []byte nullzero`; `RequirementSetKey text notnull`; `Status text notnull default:'pending_review'` (values `pending_review` | `rejected` only); `RejectionReason *string nullzero`; `CreatedAt/UpdatedAt timestamptz notnull default:now()`. No `TenantID`, `UserID`, or evidence column — the struct must not declare them.
- **Go-first (committed):** model → `TenantModels()` → `migrate diff` rendered SQL (never handwritten; up + down, each with `WHY` comment) → same commit → parity entry `"000045_provider_evidence_submissions.up.sql"` (or the verified next-free slot) after the `000043` entry → `docs/architecture/schema-erd.md` refresh in the same commit.
- **Errors (committed):** none (pure schema ticket).
- Boundary: TKT-331b consumes column names/types only; the validation of evidence values stays in TKT-331b.

## Plan

1. Write the model; register in `TenantModels()`; update `models_test.go` order list.
2. Verify migration slot free (`ls apps/core/migrations/ | grep 000045`); run `migrate diff` to render up/down; add parity entry; refresh ERD.
3. Unit tests: qualified table names, parity, column-presence/absence invariants.
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Schema pinned in the ticket, not left to implementation | D3 exists because a contract without a carrier repeated the 293d defect; the ticket names every column, type, nullability, and default so the implementer invents nothing. | Leaving column choices to the implementer — rejected: drift between model and SQL is the named failure mode. |
| 2026-11-09 | Slot "next free ≥ 000045", verified at implementation start | `000045` is free at HEAD, but another lane may take it; the ADR pins the rule, not the number. | Hard-coding `000045` — rejected: collision would hand-number past a taken slot. |
| 2026-11-09 | No `tenant_id` column, isolation by `search_path` | Mirrors `tenant_template.memberships` (000025) and `tenant_template.providers`, which carry none; RLS covers only three `public` tables. | A `tenant_id` column — rejected: second tenancy source that can drift from the schema. |

## Acceptance criteria

- [ ] AC1 — Go-first chain landed: `go test ./apps/core/internal/models/ -run TestQualifiedTenantTableNames` → exit 0, and `grep -n 'ProviderEvidenceSubmission' apps/core/internal/models/tenant.go` → exit 0 with ≥1 match.
- [ ] AC2 — Migration exists with rollback: `ls apps/core/migrations/ | grep -E '^00004[5-9]|^00005'` lists one `*_provider_evidence_submissions.up.sql` and its `.down.sql`; `grep -n 'WHY' apps/core/migrations/*provider_evidence_submissions.up.sql` → exit 0.
- [ ] AC3 — Parity gate carries the slot: `grep -n 'provider_evidence_submissions' apps/core/internal/provision/tenant_tables_test.go` → exit 0, and `go test ./apps/core/internal/provision/ -run TestTenantTablesParity` → exit 0 (or the parity test's actual name; implementer pastes it verbatim).
- [ ] AC4 — Absence invariants: `grep -n 'tenant_id\\|evidence_ref\\|user_id' apps/core/internal/models/provider_evidence_submission.go` → exit 1 (no matches); `grep -n 'UNIQUE' apps/core/internal/models/provider_evidence_submission.go` matches only the `submission_key` constraint.
- [ ] AC5 — Static gate: `go vet ./...` in `apps/core` → exit 0.

## Verification

```
AC1  go test ./apps/core/internal/models/ -run TestQualifiedTenantTableNames  → exit 0
AC2  ls migrations + grep WHY  → both files present, WHY matched
AC3  go test ./apps/core/internal/provision/ -run <parity test>  → exit 0
AC4  grep absence invariants  → exit 1 (no matches)
AC5  go vet ./...  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331a-provider-evidence-submission-schema.md` + index row | draft; commit SHA recorded at close |

## Risks / open questions

- Slot collision with a concurrent lane: record the taken slot here and take next free, per D3.
- `email_lookup` without `UNIQUE` is deliberate (dedup is `submission_key`); a reviewer asking for tag-uniqueness is asking for an existence oracle — see D3 email pins.

## Files touched (TKT-331a)

| File | Change | Commit |
| ---- | ------ | ------ |
| apps/core/internal/models/provider_evidence_submission.go (or the model's home file) | New Bun model | this commit |
| apps/core/internal/models/tenant.go | `TenantModels()` entry | this commit |
| apps/core/internal/models/models_test.go | Order-list entry | this commit |
| apps/core/migrations/000045_provider_evidence_submissions.up.sql / .down.sql (or next free) | Rendered SQL | this commit |
| apps/core/internal/provision/tenant_tables_test.go | Parity entry | this commit |
| docs/architecture/schema-erd.md | ERD refresh | this commit |
| docs/tickets/TKT-331a-provider-evidence-submission-schema.md | This ticket | this commit |
