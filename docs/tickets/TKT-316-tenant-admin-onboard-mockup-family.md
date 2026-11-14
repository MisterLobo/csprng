<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant-admin onboard mockup family (parent)

- **Type:** docs
- **Priority:** P6
- **Tags:** design, frontend
- **Status:** open
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (author/cutter); project-manager (implementer); (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-05
- **Linked sessions:** `docs/sessions/2026-11-05.md`

## Goal

The tenant-admin onboard mockup family in `docs/design/tenant-admin-onboard/` (15 HTML mockups + `tenant-admin-onboard-spec.md`) is governed by ONE parent ticket — this one — decomposed into four page-slice child tickets: [TKT-311](TKT-311-tenant-admin-onboard-mockups.md) (welcome/organization/team/billing/settings/complete), [TKT-312](TKT-312-tenant-admin-integrations-mockups.md) (integrations index/Stripe/Calendar/generic), [TKT-313](TKT-313-tenant-admin-branding-stubs-mockups.md) (branding/certifications/public directory/consent stub/dashboard stub), and [TKT-314](TKT-314-tenant-admin-dashboard-dummy-mockup.md) (dashboard dummy redesign). Future page additions extend this parent (new child slices, or pages within an existing slice) instead of spawning a new top-level ticket each time. No production code in `apps/` changes in this ticket; no mockup, spec section, AC box, or existing Decision-log row in any child is rewritten, reordered, or deleted.

## Background / context

- The family was cut as four individual top-level tickets on 2026-11-05, each forced into a new ticket because its predecessor's ACs hardcode a mockup file count (TKT-311 AC3–AC6 expect 6 files; TKT-312 AC3–AC5 expect 4; TKT-313's bars expect 5 more) and append-only rules forbid rewriting those ACs. The user correction of 2026-11-05 (binding) states this cut shape was wrong: the work should have been ONE parent ticket decomposed into page slices, so future additions fall in the same family instead of spawning a new top-level ticket each time.
- Parent context: [TKT-277](TKT-277-adr027-admin-surface-replacement.md) (ADR-027 admin-surface separation), [TKT-277e](TKT-277e-admin-nextjs-ui.md) (apps/admin Next.js UI). The tenant-admin perimeter (actor `b2.org_admin`, tenant session, tenant origin; bootstrap credential never used) is fixed by TKT-311 and inherited unchanged by every slice.
- Ticket-number uniqueness: verified 2026-11-05 — `node scripts/gate-ticket-uniqueness.mjs` PASS (474 files, 307 unique numeric IDs, 0 duplicates); TKT-316 is the next free number (TKT-315 exists, no TKT-316 file).

## Scope

- In scope:
  - This parent ticket: goal + per-page decomposition table + family-wide ACs + subticket tracking map, cut from `docs/tickets/TEMPLATE.md`.
  - One append-only Decision-log row appended to each of TKT-311, TKT-312, TKT-313, TKT-314 naming this parent ticket and that ticket's child-slice role. No existing row is rewritten, reordered, or deleted; no AC box is ticked/unticked; no Status changes.
  - `docs/tickets/README.md`: one index row for this parent ticket; the TKT-311/312/313/314 rows gain the parent/child relationship (child-of note), one row per ticket, statuses/priorities/tags unchanged.
  - `docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md`: one appended family/ticket-map section naming this parent and the slice decomposition, by addition only.
  - One appended session section to `docs/sessions/2026-11-05.md` recording the restructure and its reasoning.
  - Doc-integrity gate (`node scripts/gate-doc-integrity.mjs`) and ticket-uniqueness gate (`node scripts/gate-ticket-uniqueness.mjs`) run; both must PASS (exit 0).
- Out of scope / non-goals:
  - No renumbering or renaming of TKT-311/312/313/314 files (lettered subticket convention exists in repo, but renaming landed files breaks inbound Refs links from mockups and spec; recorded as a Decision-log row below).
  - No edit to any mockup HTML file, any spec section, any child AC box, or any existing Decision-log row in TKT-311–314.
  - No production code, route, component, or API change in `apps/`.
  - No ticking of child ACs and no child Status change — child close-outs remain with their own QA/lead owners.
- Scope boundary vs consumed interfaces: this ticket consumes the four child tickets and the spec as read-only records. This ticket's half: the family structure (parent + slice map + index/spec pointers). The children's half: per-slice scope, ACs, and close bars. Nothing here fixes a page design, field name, or validation rule — any future page is designed in its own slice ticket, and this parent only tracks it.

## Implementation details

- File naming: `TKT-316-<short-slug>`, continuing the repo's numeric convention; the four children keep their landed numeric filenames (see Decision log for why no lettered rename).
- Decomposition table (the parent's load-bearing map; landing commit SHAs are appended here per the template's TRACKING rule):

| Slice | Child ticket | Pages (files in `docs/design/tenant-admin-onboard/`) | Status | Landing commits |
| ----- | ------------ | ----------------------------------------------------- | ------ | --------------- |
| 1 | [TKT-311](TKT-311-tenant-admin-onboard-mockups.md) | `tenant-admin-onboard-welcome.html`, `tenant-admin-onboard-organization.html`, `tenant-admin-onboard-team.html`, `tenant-admin-onboard-billing.html`, `tenant-admin-onboard-settings.html`, `tenant-admin-onboard-complete.html` + `tenant-admin-onboard-spec.md` (created) | done | (child-owned; see child Audit) |
| 2 | [TKT-312](TKT-312-tenant-admin-integrations-mockups.md) | `tenant-admin-onboard-integrations.html`, `tenant-admin-onboard-integrations-stripe.html`, `tenant-admin-onboard-integrations-calendar.html`, `tenant-admin-onboard-integrations-generic.html` + spec extension | done | (child-owned; see child Audit) |
| 3 | [TKT-313](TKT-313-tenant-admin-branding-stubs-mockups.md) | `tenant-admin-onboard-branding.html`, `tenant-admin-onboard-certifications.html`, `tenant-admin-onboard-public-directory.html`, `tenant-admin-onboard-consent.html`, `tenant-admin-onboard-dashboard.html` (stub origin) + spec extension | done | (child-owned; see child Audit) |
| 4 | [TKT-314](TKT-314-tenant-admin-dashboard-dummy-mockup.md) | `tenant-admin-onboard-dashboard.html` redesigned in place (same path) + spec extension | done | (child-owned; see child Audit) |

Build-slice map (appended 2026-11-05; build children of this parent, mirroring the mockup decomposition):

| Build slice | Child ticket | Mockup slice source | Production surface (`apps/admin`) | Status | Landing commits |
| ----------- | ------------ | ------------------- | --------------------------------- | ------ | --------------- |
| A | [TKT-316a](TKT-316a-tenant-admin-onboard-core-build.md) | [TKT-311](TKT-311-tenant-admin-onboard-mockups.md) | `src/app/tenant-onboard/{welcome,organization,team,billing,settings,complete}/page.tsx` + middleware gate | done | a03e475d5 (slice), 2aa692ec3 (testing), f4694b97c (QA), e82d48592 (code review), 032429357 (prod-exercise evidence); close: this commit |
| B | [TKT-316b](TKT-316b-tenant-admin-integrations-build.md) | [TKT-312](TKT-312-tenant-admin-integrations-mockups.md) | `src/app/tenant-onboard/integrations/{page,stripe,calendar,generic}.tsx` (config UI only, stubbed) | done | 102f9cae0 (slice), b89e6361b (zustand splice, ADR-034 D1), 1fe9cf6c2 (session record); close: this commit |
| C | [TKT-316c](TKT-316c-tenant-admin-branding-cert-directory-build.md) | [TKT-313](TKT-313-tenant-admin-branding-stubs-mockups.md) (branding/certifications/public-directory) | `src/app/tenant-onboard/{branding,certifications,public-directory}/page.tsx` (logo preview-only, verify-marked certs, opt-in default off) | done | 6e7c11c07 (slice), fdd42ed8c (specs), af6553a59 (implementer evidence); close: this commit |
| D | [TKT-316d](TKT-316d-tenant-admin-consent-dashboard-build.md) | [TKT-313](TKT-313-tenant-admin-branding-stubs-mockups.md) (consent/dashboard stubs) + [TKT-314](TKT-314-tenant-admin-dashboard-dummy-mockup.md) | `src/app/tenant-onboard/{consent,dashboard}/page.tsx` (consent stub disabled; dashboard shell, static mock data labeled) | done | 88f85cd4 (consent slice), 06dc9744 (dashboard + spec); close: this commit |
| E | [TKT-316e](TKT-316e-tenant-admin-booking-fee-stub.md) | [TKT-316e](TKT-316e-tenant-admin-booking-fee-stub.md) | `src/app/tenant-onboard/fees/page.tsx` (booking-fee stub; instance store; flips to live in TKT-316f) | done | bca7535e2 (slice), e81e1e8f (QA-verdict + AC ticks); close: this commit |
| F | [TKT-316f](TKT-316f-booking-fee-schema-and-live.md) | [TKT-316e](TKT-316e-tenant-admin-booking-fee-stub.md) | `apps/core/internal/models/public.go` (`Tenant.fee_application/fee_kind/fee_value`) + migration + `service.go`/contract + `tenant.proto` (PatchTenantRequest::fee_*) + `ops` forward + `merge` fee flip in `fees/page.tsx` | draft | (child-owned; see child Audit) |
| G | [TKT-316g](TKT-316g-first-admin-payment-credentialing.md) | [TKT-316a](TKT-316a-tenant-admin-onboard-core-build.md) | `apps/admin/src/app/tenant-onboard/payment/page.tsx` + `createPaymentSetupIntent`/`savePaymentMethod` (ops + core gRPC) + `public.tenants.payment_method_id` + ADR-041 D9 first_admin row | draft | (child-owned; see child Audit) |
| H | [TKT-316h](TKT-316h-saas-connect-subscriptions.md) | [TKT-316f](TKT-316f-booking-fee-schema-and-live.md) | `apps/core/internal/models/public.go` widen (`subscription_id`/`connect_account_id`/`connect_status`) + migration + `SaaSBillingService` + admin wiring on billing page + Transit `csprng-saas-connect` | draft | (child-owned; see child Audit) |
| I | [TKT-316i](TKT-316i-stripe-webhooks-endpoint-lifecycle.md) | [TKT-316h](TKT-316h-saas-connect-subscriptions.md) | `apps/core/internal/models/public.go` + `public.webhook_endpoints` model + migration + `/api/v1/webhooks/stripe/<whp_uuid>` ingress + event.id dedup ledger | draft | (child-owned; see child Audit) |
| J | [TKT-316j](TKT-316j-stripe-port-wiring.md) | [TKT-156b](TKT-156b-stripe-adapter-live.md) (universal adapter) + [TKT-316i](TKT-316i-stripe-webhooks-endpoint-lifecycle.md) (ingress seam) | `apps/core/internal/server/` composition root (or as measured at pre-flight) + `apps/core/internal/booking/` injection | draft | (child-owned; see child Audit) |

- Family facts the decomposition rests on (verified, not assumed): 15 `tenant-admin-onboard-*.html` files exist, all in `docs/design/tenant-admin-onboard/` (not the frozen `docs/design/onboarding/`); the spec exists at `tenant-admin-onboard-spec.md`; all four children are `open` / P3 / design+frontend.
- Child re-parenting is by ADDITION ONLY: exactly one new Decision-log row appended at the end of each child's existing table, naming TKT-316 and the child's slice role. The row is the last row of the table; no blank line is introduced inside any table (gate D1) and every row keeps the table's 4-cell shape (gate D2).
- Index surgery is additive to cells, not structural: the parent row is appended where its number sorts with the 311–315 block; each child row's Title cell gains a ` (child of TKT-316)` suffix. The suffix keeps exactly one `TKT-NNN` occurrence per child row, so child AC bars of the form `grep -c "TKT-311" docs/tickets/README.md` → `1` stay true, and the parent row's Title deliberately avoids naming any child number for the same reason.
- Spec surgery is a single appended section at the end of the spec naming TKT-316 and the four slices; no existing spec section is edited.
- Future-addition rule (the point of the restructure): a new page in this family is added as a new child slice of THIS parent (or inside an existing slice), with its own ACs and one index row — never as a new top-level ticket, and never by appending ACs to a child whose count bars would then fail.

| 2026-11-14 | **The port-family ruling (2026-11-14) — Stripe calls ride the adapter family; per-module ports, one shared fail-closed core, incremental per consuming lane** | User ruling 2026-11-14, in-session: *"ok adopt split"* and *"(a) in family (summary) + ADR = detailed"* and *"we do it incrementally as you suggested"*. Reasoning: the SDK ships transport courtesy (`MaxNetworkRetries` knob — pinned to 0 — plus client/transport/context/telemetry seams), while the corpus's resilience spine (retry classification, `Retry-After` wall-clock floor, breaker, retry×breaker accounting, PAN rejection, mismatch refusal, no-PII discipline, fail-closed construction, account-matrix bleed prevention) is ours and must never be re-derived per lane nor per port. Resolution recorded in full in `docs/adr/ADR-047-stripe-port-family.md` (cut 2026-11-14, Status `proposed`): the deposit port stays byte-frozen at five methods; sibling ports per surface enter the family only at a consuming lane's dispatch — credentialing port at TKT-316g's dispatch, subscription port at TKT-316h's dispatch; `IngestWebhook` stays in the deposit port; the shared fail-closed core is implemented once and consumed by all ports, never forked; no speculative extension lands before its lane dispatches. | One universal port grown to N methods (rejected — voids the 156a/156b five-method pin set, vocabulary incoherence); per-module ports with no shared core (rejected — N drift implementations); direct stripe-go per lane (rejected — ad-hoc custody, ADR-008 drift); speculative family cut now (rejected — both consumers are `draft`; ADR-047 + this row are the binding pieces for now) |

## Plan

1. Read `docs/house-rules.md`, `docs/dos-and-donts.md`, `docs/tickets/README.md`, `docs/tickets/TEMPLATE.md`, all four child tickets, and the spec; verify TKT-316 is free and gates baseline (`node scripts/gate-ticket-uniqueness.mjs` → PASS; session stamp gates → PASS).
2. Cut this parent ticket from `docs/tickets/TEMPLATE.md` with the decomposition table, family-wide mechanical ACs, and Decision log below.
3. Append one re-parenting Decision-log row to each of TKT-311, TKT-312, TKT-313, TKT-314 (addition only; existing rows, AC boxes, and Status untouched).
4. Update `docs/tickets/README.md` (parent row + child-of suffixes on the four child rows) and append the family/ticket-map section to the spec.
5. Append the session section to `docs/sessions/2026-11-05.md` (stamp gates re-run immediately before appending); run `node scripts/gate-doc-integrity.mjs` and `node scripts/gate-ticket-uniqueness.mjs` — both must PASS (exit 0).
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped checks — family file existence, child↔parent cross-reference greps, index-row greps, and the doc-integrity gate (`node scripts/gate-doc-integrity.mjs`) — and **have the team lead perform the code review** — for this docs-only restructure the review grades the ticket's implementation-detail quality (house scale, B− floor) rather than shipped code; grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit. Parent closes only when the four child slices have closed (or defer explicitly with follow-ups).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-05 | New parent ticket TKT-316, with TKT-311–314 re-parented as child slices by appended Decision-log rows — not replaced, closed, or superseded | User correction 2026-11-05 (binding): the family should have been one parent decomposed into page slices so future additions extend the family instead of spawning new top-level tickets. Append-only rules forbid rewriting the children's ACs or Decision logs, and closing/superseding landed, still-open tickets would orphan their ACs and mockup Refs lines; re-parenting by addition preserves every child's own close bar while giving the family a single governor. | Closing TKT-311–314 as `superseded` and cutting four fresh child tickets (rejected: destroys four live close bars and their evidence for zero gain; the slices' scopes are exactly what the children already are). Folding everything into TKT-311 alone (rejected: TKT-311 AC3–AC6 hardcode 6 files; a 15-file family on that ticket stays incoherent). |
| 2026-11-05 | No renumbering to the lettered subticket convention (TKT-316a–d); children keep their landed filenames | The template prefers lettered children, but TKT-311–314 already landed with inbound references: every mockup's Refs line, the spec's extension sections, the two inter-child Decision-log pointers, and the index links all name the numeric files. Renaming landed files breaks those links and violates append-only records that cite them; the parent-child relationship is fully expressed by this decomposition table, the child Decision-log rows, the index suffixes, and the spec map — the lettering would add nothing but broken links. | Renaming to TKT-316a–d (rejected: breaks landed Refs/AC greps in 15 mockups + spec + inter-child rows; a re-link sweep across append-only records is exactly what append-only forbids). |
| 2026-11-05 | Priority P6 (record correctness) | This ticket changes no runtime behaviour; it repairs the family record so the ticket/doc trail is trustworthy — the P6 definition. The child slices keep their own P3. | P3 (rejected: nothing here builds product surface; priority must not inflate a bookkeeping restructure above live work) or P10 (rejected: the family is a live, user-corrected structure, not parked work). |
| 2026-11-05 | Parent Status `open`, not `in-progress` or `done` | The decomposition is cut and the re-parenting lands in this slice, but the parent's close bar is defined over the children closing — and all four children are still `open` with unticked ACs. `open` states that honestly; the parent follows the children per the template's parent-follows-children rule and flips as slices land. | `in-progress` (rejected: no child has landed a green slice under this parent yet; claiming it would misstate the lifecycle). `draft` (rejected: scope, ACs, and decomposition are settled in this cut). |
| 2026-11-05 | Four BUILD slices cut as children of this parent: TKT-316a (Slice A core pages), TKT-316b (Slice B integrations), TKT-316c (Slice C branding/certifications/public-directory), TKT-316d (Slice D consent stub + dashboard shell) — appended here and in the build-slice map below; no existing row, AC, or Status in this ticket or any child is rewritten | User direction 2026-11-05 (binding): build work must be cut as child slices OF TKT-316, not new top-level families, each naming this parent and its mockup slice(s) as source. The four build slices mirror the mockup decomposition 1:1 (A←TKT-311, B←TKT-312, C+D←TKT-313, D also←TKT-314), so the family now governs both its design children (TKT-311–314) and its build children (TKT-316a–d) from one parent. Per the binding user correction in the same session, the build slices use the lettered subticket convention TKT-316a–d (see the superseding row below), not new top-level numbers. | New top-level family (rejected: explicitly forbidden by the binding direction; repeats the defect this parent was created to correct). Folding build into TKT-311–314 (rejected: those tickets are design-only with count-based ACs; append-only rules forbid rewriting them and a design ticket cannot close a build). Lettered children TKT-316a–d (rejected: the 2026-11-05 direction says next free TKT numbers, and the numeric convention matches TKT-311–316). |
| 2026-11-05 | SUPERSEDES the numbering rationale in the build-slice row above: build children are lettered subtickets TKT-316a, TKT-316b, TKT-316c, TKT-316d (files `TKT-316a-tenant-admin-onboard-core-build.md` etc.) — no TKT-317+ top-level numbers exist for this family | Binding user correction 2026-11-05 (course correction, same session): build slices are children of TKT-316 and share its number, using the repo lettered-subticket convention (lettered subtickets share the parent numeric ID by design; `gate-ticket-uniqueness.mjs` excludes lettered subtickets). The initially cut numeric files were removed/replaced in the same commit, so the final tree contains only TKT-316a–d. This supersedes only the numbering rationale of the build-slice row above and the earlier TKT-311–314 no-rename row's lettered-rejection reasoning as applied to NEW build children (that row still governs the landed design children TKT-311–314, which keep their filenames). | New top-level numbers TKT-317–320 (rejected: the correction is explicit — do not cut new top-level numbers for this family; lettered children share the parent ID and are excluded from the uniqueness gate by design). |
| 2026-11-12 | Two new children cut for the booking-fee slice, per user directive 2026-11-12: TKT-316e (UI shell — /tenant-onboard/fees page, stub until backend lands) and TKT-316f (schema + migration + contract widen + admin-client widen + stub-to-live flip) — siblings A–D-mapped to one build lane and to backend respectively | User ruling 2026-11-12: booking-fee configuration page with application mode (commission vs surcharge) and value kind (percent vs fixed); the page shows stubs honestly until the schema/contract serves it | Cutting bare UI now with nothing behind it (rejected: fabricated persistence risk); folding the backend into TKT-277d frozen contract scope (rejected: the frozen contract owner is TKT-277d) |
| 2026-11-12 | Three more lettered children cut for the SaaS-billing/payment-credentialing lane, per user directive 2026-11-12 and ADR-041 D9/D12 re-check: TKT-316g (first_admin payment credentialing), TKT-316h (Stripe Connect SaaS subscriptions lane), TKT-316i (Stripe Webhooks lane) — each a D12 initial-integration (or the D9 first_admin row) paired ticket | ADR-041 re-grep surfaced the initial-5 + D9 payment step as pinned-but-uncut; the user directed the slices cut under lettered namespaces of TKT-316 per the established family pattern | Top-level family (rejected: binding ADR-041 D12 + the same binding user directive that governs the 316 family) |
| 2026-11-14 | Slice J cut: TKT-316j (Stripe Port wiring — composition-root construction of per-account `NewStripePort(Credentials)` instances for both lanes: tenant-MoR marketplace destination charges + platform-MoR SaaS lane; booking-saga refund-seam injection; SaaS-lane platform-instance construction point + consumer contract for TKT-316h; `IngestWebhook` construction for TKT-316i; dev opt-in testmode venue) — appended to the build-slice map as row J; index row appended; no existing row renumbered | User ruling 2026-11-14: the wiring slice cuts under TKT-316, not a new top-level family. TKT-156b landed the universal adapter 2026-11-14 with no call site at HEAD (saga constructed without `WithPaymentPort` at `internal/server/booking_wiring.go:134`; saga fails closed `ErrRefundPortUnavailable`, `internal/booking/saga.go:423`); its `## Deferred` (v) live testmode round-trip evidence was deferred post-close by user ruling 2026-11-14 (option (a)) because no authorize-driving lane exists at HEAD — the wiring ticket is where the runtime construction seam lands. Cut by the project-manager agent; Agents-in-lifecycle in the child names project-manager as cutter (no invented attribution); pre-flight halves (security + backend-lead) gate any dispatch; the user's dispatch ruling gates the build | New top-level ticket (rejected: binding user ruling 2026-11-14 — this family governs the money lane); folding the wiring into TKT-316h (rejected: 316h owns SaaS lifecycle; the shared construction seam is not SaaS's alone); folding into TKT-316i (rejected: 316i owns ingress transport; construction is the composition root's); cutting after 316i (rejected: 316i consumes this seam's instances; the wiring is its prerequisite, not its child) |

## Acceptance criteria

- [ ] AC1 — Ticket structure: `test -f docs/tickets/TKT-316-tenant-admin-onboard-mockup-family.md && grep -c "^<!-- Structure: docs/tickets/TEMPLATE.md" docs/tickets/TKT-316-tenant-admin-onboard-mockup-family.md` prints `1` and `grep -c '\*\*Priority:\*\* P6' docs/tickets/TKT-316-tenant-admin-onboard-mockup-family.md` prints `1`.
- [ ] AC2 — Family files exist: `ls docs/design/tenant-admin-onboard/tenant-admin-onboard-*.html | wc -l` prints `15` and `test -f docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md && echo spec-ok` prints `spec-ok`.
- [ ] AC3 — Decomposition table complete: `grep -c "TKT-311" docs/tickets/TKT-316-tenant-admin-onboard-mockup-family.md` prints `>= 1`, and the same grep for `TKT-312`, `TKT-313`, `TKT-314` each prints `>= 1`.
- [ ] AC4 — Children re-parented by addition: `grep -c "TKT-316" docs/tickets/TKT-311-tenant-admin-onboard-mockups.md` prints `>= 1`, and the same grep for each of `TKT-312-tenant-admin-integrations-mockups.md`, `TKT-313-tenant-admin-branding-stubs-mockups.md`, `TKT-314-tenant-admin-dashboard-dummy-mockup.md` prints `>= 1`.
- [ ] AC5 — Child records untouched: `grep -c "^- \[ \]" docs/tickets/TKT-311-tenant-admin-onboard-mockups.md` prints `9`, `grep -c "^- \[ \]" docs/tickets/TKT-312-tenant-admin-integrations-mockups.md` prints `11`, `grep -c "^- \[ \]" docs/tickets/TKT-313-tenant-admin-branding-stubs-mockups.md` prints `11`, `grep -c "^- \[ \]" docs/tickets/TKT-314-tenant-admin-dashboard-dummy-mockup.md` prints `10`.
- [ ] AC6 — Index rows: `grep -c "TKT-316" docs/tickets/README.md` prints `>= 1`; `grep -c "TKT-311" docs/tickets/README.md` prints `1`, `grep -c "TKT-312" docs/tickets/README.md` prints `1`, `grep -c "TKT-313" docs/tickets/README.md` prints `1`, `grep -c "TKT-314" docs/tickets/README.md` prints `1`.
- [ ] AC7 — Spec family map present: `grep -c "TKT-316" docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` prints `>= 1`.
- [ ] AC8 — No production code: this ticket's commit touches no path under `apps/`: `git show --name-only --format= HEAD | grep -c "^apps/" || true` prints `0` on the landing commit.
- [ ] AC9 — Doc-integrity gate green: `node scripts/gate-doc-integrity.mjs --quiet` exits `0` with `REGRESSION 0` (HISTORICAL-DISCLOSED counts are reported, never rewritten).
- [ ] AC10 — Ticket uniqueness green: `node scripts/gate-ticket-uniqueness.mjs` exits `0` with `0 duplicates`.

## Verification

```bash
test -f docs/tickets/TKT-316-tenant-admin-onboard-mockup-family.md && grep -c "Structure: docs/tickets/TEMPLATE.md" docs/tickets/TKT-316-tenant-admin-onboard-mockup-family.md  → 1
ls docs/design/tenant-admin-onboard/tenant-admin-onboard-*.html | wc -l  → 15
grep -c "TKT-316" docs/tickets/TKT-311-tenant-admin-onboard-mockups.md  → >= 1
grep -c "TKT-316" docs/tickets/TKT-312-tenant-admin-integrations-mockups.md  → >= 1
grep -c "TKT-316" docs/tickets/TKT-313-tenant-admin-branding-stubs-mockups.md  → >= 1
grep -c "TKT-316" docs/tickets/TKT-314-tenant-admin-dashboard-dummy-mockup.md  → >= 1
grep -c "TKT-311" docs/tickets/README.md  → 1
grep -c "TKT-316" docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md  → >= 1
node scripts/gate-doc-integrity.mjs --quiet  → exit 0, REGRESSION 0
node scripts/gate-ticket-uniqueness.mjs  → exit 0
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- The children's count-based ACs (TKT-311 expecting 6 files, TKT-312 expecting 4, TKT-313 expecting 5) predate the full 15-file family; they are not rewritten (append-only). Their close-outs should cite this parent's decomposition table as the family record — the same handoff the children already record for each other.
- Future pages added to the family must be cut as slices of THIS parent; a lane that cuts a new top-level ticket for a family page repeats the exact defect this restructure corrects.
- The parent ticket does not close until the four child slices close (or defer explicitly with follow-ups); its own end-to-end bar is the family-wide file/index/gate state, not any single slice's ACs.

## Files touched (TKT-316)

- `docs/tickets/TKT-316-tenant-admin-onboard-mockup-family.md` — this parent ticket (created).
- `docs/tickets/TKT-311-tenant-admin-onboard-mockups.md` — one appended Decision-log row (append-only).
- `docs/tickets/TKT-312-tenant-admin-integrations-mockups.md` — one appended Decision-log row (append-only).
- `docs/tickets/TKT-313-tenant-admin-branding-stubs-mockups.md` — one appended Decision-log row (append-only).
- `docs/tickets/TKT-314-tenant-admin-dashboard-dummy-mockup.md` — one appended Decision-log row (append-only).
- `docs/tickets/README.md` — one parent index row + child-of suffixes on the four child rows.
- `docs/design/tenant-admin-onboard/tenant-admin-onboard-spec.md` — appended family/ticket-map section.
- `docs/sessions/2026-11-05.md` — appended session section (append-only).
- `docs/tickets/TKT-316a-tenant-admin-onboard-core-build.md` — build Slice A child (created 2026-11-05, appended to this ticket's records by addition).
- `docs/tickets/TKT-316b-tenant-admin-integrations-build.md` — build Slice B child (created 2026-11-05, appended by addition).
- `docs/tickets/TKT-316c-tenant-admin-branding-cert-directory-build.md` — build Slice C child (created 2026-11-05, appended by addition).
- `docs/tickets/TKT-316d-tenant-admin-consent-dashboard-build.md` — build Slice D child (created 2026-11-05, appended by addition).
