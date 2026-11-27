<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-404c — Credential and capability metadata model (Go-first)

- **Type:** feature
- **Priority:** P3
- **Tags:** database, security
- **Status:** draft
- **Responsible agent:** database-modeling
- **Agents (lifecycle):** project-manager (author/cutter); database-modeling (implementer — Bun model + rendered SQL pair, pending); backend-testing (testing, pending); security (QA static, pending); database-lead (QA code review + closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-25
- **Linked sessions:** `docs/sessions/2026-11-25.md`
- **Depends on:** ADR-017a (accepted), ADR-050 (accepted), ADR-026 §5/§6 and ADR-001 R2(v)/R3 (consumed for the per-device re-wrap registry), TKT-125e (done; multi-device sync), parent TKT-404 R5; wave-2 START is gated on the first wave-1 close (TKT-404a or TKT-404b), both now done; the PRF arm stays fail-closed-disabled by TKT-404a (done).

Parent: [TKT-404](../tickets/TKT-404-adr017a-passkey-prf-salt-family.md) (draft). This is its lettered child 404c. Sibling slices: TKT-404a (PRF-evaluation parameter pin), TKT-404b (UI/UX mockups), TKT-404d (capability transport contract), TKT-404e (WebAuthn enrollment probe), TKT-404f (WebAuthn login unlock branch), TKT-404g (negative-path verification). [ADR-017a-passkey-prf-salt-policy.md](../adr/ADR-017a-passkey-prf-salt-policy.md) is **accepted**; this child stores only its non-blocking capability metadata, never PRF output or salt material.

## Goal

A tenant-schema passkey credential record carries a nullable, non-blocking `prf_salt_capability` field, landed under the Go-first discipline of [the migration policy](../architecture/migration-policy.md) and [ADR-050](../adr/ADR-050-bun-go-first-model-discipline.md): the Bun model and the versioned SQL land in one commit (render the registered model's DDL, transcribe it into the `.up.sql`/`.down.sql` files in that same commit, and prove model≡SQL with `TestTenantModelsParityWithTenantTemplate`), the model is registered in `TenantModels()`, the migration is in the model≡SQL parity chain, and model equals SQL. The field describes an unlock capability only — it never promotes, demotes or rejects a credential, and it never stores PRF bytes or salt material. This child also owns a **separate** tenant-schema registry, `tenant_{tid}.passkey_device_bundles`, holding one wrapped-rootKEK bundle per enrolled device/credential: a second model and a second generated migration pair, not a column on the capability carrier and not a second wrap on `tenant_{tid}.users.wrapped_crk`. Both models share the same Go-first chain and the same atomic commit; R1 and R2 for `passkey_credentials` remain exactly as pinned.

## Requirements

- **R1 — Concrete field shape.** The capability field MUST be a nullable boolean: Go `PRFSaltCapability *bool` mapped to SQL `prf_salt_capability BOOLEAN NULL` with no default. `NULL` means not probed or unknown, `true` means salt-capable, `false` means `non-PRF-salt`; all three values enroll identically. `Supersedes: none`
- **R2 — No key material in the carrier.** The credential record MUST NOT contain any PRF output, PRF result or salt-material column; a closed enum or byte column for the probe result is forbidden. The WebAuthn COSE public key is not PRF material and is the only byte column besides the credential id. `Supersedes: none`
- **R3 — Go-first chain.** The change MUST start as a Bun model in `apps/core/internal/models/`, MUST be registered in `TenantModels()`, MUST render the registered model's DDL and transcribe it into `NNNNNN_*.up.sql` and the matching `.down.sql` in the same commit, MUST carry a `WHY` comment, and MUST prove model≡SQL with `TestTenantModelsParityWithTenantTemplate`. No `migrate diff` subcommand exists at HEAD (`go run ./cmd/migrate --help` exposes only down/fresh/help/one/status/up/up-to; ADR-050:108,158 and ADR-052:46 disclose the drift), and no hand-written dev SQL is permitted — transcription of rendered DDL only. `Supersedes: none`
- **R4 — Parity registration and equivalence.** The generated migration MUST be added to the model≡SQL parity chain in `apps/core/internal/provision/tenant_tables_test.go`; model and SQL MUST agree bidirectionally, and `docs/architecture/schema-erd.md` MUST be refreshed in the same commit. `Supersedes: none`
- **R5 — Tenant boundary and non-blocking semantics.** The table is tenant-schema only with no `tenant_id` column and no SQL FK to `public.*`; structural schema isolation is the boundary, and any policy needed later rides Go registries, never hand-written SQL. The capability value MUST NOT gate enrollment, change the tenant-scoped `sub`, re-wrap or re-encrypt stored data. `Supersedes: none`
- **R6 — Gates.** Scoped `go test ./internal/models/...` MUST exit 0 and `go vet ./...` MUST exit 0 from `apps/core`. `Supersedes: none`
- **R7 — Lineage is checkable.** This ticket MUST cite the accepted ADR-017a, name parent TKT-404 as draft, name all six sibling slices, and state that TKT-404d owns transport while TKT-404e/404f consume the field. `Supersedes: none`
- **R8 — Per-device bundle registry shape.** The separate registry MUST be `tenant_{tid}.passkey_device_bundles`, modeled by `PasskeyDeviceBundle` in `apps/core/internal/models/passkey_device_bundle.go`, with the exact fields pinned in `## Implementation details`: PK `ID`, inherited tenant-scoped `sub`, `credential_id` bytea UNIQUE (one wrap per credential), opaque `wrap_kid`, `wrapped_rootkek` bytea, first-class `wrapped_rootkek_nonce` bytea, non-secret 32B `rootkek_wrap_salt` bytea and `CreatedAt`. It MUST carry no plaintext key, no PRF-output or PRF-result column, no salt-material column (the wrap salt is non-secret ceremony salt, not PRF material), no `tenant_id` and no SQL FK to `public.*`. `Supersedes: none`
- **R9 — Multi-device re-wrap, never re-mint or overwrite.** Enrolling a new device MUST write a NEW registry row containing a re-wrap of the SAME `rootKEK` bytes under that device's KEK (ADR-001 R2(v) re-wrap-not-re-mint; ADR-026:245); it MUST NOT overwrite another device's row, MUST NOT change `tenant_{tid}.users.wrapped_crk`, MUST NOT fork the tenant-scoped `sub`, and MUST NOT re-encrypt stored data. This is device enrollment, NOT the forbidden "capability-change re-wrap" in parent R1. The blob is KEK-source-agnostic: `wrap_kid` records which arm sealed it; today the only implemented KEK source is OPAQUE export (`ceremony.ts`) and the PRF arm stays fail-closed-disabled by TKT-404a. This child MUST NOT pin PRF evaluation parameters or store PRF output. `Supersedes: none`

## Background / context

ADR-017a D1 pins the PRF-salt probe result as non-blocking metadata recorded alongside the credential; D2 keeps a `non-PRF-salt` passkey a first-class factor under the same tenant-scoped `sub`; D3 forbids software-emulated salt and server-known or stored PRF output. The parent's R5 binds this child to the Go-first chain. `ADR-050-bun-go-first-model-discipline.md` (accepted) pins BUN idiom, registry disjointness and zero-FK tenant carriers; `migration-policy.md §1` pins model → register → rendered-DDL SQL transcribed into versioned files → same commit, with a `WHY` comment and a `.down.sql` for every up migration, and requires the ERD refresh in that commit; §1's literal `migrate diff` wording is stale — ADR-050:158 and ADR-052:46 disclose that the CLI has no `diff` subcommand, and `TestTenantModelsParityWithTenantTemplate` is the executable model≡SQL proof.

At the fix-pass HEAD the latest tenant migration pair is `000067_sessions_booking_unique` (`000065_booking_confirmed_outbox` and `000066_live_session_trigger_job` landed after this ticket was cut); the parity chain at `apps/core/internal/provision/tenant_tables_test.go:213-249` applies reviewed tenant-template migrations by exact basename, and `TestBookingSlotExclusionMigrationIsRegisteredInParityChain` at `apps/core/internal/models/booking_slot_exclusion_test.go:126` is the precedent for pinning chain registration. The next free numbers are 000068 for the capability pair and 000069 for the bundle pair. This child owns the stored shape only; TKT-404d pins the wire field that carries the same three-state value, and TKT-404e/404f consume it.

## Scope

- In scope:
  - One new Bun model `apps/core/internal/models/passkey_credential.go` with the concrete field shape fixed below.
  - One registration line in `apps/core/internal/models/tenant.go` inside `TenantModels()`.
  - One rendered-DDL migration pair `apps/core/migrations/000068_passkey_credential_prf_capability.up.sql` / `.down.sql` and one parity-chain entry in `apps/core/internal/provision/tenant_tables_test.go`.
  - The `docs/architecture/schema-erd.md` refresh and the scoped Go gates.
  - One new Bun model `apps/core/internal/models/passkey_device_bundle.go` declaring `PasskeyDeviceBundle` with the per-device bundle fields fixed below.
  - A second registration line in `apps/core/internal/models/tenant.go` inside `TenantModels()` for `(*PasskeyDeviceBundle)(nil)`, never in `PublicModels()`.
  - One rendered-DDL migration pair `apps/core/migrations/000069_passkey_device_bundles.up.sql` / `.down.sql` and one parity-chain entry for that exact up basename in `apps/core/internal/provision/tenant_tables_test.go` (000068 remains the capability field's pair).
- Out of scope / non-goals:
  - Transport, proto or gateway DTO work (TKT-404d); enrollment ceremony or login unlock logic (TKT-404e/404f); UI rendering (TKT-404b); negative-path suite execution (TKT-404g).
  - Storing PRF output, PRF result bytes or salt material; changing the `sub`; re-encryption or re-wrapping key material.
  - Hand-written SQL, `PublicModels()` registration, public-schema tables, SQL FKs to `public.*`, RLS policies written in SQL, or a `tenant_id` column on the new table.
  - Editing ADR-017, ADR-017a, ADR-026, ADR-050, the parent, any sibling ticket, the README or a session file.
  - Any second wrap on `tenant_{tid}.users.wrapped_crk`, any mutation of that column or of `public.*`, any change to the R1/R2 capability carrier, any per-device key re-mint, and any client ceremony or login-unlock code (TKT-404e/404f own those).
  - PRF evaluation inputs or parameters, stored PRF output/result or PRF salt material, and any live venue, port, credential or service contact.

**Interface boundaries (consumed):** this child consumes ADR-017a D1–D3 (accepted; metadata semantics and fail-closed factor class), ADR-050 (Bun idiom, registry disjointness, zero-FK tenant carriers), and `migration-policy.md §1` (Go-first chain). The half owned here is the stored field shape, its registration and its generated SQL; the half owned by those sources is the ruling and the discipline being followed, cited rather than rewritten. TKT-404d consumes this exact three-state shape as `optional bool` on the wire and does not reinterpret it; TKT-404e/404f consume the stored value without changing enrollment standing or stored key material.

**Interface boundaries consumed for the per-device registry:** ADR-026 §5/§6 (`:91-98`, `:114-122`, `:217`) owns the tenant-scoped placement, the wrap AAD/nonce rule (fresh CSPRNG 96-bit per wrap; the nonce is a first-class non-secret column, never an envelope copy) and the opaque `wrap_kid` grammar (`tenant/{tid}/kek/{purpose}/v{n}`, never a slug, name or `sub`); this child stores the resulting bundle only and writes no crypto construction. ADR-001 R2(v)/R3 (`:194-200`) own re-wrap-not-re-mint and the single-`wrapped_crk`-row overwrite doctrine; TKT-125:245 records the concrete multi-device hazard. The registry removes that one-row-per-person overwrite by giving each credential its own row, without touching the identity-row wrap. TKT-125e (done) owns multi-device sync consumption of wrapped blobs; this child fixes only the stored shape. TKT-404a (done) owns the fail-closed-disabled PRF arm; this child records only which arm sealed a blob through `wrap_kid` and never pins PRF evaluation or stores PRF bytes.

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
- Render the registered Bun model's DDL and transcribe it into `apps/core/migrations/000068_passkey_credential_prf_capability.up.sql` and `apps/core/migrations/000068_passkey_credential_prf_capability.down.sql` in the same commit (the CLI has no `diff` subcommand); the up file carries a `WHY` comment that uses no PRF token other than the column name; the down file rolls the table back.
- Add the exact basename `"000068_passkey_credential_prf_capability.up.sql",` to the list at `apps/core/internal/provision/tenant_tables_test.go:213-249` so the model≡SQL parity gate applies it.
- Refresh `docs/architecture/schema-erd.md` with the new table and column in the same commit; model, registration, migration pair, parity entry and ERD share one atomic commit carrying the `Refs: TKT-404c` footer.
- No live venue is required: `ddlparity` reads SQL files and the two named deliverable-scoped parity tests run against Bun models with no DSN. The full `go test ./internal/models/...` suite is NOT hermetic at this HEAD — `apps/core/internal/models/tenant_integration_test.go:43` hardcodes a live `postgres://csprng:csprng@localhost:5432/csprng` DSN — so it is deliberately not a pass bar for this child. Do not provision or contact the scratch venue for this child.
- Second model `apps/core/internal/models/passkey_device_bundle.go` declares `type PasskeyDeviceBundle struct` with `bun.BaseModel` embedded first and tag `bun:"table:passkey_device_bundles"`. Exact field layout (names, types and tags are pinned, not left to the implementer):
  - `ID uuid.UUID` primary key with `bun:"id,pk,type:uuid,default:gen_random_uuid()"` (the sibling `PasskeyCredential` tag shape).
  - `Subject string` with `bun:"sub,notnull,type:text"` — the inherited tenant-scoped `sub`, never forked.
  - `CredentialID []byte` with `bun:"credential_id,notnull,type:bytea,unique"` — one wrap per credential, so a second enrollment of the SAME credential cannot overwrite a device's row.
  - `WrapKid string` with `bun:"wrap_kid,notnull,type:text"` — the opaque ADR-026 §6 grammar label, never a slug, a name or `sub`.
  - `WrappedRootKEK []byte` with `bun:"wrapped_rootkek,nullzero,type:bytea"`.
  - `WrappedRootKEKNonce []byte` with `bun:"wrapped_rootkek_nonce,nullzero,type:bytea"` — first-class non-secret column with a fresh 12B CSPRNG value per wrap, never an envelope copy.
  - `RootKEKWrapSalt []byte` with `bun:"rootkek_wrap_salt,nullzero,type:bytea"` — a 32B non-secret HKDF salt.
  - `CreatedAt time.Time` with `bun:"created_at,notnull,default:now()"`.
- No plaintext key column, no PRF-output/PRF-result column and no PRF salt-material column; `rootkek_wrap_salt` is ceremony wrap salt, not PRF material. No `tenant_id`, no SQL FK to `public.*`, and no PRF evaluation parameter in this model or its SQL.
- Register `(*PasskeyDeviceBundle)(nil)` in `TenantModels()` only (a second line beside `(*PasskeyCredential)(nil)` at `apps/core/internal/models/tenant.go`), never in `PublicModels()` (ADR-050 D6 registry direction law).
- Render the registered `PasskeyDeviceBundle` DDL and transcribe it into `apps/core/migrations/000069_passkey_device_bundles.up.sql` and `apps/core/migrations/000069_passkey_device_bundles.down.sql` in the same commit (000068 stays the capability field's pair; no `migrate diff` subcommand exists); the up file carries a `WHY` comment. Add the exact basename `"000069_passkey_device_bundles.up.sql",` to the parity list at `apps/core/internal/provision/tenant_tables_test.go`. Refresh `docs/architecture/schema-erd.md` with the new table and columns. Model + both registrations + both SQL pairs + both parity entries + ERD land in ONE atomic commit carrying `Refs: TKT-404c`. No hand-written SQL and no live venue.

## Plan

0. Because this ruling expands 404c after its earlier draft pre-flight ACCEPT, re-run the draft-ticket pre-flight promotion review loop (TKT-258) at the new HEAD before any promotion or dispatch: two read-only lanes, every AC pass bar executed, fix then re-review until dual ACCEPT, max 10 passes. No AC is ticked and `Status` stays `draft` in this authoring change.
1. Write both Bun models and both registrations in `TenantModels()`; render each registered model's DDL and transcribe it into the 000068 and 000069 up/down pairs in the same commit, proving model≡SQL with `TestTenantModelsParityWithTenantTemplate` (no `migrate diff` subcommand exists); add both up basenames to the parity chain and refresh the ERD. Commit both models + both SQL pairs + both registrations + both parity entries + ERD together under `Refs: TKT-404c`.
2. Run every AC pass bar and paste command + exit into `## Verification`; gate class is schema/model work with deliverable-scoped hermetic Go tests (the two named model parity tests) and the hermetic `ddlparity` gate — the full model suite is non-hermetic at HEAD and is not a bar; no venue and no service start.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | Use a nullable boolean for `prf_salt_capability`, not a closed enum and not bytes. | The probed result is binary at this altitude — salt-capable or `non-PRF-salt` — and ADR-017a D1 requires a third truthful state for "not probed". SQL `NULL` expresses that without inventing a named enum value that could be read as a capability class or credential standing. A boolean cannot carry PRF output or salt material. | **Closed enum with `unknown` member** (rejected: third named value invites standing semantics and drifts from the nullable-Bun precedent at `tenant.go`); **byte column** (rejected: ADR-017a D3 forbids server-held PRF material); **NOT NULL boolean** (rejected: would fabricate a result for rows enrolled before the probe). |
| 2026-11-25 | Put the carrier in the tenant schema with no `tenant_id` and no SQL FK, registered in `TenantModels()` only. | Per `rbac-rls.md §3.3` and ADR-050 D5/D6, tenant tables are tenant_id-free and the schema is the isolation boundary; cross-schema FKs are structurally impossible and registry direction is one-way. Structural isolation needs no new RLS policy in SQL. | **Public-schema table** (rejected: wrong isolation boundary and registry); **`tenant_id` column** (rejected: duplicates the schema boundary); **SQL FK to `public.*`** (rejected: ADR-050 D4/D5 and parity gate). |
| 2026-11-25 | Use `migrate diff` for 000068 and register that exact basename in the parity chain. | `migration-policy.md §1` and ADR-050 require model-first generation, model equals SQL, one atomic commit, and a reviewable template comparison; a migration outside the chain is unreviewed by the only bidirectional gate (`booking_slot_exclusion_test.go:126` precedent). | **Hand-written SQL** (rejected: dev-prod drift); **SQL-only change** (rejected: no typed mapping); **unregistered migration** (rejected: unreviewed template drift). |
| 2026-11-25 | Own storage only; leave transport to TKT-404d and consumption to TKT-404e/404f. | The parent fixes one lane per child and one close bar; re-defining the wire field or the unlock branch here would duplicate contracts and create drift. | **Add proto fields here** (rejected: TKT-404d owns wire); **implement the probe or unlock branch here** (rejected: TKT-404e/404f own them). |
| 2026-11-25 | Correct the `Agents (lifecycle)` roster to name the owning lanes for every lifecycle stage up front, with `(pending)` on stages not yet run. | At cut the roster read `project-manager (author/cutter); implementers (pending); testing (pending); QA (pending); closer (pending)` — a generic placeholder naming no owning lane, which is a cut-time defect. The replacement names the actual owning lane for each stage and matches this ticket's declared scope and lane plus the house precedent at `TKT-207w:10`, `TKT-316f:10`, `TKT-316k:10` and `TEMPLATE.md:15-31`. Only the placeholder roster text changed; no Status, AC box, index, scope or other header field was touched. | Leave the generic placeholders (rejected: no pre-commit ownership — the roster names no lane); fill the roster only after the work lands (rejected: the roster is the forward ownership record, not a retrospective log); rename roles that already happened (rejected: none did — only the placeholder text changed). |
| 2026-11-25 | Correct the `Responsible agent` dispatch pointer to `database-modeling` — the implementing lane accountable for the next action. | At cut the field was `database-lead`, a lead pointer rather than the implementing lane; the user ruling 2026-11-25 makes it the dispatch pointer to the implementing lane or the lead accountable for the next action, and this child's next action is the Bun model plus `migrate diff` SQL owned by `database-modeling`. `architect` is excluded because it authors ADRs, not tickets. | Leave the lead/PM pointer (rejected: names no owner of the next action); name `architect` (rejected: ADR-only DRI, not a ticket lane). |
| 2026-11-26 | Add a `Depends on` header naming this ticket's consumed interfaces and wave start gates. | The family recorded dependencies only in the parent wave map and each child's `Interface boundaries (consumed)`; a stale handoff such as TKT-404f consuming TKT-404a's `pinned parameters` that were never pinned was therefore invisible to a header-level planner. The header is additive documentation only, with no AC, Status, scope, sibling or ADR byte changed, and makes the dependency greppable. | **Omit it** (rejected: dependencies stay invisible in the field a planner checks). **Rewrite the wave map or Interface boundaries** (rejected: those are accurate; the defect is a missing summary, not wrong substance). **Add a `Blocks` header too** (rejected: the parent wave map already owns forward sequencing; a second forward index would drift). |
| 2026-11-26 | **User ruling — fold the per-device wrapped-bundle registry into 404c as a SEPARATE registry table.** | The user ruled directly that "the per-device bundle is separate registry but folded into 404c". A prior session entry declined a key-registry expansion under the then-current 404c R2; this ruling expands the ticket's scope, while R1 and R2 of the capability carrier stay byte-identical. A separate table gives each enrolled credential its own row, so a second device re-wraps the same `rootKEK` without overwriting another device's row — the single-row hazard recorded at TKT-125:245 and ADR-001 R3 — and R2's "no key material in the carrier" remains true because no key column is added to `passkey_credentials`. PM-authored edits to the README index row and the session coverage log record this scope change; they are not part of the implementation slice's scope. | **A column on `passkey_credentials`** (rejected: R2 forbids key material in the carrier and one row per credential would recreate the single-row overwrite); **a new lettered child 404h** (rejected: the user ruled fold-in, not a new ticket); **a new sequential ticket** (rejected: same reason, and it breaks the family roll-up). |
| 2026-11-26 | Do not replace or second-wrap `tenant_{tid}.users.wrapped_crk`; store per-device re-wraps in the new registry only. | ADR-026 §5 row 1 (`:91`) places the identity-row wrap at `tenant_{id}.users.wrapped_crk`; replacing it would orphan every `wrapped_srk_p`, `wrapped_eph_priv_p` and recording derived from the existing `rootKEK` — the permanent loss ADR-001 R3 records. The registry is additive: one new row per enrolled credential, the same `rootKEK` bytes under a device-specific KEK. | **Overwrite `users.wrapped_crk` per device** (rejected: ADR-001 R3 permanent destruction of derived material); **add a second wrap column to `users`** (rejected: still an identity-row single wrap, no per-device fan-out, drift from ADR-026 §5 row 1). |
| 2026-11-26 | The registry stores no PRF output, PRF result or salt material, and pins no PRF evaluation parameters. | ADR-017a D3 forbids server-known or stored PRF output, and TKT-404a (done today) pins the PRF arm fail-closed-disabled; the only implemented KEK source is OPAQUE export in `ceremony.ts`. `wrap_kid` is an opaque label recording which arm sealed a blob, so the registry is KEK-source-agnostic without carrying PRF material. `rootkek_wrap_salt` is non-secret ceremony wrap salt, not PRF salt material. | **Store PRF output for later unlock** (rejected: ADR-017a D3 plus 404a's disabled arm); **pin WebAuthn hmac-secret evaluation parameters here** (rejected: the ADR-026 R5b residual and 404f's lane still need a cited construction). |
| 2026-11-26 | A newly enrolled device re-wraps the SAME `rootKEK` under its device KEK; it never re-mints. | ADR-001 R2(v) (`:194`) pins rotation as re-wrap-never-re-mint and ADR-026:245 records the same discipline; this is even more load-bearing for enrollment, where a re-mint would orphan existing derived material. The new row is device enrollment, expressly NOT the capability-change re-wrap forbidden by parent R1 — no key material, `sub` or stored data changes. | **Mint a fresh `rootKEK` per device** (rejected: re-wrap never re-mint; orphans derived blobs); **reuse one shared wrap row for all devices** (rejected: the TKT-125:245 overwrite hazard). |
| 2026-11-26 | Generate 000069 with `migrate diff` and land model + registration + SQL pair + parity entry + ERD in one atomic commit. | `docs/architecture/migration-policy.md §1` and ADR-050 require model-first generation, model equals SQL, no hand-written dev SQL, and the same-commit ERD refresh; the parity chain at `tenant_tables_test.go` is the only bidirectional model-SQL gate. No venue is needed by the bars. | **Hand-written SQL** (rejected: dev-prod drift, migration policy §5); **SQL-only change** (rejected: no typed Bun mapping); **unregistered migration or separate commit** (rejected: unreviewed drift and broken atomicity). |
| 2026-11-27 | Supersede the `migrate diff` mandate in the 2026-11-25 R3 row, the 2026-11-26 000069 row and the 2026-11-25 dispatch-pointer row: the repo-supported carrier is render model → transcribe SQL in the same commit → prove model≡SQL with `TestTenantModelsParityWithTenantTemplate`. | `go run ./cmd/migrate --help` at this HEAD exposes only down/fresh/help/one/status/up/up-to, with no `diff` subcommand; ADR-050:108,158 and ADR-052:46 disclose the drift, while `docs/architecture/migration-policy.md:18` still names the stale tool. The binding wording now lives in Goal, R3, Background, Implementation details, Plan step 1 and the parity gate; the historical decision rows keep their original words (with numbers renumbered by the next row) as superseded record, never silently reworded. | Keep `migrate diff` (rejected: unmeetable with the shipped CLI — the technical lane graded HOLD C); invent SQL without rendering the model (rejected: no model≡SQL proof and dev-prod drift); drop the parity proof (rejected: removes the only bidirectional gate). |
| 2026-11-27 | Renumber both migration pairs from 000065/000066 to 000068/000069 and mirror the numbers in the parent's 404c boundary bullet. | `ls apps/core/migrations/ \| tail` shows `000065_booking_confirmed_outbox`, `000066_live_session_trigger_job` and `000067_sessions_booking_unique` already committed at this HEAD, so the cut-time pins are occupied; the ticket's own cut-time Risks row already mandates renumbering on collision. Capability pair = 000068, bundle pair = 000069, applied consistently to Background, Scope, Implementation details, AC4–AC7, AC20–AC22, Verification, Files touched and the two old decision rows. The parent subticket scope cell carried no migration numbers and its status cell is untouched. | Keep 000065/000066 (rejected: unmeetable filenames colliding with landed migrations); renumber only one pair (rejected: the pairs must stay adjacent and disjoint); edit the parent status cell or the README (rejected: outside this slice). |
| 2026-11-27 | Replace AC11/AC30's full-suite bar with two named hermetic parity tests, close the five vacuous negations with positive existence guards, add AC32/AC33 invariants, and move the foreign-drift parity gate to an owed-at-close Verification row. | The old bar `go test ./internal/models/... -count=1` exits 1 at this HEAD on `TestBookingSlotExclusionOnTemplateWhenChainApplied` because `apps/core/internal/models/tenant_integration_test.go:43` hardcodes a live `postgres://csprng:csprng@localhost:5432/csprng` DSN (verified, exit 1): non-hermetic and unreachable by this authoring pass. AC9/24/25/28/29 passed on absent files, so each now requires `test -f` first. The R4 parity gate exits 1 today on six pre-existing findings owned by other lanes; it stays owed at close, is not an AC, and is not weakened. | Keep the full suite (rejected: non-hermetic and RED for a foreign DSN); weaken or drop the parity gate (rejected: hides foreign drift); leave `! grep` bars alone (rejected: vacuously green at cut). |
| 2026-11-27 | Fix-pass summary after pre-flight pass 1: lifecycle lane ACCEPT A−; technical lane HOLD C, below the B− floor. | Both verdicts were reproduced at the current HEAD before editing: the occupied migration pins, the nonexistent `migrate diff` subcommand, the non-hermetic full-suite ACs, five vacuous negations and the uncheckable R4 parity obligation were confirmed by direct command output. This authoring pass changes no code, SQL, ADR byte, Status line or AC box, and dispatches nothing; the two read-only lanes must re-flight at the new HEAD. | Leave the stale numbers and tool mandate (rejected: unmeetable and false); drop the parity bar (rejected: hides foreign drift); keep the full model suite (rejected: non-hermetic); promote on one half only (rejected: both halves required at one HEAD). |

## Acceptance criteria

- [ ] **AC1 — The Bun model declares the nullable capability field. (R1)**
      Pass bar: `grep -qE 'PRFSaltCapability[[:space:]]+\*bool' apps/core/internal/models/passkey_credential.go` → exit 0.
- [ ] **AC2 — The SQL column name is present in the model. (R1)**
      Pass bar: `grep -Fq 'prf_salt_capability' apps/core/internal/models/passkey_credential.go` → exit 0.
- [ ] **AC3 — The model is registered in the tenant registry. (R3)**
      Pass bar: `grep -Fq '(*PasskeyCredential)(nil)' apps/core/internal/models/tenant.go` → exit 0.
- [ ] **AC4 — The generated up migration exists. (R3)**
      Pass bar: `test -f apps/core/migrations/000068_passkey_credential_prf_capability.up.sql` → exit 0.
- [ ] **AC5 — The matching down migration exists. (R3)**
      Pass bar: `test -f apps/core/migrations/000068_passkey_credential_prf_capability.down.sql` → exit 0.
- [ ] **AC6 — The SQL column is nullable boolean. (R1)**
      Pass bar: `grep -iqE 'prf_salt_capability[[:space:]]+boolean[[:space:]]+null' apps/core/migrations/000068_passkey_credential_prf_capability.up.sql` → exit 0.
- [ ] **AC7 — The migration is registered in the parity chain. (R4)**
      Pass bar: `grep -Fq '"000068_passkey_credential_prf_capability.up.sql"' apps/core/internal/provision/tenant_tables_test.go` → exit 0.
- [ ] **AC8 — No PRF-output or salt-material column exists in the migration. (R2)**
      Pass bar: `test "$(grep -oiE 'prf[a-z_]*' apps/core/migrations/000068_passkey_credential_prf_capability.up.sql | tr '[:upper:]' '[:lower:]' | sort -u)" = 'prf_salt_capability'` → exit 0. The only PRF-named token in the SQL is the boolean capability column.
- [ ] **AC9 — The tenant model carries no tenant_id column. (R5)**
      Pass bar: `test -f apps/core/internal/models/passkey_credential.go && ! grep -q 'tenant_id' apps/core/internal/models/passkey_credential.go` → exit 0.
- [ ] **AC10 — The schema ERD is refreshed. (R4)**
      Pass bar: `grep -Fq 'prf_salt_capability' docs/architecture/schema-erd.md` → exit 0.
- [ ] **AC11 — Scoped model tests pass. (R6)**
      Pass bar: `test "$(grep -hE '^func TestPasskey(Credential|DeviceBundle)ModelParity\(' apps/core/internal/models/*_test.go | wc -l)" -eq 2 && cd apps/core && go test ./internal/models/... -run '^TestPasskey(Credential|DeviceBundle)ModelParity$' -count=1 -v | grep -c '^--- PASS:' | grep -q '^2$'` → exit 0; RED at draft solely because the two named test functions do not exist (no code, no venue).
- [ ] **AC12 — Static analysis passes. (R6)**
      Pass bar: `cd apps/core && go vet ./...` → exit 0 (no findings).
- [ ] **AC13 — The tenant boundary and consuming lanes are stated. (R7)**
      Pass bar: `grep -Fq 'TKT-404d owns transport' docs/tickets/TKT-404c-credential-capability-metadata-model.md` → exit 0.
- [ ] **AC14 — Accepted ADR-017a is cited. (R7)**
      Pass bar: `grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' docs/tickets/TKT-404c-credential-capability-metadata-model.md` → exit 0.
- [ ] **AC15 — All six sibling slices are named. (R7)**
      Pass bar: `test "$(grep -oE 'TKT-404[a-g]' docs/tickets/TKT-404c-credential-capability-metadata-model.md | sort -u | wc -l)" -eq 7` → exit 0. (`TKT-404[a-g]` matches the seven lettered children 404a–404g only; the bare parent `TKT-404` is NOT matched. Bar and count stay unchanged.)
- [ ] **AC16 — The per-device bundle model file exists. (R8)**
      Pass bar: `test -f apps/core/internal/models/passkey_device_bundle.go` → exit 0.
- [ ] **AC17 — The bundle model type and table are declared. (R8)**
      Pass bar: `grep -Fq 'type PasskeyDeviceBundle struct' apps/core/internal/models/passkey_device_bundle.go && grep -Fq 'bun:"table:passkey_device_bundles"' apps/core/internal/models/passkey_device_bundle.go` → exit 0.
- [ ] **AC18 — Every pinned field tag is present in the bundle model. (R8)**
      Pass bar: `for t in 'sub,notnull,type:text' 'credential_id,notnull,type:bytea,unique' 'wrap_kid,notnull,type:text' 'wrapped_rootkek,nullzero,type:bytea' 'wrapped_rootkek_nonce,nullzero,type:bytea' 'rootkek_wrap_salt,nullzero,type:bytea'; do grep -Fq "$t" apps/core/internal/models/passkey_device_bundle.go || exit 1; done` → exit 0.
- [ ] **AC19 — The bundle model is registered in the tenant registry only. (R8)**
      Pass bar: `grep -Fq '(*PasskeyDeviceBundle)(nil)' apps/core/internal/models/tenant.go && ! grep -Fq '(*PasskeyDeviceBundle)(nil)' apps/core/internal/models/public.go` → exit 0.
- [ ] **AC20 — The generated up migration for 000069 exists. (R8)**
      Pass bar: `test -f apps/core/migrations/000069_passkey_device_bundles.up.sql` → exit 0.
- [ ] **AC21 — The matching 000069 down migration exists. (R8)**
      Pass bar: `test -f apps/core/migrations/000069_passkey_device_bundles.down.sql` → exit 0.
- [ ] **AC22 — The 000069 up basename is in the parity chain. (R4, R8)**
      Pass bar: `grep -Fq '"000069_passkey_device_bundles.up.sql"' apps/core/internal/provision/tenant_tables_test.go` → exit 0.
- [ ] **AC23 — The ERD carries the new registry. (R4, R8)**
      Pass bar: `grep -Fq 'passkey_device_bundles' docs/architecture/schema-erd.md` → exit 0.
- [ ] **AC24 — The bundle model carries no tenant_id column. (R5, R8)**
      Pass bar: `test -f apps/core/internal/models/passkey_device_bundle.go && ! grep -q 'tenant_id' apps/core/internal/models/passkey_device_bundle.go` → exit 0.
- [ ] **AC25 — No PRF output/result/salt-material bytea column is in the up migration. (R2, R8)**
      Pass bar: `test -f apps/core/migrations/000069_passkey_device_bundles.up.sql && ! grep -iE 'prf[_-]?(output|result|salt).*bytea' apps/core/migrations/000069_passkey_device_bundles.up.sql` → exit 0.
- [ ] **AC26 — The credential-id unique constraint is present in the up migration. (R8)**
      Pass bar: `grep -iqE 'unique.*credential_id|credential_id.*unique' apps/core/migrations/000069_passkey_device_bundles.up.sql` → exit 0.
- [ ] **AC27 — The fresh nonce and wrap-salt columns are present in the up migration. (R8)**
      Pass bar: `grep -iqE 'wrapped_rootkek_nonce[[:space:]]+bytea' apps/core/migrations/000069_passkey_device_bundles.up.sql && grep -iqE 'rootkek_wrap_salt[[:space:]]+bytea' apps/core/migrations/000069_passkey_device_bundles.up.sql` → exit 0.
- [ ] **AC28 — The up migration never touches wrapped_crk. (R9)**
      Pass bar: `test -f apps/core/migrations/000069_passkey_device_bundles.up.sql && ! grep -q 'wrapped_crk' apps/core/migrations/000069_passkey_device_bundles.up.sql` → exit 0.
- [ ] **AC29 — The bundle model stores no plaintext key, PRF output or PRF evaluation parameters. (R2, R9)**
      Pass bar: `test -f apps/core/internal/models/passkey_device_bundle.go && ! grep -iE 'plaintext|prf[_-]?(output|result|eval|param)' apps/core/internal/models/passkey_device_bundle.go` → exit 0.
- [ ] **AC30 — Scoped model tests pass (both models). (R6)**
      Pass bar: `test "$(grep -hE '^func TestPasskey(Credential|DeviceBundle)ModelParity\(' apps/core/internal/models/*_test.go | wc -l)" -eq 2 && cd apps/core && go test ./internal/models/... -run '^TestPasskey(Credential|DeviceBundle)ModelParity$' -count=1 -v | grep -c '^--- PASS:' | grep -q '^2$'` → exit 0; RED at draft solely because the two named test functions do not exist (no code, no venue).
- [ ] **AC31 — Static analysis passes. (R6)**
      Pass bar: `cd apps/core && go vet ./...` → exit 0 (no findings).
- [ ] **AC32 — Neither up migration leaks the tenant boundary. (R5)**
      Pass bar: `for f in apps/core/migrations/000068_passkey_credential_prf_capability.up.sql apps/core/migrations/000069_passkey_device_bundles.up.sql; do test -f "$f" || exit 1; ! grep -qE 'tenant_id|REFERENCES[[:space:]]+public\.' "$f" || exit 1; done` → exit 0.
- [ ] **AC33 — The credential model carries no PRF-output/result byte column. (R2)**
      Pass bar: `test -f apps/core/internal/models/passkey_credential.go && ! grep -iE 'prf[_-]?(output|result).*(\[\]byte|bytea)' apps/core/internal/models/passkey_credential.go` → exit 0.

## Verification

Commands are owed by the implementation lane; none is run at cut because no code or SQL exists yet. The AC bars are deliverable-scoped and hermetic — the two named model parity tests take no DSN and `ddlparity` reads SQL files; no scratch venue, port or service is involved, and no fallback venue may be improvised if the Go toolchain is unavailable (record the blocker and stop). The full `go test ./internal/models/...` suite is NOT hermetic at this HEAD (`apps/core/internal/models/tenant_integration_test.go:43` hardcodes a live `postgres://csprng:csprng@localhost:5432/csprng` DSN) and is therefore not a pass bar. The R4 parity gate below is hermetic but currently RED for pre-existing committed drift owned by another lane; it is owed at close, not a new AC.

```
AC1  grep -qE 'PRFSaltCapability[[:space:]]+\*bool' apps/core/internal/models/passkey_credential.go       → owed at close: exit 0
AC2  grep -Fq 'prf_salt_capability' apps/core/internal/models/passkey_credential.go                      → owed at close: exit 0
AC3  grep -Fq '(*PasskeyCredential)(nil)' apps/core/internal/models/tenant.go                            → owed at close: exit 0
AC4  test -f apps/core/migrations/000068_passkey_credential_prf_capability.up.sql                        → owed at close: exit 0
AC5  test -f apps/core/migrations/000068_passkey_credential_prf_capability.down.sql                      → owed at close: exit 0
AC6  grep -iqE 'prf_salt_capability[[:space:]]+boolean[[:space:]]+null' <up.sql>                          → owed at close: exit 0
AC7  grep -Fq '"000068_passkey_credential_prf_capability.up.sql"' apps/core/internal/provision/tenant_tables_test.go → owed at close: exit 0
AC8  only PRF token in <up.sql> equals 'prf_salt_capability'                                            → owed at close: exit 0
AC9  test -f apps/core/internal/models/passkey_credential.go && ! grep -q 'tenant_id' <credential model>                              → owed at close: exit 0
AC10 grep -Fq 'prf_salt_capability' docs/architecture/schema-erd.md                                      → owed at close: exit 0
AC11 two named parity tests absent at draft; hermetic -run bar in AC11                                             → owed at close: exit 0
AC12 cd apps/core && go vet ./...                                                                        → owed at close: exit 0
AC13 grep -Fq 'TKT-404d owns transport' docs/tickets/TKT-404c-...md                                      → PASS (exit 0)
AC14 grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' docs/tickets/TKT-404c-...md                          → PASS (exit 0)
AC15 distinct TKT-404[a-g] IDs                                                                           → PASS (7)
AC16 test -f apps/core/internal/models/passkey_device_bundle.go                                         → owed at close: exit 0
AC17 grep 'type PasskeyDeviceBundle struct' and 'bun:"table:passkey_device_bundles"'                    → owed at close: exit 0
AC18 all six pinned model field tags present (for-loop grep -Fq)                                        → owed at close: exit 0
AC19 '(*PasskeyDeviceBundle)(nil)' in tenant.go and absent from public.go                              → owed at close: exit 0
AC20 test -f apps/core/migrations/000069_passkey_device_bundles.up.sql                                  → owed at close: exit 0
AC21 test -f apps/core/migrations/000069_passkey_device_bundles.down.sql                                → owed at close: exit 0
AC22 grep -Fq '"000069_passkey_device_bundles.up.sql"' <parity test>                                    → owed at close: exit 0
AC23 grep -Fq 'passkey_device_bundles' docs/architecture/schema-erd.md                                  → owed at close: exit 0
AC24 test -f <bundle model> && ! grep -q 'tenant_id' <bundle model>                                                                → owed at close: exit 0
AC25 test -f <000069 up.sql> && ! grep -iE 'prf[_-]?(output|result|salt).*bytea' <000069 up.sql>                                   → owed at close: exit 0
AC26 grep -iqE 'unique.*credential_id|credential_id.*unique' <000069 up.sql>                           → owed at close: exit 0
AC27 grep -iqE 'wrapped_rootkek_nonce[[:space:]]+bytea' and 'rootkek_wrap_salt[[:space:]]+bytea'        → owed at close: exit 0
AC28 test -f <000069 up.sql> && ! grep -q 'wrapped_crk' <000069 up.sql>                                                            → owed at close: exit 0
AC29 test -f <bundle model> && ! grep -iE 'plaintext|prf[_-]?(output|result|eval|param)' <bundle model>                           → owed at close: exit 0
AC30 cd apps/core && go test ./internal/models/... -count=1                                             → owed at close: exit 0
AC31 cd apps/core && go vet ./...                                                                        → owed at close: exit 0
AC32 neither up SQL contains tenant_id or REFERENCES public. (two test -f guards + grep -qE)             → owed at close: exit 0
AC33 credential model contains no PRF-output/result byte column (test -f guard + grep -iE)               → owed at close: exit 0
R4  cd apps/core && go test ./internal/provision/ -run '^TestTenantModelsParityWithTenantTemplate$' -count=1 → owed at close: exit 0; currently RED for pre-existing foreign drift (see Risks), not a new AC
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
| apps/core/migrations/000068_passkey_credential_prf_capability.up.sql | 2026-11-25 | TBD (rendered from Bun model; same commit) |
| apps/core/migrations/000068_passkey_credential_prf_capability.down.sql | 2026-11-25 | TBD (generated rollback) |
| apps/core/internal/provision/tenant_tables_test.go | 2026-11-25 | TBD (one parity-chain basename) |
| docs/architecture/schema-erd.md | 2026-11-25 | TBD (same commit) |
| apps/core/internal/models/passkey_device_bundle.go | 2026-11-26 | TBD (expected; per-device bundle model, same commit as its SQL) |
| apps/core/internal/models/tenant.go | 2026-11-26 | TBD (second registration line for `(*PasskeyDeviceBundle)(nil)`) |
| apps/core/migrations/000069_passkey_device_bundles.up.sql | 2026-11-26 | TBD (rendered from Bun model; same commit) |
| apps/core/migrations/000069_passkey_device_bundles.down.sql | 2026-11-26 | TBD (generated rollback) |
| apps/core/internal/provision/tenant_tables_test.go | 2026-11-26 | TBD (second parity-chain basename) |
| docs/architecture/schema-erd.md | 2026-11-26 | TBD (registry table and columns, same commit) |

## Risks / open questions

- A closed enum was rejected because a named `unknown` value can be mistaken for credential standing; if a later ADR introduces one, this child's Decision log must be superseded by a dated row, not rewritten.
- At the fix-pass HEAD `ls apps/core/migrations/ | tail` shows `000065_booking_confirmed_outbox`, `000066_live_session_trigger_job` and `000067_sessions_booking_unique` already landed, so both pairs were renumbered to 000068 (capability) and 000069 (bundle), mirrored in the parent's 404c boundary bullet. If another lane lands 000068 or 000069 first, re-number both pairs again in the same commit and record another dated reason.
- No venue is needed by these bars; if a lane tries to prove the SQL against the scratch venue and it is unreachable, that is a STOP line, not a reason to hand-write SQL or switch ports.
- The capability field must remain advisory: TKT-404e/404f must not read `false` or `NULL` as rejection, demotion or a downgrade signal.
- **Scope-change re-flight:** 404c was pre-flight ACCEPTed at an earlier HEAD, but this ruling expands Goal, Requirements, Scope, Interface boundaries, Implementation details, Plan and ACs after that HEAD. The draft pre-flight review loop (TKT-258) MUST be re-run at the new HEAD before promotion or dispatch — two read-only lanes, every AC pass bar executed, fix then re-review until dual ACCEPT, max 10 passes. No AC is ticked and `Status` stays `draft` in this authoring change.
- **404f's PRF branch:** TKT-404a (done) pins the PRF arm fail-closed-disabled; 404f still needs a cited WebAuthn `hmac-secret` evaluation construction (ADR-026 R5b) or an explicit fail-closed amendment before its branch can be dispatched. This registry records only `wrap_kid` — never PRF parameters or PRF output.
- **R4 parity gate is currently RED for foreign committed drift (recorded, bar not dropped):** `cd apps/core && go test ./internal/provision/ -run '^TestTenantModelsParityWithTenantTemplate$' -count=1` exits 1 at this HEAD with pre-existing findings for `live_session_trigger_job`, `market_wrapped_api_key`, `price_changes.*` and `providers.session_price_minor`, whose models/migrations are owned and landed by other lanes. 404c's two new models are absent at draft too, so no authoring pass can green this gate. The bar stays owed at close in `## Verification`, is not converted into an AC, and is not weakened: leaving it RED at close is a blocker for the owning lanes, not a reason to hide the drift.
