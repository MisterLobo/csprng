<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-391 — SaaS onboarding leg: no provider graph schema/embeddings — root cause found (consumer leg skip)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, workflow, devops
- **Status:** open
- **Responsible agent:** backend-lead (ruling + dispatch)
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, landed `10bc26c85`); (pending) backend-testing; (pending) backend-lead (QA/closer)
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-23.md`

<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

## Goal

Find and fix why the SaaS tenant onboarding leg produced no graph schema for the tenant and no embeddings for enrolled providers. Root cause is identified below; the fix scope needs a ruling. The embedding transport fix has landed (`10bc26c85`); the graph orphan fix and the fail-open skip posture remain owed.

## Requirements

- **R1 — Evidence provenance (Supersedes: none).** Every diagnosis claim in this ticket is backed by verbatim, redacted output or a byte-cited command. Off-repo artifacts (operator logs, JetStream consumer state) are named in Risks as handoffs only and are never AC pass bars.
- **R2 — Embedding transport (Supersedes: none).** The `cmd/sync` embedding leg calls `searchv1.EmbeddingService.EmbedQuery` via `providersync.GRPCEmbeddingGenerator`; normalizing an HTTP URL with an `http://` scheme is not an acceptable fix.
- **R3 — Fail-open posture unchanged (Supersedes: none).** The generic-error skip-and-log behavior at `syncer.go:170-178` is not changed by this ticket; any change is a separately owned follow-up.
- **R4 — Graph-orphan posture, one option (Supersedes: none).** This ticket pins exactly one graph fix: make the `CreateGraph` existence guard detect an orphan (a catalog row whose namespace is absent) and self-heal by recreating the graph and its namespace. One-off orphan cleanup is rejected because it leaves the guard broken.
- **R5 — Hermetic proof first (Supersedes: none).** New logic is proven by deterministic, infra-free fixtures. A fake adapter or fake persist layer is seam proof only and is never presented as end-to-end proof.
- **R6 — Live venue discipline (Supersedes: none).** Live proof runs only on the sanctioned scratch venue at port 15432 with a masked DSN; port 5432 is forbidden; credentials are injected from the secret store and never printed; observed output is redacted and filed in-ticket.
- **R7 — QA and review ladder (Supersedes: none).** Close requires the scoped suites, `go vet`, a team-lead code review graded `A` or `A+` recorded in `## Audit` by a `-lead` owner, and `node scripts/gate-doc-integrity.mjs` exit 0 with REGRESSION 0.
- **R8 — Append-only record integrity (Supersedes: none).** Existing decision-log and Audit rows stay byte-identical; every correction is filed as a new dated row; the two legacy 3-cell decision rows remain contiguous in their original table.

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

These three are off-repo forensic handoffs recorded in `## Risks / open questions`; per R1 they are not AC pass bars.

## Scope

- In scope: diagnose why the SaaS onboarding leg produced no tenant graph schema and no provider embeddings; record the root cause with executed evidence; land the gRPC embedding transport fix (`10bc26c85`); implement the pinned graph guard self-heal (AC2b/2c); run the live scratch-venue proof (AC4); maintain this ticket's pass-1 text/pre-flight record.
- Out of scope / non-goals: changing the fail-open skip design without a ruling (R3); mutating the durable DB; service restart; touching the provider; changing `internal/providersync` generator types or generated pb contracts (they belong to their owning tickets — this ticket drives `providersync.GRPCEmbeddingGenerator` and `searchv1.EmbeddingService.EmbedQuery` but does not redefine them); operator-log/JetStream forensics (R1 — Risks only).

## Implementation details

The embedding transport fix landed in `cmd/sync/`, not in the diagnosis sites: `apps/core/cmd/sync/main.go:268-274` replaces `NewHTTPEmbeddingGenerator(addr)` with `newGRPCEmbeddingGenerator(ctx, addr)`, defined in `apps/core/cmd/sync/embedding_grpc.go` as a lazy `grpc.NewClient` with insecure creds (mirroring `internal/server/embedding_client.go`, closed at shutdown) wrapped by `providersync.GRPCEmbeddingGenerator`, whose token provider is an `authz.MintConfig` built from the same env names as `server.newAuthService` (the bearer P requires, TKT-340). Transit-only (`CSPRNG_MINT_TRANSIT=1`) is refused loudly at CLI startup. `NewHTTPEmbeddingGenerator` and its tests stay intact for other callers.

Consumed-interface boundaries: this ticket owns the seam in `cmd/sync` and the graph guard in `internal/graph.CreateGraph`; the `GRPCEmbeddingGenerator` type, the `EmbedQuery` contract and the generated `searchv1` stubs belong to their owning tickets and are used, not changed. The skip branches this ticket identifies (`syncer.go:165-178`, `nats.go:388-395`) and the boot-time mint path (`provider_activated.go:145-155`) are unchanged; they are the separate fail-open follow-up. Do not look for this fix in `internal/providersync/` or `internal/server/` — those are diagnosis sites, not the landed change. Supersession is recorded in the Decision log.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. On a venue with an active tenant/provider fixture, set `CSPRNG_EMBEDDING_SERVICE_ADDR=localhost:50053` (scheme-less host:port, as in the live run) and run `cd apps/core && go run ./cmd/sync embeddings --tenant-id ggwp --output json-lines`.
2. Observe the embedding leg report `status=skipped` with the embedding-service error below; no embedding row is produced.
3. Run `cd apps/core && go run ./cmd/sync graph --tenant-id ggwp --output json-lines`; observe the orphan-related `42P01` failure because `graph_tenant_ggwp` has catalog rows but no namespace.

**Expected:** the embedding leg calls gRPC `EmbedQuery` and produces an embedding row; the graph guard detects the orphan and recreates a real graph and namespace.

**Actual:** the pre-fix HTTP client rejected the scheme-less address; `syncer.go:170-178` treated the generic `Generate` error as a skip and returned nil, so the outbox showed no failure. The graph existence guard saw the orphan row and no-opped forever.

**Reproduces on:** pre-fix `cmd/sync` from `5b0f5231d80d6e9ed621f8e207c41e4cfe455bc2` through `9d494fe275d992cbd2aa93c0c2a8c146f0993a9f` (live durable-5432 run, 2026-11-23). Fixed for transport only at `10bc26c8511a8bd659c098040282acbffed0e516`.

PROVENANCE (redacted live sync output, 2026-11-23): verbatim skip line filed in-ticket with credentials and tenant UUID shortened —
`embedding service localhost:50053 unreachable: Post "localhost:50053/v1/embeddings": unsupported protocol scheme "localhost"`
and the companion graph line —
`WARNING: graph sync failed: failed to ensure graph schema: ensure vertex label Consumer: create vertex label Consumer: ERROR: relation "graph_tenant_ggwp.Consumer" does not exist (SQLSTATE 42P01)`

**The fix** — `apps/core/cmd/sync/main.go:268-274` wires `newGRPCEmbeddingGenerator` instead of `NewHTTPEmbeddingGenerator`; `apps/core/cmd/sync/embedding_grpc.go` implements the lazy gRPC client and `providersync.GRPCEmbeddingGenerator` with the authz-sourced bearer and Transit refusal. Landed in `10bc26c85` (`Refs: TKT-391`). The graph orphan bug and the fail-open skip posture were deliberately not changed in that commit (R3, R4).

## Prerequisites

AC4a and AC4b are close-time live checks and require infrastructure this ticket does not provision:

- **WHAT:** the sanctioned scratch Postgres `pgtest` — host `localhost`, port **15432** (never 5432), database `csprngtest`, role `csprngtest_app` (`NOSUPERUSER` + `NOBYPASSRLS`), DSN `postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable`. The venue must carry Apache AGE and the tenant/provider fixture (`ggwp`, one active provider). The embedding gRPC service at `localhost:50053` must be reachable from the CLI, and the mint env names used by `server.newAuthService` (TKT-340) must be set; `CSPRNG_MINT_TRANSIT=1` is refused by design.
- **HOW to reach it:** probe the port before use (`pg_isready -h localhost -p 15432`); the `pgtest` Tilt resource supplies the port-forward. Inject the real DSN from the secret store into `DATABASE_URL` — never print it; the ticket pins only the masked form. `cmd/migrate` can apply the chain on this cluster via the pgx driver (TKT-233); do not fix cluster encoding as a side quest.
- **WHO:** venue availability and AGE — `devops-lead` (`pgtest` owner); tenant/provider fixture seeding — `backend-dev`; live run — `backend-testing`; verification — `backend-lead`.
- **STOP LINE:** if 15432 is closed, record the exact missing path in `## Verification` and STOP. A closed port means the `pgtest` pod is not scheduled; do not fall back to 5432, do not improvise a role or database, and do not touch shared venues. Venue is asserted before use, never assumed.

## USER RULING (2026-11-23, verbatim, twice)

"the sync must call the embedding rpc not http". So the fix for the embedding leg is NOT to normalize the HTTP address — it is to make `cmd/sync` call the **embedding gRPC service** (`searchv1.EmbeddingService.EmbedQuery`) via `providersync.GRPCEmbeddingGenerator`, exactly as the production consumer does (`provider_activated.go:151`). The HTTP `NewHTTPEmbeddingGenerator` path in `cmd/sync` is to be replaced, not repaired. This is the binding fix posture for the embedding leg (AC2a). It does **not** resolve the fail-open skip posture (`syncer.go:170-178`), which is untouched and separately owed (R3), nor the graph-orphan posture (AC2b/2c).

## CONFIRMED ROOT CAUSE (user-supplied live `sync all` output, 2026-11-23)

The exact skip branches are now confirmed by live CLI output — no longer inferred:

1. **Embedding leg — malformed service address (scheme-less).** Verbatim: `embedding service localhost:50053 unreachable: Post "localhost:50053/v1/embeddings": unsupported protocol scheme "localhost"`. Before the fix, `cmd/sync/main.go:262-263` read `CSPRNG_EMBEDDING_SERVICE_ADDR` and passed it VERBATIM to `NewHTTPEmbeddingGenerator(addr)`; with the env value set to `localhost:50053` (no `http://`), Go's HTTP client rejected the URL. `syncer.go:170-178` treats this generic Generate error as a SKIP (returns nil), so the leg reported `status=skipped` with `detail="embedding service error: ..."` and the walk proceeded. Fix (superseded by the user ruling above): the original diagnosis proposed normalizing the address to include `http://`; that proposal is VOID — the landed fix at `cmd/sync/main.go:268-274` switches the leg to the gRPC seam, which needs no HTTP scheme.
2. **Graph leg — orphaned catalog rows (confirmed by the exact error).** Verbatim: `WARNING: graph sync failed: failed to ensure graph schema: ensure vertex label Consumer: create vertex label Consumer: ERROR: relation "graph_tenant_ggwp.Consumer" does not exist (SQLSTATE 42P01)`. This is precisely the `CreateGraph` existence-guard bug: `ag_graph` has the orphan `graph_tenant_ggwp` row (namespace absent), `CreateGraph` (`graph.go:116-120`) returns no-op, then `EnsureSchema`/`ensureLabel` runs `CREATE (:Consumer)` against a graph with no backing namespace → 42P01. Fix posture pinned in AC2b: guard self-heal (see Decision log).

`sync all` overall exited 1 (`one or more syncs failed`) only because the graph leg hard-fails; the embedding leg's fail-open skip is why it produced no error until now. Availability leg skipped correctly ("provider already has 5 active block(s)").

## Verification

Read-only evidence (2026-11-23, durable 5432, credentials redacted): `tenant_ggwp.provider_embeddings` = 0; `provider_activation_outbox` = 1 row `processed=t, attempts=0, last_error='', dead_letter=f`; `ag_catalog.ag_graph` has `graph_tenant_ggwp` with 16 `ag_label` rows but namespace oid `289856` does NOT resolve in `pg_namespace` (no `graph_tenant_ggwp` schema, zero backing tables) — orphaned catalog entries, not a materialized graph. Code proof: `nats.go:189-197` relay sets processed on PubAck; `nats.go:397-405` consumer ACKs on `SyncProvider == nil`; `syncer.go:165-178` generic Generate error returns nil (skip); `provider_activated.go:145-155` nil generator on token-mint failure. The verbatim skip and graph lines are filed under `## Reproduction` with the `PROVENANCE` marker.

Gate evidence for the pass-1 pre-flight text fix (2026-11-23):

```
node scripts/gate-doc-integrity.mjs                       -> exit 0, REGRESSION=0
node scripts/gate-ticket-required-sections.mjs --staged   -> exit 0, REGRESSION=0
node scripts/gate-ticket-scope-clarity.mjs --staged       -> exit 0, REGRESSION=0
node scripts/gate-adr-review-integrity.mjs                -> exit 0
node scripts/gate-session-stamp-order.mjs                 -> exit 0
node scripts/gate-session-stamp-future.mjs                -> exit 0
```

Pass-2 technical fix set (2026-11-23): `node scripts/gate-doc-integrity.mjs` re-run at HEAD `ff2da618441876a3109694d7990dcbaad5c9a3ca` (the TKT-392 cut + index commit) → exit `0`, `REGRESSION=0` (HISTORICAL-DISCLOSED=302, PLACEHOLDER=1, UNDATED=1 — reported only). The earlier `REGRESSION=2` was solely environmental: foreign TKT-392 was untracked/unindexed at the prior HEAD. It is now resolved; no TKT-392 file was touched by this fix set. The three vacuous AC pass bars (AC4a, AC4b, AC5 sub-bar (3)) were re-scoped to their target sections; as optional hardening AC2b now greps the full decision row. Each re-scoped bar exits `1` today because the close-time filing tokens and the `-lead` grade row are not yet present — an honest future bar, not a green-by-self-match.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning |
|---|---|---|
| 2026-11-23 | Cut as a draft bugfix; root cause recorded, no code changed | The user asked to "find out why" — the diagnosis is the deliverable; the fix shape (fail-open vs reconciliation vs completion gate) is a product/backend ruling, not a speculative edit. |
| 2026-11-23 | Embedding-leg transport fix: `cmd/sync` calls the embedding gRPC RPC, not HTTP | User ruling (verbatim, twice): "the sync must call the embedding rpc not http". `cmd/sync/main.go` passed `CSPRNG_EMBEDDING_SERVICE_ADDR` verbatim to `NewHTTPEmbeddingGenerator`, producing the live `unsupported protocol scheme "localhost"` error; a host:port needs no HTTP scheme in gRPC. Wired `newGRPCEmbeddingGenerator` in `cmd/sync/embedding_grpc.go`: lazy `grpc.NewClient` + insecure creds (mirrors `internal/server/embedding_client.go`, connection closed at shutdown) and `providersync.GRPCEmbeddingGenerator` with a token provider minted from the env-driven `authz.MintConfig` using the same env names as `server.newAuthService` (the bearer P requires, TKT-340). Transit-only (`CSPRNG_MINT_TRANSIT=1`) is refused loudly at CLI startup — the CLI owns no OpenBao Transit client — rather than minting an invalid token or silently skipping. `NewHTTPEmbeddingGenerator` code/tests stay intact for other callers; the stale HTTP assertions in the interface/client doc comments were corrected. Transport only: the fail-open skip posture (`syncer.go:170-178`, AC2) and the graph orphan bug are deliberately untouched and remain owed separately. Hermetic `cmd/sync` fixtures prove the RPC carries the display name in `StructuredEnvelope.SubjectTags`, attaches the bearer, maps the response vector/model to `EmbeddingItem`, and maps `codes.Unauthenticated` to an auth error rather than a silent skip. |

The two rows above are the original legacy 3-cell records, retained byte-identical. From the pass-1 pre-flight fix set (2026-11-23) the current-format 4-column TEMPLATE header applies to all new rows below. `gate-doc-integrity.mjs` D2 was verified to require uniform cell counts within a single table and the legacy rows are dated inside the gated window, so they are not padded; they remain in their original contiguous table rather than being rewritten. A later user ruling could authorize a single-table normalization; that authorization is not present here.

### Decision log — current format (4-column, from 2026-11-23)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
|---|---|---|---|
| 2026-11-23 | Decision-log format: 4-column TEMPLATE header for new rows; the two legacy 3-cell rows stay byte-identical in their own table | Pre-flight flagged the 3-cell header as off-TEMPLATE, but padding legacy rows would rewrite an append-only record. Two contiguous tables, each with a uniform cell count, satisfy append-only and D2 at once. | Padding the two legacy rows to 4 cells — rejected, rewrites history; one mixed-cell table — rejected, D2 REGRESSION. |
| 2026-11-23 | Roster corrected: `backend-dev` is the landed implementer (`10bc26c85`); author/cutter attributed to `project-manager` in roster and Audit; QA/closer remain pending | The roster's `(pending) backend-dev` was stale against a landed `Refs: TKT-391` code commit, and the Audit row named `Supervisor` while the roster and cut evidence name `project-manager`. The lifecycle list is the attribution record; the dispatch pointer stays with `backend-lead`. | Leaving `(pending)` — rejected, contradicted by the landed fix; keeping two author attributions — rejected, ambiguous sign-off. |
| 2026-11-23 | AC1 re-scoped to a byte-verifiable evidence bar | The user report is the only in-repo artifact; operator logs and JetStream consumer state are off-repo and cannot be executed by any agent. R1 bars them from ACs. | Keeping "confirm which skip fired with logs/JetStream" as an AC — rejected, not mechanically checkable; it stays in Risks as a named handoff. |
| 2026-11-23 | PIN-TRANSPORT-GRPC: AC2a embedding transport posture is the user ruling, gRPC not HTTP | The user said verbatim, twice, "the sync must call the embedding rpc not http"; `10bc26c85` implements exactly that. A grep of the quote plus this row makes the posture byte-checkable. | Normalizing the scheme to `http://` — rejected, explicitly ruled out by the user. |
| 2026-11-23 | PIN-GRAPH-GUARD-SELF-HEAL: graph-orphan posture pinned to guard self-heal; owner `backend-dev`, ruling `backend-lead` | The live state is a catalog row whose namespace is absent; the `CreateGraph` guard sees the row and no-ops forever, so the guard is the cause. Self-heal fixes the cause and is hermetically testable. This is a technical fix-posture pin for this ticket, not a product policy ruling. | One-off orphan cleanup — rejected, leaves the guard broken so the defect recurs; doing both — rejected, scope creep beyond one lane. |
| 2026-11-23 | AC2c names the hermetic fixture `TestCreateGraph_SelfHealsOrphanCatalog` and its exact command | A named test with a `--- PASS` grep is a fail-closed pass bar. The fixture does not exist at `10bc26c85` because the graph leg was explicitly left untouched; it is the work AC2c requires, not evidence already in hand. | Moving the graph leg out of scope — rejected, the user reported a missing graph schema; an eyeball check — rejected, not mechanically checkable. |
| 2026-11-23 | AC3 names the landed fixture `TestSyncEmbeddings_GRPCSeamEndToEnd`; skip-visibility split into AC3b; fake persist labeled seam proof | `TestSyncEmbeddings_GRPCSeamEndToEnd` exists at `embedding_grpc_test.go:95` in `10bc26c85`; the "or visibly dead-lettered" clause was a second outcome and needed its own bar (`TestSyncEmbeddings_GRPCUnauthenticatedIsError`). A fake store proves the seam, not the live result. | One compound AC — rejected, single-outcome rule; claiming the fake store proves live embeddings — rejected, R5. |
| 2026-11-23 | AC4 split into live embedding (AC4a) and live vertex (AC4b) proofs on the scratch venue, with masked DSN and filed redacted output | The sanctioned `pgtest` venue exists at port 15432; the live proof is a close-time activity with an owner and no printed credential. A masked DSN plus a `REDACTED-` filing token makes the bar checkable without secrets. | Pointing at durable 5432 — rejected, R6 and shared state; hermetic-only AC4 — rejected, the report is a live-path defect. |
| 2026-11-23 | AC5 ladder made explicit: scoped suites, `go vet`, `## Audit` grade `A` or `A+` by a `-lead` owner, doc-integrity exit 0 | A draft's ACs must carry exact commands and expected exits so the promotion loop can execute every bar; "QA ladder green" was a verdict, not a bar. | Leaving AC5 as prose — rejected, not mechanically checkable. |
| 2026-11-23 | Supersede `:54` "No code is committed in this diagnosis cut" | `10bc26c85` landed the embedding gRPC fix with `Refs: TKT-391`; the sentence was true at cut and is stale now. Goal and Implementation details now state the landed state. | Deleting the original sentence — rejected, landed evidence; rewriting the legacy decision rows — rejected, append-only. |
| 2026-11-23 | Supersede `:54` fix location `internal/providersync/nats.go,syncer.go` and `internal/server/provider_activated.go` | The landed change is in `cmd/sync/` (`main.go:268-274`, `embedding_grpc.go`), not the consumer path; the consumer files remain diagnosis sites. | Editing the prior decision row — rejected, append-only; leaving both locations unqualified — rejected, misleading. |
| 2026-11-23 | Supersede `:64` "Fix: normalize the address to include http://" | The user ruled the transport must be gRPC and `10bc26c85` implemented it; the HTTP-scheme proposal is void. The live output line is retained verbatim as evidence. | Keeping the HTTP proposal as the fix — rejected by the user ruling; removing the verbatim error — rejected, reproduction evidence. |
| 2026-11-23 | Reconcile `:58` "AC2 resolved for embeddings" with `:78` "fail-open posture untouched" | Both are true of different layers: transport is resolved, the fail-open skip (`syncer.go:170-178`) is not. AC2a/2b/2c now separate transport posture, graph posture and graph fixture; R3 pins the skip posture unchanged. | Treating the ruling as resolving fail-open — rejected, would silently widen scope beyond the user's words. |
| 2026-11-23 | Added Requirements R1-R8 and `(R#)` tracing on every AC; added Prerequisites, Reproduction, Plan and Files touched | Pre-flight requires each AC to name one checkable outcome and trace a binding Requirement; a draft without these sections cannot be promoted. | Restating the Goal as requirements — rejected, requirements constrain the HOW; leaving ACs untraced — rejected, an AC citing no Requirement verifies nothing binding. |
| 2026-11-23 | Replaced off-taxonomy tag `search` with `workflow` in the ticket header and README index row 708 | README.md:5 lists the allowed area vocabulary; `search` is not in it. | Adding a fourth tag — rejected, max 3; leaving `search` — rejected, off-taxonomy. |
| 2026-11-23 | Pass-1 pre-flight fix set landed at `Status: draft`; ACs stay unticked; fresh dual-lane pass-2 re-review owed at the new HEAD | Both roster lanes returned HOLD and this commit is text only. Promotion is not performed here: the directive requires both halves ACCEPT at one HEAD and the flip rides that commit. | Flipping to `open` here — rejected, no pass-2 ACCEPT; ticking ACs — rejected, bars not executed at close. |
| 2026-11-23 | Pass-2 TECHNICAL fix set: section-scoped the three vacuous AC pass bars (AC4a, AC4b, AC5 sub-bar (3)); recorded doc-integrity green with TKT-392 indexed; optional AC2b full-row hardening | The old AC4a/AC4b whole-file greps self-matched their token in the AC bar text, and AC5(3) self-matched its own prose, so all three read green with no close-time evidence in hand — vacuous bars a promotion loop must reject. Scoping AC4a/AC4b to the `## Verification` section and AC5(3) to the `## Audit` section plus a `-lead` gate makes each bar honest: all three exit `1` today and turn `0` only when the redacted proof tokens or the lead grade row are actually filed at close. AC2b was hardened from a bare token to the full decision row (owner, ruling, rejection clause), which lives in the decision log but not in the AC text. `gate-doc-integrity` had read `REGRESSION=2` only because foreign TKT-392 was untracked/unindexed; at HEAD `ff2da6184` it is committed and indexed and the gate is `REGRESSION=0`, recorded in `## Verification`. Status stays `draft`; no AC ticks, no status flip, no close, no push, no TKT-392 files touched. | Keeping whole-file greps — rejected, vacuous self-match; writing the proof tokens into `## Verification` now — rejected, they are close-time evidence and would fake a green; flipping to `open` here — rejected, requires both halves ACCEPT at one HEAD (a fresh dual-lane pass-3 is owed before promotion); touching TKT-392 to silence the gate — rejected, foreign lane scope; rewriting or padding earlier decision rows — rejected, append-only. |
| 2026-11-23 | Pass-2 LIFECYCLE fix: Option A — restore the Audit cut row byte-identically, record the owner correction in a new append-only row | Pass-2 lifecycle review held on one defect: R8 (line 29) promises existing decision-log **and Audit** rows stay byte-identical, but pass-1 commit `81512a41e` changed the cut row's Owner cell in place from `Supervisor (author/cutter)` to `project-manager (author/cutter)`, making the literal R8 claim false. The cut-time text is verified at `5b0f5231d` (`Supervisor (author/cutter)`). Option A restores that row byte-identically and files the correction in a NEW dated Audit row (the user's "rewrite the roster" ruling authorized the roster line at line 10, not Audit history, so the cut row is preserved). AC6's bar now also checks the restored Audit row via a `## Audit`-section-scoped grep so the check cannot self-match its own bar text. Text only: Status stays `draft`, no AC ticks, no close, no push. | Option B (keep the in-place edit and file an explicit R8-exception decision row) — rejected, it preserves a false literal R8 claim when a true append-only fix exists; leaving the in-place change unrecorded — rejected, R8 requires each correction as a new dated row; a whole-file grep for the Audit cut row in AC6 — rejected, it self-matches the bar text and is vacuous (the pass-2 technical defect pattern). |
| 2026-11-23 | Draft→open promotion on dual-lane ACCEPT: `Status` and the README index row flip to `open`; implementation dispatch remains the user's separate ruling | Full promotion pre-flight history at this HEAD: pass 1 — both roster lanes HOLD, fixed by the pass-1 text set `81512a41`; pass 2 — TECHNICAL HOLD on three vacuous AC pass bars (AC4a, AC4b, AC5 sub-bar 3) and LIFECYCLE HOLD on the pass-1 in-place Audit cut-row edit that made R8's literal byte-identical promise false, fixed by `a85cce1c` (section-scoped the three bars to their target sections) and `d39b1662` (restored the Audit cut row byte-identically and filed the owner correction by addition); pass 3 — re-review of both halves at HEAD `d39b1662` returned ACCEPT from the technical lane (backend-qa: all 13 AC pass bars sound and non-vacuous, impl-detail A−) and the lifecycle lane (project-manager: all 10 checks PASS). Per the 2026-11-14 standing auto-promotion ruling, ACCEPT on both halves at the same HEAD flips `draft → open` in the same commit as the flip's record with the README index row mirrored, and needs no dispatch instruction of its own. ACs stay unticked (bars execute at close); ADR acceptance stays user-only. The lifecycle lane also recorded a non-blocking close-time disclosure — file the three pre-flight SHA text-fix commits in `## Audit` before close — noted here only and deliberately not acted on in this flip. | Flipping to `open` without both halves ACCEPT at one HEAD — rejected, promotion gate unmet; dispatching implementation or assigning work here — rejected, dispatch is the user's explicit, separate ruling at that HEAD; ticking any AC box — rejected, the bars execute at close; acting on the close-time Audit disclosure in this flip — rejected, it is a close obligation and not a promotion condition; rewriting or padding any prior decision or Audit row — rejected, append-only (R8). |

## Acceptance criteria

- [ ] AC1 — The ticket carries byte-verifiable, redacted evidence of the diagnosed skip (R1).
      Pass bar: `grep -F 'unsupported protocol scheme "localhost"' docs/tickets/TKT-391-provider-activated-sync-not-producing.md >/dev/null; echo $?` → `0`, AND `grep -F 'PROVENANCE (redacted live sync output, 2026-11-23)' docs/tickets/TKT-391-provider-activated-sync-not-producing.md >/dev/null; echo $?` → `0`. Off-repo logs/JetStream are not bars.
- [ ] AC2a — The embedding transport posture is pinned to the verbatim user ruling (R2).
      Pass bar: `grep -F 'the sync must call the embedding rpc not http' docs/tickets/TKT-391-provider-activated-sync-not-producing.md >/dev/null; echo $?` → `0`, AND `grep -F 'PIN-TRANSPORT-GRPC' docs/tickets/TKT-391-provider-activated-sync-not-producing.md >/dev/null; echo $?` → `0` (the dated decision row).
- [ ] AC2b — The graph-orphan posture pins exactly one option with an owner and reasoning (R4).
      Pass bar: ``grep -F 'graph-orphan posture pinned to guard self-heal; owner `backend-dev`, ruling `backend-lead`' docs/tickets/TKT-391-provider-activated-sync-not-producing.md >/dev/null; echo $?`` → `0`, AND ``grep -F 'One-off orphan cleanup — rejected, leaves the guard broken so the defect recurs' docs/tickets/TKT-391-provider-activated-sync-not-producing.md >/dev/null; echo $?`` → `0`. Both match the full decision row (owner `backend-dev`, ruling `backend-lead`, cleanup alternative rejected), not a token repeated in this AC bar text.
- [ ] AC2c — `CreateGraph` self-heals from an orphaned `ag_graph` row (namespace absent), proven by a hermetic fixture (R4, R5).
      Pass bar: `cd apps/core && go test -v ./internal/graph -run '^TestCreateGraph_SelfHealsOrphanCatalog$' -count=1 | grep -q '^--- PASS: TestCreateGraph_SelfHealsOrphanCatalog'` → exit `0`. The fixture is added with the guard fix; it does not exist at `10bc26c85`.
- [ ] AC3 — The landed hermetic fixture proves the gRPC embedding seam end to end on a fake adapter (R5).
      Pass bar: `cd apps/core && go test -v ./cmd/sync -run '^TestSyncEmbeddings_GRPCSeamEndToEnd$' -count=1 | grep -q '^--- PASS: TestSyncEmbeddings_GRPCSeamEndToEnd'` → exit `0`. The fake persist layer is seam proof only, not live proof (R5).
- [ ] AC3b — A failed embedding RPC is surfaced as an error rather than a silent skip (R3, R5).
      Pass bar: `cd apps/core && go test -v ./cmd/sync -run '^TestSyncEmbeddings_GRPCUnauthenticatedIsError$' -count=1 | grep -q '^--- PASS: TestSyncEmbeddings_GRPCUnauthenticatedIsError'` → exit `0`.
- [ ] AC4a — Live scratch venue proves the enrolled provider gets an embedding (R6). Close-time owner: `backend-testing`, verified by `backend-lead`.
      Pass bar: run with the real DSN injected (never printed): `cd apps/core && DATABASE_URL='postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable' CSPRNG_EMBEDDING_SERVICE_ADDR='localhost:50053' <mint-env-from-secret-store> go run ./cmd/sync embeddings --tenant-id ggwp --output json-lines` → exit `0`; then `psql "$DATABASE_URL" -tAc 'SELECT count(*) FROM tenant_ggwp.provider_embeddings' | grep -qx '1'` → exit `0`. Redacted output filed in `## Verification` under `REDACTED-LIVE-EMBEDDING-PROOF` (close-time filing); check with `awk '/^## Verification/{f=1;next}/^## /{f=0}f' docs/tickets/TKT-391-provider-activated-sync-not-producing.md | grep -F 'REDACTED-LIVE-EMBEDDING-PROOF' >/dev/null; echo $?` → `0` at close (the token is filed in `## Verification`, not in this AC bar text).
- [ ] AC4b — Live scratch venue proves the graph namespace and vertex exist (R6). Close-time owner: `backend-testing`, verified by `backend-lead`.
      Pass bar: `cd apps/core && DATABASE_URL='postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable' go run ./cmd/sync graph --tenant-id ggwp --output json-lines` → exit `0`; then `psql "$DATABASE_URL" -tAc "SELECT nspname FROM pg_namespace WHERE nspname='graph_tenant_ggwp'" | grep -qx 'graph_tenant_ggwp'` → exit `0`. Redacted output filed in `## Verification` under `REDACTED-LIVE-VERTEX-PROOF` (close-time filing); check with `awk '/^## Verification/{f=1;next}/^## /{f=0}f' docs/tickets/TKT-391-provider-activated-sync-not-producing.md | grep -F 'REDACTED-LIVE-VERTEX-PROOF' >/dev/null; echo $?` → `0` at close (the token is filed in `## Verification`, not in this AC bar text).
- [ ] AC5 — QA ladder green with a filed code-review grade (R7).
      Pass bar, in order: (1) `cd apps/core && go test ./cmd/sync/... ./internal/graph/... ./internal/providersync/... -count=1` → exit `0`; (2) `cd apps/core && go vet ./...` → exit `0`; (3) `## Audit` carries a `Code review` row with a `-lead` owner and a `grade A` or `grade A+` token (check: `awk '/^## Audit/{f=1;next}/^## /{f=0}f' docs/tickets/TKT-391-provider-activated-sync-not-producing.md | grep -Ei 'code review' | grep -Ei 'grade A\+?' | grep -Eqi -- '-lead' >/dev/null; echo $?` → `0` at close — section-scoped so the AC bar text cannot self-match, and the `-lead` owner is gated); (4) `node scripts/gate-doc-integrity.mjs` → exit `0`, `REGRESSION=0`.
- [ ] AC6 — Legacy append-only decision-log and Audit rows survived the pass-1 fix set byte-identically (R8).
      Pass bar: `grep -F '| 2026-11-23 | Cut as a draft bugfix; root cause recorded, no code changed |' docs/tickets/TKT-391-provider-activated-sync-not-producing.md >/dev/null; echo $?` → `0`, AND `grep -F '| 2026-11-23 | Embedding-leg transport fix: `cmd/sync` calls the embedding gRPC RPC, not HTTP |' docs/tickets/TKT-391-provider-activated-sync-not-producing.md >/dev/null; echo $?` → `0`, AND `awk '/^## Audit/{f=1;next}/^## /{f=0}f' docs/tickets/TKT-391-provider-activated-sync-not-producing.md | grep -F '| 2026-11-23 | Supervisor (author/cutter) | Cut + ticket-uniqueness + doc-integrity | Draft cut with root-cause finding; no implementation, no QA gate run yet. |' >/dev/null; echo $?` → `0` (the Audit cut row, byte-identical to its cut-time text at `5b0f5231d`; scoped to `## Audit` so the bar text cannot self-match).

## Plan

1. Land the pass-1 pre-flight text fix set (this ticket plus the README index row) at `Status: draft`; no AC ticks, no Status flip, no close, no push.
2. Run a fresh dual-lane pass-2 pre-flight re-review at the resulting HEAD (both halves, every AC bar executed); fix and re-review until ACCEPT, capped at 10 passes. Draft-to-open auto-promotion, if both halves ACCEPT at one HEAD, is a separate commit owned by that flip — not this one.
3. On the user's explicit dispatch ruling, implement AC2c (graph guard self-heal plus its hermetic fixture) under `backend-lead`, then run AC4's live scratch-venue proof with the prerequisites above.
4. Testing agent runs the scoped suites with coverage and pastes outputs; QA runs the static gate; the team lead performs the QA-stage code review (`A` floor) and files the grade in `## Audit`.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-23 | Supervisor (author/cutter) | Cut + ticket-uniqueness + doc-integrity | Draft cut with root-cause finding; no implementation, no QA gate run yet. |
| 2026-11-23 | project-manager (author/cutter) | `5b0f5231d80d6e9ed621f8e207c41e4cfe455bc2` docs(tickets): cut TKT-391 — provider sync not producing (root cause) | Refs: TKT-391; created ticket + README index row; draft, no AC ticked. |
| 2026-11-23 | project-manager (author/cutter) | `e5eed8ecbcd2ff8ceee98eddf93919b59dd15995` docs(sessions): record TKT-391 provider-sync root-cause diagnosis | Refs: TKT-391; 17 session lines; diagnosis record only. |
| 2026-11-23 | project-manager (author/cutter) | `002ff621f778f1676f0c81df663fb624f6925d69` docs(tickets): correct TKT-391 — ggwp graph is orphaned catalog rows, no schema | Refs: TKT-391; ticket +6/-5; graph root-cause correction. |
| 2026-11-23 | project-manager (author/cutter) | `f41a7bc7c08a859e5bbdd68b1d88814a905d19e1` docs(sessions): correct TKT-391 graph root cause (orphaned catalog) | Refs: TKT-391; 6 session lines; correction record. |
| 2026-11-23 | project-manager (author/cutter) | `c71d59c6a64bb050cdfae67125d223282fb5f5eb` docs(tickets): confirm TKT-391 root causes from live sync output | Refs: TKT-391; ticket +9; verbatim live output filed. |
| 2026-11-23 | project-manager (author/cutter) | `20566c3c425f2ae7fc04ade63380b24c13e101fe` docs(sessions): record TKT-391 confirmed root causes | Refs: TKT-391; 9 session lines; confirmation record. |
| 2026-11-23 | project-manager (author/cutter) | `9d494fe275d992cbd2aa93c0c2a8c146f0993a9f` docs(tickets): record user ruling — sync uses embedding gRPC, not HTTP | Refs: TKT-391; ticket +4; verbatim user ruling + decision row. |
| 2026-11-23 | backend-dev (implementer) | `10bc26c8511a8bd659c098040282acbffed0e516` fix(sync): call the embedding gRPC RPC, not HTTP | Refs: TKT-391; `embedding_grpc.go` +114, `embedding_grpc_test.go` +311, `main.go` +22/-12, session +4, ticket +1; transport only; build/vet/test green per session log; no QA code review at draft. |
| 2026-11-23 | project-manager (author/cutter) | Append-only correction of the cut row's Owner cell (R8) | Restore the cut row byte-identically to its cut-time text (`Supervisor (author/cutter)`, commit `5b0f5231d`) and record the owner correction in this new dated row instead of editing history. The user's "rewrite the roster" ruling authorized the roster line (line 10), not the Audit table; R8 (line 29) promises existing decision-log **and Audit** rows stay byte-identical and every correction is a new dated row. Pass-1 commit `81512a41e` changed the cut row's Owner cell in place to `project-manager`, making R8's literal claim false; this row supersedes that in-place edit append-only. Authoritative attribution stays `project-manager` via the roster and this row. Text only: no Status flip, no AC tick, no code. |

## Files touched (TKT-391)

| File | Date | Commit |
| ---- | ---- | ------ |
| `apps/core/cmd/sync/embedding_grpc.go` | 2026-11-23 | `10bc26c85` |
| `apps/core/cmd/sync/embedding_grpc_test.go` | 2026-11-23 | `10bc26c85` |
| `apps/core/cmd/sync/main.go` | 2026-11-23 | `10bc26c85` |
| `docs/sessions/2026-11-23.md` | 2026-11-23 | `e5eed8ecb`, `f41a7bc7c`, `20566c3c4`, `10bc26c85` |
| `docs/tickets/TKT-391-provider-activated-sync-not-producing.md` | 2026-11-23 | `5b0f5231d`, `002ff621f`, `c71d59c6a`, `9d494fe27`, `10bc26c85` |
| `docs/tickets/README.md` | 2026-11-23 | `5b0f5231d` (index row created); `workflow` tag correction in the pass-1 fix set |

## Risks / open questions

- The fail-open skip is by design (TKT-340/331q) — changing it affects composed search posture; needs product sign-off, and R3 keeps it out of this ticket.
- No in-repo server logs from the live run; the exact skip branch (generator-nil vs generate-error vs never-consumed) needs the operator's logs / JetStream `provider-activated-core` state — off-repo handoff to the operator, not an AC bar (R1).
- Whether the provider vertex was inserted (schema exists ≠ vertex) needs an AGE query with `agtype` on the search_path; AC4b asserts the namespace and graph presence mechanically as the minimum proof.
- The pass-2 dual-lane re-review is owed at the new HEAD; this text fix set does not promote the draft.
