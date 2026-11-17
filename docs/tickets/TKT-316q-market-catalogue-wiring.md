<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316q — Tenant-facing market catalogue wiring: admin wizard ⇄ ops edge ⇄ core (child of TKT-316)

- **Type:** feature
- **Priority:** P2
- **Tags:** frontend, backend, security
- **Status:** draft
- **Responsible agent:** frontend-dev (build lane) + backend-dev (ops edge route); pre-flight first; dispatch per the user's word
- **Agents (lifecycle):** frontend-dev (admin wizard page + `lib/tenant-journey/api.ts` sibling client); backend-dev (ops AdminEdge thin-endpoint slice + its tests); frontend-lead (frontend QA); backend-lead (seam/envelope review); security (custody review — new money-path browser actor); devops-qa (final gate); project-manager (index mirror)
- **Created:** 2026-11-17
- **Created at HEAD:** `2db5efa1694d3058efef76e11fe9f6f92a6a2b40`
- **Linked ADRs:** [ADR-041f](../adr/ADR-041f-tenant-authored-market-catalogue.md) — **accepted** (the authoritative contract for catalogue behaviour; its pins bind this ticket) · [ADR-041](../adr/ADR-041-tenant-admin-journey-transport.md) — journey transport discipline · [ADR-027](../adr/ADR-027-b1-admin-surface-separation.md) — two-origins discipline (`/tenant-onboard/*`) · [ADR-041c](../adr/ADR-041c-tenant-mor-onboarding-artifacts.md) — custody model for catalogue-lane artefacts · [ADR-041d-promotion-work-sibling?](../adr/ADR-041d-universal-journey-state-streaming.md) — journey stage read vocabulary cited on render
- **Depends on:** TKT-316n (`open`) — the mint lane: carrier (`public.market_template`), dedup, migration pair 000052/000053, mint consumer, Save pipeline (`internal/catalog`), floor artefact (`internal/cataloginfo/floor.go`), and the C-2a wire contract slice landing in that lane (core-side gRPC service `catalog_admin.v1.CatalogAdminService.SaveOverrides` + any required metadata/interceptor additions); **TKT-316q does not itself invoke Stripe; it forwards raw payloads only**
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) — family governor

> **Priority justification (P2).** Without TKT-316q the tenant author cannot open or submit the market-catalogue wizard at all — no browser path, no handler, no refusal rendering. Not P1 (no exploit; on money-path but mask-only, and the server refuses any floor escalation/invalid payload regardless of client); not P3 (blocks the family's 316p end-to-end proof).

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
2. **`POST /v1/tenants/{slug}/market-catalogue/save`** in the ops edge (`apps/ops/TenantJourney/`): thin endpoint (authz same as other journey routes; tenant-slug route param; session-cookie-gated; body `items` + `snapshot_id`; server-side binding resolves `slug → schema_name` and builds the core RPC precondition; idempotency-key forwarded verbatim as the header already used for journey RPCs — never logged; 201/200/409/422 envelope discipline per the thin-controller pattern).
3. **`TenantJourneyAdminController`** (or sibling module registration) wiring the route, DI-scoped to the `ITenantJourneyBackend` gRPC client seam, same `TryAdd` registration pattern as siblings, with a `TryAddEnumerate` registration for the new backend.
4. **Admin Next.js changes** under `apps/admin/src/app/tenant-onboard/market-catalogue/page.tsx` (or under the pinned tenant-onboard family tree — directory name pinned at dispatch pre-flight; never invent a new family): minimum-work wizard rendering the flat items table — every item a row: key · persona selector · interval select · amount input (minor units as integer) · per-row floor hint against the client's copy of the floor bundle (referenced verbatim from the ratified constants, NOT copied — re-implement via the same source of truth, or consume a literal constant bundle mounted at packages/admin — the pin is: UX-expert hints ARE NOT authority, never client-enforced, mirrors only; every refusal decision rides the server).
5. **`apps/admin/src/lib/tenant-journey/api.ts`** sibling function `saveMarketCatalogue(slug, payload, idempotencyKey): Promise<...>` — mirrors the shape of the existing `SavePaymentMethod`/`createTenant` module discipline: typed TenantDetail-class return; errant state shape bare-bones; no fake data at any point; error class matching the `JourneyApiError` envelope already imported; no second transport; no caching by this call.
6. **Tests** — `saveMarketCatalogue` request-shape test; refusal-class population renders the correct per-row marker; success renders the snapshot receipt row (mask-only: class token only, never artefact ids); idempotency-key reuse stays constant per save-intent; no silent stale-reads held in-browser.

Out of scope:
- Any Stripe work of any kind (mint consumer is the seam, never here); `market_template` reads; `Tenant` billing; any route under `apps/web/`; any change to `apps/admin/src/app/tenant-onboard/payment/page.tsx` except the single point of re-exporting the new API type if the compiler demands it.
- Multi-currency choice; anything other than `currency = "USD`.
- Custom tiers (custom price authored above floor, floor-free per D3) — a later step within this ticket's scope only if the dispatch's QA passes and wields the floor-check harness the sibling ships.

## Acceptance criteria

- [ ] **AC1 — wire round-trip.** `saveMarketCatalogue(slug, {snapshot_id, items})` performs exactly one POST at `/v1/tenants/{slug}/market-catalogue/save` carrying the body exactly as the core contract requires (`POST-MIME idempotent ISO-standard JSON`; verbatim shape match with the contract this wiring consumes); fails closed (error envelope, never fabricated success) on any non-200/201/422-202-201-200-class response.
- [ ] **AC2 — floor-UX hint + server-side enforcement (page level).** Every preset item renders its ratified floor alongside the amount input; below-floor attempts issue a visible `floor_escalation`-class marker on that row before any submit (UX hint; not enforcement — the server enforces on commit). The client never silently discards a below-floor problem; it is never claimed as saved.
- [ ] **AC3 — refusal rendering.** Any server refusal (`floor_escalation` etc.) renders exactly the closed refusal-class a hero note, no stack trace, no foreign text; identical refusal-class on re-render produces identical UI; nothing fallsthrough to Error while an artefact-row state is mid-render.
- [ ] **AC4 — no derived artefacts client-side.** The browser creates NO Stripe artefacts; no amount data is intercepted before POST; no `tenants.market_catalogue` or mirror carried client-side.
- [ ] **AC5 — idempotency discipline.** Each Save intent mints one `idem-key` attached to every POST of this intent (including retries); a retry never double-creates artifacts (server `UNIQUE(snapshot_uuid)` enforces; test asserts).
- [ ] **AC6 — gates.** `cd apps/admin && npx tsc --noEmit` exit 0 · `npx jest` all green for the path family · route test suite green · `node scripts/gate-doc-integrity.mjs` exit 0 at commit · migration-policy parity for the ops edge (if the edge shares the gateway registry discipline with the in-tree precedent)
- [ ] **AC7 — no secret or PII at the client.** No `stripe_key`/`secret_key`/`kid` hard-coded; the page never receives it; the page requests no `.env*`; cookies handled by the framework; `walk-forward` proofs run with a fresh incognito session.

## Risks / open questions

- Contract admission to the byte-frozen journey envelope — the `apps/web siblings` of TKT-316q may cross apps/admin and apps/ops but NOT apps/web; the ticket may touch apps/admin and apps/ops only — any byte reaching apps/web is a frozen-lane violation. The page must confirm the tenant perimeter by URL like the wizard pages do.
- The `market-catalogue` UI's visual language — no design artifact exists; the sibling apps/admin pages render in Next.js Server Components — follow the existing precedent page (tenant-onboard/payment) or park the visual notation to a sibling ticket.
- What authz applies to the save action: any `b2.org_admin|b2.org_admin_first`-class first-admin implicitly permitted? Wired to the same session-cookie scope the other AdminEdge routes use by default — verify-plus document at dispatch pre-flight.
- Even if everything is green, nothing calls it from the live journey yet — wiring the catalogue into the browser-reachable navigation is a **separate sibling ticket** in the family's roll-out sequence (presented as a separate cut, never implicitly inherited).


## Implementation details

**Transport.** One function ride per Save-intent: `saveMarketCatalogue(slug, batch, idempotencyKey)` added to the existing `TenantJourneyApiClient` module as a sibling of `savePaymentMethod` / `createTenant` (as committed, the wire mirrors the existing module's shape). Signature pin:

```ts
saveMarketCatalogue(
  slug: string,
  batch: { snapshot_id: string; items: Array<{ rung_key: string; interval: 'month' | 'year'; unit_amount_minor: number; currency: 'USD' }> },
  idempotencyKey: string,
): Promise<{ accepted: boolean; snapshot_id: string; refusal_class: string | null }>
```

HTTP method/path: `POST /v1/tenants/{slug}/market-catalogue/save` (browser call under the standard journey cookie **— never an Authorization header**, per TKT-070/080 custody carve-out). `Content-Type: application/json`. Body exactly the frozen shape above; any 200 with ambiguous artifacts-admissible payload renders the same as success (no derived artefact readouts beyond `snapshot_id` echo).

**Error envelope.** Non-2xx maps to `JourneyApiError` (existing union) carrying `code` and `request_id` verbatim; nothing else is rendered to the user — no status text beyond the matching refusal-class token for `floor_escalation` / `shape_check` / `subject_rejected` / `override_insert_failed` / `outbox_insert_failed` / `snapshot_mismatch`. The page's refusal dispatcher is a closed switch over the same six codes; any other code degrades to a generic refusal marker (server is authority; client never fabricates success).

**Idempotency-key discipline.** One `idem-key` per save-intent minted with `crypto.randomUUID()` at intent creation; reused verbatim on retries; never logged; never a telemetry field.

**Floor hints (present, not authoritative).** The page renders the ratified floor next to each preset input, loaded from a compiled-constants sibling module (candidate `apps/admin/src/lib/market-catalogue-constants.ts` — named in this ticket, content verbatim from `apps/core/internal/cataloginfo/floor.go`; `free=0 · consumer-basic=500 · consumer-pro=1500 · consumer-premium=3000 · provider-* same · guardian-solo=800 · guardian-family=1500 · org-starter=4900 · org-team=9900 · org-scale=19900`, USD minor units, month+year, annual=10×; the constants match test-asserted golden values in `floor.go`). The page warns at `unit_amount_minor < floor` per row (adjacent marker), but the *binding* check runs at the server (`CommitOverrides`); the client never revalidates in lieu of the server.

**Visual contract.** Next.js Server Component under `/tenant-onboard/market-catalogue/page.tsx` — same family tree as `payment/page.tsx` (Suspense around the client island; POSTs from the client component; no server-action flows beyond what the family tree already uses). Layout out of scope: one table of rows; rows mirror `payment/booking` styling (Tailwind utility classes from the same module-scoped `globals.css` tokens); no dark-mode invention; no new tokens.

**Testing pattern.** `api.spec.ts` — jest with a stubbed `fetch` pointed at a minimal `Response` double (the existing `api.spec.ts` precedent covers this); refusal branch coverage asserts the dispatcher reports the six codes. Route-side behavior in `apps/ops/TenantJourney` — in-memory `ITenantJourneyBackend` stub covering the 2xx/422 mapping and the refusal-class plumbing; nothing hits the network; no `ToPlainString()` PII dump; no `dev` branch viz yaml.

**Runtime trust.** Page never holds a Stripe secret; page never renders amounts for anything except the amount input of the row the admin is editing; no mount of `stripe-js` — routing back button gated only by the middleware `/tenant-onboard/*` prefix discipline; the wizard's rate-limit bucket (AdminAcceptGateMiddleware) applies to this path by prefix match.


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
