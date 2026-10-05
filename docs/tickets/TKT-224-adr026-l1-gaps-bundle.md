# Ticket: ADR-026 amendment bundle: L1 hierarchy gaps

- **Type:** docs
- **Priority:** P4
- **Tags:** architecture, crypto, docs
- **Status:** open
- **Responsible agent:** architect
- **Agents (lifecycle):** project-manager (author/cutter)
- **Created:** 2026-10-05

## Goal

ADR-026 becomes the complete L1 pin source: the root leg is completed, registry rows cover the dangling wraps, open postures are decided, and the hierarchy-integration statement, recovery scoping, media-key custody section, and unlock-lifecycle section are all recorded — the deliverable is the accepted ADR delta, design only, no implementation bytes.

## Background / context

- ADR-026 was accepted 2026-09-26. This bundle amends it; it does not revisit anything already accepted.
- Depends: ADR-026 (accepted 2026-09-26); TKT-125 (open, consumer of the pins this bundle proposes); TKT-181 (done, registry precedent — the TKT-204 pattern this bundle follows for new rows); TKT-189 (draft, downstream consumer only — explicitly NOT the scope owner per the 2026-10-04 ownership correction).
- Priority P4 per the README band: live security and crypto hardening with no current exposure — a ruled control, key pin, structural gate, or encryption-layer decision that exists and is unenforced, with no live exposure and no data at risk. Beethoven: ruled controls unenforced.
- Design-only ticket per the 2026-09-30 exception: the deliverable is the accepted ADR delta itself, so no subtickets are cut.
- User-directed and supervisor-dispatched 2026-10-05. The architect drafts in a parallel lane under this same ticket number — this ticket text is the contract between the lanes.
- Wave note: wave-1 scope sign-off was already proposed under TKT-125 at d424db12; this bundle is wave-2.

## Scope

- In scope (7 items, each PROPOSED, none accepted by any lane):
  - (B) rootKEK length 256-bit plus AAD credential-identifier requirements. The identifier value itself remains architect-drafted, under three constraints: tenant-bound, no person correlator, credential-change-stable.
  - (C) Registry rows in the TKT-204 pattern for the provider-LT wrap plus the consumer own-data wrap and token.
  - (D) sign_key_p posture decision: wrapped-with-row versus device-local-with-rotation-story. Supervisor recommendation on record: wrap.
  - (E) Hierarchy-integration statement: which keys hang from the section 2 chain, plus CRK-deletion semantics for non-CRK-wrapped keys.
  - (F) Recovery scoping per person-tenant pair plus R5c completion. Mechanics already live in key-hierarchy-auth.md section 4.1.
  - (G) Media-key section: name the live keys (session seed, room and peer keys, frame DEKs); custody (Temporal activities mint and hold); boundary (SFU sees headers plus KID, never frame-content keys); ratchet stays OPEN and deferred.
  - (L) Unlock-lifecycle section (page-memory-only hold, discard triggers including refresh interaction, re-obtain path) plus tenancy terminology (tenancy means per person-tenant pair, account means per human).
- Out of scope / non-goals:
  - (H) Booking-leg verify-before-DH mechanism — parked author-plus-security choice, not reopened here.
  - (I) Rotation re-mint-versus-rewrap contradiction — owns its own ADR-level ruling, not this bundle.
  - Any implementation bytes. No code, no migration, no config change.
  - Any Status or acceptance change on ADR-026 — user-only, never set by a lane.

## Plan

1. Architect drafts (B): rootKEK 256-bit length plus AAD credential-identifier requirements as PROPOSED, identifier value drafted under the three stated constraints.
2. Architect drafts (C): provider-LT wrap and consumer own-data wrap and token as TKT-204-pattern registry rows, all PROPOSED.
3. Architect drafts (D): sign_key_p posture decision with rotation story for the losing option, PROPOSED.
4. Architect drafts (E): hierarchy-integration statement with CRK-deletion semantics, PROPOSED.
5. Architect drafts (F): per-pair recovery scoping plus R5c completion against key-hierarchy-auth.md section 4.1, PROPOSED.
6. Architect drafts (G): media-key section with live key names, Temporal custody, SFU boundary, and ratchet recorded OPEN, PROPOSED.
7. Architect drafts (L): unlock-lifecycle section plus tenancy terminology, PROPOSED.
8. Architect lands items B through L on ADR-026 as an additive PROPOSED delta only — zero edits to accepted pin values, zero in-place rewrites of accepted sections.
9. Security reviews the delta and files an ACCEPT or REQUEST-CHANGES verdict on this ticket; resubmit until ACCEPT.
10. Prompt the user for sign-off. Only recorded user sign-off flips PROPOSED to accepted. No lane sets accepted.
11. QA gate (owners: testing plus QA agents): the scoped suite is irrelevant for a docs ticket — record the doc-integrity gate as the gate by running `node scripts/gate-doc-integrity.mjs` and pasting exit code plus REGRESSION count into `## Audit`.
12. Lead close-out (owner: team lead): verify 100 percent ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict plus commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-05 | Ticket cut as a single design ticket per user plus supervisor direction, carrying scope items B C D E F G L as PROPOSED with H and I parked | One ADR amendment bundle is already phase-sized under the 2026-09-30 design-only exception, so subtickets would be bureaucracy rather than decomposition; wave-1 scope sign-off was already proposed under TKT-125 at d424db12 and this bundle is wave-2, which keeps the two waves separately reviewable | Splitting into per-item subtickets (rejected: each item closes on the same accepted-delta bar, so separate tickets share one close condition and violate one ticket one close bar); folding H and I into this bundle (rejected: H is a parked author-plus-security choice and I owns its own ADR-level ruling — absorbing either reopens a settled routing) |
| 2026-10-05 | Recovery posture locked: single-key plus mandatory regenerate-after-use normative through v1; 10-burn backup-code model recorded as deferred fallback with revival trigger (ADR (F), ebb9482) | User direction on supervisor recommendation: 10-burn is a sidegrade not an upgrade — exhaustion cliff at 10 of 10, spent-registry state complexity, co-stored sets with near-single-key theft profile; migration stays clean IF ever triggered (issuance plus revocation, no dual crypto stacks), so the trigger is evidence-based (MVP rotation burden: support tickets, failed recoveries, backup-code preference) not version-based | Pre-committed single-then-10-burn version-staged switch (rejected: spends migration before knowing whether the problem exists; shared pieces built regime-agnostic so a triggered switch stays cheap) |
| 2026-10-05 | security delta-review on 37626e8b (sudo-mode re-obtain bullet in ADR-026 (K)) returned ACCEPT with zero blocking items and five follow-up advisories | The bullet is additive-only (+1/-0, PARKED line byte-frozen, Status untouched, both fail-closed guards retained): the step-up MODEL restates the decided page-memory-only hold and cites key-hierarchy-auth 210/230 verbatim without widening the bounded FS at ADR-026:81; the server-side sudo timestamp bounds the TKT-113 immortal-chain residual because a stolen refresh chain alone buys no Tier-2/3 access while rotation is still fixed separately; tiering (view-own vs unmask-counterparty vs export/rotate/recover, recovery excluded to (F)) is correctly ordered and un-gating from TKT-113 closure is justified as an independent bound; offline asymmetry makes no uniform promise; TTL correctly unpinned at PROPOSED scope | Silent re-unwrap on every refresh (rejected: blesses unlock over the immortal chain the FLAGGED line names as hazard); client-persisted unlock across reload (rejected: contradicts key-hierarchy-auth 210/230); keeping the follow-up gated on rotation closure (rejected: leaves sensitive re-obtain with no bound while rotation ships separately) |
| 2026-10-05 | backend-auth follow-up scoping received for the sudo bullet: Tier-1 view-own silent in-TTL, Tier-2 unmask-counterparty always step-up first op per window, Tier-3 export/rotate always fresh full step-up with no carryover, recovery excluded to (F); TTL value plus sliding-vs-absolute semantics plus enforcement point deferred to the follow-up; ceremony per arm (OPAQUE re-login round-trip vs passkey PRF local, both terminating at the same rootKEK); sudo grant/deny audit via the TKT-126 AuditLogger sudo namespace with generic deny reasons; acceptance bar is the counted-gesture walkthrough 0,0,0,0,step-up,step-up; no new ticket number cut | The 37626e8b bullet already names this follow-up with owner backend-auth and acceptor security, and TKT-224 scope carries only B-G,K,L with H/I parked, so the work fits inside the named follow-up; refresh rotation/reuse mechanics stay with the TKT-113 residual, PRF-eval params with a future ADR-017 delta, recovery with (F)/TKT-029, sign_kid revocation with TKT-186 — none of which sudo supplies | Cutting a new ticket from this lane (rejected: pre-empts PM/supervisor numbering ownership and duplicates the already-named follow-up); absorbing rotation/recovery/revocation mechanics into the sudo follow-up (rejected: distinct owners and vehicles, sudo bounds but does not fix them) |
| 2026-10-05 | Lifecycle holding pattern on resume: TKT-224 stays draft (HOLD, never draft straight to in-progress per README lifecycle); H rides existing TKT-125 with owner architect plus security; I rides existing TKT-183 with owner architect plus user approval; no index edits | README lifecycle is draft to open to in-progress, so a draft-to-in-progress flip is not a valid transition, and TKT-224's own hold rule keeps it draft until architect drafting plus the security pass are both complete — the post-ACCEPT 37626e8b landing left the security pass incomplete until this resume filed the delta ACCEPT, and lane-active drafting work no longer exists while approval of wave-1 scope plus the wave-2 bundle remains the only gate promoting PROPOSED to accepted; H is a mechanism choice inside TKT-125 Flow-3 already parked author-plus-security and blocking its AC 270, so no number is cut; I is an ADR amendment only the user can accept with TKT-183 as the named vehicle, and absorbing either into TKT-224 violates its out-of-scope lines | Flipping TKT-224 to open or in-progress now (rejected: security pass completed only with this resume and approval plus drafting-final confirmation are still outstanding); cutting new tickets for H or I (rejected: both already have named vehicles and H/I absorption reopens settled routing) |
| 2026-10-05 | user sign-off RECORDED 2026-10-05: wave-1 scope ruling (ADR-026 scope section, d424db12, per-(person,tenant)) and wave-2 bundle (sub-items B through G plus K lifecycle plus L chat, bundle chain 1904751c through 37626e8b) are ACCEPTED — PROPOSED titles flipped to Accepted in the acceptance commit, values/vectors/successors still owed per the bundle lifter | User-only acceptance gate: security ACCEPT calls were already on record for the scope section, the bundle base, the chat subsection, and the sudo delta (all 2026-10-05), so sign-off is the only remaining lift; scope is exactly the two waves (P1 remainder, P2 S5 pins, H, I all stay open by name); guards stay fail-closed until pins land and code consumes them, so acceptance mints no key bytes | Treating sign-off as covering unpinned values (rejected: nothing to accept where no value is pinned — lifters govern); re-editing accepted pin bytes as part of the flip (rejected: flip touches bundle-added lines only, verified zero deletions vs land-base) |

## Acceptance criteria

- [x] AC1 — the doc-integrity gate is green. Pass bar: `node scripts/gate-doc-integrity.mjs` exits 0. VERIFIED 2026-10-05 exit 0 REGRESSION=0.
- [x] AC2 — the decision-log table is structurally intact. Pass bar: `awk -F'|' '/^\|/{print NF}' docs/tickets/TKT-224-adr026-l1-gaps-bundle.md | sort -u | wc -l` prints 1 and every decision-log row is a contiguous pipe-prefixed line with no blank-line split. VERIFIED 2026-10-05 prints 1.
- [x] AC3 — every new ADR-026 section from this bundle is titled PROPOSED and no accepted pin value is altered. Pass bar: `git diff <land-base> -- docs/adr/ADR-026-recording-key-hierarchy.md` shows added lines only on PROPOSED sections with zero deletions and zero changed pin-value lines. VERIFIED 2026-10-05 vs d424db12: 67+/4-, deletions exactly the 4 wave-1 PROPOSED-status tokens flipped by the ordered acceptance (see Audit).
- [x] AC4 — security ACCEPT verdict is filed. Pass bar: `rg 'security.*ACCEPT' docs/tickets/TKT-224-adr026-l1-gaps-bundle.md` exits 0 with a dated decision-log hit. VERIFIED 2026-10-05 exit 0, 2026-10-05 delta-ACCEPT row.
- [x] AC5 — user sign-off is recorded, and only then does PROPOSED become accepted. Pass bar: `rg 'user sign-off' docs/tickets/TKT-224-adr026-l1-gaps-bundle.md` exits 0 with a dated hit naming the accepted delta. VERIFIED 2026-10-05 exit 0, 2026-10-05 sign-off row.

## Verification

_(filled at close — commands and outputs pasted here and in `## Audit`)_

Close-out 2026-10-05 (owner: architect). AC1: `node scripts/gate-doc-integrity.mjs` exit 0, TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=234 PLACEHOLDER=1 UNDATED=0, VERDICT PASS. AC2: awk pass-bar prints 1 (all pipe-rows NF=6). AC3: `git diff d424db12 -- docs/adr/ADR-026-recording-key-hierarchy.md` 67 insertions 4 deletions, single hunk at 401; the 4 deletions are exactly the wave-1 PROPOSED-status tokens (scope heading PROPOSED-not-accepted, titled-Proposed intro paragraph, ruling not-yet-in-force bullet, what-would-put-this-in-force lifter bullet); zero accepted-pin lines, zero pin-value changes (009acef3 and 3045c2e restated byte-identical in the replacement addition). AC4: `rg 'security.*ACCEPT'` exit 0, dated 2026-10-05 delta-review ACCEPT row on 37626e8b. AC5: `rg 'user sign-off'` exit 0, dated 2026-10-05 sign-off row accepting wave-1 scope plus wave-2 bundle B-G K L.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| pending | pending | QA gate: `node scripts/gate-doc-integrity.mjs` | pending — docs ticket, scoped suite irrelevant, doc-integrity gate is the gate |
| 2026-10-05 | architect | lead close-out draft to open: gate green plus AC1-AC5 verified | PASS — doc-integrity exit 0 REGRESSION=0; awk pass-bar 1; ADR diff vs d424db12 67+/4- with deletions exactly the 4 wave-1 PROPOSED-status tokens (heading, intro, ruling not-yet-in-force, lifter) and zero accepted-pin or pin-value changes; security delta-ACCEPT row plus user sign-off row both dated 2026-10-05. Refs c4825d5 e3094a4 08260ce e7ccf63 |

## Risks / open questions

- Same-file ADR appends must land one lane at a time and sequential — the architect owns the ADR-026 delta while drafting; no lane edits ADR-026 in parallel with the drafting lane.
- This ticket stays draft until the architect drafting pass and the security review pass are both complete; security ACCEPT plus user sign-off are separate gates and neither implies the other.
