<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Tenant-scoped consumers must address the tenant SLUG, not the tenant UUID

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, database, architecture
- **Status:** draft
- **Responsible agent:** architect
- **Agents (lifecycle):** supervisor (author/cutter); architect (implementer — design decision, pending); backend-dev (implementer — code, pending); backend-qa (testing/QA, pending); backend-lead (closer, pending)
- **Created:** 2026-10-21
- **Linked sessions:** `docs/sessions/2026-10-21.md`

## Goal

Every tenant-scoped read in the composed search path and in the availability HTTP surface addresses the tenant's REAL resources — the slug-named schema `tenant_<slug>` and the slug-named Apache AGE graph `graph_tenant_<slug>` — when the authenticated tenant id is the tenant's UUID. Today the availability stage can never filter (it always degrades to "return all candidates, flagged") and the relation-enrichment stage can never traverse (it always falls back to rubric-only), because both consumers derive a tenant-scoped name from a UUID while every tenant resource is named by its slug.

## Background / context

Two symptoms were observed in the running dev stack (`apps/core/tmp/core`, started under `air -c .air.debug.toml` on 2026-10-21):

1. `WARN server/availability_wiring.go:65 availability routes disabled: invalid cursor key configuration {"error": "availability cursor secret must be at least 16 bytes"}` — the HTTP availability surface is disabled for an unrelated, separately-ticketed reason (the cursor secret is never configured anywhere in the tree; TKT-294 territory). **Not this ticket.**
2. A search response carrying `notice: "schedule data unavailable; returning all candidates"` — Stage 5 of the composed search pipeline degraded.

Both of the pipeline's tenant-scoped stages are broken by ONE root cause, verified against the dev database (`postgres://csprng:csprng@localhost:5432/csprng`):

**The defect.** The authenticated tenant id is the tenant's **UUID** — the JWT interceptor rejects a `tenant_id` claim that is not a UUID (`apps/core/internal/server/jwt_tenant_interceptor.go:313-320`) and puts it on the authz context (`jwt_tenant_interceptor.go:290,325`). Every tenant-scoped RESOURCE is named by the tenant's **slug** — `public.tenants` maps `ggwp` → schema `tenant_ggwp` and graph `graph_tenant_ggwp` (provisioning: `apps/core/internal/provision/provisioner.go:523-529` → `graph.CreateGraph(ctx, db, slug)`; schema: `apps/core/internal/models/tenant.go:371-375`). Two consumers pass the UUID where the naming rule expects the slug:

- `apps/core/internal/availability/bun_store.go:472-499` — `withTenant` derives the schema with `models.SchemaName(tenantID)`, i.e. `"tenant_" + tenantID`. The contract of `models.SchemaName` is documented at `models/tenant.go:366-375` and `models/tenant_column_convergence.go:170-174` as "tenantID is the slug". `availability/bun_store.go:477` is the ONLY caller in the tree that passes a UUID.
- `apps/core/internal/enrich/enrich.go:239-249` — `resolveScope` derives the AGE graph name with `graph.GraphName(tc.TenantID)`, i.e. `"graph_tenant_" + tenantID` (`apps/core/internal/graph/graph.go:60-66`), and the same UUID is then inlined into every Cypher `tenant_id` predicate by `apps/core/internal/graph/queries.go:23-174`.

**Why the failure is silent.** `SET LOCAL search_path TO "tenant_<uuid>"` does not error — PostgreSQL ignores a non-existent schema in `search_path` — so the statement succeeds and the failure surfaces later as `ERROR: relation "providers" does not exist (SQLSTATE 42P01)`, which `availability/bun_store.go:560-568` (`mapStoreError`) folds into `ErrStoreUnavailable`. `apps/core/internal/schedule/engine.go:87-104` catches `ErrStoreUnavailable` and returns `FilterResult{Candidates: candidates, Degraded: true, Notice: "schedule data unavailable; returning all candidates"}` — every candidate, unfiltered, flagged. The engine logs nothing, so the response notice is the only symptom.

**Reproduced (read-only probe against the dev database, 2026-10-21).** Same provider id, same tenant, two tenant-id shapes in the authz context:

```
TenantContext.TenantID=2320e7fc-1140-4be2-af6e-6640d76a3f2d  blocks=0
   ERR: availability: store unavailable: ERROR: relation "providers" does not exist (SQLSTATE 42P01)
TenantContext.TenantID=ggwp                                   blocks=5  OK
```

and for the graph side, the same tenant UUID and the same slug:

```
uuid-named graph         : ERROR: graph "graph_tenant_2320e7fc-1140-4be2-af6e-6640d76a3f2d" does not exist (SQLSTATE 3F000)
QueryPriorBookings(uuid) : ERR: query prior bookings: ERROR: graph "graph_tenant_2320e7fc-..." does not exist (SQLSTATE 3F000)
```

**Why the live suite never caught it.** `apps/core/internal/pipeline/tenant_scoping_test.go` provisions its venue tenant with a SLUG-shaped id (`newTenantFixture(t, dsn, "t106g-scope-a")`, `models.EnsureTenantSchema(ctx, adminDB, tenantID)` → schema `tenant_t106g-scope-a`) and puts that same slug on the authz context (`tenant_scoping_test.go:179-182`). Slug-shaped id + slug-named schema ⇒ `models.SchemaName` accidentally resolves, and the assertion `resultA.Availability.Degraded == false` (`tenant_scoping_test.go:201`) passes. **The production shape — UUID tenant id + slug-named resources — is untested.** That gap is why a defect that makes Stage 5 and Stage 6 inert in every environment survived.

**Related tickets.** TKT-153 owns the availability query surface (its cursor-secret and audit contracts are untouched by this ticket). TKT-106h pins the naming rule this ticket restores (`docs/tickets/TKT-106h-search-db-schema.md:115`: "`SchemaName(tenantID)` must resolve to `tenant_<slug>` (never `tenant_<UUID>` — the pin mechanism from TKT-032 / TKT-090 applies)"). TKT-253 records the same class of fix for the auth path (`models.NewSchemaScopedDB(dsn, schema)` — "the one caller that already holds a resolved schema name instead of a tenant id"). TKT-290/290b/290c (P1, draft) build "bookable availability on the provider card" on top of Stage 5 — with this defect open, their degraded row is the only row that ever executes.

## Scope

- In scope:
  - The tenant-id→slug resolution as it reaches (a) the availability store's schema derivation and (b) the AGE graph name and the Cypher `tenant_id` predicate value.
  - The single resolution point that feeds both consumers, and its fail-closed behaviour when the slug cannot be resolved.
  - A live regression test that drives the real availability store and the real graph helpers with the PRODUCTION shape (authz tenant id = tenant UUID; resources named by slug).
  - The seam the server layer already owns (`server.go`'s `TenantDBOpener`, which already resolves the tenant row and receives `tdb.SchemaName` and `tdb.Slug`).
- Out of scope / non-goals:
  - The availability cursor secret / `ENV` deployment wiring (TKT-294) — unrelated failure, separate ticket.
  - The AGE session setup on the traversal path and the `ag_catalog` table grants on the test venue (TKT-292) — the traversal path's cold-connection failure (`function cypher(unknown, unknown) does not exist`) and the venue's `permission denied for table ag_graph` are separate defects with separate fixes.
  - The completeness of the graph projection — the `Consumer`, `Booking` and `Session` vertices and the `BOOKED`/`PROVIDED`/`ATTENDED`/`HOSTED` edges are never written outside the test harness (`apps/core/cmd/sync/main.go:472-500` upserts `Provider` vertices and `BELONGS_TO` edges only), so four of the five traversal queries have nothing to match even after this ticket lands (TKT-293).
  - Any schema change, any migration, any change to the provisioning path, any change to `models.SchemaName`'s contract, any change to the JWT interceptor's tenant-id or RLS plumbing.
  - The identity/RLS use of the UUID: `db.WithTenantContext(ctx, rlsTenantID, isB1Admin)` (`jwt_tenant_interceptor.go:324`) and the authz `TenantContext.TenantID` value keep carrying the UUID. Only the RESOURCE-NAMING side changes.

### Scope boundaries for every interface this ticket consumes

- `authz.TenantIDDirectory` (`ResolveTenantByID(ctx, uuid.UUID) → TenantResolution{ID, SchemaName, Slug}`, `apps/core/internal/authz/enrollment.go:402-425,365-379`) — **owned by TKT-191.** This ticket CONSUMES it to obtain the slug; it does not change the interface, its no-oracle contract, or its error vocabulary (`ErrEnrollmentDenied` / `ErrEnrollmentUnavailable`).
- `models.SchemaName(slug)` (`apps/core/internal/models/tenant.go:371-375`) — **owned by the models/tenant-table lane (TKT-090).** This ticket only stops passing a UUID into it; the function's contract ("the argument is the slug") is unchanged and remains the single naming authority.
- `graph.GraphName(slug)` (`apps/core/internal/graph/graph.go:60-66`) — **owned by the graph lane (TKT-106k).** This ticket only stops passing a UUID into it; the naming rule (`graph_tenant_<slug>`, distinct from `tenant_<slug>` so AGE's schema does not collide) is unchanged.
- `public.tenants.slug` / `public.tenants.schema_name` — **owned by the tenant/provisioning lane (TKT-090 / TKT-191).** This ticket READS the row's own values; it never writes, derives or renames them, and it never recomputes a schema name from an id.
- The Cypher `tenant_id` stamp written by the projection (`apps/core/cmd/sync/main.go:478-492` writes `tenant_id: <slug>`) — **owned by the graph-sync lane.** This ticket changes only the PREDICATE side so that it carries the same value the projection stamps; it does not change the projection.

## Implementation details

The ticket commits to the CONTRACT below. The MECHANISM (which of the three seams carries the slug) is pinned by the architect lane as a dated decision row in this ticket BEFORE implementation starts; the contract holds regardless of which mechanism is chosen.

### The invariant

1. **A tenant-scoped consumer addresses tenant resources by the tenant's SLUG** (`public.tenants.slug`), never by the tenant's UUID. The UUID remains the identity and RLS key and continues to travel on the authz `TenantContext.TenantID` and the RLS context — those are unchanged.
2. **One resolution per request.** The UUID→slug resolution happens at the seam that already holds the tenant row — the server layer's `TenantDBOpener` closure (`apps/core/internal/server/server.go:1012-1032`), which already calls `td.ResolveTenantByID(ctx, uuid.MustParse(tenantID))` and already receives `tdb.SchemaName` and `tdb.Slug`. The SAME resolved values must reach both consumers. Two independent resolutions of the same id are a defect: they can disagree, and the disagreement is silent.
3. **The schema name and the graph name come from the tenant ROW, not from a naming rule applied to an id.** `public.tenants.schema_name` is the row's own value (`authz/enrollment.go:368-372`: "the row's OWN schema_name, verbatim — never recomputed"). The graph name stays `graph_tenant_<slug>` — derived from the row's slug, because AGE creates one schema named after the graph and the two must not collide (`provision/provisioner.go:523-528`).
4. **The Cypher `tenant_id` predicate carries the tenant's SLUG** — the same value the projection stamps (`cmd/sync/main.go:478-492` writes `tenant_id: <slug>`). A predicate that carries a different value than the stamp is a silent zero-match, not an error.
5. **Fail closed.** When the slug cannot be resolved — no directory, unknown id, inactive tenant, directory error — the consumer fails closed and never falls back to an id-derived name:
   - the availability store returns `ErrStoreUnavailable` (its existing contract, `availability/bun_store.go:560-568`);
   - the enrichment path returns its existing rubric-only fallback (`enrich/enrich.go:384-389,426-430`).
   Neither may construct `tenant_<uuid>` or `graph_tenant_<uuid>` as a fallback.
6. **No behavioural change to the degraded contracts.** `schedule.FilterResult`'s shape, `Degraded`/`Notice` semantics, the `ErrStoreUnavailable` → degraded mapping, and the enrich fallback flags stay exactly as they are. This ticket makes the healthy path reachable; it does not change what happens when a store is genuinely unavailable.

### The three candidate mechanisms (the architect lane picks ONE and records it)

- **(a) Carry the slug on the authz tenant context.** Add a field to `authz.TenantContext` (e.g. `TenantSlug`) populated by the interceptor that already resolves the tenant row, and have `availability.BunStore` and `enrich.resolveScope` read it. Smallest diff; touches a shared struct and its fakes.
- **(b) Inject a resolver into the consumers.** `availability.BunStore` and `enrich` take a seam such as `func(ctx context.Context, tenantID string) (schema string, slug string, err error)`, wired at the server layer to the same `authz.TenantIDDirectory`. Keeps the authz struct untouched; adds a constructor parameter and a fail-closed default.
- **(c) Scope the handle and stop deriving the schema in the store.** The server hands the availability store a schema-scoped handle (`models.NewSchemaScopedDB`, the TKT-253 shape) and `withTenant` stops issuing its own `SET LOCAL search_path`. Requires the availability HTTP surface — which shares one server-wide handle across tenants (`server.go:785` → `availability.NewBunStore(db)`) — to obtain a per-tenant scoped handle, so the HTTP path's per-tenant switching needs its own resolution.

Whichever is chosen, it must satisfy the invariant above and must be reachable from BOTH consumers (the composed search path AND the availability HTTP surface). The architect's decision row must state: the seam, its fail-closed default, the wiring point, and the two consumers it feeds.

### Observables the implementation must produce (these are what the ACs assert)

- `availability.BunStore.LoadSchedule` against a slug-named tenant schema, with the authz context carrying the tenant UUID, returns the tenant's rows and NOT `ErrStoreUnavailable`.
- `enrich.ResolveGraphName(ctx)` for an authenticated UUID tenant id returns `graph_tenant_<slug>`.
- The Cypher statements `graph/queries.go` emits carry the tenant's slug in every `tenant_id` predicate and never the UUID.
- The composed search path's Stage 5 reports `Degraded == false` when the store is healthy and the tenant id is a UUID.

## Prerequisites

Live infrastructure is required for the AC bars. The sanctioned scratch venue already exists and is provisioned by the devops lane — this ticket does NOT provision it and does NOT create a private venue.

| What | Value |
| --- | --- |
| Venue DSN | `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` |
| Role / database | `csprngtest_app` / `csprngtest` (per-package databases derived via `apps/core/internal/testvenue`) |
| Env var | `CSPRNG_RLS_TEST_DATABASE_URL` (the venue selector the existing live suites already read) |
| Tilt resource | `pgtest` (port-forward `15432`) |
| Owner lane | devops (image + role + grants) — TKT-251/266/267 lineage |

**Stop line.** If the venue is unreachable, the live ACs BLOCK and are reported as blocked; the lane must NOT fall back to port 5432 (the durable cluster is not a scratch venue and an isolation negative there asserts nothing), must NOT improvise a role or database, and must NOT treat the durable cluster's superuser role as equivalent evidence. Probe 15432 first — a closed port normally means the `pgtest` pod is not scheduled, not that the venue does not exist.

## Plan

1. **Architect lane — pin the seam.** Choose ONE mechanism from the three above; record it as a dated decision row in this ticket's Decision log stating the seam, its fail-closed default, the wiring point, and the two consumers it feeds; then update `## Implementation details` so the mechanism is fixed text rather than a candidate list. Read-only against the tree's behaviour; it MAY edit this ticket. It does not write code.
2. **Backend-dev lane — implement.** Implement the pinned mechanism; add the unit tests named in AC2/AC3/AC4; add the live regression test named in AC1; run the scoped suites and `go vet ./...`.
3. **Backend-qa lane — the live regression test.** Drive the real `availability.BunStore` and the real `graph` helpers against the venue with the PRODUCTION shape (UUID tenant id; slug-named schema and graph). This lane owns the venue run and its pasted output; it is the QA evidence for AC1/AC5.
4. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-21 | **ONE ticket for BOTH consumers (availability schema + graph name), not two.** | They are one root cause: a UUID where a slug is required. The resolution point is shared, so two tickets would either duplicate the resolution (two sources of truth that can disagree) or force an artificial dependency between them. TKT-290b's degraded-row premise depends on the same fix. | Two tickets (one per consumer): rejected — it either duplicates the resolution seam or makes one ticket's close bar hostage to the other's (the subticket rule forbids a backward gate). |
| 2026-10-21 | **The invariant is the SLUG, and the resource names come from the tenant ROW, never recomputed from an id.** | `models.SchemaName`'s documented contract is "the argument is the slug" (`models/tenant.go:366-375`), and `authz.TenantResolution.SchemaName` is "the row's OWN schema_name, verbatim — never recomputed" (`authz/enrollment.go:368-372`). Deriving a name from an id is what broke. | Deriving `tenant_<slug>` from the resolved slug instead of reading the row's `schema_name`: rejected — it re-introduces a naming rule where the row already carries the authoritative value, and the two can disagree for a tenant whose row was written by an older version. |
| 2026-10-21 | **The UUID stays the identity/RLS key; only resource NAMING changes.** | `db.WithTenantContext(ctx, rlsTenantID, isB1Admin)` (`jwt_tenant_interceptor.go:324`) and the RLS policies key on the UUID. Changing that is an auth change, out of scope and dangerous. | Replacing the UUID with the slug throughout the authz context: rejected — it would change the RLS subject and the JWT-claim contract (a claim that must parse as a UUID today), and it buys nothing for resource naming. |
| 2026-10-21 | **The Cypher `tenant_id` predicate must carry the slug, because the projection stamps the slug.** | `cmd/sync/main.go:478-492` writes `tenant_id: <slug>`; the stored vertices in the dev graph carry `{"tenant_id": "ggwp", ...}`. A predicate carrying the UUID matches nothing — a silent zero-match, verified on the dev database (slug stamp → 1 match, UUID stamp → 0 matches). | Changing the projection to stamp the UUID instead: rejected — it would rewrite every existing graph row, break the already-stamped rows, and put an identity key where the projection's own convention says the tenant slug belongs. |
| 2026-10-21 | **The AGE session setup and the venue's `ag_catalog` grants are OUT (TKT-292), and the projection's missing consumer/booking vertices are OUT (TKT-293).** | They are real defects with real fixes, but they are not the resolution defect: the traversal path fails on a cold connection (`function cypher(unknown, unknown) does not exist` — `ageSessionSetup` runs only inside `CreateGraph`/`DropGraph`, `graph/graph.go:126,166`) and the committed `graph.CreateGraph` cannot probe existence on a NOSUPERUSER venue role (`permission denied for table ag_graph`). Folding them in would make this ticket's close bar depend on AGE plumbing and on projection writes — two more lanes. | Folding all three into one ticket: rejected — "one ticket = one lane, one close bar" (`docs/tickets/TEMPLATE.md`); each of the three has a different owner and a different verification. |
| 2026-10-21 | **The regression test must use the PRODUCTION shape: authz tenant id = tenant UUID, resources named by slug.** | The existing live suite (`pipeline/tenant_scoping_test.go`) uses a slug-shaped tenant id, which makes `models.SchemaName` accidentally resolve — that is exactly why this defect survived a green live suite. | Reusing the existing suite's fixture shape: rejected — it is the shape that hides the bug; a test that passes before and after the fix proves nothing. |
| 2026-10-21 | **The UUID→slug resolution is pinned by the architect lane BEFORE implementation.** | Three mechanisms (context field / injected resolver / scoped handle) differ in blast radius across shared structs and fakes. Picking the wrong one costs a rewrite after the code is written; the CONTRACT above is what the implementation must satisfy, and the mechanism is a design decision that belongs to the architect, recorded in this ticket. | Letting the implementer pick: rejected — the impl-details rule requires the ticket to fix the detail that the ACs grade; leaving three live options is leaving the seam free to drift. |

## Acceptance criteria

- [ ] **AC1** — The availability store loads a tenant's schedule rows when the authz tenant context carries the tenant's UUID and the tenant's schema is slug-named. Bar: `cd apps/core && CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' go test ./internal/availability/ -run TestBunStoreResolvesTenantSchemaBySlug -count=1 -v` → exit 0 and the output contains `--- PASS: TestBunStoreResolvesTenantSchemaBySlug`.
- [ ] **AC2** — The availability store fails closed when the tenant's slug cannot be resolved: it returns `ErrStoreUnavailable` and never issues a `SET LOCAL search_path` naming an id-derived schema. Bar: `cd apps/core && go test ./internal/availability/ -run TestBunStoreFailsClosedWithoutTenantResolution -count=1 -v` → exit 0 and the output contains `--- PASS: TestBunStoreFailsClosedWithoutTenantResolution`.
- [ ] **AC3** — The graph name for an authenticated UUID tenant id is the slug-derived name. Bar: `cd apps/core && go test ./internal/enrich/ -run TestResolveGraphNameUsesTenantSlug -count=1 -v` → exit 0 and the output contains `--- PASS: TestResolveGraphNameUsesTenantSlug`.
- [ ] **AC4** — Every Cypher statement the graph helpers emit carries the tenant's slug in its `tenant_id` predicates and carries no tenant UUID. Bar: `cd apps/core && go test ./internal/graph/ -run TestQueryHelpersUseTenantSlugStamp -count=1 -v` → exit 0 and the output contains `--- PASS: TestQueryHelpersUseTenantSlugStamp`.
- [ ] **AC5** — The composed search pipeline's Stage 5 reports `Degraded == false` for a healthy store when the authz tenant id is the tenant's UUID. Bar: `cd apps/core && CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' go test ./internal/pipeline/ -run TestPipelineResolvesTenantSlugForAvailability -count=1 -v` → exit 0 and the output contains `--- PASS: TestPipelineResolvesTenantSlugForAvailability`.
- [ ] **AC6** — The JWT interceptor's tenant-id and RLS plumbing is unchanged by this ticket. Bar: `git diff --stat HEAD -- apps/core/internal/server/jwt_tenant_interceptor.go` → prints nothing (empty output).
- [ ] **AC7** — No schema, migration or tenant-model change is made. Bar: `git diff --name-only HEAD -- apps/core/migrations apps/core/internal/models` → prints nothing (empty output).
- [ ] **AC8** — The three scoped packages' suites and the static gate are green. Bar: `cd apps/core && go test ./internal/availability/ ./internal/enrich/ ./internal/graph/ ./internal/pipeline/ ./internal/schedule/ -count=1` → exit 0, and `cd apps/core && go vet ./...` → exit 0 with no findings.
- [ ] **AC9** — The architect lane's decision is recorded in this ticket's Decision log and the `## Implementation details` section names ONE mechanism (the candidate list is replaced by the chosen seam). Bar: `grep -c 'mechanism selected' docs/tickets/TKT-291-tenant-slug-resolution.md` = 1, and the Decision log contains a dated row whose Decision cell names the seam. (The exact phrase is the implementer's to write; the bar is that ONE row names the seam and the candidate list is gone.)

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Files touched (TKT-291)

- `docs/tickets/TKT-291-tenant-slug-resolution.md` — this ticket (cut 2026-10-21, `Refs: TKT-291`).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- **The live suites need the venue, and the venue's AGE grants are incomplete** (`cmd/graphlive` fails on `permission denied for table ag_graph`; `ext-init.sql` grants only `USAGE ON SCHEMA ag_catalog` to `csprngtest_app`). AC1/AC5 do not need AGE — the availability store is plain SQL — so this ticket is not blocked by TKT-292, but TKT-292 must land before any AC can prove the traversal itself.
- **The production tenant's slug must be resolvable at the resolution point.** `server.go`'s `TenantDBOpener` already resolves the row (`td.ResolveTenantByID`) and already receives `tdb.Slug`; the composed search path's `TenantDBOpener` returns a schema-scoped handle. If the architect's chosen seam needs the slug at a point that does not yet hold the row, that wiring gap is part of the architect's decision row — not a new ticket.
- **Existing fakes may break.** `authz.TenantContext` fakes and any test double of the availability store carry the tenant id; if mechanism (a) adds a context field, every fake that constructs the context without it must fail closed rather than resolve to an empty slug. The architect's decision row must state the fail-closed default for a missing slug.
- **Mixed tenants.** A tenant whose `public.tenants.schema_name` disagrees with `tenant_<slug>` (divergence) must be resolved by the row's own value; the resolution must not "fix up" the row.
