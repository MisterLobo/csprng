<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: ADR-018b P-side EmbeddingService — serve the G→P embedding hop, delete the P→G ANN direction

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, architecture
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** author/cutter: project-manager; implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-10-20
- **Linked sessions:** `docs/sessions/2026-10-20.md`
- **Parent ticket:** [TKT-106](TKT-106-search-pipeline-implementation.md) (full search pipeline implementation)
- **Depends:** [TKT-106u](TKT-106u-authz-migration-verification.md) — the ADR-018b pre-implementation gate (ADR-018b Consequences: no ADR-018b implementation starts until the authz-check inventory and the per-check negative-test specifications exist)

## Goal

`P` serves the ADR-018b embedding hop: it accepts the structured envelope, embeds it into the 768-dim server space with the existing vLLM embedding service, validates the forwarded bearer on its own, and returns the vector plus the server's model stamp. When this ticket is done: `G` has one call to make, `P` no longer dials `G`, and the P→G ANN direction no longer exists in the tree.

## Background / context

ADR-018b (accepted 2026-10-19) reorders the v1 discovery request path from `N→P→G→N` to `N→G→P→G→N`. `P` remains the AI authority (ADR-019 D3 unchanged): it re-embeds the query into the 768-dim server space. What changes is WHO calls `P` and WHAT `P` serves.

Today `P` serves the whole `csprng.search.v1.SemanticRetrieval` service as a PROXY to `G` (`apps/ai/src/grpc_server.py:61` registers `semantic_retrieval_proxy`; `apps/ai/src/semantic_retrieval_proxy.py:157`/`:188` implement `Retrieve`/`Search`; `apps/ai/src/config.py:29,45,51` carry `core_grpc_url`). After the reorder, `P` serves a NEW `EmbeddingService` and the P→G direction is DELETED.

Key references:
- [ADR-018b](../adr/ADR-018b-discovery-pipeline-topology-reorder.md) — accepted ADR; §Decisions (the deadline, the degraded path), §Session/tenant context propagation
- [TKT-106t](TKT-106t-grpc-contract-reorder.md) — the CONTRACT slice: the `EmbeddingService` proto, the stub regeneration, the `SearchResponse.notice` field
- [TKT-106y](TKT-106y-adr018b-g-side-reorder.md) — the G-side slice: the embed client that calls this servicer
- [ADR-019](../adr/ADR-019-server-semantic-retrieval.md) — D3: `P` re-embeds the query into 768-dim
- [module-subsystem.md](../architecture/module-subsystem.md) — line 69, the cross-runtime tenant identity rule

## Scope

- In scope:
  - **`P` serves `csprng.search.v1.EmbeddingService/EmbedQuery`** — `add_EmbeddingServiceServicer_to_server` in `apps/ai/src/grpc_server.py`.
  - **The servicer embeds the envelope into 768 dims** via the existing vLLM embedding service (`apps/ai/src/embedding_service.py`), reusing the existing envelope→text serialization (`apps/ai/src/semantic_retrieval_proxy.py:86`) — the envelope is the ONLY input.
  - **`P` validates the forwarded bearer INDEPENDENTLY** and derives its own tenant (`module-subsystem.md:69`) — never from a request body.
  - **`P` returns the 768-dim vector plus the server's model stamp** (`bge-base-en-v1.5@<hf-commit-sha>` shape).
  - **DELETE the P→G direction:** `SemanticRetrievalProxy.Retrieve` / `.Search` (`apps/ai/src/semantic_retrieval_proxy.py:157` / `:188`), the `core_grpc_url` config (`apps/ai/src/config.py:29,45,51`), and `P`'s `SemanticRetrieval` registration (`apps/ai/src/grpc_server.py:61`).
  - **DELETE `apps/ai/src/semantic_retrieval_proxy.py` IN FULL** — relocating `_envelope_to_text` (`:86`) and `_reembed_envelope` (`:122`) into the new `EmbeddingService` servicer module, and removing `apps/ai/src/app.py`'s proxy import (`:38`), its construction (`:71`) and its lifespan wiring (`:72`, `:79`–`:80`, `:88`) so the `SemanticRetrievalProxy` token genuinely leaves `apps/ai/src`. The two methods are the reason the file cannot simply be edited in place: they are METHODS of the class (`apps/ai/src/semantic_retrieval_proxy.py:35`), so the class survives them — and a surviving class whose `__init__` still reads the deleted `config.core_grpc_url` (`:44`) would raise `AttributeError` at lifespan startup and `P` would not serve.
- Out of scope / non-goals:
  - The proto and the stub regeneration (TKT-106t).
  - The G-side handler — the embed client, the authz gate, the deadline, the degraded path (TKT-106y).
  - The deny-path counter and telemetry (TKT-106v).
  - The integration tests for the new topology (TKT-106w).
  - The doc syncs (TKT-106x).
  - The embedding MODEL and its serving process — owned by TKT-106l and unchanged here; this ticket consumes the existing embedding service.

### Boundary rule (interfaces this ticket CONSUMES and where each half sits)

- TKT-106t **OWNS** the wire contract this ticket serves: the `EmbeddingService` service, the `EmbedQueryRequest`/`EmbedQueryResponse` shapes, and the generated `add_EmbeddingServiceServicer_to_server` symbol. This ticket implements the servicer against them and changes neither.
- TKT-106y **OWNS** the caller: it constructs the client and dials `P`. This ticket does not know who calls it and does not dial anything.
- TKT-106l **OWNS** the vLLM embedding service and the model stamp format; this ticket consumes `apps/ai/src/embedding_service.py` as it stands.
- TKT-106p **OWNED** the P→G proxy direction that this ticket deletes: `apps/ai/src/semantic_retrieval_proxy.py` and the `core_grpc_url` config exist because of it. The deletion is recorded in TKT-106p's AC5/AC18 bars (reversed by TKT-106t) and in TKT-106p's 2026-10-20 decision-log row.

## Implementation details

- **The servicer contract is fixed by TKT-106t** and is NOT re-decided here: `rpc EmbedQuery(EmbedQueryRequest) returns (EmbedQueryResponse)` on `/csprng.search.v1.EmbeddingService/EmbedQuery`. The request carries the `StructuredEnvelope` ONLY — no free-form text, no tenant field. The response carries the 768-dim `repeated float embedding` and the SERVER's `model_version` stamp.
- **The envelope is the only input.** The servicer reuses the existing envelope→text serialization (`apps/ai/src/semantic_retrieval_proxy.py:86`, `_envelope_to_text`) and calls the existing vLLM-backed embedding service (`apps/ai/src/embedding_service.py`). No new embedding path, no new model, no new serialization is introduced. **The two relocated methods move VERBATIM** — `_envelope_to_text` (`:86`) and `_reembed_envelope` (`:122`) are copied into the new `EmbeddingService` servicer module without behavioural change (they become module-level functions or static methods there); they are not rewritten, re-derived or re-tuned, and the servicer **reads its OWN config** — it never reads `core_grpc_url`, which this ticket deletes, because the new servicer dials nothing: it is the callee.
- **The model stamp is the server's.** The stamp returned in `EmbedQueryResponse.model_version` is the one the embedding service reports (`bge-base-en-v1.5@<hf-commit-sha>` shape) — never a value carried in the request.
- **The bearer is validated independently.** `P` reads the `authorization` gRPC metadata, validates the assertion, and derives its own tenant from it. `P` never trusts a tenant supplied by `G` (or by anyone else) without its own validation (`module-subsystem.md:69`). A request with no bearer is rejected.
- **The P→G direction is DELETED, not deprecated.** Three concrete deletions: (1) `SemanticRetrievalProxy.Retrieve` and `.Search` (`apps/ai/src/semantic_retrieval_proxy.py:157`/`:188`); (2) the `core_grpc_url` config field and its two reads (`apps/ai/src/config.py:29,45,51`); (3) `P`'s `SemanticRetrieval` registration (`apps/ai/src/grpc_server.py:61`, `add_SemanticRetrievalServicer_to_server`). `P` no longer dials `G` for anything. **The deletion is complete, not partial:** `apps/ai/src/semantic_retrieval_proxy.py` is deleted in full (its two reusable methods move verbatim into the new servicer module), and `apps/ai/src/app.py`'s proxy wiring goes with it — the import (`:38`), the construction (`:71`) and the lifespan wiring (`:72`, `:79`–`:80`, `:88`). Leaving the construction behind would make `P` raise `AttributeError` at lifespan startup (the proxy's `__init__` reads the deleted `config.core_grpc_url`, `semantic_retrieval_proxy.py:44`) and refuse to serve.

## Prerequisites

- **WHAT:** the ADR-018b pre-implementation gate artefacts — the inventory of every authz check that exists today in N, P and G, each mapped to its new location in `N→G→P→G→N`, and a per-check negative-test specification that fails if the check does not fire.
- **HOW:** [TKT-106u](TKT-106u-authz-migration-verification.md) is CLOSED with its ACs ticked and its `## Audit` populated — the inventory table and the negative-test specifications are in the ticket, and the security reviewer's dated decision-log row is present (TKT-106u AC6).
- **WHO:** backend-lead, with security (ADR-018b:98).
- **STOP LINE:** if TKT-106u is not closed, this ticket does **not** start — record the blocker and stop.

## Plan

1. Implement the `EmbeddingService` servicer: embed the envelope into 768 dims via `apps/ai/src/embedding_service.py`, reusing the existing envelope→text serialization.
2. Register the servicer in `apps/ai/src/grpc_server.py` (`add_EmbeddingServiceServicer_to_server`).
3. Implement the independent bearer validation and the tenant derivation in `P`; reject a request with no bearer.
4. Delete the P→G direction: `apps/ai/src/semantic_retrieval_proxy.py` in full (moving `_envelope_to_text` and `_reembed_envelope` verbatim into the new servicer module), the `core_grpc_url` config, `P`'s `SemanticRetrieval` registration, and `apps/ai/src/app.py`'s proxy wiring (its import, its construction and its lifespan wiring) so the `SemanticRetrievalProxy` token genuinely leaves `apps/ai/src` and `P` still boots.
5. Tests: the servicer returns 768 dims; a request with no bearer is rejected; the tenant comes from the validated assertion, not the body.
6. QA gate (owner: testing + QA agents): run the scoped suite with coverage (`cd apps/ai && python -m pytest -q`, plus `go test ./apps/core/... -coverprofile=coverage.out` / `go tool cover -func=coverage.out` for the Go side — the 60% floor applies to `internal/` packages) and static analysis (`go vet ./apps/core/...`); record the results in `## Audit`.
7. Doc-integrity gate (owner: devops-qa — the FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet` → exit 0 with `REGRESSION=0`; record the result in `## Audit` immediately above the close-verdict row.
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-20 | **The P→G direction is DELETED, not deprecated — the `SemanticRetrievalProxy` methods, the `core_grpc_url` config and `P`'s `SemanticRetrieval` registration all go.** | ADR-018b's data-plane section keeps `G` as the sole owner of the ANN and the tenant-scoped reads, and the reorder's whole point is that `G` runs ANN in-process after `P` returns the embedding. A retained P→G direction would leave two live paths to `G` and an authorisation decision that could still be taken on the wrong side of the gate — the defect the reorder exists to remove. A deprecation window is also meaningless here: the only consumer of the P→G path is the gateway, and the gateway's dial target moves in TKT-106t, so nothing would be left on the old path. | Keeping `SemanticRetrieval` registered on `P` for compatibility (rejected: nothing consumes it after the gateway reversal, and a live second path to `G` is the security regression ADR-018b was written to close); deprecating rather than deleting (rejected: a deprecation that no caller can exercise is dead code with a maintenance cost); moving the ANN to `P` (rejected: ADR-018a P2 and ADR-019 D3 put the data + business-logic authority in `G`, and `P` is the AI authority) |
| 2026-10-20 | **PRIORITY P2 → P3 (old level P2), and the P→G DELETION is widened to the whole `SemanticRetrievalProxy` module: the file is deleted in full, `apps/ai/src/app.py`'s proxy wiring goes with it, and the two reusable methods move verbatim into the new servicer module.** | P2's band is "data-integrity risk in LANDED code"; this ticket is `draft` and has landed nothing. The band that fits is P3 — "enabling work on an accepted decision" — which is also TKT-106t's band, so the family no longer dispatches its two `draft`, gate-blocked implementation tickets ahead of the contract ticket that is their prerequisite. A level change is a new dated decision-log row naming the old level, with the header line following in the same commit — never a silent retype. The deletion had to be widened because the original scope left the class reachable: `_envelope_to_text` and `_reembed_envelope` are METHODS of `SemanticRetrievalProxy` (`apps/ai/src/semantic_retrieval_proxy.py:86` and `:122`, class at `:35`), and this ticket's own implementation details REQUIRE reusing them, so the class survives unless the file is deleted; meanwhile `SemanticRetrievalProxy.__init__` reads `config.core_grpc_url` (`semantic_retrieval_proxy.py:44`), which this ticket deletes from `apps/ai/src/config.py:29,45,51`, while `apps/ai/src/app.py:71` still constructs it — `P` would raise `AttributeError` at lifespan startup and would not serve. `app.py`'s import (`:38`), construction (`:71`) and lifespan wiring (`:72`, `:79`–`:80`, `:88`) are therefore in scope, so the `SemanticRetrievalProxy` token genuinely leaves `apps/ai/src` and AC2's negative bar becomes reachable instead of permanently RED. | Deleting only the two proxy methods and keeping the module (rejected: the class would survive with a broken `__init__` reading a deleted config field, `P` would not boot, and AC2's bar would stay RED forever); moving the proxy to another module under `apps/ai/src` (rejected: the token must genuinely LEAVE `apps/ai/src` for AC2 to be meaningful — a rename is not a deletion); leaving `app.py`'s construction in place (rejected: the deletion must not leave a dangling construction); keeping P2 (rejected: the band describes landed code with a data-integrity risk, and this ticket has landed nothing) |

## Acceptance criteria

- [ ] AC1: `P` registers the `EmbeddingService` servicer. Pass bar: `rg -n "add_EmbeddingServiceServicer_to_server" apps/ai/src` → exit 0.
- [ ] AC2: The P→G direction is gone from `P` — including `apps/ai/src/semantic_retrieval_proxy.py` (deleted in full, its two reusable methods relocated verbatim) and `apps/ai/src/app.py`'s proxy wiring (the import at `:38`, the construction at `:71`, the lifespan wiring at `:72`, `:79`–`:80`, `:88`), so the `SemanticRetrievalProxy` token leaves `apps/ai/src` entirely. Pass bar: `rg -n "CORE_GRPC_URL|core_grpc_url|SemanticRetrievalProxy" apps/ai/src` → exit 1.
- [ ] AC3: The servicer returns a 768-dim embedding. Pass bar: `cd apps/ai && python -m pytest -q -k "embed_query or embedding_dim"` → exit 0.
- [ ] AC4: `P` rejects a request with no bearer. Pass bar: `cd apps/ai && python -m pytest -q -k "tenant or bearer or authz"` → exit 0 (a request with no bearer is rejected).
- [ ] AC5: No free-form text is accepted on the embedding path. Pass bar: `rg -n "pii_filtered|raw_text|query_text" apps/ai/src` → exit 1.
- [ ] AC6: The response carries the server's model stamp. Pass bar: `cd apps/ai && python -m pytest -q -k "model_version"` → exit 0.

## Verification

Commands run and their evidence (the implementer pastes its own outputs at close):

```
<command 1>  → <exit 0 + summary>
```

## Files touched (TKT-106z)

One row per file, with the commit that introduced it. The section is append-only: a superseding row is added, never a rewrite. The cut commit's SHA is filled in by a follow-up appended row once it lands.

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-106z-adr018b-p-side-embedding-service.md` | The cut — this ticket, the P-side slice of the ADR-018b reorder | `pending` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- **This ticket cannot start until TKT-106u closes.** ADR-018b:98 makes the authz-logic migration verification a pre-implementation gate. The STOP LINE is recorded in `## Prerequisites` — if TKT-106u is not closed, record the blocker and stop.
- **Deleting `core_grpc_url` touches `P`'s config surface.** `apps/ai/src/config.py:29,45,51` are read in two construction paths (the environment path and the injected-mapping path), and `P`'s own tests construct `Config` with that field. The deletion must cover both construction paths or the test suite breaks on a field the production path no longer has.
- **`P` keeps its own tenant derivation.** Deleting the P→G direction does not remove `P`'s obligation to validate the assertion independently — AC4 is a security bar, not a hygiene bar.
- **The `graph.GraphName` red suite is a pre-existing, out-of-scope blocker.** A separate lane owns the naming fix; this ticket records it and does not touch it.
- **Workspace is dirty with other lanes' work; stage only owned files** — path-scoped `git add -- <paths>` with every path named explicitly. Never `git add -A`, `git add .`, `git commit -a`, `git stash`, `git restore`, or `git reset --hard`.
