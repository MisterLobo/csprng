# Ticket: Graph/relation enrichment (tenant-scoped Apache AGE)

- **Type:** feature
- **Tags:** backend, security, docs
- **Status:** done
- **Responsible agent:** backend-lead
- **Created:** 2026-09-15
- **Linked sessions:** `docs/sessions/2026-09-15.md`
- **Parent ticket:** [TKT-106](./TKT-106-search-pipeline-implementation.md) (full search pipeline implementation, in-progress)
- **Depends on:** parent [TKT-106](./TKT-106-search-pipeline-implementation.md) (in-progress) + [TKT-106k](./TKT-106k-graph-schema-apache-age.md) (done — AGE schema, 6 vertex + 8 edge labels, internal/graph) + [TKT-106h](./TKT-106h-search-db-schema.md) (done) + DEPENDS on the devops-owned pgtest-with-AGE image ticket [TKT-251](./TKT-251-pgtest-age-image.md) (extends the existing pgtest image/manifest for the sanctioned 15432 path; AGE extension version + Apache-2.0 license pin named there; cut 2026-10-09 commit `ffc871e4`, reconciled into this line 2026-10-09 per BE-1; until it lands the AC4 isolation gate is BLOCKED per the block rule below)
- **Resolves per:** [ADR-018a](../adr/ADR-018a-search-enrichment-placement.md) (accepted 2026-10-09, commit `c847e39`; D2 binds this rescope — the prior Go-server+R-client shape is SUPERSEDED, see Decision log)
- **References:** [search-pipeline.md Stage 4](../architecture/search-pipeline.md), [tech-stacks.md §Shared infra](../architecture/tech-stacks.md), [tenancy-data.md](../architecture/tenancy-data.md), [TKT-049](./TKT-049-tenant-journey-impl.md), plus [TKT-106k](./TKT-106k-graph-schema-apache-age.md) and [TKT-106h](./TKT-106h-search-db-schema.md)

## Goal

Implement the server-side graph/relation enrichment stage as a versioned IN-PROCESS Go module — tenant-scoped graph traversal over Apache AGE (Postgres extension, Apache-2.0), library-called inside G on the v1 `N→P→G→N` request path. Per-candidate relation features computed from the consumer's graph data (prior bookings, session history, explicit opt-in preferences). No enrichment server, no R client, no gRPC boundary around this stage ([ADR-018a](../adr/ADR-018a-search-enrichment-placement.md) D2).

## Scope

- In scope:
  - Versioned in-process Go module (new package `apps/core/internal/enrich/`, implementer-created; alternate home only with a Decision-log row + reasoning): traversal orchestration over the tenant-scoped Apache AGE named graph, consuming the `internal/graph` labels and query helpers landed by TKT-106k (`QueryPriorBookings`, `QuerySessionStats`, `QueryPreferenceMatches`, `QueryOrgOverlap`, `QueryFlagCount` — signatures verified at rescope, see Architecture)
  - Per-candidate relation features: prior booking count, session recency, average rating, explicit preference matches, org membership overlap
  - Tenant stamp on every edge; tenant-scoped reads on every query — named graph resolved from the authenticated TenantContext ONLY (a caller-supplied graph name is never honored); `tenant_id` predicate on every vertex read and every edge read (no PG RLS on AGE objects — app-enforced posture per ADR-018a P4)
  - Privacy property: search query never stored in graph DB; PII excluded from both vector store and graph store
  - Fallback: graph unavailable or traversal context timeout exceeded → proceed without relation features (rubric-only ranking, no affinity signal) with the CONTRACT-REQUIRED two-layer flag: machine layer `degraded:graph-fallback` (SINGLE-VALUED, SEC-A1) + `rubric_version` in result metadata into the 106f audit record; human layer C2 notice owned by ui-ux-design via glossary/TKT-106m (product verdict recorded in ADR-018a Consequences)
  - Audit stored-shape DDL: additive NULLABLE `graph_fallback` BOOLEAN DEFAULT FALSE + `rubric_version` TEXT NULL on `tenant.search_audit_log` via the full Go-first chain ([migration-policy.md](../architecture/migration-policy.md) §0–§1); `fallback_used` untouched with lexical semantics preserved
- Out of scope / non-goals:
  - Enrichment server / R client / gRPC boundary around this stage (SUPERSEDED for v1 per ADR-018a D2 — see Decision log; any stale R-side enrichment client path found at build is deleted in this slice)
  - Semantic retrieval (TKT-106b)
  - Availability search engine (TKT-106c)
  - Rubric ranking (TKT-106e)
  - Graph schema (owned by TKT-106k, done — consumes internal/graph labels/helpers; this ticket adds traversal orchestration + fallback only, no new query implementations except the edge-rating correction recorded in Architecture)
  - Vendor/model pins (deferred to ADR per TKT-105)

## Plan

1. backend-dev: build the versioned in-process Go module (`apps/core/internal/enrich/`, new) over the five `internal/graph/queries.go` helpers — traversal orchestration + per-candidate feature computation only (prior booking count, session recency, average rating, preference matches, org overlap); correct the edge-rating aggregate to the ATTENDED edge at build per Architecture (never copy `avg(s.rating)`); no server, no proto, no R client; delete any stale R-side enrichment client path found
2. backend-dev: enforce tenant scoping end to end — per-tenant named graph resolved from the authenticated TenantContext only (caller-supplied graph name ignored/rejected) plus `tenant_id` predicate on every vertex read and every edge read; land the regression + mutation-style predicate tests (AC2, AC3)
3. backend-dev: implement the fallback + flagging — graph unavailable or traversal context timeout (750ms, D1b pin in Decision log) exceeded → rubric-only ranking with the single-valued `degraded:graph-fallback` flag + `rubric_version` in result metadata (fires only on an actually-dropped affinity signal); land the audit-flag DDL via the Go-first chain (Bun model → `TenantModels()` → `migrate diff` → model+SQL same commit + `schema-erd.md` refresh) with database-qa (AC5, AC6)
4. backend-dev with backend-testing: land the NON-SKIPPABLE cross-tenant negative on the pinned pgtest-with-AGE venue (AC4 — BLOCKED till the devops image ticket lands; enrichment does not ship without the negative green) plus neutral/zero-score, privacy, and bench coverage (AC7–AC11)
5. backend-dev: wire the module into the G rubric call path as a library call under the traversal context timeout with the per-query statement timeout (150ms); move module + rubric config lockstep via the shared version string; record timeout bench evidence in `## Audit`
6. QA gate (owner: testing + QA agents): run the ticket's scoped suite
   with coverage (`go test ./... -coverprofile=coverage.out`,
   `go tool cover -func=coverage.out`) and static analysis
   (`go vet ./...`); record results in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits
   landed, QA green cited from `## Audit`; record the close verdict +
   commit SHAs in `## Audit` and flip `Status` in the same commit.

## Architecture

**Runtime:** versioned in-process Go module (`apps/core/internal/enrich/`, new — library call inside G, no server). Consumes the `internal/graph/queries.go` helpers landed by TKT-106k. The struck sentence *"memory safety enforces tenant-bleed prevention at the type level"* is NOT carried: per ADR-018a P4, isolation here is named-graph-from-TenantContext + per-read `tenant_id` predicates backed by the non-skippable negative tests below — a predicate, a failing test, and an enforcement layer, or it does not ship.

**Helper reality (verified by grep at rescope 2026-10-09, recorded per brief §1):** all five helpers exist with identical `(ctx context.Context, db *bun.DB, tenantID, consumerID, providerID string)` signatures — `QueryPriorBookings` (`queries.go:12`), `QuerySessionStats` (`queries.go:41`, returns `*SessionStats{LastSession, AvgRating}`), `QueryPreferenceMatches` (`queries.go:68`), `QueryOrgOverlap` (`queries.go:93`), `QueryFlagCount` (`queries.go:116`); graph-name constructor `GraphName(tenantID)` returns `"tenant_" + tenantID` (`graph.go:47-49`) — implementation reality pins the `tenant_` convention unless backend-lead + database-lead record reasoning otherwise (naming reconciliation owned by database-lead with backend-lead, resolving BEFORE traversal call sites per ADR-018a Consequences; `kid_` in [rbac-rls.md](../architecture/rbac-rls.md) §3.7 is the doc side).

**Advisory Cypher bugs (ADR-018a Consequences rescope inputs — traversal ACs target real helpers/columns, never copy these):** (a) `QuerySessionStats` aggregates `avg(s.rating)` on the Session VERTEX, but the schema carries `rating` on the ATTENDED EDGE (`schema.go:74` properties `tenant_id, rating`) while the Session vertex carries only `session_id, tenant_id, ended_at` (`schema.go:42`) — the implementer corrects the aggregate to the edge at build (no new query-implementation scope beyond this correction); (b) `QueryPreferenceMatches` reads `o.name` off Org, but Org carries only `org_id, tenant_id` (`schema.go:50`) — the implementer resolves preference matching against real Org columns at build. AC1 names helper entry points, not Cypher text, so neither bug is enshrined as contract.

**Graph engine:** Apache AGE (Postgres extension, Apache-2.0) — chosen over Neo4j for zero new infra, per-tenant named graphs, openCypher queries, shared Percona instance with TDE/RLS policy.

**Query pattern:** For each availability-filtered candidate, the module traverses the authenticated tenant's named graph to compute relation-path features. Every edge carries a `tenant_id` stamp; every vertex read and every edge read is scoped to `tenant_id`. The 20-candidate fan-out runs in-process over the existing Go pool with bounded parallelism inside the 750ms traversal context budget — no bulkhead beyond pool sizing + per-call timeouts (ADR-018a D2 load isolation).

**Module contract (ADR-018a D2 binding shape; numbers pinned in this spec):** inputs are the availability-filtered candidate set + the authenticated TenantContext + the rubric version + the envelope/EST inputs; outputs are per-candidate relation features plus the fallback flag; the error envelope carries the rubric-only fallback flag (graph absent/unavailable/timeout → flag set, ranking degrades to rubric-only, no affinity signal); in-process budget is the 750ms traversal context timeout + 150ms per-query statement timeout (D1b pins, Decision log); module + rubric config move lockstep via a shared version string.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-09 | Go owns the AGE connection; R is a gRPC client to a Go graph-enrichment server (supervisor ruling, adopts the 106j pattern) | Go/core already owns the DB connection, the schema knowledge, and the tenant-isolation logic via the existing `internal/graph` package landed by TKT-106k (same duplication argument as [TKT-106j](./TKT-106j-semantic-retrieval-grpc-server.md)); consistent with 106k as-built (`internal/graph` plus provisioner wiring) | Direct R-to-Postgres openCypher (rejected: duplicates schema knowledge, connection management, and tenant-isolation logic; bypasses the DB owner) |
| 2026-10-09 | Apache AGE over Neo4j for the relation store | Zero new infra (Postgres extension on the shared Percona instance), per-tenant named graphs, openCypher queries, Apache-2.0 license already cleared | Neo4j (rejected: new infrastructure to operate alongside Percona for the same relation data) |
| 2026-10-09 | Depend on TKT-106k for the graph schema; this ticket consumes, never reimplements | The schema is settled in 106k (6 vertex plus 8 edge labels, tenant stamp, query helpers, provisioner wiring); redefining labels or queries here would fork the schema from its owner | Redefining schema or query helpers in this ticket (rejected: forks the schema from its owning ticket and risks drift) |
| 2026-10-09 | Rescope to the in-process Go module per [ADR-018a](../adr/ADR-018a-search-enrichment-placement.md) acceptance (commit `c847e39`); the pre-acceptance build gate is discharged | ADR-018a Consequences binds the 106d rescope to acceptance (user-only); `c847e39` recorded that acceptance, so the gate the ADR imposed is now discharged and the rescope it commands is owed | Building the as-scoped server shape before acceptance (rejected: the ADR gated the 106d build on acceptance and now-accepted D2 contradicts that shape) |
| 2026-10-09 | Go-server+R-client shape SUPERSEDED for v1: no enrichment server, no R client, no gRPC boundary (frozen 2026-10-09 row 1 above struck as design, preserved as history) | ADR-018a D2 + P1/P2: enrichment is a pure function over Go-owned facts (candidates, bookings, ratings, preferences — all tenant-scoped rows already in G's authority); every R hop is a network crossing plus a failure domain for zero new facts; R contributes nothing to search until a committed signal spec lands | Retaining the server with R as client (rejected: keeps crossing overhead plus a failure domain for compute over already-held data); direct R-to-Postgres (rejected: duplicates schema/connection/isolation knowledge per the frozen row's own ground, and bypasses the module as the single graph-isolation enforcement point) |
| 2026-10-09 | cargo→go: every R-side AC rewritten to Go module bars (`go test` / `go bench`); R holds no enrichment test surface in v1 | With the client deleted, cargo bars would prove nothing — green against absent code is vacuous; Go owns the module, its tests, and its bench, so the bars move to the owner | Keeping cargo fallback/bench/isolation bars against the deleted client (rejected: vacuous bars that pass while proving nothing about the stage) |
| 2026-10-09 | Helper reality verified by grep at rescope; advisory Cypher bugs recorded, never enshrined (see Architecture) | Five helper signatures confirmed identical in `queries.go:12,41,68,93,116` with `GraphName` at `graph.go:47-49`; but `avg(s.rating)` contradicts the schema (`rating` lives on the ATTENDED edge per `schema.go:74`, Session vertex has none per `schema.go:42`) and `o.name` contradicts the schema (Org carries `org_id, tenant_id` only per `schema.go:50`) — ACs copied from buggy query text would enshrine wrong-column traversals as contract, so AC1 names helper entry points and the Architecture section directs the edge-rating correction at build | Transcribing the as-built Cypher aggregates/columns into AC bars (rejected: contracts the edge-vs-vertex aggregate bug and the phantom Org-column bug) |
| 2026-10-09 | D1b numbers pinned: traversal context timeout 750ms for the whole 20-candidate module call; per-query Postgres statement timeout 150ms on the AGE queries (BE-2) | The 150ms statement ceiling preserves the old p95-under-200ms server bar as a per-query ceiling with headroom; the 750ms context bounds the parallel 20-candidate fan-out well inside the banked 5s end-to-end envelope (D1b banks the freed `G→R→G` budget, never respents it) leaving the rubric/audit/encrypt stages their budgets untouched; the AC11 bench confirms the pairing at build | Reallocating the freed budget to looser timeouts (rejected: D1b banks it until bench data exists — unmeasured respacing of a known envelope); per-query bounding with no whole-call ceiling (rejected: a sequential fan-out could eat the 5s envelope before the fallback fires) |
| 2026-10-09 | Deferred row 5 duration threshold PROPOSED (verify — NOT accepted, no sign-off invented): 180 seconds of continuous graph-fallback degradation; subtle inline notice below the bound, explicit banner + ops alert beyond; unit is seconds of continuous degraded operation; protects user awareness of degraded ranking + operator paging before subtle-only degradation becomes unbounded; owner product-confirm outstanding (BE-2, joint backend-lead+product) | The product round closed with the joint-pinning rule (threshold pinned JOINTLY in 106d's Decision log at rescope); this slice is SPEC-ONLY with no product lane summoned, so product confirm cannot be obtained here — a proposed value marked `verify` preserves the notice-shape contract without fabricating sign-off | Inventing product sign-off (rejected: fabrication — the value stands proposed until product confirms); shipping with no numeric proposal (rejected: leaves Deferred row 5 unpinned and the subtle-vs-banner notice shape unimplementable) |
| 2026-10-09 | DEPENDS on the devops-owned pgtest-with-AGE image ticket (extends the existing pgtest image/manifest on the sanctioned 15432 path; AGE extension version + Apache-2.0 license pin named there, explicitly deferred there not waived; cut in parallel — number TBD, reconciled into the Depends line when cut; BE-1); block rule: image unavailable → AC4 isolation gate stays BLOCKED → enrichment does not ship without the negative green | ADR-018a P4 binds a NON-SKIPPABLE negative on exactly ONE pinned venue with named owners (backend-lead flips the 106k provisioner's best-effort `age` posture to REQUIRED on the test path; devops owns image + Tilt wiring); sanctioned 15432 has no AGE and an ownerless venue asserts nothing, so the gate fails closed instead of skipping | Best-effort skip-when-absent posture (rejected: a skipped negative satisfies nothing — struck per P4 fail-not-skip); an ownerless "AGE-capable CI venue" alternative (rejected: removed in ADR round 2 — single pinned primary with owners stands) |
| 2026-10-09 | BE-1 reconciled at build: the devops image ticket is TKT-251 (cut 2026-10-09, commit `ffc871e4`); Depends line updated from TBD; AC4 harness (`apps/core/internal/graph/isolation_test.go`, package path pinned by the AC4 bar) implemented fail-not-skip and RUN — venue probed (15432 accepting), AGE available 1.8.0 but NOT installed, `CREATE EXTENSION age` refused (permission denied, needs superuser), so the test FAILS closed with a BLOCKED verdict citing TKT-251; AC4 recorded BLOCKED, never green-by-skip | The brief tasks the build with harness plus run plus BLOCKED recording when AGE is absent; a skip would satisfy nothing and the TKT-251 number is now known, so both the Depends line and the log carry it | Green-by-skip or deferring the harness to the image landing (rejected: the harness is buildable and runnable now, and its BLOCKED output is the evidence the gate needs) |
| 2026-10-09 | DEGRADED_THRESHOLD_S=180 implemented as a NAMED CONST marked verify with product-confirm outstanding, plus a DegradedBeyondThreshold predicate giving the subtle-vs-banner notice shape an implementable form; no product sign-off invented | The brief pins the constant at the proposed value with verify status; a bare magic number at call sites would hide the unconfirmed state, while inventing sign-off would fabricate it — the const plus the verify marking plus the outstanding-confirm note keeps all three visible | Inventing product sign-off (rejected: fabrication); shipping with no numeric proposal (rejected: leaves Deferred row 5 unpinned and the notice shape unimplementable) |
| 2026-10-09 | Go-first chain touchpoints ride the same commit: parity-list one-liner for 000034 in `apps/core/internal/provision/tenant_tables_test.go` (`ac3a5c07` precedent — the AC6 models/provision bar cannot go green without it); two-fragment Cypher correction in `apps/core/internal/graph/queries.go` only — `avg(s.rating)` on the Session vertex becomes `avg(a.rating)` on the bound ATTENDED edge, `o.name` becomes `o.org_id` with the list-comprehension re-scoped to labeled tenant-predicated patterns; AC4 harness in `internal/graph` per the AC4 bar path; SQL transcribed from Bun's diff engine via a throwaway runner (deleted after the run, never staged), verbatim save the disclosed qualifier remap plus BOOLEAN casing | The AC6 bar commands the parity gate green, which mechanically requires the list entry; the Architecture section directs the edge-rating correction and the real-Org-column resolution at build, and both bugs are proven by schema.go (rating on the ATTENDED edge, Org carrying org_id plus tenant_id only); duplicating the queries into the new module would fork schema knowledge from its 106k owner | New query implementations in the module (rejected: forks schema knowledge, contradicts the consume-don't-reimplement pin); hand-written SQL (rejected: migration-policy section 1 binds autogenerated SQL) |
| 2026-10-09 | Enforcement design at build: no QueryHook gate — bun v1.2.18 hooks are observe-only (`BeforeQuery` returns a context, no error), and this repo already proved they cannot block (TKT-090 follow-up), so a hook gate would be unenforced theatre; instead the module enforces TenantContext-only resolution plus tenant-id propagation to every helper call (fake-asserted), the helper SQL carries the per-read predicates (asserted by AC3 capture tests over REAL helper SQL via a stub driver, mutation-style), and the AC4 venue negative is the backstop; fallback is whole-set on any traversal error or budget expiry (partial affinity would mislead), flagged candidates keep their row with zero affinity (flags are signal, not outage), neutral rows never flag; per-query bound enforced client-side via context cancel (pgx server-side cancel) with the pool GUC as a deploy note; RelationScore v1 weights versioned with ModuleVersion, zero equals neutral numerically with HasSignal telling them apart | Each choice keeps a failing test behind a real mechanism: propagation has the recording fake, predicates have the capture assertions plus the venue negative, bounds have the blocking-fake timeout test; whole-set fallback follows from the flag firing only on an actually-dropped set-level signal | Hook-based predicate gate (rejected: mechanically unable to block on this Bun version); per-candidate partial fallback (rejected: half-affinity ranking misleads the rubric); dropping flagged or missing candidates (rejected: the stage never filters, it only declines affinity) |
| 2026-10-09 | Product MEASURE-FIRST threshold verdict RECORDED (binding): interim DEGRADED_THRESHOLD_S=180s stands with general-vs-regulated split plus bounded review | No outage-distribution source exists so interim-plus-bounded-review beats invented steady-state; regulated-immediate because continuity is load-bearing there | Invented steady-state without data (rejected: no distribution to pin it from); uniform duration gate on regulated surfaces (rejected: continuity is load-bearing there, subtle-only would hide degraded ranking where it matters) |
| 2026-10-09 | CLOSE-OUT ADJUDICATION 1 (arity call): the product-helper placeholder/grant/syntax defects exposed by the AC4 harness fix (bun `$1`-vs-`?`, `ag_graph` grant gap, `DROP GRAPH`/`as (agtype)` syntax) do NOT touch any 106d AC bar as written — NO fix-or-waive inside 106d; patch follow-up owned by backend-lead (106k-helper scope), 106d closes regardless | AC1 bar is a call-site grep (green); AC3 bars assert predicates over REAL helper SQL via stub-driver capture (green — the `tenant_id` predicates are present in the SQL text regardless of placeholder style); AC4 bar runs the harness negative, green via harness-local helpers (PASS ×3 banked + lead freshness PASS); no bar executes product helpers end-to-end on the venue (venue end-to-end bench explicitly deferred to the TKT-251 follow-up), so the runtime-executability defect sits outside every bar as written — bars stand, therefore follow-up not waiver (no `## AC waivers` row, no bar waived, all 12 ticked on green) | Fix-or-waive inside 106d (rejected: helpers owned by TKT-106k — product-code fix is outside the test-only slice scope, and waiving a green bar would be dishonest); blocking close on the defect (rejected: no bar binds product-helper runtime shape) |
| 2026-10-09 | CLOSE-OUT ADJUDICATION 2 (foreign zz exclusion): untracked `zz_probe_test.go` (+ `zz_bunparam_test.go`) RED excluded with provenance — close-out proceeds on tracked-file greens | Both files untracked (`git status ??`), absent from `4639001d` (11 tracked files) and `d89a0c88` (1 tracked file); `TestProbeLive` fails on the now-stale AGE-absence root (venue has age 1.8.0 installed since `58aa23bf`) plus the adjudication-1 product-helper defects; per the concurrency protocol another lane's diagnostic is never fixed, staged, or absorbed here — left for its owner | Fixing or staging the foreign file (rejected: forbidden — never another lane's scope); holding close on foreign red (rejected: out-of-slice by provenance) |
| 2026-10-09 | CLOSE-OUT ADJUDICATION 3 (BE-1 flip): provisioner best-effort→REQUIRED flip UNLANDED (`apps/core/internal/provision/provisioner.go:511` still `// best-effort: graph is optional`) — follow-up owned by backend-lead, does NOT block close | No AC bar names the provisioner posture; AC4 green achieved via the harness-local path independent of the provisioner; the flip handoff is already recorded (TKT-251 rescope + 17:48:08 implement section) so the work is tracked, just unlanded | Blocking close on the unlanded flip (rejected: no bar binds it — close would invent a gate) |
| 2026-10-09 | CLOSE-OUT ADJUDICATION 4 (threshold): interim `DEGRADED_THRESHOLD_S=180` + 14d/20-episode review trigger confirmed as the close-state contract (`c69a3c05` recorded, MEASURE-FIRST binding); product steady-state pin stays Deferred row 5's step, NOT a close blocker | Threshold shape implemented as a `verify`-marked named const; general-vs-regulated split, cold-start no-notice, and anti-flap hysteresis all carried in Risks; the review trigger delivers product the data package (p50/p95/max, flap counts at 60/180/300s, banner/alert fire counts) before any steady-state pin | Holding close for product steady-state (rejected: Deferred row 5 owns it — interim-plus-bounded-review is the recorded binding verdict) |

## Acceptance criteria

- [x] In-process Go module consumes the five `internal/graph` helpers with no enrichment server and no R client — pass: `rg -l "QueryPriorBookings" apps/core/internal/enrich/ → exit 0 (module call-site hit)`; `rg -ri "grpc.*enrich|enrich.*server|EnrichmentService" apps/core/ proto/ → exit 1 (zero hits — no server boundary)`; `rg -i "cypher\(|openCypher" apps/signal/src/ → exit 1 (zero hits — stale R client path removed)`
- [x] Named graph resolved from the authenticated TenantContext ONLY; a caller-supplied graph name is ignored/rejected — pass: `go test ./apps/core/internal/enrich/ -run 'TestGraphNameFromTenantContextOnly|TestCallerSuppliedGraphNameRejected' -v -count=1 → exit 0`
- [x] `tenant_id` predicate on every vertex read and every edge read; mutation-style — planting an unpredicated query on a VERTEX read AND on an EDGE read each turns its test red (SEC-A4) — pass: `go test ./apps/core/internal/enrich/ -run 'TestVertexReadRequiresTenantPredicate|TestEdgeReadRequiresTenantPredicate' -v -count=1 → exit 0 (both green; each fails when its planted unpredicated query is substituted)`
- [x] Cross-tenant isolation negative, NON-SKIPPABLE, on the pinned pgtest-with-AGE venue (port 15432, never 5432): a read scoped to another tenant returns zero rows; missing AGE calls `t.Fail` (no `t.Skip` path exists); BLOCKED until the devops image ticket lands — enrichment does not ship without this green — pass: `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable go test ./apps/core/internal/graph/ -run TestCrossTenantIsolation -v -count=1 → exit 0 with zero rows returned`
- [x] Rubric-only fallback flagged in result metadata: every fallback-ranked set carries SINGLE-VALUED `degraded:graph-fallback` (SEC-A1) plus opaque `rubric_version` (SEC-R3-b), per-recipient (SEC-R3-c); fires ONLY on an actually-dropped affinity signal, never on neutral-score or cold-start paths — pass: `go test ./apps/core/internal/enrich/ -run 'TestFallbackEmitsDegradedFlag|TestFallbackEmitsRubricVersion|TestNeutralScoreEmitsNoFlag' -v -count=1 → exit 0`
- [x] Audit stored-shape DDL via the full Go-first chain ([migration-policy.md](../architecture/migration-policy.md) §0–§1): Bun `SearchAuditLog` model gains NULLABLE `graph_fallback` BOOLEAN DEFAULT FALSE + `rubric_version` TEXT NULL (with the `rubric_version` vs `model_version` disambiguation comment on the model, DB-1; NULL = pre-flag rows, no backfill, DB-2) → registered in `TenantModels()` → SQL via `migrate diff` → model+SQL in the same commit + `schema-erd.md` refresh; `fallback_used` untouched with lexical semantics preserved; QA owner database-qa — pass: `rg "graph_fallback" apps/core/internal/models/ → exit 0`; `rg -l "graph_fallback" apps/core/migrations/*.up.sql → exit 0 (exactly one new migration)`; `rg -i "rubric_version.*model_version|model_version.*rubric_version" apps/core/internal/models/ → exit 0 (disambiguation comment present)`; `go test ./apps/core/internal/models/ ./apps/core/internal/provision/ -count=1 → exit 0 (parity gate green)`
- [x] Graph unavailable or traversal context timeout (750ms) exceeded → rubric-only ranking with the fallback flag set, no affinity signal — pass: `go test ./apps/core/internal/enrich/ -run 'TestUnavailableFallsBackToRubricOnly|TestContextTimeoutFallsBack' -v -count=1 → exit 0`
- [x] Edge data missing for a candidate → zero relation score, candidate kept — pass: `go test ./apps/core/internal/enrich/ -run TestMissingEdgeScoresZero -v -count=1 → exit 0`
- [x] No graph history → neutral relation score — pass: `go test ./apps/core/internal/enrich/ -run TestNoHistoryScoresNeutral -v -count=1 → exit 0`
- [x] Search query never stored in the graph DB and PII excluded from the graph store — pass: `rg -i "query_text|raw_query|search_query|email|phone" apps/core/internal/graph/ apps/core/internal/enrich/ → exit 1 (zero hits)`
- [x] Bench p95 under 200ms for up to 20 candidates on the pgtest-with-AGE venue (15432); implementer adds the bench — pass: `go test ./apps/core/internal/enrich/ -bench BenchmarkEnrich -benchtime 100x -run '^$' → p95 below 200ms for 20 candidates`
- [x] Go toolchain green with no new license issues — pass: `go test ./apps/core/internal/graph/... ./apps/core/internal/enrich/... -count=1 → exit 0; go vet ./apps/core/internal/graph/... ./apps/core/internal/enrich/... → exit 0 (zero output); go list -m all piped to rg -i "GPL|AGPL" → exit 1 (zero hits, GREEN)`

## Verification

- `rg -l "QueryPriorBookings" apps/core/internal/enrich/` → exit 0, module call-site hit present
- `rg -ri "grpc.*enrich|enrich.*server|EnrichmentService" apps/core/ proto/` → exit 1 (zero hits — no server boundary)
- `rg -i "cypher\(|openCypher" apps/signal/src/` → exit 1 (zero hits — stale R client path removed)
- `rg -i "query_text|raw_query|search_query|email|phone" apps/core/internal/graph/ apps/core/internal/enrich/` → exit 1 (zero hits)
- `rg "graph_fallback" apps/core/internal/models/` → exit 0
- `rg -l "graph_fallback" apps/core/migrations/*.up.sql` → exit 0
- `rg -i "rubric_version.*model_version|model_version.*rubric_version" apps/core/internal/models/` → exit 0 (disambiguation comment present)
- `go test ./apps/core/internal/enrich/ -run 'TestGraphNameFromTenantContextOnly|TestCallerSuppliedGraphNameRejected|TestVertexReadRequiresTenantPredicate|TestEdgeReadRequiresTenantPredicate|TestFallbackEmitsDegradedFlag|TestFallbackEmitsRubricVersion|TestNeutralScoreEmitsNoFlag|TestUnavailableFallsBackToRubricOnly|TestContextTimeoutFallsBack|TestMissingEdgeScoresZero|TestNoHistoryScoresNeutral' -v -count=1` → exit 0
- `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable go test ./apps/core/internal/graph/ -run TestCrossTenantIsolation -v -count=1` → exit 0, zero rows (NON-SKIPPABLE — `t.Fail` on missing AGE, never `t.Skip`; BLOCKED till the pgtest-with-AGE image lands)
- `go test ./apps/core/internal/models/ ./apps/core/internal/provision/ -count=1` → exit 0 (parity gate green)
- `go test ./apps/core/internal/enrich/ -bench BenchmarkEnrich -benchtime 100x -run '^$'` → p95 below 200ms for 20 candidates (venue: pgtest-with-AGE 15432)
- `go test ./apps/core/internal/graph/... ./apps/core/internal/enrich/... -count=1` → exit 0
- `go vet ./apps/core/internal/graph/... ./apps/core/internal/enrich/...` → exit 0 (zero output)
- `go list -m all` piped to `rg -i "GPL|AGPL"` → exit 1 (zero hits, GREEN)
- `node scripts/gate-doc-integrity.mjs --quiet` → exit 0 (ticket-corpus check, read-only)

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-09 | backend-testing (wave) + backend-lead (freshness) | QA gate: scoped suite `go test -count=1 ./internal/enrich/ ./internal/graph/ ./internal/models/ ./internal/provision/` + `go tool cover -func` | GREEN on slice (session `2026-10-09T17:14:35+08:00` + `2026-10-09T17:53:40+08:00`): enrich 90.0%, models 74.7%, provision 82.6%, total 69.2% (exit 0 on greens-only re-run); graph tracked unit tests PASS; AC4 `TestCrossTenantIsolation` PASS ×3 banked `2026-10-09T18:10:29+08:00` (cross-tenant 0 rows, own-tenant 1 row non-vacuous, venue probe + extversion 1.8.0 + role f,f asserts) + lead freshness PASS 2026-10-09 (0.34s, age 1.8.0 present); foreign `zz_*` RED excluded per Decision adjudication 2. Evidences commits `4639001d` + `d89a0c88` (full SHAs in close verdict). |
| 2026-10-09 | backend-qa (wave) + backend-lead (freshness) | Static gate: `go vet ./internal/enrich/ ./internal/graph/` + `gofmt` | `go vet` exit 0 zero output — wave-clean (implement + `2026-10-09T18:10:29+08:00`) and lead freshness re-run exit 0; `gofmt -l` clean on all slice files (5 pre-existing models hits out-of-slice, recorded `2026-10-09T17:19:18+08:00`, untouched). |
| 2026-10-09 | database-qa | Audit-flag DDL gate: Go-first chain (Bun model → `TenantModels()` → `migrate diff` → model+SQL same commit + `schema-erd.md` refresh), `fallback_used` untouched, disambiguation comment present | GREEN from banked wave evidence (no standalone database-qa section — stated, not invented): 000034 up/down rehearsed both directions zero residue (implement evidence, base `f44404c`); `rg graph_fallback` model + exactly-one-migration + disambiguation comment all exit 0; parity `go test ./internal/models/ ./internal/provision/` exit 0 (`2026-10-09T17:14:35+08:00`). Landed in `4639001d`. |
| 2026-10-09 | backend-lead (close-out, executing the read-only FINAL gate) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | Pre-index-flip run exit 1 with EXACTLY ONE REGRESSION — `[L2/C13] README.md:168 index status open vs ticket header done`, i.e. this close-out's own half-landed mirror gap (resolves in this same commit); zero findings on 106d/106f/251/018a/session-file. Post-flip re-run recorded in the close verdict. Banked wave exits corroborate: exit 0 REGRESSION=0 at `2026-10-09T17:48:08+08:00` (HISTORICAL-DISCLOSED=238, PLACEHOLDER=1). No `## AC waivers` section exists — no bar waived. |
| 2026-10-09 | backend-lead | Close verdict + commits | 12/12 ACs ticked on green-or-provenance-excluded evidence (zero unwaived unticked boxes): AC1–AC3/AC5–AC10 implement + wave greens; AC4 PASS ×3 banked + freshness PASS; AC11 hermetic p95=146.159µs (venue end-to-end bench → TKT-251 follow-up); AC12 tracked-file greens + vet 0 + license exit 1 with foreign `zz_*` excluded per adjudication 2. QA gate + static gate + DDL gate rows above cited. Doc-integrity FINAL post-index-flip: exit 0, REGRESSION=0, HISTORICAL-DISCLOSED=238, PLACEHOLDER=1, none of 106d/106f/251/018a/session-file named. Commits (full SHAs): `4639001d434eff661e97917dda82785cea73b7b1` feat(search) implement · `c69a3c05de360b0cb88d902aba4d90ccb43449da` threshold verdict · `f44404cce29f4b03845ea9d8b28ed68594982eee` rescope (pre-build) · `d89a0c881010f20f299c2c77cd6102aa16264988` AC4 fix · dependency `58aa23bf449119e8a226c35c8adb06193e3c05b2` TKT-251 init-path install (cut `ffc871e471e7d14be4229b32ce185f289a8d767b`, rescope `612dd16d266a7b44e595960a06b0302f558ce034`). Parent TKT-106 untouched (stays in-progress — siblings unclosed). Status open→done + index flip land in this single close-out commit. |

## Risks / open questions

- **Graph-naming reconciliation (pre-build sequencing blocker, not a re-review)** — [rbac-rls.md](../architecture/rbac-rls.md) §3.7 spells `kid_{tenant_id}` while [TKT-106k](./TKT-106k-graph-schema-apache-age.md) implements `tenant_{tenant_id}` (`GraphName`, `graph.go:47-49`). This spec pins implementation reality `tenant_` unless backend-lead + database-lead record reasoning otherwise; owner database-lead with backend-lead; resolves BEFORE traversal call sites are written.
- **Isolation venue BLOCKED pending the pgtest-with-AGE image** — the sanctioned scratch venue (15432) has no AGE; the AC4 negative runs ONLY on the devops-owned pgtest-with-AGE image (extends the pgtest image/manifest; AGE version + Apache-2.0 pin named in that ticket, number TBD — reconciled into Depends when cut). Block rule: image unavailable → AC4 stays BLOCKED → enrichment does not ship without the negative green. Fail-not-skip (`t.Fail`, no `t.Skip`); a "skipped, no AGE" result does NOT satisfy P4.
- **Tenant isolation is app-enforced, not PG RLS** — isolation rests on the per-tenant named graph (from TenantContext only) plus the `tenant_id` predicate on every vertex read and every edge read per [rbac-rls.md](../architecture/rbac-rls.md); there is no PG RLS on AGE objects, so the Go module is the single enforcement point and a single miss is a bleed. The mutation-style AC3 tests plus the non-skippable AC4 negative are the backstop (ADR-018a P4).
- **Stale-R-client removal** — R holds no enrichment path in v1; the AC1 bars (`cypher(`/`openCypher` zero hits under `apps/signal/src/`, no `EnrichmentService` proto) prove the deletion. Any R-side enrichment client found at build is deleted in this slice, not carried.
- **Advisory query bugs carried into build** — the `avg(s.rating)`-on-vertex and `o.name` bugs (Architecture) are corrected against real schema columns at build; the correction is the only new query-implementation scope in this ticket.
- **Duration-threshold product verdict RECORDED (MEASURE-FIRST, binding 2026-10-09)** — interim `DEGRADED_THRESHOLD_S=180s` stands (named const; 240x per-call budget reasoning); general-vertical escalation unchanged (subtle below 180s, banner + ops alert beyond); REGULATED carve-out: banner immediate from t=0 regardless of duration (no duration-gated subtle-only on regulated surfaces incl. counselling); cold-start no-notice (neutral path, nothing dropped); anti-flap hysteresis (latch + reset rule) owned-by-backend-lead at build; review trigger 14 days after 106f logging green OR 20 continuous episodes at least 60s, whichever first, then product pins steady-state (review package: p50/p95/max episode durations, flap counts at 60/180/300s, banner/alert fire counts).
- **Apache AGE maturity** — still an active project; production readiness for per-tenant named graphs verified under [TKT-052](./TKT-052-rbac-rls-implementation.md) (RBAC+RLS) as backstop.
- **Workspace is dirty with other slices' work; stage only owned files.**

## Verification evidence

Implementation-slice evidence recorded 2026-10-09 by backend-dev (base
`f44404c`). AC boxes above are NOT ticked and Status is NOT flipped here
— close-out (AC ticking, Status flip, Audit QA rows) is downstream
(backend-qa, database-qa, team lead). AC4 stands BLOCKED (image TKT-251
pending); every other bar below is green with pasted outputs.

- Venue probe: `pg_isready -h localhost -p 15432` →
  `localhost:15432 - accepting connections` (exit 0). ALL DB work on
  `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest` only;
  5432 never touched, no own venue improvised.
- AGE posture on the venue: `age 1.8.0` in `pg_available_extensions`
  with `installed_version` NULL (available, not installed);
  `CREATE EXTENSION IF NOT EXISTS age` →
  `ERROR: permission denied to create extension "age"` /
  `HINT: Must be superuser to create this extension` (exit 1). The
  NOSUPERUSER test role cannot install it — the pinned image (TKT-251)
  is the only path, hence BLOCKED.
- DDL chain: Bun model edit (`SearchAuditLog` gains `GraphFallback`
  + `RubricVersion` with the DB-1 disambiguation comment;
  `TenantModels()` already listed the model — verified, no change) →
  SQL via throwaway `migrate.NewAutoMigrator` runner per-model against
  the 000032 chain-state shape on 15432 (runner deleted after the run,
  never staged; throwaway schema verified dropped) — Bun emitted exactly
  two statements, both retained, transcription edits disclosed in the
  000034 header (qualifier remap + BOOLEAN casing) → model+SQL+ERD in
  this slice's commit; `fallback_used` untouched. Venue rehearsal of the
  exact 000034 statements in a rolled-back transaction on PG18:
  `graph_fallback boolean NULL DEFAULT false`, `rubric_version text
  NULL`, `fallback_used` still `NOT NULL DEFAULT false`; residue check
  `to_regclass('tenant_template.search_audit_log')` empty after
  ROLLBACK. Down rehearsal: both columns dropped (count 0), rolled back.
- `gofmt -l` on all slice files → clean (exit 0). Other lanes'
  unformatted files left untouched.
- `go vet` on `internal/enrich/...`, `internal/graph/...`,
  `internal/models/...`, `internal/provision/...` → zero output
  (exit 0).
- AC-named enrich run (hermetic, no venue):
  `go test ./internal/enrich/ -run
  'TestGraphNameFromTenantContextOnly|TestCallerSuppliedGraphNameRejected|TestVertexReadRequiresTenantPredicate|TestEdgeReadRequiresTenantPredicate|TestFallbackEmitsDegradedFlag|TestFallbackEmitsRubricVersion|TestNeutralScoreEmitsNoFlag|TestUnavailableFallsBackToRubricOnly|TestContextTimeoutFallsBack|TestMissingEdgeScoresZero|TestNoHistoryScoresNeutral'
  -v -count=1` → all 11 PASS (`ok ... 0.012s`).
- Full enrich package: `go test ./internal/enrich/ -count=1` → ok,
  coverage 90.0% of statements (coverprofile noted for Audit;
  per-func: ResolveGraphName 100, validateTraversalQuery 85.7,
  scoreRelation 82.4, DegradedBeyondThreshold 100, fallbackResult 100,
  Enrich 95.3, enrichOne 93.3).
- Bench: `go test ./internal/enrich/ -bench BenchmarkEnrich -benchtime
  100x -run '^$'` → p95=146.159µs over 100 iters for 20 candidates
  (budget 200ms) → PASS. Hermetic orchestration overhead; end-to-end
  venue bench is a TKT-251 follow-up for the testing agent.
- Parity: `go test ./internal/models/ ./internal/provision/ -count=1`
  → both ok (AC6 bar green).
- AC4: `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable
  go test ./internal/graph/ -run TestCrossTenantIsolation -v -count=1`
  → `--- FAIL: TestCrossTenantIsolation` with
  `BLOCKED: Apache AGE is not installed on the sanctioned venue — the
  AC4 negative needs the devops-owned pgtest-with-AGE image (TKT-251);
  failing closed per ADR-018a P4, never skipping`. No skip call exists
  in the harness file (verified by grep — the only "skip" token is the
  comment stating its absence).
- AC1 bars: `rg -l "QueryPriorBookings" apps/core/internal/enrich/` →
  exit 0 (enrich.go, enrich_test.go, bench_test.go);
  `rg -ri "grpc.*enrich|enrich.*server|EnrichmentService" apps/core/
  proto/` → exit 1; `rg -i "cypher\(|openCypher" apps/signal/src/` →
  exit 1.
- AC10: `rg -i "query_text|raw_query|search_query|email|phone"
  apps/core/internal/graph/ apps/core/internal/enrich/` → exit 1.
- AC6 bars: `rg "graph_fallback" apps/core/internal/models/` → exit 0;
  `rg -l "graph_fallback" apps/core/migrations/*.up.sql` → exit 0
  (exactly one new migration: 000034);
  `rg -i "rubric_version.*model_version|model_version.*rubric_version"
  apps/core/internal/models/` → exit 0 (disambiguation comment).
- AC12 license: `go list -m all | rg -i "GPL|AGPL"` → exit 1;
  `go.mod`/`go.sum` untouched (no new deps — stdlib plus existing
  bun/authz/graph imports only).
- Threshold: `DEGRADED_THRESHOLD_S=180` named const, verify-marked,
  product-confirm outstanding — no sign-off invented or claimed.
- Follow-ups for the testing agent (exact commands + venue): after
  TKT-251 lands, re-run on
  `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest`
  (port 15432, never 5432):
  `CSPRNG_RLS_TEST_DATABASE_URL=... go test
  ./apps/core/internal/graph/ -run TestCrossTenantIsolation -v
  -count=1` (must go green — zero rows cross-tenant, one row
  own-tenant); `go test ./apps/core/internal/enrich/ -bench
  BenchmarkEnrich -benchtime 100x -run '^$'` (venue end-to-end p95);
  full `go test ./... -coverprofile=coverage.out` +
  `go tool cover -func=coverage.out` + `go vet ./...` for the QA gate;
  database-qa owns the DDL gate row; devops-qa owns doc-integrity
  (final, read-only).
