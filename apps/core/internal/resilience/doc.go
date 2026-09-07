package resilience

// Package resilience provides generic circuit-breaker and exponential-backoff
// primitives for wrapping service-client calls. It is intentionally
// pgx/Bun-neutral — the consumer supplies the DB/conn inside the callback
// so the package does not import github.com/uptrace/bun* or
// github.com/jackc/pgx/v5*.
//
// Design rationale (per docs/architecture/tech-stacks.md §G):
//   - sony/gobreaker/v2 (MIT) — circuit breaker with explicit state
//   - cenk/backoff/v5 (MIT) — exponential backoff with jitter
//   - Both cleared in docs/architecture/license-policy.md (rows 99, 100).
//   - Composable: Breaker (outer) + Retry (inner) so transient errors
//     are absorbed inside retry and the breaker only opens on persistent
//     failure.  The public surface is resilience.Do(ctx, breaker, retry, fn).
//   - Probes (readiness/liveness) are NOT wrapped here.  Probes are a
//     visibility layer; adding breakers would couple the health-check
//     contract to breaker state and confuse load balancers.  The data
//     path (BunMembershipRepository, provision-slug clients) is the
//     correct seam.
//
// Non-goals for this release:
//   - No testcontainers, no go-sqlmock, no external test dependencies.
//   - No Bun/pgx imports inside the package itself.
//   - No automatic promotion of probes to resilience-wrapped checks.