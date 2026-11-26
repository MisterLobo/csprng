<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-404c — Credential and capability metadata model (Go-first)

- **Type:** feature
- **Priority:** P3
- **Tags:** database, security
- **Status:** draft
- **Responsible agent:** database-modeling
- **Agents (lifecycle):** project-manager (author/cutter); database-modeling (implementer — Bun model + migrate diff SQL, pending); backend-testing (testing, pending); security (QA static, pending); database-lead (QA code review + closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-25
- **Linked sessions:** `docs/sessions/2026-11-25.md`
- **Depends on:** ADR-017a (accepted), ADR-050 (accepted), parent TKT-404 R5; wave-2 START is gated on the first wave-1 close (TKT-404a or TKT-404b), both now done.

Parent: [TKT-404](../tickets/TKT-404-adr017a-passkey-prf-salt-family.md) (draft). This is its lettered child 404c. Sibling slices: TKT-404a (PRF-evaluation parameter pin), TKT-404b (UI/UX mockups), TKT-404d (capability transport contract), TKT-404e (WebAuthn enrollment probe), TKT-404f (WebAuthn login unlock branch), TKT-404g (negative-path verification). [ADR-017a-passkey-prf-salt-policy.md](../adr/ADR-017a-passkey-prf-salt-policy.md) is **accepted**; this child stores only its non-blocking capability metadata, never PRF output or salt material.

## Goal

A tenant-schema passkey credential record carries a nullable, non-blocking `prf_salt_capability` field, landed under the Go-first discipline of [the migration policy](../architecture/migration-policy.md) and [ADR-050](../adr/ADR-050-bun-go-first-model-discipline.md): the Bun model and the generated `migrate diff` SQL land in one commit, the model is registered in `TenantModels()`, the migration is in the model≡SQL parity chain, and model equals SQL. The field describes an unlock capability only — it never promotes, demotes or rejects a credential, and it never stores PRF bytes or salt material.

## Requirements

- **R1 — Concrete field shape.** The capability field MUST be a nullable boolean: Go `PRFSaltCapability *bool` mapped to SQL `prf_salt_capability BOOLEAN NULL` with no default. `NULL` means not probed or unknown, `true` means salt-capable, `false` means `non-PRF-salt`; all three values enroll identically. `Supersedes: none`
- **R2 — No key material in the carrier.** The credential record MUST NOT contain any PRF output, PRF result or salt-material column; a closed enum or byte column for the probe result is forbidden. The WebAuthn COSE public key is not PRF material and is the only byte column besides the credential id. `Supersedes: none`
- **R3 — Go-first chain.** The change MUST start as a Bun model in `apps/core/internal/models/`, MUST be registered in `TenantModels()`, MUST generate `NNNNNN_*.up.sql` and the matching `.down.sql` via `migrate diff`, MUST carry a `WHY` comment, and MUST land model plus SQL in one commit. No hand-written dev SQL. `Supersedes: none`
- **R4 — Parity registration and equivalence.** The generated migration MUST be added to the model≡SQL parity chain in `apps/core/internal/provision/tenant_tables_test.go`; model and SQL MUST agree bidirectionally, and `docs/architecture/schema-erd.md` MUST be refreshed in the same commit. `Supersedes: none`
- **R5 — Tenant boundary and non-blocking semantics.** The table is tenant-schema only with no `tenant_id` column and no SQL FK to `public.*`; structural schema isolation is the boundary, and any policy needed later rides Go registries, never hand-written SQL. The capability value MUST NOT gate enrollment, change the tenant-scoped `sub`, re-wrap or re-encrypt stored data. `Supersedes: none`
- **R6 — Gates.** Scoped `go test ./internal/models/...` MUST exit 0 and `go vet ./...` MUST exit 0 from `apps/core`. `Supersedes: none`
- **R7 — Lineage is checkable.** This ticket MUST cite the accepted ADR-017a, name parent TKT-404 as draft, name all six sibling slices, and state that TKT-404d owns transport while TKT-404e/404f consume the field. `Supersedes: none`

## Background / context

ADR-017a D1 pins the PRF-salt probe result as non-blocking metadata recorded alongside the credential; D2 keeps a `non-PRF-salt` passkey a first-class factor under the same tenant-scoped `sub`; D3 forbids software-emulated salt and server-known or stored PRF output. The parent's R5 binds this child to the Go-first chain. `ADR-050-bun-go-first-model-discipline.md` (accepted) pins BUN idiom, registry disjointness and zero-FK tenant carriers; `migration-policy.md §1` pins model → register → `migrate diff` SQL → same commit, with a `WHY` comment and a `.down.sql` for every up migration, and requires the ERD refresh in that commit.

At HEAD the latest tenant migration pair is `000064_provider_session_price`; the parity chain at `apps/core/internal/provision/tenant_tables_test.go:213-249` applies reviewed tenant-template migrations by exact basename, and `TestBookingSlotExclusionMigrationIsRegisteredInParityChain` at `apps/core/internal/models/booking_slot_exclusion_test.go:126` is the precedent for pinning chain registration. The next free number is 000065. This child owns the stored shape only; TKT-404d pins the wire field that carries the same three-state value, and TKT-404e/404f consume it.

## Scope

- In scope:
  - One new Bun model `apps/core/internal/models/passkey_credential.go` with the concrete field shape fixed below.
  - One registration line in `apps/core/internal/models/tenant.go` inside `TenantModels()`.
  - One generated migration pair `apps/core/migrations/000065_passkey_credential_prf_capability.up.sql` / `.down.sql` and one parity-chain entry in `apps/core/internal/provision/tenant_tables_test.go`.
  - The `docs/architecture/schema-erd.md` refresh and the scoped Go gates.
- Out of scope / non-goals:
  - Transport, proto or gateway DTO work (TKT-404d); enrollment ceremony or login unlock logic (TKT-404e/404f); UI rendering (TKT-404b); negative-path suite execution (TKT-404g).
  - Storing PRF output, PRF result bytes or salt material; changing the `sub`; re-encryption or re-wrapping key material.
  - Hand-written SQL, `PublicModels()` registration, public-schema tables, SQL FKs to `public.*`, RLS policies written in SQL, or a `tenant_id` column on the new table.
  - Editing ADR-017, ADR-017a, ADR-026, ADR-050, the parent, any sibling ticket, the README or a session file.

**Interface boundaries (consumed):** this child consumes ADR-017a D1–D3 (accepted; metadata semantics and fail-closed factor class), ADR-050 (Bun idiom, registry disjointness, zero-FK tenant carriers), and `migration-policy.md §1` (Go-first chain). The half owned here is the stored field shape, its registration and its generated SQL; the half owned by those sources is the ruling and the discipline being followed, cited rather than rewritten. TKT-404d consumes this exact three-state shape as `optional bool` on the wire and does not reinterpret it; TKT-404e/404f consume the stored value without changing enrollment standing or stored key material.

## Implementation details

- New file `apps/core/internal/models/passkey_credential.go` declares `type PasskeyCredential struct` with `bun.BaseModel` embedded first and tag `bun:"table:passkey_credentials"`.
- Exact field layout (names, types and tags are pinned, not left to the implementer):
  - `ID uuid.UUID` with `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
  - `Subject string` with `bun:"sub,notnull,type:text"` — the inherited tenant-scoped `sub`, never forked
  - `CredentialID []byte` with `bun:"credential_id,notnull,type:bytea"` — the WebAuthn credential id
  - `PublicKey []byte` with `bun:"public_key,notnull,type:bytea"` — the WebAuthn COSE public key, never PRF output
  - `PRFSaltCapability *bool` with `bun:"prf_salt_capability,nullzero,type:boolean"` — the nullable, non-blocking capability result
  - `CreatedAt time.Time` with `bun:"created_at,notnull,default:now()"`
- No `Default` on `prf_salt_capability`: a default would fabricate a probe result. No enum type, no `[]byte` salt column, no PRF-output column.
- Register `(*PasskeyCredential)(nil)` in `TenantModels()` at `apps/core/internal/models/tenant.go`; do not add it to `PublicModels()` (ADR-050 D6 registry direction law).
- Generate `apps/core/migrations/000065_passkey_credential_prf_capability.up.sql` and `apps/core/migrations/000065_passkey_credential_prf_capability.down.sql` with `migrate diff`; the up file carries a `WHY` comment that uses no PRF token other than the column name; the down file rolls the table back.
- Add the exact basename `"000065_passkey_credential_prf_capability.up.sql",` to the list at `apps/core/internal/provision/tenant_tables_test.go:213-249` so the model≡SQL parity gate applies it.
- Refresh `docs/architecture/schema-erd.md` with the new table and column in the same commit; model, registration, migration pair, parity entry and ERD share one atomic commit carrying the `Refs: TKT-404c` footer.
- No live venue is required: the named gates are hermetic (`ddlparity` reads SQL files; `go test ./internal/models/...` runs on a clean machine). Do not provision or contact the scratch venue for this child.

## Plan

1. Write the Bun model and register it in `TenantModels()`; run `migrate diff` to generate the 000065 up/down pair; add the up basename to the parity chain and refresh the ERD. Commit model + SQL + registration + parity entry + ERD together under `Refs: TKT-404c`.
2. Run every AC pass bar and paste command + exit into `## Verification`; gate class is schema/model work with hermetic Go tests — no venue and no service start.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | Use a nullable boolean for `prf_salt_capability`, not a closed enum and not bytes. | The probed result is binary at this altitude — salt-capable or `non-PRF-salt` — and ADR-017a D1 requires a third truthful state for "not probed". SQL `NULL` expresses that without inventing a named enum value that could be read as a capability class or credential standing. A boolean cannot carry PRF output or salt material. | **Closed enum with `unknown` member** (rejected: third named value invites standing semantics and drifts from the nullable-Bun precedent at `tenant.go`); **byte column** (rejected: ADR-017a D3 forbids server-held PRF material); **NOT NULL boolean** (rejected: would fabricate a result for rows enrolled before the probe). |
| 2026-11-25 | Put the carrier in the tenant schema with no `tenant_id` and no SQL FK, registered in `TenantModels()` only. | Per `rbac-rls.md §3.3` and ADR-050 D5/D6, tenant tables are tenant_id-free and the schema is the isolation boundary; cross-schema FKs are structurally impossible and registry direction is one-way. Structural isolation needs no new RLS policy in SQL. | **Public-schema table** (rejected: wrong isolation boundary and registry); **`tenant_id` column** (rejected: duplicates the schema boundary); **SQL FK to `public.*`** (rejected: ADR-050 D4/D5 and parity gate). |
| 2026-11-25 | Use `migrate diff` for 000065 and register that exact basename in the parity chain. | `migration-policy.md §1` and ADR-050 require model-first generation, model equals SQL, one atomic commit, and a reviewable template comparison; a migration outside the chain is unreviewed by the only bidirectional gate (`booking_slot_exclusion_test.go:126` precedent). | **Hand-written SQL** (rejected: dev-prod drift); **SQL-only change** (rejected: no typed mapping); **unregistered migration** (rejected: unreviewed template drift). |
| 2026-11-25 | Own storage only; leave transport to TKT-404d and consumption to TKT-404e/404f. | The parent fixes one lane per child and one close bar; re-defining the wire field or the unlock branch here would duplicate contracts and create drift. | **Add proto fields here** (rejected: TKT-404d owns wire); **implement the probe or unlock branch here** (rejected: TKT-404e/404f own them). |
| 2026-11-25 | Correct the `Agents (lifecycle)` roster to name the owning lanes for every lifecycle stage up front, with `(pending)` on stages not yet run. | At cut the roster read `project-manager (author/cutter); implementers (pending); testing (pending); QA (pending); closer (pending)` — a generic placeholder naming no owning lane, which is a cut-time defect. The replacement names the actual owning lane for each stage and matches this ticket's declared scope and lane plus the house precedent at `TKT-207w:10`, `TKT-316f:10`, `TKT-316k:10` and `TEMPLATE.md:15-31`. Only the placeholder roster text changed; no Status, AC box, index, scope or other header field was touched. | Leave the generic placeholders (rejected: no pre-commit ownership — the roster names no lane); fill the roster only after the work lands (rejected: the roster is the forward ownership record, not a retrospective log); rename roles that already happened (rejected: none did — only the placeholder text changed). |
| 2026-11-25 | Correct the `Responsible agent` dispatch pointer to `database-modeling` — the implementing lane accountable for the next action. | At cut the field was `database-lead`, a lead pointer rather than the implementing lane; the user ruling 2026-11-25 makes it the dispatch pointer to the implementing lane or the lead accountable for the next action, and this child's next action is the Bun model plus `migrate diff` SQL owned by `database-modeling`. `architect` is excluded because it authors ADRs, not tickets. | Leave the lead/PM pointer (rejected: names no owner of the next action); name `architect` (rejected: ADR-only DRI, not a ticket lane). |
| 2026-11-26 | Add a `Depends on` header naming this ticket's consumed interfaces and wave start gates. | The family recorded dependencies only in the parent wave map and each child's `Interface boundaries (consumed)`; a stale handoff such as TKT-404f consuming TKT-404a's `pinned parameters` that were never pinned was therefore invisible to a header-level planner. The header is additive documentation only, with no AC, Status, scope, sibling or ADR byte changed, and makes the dependency greppable. | **Omit it** (rejected: dependencies stay invisible in the field a planner checks). **Rewrite the wave map or Interface boundaries** (rejected: those are accurate; the defect is a missing summary, not wrong substance). **Add a `Blocks` header too** (rejected: the parent wave map already owns forward sequencing; a second forward index would drift). |

## Acceptance criteria

- [ ] **AC1 — The Bun model declares the nullable capability field. (R1)**
      Pass bar: `grep -qE 'PRFSaltCapability[[:space:]]+\*bool' apps/core/internal/models/passkey_credential.go` → exit 0.
- [ ] **AC2 — The SQL column name is present in the model. (R1)**
      Pass bar: `grep -Fq 'prf_salt_capability' apps/core/internal/models/passkey_credential.go` → exit 0.
- [ ] **AC3 — The model is registered in the tenant registry. (R3)**
      Pass bar: `grep -Fq '(*PasskeyCredential)(nil)' apps/core/internal/models/tenant.go` → exit 0.
- [ ] **AC4 — The generated up migration exists. (R3)**
      Pass bar: `test -f apps/core/migrations/000065_passkey_credential_prf_capability.up.sql` → exit 0.
- [ ] **AC5 — The matching down migration exists. (R3)**
      Pass bar: `test -f apps/core/migrations/000065_passkey_credential_prf_capability.down.sql` → exit 0.
- [ ] **AC6 — The SQL column is nullable boolean. (R1)**
      Pass bar: `grep -iqE 'prf_salt_capability[[:space:]]+boolean[[:space:]]+null' apps/core/migrations/000065_passkey_credential_prf_capability.up.sql` → exit 0.
- [ ] **AC7 — The migration is registered in the parity chain. (R4)**
      Pass bar: `grep -Fq '"000065_passkey_credential_prf_capability.up.sql"' apps/core/internal/provision/tenant_tables_test.go` → exit 0.
- [ ] **AC8 — No PRF-output or salt-material column exists in the migration. (R2)**
      Pass bar: `test "$(grep -oiE 'prf[a-z_]*' apps/core/migrations/000065_passkey_credential_prf_capability.up.sql | tr '[:upper:]' '[:lower:]' | sort -u)" = 'prf_salt_capability'` → exit 0. The only PRF-named token in the SQL is the boolean capability column.
- [ ] **AC9 — The tenant model carries no tenant_id column. (R5)**
      Pass bar: `! grep -q 'tenant_id' apps/core/internal/models/passkey_credential.go` → exit 0.
- [ ] **AC10 — The schema ERD is refreshed. (R4)**
      Pass bar: `grep -Fq 'prf_salt_capability' docs/architecture/schema-erd.md` → exit 0.
- [ ] **AC11 — Scoped model tests pass. (R6)**
      Pass bar: `cd apps/core && go test ./internal/models/... -count=1` → exit 0 (no failures, no venue required).
- [ ] **AC12 — Static analysis passes. (R6)**
      Pass bar: `cd apps/core && go vet ./...` → exit 0 (no findings).
- [ ] **AC13 — The tenant boundary and consuming lanes are stated. (R7)**
      Pass bar: `grep -Fq 'TKT-404d owns transport' docs/tickets/TKT-404c-credential-capability-metadata-model.md` → exit 0.
- [ ] **AC14 — Accepted ADR-017a is cited. (R7)**
      Pass bar: `grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' docs/tickets/TKT-404c-credential-capability-metadata-model.md` → exit 0.
- [ ] **AC15 — All six sibling slices are named. (R7)**
      Pass bar: `test "$(grep -oE 'TKT-404[a-g]' docs/tickets/TKT-404c-credential-capability-metadata-model.md | sort -u | wc -l)" -eq 7` → exit 0. (Seven family IDs including the parent.)

## Verification

Commands are owed by the implementation lane; none is run at cut because no code or SQL exists yet. Every bar is hermetic — no scratch venue, port or service is involved, and no fallback venue may be improvised if the Go toolchain is unavailable (record the blocker and stop).

```
AC1  grep -qE 'PRFSaltCapability[[:space:]]+\*bool' apps/core/internal/models/passkey_credential.go       → owed at close: exit 0
AC2  grep -Fq 'prf_salt_capability' apps/core/internal/models/passkey_credential.go                      → owed at close: exit 0
AC3  grep -Fq '(*PasskeyCredential)(nil)' apps/core/internal/models/tenant.go                            → owed at close: exit 0
AC4  test -f apps/core/migrations/000065_passkey_credential_prf_capability.up.sql                        → owed at close: exit 0
AC5  test -f apps/core/migrations/000065_passkey_credential_prf_capability.down.sql                      → owed at close: exit 0
AC6  grep -iqE 'prf_salt_capability[[:space:]]+boolean[[:space:]]+null' <up.sql>                          → owed at close: exit 0
AC7  grep -Fq '"000065_passkey_credential_prf_capability.up.sql"' apps/core/internal/provision/tenant_tables_test.go → owed at close: exit 0
AC8  only PRF token in <up.sql> equals 'prf_salt_capability'                                            → owed at close: exit 0
AC9  ! grep -q 'tenant_id' apps/core/internal/models/passkey_credential.go                              → owed at close: exit 0
AC10 grep -Fq 'prf_salt_capability' docs/architecture/schema-erd.md                                      → owed at close: exit 0
AC11 cd apps/core && go test ./internal/models/... -count=1                                             → owed at close: exit 0
AC12 cd apps/core && go vet ./...                                                                        → owed at close: exit 0
AC13 grep -Fq 'TKT-404d owns transport' docs/tickets/TKT-404c-...md                                      → PASS (exit 0)
AC14 grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' docs/tickets/TKT-404c-...md                          → PASS (exit 0)
AC15 distinct TKT-404[a-g] IDs                                                                           → PASS (7)
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-25 | project-manager (author/cutter) | Cut placeholder — QA gates owed, not run | `Status: draft`; no verdict at cut. At close: scoped model suite with coverage, `go vet ./...`, team-lead code review `A` or `A+`, read-only doc-integrity gate, then lead close verdict with full commit SHAs. |

## Files touched (TKT-404c)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-404c-credential-capability-metadata-model.md | 2026-11-25 | TBD (cut commit) |
| apps/core/internal/models/passkey_credential.go | 2026-11-25 | TBD (expected; same commit as SQL) |
| apps/core/internal/models/tenant.go | 2026-11-25 | TBD (one registration line) |
| apps/core/migrations/000065_passkey_credential_prf_capability.up.sql | 2026-11-25 | TBD (generated by migrate diff) |
| apps/core/migrations/000065_passkey_credential_prf_capability.down.sql | 2026-11-25 | TBD (generated rollback) |
| apps/core/internal/provision/tenant_tables_test.go | 2026-11-25 | TBD (one parity-chain basename) |
| docs/architecture/schema-erd.md | 2026-11-25 | TBD (same commit) |

## Risks / open questions

- A closed enum was rejected because a named `unknown` value can be mistaken for credential standing; if a later ADR introduces one, this child's Decision log must be superseded by a dated row, not rewritten.
- `000065` is the next free number at cut; if another lane lands 000065 first, this child must renumber both files and the parity entry in the same commit and record the reason.
- No venue is needed by these bars; if a lane tries to prove the SQL against the scratch venue and it is unreachable, that is a STOP line, not a reason to hand-write SQL or switch ports.
- The capability field must remain advisory: TKT-404e/404f must not read `false` or `NULL` as rejection, demotion or a downgrade signal.
