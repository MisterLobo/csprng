# AI search pipeline architecture model

## Purpose

This doc models the FULL AI-powered search pipeline end to end — plain natural-language query in, ranked bookable results out — with every stage mapped to its runtime, AI capabilities named functionally, budgets stated, trust boundaries drawn, and failure modes specified. It builds on (not repeats) the TKT-011 consumer-discovery contract and the settlement model's ranking-adjacent signals. It is design-only: no implementation, no schemas-as-final, no key material, no vendor or model pins. Open constructions are deferred, not decided.

## Audience

- **architect**: owns the pipeline invariants, approves phase boundaries, and routes construction choices to ADR.
- **security**: reviews the trust-zone boundary at the device edge, the privacy contract across stages, and the AI-path reachability.
- **backend-lead**: enforces envelope discipline, tenant scoping, and audit-log shape on every server-side stage.
- **frontend-lead**: owns the consumer composer UX, the PII/safety filter surface, and the search-to-booking flow (C2 → C3).
- **research-lead**: triages open construction questions and routes them to the discovery ADR or a dedicated search ADR.

## 0. Context

### 0.1 Actors, runtimes, and ground rules

Actors follow `read.txt`:

```text
B1 = Platform owner/vendor
B2 = Tenants owning the Marketplace
C = Service Providers AND Consumers (vertical-specific role)
```

Runtimes follow `read.txt` (see `overview.md` §2 and `architecture.md` §2):

```text
CS = C Sharp: Platform Ops
P  = Python: Own AI authority, inference, intelligence, assistance
R  = Rust: RT Control Plane
N  = NestJS: API Gateway
G  = Go: Owns data, authority, business logic, payments
```

The platform is a modular monolith — domain-isolated runtimes share one Percona instance with schema-per-tenant isolation (`architecture.md` §1, §4). This matters for the pipeline: stages cross runtime boundaries but share the same tenant-scoped data plane, so tenant predicates must propagate across every inter-runtime call.

### 0.2 The one-line pipeline

`read.txt:19` states the pipeline in one line:

> Consumer inputs search terms in their natural language. AI then parses the input and infers into a structured intent with validations for abuse or inappropriate topics/terms then uses semantic search for similarities, filters the candidates by schedule and slot availability and graph search for relation and historical data then provides a ranked result based on criteria and rubrics.

This doc expands that one-liner into eight numbered stages, each with owner runtime, inputs/outputs, AI function (functional only), trust zone, and failure mode. Every stage obeys the five-rule contract from TKT-011 (`consumer-discovery.md` §1), which this doc cites but does not restate.

### 0.3 What the results feed

Search results feed the client booking flow. C2 (discovery, `client-discovery.html`) presents ranked provider cards; selecting a provider navigates to C3 (booking, `client-booking.html`) with the chosen provider, service, and available slots. The ranked result list is the bridge between search and booking — its composition directly determines which provider the consumer sees and therefore which booking path is entered. Settlement-aware signals that affect ranking (e.g. provider completion rate, refund history) therefore have downstream effects on booking volume and revenue, not just result ordering.

## 1. Invariants

These invariants survive all phases, including future ADR-driven changes to embeddings, indexes, or ranking models. They are inherited from the TKT-011 consumer-discovery contract (`consumer-discovery.md` §1) and the security model (`security.md` §2, §7). This doc adds pipeline-wide implications where new.

**Rule 1 — Plain NL input.** The composer accepts natural-language phrasing as typed. No controlled vocabulary. PII found in raw input is filtered or blinded before search. (Source: `consumer-discovery.md` §1.1, §1.2.)

**Rule 2 — Literal and client-local.** The raw text never reaches the server. The server holds only a structured envelope and taxonomy tokens. There is no masked-text path — masking would leave the server holding a derivable input, which the design rejects. (Source: `consumer-discovery.md` §1.3.)

**Rule 3 — Embeddings over PII-filtered text.** The embedder receives the raw NL with PII removed. Provider embeddings are over generic service descriptions. The property "no PII in vectors" comes from filtering before embedding. Vectors are quantized for transport, tenant-scoped, hashed in debug logs. (Source: `consumer-discovery.md` §1.4.)

**Rule 4 — Tenant-scoped results.** Every read path is partitioned by tenant. Isolation is enforced at every stage (semantic search, schedule filter, relation-graph enrichment, rubric, audit, cache, metrics), not only at the API gateway. Tenant identity is derived from the verified session, never from request body or consumer-controlled headers. One missing `tenant_id` predicate is a data-breach class incident. (Source: `consumer-discovery.md` §1.5, §2.3.)

**Rule 5 — Content safety.** A safety filter screens NL input and taxonomy-token output for abuse, controlled/regulated advice topics, and platform-policy violations. This is a content-moderation layer independent of the PII detector. (Source: `consumer-discovery.md` §1.2.)

**Pipeline-wide implications new here:**

- **Cross-stage cache keys** must include `(tenant_id, envelope_hash, rubric_version)` — never `query_hash` alone. A cache key that omits the tenant allows cross-tenant bleed. (Source: `consumer-discovery.md` §2.3.)
- **Metric cardinality** must be bucketed by `tenant_id`. A metric keyed on `query_text` alone would leak query content into observability. (Source: `crypto-layers.md` §4, `consumer-discovery.md` §2.3.)
- **AI-path reachability** is bounded by the security carve-out: the AI path reaches consented L2 envelopes only; session content stays endpoint-held unless disclosed per artifact (`security.md` §7, `crypto-layers.md` §6). The search pipeline never pulls non-consented content — the query is the consumer's NL input, not session content.

## 2. Phases

The pipeline is strictly sequential: input → parse/sanitize → semantic → schedule → graph → ranking → audit → delivery. Each stage narrows the candidate set; later stages operate on the output of earlier stages. The pipeline has two trust zones with a hard boundary at the device edge: everything client-side is plain-text-capable; everything server-side sees only the structured envelope, taxonomy tokens, and their quantized vector representation.

### 2.1 Stage-by-stage walkthrough

#### Stage 1 — Client-side Composer & PII/Safety Filtering

| Field                       | Value                                                                                                                                                                                                                                                                                                          |
| --------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Owner runtime**           | `@csprng/web` (browser, WebAssembly-capable)                                                                                                                                                                                                                                                                   |
| **Inputs**                  | Raw natural-language query string typed by the consumer                                                                                                                                                                                                                                                        |
| **Outputs**                 | PII-filtered text; list of excluded/blinded terms; safety-filtered pass/flag                                                                                                                                                                                                                                   |
| **AI function**             | PII detection (deterministic: regex for emails/phones/URLs/addresses, multilingual common-first-names list, capitalization and co-occurrence heuristics) and content-policy screening (abuse, controlled topics, platform policy)                                                                              |
| **Trust zone**              | Client device — plain-text-capable zone. Raw NL lives here only                                                                                                                                                                                                                                                |
| **Failure mode + fallback** | PII filter false positive (common word mistaken for name): proceed on remainder, consumer sees "we excluded: X" notice. Safety filter false positive: flag for review, proceed on remainder. Filter unavailable: proceed on raw input with consumer notice; degrades privacy posture but does not block search |

**Rationale for client-side placement:** The raw NL must never leave the device (`consumer-discovery.md` Rule 3, Rule 2). Placing the PII and safety filters on the client is the single point of privacy enforcement — PII never reaches the embedder and never enters the semantic search. The filters are deterministic and lightweight (no ML model, no on-device inference), so they fit the browser without significant compute.

#### Stage 2 — Client-side Embedding & Quantization

| Field                       | Value                                                                                                                                                                                                                                                                                                                                 |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Owner runtime**           | `@csprng/web` (browser, WebAssembly inference) or `P` (Python AI authority) for model hosting                                                                                                                                                                                                                                         |
| **Inputs**                  | PII-filtered text                                                                                                                                                                                                                                                                                                                     |
| **Outputs**                 | Dense vector representation (float32), quantized to int8 for transport; model version identifier                                                                                                                                                                                                                                      |
| **AI function**             | Embedding model transforms PII-filtered text into a dense vector capturing semantic meaning of the service description. Quantization reduces vector precision for transport efficiency                                                                                                                                                |
| **Trust zone**              | Client device for inference; server receives only the int8 vector and PII-filtered text                                                                                                                                                                                                                                               |
| **Failure mode + fallback** | Embedder unavailable on device: degrade to lexical/token-based matching (search proceeds on taxonomy tokens without semantic matching). Quantization failure: ship float32 vector (larger payload, same semantic content). Model version mismatch: reject query, prompt consumer to retry; the model version is part of the cache key |

**Rationale for client-side placement:** The raw NL never leaves the device, so the embedding must happen before transmission (`consumer-discovery.md` Rule 3, Rule 4). The embedder receives only the PII-filtered text — PII was excluded by construction in Stage 1, so the embedding cannot contain PII. Provider embeddings are over generic service descriptions authored by the provider, independent of any consumer query.

#### Stage 3 — Server-side Intent Parsing & Validation

| Field                       | Value                                                                                                                                                                                                                                                                                                                                               |
| --------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Owner runtime**           | `N` (NestJS API Gateway) routes; `P` (Python AI authority) parses                                                                                                                                                                                                                                                                                   |
| **Inputs**                  | PII-filtered text + int8 vector + model_version + verified session (tenant_id)                                                                                                                                                                                                                                                                      |
| **Outputs**                 | Structured intent envelope (service type, subject, time window, language, audience, urgency); abuse/topic validation flag                                                                                                                                                                                                                           |
| **AI function**             | Parse the PII-filtered text into a typed structured envelope: extract service type, subject tags, time window, language, target audience, and urgency. Validate against content-policy categories (abuse, controlled/legal/medical/financial advice topics). Enforce the tenant predicate from the verified session                                 |
| **Trust zone**              | Server — no-consumer-text zone. The server holds only PII-filtered text, never raw NL                                                                                                                                                                                                                                                               |
| **Failure mode + fallback** | Parse failure (ambiguous or malformed intent): use raw taxonomy tokens as the intent envelope, flag for review, proceed with best-effort matching. Validation failure (controlled topic without licensing): flag for review, may restrict candidate set to licensed providers only. Session/tenant resolution failure: reject the request (401/403) |

**Rationale for server-side placement:** The structured envelope is the server-side contract. The consumer sends the PII-filtered text and the vector; the server transforms it into a typed envelope that downstream stages can operate on. Tenant identity is derived from the verified session established by auth — the pipeline reads `tenant_id` from the session, never from request body or consumer-controlled parameters (`consumer-discovery.md` Rule 5, `auth.md` §0).

#### Stage 4 — Server-side Semantic Retrieval

| Field                       | Value                                                                                                                                                                                                                                                                                                     |
| --------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Owner runtime**           | `P` (Python AI authority)                                                                                                                                                                                                                                                                                 |
| **Inputs**                  | int8_vector + tenant_id + structured intent envelope                                                                                                                                                                                                                                                      |
| **Outputs**                 | Top-N candidate set (provider IDs + match scores) pre-filtered by tenant visibility                                                                                                                                                                                                                       |
| **AI function**             | Vector similarity search over provider embeddings (service descriptions authored by providers). Pre-filter by `provider.tenant_visibility ⊇ tenant_id`. Return candidates whose embeddings best match the query vector                                                                                    |
| **Trust zone**              | Server — tenant-scoped zone. All reads carry the tenant predicate                                                                                                                                                                                                                                         |
| **Failure mode + fallback** | ANN service unavailable: fall back to lexical/token-based keyword matching on the PII-filtered text. Index stale after model upgrade: serve with previous model's vectors, flag for re-indexing, log staleness. Zero candidates: proceed to Stage 5 with empty set; downstream stages return empty result |

**Rationale for server-side placement:** The vector index is server-owned and tenant-partitioned (`consumer-discovery.md` §2.2). The semantic search operates on the int8 vector derived from the PII-filtered text — the server never sees the raw NL, only the vector and the filtered text. The tenant predicate is applied at query time, never post-filter.

#### Stage 5 — Server-side Schedule/Availability Filtering

| Field                       | Value                                                                                                                                                                                                                                                                                                |
| --------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Owner runtime**           | `G` (Go)                                                                                                                                                                                                                                                                                             |
| **Inputs**                  | Candidate set from Stage 4 + time window from intent envelope                                                                                                                                                                                                                                        |
| **Outputs**                 | Availability-filtered candidate set (providers with a matching slot)                                                                                                                                                                                                                                 |
| **AI function**             | Slot matching: determine whether each candidate has an available time slot overlapping the requested time window. Pure logic — no AI, no ML, no inference model                                                                                                                                      |
| **Trust zone**              | Server — tenant-scoped. Slot data is in the tenant schema; availability is indexed on `(provider_id, time_range)`                                                                                                                                                                                    |
| **Failure mode + fallback** | Schedule data unavailable: proceed with all Stage 4 candidates (degraded — may return providers without available slots, flagged in result metadata). No matching slots: return empty result or widen the window with consumer notice. Tenant predicate missing: reject (data-breach class incident) |

**Rationale for Go ownership:** Schedule/availability is pure business logic over tenant-scoped data, owned by the Go runtime (`architecture.md` §2, `consumer-discovery.md` §2.2). It carries the same tenant predicate through to availability slots — no other tenant's slot data is visible.

#### Stage 6 — Server-side Graph/Relation Enrichment

| Field                       | Value                                                                                                                                                                                                                                                                                       |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Owner runtime**           | `G` (Go — versioned in-process module: traversal via `internal/graph` + feature computation + rubric-only fallback)                                                                                                                                                                                                                                                                 |
| **Inputs**                  | Availability-filtered candidate set + consumer graph data (prior bookings, session history, explicit opt-in preferences)                                                                                                                                                                    |
| **Outputs**                 | Enriched candidate set with per-candidate relation features (e.g. "you booked this provider 3 times in the last year, rating 4.8")                                                                                                                                                          |
| **AI function**             | Graph traversal over structured relationship data: compute relation-path features for each candidate. Features include prior booking count, session recency, average rating, explicit preference matches, and org membership overlap                                                        |
| **Trust zone**              | Server — tenant-scoped graph. Every edge is tenant-stamped; every read is scoped to the authenticated tenant's named graph                                                                                                                                                                  |
| **Failure mode + fallback** | Graph service unavailable: proceed without relation features (ranking degrades to rubric-only, no affinity signal). Edge data missing for a candidate: that candidate receives zero relation score, not exclusion. Consumer has no graph history: candidate receives neutral relation score |

**Rationale (superseded — see ADR-018a):** Stage 6 is a versioned in-process Go module per ADR-018a (accepted 2026-10-09): v1 request path is `N→P→G→N`, R sits out the request path.

**Critical privacy property:** The search query (raw or filtered) is never stored in or used as input to the graph DB. Detected PII is excluded from both the vector store and the graph store. Per-candidate features are computed server-side and ship only as part of the final encrypted result list — the consumer never sees a raw graph dump.

#### Stage 7 — Server-side Rubric Ranking & Result Composition

| Field                       | Value                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                     |
| --------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Owner runtime**           | `G` (Go)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  |
| **Inputs**                  | Enriched candidate set from Stage 6 + rubric config (versioned, tenant-overridable) + EST inputs (explicit signal trees; first-pass computed inside the G rubric stage per ADR-018a D1a) + settlement-aware signals                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| **Outputs**                 | Final ranked result list (provider IDs, rank positions, per-axis score breakdowns)                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        |
| **AI function**             | Rubric scoring: compute weighted axis scores for each candidate. Axes include relevance (semantic + lexical match), availability fit, affinity (prior relationship, language match, org membership), trust signals (rating, completion rate, credentials), compliance (licensed in jurisdiction, KYC status), safety (no negative graph edges), diversity (deliberate result diversification), and tenant policy (org-level allow/deny lists, white-label weighting). EST first-pass (explicit signals the consumer opted into), computed inside the G rubric stage per ADR-018a D1a, composes as a first-pass ranking pass. Settlement-aware signals (provider completion rate, refund history, dispute status) influence trust and compliance axes |
| **Trust zone**              | Server — tenant-scoped. Rubric overrides keyed on `tenant_id`; never default-applied across tenants                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| **Failure mode + fallback** | Rubric config unavailable: use default weights, flag the result set, log the fallback. Rubric engine error: fall back to Stage 4 semantic ordering with consumer notice. Cold-start (provider with no embeddings, no history, no reviews): explicit cold-start path — the rubric must not silently fall back to a degraded ranking without flagging it. EST unavailable: proceed with rubric-only ranking                                                                                                                                                                                                                                                                                 |

**Rationale for Go ownership:** The final ranking is pure logic — no AI, no ML, no inference model (`consumer-discovery.md` §2.2). Rubric weights are versioned, tenant-overridable, and logged. Product and legal can override per tenant without code changes. The Go runtime owns all business logic that produces the result.

**Ranking composition (how the axes compose into final order):**

1. **EST first-pass** (Stage 4 in `consumer-discovery.md`): explicit signals the consumer opted into — prior relationship, saved providers, explicit preferences, org membership. EST scores are computed from the consumer's own structured data, not behavioral inference. Per ADR-018a D1a, this first-pass is computed inside the G rubric stage, not as a separate P hop.
2. **Core rubric** (Stage 5): the final rank by weighted rubric axes. Rubric weights are versioned and tenant-overridable.
3. **Settlement-aware signals** (linked, not redesigned): provider completion rate, refund history, and dispute status feed the trust and compliance axes (`marketplace-settlement-model.md` §6, §7). These are not redesigned here — they are referenced as inputs to the rubric axes, following the settlement model's established principles (providers earn 100% of session fee; **the tenant keeps the booking fee and platform revenue is B2B only** — subscriptions, provisioned resources, enterprise features; refund tiers affect provider compensation). **[Corrected 2026-10-05: this read "booking fee is platform revenue", which contradicted `overview.md:22` ("Each B2 tenant owns a marketplace instance") and the corrected settlement model at `marketplace-settlement-model.md` §2/§3.1 — see `TKT-093`.]**
4. **Diversity and tenant policy** as final re-rankers: deliberate result diversification prevents homogeneity; org-level allow/deny lists and white-label weighting enforce tenant policy.

The composition is: `EST_score → rubric_weighted_axes → diversity_re_rank → tenant_policy_filter → final_rank`. Rubric version used at ranking time is recorded in the audit log.

#### Stage 8 — Server-side Audit & Encrypted Result Delivery

| Field                       | Value                                                                                                                                                                                                                                |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| **Owner runtime**           | `G` (Go) produces; `N` (NestJS) routes; client receives                                                                                                                                                                              |
| **Inputs**                  | Final ranked list + audit data (envelope hash, candidate IDs at each stage boundary, rubric version, EST score components)                                                                                                           |
| **Outputs**                 | Encrypted result list under consumer session key; audit record                                                                                                                                                                       |
| **AI function**             | Audit logging: record stage-by-stage candidate counts, rubric version, EST components, and final ranked IDs. Encryption: result encrypted under consumer session key before passing through the gateway routing boundary             |
| **Trust zone**              | Server → gateway → client. Metadata (candidate count, rank positions) is tenant-scoped before encryption                                                                                                                             |
| **Failure mode + fallback** | Audit failure: still return results, log warning. Audit is best-effort for delivery but mandatory for compliance — a failed audit write does not block the result. Encryption failure: reject the response, flag for security review |

**Result delivery flow:** G produces the final ranked list → passes through N (API Gateway) as the routing boundary → result encrypted under consumer session key → client. The result passes through N's routing boundary but is encrypted before N sees plaintext content. The consumer's booking flow (C2 → C3) is triggered by selecting a provider from this ranked list (`docs/design/onboarding/README.md` C2 → C3 navigation).

### 2.2 Per-stage budgets

| Stage                               | Latency budget                                     | Quality bar                                                                                                     | Compute class                                                          |
| ----------------------------------- | -------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| 1 — Client PII/Safety Filtering     | <100ms (on-device)                                 | PII detection precision ≥99% (low false-positive rate on common words); safety filter catches policy violations | Lightweight deterministic regex + name list; no ML inference on device |
| 2 — Client Embedding & Quantization | <500ms (on-device, cold-start model load excluded) | Vector captures semantic meaning of service description; quantization preserves >95% of float32 similarity      | On-device WASM inference; model load is one-time per session           |
| 3 — Intent Parsing & Validation     | <200ms (server)                                    | Structured envelope captures all intent fields; abuse/topic validation flags correctly                          | Moderate — Python AI authority; stateless parse                        |
| 4 — Semantic Retrieval              | <300ms (server)                                    | Top-N candidates relevant to query; tenant predicate applied at query time                                      | ANN vector search; Python AI authority; index maintained per tenant    |
| 5 — Schedule/Availability           | <150ms (server)                                    | All candidates with matching slots returned; no tenant bleed                                                    | Pure Go logic; tenant-scoped DB read                                   |
| 6 — Graph/Relation                  | <200ms (server)                                    | Relation features computed for all surviving candidates; tenant scope enforced at every edge                    | Go in-process module per ADR-018a; AGE traversal via internal/graph                                  |
| 7 — Rubric Ranking                  | <100ms (server)                                    | Final rank reflects rubric axes correctly; cold-start flagged; tenant override applied                          | Pure Go logic; no inference; versioned config lookup                   |
| 8 — Audit & Delivery                | <100ms (server)                                    | Audit record complete; result encrypted before gateway                                                          | Go audit write; N routing; encryption under session key                |

**End-to-end budget:** The full pipeline should complete within ~1.5–2.0 seconds under normal conditions, dominated by Stages 2 (on-device) and 4 (server-side ANN). Stages 5–7 are pure logic and are fast. Latency budget is a design target; graceful degradation per-stage fallback preserves correctness over speed.

### 2.3 Ranking composition summary

The final rank is composed from four layers, each owned and auditable:

1. **EST (Explicit Signal Trees)** — first-pass ranking by consumer opt-in signals (prior relationship, saved providers, preferences, org membership). Computed from consumer's own structured data. Not behavioral inference.
2. **Core rubric** — weighted axis scoring (relevance, availability fit, affinity, trust signals, compliance, safety, diversity, tenant policy). Versioned, tenant-overridable, logged. Pure logic, no AI.
3. **Settlement-aware signals** — provider completion rate, refund history, dispute status feed trust and compliance axes. Referenced from `marketplace-settlement-model.md` §6 (refund impact on compensation) and §7 (subscription settlement). Not redesigned here; linked as inputs.
4. **Diversity + tenant policy** — deliberate result diversification; org-level allow/deny lists and white-label weighting as final re-rankers.

The rubric is policy, not code: per-axis scoring produces a per-axis breakdown that the UI can render ("why this provider") and that disputes can audit. Rubric weights live in a versioned config; the version used at ranking time is recorded in the audit log.

### 2.4 Observability (privacy-preserving)

Observability is shaped by the privacy contract: no raw text server-side, hashed vectors, tenant-scoped metrics.

**Per-stage logging:**

- Every stage logs: stage name, tenant_id, envelope_hash, candidate_count_in, candidate_count_out, rubric_version (where applicable), stage duration.
- Never logged: raw NL query, PII-filtered text, key bytes, wrapped DEKs, blind-index keys/values, plaintext PII.
- Vectors are hashed in debug logs (`crypto-layers.md` §4: kid plus scope labels only).
- Log-safe: `kid` values freely for rotation tracking; key bytes, wrapped DEKs, blind-index keys and values, and plaintext PII never appear in logs, metrics, traces, or spans.

**Metrics:**

- Bucketed by `tenant_id`; sampling preserves tenant distribution.
- Per-stage latency histograms, candidate set size trajectories, fallback invocation counts, filter false-positive rates.
- Metric cardinality is constrained by `tenant_id` bucketing — a query-hash-only metric key would leak query content.
- AI-path metrics (embedding dimension, model version, parse confidence) are emitted as OTel spans carrying `kid` plus scope labels only (`crypto-layers.md` §5).

**Audit hooks:**

- Stage-boundary audit records: envelope_hash, stage_name, candidates_in_out_counts, rubric_version, EST_score_components, final_ranked_ids.
- Never includes: raw NL query, PII, key bytes, wrapped DEKs.
- Retention per tenant config and regulation (see `audit-trails.md`).

**Cross-runtime observability:** OTel spans carry `kid` plus scope labels only across all runtime boundaries (N → P → G → N). No session keys on NATS. Service traffic uses mTLS (`architecture.md` §3).

## 3. Boundaries

- Envelopes and mechanisms live in `crypto-layers.md`; this doc adds no crypto construction.
- Tenancy claims and tuple scope live in `tenancy-data.md`; this doc consumes the tenancy key (`b1_tenant, org_id, provider_id, consumer_id, session_id`) but does not redefine it.
- Trust boundaries and threat model live in `security.md`; this doc adds pipeline-specific threat observations (§2.1 failure modes) and the AI-path carve-out (`security.md` §7).
- Authentication, sessions, and `sub`/tenant claim propagation live in `auth.md`; discovery reads `tenant_id` from the verified session established by auth, never independently.
- Mirror topology, on-device distribution model, and operational shape live in `operations.md`; the client-side stages (1–2) run inside that mirror.
- SDK and stack choices live in `tech-stacks.md`; this doc fixes no library or version.
- Ranking-adjacent settlement signals are defined in `marketplace-settlement-model.md`; this doc references them as rubric inputs and does not redesign settlement logic.
- The consumer-discovery contract (`consumer-discovery.md`) states the five rules, the layered pipeline shape, and the trust-zone boundary; this doc expands it with runtime mapping, budgets, failure modes, and observability. The contract is not restated here beyond citation.
- Disclosure holds in every phase: session content discloses only by per-artifact explicit consent of the authorized client; no standing decryption right; no break-glass. Search input is not session content, but it is governed by the same upstream principle — the consumer's literal words never leave the device unless the design contract says otherwise, and the design contract says otherwise never.

## 4. Deferred to ADR

The following constructions remain open and must be resolved by ADR before implementation:

| #   | Deferred construction                                                                                                                                                      | Suggested ADR                         | Rationale for deferral                                                                                                                                                                                                                |
| --- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | **Model selection** (embedding model, intent parser, abuse classifier)                                                                                                     | Discovery ADR (suggested ADR-004)     | TKT-011 precedent defers model selection to ADR; license-first review required. Property targets only, no vendor pins.                                                                                                                |
| 2   | **Vector index construction** (per-tenant index vs partitioned shared index, ANN parameters, re-indexing cadence on model upgrades, visibility-change propagation latency) | Discovery ADR (suggested ADR-004)     | Index shape affects performance and tenant isolation; must be decided before Stage 4 can be implemented.                                                                                                                              |
| 3   | **Re-ranker choice** (how EST and rubric axes are weighted and composed)                                                                                                   | Discovery ADR or dedicated search ADR | Rubric weights are tenant-overridable and versioned; the composition algorithm itself needs a design decision.                                                                                                                        |
| 4   | **Multilingual taxonomy build**                                                                                                                                            | Discovery ADR (suggested ADR-004)     | Multilingual NL input implies multilingual taxonomy. The PII filter's name list and the safety filter's controlled-topic list must cover all supported languages. Coverage scope, update cadence, and size budget need decisions.     |
| 5   | **Ranking-side privacy mechanisms** (score-band shuffling, calibrated noise, aggregation thresholds, set-membership inference mitigations)                                 | Dedicated privacy ADR                 | TKT-011 §1.3 identifies ranking-side privacy as a real attack surface (output-side set-membership inference, behavioral correlation, timing/count signals). Quantified trade-offs against ranking utility need their own design pass. |
| 6   | **Embedding model distribution and quantization scheme**                                                                                                                   | Discovery ADR (suggested ADR-004)     | On-device runtime distribution (browser-compatible and mobile-compatible), int8 vs alternative quantization, per-device compute budget, graceful degraded mode for low-end devices.                                                   |
| 7   | **On-device compute distribution and graceful degradation**                                                                                                                | Discovery ADR (suggested ADR-004)     | Low-end mobile budget, browser support matrix, fallback paths for unsupported environments.                                                                                                                                           |
| 8   | **Voice input plug-in shape**                                                                                                                                              | Discovery ADR (suggested ADR-004)     | On-device STT distribution, STT-to-tokenizer hand-off, safety filter applicability to transcribed text, transparent feedback surface. TKT-011 defers; tokenizer string-input keeps it pluggable.                                      |
| 9   | **Audit log retention enforcement**                                                                                                                                        | Audit ADR                             | Retention per tenant config and regulation needs enforcement mechanism, not just policy statement.                                                                                                                                    |
| 10  | **Cache key strategy and eviction**                                                                                                                                        | Caching ADR                           | Cross-stage cache keys `(tenant_id, envelope_hash, rubric_version)` need a concrete strategy: TTL, eviction, invalidation on model upgrade or rubric version change.                                                                  |

---

_Architecture model completed 2026-09-15. Design-only: no implementation, no schemas-as-final, no key material, no vendor or model pins. Implementation tickets follow ADR acceptance. This doc builds on (not merges into) `consumer-discovery.md`; the five-rule contract is cited, not restated._
