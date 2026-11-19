<!-- Structure: docs/adr/TEMPLATE.md — read before editing, reviewing, or accepting -->

# ADR-050: Bun model discipline — the model layer follows Bun idiom, foreign-key authority rides the Go-first chain, and the two registries never reference each other

- **Status:** draft
- **Tags:** architecture, database, security
- **Date:** 2026-11-19
- **Linked ticket:** none — design-first; the follow-up sweep ticket (`TKT-316? or sibling`) is cut after acceptance and ties the adoption to this ADR. No ticket implements before acceptance.
- **Author:** Supervisor · **Reviewers:** architect · backend-lead · security (the author may not be the sole reviewer; the tags above name the three halves: performance/buildability of the Bun patterns, backend buildability of the chain, security/boundary of the RLS and cross-registry rules)

## Purpose

Settle the model-layer discipline for the public-schema and per-tenant Bun surface (`apps/core/internal/models/`) — the shape of model structs, the shape of the table carrier, the shape of relations, and the enforcement that keeps the ORM from introducing a back door into the isolation boundary. Why now: the corpus at HEAD carries three independently correct but unrelated pins in three files (`internal/models/orgs.go:55`, `apps/core/internal/models/opaque_record.go:20-50`, `bootstrap_link.go:26`, and the `market_catalogue_integration_test.go:12-113` disjoint-models pin), and every future model — starting with the TKT-316i `webhook_endpoints`/`webhook_events` pair that lands at `000058_webhook_endpoints` at the next dispatch — has to either re-derive that discipline or silently violate it. If the rule is pinned once, at the ADR altitude, new models inherit it by construction.

## Audience

- **architect:** owns the model-layer idiom — Bun idiom bank of this ADR (BaseModel embedding, tag vocabulary, registry discipline) and the direction law between registries.
- **backend-lead:** reviews the buildability half — Go-first FK chain mechanics, the `TableForeignKey` runtime-named idiom at `internal/models/orgs.go:55` for cross-schema/tunnelled-unrenderable constraints, the 000058 follow-on path.
- **security:** reviews the isolation half — the direction law between registries (never a read path that bypasses RLS), the sentinel discipline (no query plan shape that joints an org-as-tenant row to a platform tenant), and no cross-schema FK that ever lets CASCADE or constraint-scan reach a tenant schema from public.
- **database-lead:** owns the migration 000058 pair; schema-erd refresh at that cut; never derives, never re-interprets.
- **project-manager:** cuts the sweep tickets after acceptance; the sweep is a dispatch, not this ADR's act.

## Context

At HEAD, three independently-pinned facts hold and are cited, not re-derived:

- **Zero Bun `rel:` tags exist anywhere in `apps/core/internal/models/`.** The only occurrences are a prose comment in a test. No query in the repo joins via an ORM relation; every read path executes SQL directly or the journey's gRPC client. (`git grep -n -E 'rel:' apps/core/internal/models/.` at HEAD — no struct emits one.)
- **Two model registries exist** — `PublicModels()` at `apps/core/internal/models/public.go:115` and `TenantModels()` at `apps/core/internal/models/tenant.go:371` — and are **disjoint** at HEAD. The Stage-A TKT-316n pin in `market_catalogue_integration_test.go:12-113` enforces the disjointness at HEAD; that function is this ADR's reference example.
- **The tenant-schema zero-FK precedent exists, verbatim.** `bootstrap_link.go:26` records "no SQL FOREIGN KEY clauses — every existing tenant-table…"; `entity_id_convergence.go:52` records "(no SQL FK; the parity gate fails any REFERENCES clause)"; `apps/core/internal/models/orgs.go:55,72` carries the named-`TableForeignKey` runtime-named idiom for cross-schema references (same idiom `providers.org_id REFERENCES orgs(id) ON DELETE SET NULL` precedent); the `orgs.tenant_id` carrier at `000042_orgs_schema_carrier.up.sql:80` holds the exhaustive `CHECK (tenant_id IS NULL OR tenant_id = '00000000-0000-0000-0000-000000000000')` sentinel.
- **Cross-schema FKs from public to a per-tenant schema are structurally impossible** — tenant schemas are minted per tenant at provision time; no static DDL can reference a schema that does not exist yet, and no static FK can reference an unbounded set of dynamic schema names. The semantic is not being enforced at HEAD today because it has no carrier; this ADR makes the impossibility binding by law and gate.
- **Tenant-schema tables at HEAD never carry FKs pointing at `public.*`** (`git grep -n -E 'REFERENCES public\.' apps/core/migrations/ | xargs bounded check` — every REFERENCES clause found lives inside a *public-schema* migration: `000003:206,326`, `000005:35,113`, `000010:38`).
- **Public-schema Bun discipline at HEAD is already near-idiomatic**: `bun.BaseModel` embedded first, per-model-ordered declaration order, tag vocabulary with `pk`, `notnull`, `nullzero`, `unique`, `soft_delete`, `type:`, `default:`, `nullzero`, `soft_delete` (grep shows bite-identical shape across `Plan`, `PlanManifest`, `Tenant`, `OpaqueRecords`, `MarketTemplate`, `MintOutbox`, `MarketTransitVerdict`); HEAD enforces no pin at file level — this ADR pins it at the test/gate level.

## Decision

**D1 — Bun model byte-shape is idiomatic; `bun.BaseModel` is embedded first; every table owns its tag; the model layer adds zero magic.** Every model in `apps/core/internal/models/` embeds `bun.BaseModel` first; no `table:` tag outside `BaseModel`; no field registries; no runtime column injection; every column is a struct field with a lawful Bun tag (`pk`/`notnull`/`nullzero`/`unique`/`soft_delete`/`type:`/`default:`); Postgres types carry explicit `type:` annotation whenever a pointer-typed or non-default mapping could drift (`type:uuid`, `type:timestamptz`, `type:bytea`, `type:jsonb`, `type:text`); no model wraps `bun.DB` with a different dialect count; no model defines its own `TableName()` method.

**D2 — Shared column groups ride Bun-/Go-native struct embedding where applicable.** A carrier group that recur in ≥2 models under the same family (e.g. `CreatedAt`/`UpdatedAt`) lands as an embedded struct implementing the same lift semantics `bun.BaseModel` uses; carriers are per-family; a carrier field never crosses families; a carrier never reuses or overrides; a carrier never mints an identity field (`id` stays on the owning model); registry disjointness covers embeddings (`internal/models/*_carrier.go`-file names are the only permitted declaration site for carriers).

**D3 — Public-schema relations carry `rel:` tags; every tag ships with a unit test pinning cardinality.** For any public-schema model with a real relation resolved at the model layer (the natural shape is 1:1 or 1:N references by foreign key), `rel:belongs-to` or `rel:has-many` is declared at the owning struct field with an explicit `join:<col>=<peer_col>` clause; the reverse side carries the mirror tag only when a hydration actually exists; a cardinality test (`internal/models/models_rel_test.go`-class) asserts: exactly-one / zero-or-one / zero-or-many query behaviour against a disposable venue; `.Relation(...)` call-sites use opt-out cardinality, never default-hydration; no eager loads on the webhook verify path (`internal/payments` — verify must never resolve relations); no ORM-as-RLS substitute (RLS still applies at every read); relation tags never turn a column null-safe where RLS would otherwise depend on absence.

**D4 — Go-first FK chains ride only the Go-first path; FKs always carry explicit `ON DELETE`/`ON UPDATE`; cross-schema FKs never exist; tenant-schema carriers stay zero-FK forever.** Every FK created by this chain lands in the same commit as the model (per `docs/architecture/migration-policy.md §1` — TKT-316h is the corpus precedent); the tag vocabulary matches the SQL verbatim; same-schema FKs ride migration SQL with `ON DELETE`/`ON UPDATE` explicitly stated; cross-schema FKs never exist in either direction — public-schema FKs to a per-tenant schema are *structurally impossible* (no static declaration can name an unbounded set of dynamic schemas) and *forbidden for completeness*; intra-schema FKs (tenant carriers to tenant carriers, public to public) ride in SQL with the same `ON DELETE` rule; FKs that Bun cannot render in SQL (`providers.org_id REFERENCES orgs(id) ON DELETE SET NULL` at `internal/models/orgs.go:55,72` pattern) ride the named `TableForeignKey` runtime registry at `EnsureTenantSchema` time only — never a migration SQL FK emitted for Bun to render; tenant carriers carry zero FKs of any kind (`bootstrap_link.go:26` / `entity_id_convergence.go:52` / parity-gate blocking `REFERENCES`-clauses promoted to law by this ADR).

**D5 — The sentinel carrier stays sentinel forever; FK exclusion extends to every tenant-schema table; `tenant_*` never references `public.*` or `public.tenants(id)` in particular.** `tenant_{slug}.orgs.tenant_id` holds `CHECK (tenant_id IS NULL OR tenant_id = '00000000-0000-0000-0000-000000000000')` at `000042_orgs_schema_carrier.up.sql:80` — exhaustive; never a third value at any venue, any pass, any dispatch; never an RLS bind; never a join key; never read for routing; never read for ownership; `ResolveOrgTenantSchema` and `IsOrgAsTenant` are the runtime expressions of this rule and stay verbatim; `NULL` is the FA-lane member-provider signifier and is not interpreted at this lane; every other tenant-schema table (`tenant_{slug}.*`) never carries an FK referencing `public.*`, and there is no public.* carrier with an FK to any `tenant_{slug}.*` schema (dynamic names — cannot exist).

**D6 — The two registries never reference each other at the Bun layer, in either direction, ever.** No `rel:` tag on a `PublicModels()` member names a `TenantModels()` member's target; no `rel:` tag on a `TenantModels()` member names a `PublicModels()` member's target; eager loads never cross the boundary; no Go type in a public model ever resolves to a tenant schema; no ORM-named relation resolves to a dynamic schema; RLS predicates never reference another schema except through named RLS-safe functions at their own boundary (never through `.Relation()`); `internal/models/registry_models_test.go`-class gate asserts disjointness at every commit (extending the `market_catalogue_integration_test.go:12-113` pattern).

**D6 — The two registries never reference each other at the Bun layer, in either direction, ever.** No `rel:` tag on a `PublicModels()` member names a `TenantModels()` member's target; no `rel:` tag on a `TenantModels()` member names a `PublicModels()` member's target; eager loads never cross the boundary; no Go type in a public model ever resolves to a tenant schema; no ORM-named relation resolves to a dynamic schema; RLS predicates never reference another schema except through named RLS-safe functions at their own boundary (never through `.Relation()`); `internal/models/registry_models_test.go`-class gate asserts disjointness at every commit (extending the `market_catalogue_integration_test.go:12-113` pattern).

**D7 — This ADR governs constraint carriers only; it never constrains type-adjacency (addition by user ruling 2026-11-19; refines D4/D5).**

**This ADR binds two things only:** (i) **foreign-key constraints** — named `REFERENCES` / `FOREIGN KEY` clauses — and (ii) **ORM relation tags** across the model registries. It **never** binds:

- **Postgres-native type references in any schema.** A column in a `tenant_{slug}.*` carrier may be typed off any type pinned in `public` and this ADR never forbids that; type-adjacency is not integrity. Named instances at HEAD, not exhaustive:
  - **`public.vector`** (pgvector 0.8.6) is installed schema-wide at HEAD's venue — `pg_extension` at pg15432 lists `vector | 0.8.6 | public` — and is legitimately consumed by tenant-scoped Bun models at HEAD: `apps/core/internal/models/provider_embeddings.go` — `ProviderEmbeddings` is registered at `tenant.go:374` inside `TenantModels()`; its `Embedding []int32 bun:"embedding,notnull,type:vector(768)"` resolves to `public.vector(768)` at the PG layer (TKT-106b / TKT-193 lineage; `"embedding vector(768) NOT NULL"` pinned in `table-schemas.md`).
  - **`btree_gist`** at `public.btree_gist` — installed same commit (used for `EXCLUDE` constraints on tenant-schema carriers).
  - **`age`** (Apache AGE, `ag_catalog`) — installed database-wide; tenant-schema carriers may reference types in its catalog schema lawfully.
  - Any future extension or composite/enum type pinned in `public` (e.g. `ltree`, `pg_trgm`, successor `vector` versions) is lawful by the same rule.
- **Type-adjacency never crosses into FK semantics.** A column of type `public.vector` carries no reference-value; it never satisfies an FK existence check; it cannot reference any row anywhere; RLS is row-cell bound and does not reach into type space.
- **`EnsureDatabaseExtensions()` is out of this ADR's scope entirely.** `apps/core/internal/models/tenant.go:575-589` installs `btree_gist` and `vector` before schema materialisation runs; that machinery and its ratification ride TKT-106b/TKT-368 family rulings, not this ADR.
- **No `pg_extension`-awareness at the ORM needs to change.** The `type:vector(768)` tag above is the Bun-typed-pinned shape as landed; this ADR never forbids any of that pinging.
- **A tenant-schema table with a `type:vector` column remains lawful** without a join-keyed FK to any `public.embeddings_registry`-style table; such a registry, if ever cut, rides its own ruling.
- **Cross-type `REFERENCES` stay forbidden only when they bind integrity.** The ADR never forbids an extension-typed column reusing a fixed dimension signature; it forbids a column of any operator-assigned type carrying `REFERENCES public.<table>(<col>)` at any `tenant_{slug}.*` carrier. The predicate is the `REFERENCES` keyword bound to an FK — never the type carrier.

## Alternatives rejected

- **Hand-write every JOIN at the query layer.** Rejected: the corpus pins zero Bun `rel:` tags at HEAD precisely because queries stay at SQL altitude so the RLS predicate is where the operator sees it; adopting relations would reintroduce the ORM-vs-RLS drift that this ADR's D6 forbids; the ADR pins `rel:` adoption *with* every query carrying its own RLS semantics — never as an implicit hop.
- **Keep zero `rel:` tags and zero FKs forever.** Rejected: honest clarity for a human-auditable chain — every public-schema relation gets a named target at the model, every tenant-schema sentinel stays absolutely the sentinel carrier, and the parity gate's job becomes a gate-enforceable fact rather than a convention.
- **Adopt FKs everywhere now (tenant-schema too).** Rejected: this ADR pins zero FKs for tenant-schema carriers absolutely; the zero-FK precedent is load-bearing for `DROP SCHEMA CASCADE`, for RLS boundary legibility, and for preventing FK-scan-based tenant-existence oracles; reversing it is not on the table.
- **Embed BaseModel into all `public.*` via a common `Audit` carrier automatically.** Rejected: `bun.BaseModel` stays structurally first; any shared carrier is per-family and stays opt-in by `D2`; default embedding of identical column groups is forbidden without a dispatch ruling; this ADR does not dictate migration cadence.

## Consequences

- **`schema-erd.md` refreshes in the same commit as every model change** — ERD drift is a blocking gate violation (Law 7 of the repo's architecture doc; same precedent as `000058_webhook_endpoints` pass at TKT-316i).
- **The parity gate's "no REFERENCES clause" rule now covers public schemas too** — narrowed (tenant-schema zero-FK rule elevated untouched); the gate writes the new law home in one commit at the first pass of acceptance; `market_catalogue_integration_test.go:112-136` pins and confirms every registered model is in exactly one registry.
- **`internal/models/registry_models_test.go`-class gate** ships at the same commit for the direction law (D6); `internal/models/rel_tags_test.go`-class gate ships with D3 (cardinality test per relation).
- **`ensureTenantSchema` runtime-named-FK registry stays** at `internal/models/orgs.go:55-72` — no migrations emit SQL for Bun to render an unrenderable constraint.
- **Every `.Relation()` call site reads or writes RLS-correctly** — RLS never bypassed by an admit through any tag; the RLS suite still asserts empty rows on every negative path.
- **Per-tenant scope stays per-tenant.** Every `tenant_{slug}.*` schema remains RLS-bound; every static comparison at the Bun layer fails before any schema hop; the `TenantModels()` path is not reentrant into `PublicModels()` relations — the direction law makes `bun.DB`'s relation graph closed per registry.
- **Ticket TI-277ga-ad** (`webhook_endpoints` migration pair at `000058_webhook_endpoints`) becomes the first consumer of this ADR — its Bun models land under the same shapes and the same gate bars; the 000058 pair rides the migration policy cycle at acceptance.
- **Retroactive sweep is never in force.** Models at HEAD stay as landed; they earn `rel:` pinning and the direction-law gate test (D6) at the next touch of each; the acceptance of this ADR has no retrofitted sweep by design.
- **Trust assumptions**: Bun v1.2.18 behaviour at the `bun.BaseModel` embedding layer is assumed stable `<crate=uptrace/bun>`; RLS functions still operate under the `app.current_tenant` GUC bind; `ModelTableExpr` remains the escape hatch for per-tenant table creation through the same `bun.DB` connection class.

## Deferred (with owner + blocks + trigger)

| # | Item | Owner | Blocks | Trigger |
|---|------|-------|--------|---------|
| 1 | Sweep sweep for public-schema `rel:` tags at each model's next touch; stop-bar at the dispatch ruling | backend-lead + database-lead | no new models ship without their `rel:` tags | acceptance of this ADR (user act) + TKT-316i dispatch |
| 2 | `internal/models/registry_models_test.go`-class test file (direction law) — cut at the first pass of acceptance | backend-dev + backend-lead | every gate-referencing model dispatch | TKT-31? dispatch |
| 3 | `schema-erd.md` refresh at the 000058 webhook lane | database-lead + backend-dev | the `000058_webhook_endpoints` cut | TKT-316i dispatch moment |
| 4 | ADR-050 follow-on: adopting `rel:` across public-schema (gated on acceptance) | backend-lead + architect | every public-schema model dispatch above the janitor | acceptance of this ADR |
| 5 | Parity-gate narrowing review (whitelist for public-schema Bun model FKs) | database-lead + architect | every public-schema model's BE-presence at `.Relation` | acceptance of this ADR |
| 6 | Corner decision: whether D2's carrier execution actually embeds in common carriers (`Audit`, etc.) or keeps explicit per-family | architect + database-lead + backend-lead | every multi-model carrier dispatch | acceptance of this ADR |

## References

- `apps/core/internal/models/orgs.go:55-72` — the named-`TableForeignKey` runtime registry idiom for cross-schema FKs (root these render at `EnsureTenantSchema` time; they never pass `migrator diff` as SQL); D4.
- `apps/core/internal/models/public.go:115` — `PublicModels()` registry at HEAD; D3/D6.
- `apps/core/internal/models/tenant.go:371` — `TenantModels()` registry at HEAD; D1/D6.
- `apps/core/internal/models/opaque_record.go:20-50` — audit-attribution carrier pattern and RLS-door rationale — the isolation discipline at HEAD that D3/D6 pins by law; D4.
- `apps/core/internal/models/orgs.go:55-72` (`OrgsSentinel`, `OrgsChecks`, `ResolveOrgTenantSchema`) — the sentinel carrier's binding and its runtime names; D5.
- `apps/core/migrations/000042_orgs_schema_carrier.up.sql:80` — the exhaustive CHECK at the orgs table; the only carrier allowed `tenant_id` values at HEAD (000058_webhook_endpoints is next); D5.
- `apps/core/internal/models/plan_manifest_bun.go:57-64` — Bun public-schema precedent: `bun.BaseModel` + `table:public.plan_manifest` pattern; D1.
- `docs/tickets/TKT-316n-*` / `market_catalogue_integration_test.go:12-113` — the disjoint-registry gate pattern at HEAD; D6 gate extension shape.
- `000050_plan_registry.up.sql` + `000051_plan_manifest.up.sql` — the Go-first same-commit discipline; D4.
- `docs/architecture/migration-policy.md §1` — the Go-first migration policy that D4 binds by reference; D4 rejects any `./cmd/migrate diff` use — it does not exist at HEAD (`apps/core/cmd/migrate/main.go:44-75`).
- `entities_r1n_fk_gate` (TBD after a dispatch ruling at sweep) — the parity gate narrow at acceptance dispatches.

## Review rubric

Ungraded at cut — this is a draft cut; the review loop dispatches only at this HEAD. Once the halves return, this section fills by addition.

## Review record

| Date | Reviewer | Verdict | Notes |
| ---- | -------- | ------- | ----- |
| 2026-11-19 | architect (author) | **Draft — cut parked at `draft`** | The exclusion by a full dispatch ruling at this submit; review opens only on user's word at this HEAD. |

**The round cap is 10, and it is hard.** This ADR does not promote at fewer than ACCEPT on both halves; acceptance is the user's act alone.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-19 | **Draft cut: the Bun model layer discipline — Bun idiom, Go-first FK law, the two-registry direction law, the sentinel exclusion propagation to every tenant-schema table** | Two pre-existing separate-and-good precedents existed at HEAD with no pin tying them to the ORM surface: `bootstrap_link.go:26` / `entity_id_convergence.go:52` for the zero-FK rule, `000042_orgs_schema_carrier.up.sql:80` for the sentinel CHECK, `internal/models/orgs.go:55-72` for the named-runtime-FK idiom, `market_catalogue_integration_test.go:12-113` for the registry-disjointness gate. 000058_webhook_endpoints at TKT-316i's dispatch would have re-derived all four or silently violated them; this ADR pins them together at the ADR altitude: D1–D6, absorbing and freezing each vehicle at HEAD; no retroactive changes; adoption strictly at touch time; the 000058 sweep is the first consumer beyond acceptance. | Hand-writing every JOIN at the query layer (rejected — reintroduces ORM-side RLS drift this ADR's D6 forbids; loses the `schema-erd` gates entirely); leaving the zero-FK precedent unpinned and demanding it at the next reviewer (rejected — every reviewer re-derives it; only this ADR can make the *spec* enforceable at dispatch); granting FKs at tenant-schema level retroactively (rejected — destroys the parity gate; no lifecycle escape); lifting Bun execution to raw SQL for the same models (rejected — Bun remains the sanctioned ORM surface; this ADR idiomatic-izes it rather than replacing it) |
| 2026-11-19 | **D7 added by addition — this ADR governs constraint carriers only; type-adjacency is never constrained (user ruling 2026-11-19, after cut)** | User ruling 2026-11-19 (verbatim): "- this ADR only affects FKs not pg types eg public.vector inside tenant schema which exists in corpus". The original D4/D5 conflated two artefacts: FKs (integrity) and type carriers (adjacency). Byte-verified at this HEAD: pg15432 shows `vector | 0.8.6 | public` installed database-wide; `EnsureDatabaseExtensions()` at `internal/models/tenant.go:575-598` pinned this at provision; `provider_embeddings.go` registers `ProviderEmbeddings` at `tenant.go:374` with `bun:"embedding,notnull,type:vector(768)"` resolving to `public.vector(768)` at HEAD. D7 restores the deliberate scope of the ADR: integrity carriers are the only cross-schema semantic; type-adjacency stays lawful and never constrained by this ADR, ever. | Keeping type carriers inside "never references `public.*`" (rejected — bans an already-landed public type used legally by tenant-scoped Bun models; no migration rollback exists for it); widening D4/D5 to say "no cross-schema anything" (rejected — conflates integrity with adjacency; wrong sibling); leaving D7 to a footnote (rejected — this scope is load-bearing for pgvector, btree_gist, AGE, and every future extension) |
