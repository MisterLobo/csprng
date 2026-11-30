<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331m — Anonymous-intake abuse controls + pending-record TTL decision

- **Type:** feature
- **Priority:** P4
- **Tags:** security, backend
- **Status:** draft
- **Responsible agent:** security
- **Agents (lifecycle):** project-manager (author/cutter); security (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); security (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

The anonymous stage-1 intake surface has measured, enforced abuse controls (edge throttling/rate limits) and a pinned pending-record lifetime (TTL for `pending_review` + rejected-row accumulation) — closing ADR-040's Deferred abuse-controls row and the round-10 TTL deferral with evidence instead of a standing residual.

## Background / context

[ADR-040 Deferred row 1](../adr/ADR-040-unauthenticated-provider-intake.md#L136): owner `security`, blocks acceptance of the intake's exposure statement, trigger "when the intake's abuse profile is measured". The exposure statement is ADR-040:122 (the anonymous surface "must therefore be abused — throttled, validated, and rate-limited at the edge (not decided here)"). The TTL deferral is ADR-040:96 (D7 Part 2: "no TTL is pinned by this ADR — deferred", owner `security` via the abuse-controls row) and the round-5 F residual at ADR-040:171 (caller-supplied submission keys are low-entropy; rejected pending rows accumulate with no TTL — both owned by the abuse-controls row). No ticket in the TKT-331 family owns either residual (verified: no abuse/TTL ticket in `ls docs/tickets/TKT-331*`).

## Scope

- In scope:
  - Measure the intake's abuse profile on the sanctioned scratch venue (submission rate per tenant/origin, duplicate-key rate, rejected-row accumulation rate) and record the measurements here.
  - Pin edge throttling/rate-limit controls for `POST /api/v1/providers/join/evidence` (gateway/edge layer; exact limits named at implementation from the measurements, recorded here before building).
  - Pin the pending-record TTL: expiry for unconsumed `pending_review` rows and a reaper/purge for terminal `rejected` rows (mechanism + duration named here; a migration if a column is needed, Go-first per `docs/architecture/migration-policy.md`).
  - Pin the low-entropy submission-key residual: either require gateway-minted keys (reject caller-supplied entropy below a named floor) or record why caller keys are acceptable with the throttling above.
- Out of scope / non-goals:
  - Building a WAF or CDN rule (infrastructure/configuration, not this ticket — the ticket ships the application-layer control + the recorded limits the edge implements).
  - Changing the D6 duplicate response shape (byte-identical idempotent return stands).
  - Any provenance/identity requirement on the intake caller (forbidden by D1 without a new ADR).

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| Edge throttling on the evidence route | Application-layer rate limit + recorded edge limits | Infrastructure (CDN/WAF) implements the recorded edge limits; this ticket never configures infra |
| Pending-record TTL | Lifetime pin + reaper/purge mechanism | TKT-331a owns the schema (this ticket adds a column only via Go-first migration, recorded here) |
| Duplicate-key entropy | Key-entropy floor or recorded acceptance | TKT-331b owns the D6 duplicate logic; this ticket never changes its response shape |

## Implementation details

- **Measurement (committed):** the abuse profile is measured first (named venue `pgtest` port 15432, named load shape, recorded counts) — limits are derived from measurements, never guessed.
- **Controls (committed):** gateway-side token-bucket/rate limit on the evidence controller path keyed by forced tenant + origin; values named in this ticket at implementation.
- **TTL (committed):** `pending_review` expiry duration + rejected-row purge schedule named in this ticket at implementation; the reaper reads only `status`/`created_at`/`updated_at` (never evidence values — none exist, D3 obligation 3).
- **Errors (committed):** throttled submissions return the generic denial shape (never an oracle — no distinction between throttled and absent).

## Plan

1. Measure the abuse profile on the scratch venue; record counts here.
2. Pin the throttle values + TTL durations in this ticket (Decision log row) before building.
3. Implement the gateway rate limit + TTL reaper (+ Go-first migration if a column is needed).
4. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./apps/core/internal/providerjourney/ ./apps/core/internal/journey/ ./apps/core/internal/authz/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./apps/core/internal/providerjourney/ ./apps/core/internal/journey/ ./apps/core/internal/authz/`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Cut as the owner of ADR-040 Deferred row 1 + the round-10 TTL deferral (owner `security`) | Both residuals are abuse-shape questions the ADR explicitly assigns to the abuse-controls row (ADR-040:96, :171), and the audit found no family ticket owning them. One ticket because the TTL reaper and the throttle are one abuse-profile decision: the measurements set both. | Separate TTL ticket — rejected: the ADR assigns TTL to the abuse row (ADR-040:96), splitting would orphan the trigger. Infra WAF ticket — rejected: hardening infra is configuration, not this ticket (house-rules D criterion). |

## Acceptance criteria

- [ ] AC1 — Abuse profile measured: this ticket's Verification carries the measured submission/duplicate/rejected counts from the named venue → exit 0 (measurements pasted, not estimated).
- [ ] AC2 — Throttle enforced: `go test ./apps/core/internal/providerjourney/ -run '^TestAnonymousIntakeThrottle$' -count=1 -v` → exit 0 with exactly 1 `--- PASS` line; the test asserts submissions beyond the pinned limit return the generic denial shape.
- [ ] AC3 — TTL reaper: `go test ./apps/core/internal/providerjourney/ -run '^TestPendingRecordTTLReaper$' -count=1 -v` → exit 0 with exactly 1 `--- PASS` line; expired `pending_review` and `rejected` rows are purged, live rows untouched.
- [ ] AC4 — No-oracle preserved: `go test ./apps/core/internal/providerjourney/ -run '^TestAnonymousThrottleNoOracle$' -count=1 -v` → exit 0 with exactly 1 `--- PASS` line; throttled vs absent responses are byte-identical.
- [ ] AC5 — Static gate: `go vet ./apps/core/internal/providerjourney/` run from the repo root → exit 0.

## Verification

```
AC1  measured abuse profile pasted in Verification (venue pgtest:15432, counts)  → exit 0
AC2  go test ./apps/core/internal/providerjourney/ -run '^TestAnonymousIntakeThrottle$' -count=1 -v  → exit 0, exactly 1 PASS line
AC3  go test ./apps/core/internal/providerjourney/ -run '^TestPendingRecordTTLReaper$' -count=1 -v  → exit 0, exactly 1 PASS line
AC4  go test ./apps/core/internal/providerjourney/ -run '^TestAnonymousThrottleNoOracle$' -count=1 -v  → exit 0, exactly 1 PASS line
AC5  go vet ./apps/core/internal/providerjourney/  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331m-anonymous-intake-abuse-controls-ttl.md` | draft; cut by the ADR-040 coverage audit (ruling → owner mapping in TKT-331 parent); no code, no ACs ticked |

## Risks / open questions

- The edge (CDN/WAF) half is recorded limits only — if infra never implements them, the application-layer limit is the enforced control and the gap is recorded here, not hidden.
- TTL duration trades off review latency vs accumulation; the pinned value must cite the measured profile, not a round number.

## Files touched (TKT-331m)

| File | Change | Commit |
| ---- | ------ | ------ |
| docs/tickets/TKT-331m-anonymous-intake-abuse-controls-ttl.md | New ticket (this file) | — |
