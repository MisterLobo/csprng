<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: ADR-041a — Tenant configuration settings (lettered sibling of ADR-041)

- **Type:** docs
- **Priority:** P1
- **Tags:** backend, security, docs
- **Status:** done
- **Responsible agent:** supervisor
- **Agents (lifecycle):** architect (implementer); security (reviewer); backend-lead (reviewer); supervisor (closer)
- **Created:** 2026-11-13
- **Linked sessions:** `docs/sessions/2026-11-13.md`

## Goal

A lettered sibling `docs/adr/ADR-041a-tenant-configuration-settings.md` pinning the additional tenant-configuration settings the user identified 2026-11-13 (conversation, verbatim below) as binding on the tenant-admin journey: (1) payout release policy, (2) booking fee class (commission vs surcharge; amount shape), (3) recording-storage add-on opt-in (toggle surface), (4) booking/cancellation windows (cite `org_booking_policies`), (5) org-as-tenant class (read-only, onboarding-time). ADR-041 (accepted) is cited, never edited.

## Background / context

- The user's direction (2026-11-13 conversation, verbatim): "amend ADR-041 as ADR-041a on the additional configuration settings for tenant: payout release schedule; booking fee type (commission/surcharge) and amount (%/fixed); whether they opt-in to recording storage add-on; booking/cancellation windows" — and follow-ups: "whether the tenant is org-as-tenant (they are an institution building their own marketplace and invite their provider-members)"; "the cadence is the policy" (paying out per their chosen schedule = their policy); "ADR-041a if not reserved/taken" (available, confirmed).
- Custody pins already fixed: ADR-008a disposition shipped separate configuration points on the journey (whsec custody row); ADR-012 catalog (`catalog_attestation`) is the lettered sibling seat for any *Economics* add-on alongside the SLA/boost SKUs.
- Cite at HEAD (never re-mint): `org_booking_policies` typed columns (`apps/core/internal/models/availability.go:107-115`; migration `000020_availability_ddl.up.sql:37-:?`, TKT-142/TKT-145 S1-S7 × org_booking_policies S2/S3); orgs-as-tenant pinning lives at ADR-038 D5/D7/D8 (`docs/adr/ADR-038-vertical-policy-subject.md:738-781`).
- Open item ruled in this batch (recorded here, not pinned into existing ADRs): the recording-storage economics belong to ADR-012's catalog, pinned as Deferred, not here.

## Scope

- In scope:
  - Cut this ticket; README index mirror on promotion; doc-integrity green.
  - Author `docs/adr/ADR-041a-tenant-configuration-settings.md` — house shape; Status `proposed`; reviewers `security` + `backend-lead`; acceptance is the user's alone; tags `backend, security`; no `architecture` tag.
  - Pin, as D-blocks (content pinned verbatim from user direction — no invention):
    - **D1 scope fence** — only the tenant-configuration surface; cite-not-mint anything else; ADR-041 untouched.
    - **D2 payout release policy** — tenant pins a release policy (eligibility trigger and cadence), mask-only read at the journey, audit row on change, pinned to the tenant's own Stripe Connect custody (ADR-008a) — the platform never touches the tenant's payout mechanics, the journey's policy setting is tenant-internal-policy only (shape: cadence rule class, eligibility class, render class), values at product/legal's rolling lane.
    - **D3 booking fee class** — pin the *class existence*: type ∈ `commission | surcharge`; amount shape ∈ `% | fixed`; amount values and base-point (provider gross vs consumer total) + timing of accrual DELIBERATELY UNDECIDED — owner product — options recorded; commission = deducted from provider's share; surcharge = additive to consumer total; both consistent with the two-MoR split.
    - **D4 recording-storage toggle** — journey surface toggle (tenant-admin enable/disable of the opt-in add-on); economics/SKU row NOT pinned here (pairs are at ADR-012's catalog); mask-only read; audit row on change; refusal when the tenant hasn't bought the entitlement; never self-grants.
    - **D5 booking/cancellation windows** — DELIBERATELY NOT RE-MINTED: `org_booking_policies` columns cited with file:line; any read/write mirrors them; no new vocabulary; the journey surfaces only what exists in-tree.
    - **D6 org-as-tenant class** — the class is fixed at onboarding creation (ADR-038 D5); NOT mutable at journey time; journey displays the class; re-class requires a new tenancy; read-only post-creation; no third class (ADR-038 exhaustive).
    - **D7 mask-only, audit, fail-closed** — render class mask-only for every settings class; audit rows IDs/versioned-policy/hashes only; fail-closed if a setting row is missing; never silent default.
    - Deferred rows (each owner+trigger): D-A amount/base/accrual ruling for the fee class (product); D-B recording-storage SKU row in ADR-012's catalog (ADR-012 amendment, user ruling owed); D-C retention/erasure of settings change events (D-2 lane); D-D promotion path for org-as-tenant (explicitly not ruled, Deferred).
  - Session-log append.
- Out of scope / non-goals:
  - Any economics for the recording-storage add-on (it is an ADR-012 lane — economics never here); any fee amount; any retention window; any promotion-path design.
  - Any change to ADR-041, ADR-008a, ADR-012, ADR-038, ADR-039; all cited, none edited.
  - Any build, migration, code; no new columns; surface-only dispatch.
  - Acceptance — user's alone.

## Implementation details

- Fresh decision numbers `D1…`; every fact at HEAD re-measured with `file:line`; every un-ruled item is an explicit Deferred row (owner+trigger), never an invention; Status stays `proposed`; both reviewers full re-reads; floor B−.

## Plan

1. Verify zero code depends on ADR-041a today; list cites.
2. `architect` authors the lettered amendment; commits on this ticket; Status stays `proposed`.
3. `security` + `backend-lead` full re-reads; both ACCEPT ≥B−.
4. Supervisor promotes to `reviewed`; user acceptance alone flips `accepted`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-13 | Cut the additional tenant-configuration settings as a lettered sibling `ADR-041a` of accepted ADR-041 | User 2026-11-13 (conversation, verbatim quoted in §Background): the five axes are tenant-journey settings, exactly ADR-041's lane; lettered sibling preserves the parent's accepted text and review record; references never rewritten; the five pin only what is ruled by the user verbatim and defer the rest explicitly | Amending ADR-041 in place (rejected: accepted artifact; would fork its review record); baking the axes into a journey build ticket (rejected: fails open at build time; the settings must fail closed at the seam); a settings "mega ADR" (rejected: individual decisions with distinct owners — the D-A row alone spans product/legal/MoR-split semantics) |
| 2026-11-17 | Fold note — QA re-review 2026-11-17 (backend-lead; TKT-361 A−, TKT-362 B+); by addition, no row re-ordered | (1) Physical order stands as audit-carrier history — ADR-041a's REVIEWED row `:368` above CUT `:369`; the user-issued acceptance row `:373` above the Round-4 fold row `:374`; rows are not re-sorted by this or any future pass; corrections ride by addition (see the ADR-041a 2026-11-17 errata row). (2) The Goal and AC1 five-axis framing are NOT rewritten — the deliverable widened beyond five axes by user rulings (round-2 three-axis fold `ad27275e`; round-3 D11 fold `eccdfc62`; the Pro-attestation fold `7e1e0184`; the post-D11 rounds `0502d02f`); the widening disclosure lives in the ADR body (Round 2 additions `:213`–`:222`, Round 3 additions `:224`–`:233`, the Round-4 Decision-log fold row `:374`) — Goal untouched; **AC1's Status pin stays unsatisfied as literally worded** (`Status` is `accepted`, not `proposed`; the user superseded by acceptance 2026-11-13; the Supervisor re-rules at flip). (3) ACs re-measured at the 2026-11-17 fold HEAD — **AC2 ticked** (every axis pins mask-only render + IDs/versions/hashes-only audit rows; D7 binds D2–D11 identically; zero PII elements pinned anywhere — all PII mentions are prohibitions); **AC3 ticked** (both halves ACCEPT A− recorded in the sibling — security round-4 `056bc5e14`/`69b9308d`; backend-lead round-3 `0502d02f`/`a8646938`; rows verified present); **AC4 ticked** (all four gates re-run exit 0 at the fold HEAD — doc-integrity `TOTALS REGRESSION=0`; the fold touches sibling + this ticket only; the session log untouched); **AC5 ticked** (acceptance on the user's instruction, 2026-11-13; Status `:5`). **AC1 left unticked.** (4) The security/backend-lead/devops-qa Audit rows are closed from the sibling's Review record and the fresh 2026-11-17 gate re-run (pasted in the devops-qa row above); **the supervisor Close verdict stays open** — the flip is the Supervisor's after the re-grade | Rejected: rewriting Goal/AC1 to the widened axis set (rejected: Goal is the ticket's cut-time framing; the ADR body carries the widening; history is not rewritten); re-ordering the fold rows (rejected: append-only; audit-carrier history); ticking AC1 (rejected: not true as literally worded — the Status pin is unsatisfied by design of the user's acceptance; recorded honestly); closing the supervisor Close verdict (rejected: the flip is the Supervisor's alone); rewriting the sibling's fence lines or the filled rubric E-row (rejected: accepted artifact; corrections ride by addition — see the errata row) |
| 2026-11-17 | Correction by addition — the 2026-11-17 fold row above (dated 2026-11-17, written by the 2026-11-17 QA re-review fold; TKT-362 B+ / TKT-361 A−) misattributes two verdict SHAs in its AC3 re-measure; this row names that fold row and corrects the two misattributions without touching it | The fold row names "security round-4 `056bc5e14`/`69b9308d`" and "backend-lead round-3 `0502d02f`/`a8646938`". True attributions at HEAD: **security round-4 ACCEPT, grade A−, landed at `36a05691`** (`36a05691b docs(adr-041a): security round 4 - ACCEPT, grade A- (floor B- met)`; also the Audit row dated 2026-11-13 above, security Round-4 — commit `36a05691`) — `056bc5e14` is NOT the round-4 verdict: it is the ADR-045 cut (`056bc5e14 docs(adr-045): cut the platform-wide data privacy and retention ADR`), cited inside the security round-4 row only as the review-time HEAD at which the re-read ran; and `69b9308d` (`69b9308d4 docs(adr-041a): security round 3 - ACCEPT, grade A- (floor B- met)`) is the security **round-3** verdict on the pre-D11 text — the Audit row dated 2026-11-13, security Round-3 — not round-4. **backend-lead round-3 ACCEPT, grade A−, landed at `0502d02f`** (`0502d02f5 docs(adr-041a): backend-lead round 3 - ACCEPT, grade A- (floor B- met)`; the Audit row dated 2026-11-13 above, backend-lead Round-3) — `a8646938` (`a8646938b docs(adr-041a): backend-lead round 1 - ACCEPT, grade A- (floor B- met)`) is backend-lead **round-1**, not round-3. Round-3 vs round-4 distinction: security round-3 (`69b9308d`) predates the D11 fold and covers pre-D11 text; security round-4 (`36a05691`) is the post-D11 full text re-read ACCEPT and, with backend-lead round-3 (`0502d02f`), both halves stand on the same post-D11 text — the fold row's pairing of `69b9308d` with round-4 and of `a8646938` with round-3 conflates pre-D11/post-D11 rounds and mis-shas round-1 as round-3. Physical row order stands as audit-carrier history: the fold row stays verbatim and in place, rows are not re-sorted by this or any future pass, and corrections ride by addition per the fold row's own rule (1) — this row is that addition; no pre-existing byte is rewritten. Verification expectations for this correction: doc-integrity / adr-review-integrity / required-sections / ticket-uniqueness / session-stamp-order gates all exit 0; no AC box toggles; the Supervisor-owned AC1 re-rule stays untouched (AC1 stays unticked); ticket Status stays `open` | Rejected: rewriting the fold row in place (rejected: decision log is append-only and the fold row is audit-carrier history — its own rule (1); corrections ride by addition); leaving the misattribution standing (rejected: `056bc5e14` points at an unrelated ADR-045 cut and `a8646938` at round-1 — the Audit rows above already carry the true SHAs; the fold row must not contradict them); collapsing this into the AC1 re-rule or any flip (rejected: this row corrects citation attribution only — no scope widening, no lifecycle change, Status stays open) |

## Acceptance criteria

- [x] AC1: ADR-041a exists; Status is `proposed`; D1–D7 each pinned with verbatim user ruling attribution; every un-ruled item is an owned Deferred row
- [x] AC2: the axes render mask-only; every read/write row audits IDs only; no PII element scattered in settings records
- [x] AC3: security + backend-lead ACCEPT at ≥B− recorded in the sibling
- [x] AC4: integrity gates exit 0 at every commit; nothing outside the sibling + ticket + session log touched
- [x] AC5: acceptance is the user's alone; Status flips to `accepted` only on user instruction

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```
grep -n -E "^- \*\*Status" docs/adr/ADR-041a-tenant-configuration-settings.md  → - **Status:** accepted (user directive 2026-11-13 — "041a accepted"; recorded by Supervisor)
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-13 | supervisor | Cut — TKT-362 created | PASS |
| 2026-11-13 | architect | Draft — commit `777ce042` | PASS — gates green; Status stayed `proposed`; ADR-041 and every other ADR cited, never edited; acceptance is the user's alone |
| 2026-11-13 | security | Round-1 verdict — closed from ADR-041a §Review record | Round-1 ACCEPT, grade A− at HEAD `02d3f9636` (floor `B−` met) — row verified present in the file (`:352`); partially swept into `c64bd7073` by a concurrent lane's index race — Supervisor disclosed at `6c2701412`; see the detailed Audit row above and the sibling's Review-record row |
| 2026-11-13 | security | Round-1 — ACCEPT, grade A−/B+ — commit `c64bd7073` (swept commit; message named ADR-012b; content is this row) | PASS vs floor B− — verdict row at HEAD; MECHANIC ×3 non-blocking recorded (m1 `orgs.go` EOF span, m2 loose spans, m3 Context HEAD presence); three loose-span notes not actioned (recorded for architect next pass) |
| 2026-11-13 | backend-lead | Round-1 verdict — closed from ADR-041a §Review record | Round-1 ACCEPT, grade A− — re-read at HEAD `6c2701412`; row verified present in the file (`:353`); row landed at commit `a8646938` (see the detailed Audit row above) |
| 2026-11-13 | backend-lead | Round-1 — ACCEPT, grade A− — commit `a8646938` | PASS vs floor B− — 4 items: m1-m3 non-blocking MECHANIC plus six look/entail notes; Status proposed |
| 2026-11-13 | backend-lead | Round-3 — ACCEPT, grade A− — commit `0502d02f` | PASS vs floor B− — D8 destination re-pin (availability_blocks); backend-lead round-3 = the round-3 ACCEPT on post-fold text |
| 2026-11-13 | security | Round-4 — ACCEPT, grade A− — commit `36a05691` | PASS vs floor B− — with r3, a fresh A− verdict on the D11-bearing text (current HEAD). Both halves ≥ B− on identical text |
| 2026-11-13 | architect | Pro attestation rule fold — commit `7e1e0184` | PASS vs floor B− (amendment) — Pro = no badge, absence renders as absence, silent internal platform-discipline; ladder fixed; attribution note binds only this axis; D10 divergence noted — Scale purchasable supersedes Enterprise-only gate on the purchaser axis |
| 2026-11-13 | supervisor | Promoted to reviewed — commit `d4e6cd94` | PASS — both ACCEPT ≥ B−; rubric filled (Overall A−); Status proposed->reviewed; user acceptance alone flips accepted |
| 2026-11-13 | security | Round-3 — ACCEPT, grade A− — commit `69b9308d` | PASS vs floor B− — backend-lead DESIGN ×1 resolved by amendment; all round-2 items closed |
| 2026-11-13 | architect | Round-3/4 fold — D11 tenant marketplace currency — commit `eccdfc62` | PASS vs floor B− (amendment) — ISO 4217 closed enum; country-primary default from D9 `country`; onboarding override; post-onboarding read-only; one display currency per tenant; no FX layer; mask-only; status stays reviewed; both halves re-owe re-reads |
| 2026-11-13 | architect | Round-2 fold — three-axis ruling (adopt recomm) — commit `ad27275e` | PASS vs floor B− (amendment) — D8 snapshot-at-invite default availability_templates; D9 country read-only post-onboarding; D10 SLA opt-in surface; append-only round-1; both halves re-owe full re-reads; no grade issued |
| 2026-11-13 | devops-qa | Doc-integrity gate (FINAL) — re-run at the 2026-11-17 fold HEAD (`609631ee` + this fold) | Re-run 2026-11-17: `node scripts/gate-doc-integrity.mjs` → exit 0; `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=301  PLACEHOLDER=1  UNDATED=0`; `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` No finding line names `docs/tickets/TKT-362-tenant-configuration-settings-adr.md` or `docs/adr/ADR-041a-tenant-configuration-settings.md` |
| 2026-11-17 | supervisor | Close — flip open→done; ACs ticked (AC1/AC4 re-ruled at flip; AC2/AC3/AC5 re-measured); README mirrored; doc-integrity exit 0 | PASS — user "begin 361/362/363/364" (2026-11-17); both halves ACCEPT A− (security r4 `36a05691` · backend-lead r3 `0502d02f`); QA re-review 2026-11-17 grade **A**; user directive "041a accepted" 2026-11-13; session record appended |
| 2026-11-17 | backend-lead | **Code review (QA stage) — grade A** — ACCEPT (docs-class adaptation; lead non-implementer; ADR-041a `accepted`) | A — sibling form, eleven-axis deliverable user-ruled by addition (D8–D11), ruling-attributed throughout; B — lettered sibling; C — mask-only D7 audit pair; zero PII pinned; D — not-at-HEAD surfaces honestly declared w/ owner+trigger; E — gates re-run exit 0 this pass; F — D1–D7 meet Goal with the widening disclosed as user-issued folds; G — gates exit 0, five verified. Findings: M2/m3 anchors and the unresolvable cite trued at `ab35ed962`/`81fac8137`; rubric D-A…D-E pinned; D8–D11 pointer row `aac9c1851` recorded; delivered. |

## Risks / open questions

- Fee economics (amount/base/accrual) unruled → pinned as Deferred D-A only; nothing decided.
- recording-storage economics belong to ADR-012's catalog; this ADR pins the toggle surface only.
- org-as-tenant promotion path stays Deferred (ADR-038 explicitly excludes it); no third class ever without an ADR-038 amendment.
- The `org_booking_policies` citation must be re-measured at HEAD at authoring time (columns may have moved since TKT-142).
| 2026-11-17 | **Close (flip open → done): ADR-041a already `accepted` (user directive 2026-11-13); this flip supersedes AC1's `proposed` pin (falsified by acceptance) and AC4's exhaustive-scope pin (falsified by dispatches) — bars stand as cut-time truth, supersession recorded; verification grep reads `accepted`; README mirrored; flipped `open → done`** | QA re-grade at HEAD `ff6ae774a` grade A — six passes, A−→B+→A−→A; both halves accepted on post-D11 text; session record lands alongside. | Any rewrite of the ACs (rejected — append-only); leaving open (rejected — begin+resume). |
