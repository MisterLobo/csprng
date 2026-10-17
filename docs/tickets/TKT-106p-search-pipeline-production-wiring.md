<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Search pipeline production wiring — instantiate the composed orchestrator + wire the 106f seams (per the ruled topology)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, architecture
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-17
- **Linked sessions:** `docs/sessions/2026-10-17.md`
- **Parent:** `docs/tickets/TKT-106-search-pipeline-implementation.md` (`in-progress`). **This is `TKT-106p`, a lettered slice of that parent** — the production-instantiation lane that `TKT-106f` deferred to and the proto-delta handoff `TKT-106o` named. Letters `a`–`o` are taken; `p` is the next free suffix.
- **Topology resolved per:** [ADR-018a](../../docs/adr/ADR-018a-search-enrichment-placement.md) (accepted 2026-10-09; D1 — v1 request path is `N→P→G→N`, Stage 6 enrichment is a versioned **in-process Go module**, R is out of the request path) and the `TKT-106j` ruling that **Go/core owns the database connection and Python is a gRPC client only**.
- **Depends on:** `TKT-106g` (composed orchestrator, `apps/core/internal/pipeline/`, built at commit `b19716e5`); `TKT-106f` (observability/audit/delivery primitives, `done`); `TKT-106o` (gateway discovery HTTP face, `done`); `TKT-106n` (embeddings write seam, `done`). All are consumed as landed contracts — none is edited by this ticket.
- **References:** `docs/architecture/search-pipeline.md` (stage table), `docs/architecture/consumer-discovery.md` §1 (five-rule contract), `proto/csprng/search/v1/search.proto`, `apps/core/internal/pipeline/` (composed path), `docs/sessions/2026-10-17.md` (the e2e wiring verification, commit `365f2665`).

## Goal

Make the composed search pipeline (Stages 4–7 plus the Stage 8 audit boundary) the **production call path** the ruled topology mandates, so a gateway `/api/v1/discovery/ranked` request traverses retrieval → availability → enrichment → ranking → audit as one in-process Go call path, and the `TKT-106f` observability/audit seams have their production call sites. When this ticket is done, the ruled topology is wired end-to-end and a mechanical inventory proves each hop has a non-test caller.

## Background / context

ADR-018a D1 (`docs/adr/ADR-018a-search-enrichment-placement.md:43`, accepted 2026-10-09) settles the v1 request path as **`N→P→G→N`**: semantic search → schedule filter → graph enrichment (in-process Go module) → rubric ranking → audit → encrypt. The composed Go call path for Stages 4–7 **exists and its in-package suite is green**, built by `TKT-106g` at commit `b19716e5` (`apps/core/internal/pipeline/orchestrator.go:127`, `Run` at `:181`; package owner declared at `apps/core/internal/pipeline/doc.go:2`). `TKT-106g` AC1–AC4 are ticked.

**What is missing is production reachability.** The 2026-10-17 e2e wiring verification (session section, commit `365f2665`) found the composed path has **zero non-test importers** and `Orchestrator{` appears only in `*_test.go`; the gateway's `POST /api/v1/discovery/ranked` calls bare `SemanticRetrieval.Retrieve` (`apps/gateway/src/discovery/backends.ts:68`, `:152-156`), i.e. **Stage 4 only**, so it returns `1 - cosine` candidates rather than the rubric-ranked set. The `TKT-106f` observability/audit primitives likewise have **no production call sites** — `TKT-106f` explicitly deferred them: `docs/tickets/TKT-106f-observability-audit.md:108` records the stage-boundary call sites as owned by **the integration lane** once the orchestrator is production-instantiated. `TKT-106o` named the proto delta + Stage-5 wiring as a handoff to a new ticket (`docs/tickets/TKT-106o-discovery-http-endpoints.md:114`, `:120`).

There is also a **silent transport gap**: `proto/csprng/search/v1/search.proto` exposes only per-stage RPCs (`Retrieve` `:26`, `FilterByAvailability` `:41`, `StoreEmbeddings` `:46`) — no RPC runs the composed pipeline. ADR-018a fixes the topology but is silent on the transport seam; this ticket commits to one (see `## Implementation details` and the Decision log) so the wiring is implementable without inventing contracts.

This ticket is the integration lane `TKT-106f` deferred to and the proto-delta handoff `TKT-106o` named. It adds no new pipeline stage and changes no landed module's contract; it instantiates and wires what already landed.

## Scope

- In scope:
  - A production constructor that instantiates `pipeline.Orchestrator`, wiring the landed concrete seam satisfiers: `Retriever` = `*server.SemanticRetrievalGRPCServer` (`apps/core/internal/server/semantic_retrieval_grpc.go:48`, `Retrieve` `:57`) and `AvailabilityFilter` = `*schedule.Engine` (`apps/core/internal/schedule/engine.go:49`, `Filter` `:70`). Home: `apps/core/internal/server/` (see `## Implementation details`).
  - An **additive** composed gRPC entry on the existing `SemanticRetrieval` service (proto delta) whose handler runs `pipeline.Orchestrator.Run`; regenerated core + gateway stubs.
  - Gateway re-point: `apps/gateway/src/discovery/` gains the composed method on its `SearchBackend` seam and `POST /api/v1/discovery/ranked` calls it instead of bare `Retrieve`. Stage 5 is composed in-process by the orchestrator, so the gateway does **not** call the `FilterByAvailability` RPC.
  - Wiring the `TKT-106f` seams into the orchestrator: `observability.LogStageBoundary` + `observability.StartStageSpan` at each of the four stage boundaries, `observability` metrics, `audit.EmitStageAudit` at the audit boundary, and `observability.Deliver`/`EncryptResult` at Stage 8.
  - A production `audit.SearchAuditWriter` implementation that writes `tenant.search_audit_log` under the per-request schema-scoped handle.
  - A mechanical **wiring-inventory** verification bar (a Go test + recorded `rg` evidence) proving each ruled-topology hop has a non-test caller.
  - The missing compile-time seam assertion (`var _ pipeline.Retriever = ...`) the inventory found absent (`orchestrator_test.go:884-888` names a test that asserts only `AvailabilityFilter`).
- Out of scope / non-goals:
  - **The embeddings ingest caller.** `TKT-106n` lands the write seam; the caller belongs to the provider-registration lane — `docs/tickets/TKT-106n-provider-embeddings-ingest-writer.md:48` ("the journey lands the caller") and `:170` ("Owner of the caller: the provider-journey lane as a follow-up call-site ticket"). **Owning lane: TKT-050 family.** Named handoff, not this ticket's AC.
  - **Front-half web config** (`NEXT_PUBLIC_GATEWAY_URL` is set only by `apps/web/scripts/dev.sh:54`, absent from `apps/web/.env`/`.env.example`). **Owning lane: frontend.** Named handoff.
  - **The 768-vs-1536 tenant parity test fix** (`apps/core/internal/provision/tenant_tables_test.go:215-230` omits `000038_provider_embeddings_dimension.up.sql`; currently red). **Owning lane: database.** Named handoff.
  - Any change to a landed module's contract, weights, or fallback semantics (`TKT-106c`/`106d`/`106e`/`106j` own those).
  - `TKT-106g`'s library composition and its in-package/live-proof ACs — retained there; this ticket consumes the package, it does not re-compose it.
  - Audit persistence and retention enforcement (`TKT-126` owns those; `search_audit.go:31-33`).
  - Gateway-to-core auth hardening / mTLS — `TKT-106f` AC8 mTLS stays `DEFERRED`; this ticket only preserves the existing bearer-token forwarding.
  - New proto services beyond the one additive composed RPC named below.

Boundary rule (interfaces this ticket CONSUMES, and where each half sits):
  - `pipeline.Orchestrator` (owned by `TKT-106g`): this ticket **instantiates and calls** it; it does not change its `Request`/`Result` shapes or stage order.
  - `observability.*` + `audit.SearchAuditWriter` (owned by `TKT-106f`): this ticket **calls** them at the stage boundaries and **implements** the `SearchAuditWriter` production type; `TKT-106f` owns the seam signatures.
  - `SemanticRetrievalGRPCServer` + `schedule.Engine` (owned by `TKT-106j`/`TKT-106c`): this ticket **passes them as the orchestrator's seam satisfiers**; their behaviour is untouched.
  - Gateway `SearchBackend` (owned by `TKT-106o`): this ticket **extends** the seam with the composed method and re-points the `/ranked` route; `TKT-106o` owns the endpoint envelope.

## Implementation details

- **Composed transport (committed):** extend the existing service with ONE additive RPC — `rpc Search(SearchRequest) returns (SearchResponse)` on `service SemanticRetrieval` in `proto/csprng/search/v1/search.proto`. `SearchRequest` reuses the `RetrieveRequest` field set (envelope, int8 vector, model version, top_n) and adds no caller-chosen tenant field. `SearchResponse` carries the ranked candidate list plus per-stage metadata (candidate counts in/out, `rubric_version`, degraded/graph-fallback flag). Regenerate core (`apps/core/internal/grpc/pb/...`) and gateway (`apps/gateway/src/proto/...`) stubs. Additive: the Python `P` client keeps calling `Retrieve` unchanged.
- **Production wiring home:** a new `apps/core/internal/server/pipeline_wiring.go` exposes a constructor that builds `pipeline.Orchestrator` with the two concrete satisfiers; `server.go` registers the composed handler alongside the existing `RegisterSemanticRetrievalServer` call (`server.go:930-934`). Reachability chain: `apps/core/cmd/core/main.go:25` → `server.Run` → `RunWithDeps`.
- **Tenant:** the tenant id is read ONCE from the verified `*authz.TenantContext` in the composed handler and threaded to the orchestrator; it is never taken from the request body (matching `orchestrator.go` Request having no tenant field, `TKT-106g` decision 2026-10-14).
- **Stage → seam map (the exact call sites this ticket wires):**
  1. Stage 4 semantic retrieval → `Retriever.Retrieve` (`*SemanticRetrievalGRPCServer`)
  2. Stage 5 availability filter → `AvailabilityFilter.Filter` (`*schedule.Engine`)
  3. Stage 6 graph enrichment → the in-process `internal/enrich` Go module
  4. Stage 7 rubric ranking → `internal/ranking`
  5. Stage 8 audit/delivery → `audit.EmitStageAudit` then `observability.Deliver`/`EncryptResult`
  `LogStageBoundary` + `StartStageSpan` fire at each boundary of stages 4–7.
- **Audit record shape (pinned by `TKT-106f`):** `EnvelopeHash, StageName, CandidateCountIn, CandidateCountOut, RubricVersion, ESTScoreComponents, FinalRankedIds`. The production `SearchAuditWriter` writes `tenant.search_audit_log` under the per-request `NewSchemaScopedDB` handle; best-effort for delivery, mandatory for compliance (a failed write must not block the result).
- **Boundary rule:** this ticket owns the proto delta + core handler + gateway caller + the audit writer implementation; `TKT-106f` owns the seam signatures, `TKT-106g` owns the orchestrator internals, and the ingestion caller is explicitly the provider-journey lane's.

## Prerequisites

- **Live infra (for the audit-write bar, AC9):** the sanctioned scratch Postgres, DSN `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` (port **15432**, never 5432; role `csprngtest_app` is `NOSUPERUSER` + `NOBYPASSRLS` so the RLS path is actually evaluated). HOW: `CSPRNG_RLS_TEST_DATABASE_URL` env var; Tilt resource `pgtest` (port-forward `15432`). Owner: the venue lane. **STOP LINE:** probe 15432 before concluding the venue is down; a closed port means the pod is not scheduled — record the missing path and stop, never substitute a mock or fall back to 5432.
- All other ACs are hermetic (Go tests + `rg`), requiring no live infra.

## Plan

1. backend-dev: add the additive composed RPC to `proto/csprng/search/v1/search.proto` and regenerate the core + gateway stubs.
2. backend-dev: build `apps/core/internal/server/pipeline_wiring.go` — instantiate the orchestrator with the two concrete satisfiers and register the composed handler; land AC1/AC2/AC3/AC4.
3. backend-dev: wire the `TKT-106f` seams into the orchestrator's stage boundaries (log/span per boundary, metrics, `EmitStageAudit`, `Deliver` at Stage 8) and implement the production `SearchAuditWriter`; land AC6/AC7/AC8.
4. backend-dev: re-point the gateway `SearchBackend` seam and `POST /api/v1/discovery/ranked` to the composed entry; land AC5a/AC5b.
5. backend-dev: land the wiring-inventory test and the venue-backed audit-row test; land AC9/AC10.
6. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
7. Lead close-out (owner: backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-17 | Composed transport is an ADDITIVE `Search` RPC on the existing `SemanticRetrieval` service | ADR-018a fixes the topology but is silent on how `N` reaches the composed `G` path; the proto today exposes only per-stage RPCs. An additive RPC keeps one service and one client adapter, is backward-compatible for the Python `P` client (which keeps calling `Retrieve`), and gives the gateway a single composed call instead of orchestrating Stages 5–7 across the wire. | Re-pointing `Retrieve` to run the orchestrator (rejected: `Retrieve` is contractually Stage 4 only and is the `P` client's stable entry — changing its semantics is a breaking contract change); a new gRPC service (rejected: a second service and second client wiring for one caller); exposing `enrich`/`rank` as their own RPCs (rejected: ADR-018a D2 makes enrichment an IN-PROCESS module with no boundary, and Stage 7 is pure in-G logic — a wire hop for either reintroduces the crossings ADR-018a deleted) |
| 2026-10-17 | Orchestrator instantiation home is `apps/core/internal/server/` (a new `pipeline_wiring.go`), reachable from `RunWithDeps` | The gRPC server already lives in this package and already owns the concrete `SemanticRetrievalGRPCServer` and the `schedule.Engine` construction (`semantic_retrieval_grpc.go:249`), so the composer belongs beside the types it binds; `server.go:930` is the production registration site. | A new `internal/pipelinewiring` package (rejected: adds a package for one constructor and splits the wiring from the server it serves); wiring in `cmd/core/main.go` (rejected: `main.go` is a thin bootstrap that delegates to `server.Run`; construction belongs behind it for testability) |
| 2026-10-17 | This ticket is the integration lane `TKT-106f` deferred its stage-boundary call sites to | `TKT-106f:108` records the deferral verbatim and `TKT-106f:167` records it as a legitimate deferral, not a waiver — so the work is owed to a named lane, not dropped. Naming it here (rather than reopening `done` `TKT-106f`) respects the append-only close. | Reopening `TKT-106f` (rejected: it is `done`; its seam signatures are the contract this ticket consumes, not edits); folding it into `TKT-106g` (rejected: `TKT-106g` owns library composition + proof, and its close is already gated on its own ACs) |
| 2026-10-17 | The embeddings ingest caller and the 768-vs-1536 parity fix are named handoffs, NOT ACs here | `TKT-106n:48` and `:170` assign the ingest caller to the provider-journey (TKT-050) lane, and the parity fix lives in the provision test (database lane). Putting either inside this ticket's AC set would make one close bar depend on a second lane, which the template's one-lane rule forbids. | Absorbing both (rejected: two owners, one close bar); leaving them unnamed (rejected: a silent gap is how both stay unfixed — they are recorded here and in the session follow-ups) |
| 2026-10-17 | Authored `draft`; the promotion review-loop must clear before dispatch | The standing draft-ticket pre-flight is a gate before promotion/dispatch; the transport seam this ticket commits to (the additive `Search` RPC) is the one detail ADR-018a does not settle, so it must survive the two-lane review before an implementer starts. | Authoring as `open` (rejected: self-issues the promotion the pre-flight is meant to grant); authoring without a committed transport (rejected: the template's impl-details rule requires the seam be fixed in the ticket, not left to the implementer) |

## Acceptance criteria

Every AC names its own pass bar — the exact command and the expected output or exit code. Go commands run from the repository root (the `go.work` resolves `./apps/core`). Where a test name is named, the implementer creates a test with that name; the bar is satisfiable only by its green run.

- [ ] AC1: The orchestrator is instantiated by a production (non-test) call site. Pass bar: `rg -n 'pipeline\.Orchestrator' apps/core --glob '!**/*_test.go'` → exit 0 with at least one hit under `apps/core/internal/server/`.
- [ ] AC2: The production constructor wires both landed seam satisfiers. Pass bar: `rg -n 'Retriever:|AvailabilityFilter:' apps/core/internal/server/ --glob '!**/*_test.go'` → exit 0 with both keys present.
- [ ] AC3: The composed gRPC entry exists on the `SemanticRetrieval` service. Pass bar: `rg -n 'rpc Search\(' proto/csprng/search/v1/search.proto` → exit 0.
- [ ] AC4: The composed handler runs the orchestrator through Stages 4→7 in order. Pass bar: `go test ./apps/core/internal/server/ -run TestComposedSearchRunsOrchestrator -count=1 -v` → exit 0.
- [ ] AC5a: The gateway `/api/v1/discovery/ranked` route calls the composed entry, not bare `Retrieve`. Pass bar: `rg -n '\.search\(|composedSearch' apps/gateway/src/discovery/backends.ts` → exit 0.
- [ ] AC5b: The gateway discovery suite is green after the re-point. Pass bar: `npx jest discovery --silent` run **from `apps/gateway`** → exit 0.
- [ ] AC6: The `TKT-106f` observability package has a production caller (baseline today: none). Pass bar: `rg -l 'internal/observability' apps/core --glob '!**/*_test.go'` → exit 0 with at least one file.
- [ ] AC7: A composed search emits a stage-boundary log record/span at each of the four boundaries. Pass bar: `go test ./apps/core/internal/server/ -run TestComposedSearchEmitsStageBoundaries -count=1` → exit 0 (asserts four boundaries).
- [ ] AC8: A production `SearchAuditWriter` implementation exists. Pass bar: `rg -n 'func .*WriteSearchAudit' apps/core --glob '!**/*_test.go'` → exit 0 with at least one hit.
- [ ] AC9: A composed search writes exactly one `tenant.search_audit_log` row on the sanctioned venue. Pass bar: `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable go test ./apps/core/internal/server/ -run TestComposedSearchWritesAuditRow -count=1` → exit 0; the test FAILS (never skips) when the venue is absent.
- [ ] AC10: Each ruled-topology hop is reachable from production construction. Pass bar: `go test ./apps/core/internal/server/ -run TestPipelineWiringInventory -count=1 -v` → exit 0.
- [ ] AC11: The scoped Go suite is green. Pass bar: `go test ./apps/core/internal/server/... ./apps/core/internal/pipeline/... -count=1` → exit 0.
- [ ] AC12: Static analysis clean on the scoped packages. Pass bar: `go vet ./apps/core/internal/server/... ./apps/core/internal/pipeline/...` → exit 0, zero output.
- [ ] AC13: Status and index updated at close. Pass bars: `grep -n 'Status:\*\* done' docs/tickets/TKT-106p-search-pipeline-production-wiring.md` → exit 0 after the close commit; `grep -n 'TKT-106p' docs/tickets/README.md` → exit 0 with the row's Status cell reading `done` (the index is owned by project-manager / the Supervisor and mirrored in the same pass, never edited by this lane mid-flight).

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<go test ./apps/core/internal/server/... ./apps/core/internal/pipeline/... -count=1>  → <exit 0 + summary>
<go vet ./apps/core/internal/server/... ./apps/core/internal/pipeline/...>            → <exit 0, zero output>
<rg -l 'internal/observability' apps/core --glob '!**/*_test.go'>                    → <exit 0, file list>
<CSPRNG_RLS_TEST_DATABASE_URL=... go test ./apps/core/internal/server/ -run TestComposedSearchWritesAuditRow -count=1>  → <exit 0, one audit row>
```

## Files touched (TKT-106p)

Filled at close, one row per file, each with the full 40-character commit SHA that introduced it. No SHA, no traceability; no traceability, no close.

| Path | Description | Commit |
| ---- | ----------- | ------ |
| `docs/tickets/TKT-106p-search-pipeline-production-wiring.md` | Ticket cut (this file) | pending — filled at close |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `go test ./... -coverprofile=coverage.out` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- **Transport name is the one unsettled detail.** ADR-018a fixes the topology but not the wire seam; this ticket commits to an additive `Search` RPC. If the architect rules a different seam (or that `Retrieve` should subsume composition), AC3/AC4/AC5a re-point — the behavioural bars (composed run, stage boundaries, audit row) are unaffected. Flagged for the pre-flight review.
- **Proto delta coordination.** Regenerating stubs touches `apps/core/internal/grpc/pb/...` and `apps/gateway/src/proto/...`; the change is additive so the Python `P` client's `Retrieve` is unaffected, but the generated-file diffs must be reviewed as contract changes.
- **No mocks on the composed path.** The wiring bar must drive the real orchestrator; a mock standing in for the composed call would reproduce the exact "N green parts" failure this ticket exists to close.
- **Venue.** AC9 needs port 15432 armed; a missing venue is a recorded STOP, never a skip.
- **Workspace is dirty with other lanes' work; stage only owned files** — path-scoped `git add -- <paths>` with every path named explicitly. Never `git add -A`, `git add .`, `git commit -a`, `git stash`, `git restore`, or `git reset --hard`. `docs/tickets/TKT-106g-e2e-integration.md` and `docs/tickets/README.md` carry other lanes' uncommitted changes — this ticket adds only its own row and never absorbs theirs.
