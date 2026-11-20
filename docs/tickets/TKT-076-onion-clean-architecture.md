# Ticket: Evaluate onion / clean architecture adoption

- **Type:** research
- **Tags:** architecture, backend, docs
- **Status:** done
- **Responsible agent:** supervisor
- **Created:** 2026-09-13
- **Linked sessions:** `docs/sessions/2026-09-13.md`

## Goal

Answer "should we adopt onion/clean architecture" with a reasoned recommendation scoped to this repo (Go core hexagonal already adopted per ADR-015; gateway NestJS, signal Rust/Loco, ai Python, ops .NET are proxies/thin services).

## Background / context

User asked directly after the patterns-doc work (TKT-075). Hexagonal/Ports-Adapters is already Adopted-scoped (ADR-015, TKT-028, TKT-053: `HealthChecker` port, `BunMembershipRepository`, `authz/mapping.go`, `Provisioner`). Onion (Palermo) and Clean (Martin) overlap heavily with hexagonal (dependency-inversion, domain-at-center, ports/gateways, entities/use-cases). Related: ADR-015, TKT-028, TKT-053, TKT-075, `docs/architecture/design-patterns.md` §9.1.

## Scope

- In scope:
  - Compare Onion vs Clean vs Hexagonal (dependency rule, layers, ports/use-cases/entities) and fit to Go core reality
  - Assess per-runtime applicability (core domain vs thin proxies) + migration cost
  - Recommendation: adopt / adapt / reject, with reasoning and what changes in code/docs
- Out of scope / non-goals:
  - Implementing a rewrite (separate ticket)
  - Changing ADR-015 (separate review flow)

## Plan

1. Architect slice: compare the three styles + fit to ADR-015/TKT-053 reality (research-only)
2. Backend slice: Go core impact — what onion/clean would change in `apps/core/internal` vs current hexagonal seams; proxy runtimes verdict (research-only)
3. Research slice: primary sources (Palermo, Martin) + Go/Rust/Python/.NET fit notes with source URLs (research-only)
4. Supervisor synthesizes answer, updates ticket + session, no code changes

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-09-13 | TKT-076 opened for onion/clean evaluation | User asked directly; research-type with scope questions needs ticket per workflow | Answering bare in chat (rejected: decision needs record + reasoning) |

### D2 — Pin Palermo (2008), Martin (2012), Cockburn (2005) as evaluation baseline

Primary sources only for claims: Palermo Onion Part 1 (https://jeffreypalermo.com/2008/07/the-onion-architecture-part-1/), Martin Clean (https://blog.cleancoder.com/uncle-bob/2012/08/13/the-clean-architecture.html), Cockburn Hexagonal original 2005 report (https://alistair.cockburn.us/hexagonal-architecture/). Reasoning: all three agree on dependency-inversion + domain-at-center + externalized infrastructure; differences are vocabulary (Onion layers / Clean entities+use-cases+interface-adapters / Hexagonal primary-vs-secondary ports-adapters), so the verdict must be about fit/ceremony, not principle. Secondary summaries (InformIT excerpt of Martin Ch.22, softengbook explainer) used only to `verify` Martin's Dependency Rule wording after direct-page fetch timeout.

### D3 — Go core: hexagonal ports via stdlib interfaces already satisfy Onion/Clean rule

Fit note: Go `interface` ports defined in `internal/` domain with constructor-injected adapters (cf. TKT-053 `HealthChecker`/`BunMembershipRepository`) are exactly Palermo's "repository interface in core, implementation at edge" and Martin's "dependencies point inward". Reasoning: adopting full Clean layering (entities/use-case-per-operation/presenters) would add folders without new isolation — stdlib discipline + `go vet`/arch checks suffice. Full Onion/Clean package rename rejected as ceremony without decoupling gain.

### D4 — Proxies stay thin: Rust/Loco, NestJS, Python, .NET get adapters-not-layers

Fit notes: (1) Rust/signal + Loco: adapters-vs-layers — Loco controllers/workers are already edge adapters; nested Onion layers fight the framework and borrow-checker ergonomics. (2) NestJS gateway: modules/providers act as ad-hoc ports (DI token ≈ port, provider ≈ adapter) — sufficient without use-case-per-operation. (3) Python `apps/ai` + .NET `apps/ops` proxies: thin shims over core; full Clean ceremony cost outweighs gain (`verify`: no domain logic found there to justify inner layers — confirm via backend slice). Reasoning: Palermo himself scopes Onion to "long-lived business applications, not small sites"; proxies are the small-site case. Uniform adoption rejected per over-abstraction risk in Risks section.

### D5 — No license gate for this decision

Patterns are ideas, not code dependencies — no OSS-license check required. Reasoning: license-first applies to tools/infra/runtimes per house rules; Palermo/Martin/Cockburn articles impose no reuse restriction on implementing the idea in this repo.

### D1 — (Architect 2026-09-13) Hexagonal/Onion/Clean share the dependency rule, differ in prescribed ceremony

Hexagonal (Cockburn), Onion (Palermo 2008), and Clean (Martin 2012) all enforce the same core rule: dependencies point inward toward the domain; infrastructure is plugged in via dependency-inversion interfaces. Hexagonal is the thinnest statement of it — inside (application/domain) vs outside (driving adapters such as Fiber handlers, Temporal workflows, CLI; driven adapters such as Bun/Postgres, NATS/Valkey/OpenBao), joined by domain-owned ports. It prescribes no inner layers. Onion adds concentric rings (Domain Model center → Domain Services → Application Services → outer Infrastructure/UI/Tests) and Clean adds fixed rings (Entities → Use Cases/Interactors → Interface Adapters/Gateways/Presenters → Frameworks/Drivers) with input/output ports per use-case. In practice Onion/Clean buy explicit orchestration homes (one interactor/service per operation) at the cost of interface-per-operation boilerplate and DTO mapping at every ring; Hexagonal buys the same infra-swap/testability seam with one port per driven capability.

### D2 — (Architect 2026-09-13) ADR-015 already covers the hexagonal seam; Onion/Clean would add only unneeded inner stratification

ADR-015 (refining TKT-028 scoped-YES + TKT-053 seams) already pins what matters: domain = `authz/matrix.go` + `authz/context.go` + `authz/membership.go` contract (stdlib+uuid only); four domain-owned ports (`MembershipRepository` 7 methods at `authz/membership.go:204`, `SearchPathSetter` at `db/setter.go:42`, `HealthChecker` at `server/checker.go`, `Provisioner` in `provision/provisioner.go`); adapters outside (`authz/bun_repo.go` + `authz/mapping.go` boundary, `server/health.go`, provision pgx/fasthttp steps); resilience dep-free + probes unwrapped (ADR-014 cited). What Onion/Clean would add is ceremony we do not need yet: an `entities/` repackaging of the five structs that already ARE stdlib-only domain (TKT-053 Seam 2 verified duplication adds zero purity), a `use-cases/` interactor per operation (AssignRole/RevokeRole/invite-accept are already port methods with deny-by-default + fail-closed semantics tested in-package), and a `gateways/` layer renaming what `BunMembershipRepository`/`TxScopedSearchPathSetter` already do. Evidence: `design-patterns.md` §9.1 records hexagonal scoped-adopted with seam-by-seam extension; no second aggregate (booking/saga/outbox) exists to justify inner rings.

### D3 — (Architect 2026-09-13) Recommendation: REJECT wholesale Onion/Clean adoption; ADAPT vocabulary only on pressure

Reject mandating Onion/Clean repo-wide or as a Go-core rewrite — reasoning: (a) consistency with TKT-028 (clean/onion wholesale already rejected as more ceremony than minimal ports need) and ADR-015 (full `domain|ports|adapters` tree rejected at one-aggregate stage); (b) thin proxies (gateway NestJS, signal Rust, ai Python, ops C#) must stay hexagon-lite per TKT-028/ADR-015 — inner rings there duplicate authority or add boilerplate with no domain to protect; (c) migration tax (repackaging authz/models/provision into rings, per-operation interactors + mappers) with zero testability gain since domain tests already run infra-free. Adapt-only allowance: when the booking/saga/outbox aggregate lands and orchestration logic outgrows port methods, borrow Clean's use-case naming for that slice (one `journey/`-scoped interactor, adapter-injected) without repackaging the whole core; record it as a dated ADR-015 amendment via expand/contract, not a style migration. No code or ADR-015 change in this ticket (out of scope per ticket).

### D1 — Current hexagonal seams inventoried (backend-lead, 2026-09-13)

Core `apps/core/internal` already implements seam-by-seam hexagonal, not full Onion/Clean: `server/checker.go` is a stdlib-only `HealthChecker` port with `health.go` adapters (postgres/NATS/OpenBao/Valkey/Temporal/SeaweedFS) and `server.go` `Deps`/`RunWithDeps` as Seam 1 injection; `authz/membership.go` owns the `MembershipRepository` port + domain structs (stdlib+uuid only) with `authz/bun_repo.go` as the Bun adapter and `authz/mapping.go` as the single DTO↔domain conversion point (`models/` DTOs are Bun-tagged persistence shapes, never cross the boundary); `provision/provisioner.go` is a `Provisioner` service port with `DefaultProvisioner` adapter holding all pgx/fasthttp construction and injectable step funcs; `resilience/` (breaker+retry `Do`) is a domain-neutral cross-cutting lib, explicitly excluded from probes per ADR-014. Reasoning: naming these exact files matters because any Onion/Clean delta must be measured against them, not against a strawman monolith.

### D2 — Onion/Clean delta is additive ceremony, not a fix (backend-lead, 2026-09-13)

Onion/Clean would require: new `entities/` (extract domain structs out of `authz/` into dependency-free core), `usecases/` interactors per operation (e.g. `AssignRole`, `AcceptInvitation`, `ProvisionTenant` each with Input/Output boundary + presenter/gateway interfaces), plus explicit repository/gateway/presenter interfaces per use-case — roughly doubling the current port surface (today one `MembershipRepository` + one `Provisioner` + one `HealthChecker` covers all ops). Cost/risk: high churn (touch `bun_repo.go`, `mapping.go`, `provisioner.go`, `server.go` wiring), import-cycle risk (`models/`↔`authz/` cycle already deliberately avoided by housing mapping in `authz/`), and test-rewrite (fake-driver + hermetic `Deps` tests assume current seams). Rejected full adoption: hexagonal already enforces the dependency rule (domain imports nothing infra; adapters depend inward) which is the shared invariant of all three styles — paying Clean ceremony buys naming, not new decoupling.

### D3 — Verdict: selective in core domain, reject in proxies (backend-lead, 2026-09-13)

Core `authz` + `provision` are the only places where use-case extraction could pay (invitation accept tx in `bun_repo.go:438-506` and `DefaultProvisioner.Provision` orchestration already look like interactors; a thin `usecase` wrapper would clarify without moving entities). Proxies must stay hexagon-lite: gateway `signal-proxy.service.ts` (verbatim forward + `mapProxyError`→UNAVAILABLE), ai `signal_proxy.py` (`SignalProxy` servicer, 5s deadline, abort UNAVAILABLE), ops `SignalProxy.cs` (`SignalBase` forward + `MapProxyError`), signal `src/grpc.rs` (`SignalService` placeholder Enrich/Query/HealthCheck + `build_grpc_services`/`build_opaque_service`) all own zero domain by design (TKT-059/060/061 discipline: never fabricate entities). Reasoning: layering a domain with no domain logic creates mock-owners and drift; the correct proxy pattern is the current deadline + UNAVAILABLE + no-mock contract. Alternative rejected: uniform Onion/Clean across all five runtimes (rejected: over-abstraction of thin forwarders).

### D4 — Supervisor synthesis: reject wholesale, adapt selectively (2026-09-13, supervisor)

What was decided: Do NOT adopt Onion/Clean repo-wide or as a core rewrite. Keep ADR-015 hexagonal seam-by-seam; borrow Clean use-case naming only if a future booking/saga slice earns it (dated ADR-015 amendment). Proxies stay hexagon-lite. Verdict recorded in `design-patterns.md` §9.1.

Reasoning: all three slices agree — same dependency rule, only added inner-ring ceremony (≈ doubling port surface for naming, not decoupling); import-cycle + test-rewrite risk; over-abstraction of zero-domain forwarders. Evidence beats novelty.

## Acceptance criteria

- [x] Onion vs Clean vs Hexagonal compared against ADR-015 reality
- [x] Per-runtime verdict (core vs proxies) with file refs
- [x] Recommendation with reasoning (adopt / adapt / reject) + doc/code follow-ups

## Verification

- Research-only: file reads + source URLs (Palermo 2008, Martin 2012, Cockburn); no `go vet` / test gate
- Evidence: architect comparison, backend seam inventory + delta, research sources — in Decision log above
- Supervisor: §9.1 verdict note added to `design-patterns.md`; no code changes so no commit SHAs

## Risks / open questions

- Over-abstraction of thin proxies (gateway/ai/ops/signal) if applied uniformly
- Clean-architecture ceremony (use-case per operation) vs current seam-by-seam hexagonal pragmatism
