# Ticket: Query hardening build

- **Type:** feature
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** backend-api
- **Created:** 2026-09-22
- **Depends on:** TKT-147 (design: rate-limit + cap + authZ + export-refusal rules, which needs TKT-142)
- **Linked sessions:** `docs/sessions/2026-09-22.md`

## Goal

The availability query endpoint enforces the TKT-147 rules — rate limits, server-side pagination caps, caller authZ, and bulk-export refusal — proven by adversarial tests.

## Background / context

TKT-147 (design-only) specifies rate-limit dimensions, pagination caps incl. the 30-day ceiling, caller authZ views, and export-refusal shapes. This ticket implements them in the query handler(s). Related: ADR-007 §1.2/§4, TKT-142 (schema).

## Scope

- In scope:
  - Rate limiting (per caller + per provider target).
  - Server-side pagination caps; 30-day ceiling regardless of request params.
  - Caller authZ (consumer/provider/platform views) + explicit bulk-export refusal.
  - Adversarial tests (limits, caps, authZ, export refusal).
- Out of scope / non-goals:
  - Slot-generation caching (Valkey row, ADR-007 Deferred).
  - Result ranking/relevance (TKT-106c).

## Plan

1. Implement rate limiting + pagination caps + caller authZ checks.
2. Implement bulk-export refusal guard.
3. Cover with tests incl. adversarial parameter combinations.

## Handoff from TKT-147 (design 2026-09-23 — normative input, code lives here)

Rule spec: `docs/tickets/TKT-147-availability-query-hardening.md` §§2–5
(L1–L5 rate limits incl. fail-closed 429 `RATE_LIMIT_UNAVAILABLE`;
P1–P6 pagination caps incl. 30-day ceiling; A1–A7 authZ matrix;
E1–E6 export-refusal shapes + ADV-1–ADV-6 adversarial analysis).
Enforcement points are NEW (no handler exists yet — §1 absence proof):
create `internal/availability/query.go` (or equivalent), reuse
`bookingconfig.ShapeFeedForConsumer` for reason-stripping, Valkey counters per
ADR-023 key family. Required test list (executable, from TKT-147 §6):
NT-Q1–Q5 (limits incl. L2 isolation + anon precedence), NT-Q6–Q9
(caps incl. `WINDOW_TOO_WIDE`/`PAGE_TOO_LARGE`/`UNKNOWN_PARAM` +
past-start clamp flag), NT-Q10 (matrix incl. provider-other bookable-only
200 + zero-hit `reason|name|status` scan), NT-Q11–Q15 (fail-closed,
ADV-1 precedence, ADV-3 sweep bound, ADV-5 empty-past, shape fixture).
Threshold values stay PROPOSED-pending-product — do not retune silently;
record any change in this ticket's decision log.

### Security review follow-ups (endorse-with-follow-ups, 2026-09-23)

Recorded by backend-api; TKT-147 stays sealed (closed record — nothing above
rewritten). Each item is build work owned HERE:

1. Re-verify TKT-147 §2 against ADR-023 at acceptance (fail-closed rule may move
   while ADR-023 is draft); add a Valkey-eviction-rate metric on limiter counters
   (LRU-reset approximation visibility, cf. TKT-147 §2 LRU note).
2. Prove denial/hit audit emission under scraping is sampled/aggregated async,
   never sync-per-hit (DoS-amplifier guard, cf. TKT-147 §5 residual risk) +
   add a volume test: sustained at-limit hammering must not grow per-request
   handler latency past the pinned budget (NT-Q16).
3. File/confirm the `slot_duration_minutes` floor ticket (TKT-103-adjacent,
   cf. TKT-147 §3 scale note); load-test L1 generation cost for 5-min-duration
   providers and record the worst-case rows/sec before acceptance (NT-Q17).
4. Extend NT-Q10: same-`kid` cross-org admin query → 403 + denial audit
   (`providers.org_id` join proof, mirrors TKT-145 NT-R6) + consumer cross-`kid`
   query → 403 + denial audit (NT-Q10b).
5. Record the Sybil assumption explicitly in this ticket's decision log: L1/L2
   bounds hold per-identity, not per-human; add authenticated-IP velocity signal
   as a fraud-layer follow-up ticket (not a blocker here).
6. New negatives: forged/tampered opaque cursor → 422 (or 403 — pin one, NT-Q18);
   duplicate / case-variant / percent-encoded query keys (`cursor` vs `Cursor`
   vs `%63ursor`) → `UNKNOWN_PARAM` (NT-Q19); body-carried query params on this
   GET must be ignored-or-rejected — pin ONE behavior in code + test it (NT-Q20).
7. Pin P5×P6 evaluation order (past-clamp before future-refuse, or refuse-first —
   pin one, NT-Q21 covers both orders); pin `start_date` tz interpretation
   (provider tz per TKT-147 P5 — assert with a tz-boundary fixture); pin the 429
   `Retry-After` value source (window-reset vs fixed backoff — pin one) + assert
   no-cache headers (`Cache-Control: no-store`) on all 429/422 (NT-Q22). Also pin
   A3-vs-NT-D3 dual enforcement in one test: provider-other slot query → 200
   bookable-only AND same caller's direct block/override row read → 403,
   asserted together so the handler cannot conflate browsing with management
   (NT-Q23).

Citation-drift note (recorded here, NOT fixed in TKT-147 — sealed record):
TKT-147 §2 cites `TKT-155b:28` for the day-view browsing pattern; the day view
is actually `TKT-155b:26` (`:28` is hold-countdown copy). Reading `:26` instead
changes nothing about the thresholds — noted so TKT-153 does not propagate it.

## Decision log (reasoning required)

| Date       | Decision                                    | Reasoning                                                                                                                                                                                                                                                                                                    | Alternatives rejected (and why)                                                                            |
| ---------- | ------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------- |
| 2026-09-22 | Cut as build split from TKT-147 design      | Server-side guards need code + adversarial tests gated on the rule spec                                                                                                                                                                                                                                      | Client-only pagination (rejected: trivially bypassed)                                                      |
| 2026-09-24 | Open on TKT-147 done (design→build handoff) | TKT-147 closed `done`; index handoff rule requires recorded `Build:`/`Depends` dependents to open with handoff verified — rule spec + NT-Q1–Q15 + follow-up NT-Q16–Q23/Q10b already handed into §§Handoff; review verdict ready-with-notes (safe to start, acceptance still gated on threshold/product pins) | Hold in draft (rejected: would leave the build closed while its design is done, stalling the engine phase) |

## Acceptance criteria

- [ ] Rate limit enforced (caller + target); pagination caps + 30-day ceiling hold against adversarial params.
- [ ] AuthZ views differ correctly; bulk-export-shaped request refused with regression test.
- [ ] `go test ./...` passes with ≥60% coverage on touched `internal/` packages.
- [ ] `go vet ./...` reports no issues; code merged.

## Verification

Not yet run.

## Risks / open questions

- Over-tight limits could degrade legitimate browsing; needs product input on ceilings.
- Rate-limit store (Valkey) fail-open/closed choice must be stated explicitly.
