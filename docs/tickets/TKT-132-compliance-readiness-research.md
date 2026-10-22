# Ticket: Regulatory compliance research + prod-hardening readiness

- **Type:** research
- **Tags:** research, security, docs
- **Status:** done
- **Responsible agent:** Supervisor
- **Created:** 2026-09-19
- **Linked sessions:** `docs/sessions/2026-09-19.md`
- **Linked tickets:** TKT-131 (PII + age brackets), TKT-127/TKT-128 (PII-at-rest), TKT-125 (booking PII), TKT-099 (email sender), TKT-093 (settlement)

## Goal

A single evidence-backed research doc (`docs/research/compliance-readiness.md`) maps the regulatory requirements that apply to this product (privacy + electronic communications + minors) and converts them into a concrete prod-hardening backlog — so compliance work is planned from sources, not improvised.

## Background / context

- Product: white-label multi-tenant B2B2C booking marketplace (providers + consumers, email notifications, bookings/payments, minors possible per TKT-131 age brackets, self-hosted posture).
- Current posture (strong on technical measures, thin on legal/operational): blinded-at-rest PII + boundary-only email decrypt (TKT-127), generic-error/no-enumeration auth, consent receipts (tenancy-data), age-bracket mechanism proposed with all thresholds `verify` (TKT-131). Missing: lawful-basis records per purpose, processor DPAs, retention/erasure definitions, breach runbook, DSAR tooling, DPIA.
- Prior chat established: mechanism satisfies the technical-measure half; legal half (basis, contracts, retention, jurisdiction) is open.

## Scope

- In scope:
  - GDPR/UK GDPR + ePrivacy (email-notification consent rules), US state privacy (CCPA/CPRA-led, 2026 landscape), COPPA (ties TKT-131), CAN-SPAM (and TCPA only if SMS in scope — else noted out).
  - Per-requirement: what the rule demands, product applicability, current-state gap, hardening item. Every material claim carries a source URL; uncertain items tagged `verify`.
  - Hardening backlog ordered (launch-blocking vs post-launch), each item with owner + ticket pointer (new or existing).
- Out of scope / non-goals:
  - Legal advice or compliance certification claims (research only; product/legal own assertions).
  - PCI-DSS deep dive (payments via Stripe/Kill Bill — processor inherits; note boundary only).
  - SOC 2 / ISO 27001 certification programs (may list as optional follow-up, not researched in depth).
  - Implementing any hardening item (follow-up tickets own build).

## Plan

1. Supervisor creates ticket + delegates 3 parallel research slices (EU/email, US-state + COPPA, current-state gap analysis → backlog).
2. Subagents return sourced reports; Supervisor synthesizes `docs/research/compliance-readiness.md`.
3. Supervisor verifies (every material claim sourced, no bare assertions, no compliance guarantees) and closes.

## Decision log (reasoning required)

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-09-19 | New ticket TKT-132 (research type) | Long-running, multi-source research with broad scope — textbook ticket-first case. | Unticketed chat research (rejected: findings need a durable, indexed, decision-logged home) |
| 2026-09-19 | Three parallel slices (EU/email · US+COPPA · gap-to-backlog) | Jurisdictional research is independent; gap analysis depends on architecture docs, not on the other slices' output — all three can run parallel against the same source tree. | Sequential (rejected: slower, no dependency justifies it) |
| 2026-09-19 | Output under `docs/research/` (not architecture/) | Findings are evidence + proposal, not accepted design; architecture/ is for canonical decisions. Promotion to arch docs happens via follow-up ADR/tickets. | Direct architecture doc (rejected: would assert decisions before review) |
| 2026-09-19 | No compliance guarantees in the doc | Only product/legal can assert compliance; repo rule tags uncertain items `verify`. | "GDPR-compliant" language (rejected: no authority, jurisdiction-dependent) |
| 2026-10-22 | **The deliverable is committed and the recorded evidence is corrected; the doc is NOT re-researched here.** | The research doc was revised on 2026-10-12 — after this ticket closed — and was **never tracked in the repository**, so a `done` ticket's artifact lived only on disk; and the ticket's Verification recorded 28 source URLs where the file carries 58. Both are corrected: the doc is committed, and the Verification is re-stated against the current file. | Re-research the doc under a new ticket (rejected: the content is still as-of 2026-09-19 and its §6 names the re-check triggers — a refresh is a new slice, and the operating jurisdictions are still undecided, so the scope of a refresh is product/legal's call); amend the ticket's recorded counts to fit the old claim (rejected: the record must describe the file, not the other way round); leave the doc untracked (rejected: a `done` ticket's deliverable must be in the repository). |

## Acceptance criteria

- [x] `docs/research/compliance-readiness.md` exists covering GDPR/UK GDPR, ePrivacy + CAN-SPAM (notifications), US-state landscape, COPPA, with per-requirement applicability + gap + hardening item.
- [x] Every material regulatory claim carries a source URL; no bare assertions; uncertain items tagged `verify` with owner.
- [x] Hardening backlog ordered (launch-blocking vs post-launch) with owner + ticket pointer per item.
- [x] No compliance certification language; research-only disclaimer present.

## Verification

Supervisor-verified 2026-09-19, and **RE-VERIFIED 2026-10-22 against the file as it now stands**: doc on disk (128 lines, 26,261 bytes); **58 distinct source URLs** (official texts EUR-Lex/ICO/EDPB/FTC/CPPA preferred, secondary labeled) — the 2026-09-19 pass recorded **28**, and the file was revised on **2026-10-12**, after this ticket closed, so the recorded count did not describe the file; **23 `verify` markers**; only "compliance guarantee/certification" strings are the required disclaimer + Art. 28 statutory language; three slice reports returned (EU/email, US+COPPA+CAN-SPAM/TCPA, 12-control gap analysis → 15 launch-blocking + 10 post-launch items). Research-only — no code, `go test`/`go vet` N/A. Uncommitted (no commit requested).

## Audit

_(QA + doc-integrity verdicts and the close evidence are recorded here at close)_

**2026-10-22 — the deliverable was UNTRACKED and is now committed.** `docs/research/compliance-readiness.md` was never added to the repository, so a `done` ticket's artifact existed only on disk. It is committed with this change.

**2026-10-22 — the ticket's recorded evidence did not describe the file.** The 2026-09-19 verification recorded 28 source URLs; the file carries **58 distinct** URLs and was last modified **2026-10-12**, three weeks after the ticket closed. The Verification section is re-stated above against the current file. The ACs still hold (the doc exists; every material claim carries a source URL; the backlog is ordered with an owner and a ticket pointer; there is no compliance-guarantee language) — it is the *recorded counts* that were stale, and the deliverable that was uncommitted.

**The doc's own as-of (2026-09-19) is unchanged and is still what the content says** — every internal date marker is 2026-09-19 and its US-state section is explicitly *"as of Sept 2026 — fast-moving, `verify` before building"*. A refresh is **a new research slice against §6's own re-check triggers**, not a re-opening of this ticket; it is not done here because the scope of a refresh is product/legal's call (the operating jurisdictions are still undecided — the ticket's own Risks).

## Risks / open questions

- Regulations evolve (2026 US-state landscape moves fast) — doc carries an as-of date and re-check pointer.
- Operating jurisdictions undecided — doc assumes EU + US exposure; product to confirm (narrows/broadens scope).
- Breach-notification timelines, DPO requirements, DPIA triggers need product/legal confirmation per jurisdiction of establishment.
