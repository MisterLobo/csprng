<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-347d — Universal derivation: docs, ADRs, comments, derivation residual sync (child of TKT-347)

> Child of [TKT-347](TKT-347-provider-journey-duplicate-tenant-user-rows.md) — the universal-derivation ruling recorded in its Decision log on 2026-11-10.

- **Type:** bugfix
- **Priority:** P3
- **Tags:** backend, docs
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending — doc-comment + ticket/ADR pointer edits); backend-testing (testing, pending); backend-qa (QA, pending — doc gate); backend-lead (closer, pending)
- **Created:** 2026-11-10
- **Linked sessions:** `docs/sessions/2026-11-10.md`

## Goal

Sync **every artifact that asserts the pre-ruling identity derivation** with the 2026-11-10 universal-derivation ruling. Concretely, the artifacts named here — each with its pinned `file:line` — are updated or annotated, and nothing else:

1. **`DeriveTenantUserID` doc comment** (`apps/core/internal/authz/tenant_identity.go:392-396`): the claim "so a tenant never accumulates a second account for one human" is FALSE by design until [TKT-347c](TKT-347c-backfill.md) re-keys legacy rows — and stays a comment-only change (no code motion). The replacement wording states the universal sha-derived id as the general derivation, v5 as the legacy/migration fallback for pre-existing rows, and the F4-class residual for BOTH derivations. Exact wording pinned at implementation; it MUST name the fallback and MUST NOT re-assert the one-human-one-account invariant as unconditional.
2. **ADR pointer addenda** (pointer addenda ONLY — no ADR status flips, no ADR re-openings, ADR lifecycle respected, ADR lane edits stay with the ADR lane): a short dated pointer under ADR-025 §6 (routing-only role UNCHANGED — the anchor drops off the sha branch, its routing-only status is untouched) and at the ADR-026:125 line noting the universal sha-derived tenant-local `sub` referent (the `user_id` scope rule now points at the sha derivation for new rows; v5 named as legacy). Addenda are additive dated blocks; the ADR body is not rewritten.
3. **TKT-335 record** — a Decision-log row ONLY (append-only; TKT-335 stays `done`): the TKT-335 post-mint replacement is superseded by the canonical resolver outcome recorded by [TKT-347b](TKT-347b-read-fallback.md) (reduced to legacy-belt, or removed with the recorded reason — whichever 347b's landing produced). The row names 347b, its landing commit, and the belt/removal outcome.
4. **TKT-141 F4 residual text** (`docs/tickets/TKT-141-tenant-isolated-identity.md:122` decision row and `:419`/`:464` §6 residual list): re-model the residual from "v5 derivation is a pure function of a frozen public namespace" to the universal-derivation shape — the residual class is IDENTICAL (sha256 over public inputs + the tag; equal class, no new exposure); one derivation to residual-model instead of two. A dated Decision-log row + §6 annotation; the historical F4 row text is NOT rewritten (append-only).
5. **TKT-125l/k citation sync** if they assert the anchor v5 derivation as the `user_id` provenance — `docs/tickets/TKT-125k-server-wrapped-key-store.md:71` and `docs/tickets/TKT-125l-client-ceremony-write-wiring.md:23,71,78` assert `DeriveTenantUserID`/v5 as the server-derived id. Append dated ROWS noting the ruling (the provenance now converges on the sha derivation; the citations record the pre-ruling state) — no rewrite of the frozen rows.
6. **README mirror rows** for any of the above ticket-file touches that land under this ticket (status cells only mirror, never edit rows of other lanes).
7. **History rows are NEVER rewritten** — append-only everywhere; verdicts and rows stay byte-intact.

No code, no behavior change, no migration — comments, docs, ADR addenda, ticket rows only. **Order: after [TKT-347a](TKT-347a-write-bind.md) and [TKT-347b](TKT-347b-read-fallback.md) land** (content depends on their landing decisions — belt vs removal, final binding wording, and whether `DeriveTenantUserID` survives anywhere in reachable code); may land before or after [TKT-347c](TKT-347c-backfill.md).

## Background / context

The ruling (parent Decision log, 2026-11-10, owner user) changed which derivation binds and which resolves identities, but the repo's prose still asserts the v5 world in a handful of exact places. Left stale, these become the next false-invariant trap (the `tenant_identity.go:392-396` comment is already false in `tenant_ggwp` today — recorded on the parent). The F4 residual re-model is included here because it is precisely a "derivation residual sync": the class is unchanged (anyone holding the anchor directory + slug, or the (tenant, email) pair, can recompute the id) — only the function name and the count of modeled derivations change. TKT-125k/125l are included conditionally: they assert v5 provenance inline; appending dated rows keeps them honest without violating append-only.

## Scope

- In scope:
  - The seven artifacts enumerated in `## Goal` (comment, 2 ADR addenda, TKT-335 row, TKT-141 residual rows, conditional 125k/125l rows, README mirrors).
  - Grep bars proving each named assertion now points at the updated wording (see `## Implementation details`).
  - `node scripts/gate-doc-integrity.mjs` green after the edits.
- Out of scope / non-goals:
  - ANY ADR status flip, ADR content rewrite, or ADR re-opening — pointer addenda only; the ADR lane owns ADR substance; this ticket never edits ADR semantics.
  - ANY code change beyond the one doc comment (no derivation, resolver, or migration edits) — those are 347a/347b/347c.
  - Rewriting/reordering/deleting ANY existing decision-log row, session section, or frozen text — append-only is absolute; corrections by addition only.
  - Re-modelling the residual as a CHANGE (new crypto, new keying) — the residual class is recorded, not re-engineered; any re-derivation work is a NEW ticket.
  - TKT-348 (AAD referent) — untouched; its docs land under its own ticket.

### Scope boundary (interfaces consumed)

| Interface / ticket | This ticket owns | Other ticket owns |
|---|---|---|
| ADR-025 §6 addendum | Dated pointer under the section, routing-only claim unchanged | ADR lane (any ADR substance edit) |
| ADR-026:125 addendum | Dated pointer next to the `user_id` scope bullet | ADR lane |
| TKT-335 record | Decision-row append only; ticket stays `done` | — |
| TKT-141 F4 text | Dated rows + §6 annotation, additive | security (owner of the residual) reviews wording at close |
| TKT-125k/125l | Conditional dated rows citing the ruling | Those tickets stay `done`/untouched otherwise |
| 347a/347b/347c landing facts | Read-only consumption (their Decision logs are the source of the belt/removal outcome and the binding wording) | The implementation lanes |

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. `rg -n 'so a tenant never accumulates a second account' apps/core/internal/authz/tenant_identity.go` → exit 0 (the false invariant at `:392-396`, false for the intake population as of ADR-040 and for the universal ruling).
2. `rg -n 'DeriveTenantUserID' docs/tickets/TKT-125k-server-wrapped-key-store.md docs/tickets/TKT-125l-client-ceremony-write-wiring.md` → hits asserting v5 as the server-derived id with no pointer to the ruling.
3. `rg -n 'F4' docs/tickets/TKT-141-tenant-isolated-identity.md` → residual text modeling only the v5 derivation.
4. `rg -n 'user_id.*scope|tenant-local .sub' docs/adr/ADR-026-recording-key-hierarchy.md` → `:125` with no sha note.
5. TKT-335's Decision log shows the post-mint replacement as the standing mitigation for provider-population resolution, superseded by 347b's resolver with no pointer.

**Expected:** each named artifact either cites the universal sha-derived derivation as the general rule (and v5 as legacy/fallback where it survives) or carries a dated pointer addendum to the ruling and to 347a/347b/347c.

**Actual:** every named artifact asserts the pre-ruling v5 world as current law; the false-invariant comment is live in the tree; the residual is modeled for one derivation instead of the one-remaining-equal-class.

**Reproduces on:** HEAD on 2026-11-10 (citations above, verified).

**The fix** — steps taken, with `file:line`: additive edits at the named artifacts only — reword the `tenant_identity.go:392-396` comment; append dated pointer addenda at ADR-025 §6 and ADR-026:125 (no status change, no body rewrite); append dated rows at TKT-335, TKT-141, and conditionally TKT-125k/125l; mirror README cells where this ticket's own file touches land; run the grep bars + doc-integrity gate. Docs/comments only — the residual defect this fixes is misinformation, not behavior. Any semantic code change encountered mid-sync is OUT of scope: stop and record it in the Decision log, do not fix it inline.

## Implementation details

- **Comment rewording (the only code-adjacent file):** `apps/core/internal/authz/tenant_identity.go:392-396` — replace the invariant claim with: universal `DeriveAutoReleaseUserID(tenant, email_lookup tag)` derivation for both C-side audiences as of the 2026-11-10 ruling; `DeriveTenantUserID` retained as legacy/migration fallback for pre-existing rows until TKT-347c re-keys them; `ident.user_id` UNIQUE still gives first-ceremony-wins (retry/resume convergence argument preserved); one-wayness + the F4-class residual (recomputable from public inputs) stated for BOTH derivations as ONE class. The exact string is pinned at implementation and recorded in the Decision log; the grep bar below is written against it.
- **ADR addenda shape:** a dated (2026-11-10) additive block, header `Addendum (TKT-347d, 2026-11-10) — …`, 2–4 sentences each: ADR-025 §6 — the routing-only role is unchanged; on the sha branch the anchor read leaves the auth path; `public.users` keeps its routing-table job; unlinkability trust assumptions stand. ADR-026:125 — the `user_id` scope rule's tenant-local `sub` is (for new rows) the sha256(tenant, tag)-derived id; v5 named as legacy fallback pending TKT-347c; no other change to the bullet.
- **TKT-335 row:** names 347b's outcome explicitly (belt or removal), 347b's landing commit SHA, and that TKT-335 stays `done` — this row is a pointer, not a verdict change.
- **TKT-141 F4 re-model:** append (a) a dated Decision-log row: the residual class is unchanged (pure function of public inputs — sha256(tenant, tag) now, v5 before), equal class, one derivation to model instead of two, no new exposure, no new trust assumption; owner security reviews at close; (b) a §6 list annotation pointing at the new row. The F4 row (`:122`) text itself and the `:419`/`:464` residual entries are NOT rewritten — the §6 annotation supersedes by pointer.
- **TKT-125k/125l conditionality:** append dated rows ONLY if those files still assert v5 as the server-derived `user_id` at implementation time (they do as of 2026-11-10 — `125k:71`, `125l:23,71,78`). Rows note: provenance converges on the sha derivation per the ruling + TKT-347a; the cited v5 text records the pre-ruling state; the client-read path named in `125l` is unchanged by this ticket.
- **README:** status cells mirror only; any index row this ticket touches is 347d's own row (P3, draft) — other rows untouched.
- **Verification bars (grep bars per changed assertion; each named file:line must carry the new wording or the addendum):**
  - `rg -n 'never accumulates a second account' apps/core/internal/authz/tenant_identity.go` → exit 1 AFTER the fix (or shows only the superseded-wording note if the implementer keeps a dated historical mention in the comment — pinned at pre-flight).
  - `rg -n 'Addendum \(TKT-347d' docs/adr/ADR-025-tenant-isolated-identity.md docs/adr/ADR-026-recording-key-hierarchy.md` → exit 0, one hit each.
  - `rg -n 'TKT-347b' docs/tickets/TKT-335-independent-login-derivation.md` → exit 0 (the new pointer row).
  - `rg -n 'TKT-347d|universal-derivation' docs/tickets/TKT-141-tenant-isolated-identity.md` → exit 0 (the dated re-model rows).
  - `rg -n 'TKT-347' docs/tickets/TKT-125k-server-wrapped-key-store.md docs/tickets/TKT-125l-client-ceremony-write-wiring.md` → exit 0 (the conditional provenance rows) — or the files no longer assert v5 (verify, then record "no hits needed; assertion already gone" in the Decision log).
  - **No ADR status flips:** `git diff -- docs/adr/ | grep -E '^[-+].*\*\*Status' ` → exit 1 (no status lines touched).
  - `node scripts/gate-doc-integrity.mjs` → exit 0, REGRESSION 0.
- **Order pinned:** after 347a/347b land (their Decision logs are this ticket's source for the belt/removal fact and the binding wording); independent of 347c (before or after).

## Prerequisites

- TKT-347a and TKT-347b landed (content dependency) — read both tickets' Decision logs before drafting addendum text; no prerequisite on 347c.
- ADR lifecycle: addenda only — if any ADR text change beyond an additive dated block is wanted, STOP, file it for the ADR lane, and record the handoff in the Decision log.

## Plan

1. **PM cut** (this slice): file this ticket, mirror parent map/index/session, gates green, one atomic commit `Refs: TKT-347`. No edits.
2. **Promotion pre-flight** once 347a/347b have landed; pin the exact comment wording, the addendum texts, and the grep-bar strings.
3. **Implement** the additive edits per `## Implementation details`; record exact before/after strings in the Decision log in the same change as the landing commit.
4. **Handoff** line appended to the parent subticket map in the same commit as close evidence.
5. QA gate (owner: testing + QA agents + team lead): scoped checks (the grep bars above; `go vet ./internal/authz/` after the comment edit), `node scripts/gate-doc-integrity.mjs` **(the load-bearing gate for this ticket)**, and **have the team lead perform the code review** — seven criteria, `A` floor; for a docs/comment-only ticket the review grades scope conformance, addendum accuracy, and append-only hygiene explicitly.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit`; flip `Status` and mirror the README index row in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-10 | Cut TKT-347d as the **docs/residual-sync** child of TKT-347: additive sync of every artifact asserting the pre-ruling derivation — the false `DeriveTenantUserID` doc comment, ADR-025 §6 / ADR-026:125 pointer addenda, TKT-335 superseded-replacement row, TKT-141 F4 residual re-model (equal class), conditional TKT-125k/125l provenance rows, README mirrors; append-only everywhere; ADR pointer addenda only | The ruling changed the derivation law but not the prose; left alone, the tree teaches the next lane a false invariant (the exact `tenant_identity.go:392-396` trap) and models the F4 residual one derivation short. Splitting this from the code lanes keeps each diff single-purpose: a/b/c change behavior and data; d changes only claims about them — different reviewers, different gates, no interleaved risk. Priority P3 (enabling work on a decided ruling; nothing broken by it until a/b land, which is why it trails them). Lettered child per the family convention. | Rewriting history rows to state the new law — rejected: append-only is absolute; frozen rows carry the pre-ruling text with dated superseding rows. Folding the comment fix into 347a — rejected for one-lane-one-diff (the comment is residual-sync, not the binding change; folding couples a docs verdict to an authz review). ADR status flips or ADR-040 edits — rejected: ADR lifecycle is user-gated and ADR-040 stays with the ADR lane per the parent's scope boundary. Re-engineering the residual instead of re-modeling it — rejected: any derivation change forks existing identities and needs its own ruling; equality-of-class is the honest sync. |

## Acceptance criteria

- [ ] AC1 — **False invariant gone (or superseded in place):** `rg -n 'never accumulates a second account' apps/core/internal/authz/tenant_identity.go` shows zero UNANNOTATED occurrences (exit 1, or only occurrences inside a dated superseded-wording note — shape pinned at pre-flight); the file builds (`cd apps/core && go vet ./internal/authz/` exit 0).
- [ ] AC2 — **ADR addenda present, statuses untouched:** `rg -n 'Addendum \(TKT-347d' docs/adr/ADR-025-tenant-isolated-identity.md docs/adr/ADR-026-recording-key-hierarchy.md` exits 0 with exactly one hit each; `git diff -- docs/adr/ | grep -E '^[-+].*\*\*Status'` exits 1.
- [ ] AC3 — **TKT-335 pointer row filed:** `rg -n 'TKT-347b' docs/tickets/TKT-335-independent-login-derivation.md` exits 0; TKT-335 `Status:` remains `done` (unchanged).
- [ ] AC4 — **TKT-141 F4 re-model filed (additive):** `rg -n 'TKT-347d|universal derivation' docs/tickets/TKT-141-tenant-isolated-identity.md` exits 0 with the dated Decision-log row named; the `:122` F4 row text is byte-identical to HEAD (`git diff -- docs/tickets/TKT-141-tenant-isolated-identity.md | grep -E '^[-].*F4' ` exits 1).
- [ ] AC5 — **TKT-125k/125l provenance synced or verified-absent:** `rg -n 'TKT-347' docs/tickets/TKT-125k-server-wrapped-key-store.md docs/tickets/TKT-125l-client-ceremony-write-wiring.md` exits 0; OR the files no longer assert v5 as provenance and the Decision log records the verification (pasted `rg -n 'DeriveTenantUserID'` output with zero hits).
- [ ] AC6 — **Append-only hygiene:** `git diff -- docs/tickets/ | grep -E '^[-]' | grep -vE '^---' | grep -vE '^-\|' ` exits 1 — no deleted/rewritten table rows or prose lines anywhere in the ticket corpus from this ticket's edits.
- [ ] AC7 — **Doc integrity:** `node scripts/gate-doc-integrity.mjs` exits 0 (REGRESSION 0) after this ticket's edits.
- [ ] AC8 — **FULL QA-stage code review filed:** `## Audit` carries a `-lead` row with `grade A` or `grade A+` (A floor) before `Status` flips.

## Verification

Cut-time gates (this slice, 2026-11-10) are recorded in `## Audit` and the session log. The implementation-time verification block is pinned at promotion pre-flight and pasted here by the implementer:

```
AC1  rg -n 'never accumulates a second account' apps/core/internal/authz/tenant_identity.go → 0 unannotated hits; go vet ./internal/authz/ → exit 0
AC2  rg -n 'Addendum \(TKT-347d' docs/adr/ADR-025-tenant-isolated-identity.md docs/adr/ADR-026-recording-key-hierarchy.md → 2 hits; git diff -- docs/adr/ | grep -E '^[-+].*\*\*Status' → exit 1
AC5  rg -n 'TKT-347' docs/tickets/TKT-125k-server-wrapped-key-store.md docs/tickets/TKT-125l-client-ceremony-write-wiring.md → ≥ 2 hits (or recorded zero-hit verification)
AC7  node scripts/gate-doc-integrity.mjs → REGRESSION 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-10 | project-manager | Ticket cut: `docs/tickets/TKT-347d-docs-residual-sync.md` | draft; citation inventory verified against HEAD at cut (tenant_identity.go:392-396, ADR-025 §6 (`#6-shared-anchor-doctrine`), ADR-026:125, TKT-335:354, TKT-141:122/419/464, TKT-125k:71, TKT-125l:23/71/78, independent_login_test.go:36/128); no edits made, no ACs ticked; execution requires 347a/347b landed |

## Risks / open questions

- **Addendum drift** — if 347a/347b land differently than pinned (e.g. the v5 fallback is removed rather than kept, or the binding wording differs), the addendum text drafted at cut is stale; mitigation: pre-flight AFTER landing, draft from their Decision logs, never from memory.
- **False-invariant comment reintroduced by a merge** — low likelihood; the grep bar in AC1 is written to catch exactly this class.
- **ADR addendum scope creep** — the pressure will be to "fix properly" while touching the ADR; the stop line is additive dated block only. Anything more goes to the ADR lane and is recorded as a handoff row.
- **Append-only violation risk in a bulk edit** — this ticket touches many frozen files; the AC6 diff bar is the machine check; the reviewer grades it by hand regardless.
- **Sequencing vs 347c** — if this lands before 347c, the comment says "legacy fallback for pre-existing rows until TKT-347c re-keys them" (still true); if after, the same wording remains true-or-historical; either order is correct — no gate.
- **F4 owner sign-off** — the security owner of the residual may want wording changes to the re-model row; the row is drafted for their review at close, not as final wording shipped unreviewed — recorded in the Decision log as a requested security sign-off before the close flip (security review is requested in the Decision log, not added to the lifecycle roster).

## Files touched (TKT-347d)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-347d-docs-residual-sync.md | New lettered child (this file) | — |
| docs/tickets/README.md | Index row appended (draft, P3) | — |
| docs/sessions/2026-11-10.md | Session section appended | — |
