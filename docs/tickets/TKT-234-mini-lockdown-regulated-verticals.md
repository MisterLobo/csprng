# Ticket: Mini-lockdown lifecycle for regulated verticals (parent)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, database
- **Status:** draft
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (author/cutter); backend-lead (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-10-06
- **Linked sessions:** `docs/sessions/2026-10-06.md`
- **Parent:** none (this IS the parent; phase children cut per the phase map below, one lane each)
- **Related:** [TKT-103](TKT-103-vertical-policy-approval.md), [TKT-103a](TKT-103a-policy-core.md), [TKT-103b](TKT-103b-console-inbox.md), [TKT-180](TKT-180-retention-lifecycle-owner.md), [TKT-188](TKT-188-booking-crud-saga.md), [TKT-144](TKT-144-booking-notification-channel.md), [TKT-151](TKT-151-notification-transport-build.md), [TKT-229](TKT-229-notification-subsystem-adr.md)

## Goal

Regulated verticals run a recorded certification lifecycle: providers enter invite-only and prove verification with evidence docs, tenants prove accreditation the same way, both-met earns a Truly Certified marketplace presence, and lapsed evidence degrades gracefully through expiry enforcement, dormancy mini-lockdown, and finally suspension — with every duration owned and pinned before build, and destructive steps gated on a legal ruling.

## Background / context

The Supervisor scanned the corpus on 2026-10-06 and proved `lockdown` occurs nowhere in the repo
(commit `0774f31`, session section `2026-10-06T09:47:10+08:00` — zero hits, not a recorded concept),
then confirmed the discussion was unrecorded and left a standing offer: summarize the proposal and it
gets recorded as a ticket plus session note, or an ADR if it is a design decision
(commit `0b72444`, section `2026-10-06T09:55:10+08:00`). The user then supplied the proposal; it is the
authoritative source for this ticket's content and is recorded below, not silently adopted.

The proposal, verbatim in substance:

- Regulated verticals are invite-only: providers are invited by the Tenant.
- Each provider must prove verification (upload license, certifications, evidence docs). The Tenant must
  also prove accreditation (same evidence process). Both met = the tenant becomes Truly Certified;
  certs and badges show in the marketplace footer. Otherwise the tenant cannot operate a marketplace
  at all, and its status is PENDING.
- The platform runs a periodic expiry scan of evidence docs; on detection the tenant is notified
  immediately.
- Expired provider license: the provider must remedy, or becomes unbookable plus hidden from search;
  existing bookings continue.
- Expired tenant certs: a notice is displayed to clients; the client entrypoint is closed, and existing
  clients cannot book new sessions.
- An evaluation window of set duration runs; no action inside it = the tenant is treated as dormant.
  Dormant triggers mini-lockdown: no new bookings for existing providers and clients, footer
  cert and badge hidden, new client enrollment barred.
- Lockdown not lifted within a set time = suspension: providers off-boarded, customer data deleted.

This ticket is the parent scope map. It decides the lifecycle states and the phase order; it does NOT
pin durations, and it does NOT implement anything — build slices are cut as phase children.

## Scope

- In scope:
  - The lifecycle state vocabulary: PENDING vs Truly Certified tenant status, per-provider verification
    state, expired, dormant (mini-lockdown), suspended — composed with, never forked from,
    [TKT-103a](TKT-103a-policy-core.md)'s tenant-scoped verification state machine.
  - The phase map below (Phase 0 evidence intake plus status model, Phase 1 expiry scan plus
    notifications, Phase 2 enforcement gates, Phase 3 dormancy, lockdown, suspension).
  - The durations table: every duration and cadence named as UNPINNED with the owner who must pin it.
  - The two verify gates that must resolve before their phases build: deletion-on-suspension vs
    retention law (legal), and bookings-continue under an expired license (product plus security).
- Out of scope / non-goals:
  - Implementation. Each phase builds in its own scoped child ticket (one lane, one close bar); this
    parent closes only when its children close plus its own end-to-end walkthrough.
  - Pinning any duration here. Numbers live with their owners (see table); this ticket invents none.
  - Re-deciding [TKT-103](TKT-103-vertical-policy-approval.md)'s 2026-10-05 rulings (uniform onboarding,
    verification required by default for regulated verticals, bookable never self-asserted). This
    lifecycle sits on top of them.
  - Real SMTP or vendor email (per [TKT-103](TKT-103-vertical-policy-approval.md) scope, unchanged).
  - Search-ranking or discovery-surface implementation. Hiding unbookable providers from search is
    stated here as a read-path predicate; the owning surfaces implement it.

## Durations and cadences (all UNPINNED — owners named, values never invented here)

| # | Value | Owner to pin |
| --- | --- | --- |
| D1 | Evidence-expiry scan cadence — UNPINNED | product (backend-lead advises on scan cost) |
| D2 | Expiry-detection-to-tenant-notification latency ("immediately") — UNPINNED | product (transport reality via [TKT-229](TKT-229-notification-subsystem-adr.md) and [TKT-151](TKT-151-notification-transport-build.md)) |
| D3 | Evaluation-window duration before dormant — UNPINNED | product |
| D4 | Lockdown grace period before suspension — UNPINNED | product |
| D5 | Suspension data-deletion window and attestation — UNPINNED | legal via product, composed with [TKT-180](TKT-180-retention-lifecycle-owner.md) and [TKT-146](TKT-146-booking-retention-matrix.md) |

No phase builds until its durations are pinned by the named owner in that child ticket's decision log.

## Dependencies

Genuine gates (close bars that must land or rule before the named phase builds):

- [TKT-103a](TKT-103a-policy-core.md) (open) — the typed evidence model and tenant-scoped verification
  state machine. Phase 0 composes with its vocabulary; a second PENDING-or-Certified machine forked
  here would be a defect, not a feature. Gate for Phase 0.
- [TKT-188](TKT-188-booking-crud-saga.md) (in-progress) — the booking path that owns bookability
  refusal and saga timers. Phase 2 and Phase 3 booking gates (unbookable, no-new-bookings,
  existing-bookings-continue) land in that path. Gate for Phases 2 and 3.
- [TKT-180](TKT-180-retention-lifecycle-owner.md) (open) plus [TKT-146](TKT-146-booking-retention-matrix.md)
  (in-progress) — the lifecycle deleter, tombstone, and retention-window semantics that suspension's
  customer-data deletion must compose with, plus the legal ruling on deletion itself. Gate for Phase 3.
- [TKT-144](TKT-144-booking-notification-channel.md) (draft) and
  [TKT-151](TKT-151-notification-transport-build.md) (draft), under
  [TKT-229](TKT-229-notification-subsystem-adr.md) (draft ADR-030) — the pinned transport that Phase 1
  expiry, dormancy, and lockdown notices send through. Gate for Phase 1.

Neighbors (coordination, not gates — named handoffs with owners, never inside an AC box):

- [TKT-106](TKT-106-search-pipeline-implementation.md) family plus TKT-051 (draft) — the
  hide-unbookable-from-search predicate is stated here and owned there, per the contract-rule pattern
  in [TKT-103](TKT-103-vertical-policy-approval.md)'s decision log (visibility belongs to discovery).
- [TKT-103b](TKT-103b-console-inbox.md) (open) — the tenant-admin console that will surface expiry and
  dormancy notices alongside the verification queue. Owner: frontend-dev.
- [TKT-155b](TKT-155b-consumer-booking-ux.md) (draft) — the consumer surface that will render the
  expired-tenant-cert client notice. Owner: frontend lane when cut.
- [TKT-093](TKT-093-marketplace-settlement-model.md) (done) — payable gating already inherits the
  bookability refusal per [TKT-103](TKT-103-vertical-policy-approval.md); no new settlement gate here.

## Plan

1. Phase 0 — evidence intake plus status model (child ticket): provider license, certification, and
   evidence-doc upload; tenant accreditation through the same evidence process; PENDING vs Truly
   Certified tenant status; footer cert and badge display contract (server-derived, never
   self-asserted). Composes with [TKT-103a](TKT-103a-policy-core.md); D-table untouched (no cadence).
2. Phase 1 — expiry scan plus notifications (child ticket): periodic evidence-expiry scan at pinned D1;
   immediate tenant notification at pinned D2 through the [TKT-144](TKT-144-booking-notification-channel.md) /
   [TKT-151](TKT-151-notification-transport-build.md) transport. D1 plus D2 pinned by product in the
   child decision log before build.
3. Phase 2 — enforcement gates (child ticket): expired provider license leads to unbookable plus
   hidden-from-search with existing bookings continuing (product plus security verify recorded first);
   expired tenant certs lead to client notice, closed client entrypoint, no new sessions for existing
   clients; PENDING tenants cannot operate a marketplace. Lands in the
   [TKT-188](TKT-188-booking-crud-saga.md) booking path and the discovery read path.
4. Phase 3 — dormancy, mini-lockdown, suspension (child ticket): evaluation window at pinned D3 with
   no action leading to dormant; dormant triggers mini-lockdown (no new bookings for existing
   providers and clients, footer cert and badge hidden, new client enrollment barred); lockdown
   unlifted within pinned D4 leads to suspension (providers off-boarded, customer data deleted per
   pinned D5 and the legal ruling, composed with [TKT-180](TKT-180-retention-lifecycle-owner.md)).
5. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage
   (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static
   analysis (`go vet ./...`); record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from
   `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same
   commit.

Children run in phase order (each phase's states are the next phase's precondition); order constrains
START, never CLOSE, per the sub-ticket execution rule. One lane per child, one close bar each.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-06 | Cut this ticket to record the user's mini-lockdown proposal as the parent scope map | The Supervisor's standing offer (session section 2026-10-06T09:55:10+08:00) promised exactly this once the user supplied the content, and the prior scan (section 2026-10-06T09:47:10+08:00) proved the concept exists nowhere in the repo — so recording it as a ticket with the proposal as authoritative source is the honest fulfillment, and silent adoption without a ticket would repeat the gap the scan found | Leaving it as session prose only (rejected: undiscoverable by ticket-driven lanes, and the scan verdict explicitly asked for a ticket plus a session note or an ADR); writing it as an ADR now (rejected: the lifecycle needs product-pinned durations and a legal ruling first, so it is not yet decision-ready — an ADR pre-decision would assert what is still UNPINNED) |
| 2026-10-06 | Priority P3 | The README scale's P3 band is enabling work on an accepted decision, and its parenthetical names a user directive as exactly such a decision — the user's supplied proposal is that directive, and this ticket builds the phase map downstream slices will implement while nothing is currently broken, which rules out the P0 to P2 bands | P9 speculative or discovery (rejected: the lifecycle itself is decided by the user directive — only durations and two verify gates are open, and those are named follow-ups with owners, not the ticket's output); P4 hardening (rejected: no ruled control exists yet to harden — the scan proved zero prior art, so this is new behavior, not an unenforced existing control); P0 to P2 (rejected: no live breach, no wrong answers on a live path, no data-integrity risk in landed code) |
| 2026-10-06 | Parent map only — no implementation, no pinned durations, phase children to be cut | One ticket is one lane with one close bar, and four phases across evidence intake, scanning, booking gates, and deletion-backed suspension cannot share a close bar without making every lane wait on the legal ruling Phase 3 needs; durations stay UNPINNED with named owners because inventing numbers here would launder guesses into the build | A single build ticket for the whole lifecycle (rejected: couples Phase 0 intake to the Phase 3 legal ruling and blocks everything on the slowest answer); pinning durations now for speed (rejected: only product and legal can assert those values, and an unpinned value committed as a number is exactly the hallucinated-constant failure the fast-lane minimums exist to stop) |
| 2026-10-06 | Suspension deletion and bookings-continue ship as verify gates, not as asserted behavior | Deleting customer data on suspension collides with retention law, which only legal can rule on per the compliance-readiness stance that product and legal alone assert compliance; letting existing bookings continue under an expired license keeps serving users under lapsed authority, which only product plus security can accept — asserting either here would claim an authority this ticket does not hold | Asserting deletion as specified (rejected: a data-destruction semantic without a legal ruling risks unlawful deletion, and [TKT-180](TKT-180-retention-lifecycle-owner.md) owns the deleter contract this must compose with); asserting bookings-continue as specified (rejected: servicing bookings under an expired license is a liability call, not a lifecycle-mechanical one) |
| 2026-10-06 | User ruling 2026-10-06 (uniform by default but tenant can close the self-serve path): uniform onboarding default STANDS, [TKT-103](TKT-103-vertical-policy-approval.md):53 preserved with no reopen; a tenant B2 admin may close the self-serve intake for their own tenancy, aligning with [TKT-103](TKT-103-vertical-policy-approval.md):19,29 invites-by-tenant-B2-admin; the prior reopens-user-closed-decision conflict framing is superseded-by-scoping by this row | The platform keeps one default path so the vertical difference stays data the engine reads rather than a branch it takes, and the restriction becomes the tenant's own choice and responsibility — so the uninvited-provider exclusion concern is tenant-scoped, not platform policy | Reopening [TKT-103](TKT-103-vertical-policy-approval.md):53 to make invite-only the platform default (rejected: reimposes vertical-branching join and excludes legitimately licensed but uninvited providers at platform scope for no safety gain evidence-gating does not already give); forbidding tenants from closing self-serve (rejected: removes a legitimate per-tenancy posture control the TKT-103 invite capability already places with B2 admins) |
| 2026-10-06 | User ruling 2026-10-06 (maybe set due date for accreditation): provisional operation adopted as working direction (product option a) — new tenants operate provisionally with accreditation due by a pinned due date, and missing it moves them to restricted, not to retroactive shutdown; the user's maybe is recorded honestly, so the accreditation due-date DURATION IS STILL UNPINNED, kept in the pin list with owner product and the user to pin, and no number is invented here | A dated provisional window unblocks the bootstrap paradox (no marketplace without accreditation, no accreditation pressure without operation) while keeping a real enforcement edge, and pinning the duration with its owner instead of inventing it here keeps the number an asserted product value rather than a laundered guess | Hard block on operation until accreditation is complete (rejected: reinstates the bootstrap paradox this direction exists to resolve); open-ended provisional operation with no due date (rejected: a window with no edge is permission without enforcement, and Phase 3 dormancy would have no trigger to compose with) |
| 2026-10-06 | User ruling 2026-10-06 (bookings continue because they are already paid/settled — or do you want do refund the client without reason or alternative schedule): paid/settled bookings continue post-expiry to completion, scoped as CONFIRMED plus payment captured/settled only; HELD/unpaid bookings, any booking created after expiry detection, and future legs of a recurring series do NOT proceed, with series handling flagged verify (owner product); the legal-liability question NARROWS but stays open as verify (owner legal via TKT-132/product), narrowed, not closed | Completing what the client already paid for avoids a reason-less refund with no alternative schedule, which harms the settled client to no safety gain, while the tight scope keeps the ruling from becoming a licence to keep selling under lapsed authority | Cancelling plus refunding everything at expiry (rejected per the user's rationale: a reason-less refund with no alternative schedule harms paid/settled clients and unwinds completed value); letting all bookings including new and unpaid ones continue (rejected: keeps selling under lapsed authority and widens the liability surface the verify gate exists to bound) |
| 2026-10-06 | User-raised registry gap logged: no universal public registry exists for provider license and certification numbers, so verified cannot mean registry-confirmed in the general case | Expiry dates are document-local so expiry management and the graduated response still stand, but authenticity confirmation needs a per-requirement verification source; consequence is this ticket must carry a verification-source per evidence requirement, and the meaning of verified is downgraded to evidence-accepted-by-reviewer until a source exists | Assuming registry checks exist (rejected: the user states no publicly available database exists for verifying certs and license numbers, and building a registry-check integration against nothing is the hallucinated-dependency failure) |
| 2026-10-06 | Interim handling: product, architect, and security assess this registry-gap problem concurrently (meaning-of-verified, state-machine and source-plumbing impact, forgery posture) | Concurrent assessment keeps the lifecycle map unblocked while the three findings land as follow-up rows; nothing about the meaning of verified or the plumbing is asserted here | Asserting per-vertical registry pockets now (rejected: not asserted here — if any exist they are product-enumerated as verify items, and pre-claiming them repeats the assumed-registry failure) |
| 2026-10-06 | User pick (DECIDED): meaning of verified = (a) evidence-accepted-by-reviewer; Phase 0 ships the NOP verifier = manual visual check only ("eyeball the docs" in the TKT-103b queue), no third-party API calls, no verification automation; tiered issuer-confirmed gold DEFERRED to per-vertical needs | D1 plus D2 refinement picks manual reviewer eyes in the queue with nothing else, which adopts product option (a) as the default meaning of verified — recorded as a user pick, not a product ruling — and deferring issuer-confirmed gold keeps Phase 0 buildable with no source while leaving the per-vertical upgrade open | Building any automated, registry, or vendor check in Phase 0 (rejected: no source exists, so a check against nothing is the hallucinated-dependency failure the registry-gap row already rules out) |
| 2026-10-06 | Received 2026-10-06 concurrent assessments (DISPOSITION not design): product, architect, and security verdicts logged as inputs for Phase 0 children | Product recommended (a) with honest label reviewed by the tenant not confirmed with the issuer (ADOPTED via the user pick above); badge-honesty rule binding the open purchasable-badge item (PROPOSED owner product); per-vertical registry enumeration as EMPTY verify work item (OPEN owner product plus legal); attestation rule B2-admin plus immutable-row plus lifecycle-on-bad-attestation (PROPOSED); tiered gold rejected-as-default admissible later per vertical (DEFERRED); trust-on-upload rejected. Architect: J1 expiry scan UNAFFECTED with three break-cases flagged verify; three ADDITIVE deltas PROPOSED (verification_source enum default none with per-vertical assignments OPEN owner product; verification_level accepted-vs-confirmed with promotion rule OPEN; source-adapter seam with none-arm now with real adapters plus interface home OPEN); manual-review queue homes to TKT-103b showing Class 2 metadata only; machine plus E1-E5 plus J1-J2 stand. Security: checkable-without-registry list (expiry plausibility, issuer-allowlist format, duplicate-number flags under ADR-025, cadence, attestation) vs RULED-OUT list (no forgery-proofing, no Photoshop-detection, no verified-language over missing fields); collusion mitigations (intake-approval split, who-set-it audit, TKT-143 attestation, dual-control as open option) with residual owned by tenant; prior Findings 3 plus 4 stand; badge minimum proposed (named acceptance plus unexpired plus due date, owner product to confirm). Phase 0 children treat these as inputs, not as design | Asserting any assessment proposal as design here (rejected: only the user pick above is DECIDED — the rest stay proposed, open, or deferred with their owners) |

## Acceptance criteria

- [ ] Header carries Type, Priority, Tags, Status, Responsible agent, Agents (lifecycle), Created, and Linked sessions in template order. Pass bar: `sed -n '3,10p' docs/tickets/TKT-234-mini-lockdown-regulated-verticals.md | grep -c '^- \*\*' ` prints `8`.
- [ ] Every duration and cadence reads UNPINNED with a named owner, and no duration value is invented. Pass bar: `grep -c UNPINNED docs/tickets/TKT-234-mini-lockdown-regulated-verticals.md` prints `11`, and the D1 to D5 table holds the only time-valued rows.
- [ ] Genuine gates ([TKT-103a](TKT-103a-policy-core.md), [TKT-188](TKT-188-booking-crud-saga.md), [TKT-180](TKT-180-retention-lifecycle-owner.md), [TKT-144](TKT-144-booking-notification-channel.md) / [TKT-151](TKT-151-notification-transport-build.md)) are listed separately from neighbors, and every ticket reference resolves to a file. Pass bar: `for f in TKT-103-vertical-policy-approval.md TKT-103a-policy-core.md TKT-103b-console-inbox.md TKT-180-retention-lifecycle-owner.md TKT-188-booking-crud-saga.md TKT-144-booking-notification-channel.md TKT-151-notification-transport-build.md TKT-229-notification-subsystem-adr.md TKT-106-search-pipeline-implementation.md TKT-146-booking-retention-matrix.md TKT-155b-consumer-booking-ux.md TKT-093-marketplace-settlement-model.md; do test -f docs/tickets/$f; done` exits `0`.
- [ ] Phase map carries Phase 0 through Phase 3 plus the QA gate and lead close-out as the final two plan steps with no work after them. Pass bar: `grep -c '^[0-9]\. Phase [0-3]' docs/tickets/TKT-234-mini-lockdown-regulated-verticals.md` prints `4`, and the plan's last two items name QA gate and lead close-out.
- [ ] Index row exists in numeric order with Status mirroring the header. Pass bar: `grep 'TKT-234' docs/tickets/README.md` prints one row placed after the TKT-233 row whose Status cell reads `draft`.
- [ ] Parent close bar: one scoped child per phase, all closed, plus a parent-owned lifecycle walkthrough (PENDING to Certified to expired to dormant to lockdown to suspended) recorded in this ticket. Pass bar: the subticket table shows every child `done` with landing SHAs, and a walkthrough section is present below it.

## Subticket table

| Child | Status | Landing SHAs |
| ----- | ------ | ------------ |
| (phase children cut at decomposition — none yet) | — | — |

## Verification

Cut-only evidence (no code changed, no suite to run):

- `ls docs/tickets/TKT-234*` returned no match before the cut, so 234 is the next free number (max landed is 233; TKT-125a is suffixed and consumes no number).
- Ticket written from `docs/tickets/TEMPLATE.md` with header order, decision log with reasoning, UNPINNED durations table, and mechanical AC pass bars.
- Index row added to `docs/tickets/README.md` in numeric order after the TKT-233 row.
- Doc-integrity gate run read-only; result recorded below.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-06 | project-manager | Cut (author/cutter) | Cut from TEMPLATE.md as TKT-234 from the user's authoritative proposal, fulfilling the Supervisor's standing offer (session sections 2026-10-06T09:47:10+08:00 and 2026-10-06T09:55:10+08:00); implementer, testing, QA, closer all pending |
| 2026-10-06 | project-manager | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet` | exit 0; REGRESSION 0; HISTORICAL-DISCLOSED 237 reported, never rewritten; neither of the two staged files named |

## Risks / open questions

- **Delete-on-suspension vs retention law — verify, legal.** Suspension deletes customer data (proposal),
  but destruction semantics need a legal ruling and must compose with
  [TKT-180](TKT-180-retention-lifecycle-owner.md)'s deleter plus tombstone and
  [TKT-146](TKT-146-booking-retention-matrix.md)'s windows. Phase 3 does not build until the ruling is
  recorded in its decision log. (verify: legal via product)
- **Bookings-continue under an expired license — verify, product plus security.** Servicing existing
  bookings while the provider's license is expired keeps users in sessions under lapsed authority; the
  liability call belongs to product plus security, recorded in the Phase 2 child before build.
  (verify: product, security)
- **Two verification machines.** [TKT-103a](TKT-103a-policy-core.md) already owns the tenant-scoped
  verification state machine; PENDING vs Truly Certified here must be composed states on that machine,
  never a fork. Owner of the composition proof: the Phase 0 child implementer.
- **Badges as trust signals.** Footer certs and badges must be server-derived from recorded verification,
  never self-asserted — the same fail-safe direction as bookable-never-self-asserted in
  [TKT-103](TKT-103-vertical-policy-approval.md). Owner: the Phase 0 child.
- **Durations unpinned.** D1 to D5 have owners but no values; any phase building on an unpinned value
  is building on a guess. The pin rows in each child decision log are the gate, not a formality.
- **No downstream ticket waits on this yet.** Priority P3 assumes downstream slices will implement this
  map; if decomposition stalls, the honest move is a recorded re-level, never silent drift.
- **Suspension auto-vs-human gate still undecided (added 2026-10-06).** Whether suspension fires
  automatically at grace-period end or requires a human gate is not ruled here; the Phase 3 child
  records the ruling before build.
- **Badge ownership still open (added 2026-10-06).** Which lane owns the footer cert and badge display
  contract implementation is not assigned here; the Phase 0 child names the owner.
- **Badge and display surfaces must never claim registry-confirmation the platform did not perform (added 2026-10-06).** Until a per-requirement verification source exists, verified reads as evidence-accepted-by-reviewer only — an honesty constraint on Phase 2 surfaces.
- **Footer and badge copy must read as reviewer-acceptance with re-verification due date, never authentic or license-valid standing alone (added 2026-10-06).** Copy-honesty constraint binding Phase 0 and Phase 2 display surfaces; owner product plus UI wording via TKT-098.
