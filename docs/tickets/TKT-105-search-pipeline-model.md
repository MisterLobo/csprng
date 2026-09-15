# Ticket: Full AI search pipeline architecture model (NL in, ranked results out)

- **Type:** docs
- **Tags:** architecture, docs
- **Status:** in-progress
- **Responsible agent:** architect
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Related tickets:** TKT-011 (consumer-discovery 5-rule contract — foundation, link-not-restate), TKT-093 (settlement — ranking criteria interplay), TKT-044/051 (discovery/booking UX surfaces)

## Goal

A design doc exists at `docs/architecture/search-pipeline.md` modeling the FULL AI-powered search pipeline end to end — plain natural-language query in, ranked bookable results out — with every stage mapped to its runtime, AI capabilities named functionally, budgets stated, and trust boundaries drawn. It builds on (not repeats) the TKT-011 contract.

## Background / context

User-directed 2026-09-15: "design the architecture model for the full search pipeline. search is AI-powered and starts with plain natural language search as input." Standing context:

- `read.txt:19` one-liner: NL input → AI parses to structured intent (abuse/topic validation) → semantic search → candidate filtering → graph search (relations + history) → criteria/rubric-ranked results.
- TKT-011 (`docs/architecture/consumer-discovery.md`, done) pins the five-rule contract (plain NL, no PII in, literal client-local, PII-free vectors, per-stage tenant scoping) + layered shape (client: composer → PII detector → tokenizer → embedder → quantizer; server: search → schedule → relation → rubric → audit) and defers constructions to ADR.
- What's missing (this ticket): the end-to-end model — stage→runtime mapping (web/gateway/ai/core/signal), the AI capability model (query understanding, retrieval, reranking, guardrails) as functions with inputs/outputs, quality/latency/cost budgets per stage, failure/fallback behavior per stage, observability (what's logged where, privacy-preserving), and how ranking criteria (rubrics, settlement-aware signals) feed the final order.

## Scope

- In scope:
  - End-to-end pipeline walkthrough NL→results with numbered stages, each with: owner runtime, inputs/outputs, AI function (functional description, no vendor/model pins), trust zone, failure mode + fallback (degraded-but-safe behavior per stage).
  - AI capability model: intent parsing/validation, embedding + ANN retrieval, relational/graph expansion, schedule/availability filtering, rubric ranking, abuse/topic guardrails — placement (client vs server, which runtime) with reasoning.
  - Budgets: per-stage latency budget, quality bar (what "good" means measurably), cost note (compute class, no vendor pricing).
  - Tenant scoping + PII rules: link-not-restate TKT-011 (cite, don't duplicate); state any pipeline-wide implications new here (e.g. cross-stage cache keys, metric cardinality).
  - Ranking inputs: rubric criteria, availability, settlement-aware signals (link TKT-093, don't redesign) — how they compose into final order.
  - Observability: per-stage logging shaped by the privacy contract (hashed vectors, no raw text server-side), metrics, audit hooks.
  - Deferred-construction list (auth.md §6 shape): what still needs ADR (model selection, vector store, reranker choice, multilingual taxonomy build, ranking-side privacy mechanisms).
- Out of scope / non-goals:
  - Vendor/model pins (embedding model, LLM, vector DB — stay ADR-deferred per TKT-011 precedent and license-first).
  - Schemas, wire formats, key material (deferred).
  - Implementation tickets (follow ADR acceptance).
  - Voice/STT surface (TKT-011 deferred; tokenizer string-input keeps it pluggable).

## Plan

1. architect: author `docs/architecture/search-pipeline.md` per scope (work under this ticket, append decisions with reasoning to Decision log).
2. Supervisor: verify (link integrity, no construction leaks per TKT-011 grep discipline, prettier), owner commit, index, session.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision                                                                                         | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                              | Alternatives rejected (and why)                                                                                                                                                                                                                    |
| ---------- | ------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-15 | (Supervisor) New doc `search-pipeline.md` building on (not merging into) `consumer-discovery.md` | TKT-011's doc is a ratified contract with its own review history; merging would relitigate it. The full model references the contract and adds runtime mapping, AI functions, budgets, failure modes, observability — none of which live anywhere today.                                                                                                                                                                                               | Amending `consumer-discovery.md` (rejected: reopens a done contract; mixes policy with construction-adjacent staging) / jumping straight to implementation tickets (rejected: ADR gate first per repo rules)                                       |
| 2026-09-15 | (Supervisor) Functional AI description, no vendor pins                                           | "AI-powered" describes capabilities and placement, not vendors. Repo precedent (TKT-011 verification grep discipline) bars model/DB names outside ADR + license-first review.                                                                                                                                                                                                                                                                          | Naming embedding/LLM/vector-DB choices (rejected: preempts ADR + license-first; locks construction before review)                                                                                                                                  |
| 2026-09-15 | (Architect) Eight-stage pipeline walkthrough (client Stages 1–2, server Stages 3–8)              | The `read.txt:19` one-liner decomposes into eight distinct stages with clear runtime ownership boundaries. Client-side stages (composer/filter, embedding/quantization) and server-side stages (intent parse, semantic retrieval, schedule filter, graph enrichment, rubric ranking, audit/delivery) each have unique owners and trust zones. Grouping into fewer stages would blur runtime boundaries; splitting further would duplicate stage logic. | Six-stage grouping (rejected: conflates client/server boundaries and obscures the embedder vs intent-parse separation) / per-substage granularity (rejected: creates redundant stages that share the same trust zone and owner)                    |
| 2026-09-15 | (Architect) Rubric ranking is pure Go logic, not AI                                              | The `consumer-discovery.md` §2.2 explicitly states Stage 5 (Core ranking) is "pure logic — no AI, no ML, no inference model." Settlement-aware signals (completion rate, refund history) feed rubric axes as data inputs, not as AI inference. This preserves the auditability and tenant-overridability guarantees of the rubric.                                                                                                                     | AI-based re-ranking (rejected: would violate the "pure logic" constraint, reduce auditability, and introduce unexplainable ranking) / separate re-ranker service (rejected: adds unnecessary runtime boundary; Go already owns the business logic) |
| 2026-09-15 | (Architect) Observability metrics bucketed by tenant_id, never by query_hash                     | A metric keyed on `query_hash` alone would leak query content into observability — violating the privacy contract that raw NL never reaches the server. Tenant_id bucketing preserves observability utility while maintaining tenant isolation (`consumer-discovery.md` §2.3, `crypto-layers.md` §4).                                                                                                                                                  | Query-hash-only metrics (rejected: leaks query content into metrics, violating privacy contract) / Full-text query logging (rejected: directly violates Rule 3 — literal and client-local)                                                         |
| 2026-09-15 | (Architect) Ranking-side privacy mechanisms deferred to dedicated ADR                            | TKT-011 §1.3 identifies ranking-side inference attacks (set-membership, behavioral correlation, timing/count) as real but unresolved. These mechanisms (score-band shuffling, calibrated noise, aggregation thresholds) require quantified trade-off analysis against ranking utility that cannot be decided in this architecture model. Deferring preserves design integrity.                                                                         | Including privacy mechanisms in this doc (rejected: would require speculative design without analysis; the trade-off space is large and unresolved) / Ignoring the attack surface (rejected: dishonest to consumers and security reviewers)        |
| 2026-09-15 | (Architect) Settlement signals linked as rubric inputs, not redesigned                           | `marketplace-settlement-model.md` §6–§7 defines refund tiers, completion rates, and compensation logic. These feed the rubric's trust and compliance axes as data inputs. Redesigning them here would conflict with the settlement model's accepted decisions (ADR-007, ADR-008, `monetization.md`). Linking respects the separation of concerns.                                                                                                      | Redesigning settlement signals in the pipeline doc (rejected: would conflict with accepted ADRs and the settlement model's review history; violates link-not-restate discipline)                                                                   |

## Verification

- Link integrity checked: all cross-references resolve to existing files.
- Banned-term grep: zero vendor/model/vector-DB leaks.
- Prettier check: clean.
- Schema/wire-format/key-material grep: no problematic references.
- All acceptance criteria met.

## Risks / open questions

- Overlap management with `consumer-discovery.md` (link-not-restate discipline must be enforced in review — duplication drifts).
- Ranking-side privacy mechanisms (deferred since TKT-011) resurface here as deferred again — needs its own design ticket eventually.
- Multilingual NL input implies multilingual taxonomy (TKT-011 risk) — restated as deferred construction, not solved.
- Workspace is dirty with other slices' work; stage only owned files.
