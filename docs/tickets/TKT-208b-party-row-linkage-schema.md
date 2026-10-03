# Ticket: Party-row linkage schema (minimal scope, no PII columns)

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

`tenant_{tid}.consumers` and `tenant_{tid}.providers` each gain exactly one ruled linkage column (`user_id UUID NULL UNIQUE`, logical-only, no SQL FK) referencing the tenant-local identity, and `tenant.users.display_name` is dropped in the same commit as the ceremony-writer change, with the parity gate green and no sealed PII column added.

## Background / context

The full evidence chain lives in the parent's Background; the ruling this lane builds on lives in TKT-208a's decision log (rows dated 2026-10-03: Q1 lawful linkage, `user_id UUID NULL UNIQUE` shape, logical-only machine-enforced, Q3 party-row `display_name` home with `DROP`, AC-5 four-arm pin proposal, party-model L3/email guard + nullability gate pins proposed). This ticket records no new ruling — it executes the ruled minimal scope only. The user's field-list ruling is still open, so no PII column is named or added here.

## Scope

- In scope:
  - `consumers.user_id` + `providers.user_id` (`UUID NULL UNIQUE`, logical-only, no `REFERENCES` clause) as Bun models registered in `TenantModels()`, plus `migrate diff` SQL in the same commit, per `docs/architecture/migration-policy.md` §1.
  - `DROP tenant.users.display_name` (same commit as the ceremony-writer change removing it from `insertTenantUserSQL`), per the Q3 ruling — no data move.
  - Party-model L3/email guard + nullability gate pins proposed in TKT-208a (forbid L3-tagged, `email`/`email_lookup` columns; client-sealed columns `nullzero` with no fabricated default).
  - Parity-chain entry: model≡SQL parity green plus the `tenantEntityReferences` inventory entry for the new logical references.
- Out of scope / non-goals:
  - Any sealed PII column — the field list is unruled and C1 keeps columns nullable until the L1 root exists.
  - Any L3 column on either party row (forbidden as a class).
  - Any `email` / `email_lookup` column on either party row.
  - Phase-0 plaintext PII (a plaintext-then-migrate shape is forbidden).
  - The enrollment writer (TKT-208c) and docs reconciliation (TKT-208d).

## Prerequisites

Live infra is required for the `migrate diff` + parity ACs: a **scratch** Postgres venue only, never the dev DB (`migrations/` is runner-managed and destructive from 000021 on). Owner lane database-modeling provisions; `000027` runner-state must be confirmed before cutting; TKT-141 owner concurrence + explicit S5 ordering required before any migration is cut. STOP LINE: if the scratch venue is unreachable, or concurrence / ordering is unconfirmed, record the missing path and **stop** — never improvise access, never target the dev DB.

## Plan

1. Confirm TKT-141 owner concurrence and S5 ordering in writing; confirm `000027` runner state on the scratch venue.
2. Add `UserID` linkage fields to the `Consumer` / `Provider` Bun models; remove `display_name` from the tenant identity model.
3. Run `migrate diff` on the scratch venue; land `.up.sql` / `.down.sql` with model + SQL in the same commit, including the `DROP`.
4. Add the L3/email guard + nullability gate pins; extend the `tenantEntityReferences` inventory; run the parity gate.
5. Append the handoff line to the parent map (next ticket TKT-208c, entry state, pointer to close evidence) in the same commit as the last checked box.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-03 | Opened as linkage-only schema child with zero PII columns while the field list stays open | AC standard rule 1 forbids ACs against an undetermined column set, and the parent's child-map row pins build children as gated on the field ruling; cutting the ruled linkage now keeps one lane and one falsifiable close bar instead of stalling lawful work behind an unrelated product ruling | Waiting for the field list before cutting anything (rejected: the linkage shape, DROP, and guards are fully ruled and independently landable); adding placeholder PII columns now (rejected: an agent-invented column set becomes an unowned de-facto spec) |

## Acceptance criteria

- [ ] Bun models declare the linkage and the parity gate passes — pass bar: `rg -n "UserID" apps/core/internal/models/tenant.go` prints the `uuid` `nullzero` field lines for both party models, and the model≡SQL parity test passes on the scratch venue (STOP LINE: no scratch venue, no run — record and stop)
- [ ] Migration SQL carries the linkage with no FK and the `DROP` — pass bar: `rg -n "REFERENCES|display_name" apps/core/migrations/<new-migration>.up.sql` shows the `DROP` line and zero `REFERENCES` lines (DB-free file check)
- [ ] L3/email guard + nullability gate pins exist and fail on mutation — pass bar: the guard test name is cited and a trial mutation (L3-tagged or `email` column, fabricated `'[]'` default) is shown failing, then reverted
- [ ] Model + SQL + writer-adjacent change land in one atomic commit with the parity gate green on the scratch venue — pass bar: `git show --stat HEAD` lists model, migration, and ceremony-writer files together (STOP LINE: TKT-141 concurrence or S5 ordering unconfirmed — do not cut the migration)

## Verification

## Risks / open questions

- TKT-141 concurrence + S5 ordering: two tickets touching tenant DDL concurrently is a real race — owner: TKT-141 DRI, handoff before any migration is cut.
- `000027` runner-state confirm owed: adding a migration onto an unapplied chain compounds it — owner: database-modeling on the scratch venue.
- TKT-189 / TKT-181 gate seals (C1 fail-closed): this lane adds no sealed column, but the nullability gate must hold until the L1 root resolves — owner: security DRI.
- Blind-index adjacent finding (tenant `invitations.email_lookup` shape): surfaced in TKT-208a, owned by security as follow-up — this lane must not duplicate the tag shape.
