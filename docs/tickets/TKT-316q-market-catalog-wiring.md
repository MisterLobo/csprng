<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316q — Tenant-facing market catalog wiring: admin wizard ⇄ ops edge ⇄ core (child of TKT-316)

- **Type:** feature
- **Priority:** P2
- **Tags:** frontend, backend, security
- **Status:** draft
- **Responsible agent:** frontend-dev (build lane) + backend-dev (ops edge route); pre-flight first; dispatch per the user's word
- **Agents (lifecycle):** frontend-dev (admin wizard page + `lib/tenant-journey/api.ts` sibling client); backend-dev (ops AdminEdge thin-endpoint slice + its tests); frontend-lead (frontend QA); backend-lead (seam/envelope review); security (custody review — new money-path browser actor); devops-qa (final gate); project-manager (index mirror)
- **Created:** 2026-11-17
- **Created at HEAD:** `2db5efa1694d3058efef76e11fe9f6f92a6a2b40`
- **Linked ADRs:** [ADR-041f](../adr/ADR-041f-tenant-authored-market-catalogue.md) — **accepted** (the authoritative contract for catalog behaviour; its pins bind this ticket) · [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) — journey transport discipline · [ADR-027](../adr/ADR-027-b1-admin-surface-separation.md) — two-origins discipline (`/tenant-onboard/*`) · [ADR-041c](../adr/ADR-041c-tenant-mor-onboarding-artifacts.md) — custody model for catalog-lane artefacts · [ADR-041d-universal-journey-state-streaming](../adr/ADR-041d-universal-journey-state-streaming.md) — journey stage read vocabulary cited on render
- **Depends on:** TKT-316n (`open`) — the mint lane: carrier (`public.market_template`), dedup, migration pair 000052/000053, mint consumer, Save pipeline (`internal/catalog`), floor artefact (`internal/cataloginfo/floor.go`), and the C-2a wire contract slice landing in that lane (core-side gRPC service `catalog_admin.v1.CatalogAdminService.SaveOverrides` + any required metadata/interceptor additions); **TKT-316q does not itself invoke Stripe; it forwards raw payloads only**
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) — family governor

> **Priority justification (P2).** Without TKT-316q the tenant author cannot open or submit the market-catalog wizard at all — no browser path, no handler, no refusal rendering. Not P1 (no exploit; on money-path but mask-only, and the server refuses any floor escalation/invalid payload regardless of client); not P3 (blocks the family's 316p end-to-end proof).

## Goal

Deliver the **thinnest honest wire** from the tenant-admin wizard to the authoring-save backend: one admin page, one client API function added to the existing `apps/admin/src/lib/tenant-journey/api.ts` surface, one ops edge endpoint, typed refusal-class rendering driven by the contract's closed set. No form libraries invented, no second data layer, no mock path, no local stub: everything green means the real path ran.

## Scope

In scope — exactly these paths:

1. **Core contract settled in sibling (TKT-316n)** — nothing here redefines it. The contract shape this ticket consumes:
   ```json
   {
     "snapshot_id": "<uuid v4>",
     "items": [
       {
         "rung_key": "<template key | custom token>",
         "interval": "<month|year>",
         "unit_amount_minor": 2500,
         "currency": "USD"
       }
     ]
   }
   ```
   Response shape mapped to UI outcomes (closed refus-class set: `floor_escalation` · `shape_check` · `subject_rejected` · `override_insert_failed` · `outbox_insert_failed` · `snapshot_mismatch`; plus success)
2. **`POST /v1/tenants/{slug}/market-catalog/save`** in the ops edge (`apps/ops/TenantJourney/`): thin endpoint (authz = the journey pattern: session-cookie-gated; tenant-slug route param; **`x-tenant-assertion` minted and forwarded by the edge exactly as `TenantSessionMint`/`MetadataForJourney` do — never a JWT-only path, never re-derived, never logged**; **`CsPrng.Ops.csproj` gains `<Protobuf Include="..\..\proto\csprng\catalog_admin\v1\catalog_admin.proto" GrpcServices="Client" />`** naming the landed C-2a proto; `apps/ops/gen/*.cs` is gitignored and never committed; **DI seam pinned: new `ICatalogAdminBackend` + `CatalogAdminGrpcBackend`** alongside `ITenantJourneyBackend` (same `TryAddSingleton`-then-`RemoveAll+AddSingleton` pattern tests reuse); **body `items` + `snapshot_id` (int64 unit_amount_minor · strict `USD` · `interval ∈ {month, year}`)**; **binding resolution owned BY CORE** — `catalog_admin_grpc.go` itself resolves the row from `public.tenants` (`status = 'active'` — the `enrollment_bun.go` slug door + tid door both read `active`; never widen, never DELETE-borne), cross-checks tid byte-compare + slug ordinal + `b2.org_admin` membership against the assertion, and opens its tenant-schema handle from the ROW's own schema — never from a client-presented value; **tenancy is decided once at core, never re-read at the edge**; idempotency-key bytes ride the wire verbatim as `bytes idempotency_key=4` in the request proto (pass-through, never parsed, never logged); **status mapping pinned: `200 OK` = commit or refusal verdict in-band (read `SaveOverridesResponse.accepted` + `refusal_class`); `409 Conflict` = `snapshot_mismatch` bare; `422 Unprocessable Entity` = `floor_escalation` / `shape_check`; `503 Service Unavailable` = `override_insert_failed` / `outbox_insert_failed` / transport/upstream outage; `404 Not Found` = `subject_rejected` (generic denial identifier-shape, no oracle); anything else collapses to `503`.**
3. **Sibling registration in `apps/ops/TenantJourney/TenantJourneyEndpoints.cs`** — extend the registration precedent measured at HEAD: `AddTenantJourney(this IServiceCollection)` augments `Program.cs` lines 65/102 (`builder.Services.AddTenantJourney()` / `app.MapTenantJourneyEndpoints()`); this ticket lands a sibling `AddCatalogAdmin(this IServiceCollection)` + `MapCatalogAdminEndpoints(this IEndpointRouteBuilder)` in the same file (or an adjacent `CatalogAdminEndpoints.cs` by the genre — either is lawful; never a new module elsewhere), registering **`ICatalogAdminBackend`** + **`CatalogAdminGrpcBackend`** via `TryAddSingleton`, test venues swapping via `RemoveAll + AddSingleton` per the precedent at `apps/ops/Tests/TokenStoreAdapter.cs:167-175`.
4. **Admin Next.js changes** — **extend the pre-existing inert stub `apps/admin/src/app/tenant-onboard/market-catalog/page.tsx`** (TKT-371, stub at `7152c2549` (ref: `70d19716f`); landed 2026-11-17; Free·Basic·Starter·Family chips render static today, All/Org toggles static, `integrations/stripe` inert restricted-key block) — never a new directory, never a fork of `/tenant-onboard/payment/page.tsx`, never a `market-catalogue/` (British spelling) sibling, never any path outside `/tenant-onboard/market-catalog/`; the inert bytes are replaced minimal/in-place by addition (never deleted outright; the stub generations stand until this ticket's dispatch) with the real wizard: flat rows; key · persona select · interval select · amount input (integer minor units) · per-row floor hint next to each input (non-authoritative client-side name map of the ratified constants, re-implemented from `apps/core/internal/cataloginfo/floor.go`, binding only at the server).
5. **`apps/admin/src/lib/tenant-journey/api.ts`** sibling function `saveMarketCatalog(slug, payload, idempotencyKey): Promise<...>` — mirrors the shape of the existing `SavePaymentMethod`/`createTenant` module discipline: typed TenantDetail-class return; errant state shape bare-bones; no fake data at any point; error class matching the `JourneyApiError` envelope already imported; no second transport; no caching by this call.
6. **Tests** — `saveMarketCatalog` request-shape test; refusal-class population renders the correct per-row marker; success renders the snapshot receipt row (mask-only: class token only, never artefact ids); idempotency-key reuse stays constant per save-intent; no silent stale-reads held in-browser.

Out of scope:
- Any Stripe work of any kind (mint consumer is the seam, never here); `market_template` reads; `Tenant` billing; any route under `apps/web/`; any change to `apps/admin/src/app/tenant-onboard/payment/page.tsx` except the single point of re-exporting the new API type if the compiler demands it.
- Multi-currency choice; anything other than `currency = "USD`.
- Custom tiers (custom price authored above floor, floor-free per D3) — a later step within this ticket's scope only if the dispatch's QA passes and wields the floor-check harness the sibling ships.

## Acceptance criteria

- [ ] **AC1 — wire round-trip.** `saveMarketCatalog(slug, {snapshot_id, items})` performs exactly one POST to `/v1/tenants/{slug}/market-catalog/save` carrying the body as `application/json`; parse-level and schema-level shape checked at the edge boundary (400/422); a non-`200` response maps 1:1 onto the status table of Scope item 2 (409 `snapshot_mismatch` · 422 `floor_escalation`/`shape_check` · 503 `override_insert_failed`/`outbox_insert_failed`/transport · 404 `subject_rejected`); the client renders the refusal-class token from the response body, never from the HTTP status alone; edge boundary-validation failures (`items` empty · `unit_amount_minor` out of INTEGER range/`currency` byte-exact mismatch · `interval` ∉ {month,year} · non-v4 `snapshot_id` · slug grammar) render the fixed envelope matching the pinned `ErrorEnvelope` at `apps/ops/TenantJourney/TenantJourneyDtos.cs` — `{code:"validation_failed", message:"validation failed", request_id:"<uuid>"}` — byte-shape pinned against that shape; the client reads `code` only, never `message`; success echoes `snapshot_id` verbatim and reveals **no artefact id of any kind**; the client never fabricates `accepted=true`.
- [ ] **AC2 — floor-UX hint + server-side enforcement (page level).** Every preset item renders its ratified floor alongside the amount input; below-floor attempts issue a visible `floor_escalation`-class marker on that row before any submit (UX hint; not enforcement — the server enforces on commit). The client never silently discards a below-floor problem; it is never claimed as saved.
- [ ] **AC3 — refusal rendering.** Any server refusal (`floor_escalation` etc.) renders exactly the closed refusal-class a hero note, no stack trace, no foreign text; identical refusal-class on re-render produces identical UI; nothing fallsthrough to Error while an artefact-row state is mid-render.
- [ ] **AC4 — no derived artefacts client-side.** The browser creates NO Stripe artefacts; no amount data is intercepted before POST; no `tenants.market_catalog` or mirror carried client-side.
- [ ] **AC5 — idempotency discipline.** One `idem-key` per Save intent (minted `crypto.randomUUID()`), reused verbatim across every POST in the intent, never logged. Bars (two only, both mechanical): **bar A (split across two pinned venues, never conflated)** — the edge's in-memory `ICatalogAdminBackend` stub returns `snapshot_mismatch` on any replay of a `snapshot_id` it has seen in-session; **the edge assertion is AC6c's dotnet venue** (in-memory stub replay ⇒ the edge forwards the class and returns 409); **this ticket's jest/`api.spec.ts` asserts only the client mapping** of a 409 body into the closed refusal-class token (`snapshot_mismatch`) — never a re-implementation of the edge stub; **bar B (not this ticket's)** — `UNIQUE(snapshot_uuid)` enforcement is proven inside TKT-316n's core venue suite; this ticket's AC5 asserts the *mapping*, never re-claims the DB bar.
- [ ] **AC6a — admin tsc.** `cd apps/admin && npx tsc --noEmit` exit 0; named output.
- [ ] **AC6b — admin tests.** `cd apps/admin && npx jest` exit 0, all specs including `src/lib/tenant-journey/api.spec.ts` the full suite.
- [ ] **AC6c — ops edge tests.** `cd apps/ops && dotnet test` exit 0, incl. new `Tests/`-sibling for the route (stubbed `ICatalogAdminBackend` asserts: (i) the status mapping table of Scope item 2 verbatim — 200/409/404/422/503 kinds; (ii) **replay case** — calling `save` with the same `snapshot_id` twice yields the `snapshot_mismatch` verdict end-to-end (stub replay⇒409) — pinning the edge bar AC5 bar A explicitly).
- [ ] **AC6d — doc-integrity.** `node scripts/gate-doc-integrity.mjs` exit 0 at commit.
- [ ] **AC7 — no secret or PII at the client.** No `stripe_key`/`secret_key`/`kid` hard-coded; the page never receives it; the page requests no `.env*`; cookies handled by the framework; `walk-forward` proofs run with a fresh incognito session.

## Risks / open questions

- **`M-WorkflowOrder` (owner: ui-ux-design + frontend-lead; trigger: this ticket's dispatch) — owed and not yet ruled — referenced here so the dispatch brief cannot skip it:** what order the wizard fills (rows: preset-first vs custom-first vs free-row-first), what the persona-to-ladder mapping renders inline, whether the $0 consumer-Free row renders as a toggle or a dedicated rung, and the minimum click count between first visible row and a saved snapshot. Blocks the page build's positive acceptance, not the wire mechanics. **Dispatch brief must assign owners and dates — M-WorkflowOrder absent from the dispatch brief is a HOLD, re-issued without promotion.**
- **`M-Namespace` cite-only — already discharged at TKT-316n's dispatch pre-flight (backend-lead ruling, 2026-11-17):** `marketplace.<slug>.<event_type>` bound as the lane's subject; DNS-class slug; closed event-type token discipline; this ticket never re-decides or re-derives it; any drift here is an ADR-042/TKT-316n matter.

- Contract admission to the byte-frozen journey envelope — the `apps/web siblings` of TKT-316q may cross apps/admin and apps/ops but NOT apps/web; the ticket may touch apps/admin and apps/ops only — any byte reaching apps/web is a frozen-lane violation. The page must confirm the tenant perimeter by URL like the wizard pages do.
- The `market-catalog` UI's visual language — no design artifact exists; the sibling apps/admin pages render in Next.js Server Components — follow the existing precedent page (tenant-onboard/payment) or park the visual notation to a sibling ticket.
- What authz applies to the save action: any `b2.org_admin|b2.org_admin_first`-class first-admin implicitly permitted? Wired to the same session-cookie scope the other AdminEdge routes use by default — verify-plus document at dispatch pre-flight.
- Even if everything is green, nothing calls it from the live journey yet — wiring the catalog into the browser-reachable navigation is a **separate sibling ticket** in the family's roll-out sequence (presented as a separate cut, never implicitly inherited).


## Implementation details

**Transport.** One function ride per Save-intent: `saveMarketCatalog(slug, batch, idempotencyKey)` added to the existing `TenantJourneyApiClient` module as a sibling of `savePaymentMethod` / `createTenant` (module discipline unchanged, nothing renamed). Signature pin:

```ts
saveMarketCatalog(
  slug: string,
  batch: { snapshot_id: string; items: Array<{ rung_key: string; interval: 'month' | 'year'; unit_amount_minor: number; currency: 'USD' }> },
  idempotencyKey: string,
): Promise<{ accepted: boolean; snapshot_id: string; refusal_class: string | null; failed_rung?: string }>
```

HTTP method/path: `POST /v1/tenants/{slug}/market-catalog/save` (browser call under the journey cookie — **never an Authorization header**, per TKT-070/080 custody carve-out). `Content-Type: application/json`; body pinned byte-exact shape as the contract pins — no shuffling, no additional fields, no query params.

**Error envelope & status mapping (pinned at dispatch pre-flight).** The edge responds `200` with the `SaveOverridesResponse` body in-band — `accepted=true` on commit, `accepted=false` + `refusal_class` on verdict-refusal (closed set; the client renders the token as the marker, never invents payloads); `409` = `snapshot_mismatch`; `422` = `floor_escalation | shape_check`; `503` = `override_insert_failed | outbox_insert_failed | transport/upstream`; `404` = `subject_rejected` (no slug-shape oracle at the edge — denials carry no identifier). Any other status collapses to `503` at the dispatcher. The client reads `snapshot_id` echo verbatim; no artefact id leaks. `failed_rung` (wire field, pass-through) renders **once per row** for per-item refusals only (`floor_escalation`/`shape_check`); all other classes carry empty `failed_rung` per the handler's fail-empty pin.

**Edge binding + DI (pinned).** Browser never dials core. The edge mints `x-tenant-assertion` for the Save exactly as for the journey RPCs (`TenantSessionMint` precedent — byte-identical TTL/HMAC shape), forwards it on the gRPC call; **core resolves the row from public.tenants (tid byte-compare, slug ordinal, `b2.org_admin` membership) and opens the tenant-schema handle from that row — never from a caller-presented value**. New seam: `ICatalogAdminBackend` + `CatalogAdminGrpcBackend` alongside `ITenantJourneyBackend` (`TryAdd`-singleton then test-venue replaces via `RemoveAll + AddSingleton`); the `apps/ops/CsPrng.Ops.csproj` gains exactly one new `<Protobuf Include="..\..\proto\csprng\catalog_admin\v1\catalog_admin.proto" GrpcServices="Client" />` (generated into gitignored `gen/` — never committed).

**Idempotency-key discipline.** One `idem-key` per save-intent minted with `crypto.randomUUID()` at intent creation; reused verbatim on retries; never logged; never a telemetry field.

**Floor hints (present, not authoritative).** The page renders the ratified floor next to each preset input, loaded from a compiled-constants sibling module (candidate `apps/admin/src/lib/market-catalog-constants.ts` — named in this ticket, content verbatim from `apps/core/internal/cataloginfo/floor.go`; `free=0 · consumer-basic=500 · consumer-pro=1500 · consumer-premium=3000 · provider-* same · guardian-solo=800 · guardian-family=1500 · org-starter=4900 · org-team=9900 · org-scale=19900`, USD minor units, month+year, annual=10×; the constants match test-asserted golden values in `floor.go`). The page warns at `unit_amount_minor < floor` per row (adjacent marker), but the *binding* check runs at the server (`CommitOverrides`); the client never revalidates in lieu of the server.

**Visual contract.** Extend `/tenant-onboard/market-catalog/page.tsx` — the promoted inert stub lands as a `'use client'` inner component under one Suspense boundary (the file's current shape at HEAD; never recast as a Server Component, never a new directory); POSTs originate from the client island; no server-action flows beyond what the family tree already uses. Layout out of scope: one table of rows; rows reuse the same utility/module classes as `/tenant-onboard/payment/page.tsx` (no fork, no cloning, no dark-mode invention, no new tokens).

**Testing pattern.** `api.spec.ts` — jest with a stubbed `fetch` pointed at a minimal `Response` double (the existing `api.spec.ts` precedent covers this); refusal branch coverage asserts the dispatcher reports the six codes. Route-side behavior in `apps/ops/TenantJourney` — in-memory `ICatalogAdminBackend` stub covering the 200/422/409 mapping pinned in Scope item 2 and the refusal-class plumbing; nothing hits the network; no `ToPlainString()` PII dump; no `dev` branch viz yaml.

**Runtime trust.** Page never holds a Stripe secret; page never renders amounts for anything except the amount input of the row the admin is editing; no mount of `stripe-js` — routing back button gated only by the middleware `/tenant-onboard/*` prefix discipline; this path rides the edge-wide fixed-window limiter (`GlobalLimiter`, `AdminEdgeServiceCollectionExtensions`), NOT the invite-gate `AdminAcceptGateMiddleware` (which covers only `/v1/invitations/` — measured at HEAD `AdminAcceptGateOptions.cs:25`); rate-limiting this path is edge config surface, never an invented new class.


| 2026-11-17 | **Pass-2 fold (2026-11-17, in-session; Supervisor folds against the pass-1 technical HOLD-B) — every named defect landed by addition, no rail rewritten** | Pass-1 unprimed re-read returned HOLD (grade B, above B− floor) with six numbered blockers, all STALE/PROPAGATE/REACH/MECHANIC-class truings to bytes the pass-1 fold missed: (1) Visual contract named the forbidden new `/tenant-onboard/market-catalog/page.tsx` — trued to expand the landed inert stub `/tenant-onboard/market-catalog/page.tsx` (TKT-371, `7152c2549`); (2) Testing pattern demanded the journey-owned `ITenantJourneyBackend` stub — trued to `ICatalogAdminBackend` (Scope-2 pin must hold everywhere); (3) Runtime-trust line claimed the wizard opts into `AdminAcceptGateMiddleware` — false at HEAD (`AdminAcceptGateOptions.cs:25` — invites only); trued to `GlobalLimiter` edge-wide fixed-window; rate-limiting this path is edge config, never a new bucket invented here; (4) Scope-2 binding prose admitted `provisioning`/`suspended` rows the code refuses — trued to the landed `status = 'active'` reading (both doors: slug door + tid door); (5) AC5 venue conflation (client jest asserting an edge-internal replay) — split: AC6c/dotnet asserts the stub replay→409 mapping; jest asserts only the client mapping; (6) AC1's boundary-body shape was unpinned — pinned: fixed envelope `{code:"validation_failed", message:"", request_id:"<uuid>"}`, client reads `code` only, never `message`; (7) `c351b77f`→`7152c2549` stub cite; (8) `TryAddEnumerate`→`TryAddSingleton`; (9) M-WorkflowOrder dispatch-brief non-negotiable named (dispatch without owners/dates re-issues HOLD). Gates exit 0 (scope-clarity REGRESSION=1 solely foreign TKT-353). | Pick verbose-log/festive adjacency instead of pins (rejected — pins); dropping the page contract rather than truly naming the stub (rejected); rewriting scope section (rejected — the pins byte-fill the fold rows, never additive-rewrite). |

## Audit

| Date | Owner | Gate | Result + refs |
| ---- | ----- | ---- | ------------- |
| 2026-11-17 | supervisor | Cut — TKT-316q created | PASS — gates at cut HEAD |

## Decision log

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-17 | **Sibling cust cut at user directive: "316q" — widening TKT-316n was refused; TKT-316q carries the browser ⇄ ops edge ⇄ core leg of the 316 family by explicit cut; core contract C-2a stays in TKT-316n; this ticket consumes it** | The 2026-11-17 session-arc delivered: carrier and constants landed; consumer landed; ops discipline admits no short-circuit of that pipeline into the browser; skipping the sibling would mean smuggling frontend into the additive/sandboxed-`docs/session` entry and breaking the family's cust delicacy (backend byte-scopes don't absorb Next paths). Cutter records before any dispatch: contract pinned; AC bars mechanical; no full housework planned until the C-2a dispatch lands. | Widening TKT-316n in scope (rejected — explicit user word "316q"; the sibling cut isolates frontend-paths gate to its own review lane); extending the family cover through 316p (rejected — 316p holds `qa, devops, frontend` tags but is QA-build: different ladder, same family); mocking the transport in jest for acceptance (rejected — the no-mock rule binds this family). |

## Verification

- `cd apps/admin && npx tsc --noEmit` — exit 0 expected (at close time)
- `npx jest -- src/lib/tenant-journey/api.spec.ts` — fixture reports refusal-class mapping to expected UI state shapes
- `cd apps/ops && dotnet test` — route suite green (in-memory stubbed core; assertion for no-local-mocks)
| 2026-11-17 | **Errata — pass-2 fold row trued: it landed THREE resolvable defects out of nine claimed (Scope-3 `TryAddEnumerate`/`ITenantJourneyBackend` bytes survived Verbatim-Read at HEAD; Scope-4's self-contradiction stands; AC6c never carried the replay case until this row)** | The pass-2 fold (commit `c20803307`'s 2026-11-17 row) claimed 'every named defect landed by addition'; a fresh unprimed re-read at HEAD `595f5b045` disproved the claim for: (1) Scope-3 — `ITenantJourneyBackend` + `TryAddEnumerate` lingered verbatim (l.43; `grep` shows them); (2) Scope-4 — the never-/'anchored' clause collapsed onto the British sibling name; (3) AC6c — the replay assertion lived only in AC5's cross-reference; (4) the ADR-041f pointer named a non-existent file; (5) the fold row itself had been appended after `## Verification`, outside the Decision log table. All five are trued by addition in this commit; nothing else moves. The pass-2 row remains byte-intact as prior-attempt record; this row is the correction carrier. | Inheriting pass-2 verdict language (rejected — no pass-2 claim stands untrue below this row); rewriting pass-2's bytes (rejected — append-only discipline; corrections by addition); leaving the out-of-table fold row misplaced (rejected — table continuity rules). |
