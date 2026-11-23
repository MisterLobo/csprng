<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-391 — SaaS onboarding leg: no provider graph schema/embeddings — root cause found (consumer leg skip)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, search, devops
- **Status:** draft
- **Responsible agent:** backend-lead (ruling + dispatch)
- **Agents (lifecycle):** project-manager (author/cutter); (pending) backend-dev; (pending) QA/closer
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-23.md`

<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

## Goal

Find and fix why the SaaS tenant onboarding leg produced no graph schema for the tenant and no embeddings for enrolled providers. Root cause is identified below; the fix scope needs a ruling.

## Background / context

User report (2026-11-23): "the SaaS tenant onboarding leg did not generate graph schema for tenant. providers enrolled also did not generate embeddings. find out why."

Verified READ-ONLY against the live durable DB (`localhost:5432`, `csprng`), no mutation, no credentials printed:
- Only tenant is `ggwp` / schema `tenant_ggwp`, `status=active`. One provider `4ee4ce3a-…510a`, `status=active`.
- `tenant_ggwp.provider_embeddings` = **0 rows**.
- `tenant_ggwp.provider_activation_outbox` = **1 row**, `processed=t`, `attempts=0`, `last_error=''`, `dead_letter=f`, created 15:37:01, processed 15:37:44 (2026-11-22) — i.e. the RELAY published it (processed is set on JetStream PubAck, `nats.go:189-197`), but `attempts=0`/no error/dead-letter means the CONSUMER never recorded a failure nor a dead-letter.
- **Correction (user, 2026-11-23):** `graph_tenant_ggwp` schema does NOT exist — only orphaned rows in `ag_catalog`. Verified: `ag_graph.namespace` is a `regnamespace`; for ggwp it prints bare `289856` with NO resolving `nspname`, and `pg_namespace` has no `graph_tenant_ggwp` row (contrast a real graph `graph_tenant_a`: namespace oid `26180` → nspname `graph_tenant_a`, which exists). `ag_catalog.ag_graph` has the `graph_tenant_ggwp` row + 16 `ag_label` rows, but zero backing tables/namespace. So the graph leg is broken too — the `CreateGraph`/`EnsureSchema` catalog writes happened, but no tenant graph schema was materialized. (My earlier "graph exists with labels" read only saw the catalog rows and was wrong.)
- Graph *vertex* therefore cannot exist (no backing schema).
- NATS port 4222 listening; embedding service port **50053** listening (`cfg.AIGRPCURL` default `localhost:50053`); AGE extension installed.

## Root cause (mechanism — verified in code)

Both artifacts are produced by the **`provider.activated` NATS consumer** (`apps/core/internal/server/provider_activated.go:91`, started at `server.go:1897`), not by the onboarding request path. The request path only writes `provider_activation_outbox` (`auto_release.go:116`, re-armed on profile save `profile_carrier.go:206`). The consumer runs `providersync.SyncProvider` (`nats.go:397`) which runs two legs:

1. **Embedding leg** (`syncer.go:165`): **fail-open skip-and-log** in two cases — `deps.Generator == nil` ("embedding service not configured") or any generic `Generate` error (connection refused to P, empty/oversized/wrong-dimension result → `syncer.go:170-178` logs "skipped" and returns **nil**). Only `ErrEmbeddingAuth` returns an error that triggers retry. So if the embedding service at `localhost:50053` was unreachable at consume time, or the G→P token mint was unusable at boot (`provider_activated.go:145-155` leaves `generator=nil` with a warn), the embedding leg silently skips, `SyncProvider` continues, and the message is ACKed (`nats.go:399-400`). No outbox error, no dead-letter, no retry — embeddings stay 0 forever.
2. **Graph leg — orphaned-catalog bug in `graph.CreateGraph`** (`apps/core/internal/graph/graph.go:111-140`): `create_graph()` runs inside an explicit transaction; it creates the `ag_graph` row + default `ag_label` rows + the backing namespace. If the tx rolls back after the function ran (or a later step fails and is retried), the catalog rows persist while the namespace is dropped — the exact live state (row + 16 labels, namespace oid 289856 absent from `pg_namespace`). The existence guard (`SELECT EXISTS FROM ag_graph WHERE name = ?`, `graph.go:116-120`) then sees the orphaned row and treats `CreateGraph` as a no-op forever — it can never self-heal. `EnsureSchema` (`schema.go:109`) creates labels against a nonexistent schema; `InsertVertex` (`syncer.go:202`) has no backing table. Separately, `AgeChecker` error → skip-and-log (`syncer.go:129-137`, `nats.go:388-395`).

The outbox row shape (`processed=t, attempts=0, last_error=''`) is the signature of **publish-and-ACK with a skipped leg**, not a failed leg (failures call `settleError` → `RecordFailure`/dead-letter, `nats.go:409+`). The fail-open design means "no embeddings / no vertex" is indistinguishable from success at the outbox level.

## Contributing factors / open questions (not yet ruled)
- Whether the embedding skip was (a) `generator=nil` at boot (token mint failure) vs (b) generic `Generate` error at consume time — needs the server startup/consume logs, not in-repo.
- Whether the provider vertex was inserted (schema exists ≠ vertex) — needs an AGE query with `agtype` on the search_path.
- Whether the message was consumed at all, or only published (processed=t is relay-set) — needs JetStream consumer state (`provider-activated-core` durable) / consumer logs.
- Fix options: make embedding failures non-fail-open (return error → retry/dead-letter so a skip is visible), add a stale-outbox/embedding reconciliation sweep, or pin an "embedding required before walk completion" gate. Product ruling needed.

## Scope

- In scope: diagnose why the SaaS onboarding leg produced no tenant graph schema and no provider embeddings; record the root cause with executed evidence; propose fix postures.
- Out of scope: changing the fail-open skip design without a ruling; mutating the live DB; service restart; touching the provider.activated outbox/consumer code until the fix posture is ruled.

## Implementation details

The eventual fix (post-ruling) will land in the `provider.activated` consumer path: `apps/core/internal/providersync/{nats.go,syncer.go,embedding_grpc.go}` and `apps/core/internal/server/provider_activated.go`. The skip branches this ticket identifies are `syncer.go:165-178` (nil generator / generic Generate error → skip-and-log nil) and `nats.go:388-395` (AGE-unavailable graph-prep skip). No code is committed in this diagnosis cut.

## USER RULING (2026-11-23, verbatim, twice)

"the sync must call the embedding rpc not http". So the fix for the embedding leg is NOT to normalize the HTTP address — it is to make `cmd/sync` call the **embedding gRPC service** (`searchv1.EmbeddingService.EmbedQuery`) via `providersync.GRPCEmbeddingGenerator`, exactly as the production consumer does (`provider_activated.go:151`). The HTTP `NewHTTPEmbeddingGenerator` path in `cmd/sync` is to be replaced, not repaired. This is the binding fix posture for the embedding leg; AC2's "fix posture" ruling is resolved for embeddings by this ruling (the graph-orphan posture remains open).

## CONFIRMED ROOT CAUSE (user-supplied live `sync all` output, 2026-11-23)

The exact skip branches are now confirmed by live CLI output — no longer inferred:

1. **Embedding leg — malformed service address (scheme-less).** Verbatim: `embedding service localhost:50053 unreachable: Post "localhost:50053/v1/embeddings": unsupported protocol scheme "localhost"`. `cmd/sync/main.go:262-263` reads `CSPRNG_EMBEDDING_SERVICE_ADDR` and passes it VERBATIM to `NewHTTPEmbeddingGenerator(addr)`; with the env value set to `localhost:50053` (no `http://`), Go's HTTP client rejects the URL. `syncer.go:170-178` treats this generic Generate error as a SKIP (returns nil), so the leg reports `status=skipped`, `detail="embedding service error: ..."`, and the walk proceeds. Fix: normalize the address to include `http://` (or reject a scheme-less addr loudly at CLI startup rather than silently skipping).
2. **Graph leg — orphaned catalog rows (confirmed by the exact error).** Verbatim: `WARNING: graph sync failed: failed to ensure graph schema: ensure vertex label Consumer: create vertex label Consumer: ERROR: relation "graph_tenant_ggwp.Consumer" does not exist (SQLSTATE 42P01)`. This is precisely the `CreateGraph` existence-guard bug: `ag_graph` has the orphan `graph_tenant_ggwp` row (namespace absent), `CreateGraph` (`graph.go:116-120`) returns no-op, then `EnsureSchema`/`ensureLabel` runs `CREATE (:Consumer)` against a graph with no backing namespace → 42P01. Fix: make the guard detect a missing namespace (orphan) and self-heal (drop stale catalog rows + recreate), or clean the orphan explicitly.

`sync all` overall exited 1 (`one or more syncs failed`) only because the graph leg hard-fails; the embedding leg's fail-open skip is why it produced no error until now. Availability leg skipped correctly ("provider already has 5 active block(s)").

## Verification

Read-only evidence (2026-11-23, durable 5432, credentials redacted): `tenant_ggwp.provider_embeddings` = 0; `provider_activation_outbox` = 1 row `processed=t, attempts=0, last_error='', dead_letter=f`; `ag_catalog.ag_graph` has `graph_tenant_ggwp` with 16 `ag_label` rows but namespace oid `289856` does NOT resolve in `pg_namespace` (no `graph_tenant_ggwp` schema, zero backing tables) — orphaned catalog entries, not a materialized graph. Code proof: `nats.go:189-197` relay sets processed on PubAck; `nats.go:397-405` consumer ACKs on `SyncProvider == nil`; `syncer.go:165-178` generic Generate error returns nil (skip); `provider_activated.go:145-155` nil generator on token-mint failure. Exact skip branch (generator-nil vs generate-error vs never-consumed) needs operator logs / JetStream state (AC1).

## Decision log (reasoning required)

| Date | Decision | Reasoning |
|---|---|---|
| 2026-11-23 | Cut as a draft bugfix; root cause recorded, no code changed | The user asked to "find out why" — the diagnosis is the deliverable; the fix shape (fail-open vs reconciliation vs completion gate) is a product/backend ruling, not a speculative edit. |
| 2026-11-23 | Embedding-leg transport fix: `cmd/sync` calls the embedding gRPC RPC, not HTTP | User ruling (verbatim, twice): "the sync must call the embedding rpc not http". `cmd/sync/main.go` passed `CSPRNG_EMBEDDING_SERVICE_ADDR` verbatim to `NewHTTPEmbeddingGenerator`, producing the live `unsupported protocol scheme "localhost"` error; a host:port needs no HTTP scheme in gRPC. Wired `newGRPCEmbeddingGenerator` in `cmd/sync/embedding_grpc.go`: lazy `grpc.NewClient` + insecure creds (mirrors `internal/server/embedding_client.go`, connection closed at shutdown) and `providersync.GRPCEmbeddingGenerator` with a token provider minted from the env-driven `authz.MintConfig` using the same env names as `server.newAuthService` (the bearer P requires, TKT-340). Transit-only (`CSPRNG_MINT_TRANSIT=1`) is refused loudly at CLI startup — the CLI owns no OpenBao Transit client — rather than minting an invalid token or silently skipping. `NewHTTPEmbeddingGenerator` code/tests stay intact for other callers; the stale HTTP assertions in the interface/client doc comments were corrected. Transport only: the fail-open skip posture (`syncer.go:170-178`, AC2) and the graph orphan bug are deliberately untouched and remain owed separately. Hermetic `cmd/sync` fixtures prove the RPC carries the display name in `StructuredEnvelope.SubjectTags`, attaches the bearer, maps the response vector/model to `EmbeddingItem`, and maps `codes.Unauthenticated` to an auth error rather than a silent skip. |

## Acceptance criteria

- [ ] AC1 — Confirm which skip fired (generator nil vs Generate error vs message never consumed) with evidence (logs/JetStream state).
- [ ] AC2 — Ruling on fix posture (retry-on-skip / reconciliation sweep / completion gate) AND on the `CreateGraph` orphan bug (tx-rollback + existence-guard no-op): whether to fix the guard to detect a missing namespace, add cleanup of orphaned catalog rows, or both.
- [ ] AC2b — `CreateGraph` self-heals from an orphaned `ag_graph` row (namespace absent): fixture reproduces the orphan and proves a real graph+namespace is created.
- [ ] AC3 — Fix lands with a hermetic fixture reproducing the skip and proving embeddings/vertex are produced (or visibly dead-lettered).
- [ ] AC4 — Live re-run on scratch venue proves the enrolled provider gets an embedding + graph vertex.
- [ ] AC5 — QA ladder green; close cites SHAs.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-23 | Supervisor (author/cutter) | Cut + ticket-uniqueness + doc-integrity | Draft cut with root-cause finding; no implementation, no QA gate run yet. |

## Risks / open questions

- The fail-open skip is by design (TKT-340/331q) — changing it affects composed search posture; needs product sign-off.
- No in-repo server logs from the live run; diagnosis of the exact skip branch may require the operator's logs.
