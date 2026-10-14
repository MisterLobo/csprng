# Ticket: 1-1 DR media-keys implementation (Amendment 1, parent)

- **Type:** feature
- **Priority:** P4
- **Tags:** crypto, security, architecture
- **Status:** open — scope agreed at promotion review 2026-10-08 (HOLD defects fixed); waves dispatch per the Sequencing table. TKT-248d stays draft until its promotion review loop ACCEPTs — the posture ruling is made (Branch A 2026-10-14, Decision log; its start gate is closed); no code is authorised by this ticket itself.
- **Responsible agent:** backend-lead (parent DRI for the composed proof, mirroring TKT-207)
- **Agents (lifecycle):** author/cutter: Supervisor (cut family 2026-10-08); implementer: n/a — parent carries no build scope (proof via children plus the 248d testing lane); testing: (pending); QA: (pending); doc-integrity: devops-qa (pending); closer: backend-lead (pending)
- **Created:** 2026-10-08
- **Linked sessions:** `docs/sessions/2026-10-08.md`
- **Depends:** `docs/adr/ADR-033-one-to-one-media-keys.md` (`accepted` 2026-10-08, commit `c0c9120b`) — the sole authority this family builds against; `docs/adr/ADR-022-webrtc-sfu-signaling.md` (`accepted`, boundary + ticket channel); TKT-207 family (integration target for TKT-248d — coordination, never a start gate for TKT-248a/b/c); TKT-125e (`done` — CRK unwrap ceremony API that TKT-248a consumes); TKT-224 (ADR arc vehicle, design-only)
- **Governing ADR:** `docs/adr/ADR-033-one-to-one-media-keys.md` (Amendment 1 operative: Revised D1, D2, D7, D8, D9; base D3, D4, D5, D6 as reviewed)

## Goal

The accepted Double Ratchet model is implemented, pinned, and proven: a client 1-1 chain (TKT-248a) and small-group chain (TKT-248b) derive, ratchet, and encrypt per the accepted HKDF map with all `verify` IOUs redeemed as recorded pins; the signal runtime carries the DH exchange over the authenticated ticket channel (TKT-248c); and a 1-1 DR-secured session connects on the 207 venue with media both ways under epoch keys and clean teardown (TKT-248d feeding parent AC5). Every `verify` tag in the ADR has a ticket that redeems it; nothing closes on prose.

## Background / context

ADR-033 Amendment 1 was accepted 2026-10-08 after dual ACCEPT re-reviews closed the BLOCKING divergent-root defect (shared-secrets-only chain, CRK auth-only). No implementation ticket exists — this family is that family. The TKT-207 tree builds the same pipeline against ADR-022's interim E2EE posture (ephemeral keys, no L1 reachability); this family builds the production construction beside it and meets 207 only at TKT-248d, so no 207 box is disturbed by 248a/b/c landing. The adversary model is unchanged from the ADR: server holds zero key material, ticket channel is the trusted introducer, TOFU residual and OOB confirmation stay future work (named in Risks, never boxes here).

## Scope

- In scope:
  - TKT-248a — client 1-1 DR chain (establishment, symmetric ratchet, frame transform, replay and grace caches, zeroization, pins, vectors, R1 rule).
  - TKT-248b — client small-group DR chain (group derivation, simultaneous rotation, join and leave rotation, R2 tie-break, R3 parity).
  - TKT-248c — signal DH transport (ticket-channel exchange, epoch-0 resync, failure behavior, ticket validation).
  - TKT-248d — 207 integration and migration (posture-dependent; stays draft until the user rules — ruled Branch A 2026-10-14, start gate closed; remains draft pending its promotion review loop, see Decision log).
  - Redemption of every Amendment 1 `verify` IOU (M, N, LRU caps, backoff constants, wire encodings) as recorded pins inside the child that consumes it.
- Out of scope / non-goals:
  - SFrame migration (ADR-033 D6 deferred — needs its own trigger, timeline, and ticket).
  - Group ratchet beyond small-group (ADR-031 owns it).
  - OOB `sign_pub` confirmation and `session_id` key-confirmation (accepted LOW residuals — future hardening, named in Risks).
  - LT-key delegation for TOFU (needs the `sign_key_p` posture decision from TKT-224 scope item D first — named handoff, never a box here).
  - Any change to TKT-207b/c/d/f internals (untouched by every branch of 248d).
  - Production rollout or hardening (replicas, HPA, monitoring — a later ticket once the loop proves).

## Subticket map

| Child | Scope | Depends | Status | Landing commit |
| ----- | ----- | ------- | ------ | -------------- |
| [TKT-248a](TKT-248a-client-one-to-one-chain.md) | Client 1-1 DR chain | ADR-033 accepted | done | a53ebb7 |
| [TKT-248b](TKT-248b-small-group-chain.md) | Small-group DR chain | TKT-248a | done | fa363f2e |
| [TKT-248c](TKT-248c-signal-dh-transport.md) | Signal DH transport | ADR-033 accepted (pins direct; no 248a start-gate) | done | 0a8fb90 |
| [TKT-248d](TKT-248d-207-integration-migration.md) | 207 integration and migration (posture-dependent; ruled Branch A 2026-10-14 — start gate closed, see Decision log) | TKT-248a, TKT-248b, TKT-248c + user posture ruling | draft (blocked on ruling — discharged 2026-10-14 by the Branch-A ruling; now blocked on the promotion review loop) | pending |

**Sequencing (order constrains START, never CLOSE; max 2 children running at once):**

| Wave | Children | Gate into the wave |
| ---- | -------- | ------------------ |
| 1 | TKT-248a ∥ TKT-248c | none — both consume ADR pins directly; the client payload format and its transport are designed together, landed separately |
| 2 | TKT-248b | 248a `done` (group chain extends the 1-1 chain) |
| 3 | TKT-248d | 248a–248c `done` + posture ruled |
| close | parent AC5 + backend-lead DRI verdict | all four children `done`; children-closed never auto-closes the parent |

### Handoff log (the closing lane appends one line per next ticket, in the same commit as its last checked box)

TKT-248a done 2026-10-08 (commit a53ebb7) → TKT-248b wave-2 start-gate satisfied; dispatch TKT-248b.
TKT-248c done 2026-10-08 (commit 0a8fb90) → wave 1 complete (248a + 248c); 248d remains gated on the user posture ruling. _(ruled Branch A 2026-10-14 — discharged; see Decision log)_
TKT-248b done 2026-10-08 (commit fa363f2e) → wave 2 complete; only TKT-248d remains (draft, posture-gated). _(posture ruled Branch A 2026-10-14 — discharged; 248d remains draft pending its promotion review loop; see Decision log)_

## Prerequisites

Wave 1–2 children (248a/b/c) are hermetic: fixture-driven suites, no live infra, no venue. The only live venue in this family is the parent AC5 proof via TKT-248d.

- **Parent AC5 venue:** the repo dev cluster (k3d via `setup-local` + Tilt) with the 207 single-replica signal pod, coturn Service, and signaling cookie affinity from TKT-207f.
- **How to reach it:** `bash scripts/setup-local.sh` then `tilt up`; probe `curl -k https://signal.dev.csprng.example/healthz` and `curl -k https://signal.dev.csprng.example/readyz` — only on the user's explicit instruction to run services (`docs/house-rules.md` hard rule 5).
- **Who provisions it:** devops-deploy (manifests in TKT-207f, outside this family).
- **STOP LINE:** if the venue is unreachable, run every hermetic suite, record the proof **not-run** with the exact missing path/port/credential, and **stop** — never improvise access, never point a probe at a shared venue, never mark the box.

## Handoffs (named, with owners — never inside an AC box)

- **207 migration posture** (re-cut 207e to DR now vs interim-first 207 plus later DR migration) — owner **user**; blocks TKT-248d start only. _(ruled Branch A 2026-10-14 — discharged as a start gate; residual: the timeboxed seam design falls back to Branch B if it stalls; see Decision log)_
- **`sign_key_p` posture** (TKT-224 scope item D, wrap vs device-local) — owner **architect** + **security**; LT-key delegation waits on it, never this family.
- **ADR-031 reverse pointer** (to the Amendment 1 media-leg root) — owner **whoever next touches ADR-031**; docs-only, no implementation waits on it.
- **CRK unwrap ceremony API drift** (what TKT-248a consumes) — owner **backend-auth** via TKT-125e; an API change is routed here as a handoff, never a silent break.
- **207a/207e/207g coordination** (interim-deny re-scope, E2EE assertion re-pin) — owners **backend-lead** + **frontend-lead**, executed inside TKT-248d once the posture is ruled.

## Plan

1. Dispatch wave 1 (TKT-248a + TKT-248c) once TKT-248 opens; collect one handoff line per close in the Handoff log.
2. Dispatch wave 2 (TKT-248b) on 248a `done`; wave 3 (TKT-248d) on 248a–248c `done` plus the posture ruling.
3. Execute the parent-owned composed DR proof (AC5) on the live venue via the TKT-248d testing lane; the parent DRI checks the box against the pasted run.
4. QA gate (owners: testing + QA agents): the ticket-scoped suites plus static gates of the children serve as evidence, re-run green at close and pasted in `## Verification`; run `node scripts/gate-doc-integrity.mjs` and paste exit + REGRESSION count into `## Audit`.
5. Lead close-out (owner: backend-lead): verify 100 percent ACs ticked, all commits landed with SHAs in the subticket map, QA green cited from `## Audit`; record the close verdict plus commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-08 | Cut TKT-248 as a parent with four scoped children (248a client 1-1, 248b small-group, 248c signal transport, 248d integration) instead of one build ticket or per-finding tickets | One ticket one lane one close bar: the client chain (frontend), the signal transport (backend Rust), and the integration (backend-lead DRI) are different lanes with different QA gates (jest and tsc vs cargo clippy and fmt); per-finding tickets would share one close condition and violate the rule. Small-group splits from 1-1 because the group derivation, simultaneous rotation, and join and leave semantics are independently testable and gateable (Refs: TKT-224 for the vehicle; ADR-033 accepted 2026-10-08) | One 248 build ticket (rejected: three QA gates and three lanes in one box cannot close mechanically); one ticket per review finding R1-R3 (rejected: findings are AC-sized pins inside the lane that owns them, not independently landable units) |
| 2026-10-08 | Priority P4 on parent and all children | Accepted-but-unenforced crypto decision with no live exposure and no data at risk matches the README P4 band exactly (ruled control unenforced). It orders this family behind live-path correctness and data-integrity work while keeping it ahead of hygiene. Priority orders selection only and never overrides ACs or gates | P3 enabling-work (rejected: nothing downstream is blocked today — 207 builds interim without waiting); P2 or higher (rejected: nothing is broken, no data at risk) |
| 2026-10-08 | All five tickets cut as draft with TKT-248d explicitly blocked on the posture ruling | AC STANDARD forbids boxes satisfiable only by opening another ticket, and the 207e re-cut vs migrate branch changes 248d's scope — cutting it open would be a scope its owner cannot promise. Draft is the honest lifecycle state: cut with proposed scope and ACs, promotion on the user ruling | Cutting 248d open with one branch assumed (rejected: pre-empts the user's product call and strands the other branch's evidence); leaving integration un-ticketed (rejected: then the DR loop proof has no owner and parent AC5 cannot close) |
| 2026-10-08 | TKT-248a/b/c do not wait on TKT-207; only 248d touches 207 | The DR construction is specified end to end in accepted ADR-033 with pinned payloads and channels, so client and transport lanes need no 207 state to build and prove hermetically. Gating them on 207g would deadlock accepted crypto work behind an unrelated interim loop | Making 248a depend on 207e or 207g (rejected: 207e forbids L1 reachability by design — depending on it would be a contradiction, and 207g has no venue proof yet) |
| 2026-10-08 | Every Amendment 1 verify IOU is redeemed inside the consuming child (M, N, LRU and client backoff in 248a; wire encodings in 248a; group parity in 248b; server-side termination asserted in 248c AC5), never in the parent | A pin belongs to the lane that consumes it: the value, its test, and its reasoning stay in one file so a future change re-opens exactly one box. Parent-level pins would scatter evidence across two tickets for one number | A parent pins table (rejected: splits each number from its proof and doubles the close surface) |
| 2026-10-08 | SFrame, OOB confirmation, LT delegation, and production hardening stay out with named owners and triggers | Each is a real decision with a different owner and trigger (SFrame needs its D6 trigger; OOB needs a UX lane; delegation needs the sign_key_p ruling; hardening needs a proven loop). Absorbing any of them turns a bounded crypto build into an open program with no close bar | Bundling SFrame now (rejected: D6 explicitly defers it and the counter-space mapping is undesigned); bundling OOB fingerprints (rejected: UX work with no owner in this family) |
| 2026-10-08 | Promotion review (frontend, backend, architect lanes) returned HOLD on 248a, 248c, and parent with precise fixes; all applied before any flip: Ed25519 micro-slice plus license owe (248a), ADR-pins-own-contract call (248a, 248c, waves stand), AC5 termination (248c), R2 and R3 acceptors (248b), exact probe URLs, roster annotation | Reviewers defined done literally (no-self-accept on the cutter's own family); executing their prescriptions verbatim is mechanical, so no second review round is opened — any deviation from the prescribed fixes would re-open it (Refs: session 2026-10-08 promotion reviews) | Re-dispatching full re-review for prescribed fixes (rejected: cost without signal; the gate diff plus this row is the audit trail); flipping without fixing (rejected: HOLD means HOLD) |
| 2026-10-14 | Record user ruling 2026-10-14 on the 207 migration posture: Branch A — re-cut 207e to DR now (interim E2EE replaced, interim-deny re-scoped, loop proves DR); TKT-248d opens on Branch A only | User ruled Branch A 2026-10-14 with carried reasoning: zero implementation landed anywhere in 207e/c/b/g so re-cut costs AC text not code; avoids double implementation plus migration project plus dual security reviews; avoids shipping weaker interim crypto to real sessions; 248a/b/c done and ADR-033 accepted so the dependency is ready; guardrail — seam design (207e to DR consumption contract plus 207g DR-frame assertions plus interim-deny rescope) is timeboxed, fallback to Branch B if it stalls | Branch B interim-first plus later DR migration (not taken: retained as the fallback if the timeboxed seam design stalls) |

## Acceptance criteria

- [ ] **AC1** — [TKT-248a](TKT-248a-client-one-to-one-chain.md) is `done`. Pass bar: `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-248a-client-one-to-one-chain.md` exits 0.
- [ ] **AC2** — [TKT-248b](TKT-248b-small-group-chain.md) is `done`. Pass bar: `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-248b-small-group-chain.md` exits 0.
- [ ] **AC3** — [TKT-248c](TKT-248c-signal-dh-transport.md) is `done`. Pass bar: `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-248c-signal-dh-transport.md` exits 0.
- [ ] **AC4** — [TKT-248d](TKT-248d-207-integration-migration.md) is `done`. Pass bar: `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-248d-207-integration-migration.md` exits 0.
- [ ] **AC5** — **parent-owned composed DR proof:** after AC1–AC4 are checked, a 1-1 session performs the full DR lifecycle on the live venue — DH exchange over the ticket channel, media both ways under epoch keys with at least one epoch advance observed on each side, DH rotation healing, then teardown with key material zeroized. Pass bar: the run output (executed by TKT-248d's testing lane and pasted in this ticket's Verification) shows two peers on one `router_id`, non-zero inbound and outbound RTP counters on both, an epoch increment on both chains, and post-teardown zero rooms plus rejected TURN credential. The parent DRI (backend-lead) checks this box against that paste — one file never plays and referees. Per the STOP LINE, an unreachable venue is recorded not-run with the exact missing path and this box stays unchecked.

## Verification

_(filled at close — commands and outputs pasted here and in `## Audit`)_

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| pending | testing + QA agents | QA gate: child suites re-run green at close | pending — parent carries no suite of its own; children's green runs are the evidence |
| pending | devops-qa | Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` | pending |
| pending | backend-lead | Close verdict + commits | pending — verify AC1–AC5 ticked, SHAs in the subticket map, QA + doc integrity cited, Status to done |

## Risks / open questions

- **Posture ruled Branch A 2026-10-14 (248d start gate closed).** The re-cut-vs-migrate call is made and recorded (Decision log 2026-10-14, this file and TKT-248d): TKT-248d opens on Branch A only, and wave 3's posture gate is discharged. Residual risk: the timeboxed seam design stalls — the ruling's guardrail falls back to Branch B (interim-first 207 plus recorded later DR migration). Not a blocker on 248a/b/c.
- **Concurrent lanes.** The 207 family is active in the same tree; assume interleaved edits at all times, stage by explicit pathspec, never revert another lane (house-rules concurrency protocol).
- **TOFU and session_id-confirmation residuals are future work.** Accepted LOWs in the ADR; they are not boxes here and need no ticket until a hardening lane names one.
- **`verify` pins could surprise.** M, N, LRU caps, and backoff constants are proposed values — if implementation measurement contradicts one, the owning child records a new decision-log row with evidence rather than silently drifting.
