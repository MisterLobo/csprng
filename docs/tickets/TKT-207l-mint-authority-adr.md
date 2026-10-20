<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207l — ADR-022b draft: join-ticket mint authority decision (confirm ADR-022 Core-mints vs move to signal)

- **Type:** docs
- **Priority:** P2
- **Tags:** architecture, security
- **Status:** draft (pre-flight review pending)
- **Responsible agent:** architect (ADR author + review routing)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-10-20); architect (implementer/author, pending); security (reviewer, per ADR review loop); backend-lead (reviewer, structural); user (final acceptance — agent-gated: only the user sets `accepted`)
- **Created:** 2026-10-20 (lettered into the TKT-207 family per user direction; grew out of the same-day-freed precursor family's re-cut direction — see the [parent row 20](TKT-207-live-session-connect.md) and `docs/sessions/2026-10-20.md`)
- **Linked sessions:** `docs/sessions/2026-10-20.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** none (design-only; unblocks itself)

## Goal

An [ADR-022b](../adr/) is drafted to a `reviewed` state that **decides** the join-ticket mint authority — the one true open dispute in the ticket plane — and records the consumption posture that follows from the outcome:

- **Candidate A — confirm ADR-022's accepted posture** (`:145-151`: Core mints, signal verifies locally): production issuance gets its designed implementation (an `IssueSessionTicket`-class RPC + gateway route, per the freed precursor family's candidate contract), and signal's dev `/mint` stays what it already is — the dev/test venue substrate only.
- **Candidate B — move mint authority to the signal runtime**, mirroring [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D2's move for TURN minting, with mint-time caller authorization designed in the ADR.

The accepted posture on paper (Candidate A) and the implementation reality (only signal's dev mint exists) have drifted apart; the ADR resolves the drift with ONE decided answer plus the dev/prod posture split ([TKT-170]'s provenance split extended), so production join traffic has a design owner and the dev flow's status is explicit either way.

## Background / context

Exactly one question in the ticket plane is genuinely undecided, and the ADR must own it with evidence. The accepted posture on paper — ADR-022:145-147 ("authorize at mint", Core signing, signal verifying locally) — stands while contradicting implementation reality: no Core/gateway mint path exists (`rg 'JoinTicket|IssueTicket|join_ticket' apps/core apps/gateway` → zero at HEAD), the ONLY minter is signal's dev-gated on-demand `GET /mint` (`initialize_socketio.rs:11-48`, `CSPRNG_DEV_ISSUER=1`), and the user's reported bug ran through exactly that substrate. Meanwhile [ADR-022a](../adr/ADR-022a-rtc-control-plane.md) D2 already moved TURN minting in-process to the signal runtime, and [TKT-170]'s provenance decision (MVP ships auth shape with test-vector contents; contents gate prod) gives the MVP/prod split precedent this ADR extends, not re-decides. The design question, then: **confirm the Core-mints posture (build its issuance slice) or move mint authority to signal** — with the dev/prod posture split recorded so the dev fix (207i/j/k) never masquerades as a production claim.

Open items the ADR MUST pin (do not invent silently — measured 2026-10-20: `rg -i jwks apps/gateway apps/signal apps/core` finds no server-side JWKS endpoint anywhere in the tree; Core's `mint.go` is HS256 `phase1-hs256` with kid/Keys dispatch; no introspect/authorize-class RPC exists for another service to call): **(1) who signs the join ticket; (2) what authorizes the caller at mint time.** The candidate space, with user-proposed refinements recorded:

- **Candidate A — Core mints (confirm ADR-022's posture `:145-151`):** the client presents its Core JWT to a gateway route behind the existing core-JWT middleware; a Core `IssueSessionTicket`-class RPC mints with a Core key; signal verifies locally. *Key-transport consequence: signal must learn Core's ticket key (symmetric shared secret, or an asymmetric key + JWKS endpoint that does not exist at HEAD).*
- **Candidate B — signal mints (move the authority, mirroring ADR-022a's D2 pattern signal already follows for room lifecycle + TURN minting). The caller-authorization half splits into the sub-variants below:**
  - **B1 (user proposal 2026-10-20: "signal could still be the ticket-mint authority, just asks core for authz before proceeding"):** the client presents its Core JWT on the mint request; signal forwards it to Core as opaque authz evidence (validate session / tenant standing → yes/no + validated principal); on acceptance signal signs the ticket with its OWN in-process key — no shared ticket key, no ticket route on Core. *Design teeth: authz freshness per mint vs session-cached/TTL-window (revocation must fit the recorded `G-SIGNAL-AUTH-PROVENANCE` bound); one round-trip added to the re-auth path (latency budget inside reconnect); a new narrow Core authz surface (no introspect RPC exists today); the JWT transits signal transiently and is never logged/persisted (D2).*
  - **B2 — proof-token at issuance (gateway-as-KDC shape, no live hop at mint):** the gateway validates its own JWT middleware and issues a purpose-bound, seconds-TTL, single-mint proof token that signal verifies offline with the proof key; authz freshness = the proof TTL, revocation aligned to the recorded bound.
- **(d) dev-only-forever posture** (prod deferred explicitly) — recorded as the fallback if no candidate survives evidence review.

## Scope

- In scope:
  - Draft [ADR-022b](../adr/) (next free ADR number — confirm `docs/adr/README.md` before naming): lines of supersession (ADR-022:145-151 Core-mints → signal mints), the dev-MVP posture (signal's on-demand dev mint = the TKT-170 test-vector contents class; identity-free `dev-peer` claims accepted; production traffic never claimed until this ADR's prod shape exists), prod key material direction, and mint-time caller authorization decision.
  - Review loop per house rules: submit to security (any crypto/security tag) + architect (structural) + backend-lead (RTC domain); author may not be sole reviewer; address every requested change and resubmit until ACCEPT; promote to `reviewed` with dated verdicts recorded.
- Out of scope / non-goals:
  - Implementation code (207i/j/k carry the dev-flow fix and run regardless; this ADR gates PRODUCTION posture claims, not the dev fix — explicit decision below).
  - Setting the ADR to `accepted` (user-gated; the ticket closes at `reviewed` + recorded verdicts, then the user decides).
  - The TKT-170 provenance values themselves (consume rows, don't re-record).
- Boundary statements:
  - This ticket edits only `docs/adr/ADR-022b-*.md` (new file) + its own ticket file; the ADR index row is a project-manager handoff (ADR-022a Deferred row 5 precedent); it does NOT edit ADR-022/ADR-022a text (append-and-supersede discipline lives in the new ADR).

## Implementation details

- **Structure (pinned):** follow ADR-022's section shape (Status/Context/Decision lines D1…n/Consequences/Deferred). Supersession statements cite exact ADR-022 lines being superseded, never paraphrase them.
- **Open-question resolution discipline (pinned):** the caller-authorization shape is DECIDED in the ADR with alternatives+reasoning recorded per candidate above; if evidence is insufficient, the ADR records `verify` items with sources, and `charged` posture stays: production join traffic requires this ADR accepted, and 207i-207k's work stays venue/dev/test posture until then.
- **Dev/prod split (pinned):** explicitly adopt TKT-170's MVP/prov split for the ticket plane: MVP/dev venues may run the signal dev mint (test-vector class, `CSPRNG_DEV_ISSUER`-gated); any prod composition requires this amendment `accepted` plus the auth-at-mint shape implemented — the trigger tracks provenance, not time.

## Plan

1. Confirm next ADR number + read ADR-022/22a + TKT-170s provenance rows.
2. Draft ADR-022b.
3. Review loop (security + architect + backend-lead) → ACCEPT.
4. Promote to `reviewed` with dated verdicts; record; PM index row handoff.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-20 | **Cut as TKT-207l (design-only): ADR-022b DECIDES join-ticket mint authority — confirm ADR-022's Core-mints posture `:145-151` (production issuance slice then cut under that outcome) vs move mint authority to the signal runtime (mirroring ADR-022a D2). The dev-flow fix (i/j/k) is intentionally NOT gated behind this ADR** | The accepted posture and the built reality have drifted (no Core mint path exists; signal's dev mint is the venue's load-bearing substrate), and only an `accepted` ADR change can authorize a different production posture (house rules: implementation tickets unlock on accepted ADRs). The dev fix runs under the recorded MVP/test-vector posture (TKT-170 split) and fixes the reported user-facing bug without deciding anything. _Provenance note: this ticket first grew out of a precursor family whose closure was mis-attributed to a user "ruling" — the user clarified they described the current impl, not the target architecture; the ticket was reshaped (before any commit) into the neutral decision above._ | Assume the accepted ADR and cut a Core-mint implementation child now (rejected: the posture's own drift unexamined is exactly how unowned dev-only surfaces keep growing; decide first for one ADR/nth cycle's cost) / Amend ADR-022 in place (rejected: accepted ADR texts are not silently edited; supersession via a new ADR is the established pattern, cf. ADR-022a superseding D6/D7) / Gate the dev fix behind this ADR (rejected: blocks a P1 user-reported bug behind a design review for no security gain — the dev posture is already the recorded MVP state) |
| 2026-10-20 | **Candidate space finalized for the ADR review: A (Core mints, signal verifies — ADR-022's posture, key-transport consequence named), B1 (signal mints + live Core authz per mint — the user's 2026-10-20 refinement, JWT as opaque evidence to Core), B2 (signal mints + gateway-issued offline-verifiable proof token), fallback (dev-only-forever).** The user's flow-end discussion produced B1 explicitly: signal stays the signing authority with its own in-process key (mint and consumption in one process, the ADR-022a D2 pattern), while Core remains the identity/authorization authority consulted at mint — resolving A's shared-key/JWKS problem without dropping Core's authority over who may mint. | Recorded as the ADR review's candidate set so the deciding lanes (security/architect/backend-lead) weigh the real space instead of rediscovering variants mid-review. B1's teeth (freshness-vs-revocation bound, reconnect latency budget, new Core surface, JWT-transit hygiene) are stated so the ADR's evidence work targets them directly. | Recording only A and B without the authorization sub-variants (rejected: B's defining question IS the authz mechanism; collapsing it hides the decision the ADR exists to make) |

## Acceptance criteria

- [ ] **AC1** — ADR-022b exists with the next free number and carries the supersession of the Core-mints line with exact line citations, plus the caller-authorization decision with alternatives. Pass bar: the ADR file's Status block reads `draft` or `reviewed`, and `rg -n -i 'core' docs/adr/ADR-022b-*.md` exits 0 with a supersession reference naming ADR-022.
- [ ] **AC2** — Review loop completed: every REQUESTED change has been addressed; dated ACCEPT verdicts from security, architect, and backend-lead recorded in the ADR (or its ticket's decision log). Pass bar: the ADR's review-verdict section carries three dated ACCEPT rows; Status promoted to `reviewed`.
- [ ] **AC3** — Dev/prod posture recorded: the ADR text contains an explicit statement that dev-venue/test-vector minting does not claim production traffic and names the `accepted` + auth-at-mint trigger. Pass bar: `rg -n 'production' docs/adr/ADR-022b-*.md` exits 0 with the trigger wording; ADR Status never set to `accepted` by any agent.
- [ ] **AC4** — Ticket closed on AC1–AC3 (`reviewed` state), with the user-acceptance prompt recorded as the explicit next step and the PM ADR-index row named as a handoff.

## AC waivers

## Verification

## Files touched (TKT-207l)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207l-mint-authority-adr.md | cut 2026-10-20 (this file) | TBD |

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- The caller-authorization candidates need real evidence before the ADR decides: no JWKS endpoint exists anywhere in the tree (measured); Core JWTs are HS256; the gateway's error envelope/auth middlewares are the natural join seam. If no candidate survives review cleanly, the ADR records `verify` items and keeps production STOPPED at the posture line instead of inventing a mechanism.
- ADR numbering: confirm `docs/adr/README.md` for the next free number before naming (ADR-022a exists; possible 022b collision if another lane cuts one concurrently — recheck at cut time).
- User acceptance is the unlock for implementation; record the ask in the session log when the ADR promotes to `reviewed`.
