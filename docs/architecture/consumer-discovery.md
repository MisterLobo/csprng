# Consumer discovery design

## Purpose

This doc designs the consumer-side search pipeline that turns a natural-language query into a tenant-scoped, ranked list of booking candidates. It states day-one invariants that survive every phase, names the pipeline shape, identifies the trust-zone boundary at the device edge, and defers every construction choice to a future ADR — matching the link-not-restate contract this repo's other arch docs use. It is design-only: no implementation, no schemas-as-final, no key material, no library or version selection.

## Audience

- **architect**: owns the discovery invariants, approves phase boundaries, and routes construction choices to ADR.
- **security**: reviews the trust-zone boundary, the taxonomy-constrained input surface, vector handling, and tenant isolation at every stage.
- **backend-lead**: enforces envelope discipline, tenant scoping, and audit-log shape on the server-side stages.
- **frontend-lead**: owns the consumer composer UX, the taxonomy autocomplete surface, and the opt-in preferences model.
- **research-lead**: triages open construction questions and routes them to the discovery ADR.

## 0. Actors, runtimes, and ground rules

Actors follow `read.txt` (updated marketplace model, confirmed by user 2026-09-05):

```text
B1 = SaaS Platform owner/vendor
B2 = Tenants owning the Marketplace
C = Service Providers AND Consumers eg Consultants, Tutors, Recruiters + Learners, Contractors, Clients
```

Note: C's role (provider-only, consumer-only, or both) is vertical-specific and is determined by the tenant's vertical configuration. In some verticals C is always a consumer searching for a provider; in others C is always a provider searching for clients; in yet others — recruiting, freelance, some coaching — C occupies both roles simultaneously. The taxonomy, the PII rules, the relation-graph shape, and the rubric polarity all follow from the vertical configuration, not from a universal assumption. B2 is the tenant; C is always scoped to a tenant. The five-rule contract and tenant-scoping invariants apply unchanged regardless of which role C occupies in a given vertical.

Runtimes follow `read.txt`:

```text
CS = C Sharp: Platform Ops
P = Python: Own AI authority, inference, intelligence, assistance
R = Rust: RT Control Plane
N = NestJS: API Gateway
G = Go: Owns data, authority, business logic, payments
```

The discovery journey direction — who is searching for whom — is vertical-specific and determined by the tenant's vertical configuration. In verticals where C is a consumer, C searches for providers. In verticals where C is a provider, C searches for consumers or clients. In bidirectional verticals, C searches in both directions. The pipeline shape and the five-rule invariants are identical regardless of direction; only the relation-graph edge direction and the rubric polarity (who is being ranked) change. Storage follows layers, not any other grouping, per [crypto-layers.md](./crypto-layers.md) §§1–3: L1 client-side E2EE for live media and confidential doc bodies; L2 tenant/org keys for stored PII, booking fields, and envelopes; L3 platform keys for system secrets; L4 TDE for compliance at rest (NOT a privacy control). Disclosure holds in every phase: session content discloses only by per-artifact explicit consent of the authorized client; no standing decryption right; no break-glass. Search input is not session content, but it is governed by the same upstream principle — the consumer's literal words never leave the device unless the design contract says otherwise, and the design contract says otherwise never.

## 1. Day-one invariants (MUSTs)

These MUSTs survive all phases of the pipeline, including future ADR-driven changes to embeddings, indexes, or ranking models. Violating any one of them is a privacy-contract break, not a feature decision.

### 1.1 The five-rule contract

**Rule 1 — Plain NL input.** The composer accepts natural-language phrasing as the consumer typed it. Concrete examples of what the input actually looks like:

```text
"Need a Math Tutor for Friday exams that can speak Latin and available from 6PM EST"
"English tutor for my 6yo kid available on Saturday"
```

Both examples contain only service descriptions — subject, language, time, audience — with no names, contact info, or identifying content. The first parses to tokens `[math, tutor, friday, exam-prep, latin, 6pm-est]` and envelope `{service_type: tutor, subject: [math], time: {day: friday, time: "18:00", tz: "EST"}, language: [latin], urgency: exam-prep}`. The second parses to tokens `[english, tutor, child, saturday]` and envelope `{service_type: tutor, subject: [english], audience: child, time: {day: saturday}}`. A constrained grammar that rejects common English words as potential PII is hostile to the product; the design accommodates plain phrasing without forcing a controlled vocabulary up front.

**Rule 2 — Any keyword accepted; PII filtered or blinded before search.** The composer accepts any keyword the consumer types. There is no pre-defined taxonomy or vocabulary constraint. PII (names, contact info, identifying content) found in the raw input is either dropped from the search input or blinded (replaced with an opaque token), and is excluded from the semantic search. The search proceeds on the non-PII remainder. For example, `"Math tutor for Ana"` — `Ana` is dropped or blinded, and only `math tutor` enters the search. The consumer sees a note that PII was excluded ("we excluded: Ana") but the search completes. PII never reaches the embedder and never enters the semantic search. This is the single point of privacy enforcement in the search pipeline.

**Rule 3 — Literal and client-local.** The raw text never reaches the server. The server holds only a structured envelope (typed fields) and taxonomy tokens (closed-vocabulary terms from the published taxonomy). There is no masked-text path on the wire — masking would still leave the server holding a derivable input, and the design rejects that intermediate position. Any future proposal to ship raw or masked text to the server is rejected on principle.

**Rule 4 — Embeddings are over the PII-filtered text, not the raw input.** The embedder receives the raw NL with PII removed — the non-PII remainder after filtering. For example, `"Math tutor for Ana"` → filter → `"Math tutor"` → embed. Provider embeddings are over generic service descriptions authored by the provider (e.g. `"Math Tutor"`, `"Licensed Legal Counsel"`, `"Teaches children"`, `"Speaks Latin"`). The property "no PII in vectors" comes from the filtering step before embedding — PII is excluded from the embedder by construction. Embeddings over service descriptions cannot be inverted to recover PII because PII was not in the input. Vectors are quantized for transport, tenant-scoped, hashed in debug logs, and deleted with the tenant.

**Rule 5 — Tenant-scoped results.** Every read path on the server side is partitioned by tenant. Isolation is enforced at every stage of the pipeline (semantic search, schedule filter, relation-graph enrichment, rubric, audit, cache, metric), not only at the API gateway. Tenant identity is derived from the verified session, never from request body, query params, or headers the consumer controls. One missing `tenant_id` predicate is a data-breach class incident.

### 1.2 Content safety and the safety filter

The taxonomy-constrained composer prevents PII from entering the pipeline. The safety filter handles a separate concern: **content policy compliance.** It screens the NL input and the taxonomy-token output for:

- Abuse or harassment language
- Controlled or regulated advice topics (legal, medical, financial) that require professional licensing or carry liability
- Topics that violate platform policy regardless of whether they are identifying

This is not a PII detector. PII cannot enter the pipeline. The safety filter is a content-moderation layer that enforces platform policy on what services can be offered and searched, independent of who is doing the searching.

### 1.3 What these rules do and do not protect against

**Protected against:** the server holding consumer free-form text; PII entering the search pipeline; cross-tenant data bleed via missing predicates; embeddings over identifying content; silent transmission of disallowed content through the pipeline.

**Not protected against (named for honesty):** output-side set-membership inference (a ranking that returns pediatric specialists leaks "the consumer searched for a pediatric specialist"); behavioral correlation across queries (a sequence of `(envelope, time, candidate set)` is correlatable even without text); timing / count signals (a tenant with one specialist in a niche leaks via candidate count). Ranking-side privacy mechanisms (score-band shuffling, calibrated noise, aggregation thresholds) are real attacks and warrant their own design pass — see §6 open constructions.

## 2. The layered pipeline

The pipeline has two trust zones with a hard boundary at the device edge. Everything in the consumer-side zone is plain-text-capable; everything on the server side sees only the structured envelope and taxonomy tokens plus their quantized vector representation.

```text
[Consumer device — plain NL, literal, client-local]
  raw NL
   ├─→ PII filter (drop/blind detected PII; excluded from search)
   ├─→ safety filter (content policy: abuse, controlled topics, platform policy)
   ├─→ embed(PII-filtered_text, model_v_pinned)
   ├─→ quantize vector (int8 for transport)
   └─→ ship: { PII-filtered_text, int8_vector, model_version }
 (tenant_id is NOT here; the verified session provides it)

[Server — no-consumer-text, PII-filtered-embedding, tenant-scoped zone]
  session → tenant_id (verified, server-set, never request-set)

  STAGE 1 — Semantic search
   ├─→ vector similarity search over provider embeddings
   │      (providers whose bio/service descriptions match the PII-filtered query)
   │      pre-filter: provider.tenant_visibility ⊇ tenant_id
   │

  STAGE 2 — Schedule/Availability
   ├─→ filter candidates by available time slots
   │      (does the provider have a slot that fits the requested time window?)
   │      pre-filter: slot.tenant_visibility ⊇ tenant_id
   │

  STAGE 3 — Graph / Relation
   ├─→ enrich with structured relationship data
   │      (prior bookings, session history, explicit preferences — from graph DB)
   │      graph is tenant-stamped; reads filtered by tenant_id
   │

  STAGE 4 — Ranking by EST (explicit signals)
   ├─→ rank by explicit signals
   │      (prior relationship, saved providers, explicit preferences, org membership)
   │      EST = Explicit Signal Trees / signals the consumer has opted into
   │

  STAGE 5 — Ranking by Core (rubric)
   ├─→ final rank by core rubric criteria
   │      (relevance, availability fit, trust signals, compliance, safety, diversity)
   │      rubric_version: which rubric config was applied
   │

  STAGE 6 — Audit log
   └─→ audit(tenant_id, envelope_hash, candidate_ids, rubric_version, EST_score_components)

  STAGE 7 — Encrypted result
   └─→ G → N (API Gateway) → client  (result encrypted under consumer session key, passes through N's routing boundary)
```

The pipeline is strictly sequential: input → parse/sanitize → semantic → schedule → graph → ranking by EST → ranking by core. Each stage narrows the candidate set; later stages operate on the output of earlier stages.

Note: the server receives the PII-filtered text (e.g. `"Math tutor"`) and the vector derived from it. The raw NL (e.g. `"Math tutor for Ana"`) never leaves the device. The PII-filtered text is not the same as the raw text — it is the raw text with detected PII removed.

**What goes into which store:**

- **Vector DB** receives the PII-filtered text and its embedding. If the PII filter misses something (e.g. a name not in the names list, or an email used as a keyword that the filter passes), that term enters the vector DB as part of the search text. This is acceptable: the filter reduces PII in the index; it is not a cryptographic guarantee.
- **Graph DB** is separate from the search pipeline. The graph holds structured relationship data derived from platform interactions — past bookings, session history, explicit preferences. The search query (raw or filtered) is never stored in the graph DB. Detected PII is excluded from both stores.
- **Neither store receives the raw NL.**

### 2.1 Client-side stages

The composer accepts free-form natural language in the consumer's own language — any keyword, any language. A PII filter runs on the raw input, detecting and dropping or blinding names, contact info, and other identifying content before anything is embedded or transmitted. The PII filter is **deterministic and lightweight**: regex patterns for emails, phone numbers, URLs, and addresses (language-agnostic); a multilingual common-first-names list for simple name detection across languages; capitalization and co-occurrence heuristics (e.g. `"my daughter X"`, `"Dr. X"`, `"益 daughter X"`). No ML model, no on-device inference, no significant compute. The names list covers the top-N most common given names across the platform's supported languages. The safety filter screens for content-policy violations (abuse, controlled topics, platform policy) in the consumer's language — controlled-topic detection must work across languages. The PII-filtered text is what enters the embedder.

The consumer sees a "what we excluded" preview — a note showing which terms were dropped or blinded (e.g. `"we excluded: Ana"`). The search proceeds on the non-PII remainder. This is transparent, not blocking — the search completes even if PII was present and excluded.

The raw NL never leaves the device. The float32 vector is quantized to int8 before transport. The server receives only the PII-filtered text and the int8 vector derived from it.

### 2.2 Server-side stages

The pipeline is strictly sequential and **fully tenant-scoped** — no other tenant can access another's data at any stage. Each stage narrows the candidate set; later stages operate on the output of earlier stages. Runtime ownership follows the platform runtimes: N (NestJS API Gateway) routes requests; P (Python AI authority) handles embedding and the first ranking pass; R (Rust RT Control Plane) manages the graph/relation stage; G (Go) owns tenant-scoped data, schedule/availability, the final Core ranking (pure logic, no AI), and the business logic that produces the result.

Ownership of data stores is tenant-scoped:

- **Vector DB** is tenant-partitioned and G-owned (alongside the vector itself)
- **Graph DB** is tenant-partitioned and G-owned (alongside the vector)
- All other per-tenant data (schedule data, rubric overrides, audit records) is G-owned

**Stage 1 — Semantic search (P — Python).** Vector similarity over provider embeddings, pre-filtered by tenant visibility. Returns the top-N candidates whose service descriptions best match the PII-filtered query text.

**Stage 2 — Schedule/Availability (G — Go, tenant-scoped).** Filters candidates by whether they have an available slot matching the requested time window. Carries the same tenant predicate through to availability slots.

**Stage 3 — Graph / Relation (R — Rust).** Enriches the candidates that survived Stages 1 and 2 with structured relationship data from the graph DB. The graph query is over the available-slot providers — not a new search over all providers. For each surviving candidate, the graph is queried for the consumer's relationship data with that specific provider: prior bookings, session history, explicit opt-in preferences. The graph DB is scoped to the tenant via AGE named graph; all reads are scoped to the authenticated tenant's named graph. The search query (raw or filtered) is never stored in or used as input to the graph DB.

**Stage 4 — Ranking by EST (P — Python).** First-pass ranking by explicit signals the consumer has opted into: prior relationship with a provider, saved/favorited providers, explicit preference settings, org membership. EST scores are computed from the consumer's own structured data, not from behavioral inference.

**Stage 5 — Ranking by Core (G — Go, tenant-scoped, pure logic).** Final ranking by core rubric criteria: relevance (semantic + lexical match), availability fit (time-window coverage, slot proximity), trust signals (rating, completion rate, credentials), compliance (licensed in jurisdiction, KYC status), safety (no negative edges), diversity (deliberate result diversification), and tenant policy (org-level allow/deny lists, white-label weighting). This is pure logic — no AI, no ML, no inference model. Rubric weights are versioned, tenant-overridable, and logged. Owned by G.

**Stage 6 — Audit log (G — Go, tenant-scoped).** Records tenant schema, envelope hash, candidate IDs at each stage boundary, rubric version, EST score components, and final ranked IDs.

**Stage 7 — Encrypted result (G — Go → N — NestJS → client).** G produces the final ranked list, which passes through N (API Gateway) as the routing boundary en route to the client. The result is encrypted under the consumer's session key before passing through N. Metadata (candidate count, rank positions) is tenant-scoped before encryption. Owned by G.

### 2.3 The tenant scoping checklist

Tenant scoping is not one rule; it is a rule that must hold at every stage:

- API entry: tenant schema from verified session, never request-controlled.
- Vector index: per-tenant schema or tenant-partitioned with pre-filter, never shared with post-filter.
- Schedule filter: slot data in tenant schema; availability indexed on `(provider_id, time_range)`.
- Relation enrichment: every edge in tenant's AGE named graph; every read scoped to tenant's named graph.
- Rubric: overrides keyed on `tenant_id`, never default-applied across tenants.
- Audit log: every record carries `tenant_id`, reads are tenant-scoped.
- Cache: keyed on `(tenant_id, envelope_hash, rubric_version)`, never on `query_hash` alone.
- Metrics and traces: bucketed by `tenant_id`; sampling preserves tenant distribution.

The asymmetry of failure costs applies here too: a missing tenant predicate is a data-breach class incident, while a redundant predicate costs only a query-plan choice. The design leans toward redundant.

### 2.4 Concrete example walkthroughs

Three real-shaped search inputs, showing how the pipeline handles them:

**Search A — No PII, all terms used:**

```text
Raw NL:       "Need a Math Tutor for Friday exams that can speak Latin and available from 6PM EST"
PII filter:   pass — no PII detected
PII-filtered: "Need a Math Tutor for Friday exams that can speak Latin and available from 6PM EST"
Embedder:     embed("Need a Math Tutor for Friday exams that can speak Latin and available from 6PM EST")
Ship to server: { PII-filtered_text, int8_vector, model_version }
→ semantic_search: providers matching "Need a Math Tutor for Friday exams that can speak Latin and available from 6PM EST"
→ schedule_filter: Friday 6PM EST availability
→ relation_enrich, rubric_rank, audit_log
```

**Search B — PII dropped, search proceeds on remainder:**

```text
Raw NL:       "Math tutor for Ana"
PII filter:   detects "Ana" as a name → drops/blinds "Ana"
PII-filtered: "Math tutor"
Consumer sees: "we excluded: Ana — search used: Math tutor"
Embedder:     embed("Math tutor")
Ship to server: { PII-filtered_text: "Math tutor", int8_vector, model_version }
→ semantic_search: "Math tutor" only; "Ana" is not searched
```

**Search C — PII blinded, search proceeds on remainder:**

```text
Raw NL:       "English tutor for my daughter Sophia available Saturday"
PII filter:   detects "Sophia" as a name → blinds to "CHILD_NAME"
              detects "my daughter" as relationship indicator → drops or blinds
PII-filtered: "English tutor for CHILD_NAME available Saturday"
Consumer sees: "we excluded: Sophia, my daughter — search used: English tutor for CHILD_NAME available Saturday"
Embedder:     embed("English tutor for CHILD_NAME available Saturday")
Ship to server: { PII-filtered_text, int8_vector, model_version }
→ semantic_search: "English tutor for CHILD_NAME available Saturday"; "Sophia" never entered the search
```

All three searches complete. PII never enters the semantic search. The consumer is informed what was excluded. The server holds the PII-filtered text, never the raw NL.

## 3. Relation-graph enrichment

The relation graph holds past bookings, sessions, interactions, and personal preferences. This is the most dangerous stage for tenant bleed because it joins consumer data with provider data, and it operates on data that is sensitive even when no PII appears in the search input.

- **Bidirectional edges.** In verticals where C occupies both roles, the graph has two edge directions: C→provider (when C books a service as a consumer) and provider→C (when C fills a booking as a provider). In verticals where C is provider-only or consumer-only, only the applicable edge direction exists. All edges carry a tenant stamp; when C searches in the reverse direction, relation features are computed from the applicable reverse edges. Edge directionality is vertical-configured, not universal.
- **Consumer-side reads** use the consumer's own tenant, trivially enforced by the session.
- **Provider-side joins** must filter on `provider.tenant_visibility ⊇ tenant_id` — without this, a past-booking record that references a provider in a different tenant leaks both the consumer's history and the other tenant's existence.
- **Edge records** carry their own tenant stamp at write time, with read-time filtering. Backfilling tenant_id on legacy edges is a one-time migration; missing it is a data-integrity incident.
- **Personal preferences** are stored only when the consumer has opted in explicitly. Behaviorally inferred preferences are not stored silently. Preferences are editable, exportable, and deletable, owned by the consumer per the same first-class-entity treatment as booking records.
- **Per-candidate features** ("you booked this provider 3 times in the last year, rating 4.8") are computed server-side and ship only as part of the final encrypted result list. The consumer never sees a raw graph dump, only the per-candidate signal that contributed to ranking.

## 4. Rubric and ranking explainability

The rubric is policy, not code. Versioned, tenant-overridable, log-audit. Per-axis scoring produces a per-axis breakdown that the UI can render ("why this provider") and that disputes can audit.

Concrete rubric axes:

- Relevance (semantic + lexical match score)
- Availability fit (time-window coverage, slot proximity)
- Affinity (prior relationship, language match, org membership)
- Trust signals (rating, completion rate, recency of practice, verified credentials)
- Compliance (licensed in jurisdiction, KYC status, sanctions screen clean)
- Safety (no negative graph edges, no active complaints)
- Diversity (deliberate result diversification)
- Tenant policy (org-level allow/deny lists, white-label weighting)

Rubric weights live in a versioned config / feature store. The version used at ranking time is recorded in the audit log. Product and legal can override per tenant without code changes. Cold-start paths (new providers with no embeddings, no history, no reviews) are explicit; the rubric must not silently fall back to a degraded ranking without flagging it.

## 5. Boundaries

- Envelopes and mechanisms live in [crypto-layers.md](./crypto-layers.md); this doc adds no crypto construction.
- Tenancy claims and tuple scope live in [tenancy-data.md](./tenancy-data.md); this doc consumes the tenancy key but does not redefine it.
- Trust boundaries and threat model live in [security.md](./security.md); this doc adds the discovery-pipeline-specific threat model in §1.3.
- Authentication, sessions, and `sub`/tenant claim propagation live in [auth.md](./auth.md); discovery reads `tenant_id` from the verified session established by auth, never independently.
- Mirror topology, on-device distribution model, and operational shape live in [operations.md](./operations.md); on-device tokenizer + safety filter + embedder run inside that mirror.
- SDK and stack choices live in [tech-stacks.md](./tech-stacks.md); this doc fixes no library or version.

## 6. Open constructions

- **Deferred to discovery ADR (suggested ADR-004):** PII filter construction — regex patterns for emails, phones, addresses, URLs (language-agnostic); multilingual common-first-names list: coverage scope (how many languages, how many names per language), update cadence, size budget; capitalization and co-occurrence heuristics for non-Latin scripts; drop vs blind policy; false-positive handling for common words that are also names across languages.
- **Deferred to discovery ADR:** Safety filter construction — controlled-topic list (legal, medical, financial advice), abuse/harassment patterns, platform-policy enforcement. Content-policy review cadence.
- **Deferred to discovery ADR:** Embedding model selection, version-pinning contract, on-device distribution (ONNX / CoreML / NNAPI), quantization scheme (int8 vs alternatives), per-device compute budget and graceful degraded mode.
- **Deferred to discovery ADR:** Vector index construction — per-tenant index vs tenant-partitioned shared index, ANN library and parameters, re-indexing cadence on model upgrades, visibility-change propagation latency.
- **Resolved:** Relation-graph storage — Apache AGE (Postgres extension, Apache-2.0). Per-tenant named graphs (`graph_tenant_{id}`); openCypher queries; shares Percona instance with TDE/RLS/pgvector. Neo4j rejected (separate service, GPLv3, extra ops). Deferred: edge schema, feature-store key shape, opt-in preferences model.
- **Deferred to discovery ADR:** Rubric construction — versioned config shape, feature-store integration, per-tenant override mechanism, cold-start fallback path, explainability payload format.
- **Deferred to discovery ADR:** Ranking-side privacy mechanisms — score-band shuffling, calibrated noise, aggregation thresholds, set-membership inference mitigations. Quantified trade-offs against ranking utility.
- **Resolved:** Audit log shape — see `audit-trails.md`. Records include: envelope hash, stage name, candidates in/out counts, rubric version. Never includes: raw NL query, PII, key bytes, wrapped DEKs. Retention per tenant config and regulation (PCI-DSS 1yr, GDPR 3yr, platform default 7yr).
- **Deferred to discovery ADR:** On-device compute distribution and graceful degradation — low-end mobile budget, browser support matrix, fallback paths for unsupported environments.
- **Deferred to discovery ADR:** Voice input plug-in shape — on-device STT distribution, STT-to-tokenizer hand-off, safety filter applicability to transcribed text, transparent feedback surface.
