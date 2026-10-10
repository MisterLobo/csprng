# Ticket: Party-row enrollment writer (both parties, same transaction)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, database, security
- **Status:** draft
- **Parent:** [TKT-208](TKT-208-consumer-provider-pii-rows.md) (consumer + provider PII entity rows)
- **Responsible agent:** backend-dev
- **Created:** 2026-10-03
- **Linked sessions:** `docs/sessions/2026-10-03.md`
- **Refs:** TKT-208a (AC-5 four-arm pin proposal; arm D owned by this lane), TKT-208b (linkage columns this writer fills), TKT-125 (counterparty disclosure leg — out of scope here)

## Goal

A consumer enrollment and a provider enrollment each materialize their party row in the same transaction as the identity triple inside `ensureTenantIdentityTx`, and the AC-5 arm D source gate is pinned against the landed file set so the unlinkability property is regression-tested rather than asserted.

## Background / context

The missing writer is the gap this parent closes: the ceremony writes only the triple plus the anchor (`internal/authz/enrollment_bun.go:60-64`, `internal/authz/tenant_identity_bun.go:775,778,781` — the three tenant-store inserts `insertTenantUserSQL` / `insertTenantIdentSQL` / `insertTenantMembershipSQL` inside `ensureTenantIdentityTx` (`:725-798`), see the 2026-10-11 correction row below), `TestBunTenantIdentitySQLShapes` enumerates exactly three tenant-store inserts, and `ADR-026:309` records the absent writer as fact. The linkage shape the writer fills is ruled in TKT-208a's decision log (rows dated 2026-10-03: `user_id UUID NULL UNIQUE`, logical-only, Q3 party-row `display_name` home). The field-list ruling landed 2026-10-03 (parent `:106`): consumer `display_name` + email transitional + Terms record; provider `display_name` + title/bio/avatar shapes. The ruled PII COLUMNS land in TKT-208b's shared commit (parent RULING 1, 2026-10-11 — 208b owns the columns, models, and SQL delta); the PII-field WRITERS are THIS lane's. The org-managed provider path is `AcceptTenantInvitation` (`apps/core/internal/authz/tenant_identity_bun.go:454-509`), which calls `ensureTenantIdentityTx` at `:491` inside the same `RunInTx` as the invite lookup/validation/consumption — NOT `AcceptInvitation` (`bun_repo.go:737`), which is the B1/ops shared-regime door only (`bun_repo.go:724-736`: routing a tenant invite through it would create the cross-tenant correlatable row ADR-025 removes).

## Scope

- In scope:
  - Same-transaction party-row materialization in `ensureTenantIdentityTx` (`apps/core/internal/authz/tenant_identity_bun.go:725-798`) for the C-side consumer path and both provider paths (solo self-serve + org-managed accept via `AcceptTenantInvitation`, `:454-509` → `ensureTenantIdentityTx` at `:491` inside the same `RunInTx` as the invite consumption).
  - Writing the ruled PII fields (parent `:106` field list) on the party row — the columns land in TKT-208b's shared commit; the WRITERS are this lane's (parent RULING 1).
  - AC-5 arm D pin against the landed file set (the S4-pattern source gate over the exact files this lane lands).
- Out of scope / non-goals:
  - KYC / payout writers — deferred past signup per the parent's scope.
  - Seals: no encryption sealing in this lane (C1 fail-closed — the L1 root is unpinned).
  - Counterparty disclosure leg — that is TKT-125's lane; this writer stores by necessity, disclosure stays out.
  - Schema columns themselves (TKT-208b) and docs reconciliation (TKT-208d).

## Prerequisites

Live infra is required for the end-to-end enrollment proof: a **scratch** Postgres venue only, never the dev DB. Owner lane database-modeling provisions; backend-dev consumes. STOP LINE: if the scratch venue is unreachable, record the missing path and **stop** — never improvise access, never target the dev DB.

## Plan

1. Extend `ensureTenantIdentityTx` to insert the party row (consumer or provider path) in the same transaction as the triple, setting the ruled linkage + ruled display-name home + the ruled PII fields (columns land in TKT-208b's shared commit, parent RULING 1).
2. Extend `TestBunTenantIdentitySQLShapes`-style coverage to enumerate the new write set (four inserts where a party row is owed, three where none is — e.g. org-owned provider rows with no single owning identity).
3. Cover the org-managed accept arm through `AcceptTenantInvitation` (`tenant_identity_bun.go:454-509` → `ensureTenantIdentityTx` at `:491`) with the AC5 proof — the invite-token audience creates the party row inside the identity transaction, rollback removing all of them.
4. Land the AC-5 arm D gate against the exact landed file set, with its mutation check shown failing-then-reverted.
5. Land this writer TOGETHER with TKT-208b's migration in ONE shared atomic commit (parent RULING 1b, 2026-10-11) — the columns this writer fills and the writer itself land atomically, so no interval exists in which the dropped `tenant.users.display_name` value has no home.
6. Append the handoff line to the parent map (next ticket TKT-208d, entry state, pointer to close evidence) in the same commit as the last checked box.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-03 | Opened as writer-only child filling exactly the ruled columns, with arm D pinned to the landed file set | One ticket = one lane, one close bar: the writer is landable and gateable now because its column set (linkage + ruled display-name home) is fully determined, while every unruled PII column stays out; arm D must be owned here because only this lane knows the file set it gates | Folding arm D into TKT-208b (rejected: b lands models + SQL, a different file set — the gate must name the files it actually scans); waiting for the field list (rejected: the writer's ruled scope needs no field ruling) |
| 2026-10-11 | **Parent RULING 1 applied: the "PII fields TBD" line is resolved — the ruled PII COLUMNS land in TKT-208b's shared commit (208b owns columns + models + SQL delta); the PII-field WRITERS are THIS lane's. Parent RULING 2 applied: the org-managed provider path STAYS in this ticket with a NAMED AC (AC5) — the entry point is `AcceptTenantInvitation` (`apps/core/internal/authz/tenant_identity_bun.go:454-509`) → `ensureTenantIdentityTx` at `:491` inside the same `RunInTx` as the invite lookup/validation/consumption, NOT `AcceptInvitation` (`bun_repo.go:737`, the B1/ops shared-regime door per `bun_repo.go:724-736`). Parent RULING 1b applied: this writer lands in ONE shared atomic commit with 208b's migration — stated in Plan step 5 and Risks.** | The "PII fields TBD" wording predates the 2026-10-11 ownership ruling; under it the column set is fully determined (208b's shared commit) and the write side is this lane's, so the writer's scope no longer has an undetermined term. The family review's premise that the org-managed path was out of lane was WRONG on the code: `bun_repo.go:724-736` states `AcceptInvitation` is the shared-regime B1/ops branch only and that routing a tenant invite through it would create the cross-tenant correlatable row ADR-025 removes; the tenant path goes through `TenantIdentityStore`, and `enrollment.go:67-71` confirms the `org_provider` audience is invite-token-only via `AcceptTenantInvitation`. So AC2's pass bar already covers the shared ceremony core; the only gap was that no AC NAMES the token-accept entry point — the untested-branch hazard `tenant_identity_bun.go:658-668` documents. AC5's pass-bar shape is AC2's exercised through the token-accept entry point: the invite-token audience creates the party row inside the identity transaction, with rollback removing party row, triple, and consumed invite together. RULING 1b's shared commit closes the inter-landing window (208b's `DROP` of `tenant.users.display_name` vs this writer's replacing insert) by construction — the dropped column's only writer is the literal `"pending"` and no reader selects it, so the loss would be invisible to every existing test (`TestBunTenantIdentitySQLShapes` enumerates three inserts and would pass either way) | Cutting the org-managed path out of this ticket (rejected: the review's code reading was wrong — the path is in-lane and only lacked a named AC); reading AC2 as covering the token-accept branch (rejected: a self-serve proof leaves `AcceptTenantInvitation`'s branch dead while the hermetic fake stays green, the exact failure `:658-668` documents); naming `AcceptInvitation` as the org-managed path (rejected: its own doc bars tenant invites through it); landing 208c first then 208b (rejected: the writer would insert into columns that do not exist yet); documenting the inter-landing window (rejected: a documented silent data-loss window on a PII field is the defect class this family exists to close) |
| 2026-10-11 | **CORRECTION (promotion-HOLD finding): `ensureTenantIdentityTx` was mis-cited at `:665-738` in AC1's pass bar and Scope, and Background's triple-insert citations `:715,718,721` were stale in the same way.** Verified against the live tree 2026-10-11: the function declaration is at `apps/core/internal/authz/tenant_identity_bun.go:725` and runs to `:798` (closing brace at `:798`); the cited `:665-738` window instead covers `validateTenantCeremonyShape` (decl at `:673`). The three tenant-store inserts inside the real span are `insertTenantUserSQL` at `:775`, `insertTenantIdentSQL` at `:778`, and `insertTenantMembershipSQL` at `:781`. AC1's pass bar, Scope, and Background are amended to `:725-798` / `:775,778,781`. | The citation drifted when `validateTenantRole` and the ceremony-core comment block were inserted above the function; an AC pass bar pointing at the wrong function is a false pass bar — an agent could satisfy the `rg` against `validateTenantCeremonyShape`'s window and report green with nothing inserted inside the transaction. Re-citing the real span keeps AC1's DB-free file check falsifiable. The `:454-509`, `:491`, and `:658-668` citations are unaffected — verified current in the same read. | Citing the function name only, with no line numbers (rejected: the pass bar's `rg` must land INSIDE the transaction span to prove same-transaction insertion — a name-only citation cannot fail). Deferring the re-cite to implementation time (rejected: defers a known-bad citation to a future lane instead of correcting a verified one). |

## Acceptance criteria

- [ ] Party-row insert lives inside `ensureTenantIdentityTx` — pass bar: `rg -n "consumers|providers" apps/core/internal/authz/tenant_identity_bun.go` prints the insert lines within the `:725-798` transaction span (DB-free file check)
- [ ] Enrollment writes the party row in the same transaction as the triple — pass bar: scratch-venue enrollment proof pasted showing triple + party row committed atomically, rollback on forced failure removes all four (STOP LINE: no scratch venue — record and stop)
- [ ] No party row where none is owed — pass bar: org-owned provider path (no single owning identity) completes with the triple only and no phantom row, scratch-venue output pasted (STOP LINE: same as above)
- [ ] AC-5 arm D gate lands against the landed file set — pass bar: gate test name cited, its named-source list matches the files this lane lands, and the S4-pattern mutation check is shown failing-then-reverted
- [ ] Org-managed provider accept materializes the party row in the identity transaction — pass bar: scratch-venue proof showing `AcceptTenantInvitation` (`apps/core/internal/authz/tenant_identity_bun.go:454-509`) calling `ensureTenantIdentityTx` at `:491` inside the same `RunInTx` as the invite lookup/validation/consumption, with the invite-token audience (`org_provider`, invite-token-only per `enrollment.go:67-71`) creating the party row alongside the triple, and forced-failure rollback removing the party row, the triple, and the consumed invite row together (STOP LINE: no scratch venue — record and stop)

## Verification

## Risks / open questions

- Shared atomic commit with TKT-208b (parent RULING 1b, 2026-10-11): this writer and 208b's migration land in ONE commit — the columns this writer fills and the writer itself land together, so no interval exists in which the dropped `tenant.users.display_name` value has no home. Start order still constrains (the writer fills columns 208b creates), but CLOSE is joint: neither ticket closes alone.
- TKT-189 / TKT-181 gate seals: writer stores plaintext linkage + ruled name only, nothing sealed — owner: security DRI.
- Counterparty disclosure stays TKT-125's leg: if this writer is read as authorizing reads, per-(person,tenant) isolation breaks — owner: backend-lead to police the boundary.
- Blind-index adjacent finding is security-owned; this writer must not compute a platform blind index on the party row.
- Org-managed accept branch hazard: a self-serve-only proof leaves the `AcceptTenantInvitation` token-accept branch untested — the "dead branch while the hermetic fake stays green" failure `tenant_identity_bun.go:658-668` documents. AC5 is the named arm that closes it; do not read AC2's shared-ceremony coverage as covering the token-accept entry point.
