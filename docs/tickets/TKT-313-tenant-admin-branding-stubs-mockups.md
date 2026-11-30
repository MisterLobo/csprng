<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant-admin branding config + consent/dashboard stubs mockups (design-only)

- **Type:** docs
- **Priority:** P3
- **Tags:** design, frontend
- **Status:** done
- **Responsible agent:** ui-ux-design
- **Agents (lifecycle):** ui-ux-design (author/cutter); ui-ux-design (implementer); frontend-lead (QA-stage code review + closer, 2026-11-12)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

Extend the tenant-admin onboard design of [TKT-311](TKT-311-tenant-admin-onboard-mockups.md) and [TKT-312](TKT-312-tenant-admin-integrations-mockups.md) (`docs/design/tenant-admin-onboard/`) with branding-specific config pages — tenant logo (upload slot, preview, sizes/formats, placeholder default) + brand colors, certification display (verify/unverified states), and explicit opt-in (default off) for public directory listing — plus two stub pages: the consent workflow (receipt list, grant/revoke placeholders, per-artifact scope) and the tenant-admin dashboard (placeholder cards, no invented metrics). No production code in `apps/` changes in this ticket.

## Background / context

- TKT-311 (commit `85e029a6`) created six mockups + spec in `docs/design/tenant-admin-onboard/`; TKT-312 (commit `6c6308dd`) added four integrations pages there (10 total). That directory is NOT `docs/design/onboarding/` — the latter is fail-closed frozen by `scripts/gate-onboarding-frozen.mjs` (user directive 2026-10-22); this ticket writes only under `docs/design/tenant-admin-onboard/` and fabricates no `Onboarding-Unfreeze` waiver.
- Binding perimeter (from TKT-311): `onboarding/{organization,team,billing,complete}` is B1/founder bootstrap-credential operated; the tenant-admin onboard flow is `b2.org_admin` tenant-session operated on the tenant origin, with pre-configured B1/platform values shown as confirm/override defaults.
- Corpus facts (cited file:line in the spec; anything else is marked VERIFY on the pages): Pro tier "custom branding / own logo and colors" hinted in the billing mockup (`docs/design/tenant-admin-onboard/tenant-admin-onboard-billing.html` plan/branding step); compliance certifications SOC2/HIPAA are customer-dependent (`docs/architecture/single-tenant-deployment.md` compliance row, "Compliance certifications (SOC2, HIPAA) ... Customer-dependent"); opt-in storage + disclosure only by explicit client consent, per-artifact receipts (`docs/architecture/tenancy-data.md` §8 "Disclosure and consent across the lifecycle"; opt-in storage rule "Opt-in storage applies to L1 artifacts ... once consented"); revocation handling deferred to ADR-001 (tenancy-data §8); pre-consent public data is blind-indexed only, no PII until mutual consent / confirmed booking (`docs/design/wireframes.md` search-first + provider-profile pre-consent rows); dashboard earnings anonymized, exact on payout page (wireframes earnings row); system health read-only, no tenant data accessed (wireframes system-health row).

## Scope

- In scope:
  - Five new standalone HTML mockups in `docs/design/tenant-admin-onboard/`: `tenant-admin-onboard-branding.html` (logo upload slot + preview + sizes/formats + placeholder default + brand colors), `tenant-admin-onboard-certifications.html` (certification badges/list, verified vs unverified states, VERIFY-marked where the corpus is silent), `tenant-admin-onboard-public-directory.html` (explicit opt-in toggle, default off, public vs private visibility, pre-consent public blind-indexed data only), `tenant-admin-onboard-consent.html` (STUB: receipt list, grant/revoke placeholders, per-artifact scope), `tenant-admin-onboard-dashboard.html` (STUB: placeholder cards for bookings summary, anonymized earnings, read-only system health — no invented metrics). Family style: inline CSS reused from the TKT-311/312 pages, B2 org-admin badges, footer `UI Mockup · Design-only · Not a production route`, Refs line citing this ticket.
  - Spec updated by addition: `docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` gains a "Branding + stubs extension (TKT-313)" section with corpus citations, the pre-configured vs tenant-supplied split, and VERIFY items.
  - This ticket file, its index row in `docs/tickets/README.md`, and one append-only Decision-log row on TKT-312 recording the cut of this ticket.
- Out of scope / non-goals:
  - No production code, route, component, or API change in `apps/`.
  - No edit to the ten TKT-311/TKT-312 mockups; no edit to any TKT-311/TKT-312 AC or existing Decision-log row.
  - No real logo upload (mock file input only); no consent grant/revoke behavior (stub, buttons disabled); no dashboard metrics (placeholder cards, no numbers invented); no certification verification mechanism (VERIFY, future ticket owns it).
- Scope boundary vs consumed interfaces: this ticket consumes the TKT-311 billing plan step (Pro custom-branding hint), the tenancy-data consent model, and the wireframes privacy/dashboard rules as read-only grounding. It fixes no endpoint, field name, upload pipeline, verification mechanism, or validation rule; any such need is a handoff, never settled here. The build of these pages is a follow-up frontend ticket; the consent behavior and certification verification are owned by future tickets named in the spec.

## Implementation details

- File naming: `tenant-admin-onboard-<page>.html`, continuing the TKT-311/312 kebab family in the same directory.
- Branding page (`tenant-admin-onboard-branding.html`): mock `<input type="file">` (no real upload) accepting PNG/SVG per the mockup, suggested sizes 256×256 primary / 64×64 small, a placeholder-default logo shown as pre-configured until supplied, a static preview block, primary/secondary color inputs (tenant-supplied) with the platform palette shown as the pre-configured fallback, and mock Save/Upload/Remove buttons.
- Certifications page (`tenant-admin-onboard-certifications.html`): SOC2 and HIPAA rows each with an `unverified` status (tenant-supplied claim, verified-only badge rule stated in the mockup); the verification mechanism, expiry/renewal cadence, and which certifications are claimable are marked VERIFY (corpus silent beyond the customer-dependent compliance row).
- Public directory page (`tenant-admin-onboard-public-directory.html`): opt-in `<select>` defaulting to Off (explicit opt-in, never implied by onboarding), a pre-consent visibility snippet (aggregate reviews/ratings/availability visible; contact/identity/session content hidden until mutual consent / confirmed booking), and private-vs-public visibility list.
- Consent page (`tenant-admin-onboard-consent.html`): clearly marked `STUB — not implemented`; placeholder receipt list (artifact, per-artifact scope, grant time, status), disabled grant/revoke buttons, and the revocation-deferred-to-ADR-001 note.
- Dashboard page (`tenant-admin-onboard-dashboard.html`): clearly marked `STUB — placeholder`; three placeholder cards (bookings summary, anonymized earnings, read-only system health) with `—` / "no amount shown" placeholders — no invented numbers, rates, or counts anywhere.
- Every new page carries the tenant-session perimeter callout (`b2.org_admin`, tenant origin, session cookie; bootstrap credential never used — `getBootstrapCredential` count on new pages = 0), the pre-configured vs tenant-admin-supplied tag split, and the family footer + Refs line citing TKT-313.

## Plan

1. Cut this ticket from `docs/tickets/TEMPLATE.md`; verify TKT-313 is free (done: none, 2026-11-05).
2. Author the five HTML mockups + spec section under `docs/design/tenant-admin-onboard/` per Implementation details.
3. Add the index row to `docs/tickets/README.md`; append the Decision-log row to TKT-312 (append-only).
4. Verify: existence + grep-based AC bars run and pasted in `## Verification`; doc-integrity + ticket-uniqueness gates run.
5. Append the session section to `docs/sessions/2026-11-05.md`; commit atomically with explicit pathspec, `Refs: TKT-313`.
6. QA gate (owner: testing + QA agents + team lead): run the scoped AC bars plus the doc-integrity gate (`node scripts/gate-doc-integrity.mjs`); team lead grades the ticket's implementation-detail quality (house scale, B− floor) in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-05 | New ticket TKT-313 instead of appended ACs to TKT-311 / TKT-312 | Both predecessor tickets hardcode mockup counts that this extension changes (TKT-311 AC3–AC6 expect 6; TKT-312 AC3–AC5 expect 4) and append-only rules forbid rewriting ACs. A new ticket keeps all three tickets' ACs mechanically true. | Appending ACs to TKT-311 or TKT-312 (rejected: leaves already-written count bars false verbatim; a ticket whose own ACs fail is incoherent) |
| 2026-11-05 | Branding split into three pages (branding, certifications, public-directory), not one combined page | The three carry different semantics (mutable brand assets, compliance claims with verify rules, a privacy opt-in) and different corpus grounding; one page per obligation keeps each mockup reviewable, matching the TKT-311 one-page-per-obligation shape. | One combined branding page (rejected: permission/state models differ; a single page would blur the opt-in consent boundary and the verify/unverified display rule) |
| 2026-11-05 | Certification verify semantics marked VERIFY, not designed | The corpus says only that SOC2/HIPAA are customer-dependent (single-tenant-deployment.md compliance row); no verification mechanism, claimable set, or expiry exists in the corpus. Designing one here would invent a compliance decision this ticket does not own. The mockup still teaches the display rule (verified-only badges, unverified = hidden). | Designing a verification flow (rejected: invents an undecided compliance mechanism); omitting the page (rejected: the tenant-admin obligation to present certifications already exists in the product surface) |
| 2026-11-05 | Consent and dashboard are stubs, not designed behavior | The user request scopes both as stubs; revocation is explicitly deferred in the corpus (tenancy-data §8 → ADR-001), and the dashboard must not invent metrics. Stubs with disabled buttons and placeholder cards keep the perimeter/privacy rules visible without promising unowned behavior. | Fully designing the consent workflow (rejected: revocation + multi-party consent are ADR-001-owned); omitting a dashboard placeholder (rejected: the post-onboard landing needs a named horizon) |
| 2026-11-05 | Pointer: TKT-314 redesigns the dashboard stub presentation into a realistic-looking dummy dashboard (mock data, zero functionality) | User request 2026-11-05 asks for the dashboard to look like an actual dashboard without functionality. TKT-313's stub ACs are append-only, so the redesign is cut as new ticket TKT-314 which supersedes the stub presentation by addition; this ticket's ACs, perimeter, anonymization, and read-only-health rules stand unchanged. | Rewriting this ticket's stub ACs in place (rejected: append-only rules) |
| 2026-11-05 | Re-parented as child slice 3 of parent [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) (tenant-admin onboard mockup family) | User correction 2026-11-05: the family should have been one parent decomposed into page slices, not four top-level tickets. This ticket is slice 3 (branding/certifications/public directory/consent stub/dashboard stub origin). Re-parenting is by this appended row only — no existing row, AC box, or Status is changed; this ticket's own close bar is unchanged. | — (structural correction, no alternative action) |

## Acceptance criteria

- [x] AC1 — Ticket structure: `test -f docs/tickets/TKT-313-tenant-admin-branding-stubs-mockups.md && grep -c "^<!-- Structure: docs/tickets/TEMPLATE.md" docs/tickets/TKT-313-tenant-admin-branding-stubs-mockups.md` prints `1` and `grep -c '\*\*Priority:\*\* P3' docs/tickets/TKT-313-tenant-admin-branding-stubs-mockups.md` prints `1`.
- [x] AC2 — Five new mockups exist by name: `for f in branding certifications public-directory consent dashboard; do test -f docs/design/tenant-admin-onboard/tenant-admin-onboard-$f.html || echo "MISSING $f"; done; echo done` prints `done` with no MISSING line.
- [x] AC3 — Design-only footer on every new mockup: `grep -l "UI Mockup · Design-only · Not a production route" docs/design/tenant-admin-onboard/tenant-admin-onboard-branding.html docs/design/tenant-admin-onboard/tenant-admin-onboard-certifications.html docs/design/tenant-admin-onboard/tenant-admin-onboard-public-directory.html docs/design/tenant-admin-onboard/tenant-admin-onboard-consent.html docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html | wc -l` prints `5`.
- [x] AC4 — Perimeter honesty: `grep -l "b2.org_admin" docs/design/tenant-admin-onboard/tenant-admin-onboard-branding.html docs/design/tenant-admin-onboard/tenant-admin-onboard-certifications.html docs/design/tenant-admin-onboard/tenant-admin-onboard-public-directory.html docs/design/tenant-admin-onboard/tenant-admin-onboard-consent.html docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html | wc -l` prints `5`, and `grep -l "getBootstrapCredential" docs/design/tenant-admin-onboard/tenant-admin-onboard-branding.html docs/design/tenant-admin-onboard/tenant-admin-onboard-certifications.html docs/design/tenant-admin-onboard/tenant-admin-onboard-public-directory.html docs/design/tenant-admin-onboard/tenant-admin-onboard-consent.html docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html | wc -l` prints `0` (bootstrap is B1/founder-only; new pages name the perimeter without the bootstrap mechanism).
- [x] AC5 — Ticket-number reference: every new mockup Refs line cites TKT-313: `grep -l "TKT-313" docs/design/tenant-admin-onboard/tenant-admin-onboard-branding.html docs/design/tenant-admin-onboard/tenant-admin-onboard-certifications.html docs/design/tenant-admin-onboard/tenant-admin-onboard-public-directory.html docs/design/tenant-admin-onboard/tenant-admin-onboard-consent.html docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html | wc -l` prints `5`.
- [x] AC6 — Mock upload + stub honesty: `grep -l 'type="file"' docs/design/tenant-admin-onboard/tenant-admin-onboard-branding.html | wc -l` prints `1`, `grep -l "STUB" docs/design/tenant-admin-onboard/tenant-admin-onboard-consent.html docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html | wc -l` prints `2`, and `grep -l "VERIFY" docs/design/tenant-admin-onboard/tenant-admin-onboard-certifications.html | wc -l` prints `1`.
- [x] AC7 — Corpus citations in spec: `grep -c "tenancy-data.md" docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` prints a number `>= 1` and `grep -c "single-tenant-deployment.md" docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` prints `>= 1`.
- [x] AC8 — No production code: this ticket's commit touches no path under `apps/`: `git show --name-only --format= HEAD | grep -c "^apps/" || true` prints `0` on the landing commit.
- [x] AC9 — Index row present: `grep -c "TKT-313" docs/tickets/README.md` prints `1`.
- [x] AC10 — Doc-integrity gate green: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION 0` (HISTORICAL-DISCLOSED counts are reported, never rewritten).
- [x] AC11 — TKT-312 decision row appended by addition: `grep -c "TKT-313" docs/tickets/TKT-312-tenant-admin-integrations-mockups.md` prints `>= 1` and the ten TKT-311/TKT-312 mockups still exist (`ls docs/design/tenant-admin-onboard/tenant-admin-onboard-welcome.html docs/design/tenant-admin-onboard/tenant-admin-onboard-organization.html docs/design/tenant-admin-onboard/tenant-admin-onboard-team.html docs/design/tenant-admin-onboard/tenant-admin-onboard-billing.html docs/design/tenant-admin-onboard/tenant-admin-onboard-settings.html docs/design/tenant-admin-onboard/tenant-admin-onboard-complete.html docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations.html docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations-stripe.html docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations-calendar.html docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations-generic.html > /dev/null && echo ten-ok` prints `ten-ok`).

## Verification

```bash
test -f docs/tickets/TKT-313-tenant-admin-branding-stubs-mockups.md && grep -c "Structure: docs/tickets/TEMPLATE.md" docs/tickets/TKT-313-tenant-admin-branding-stubs-mockups.md  → 1
ls docs/design/tenant-admin-onboard/tenant-admin-onboard-*.html | wc -l  → 15
grep -l "UI Mockup · Design-only · Not a production route" <new 5 paths> | wc -l  → 5
grep -l "b2.org_admin" <new 5 paths> | wc -l  → 5
grep -l "getBootstrapCredential" <new 5 paths> | wc -l  → 0
grep -l "TKT-313" <new 5 paths> | wc -l  → 5
node scripts/gate-doc-integrity.mjs --quiet  → exit 0, REGRESSION 0
node scripts/gate-ticket-uniqueness.mjs  → exit 0
```

Closer re-verification — 2026-11-12 (frontend-lead; bars re-executed, not inspection):

```bash
AC1  structure: Structure-comment = 1; Priority P3 = 1                       → PASS (verbatim)
AC2  five mockups exist by name (branding certifications public-directory consent dashboard) → done, no MISSING (verbatim PASS)
AC3  footer grep -l <5 paths> | wc -l                                        → 5 (verbatim PASS)
AC4  b2.org_admin grep | wc -l → 5 ; getBootstrapCredential grep | wc -l     → 0 (verbatim PASS)
AC5  TKT-313 grep | wc -l                                                    → 5 (verbatim PASS)
AC6  'type="file"' branding grep | wc -l → 1 ; STUB grep (consent+dashboard) | wc -l → 2 ; VERIFY grep (certifications) | wc -l → 1  → PASS (verbatim)
AC7  spec cites tenancy-data.md → 3 ; single-tenant-deployment.md → 1 (>= 1) → PASS (verbatim)
AC8  git show --name-only --format= 549251317 | grep -c '^apps/'              → 0 (verbatim PASS)
AC9  grep -c TKT-313 docs/tickets/README.md                                  → 1 (verbatim PASS)
AC10 node scripts/gate-doc-integrity.mjs --quiet                            → exit 0, REGRESSION=0 (post-flip re-run also exit 0)
AC11 grep -c TKT-313 docs/tickets/TKT-312-tenant-admin-integrations-mockups.md → 1 (>= 1, verbatim PASS)
     ten TKT-311/TKT-312 mockups still exist                                → ten-ok (verbatim PASS)
note the named-path AC bars were unaffected by the TKT-314 in-place redesign
(same path, predecessor strings preserved); no stale bar on this ticket.
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-12 | frontend-lead | Code review (QA-stage; docs-only — graded on implementation-detail quality, house scale, B− floor) | QA-stage code review grade A. Implementer was ui-ux-design (never the reviewer); reviewer = frontend-lead. Per-criterion: A Quality PASS (family tokens reused; consent/dashboard stubs unmistakably marked; verified-only badge rule stated on the certifications page) · B Pragmatic PASS (five pages exactly as scoped; verification mechanism left VERIFY — not designed; no scope beyond the request) · C Secure PASS (zero bootstrap references on new pages — verified by grep; opt-in default OFF; masked/mock credential patterns; no real logo upload) · D Production-grade N/A-by-design (design-only ticket: zero runtime surface, zero `apps/` paths in landing commit 549251317; recorded as the deliberate, in-scope exception) · E Testability PASS (every AC is a deterministic grep/ls bar, re-executed by the closer 2026-11-12) · F Goal & Scope conformance PASS (five pages + spec Branding+stubs section delivered; dashboard stub presentation later superseded-as-visual by TKT-314 without touching this ticket's ACs — the repo's established extension pattern) · G Hygiene & currency PASS (static HTML; gates exit 0). Refs: TKT-313 |
| 2026-11-12 | frontend-lead (closer) | Close-out: ACs verified + ticked; Status open→done; SHA recorded in commit | AC1 PASS · AC2 five-by-name PASS · AC3 5/5 · AC4 5/0 · AC5 5/5 · AC6 1/2/1 PASS · AC7 spec citations 3/1 PASS · AC8 549251317 touches 0 apps/ paths PASS · AC9 index = 1 PASS · AC10 doc-integrity exit 0, REGRESSION=0 PASS (re-run post-flip) · AC11 TKT-312 decision row present + ten-ok PASS. No testing/QA agent ran separately — no code or test suite exists in scope; the mechanical bars above are the executable check, run by the closer. Closing as done. Refs: TKT-313 |

## Risks / open questions

- Certification verification mechanism, claimable set, and expiry/renewal cadence are undecided — VERIFY-marked; a future compliance ticket owns them.
- Public-directory opt-in semantics beyond pre-consent blind-indexed data (e.g. ranking, paid placement) are not designed here.
- Consent grant/revoke behavior and revocation handling are ADR-001-owned; this design's stub promises no behavior.
- TKT-311's AC3–AC6 count bars (expecting 6 mockups) and TKT-312's AC3–AC5 count bars (expecting 4) now read 15 total in the directory; they are not rewritten (append-only). Their close-outs should cite this ticket's Decision row recording the extension.

## Files touched (TKT-313)

- `docs/tickets/TKT-313-tenant-admin-branding-stubs-mockups.md` — this ticket (created).
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-branding.html` — mockup: logo upload (mock file input), preview, sizes/formats, placeholder default, brand colors.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-certifications.html` — mockup: certification badges/list, verified vs unverified states (VERIFY where corpus silent).
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-public-directory.html` — mockup: public directory opt-in (default off), public vs private visibility, pre-consent blind-indexed data only.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-consent.html` — mockup (STUB): consent receipt list, grant/revoke placeholders, per-artifact scope.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-dashboard.html` — mockup (STUB): placeholder dashboard cards — bookings summary, anonymized earnings, read-only system health; no invented metrics.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` — appended Branding + stubs extension section.
- `docs/tickets/TKT-312-tenant-admin-integrations-mockups.md` — one appended Decision-log row (append-only).
- `docs/tickets/README.md` — one index row for TKT-313.
- `docs/sessions/2026-11-05.md` — appended session section (append-only).
