# Ticket: Party-row linkage + ruled PII-column schema (one shared commit with TKT-208c)

- **Type:** feature
- **Priority:** P3
- **Tags:** database, backend, security
- **Status:** draft
- **Parent:** [TKT-208](TKT-208-consumer-provider-pii-rows.md) (consumer + provider PII entity rows)
- **Responsible agent:** database-modeling
- **Created:** 2026-10-03
- **Linked sessions:** `docs/sessions/2026-10-03.md`
- **Refs:** TKT-208a (linkage ruling, lawful + logical-only + shape), TKT-141 (Slice 1 display-name home, owner concurrence + S5 ordering), TKT-181 / TKT-189 (L1 root construction + scope — gate seals, not this lane)

## Goal

`tenant_{tid}.consumers` and `tenant_{tid}.providers` each gain exactly one ruled linkage column (`user_id UUID NULL UNIQUE`, logical-only, no SQL FK) referencing the tenant-local identity, plus the ruled PII columns per the field list (parent `:106`) as Bun models with `migrate diff` SQL, and `tenant.users.display_name` is dropped in the same commit as the ceremony-writer change, with the parity gate green. No column is sealed in this lane — sealing stays out until the L1 root resolves (TKT-181/TKT-189).

## Background / context

The full evidence chain lives in the parent's Background; the ruling this lane builds on lives in TKT-208a's decision log (rows dated 2026-10-03: Q1 lawful linkage, `user_id UUID NULL UNIQUE` shape, logical-only machine-enforced, Q3 party-row `display_name` home with `DROP`, AC-5 four-arm pin proposal, party-model L3/email guard + nullability gate pins proposed). This ticket records no new ruling — it executes the ruled scope only. The field-list ruling landed 2026-10-03 (parent `:106`); the field-list gate that kept this lane linkage-only has since LANDED, and the parent's 2026-10-11 ownership ruling (RULING 1, parent decision log) put the PII columns IN this lane alongside the linkage delta — the PII columns are additive deltas to the SAME two party tables and ride this lane's migration, while their WRITERS stay in TKT-208c.

## Scope

- In scope:
  - `consumers.user_id` + `providers.user_id` (`UUID NULL UNIQUE`, logical-only, no `REFERENCES` clause) as Bun models registered in `TenantModels()`, plus `migrate diff` SQL in the same commit, per `docs/architecture/migration-policy.md` §1.
  - The ruled PII columns for both party tables (field list per parent `:106`) as Bun models with `migrate diff` SQL in the same commit — the columns, models, and SQL delta are THIS lane's (parent RULING 1, 2026-10-11); the party-row `display_name` column stays the PII home per the Q3 ruling.
  - `DROP tenant.users.display_name` (same commit as the ceremony-writer change removing it from `insertTenantUserSQL`), per the Q3 ruling — no data move.
  - Party-model L3/email guard + nullability gate pins proposed in TKT-208a (forbid L3-tagged, `email`/`email_lookup` columns; client-sealed columns `nullzero` with no fabricated default).
  - Parity-chain entry: model≡SQL parity green plus the `tenantEntityReferences` inventory entry for the new logical references.
- Out of scope / non-goals:
  - PII-column WRITERS — the ruled columns land here, but writing them is TKT-208c's lane (parent RULING 1); no enrollment-writer change rides this ticket.
  - Sealing / encryption of any PII column — columns are unsealed placeholders per the security ruling; the L1 root (TKT-181/TKT-189) gates sealing, not this lane.
  - Any L3 column on either party row (forbidden as a class).
  - Any `email` / `email_lookup` column on either party row.
  - Phase-0 plaintext PII (a plaintext-then-migrate shape is forbidden).
  - The enrollment writer (TKT-208c) and docs reconciliation (TKT-208d).

## Prerequisites

Live infra is required for the `migrate diff` + parity ACs: a **scratch** Postgres venue only, never the dev DB (`migrations/` is runner-managed and destructive from 000021 on). Owner lane database-modeling provisions; `000027` runner-state must be confirmed before cutting; TKT-141 owner concurrence and S5 ordering are DISCHARGED — concurrence landed 2026-10-08 at `TKT-141:162` and S5 (TKT-218) is done at `TKT-218:6`, so this lane may cut the migration. STOP LINE: if the scratch venue is unreachable, record the missing path and **stop** — never improvise access, never target the dev DB.

## Plan

1. Confirm `000027` runner state on the scratch venue (TKT-141 concurrence and S5 ordering are already discharged — TKT-141:162, TKT-218:6).
2. Add `UserID` linkage fields and the ruled PII-column fields to the `Consumer` / `Provider` Bun models; remove `display_name` from the tenant identity model.
3. Run `migrate diff` on the scratch venue; land `.up.sql` / `.down.sql` with model + SQL in the same commit, including the `DROP` and the PII-column deltas.
4. Add the L3/email guard + nullability gate pins; extend the `tenantEntityReferences` inventory; run the parity gate.
5. Land the model + SQL + ceremony-writer change in ONE shared atomic commit with TKT-208c's party-row writer (parent RULING 1b, 2026-10-11) — 208b's `DROP` of `tenant.users.display_name` and 208c's party-row insert that replaces it must not be separated, so the inter-landing display-name window never opens.
6. Append the handoff line to the parent map (next ticket TKT-208c, entry state, pointer to close evidence) in the same commit as the last checked box; hand off to the proposed TKT-125p (provider-leg row ownership on the fetch path, recorded in TKT-125o's decision log and TKT-125q — PM cuts the ticket), which this lane's landed `providers.user_id` linkage unblocks.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-03 | Opened as linkage-only schema child with zero PII columns while the field list stays open | AC standard rule 1 forbids ACs against an undetermined column set, and the parent's child-map row pins build children as gated on the field ruling; cutting the ruled linkage now keeps one lane and one falsifiable close bar instead of stalling lawful work behind an unrelated product ruling | Waiting for the field list before cutting anything (rejected: the linkage shape, DROP, and guards are fully ruled and independently landable); adding placeholder PII columns now (rejected: an agent-invented column set becomes an unowned de-facto spec) |
| 2026-10-11 | **Scope EXPANDED per parent RULING 1: this lane now owns the ruled PII columns (columns + Bun models + `migrate diff` SQL delta) alongside the linkage delta; no TKT-208e is cut; the PII-column WRITERS stay in TKT-208c. The field-list gate this lane's 2026-10-03 linkage-only carve-out sat behind has LANDED (field list ruled 2026-10-03, parent `:106`), so the carve-out EXPIRED rather than being overridden.** STALE STOP LINE DISCHARGED: the "TKT-141 owner concurrence + explicit S5 ordering required before any migration is cut" line (Prerequisites, Risks, AC4) is replaced — concurrence landed 2026-10-08 at `TKT-141:162` (the TKT-141 owner verified every load-bearing claim of the Q3 ruling and ruled "TKT-208b may cut the DROP migration") and S5 = TKT-218 is `done` at `TKT-218:6`. SHARED ATOMIC COMMIT per parent RULING 1b: this lane's migration lands together with TKT-208c's writer in one commit — stated in Plan step 5, AC4, and Risks. TKT-125p HANDOFF recorded in Plan step 6 and Risks: this lane's landed `providers.user_id` linkage unblocks the proposed TKT-125p (recorded in TKT-125o's decision log and TKT-125q; PM cuts the ticket), which replaces TKT-125o's exactly-one heuristic and closes the name-any-row hole | Grounds carried from the parent's RULING 1 (2026-10-11): migration-policy §1 binds model + `migrate diff` SQL in one commit, and the linkage column and the PII columns are additive deltas to the SAME two party tables, so a second ticket would mean two migrations, two parity runs, and two `TenantModels()` registrations for one logical schema change; ADR-026:311's party-row doctrine puts the ruled material on the party rows this lane already models; and the field-list gate that justified the linkage-only carve-out has landed, so the reason for the narrow cut is satisfied rather than contradicted. Writers stay in 208c because a writer is a different lane, owner, and close bar. The stop-line discharge is not a ruling reversal but a dated fact: `TKT-141:162` is the owner's own concurrence record and `TKT-218:6` is the done status, so the stop condition those lines name no longer holds. RULING 1b's shared commit closes the inter-landing window (this lane's DROP vs 208c's replacing insert) by construction — a documented window would be the defect class this family exists to close. The TKT-125p handoff is recorded so it is not lost at close, because 208b's landing is exactly what unblocks it | Keeping the linkage-only scope (rejected: the gate it was cut behind has landed and the parent ruled ownership — a second ticket would split one schema change across two migrations); cutting TKT-208e (rejected by the parent: same table set, same nullability discipline, same guard pins re-derived for one additive delta); leaving the stop line standing (rejected: it names a concurrence and an S5 state that are both discharged by dated records — a stop line that no longer stops misdirects the lane); documenting the inter-landing display-name window instead of sharing the commit (rejected by the parent: documentation converts a silent data-loss defect into a disclosure, not a fix) |

## Acceptance criteria

- [ ] Bun models declare the linkage and the parity gate passes — pass bar: `rg -n "UserID" apps/core/internal/models/tenant.go` prints the `uuid` `nullzero` field lines for both party models, and the model≡SQL parity test passes on the scratch venue (STOP LINE: no scratch venue, no run — record and stop) — sub-note 2026-10-11 (RULING 1): the same models now also declare the ruled PII columns, so this AC's parity run covers linkage + PII columns together
- [ ] Migration SQL carries the linkage with no FK and the `DROP` — pass bar: `rg -n "REFERENCES|display_name" apps/core/migrations/<new-migration>.up.sql` shows the `DROP` line and zero `REFERENCES` lines (DB-free file check) — sub-note 2026-10-11 (RULING 1): the same migration also carries the ruled PII-column `ADD COLUMN` deltas for both party tables
- [ ] L3/email guard + nullability gate pins exist and fail on mutation — pass bar: the guard test name is cited and a trial mutation (L3-tagged or `email` column, fabricated `'[]'` default) is shown failing, then reverted
- [ ] Model + SQL + ceremony-writer change + TKT-208c's party-row writer land in one atomic commit with the parity gate green on the scratch venue — pass bar: `git show --stat HEAD` lists model, migration, ceremony-writer, and TKT-208c writer files together (parent RULING 1b, 2026-10-11; the TKT-141 concurrence / S5-ordering stop line is discharged — TKT-141:162, TKT-218:6)

## Verification

## Risks / open questions

- TKT-141 concurrence + S5 ordering: DISCHARGED 2026-10-08 — concurrence landed at `TKT-141:162` (the TKT-141 owner verified every load-bearing claim of the Q3 `display_name` supersession and ruled "TKT-208b may cut the DROP migration") and S5 (TKT-218) is `done` at `TKT-218:6`. The former "two tickets touching tenant DDL concurrently is a real race" hazard is closed; the residual is only the shared-atomic-commit coordination with TKT-208c below.
- Shared atomic commit with TKT-208c (parent RULING 1b, 2026-10-11): this lane's `DROP tenant.users.display_name` and TKT-208c's party-row insert that replaces it ride ONE commit — landed separately, every enrollment between the two commits silently loses the display name with no test failing (the dropped column's only writer stores the literal `"pending"` and no reader selects it). The window is closed by construction, not documented.
- TKT-125p handoff: this lane's landed `providers.user_id` linkage unblocks the proposed TKT-125p (provider-leg row ownership on the fetch path, recorded in TKT-125o's decision log and TKT-125q — PM cuts the ticket), which replaces TKT-125o's exactly-one heuristic and closes the name-any-row hole. Recorded so the handoff is not lost at close.
- `000027` runner-state confirm owed: adding a migration onto an unapplied chain compounds it — owner: database-modeling on the scratch venue.
- TKT-189 / TKT-181 gate seals (C1 fail-closed): this lane adds no sealed column, but the nullability gate must hold until the L1 root resolves — owner: security DRI.
- Blind-index adjacent finding (tenant `invitations.email_lookup` shape): surfaced in TKT-208a, owned by security as follow-up — this lane must not duplicate the tag shape.
