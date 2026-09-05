# Ticket: Consumer-discovery pipeline design

- **Type:** docs
- **Tags:** architecture, security, docs
- **Status:** done
- **Responsible agent:** architect
- **Created:** 2026-09-05
- **Linked sessions:** `docs/sessions/2026-09-05.md`

## Goal

A design doc exists at `docs/architecture/consumer-discovery.md` that pins the five-rule contract for consumer-side search (plain NL input, no PII in input, literal and client-local, vectors contain no PII, tenant-scoped results), states invariants that survive across all phases of the discovery pipeline, names the layered pipeline shape, and defers every construction choice to a future ADR — matching the link-not-restate contract this repo's other arch docs use.

## Background / context

`read.txt` line 19 records the discovery journey in one sentence: "Consumer inputs search terms in their natural language. AI then parses the input and infers into a structured intent with validations for abuse or inappropriate topics/terms then uses semantic search for similarities, filters the available candidates and graph search for relation and historical data then provides a ranked result based on criteria and rubrics."

The user surfaced five constraints over this session that the doc must codify (each with reasoning, not just assertion):

1. **Plain NL input.** "Need Math tutor for Friday exams" is the example shape. The composer must accept natural phrasing without forcing a controlled grammar up front.
2. **No PII in the input.** PII is rejected or discarded client-side before any derived artifact is built. Asymmetric failure-cost (false negatives leak PII permanently, false positives only cost a rephrased query) drives a drop-don't-reject default for ambiguous tokens.
3. **Literal and client-local.** The raw text never reaches the server. The server holds only a structured envelope plus taxonomy tokens. No masked-text path — masking would still leave the server holding a derivable input.
4. **Vectors contain no PII.** Embeddings are computed only over PII-free taxonomy tokens, never over raw or masked text. Even post-quantization vectors are treated as semi-sensitive (logged hashed, never shared across tenants, deleted with the tenant).
5. **Tenant-scoped results.** Every read path — index, schedule, relation-graph, rubric overrides, audit, cache, metric — is partitioned by tenant. Tenant isolation is enforced at every stage, not only at the API gateway.

The "Ana might be a keyword" concern surfaces the **ambiguous-token** problem: short tokens like `Ana`, `Sam`, `May`, `Pat`, `Jordan`, `Paris` are simultaneously common first names and common English words. The doc records the layered decision logic — hard patterns → sensitive vocabulary → high-confidence NER with co-occurrence → ambiguous-token handling (drop as unused, never silently pass) → unknown tokens — and the "drop with visible feedback, never silent" UX rule that makes the contract survive consumer behavior.

This ticket owns the design doc only. No code, no schemas-as-final, no key material, no library/version selection. Those are deferred to ADR-NNN per the established pattern (`auth.md` defers to ADR-003, `crypto-layers.md` defers to ADR-001).

Related context: `read.txt` vision, `docs/architecture/overview.md` system context, `docs/architecture/tenancy-data.md` tenancy key and PII classification, `docs/architecture/crypto-layers.md` L1–L4 envelopes, `docs/architecture/security.md` trust boundaries and top-5 threats, `docs/architecture/auth.md` precedent for invariants+phases+boundaries+deferred-to-ADR shape, `docs/architecture/operations.md` mirror topology for on-device compute distribution.

## Scope

- In scope:
  - The five-rule contract as day-one invariants.
  - Ambiguous-token handling as a first-class design concern.
  - The layered pipeline shape (client: composer → PII detector → tokenizer → embedder → quantizer; server: search → schedule → relation → rubric → audit), with trust-zone boundary at the device edge.
  - Tenant scoping at every stage (prevention, not just gateway gating).
  - Threat model: what each rule does and does not protect against (e.g. ranking-side leakage, behavioral correlation, output-side set-membership inference).
  - Open constructions deferred to a future ADR (matching `auth.md` §6 precedent).
  - Link-not-restate to existing docs for tenancy, envelopes, auth, operations.
- Out of scope / non-goals:
  - Specific library/version choices (deferred to ADR).
  - Schemas-as-final, key material, wire formats (deferred to ADR).
  - Implementation tickets for the pipeline (follow-up after ADR acceptance per gating rule).
  - Voice/STT input surface (future plug-in; tokenizer must accept strings so input source is swappable, but voice-specific PII risks are not designed here).
  - Ranking-side privacy mechanisms beyond threat-model mention (score-band shuffling, calibrated noise, aggregation thresholds — follow-up ticket).

## Plan

1. Author `docs/architecture/consumer-discovery.md` following the `auth.md` shape: Audience → purpose → system context → invariants → phases → boundaries → deferred-to-ADR.
2. Record the five rules with reasoning per rule (the asymmetry argument for PII, the inversion argument for vectors, the per-stage argument for tenant scoping, the structural-input-grammar argument for plain NL).
3. Document the ambiguous-token handling as a layered detector spec (hard patterns → sensitive vocab → high-confidence NER with co-occurrence → ambiguous-as-unused → unknown).
4. Append a session section to `docs/sessions/2026-09-05.md` recording this work.
5. Update `docs/tickets/README.md` index to include TKT-011.
6. Self-review against the auth.md doc — invariants must survive phases, constructions deferred, no library/version leaked.

## Decision log (reasoning required)

| Date       | Decision                                                                                                       | Reasoning                                                                                                                                                                                                                                                                  | Alternatives rejected (and why)                                                                                                                                                                                                                                  |
| ---------- | -------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-05 | Five-rule contract as day-one invariants                                                                       | Each rule removes a documented threat class. Plain NL keeps the composer usable. No-PII keeps the boundary structural. Literal-and-client-local eliminates TEE/masking debates. Vectors-no-PII makes inversion unprofitable. Tenant-scoped prevents blast radius.          | Three-rule contract (drop vectors-no-PII) — inversion attacks are real and vector-only models have published attacks; rule is non-negotiable. Two-rule contract (drop tenant scoping) — multi-tenant B2B2C without per-stage isolation is a data-breach factory. |
| 2026-09-05 | Embedder input must be PII-free by construction, not PII-masked-then-embedded                                  | A masker that misses something still produces a vector whose input text can be inverted. Moving the property to "input is already PII-free" collapses the security boundary to the taxonomy-tokenizer, not the NER.                                                        | "Mask then embed" — false sense of safety; inversion works on short, high-signal masked strings. TEE-embedded server-side text — adds hardware trust anchor, contradicts literal-and-client-local.                                                               |
| 2026-09-05 | Ambiguous tokens: drop as unused with visible consumer feedback, never silent                                  | Silent drop hides the rule from consumers and erodes trust. Reject-the-whole-query is hostile to natural phrasing. Drop-with-feedback preserves the search, makes the rule transparent, and gives the consumer a chance to rephrase (`my child` vs `Ana`).                 | Silent drop (trust erosion), reject-the-query (hostile UX), permissive pass-through (PII leak).                                                                                                                                                                  |
| 2026-09-05 | Layered PII detector: hard patterns → sensitive vocab → NER with co-occurrence → ambiguous-as-unused → unknown | Each layer has auditable failure modes. Hard patterns are deterministic. Sensitive vocab is a controlled list. NER-with-co-occurrence ("my daughter X", "Dr. X") catches proper nouns with PII signals. Ambiguous-as-unused is the false-positive guard.                   | Pure-dictionary PII detection (over-matches common English words). Pure-NER (misses regex patterns, false-negatives on unseen names). Single-layer approach (no defense in depth).                                                                               |
| 2026-09-05 | Tenant scoping at every pipeline stage, not only at the gateway                                                | Gateway-only isolation fails on: missing `WHERE tenant_id` joins, vector-space bleed across tenant partitions, relation-graph edges without tenant stamps, cache-key collisions on `(query_hash, tenant_id)` vs `query_hash`, rubric-override mis-keying, audit-log bleed. | Gateway-only (cataloged failure modes in §4 of doc). Per-stage with RLS only (RLS is a backstop, not a substitute for explicit per-query filters).                                                                                                               |
| 2026-09-05 | Quantize vectors for transport (int8) and document vectors as semi-sensitive                                   | Reduces inversion fidelity at the wire. Establishes that vectors are not "just numbers" — they are artifacts that must be tenant-scoped, hashed for any debug logs, and deleted with the tenant.                                                                           | Float32 end-to-end (higher fidelity inversion surface). Hashing instead of quantizing (loses ANN utility; hash is for logging, not transport).                                                                                                                   |
| 2026-09-05 | Match `auth.md` shape: invariants survive phases, constructions deferred to ADR                                | Established repo pattern. Keeps the doc at the architecture/policy level and prevents premature commitment to libraries, wire formats, or schemas before ADR review.                                                                                                       | Spec-everything-up-front (locks in choices that may not survive ADR review). Docs-as-final-construction (violates the `auth.md` precedent this doc follows).                                                                                                     |
| 2026-09-05 | Single ADR for the construction set, not one ADR per rule                                                      | The five rules are interdependent: vector-no-PII depends on taxonomy-token input; tenant-scoped depends on per-tenant index scheme; etc. Splitting forces cross-ADR consistency burden.                                                                                    | One ADR per rule (cross-ADR coordination cost, fragmented review).                                                                                                                                                                                               |
| 2026-09-05 | Follow-up ticket for ranking-side privacy mechanisms deferred, mentioned in threat model only                  | Score-band shuffling, calibrated noise, and aggregation thresholds are independent of the five-rule contract and warrant their own design pass with quantitative justification.                                                                                            | Bake ranking-side privacy into this doc (scope dilution, lacks the rigor the mechanism needs).                                                                                                                                                                   |
| 2026-09-05 | Voice/STT input surface flagged as future plug-in, not designed here                                           | Tokenizer accepts strings, so the input source is swappable. Voice has its own PII-accretion problem ("my daughter Emma's teacher said…") that requires its own design pass with on-device STT as a precondition.                                                          | Design voice now (premature; STT distribution model not chosen). Ban voice (over-restrictive; consumer expectation).                                                                                                                                             |
| 2026-09-05 | Doc lists open constructions matching `auth.md` §6 shape (Deferred to ADR-NNN)                                 | Lets reviewers see the full deferred surface at a glance and signals which tickets will follow ADR acceptance.                                                                                                                                                             | Implicit deferrals (reviewers cannot see what's missing). Separate deferral doc (drift risk).                                                                                                                                                                    |

## Acceptance criteria

- [ ] `docs/architecture/consumer-discovery.md` exists and is prettier-clean.
- [ ] Doc opens with Audience + purpose, matching `auth.md` precedent.
- [ ] Five-rule contract stated as invariants (MUSTs that survive all phases).
- [ ] Each rule has its reasoning recorded inline, not only in this ticket.
- [ ] Ambiguous-token handling is documented as a layered detector spec.
- [ ] Layered pipeline diagram or walkthrough present (client: composer → PII detector → tokenizer → embedder → quantizer; server: search → schedule → relation → rubric → audit).
- [ ] Tenant scoping spelled out at every stage, not only at the gateway.
- [ ] Threat model section names what each rule does and does NOT protect against.
- [ ] Open constructions listed matching `auth.md` §6 shape (`Deferred to ADR-NNN`).
- [ ] Links (not restatements) to `tenancy-data.md`, `crypto-layers.md`, `security.md`, `auth.md`, `operations.md`, `read.txt`.
- [ ] No library/version/wire-format/key-material choices leaked into the doc.
- [ ] Tickets index updated to include TKT-011 with `in-progress` status.
- [ ] Session section appended to `docs/sessions/2026-09-05.md` with timestamp + decisions + verification.

## Verification

- `npx prettier --check docs/architecture/consumer-discovery.md` → clean.
- Read-back of the doc confirms all five rules stated as invariants.
- Read-back confirms the deferred-to-ADR list exists and has no leaks of construction choices.
- Read-back confirms links to existing arch docs and to `read.txt`.
- Grep across the doc for forbidden choices: no specific AEAD names, no specific embedding-model names (e.g. `bge-small`, `e5-small`, `nomic-embed-text`), no specific NER model names, no specific vector-DB names (e.g. `pgvector`, `Qdrant`, `Milvus`, `Weaviate`), no wire-format commitments.
- Tickets index entry present for TKT-011 with type/tags/status.
- Session section timestamped, lists tickets touched + decisions + verification evidence + follow-ups.
- No Nx Cloud involvement (docs-only, no commands beyond read/write/prettier/grep).
- No code written (this is design only).

## Risks / open questions

- **ADR-NNN number not yet assigned.** Per `docs/adr/README.md` the upcoming ADR is `ADR-001-e2ee-key-hierarchy.md`. Consumer-discovery construction choices may take `ADR-004` after ADR-001/002/003 land, or the doc could be retitled to consume an existing ADR's slot. Defer to user direction at ticket close.
- **Ambiguous-token policy is a product/UX decision, not just a security one.** Drop-with-feedback requires UX investment (live preview, error wording, help text). The doc states the rule; the implementation ticket must own the UX. Flag for follow-up.
- **Tenant-scoped provider visibility ("white-label provider visibility record" mentioned in this session's chat) is not yet in `tenancy-data.md`.** If accepted, the consumer-discovery doc must cross-reference it. Possible follow-up ticket for `tenancy-data.md` amendment, separate from this one.
- **On-device compute budgets (tokenizer + NER + embedder) are device-class dependent.** Low-end mobile devices may need a "reduced functionality" mode. Not designed here; flagged in the doc's threat-model-as-doesn't-cover section.
- **Ranking-side privacy (score-band shuffling, calibrated noise, aggregation thresholds) deferred.** This is a real attack surface — set-membership inference on ranked outputs — and deserves its own design ticket after this one.
- **Multilingual taxonomy burden.** Plain NL implies consumer-typed-in-their-language. The doc requires the taxonomy to be multilingual; the design of that taxonomy is a separate ticket.
- **PII detector false-positive/false-negative trade-off is asymmetric but real.** False positives cost search quality; false negatives cost the privacy contract. The doc states "lean toward false positive"; this needs UX validation before shipping.
- **read.txt actor model delta — RESOLVED 2026-09-05.** `read.txt` was updated mid-session from a linear B2→C provider/consumer model to a two-sided marketplace model where C is both service provider and service consumer simultaneously, and B2 is the tenant. Incorporated in §0 actors block (new marketplace definitions), §0 ground-rules paragraph (two-direction discovery journey), and §3 relation-graph (bidirectional edges). Doc now correctly reflects the confirmed actor model.
