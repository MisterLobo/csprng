# ADR-018b — Discovery pipeline topology reorder — NGPN (authz-first gate)

- **Status:** accepted
- **Created:** 2026-10-19
- **Tags:** architecture, backend, security, database
- **Amends (by reference; body untouched):** `ADR-018a-search-enrichment-placement.md` D1 — v1 request-path stage order; ADR-018a's text is cited, never rewritten
- **References:** `ADR-018-discovery-search-pipeline.md`, `ADR-018a-search-enrichment-placement.md`, `ADR-019-server-semantic-retrieval.md`, `../architecture/search-pipeline.md` §2.1, `../architecture/overview.md:40`, `TKT-106p-search-pipeline-production-wiring.md`
- **Related tickets:** TKT-106 (parent implementation), TKT-106p (production wiring, `done`), TKT-106j (semantic-retrieval gRPC server)
- **Author:** architect · **Reviewers:** backend-lead, security, database-lead — the tags name them; the author may not be the sole reviewer

## Purpose

ADR-018a D1 fixed the v1 request path as `N→P→G→N`: the NestJS gateway (N) handles auth, then calls Python (P) for AI embedding/intent, then P calls Go (G) for ANN + business logic. This ADR records a topology reorder to `N→G→P→G→N` so that G runs the authorization gate first (approve/deny whether the search proceeds), then forwards the envelope to P for embedding, then G runs ANN and the remaining business logic after P returns the embeddings.

The goal is twofold: (1) rejected searches are denied before any embedding work happens — the authz decision lives in one place (G), not split across N and P; (2) the sync CLI and integration tests can exercise the authz gate (allow/deny paths) without the Python embedding service in the test environment, because the gate fires before P is ever dialed.

P remains the AI authority (ADR-019 D3 unchanged). G remains the data + business-logic authority (ADR-018a P2 unchanged). The reorder changes who runs first, not who owns what.

## Audience

- **architect:** owns the pipeline invariants and the topology shape
- **backend-lead:** owns the v1 request-path shape, the G→P gRPC client, and the post-acceptance doc syncs
- **security:** reviews the authz-gate placement, the trust boundary, and the deny-path response shape
- **database-lead:** owns the data plane (pgvector, AGE) — confirms ANN and tenant-scoped reads are unaffected by the reorder
- **frontend-lead:** owns the client-side pipeline (unchanged — the client still ships `{envelope, model_version}` to N)

## Context

ADR-018a D1 (line 43) settled: "v1 request path is `N→P→G→N`. Stage 6 graph/relation enrichment leaves R. The v1 pipeline is: semantic search (P) → schedule filter (G) → graph enrichment (in-process Go module) → rubric ranking (G, with EST folded in) → audit (G) → encrypt result (G)."

TKT-106p (done) wired this topology on gRPC. The gateway calls P, P calls G, G returns through P back to N. The production blocker recorded in TKT-106p (384-dim client vector vs 768-dim server column) is resolved by ADR-019 D3: P re-embeds the query into 768-dim before calling G's ANN.

The current topology has a structural gap: the authorization decision (whether the search should proceed at all) is split between N (session validation, tenant identity extraction) and whatever P or G does implicitly when they receive the request. There is no single explicit authz gate that runs before the expensive embedding work. This means:

- A denied request still pays the P embedding cost (wasted vLLM round-trip).
- The authz logic is implicit — no single stage owns "should this search proceed?"
- Integration tests cannot exercise the deny path without P available, because the deny decision would need to be made before P is called, but today P is the first server-side hop.

The proposed reorder `N→P→G→N` → `N→G→P→G→N` places G's authz gate as the first server-side stage. G receives the request from N, decides allow/deny, and only if allowed calls P for embedding. P returns the 768-dim vector to G. G then runs ANN, schedule filter, enrichment, rubric, audit, and encryption — exactly as today.

## Decisions (with reasoning)

| Date | Decision | Reasoning | Alternatives considered (rejected, why) |
| ---- | -------- | --------- | --------------------------------------- |
| 2026-10-19 | **v1 request path is `N→G→P→G→N`.** G runs the authz gate (allow/deny) before P is called. P remains the AI authority (ADR-019 D3 unchanged — P re-embeds the query into 768-dim). G runs ANN and all subsequent stages after P returns the embeddings. R remains out of the v1 request path (ADR-018a D1/D3 unchanged). | Authz-as-early-gate: a denied request skips the P embedding round-trip entirely (saves vLLM latency and compute on rejected queries). The authz decision lives in one place (G) rather than implicit across N and P. Testability: the sync CLI and integration tests can exercise the authz gate (allow/deny) without P in the environment, because the gate fires before P is dialed. P's AI authority is preserved — the reorder changes stage order, not stage ownership. | `N→P→G→N` (ADR-018a D1 as-is, rejected: no explicit authz gate before embedding — denied requests pay the P round-trip cost; deny-path tests require P available). `N→G→P→G→N` with P calling back to G (rejected: adds an extra hop — G calls P once, P returns embeddings to G, G does ANN locally). `N→G→N` (G does embedding itself, rejected: contradicts ADR-019 D3 — P is the AI authority; vLLM ownership stays with P). |
| 2026-10-19 | **G independently validates the session and tenant assertion received from N** (per `module-subsystem.md:69` — no runtime trusts a tenant_id it didn't derive from its own auth validation), extracts the verified tenant into its TenantContext, and THEN runs the authz decision. G does not trust N's verification — G performs its own validation of the session/tenant assertion. | The cross-runtime invariant is unambiguous: each runtime validates independently. G accepting N's word that the session is valid would violate `module-subsystem.md:69`. The ADR must name this, not leave "verified session" ambiguous. | G trusts N's session validation (rejected: violates module-subsystem.md:69 — the cross-runtime trust invariant). |
| 2026-10-19 | **Authz deny returns the standard response.** When G denies at the authz stage, G returns the standard deny response to N (the same shape N already returns for unauthorized requests — e.g. 403 with empty result set). The reason field is **generic and uniform across all denial causes** — it does not distinguish "role insufficient" from "tenant visibility denied" from "rate limit exceeded" in the response visible to the caller. The reason may be logged internally with full specificity (for audit/monitoring) but the caller-visible reason is a single opaque "search not permitted" indicator. | Reuses the existing deny path — no new error envelope, no new client handling. The deny is a clean "search not permitted" response, not a timeout or internal error. The generic-reason requirement prevents an oracle: an attacker could otherwise probe which authz checks exist by observing distinct reason strings. | New dedicated authz-denied response shape (rejected: adds a response variant the client must handle for no functional gain — the existing deny path already communicates "not allowed"). Per-cause reason strings in the caller-visible response (rejected: information leak / oracle — attacker can enumerate authz checks by observing reason differences). |
| 2026-10-19 | **The G→P call carries a gRPC deadline.** G calls P with an explicit deadline matching the embedding budget (ADR-018a D1b deadline map applies). If P exceeds the deadline, G falls back to the standard degraded path (lexical/token matching on taxonomy tokens, or empty result with consumer notice — same fallback as today's ANN-unavailable path). | The 5-second end-to-end threshold (ADR-018 D5) is unchanged. The G→P hop is a new gRPC crossing and must carry a deadline like every other inter-runtime call. The fallback path is the same degraded-mode contract ADR-018a D2/D3 already specify. | No deadline on G→P (rejected: violates the gRPC-deadline principle — every inter-runtime hop carries a deadline; a slow P would accumulate without enforcement). |
| 2026-10-19 | **The authz gate in G is the single authorization decision point for search.** N still validates the session and extracts tenant identity (the auth boundary is unchanged — ADR-018 D3). G independently validates the session/tenant assertion (per module-subsystem.md:69), then decides whether the specific search is permitted (role perms, tenant visibility). Rate-limit enforcement at N is **preserved as a security control** — N still rate-limits before the N→G call. Any future decision to move rate limiting from N to G is security-relevant and requires security review. | Authority colocates with the logic it governs (ADR-018a P2): G owns data, authority, and business logic. The search-permission decision is business logic over governed data, so it belongs in G. N's auth boundary role is preserved — N authenticates and rate-limits, G authorizes. Rate limiting at the edge (N) limits the rate at which an attacker can probe the authz gate; moving it to G without re-pointing N's rate limiting is a security regression. | Authz split across N and G (rejected: two authorities for the same decision — creates overlap and ambiguity). Authz in N only (rejected: N is the edge gateway, not the business-logic authority; search-permission logic would live in the wrong runtime). Authz in P (rejected: P is the AI authority, not the business-logic authority; embedding service should not own authz). Moving rate limiting from N to G silently (rejected: security control regression — an attacker bypassing N would face no rate limiting). |

## gRPC contract changes (implementation prerequisite)

The reorder requires the following proto/gRPC and gateway changes. These are material implementation prerequisites, not doc-sync footnotes:

| Change | Detail |
| ------ | ------ |
| **G→P embedding RPC** | New or modified RPC: G calls P, P returns the 768-dim embedding vector. This is a NEW call direction — today P calls G for ANN (the `SemanticRetrievalProxy`); after reorder G calls P for embedding. The two calls are distinct: the P→G ANN call disappears (G runs ANN locally after receiving the embedding from P); the G→P embedding call is new. |
| **Gateway client config reversal** | N must dial G instead of P. The gateway's gRPC client configuration, `backends.ts`, and `discovery.module.ts` change from N→P (`AI_GRPC`/`PYTHON_AI`/`50053`) to N→G. |
| **Proto stubs** | `csprng.search.v1` proto and generated stubs updated for the new G→P embedding call direction. |
| **TKT-106p AC reversals** | AC17 (N→P) and AC18 (P→G) are directly reversed to N→G and G→P. On acceptance, TKT-106p's AC17/AC18 are updated. |

## Session/tenant context propagation

With N calling G, G must forward the verified tenant context to P. The cross-runtime tenant identity rule (`module-subsystem.md:69`) applies: G validates the tenant assertion from N independently, extracts the verified tenant into its TenantContext, and passes derived headers to P. P independently validates the tenant assertion from G — P does not trust G's tenant_id without its own validation. This is the same pattern as today's N→P and P→G propagation, unchanged in principle.

## Data-plane invariants (unchanged)

The reorder is a request-path change only. The data plane is untouched:

- **Relational tenant isolation** — G's per-tenant schema-scoped DB connection (search_path set at connection birth; BunStore REPEATABLE READ + `SET LOCAL search_path` + 2s statement timeout) is unchanged. No new pool, no cross-tenant handle. The authz gate's own tenant/role lookup rides the same tenant-scoped store path (`withTenant`).
- **AGE graph isolation** — the in-process Go module's named-graph-from-TenantContext resolution, per-read `tenant_id` predicates on every vertex and edge read, and the explicit absence of PG RLS on AGE objects (ADR-018a P4) are untouched.
- **pgvector ANN** — same index, same `vector(768)` column, same tenant schema. G runs ANN locally after receiving the embedding from P; the ANN transport (today P→G) disappears because G no longer receives the ANN call from P — G already has the embedding and runs ANN in-process.

## Deferred constructions (not decided in this ADR)

These remain open and require future ADRs or ticket decision logs before implementation:

| # | Deferred construction | Rationale |
| --- | --------------------- | --------- |
| 1 | **Exact deadline value for the G→P embedding call** — the budget is bounded by the 5-second end-to-end threshold; the exact ms value is set in the implementation ticket's decision log. | ADR-018a D1b: banked budget, not respent; exact numbers set at implementation time with measured data. |
| 2 | **Authz-logic migration verification test** — the implementation ticket must enumerate every authz check that exists today (in N, P, or G), map each to its new location, and ship a negative test per check that fails if the check does not fire. | A check that silently fails to fire in the new topology is a security regression. Same pattern as ADR-018a P4's non-skippable negative tests. |
| 3 | **Deny-path telemetry** — denied searches are a key abuse signal. The implementation must ship deny-path metrics (denied search counter, bucketed by tenant_id and denial cause) as part of the reorder — not as a follow-up. | Security monitoring gap: a spike in authz denials can indicate an attacker probing the gate, a misconfigured role, or a tenant-visibility bug. Consistent with the existing 106f audit logging contract. |
| 4 | **Sync CLI test harness** — the exact shape of the test harness that exercises the G authz gate without P. | Implementation detail; the topology enables it, but the harness design is owned by backend-testing. |
| 5 | **mTLS on G→P hop** — stays deferred per TKT-106p. | Already deferred; low-risk. |

## Risks / open questions

- **Latency budget** — the reorder adds one network crossing (P→G embedding response) but removes the P→G ANN crossing. Net latency impact is approximately neutral (~10-50ms delta depending on topology) but must be measured. The 5s budget and the banked ~1.5-2.0s envelope absorb this easily. The G authz check must be fast (sub-100ms — it is a tenant/role lookup, not a heavy query). Implementation must measure this.
- **Authz logic migration** — the implementation ticket must inventory existing authz checks in N, P, and G, map each to its new location, and ship a negative test per check (see Deferred #2). A check that was implicitly triggered by the N→P→G ordering may not fire in the N→G→P→G ordering.
- **Doc sync scope** — ADR-018a names three architecture docs for post-acceptance sync. This ADR adds the stage-order change. See Consequences for the full sync list.
- **Existing integration tests** — TKT-106p AC4, AC7, AC9 exercise the full `N→P→G→N` path through the composed orchestrator. These tests need updating for `N→G→P→G→N`.
- **Workspace is dirty with other slices' work** — this ADR records architecture decisions only; it does not commit code.

## Consequences

- **On acceptance, TKT-106p's AC17 and AC18 are updated** to reflect N→G and G→P respectively. The proto/gRPC contract changes and gateway client config reversal (see gRPC contract changes section) are implementation prerequisites owned by backend-lead.
- **On acceptance, TKT-106p AC4/AC7/AC9 integration tests are updated** for the new topology. Owned by backend-testing.
- **On acceptance, the authz-logic migration verification test is a pre-implementation gate** — no implementation starts until the existing-authz-check inventory is complete and the negative tests are specified. Owned by backend-lead with security.
- **On acceptance, deny-path telemetry ships as part of the reorder** — not as a follow-up. Owned by backend-lead with security.
- **On acceptance, five architecture docs are synced by their owners (separate commits, not this ADR):**
  - `../architecture/search-pipeline.md` §2.1 Stage 3 — "N routes; P parses" → "G routes to P for parse"
  - `../architecture/search-pipeline.md` §2.1 Stage 4 — "P (Python AI authority)" owner → "G calls P for embedding, G runs ANN"
  - `../architecture/search-pipeline.md` §2.2 Per-stage budgets — Stage 3/4 ownership and latency attribution updated
  - `../architecture/search-pipeline.md` §2.4 — stale `N → P → G → N` runtime-letter sequence updated to `N→G→P→G→N`
  - `../architecture/temporal-workflows.md` §1.5 — owner annotation "Semantic search (P)" → "(P embeds; G runs ANN)"; the function order itself is unchanged
  - `../architecture/consumer-discovery.md` — checked and synced if it references the pipeline topology
  - `ADR-019` D3 — context note: P is now called by G, not N; the re-embed mechanism is unchanged

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-19 | v1 request path `N→G→P→G→N`; G authz gate before P; P remains AI authority; G runs ANN after P returns embeddings; R out of v1 path; standard deny response with generic reason; G→P carries gRPC deadline; authz gate in G is single authz decision point for search; G independently validates session per module-subsystem.md:69; rate-limit at N preserved as security control | Authz-as-early-gate (denied requests skip P embedding cost); authz decision in one place (G); testability (deny-path tests without P); P's AI authority preserved (ADR-019 D3 unchanged); authority colocates with governed logic (P2); reuses standard deny response shape; generic reason prevents oracle; 5s threshold unchanged with deadline on new hop; cross-runtime trust invariant (module-subsystem.md:69) preserved; rate limiting at edge is a security control | `N→P→G→N` (no authz gate before embedding; denied requests pay P cost; deny tests need P). G→P→G round-trip (extra hop — rejected). G does embedding (contradicts ADR-019 D3 — rejected). Authz split N+G (two authorities — rejected). Authz in N only (wrong runtime — rejected). Authz in P (AI authority should not own authz — rejected). New deny response shape (reuses standard — rejected). Per-cause reason strings (oracle — rejected). No deadline on G→P (violates gRPC-deadline principle — rejected). G trusts N's session (violates module-subsystem.md:69 — rejected). Move rate limiting silently (security regression — rejected). |
| 2026-10-19 | Round-1 revision: backend-lead 8 items addressed — (1) baseline topology corrected (`N→P→G→N` not `N→P→G→P→G→N`); (2) hop-count claim corrected (net +1 crossing, not "no extra hops"); (3) gRPC contract changes section added (G→P embedding RPC, gateway client config reversal, proto stubs, TKT-106p AC reversals); (4) TKT-106p named as ticket requiring AC17/AC18 updates; (5) doc-sync list expanded (§2.0.2, §2.1 Stage 3/4, §2.2 budgets, consumer-discovery.md, ADR-019 D3 context); (6) session/tenant context propagation section added (G→P per module-subsystem.md:69); (7) existing integration test updates added (TKT-106p AC4/AC7/AC9); (8) one-sentence confirmations added (N still rate-limits; mTLS deferred; authz gate is audited stage boundary). Security 5 items addressed — (1) G's independent session validation clarified per module-subsystem.md:69; (2) deny-response reason field hardened (generic across denial causes); (3) authz-logic migration verification test added as Deferred #2 + Consequences pre-implementation gate; (4) rate-limit preservation flagged as security-relevant; (5) deny-path telemetry recategorized as security monitoring requirement (Deferred #3 + Consequences). | Both reviewers returned REQUEST-CHANGES. backend-lead: factual errors (baseline topology, hop count) + incomplete risk inventory (proto/gRPC contract, gateway config, TKT-106p AC reversals, doc-sync scope, session propagation, test updates). Security: hardening clarifications (independent session validation, generic deny reason, migration verification test, rate-limit preservation, deny-path telemetry). All items addressed in this revision. | See Round-1 reasoning for alternatives rejected. |
| 2026-10-19 | Round-2 revision: database-lead 5 items addressed — (1) `search-pipeline.md` §2.4 added to doc-sync list (stale `N → P → G → N` runtime-letter sequence); (2) wrong citation fixed (§2.0.2 → correct target is §2.4, not §0.2); (3) data-plane invariants section added (relational isolation, AGE isolation, pgvector ANN unchanged); (4) ANN transport disposition clarified (P→G ANN call disappears, G→P embedding call is new — two distinct calls, not a direction reversal); (5) temporal-workflows.md §1.5 bullet corrected (function order with owner letters, not request path — edit is owner annotation, not stage order). Internal inconsistency fixed: decision log and Risks section now agree on net hop count (~neutral). | Database-lead verified the data plane is untouched — pgvector ANN runs in G, AGE stays in-process Go module, tenant-scoped reads ride `BunStore.withTenant`. The reorder changes the request path only. All items addressed in this revision. | See Round-1 and Round-2 reasoning for alternatives rejected. |
| 2026-10-19 | Round-3 revision: database-lead round-2 item addressed — References section updated to correct citation (`§2.0.2, §2.1, §2.2` → `§2.1, §2.2, §2.4`). | The round-2 decision-log row claimed the citation was fixed but the References section was not updated. This revision corrects the References section to match the Consequences doc-sync list. | None. |

## References

- [ADR-018 — Discovery Search Pipeline Architecture](./ADR-018-discovery-search-pipeline.md) — topology origin; P behind N; 5s threshold
- [ADR-018a — Search enrichment placement](./ADR-018a-search-enrichment-placement.md) — D1 amended by this ADR (stage order); R out of v1 path; P1-P4 principles unchanged
- [ADR-019 — Server-Side Semantic Retrieval](./ADR-019-server-semantic-retrieval.md) — D3: P re-embeds query into 768-dim; P is AI authority (unchanged)
- [search-pipeline.md — Stage tables](../architecture/search-pipeline.md) — §2.1, §2.2, §2.4; post-acceptance sync target
- [overview.md:40](../architecture/overview.md) — G owns data, authority, business logic (P2 source)
- [module-subsystem.md:69](../architecture/module-subsystem.md) — cross-runtime tenant identity rule (unchanged)
- [TKT-106p — Search pipeline production wiring](../tickets/TKT-106p-search-pipeline-production-wiring.md) — `done`; wired N→P→G→N; AC17/AC18 reversed on acceptance

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | --------------------------- |
| 2026-10-19 | architect (author) | Draft cut submitted | Draft cut 2026-10-19; submitted to backend-lead, security, database-lead per tags. |
| 2026-10-19 | backend-lead | REQUEST-CHANGES round 1 (8 items) | Factual errors (baseline topology, hop count) + incomplete risk inventory (proto/gRPC contract, gateway config, TKT-106p AC reversals, doc-sync scope, session propagation, test updates). Addressed in Round-1 revision. |
| 2026-10-19 | security | REQUEST-CHANGES round 1 (5 items) | Hardening clarifications (independent session validation, generic deny reason, migration verification test, rate-limit preservation, deny-path telemetry). Addressed in Round-1 revision. |
| 2026-10-19 | backend-lead | ACCEPT round 2 | All 8 round-1 items fully addressed. No new material issues. |
| 2026-10-19 | security | ACCEPT round 2 | All 5 round-1 items fully addressed. No new security issues. Auth boundary preserved, deny path hardened, pre-implementation migration gate bound. |
| 2026-10-19 | database-lead | REQUEST-CHANGES round 1 (5 items) | Record-keeping: missed doc-sync target (§2.4), wrong citation (§2.0.2), data-plane invariants not in body, ANN transport disposition unclear, temporal-workflows §1.5 bullet imprecise. Data-plane substance verified sound. |
| 2026-10-19 | database-lead | REQUEST-CHANGES round 2 (1 item) | References section still had §2.0.2 instead of §2.4 — decision-log claimed fix but References was not updated. All other items PASS. |
| 2026-10-19 | database-lead | ACCEPT round 3 | References section verified (§2.1, §2.2, §2.4). Round-3 decision log row present and accurate. Cross-check against Consequences doc-sync list passes. |
| 2026-10-20 | user | ACCEPT (acceptance) | The user confirmed on 2026-10-20 that ADR-018b's status is `accepted` — the acceptance stands, and it unlocks the ADR-018b implementation family: the TKT-106t contract slice, then TKT-106y (G-side) and TKT-106z (P-side) behind the TKT-106u pre-implementation gate. The `- **Status:** accepted` line has read `accepted` since this ADR's first commit (`fcc69ad9`, 2026-10-19); this row supplies the dated record of the decision in the Review table, which the cut commit did not carry. The Status line is unchanged — no agent set it. |

`reviewed` requires an ACCEPT row here from each summoned reviewer; `accepted` is the user's decision alone.
