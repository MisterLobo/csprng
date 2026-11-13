<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: ADR-008a — Connect adoption for the tenant→provider money leg (lettered sibling of ADR-008)

- **Type:** docs
- **Priority:** P1
- **Tags:** backend, security, docs
- **Status:** open
- **Responsible agent:** supervisor
- **Agents (lifecycle):** supervisor (author/cutter); architect (implementer); security (reviewer); backend-lead (reviewer); supervisor (closer)
- **Created:** 2026-11-13
- **Linked sessions:** `docs/sessions/2026-11-13.md`

## Goal

A lettered sibling `docs/adr/ADR-008a-connect-adoption-tenant-marketplace.md` that pins the 2026-11-13 user rulings on Stripe Connect for the tenant→provider money leg: tenant-owned Standard Connect only, the platform never a conduit, custody only through tenant-supplied `whsec_*` behind whp-keyed webhooks, tenant-side ledger canonical, ADR-029 untouched (its D-1 question resolves here), SaaS lane unaffected. ADR-008 (`accepted`) is cited, never edited.

## Background / context

- User rulings 2026-11-13 (conversation): "the Connect is for the providers right" → **Connect is tenant↔provider**; each tenant operates its own Stripe account as a Standard Connect platform; providers are connected accounts of the tenant; the B2 first-admin switches it on inside the tenant journey (Stripe-hosted onboarding today; custom UI later by ticket). "no just audit via webhooks and no names or identity exposed" — VerdictOnly webhook custody, never names/identity/amounts. "confirm a+b" — option (a) tenant-owned Standard only (no Express from the platform, no platform-managed destination charges); option (b) the Connect adoption is pinned in a lettered file, **never in-place on accepted ADR-008**.
- Custodys: SaaS leg unaffected — Subscriptions on the platform's own ordinary Stripe account (ADR-041 D12 rows, ADR-012a); marketplace legs belong to the tenant.
- Settlement-model doc §12 item 1 (`Transfer vs Payout`) is resolved by these rulings; nothing further is open in that question.
- `payment_event.go` (`apps/core/internal/models/payment_event.go`) carries the tenant-side ledger; it is cited, never touched.
- Note: an in-flight dispatch was briefed to amend ADR-008 in-place — it was corrected 2026-11-13 to cut this sibling instead (this ticket is the instrument).

## Scope

- In scope:
  - Cut this ticket; README index mirror on promotion; doc-integrity green.
  - Author `docs/adr/ADR-008a-connect-adoption-tenant-marketplace.md` — house ADR shape; Status `proposed`; reviewers `security` + `backend-lead`; acceptance is the user's alone; tags `backend, security`; no `architecture` tag.
  - Pin, as D-blocks: tenant-owned Standard Connect adoption; platform never a conduit (no custody, no KYC, no Transfer lane for marketplace funds, SaaS separate); webhook custody pinned (VerdictOnly, ADR-041 D11 / ADR-039 D16); tenant-side ledger canonical (`tenant.payment_events`); D-1 row closing ADR-029's open clause inside this amendment; SaaS lane unaffected; scope fence.
  - Alternatives rejected named: Express/sponsor-model; platform-as-merchant destination charges; direct charges + app fees; no Connect; full webhook bodies platform-side.
  - Closing sentinel: ADR-008 text untouched; no status flip of any accepted artifact.
  - Session-log append.
- Out of scope / non-goals:
  - Editing ADR-008, ADR-029, ADR-030, ADR-039, ADR-041 or any other ADR; all cited, none edited.
  - Any build, migration, or code; no keys, no Connect endpoints, no onboarding UI.
  - The webhook receiver build — unchanged from already-accepted contracts.
  - Acceptance — user's alone.

## Implementation details

- Fresh decision numbers `D1…`; every ruling cited verbatim; gates green; review loop over Status `proposed`; reviewers full re-read; floor B−; both halves ACCEPT required before Supervisor promotes.

## Plan

1. Verify zero code depends on this ADR's conclusions today; list cites.
2. `architect` authors the lettered amendment; commits on this ticket; Status stays `proposed`.
3. `security` + `backend-lead` full re-reads; both ACCEPT ≥B−.
4. Supervisor promotes to `reviewed`; user acceptance alone flips `accepted`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-13 | Pin the Connect adoption as a lettered sibling `ADR-008a` of accepted ADR-008 rather than an in-place amendment | User ruling 2026-11-13: "preserve ADR-008 amendment must be ADR-008a". An accepted artifact receives lettered amendments (ADR-012a/024a/038a precedent); in-place edit of an accepted decision falsifies its review record | In-place amendment of ADR-008 (rejected: 2026-11-13 user correction); new top-level ADR (rejected: the lettered sibling rides ADR-008's blast radius; precedent corpus form) |

## Acceptance criteria

- [ ] AC1: ADR-008a exists; Status is `proposed`; the connect custody shape is pinned verbatim per the user rulings; nothing invents an unruled arrangement
- [ ] AC2: ADR-029 untouched; D-1 resolves inside this sibling; ADR-008 text byte-identical except as inherited
- [ ] AC3: security + backend-lead both ACCEPT at ≥B− recorded in the sibling
- [ ] AC4: integrity gates exit 0 at every commit; nothing outside the sibling + session log touched
- [ ] AC5: acceptance is the user's alone; Status flips to `accepted` only on user instruction

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```
grep -n -E "^- \*\*Status" docs/adr/ADR-008a-connect-adoption-tenant-marketplace.md  → - **Status:** proposed
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-13 | supervisor | Cut — TKT-361 created | PASS |
| 2026-11-13 | architect | Draft — commit `e86a9aca` | PASS — gates green; Status stayed `proposed`; ADR-008a landed 143 insertions; ADR-008 cited untouched |
| 2026-11-13 | security | Round-1 — REQUEST-CHANGES, grade C+ — commit `efc72ffc` | FAIL vs floor B− — EXPRESS (D2/Consequence 5 forbid the accepted ADR-041 D11.8 single-use restricted-scope ensure grant) + STALE (ADR-029 was `accepted` at fdfe26afa, not `draft`; three sites); MECHANIC ×3; fold owed: `81e4c7b6` |
| 2026-11-13 | architect | Round-2 fold — both findings closed | PASS vs floor B− (amendment) — D2 narrowed to standing credentials + D11.8 single-use ensure grant carved out by name verbatim; stale-status fixes at C5/D5/Consequence-8; mechanics fixed; both halves re-owe; Status proposed |
| 2026-11-13 | security | Round-2 — ACCEPT, grade A− — commit `83fa9d9c` | PASS vs floor B− — both findings CLOSED; EXPRESS (ADR-041 D11.8 carve-out `:185`) + STALE (ADR-029 `accepted` at `fdfe26afa`) closes PASS; five alternatives intact; Status stayed `proposed` |
| 2026-11-13 | backend-lead | Round-1 — ACCEPT, grade A− — commit `09b2a39e3` | PASS vs floor B− — full re-read at `83fa9d9c`; three non-blocking MECHANIC notes (C3 `:42`, D4 `:74`, C4/References `:46`/`:120`) recorded for next-touch; Status stayed `proposed` before promotion |
| 2026-11-13 | user | Acceptance | PASS — user instruction "ADR-008a accept" (2026-11-13); Status flips to `accepted`; both halves ACCEPT at A−; AC1/AC2/AC5 satisfiable |
| 2026-11-13 | security | Round-1 verdict | <pending> |
| 2026-11-13 | backend-lead | Round-1 verdict | <pending> |
| 2026-11-13 | devops-qa | Doc-integrity gate (FINAL) | <pending> |
| 2026-11-13 | supervisor | Close verdict | <pending> |

## Risks / open questions

- Lettering precedent holds (ADR-012a) — no conflict expected; both ADRs' acceptance stays the user's.
- ADR-029's D-1 three-branch question closes here, leaving settlement-model's §12 item 1 satisfied with no doc edit (cited).
- The first-admin journey capture point for `whsec_*` stays at the ADR-041 journey; end of flow unaffected.
- Provider-onboarding custom UI remains a later ticket; nothing ships from this file.
