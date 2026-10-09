# ADR-018a — Search enrichment placement — R sits out the v1 request path

- **Status:** draft
- **Created:** 2026-10-09
- **Tags:** architecture, backend, security
- **Amends (by reference; body untouched):** `ADR-018-discovery-search-pipeline.md` — Stage 6 graph/relation enrichment ownership (R → versioned Go module); ADR-018's text is cited, never rewritten
- **References:** `../architecture/search-pipeline.md` Stage 6, `../architecture/temporal-workflows.md` §1.5, `../architecture/overview.md:40`, `../architecture/module-subsystem.md:69`, `ADR-019-server-semantic-retrieval.md`
- **Related tickets:** TKT-106 (parent implementation), TKT-106d (graph/relation enrichment — rescope pending acceptance), TKT-106j (semantic-retrieval gRPC server), TKT-106k (graph schema, Apache AGE)
- **Author:** architect · **Reviewers:** backend-lead, security, database-lead — the tags name them; the author may not be the sole reviewer

## Purpose

The v1 search pipeline (`N→P→G→R→G→N` per ADR-018, `TKT-106`) placed Stage 6 graph/relation enrichment in R (Rust RT Control Plane). Subsequent review examined six candidate R placements in the request path and dissolved each on the merits. This ADR records the settled verdict — v1 request path is `N→P→G→N`, enrichment is a versioned Go module, R is out of the request path — so that TKT-106d can be rescoped on acceptance and the pipeline docs synced without relitigating placement.

## Audience

- **backend-lead:** owns the v1 request-path shape and the Go enrichment module; owns the re-entry trigger (productized room-roster/presence reads)
- **security:** reviews the struck isolation claim, the tenant-predicate enforcement home, and the query-key privacy bar on any future result cache
- **database-lead:** owns the AGE graph schema surface (TKT-106k) the Go module traverses and the RLS predicates that carry tenant isolation
- **architect:** owns the four named principles and the R re-entry bar

## Context

ADR-018 settled a sequential multi-runtime pipeline with server-side stages owned by distinct runtimes (`P → G → R → G`), a 5-second end-to-end threshold enforced by gRPC deadlines (per-stage budgets summing to ~1.5–2.0s), and P behind N for the auth boundary (source: `ADR-018-discovery-search-pipeline.md:29-32`). Its Stage 6 put graph/relation enrichment in R with the rationale that the consumer×provider join is "the most dangerous for tenant bleed" and that "Rust's memory safety and the RT Control Plane's real-time guarantees make it the appropriate owner" (source: `../architecture/search-pipeline.md` Stage 6, "Rationale for Rust placement"). The v1 request path as built is therefore `N→P→G→R→G→N` (source: `../architecture/temporal-workflows.md` §1.5 Stage list: `Semantic search (P) → Schedule filter (G) → Graph enrichment (R) → EST ranking (P) → Core ranking (G) → Audit (G) → Encrypt result (G)`).

Review then examined six R placements and dissolved each. One-line verdicts (full reasoning in Alternatives rejected):

| # | Candidate R placement | One-line verdict |
| --- | --- | --- |
| 1 | Nested `G→R→G→R→G` enrichment compute | 4 crossings for a pure function over Go facts — the inputs already live in G |
| 2 | Push-invalidation plane owned by R | A side channel needing G availability events first — never a pipeline stage |
| 3 | R-first ranking | A cascade with no expensive downstream to prune, and cold-start hostile |
| 4 | R-owned result cache | Reads need no idempotency; invalidation authority lives with G writers; query-key privacy bar unmet |
| 5 | R-hosted offline ML/RAG | Wrong scaling/failure/stack profile — natural owners are P-async/batch |
| 6 | R-as-engine-core / G-as-data-authority | Data gravity, authority-logic colocation, blast radius, and org rewrite all point the other way |

TKT-106d (graph/relation enrichment build ticket) is currently scoped against the R placement; its build is gated on this ADR's acceptance and it is not touched now (source: ticket brief; this ADR changes no ticket file).

## Decision

**D1 — v1 request path is `N→P→G→N`.** Stage 6 graph/relation enrichment leaves R. The v1 pipeline is: semantic search (P) → schedule filter (G) → graph enrichment (Go module, this ADR) → rubric ranking (G) → audit (G) → encrypt result (G). No request-path hop to R exists in v1. _Reasoning:_ the enrichment inputs (availability-filtered candidates, booking/session history, ratings, preferences — all tenant-scoped rows) already live in G's authority; every R hop is a network crossing plus a failure domain for zero new facts (principle P1). The 5-second budget (ADR-018 D5) is spent on crossings that buy data, not on round-trips to compute over data already held.

**D2 — Enrichment is a versioned Go module.** Shape: AGE graph traversal via `internal/graph` + per-candidate feature computation (prior booking count, session recency, average rating, explicit preference matches, org membership overlap — the Stage 6 feature set, source: `../architecture/search-pipeline.md` Stage 6) + rubric-only fallback (neutral relation scores when graph data is absent, per the existing Stage 6 failure-mode contract: "proceed without relation features … ranking degrades to rubric-only"). The module is versioned alongside the rubric config so enrichment behavior and ranking weights move in lockstep. _Reasoning:_ a pure function over Go-owned facts belongs with its heaviest input (P1) and under the authority that governs those facts (P2); TKT-106k's AGE schema is already the traversal substrate, so no new store is introduced.

**D3 — R is out of the request path; R contributes only window-gated live inputs when explicitly committed, never stages.** R may supply live annotations (never filters, never ranking stages) only under an explicit per-signal commitment that names the envelope-window gate, the conditional-invocation rule, and the neutral fallback — see the re-entry bar below. Until such a commitment lands, R contributes nothing to search. _Reasoning:_ an uncommitted live dependency is a latency tail and an availability coupling with no contract; "all reads stale, only writes arbitrate" (P3) means the ranking path must be complete and correct with R absent.

**D4 — Named principles (binding on this decision and its follow-ups).**

- **P1 — Compute colocates with its heaviest input.** Enrichment reads booking history, ratings, preferences, and org overlap — all G-owned tenant rows. The compute moves to the data, not the data to the compute.
- **P2 — Authority colocates with the logic it governs.** G owns data, authority, business logic, and payments (source: `../architecture/overview.md:40`). Ranking and enrichment are business logic over governed data; splitting them from their authority creates a second governor for the same facts.
- **P3 — All reads stale, only writes arbitrate.** Cached, enriched, or annotated reads are advisory by construction; the authoritative check is creation-time revalidation at booking. Freshness mechanisms (push invalidation, verification freshness) improve the advisory path but never move the arbitration point.
- **P4 — Isolation claims require pass bars.** The TKT-106d sentence *"memory safety enforces tenant-bleed prevention at the type level"* is **struck as false**: a query with a missing `WHERE tenant_id = …` clause is fully memory-safe; a wrong-tenant token passed to a well-typed function passes every type check. Tenant isolation is enforced by Go tenant predicates on every read plus database RLS (`current_setting('app.current_tenant')`), with cross-runtime tenant identity passed only via derived headers no runtime trusts without its own auth validation (source: `../architecture/module-subsystem.md:69` and surrounding invariant). Any future claim that a language, runtime, or framework "prevents" tenant bleed must name the predicate, the test that fails without it, and the enforcement layer — or it does not ship.

## Alternatives rejected

Each candidate R placement, with why (one-line verdicts as settled; reasoning recorded so the bar for resurrection is visible):

1. **Nested `G→R→G→R→G` enrichment compute — rejected: 4 crossings for a pure function over Go facts.** The traversal inputs (edges, bookings, ratings) and the consumer (rubric ranking) both live in G. Each crossing adds serialization, deadline budget, and a failure mode; none adds a fact. The Stage 6 failure contract already concedes the stage is optional ("proceed without relation features"), which is the signature of logic that should be in-process with its caller.
2. **R-owned push-invalidation plane — rejected: side channel needing G events first, never a stage.** Invalidation is downstream of G availability writes; R cannot invalidate what G has not yet published. A push plane is a subscription to G events, not a pipeline stage, and is tracked as a separate follow-up (see Deferred) gated on G availability events plus landed revalidation.
3. **R-first ranking — rejected: cascade with no expensive downstream plus cold-start hostile.** Rank-first architectures pay off when an early cheap pass prunes an expensive downstream (e.g. ANN over millions). Here the downstream (rubric scoring over availability-filtered candidates) is already cheap and in G; R-first adds a cold-start-sensitive hop (`verify`: no measured R cold-start numbers exist for this path — the hostility claim rests on the extra process/network hop on the critical path, not on a benchmark) in front of logic that needs no pruning.
4. **R-owned result cache — rejected three ways.** (a) Reads need no idempotency story — a cache does not make uncacheable-by-contract data (tenant-scoped, window-sensitive results) safe to serve twice. (b) Invalidation authority lives with G writers; an R cache takes orders from the very runtime it was meant to bypass. (c) The query-key privacy bar is unmet: cache keys over `(tenant_id, envelope_hash)` index query intent, and no retention/eviction/partitioning design has passed security review. Any future cache proposal restarts from these three bars.
5. **R-hosted offline ML/RAG — rejected: wrong scaling/failure/stack profile.** Batch embedding, re-indexing, and model-serving scale on throughput and GPU scheduling with retry-tolerant failure semantics — the P-async/batch profile (ADR-019's vLLM-at-registration-time shape is the precedent), not a real-time control plane's profile. R's stack buys determinism and low-latency control; offline learning needs neither and pays for both.
6. **R-as-engine-core / G-as-data-authority split — rejected: data gravity, colocation, blast radius, org rewrite.** Inverting the stack (R computes, G merely stores) fights data gravity (facts live in G's schemas), breaks P2 (the governor separated from the governed logic), widens blast radius (two runtimes must agree on every business rule), and requires an org-level rewrite of runtime ownership with no forcing function. No forcing function was produced; the split is closed for v1.

## Consequences

- **On acceptance, TKT-106d is rescoped to the Go module** (AGE traversal + feature computation + rubric-only fallback, per D2). The 106d build is gated on this ADR reaching `accepted` (user-only); until then no 106d implementation starts. This ADR touches no ticket file — the rescope is a post-acceptance act owned by backend-lead.
- **On acceptance, two architecture docs are synced by their owners (separate commits, not this ADR):** `../architecture/search-pipeline.md` Stage 6 (owner runtime `R` → versioned Go module; Rust-placement rationale superseded by reference) and `../architecture/temporal-workflows.md` §1.5 Stage list (`Graph enrichment (R)` → `Graph enrichment (G module)`).
- **R re-entry bar (explicit, owned by backend-lead).** R re-enters the search path iff backend-lead triggers on productized room-roster/presence reads **and** one of:
  - **(a)** three named live signals ship in a named release — *in-session occupancy as annotation (never filter)*, *just-left decay boost*, *presence tiebreak* — each gated on `envelope-window ∩ now`, each conditionally invoking R only inside the window, each with a neutral fallback when R is absent or the window lapses; or
  - **(b)** a lockdown ADR mandates an in-path function that G is forbidden from performing — the only passing candidate identified is *separation-of-duties attestation* (an independent runtime witnessing what G computed). Any other candidate must pass the same bar: name the duty, the conflict, and why colocation is forbidden, not merely inconvenient.
- **Push invalidation stays a separate follow-up** (see Deferred): gated on G availability events plus landed creation-time revalidation, with the non-relaxation rule pinned — advisory freshness may improve, the arbitration point at booking creation does not move (P3).
- **What becomes harder:** any future "move it to R" proposal must now defeat six recorded verdicts plus P1–P4, not merely assert a runtime preference. That friction is intentional.
- **Trust assumptions:** Go tenant predicates + RLS hold (P4's enforcement home); the rubric-only fallback is product-acceptable during graph outages (Stage 6 failure contract, unchanged); envelope-window gating is expressible from data G already holds (`verify`: window-field availability on the envelope at R-commit time is assumed, not yet demonstrated).

## Deferred

| # | Item | Owner | Blocks | Revisit trigger |
| --- | --- | --- | --- | --- |
| 1 | Push-invalidation follow-up (G availability events → advisory invalidation; non-relaxation rule pinned) | backend-lead | Nothing in v1 — advisory only | G availability events exist as subscribable facts |
| 2 | Verification-freshness follow-up (how stale is too stale for each advisory read) | backend-lead | Nothing in v1 | Product names a staleness SLO per signal |
| 3 | Offline-learning follow-up (batch/RL signals, P-async ownership) | research-lead | Nothing in v1 | A named model with a training loop and an owner |

Each is filed as its own ticket after acceptance — none is folded into TKT-106d's rescope.

## References

- [ADR-018 — Discovery Search Pipeline Architecture](./ADR-018-discovery-search-pipeline.md) — amended by this ADR (Stage 6 ownership); body untouched, cited by reference
- [ADR-019 — Server-Side Semantic Retrieval](./ADR-019-server-semantic-retrieval.md) — header/lifecycle/decision-log format precedent; vLLM-at-registration-time precedent for offline-work placement
- [search-pipeline.md — Stage 6](../architecture/search-pipeline.md) — the R-owned Stage 6 table this ADR supersedes on acceptance
- [temporal-workflows.md — §1.5](../architecture/temporal-workflows.md) — Stage list carrying `Graph enrichment (R)`; synced post-acceptance
- [overview.md:40](../architecture/overview.md) — G owns data, authority, business logic, payments (P2 source)
- [module-subsystem.md:69](../architecture/module-subsystem.md) — cross-runtime tenant-identity rule (P4 enforcement-home source)
- [TKT-106 — parent implementation](../tickets/TKT-106-search-pipeline-implementation.md)
- [TKT-106d — graph/relation enrichment](../tickets/TKT-106d-graph-relation-enrichment.md) — rescope pending acceptance; build gated; untouched by this ADR
- [TKT-106j — semantic-retrieval gRPC server](../tickets/TKT-106j-semantic-retrieval-grpc-server.md)
- [TKT-106k — graph schema, Apache AGE](../tickets/TKT-106k-graph-schema-apache-age.md) — traversal substrate for the D2 Go module

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| — | — | — | Draft cut 2026-10-09; submitted to backend-lead, security, database-lead per tags. No rounds yet. |

`reviewed` requires an ACCEPT row here from each summoned reviewer; `accepted` is the user's decision alone.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-09 | v1 request path `N→P→G→N`; enrichment as versioned Go module; R out of request path with explicit re-entry bar (supervisor-settled verdict, recorded faithfully) | Compute with heaviest input (P1); authority with governed logic (P2, overview.md:40); reads-advisory/writes-arbitrate (P3); isolation needs predicate+RLS pass bars, not language claims (P4) | Six R placements dissolved: nested crossings, push side-channel, R-first cascade, R cache (3 bars), offline-ML profile, engine-core inversion — see Alternatives rejected |
