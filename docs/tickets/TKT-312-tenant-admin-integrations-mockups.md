<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant-admin integrations config mockups — Stripe, Calendar, index, generic slot (design-only)

- **Type:** docs
- **Priority:** P3
- **Tags:** design, frontend
- **Status:** done
- **Responsible agent:** ui-ux-design
- **Agents (lifecycle):** ui-ux-design (author/cutter); ui-ux-design (implementer); frontend-lead (QA-stage code review + closer, 2026-11-12)
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

Extend the tenant-admin onboard design of [TKT-311](TKT-311-tenant-admin-onboard-mockups.md) (`docs/design/tenant-admin-onboard/`) with third-party integration config pages — an integrations index, a Stripe config page, a Calendar config page, and one generic/other slot pattern — operated and supplied by the tenant admin (`b2.org_admin`, tenant session, tenant origin), grounded in the corpus decisions (Stripe ADR-008 / TKT-156, deposit flow ADR-007, calendar wireframes / TKT-307). No production code in `apps/` changes in this ticket.

## Background / context

- TKT-311 (commit `85e029a6`) created six mockups + spec in `docs/design/tenant-admin-onboard/`. That directory is NOT `docs/design/onboarding/` — the latter is fail-closed frozen by `scripts/gate-onboarding-frozen.mjs` (user directive 2026-10-22); this ticket writes only under `docs/design/tenant-admin-onboard/` and fabricates no `Onboarding-Unfreeze` waiver.
- Binding perimeter (from TKT-311): `onboarding/{organization,team,billing,complete}` is B1/founder bootstrap-credential operated; the tenant-admin onboard flow is `b2.org_admin` tenant-session operated on the tenant origin, with pre-configured B1/platform values shown as confirm/override defaults.
- Corpus facts (cited file:line in the spec; anything else is marked VERIFY on the pages): Stripe is the decided payment provider — ADR-008 (`docs/adr/ADR-008-payment-provider.md:8,27,41-52`), payment-port dev-fake TKT-156a (`docs/tickets/TKT-156a-payment-port-devfake.md:13,22`), Stripe adapter live testmode TKT-156b (`docs/tickets/TKT-156b-stripe-adapter-live.md:13,25-28`, manual-capture PaymentIntents, refunds, payouts, signature-verified webhook with event dedup), ADR-007 deposit flow (`docs/adr/ADR-007-booking-scheduling-engine.md:170,174-175`), license-policy payment provider exception (`docs/architecture/license-policy.md:194`). Calendar: wireframes Add to Calendar Google/Apple/Outlook (`docs/design/wireframes.md:540`) + public availability (`docs/design/wireframes.md:174`), TKT-307 calendar/bookings list (`docs/tickets/TKT-307-calendar-bookings-list.md:16,20`).

## Scope

- In scope:
  - Four new standalone HTML mockups in `docs/design/tenant-admin-onboard/`: `tenant-admin-onboard-integrations.html` (index with connected/not-connected status), `tenant-admin-onboard-integrations-stripe.html`, `tenant-admin-onboard-integrations-calendar.html`, `tenant-admin-onboard-integrations-generic.html` (pattern placeholder, VERIFY-marked). Family style: inline CSS reused from the TKT-311 pages, B2 org-admin badges, footer `UI Mockup · Design-only · Not a production route`, Refs line citing this ticket.
  - Spec updated by addition: `docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` gains an "Integrations extension (TKT-312)" section with corpus citations, pre-configured vs tenant-supplied split, and VERIFY items.
  - This ticket file, its index row in `docs/tickets/README.md`, and one append-only Decision-log row on TKT-311 recording the cut of this ticket.
- Out of scope / non-goals:
  - No production code, route, component, or API change in `apps/`.
  - No edit to the six TKT-311 mockups; no edit to any TKT-311 AC or existing Decision-log row.
  - No provider selection for the generic slot (email/SMTP and analytics are pattern examples only, VERIFY-marked); no live Stripe mode (TKT-156c-owned).
- Scope boundary vs consumed interfaces: this ticket consumes the ADR-008 provider decision, the TKT-156a/b port/adapter contract, and the TKT-307 bookings surface as read-only grounding. It fixes no endpoint, field name, key-provisioning mechanism, or validation rule; any such need is a handoff, never settled here.

## Implementation details

- File naming: `tenant-admin-onboard-integrations*.html`, continuing the TKT-311 kebab family in the same directory.
- Integrations index: rows for Stripe, Calendar, and the generic slot, each with a connected/not-connected status tag, linking conceptually to its config page.
- Stripe page: test/live mode selector (test pre-configured; live marked TKT-156c-owned), connected account (masked), publishable + secret keys (masked fields, never plaintext), webhook endpoint URL + masked signing secret, capture method (manual per ADR-008) + 48h confirmation window (ADR-007), payout/settlement choice (Transfer/Payout per TKT-156b:27; alternatives VERIFY), status line, and mock Connect / Disconnect / Send-test-webhook buttons.
- Calendar page: Google/Apple/Outlook Add to Calendar toggles, availability sync settings (platform slots pre-configured), public calendar visibility (public slots only), timezone (pre-configured from the TKT-311 settings contract), status line, and mock Connect / Disconnect / Preview-public-calendar buttons.
- Generic page: one pattern slot (email/SMTP example + analytics example) with masked credential field, callback/webhook URL, and mock Connect / Disconnect / Send-test-event buttons; every undecided item marked `PATTERN — VERIFY`.
- Every new page carries the tenant-session perimeter callout (`b2.org_admin`, tenant origin, session cookie; bootstrap credential never used), the pre-configured vs tenant-admin-supplied tag split, and masked-secret presentation.

## Plan

1. Cut this ticket from `docs/tickets/TEMPLATE.md`; verify TKT-312 is free (done: none, 2026-11-05).
2. Author the four HTML mockups + spec section under `docs/design/tenant-admin-onboard/` per Implementation details.
3. Add the index row to `docs/tickets/README.md`; append the Decision-log row to TKT-311 (append-only).
4. Verify: existence + grep-based AC bars run and pasted in `## Verification`; doc-integrity + ticket-uniqueness gates run.
5. Append the session section to `docs/sessions/2026-11-05.md`; commit atomically with explicit pathspec, `Refs: TKT-312`.
6. QA gate (owner: testing + QA agents + team lead): run the scoped AC bars plus the doc-integrity gate (`node scripts/gate-doc-integrity.mjs`); team lead grades the ticket's implementation-detail quality (house scale, B− floor) in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-05 | New ticket TKT-312 instead of appending ACs to TKT-311 | TKT-311's AC3–AC6 hardcode the mockup count (`ls … | wc -l` prints `6`, footer/perimeter/Refs counts `6`). Adding four pages changes that count to 10, so the existing bars would fail verbatim — and append-only rules forbid rewriting ACs. A new ticket keeps both tickets' ACs mechanically true. | Appending AC10+ to TKT-311 (rejected: leaves AC3–AC6 false on the same ticket; a ticket whose own ACs fail is incoherent, and editing the old bars violates append-only) |
| 2026-11-05 | Generic slot is a pattern placeholder with VERIFY marks, not a chosen provider | No email/analytics provider is decided in the corpus for this surface; naming one would invent a provider decision this ticket does not own. The pattern still proves the config-page shape (masked credential, callback URL, status, mock actions). | Designing a concrete email/SMTP page (rejected: invents an undecided provider + consent model); omitting the slot (rejected: loses the reusable shape for future integrations) |
| 2026-11-05 | Secrets shown only as masked placeholders on every config page | House rule: never commit secrets/credentials; the pages must teach the masked-state pattern without any real or realistic-looking key material. Stripe keys travel via the platform secret store (TKT-156c:22), never plaintext. | Real-looking test keys (rejected: committed credential-shaped material); omitting key fields (rejected: hides the tenant-supplied half of the pre-configured vs supplied split) |
| 2026-11-05 | Extension cut as TKT-313, not appended here | User request 2026-11-05 adds branding config (logo, certifications, public-directory opt-in) plus consent-workflow and dashboard stubs to this flow (15 mockups total in the directory). This ticket's AC3–AC5 hardcode a count of 4 and cannot be rewritten (append-only), so the extension lives in [TKT-313](TKT-313-tenant-admin-branding-stubs-mockups.md) with its own ACs; this row records the relationship. Product consequence for close-out: AC3–AC5's `wc -l = 4` bars predate the extension — the team lead should cite TKT-313 when closing this ticket. | Appending ACs here (rejected: AC3–AC5 would still fail verbatim against 15 files) |
| 2026-11-05 | Re-parented as child slice 2 of parent [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) (tenant-admin onboard mockup family) | User correction 2026-11-05: the family should have been one parent decomposed into page slices, not four top-level tickets. This ticket is slice 2 (integrations index/Stripe/Calendar/generic). Re-parenting is by this appended row only — no existing row, AC box, or Status is changed; this ticket's own close bar is unchanged. Future family pages extend TKT-316 as new slices, not as new top-level tickets. | — (structural correction, no alternative action) |

## Acceptance criteria

- [x] AC1 — Ticket structure: `test -f docs/tickets/TKT-312-tenant-admin-integrations-mockups.md && grep -c "^<!-- Structure: docs/tickets/TEMPLATE.md" docs/tickets/TKT-312-tenant-admin-integrations-mockups.md` prints `1` and `grep -c '\*\*Priority:\*\* P3' docs/tickets/TKT-312-tenant-admin-integrations-mockups.md` prints `1`.
- [x] AC2 — Four new mockups exist by name: `for f in integrations integrations-stripe integrations-calendar integrations-generic; do test -f docs/design/tenant-admin-onboard/tenant-admin-onboard-$f.html || echo "MISSING $f"; done; echo done` prints `done` with no MISSING line.
- [x] AC3 — Design-only footer on every new mockup: `grep -l "UI Mockup · Design-only · Not a production route" docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations*.html | wc -l` prints `4`.
- [x] AC4 — Perimeter honesty: `grep -l "b2.org_admin" docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations*.html | wc -l` prints `4`, and `grep -l "getBootstrapCredential" docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations*.html | wc -l` prints `0` (bootstrap is B1/founder-only; new pages name the perimeter without the bootstrap mechanism).
- [x] AC5 — Ticket-number reference: every new mockup Refs line cites TKT-312: `grep -l "TKT-312" docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations*.html | wc -l` prints `4`.
- [x] AC6 — Secrets masked, none plaintext: `grep -rn "sk_test_[A-Za-z0-9]\{8,\}\|whsec_[A-Za-z0-9]\{8,\}" docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations*.html | wc -l` prints `0` (no plaintext credential-shaped strings anywhere), and `grep -l "••••" docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations*.html | wc -l` prints `2` (exactly the two secret-bearing pages — Stripe and generic pattern; the index and Calendar pages carry no secrets).
- [x] AC7 — Corpus citations in spec: `grep -c "ADR-008-payment-provider.md" docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` prints a number `>= 1` and `grep -c "TKT-156b" docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` prints `>= 1`.
- [x] AC8 — No production code: this ticket's commit touches no path under `apps/`: `git show --name-only --format= HEAD | grep -c "^apps/" || true` prints `0` on the landing commit.
- [x] AC9 — Index row present: `grep -c "TKT-312" docs/tickets/README.md` prints `1`.
- [x] AC10 — Doc-integrity gate green: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION 0` (HISTORICAL-DISCLOSED counts are reported, never rewritten).
- [x] AC11 — TKT-311 decision row appended by addition: `grep -c "TKT-312" docs/tickets/TKT-311-tenant-admin-onboard-mockups.md` prints `>= 1` and the six TKT-311 mockups still exist (`ls docs/design/tenant-admin-onboard/tenant-admin-onboard-welcome.html docs/design/tenant-admin-onboard/tenant-admin-onboard-organization.html docs/design/tenant-admin-onboard/tenant-admin-onboard-team.html docs/design/tenant-admin-onboard/tenant-admin-onboard-billing.html docs/design/tenant-admin-onboard/tenant-admin-onboard-settings.html docs/design/tenant-admin-onboard/tenant-admin-onboard-complete.html > /dev/null && echo six-ok` prints `six-ok`).

## Verification

```bash
test -f docs/tickets/TKT-312-tenant-admin-integrations-mockups.md && grep -c "Structure: docs/tickets/TEMPLATE.md" docs/tickets/TKT-312-tenant-admin-integrations-mockups.md  → 1
ls docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations*.html | wc -l  → 4
grep -l "UI Mockup · Design-only · Not a production route" docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations*.html | wc -l  → 4
grep -l "b2.org_admin" docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations*.html | wc -l  → 4
grep -l "getBootstrapCredential" docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations*.html | wc -l  → 0
grep -l "TKT-312" docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations*.html | wc -l  → 4
node scripts/gate-doc-integrity.mjs --quiet  → exit 0, REGRESSION 0
node scripts/gate-ticket-uniqueness.mjs  → exit 0
```

Closer re-verification — 2026-11-12 (frontend-lead; bars re-executed, not inspection):

```bash
AC1  structure: Structure-comment = 1; Priority P3 = 1                       → PASS (verbatim)
AC2  four mockups exist by name                                              → done, no MISSING line (verbatim PASS)
AC3  footer grep -l ...-integrations*.html | wc -l                           → 4 (verbatim PASS)
AC4  b2.org_admin grep | wc -l → 4 ; getBootstrapCredential grep | wc -l     → 0 (verbatim PASS; bootstrap never named on new pages)
AC5  TKT-312 grep | wc -l                                                    → 4 (verbatim PASS)
AC6  plaintext sk_test_/whsec_ grep | wc -l                                  → 0 (verbatim PASS)
     '••••' masked pages grep | wc -l                                        → 2 (Stripe + generic; index and Calendar carry no secrets — verbatim PASS)
AC7  spec cites ADR-008-payment-provider.md → 3 ; TKT-156b → 2 (both >= 1)   → PASS (verbatim)
AC8  git show --name-only --format= 6c6308dd5 | grep -c '^apps/'              → 0 (verbatim PASS)
AC9  grep -c TKT-312 docs/tickets/README.md                                  → 1 (verbatim PASS)
AC10 node scripts/gate-doc-integrity.mjs --quiet                            → exit 0, REGRESSION=0 (post-flip re-run also exit 0)
AC11 grep -c TKT-312 docs/tickets/TKT-311-tenant-admin-onboard-mockups.md    → 1 (>= 1, verbatim PASS)
     six TKT-311 mockups still exist                                          → six-ok (verbatim PASS)
note the integrations*.html glob kept AC3–AC5 verbatim-true through the
TKT-313/314 extensions (which touched other filenames); no stale bar on this ticket.
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-12 | frontend-lead | Code review (QA-stage; docs-only — graded on implementation-detail quality, house scale, B− floor) | QA-stage code review grade A. Implementer was ui-ux-design (never the reviewer); reviewer = frontend-lead. Per-criterion: A Quality PASS (family tokens/badges/footer reused; masked-secret presentation on secret-bearing pages only; no dead markup) · B Pragmatic PASS (four pages exactly as scoped; no provider invented for the generic slot; live mode left to TKT-156c) · C Secure PASS (zero plaintext credential-shaped strings — verified by grep; masking pattern taught, never real key material; bootstrap mechanism never named on new pages) · D Production-grade N/A-by-design (design-only ticket: zero runtime surface, zero `apps/` paths in landing commit 6c6308dd5; recorded as the deliberate, in-scope exception) · E Testability PASS (every AC is a deterministic grep/ls bar, re-executed by the closer 2026-11-12) · F Goal & Scope conformance PASS (four pages + spec Integrations section delivered; no edit to TKT-311 artifacts beyond the disclosed append-only decision row) · G Hygiene & currency PASS (static HTML; gates exit 0). Refs: TKT-312 |
| 2026-11-12 | frontend-lead (closer) | Close-out: ACs verified + ticked; Status open→done; SHA recorded in commit | AC1 PASS · AC2 four-by-name PASS · AC3 4/4 · AC4 4/0 · AC5 4/4 · AC6 0 plaintext / 2 masked PASS · AC7 spec citations 3/2 PASS · AC8 6c6308dd5 touches 0 apps/ paths PASS · AC9 index = 1 PASS · AC10 doc-integrity exit 0, REGRESSION=0 PASS (re-run post-flip) · AC11 TKT-311 decision row present + six-ok PASS. No testing/QA agent ran separately — no code or test suite exists in scope; the mechanical bars above are the executable check, run by the closer. Closing as done. Refs: TKT-312 |

## Risks / open questions

- Stripe key-provisioning mechanism (dashboard-paste vs Connect OAuth) is undecided — the mockup shows masked state only, VERIFY-marked.
- Live Stripe mode is TKT-156c-owned; this design's mode selector defaults to test and marks live as VERIFY.
- The generic pattern slot's provider (email/SMTP vs analytics) is undecided; a future provider ticket owns the concrete design.
- TKT-311's AC3–AC6 count bars (expecting 6 mockups) now read 10 total in the directory; they are not rewritten (append-only). TKT-311's close-out should cite this ticket's Decision row recording the extension.

## Files touched (TKT-312)

- `docs/tickets/TKT-312-tenant-admin-integrations-mockups.md` — this ticket (created).
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations.html` — mockup: integrations index with status.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations-stripe.html` — mockup: Stripe config.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations-calendar.html` — mockup: Calendar config.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-integrations-generic.html` — mockup: generic pattern slot.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` — appended Integrations extension section.
- `docs/tickets/TKT-311-tenant-admin-onboard-mockups.md` — one appended Decision-log row (append-only).
- `docs/tickets/README.md` — one index row for TKT-312.
- `docs/sessions/2026-11-05.md` — appended session section (append-only).
