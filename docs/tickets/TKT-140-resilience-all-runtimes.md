# Ticket: Resilience layer — all runtimes

- **Type:** feature
- **Tags:** backend, devops, architecture
- **Status:** draft
- **Responsible agent:** supervisor
- **Created:** 2026-09-22
- **References:** `docs/architecture/tech-stacks.md` §G, `internal/resilience/breaker.go`, `internal/resilience/backoff.go`, `internal/server/record_grpc.go`

## Goal

Extend the Go resilience layer (circuit breaker + retry) and rate limiting to all other runtimes — Gateway (TS/NestJS), Web (Next.js), Signal (Rust), AI (Python), Ops (.NET) — so every runtime has the same resilience contracts: circuit breaking, exponential backoff, rate limiting, graceful degradation.

## Background / context

Core currently has the only resilience implementation (`internal/resilience/` — gobreaker + backoff) plus a fixed-window rate limiter in `internal/server/record_grpc.go` (spike-interim, in-memory). Other runtimes lack equivalent patterns:

| Runtime | Language     | Breaker + Retry                               | Rate Limiting                                                | Needed                                                           |
| ------- | ------------ | --------------------------------------------- | ------------------------------------------------------------ | ---------------------------------------------------------------- |
| Core    | Go           | ✅ gobreaker/v2 + backoff/v5                  | ✅ `record_grpc.go` (fixed-window, in-memory, spike-interim) | —                                                                |
| Gateway | TS (NestJS)  | ❌                                            | ❌                                                           | opossum/cockatiel + retry + rate-limit middleware                |
| Web     | TS (Next.js) | ❌                                            | ❌                                                           | react-query retry + backoff + circuit breaker + fetch rate limit |
| Signal  | Rust         | Partial (tower-resilience evaluated, TKT-078) | ❌                                                           | tower-resilience + rate limit                                    |
| AI      | Python       | ❌                                            | ❌                                                           | tenacity/pybreaker + rate limit                                  |
| Ops     | C# (.NET)    | ❌                                            | ❌                                                           | Polly + rate limit                                               |

The goal is a consistent resilience contract per runtime:

1. **Circuit breaker** — fail fast after N consecutive failures, half-open after timeout
2. **Exponential backoff** — retry with jitter, max attempts cap
3. **Rate limiting** — fixed-window or token-bucket to cap request rates per actor/tenant
4. **Observability** — state changes logged (slog equivalent)
5. **Composition** — breaker wraps retry (retry first, breaker trips if retries exhaust), rate limit gates entry

## Scope

- In scope:
  - Evaluate OSS-friendly libraries per runtime
  - Implement resilience wrapper(s) in each runtime
  - Rate limiting per runtime
  - Document the contract (README + ADR update)
- Out of scope:
  - Cross-runtime resilience (e.g. coordinating breaker state across services)
  - Integration with specific services (owned by feature tickets)

## Plan

### Phase 1: Research — library evaluation (all runtimes)

1. **Gateway (TS)**: Evaluate `@nestjs/circuit-breaker`, `opossum` (Netflix), `cockatiel` (Microsoft)
2. **Signal (Rust)**: Evaluate `tower-resilience` (confirmed TKT-078), `backoff`, `recloser`
3. **AI (Python)**: Evaluate `pybreaker`, `tenacity`, `stamina`
4. **Ops (.NET)**: Evaluate `Polly` (industry standard), `Polly.Core`
5. **Rate limiting**: Evaluate options per runtime (express-rate-limit for gateway, p-limit/axios-retry for web, governor for signal, pyrate-limiter for AI, AspNetCoreRateLimit for ops)

**Deliverable**: `docs/adr/ADR-NNN-resilience-libraries.md` — library choices with reasoning

### Phase 2: Gateway — NestJS resilience

1. Install chosen library (e.g. `opossum`)
2. Create `apps/gateway/src/resilience/breaker.ts` (factory + decorator/pipe)
3. Create `apps/gateway/src/resilience/retry.ts` (exponential backoff)
4. Wire into gRPC backend calls (auth, tenant-journey, audit)
5. Rate limiting: middleware for HTTP request throttling
6. Tests: circuit open/half-open/closed transitions, backoff timing, rate limit enforcement

**Deliverable**: Working circuit breaker + retry + rate limit in gateway, all existing tests pass

### Phase 2b: Web — Next.js resilience

1. Leverage react-query's built-in retry/stale-while-revalidate for data fetching
2. Add exponential backoff to fetch wrappers (or use axios-retry if axios is present)
3. Circuit breaker for API routes — failure-count threshold, open after N consecutive failures, half-open after timeout. Prevents hammering downed APIs, degrades fast (error UI immediately vs waiting on timeouts)
4. Browser-friendly state — breaker state in memory (no persistence needed; per-tab lifecycle). Shared via context for SPA-wide coordination
5. Rate limiting: client-side throttle for outgoing requests (e.g., 10 req/s max per user)
6. Tests: mock failed responses, verify retry behavior + breaker transitions + rate limit

**Deliverable**: Retry + backoff + circuit breaker + rate limit in web data fetching, tests pass

### Phase 3: Signal — Rust resilience

1. Add `tower-resilience` to `Cargo.toml` (apps/signal)
2. Implement `ResilienceLayer` — wraps gRPC HTTP calls to Core
3. Backoff with exponential jitter (use `backoff` crate)
4. Tower service integration (Middleware pattern)
5. Rate limiting: tower middleware (governor crate or custom)
6. Tests

**Deliverable**: Resilience layer + rate limit in signal gRPC client, tests pass

### Phase 4: AI — Python resilience

1. Add `tenacity` to `requirements.txt` (apps/ai)
2. Implement retry decorator for LLM API calls
3. Optional: `pybreaker` for circuit breaking
4. Rate limiting: pyrate-limiter or custom token bucket
5. Integration tests

**Deliverable**: Resilience + rate limit for LLM inference calls, tests pass

### Phase 5: Ops — .NET resilience

1. Add `Polly` NuGet package (apps/ops)
2. Implement retry policy + circuit breaker policy for Core gRPC calls
3. Register via DI (`IHttpClientFactory` + Polly)
4. Rate limiting: AspNetCoreRateLimit or custom middleware
5. Integration tests

**Deliverable**: Polly policies + rate limit wired into gRPC clients, tests pass

### Phase 6: Documentation + ADR

1. Update `docs/architecture/tech-stacks.md` — add resilience row
2. ADR-NNN — record library choices and trade-offs
3. Runbook for operators (monitoring breaker state, tuning thresholds)

## Decision log (reasoning required)

| Date       | Decision      | Reasoning                                      | Alternatives rejected                                                               |
| ---------- | ------------- | ---------------------------------------------- | ----------------------------------------------------------------------------------- |
| 2026-09-22 | Draft created | Cross-cutting infrastructure, needs evaluation | Do nothing (rejected: other runtimes have no protection against cascading failures) |
| 2026-10-20 | **ADR-018b Amendment 1's M3 is ACCEPTED (Amendment 1 M8, commit `2c285059`): the discovery request path must carry a rate-limit control, and its placement is security-relevant and requires security review before it is built. This ticket's Phase 2 step 5 — "Rate limiting: middleware for HTTP request throttling" — is a gateway-wide middleware, so it would cover the discovery path BY CONSTRUCTION; it is therefore a discovery-path control under M3, and the N-side candidate for the placement review.** | Recorded as a FACT about the candidate, not as a scope decision: nothing in this ticket's scope, acceptance criteria, status or priority changes, and this ticket's own TKT-258 promotion pre-flight has not run. The review's question is whether the gateway's HTTP middleware can carry the discovery path's needs — a **verified** identity to key on (M6 records that N's bearer handling is "TRANSCRIPTION, NOT VERIFICATION", `apps/gateway/src/tenant-journey/jwt-hook.ts:91`), ADR-028's dimension grammar, a truthful `Retry-After`, and a fail-closed posture — or whether the control belongs solely at G (`TKT-281`, the cut gap ticket). The placement is **not** settled by this ticket. | Recording the N-side candidate as this ticket's own scope decision (rejected: the placement is the security reviewer's ruling under ADR-018b M3/M8, and this ticket is a `draft` that will get its own promotion pass); leaving the ADR's acceptance unrecorded here (rejected: the reviewer needs the fact in front of it); treating the gateway middleware as the settled placement (rejected: M3's accepted text keeps "at N, at G, or on the P hop" under review, and M6's transcription-not-verification finding is exactly what the review must weigh). |
| 2026-10-20 | **M3 IS ACCEPTED, and the user ruled "G only for now, N/140 later" (2026-10-20) — so this ticket's Phase 2 step 5, "Rate limiting: middleware for HTTP request throttling", is DEFERRED, NOT rejected: it is the N-side candidate for the discovery path's control and it returns to the board when TKT-140 is built.** | Recorded as a FACT, changing nothing else in this ticket: ADR-018b Amendment 1's M3 was accepted by the user on 2026-10-20 (M8, commit `2c285059`) — "The discovery request path must carry a rate-limit control, and its placement is a security-relevant decision that requires security review" — and the security review M3 required was recorded on 2026-10-20 in [TKT-281](TKT-281-discovery-path-rate-limit.md). The user's placement ruling is "G only for now N/140 later": the discovery path's control is charged in G, and the N-side edge limiter is deferred to later, not rejected. This ticket's Phase 2 step 5 is a gateway-wide HTTP middleware, so it would cover the discovery path BY CONSTRUCTION — it is a discovery-path control under M3 and the N-side candidate. When it is built it will be a SECOND layer on the discovery path and must be brought under the SAME security review, because M3's own closing sentence keeps any placement, move or removal of that control under security review before it is built. The review now on the record also fixes what that second layer must satisfy when it comes: it must key on its OWN perimeter — the gateway's own verified tenant and client identity, never the bearer N merely transcribes — and it must never charge the same budget against shared state (the TKT-277b precedent: independent perimeters, never shared state); G's discovery bucket is `{slug}:ratelimit:api:consumer:{IdentityHash(tenant,subject)}` in G's Valkey, and the N-side layer's buckets must not be that bucket. The deferral also fixes the residual it leaves open: with the edge layer deferred, no per-IP, per-client or per-source dimension covers the discovery path and the aggregate rate of an attacker holding several valid identities is unbounded by any single control — this ticket is the named owner of that residual. | Recording the deferral as a rejection (rejected: the user's words are "later", and the edge layer is a discovery-path control under M3, so it stays on the board rather than off the list); treating Phase 2 step 5 as the settled discovery-path placement (rejected: M3 keeps the placement under security review, and the user's ruling placed the discovery-path control in G); changing this ticket's scope, status, priority or acceptance criteria (rejected: the placement is settled elsewhere — this row records a fact, and this ticket's own promotion pre-flight has not run); leaving the ADR's acceptance unrecorded here (rejected: the future layer's owner needs the fact, and the constraint on that layer, in front of it). |

## Acceptance criteria

- [ ] ADR-0NNN resilience libraries accepted
- [ ] Gateway circuit breaker + retry + rate limit wired into gRPC backends
- [ ] Web retry + backoff + circuit breaker + rate limit in data fetching
- [ ] Signal tower-resilience + rate limit integrated
- [ ] AI tenacity/pybreaker + rate limit integrated
- [ ] Ops Polly + rate limit integrated
- [ ] All existing tests pass in every runtime
- [ ] New resilience tests in every runtime (breaker transitions, backoff behavior, rate limit enforcement)
- [ ] tech-stacks.md updated with resilience row

## Verification

```
cd apps/gateway && npx nx test gateway — all pass
cd apps/signal && cargo test — all pass
cd apps/ai && pytest — all pass
cd apps/ops && dotnet test — all pass
```

## Risks / open questions

- **Library licensing**: Must verify OSS-friendly (MIT, Apache-2.0, MPL-2.0) per license-policy.md
- **Signal tower-resilience**: TKT-078 noted it was "spike pending" — may need fresh evaluation
- **.NET Polly**: Mature but large API surface — scope to retry + circuit breaker + rate limit only
- **Testing**: Each runtime's resilience tests should run in CI (check nx project config)
- **Rate limiting scope**: Client-side (web) vs server-side (gateway) — gateway should enforce tenant-level limits, web should throttle per-user
