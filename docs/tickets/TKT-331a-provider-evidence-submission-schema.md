<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331a — ProviderEvidenceSubmission pending record (Go-first)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database, security
- **Status:** open
- **Responsible agent:** backend-dev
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

0. **Precondition (foreign-lane repair, must land before step 4):** `TestQualifiedTenantTableNames` (`models_test.go`) and `TestTenantModelsParityWithTenantTemplate` (`tenant_tables_test.go`) are red at HEAD solely because landed commit `405dafbbf` (policy: closed catalogue and tenancy-bound engine) added `policy_overrides` (`000044_tenant_industry_controlled`) without adding the `000044` entry to the tenant-tables parity list and without updating the `models_test.go` order list. The repair — add the `000044` entry to `tenant_tables_test.go:214-235` parity list and fix the `models_test.go` order list — is owned by the landed-commit lane and must land as one commit (model, test order, and parity entries together) before AC1/AC3 can pass. This ticket never edits those two test files' landed rows; it only adds its own model registration and parity entry. Verified at HEAD 2026-11-09 by execution: both tests fail (`qualifiedTenantTable(*models.PolicyOverride)` order shift; `policy_overrides expected="table" actual="<missing>"`).
1. Write the model; register in `TenantModels()`; update `models_test.go` order list.
2. Verify migration slot free (`ls apps/core/migrations/ | grep 000045`); run `migrate diff` to render up/down; add parity entry; refresh ERD.
3. Unit tests: qualified table names, parity, column-presence/absence invariants.
4. QA gate (owner: testing + QA agents + team lead): scoped Go suites only — `go test ./apps/core/internal/models/ ./apps/core/internal/provision/ -coverprofile=coverage.out` + `go tool cover -func=coverage.out` + `go vet ./apps/core/internal/models/ ./apps/core/internal/provision/`; then **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Schema pinned in the ticket, not left to implementation | D3 exists because a contract without a carrier repeated the 293d defect; the ticket names every column, type, nullability, and default so the implementer invents nothing. | Leaving column choices to the implementer — rejected: drift between model and SQL is the named failure mode. |
| 2026-11-09 | Slot "next free ≥ 000045", verified at implementation start | `000045` is free at HEAD, but another lane may take it; the ADR pins the rule, not the number. | Hard-coding `000045` — rejected: collision would hand-number past a taken slot. |
| 2026-11-09 | No `tenant_id` column, isolation by `search_path` | Mirrors `tenant_template.memberships` (000025) and `tenant_template.providers`, which carry none; RLS covers only three `public` tables. | A `tenant_id` column — rejected: second tenancy source that can drift from the schema. |
| 2026-11-09 | Pass-2 fix: parity bar re-pinned to the executed test name TestTenantModelsParityWithTenantTemplate at tenant_tables_test.go:193; every bar carries an exact PASS count; model filename committed as provider_evidence_submission.go with no home-file alternative | The cut draft named TestTenantTablesParity, which does not exist at HEAD (verified by grep: the only parity test is TestTenantModelsParityWithTenantTemplate at :193), so the bar could never pass as written. A bare -run filter exits 0 on zero matches, so each bar now pins the exact test name, -count=1, and a PASS count of exactly 1. One committed filename removes the invented-at-landing choice. | Keeping the non-existent test name — rejected: bar unreachable at HEAD and after landing. Leaving the filename open — rejected: invented-if-built drift. |
| 2026-11-09 | Pass-3 fix (technical #1): AC4 grep pattern verified by execution probe — byte-level check (od -c) shows the pattern carries a single backslash before each pipe; executing that exact pattern against a positive sample returns exit 0 with all three lines matched, and the doubled-backslash form returns exit 1. No text change: the bar already holds the correct single-escape form, so changing it would break the absence check. | The pass-2 review reported doubled escaping; when the file is read through JSON-encoding layers each backslash is doubled in display, which masquerades as a doubled pattern. Byte-level verification plus execution probe (positive sample exit 0; absence target exits 1 once the model lands) is the only reliable check, and it passes as written. | Rewriting the pattern to a doubled backslash or switching to grep -En — rejected: the first breaks the bar (probe exit 1 on positive sample); the second is churn with no behavioural gain. |
| 2026-11-09 | Pass-3 fix (technical #2): AC1+AC3 kept demanding PASS from TestQualifiedTenantTableNames and TestTenantModelsParityWithTenantTemplate, both red at HEAD for foreign-lane reasons; choice (a) taken — prerequisite named explicitly as Plan step 0 owned by the landed-commit lane (repair 000044 parity entry + models_test.go order list in one commit) | Both failures trace to one landed commit `405dafbbf` (verified by execution at HEAD: order shift at `PolicyOverride`, `policy_overrides expected="table" actual="<missing>"`), not to this ticket's slice. The repair is small and single-commit; re-scoping the bars to grep-only (option b) would surrender the order/parity coverage these bars exist to give. Naming the precondition with its owner makes the dependency auditable instead of an unexplained red at implementation. | Re-scoping bars to grep/registration checks (option b) — rejected: weakens coverage to route around another lane's broken commit. |
| 2026-11-09 | Pass-3 promotion: dual ACCEPT (technical ACCEPT grade A-, lifecycle ACCEPT) at fix commit 7fa1a4b7; family promoted draft to open, pass 3 of max 10 | Both lanes accepted at HEAD after the pass-3 residual fixes landed (AC4 escape probe, Plan step 0 precondition, 331c superseding row); B-minus floor met, status flip is the promotion step itself and dev dispatch follows separately | Staying draft — rejected: dual ACCEPT is the promotion condition and draft blocks dispatch. Promoting on a single lane — rejected: worse lane governs, both lanes accepted. Promoting without the gate run — rejected: gates must be green before commit |

## Acceptance criteria

- [ ] AC1 — Go-first chain landed: `go test ./apps/core/internal/models/ -run '^TestQualifiedTenantTableNames$' -count=1 -v` → exit 0 with exactly 1 `--- PASS: TestQualifiedTenantTableNames` line; `grep -n 'ProviderEvidenceSubmission' apps/core/internal/models/tenant.go` → exit 0 with ≥1 match.
- [ ] AC2 — Migration exists with rollback: `ls apps/core/migrations/ | grep -c 'provider_evidence_submissions'` → exit 0 with output exactly `2` (one `.up.sql`, one `.down.sql`); `grep -c 'WHY' apps/core/migrations/*provider_evidence_submissions.up.sql` → exit 0 with output ≥1.
- [ ] AC3 — Parity gate carries the slot: `grep -n 'provider_evidence_submissions' apps/core/internal/provision/tenant_tables_test.go` → exit 0 with ≥1 match; `go test ./apps/core/internal/provision/ -run '^TestTenantModelsParityWithTenantTemplate$' -count=1 -v` → exit 0 with exactly 1 `--- PASS: TestTenantModelsParityWithTenantTemplate` line.
- [ ] AC4 — Absence invariants: `grep -n 'tenant_id\|evidence_ref\|user_id' apps/core/internal/models/provider_evidence_submission.go` → exit 1 (no matches); `grep -c 'UNIQUE' apps/core/internal/models/provider_evidence_submission.go` → exit 0 with output exactly `1` (the `submission_key` constraint only).
- [ ] AC5 — Static gate: `go vet ./apps/core/internal/models/ ./apps/core/internal/provision/` run from the repo root → exit 0.

## Verification

```
AC1  go test ./apps/core/internal/models/ -run '^TestQualifiedTenantTableNames$' -count=1 -v  → exit 0, exactly 1 PASS line
AC2  ls migrations grep -c provider_evidence_submissions  → output exactly 2; grep -c WHY up.sql  → output ≥1
AC3  go test ./apps/core/internal/provision/ -run '^TestTenantModelsParityWithTenantTemplate$' -count=1 -v  → exit 0, exactly 1 PASS line
AC4  grep absence invariants  → exit 1; grep -c UNIQUE  → output exactly 1
AC5  go vet ./apps/core/internal/models/ ./apps/core/internal/provision/  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331a-provider-evidence-submission-schema.md` + index row | draft; commit SHA recorded at close |
| 2026-11-09 | project-manager | Promotion pass 3 (technical + lifecycle) at fix commit 7fa1a4b7, gates stamp-order, stamp-future, doc-integrity --quiet run before commit | Technical ACCEPT grade A-, lifecycle ACCEPT; cut de3b2cd0, pass-2 fix 4dbd2d68, pass-3 fix 7fa1a4b7; Status draft to open, README index mirrored, no AC ticked, no code |

## Risks / open questions

- Slot collision with a concurrent lane: record the taken slot here and take next free, per D3.
- `email_lookup` without `UNIQUE` is deliberate (dedup is `submission_key`); a reviewer asking for tag-uniqueness is asking for an existence oracle — see D3 email pins.

## Files touched (TKT-331a)

| File | Change | Commit |
| ---- | ------ | ------ |
| apps/core/internal/models/provider_evidence_submission.go | New Bun model (committed filename, no alternative home file) | this commit |
| apps/core/internal/models/tenant.go | `TenantModels()` entry | this commit |
| apps/core/internal/models/models_test.go | Order-list entry | this commit |
| apps/core/migrations/000045_provider_evidence_submissions.up.sql / .down.sql (or next free) | Rendered SQL | this commit |
| apps/core/internal/provision/tenant_tables_test.go | Parity entry | this commit |
| docs/architecture/schema-erd.md | ERD refresh | this commit |
| docs/tickets/TKT-331a-provider-evidence-submission-schema.md | This ticket | this commit |
