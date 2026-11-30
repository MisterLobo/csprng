<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: OpenBao Transit retry+breaker

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`
- **Parent ticket:** [TKT-321](TKT-321-breakers-backoffs-retries-parent.md)
- **Related:** [TKT-138](TKT-138-transit-assertion-key.md) (Transit assertion key — this child wraps the sync call path it uses)

## Goal

OpenBao Transit sync calls in `apps/core/internal/openbao/transit.go:55-115` are wrapped in the resilience composition (breaker outer, retry inner) with the §2 thresholds, so a degraded OpenBao fails fast instead of stacking 10s HTTP timeouts on the sync crypto path.

## Background / context

The sync path (`transit.go:55-115`) has only a 10s HTTP timeout and no wrapper; OpenBao sits on the crypto/key path (KEK unwrap, JWT signing per TKT-289a), so a slow OpenBao stalls every dependent call serially. The primitives exist in `apps/core/internal/resilience` and are unused here.

## Scope

- In scope:
  - Wrapping the Transit sync call sites in `apps/core/internal/openbao/transit.go` with `resilience.Do(ctx, breaker, retry, fn)`.
  - A breaker instance for OpenBao (name `openbao-transit`, §2 thresholds) and a retry policy (3 attempts, exponential + jitter 50–200ms initial, idempotent-safe methods only per §2).
  - A unit test proving transient-failure absorption and breaker opening on persistent failure, using the same shape as `apps/core/internal/resilience/combine_test.go`.
- Out of scope / non-goals:
  - The async/refresh paths and any non-Transit OpenBao callers — untouched.
  - Probes — excluded by `resilience/doc.go:15-18` (AC asserts no probe is wrapped).
  - Any threshold change from §2 (§2 is decided; deviation needs a decision-log row).
  - [TKT-321b](TKT-321b-core-db-percona-breaker.md) DB breaker, [TKT-321c](TKT-321c-gateway-grpc-deadline-breaker.md) gateway breaker — separate lanes.

## Implementation details

- **Seam:** `resilience.Do(ctx, breaker, retry, fn)` — breaker outer, retry inner (`resilience/doc.go`). This ticket owns the Transit call-site wiring; `apps/core/internal/resilience` owns the primitives and is not modified unless the seam proves insufficient (then the gap is recorded, not silently widened).
- **Breaker config:** name `openbao-transit`; `ReadyToTrip` = 5 failures within 10s; reset timeout 30s (`reliable-resilient-durable.md` §2). Retry: max 3 attempts, exponential + jitter, 50–200ms initial; only idempotent-safe Transit operations are retried — non-idempotent encrypt/decrypt repeats are rejected in the decision log if encountered.
- **Error surface:** an open breaker returns a typed `circuit_open` error carrying `retryAfter: 30` per §2 state machine, never the raw HTTP error.

## Plan

1. Wrap the Transit sync call sites with `resilience.Do` using the §2 thresholds above.
2. Add the unit tests (transient absorption; persistent failure opens the breaker; open breaker fast-fails with `circuit_open`).
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Breaker outer + retry inner, per `resilience/doc.go` composition order. | Transient errors are absorbed inside retry so the breaker only opens on persistent failure — the documented design intent. | Retry outer (REJECTED: a retry loop around an open breaker would hammer a dead OpenBao); breaker only, no retry (REJECTED: §2 decides both, and transient 5xx would trip the breaker spuriously). |
| 2026-11-06 | Only idempotent-safe Transit operations are retried. | §2 retries table limits HTTP retries to idempotent methods only; Transit encrypt/decrypt are not safely repeatable without an idempotency key, and none exists on this path. | Retrying all Transit ops (REJECTED: risks double-encrypt side effects); no retry at all (REJECTED: contradicts §2 decide-and-build). |

## Acceptance criteria

- [ ] AC1: **Transit sync calls go through `resilience.Do`.** Pass bar: `rg -n "resilience\.Do" apps/core/internal/openbao/transit.go` → exit 0.
- [ ] AC2: **Breaker thresholds match §2.** Pass bar: `rg -n "openbao-transit" apps/core/internal/openbao/` → exit 0, and the breaker config shows 5 failures/10s with 30s reset (operator shows the config site).
- [ ] AC3: **Behaviour: transient absorbed, persistent opens, open fast-fails.** Pass bar: `go test ./internal/openbao/... -run 'Breaker|Resilience' -count=1` → exit 0, with tests covering all three cases.
- [ ] AC4: **No probe is wrapped.** Pass bar: `rg -n "resilience\.Do" apps/core/internal/openbao/` shows no call site in any probe/health file → exit 0 with matches only in the Transit client file.
- [ ] AC5: **Toolchain clean.** Pass bar: `go build ./... && go vet ./...` scoped to `apps/core` → exit 0.

## Verification

```
<command 1>  → <exit 0 + summary>
```

## Files touched (TKT-321a)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-321a-openbao-transit-retry-breaker.md` | The cut — OpenBao Transit retry+breaker | `pending` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-06 | project-manager (cutter) | The cut — OpenBao Transit retry+breaker | **No code was written and no test suite was run** — a `draft` ticket whose AC bars are RED BY DESIGN until implemented. |

## Risks / open questions

- **Transit ops that are not idempotent** may shrink the retry set to reads only; that is recorded here at implementation time, not assumed at cut time.
