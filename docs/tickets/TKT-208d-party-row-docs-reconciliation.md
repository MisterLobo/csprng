# Ticket: Party-row docs reconciliation (no schema, no writer)

- **Type:** docs
- **Priority:** P7
- **Tags:** docs, architecture, security
- **Status:** open
- **Parent:** [TKT-208](TKT-208-consumer-provider-pii-rows.md) (consumer + provider PII entity rows)
- **Responsible agent:** database-doc
- **Created:** 2026-10-03
- **Linked sessions:** `docs/sessions/2026-10-03.md`
- **Refs:** TKT-208a (Q1 lawful linkage, Q3 party-row display-name home, TKT-127:230-231 supersession with security reason), TKT-127 (owner of the superseded rows), TKT-141 (owner of the superseded display-name clause), TKT-130 (author of the signup-fields contradiction)

## Goal

Every canonical doc that names a party-PII home, a party linkage, or the notification resolution path agrees with the ruled outcome — party rows hold their party's PII linked tenant-locally, `tenant.users.display_name` is gone, and no path routes through the anchor — with each supersession recorded append-only and concurred by its owning lane.

## Background / context

The contradictions this lane closes are evidenced in the parent's Background and ruled in TKT-208a's decision log (rows dated 2026-10-03): the `signup-fields.md:70` dual-home claim both halves-false, the `TKT-127:230-231` pre-isolation anchor path superseded with its security reason, the Q3 `DROP` superseding the display-name clause of `TKT-141:98`, and RLS unchanged. This ticket writes no ruling and no code — it reconciles prose to rulings already made.

## Scope

- In scope:
  - Reconcile `docs/architecture/signup-fields.md:70` to the ruled homes (party rows hold the name; anchor dual-write removed).
  - Reconcile `docs/architecture/b2-tenant-analytics.md:70-76` metrics premises to a written table (metrics are structurally zero while unwritten).
  - Reconcile `docs/architecture/table-schemas.md`, `docs/architecture/rbac-rls.md:201`, `docs/architecture/schema-erd.md` to the linkage column + the `DROP`.
  - Record the `TKT-127:230-231` supersession row (append-only, in TKT-127's decision log, owning lane concurs) replacing the anchor hop with the tenant-local chain.
- Out of scope / non-goals:
  - Any schema, model, migration, or writer change — owned by TKT-208b / TKT-208c.
  - Any encryption-layer ruling — owned by security via TKT-208a Q2.
  - Any field-list ruling — the user's call; unruled columns are not documented as decided.
  - Rewriting any other ticket's rows — append-only everywhere; guest edits per the doc-agent rule.

## Prerequisites

None. No live infra: this lane reads docs and tickets and produces prose corrections only.

## Plan

1. Draft each doc correction against its ruling row (parent decision log + TKT-208a rows dated 2026-10-03); no correction may state what no ruling states.
2. Secure concurrence from each owning lane (TKT-127 owner for the supersession row, TKT-141 owner for the display-name clause, signup-fields / analytics / schema-doc owners for their files).
3. Land corrections + the append-only supersession row; each correction cites its ruling row.
4. Append the parent-map close line (end of build-child sequence, pointer to reconciliation evidence) in the same commit as the last checked box.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-03 | Opened as prose-only reconciliation child that starts after the build lanes land | Docs must describe what exists: reconciling before TKT-208b/c land would document an unbuilt shape and repeat the signup-fields failure mode; one lane keeps the guest-edit surface narrow with owning-lane concurrence per file | Reconciling in parallel with the build (rejected: prose would outrun the schema it describes); splitting per-doc children (rejected: one close bar — all listed docs agree — split would trade one checklist for five ticket overheads) |
| 2026-10-11 | **PROMOTED draft → open.** The 2026-10-11 promotion re-review returned PROMOTE: commit `9d92a94c` discharged the HOLD finding — the phantom path `docs/design/onboarding/signup-fields.md` is replaced in AC1's pass bar and Scope by the real, tracked file `docs/architecture/signup-fields.md`, whose `:70` carries the dual-home claim (`tenant_{tid}.consumers.display_name NOT NULL` + `public.users.display_name`) the ruling supersedes; the re-review's path-on-disk check confirmed `docs/architecture/signup-fields.md` exists and that `docs/design/onboarding/` holds wireframes only. Sibling verifications discharged in the same pass: 208b's parity gate `TestTenantModelsParityWithTenantTemplate` at `apps/core/internal/provision/tenant_tables_test.go:193` confirmed present with its invocation pinned, and 208c's `ensureTenantIdentityTx` live-tree span verification (`:725-798`, inserts at `:775`, `:778`, `:781`). Gates green at promotion: `node scripts/gate-decision-log-table.mjs` exit 0 (VERDICT: PASS, only HISTORICAL-DISCLOSED findings) and `node scripts/gate-doc-integrity.mjs --quiet` exit 0 (REGRESSION=0). The ticket-index cell for TKT-208d in `docs/tickets/README.md` will MISMATCH between this flip and the Supervisor's post-commit mirror — expected and reported, not edited by this lane. `Agents (lifecycle):` untouched: 208d predates the 2026-10-04 gate window (gate-classified baseline, never backfilled; the doc gate confirmed no regression). | A pass bar whose `rg` targets a nonexistent path fails closed for the wrong reason — path not found, not dual-home removed — so the reconciliation state could never be read from the check; the re-review's on-disk verification established the real path before authorizing promotion, and the substance of the reconciliation (same `:70` row, same ruled homes, same owning-lane concurrence) is unchanged by the correction. Promotion records the verdict, the path evidence, the sibling verifications, and the gate exit codes in the ticket's own append-only log. | Rewriting the 2026-10-11 correction row to fold the verdict into it (rejected: decision logs are append-only). Citing both the real and the phantom path (rejected: one is a phantom — citing it invites a future lane to "fix" a file that does not exist). Deferring the flip until the owning-lane concurrences land (rejected: concurrence is a Plan-step gate for implementation, not a promotion bar — the re-review's PROMOTE has no outstanding findings). |
| 2026-10-11 | **CORRECTION (promotion-HOLD finding): `docs/design/onboarding/signup-fields.md` — the path AC1's pass bar and Scope cite — DOES NOT EXIST.** `docs/design/onboarding/` holds only wireframes; verified against the live tree 2026-10-11. The file is `docs/architecture/signup-fields.md` (tracked, on disk); its `:70` carries the dual-home claim the ruling supersedes — `tenant_{tid}.consumers.display_name NOT NULL` + `public.users.display_name`. AC1's pass bar and Scope are amended to the real path. | A pass bar whose `rg` targets a nonexistent path cannot pass — it fails closed for the wrong reason (path not found, not dual-home removed), so an agent would read the failure as a missing file hunt instead of the reconciliation state. The correction keeps the reconciliation substance unchanged: the same `:70` row, the same ruled homes, the same owning-lane concurrence — only the path was wrong. | Keeping the `docs/design/onboarding/` path (rejected: the directory contains wireframes only; the citation would stay dead). Citing both paths (rejected: one is a phantom; citing it invites a future lane to "fix" a file that does not exist). |

## Acceptance criteria

- [ ] `signup-fields.md:70` states the ruled homes — pass bar: `rg -n "display_name" docs/architecture/signup-fields.md` shows party-row homes only, zero anchor dual-write lines
- [ ] `b2-tenant-analytics.md:70-76` no longer premises metrics on an unwritten table without saying so — pass bar: `rg -n "consumers_total|consumers_new" docs/architecture/b2-tenant-analytics.md` shows the corrected premises with the writer cited
- [ ] `table-schemas.md`, `rbac-rls.md:201`, `schema-erd.md` name the linkage and the `DROP` — pass bar: `rg -n "user_id" docs/architecture/table-schemas.md docs/architecture/schema-erd.md` prints the linkage lines and `rg -n "display_name" docs/architecture/rbac-rls.md` shows no surviving tenant-identity home claim
- [ ] TKT-127 carries the append-only supersession row for `:230-231` — pass bar: `rg -n "208" docs/tickets/TKT-127-pii-at-rest-restructure.md` prints the dated superseding row with owning-lane concurrence, and no pre-existing TKT-127 row is reworded or reordered

## Verification

## Risks / open questions

- Owning-lane concurrence (TKT-127, TKT-141, signup-fields/analytics/schema-doc owners): a guest edit without concurrence repeats the contradiction — owner: each owning lane, handoff per file.
- TKT-141 S4 close-pending vs this lane's display-name prose: prose must track the landed schema, not anticipate S5 — owner: TKT-141 DRI.
- Field list still open: no reconciled doc may present an unruled column as decided — owner: product DRI for the list.
- Evidence-status caveat from TKT-208a (untracked signup-fields/TKT-131 sources): corrections cite tracked rulings, never untracked prose as foundation.
