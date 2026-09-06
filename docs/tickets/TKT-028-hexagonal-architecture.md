# Ticket: Should we adopt hexagonal architecture?

- **Type:** research
- **Tags:** architecture, research, docs
- **Status:** done
- **Responsible agent:** Supervisor
- **Created:** 2026-09-06
- **Linked sessions:** `docs/sessions/2026-09-06.md`

## Goal

Decide yes/no (or scoped yes) on adopting hexagonal architecture (ports & adapters) for CSPRNG runtimes, especially Go `apps/core`, with reasoning, trade-offs, and migration impact recorded, so future code organization follows a decided pattern.

## Background / context

User asked directly: "should we adopt hexagonal architecture". Current platform style is modular monolith per `docs/architecture/architecture.md` §1 — domain-isolated runtimes (G/Go `apps/core`, N/NestJS `apps/gateway`, R/Rust `apps/signal`, P/Python `apps/ai`, CS/C# `apps/ops`) sharing Percona. Internal Go layout is minimal (`apps/core/internal/config`, `apps/core/internal/server`, `cmd/*` split per TKT-018). No ADR yet mandates hexagonal/clean/onion/layered for intra-runtime code. Related: TKT-005, TKT-007, TKT-013, TKT-024, ADR-003 (data layer), ADR-005 (dual server).

## Scope

- In scope:
  - Evaluate hexagonal fit vs current modular monolith + existing Go layout.
  - Compare alternatives (layered, clean, onion) briefly with why.
  - Assess migration cost for `apps/core` and applicability to other runtimes.
  - Recommendation with conditions (where hexagonal helps vs overkill).
- Out of scope / non-goals:
  - Code refactor, ADR write-up, doc edits beyond this ticket (follow-ups only).
  - Runtime language/framework picks (owned by tech-stacks.md).

## Plan

1. Architect slice: fit analysis vs modular monolith, domain boundaries, ports/adapters mapping.
2. Research slice: evidence with sources, Go idioms, alternatives, costs.
3. Backend slice: current `apps/core` structure readiness + migration impact.
4. Supervisor synthesize → recommendation + follow-ups.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                                                                                  | Reasoning                                                                                                                                                                                                                                                                                                                                                                                              | Alternatives rejected (and why)                                                                                                                                                                                                            |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 2026-09-06 | (Supervisor) Ticket TKT-028 opened for hexagonal evaluation                                                                                               | User question is broad-scope + research-grade, ticket-first rule applies; no existing ticket covers intra-runtime hexagonal pattern                                                                                                                                                                                                                                                                    | Answering ad-hoc without ticket (rejected: loses decision trace)                                                                                                                                                                           |
| 2026-09-06 | (Architect) Scoped-YES: hexagonal for Go `core` only, rule-now/shape-lazily                                                                               | Five driven deps (Percona/NATS/SeaweedFS/OpenBao/Valkey) + saga/outbox/envelope testability needs justify ports in G; current scaffold (config+server only) cannot justify full tree now; gateway/signal/ai/ops have thin/narrow domains where full hexagon duplicates authority or adds ceremony                                                                                                      | Workspace-wide hexagonal now (rejected: over-engineering, gateway dual-authority risk); do-nothing (rejected: god-server erosion as booking/saga lands)                                                                                    |
| 2026-09-06 | (Architect) Temporal workflows/activities are driving adapters; domain never imports Temporal SDK                                                         | Keeps saga orchestration (ADR-002) compatible with hexagon and mechanically enforces history-privacy (opaque envelopes at adapter boundary); domain stays unit-testable without Temporal                                                                                                                                                                                                               | Domain-embedded workflows (rejected: SDK lock-in, PII-in-history risk, untestable domain)                                                                                                                                                  |
| 2026-09-06 | (Architect) Outbox atomicity + schema-per-tenant scoping live in driven adapters, not domain                                                              | Domain returns (state change + pending events) as pure data; Percona adapter owns same-tx outbox write + per-tx `search_path` (ADR-004/009); preserves atomicity and isolation without coupling domain to SQL/NATS                                                                                                                                                                                     | Domain-level publish-after-commit (rejected: loses ADR-009 atomicity); domain-owned schema/SQL (rejected: bypassable isolation, PgBouncer-tx hazard)                                                                                       |
| 2026-09-06 | (research-analyst) Hexagonal = ports/adapters (Cockburn 2005); benefits testability + infra-swap + domain isolation                                       | Primary origin https://alistair.cockburn.us/hexagonal-architecture + 3+ independent 2025–2026 guides concurring (GeeksforGeeks, softwaresystemdesign, chakray, jamesrossjr); matches modular-monolith need to survive Percona/NATS/Temporal/SeaweedFS churn                                                                                                                                            | Bare assertion without sources (rejected: violates house-rules research-evidence rule)                                                                                                                                                     |
| 2026-09-06 | (research-analyst) Costs + alternatives recorded: boilerplate/mapping-tax, small-service overkill; layered vs hex vs clean vs onion table                 | 2025–2026 cost sources + Rentea overengineering critique + GoLinuxCloud complexity matrix agree full-hex on early scaffold (one page + one handler) is over-engineering; hex/clean/onion share inward-deps, differ only in ceremony                                                                                                                                                                    | Mandating one style repo-wide incl. NestJS/Rust/Python/C# now (rejected: no evidence for non-Go fit; per-runtime differences open)                                                                                                         |
| 2026-09-06 | (research-analyst) Go guardrail if piloted: `internal/domain\|ports\|adapters` on ONE bounded context (Go 1.25.0), rest flat per official layout          | Go examples converge on `internal/`+`cmd/` with ports-as-interfaces; official https://go.dev/doc/modules/layout + Zien + project-layout README demand flat-until-pressure; prevents cargo-cult                                                                                                                                                                                                         | Big-bang hex refactor + immediate ADR mandating hex everywhere (rejected: incremental-migration sources warn it rarely succeeds)                                                                                                           |
| 2026-09-06 | (backend-lead) `apps/core` has no domain logic today; infra coupling localized to probes + CLI handlers                                                   | Glob shows 14 Go files, all scaffold/probe/placeholder; `handlers.go`/`admin.go`/`migrate.go` hold only infra calls, `server.go` only wiring — nothing to untangle, only placement to choose                                                                                                                                                                                                           | Claiming "already hexagonal" (rejected: no ports/domain/interfaces exist) or "needs big rewrite" (rejected: nothing domain-shaped to rewrite)                                                                                              |
| 2026-09-06 | (backend-lead) First step = `HealthChecker` port + `Run(ctx,cfg,deps)` injection (S); full `domain/ports/adapters` deferred to first real entity (M then) | Cheapest seam buying testability (healthy-path test impossible today) and fixing NATS-scheme + Valkey-protocol probe bugs at move site; empty port trees now = speculative abstraction                                                                                                                                                                                                                 | Big-bang hexagonal scaffold now (rejected: over-engineering at one-handler stage)                                                                                                                                                          |
| 2026-09-06 | (backend-lead) Flag `admin.go` `fmt.Sprintf("DROP SCHEMA …")` + `os.Exit`-in-handlers + probe semantics as must-fix at extraction time                    | Real issues (identifier-injection shape, untestable exits, wrong-protocol probes) but cheapest fixed at move site when adapters are created, not as standalone patches                                                                                                                                                                                                                                 | Immediate hotfix ticket (rejected: placeholder-stage code, fix rides free with extraction)                                                                                                                                                 |
| 2026-09-06 | (Supervisor) Synthesis: scoped-YES for Go `core` (rule now, shape lazily); hexagon-lite elsewhere; no code now                                            | All three slices converge: architect (scoped-YES, no conflict with monolith/Temporal/outbox/tenant-schema), research (evidence supports conditional yes, Go-idiom guardrail), backend (S now / M later, greenfield not rewrite). Current scaffold has zero domain so full tree now is over-engineering; dependency rule from next aggregate prevents god-server erosion when booking/saga/outbox lands | Full-workspace hex now (rejected: over-engineering + gateway dual-authority); layered-only/do-nothing (rejected: erosion when saga complexity arrives); clean/onion wholesale (rejected: more ceremony than minimal ports mechanism needs) |

## Acceptance criteria

- [x] Architect fit analysis recorded with reasoning
- [x] Research evidence with source links recorded
- [x] Backend current-state + migration cost recorded
- [x] Supervisor synthesis + yes/no/scoped recommendation delivered to user
- [x] Session record appended

## Verification

Research-only ticket, no code gates (`go vet`/tests N/A — no code changed):

- Ticket file present: `docs/tickets/TKT-028-hexagonal-architecture.md` with 11 decision rows.
- Subagent evidence: architect slice (read architecture §§1-5, overview, module-subsystem, ADR-002/003/004/005/009), research-analyst slice (Cockburn 2005 origin + 2023–2026 guides, Go 1.25.0 from `apps/core/go.mod`, layered/hex/clean/onion table, `verify` tags on unmeasured claims), backend-lead slice (14 Go files via glob, `internal/config`, `internal/server`, `cmd/*`, TKT-018, no shell/commits).
- No conflicts: hexagonal is intra-runtime (domain↔adapters inside G), modular monolith is inter-runtime (G/N/R/P/CS) — complementary axes.
- Index + session updated (see below).
- Owner commit: `8c1aead` — `docs(architecture): evaluate hexagonal adoption scoped-yes for Go core` (`Refs: TKT-028`).

## Risks / open questions

- Over-engineering risk confirmed: full `domain/ports/adapters` tree now = premature (zero domain code). Mitigation: rule-now/shape-lazily.
- No conflict with Temporal saga / outbox / schema-per-tenant when workflows stay driving adapters and tx/`search_path` stays in Percona adapter — enforced by port placement, `verify` by first-entity implementation.
- Per-runtime answer differs: Go core = full hex (lazy); NestJS gateway = hexagon-lite (module boundaries only, no duplicated domain); Rust signal = ports around NATS/Valkey only; Python AI / C# ops = activity-boundary hygiene only.
- Follow-ups (not in this ticket): pilot `HealthChecker` port + `Run(ctx,cfg,deps)` injection (S); `domain/ports/Store` when first entity (tenant/booking/outbox) lands (M); optional ADR if team wants the dependency rule enforced (`domain` imports stdlib only).

## Supervisor synthesis — should we adopt hexagonal?

**Short answer: scoped-yes — adopt hexagonal for Go `apps/core`, lazily and rule-first; hexagon-lite everywhere else; write no hexagonal code today.**

Why: `apps/core` is committed to five driven deps (Percona pg_tde+pgvector+AGE, NATS JetStream, SeaweedFS, OpenBao Transit, Valkey) plus payment-grade saga + outbox + L2-envelope discipline. That combination is exactly where ports pay off (unit-testable domain without live infra, adapter swaps for deferred vector-DB/CDC choices). But today there are 14 scaffold files and zero domain types, so a full tree now is ceremony without a core to protect — official Go layout guidance (flat → `internal/` → `cmd/` on pressure) and 2025–2026 cost sources agree.

What "rule-now/shape-lazily" means: from the next domain aggregate onward, `domain` imports stdlib only (no Fiber/grpc/pgx/nats/temporal/openbao SDKs); ports are domain-owned Go interfaces; one adapter package per infra created on demand; Temporal activities + HTTP/gRPC handlers stay thin translators with envelope-opaque payloads; no big-bang refactor — restructure when first real aggregate (booking/tenant/outbox) lands. Gateway must not duplicate the booking domain (dual-authority risk); signal/AI/ops keep adapter hygiene at their narrow seams.
