<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207v — `G-SIGNAL-AUTH-PROVENANCE` re-derivation for the wave-1 join ticket

- **Type:** docs
- **Priority:** P3
- **Tags:** backend, security, docs
- **Status:** draft
- **Responsible agent:** project-manager (next action: dispatch)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-11-04); backend-auth (implementer lane, pending — consulted, NOT a verdict giver); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-11-04
- **Linked sessions:** `docs/sessions/2026-11-04.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) `accepted` 2026-10-22 (Deferred row 5); [TKT-207a](TKT-207a-precode-gates.md) (the recorded bounds being re-scoped, not re-set)

## Goal

Backend-auth records the re-derived `G-SIGNAL-AUTH-PROVENANCE` numeric bounds for the wave-1 join-ticket plane — `jwks-max-age` against the wave-1 kid-cache, the carried-over revocation-propagation (60 s) and unauthenticated-socket deadline (5 s), and the NEW join-ticket TTL and skew inputs — so TKT-207t (mint), TKT-207u (provisioning) and TKT-207w (verification) consume numbers instead of inventing them.

## Background / context

Deferred row 5: "`G-SIGNAL-AUTH-PROVENANCE` re-derivation — `jwks-max-age` against wave 1's kid-cache (not vacuous), the revocation-propagation bound (60 s) and the unauth-socket deadline (5 s) carried over, and the NEW join-ticket TTL and skew inputs"; owner backend-auth, blocks "Production signaling-auth admission (upheld from ADR-022:151)". [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) D3 re-scopes: "`jwks-max-age` is NOT vacuous: there IS a key cache to bound — wave 1's kid-cache (`auth.rs:101`, governed by `jwks_max_age_secs` and the fail-closed unknown-kid rule) and, from wave 2, the public-key cache … The revocation-propagation bound (60 s) and the unauthenticated-socket deadline (5 s) carry over unchanged, consumed here and not re-set by this ADR. The join-ticket TTL and skew are NEW inputs for backend-auth … backend-auth owns that re-derivation; this ADR sets and changes no numeric bound." The three bounds were recorded and security-approved in [TKT-207a](TKT-207a-precode-gates.md). The join-ticket freshness numbers (TTL, clock-skew tolerance) are not part of the paper posture's bound set — the paper posture never named the join ticket's own freshness numbers.

## Scope

- In scope:
  - The re-derivation record: the five numbers — `jwks-max-age` (against wave 1's kid-cache), revocation-propagation 60 s (carried), unauthenticated-socket deadline 5 s (carried), join-ticket TTL (new), clock-skew tolerance (new) — each with its unit, its source measurement, and whether it is carried or new.
  - The `jwks-max-age` derivation against the wave-1 kid-cache semantics (the `jwks_max_age_secs` govern, the fail-closed unknown-kid rule) — the bound is re-derived against that mechanism, not inherited from a vacuous reading.
  - Recording the numbers where the consumers (TKT-207t/207u/207w) can read them: this ticket's record + the `## G-SIGNAL-AUTH-PROVENANCE` bounds table it owns (TKT-207a's table, amended by reference — never rewritten history).
- Out of scope / non-goals:
  - Any code change: no constants landed, no cache wired, no RPC stamped — this ticket produces the record; the three consumers apply the numbers.
  - Re-litigating the carried 60 s/5 s values (consumed, not re-set), wave-2 bounds (the public-key cache's rotation bound rides wave 2), and the prod-profile marker (Deferred row 16).
- Boundary statements:
  - `jwks_max_age_secs` code constant — TKT-207v owns the VALUE recorded; TKT-207u owns applying the value in the seeding composition. A value with no consumer is a paper posture; a consumer with no value invents one — the boundary is the record.
  - Join-ticket TTL/skew — TKT-207v owns the two numbers; TKT-207t owns stamping `exp`/`iat` from them, and signal's `validate_ticket` owns enforcing them.
  - TKT-207a's recorded bounds — consumed as the baseline, never edited here; corrections land as a new dated row in this ticket.
  - Backend-auth's role is consulted, NOT a verdict giver (Deferred row 5): this ticket records backend-auth's derivation; it does not make backend-auth the acceptor of any consumer's close.

## Implementation details

- Record shape (pinned): a bounds table — Bound | Value | Unit | Status (carried / re-derived / new) | Source measurement | Consumer — with exactly the five rows: `jwks-max-age`, revocation-propagation, unauthenticated-socket deadline, join-ticket TTL, clock-skew tolerance.
- The `jwks-max-age` row states its mechanism: wave 1's kid-cache (`auth.rs:101`) governed by `jwks_max_age_secs`, fail-closed unknown-kid (`:320` `unwrap_or(true)`) — the bound is on stale-kid refusal latency, not on a fetch cycle (no HTTP fetch exists in wave 1).
- TTL/skew rows name their freshness basis: TTL is the join ticket's `exp − iat` lifetime (the reconnect window ADR-022:145's "fetch a fresh ticket" form bounds); skew is the signer/verifier clock tolerance `validate_ticket` applies before TTL evaluation.
- No value is set without a one-line derivation (compression budget, staleness window, reconnect cadence) — a bare number is not a bound.

## Reproduction

**Steps to reproduce**

1. `rg -n 'TTL|skew' docs/tickets/TKT-207v-auth-provenance-bounds.md` → exit 1 (the record does not exist).
2. The consumers' freshness numbers today: `rg -n 'exp|ttl' apps/signal/src/rtc/signaling/auth.rs` shows evaluator code but no recorded bound it derives from.

**Expected:** after this ticket, the five-number record exists with derivations; the same probe finds the TTL and skew rows.

**Actual:** the production gate `G-SIGNAL-AUTH-PROVENANCE` cannot be evaluated for the wave-1 plane — two of its inputs (TTL, skew) exist nowhere in the corpus, and `jwks-max-age` still reads as vacuous from the paper posture.

**Reproduces on:** HEAD at cut (2026-11-04).

**The build** — the bounds record described above, with `Refs: TKT-207v` on the landing commit.

## Plan

1. Re-derive `jwks-max-age` against the wave-1 kid-cache mechanism (above); confirm the 60 s and 5 s carried values against the TKT-207a record.
2. Derive the join-ticket TTL and clock-skew tolerance with one-line derivations each.
3. Write the five-row bounds table (shape pinned above) into this ticket; cite it from TKT-207t's handoff line (a line, not an AC of this ticket).
4. QA gate (owner: testing + QA agents + team lead): the ticket is doc-only — QA runs the mechanical probes in the ACs; the static gate is the doc-integrity gate (`node scripts/gate-doc-integrity.mjs`), and the team-lead code review applies to any constant or code this ticket touches (none planned — if constants land, the full seven-criteria review with `A` floor applies and the grade is recorded in `## Audit`).
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | **Cut as TKT-207v under TKT-207: ADR-022b Deferred row 5 (`G-SIGNAL-AUTH-PROVENANCE` re-derivation).** | Production signaling-auth admission (ADR-022:151) is gated on these bounds, and two of the five inputs exist nowhere; backend-auth owns the derivation per D3. Lettered child per the family convention. | Fold into TKT-207t (rejected: the RPC's lane cannot set its own freshness bounds — the bounds are the pre-production admission gate's inputs, owned by backend-auth, not by the build they gate) / number it 311 (rejected: the family's children are lettered) |
| 2026-11-04 | **Type `docs` — no code lands here — and Priority P3 at cut.** | The deliverable is the record; consumers apply the numbers (README P3: enabling work on an accepted decision). Folding constant-landing into this ticket would blur the value/application boundary the Scope pins. | Type `research` (rejected: the record is a decision artefact other tickets cite, not an open question) |

## Acceptance criteria

- [ ] **AC1** — The bounds table exists with all five rows. Pass bar: `rg -n 'jwks-max-age|revocation-propagation|unauthenticated-socket|TTL|skew' docs/tickets/TKT-207v-auth-provenance-bounds.md` → exit 0 with five matched row lines.
- [ ] **AC2** — Each row carries its status. Pass bar: `rg -n -i 'carried|re-derived|new' docs/tickets/TKT-207v-auth-provenance-bounds.md` → exit 0; the 60 s and 5 s rows read as carried, the TTL and skew rows as new.
- [ ] **AC3** — Each row carries its source measurement. Pass bar: `python3 -c "import re; t=open('docs/tickets/TKT-207v-auth-provenance-bounds.md').read(); assert t.count('Source measurement')>=1"` → exit 0.
- [ ] **AC4** — No code changed. Pass bar: `git diff --stat HEAD -- apps/ proto/` → empty output (docs-only diff).

## AC waivers

## Verification

Cut-time baseline (2026-11-04), run by the cutter:

```
rg -n 'TTL|skew' docs/tickets/TKT-207v-auth-provenance-bounds.md → exit 1 (absent, as expected)
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | supervisor (author/cutter) | Cut: ticket filed, no code landed | Status `draft`; QA gates pending (`pending` roster) |

## Files touched (TKT-207v)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207v-auth-provenance-bounds.md | cut (this file) | this commit |
| docs/tickets/README.md | index rows (PM-owned; mirrored in the same pass) | this commit |
| docs/tickets/TKT-207-live-session-connect.md | parent subticket-map rows | this commit |

## Risks / open questions

- **A paper posture until consumers apply it.** The gate that matters is consumers reading the record — TKT-207t's handoff line is where this becomes load-bearing, never an AC here (AC STANDARD rule 3).
- **Skew interacts with TTL enforcement at signal.** A TTL shorter than the skew window is unusable; the record should note the ordering (validate skew, then TTL) so TKT-207w's verifier does not stack them.
