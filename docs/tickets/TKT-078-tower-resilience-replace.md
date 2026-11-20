# Ticket: Replace backoff + governor with tower-resilience in signal

- **Type:** research
- **Tags:** backend, architecture
- **Status:** done
- **Responsible agent:** supervisor
- **Created:** 2026-09-13
- **Linked sessions:** `docs/sessions/2026-09-13.md`

## Goal

Decide whether signal's `backoff` + `governor` dependencies can be replaced by `tower-resilience`, with a reasoned keep/replace verdict and follow-up code ticket if replacement wins.

## Background / context

User opened `apps/signal/Cargo.toml` and asked directly. Current state (2026-09-13): `Cargo.toml` declares all three — `tower-resilience 0.13` (circuitbreaker/bulkhead/ratelimiter/retry/reconnect/chaos/cache features), `backoff 0.4`, `governor 0.6` — but `grep` shows ZERO usage in `apps/signal/src/` (only a comment in `src/bin/main.rs:7`); TKT-077 backend review already flagged them declared-not-wired. Related: ADR-014 (resilience layer), TKT-075 §9.5 (wire `governor` next), `c7c30bb` (just committed, gates green — no code changes in this ticket).

## Scope

- In scope:
  - Usage audit (confirm zero wiring + what signal actually needs: rate-limiting where? retry on which clients?)
  - Capability matrix (tower ratelimiter vs governor token-bucket; tower retry vs backoff exponential) + maturity + license-first check per `docs/architecture/license-policy.md`
  - Verdict: replace / keep / drop-until-needed, with reasoning
- Out of scope / non-goals:
  - Code changes (follow-up ticket if replace wins)
  - Core `internal/resilience` (separate owner)

## Plan

1. Backend slice: usage audit + wiring-needs analysis (research-only)
2. Research slice: capability + maturity + license matrix with source URLs (research-only)
3. Supervisor synthesizes verdict, updates ticket + session, no code changes, no commit

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-09-13 | TKT-078 opened; audit-first, no code | User asked directly; grep shows zero usage so the decision is about declared deps, and `c7c30bb` gates just went green — no code churn inside a research ticket | Immediate Cargo.toml edit (rejected: evidence + license check first) |

### D1 — Primary-source licenses (research-analyst, 2026-09-13): all GREEN, no waiver needed

- `tower-resilience 0.13`: MIT OR Apache-2.0 → GREEN. Source: `LICENSE-MIT`/`LICENSE-APACHE` at https://github.com/joshrotenberg/tower-resilience (correct org path — `github.com/tower-resilience/tower-resilience` 404s; ticket's parenthetical suspected this, confirmed). crates.io license field agrees. Per-pattern crates version independently (e.g. `tower-resilience-bulkhead 0.13.0`, 2026-08-21); meta-crate page showed 0.10.0 as latest in one cached view — `verify` exact 0.13 meta-crate resolution at wiring time.
- `backoff 0.4`: MIT/Apache-2.0 dual → GREEN. Sources: `LICENSE-MIT`/`LICENSE-APACHE` + `license = "MIT/Apache-2.0"` in `Cargo.toml` at https://github.com/ihrwein/backoff.
- `governor` (Rust): repo is https://github.com/boinkor-net/governor — `antifuchs/governor` is the unrelated Go library, confirmed. `LICENSE` file = MIT (© 2023 Andreas Fuchs) → GREEN; crates.io agrees (MIT). Registry row in `license-policy.md` says Apache-2.0 — `verify`/correct to MIT. Signal pins `0.6` while latest is `0.10.4` (2025-12-16): pinned version is four minors stale.

### D2 — Capability + maturity matrix (research-analyst, 2026-09-13)

- tower-resilience 0.13 | MIT OR Apache-2.0 GREEN (URL above) | Young + active: created 2025-10, 284 commits, last push 2026-07-22, 104 stars; 0.x churn is real — ~24 releases / 8 breaking, 0.13 ships a migration guide (fallible builders returning `Result`, new `BulkheadError::Closed`/`NotReady` variants, pre-0.12 reconnect factory change) | Covers: retry (exponential backoff + jitter, fixed/custom intervals, retry predicates, token-bucket + AIMD retry budgets), ratelimiter (fixed / sliding-log / sliding-counter / token-bucket windows), plus bulkhead, circuitbreaker, reconnect-with-backoff, chaos, cache, fallback, hedge, coalesce, timelimiter (with cancellation), outlier, router, healthcheck; Tower `Layer`/`ServiceBuilder`-native with axum + tonic example integrations and unified `ResilienceError<E>`; metrics/tracing features | Gaps vs the pair: ratelimiter is a single global limiter — no per-key/per-tenant keyed stores; 0.x API instability means pinning exact + budgeting for breaking upgrades.
- backoff 0.4 | MIT/Apache-2.0 GREEN (URL above) | STALE: last release 2021-12-14; RUSTSEC-2025-0012 marks it unmaintained (upstream issue #66, author silent ~17+ months; ecosystem migrating to `backon`) | Covers: exponential backoff + `randomization_factor` jitter, sync + async `retry`/`retry_notify`, transient/permanent error split with retry-after override | Gaps: closure-based, not a Tower `Layer` — no `ServiceBuilder` composition; no retry budgets; unmaintained dependency is itself the risk.
- governor 0.6 (pinned; latest 0.10.4) | MIT GREEN (URL above) | Mature + active: 936 stars, GCRA algorithm, releases through 2025-12-16 | Covers: GCRA token-bucket, keyed per-API-key/per-tenant limiters (`RateLimiter::keyed`, DashMap-backed default, custom `KeyedStateStore`), direct + keyed, tower middleware compat | Gaps: rate-limiting only — no retry/backoff/bulkhead/breaker; signal's 0.6 pin misses 0.7–0.10 changes.

Composability note: tower-resilience layers stack in `ServiceBuilder` directly around signal's axum handlers and tonic clients (documented client-side timeout→breaker→retry and server-side limit→bulkhead→timeout stacks; layer order with retry-budgets documented against `tower-rs/tower#855/#857`). Neither backoff nor governor offers this breadth — backoff is call-site closures, governor is a single concern.

### D3 — Lean recommendation: REPLACE (research-analyst, 2026-09-13)

Replace `backoff` + `governor` with `tower-resilience` when signal wires resilience (drop the two deps, standardize on tower Layers). Reasoning: (1) `backoff` is unmaintained per RUSTSEC-2025-0012 — keeping it is the highest-risk option and there is no upgrade path within the crate; (2) governor's unique edge (keyed per-tenant throttling) is not wired anywhere today (zero usage per ticket background), so nothing is lost by dropping the 0.6 pin now; (3) tower-resilience covers both capabilities as composable Layers fitting signal's axum 0.8 / tonic 0.14 / tower-http 0.6 stack, and zero current usage means zero migration cost. Rejected: keep (perpetuates an unmaintained dep + two overlapping vocabularies); drop-until-needed (loses nothing technically, but tower is already declared and its Layer vocabulary is the right default when NATS/Valkey wiring lands). Caveats for the follow-up code ticket: pin `tower-resilience` exact and expect breaking 0.x upgrades; if per-tenant throttling becomes a requirement, re-evaluate keyed limiting then (governor 0.10 or upstream keyed support) — tower's global limiter does not cover it.

### D1 — backend-dev: zero-usage confirmed (2026-09-13)

`rg 'backoff|governor|tower[-_]resilience|RateLimiter|CircuitBreaker|Bulkhead' apps/signal/src/` returns exactly one hit: the aspirational comment in `src/bin/main.rs:7`. No `use` of any of the three crates anywhere in `src/`; `Cargo.toml:38-50` declares `tower-resilience 0.13` (7 features) plus `backoff 0.4` / `governor 0.6` with zero consumers. Valkey/NATS are likewise unwired in code: no direct `async-nats`/`redis` call sites in `src/` (only loco-managed `cc.cache.ping()` in `src/app.rs:54-58`, yaml URIs in `config/development.yaml:46-52`, and a no-op `connect_workers` in `src/app.rs:64-66`). Reasoning: the deps are declared-not-wired (confirms TKT-077), so this ticket decides about manifest hygiene, not live behavior.

### D2 — backend-dev: wiring-needs per ADR-014 (2026-09-13)

Probes stay unwrapped: `src/controllers/health.rs:21-28` (`healthz`/`readyz` static `ok`), `:32-35` (metrics stub), `src/grpc.rs:93-102` (static `healthy:true`), and the `set_serving` calls in `src/initializers/initialize_grpc_server.rs:44-52` are visibility-layer and must never take breakers/retries, per ADR-014 data-path-only rule. Rate-limiting has two future attach points, both currently empty: the OPAQUE login/enroll edge (`src/auth/service.rs` `StartLogin`/`StartRegistration`/`FinishLogin`) for per-attempt abuse throttling, and ingress (`initialize_grpc_server.rs:63-74` `Server::builder().layer(...)` for gRPC; `src/app.rs:48-50` `after_routes` `TraceLayer` for HTTP). Retry has zero live attach points: the single outbound RPC `src/auth/records.rs:65-70` (`CoreRecordClient::get_record` dial + call, 5s fail-fast) sits on the login path, which ADR-014's inter-service rule marks never-retried (mesh owns it; code retry would replay single-use PAKE material). Future Valkey/NATS dials would be the first legitimate retry sites, and none exist yet.

### D3 — backend-dev recommendation: drop-until-needed, tower-resilience presumed successor (2026-09-13)

Reasoning: with no legitimate retry attach point today and rate-limiting needed only when the OPAQUE edge leaves spike, none of the three crates earns its manifest slot — unwired deps rot (TKT-077) and invite speculative use. When the first real slice lands, `tower-resilience` fits better than `governor`+`backoff` because it composes as tower `Layer`s directly on the two existing stacks (`Server::builder` in `initialize_grpc_server.rs:63` and axum layers in `app.rs:48`), whereas `governor` is middleware-shaped (HTTP only, separate story for gRPC) and `backoff` wraps individual futures (per-callsite boilerplate, no breaker composition like core `internal/resilience/Do` breaker-outer/retry-inner). Final verdict stays with the supervisor pending the research slice's license-first check and 0.x-maturity assessment; if replace wins, the follow-up code ticket should wire exactly one slice (OPAQUE-edge ratelimit OR first Valkey/NATS dial retry), not a blanket adoption.

### D4 — Supervisor synthesis: YES, replace — by deleting two lines (2026-09-13, supervisor)

What was decided: `tower-resilience` CAN replace both. Action: drop the `backoff` + `governor` lines from `apps/signal/Cargo.toml`, keep `tower-resilience` (already declared) as the single resilience vocabulary. No wiring in this ticket — nothing is used yet, so the replace is manifest hygiene, not migration.

Reasoning: capability superset (retry+jitter+budgets, 4 limiter windows, bulkhead/breaker/reconnect/chaos/cache, Layer-native on signal's axum/tonic stacks) with one caveat — tower's limiter is global-only, governor's keyed per-tenant throttling has no tower equivalent; re-evaluate if per-tenant throttling becomes a requirement. Decisive pushes: `backoff` is unmaintained (RUSTSEC-2025-0012, no upgrade path); governor's 0.6 pin trails 0.10.4 and its one edge (keyed limiting) is unwired; all three licenses GREEN (tower MIT/Apache-2.0, backoff MIT/Apache-2.0, governor MIT). Backend-dev's drop-until-needed and research's replace converge here: deleting two unused deps IS the drop, and tower staying declared IS the successor — zero migration cost since usage is zero. Follow-up code ticket wires the first real slice (OPAQUE-edge ratelimit) with exact pin + 0.x-upgrade budget, not blanket adoption.

## Acceptance criteria

- [x] Zero-usage claim verified with file refs
- [x] Capability overlap mapped (ratelimiter/governor, retry/backoff) + gaps named
- [x] License tiers recorded from primary sources; maturity (`0.x`) risk noted
- [x] Verdict (replace/keep/drop) with reasoning + follow-up ticket pointer if code work wins

## Verification

- Research-only: grep evidence + source URLs; no build/test gate; no commit
- Evidence: backend usage audit (D1–D3 backend) + research license/capability matrix (D1–D3 research) above
- Supervisor: `design-patterns.md` §9.5 note updated (governor → tower-resilience); no code changes so no commit SHAs

## Risks / open questions

- tower-resilience 0.x API stability vs backoff/governor maturity
- What signal needs first: gateway-edge throttle (governor-shaped) vs client retry (backoff-shaped) vs nothing until NATS/Valkey data-plane exists
