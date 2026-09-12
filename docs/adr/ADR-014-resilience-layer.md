# ADR-014: Resilience Layer with Circuit Breaker and Exponential Backoff

- **Status:** accepted
- **Tags:** backend, security
- **Date:** 2026-09-08
- **Accepted:** 2026-09-12
- **Reviewers:** architect, backend-lead
- **Author:** backend-dev
- **Related Tickets:** TKT-052 (primary: RBAC+RLS), TKT-049 (consumes enforcement layer), TKT-048 (provision-slug clients)

## Context

Per `docs/architecture/tech-stacks.md` §G, resilience primitives are "Recommended, not yet wired." The platform uses `sony/gobreaker` (circuit breaker) and `cenk/backoff` (exponential backoff with jitter), both MIT-licensed and cleared in `docs/architecture/license-policy.md` (rows 99, 100). Current readiness probes in `apps/core/internal/server/handlers.go` are raw liveness/readiness checks with no breaker, retry, or backoff logic. Same shape exists in `apps/core/cmd/admin/admin.go` and `cmd/provision-slug/main.go`.

**Key Design Decision Point:** Wire resilience on the **data path** (service clients) vs. the **probe** (visibility layer). Probes report "is this dependency up right now"; adding breakers would couple the health-check contract to breaker state and confuse load balancers that pull pods out of rotation when readiness goes red. The correct pattern is: probe = "right now"; resilience = "over time", in the data path.

## Decision

**Wire resilience on the data path only, NOT on readiness probes.**

### Resolution (Core scope, as landed)

- **Data-path wraps:** `BunMembershipRepository.GetMemberships/GetMembership/IsB1Admin` in `apps/core/internal/authz/bun_repo.go` are wrapped with `resilience.Do(ctx, nil, &retryConfig, fn)`; nil breaker = no-circuit path; SQL text unchanged; 16 existing tests pass without modification.
- **Current users:** `BunMembershipRepository` reads plus `ResolveRecord`; nil-breaker retry-only paths where no circuit is yet configured.
- **Probes remain unwired:** `checkPostgres`/`checkNATS`/`checkOpenBao`/`checkValkey` in `apps/core/internal/server/handlers.go` remain raw liveness/readiness checks. Per `tech-stacks.md` §G, probes are a visibility layer; breakers belong on data-path clients.
- **Resilience package:** `apps/core/internal/resilience/` provides `Breaker[T any]`, `BreakerDo[T]`, `DoRetry(ctx, cfg, fn)`, and `Do[T](ctx, breaker, retry, fn)` composition of breaker (outer) + retry (inner) per `tech-stacks.md` §G.
- **Default configs:** Breaker (MaxRequests=3, Interval=10s, Timeout=30s, ReadyToTrip after 5 consecutive failures); Retry (MaxAttempts=4, InitialInterval=100ms, MaxInterval=2s, Multiplier=2.0 with jitter).
- **Dependencies:** `github.com/sony/gobreaker/v2 v2.4.0` (direct, MIT, cleared license-policy.md row 99); `github.com/cenkalti/backoff/v5 v5.0.3` (direct, promoted from indirect, MIT, cleared license-policy.md row 100).
- **Decision log:** Updated in `docs/tickets/TKT-052-rbac-rls-implementation.md` with 4 new rows documenting the resilience layer.

### Infra-client rule

Retries in code extend ONLY to external/infra clients — Postgres, Valkey, NATS, OpenBao, Temporal, SeaweedFS — under an idempotent-or-keyed constraint:

- Reads retry freely.
- Each write states its idempotency argument (keys or single-fire safety) in its slice's Decision rows.
- No blanket wraps: each client wrap is justified per call site, not applied as a uniform middleware.

Follow-ups are named per client (TKT-049 handler wiring, TKT-048 provision-slug clients, plus future per-client slices); none are implemented by this ADR.

### Inter-service rule (gateway ↔ core ↔ signal)

Retries for gateway↔core↔signal traffic live on the Mesh layer — uniform, language-agnostic, no code retries. Mandatory exclusion list:

- **Never-retried:** login / enroll / proof-verify / assertion-exchange (TKT-070 no-retry gates).
- **Retriable:** idempotent GETs, idempotency-keyed completes, health checks.

Interim until the mesh exists: fail-fast, which is the current behavior. Gates stay green by doing nothing — no code retries are added to inter-service paths in the meantime.

### Gateway edge (auth proxy)

The gateway auth proxy uses per-backend breakers WITHOUT a retry inner. This is the inverse of the Core `Do` composition: the ADR-014 default breaker+retry composition does NOT apply to the auth proxy. Any retry on the login leg would replay single-use PAKE/assertion material, so the breaker stands alone — pinned by `TestGatewayLoginNoRetryOnFail` (exactly one `FinishLogin`, zero exchanges on denial).

- While open: generic 503 (no cause leakage; reuse vs revoked stays distinct downstream, generic upstream per TKT-070).
- Breaker transitions are observable via metrics.
- Interim thresholds follow the ADR-017 measurement rule: no production value pins without operating evidence.
- Library choice is left to the implementing slice under the license-first gate (must clear `docs/architecture/license-policy.md` before wiring, rows 99/100 precedent).

## Related Decisions

| Decision                                                          | Status   |
| ----------------------------------------------------------------- | -------- |
| Wire resilience on data path, not probes                          | Accepted |
| License-first gate cleared (rows 99/100)                          | Accepted |
| go mod tidy promotes backoff/v5                                   | Accepted |
| Probes remain raw liveness/readiness checks                       | Accepted |
| Decision log updated with resilience decisions (TKT-052)          | Accepted |
| Infra-client rule: code retries only on external/infra clients    | Accepted |
| Inter-service retries live on the Mesh layer (no code retries)    | Accepted |
| Gateway edge: per-backend breakers WITHOUT retry inner            | Accepted |
| Retroactive TKT-053 reference recorded as a collision (see below) | Accepted |

## Consequences

**Positive:**

- Explicit failure modes; composable with stdlib `net/http`; no magic middleware
- Both deps cleared in `docs/architecture/license-policy.md` (MIT, rows 99+100)
- go mod tidy promoted backoff/v5 from indirect to direct
- Implementation within TKT-052 session: 4 atomic commits
- All verification passes: `go build`, `go vet`, `go test`
- Code verified: build/vet/test pass
- Mesh owns inter-service retry uniformly instead of per-language hand-rolled policies
- Auth proxy cannot replay single-use credential material by construction

**Negative:**

- Added ~200 lines of wrapper code
- Resilience not in probes; follow-up tickets needed (TKT-049, TKT-048)
- Process gap: implemented without preceding ticket and ADR; noted in session log
- Formal ADR process not followed initially; retroactive documentation

## Related Tickets

- **TKT-052** (RBAC+RLS — primary scope; resilience layer implemented as supplementary work within this ticket's session)
- **TKT-049** (tenant journey — consumes enforcement layer; follow-up to wire handler integration)
- **TKT-048** (provision-slug — wrap Valkey/NATS/OpenBao clients with resilience primitives; follow-up ticket)
- **TKT-053 collision (explicit):** earlier revisions of this ADR cited TKT-053 as "this ADR's ticket, created retroactively." The tickets index records TKT-053 as the hexagonal rollout (`docs/tickets/TKT-053-hexagonal-rollout.md`, done) — not a resilience ticket — and no dedicated resilience ticket exists. The resilience work is recorded in the TKT-052 decision log. The TKT-053 reference is retained here only as a recorded collision, not as a live ticket link.

## Milestones

| Milestone  | Date/Status                                              |
| ---------- | -------------------------------------------------------- |
| Proposed   | 2026-09-08                                               |
| Drafted    | 2026-09-08                                               |
| Accepted   | 2026-09-12 (amend-then-accept revision; reviewers above) |
| Superseded | N/A                                                      |
| Closed     | N/A                                                      |

## Notes

- License-first gate cleared for both MIT-licensed deps (rows 99+100 of `docs/architecture/license-policy.md`)
- go mod tidy promoted backoff/v5 from indirect to direct dependency
- Implementation: 4 atomic commits within TKT-052 session:
  1. `feat: add resilience package with breaker + backoff`
  2. `feat: add gobreaker/v2 + promote backoff/v5`
  3. `feat: wrap bun_repo query methods with resilience`
  4. `docs(tkt-052): add resilience layer decisions`
- Session: `docs/sessions/2026-09-08.md` records the work, including housekeeping from `2026-09-07.md` and the process gap note
- Process gap acknowledged: resilience layer implemented without preceding ticket and ADR (ADR-014). This is noted in the session log.
