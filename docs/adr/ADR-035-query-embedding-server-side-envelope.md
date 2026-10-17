<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-035 — Query embedding is server-side over the structured envelope (Option G)

- **Status:** draft
- **Created:** 2026-10-17
- **Tags:** architecture, backend, security — max 3, most-specific first
- **Supersedes (by reference; bodies left byte-frozen, this ADR is the authority):** `ADR-018-discovery-search-pipeline.md` **D2** (`:28`) — server receives only the structured envelope + model version, not PII-filtered text; `ADR-019-server-semantic-retrieval.md` **D3** (`:43`) — `P` embeds the envelope, not the query text
- **References:**
  - `../adr/ADR-018-discovery-search-pipeline.md` — D2 (superseded by D2 here); its premise "the envelope is derived from [PII-filtered text], not a replacement for it" (`:28`) is superseded
  - `../adr/ADR-019-server-semantic-retrieval.md` — D3 (superseded by D3 here); D1 model selection stays in force (with the two factual corrections recorded below)
  - `../adr/ADR-021-encrypted-query-transport.md` — `Resolves:` premise (`:8`, `:12`) void under D7; stays `draft`
  - `../adr/ADR-018a-search-enrichment-placement.md` — topology precedent (`N→P→G→N`; R out of the request path)
  - `../architecture/consumer-discovery.md` — Rule 3 (`:56`) is the binding invariant this ADR satisfies; stage-table ship-shapes need syncing
  - `../architecture/search-pipeline.md` — Rule 2 (`:57`) and stage lines need syncing
  - `../tickets/TKT-106p-search-pipeline-production-wiring.md` — the blocking decision this ADR discharges (`:83`, `:97`, `:193`)
  - `../tickets/TKT-106b-server-semantic-retrieval.md` — the zero-text contract (`:14`, `:55`, `:165`)
  - `../tickets/TKT-106l-vllm-embedding-service.md` — model serving and the unmeasured CPU-inference gap (`:100`, `:176`)
  - `../tickets/TKT-011-consumer-discovery-pipeline.md` — the anti-masking ruling (2026-09-05 decision row)
  - `proto/csprng/search/v1/search.proto` — the transport contract to align (retire `int8_vector`)
- **Related tickets:** TKT-106p (discharges its blocking ruling), TKT-106b, TKT-106a, TKT-106l, TKT-106j
- **Author:** architect · **Reviewers:** backend-lead, security, product, frontend-lead, performance — the tags name `architecture`/`backend`/`security`; `product`, `frontend-lead`, and `performance` are named in Audience because they own parts — the author may not be the sole reviewer

## Purpose

Four authoritative sources disagree about what crosses the device edge on a search and where the query embedding is computed; the disagreement is **BLOCKING** for TKT-106p (`docs/tickets/TKT-106p-search-pipeline-production-wiring.md:83`, `:97`, `:193`) because today the client's 384-dim vector is fed to a 768-dim ANN column, so every ANN query errors and the search returns empty. The user ratified **Option G** on 2026-10-17: the query embedding is computed server-side over the structured envelope + taxonomy tokens only — no text and no client vector cross the edge. This ADR records that decision, supersedes the two ADR decisions it contradicts (ADR-018 D2, ADR-019 D3), and fixes the client contract, the recall gate, the consumer promise, and the ADR-021 re-scope so the `P` hop can be implemented without relitigating the placement.

## Audience

- **architect:** owns the device-edge privacy contract, the supersession mechanism, and this ADR; author.
- **security:** owns the device-edge trust-boundary review, the inversion argument, the anti-masking invariant, and the ADR-021 re-scope review.
- **backend-lead:** owns realizing the `P` hop (`N→P→G→N`), the `P→G` gRPC call, the envelope embedding in `P` into the 768-dim D1 space, the proto change retiring `int8_vector`, and the recall-gate wiring on the implementation side.
- **product:** owns the honest consumer promise and its vocabulary, and owns correcting the false consumer claims listed in Consequences.
- **frontend-lead:** owns retiring the client WASM embedder and the deterministic client vector, and dropping `PIIFilteredText` from the typed payload in `apps/web`.
- **performance:** reviews the latency-feasibility finding and the two ADR-019 D1 factual corrections.

## Context

Facts, with evidence; the preference for a direction is in Decision.

**The conflict (four authoritative sources, all read directly):**

1. **ADR-018 D2** — status `accepted` — states the server receives `{PII-filtered_text, int8_vector, model_version}` and **explicitly rejects** the envelope-only path: *"Structured envelope-only path (rejected: the server needs PII-filtered text to perform semantic retrieval and intent parsing — the envelope is derived from it, not a replacement for it)"* (`docs/adr/ADR-018-discovery-search-pipeline.md:28`).
2. **Rule 3** — a design doc, non-binding per `docs/adr/README.md` ("Architecture documents are not ADRs") — states the server holds only the structured envelope + taxonomy tokens and that *"There is no masked-text path on the wire"* (`docs/architecture/consumer-discovery.md:56`).
3. **ADR-019 D3** — header `Status: accepted`, but the body is still template text (`ADR-019-server-semantic-retrieval.md:16` is `(To be filled after research review — draft structure below)`) and its acceptance boxes are all unticked (`:70-74`) — soft authority — states `P` re-embeds the query **text** into 768-dim before ANN (`:43`).
4. **TKT-106b AC3 + the shipped RPC** — the Stage-4 `Retrieve` RPC receives only `{envelope, int8_vector, model_version}` with zero free-form text (`docs/tickets/TKT-106b-server-semantic-retrieval.md:14`, `:55`, `:165`; `apps/core/internal/server/semantic_retrieval_grpc.go:31-34`).

**The fatal, unrecorded dimension mismatch.** The client produces a 384-dim vector (`apps/web/src/lib/auth/search-pipeline/client-pipeline.ts:46`; `WASM_PARSER_EMBEDDING_DIM = 384`, model version `parser-wasm-qwen3-hash-384-v1` at `:59`), while the stored provider column is `vector(768)` (`apps/core/internal/server/provider_embeddings_writer.go:19`, `EmbeddingDimension = 768`; ADR-019 D1 `bge-base-en-v1.5`). Stage 4 today feeds the client's 384-dim vector as the ANN query (`semantic_retrieval_grpc.go:74`, formatted `:106`, compared `pe.embedding <=> ?::vector` `:125`/`:128`), so pgvector raises a dimension error, `Retrieve` returns `UNAVAILABLE`, the gateway 503s, and the web falls back to empty. No prior ticket records it; TKT-106p names it as fatal (`docs/tickets/TKT-106p-search-pipeline-production-wiring.md:30`).

**Three domain lanes ruled (2026-10-17), recorded faithfully:**

- **security** rejected **A** (PII-filtered text to `P`) and **B** (A plus an ADR-021 encrypted-query channel) as breaches of the repo's own invariant (Rule 3 at `consumer-discovery.md:56` plus the anti-masking ruling in `docs/tickets/TKT-011-consumer-discovery-pipeline.md`). Security's target is **D′** (on-device embedding), its accepted interim is **G**, and its floor is **E** (no vector). Evidence: dense text embeddings are invertible — Morris et al., EMNLP 2023, *Text Embeddings Reveal (Almost) As Much As Text*, https://aclanthology.org/2023.emnlp-main.765.pdf, recovering 92% of 32-token inputs exactly — and the vector shipped today is worse than a neural embedding: it is a public, deterministic FNV-1a hash (`apps/parser/src/parser.rs:1177-1209`; the deterministic module's canonical envelope JSON is hashed by the parser, `apps/parser/src/deterministic.rs:48-50`), enumerable without any ML.
- **product** argued for **A** (the honest promise, product held, is ADR-018 D2's softened *"raw NL never leaves the device"*), but **conceded** the on-device embedder is not load-bearing — the on-device PII filter is — and that **D′** buys **no privacy over A**, because in both cases a query-derived vector reaches the server. Product produced the list of FALSE consumer claims to fix (Consequences).
- **performance** found the server-side embedding **latency-feasible**: a single short-query CPU embed is estimated in the tens of milliseconds against the 5-second gate — third-party anchors are tagged `[verify]`, and the repo has **no measured CPU inference** (`docs/tickets/TKT-106l-vllm-embedding-service.md:100`, `:176`). Performance also found two **ADR-019 D1 defects**: the model is ~109M params, not "440M" (`ADR-019-server-semantic-retrieval.md:22`), and the HuggingFace model card uses **CLS** pooling, not "mean pooling" (`:29`). Both are repeated in `TKT-106l:36`, `:79` and must be corrected by their owners.

**The user ruled G on 2026-10-17.**

## Decision

**D1 — Query embedding is server-side over the structured envelope + taxonomy tokens (Option G).** The device ships only `{structured_envelope, model_version}` to the gateway. **No free-form text** — raw, PII-filtered, or masked — and **no client-computed vector** cross the edge. The client-side WASM embedder and the deterministic client vector (`parser-wasm-qwen3-hash-384-v1`) are **retired**: they are not the ANN query and never become one. `P` (Python AI authority) stays, performs the envelope embedding into the 768-dim D1 space (`BAAI/bge-base-en-v1.5`) on the query path, then calls `G` over gRPC; the topology stays `N→P→G→N` (ADR-018a D1). The 384-vs-768 mismatch is resolved **by construction**: the server computes the 768-dim vector natively, so no cross-space comparison is ever attempted. _Reasoning:_ this is the only option that both clears the fatal mismatch and keeps the repo's own invariant — Rule 3 forbids masked or filtered text on the wire (`consumer-discovery.md:56`), and security demonstrated that a text-derived vector is recoverable regardless of whether the text or the vector crosses (Morris et al.), so the envelope-only input is both the privacy-preserving and the functionally sufficient input. Envelope-only embedding is a weaker match signal than text embedding; D5 gates that risk explicitly rather than assuming it away.

**D2 — ADR-018 D2 is superseded.** The server no longer receives PII-filtered text; the envelope-only shape is now adopted. ADR-018 D2's stated premise is **stale on the tree**: intent parsing is already client-side (`client-pipeline.ts:148-149` — `extractTaxonomyTokens` + `lexicalFallbackIntent`), and retrieval runs over the envelope embedding, so the sentence *"the server needs PII-filtered text to perform semantic retrieval and intent parsing"* describes a design that was not built. ADR-018's body stays byte-frozen; this ADR is the authority and a single trail pointer is appended to ADR-018 in a separate commit. _Reasoning:_ supersession must be explicit and discoverable; a reader of ADR-018 D2 alone would otherwise implement the contradicted shape.

**D3 — ADR-019 D3 is superseded.** `P` embeds the **envelope**, not the query text. ADR-019 D3's `P` hop and its "server computes its own query embedding for ANN" conclusion are **retained**; only its *input* changes (envelope+tokens instead of text). Its soft authority is noted so no one cites it as settled: the body is template text (`:16`), the ACs are unchecked (`:70-74`), and the `accepted` header is misleading — D1 and D2 stay in force (D1 with the two corrections below), D3 is replaced here. _Reasoning:_ the D3 mechanism (server-side re-embed resolves the dimension mismatch) is exactly right; the D3 input channel (text at `P`) is exactly what D1 of this ADR forbids, so the decision is amended rather than discarded. The two ADR-019 D1 factual defects are recorded for correction, not relitigated: params ~109M not 440M (`:22`), CLS pooling not mean pooling (`:29`).

**D4 — The client contract is `{envelope, model_version}` only.** The typed client payload drops `PIIFilteredText` (`client-pipeline.ts:30`, `:159`) and the `int8Vector` field (`:46`); the exclusions `console.log` (`:146`) is removed or gated (it can echo filtered user terms to the console). The client WASM embedder and the deterministic hash vector (`:59` `parser-wasm-qwen3-hash-384-v1`) are retired. This aligns the wire with `proto/csprng/search/v1/search.proto` and TKT-106b's zero-text contract (`:14`, `:55`): the proto's `RetrieveRequest.int8_vector` (`search.proto:91-93`) is **retired** (or repurposed to carry nothing from the client) as part of the TKT-106p implementation, and `StructuredEnvelope` + `model_version` become the entire client input. _Reasoning:_ a contract with a field no client may populate is a trap; the field is removed so a future caller cannot re-introduce the vector by inertia. The on-device PII/safety filter (`filterPIIAndSafety`) **stays** — it is load-bearing (product, security) and runs before the envelope is composed.

**D5 — A recall gate ships with G.** Envelope-only recall MUST be measured against the repository benchmark corpus (`benchmark/test_queries.json`, v0.1, synthetic + anonymized, no PII) before G is declared production-complete: for each envelope+tokens query, measure whether the envelope embedding returns the labeled true category's providers within the ANN top-N. If envelope-only recall is **inadequate** (the bar is set by backend-lead + performance when the benchmark is wired, tagged `[verify]` until then), the response is an **escalation, never a silent degrade**: back to **D′** (on-device embedding) or to **A** (filtered text at the server) — and **A only by an explicit further user override**, because A re-breaches Rule 3. _Reasoning:_ the honest cost of G is recall; a decision that ships a weaker signal without measuring it converts a known weakness into an unknown one. Naming the escalation path in advance means the fallback is a recorded decision, not an implementer's improvisation.

**D6 — The honest consumer promise, and its vocabulary.** The promise becomes: **"your words never leave your device — we send only a category and an audience."** This is literally true under G (nothing text-shaped reaches the server); it was not true under **A** or **D′** (a recoverable vector reached the server in both). The vocabulary (from product) is binding on all surfaces:
  - **raw NL** — client-local only; never transmitted.
  - **on-device pre-processing** — the PII/safety filter, taxonomy-token extraction, and intent classification, all before transmission.
  - **PII-filtered query** — the client-side intermediate text that is **never** transmitted (it exists only on-device, as embedder input if D′ is ever revisited).
  - **recoverable encoding** — a text-derived representation (dense embedding, or the hash vector) from which the input is reconstructible; the property security demonstrated.
  - **filtered-query vector** — a vector derived from the PII-filtered query; under G **no such vector is shipped**.
  _Reasoning:_ the consumer-facing claim must match the mechanism; product identified the current claims as false (Consequences), and D6 supplies the terms that make true claims writable.

**D7 — Memory-hygiene note: ADR-021's premise is moot and it is re-scoped, not adopted.** With no text at the server, ADR-021's central construction — "the server decrypts the query immediately, computes the embedding, then zeroes plaintext from memory" (`ADR-021-encrypted-query-transport.md:67-71`, D5) — has nothing to protect: there is no plaintext query at the server to decrypt or zero. ADR-021's `Resolves:` premise (`:8`, `:12`) — that ADR-019 D3 needs query text at the server — is **void** under D3 of this ADR. ADR-021 stays `draft` and its scope becomes **generic channel hardening** (it remains applicable if a future ADR ever ships text-shaped input and needs an encrypted channel), and its `Resolves:` line must be re-scoped by its owner. _Reasoning:_ leaving ADR-021 pointed at a gap that no longer exists invites implementers to build an encryption path for a payload that carries no secret; the re-scope is a one-line owner act, recorded here.

## Alternatives rejected

- **A — send PII-filtered text to `P` (ADR-018 D2's shape, product's first choice) — REJECTED: it breaches the repo's own invariant.** Rule 3 forbids filtered or masked text on the wire (`consumer-discovery.md:56`), and the TKT-011 anti-masking ruling (`docs/tickets/TKT-011-consumer-discovery-pipeline.md`, 2026-09-05) established that "input is already PII-free by construction" is the property, not "masked then sent". Security demonstrated the breach is functional, not theoretical: the embedding is invertible (Morris et al., 92% recovery on 32-token inputs).
- **B — A plus an ADR-021 encrypted-query channel — REJECTED: encryption does not stop `P` reading plaintext.** ADR-021's own design has the server decrypt and read the query to embed it (`ADR-021:67-71`); the channel protects the bytes in transit but `P` still holds the plaintext, so the Rule 3 breach stands. Encryption changes who can eavesdrop, not who can read.
- **D′ — client-side embedding into the 768-dim space — REJECTED (as the interim), deferred (as the escalation): heavy client engineering and the vector is still invertible.** D′ buys **no privacy over A** (product's concession): a query-derived vector reaches the server either way, and a dense embedding is invertible (security). It also loads a 768-dim bge-base model into the browser, against a documented bundle-size concern (ADR-018 risks: ~23 MB WASM for a 384-dim model; a 768-dim model is larger). D′ is retained only as the named recall-gate escalation (D5).
- **E — no vector at all (lexical/taxonomy-token matching only) — REJECTED as the choice, retained as the floor.** It is the weakest search signal and discards semantic retrieval entirely; it is the degradation path the pipeline already falls back to when ANN is unavailable (`semantic_retrieval_grpc.go:41-42`, `search.proto:114-116`), not the production mechanism.

## Consequences

- **Doc-sync obligations (named file:line; these are separate owners' acts — recorded here, NOT performed by this ADR).**
  - `../architecture/consumer-discovery.md` — **Rule 3 at `:56` is KEPT**: G satisfies it (server holds only envelope + taxonomy tokens). Reconcile the stage-table ship-shapes that still ship `{PII-filtered_text, int8_vector, model_version}` to the envelope-only shape at `:89` (zone diagram), `:134` (server-receives note), `:148` (client-stage prose), and the walkthroughs at `:200`, `:214`, `:227`, `:231`; qualify `:58` ("Embeddings over service descriptions cannot be inverted") as true for **provider** embeddings, not for query vectors (security's finding).
  - `../architecture/search-pipeline.md` — sync Rule 2 at `:57` and the stage lines that name incoming text, at `:98` (Stage 2 trust zone), `:108` (Stage 3 inputs), `:111` (Stage 3 trust zone), `:114` (Stage 3 rationale), `:121` (Stage 4 inputs), `:127` (Stage 4 rationale), to the envelope-only input.
  - `apps/web/src/lib/auth/search-pipeline/client-pipeline.ts` — drop `PIIFilteredText` from the typed payload (`:30`, `:159`), remove the `int8Vector` field (`:46`), and remove or gate the exclusions `console.log` (`:146`). Owner: frontend-lead.
  - **False consumer claims to fix (owner: product with ui-ux-design):** `docs/design/privacy-ux.md:218-292` (a wrong "blind index" description plus the claim "Server cannot determine what was searched"); `docs/design/wireframes.md:118`, `:128`, `:170`, `:173`, `:188`, `:189`, `:191`, `:199` (blind-index / "encrypted search" / "server cannot read queries" copy); `docs/design/discovery/index.html:510-511`, `:546-550`, `:556`, `:570` (privacy claims that must be re-worded to G's literal promise).
  - **Ticket framing sync:** `TKT-106a:24` ("Ship … Zero text") and `TKT-106b:14`, `:55`, `:165` carry the "zero text" framing that G now makes literally true on the wire; their ship-shape references should name `{envelope, model_version}` explicitly. Owner: the respective ticket owners (not this ADR).
  - `proto/csprng/search/v1/search.proto` — retire `RetrieveRequest.int8_vector` (`:91-93`) as part of the TKT-106p implementation; the envelope + model_version become the whole client input. Owner: backend-lead.
  - `../adr/ADR-019-server-semantic-retrieval.md` — correct D1's params (`:22`, ~109M not 440M) and pooling (`:29`, CLS not mean pooling); these repeat in `TKT-106l:36`, `:79`. Owner: the ADR owner with backend-lead.
- **The recall gate (D5) is an enforcement surface, not a note.** No production claim of completeness until envelope-only recall is measured against `benchmark/test_queries.json`; the escalation path (D′ / A-by-override) is named and gated. A "we will check recall later" state is a red gate.
- **The serve-deployment gap.** G makes the `P` embed load-bearing: `P` must actually be reached (`N→P→G→N`; today the gateway dials `G` directly, TKT-106p Background) and must serve `bge-base-en-v1.5` for the query path. `TKT-106l` owns the embedding service; its CPU-inference p95 remains **unmeasured** in the repo (`:100`, `:176`), and it reports a health-probe/port mismatch between the app and its deployment manifests. Performance's feasibility finding is third-party-anchored and tagged `[verify]`; the first measured CPU query-embed p95 is the evidence that retires the tag.
- **What becomes harder:** any future proposal to put text (raw, filtered, or masked) or a client vector on the wire must now defeat this ADR plus Rule 3 plus the TKT-011 anti-masking ruling plus the inversion evidence — not merely re-assert ADR-018 D2. That friction is intentional.
- **Trust assumptions:** (i) the device-edge filter is the enforcement point for "no PII reaches a vector" — it runs before envelope composition and stays on-device; (ii) the envelope + taxonomy tokens are, by construction, non-recoverable as text — this is what makes the promise literal, and it depends on the taxonomy vocabulary being closed and PII-free (`consumer-discovery.md:56`, Rule 1 at `:45`); (iii) `P→G` passes no text and no client vector, so `G`'s ANN receives a server-computed 768-dim vector only.

## Deferred

| # | Item | Owner | Blocks | Revisit trigger |
| --- | --- | --- | --- | --- |
| 1 | Set the envelope-only recall bar and wire the measurement against `benchmark/test_queries.json` (value `[verify]` until measured) | backend-lead + performance | G's production-completeness claim | The benchmark harness runs and yields a recall number |
| 2 | Re-scope ADR-021's `Resolves:` premise (`:8`, `:12`) to generic channel hardening | security (ADR owner) | Nothing in v1 — ADR-021 is `draft` and unadopted | ADR-021 next touched by its owner |
| 3 | Realize the `P` hop and retire `int8_vector` from the proto | backend-lead (TKT-106p) | The shippable pipeline | TKT-106p implementation starts |
| 4 | First measured CPU query-embedding p95 (retires the `[verify]` tag on performance's feasibility finding) | backend-dev + performance (TKT-106l follow-up) | Confidence in the G latency profile | TKT-106l/benchmark lane measures |
| 5 | Correct ADR-019 D1's params/pooling and the same claims in TKT-106l | ADR-019 owner + backend-lead | Nothing — factual correction | Next edit of either file |

## References

- [ADR-018 — Discovery Search Pipeline Architecture](./ADR-018-discovery-search-pipeline.md) — D2 (`:28`) superseded by D2 here; body byte-frozen
- [ADR-019 — Server-Side Semantic Retrieval](./ADR-019-server-semantic-retrieval.md) — D3 (`:43`) superseded by D3 here; D1 stays in force with the params/pooling corrections
- [ADR-021 — Encrypted Query Text Transport](./ADR-021-encrypted-query-transport.md) — `Resolves:` premise void (D7); stays `draft`
- [ADR-018a — Search enrichment placement](./ADR-018a-search-enrichment-placement.md) — `N→P→G→N` topology precedent
- [consumer-discovery.md — Rule 3](../architecture/consumer-discovery.md) — the binding invariant (`:56`) G satisfies; ship-shapes to sync
- [search-pipeline.md — Rule 2 + stages](../architecture/search-pipeline.md) — stage lines to sync
- [TKT-106p — search pipeline production wiring](../tickets/TKT-106p-search-pipeline-production-wiring.md) — the blocking ruling (`:83`, `:97`, `:193`)
- [TKT-106b — server-side semantic retrieval](../tickets/TKT-106b-server-semantic-retrieval.md) — zero-text contract
- [TKT-106a — client pipeline](../tickets/TKT-106a-client-pipeline.md) — the client embedder/vector being retired
- [TKT-106l — vLLM embedding service](../tickets/TKT-106l-vllm-embedding-service.md) — model serving; unmeasured CPU inference
- [TKT-011 — consumer discovery pipeline](../tickets/TKT-011-consumer-discovery-pipeline.md) — anti-masking ruling
- [search.proto](../../proto/csprng/search/v1/search.proto) — transport contract to align
- [Morris et al., EMNLP 2023 — Text Embeddings Reveal (Almost) As Much As Text](https://aclanthology.org/2023.emnlp-main.765.pdf) — inversion evidence (92% exact recovery on 32-token inputs)

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-10-17 | architect (author) | Draft cut submitted | Draft submitted to backend-lead, security, product, frontend-lead, performance per tags + Audience. Status stays `draft`; `reviewed` only after ACCEPT rows here. |

`reviewed` requires an ACCEPT row here from each summoned reviewer; `accepted` is the user's decision alone.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-17 | Record the user-ratified **Option G** — query embedding is server-side over the structured envelope + taxonomy tokens only; no text and no client vector cross the edge; retire the client embedder and the `parser-wasm-qwen3-hash-384-v1` vector | Only option that both clears the fatal 384-vs-768 ANN mismatch and satisfies Rule 3 (`consumer-discovery.md:56`); a text-derived vector is recoverable (Morris et al.) so the envelope-only input is both the privacy-preserving and functionally sufficient input; recall risk is gated by D5 rather than assumed away | **A** (filtered text to `P`) — breaches Rule 3 + anti-masking ruling; **B** (A + ADR-021 encryption) — `P` still reads plaintext; **D′** (client embedding) — no privacy over A and invertible, retained only as escalation; **E** (no vector) — weakest signal, retained as the floor |
| 2026-10-17 | Supersede **ADR-018 D2** (envelope-only adopted) and **ADR-019 D3** (`P` embeds the envelope, not text); ADR-021 `Resolves:` premise void, stays `draft` as channel hardening | ADR-018 D2's premise is stale (intent parsing is client-side, `client-pipeline.ts:148-149`); ADR-019 D3's mechanism is right but its input channel is what G forbids; ADR-021 protects a plaintext that G never sends | Retaining ADR-018 D2 (rejected: contradicted by the shipped tree and Rule 3); discarding ADR-019 D3 wholesale (rejected: its server-side re-embed mechanism is retained); adopting ADR-021 (rejected: nothing to decrypt) |
| 2026-10-17 | Number this ADR **ADR-035**, not ADR-034 | **ADR-034 is reserved** by the open ticket `TKT-168` for a client-state architecture ADR (`TKT-168:9`, `:105`; reservation recorded 2026-10-11 in its decision log); taking 034 would collide with a public prior claim and force TKT-168 to renumber. No file exists at `ADR-034`/`ADR-035`, so 035 is the next free that honours the reservation | Taking ADR-034 (rejected: collides with TKT-168's reservation); asking the user to arbitrate (rejected: the brief's "if taken, use the next free" rule applies, and this is recorded for the user to override if they disagree) |
