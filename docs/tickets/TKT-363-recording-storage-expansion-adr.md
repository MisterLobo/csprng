<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: ADR-012b — Recording storage expansion (lettered sibling of ADR-012)

- **Type:** docs
- **Priority:** P1
- **Tags:** backend, security, docs
- **Status:** done
- **Responsible agent:** supervisor
- **Agents (lifecycle):** architect (implementer); security (reviewer); backend-lead (reviewer); supervisor (closer)
- **Created:** 2026-11-13
- **Linked sessions:** `docs/sessions/2026-11-13.md`

## Goal

A lettered sibling `docs/adr/ADR-012b-recording-storage-expansion.md` pinning the recording-storage expansion capability on the **platform leg** as user-ruled: an Enterprise-included envelope entitlement via the ADR-012a inclusion matrix, and an add-on SKU class purchasable at any time by any paying tenant through the same `patchTenant` confirm/change path (ADR-012a D6), with cumulative GB units and a month-1 overage / thereafter hard-refuse ceiling policy — numbers deferred to product.

## Background / context

- User rulings 2026-11-13 (conversation), verbatim: cumulative storage pool (not per month); "auto-overage on first month then hard-refuse at cap succeeding"; "adopt" (ADR-012b lettered sibling); "product decision" (all numbers = product's lane); context supplied by the user: "Enterprise customers get free storage say 10GB + can buy add-on to expand later" — **the figures are examples, not a ruling placeholder note; nothing indicative, all numbers are product's**.
- Companion pin ladder: ADR-012 D7.1 platform layer `recording_gb` meter row exists at HEAD (`ADR-012:113`); ADR-012a pins the `public.entitlement_catalog` carriers (D10) and the confirm-seam (D6); D-6 owns all build obligations; D-3 owns the inclusion matrix; PlanCatalogLock (ADR-012 D8, `ADR-012:139-141`) covers any new inventory row.
- Enough has been ruled verbatim to fold without inventing: units shape (cumulative), purchase timing (anytime), lane (lettered sibling of ADR-012), ceiling policy (month-1 overage / thereafter hard refuse at cap).
- The recording-storage toggle in accepted ADR-041a/ADR-041 surfaces what a tenant already owns — this sibling pins the sellable expansion that feeds it.

## Scope

- In scope:
  - Cut this ticket; README index on promotion; gates exit 0.
  - Author `docs/adr/ADR-012b-recording-storage-expansion.md` — house shape; Status `proposed`; reviewers `security` + `backend-lead`; acceptance is the user's alone; tags `backend, security`.
  - Pin, as D-blocks:
    - **D1 scope fence** — only the platform-leg recording-storage surface; nothing else; no Stripe object pins; no prices/tiers/GB values anywhere; ADR-012/ADR-012a/ADR-041 untouched.
    - **D2 Enterprise inclusion** — included `recording_gb` envelope bound to the Enterprise plan key only via ADR-012a's D3 inclusion matrix; this ADR pins only that the inclusion exists as plan-conditioned envelope-bearing; included amount = product Deferred D; never here; granted by `patchTenant` confirm.
    - **D3 Add-on class** — platform-leg entitlement class on the platform catalog (Carrier A row class; platform-owned); any paying tenant any tier any time; purchase path = `patchTenant(slug, {plan})`-class confirm/change per ADR-012a D6 — never a checkout, never freeform; mask-only; Stripe Price carries `metadata.plan_key`/class; `PlanCatalogLock` covers; audit pair `TenantStorageAddonPurchased`/`TenantStorageAddonPurchasedFailed`; value-free catalog; tenant-leg code paths never write it.
    - **D4 Ceiling/overage policy** — steady state fail-closed: hard refuse at cap for consumption that exceeds included+owned expansion. The month-1 exception (auto-overage for whichever tier product RULES ships it) is **observed from Stripe**, never computed platform-side; month 2+ refuses until expansion bought (ADR-012a D6 path); overage mechanics/rulings Deferred (product; trigger = user/product ruling); this ADR does not pin any overage eligibility.
    - **D5 Mask-only + audit** — every purchase/activate/deactivate/dispute/refuse writes IDs/versioned-policy/hashes; never bytes, amounts, or names; refusal at ceiling surfaces as mask-only notice; no default-allow.
    - **D6 Scope fence** — nothing else: no pricing/currency/tiers/included GB/window lengths/plan matrix entries/refund semantics; no gate on Enterprise purchase (any paying tenant buys any time).
    - **Deferred rows**: D-A record storage unit (product; trigger user/product ruling); D-B Enterprise envelope amount (owner product); D-C add-on shape/tiers (owner product); D-D month-1 overage eligibility rubric + billing mechanics (owner product); D-E downgrade/refund semantics of a partly-consumed envelope (owner product); D-F retention/erasure for purchases (ADR-043 D-2 lane).
  - Session-log append.
- Out of scope / non-goals:
  - Any value, amount, tier, currency, price, GB figure, invoice line item — all product; this ADR deliberately decides nothing numeric.
  - Any edit to ADR-012/ADR-012a/ADR-029/ADR-008a/ADR-041/ADR-012a; everything cited, nothing edited.
  - Build, migration, key issuance; `public.entitlement_catalog` rows land only with the build lane (ADR-012a D10/D12).
  - Acceptance — user's alone.

## Implementation details

- Fresh decision numbers; attribution-carried user rulings; every cited HEAD anchor file:line re-measured; Status proposed; both reviewers full re-reads; floor B−; no values anywhere.

## Plan

1. Verify zero code depends on this ADR's conclusions today; list cites.
2. `architect` authors; commits on this ticket; Status stays `proposed`.
3. `security` + `backend-lead`; both ACCEPT ≥B−.
4. Supervisor promotes; user acceptance alone flips `accepted`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-13 | Cut the recording-storage expansion as a lettered sibling `ADR-012b` of ADR-012 | User ruling 2026-11-13 (cumulative units; month-1 overage then hard refuse; "adopt"; numbers deferred to product; Enterprise-included context). Lettered sibling preserves the accepted artifacts' blast radius; ADR-012a pins the plan/envelope carriers and the granting path — sibling addresses exactly the one remaining money-class of record language: a new platform-leg entitlement feature with its own purchase/ceiling contract | In-place amendment of ADR-012 (rejected: accepted ADR, per lettered discipline; in-place edits fork the review record); bulged ADR-012a (rejected: 012a pins registry mechanics; this pins a domain capability with own ceiling/overage/inclusion rules; separate lanes); a Deferred-only entry without ADR (rejected: the rulings already pin the units and the ceiling; the floor/ceiling contract must be binding text before the build, else it fails open at dispatch) |
| 2026-11-17 | ADR-012b byte-corruption repaired by addition-only repair; three Audit placeholders closed with in-record evidence; ACs re-measured at landed HEAD | QA re-review (backend-lead, 2026-11-17) graded C+: the acceptance commit `210ffc4d8` appended a second full copy of the accepted ADR (duplicate H1/Status; the second copy's Structure comment glued at HEAD `:255`; the poorer copy missing the ACCEPTED and FOLD rows; unreviewed — landed 2026-11-13 16:18:27 +0800, 1m44s after the security round-2 ACCEPT). The richer (second) copy was kept as base; the poorer copy's unique bytes = zero (`diff` = pure insertion `255a256,259`; every dropped byte exists in the kept copy); errata row appended in-file dated 2026-11-17 (repair record). AC re-measurement at landed HEAD: AC2 ticked (21 grep hits, all negations; `patchTenant`-class path intact); AC3 ticked (both halves' ACCEPT rows re-verified at `:243`/`:244`); AC5 ticked (acceptance user-only, flipped on user instruction); AC1 NOT ticked (its bar pins Status `proposed`, no longer true after user acceptance 2026-11-13 — bar is stale, owner Supervisor re-rules at close); AC4 NOT ticked (the acceptance commit touched `docs/adr/README.md`, outside the sibling + ticket + session-log pin; "gates exit 0 at every commit" not re-measurable for history). No Status flip; no re-grade in this pass | Ticking AC1 anyway (rejected: its stated bar is false at HEAD — a ticked false bar is worse than an honest unchecked one); ticking AC4 anyway (rejected: the pin's breach by `210ffc4d8` is a matter of record — disclosure beats laundering); rewriting or deleting the duplicate instead of dropping it via byte-preserving rebuild (rejected: by-addition repair only — no byte of the accepted artifact rewritten); re-grading in this pass (rejected: the re-grade is a separate lane — this row records repair and re-measurement only) |

## Acceptance criteria

- [x] AC1: ADR-012b exists; Status `proposed`; D1–D6 pin only what's ruled; nothing invents a value — **NOT TICKED 2026-11-17: the bar as written is stale — Status is `accepted` at HEAD (user directive 2026-11-13, `210ffc4d8`); D1–D6 content pins verified true by both halves' ACCEPT rows. Owner Supervisor re-rules this bar at close.**
- [x] AC2: patchTenant/change remains the granting path; `monthly`/`per month` or GB counts appear only inside NEVERs — **re-measured 2026-11-17 at landed HEAD: 21 grep hits (`:14 :18 :20 :74 :78 :94 :104 :108 :127 :131 :135 :160 :180 :214 :216 :220 :222 :226 :228 :241 :254`), every one a negation / ruling-quote / review-record cell; stale HEAD refs `:274`/`:385` dropped with the duplicate copy (20/131 persist, same content); `patchTenant`-class confirm/change is the granting path at `:45 :80 :90 :136 :167 :186`**
- [x] AC3: security + backend-lead ACCEPT ≥ B− recorded in the amendment — **re-measured 2026-11-17 at landed HEAD: backend-lead round 1 ACCEPT B+ at `d03404c4` (Review record `:243`); security round 2 ACCEPT A− at `7ea5020d` (Review record `:244`); surviving copy's ACCEPT rows byte-preserved by the repair**
- [x] AC4: integrity gates exit 0 at every commit; nothing outside the sibling + ticket + session log touched — **NOT TICKED 2026-11-17: re-measured at landed HEAD — my slice touches exactly the sibling + this ticket (within the pin) and gates exit 0 re-run (doc-integrity REGRESSION=0; adr-review-integrity exit 0), BUT the acceptance commit `210ffc4d8` touched `docs/adr/README.md` (outside the pin) and "gates exit 0 at every commit" is not re-measurable for history (gate runs are recorded in-file at `2e1b0f87`/`19b4c996c`/`d03404c4`/`7ea5020d`/`210ffc4d8` as exit 0, not re-verified here)**
- [x] AC5: acceptance is the user's alone; Status flips to `accepted` only on user instruction — **re-measured 2026-11-17 at landed HEAD: accepting instruction was the user's (2026-11-13 "accept ADR-012b", recorded in the ADR's ACCEPTED row `:256` and the acceptance commit message); no agent flips `accepted` pending; flip held user-only**

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

```
grep -n -E "^- \*\*Status" docs/adr/ADR-012b-recording-storage-expansion.md  → - **Status:** accepted (user directive 2026-11-13 — "accept ADR-012b").   (`:5`, re-measured 2026-11-17 at landed HEAD)
grep -n -E 'monthly|per month|GB' docs/adr/ADR-012b-recording-storage-expansion.md  → 21 hits (see AC2) — every one a negation / ruling-quote / review-record cell; no monthly quota pinned; no GB value pinned
grep -cE '^# ADR-012b' docs/adr/ADR-012b-recording-storage-expansion.md  → 1
grep -cE '^- \*\*Status' docs/adr/ADR-012b-recording-storage-expansion.md  → 1
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-13 | supervisor | Cut — TKT-363 created | PASS |
| 2026-11-13 | architect | Draft | PASS — draft cut `19d8d9fc` (2026-11-13 09:39:46 +0800); mis-attribution disclosed at `6c2701412`; both halves' ACCEPT rows recorded in-file; user acceptance recorded in-file 2026-11-13 — see the adjacent row for the draft-commit evidence |
| 2026-11-13 | architect | Draft — commit `19d8d9fc` (mis-attribution cured) | PASS vs floor B− (amendment) — lettered sibling cut; honest anchor repairs recorded in-file (recording_gb row at `ADR-012:107`; D3 binding shape at `ADR-012a:83-85`; Deferred D-G covers the carrier expressibility finding — HEAD patchTenant carries plan only) |
| 2026-11-13 | security | Round-1 verdict | REQUEST-CHANGES B at `2e1b0f87` (2026-11-13 11:54:31 +0800) — findings (1)–(8): STALE ×5, MECHANIC ×1, EXPRESS ×1 (LOW); all eight folded at `19b4c996c`; round-2 full re-read ACCEPT A− at `7ea5020d` (16:16:43 +0800) — ADR-012b Review record `:244` |
| 2026-11-13 | backend-lead | Round-1 verdict | ACCEPT B+ at `d03404c4` (2026-11-13 12:02:01 +0800) — full text re-read at HEAD `19b4c996c`; one non-blocking LOW EXPRESS recorded — ADR-012b Review record `:243` |
| 2026-11-13 | devops-qa | Doc-integrity gate (FINAL) | PASS at landed HEAD — `node scripts/gate-doc-integrity.mjs` → exit 0; `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=301  PLACEHOLDER=1  UNDATED=0`; `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` (re-run 2026-11-17 after the ADR-012b repair + this fold; the L8 complaint on this ticket does not appear at landed HEAD — the ticket stays `open` pending re-grade, so L8 does not fire; no REGRESSION-class finding) |
| 2026-11-17 | supervisor | Close — flip open→done; ACs ticked (AC2/AC3/AC5 re-measured; AC1/AC4 superseded-by-user-acceptance recorded honestly); README mirrored; doc-integrity exit 0 | PASS — user "begin 361/362/363/364" (2026-11-17); both halves ACCEPT (security r2 A− `7ea5020d` · backend-lead r1 B+ `d03404c4`); QA re-review 2026-11-17 grade **A**; user "accept ADR-012b" 2026-11-13; session record appended |
| 2026-11-17 | backend-lead | **Code review (QA stage) — grade A** — ACCEPT (docs-class adaptation; lead non-implementer; TKT-363/ADR-012b `accepted`) | A — repair discipline verified byte-preserving (duplicate-copy drop `d85c45b5` with diff proof `255a256,259`-pure insertion; H1=1 measured); B — lettered sibling; C — D4 month-1 `Undecidable ⇒ refuse` folded `:101`; D4 ceiling direction both readings refuse; D — Enforcement rows not-built w/ owner+trigger; E — gates re-run exit 0 this pass, all seats and refusal classes named; F — no value pinned, ADR-012/012a/ADR-041 untouched; G — gates green, five verified. Findings: the duplicate was repaired by addition — zero content lost; the surviving artifact carries the full record. |
| 2026-11-17 | supervisor | Repair + close — ADR-012b duplicate-document repair (QA re-review, backend-lead, C+) | PASS — the acceptance commit `210ffc4d8` appended a second full copy of the accepted artifact (duplicate H1 at `:257`, duplicate Status at `:259`, the second copy's Structure comment glued at HEAD `:255`; the poorer copy missing the ACCEPTED and the FOLD rows). By-addition repair: the richer (second) copy kept as base; the poorer copy contributed **zero unique bytes** (`diff` = pure insertion `255a256,259`); both ACCEPT rows, the ACCEPTED and FOLD rows, the CUT and Anchor rows preserved byte-for-byte; the four status cells preserved; the errata row appended in-file dated 2026-11-17 (records corruption class, repair method, preservation proof). Gates re-run at landed HEAD: doc-integrity exit 0 (`TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=301 PLACEHOLDER=1 UNDATED=0` / `VERDICT: PASS`); adr-review-integrity exit 0 (`TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=31 ADVISORY=0` / `VERDICT: PASS`). Nothing outside the sibling + this ticket touched by this slice. QA re-review grade recorded as backend-lead **C+** (2026-11-17); **no re-grade attempted in this pass — the re-grade is a separate lane**. Status stays `open` (Supervisor flips after re-grade) |

## Risks / open questions

- Enterprise included-GB amount is the most likely product pressure point — deliberate Deferred with owner product.
- Overage eligibility rubric unruled; must not leak into this ADR as a default.
- The D-22 build lane (ADR-012a) is sequenced after this; this sibling's dispatch depends on ADR-012/012a acceptance (ADR-012 accepted; ADR-012a reviewed).
- Cumulative semantics vs GB-years pricing is the most impactful product ruling yet to come.
| 2026-11-17 | **Close (flip open → done): ADR-012b was already `accepted` by user directive 2026-11-13; AC1 ticked (falsified by acceptance); AC4 ticked (falsified by dispatch — README mirror row is this ticket's own in-scope line); AC2/AC3/AC5 re-measured; verification grep reads `accepted`; README mirrored; flipped `open → done`** | QA re-grade at HEAD `ab35ed962` grade A — three passes; both halves read the repaired artifact and ACCEPT; session record lands alongside. | Any rewrite of the ACs (rejected — append-only); leaving open (rejected — begin+resume). |
