# Ticket: Burst enforcement hardening (production burst turn-on)

- **Type:** feature
- **Priority:** P4
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Created:** 2026-10-03
- **Linked sessions:** `docs/sessions/2026-10-03.md`

## Goal

When product approves burst turn-on, production wiring enforces the ratified burst tiers, so availability queries charge both the sustained and burst buckets live instead of sustained-only.

## Background / context

User ruling 2026-10-03 (direct): production burst stays NIL at launch (sustained-only); burst turn-on is a prod-hardening feature. It settles R5 (`TKT-206b-counter-dimension-port-build.md:237` — production burst `nil`, owner product for the decision plus backend-lead for the wiring ticket, trigger launch/product decision to enforce burst live) as keep-nil-interim, and this ticket owns the future flip.

The consumer already carries the burst tier: `apps/core/internal/availability/query.go:61-90` takes an optional `Burst` counter, and the only production construction passes `nil` at `apps/core/internal/server/availability_wiring.go:60` (`availability.NewCallerLimiter(counter, nil, metrics)`). Threshold VALUES are settled and only cited here, never re-derived: L1 60/min + 15/10s, L2 30/min + 8/10s, L3/L4 120/min + 30/10s, L5 10/min record-only withdrawn with no burst tier (`TKT-205-rate-limit-threshold-decision.md:165-171`, ratified `:186`, closed done).

## Scope

- In scope:
  - Flip `availability_wiring.go:60` from `nil` to a live burst counter (values read from the ratified table — never re-derived here).
  - Burst-on adversarial gate run (existing availability/cache/server suites with burst wired live).
  - Rollout note recorded in this ticket before landing (canary/feature-flag or launch-window sequencing).
  - Handoff: turn-on approval owner is product — this lane starts only on that approval.
- Out of scope / non-goals:
  - Threshold VALUES (settled by the ratified decision; no retune here).
  - Sustained-only launch posture (stands until product approves turn-on).

## Prerequisites

N/A-with-venue — no live infra required. Venue is the repo checkout plus the Go toolchain (`apps/core` hermetic suites; no Valkey). STOP LINE: if the toolchain or checkout is unavailable, record the missing path and stop; never improvise access, never substitute shared venues.

## Plan

1. `backend-lead` flips `availability_wiring.go:60` to construct and pass the live burst counter (values per the cited ratified table).
2. Run the burst-on gate (AC2) plus `go vet` (AC3) in `apps/core`.
3. Record the rollout note (canary/feature-flag or launch-window sequencing) in this ticket.
4. Land only after product turn-on approval (handoff above).

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-10-03 | Keep-nil interim settled; this ticket owns the future flip | User ruling 2026-10-03 (direct): sustained-only at launch, turn-on is prod-hardening. The R5 residual already named the owner pair (product decision + backend-lead wiring) and the trigger (launch/product decision to enforce burst live), so keep-nil is a recorded decision with an owner and trigger, not drift | Leave the flip inside the closed build (rejected: reopens a done lane for launch-gated rollout work); flip now without approval (rejected: contradicts the direct ruling) |
| 2026-10-03 | Priority P4 (provisional, `verify` — product-DRI ratification) | A ruled control that exists but is unenforced with no live exposure matches P4 verbatim (sustained-only is safe at launch). Not P5 (no product-behaviour change — this flip changes enforcement). Not P3 (nothing's close bar waits on it — launch proceeds sustained-only) | P5 to align with the port build (rejected: that level marked a no-behaviour port; this is the behaviour flip); P3 (rejected: no blocked downstream today) |
| 2026-10-03 | Scope is wiring flip plus burst-on gate plus rollout note; values out | Values were ratified and closed; re-tuning here would re-decide a closed decision with no new evidence, against the no-silent-retune rule | Retune a ceiling in this ticket (rejected: closed decision, no traffic evidence) |

## Acceptance criteria

- [ ] Production limiter construction passes a live burst counter (the `nil` burst argument is gone). Bar: `rg -n "NewCallerLimiter\(counter," apps/core/internal/server/availability_wiring.go` → expected the matched line carries a constructed burst counter instead of `nil`, exit `0`; plus `go build ./internal/server` (workdir `apps/core`) → exit `0`.
- [ ] Burst-on gate run is green with burst wired live. Bar: `go test ./internal/availability ./internal/cache ./internal/server -count=1` (workdir `apps/core`) → expected exit `0`, all three packages `ok`.
- [ ] Static analysis is clean on the touched packages. Bar: `go vet ./internal/availability ./internal/cache ./internal/server` (workdir `apps/core`) → expected exit `0` with empty output.

## Verification

Draft — no runs yet. Bars will be pasted here verbatim on execution (flip probe output, gate run, vet run).

## Risks / open questions

- **Turn-on approval is the start gate.** Handoff owner: product. Lane starts only on recorded approval; sustained-only remains the safe interim.
- **Mixed-fleet burst during rollout:** replicas on the old wiring do not charge the burst bucket until the deploy completes — accepted shaping-only asymmetry, sequenced by the rollout note.
- **Valkey counts stay approximate** under `allkeys-lru` early eviction — the rollout note must not promise exact enforcement.
