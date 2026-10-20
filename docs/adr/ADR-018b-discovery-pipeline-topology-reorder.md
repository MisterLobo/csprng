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
| 2026-10-20 | **Amendment 1 — the rate-limit premise at `:49` is corrected.** The Decisions row dated 2026-10-19 at `:49` asserts "Rate-limit enforcement at N is **preserved as a security control** — N still rate-limits before the N→G call". That premise is false of the tree: there is **no rate limiter at N**, none at P, and **none on the discovery request path in any runtime**. The row is **reached by reference only** — not edited. **Landed here (fact):** the discovery path carries no rate-limit control; the rate limiting that exists in G (`availability.CallerLimiter`) guards the availability-query surface, not the discovery path; the reorder therefore removes no control, and the absence is pre-existing. **Proposed, NOT decided (the user's acceptance required — `docs/adr/README.md:13`):** re-found the clause as "the discovery request path must carry a rate-limit control, and its placement is a security-relevant decision requiring security review" — a requirement, not a preservation. **Family consequence, effective on landing:** TKT-106u's N-side inventory row reads `NOT PRESENT TODAY` and its mapping rule "N's rate limiting stays in N" is superseded; TKT-106y:63 repeats the false premise and its own lane must correct it; the reorder itself is not blocked. Gap ticket proposed as **TKT-106aa** (P4, `feature`, owner `backend-lead` with `security`) — **not cut**; the Supervisor cuts tickets and owns the index. | The premise is verifiable and false: `rg -in "rate.?limit\|throttle" apps/gateway/src -g '*.ts'` → 2 hits, **both comments** (`apps/gateway/src/tenant-journey/jwt-hook.ts:12`, `apps/gateway/src/auth/dto.ts:317`); `grep -n "throttl" apps/gateway/package.json` → exit 1; `rg -n "CanActivate\|UseGuards" apps/gateway/src` → exit 1; the gateway's own note reads "no gateway limiter implemented here" (`apps/gateway/src/auth/dto.ts:317-318`). P is empty (`rg -in "rate.?limit\|throttl\|semaphore" apps/ai --glob '*.py'` → exit 1). The rate limiting that exists is in G — `apps/core/internal/availability/query.go:239-246` (`RATE_LIMITED`) over the `availability.Counter` port (`apps/core/internal/availability/counter.go:58`), applied by `availability.QueryService.Query` (`apps/core/internal/availability/query.go:372`) on `/api/v1/availability/*` (`apps/core/internal/server/availability_handler.go:14-17`); the discovery path's Stage 5 is `schedule.Engine.Filter` (`apps/core/internal/pipeline/orchestrator.go:42-54`), and neither G discovery entrypoint (`apps/core/internal/server/semantic_retrieval_grpc.go:87`, `apps/core/internal/server/pipeline_wiring.go:82`) charges a counter. The clause is corrected rather than struck, so the security reviewer's trigger (`:114` — "rate-limit preservation flagged as security-relevant") survives; the requirement it becomes is new normative content inside an accepted ADR, so it is proposed, not decided. | **Strike the clause as moot** (rejected: vacuity is not absence of concern — it deletes the trigger for the abuse case the reviewer named, "an attacker can probe the authz gate"). **Re-point it at G's existing availability limiter** (rejected: that limiter is on a different product surface, is unaffected by the reorder, and does not guard the discovery authz gate — the clause would become true about an unrelated surface, laundering the defect). **Leave it and let TKT-106u inherit it** (rejected: the gate's inventory would certify a false control, and its mapping rule would send the implementation to preserve a control that does not exist). **Edit `:49` in place** (rejected: this ADR is cited by line number from the family tickets and the session log; the house method reaches a superseded clause by reference only — ADR-007's 2026-10-04 amendment and ADR-023's 2026-10-02 amendment are the precedents). |
| 2026-10-20 | **The user accepted Amendment 1's M3 on 2026-10-20 ("accept M3"); the M3 proposed replacement text is now OPERATIVE as a standing decision of this ADR, and the Decisions row dated 2026-10-19 at `:49` is superseded by reference** — not edited. The accepted requirement: **the discovery request path must carry a rate-limit control, and its placement is a security-relevant decision that requires security review.** The absence of such a control today is **pre-existing** (M1) and does not block the reorder. **Placement is NOT settled by this acceptance** — G remains the *proposal* (M5), N and the P hop remain options under security review, and [TKT-140](../tickets/TKT-140-resilience-all-runtimes.md) is the N-side candidate (its Phase 2 step 5 is "Rate limiting: middleware for HTTP request throttling" — a gateway-wide middleware, so it would cover the discovery path by construction). M5's gap ticket is **no longer conditional** — "if the user declines M3, this ticket is void and must not be cut" no longer applies — and the **Supervisor** cuts it (this lane does not), at the **P3** band. | M3's own text says the replacement is "effective only on the user's acceptance"; that condition is met, and the acceptance is of M3 **as written** — the user accepted the *requirement*, not a placement. The requirement replaces a *preservation* clause whose predicate was false (there is nothing at N to preserve) with a *requirement to build*, so it is the only reading that keeps the clause's live purpose — the security reviewer's trigger, "an attacker can probe the authz gate" (`:114`) — while stating the tree's truth. The absence is pre-existing: the reorder removes no control, so nothing the reorder needs is missing and the reorder is not blocked. **The band follows the decision, not the reverse:** P3 presumes the repo "has decided (accepted ADR, user directive, ratified product number) and this ticket builds it", and that condition is now satisfied by the user's acceptance; P4's own predicate ("a ruled control … that exists and is unenforced") never became true, because the control does not exist at all — it was the *requirement* that was undecided. | **Accepting M3 as a placement decision (G)** (rejected: M3's closing sentence keeps "at N, at G, or on the P hop" under security review; G is the proposal, and the two-layer shape — an edge layer at N plus an enforcement layer at G — stays open for the reviewer). **Editing `:49` or M3's text in place** (rejected: the house method reaches a superseded clause by reference only — ADR-007's 2026-10-04 amendment and ADR-023's 2026-10-02 amendment are the precedents; M3's text stands as the record of what was proposed and of what was accepted). **Keeping M5's conditional, so the gap ticket stays void** (rejected: the condition is discharged — the user accepted M3 — and a decided, unbuilt requirement would leave the discovery path uncontrolled). **Keeping P4** (rejected: P4 presumes a ruled control that exists and is unenforced; no control exists, and the accepted requirement is work the repo has decided to do, which is P3's subject). **Blocking the reorder on the rate limit** (rejected: the reorder removes no control; the absence is pre-existing, and the build is new work gated on the security review, not on the topology). |
| 2026-10-20 | **Amendment 2 — the "tenant visibility" half of `:47` is DEFINED (architect ruling, 2026-10-20): the verified tenant's VISIBILITY SCOPE for the search, resolved into two ORDERED facts — (V1) the SCOPE ASSERTION (request-level, BEFORE the embedding hop: the search runs under the verified tenant's scope, derived from G's own session validation and never asserted by the caller) and (V2) the CANDIDATE VISIBILITY PREDICATE (candidate-level, AFTER the ANN read: a candidate is admissible only if it is VISIBLE to the verified tenant — visibility is membership in the tenant's directory scope, `provider.tenant_visibility ⊇ tenant_id`, and is NOT ownership).** The family read the undefined phrase as `ranking.Policy` (the tenant-POLICY axis) and as cross-tenant admission; both readings are false of the tree and of the repo's own architecture docs, and the gate's seam changes shape accordingly (a decision-shaped seam carrying the request facts and the resolved scope, not `func SearchGate(ctx, tc) (Policy, error)`). | The two terms are distinct in the repo's own docs and the tree implements only one of them: "tenant visibility" is `provider.tenant_visibility ⊇ tenant_id` (`docs/architecture/consumer-discovery.md:96-99`, `:239`, `docs/architecture/search-pipeline.md:123`) and has **no** source in `apps/core` (`rg -n "tenant_visibility" apps/core` → exit 1, and `rg -n "TenantVisibility" apps/core` → exit 1); "tenant policy" is the org-level allow/deny lists (`docs/architecture/search-pipeline.md:164`, `:175`, `:214`) and is `ranking.Policy` (`apps/core/internal/ranking/stubs.go:104-112`), which is INERT (the composed handler never populates it — `rg -n "Policy" apps/core/internal/server/pipeline_wiring.go` → exit 1 — and the only non-empty construction in the tree is the fixture at `apps/core/internal/ranking/ranking_test.go:131`). Cross-tenant visibility is a legitimate DIRECTORY permission (`docs/architecture/rating-and-reviews.md:450`), so ownership-difference is not a violation and the inventory's row C9 premise is false. The order is load-bearing: V2 fires too late to skip the embedding round-trip and V1 is scope, not content, so neither substitutes for the other. | **Reading it as `ranking.Policy`** (rejected: a different concept with no source, a candidate filter rather than a request decision, running at Stage 7 after the embed hop, and an empty policy admits everything — binding the gate to it would ship a gate that cannot deny). **Reading it as cross-tenant admission** (rejected: forbidden by the marketplace model — a provider owned by another tenant and visible to the searcher's tenant is a legitimate result). **Leaving `:47` undefined** (rejected: the gate ticket then implements against a term the family reads two ways, and the two ways are both wrong). **Deferring the tenant-visibility half the way the role half was deferred** (rejected as unnecessary: V1 is a scope assertion the tree already derives, so it is implementable now — but the CANDIDATE-visibility half (V2) IS a build, named in M5 and gated on M3). |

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
| 2026-10-20 | user | ACCEPT (acceptance) | User accepted 2026-10-20: Amendment 1's **M3** — the rate-limit requirement — is accepted **as written** ("accept M3"). The M3 proposed replacement text is now operative: the discovery request path must carry a rate-limit control, and its placement is a security-relevant decision that requires security review. **Placement is not settled by this acceptance** — G remains the proposal (M5), N and the P hop remain under security review, and TKT-140 is the N-side candidate. M5's gap ticket is no longer conditional and is to be cut by the Supervisor at the P3 band. ADR-018b's `Status` was already `accepted` and is **unchanged** by this acceptance — no agent set it. |
| 2026-10-20 | architect (author) | DRAFT submitted — Amendment 2 | Amendment 2 (the "tenant visibility" definition, the C9 re-anchoring, the two named gaps) is submitted to `security` and `backend-lead` per this ADR's tags and its own review loop — the architect is this ADR's author and may not be the sole reviewer of it. Until the reviewers return and the user accepts M3, no implementation ticket may rely on M3's normative half; M1–M2 and M4 are facts and land with the amendment. |

`reviewed` requires an ACCEPT row here from each summoned reviewer; `accepted` is the user's decision alone.

---

## Amendment 1 — the rate-limit premise at `:49` is false: no rate limiter exists at N, and none on the discovery request path in any runtime (2026-10-20)

- **Appended by:** architect, 2026-10-20 · **Status of this ADR:** unchanged — `accepted` stands, and `accepted` is the user's decision alone (`docs/adr/README.md:13`). No agent set it, changed it, or reopened it here.
- **Method:** appended-only. The Decisions row dated 2026-10-19 at `:49` and the Decision-log row dated 2026-10-19 at `:113` are **reached by reference only** — named below, never rewritten. The house method for a superseded clause in an accepted ADR is the ADR-007 "Amendment 2026-10-04" and ADR-023 "Amendment 2026-10-02" precedent: append at EOF, reach the old text by reference, leave the old bytes standing.
- **One disclosed line shift.** A dated row was appended to the `## Decision log` table below the row dated 2026-10-19, so every line after `:116` moves down by one (the `## References` heading is `:119`; the `## Review record` table's user-acceptance row, dated 2026-10-20, is now `:141` — cite it by row date, not by line). **Every ADR-018b line anchor in use elsewhere in the repo is at or above `:116` and is therefore unaffected**: `:47`, `:48`, `:49`, `:53`, `:64`, `:83`, `:89`, `:96`, `:98` (the ADR-018b family tickets and `docs/sessions/2026-10-20.md`), plus `:113` and `:114` inside this file.
- **Trigger:** the [TKT-106u](../tickets/TKT-106u-authz-migration-verification.md) draft-ticket promotion pre-flight found that the clause's factual premise does not hold in the tree, and TKT-106u inherited it as fact — its Scope lists N's inventory as "session validation, tenant extraction, **rate limiting**, role checks, any route-level guards" (`:32`) and its mapping rule asserts "N's rate limiting stays in N (ADR-018b decision: 'rate-limit enforcement at N is preserved as a security control')" (`:49`). A gate ticket whose inventory certifies a control that does not exist would record a false premise as fact, so the ADR and the tree must be reconciled **before** the gate ticket is written.
- **Kind of change — two parts, and only one of them is mine to land:**
  1. **A fact correction** (M1–M2), effective on landing. The ADR's owner lane owns the ADR's content, and the premise is verifiably false of the tree.
  2. **A proposed normative change** (M3) — **PROPOSED, NOT DECIDED.** It converts a *preservation* clause into a *requirement*, which is a decision, and no agent may decide it (`docs/adr/README.md:13`). It takes effect only if the user accepts it. Until then, M4's factual consequences stand on their own.

### M1. What the tree actually contains (verified 2026-10-20)

**No rate limiter exists at N, none at P, and none anywhere on the discovery request path.** Every rate-limiting control in the three runtimes is in G, and every one of them guards a different surface from the discovery search path.

| Runtime | Control | Surface it guards | Enforced at | Code |
| ------- | ------- | ----------------- | ----------- | ---- |
| N — `apps/gateway` | **none** | — | — | `rg -in "rate.?limit\|throttle" apps/gateway/src -g '*.ts'` → **2 hits, both comments** (`apps/gateway/src/tenant-journey/jwt-hook.ts:12`, `apps/gateway/src/auth/dto.ts:317`); `grep -n "throttl" apps/gateway/package.json` → **exit 1** (no throttler dependency — the whole dependency list is `@nestjs/*` + `express` + grpc/protobuf); `rg -n "CanActivate\|UseGuards" apps/gateway/src` → **exit 1** (no route guards at all); `apps/gateway/src/audit/audit.controller.ts:34` — "The gateway authorizes nothing locally." |
| P — `apps/ai` | **none** | — | — | `rg -in "rate.?limit\|throttl\|semaphore" apps/ai --glob '*.py'` → **exit 1, 0 hits** |
| G — `apps/core` | `availability.CallerLimiter` — L1 caller tier (`Check`, `CheckAuthenticated`) and L2 caller×target tier (`checkTargetLimit`) | the **availability-query** HTTP surface `/api/v1/availability/*` — a different product surface from the discovery search path | G application service `availability.QueryService.Query` (`apps/core/internal/availability/query.go:372`); denial builder `rateLimited` at `:239-246`; ports at `apps/core/internal/availability/ports.go:333` (`RateLimitMetrics`) and `apps/core/internal/availability/audit.go:416-442` (`AsyncRateLimitMetrics`) | `apps/core/internal/availability/query.go:84-184`, `:239-256`, `:372`; `apps/core/internal/server/availability_handler.go:14-17`, `:25-39` |
| G — `apps/core` | `AnonymousIntakeLimiter` — source-IP-hash keyed, sustained + burst | the **anonymous enrollment intake** path (unauthenticated, no bearer) | gRPC edge | `apps/core/internal/server/anonymous_intake_limiter.go:72-107`, `:113` |
| G — `apps/core` | `server.RateLimiter` — fixed-window, in-memory, global + per-sub-fingerprint | the **record / blind-index** read+write surface | gRPC service methods (`:250`, `:256` on GetRecord; `:374`, `:380` on PutRecord) | `apps/core/internal/server/record_grpc.go:506-551`, `:250-260`, `:374-384` |
| G — `apps/core` | per-email issuance **cooldown** | **provisional enrollment** issuance | application service | `apps/core/internal/provisional/service.go:76` |

The rate-limit **primitives** the repo already owns are also G-side, not N-side: the `availability.Counter` port (`apps/core/internal/availability/counter.go:58`), its in-memory implementation (`:177-182`), the Valkey-backed adapter `cache.RateLimitCounter` (`apps/core/internal/cache/counter.go:30-71`), the fail-closed `cache.DisabledCounter` (`:86-99`), and the ADR-028 D1/D8 dimension grammar (L2 caller×target, named burst window, truthful `Retry-After`) that those types implement. `RateLimitMetrics` / `AsyncRateLimitMetrics` are a counter-reset **observation** (a metric), not enforcement.

**The discovery path specifically, in G and in N:**

- G's two discovery entrypoints — `SemanticRetrievalGRPCServer.Retrieve` (`apps/core/internal/server/semantic_retrieval_grpc.go:87`) and the composed `Search` handler (`apps/core/internal/server/pipeline_wiring.go:82`) — **hold no counter and charge none.**
- The composed discovery pipeline's Stage 5 seam is `schedule.Engine.Filter` (`apps/core/internal/pipeline/orchestrator.go:42-54`), **not** `availability.QueryService`. G's `CallerLimiter` is therefore not on the discovery path even inside G.
- N's discovery entrypoint `DiscoveryController.ranked` (`apps/gateway/src/discovery/discovery.controller.ts:75-109`) carries no guard, no interceptor and no limiter; the gateway's global middleware is the subdomain extractor and the tenant-context resolver (`apps/gateway/src/main.ts:25-37`), neither of which counts anything.

**Therefore: there is no rate limiting on the N→G discovery hop, and none on today's P→G discovery hop either.** The reorder `N→P→G→N` → `N→G→P→G→N` therefore **removes no rate-limit control** — there is none to remove — and adds none. The absence is **pre-existing**, not introduced by the reorder.

### M2. The clause at `:49`, and which parts survive

The Decisions row dated 2026-10-19 at `:49` ("The authz gate in G is the single authorization decision point for search") carries this sentence:

> "Rate-limit enforcement at N is **preserved as a security control** — N still rate-limits before the N→G call. Any future decision to move rate limiting from N to G is security-relevant and requires security review."

It has a factual half and a normative half, and they do not have the same fate.

**(a) The factual half — "N still rate-limits before the N→G call" — is FALSE.** This is the correction this amendment lands. The clause's premise does not hold at HEAD: there is no limiter, no throttler dependency, no guard and no counter client in `apps/gateway`. The gateway says so itself in the only two textual hits under it — "Rate limiting is OPEN config per ADR-017 (**no gateway limiter implemented here**)" (`apps/gateway/src/auth/dto.ts:317-318`) and "keep `GET /v1/slugs/{slug}/available` public (fail-fast UX per ADR-011) behind rate limiting. **Until then** this hook only extracts the bearer token" (`apps/gateway/src/tenant-journey/jwt-hook.ts:12-14`). The row's own stated rationale is therefore half-false: "N's auth boundary role is preserved — N authenticates and rate-limits, G authorizes" describes a limiter that does not exist. What N actually does on the discovery path is extract tenant identity (the tenant-context middleware resolves the slug through Core — `apps/gateway/src/main.ts:30-37`) and transcribe a caller subject from an unverified bearer (see M6); it does **not** rate-limit.

**(b) The normative half — "Rate-limit enforcement at N is preserved as a security control … any future decision to move rate limiting from N to G is security-relevant and requires security review" — does not survive as written, and it is not merely void either.** Its two halves have different fates:

- **(b1) "preserved as a security control"** — its predicate is empty. There is no enforcement at N to preserve, so the clause cannot stand as a preservation of anything.
- **(b2) "any future decision to move rate limiting from N to G is security-relevant and requires security review"** — vacuous as written (nothing can be moved out of N, because nothing is at N), but its **purpose is live** and must not be lost: it exists to make the placement of a rate-limit control on the search path a security-reviewed decision. That purpose is stated in the row's own reasoning ("Rate limiting at the edge (N) limits the rate at which an attacker can probe the authz gate; moving it to G without re-pointing N's rate limiting is a security regression") and it was raised by the `security` reviewer in round 1 — the Decision-log row dated 2026-10-19 at `:114` records it as "(4) rate-limit preservation flagged as security-relevant".

**Ruling.** (a) is false and is corrected here as a fact. (b) is **not** struck and **not** asserted as decided: its factual predicate fails, so its operative reading has to be re-founded on the truth of the tree, and the re-founding is a decision — M3 records it as PROPOSED for the user's acceptance.

**Rejected alternatives (each decided on the tree's facts, not on preference):**

1. **"(a) is false and (b) is void" — the clause is moot and is struck.** Rejected. Vacuity is not absence of concern: b2 exists to make the placement of a search-path rate-limit control a security-reviewed decision, and striking the sentence deletes the trigger for exactly the abuse case the reviewer named — "an attacker can probe the authz gate". The clause is corrected, not deleted; the trigger survives inside M3's proposed text.
2. **"(a) is false and (b) points at the wrong layer" — the rate limiting that exists in G is the control the clause means.** Rejected on the facts. G's rate limiting is `availability.CallerLimiter`, and it guards the availability-query surface (`/api/v1/availability/*`), not the discovery path; the composed discovery pipeline's Stage 5 is `schedule.Engine.Filter`, and neither G discovery entrypoint holds a counter. The reorder does not move that limiter, and that limiter does not guard the discovery authz gate. Re-pointing the clause there would make it true about an unrelated surface — laundering the defect, and leaving the discovery path exactly as uncovered as it is now.
3. **"(a) is false and (b) is a REQUIREMENT the tree does not meet" — the family must build a rate limit.** **This is the architect's recommendation**, recorded in M3 as PROPOSED, not decided. It is the only reading that keeps the clause's purpose (a rate-limit control on the search path, placed under security review) while stating the tree's truth (there is none today, so satisfying it is a build, not a preservation).
4. **Leave the clause as written and let TKT-106u inherit it.** Rejected: the gate's inventory would record a false control, and TKT-106u's mapping rule at `:49` would send the implementation to preserve a control that does not exist — the inventory would certify the very premise that is wrong.
5. **Edit `:49` in place.** Rejected: this ADR is cited by line number from the family tickets and from `docs/sessions/2026-10-20.md`, and the house method for a superseded clause in an accepted ADR is to reach it by reference only (ADR-007's "Amendment 2026-10-04", ADR-023's "Amendment 2026-10-02").

### M3. PROPOSED normative change — requires the user's acceptance

> **PROPOSED — NOT DECIDED.** No agent may decide this. `accepted` is the user's decision alone (`docs/adr/README.md:13`). This amendment does not change the ADR's status, does not assert the text below as decided, and does not by itself unblock or block any implementation ticket.

**Proposed replacement for the rate-limit sentence at `:49`** — effective only on the user's acceptance:

> **The discovery request path must carry a rate-limit control, and its placement is a security-relevant decision that requires security review.** As of 2026-10-20 there is **no rate limiter at N**, none at P, and none on the discovery path in any runtime; the rate limiting that exists in G guards other surfaces. The reorder therefore removes no control — the absence is pre-existing, not introduced by `N→G→P→G→N`. Building the control is new work, not the preservation of an existing one; it is proposed for G (M5), where the `Counter` port, the Valkey adapter and ADR-028's dimension grammar already live, and where the identity a counter needs is independently verified per `module-subsystem.md:69`. Any decision to place, move or remove that control — at N, at G, or on the P hop — is security-relevant and requires security review before it is built.

**Why the evidence is a fact and the requirement is a decision.** The sentence it replaces asserts a *preservation* of an existing control; the proposed sentence asserts a *requirement* to build one. The evidence (M1) is a fact and is landed by the ADR's owner lane. The requirement is new normative content inside an accepted ADR, so it is recorded as a proposal for the user and is not asserted as decided.

**What is true and operative today, with or without the user's acceptance:** the discovery request path carries no rate-limit control, and no ADR-018b implementation ticket may assume otherwise.

### M4. Consequence for the ADR-018b family (effective on landing — factual, not gated on M3)

- **[TKT-106u](../tickets/TKT-106u-authz-migration-verification.md) — the N-side inventory row reads `NOT PRESENT TODAY`.** The gate's inventory must carry a rate-limit row whose verdict is *no rate limiter at N*, with M1's citations, and the G-side inventory must record that the discovery path holds no rate-limit control; `availability.CallerLimiter` belongs in the inventory only as a *not-on-this-path* note. TKT-106u's mapping rule at `:49` ("N's rate limiting stays in N") is **superseded by this amendment**: the replacement mapping rule is "no rate-limit control exists at N or on the discovery path; a search-path rate limit, if built (M3), is new work and is not a preserved one".
- **[TKT-106y](../tickets/TKT-106y-adr018b-g-side-reorder.md) repeats the false premise in its own scope** ("Rate-limit enforcement stays at `N`", `:63`). That is the owning lane's file to correct; this amendment does not touch `docs/tickets/**`.
- **The reorder is not blocked.** ADR-018b's topology decisions stand unchanged: `N→G→P→G→N`, the G authz gate before P, the generic caller-visible deny reason, the gRPC deadline on the new hop, the deny-path telemetry. The reorder removes no rate-limit control, so nothing it needs is missing.
- **The gap is pre-existing.** The discovery path had no rate limiter before the reorder and has none after it. This amendment records the truth; it does not create a regression, and it does not open a new exposure.

### M5. The gap, its owner, and the proposed ticket (NOT cut — the Supervisor cuts tickets and owns the index)

**If the user accepts M3**, the gap is: *the discovery request path has no rate-limit control in any runtime.*

- **Owning lane:** `backend-lead`, with `security`. `backend-lead` owns the v1 request-path shape and the G-side implementation (this ADR's Audience section); `security` owns the placement ruling, because the clause's own trigger makes placement a security-reviewed decision.
- **It does not belong in an existing family ticket.** TKT-106y (the G-side reorder) is the reorder's implementation slice; adding a limiter there would couple the reorder's close to a control the reorder does not need, and would drag in a threshold decision that is not ratified for this surface. TKT-106v is telemetry, not enforcement. TKT-106u is the gate — it records the gap, it does not build it. **Its own ticket.**
- **Proposed placement: G, not N.** (i) The repo's rate-limit primitive and contract live in G — the `availability.Counter` port, the Valkey adapter, ADR-028's dimension grammar — so G is where a counter already exists; the gateway has no counter client, no Valkey dependency and no limiter of any kind. (ii) After the reorder G is the first server-side stage, so a G-side charge bounds both the authz-gate probing *and* the P embedding round-trip — the cost the ADR's own gate rationale is about. (iii) A G-side charge can key on *independently verified* identity (`module-subsystem.md:69`), whereas an N-side charge would key on a bearer the gateway does not verify (M6). **The placement is the security reviewer's to confirm** — this is a recommendation, and M3 makes it a security-reviewed decision by construction.
- **Proposed ticket** — id, title, type, priority and pass bars below are a **proposal**; the Supervisor cuts the ticket and mirrors it in `docs/tickets/README.md`:

| Field | Proposed value |
| ----- | -------------- |
| Id | **TKT-106aa** — the ADR-018b family's next lettered child under parent [TKT-106](../tickets/TKT-106-search-pipeline-implementation.md); the family runs `TKT-106a`…`TKT-106z` today. A top-level id (e.g. `TKT-281`) is the alternative if the Supervisor prefers the gap to sit outside the family map; the Supervisor decides, not this lane. |
| Title | Discovery-path rate limit — a rate-limit control on the `N→G→P→G→N` search path, charged in G against the `availability.Counter` port |
| Type | `feature` (it builds a control that does not exist) |
| Priority | **P4** — "live security/crypto hardening with no current exposure": a ruled control that is unenforced, with no live exposure and no data at risk (the priority table in `docs/tickets/README.md`). Not P0/P1 (no breach; no wrong answer to a real caller) and **not P3**, because P3 presumes the repo "has decided (accepted ADR, user directive, ratified product number) and this ticket builds it" — the requirement here is M3, which is proposed, not accepted. **If the user declines M3, this ticket is void and must not be cut.** |
| Owner | `backend-lead`, with `security` |
| Tags | `backend`, `security`, `architecture` |

**Proposed acceptance criteria (command-based pass bars; the implementer pastes the output at close):**

- **AC1 — the discovery path charges a counter, and the charge lands before P is dialed.** Pass bar: `cd apps/core && go test ./internal/server/ -run TestDiscoveryPathRateLimitChargedBeforeEmbed -v` → exit 0, and the test output shows the over-limit request returning `RATE_LIMITED` with the embed client invoked **0** times.
- **AC2 — the charge uses the existing `availability.Counter` port and ADR-028's dimension grammar** (L2 caller×target, named burst window, truthful `Retry-After`). Pass bar: `cd apps/core && go test ./internal/availability/ -run TestDiscoveryRateLimitDimensions -v` → exit 0.
- **AC3 — fail-closed and oracle-free.** Pass bar: `cd apps/core && go test ./internal/availability/ -run TestDiscoveryRateLimitUnavailableFailsClosed -v` → exit 0, with the output showing a counter error or an unarmed reset denying as `RATE_LIMIT_UNAVAILABLE` (never as over-limit) and a caller-visible reason that does not distinguish the denial cause.

**Not cut here.** This lane does not create tickets, does not touch `docs/tickets/**`, and does not touch the ticket index. If the ticket is cut it starts at `draft` and must clear the TKT-258 promotion pre-flight (two read-only lanes, max 10 passes) before any dev lane is dispatched against it.

### M6. Adjacent observation — flagged, NOT ruled here

The same sentence at `:49` also asserts that "N still validates the session and extracts tenant identity (the auth boundary is unchanged — ADR-018 D3)". At HEAD, N does **not** validate the session on the discovery path: `readCallerSubject` is documented in its own header as "TRANSCRIPTION, NOT VERIFICATION" (`apps/gateway/src/tenant-journey/jwt-hook.ts:91`), and the same file records that "no gateway auth pattern exists yet — there is no JWT middleware, guard, or session reader anywhere under `apps/gateway/src`" (`:6-8`); `apps/gateway/src/audit/audit.controller.ts:34` adds "The gateway authorizes nothing locally."

**This is flagged, not ruled.** It does not change M2's disposition — both controls the rate-limit sentence names are absent at N — and it is not this lane's call: it belongs to TKT-106u's N-side inventory (AC1) and to the `security` review of the family. It is recorded here because a rate-limit control keyed on identity inherits the identity question, and because a reader who trusts `:49`'s session claim will mis-plan the counter's key.

### M7. Verification (commands and their real output, 2026-10-20)

```
$ rg -in "rate.?limit|throttle" apps/gateway/src -g '*.ts'
apps/gateway/src/auth/dto.ts:317: * optional `invite_token` capability passes through opaquely. Rate limiting
apps/gateway/src/tenant-journey/jwt-hook.ts:12: * (fail-fast UX per ADR-011) behind rate limiting. Until then this hook only

$ grep -n "throttl" apps/gateway/package.json
(exit 1 — no match; no throttler dependency)

$ rg -n "CanActivate|UseGuards" apps/gateway/src
(exit 1 — no match; no route guards)

$ rg -in "rate.?limit|throttl|semaphore" apps/ai --glob '*.py'
(exit 1 — no match; 0 hits in P)

$ grep -rn "RATE_LIMITED" apps/core --include="*.go" | grep -v _test
apps/core/internal/availability/query.go:242:		Code:       "RATE_LIMITED",
apps/core/internal/server/anonymous_intake_limiter.go:113:	action, outcome, reason := "enrollment.intake.rate_limited", "rate-limited", "RATE_LIMITED"
```

The full-gateway sweep (`rg -in "rate.?limit|throttl" apps/gateway --glob '!node_modules' --glob '!dist'`) returns the same two comment hits and nothing else — the two lines above are the whole of the gateway's rate-limiting surface, in prose.

**Gate output at the time of this amendment** (read-only gates; the doc-integrity gate's REGRESSION findings are two pre-existing foreign ones — the un-indexed `TKT-280` ticket and the decision-log gate's `TKT-106n:110` / `TKT-265:78` — and none of them names ADR-018b):

```
$ node scripts/gate-doc-integrity.mjs --quiet
  L2     index-row-resolves-and-no-orphan-ticket (C4 C5 C6 C13 C15 C16)  376 index rows           753      2           0           0         0        YES
  [L2/C4] docs/tickets/TKT-280-coturn-infra-only-deploy.md:1 — ticket file has no row in docs/tickets/README.md
  [L2/C6] docs/tickets/TKT-280-coturn-infra-only-deploy.md:1 — ticket file is orphaned
TOTALS  REGRESSION=2  HISTORICAL-DISCLOSED=260  PLACEHOLDER=1  UNDATED=0
VERDICT: FAIL — 2 REGRESSION-class finding(s).
EXIT:1
```

```
$ node scripts/gate-decision-log-table.mjs
Decision-log table gate — 17 finding(s), 2 REGRESSION
  ... (no finding names ADR-018b)
VERDICT: FAIL
EXIT:1
```

```
$ node scripts/gate-session-stamp-order.mjs
TOTAL: 1062 stamps across 47 file(s), 0 violation(s)
VERDICT: PASS — all session stamps are in chronological order.
EXIT:0

$ node scripts/gate-session-stamp-future.mjs
TOTALS AHEAD=0 COMPARABLE=1061 EXEMPT_EST=0 EXEMPT_OTHER_OFFSET=1
VERDICT: PASS
EXIT:0
```

### M8. The user's acceptance of M3 (2026-10-20)

- **Appended by:** architect, 2026-10-20 · **Status of this ADR:** unchanged — `accepted` stands, and no agent set it, changed it, or reopened it here. This section records the user's acceptance **of M3**; it is not a status change.
- **Method:** appended-only, the same method as Amendment 1. **M3's text is not edited** — it stands as the record of what was proposed and of what was accepted; its "**PROPOSED — NOT DECIDED**" banner is superseded **at its line** by this section. The Decisions row dated 2026-10-19 at `:49` and the Decision-log row dated 2026-10-20 are **reached by reference only**.

**The acceptance.** On 2026-10-20 the user instructed, verbatim: **"accept M3"**. M3 is Amendment 1's normative half — the single proposed replacement text for the rate-limit sentence at `:49`. The instruction accepts M3 **as it is currently written**; nothing in M3's text was amended before the acceptance, and nothing in it is amended by this record.

**What it does — the requirement is operative.** M3's own text says the replacement is "effective only on the user's acceptance"; that condition is met. The requirement is now a **standing decision of this ADR**:

> **The discovery request path must carry a rate-limit control, and its placement is a security-relevant decision that requires security review.** As of 2026-10-20 there is **no rate limiter at N**, none at P, and none on the discovery path in any runtime; the rate limiting that exists in G guards other surfaces. The reorder therefore removes no control — the absence is pre-existing, not introduced by `N→G→P→G→N`. Building the control is new work, not the preservation of an existing one; it is proposed for G (M5), where the `Counter` port, the Valkey adapter and ADR-028's dimension grammar already live, and where the identity a counter needs is independently verified per `module-subsystem.md:69`. Any decision to place, move or remove that control — at N, at G, or on the P hop — is security-relevant and requires security review before it is built.

(The block above is M3's text, reproduced here so a reader does not have to reconstruct the accepted wording out of the proposal's framing. M3's own section remains the authoritative copy.)

**What it does not do — it does not settle the placement.** The accepted text's closing sentence — "Any decision to place, move or remove that control — at N, at G, or on the P hop — is security-relevant and requires security review before it is built" — is part of what was accepted.

- **G is the proposal, not the outcome.** M5's recommendation (G, where the `Counter` port, the Valkey adapter and ADR-028's dimension grammar already live, and where the identity a counter needs is independently verified) is the reviewer's starting point; the security review confirms or changes it.
- **The two-layer shape remains open.** An edge layer at N plus an enforcement layer at G is not excluded — the accepted text names N and G as separate placement options and puts them under review, so a two-layer answer is one of the shapes the reviewer may return. It is a question for the review, not a settled outcome.
- **TKT-140 is the N-side candidate.** [TKT-140](../tickets/TKT-140-resilience-all-runtimes.md) Phase 2 step 5 is "Rate limiting: middleware for HTTP request throttling" — a **gateway-wide** middleware, so it would cover the discovery path **by construction** rather than by an ADR-018b-specific build. That is a fact about the candidate, recorded so the reviewer has it; it is **not** a placement ruling. Whether that limiter can carry the discovery path's needs — a verified identity to key on (M6's transcription-not-verification finding), ADR-028's dimension grammar, a truthful `Retry-After`, a fail-closed posture — is the reviewer's question.

**The absence stays pre-existing, and the reorder stays unblocked.** M1's measurement is undisturbed by the acceptance: there is no rate limiter at N, none at P, and none on the discovery path in any runtime. The reorder `N→P→G→N` → `N→G→P→G→N` therefore **removes no control** — there is none to remove — and the acceptance changes no topology decision, no authz-gate decision, no deny-response decision and no deadline decision. The absence is **pre-existing**, not introduced by the reorder (M1, M4). Building the control is **new work**, gated on the security review — not on the reorder.

**M5's gap ticket is no longer conditional.** M5's Priority row carried: "**If the user declines M3, this ticket is void and must not be cut.**" That condition is **discharged** — the user did not decline M3 — so the sentence no longer applies, and M5's ticket (id `TKT-106aa`; a top-level id remains the Supervisor's alternative) is **to be cut by the Supervisor**, which cuts tickets and owns the index. **This lane does not cut it**, does not touch `docs/tickets/**`, and does not mirror it in `docs/tickets/README.md`.

**The band consequence — the band follows the decision, not the reverse.** M5 ruled the gap ticket **not P3**, on the ground that "P3 presumes the repo 'has decided (accepted ADR, user directive, ratified product number) and this ticket builds it'" (`docs/tickets/README.md:40`) while the requirement was M3, which was then **proposed, not accepted** — so P3's presumption failed and M5 fell back to P4. That condition is now **satisfied**: the repo has decided, by the user's own acceptance of M3, and this ticket builds the decided requirement. **P3 is therefore the fitting band**, and M5's P4 is superseded at its line. The band is a **consequence** of the decision, not a cause of it: the acceptance did not pick a band to justify a decision — it decided the requirement, and the band then follows from the decision. (P4's own text is "a ruled control … that exists and is unenforced"; no control exists, so P4's predicate never became true — it was the *requirement* that was undecided, and only that.) The band does not soften the placement review: the control is still unbuilt, and its placement is still a security-reviewed decision.

**Disclosed line shift.** Two dated rows were appended to tables in this file, so lines below the insertion points move: the `## Decision log` row appended after the row dated 2026-10-20 (now `:118`) pushes every line below it down by one, and the `## Review record` row appended after the user-acceptance row pushes everything below that down by one more. Net: **the `## References` heading moves `:119` → `:120`**, and **the Review record's user-acceptance row, dated 2026-10-20, moves `:141` → `:142`** (the new acceptance row is `:143`) — cite it by **row date**, not by line. **Every ADR-018b line anchor in use elsewhere in the repo sits at or above `:114` and is therefore unaffected**: `:9`, `:47`, `:48`, `:49`, `:53`, `:64`, `:81`, `:83`, `:89`, `:96`, `:98` (the ADR-018b family tickets and `docs/sessions/2026-10-20.md`), plus `:113` and `:114` inside this file. One cross-file citation into a moved line is stale and stays stale: `docs/tickets/TKT-106t-grpc-contract-reorder.md:582` cites this file's `:140` for the Review record's user-acceptance row — that row was already at `:141` after Amendment 1 (so the citation was already off by one) and is now `:142`. It is a ticket file; this lane does not touch it; the robust form is the row date.

**Verification (read-only gates, 2026-10-20).** `node scripts/gate-doc-integrity.mjs --quiet` → `TOTALS REGRESSION=2 HISTORICAL-DISCLOSED=260 PLACEHOLDER=1 UNDATED=0` / `VERDICT: FAIL — 2 REGRESSION-class finding(s)` — **both REGRESSIONs are foreign to this ADR**: `docs/tickets/TKT-280-coturn-infra-only-deploy.md:1` (un-indexed ticket, `[L2/C4]`; orphaned, `[L2/C6]`). `node scripts/gate-decision-log-table.mjs` → `17 finding(s), 2 REGRESSION`, the two being `docs/tickets/TKT-106n-provider-embeddings-ingest-writer.md:110` and `docs/tickets/TKT-265-heading-one-per-line-gate.md:78` — **no finding names ADR-018b**. `node scripts/gate-session-stamp-order.mjs` → `VERDICT: PASS` (1063 stamps, 0 violations); `node scripts/gate-session-stamp-future.mjs` → `VERDICT: PASS` (AHEAD=0). **Neither shipped gate scans `docs/adr/`**, so this file's own new decision-log row was verified directly against the gate's own escape-aware `splitRow` logic (copied verbatim from `scripts/gate-doc-integrity.mjs`) — 4 escape-aware cells against a 4-cell header, contiguous with the table, no unescaped `|` in any cell.

---

## Amendment 2 — the "tenant visibility" half of `:47` is undefined, and the family read it as two things it is not (2026-10-20)

- **Appended by:** architect, 2026-10-20 · **Status of this ADR:** unchanged — `accepted` stands, and `accepted` is the user's decision alone (`docs/adr/README.md:13`). No agent set it, changed it, or reopened it here.
- **Method:** appended-only, the same method as Amendment 1. The Decisions row dated 2026-10-19 at `:47` is **reached by reference only** — named below, never rewritten. The house method for a superseded clause in an accepted ADR is the ADR-007 "Amendment 2026-10-04" and ADR-023 "Amendment 2026-10-02" precedent: append at EOF, reach the old text by reference, leave the old bytes standing.
- **Trigger:** the [TKT-106y](../tickets/TKT-106y-adr018b-g-side-reorder.md) promotion pre-flight found that the tenant-visibility half of the gate's decision cannot be implemented as the family had read it, and that the gate ticket's own negative test rests on a premise the marketplace model contradicts. The clause at `:47` says the gate decides "whether the specific search is permitted (role perms, tenant visibility)" and defines neither term. Two readings were tried on the tree — the tree's only tenant-scoped policy mechanism (`ranking.Policy`), and cross-tenant admission — and **both are false**: the first is a different concept with no source, the second is forbidden by the repo's own marketplace model. A gate ticket cannot be implemented against an undefined term, and an implementation that binds the gate to an allow/deny-list filter that no source populates would ship a gate that cannot deny.
- **Kind of change — two parts, and only one of them is mine to land:**
  1. **A fact correction** (M1–M2), effective on landing. The ADR's owner lane owns the ADR's content, and the two readings the family tried are verifiable false of the tree and of the repo's architecture docs.
  2. **A proposed normative addition** (M3) — **PROPOSED, NOT DECIDED.** It states what the gate's tenant-visibility duty IS, and it names two builds the tree does not have. That is a decision, and no agent may decide it (`docs/adr/README.md:13`). It takes effect only if the user accepts it. Until then, M1–M2 and M4 stand on their own.

### M1. What the tree and the repo's docs actually say (verified 2026-10-20)

**M1.1 — "tenant visibility" and "tenant policy" are TWO DIFFERENT TERMS in this repo, and the family read one for the other.**

| Term | Meaning, as the repo's own docs define it | Where the code is |
| ---- | -------------------------------------------- | ---------------- |
| **tenant visibility** | a candidate is visible to the searcher's tenant when the provider's visibility scope contains that tenant — `provider.tenant_visibility ⊇ tenant_id` | **NOWHERE.** `rg -n "tenant_visibility" apps/core` → **exit 1**, and `rg -n "TenantVisibility" apps/core` → **exit 1** (0 hits each — the two commands are named separately on purpose: a single alternation pattern is misread by a raw shell reader). No visibility column, no visibility table, no loader, no store. |
| **tenant policy** | the org-level provider allow/deny lists plus white-label weighting — a rubric AXIS and a final re-ranker, not an authorization predicate | `ranking.Policy` (`apps/core/internal/ranking/stubs.go:104-112`), the `tenant_policy` rubric axis (`apps/core/internal/ranking/weights.go:36`), the `tenant_policy_filter` layer (`apps/core/internal/ranking/ranking.go:18`), applied as Layer 4 at `apps/core/internal/ranking/ranking.go:345` |

The docs are explicit and use the two terms consistently: **visibility** — `docs/architecture/consumer-discovery.md:96-99` ("pre-filter: `provider.tenant_visibility ⊇ tenant_id`"; Stage 2 adds "pre-filter: `slot.tenant_visibility ⊇ tenant_id`"), `docs/architecture/search-pipeline.md:123` ("Pre-filter by `provider.tenant_visibility ⊇ tenant_id`"), `docs/architecture/consumer-discovery.md:239` ("Provider-side joins must filter on `provider.tenant_visibility ⊇ tenant_id` — without this, a past-booking record that references a provider in a different tenant leaks both the consumer's history and the other tenant's existence"). **policy** — `docs/architecture/search-pipeline.md:164`, `:175`, `:214` and `docs/architecture/consumer-discovery.md:168`, `:257` ("tenant policy (org-level allow/deny lists, white-label weighting)").

**M1.2 — Cross-tenant visibility is LEGITIMATE, and the ownership-difference rule is forbidden by the repo's own model.** `docs/architecture/rating-and-reviews.md:450`: "A rating from tenancy A MUST NOT rank provider P for a consumer in tenancy B, even where `P.tenant_visibility ⊇ tenant_id` makes P visible there. **Cross-tenant visibility is a _directory_ permission, not a _reputation_ permission.**" A provider owned by tenant B and visible to tenant A is a legitimate candidate in tenant A's search results. A gate that denies a candidate because its owning tenant differs from the searcher's tenant is therefore not enforcing the marketplace model — it is forbidding it.

**M1.3 — The candidate shape carries no visibility fact, so no candidate-level predicate is evaluable on the composed path.** `searchv1.Candidate` (`proto/csprng/search/v1/search.proto:158-167`) is exactly three fields — `provider_id`, `score`, `display_name`. There is no owning-tenant field and no visibility field, so "is this candidate visible to my tenant?" cannot be answered from a candidate on this path.

**M1.4 — `ranking.Policy` is inert, and it is a filter rather than a decision.** `rg -n "Policy" apps/core/internal/server/pipeline_wiring.go` → **exit 1** (no hit — the composed handler never populates `pipeline.Request.Policy`). The ONLY construction of a non-empty `ranking.Policy` in the whole tree is a unit-test fixture (`apps/core/internal/ranking/ranking_test.go:131`); there is no policy table, no loader and no store (`rg -n "provider_policy\|tenant_policy\|org_policy\|search_policy" apps/core --glob '*.go'` → only the two ranking-internal identifiers above). **An empty policy admits everything** (`TenantPolicyFilter` applies the deny list, and applies the allow list only when it is non-empty — `apps/core/internal/ranking/stubs.go:117-131`), so a gate that "populates `Policy` from the verified tenant context" would populate an empty policy and decide nothing.

**M1.5 — The tree's tenant predicate is the scoped READ, and the scope is DERIVED from the verified tenant id.** The composed handler reads the tenant only from the verified context (`apps/core/internal/server/pipeline_wiring.go:91-102`); the orchestrator composes Stage 4's `TenantId` from the same context (`apps/core/internal/pipeline/orchestrator.go:222-226`, `:260-266`); the ANN query runs inside the tenant-scoped store (`apps/core/internal/server/semantic_retrieval_grpc.go:126`, `:138-160`); and the production opener resolves the tenant id through the tenant directory to that tenant's own schema, failing closed when it cannot (`apps/core/internal/server/server.go:953-977`).

**M1.6 — The cross-tenant directory case is itself unbuilt.** An independent provider lives in its own `ind_{provider_id}` schema (`docs/architecture/independent-provider-model.md:22-24`), and the gap table records that no built path mints it (`docs/architecture/independent-provider-model.md:58`, P0). `providers` and `provider_embeddings` are TENANT-scoped models (`apps/core/internal/models/tenant.go:334-362`).

### M2. The clause at `:47`, and which parts survive

The Decisions row dated 2026-10-19 at `:47` makes G "the single authorization decision point for search" and says the gate "decides whether the specific search is permitted (role perms, tenant visibility)". It defines neither term, and the family supplied two readings — both now false.

**(a) "role perms" — DEFERRED, and this amendment does not disturb that.** The authz matrix's action list is TEN actions (`apps/core/internal/authz/matrix.go:113-154`) and none of them is a search or discovery permission, so `authz.Permission(role, action)` cannot express one. The role half is a control this ADR newly introduced, and the deferral regresses nothing because the path has no search authorization decision today. It stays deferred to the named architect+product follow-up recorded by [TKT-106y](../tickets/TKT-106y-adr018b-g-side-reorder.md).

**(b) "tenant visibility" — as an undefined phrase it was read two ways, and both readings are false of the tree:**

- **Read as the tree's only tenant-scoped policy mechanism (`ranking.Policy`) — REJECTED on three independent grounds.** (i) It is a different concept: the allow/deny lists are the tenant-POLICY axis (M1.1), not the visibility predicate. (ii) It is a candidate FILTER, not a request decision, and it runs at Stage 7 (`apps/core/internal/ranking/ranking.go:345`) — after the embedding round-trip, so it cannot be the gate that ADR-018b:15 requires to fire before the embedding work. (iii) It has no source (M1.4), and an empty policy admits everything, so binding the gate to it would ship a gate labelled as an authorization decision that cannot deny.
- **Read as cross-tenant admission — "the candidate's owning tenant differs from the searcher's tenant, therefore deny" — REJECTED.** The marketplace model treats cross-tenant visibility as a legitimate DIRECTORY permission (M1.2). A candidate owned by tenant B and visible to tenant A is a legitimate result. The TKT-106u inventory's row C9 input ("a request whose tenant-visibility predicate would admit a row owned by tenant B") states the opposite, and that premise is false.

**Ruling (architect, 2026-10-20).** **"Tenant visibility" means the verified tenant's VISIBILITY SCOPE for the search — the set of records that tenant may see — and it resolves into TWO ordered facts:**

- **(V1) The SCOPE ASSERTION — request-level, BEFORE the embedding hop.** The search runs under the verified tenant's scope; the scope is DERIVED from G's own session validation and is never asserted by the caller. A search whose scope is anything other than the verified tenant's scope is denied before the embed hop.
- **(V2) The CANDIDATE VISIBILITY PREDICATE — candidate-level, AFTER the ANN read.** A candidate is admissible only if it is VISIBLE to the verified tenant — visibility is membership in the tenant's directory scope (`provider.tenant_visibility ⊇ tenant_id`), and NOT ownership. A candidate owned by another tenant is admissible when it is visible to the searcher's tenant.

**The order is load-bearing: V1 first, then V2.** Neither substitutes for the other. V2 fires too late to skip the embedding round-trip (`:15`) and cannot be a pre-embed gate; V1 is scope, not content, and admits no candidate by itself. The gate proper is V1; V2 is the candidate-level half, and in this tree V2 is enforced structurally by the tenant-scoped read (the inventory's row C10) because the visibility scope itself does not exist (M1.1, M1.3, M1.6).

**What is true of the tree today, with or without M3's acceptance:** V1's enforcement is structural and by derivation (M1.5); the gate's own contribution is to ASSERT it and to deny before the embed hop when the scope it is handed is not the verified tenant's. V2's enforcement for the candidates the scoped read returns is that same scoped read (row C10); the visibility SOURCE does not exist, so the cross-tenant directory case is unbuilt. `ranking.Policy` is the tenant-POLICY axis and is neither V1 nor V2.

### M3. PROPOSED normative addition — requires the user's acceptance

> **PROPOSED — NOT DECIDED.** No agent may decide this. `accepted` is the user's decision alone (`docs/adr/README.md:13`). This amendment does not change the ADR's status, does not assert the text below as decided, and does not by itself unblock or block any implementation ticket.

**Proposed replacement for the parenthetical at `:47`** — effective only on the user's acceptance:

> **The authz gate in G decides whether the specific search is permitted, on two axes. (i) ROLE PERMISSIONS — DEFERRED: this ADR introduced a search permission the authz matrix does not carry (`apps/core/internal/authz/matrix.go:113-154`); it is a named architect+product follow-up, and the deferral regresses nothing, because the search path has no authorization decision today. (ii) TENANT VISIBILITY — the verified tenant's visibility scope for the search, resolved into two ordered facts: the SCOPE ASSERTION (the search runs under the verified tenant's scope, derived from G's own session validation and never asserted by the caller; a search whose scope is not the verified tenant's scope is denied before the embedding hop) and the CANDIDATE VISIBILITY PREDICATE (a candidate is admissible only if it is VISIBLE to the verified tenant — visibility is membership in the tenant's directory scope, `provider.tenant_visibility ⊇ tenant_id`, and is NOT ownership: a candidate owned by another tenant is admissible when it is visible to the searcher's tenant). As of 2026-10-20 the tree enforces the scope structurally (the tenant-scoped store and the per-read `tenant_id` predicates) and holds NO visibility source, so the candidate-visibility predicate is a BUILD and not a preservation; the org-level provider allow/deny lists (`ranking.Policy`) are the tenant-POLICY axis of the ranking stage, are not the visibility predicate, and are not the gate's mechanism.**

**Why the evidence is a fact and the requirement is a decision.** The two readings the family tried are facts, and M1–M2 land them. The sentence proposed above states a duty and names two builds the tree does not have, which is new normative content inside an accepted ADR, so it is recorded as a proposal for the user and is not asserted as decided.

**What is true and operative today, with or without the user's acceptance:** the gate's tenant-visibility duty is the scope assertion (V1) and the candidate-visibility predicate (V2); the tree enforces the scope structurally and holds no visibility source; `ranking.Policy` is the tenant-POLICY axis and is not the gate's mechanism; and no ADR-018b implementation ticket may bind the gate to the allow/deny lists.

### M4. Consequence for the ADR-018b family (effective on landing — factual, not gated on M3)

- **[TKT-106y](../tickets/TKT-106y-adr018b-g-side-reorder.md) must NOT bind the gate to `ranking.TenantPolicyFilter`.** Its decision-log row dated 2026-10-20 ("THE AUTHZ GATE BINDS TO `ranking.TenantPolicyFilter` … that population IS the gate's own decision") is **superseded by reference**: the mechanism it binds is the tenant-POLICY axis, it has no source, it runs after the embedding hop, and an empty policy admits everything — so populating it from the verified tenant context would ship a gate that cannot deny. The gate's seam changes shape accordingly: a decision-shaped seam that carries the request facts ADR-018b:49 names ("the specific search") and the scope the search will run under, instead of `func SearchGate(ctx context.Context, tc authz.TenantContext) (Policy, error)`.
- **The TKT-106u inventory artefact's row C9 is re-anchored.** Its input premise — a row owned by tenant B as a violation — is false (M1.2), so its negative test is re-anchored onto the scope assertion (V1), and the artefact records the re-anchoring and its date. **Row C10 is unchanged** and, under this amendment, carries the candidate-visibility enforcement that exists today (the scoped read).
- **The reorder is not blocked.** ADR-018b's topology decisions stand unchanged: `N→G→P→G→N`, the G authz gate before P, the generic caller-visible deny reason, the G→P deadline, the deny-path telemetry. The gate's tenant-visibility half is a scope assertion the tree already derives, so nothing the reorder needs is missing.
- **The gaps are pre-existing.** The tree had no visibility source before the reorder and has none after it; the cross-tenant directory case is unbuilt (M1.6). This amendment records the truth; it creates no regression and opens no new exposure.
- **The deny-reason uniformity is unaffected.** ADR-018b:47's single opaque caller-visible reason applies to every denial the gate makes, including a scope-assertion denial, exactly as it applies to a role denial.

### M5. The two gaps, their owners, and the proposed tickets (NOT cut — the Supervisor cuts tickets and owns the index)

**Gap 1 — the candidate-visibility SOURCE.** The tree has no visibility scope, so the cross-tenant directory case cannot be built, and a candidate-level predicate has nothing to read.

- **Owning lane:** `architect`, with `product` (what "visible to this tenant" means as a product rule — a directory listing, a marketplace listing, a per-vertical rule) and `backend-lead` (the construction). The docs already fix the SHAPE of the construction — it is a **pre-filter in the read**, never a post-filter: `docs/architecture/consumer-discovery.md:179` ("Vector index: per-tenant schema or tenant-partitioned with pre-filter, never shared with post-filter") and `docs/architecture/search-pipeline.md:123` ("Pre-filter by `provider.tenant_visibility ⊇ tenant_id`"). The implementation must also carry the fact onto the candidate (M1.3) or apply the predicate at the SQL level.
- **Proposed ticket** — id, title, type, priority and pass bars are a **proposal**; the Supervisor cuts it and mirrors it in `docs/tickets/README.md`: a family child under parent [TKT-106](../tickets/TKT-106-search-pipeline-implementation.md) (the family runs `TKT-106a`…`TKT-106z` today, so `TKT-106ab` is the next free letter), title "Directory visibility — the tenant-visibility scope and its pre-filter in the search read", type `feature`, priority **P4** ("a ruled control that is unbuilt, with no live exposure"), owner `architect` with `product` and `backend-lead`, tags `backend`, `architecture`, `security`. **If the user declines M3, this ticket is void and must not be cut** — the same conditional Amendment 1's M5 carried.

**Gap 2 — the tenant-POLICY axis source.** `ranking.Policy` is landed, inert and unpopulated; its allow/deny lists have no table, no loader, no store and no writer, and the product meaning of an org-level provider allow/deny list (who edits it, in which surface, and what an EMPTY list means — "no restriction", or "nothing allowed"?) is undecided.

- **Owning lane:** `architect` with `product` (the meaning and the empty-list semantics), and `backend-lead` for the storage. **This gap is NOT gated on M3** — it is the policy axis's own gap, independent of the gate, and it is the reason `ranking.Policy` stays inert rather than being bound to anything.
- **Proposed ticket** — a proposal, for the Supervisor to cut: a family child (`TKT-106ac` is the next free letter after Gap 1), title "Tenant policy axis — the org-level provider allow/deny list, its source and its empty-list semantics", type `feature`, priority **P4**, owner `architect` with `product` and `backend-lead`, tags `backend`, `architecture`.

**Not cut here.** This lane does not create tickets, does not touch `docs/tickets/**`, and does not touch the ticket index.

### M6. Verification (commands and their real output, 2026-10-20)

```
$ rg -n "tenant_visibility|TenantVisibility" apps/core
(exit 1 — no match; 0 hits)

$ rg -n "Policy" apps/core/internal/server/pipeline_wiring.go
(exit 1 — no match; the composed handler never populates pipeline.Request.Policy)

$ rg -n "Policy\s*\{|Policy:" apps/core/internal/ranking/ranking_test.go apps/core/internal/pipeline/orchestrator.go
apps/core/internal/pipeline/orchestrator.go:342:				Policy:        req.Policy,
apps/core/internal/ranking/ranking_test.go:131:		Policy:     Policy{Deny: map[string]bool{"c": true}},

$ rg -n "provider_policy|tenant_policy|org_policy|search_policy" apps/core --glob '*.go'
apps/core/internal/ranking/weights.go:36:	AxisTenantPolicy Axis = "tenant_policy"
apps/core/internal/ranking/ranking.go:18:	LayerTenantPolicy = "tenant_policy_filter"
apps/core/internal/ranking/ranking.go:252://	tenant_policy_filter → final_rank
apps/core/internal/ranking/doc.go:9://	tenant_policy_filter → final_rank
apps/core/internal/ranking/ranking_test.go:146:		t.Fatal("denied provider survived tenant_policy_filter")

$ rg -ln "allowlist|allow_list|deny_list" apps/core | wc -l
43
```

**A note on that last figure, because a reader may take it for a policy source.** It is 43 files, and **none of them is a tenant provider allow/deny list**: every hit is the repo's unrelated *issuer/key* allowlist vocabulary (`authz/mint.go:198` — "allowlist + kid dispatch"; `bookingconfig/allowlist.go`; `audit/emitter.go`; `server/record_grpc.go`). The earlier framing that this command "returns only the bookingconfig writable-object vocabulary" understates it — the vocabulary is repo-wide — and the substantive conclusion is unchanged and stronger: **no file in `apps/core` holds a per-tenant provider allow/deny list.**

```
$ node scripts/gate-doc-integrity.mjs --quiet
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=260  PLACEHOLDER=1  UNDATED=0
VERDICT: PASS — no REGRESSION-class finding.

$ node scripts/gate-decision-log-table.mjs
Decision-log table gate — 17 finding(s), 2 REGRESSION
  [D2] docs/tickets/TKT-106n-provider-embeddings-ingest-writer.md:110 [REGRESSION] — malformed row: 5 cells vs 4 in header (line 97)
  [D2] docs/tickets/TKT-265-heading-one-per-line-gate.md:78 [REGRESSION] — malformed row: 5 cells vs 4 in header (line 75)
VERDICT: FAIL
```

Both REGRESSIONs are **foreign to this ADR** — they name `TKT-106n` and `TKT-265`, neither of them this file, the family, or this amendment. **Neither shipped gate scans `docs/adr/`**, so this file's own new decision-log row was verified directly against the gate's own escape-aware `splitRow` logic (copied verbatim from `scripts/gate-doc-integrity.mjs`) — 4 escape-aware cells against a 4-cell header, contiguous with the table, no unescaped `|` in any cell.

### M7. Review status of this amendment, and the disclosed line shift

- **Submitted for review, not settled.** This ADR's tags name `architecture`, `backend`, `security` and `database`, and the architect is this ADR's author — the author may not be the sole reviewer of its own ADR. Amendment 2 is therefore **submitted to `security` and `backend-lead`** for review. **Until the reviewers return and the user accepts M3, no implementation ticket may rely on M3's normative half.** M1–M2 and M4 are facts and land with this amendment; M3 is a proposal.
- **Disclosed line shift.** One dated row was appended to the `## Decision log` table (after the row dated 2026-10-20) and one to the `## Review record` table (after the user-acceptance row dated 2026-10-20), so every line below those insertion points moves down by one: the `## References` heading is now `:121` (it was `:120`), the Review record's two user-acceptance rows are now `:143` and `:144` (they were `:142` and `:143`), and Amendment 1's M8 line citations (`:119 → :120`, `:141 → :142`, `:143`) are each one lower than M8 states — **cite those rows by DATE, not by line.** **Every ADR-018b line anchor in use elsewhere in the repo sits at or above `:98` and is therefore unaffected**: `:9`, `:15`, `:46`, `:47`, `:48`, `:49`, `:53`, `:64`, `:81`, `:83`, `:89`, `:96`, `:98` (the ADR-018b family tickets, `docs/adr/README.md:68` and `docs/sessions/2026-10-20.md`), plus `:113`–`:118` inside this file.
