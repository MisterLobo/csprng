# Ticket: Threshold-based auto-to-manual peak switch

- **Type:** research
- **Priority:** P9
- **Tags:** backend, architecture, research
- **Status:** closed
- **Responsible agent:** research-lead
- **Agents (lifecycle):** supervisor; product; architect; explore; project-manager (index row c99d2bf5)
- **Created:** 2026-10-14
- **Linked sessions:** `docs/sessions/2026-10-14.md`

## Goal

Decide whether a provider-set threshold (with system default fallback) that flips auto-confirm to manual-approve when exceeded is desirable, and if so define its semantics without breaking the adopted approval-mode and settlement model.

## Background / context

User proposal 2026-10-14: provider can set a threshold (or use system-default) for auto-confirmed bookings; if exceeded then detected as peak and switch to manual approve.

Related: [ADR-007](../adr/ADR-007-booking-scheduling-engine.md) booking engine (PENDING→HELD→CONFIRMED, 48h manual window); [TKT-177](TKT-177-approval-mode-hold-timeout.md) approval-mode auto default with per-block manual opt-in (draft); [marketplace-settlement-model](../architecture/marketplace-settlement-model.md) deposit+balance; prior Q&A: no system peak mechanism exists, peak today is provider-arbitrary per-block curation.

## Scope

- In scope:
  - Evaluate threshold semantics (what is counted, window, per-block vs per-provider vs per-service, hysteresis, pin-at-hold interaction)
  - Evaluate risks (flapping, gaming, held-inventory concentration, audit attribution, MoR/settlement impact)
  - Recommend adopt / reject / alternative with reasoning
- Out of scope / non-goals:
  - No schema change in this ticket (Go-first chain not triggered)
  - No implementation, no migration, no code change
  - No surge-pricing decision (approval routing only)

## Plan

1. Product lane: desirability, actor control (provider vs tenant vs system default owner), UX for threshold setting, alternative (static per-block manual) comparison.
2. Architect lane: state-machine impact (resolved-mode pinning, auto->manual transition mid-flight, timer/refund/audit implications), counting source and race safety.
3. Explore lane: ground in current code (approval_mode absent, Confirm/Reject, Timer-B 48h, OccupiesSlot, provider_settings) and name minimal seam if adopted.
4. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-14 | Cut TKT-268 as P9 research (not build) | User asked "what do you think" — problem unsettled, no downstream blocked; P9 per index scale; build would need accepted ADR + TKT-177 first | Cut as P3 build (rejected: TKT-177 still draft, ADR-029 draft, no accepted decision to build on) |
| 2026-10-14 | Verdict: REJECT dynamic threshold auto-to-manual switch, keep static per-block manual curation (product lane) | Peak curation already covered without new states per 2026-09-25 decision and TKT-177; threshold undefined on metric, window, scope, hysteresis, pin-at-hold; mid-day firing violates pin-at-hold predictability; peak-day flip maximizes 48h HELD pile when review bandwidth is lowest; tenant absorbs MoR refund churn on best revenue day; gaming cheap with no counting writer | Adopt threshold (rejected: nondeterministic fate, unauditable with two-valued approval_source, trust cost on highest-intent day); scheduled-mode-override as new instrument (rejected: that is per-block manual with nicer editor, belongs to TKT-155a) |
| 2026-10-14 | Verdict: REJECT count-triggered flip, keep TKT-177 static routing as peak mechanism (architect lane) | Builds on unlanded foundation since approval_mode has no column in code and TKT-177 is draft; re-opens settled nondeterminism ruling; turns deterministic audit trail into counterfactual one needing counter value at instant N; couples hot write path to new reader-writer with no isolation story; manual routing concentrates HELD inventory under 48h Timer-B and maximizes refund churn at busiest period | Adopt now (rejected: no substrate, no writer, no hysteresis store); advisory badge only (recorded as legitimate fallback for separate product ticket, not this router); per-service thresholds (rejected: out of scope per TKT-177) |
| 2026-10-14 | Cost MEDIUM if ever adopted, recommend static per-block manual now (explore lane) | No counter, peak, threshold, or approval_mode identifier exists in Go or SQL under booking, availability, models, bookingconfig, or 000020 migration; threshold would need new durable counter plus race ruling, 2 plus config keys with precedence plus allowlist amendment plus Go-first migration, hold-path seam with pin-at-hold plus hysteresis, and TKT-143 audit row; no state-machine or money change needed so not large; static per-block manual needs only columns plus allowlist plus resolution-at-hold | Threshold now (rejected: extra counter, window, hysteresis, gaming surface for need static covers); defer threshold until static proves insufficient with named metric, window, scope, hysteresis |

## Acceptance criteria

- [x] AC1: Threshold proposal evaluated with adopt/reject/alternative verdict recorded in Decision log — pass bar: `test -f docs/tickets/TKT-268-threshold-peak-auto-manual.md && grep -q "Verdict" docs/tickets/TKT-268-threshold-peak-auto-manual.md` → exit 0
- [x] AC2: Counting semantics named (metric, window, scope, hysteresis, pin-at-hold rule) or explicitly deferred with owner — pass bar: `grep -Eq "metric|window|hysteresis|pin-at-hold|DEFERRED" docs/tickets/TKT-268-threshold-peak-auto-manual.md` → exit 0
- [x] AC3: Risks to approval-mode/settlement/audit named with mitigations or acceptances — pass bar: `grep -Eq "flap|gaming|HELD|audit|settlement|MoR" docs/tickets/TKT-268-threshold-peak-auto-manual.md` → exit 0

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
test -f docs/tickets/TKT-268-threshold-peak-auto-manual.md → exit 0
node scripts/gate-doc-integrity.mjs --quiet → exit 0 expected at close
```

Close verification (2026-10-14, owner research-lead):
```
AC1: test -f docs/tickets/TKT-268-threshold-peak-auto-manual.md && grep -q "Verdict" docs/tickets/TKT-268-threshold-peak-auto-manual.md → AC1 exit=0
AC2: grep -Eq "metric|window|hysteresis|pin-at-hold|DEFERRED" docs/tickets/TKT-268-threshold-peak-auto-manual.md → AC2 exit=0
AC3: grep -Eq "flap|gaming|HELD|audit|settlement|MoR" docs/tickets/TKT-268-threshold-peak-auto-manual.md → AC3 exit=0
node scripts/gate-doc-integrity.mjs --quiet → gate exit=0, VERDICT: PASS, TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=244 PLACEHOLDER=1 UNDATED=0
go test / go vet: out of scope — research-only ticket, zero code files touched in this ticket's scope (no schema, no implementation, no migration per Scope non-goals)
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-14 | supervisor | Ticket cut | Draft filed, pre-flight lanes pending |
| 2026-10-14 | supervisor | Pre-flight verdicts synthesized (product, architect, explore read-only) | All three lanes return REJECT threshold, keep static per-block manual; index row landed c99d2bf5; lead close pending |
| 2026-10-14 | research-lead | Close verdict: AC1 exit 0, AC2 exit 0, AC3 exit 0; doc-integrity gate exit 0 PASS REGRESSION=0 HISTORICAL-DISCLOSED=244 PLACEHOLDER=1 UNDATED=0; go test/go vet out of scope (research-only, zero code files touched); landing SHAs c99d2bf5 (index row), c1d6164f (verdict synthesis), f29a864a (session record) | Status → closed, reason "proposal rejected; static per-block manual stands" (unanimous REJECT, Decision log 2026-10-14 x3) — NOT done |

## Risks / open questions

- Threshold gaming (self-booking to force manual, or throttling to stay auto) — owner product.
- Flapping without hysteresis (auto↔manual oscillation within one day) — owner architect.
- Mid-flight holds must not reroute (pin-at-hold from TKT-177) vs threshold firing mid-day — interaction undefined.
- Who owns system default (tenant vs platform) and per-vertical overrides (TKT-103) — owner product.
- Counting source (derived bookings vs analytics) has no writer yet — owner architect.

## Files touched (TKT-268)

- `docs/tickets/TKT-268-threshold-peak-auto-manual.md` — ticket cut (draft, research)
