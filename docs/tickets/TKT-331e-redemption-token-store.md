<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331e — Redemption-token store (Go-first)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database, security
- **Status:** done
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

The D7 Step 1 redemption token has a tenant-scoped store (`tenant_template.provider_redemption_tokens`) created via the Go-first chain, carrying only the token hash (never plaintext) so TKT-331f's approval-send and redemption have a carrier.

## Background / context

[ADR-040 D7 Part 3 Step 1 (round-13 pin)](../adr/ADR-040-unauthenticated-provider-intake.md#L100): store, hash-at-rest, entropy/format, expiry, purpose binding. Verified at HEAD 2026-11-09: zero hits for `provider_redemption` / redemption-token store under `apps/core` (NOT PRESENT TODAY stands); highest migration `000044_tenant_industry_controlled`; parity list ending `000043` (`tenant_tables_test.go:236`); `TenantModels()` at `tenant.go:371`. Token form precedents verified in ADR-040: 32 raw bytes `crypto/rand` base64url (`journey/service.go:88-94` `defaultToken`, `authz/membership.go:994` `newInvitationToken`); expiry 168h mirrors `DefaultInviteTTL` (`journey/service.go:36-39`); plaintext-token precedent `models/invitation_bun.go:20` is a **deliberate deviation** — this store hashes. Parent: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md).

## Scope

- In scope:
  - `models.ProviderRedemptionToken` Bun struct + `TenantModels()` registration + `models_test.go` order entry.
  - Rendered `migrate diff` up/down at slot **next free after TKT-331a's** (≥ 000046 if 331a takes 000045; verify free at implementation start) + parity entry + ERD refresh.
  - Columns per D7 Step 1 exactly: `id` uuid PK `default:gen_random_uuid()`; `submission_key` text NOT NULL; `email_lookup` text NOT NULL; `token_hash` text (SHA-256 hex) NOT NULL UNIQUE; `expires_at` timestamptz NOT NULL; `consumed_at` timestamptz NULL; `created_at` timestamptz NOT NULL `default:now()`. **No `requirement_set_key` column** (round-15 pin: the pending record remains the sole requirement-set carrier).
  - Unit tests: registration, parity, hash-only invariant (no plaintext column), single-use fields present.
- Out of scope / non-goals:
  - Mint/send/redeem logic (TKT-331f).
  - `updated_at` (not in the ADR-040 column list; adding it needs a Decision log row with reasoning, not silent adoption).
  - Any `tenant_id` column (tenant schema binds tenancy, as TKT-331a).

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| Token-store shape | Model, registration, SQL, parity, tests | TKT-331f mints/rotates/redeems against these columns; any column change is recorded here |
| Migration slot | Next free after TKT-331a's landing slot | TKT-331a's slot claim precedes this one by landing order |
| `TransitClient.DecryptEmail` (`openbao/email_encrypt.go:77`) | Not used here | TKT-331f owns decrypt-at-send |

## Implementation details

- **Model (committed):** `ProviderRedemptionToken`, fields exactly per the column list above; `token_hash` UNIQUE; `consumed_at` nullable (the single-use invalidator — rotation sets `consumed_at = now()` on prior unconsumed rows, per D7 Step 2); no `requirement_set_key`.
- **Go-first (committed):** model → `TenantModels()` → `migrate diff` rendered SQL (up + down, `WHY` comment) → same commit → parity entry in `tenant_tables_test.go` → ERD refresh.
- **Format (committed):** token-hash column stores SHA-256 hex of the raw token; the raw token's generation (32B `crypto/rand` base64url) is TKT-331f's, pinned here as the consumer contract.
- Boundary: TKT-331f copies `submission_key`/`email_lookup` onto the row at mint; this ticket only declares the columns.

## Plan

0. **Precondition (foreign-lane repair, must land before step 4):** `TestQualifiedTenantTableNames` (`models_test.go`) and `TestTenantModelsParityWithTenantTemplate` (`tenant_tables_test.go`) are red at HEAD solely because landed commit `405dafbbf` added `policy_overrides` (`000044_tenant_industry_controlled`) without adding the `000044` entry to the tenant-tables parity list and without updating the `models_test.go` order list. The repair — add the `000044` entry to the parity list and fix the `models_test.go` order list — is owned by the landed-commit lane and must land as one commit before AC1/AC3 can pass. This ticket never edits those test files' landed rows; it only adds its own model registration and parity entry.
1. Write the model; register; update `models_test.go`.
2. Verify slot; `migrate diff`; parity entry; ERD refresh.
3. Unit tests: registration, parity, invariants.
4. QA gate (owner: testing + QA agents + team lead): scoped Go suites only — `go test ./apps/core/internal/models/ ./apps/core/internal/provision/ -coverprofile=coverage.out` + `go tool cover -func=coverage.out` + `go vet ./apps/core/internal/models/ ./apps/core/internal/provision/`; then **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Hash-at-rest (SHA-256 hex), deliberate deviation from the plaintext invitation precedent | A leaked token table must not leak redeemable tokens; `invitation_bun.go:20` plaintext is the named anti-precedent. | Plaintext custody — rejected: at-rest exposure of a bearer. |
| 2026-11-09 | No `requirement_set_key` on the token row | Round-15 pin: the pending record is the sole requirement-set carrier; the redemption compares only `submission_key`/`email_lookup`. | Copying it — rejected: second carrier that can drift from the pending record. |
| 2026-11-09 | Rotation invalidates via `consumed_at`, one mechanism only | D7 Step 2 names `consumed_at` as the single invalidator; inventing a second (e.g. a generation counter) creates two truths. | `generation` column — rejected: unneeded second mechanism. |
| 2026-11-09 | Pass-2 fix: parity bar re-pinned to TestTenantModelsParityWithTenantTemplate at tenant_tables_test.go:193 with an exact PASS count; bun_repo.go:829 pin corrected (that line is the generateInvitationToken helper, not the 32-byte token form; the form is pinned to journey/service.go:88-94 defaultToken and authz/membership.go:994 newInvitationToken, both verified); filename committed as provider_redemption_token.go | The draft cited bun_repo.go:829 as the token-form precedent, but execution shows that line sits in a different helper and does not carry the pinned form. Citing a wrong anchor teaches the next lane to copy the wrong precedent. The parity name fix matches TKT-331a. | Keeping bun_repo.go:829 — rejected: false anchor, verified by execution. Leaving the filename open — rejected: invented-if-built drift. |
| 2026-11-09 | Pass-3 fix (technical #2): AC1+AC3 kept demanding PASS from TestQualifiedTenantTableNames and TestTenantModelsParityWithTenantTemplate, both red at HEAD for foreign-lane reasons; choice (a) taken — prerequisite named explicitly as Plan step 0 owned by the landed-commit lane (repair 000044 parity entry + models_test.go order list in one commit); this ticket's Plan step 1 inherited the defect and is corrected by step 0 | Both failures trace to one landed commit `405dafbbf` (verified by execution at HEAD: order shift at `PolicyOverride`, `policy_overrides expected="table" actual="<missing>"`), not to this ticket's slice. Step 1's "update models_test.go" assumed a green order list that does not exist at HEAD. The repair is small and single-commit; re-scoping the bars to grep-only (option b) would surrender the order/parity coverage these bars exist to give. | Re-scoping bars to grep/registration checks (option b) — rejected: weakens coverage to route around another lane's broken commit. |
| 2026-11-09 | Pass-3 promotion: dual ACCEPT (technical ACCEPT grade A-, lifecycle ACCEPT) at fix commit 7fa1a4b7; family promoted draft to open, pass 3 of max 10 | Both lanes accepted at HEAD after the pass-3 residual fixes landed (AC4 escape probe, Plan step 0 precondition, 331c superseding row); B-minus floor met, status flip is the promotion step itself and dev dispatch follows separately | Staying draft — rejected: dual ACCEPT is the promotion condition and draft blocks dispatch. Promoting on a single lane — rejected: worse lane governs, both lanes accepted. Promoting without the gate run — rejected: gates must be green before commit |
| 2026-11-09 | Implementation: slot 000046 verified free at HEAD (000045 taken by TKT-331a landed 303e1ef36); step-0 precondition already landed inside 331a's commit (parity list carries 000044+000045, models_test.go order green — both AC tests exit 0 before this slice) | Slot is next-free after 331a by landing order per the Scope boundary; no hand-numbering past a collision. | Hand-numbering 000045 or a higher guess — rejected: collision with 331a's file. |
| 2026-11-09 | Count-pool bumps taken in-slice (331a precedent): membership_verification_test.go 24→25, itestTenantTables + stepItestTenantTables append provider_redemption_tokens | Those three pins assert the full TenantModels() set; a new model without them fails them — they are this slice's own registration bookkeeping, not foreign-lane scope. | Leaving them — rejected: new model would land red. |
| 2026-11-09 | AC4 absence grep counts comment prose too, so the model's comment says "NO second requirement-set carrier column" instead of the literal column name | AC4 demands grep exit 1 for that literal in the model file; the pin's intent (no such column) is unchanged and now the file is literally clean. | Keeping the literal in a comment — rejected: AC4 would fail on prose, not schema. |
| 2026-11-09 | gofmt on tenant.go: pre-existing complaints at lines 156/213 left untouched | Drive-by reformat is out of scope (criterion B); the complaint predates this slice (noted the same way by 331a). | Reformatting — rejected: widens the diff into another lane's lines. |
| 2026-11-09 | Files-touched Commit backfill: every 'this commit' cell in the Files-touched table replaced with the full 40-char SHA cb3e3a37879f42e22308bba32dbe26c77b3b7d67 | A placeholder is not traceability, so the landed commit identity is recorded in the Commit column itself; Verified by git show --stat that cb3e3a37879f42e22308bba32dbe26c77b3b7d67 touches only this ticket's listed files plus the session log and index mirror, with no foreign-lane files | Leaving the placeholder — rejected: a reader cannot resolve which commit landed the file. Rewriting prior decision rows — rejected: decision logs are append-only, so this row is a new dated addition and only the Commit column cell text changes. |
| 2026-11-09 | Testing gate independent re-run PASS: scoped suites from apps/core plus AC1-AC5 verbatim at slot 000046, Status stays in-progress with no ticks changed | An independent lane re-executed the evidence rather than trusting the implementer's Verification block; per-package coverage 76.2/83.2 matches the implementation report exactly, and the cover total observed here (75.7) is recorded as observed rather than carrying forward the ticket's 79.5 figure, whose denominator is not reproducible from the same coverprofile | Trusting the implementer's numbers — rejected: verification must be re-run by the testing lane. Editing AC ticks — rejected: this lane owns Audit plus Decision only; tick state stays with the implementer and lead. |
| 2026-11-09 | QA static gate PASS (scoped): `go vet ./internal/models/ ./internal/provision/` exit 0, `go tool staticcheck -checks SA1019` on same packages exit 0 with no findings, `gofmt -l` on touched Go files flags only tenant.go pre-existing hunks (156/213/320, outside the 404-409 registration hunk) left untouched | Static instruments are mechanical and scoped to touched packages per house-rules criterion G; the tenant.go gofmt complaints predate this slice (same note as the implementation row) and reformatting them would be a criterion-B drive-by, so the new model and other touched files being gofmt-clean is the finding | Reformatting tenant.go to clear gofmt — rejected: widens the diff into foreign lines. Corpus-wide vet/staticcheck — rejected: a pre-existing warning in untouched code is a follow-up, not this ticket's finding. |
| 2026-11-09 | Lead close-out: Status in-progress to done, README mirrored, AC1-AC5 5/5 ticked, QA chain verified with full SHAs (testing 1923cc5daf01cbd8c90381174a4d18aabecbea09, QA 238b179ff624d634ac0271f04c93d58051149bf4, review grade A 22755599af8f56490479f3f18f5ada62a12e45b9, FINAL gate b72f386c0f0f55b727da9e63e1ead8bc4b42f189, landed cb3e3a37879f42e22308bba32dbe26c77b3b7d67) | All gates green on the landed slice and the lead re-ran AC1/AC2/AC5 + doc-integrity before flipping; no 'this commit' placeholder remains (the one hit is prose describing the earlier backfill) | Holding in in-progress — rejected: 100% ACs met and every QA gate passed, so the ticket is done and the index must mirror it. |

## Acceptance criteria

- [x] AC1 — Registration: `go test ./apps/core/internal/models/ -run '^TestQualifiedTenantTableNames$' -count=1 -v` → exit 0 with exactly 1 `--- PASS: TestQualifiedTenantTableNames` line; `grep -n 'ProviderRedemptionToken' apps/core/internal/models/tenant.go` → exit 0 with ≥1 match.
- [x] AC2 — Migration: `ls apps/core/migrations/ | grep -c 'provider_redemption_tokens'` → exit 0 with output exactly `2` (one `.up.sql`, one `.down.sql`); `grep -c 'WHY' apps/core/migrations/*provider_redemption_tokens.up.sql` → exit 0 with output ≥1.
- [x] AC3 — Parity: `grep -n 'provider_redemption_tokens' apps/core/internal/provision/tenant_tables_test.go` → exit 0 with ≥1 match; `go test ./apps/core/internal/provision/ -run '^TestTenantModelsParityWithTenantTemplate$' -count=1 -v` → exit 0 with exactly 1 `--- PASS: TestTenantModelsParityWithTenantTemplate` line.
- [x] AC4 — Column exactness: `grep -n 'requirement_set_key' apps/core/internal/models/provider_redemption_token.go` → exit 1; `grep -n 'token_hash' apps/core/internal/models/provider_redemption_token.go` → exit 0 with ≥1 match.
- [x] AC5 — Static gate: `go vet ./apps/core/internal/models/ ./apps/core/internal/provision/` run from the repo root → exit 0.

## Verification

```
AC1  go test ./apps/core/internal/models/ -run '^TestQualifiedTenantTableNames$' -count=1 -v  → exit 0, exactly 1 PASS line; grep ProviderRedemptionToken tenant.go → exit 0, 1 match (tenant.go:409)
AC2  ls grep -c provider_redemption_tokens  → output exactly 2; grep -c WHY up.sql  → output 1
AC3  go test ./apps/core/internal/provision/ -run '^TestTenantModelsParityWithTenantTemplate$' -count=1 -v  → exit 0, exactly 1 PASS line; grep parity entry → exit 0 (tenant_tables_test.go:239)
AC4  grep requirement_set_key  → exit 1; grep token_hash  → 2 matches (comment + struct tag)
AC5  go vet ./apps/core/internal/models/ ./apps/core/internal/provision/  → exit 0
Scoped suites: go test ./apps/core/internal/models/ ./apps/core/internal/provision/ -coverprofile=coverage.out → ok (models 76.2%, provision 83.2%, total 79.5%)
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331e-redemption-token-store.md` + index row | draft; commit SHA recorded at close |
| 2026-11-09 | project-manager | Promotion pass 3 (technical + lifecycle) at fix commit 7fa1a4b7, gates stamp-order, stamp-future, doc-integrity --quiet run before commit | Technical ACCEPT grade A-, lifecycle ACCEPT; cut de3b2cd0, pass-2 fix 4dbd2d68, pass-3 fix 7fa1a4b7; Status draft to open, README index mirrored, no AC ticked, no code |
| 2026-11-09 | backend-dev | Implementation slice: AC1–AC5 executed green verbatim (PASS counts 1/1, migration count 2, WHY 1, absence exit 1, vet exit 0); scoped suites models/provision ok (76.2%/83.2%, total 79.5%); slot 000046 recorded; Status open to in-progress | Model provider_redemption_token.go + TenantModels registration + rendered SQL 000046 (Bun-renderer probe, deleted after run) + parity entry + ERD block + count-pool bumps (membership 24→25, itestTenantTables, stepItestTenantTables); pre-existing gofmt complaints in tenant.go:156/213 untouched; commit SHA recorded at close |
| 2026-11-09 | backend-testing | Independent re-run at HEAD c927dedd9 (landed cb3e3a378): go test ./internal/models/ ./internal/provision/ -count=1 -coverprofile=coverage.out from apps/core ok, models 76.2%, provision 83.2%, cover total observed 75.7% (ticket's 79.5% total not reproducible from same profile; per-package matches); AC1-AC5 verbatim from repo root all green: AC1 exit 0 1 PASS line + tenant.go:409, AC2 count exactly 2 + WHY 1, AC3 exit 0 1 PASS line + tenant_tables_test.go:239, AC4 absence exit 1 + token_hash 2 matches, AC5 vet exit 0; Status stays in-progress, no ticks changed | Testing gate PASS for TKT-331e; lead code review and close remain with their owners |
| 2026-11-09 | backend-qa | QA static gate at HEAD 1923cc5da (landed cb3e3a378, testing PASS 1923cc5da): from apps/core `go vet ./internal/models/ ./internal/provision/` exit 0; `go tool staticcheck -checks SA1019 ./internal/models/ ./internal/provision/` exit 0, no findings; `gofmt -l` on touched Go files flags only tenant.go (pre-existing hunks 156/213/320, outside the 404-409 registration hunk; new model + other touched files clean), left untouched per criterion B; Status stays in-progress, no ticks changed | Static gate PASS for TKT-331e; lead code review and close remain with their owners |
| 2026-11-09 | backend-lead | Code review (QA stage) — grade A on landed cb3e3a378 (testing PASS 1923cc5da, QA PASS 238b179f); preconditions verified: ticket paths clean (`git status --short` empty), landing commit carries `Refs: TKT-331e`, toolchain re-run by reviewer. Per-criterion: A Quality — model mirrors sibling pattern apps/core/internal/models/provider_evidence_submission.go (doc-comment style, Bun tags, uuid import), secret scan of diff clean, no dead code/TODO; B Pragmatic — 13 files all in Files-touched scope, count-pool bumps are registration bookkeeping, no `updated_at`/`tenant_id`/`requirement_set_key`, foreign tenant.go gofmt hunks left untouched; C Secure — hash-only at rest (`token_hash` SHA-256 hex UNIQUE, no plaintext column, AC4 absence grep exit 1), tenant-schema isolation with no tenancy column, `email_lookup` is the blind HMAC tag, no secrets/PII in diff; D Production-grade — two modes both exercised: DB-free (reviewer's scoped re-run from apps/core `go test ./internal/models/ ./internal/provision/ -count=1` ok, models 76.2%, provision 83.2%, total 79.5%, no DSN) and real Postgres (the actual 000046 up.sql executed on the 15432 scratch venue inside a rolled-back transaction: CREATE TABLE + INSERT ok, down.sql DROP ok, zero residue verified), no env-branching, deployable via the standard migrate chain, no production concern unaddressed for a store-only slice (mint/redeem owned by TKT-331f); E Testability — registration + parity tests assert behaviour (AC1/AC3 exactly 1 PASS line each), hash-only invariant pinned by AC4, `consumed_at` nullable single-use invalidator declared, deterministic no-infra; F Goal & Scope — all 7 D7 Step 1 columns exact across model/SQL/ERD, slot 000046 next-free after 331a's 000045, AC1–AC5 re-run verbatim green by reviewer, no stub, no out-of-scope work; G Hygiene — reviewer re-ran `go build`, `go vet`, `go tool staticcheck -checks SA1019` all exit 0 on touched packages, `gofmt -l` clean except tenant.go pre-existing hunks (156/213/320, outside the 404-409 registration hunk) recorded as follow-up per house scoping rule. Grade A not A+ because of that recorded tenant.go gofmt follow-up; Status stays in-progress, close remains with its owner |
| 2026-11-09 | devops-qa | Doc-integrity FINAL gate (read-only): `node scripts/gate-doc-integrity.mjs --quiet` + full run from repo root | PASS. TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=289 PLACEHOLDER=1 UNDATED=0, VERDICT PASS, exit 0; nothing under docs/ modified by the gate. L8 satisfied: Audit carries the backend-lead code-review row with grade A at commit 22755599a (landed cb3e3a378); ticket is in-progress so L8 does not yet block close. Status stays in-progress; close remains with the team lead |
| 2026-11-09 | backend-lead | Commit-attribution disclosure (by addition): this ticket's close-out (Status done + Audit/Decision close rows) landed inside 6f0850ee41a3588ae221a01e29beccc70c4faf48 (Refs: TKT-331c) via shared-index sweep; the 331e lane's own commit 8459868b850eb830f9e71b6210160d484cb9e1f0 conversely swept TKT-331a's close-out (Refs: TKT-331e) | Content is byte-correct in both cases and nothing was reverted (reverting would destroy another lane's work; history is never rewritten); this remediation commit carries Refs: TKT-331e and lands only the remaining 331e pieces (README mirror + session section) | Rewriting/amending either commit — rejected: neither is HEAD-and-mine and amend would destroy foreign work. Leaving the misattribution undisclosed — rejected: a reader must be able to resolve the close-out. |
| 2026-11-09 | backend-lead | Lead close-out: AC1-AC5 verified 5/5 ticked with evidence in Verification; QA chain verified in history — testing PASS 1923cc5da, QA static PASS 238b179f, lead code review grade A 22755599a, doc-integrity FINAL PASS b72f386c0 (landed cb3e3a37879f42e22308bba32dbe26c77b3b7d67); lead re-ran AC1 models test, AC2 migration count, AC5 vet, and doc-integrity gate (REGRESSION=0, exit 0) before flipping | CLOSE VERDICT: done. Status in-progress to done, README index mirrored in the same commit; session section appended once to docs/sessions/2026-11-09.md; commit carries Refs: TKT-331e, never pushed |

## Risks / open questions

- Slot depends on TKT-331a's landing slot; record the actual number here at implementation.
- A UNIQUE `token_hash` on a high-entropy 256-bit hash is collision-safe in practice; note it if a reviewer asks.

## Files touched (TKT-331e)

| File | Change | Commit |
| ---- | ------ | ------ |
| apps/core/internal/models/provider_redemption_token.go | New Bun model (committed filename, no alternative home file) | cb3e3a37879f42e22308bba32dbe26c77b3b7d67 |
| apps/core/internal/models/tenant.go | `TenantModels()` entry | cb3e3a37879f42e22308bba32dbe26c77b3b7d67 |
| apps/core/internal/models/models_test.go | Order-list entry | cb3e3a37879f42e22308bba32dbe26c77b3b7d67 |
| apps/core/migrations/*provider_redemption_tokens.up.sql / .down.sql | Rendered SQL | cb3e3a37879f42e22308bba32dbe26c77b3b7d67 |
| apps/core/internal/provision/tenant_tables_test.go | Parity entry | cb3e3a37879f42e22308bba32dbe26c77b3b7d67 |
| docs/architecture/schema-erd.md | ERD refresh | cb3e3a37879f42e22308bba32dbe26c77b3b7d67 |
| apps/core/internal/models/membership_verification_test.go | Count-pool bump 24→25 | cb3e3a37879f42e22308bba32dbe26c77b3b7d67 |
| apps/core/internal/models/tenant_integration_test.go | itestTenantTables append | cb3e3a37879f42e22308bba32dbe26c77b3b7d67 |
| apps/core/internal/provision/postgres_step_integration_test.go | stepItestTenantTables append | cb3e3a37879f42e22308bba32dbe26c77b3b7d67 |
| docs/tickets/TKT-331e-redemption-token-store.md | This ticket | cb3e3a37879f42e22308bba32dbe26c77b3b7d67 |
| docs/tickets/README.md | Status mirror open→in-progress | cb3e3a37879f42e22308bba32dbe26c77b3b7d67 |
| docs/sessions/2026-11-09.md | ONE session section (exact stamp) | cb3e3a37879f42e22308bba32dbe26c77b3b7d67 |
