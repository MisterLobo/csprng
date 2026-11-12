<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316g — First-admin payment credentialing step (`/tenant-onboard/payment`)

- **Type:** feature
- **Priority:** P2
- **Tags:** frontend, backend, security
- **Status:** draft
- **Responsible agent:** architect
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); (pending) backend-dev (ops/core + migration); (pending) frontend-dev (page + payment Element); (pending) backend-testing (testing); (pending) security (QA static); (pending) backend-lead (QA code review); (pending) backend-lead (closer)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md) — family governor; this ticket is Slice G: the first-admin-only payment credentialing step pinned by ADR-041's Deferred row (2026-11-11) and D9.
- **Linked ADR:** [ADR-041 — Tenant-admin journey transport](../adr/ADR-041-tenant-admin-journey-transport.md): D9 (step map binding `first_admin`: accept → `/tenant-onboard/payment` mandatory → `/onboarding/organization` → `/settings/tenant` → welcome → organization → team → billing → settings → complete); D11 (Ops-REST + Core-gRPC paired binding); Deferred rows at `:332` (`backend-lead` + `frontend-lead` — “Before the first-admin journey ships; with the TKT-316a dispatch or the first-admin slice”), at `:333` (`savePaymentMethod` + `getOrCreateStripeCustomer(tenantId)` get-or-create), and at `:87`-of-D12 (paired REST shape + audience).
- **Depends on:** ADR-041 (accepted 2026-11-12), TKT-316a's organization/team/settings/federated plan surfaces (this ticket adds a new gated route class), TKT-277d (frozen PATCH/GET contract extension owner), TKT-352 (journey carrier for the payment surface), TKT-156b (Stripe adapter live — unblocks live-mode testing when SaaS billing lands).

## Goal

End-to-end card-collect-only credentialing for the `first_admin` audience of the tenant-admin journey: after accept, before the B1 wizard continues, the founder lands on `/tenant-onboard/payment`, attaches a card to a tenant-scoped Stripe customer (Stripe Payment Element, SetupIntent, no charge, no plan change, no capture), and the tenant record is updated to carry the resulting payment-method reference; the mask-only read projects `payment_method_present = true` into `getTenant` for the checklist derivation. `b2.*` audiences NEVER render or reach the route; no PAN ever touches anything we own.

## Background / context

- Nothing in the tree captures a card for the tenant journey: no `/tenant-onboard/payment` route exists; ops has no `createPaymentSetupIntent`/`savePaymentMethod` pair; core has no `payment_method_id` on `public.tenants`; the journey client cannot call either action. The ADR pins it; the Deferred row 332 names its owner and its blocker role for the first-admin journey.
- Three pins must agree — record pointers: `:87` (Deferred), `:83` (D12 first-admin row), `:135` (payment page binding) — all name the same three contract shapes: paired ops REST (`POST …/payment → createPaymentClientSecret`; `POST …/payment/save → savePaymentMethod({payment_method_id})`), core gRPC `CreatePaymentSetupIntent`/`SavePaymentMethod`, the `payment_method_id` column on `public.tenants` (`pm` reference, never PAN, read back mask-only as `payment_method_present`), the Stripe Connect (or direct) customer created once via `getOrCreateStripeCustomer(tenantId)` with get-or-create semantics.
- The wire binds `first_admin` audience only: the accept invite's `audience` field governs routing (the page renders only for `first_admin`); the ops REST path mirrors `/accept/invite`-class pre-auth gates; the core route binds audience server-side.

## Scope

- In scope:
  - **Migration** (Go-first chain per `docs/architecture/migration-policy.md`): `apps/core/internal/models/public.go` — `Tenant` gains `PaymentMethodID *string bun:"payment_method_id,nullzero,type:text"` (nullable; stored only for first-admin-credentialed tenants); model in same commit as `migrate diff`-generated `.up.sql` + `.down.sql`; schema-erd refresh in the same commit.
  - **Proto** (`proto/csprng/tenant/v1/tenant.proto`): `GetTenantRequest` gains no fields; `GetTenantResponse.tenant` `TenantDetail` gains `bool payment_method_present` **by additive optional field** (new field `payment_method_present = 15` on `TenantDetail`, additive); two new RPCs `CreatePaymentSetupIntent(…)/CreatePaymentSetupIntentResponse(client_secret)` and `SavePaymentMethod(…payment_method_id)/SavePaymentMethodResponse(ack)` under `TenantJourneyService` (`CreatePaymentSetupIntentRequest`/`SavePaymentMethodRequest`); regenerate via `buf.gen.yaml`.
  - **Core svc** (`apps/core/internal/journey/service.go` + `contracts_draft.go`): `CreatePaymentSetupIntent` (audience-bound to first_admin; Stripe SetupIntent against `getOrCreateStripeCustomer(tenant.id)`; no PAN stored; invalid audience → InvalidArgument), `SavePaymentMethod` (audience-bound to first_admin; stores `payment_method_id` on the tenant row; NO other fields patched); `TenantDetail` detail() projects `payment_method_present = (payment_method_id != nil && * != "")`; both RPCs route through the existing tenant-assertion carrier (TKT-352) grant class (NOT `b2.*`; the first-admin audience is allowed alone).
  - **Ops seam** (`apps/ops`): thin REST pass-through for the two routes (`POST /v1/tenants/{slug}/payment/setup-intent` and `POST /v1/tenants/{slug}/payment/save-method`); audience guard reads the accept-session's audience (`first_admin` only; other audiences → 403; unknown origin → 401); CSRF double-submit identical to accept's; rate-limit partitioned identically to the accept family; `x-request-id` echoed.
  - **Admin client** (`apps/admin/src/lib/tenant-journey/api.ts` + new `payments.ts`? or a focused new module): two calls `createPaymentSetupIntent`, `savePaymentMethod` — Accepts only from this slice; the existing `tenant-journey/api.ts` gains ONE additive pair, no signature changes to `getTenant`/`patchTenant` other than `TenantDetail` widen with `payment_method_present` (additive). D3-tier redactions unchanged.
  - **`/tenant-onboard/payment` page** (`apps/admin/src/app/tenant-onboard/payment/page.tsx`): renders only for the `first_admin` audience (redirect to `/settings/tenant` otherwise — posture = redirect away, never a 403 dead-end or a broken render); Stripe Payment Element; single card-saving button; processing/saving/success/error states; on success navigates to `/onboarding/organization`. No plan selector, no charge, no capture call, no card data ever rendered/read/sent elsewhere (Payment Element owns PAN boundary).
  - **Middleware** (`apps/admin/src/middleware.ts`): add `/tenant-onboard/payment` under the tenant-origin perimeter + the first_admin-only audience branch logic at the edge (redirect others to `/settings/tenant`).
  - **Journey navigation** — `/settings/tenant` remains outside this journey; the first_admin path chains: accept → payment → B1 wizard → settings/tenant → welcome → organization → team → billing → settings → complete. Every link tightens to prior ticket's sequence (additive, no pages rewritten).
  - **`getTenant` mask**: `payment_method_present` is the only projection; `payment_method_id` is never serialized anywhere — test asserts absence.
  - **Checklist derivation** — the welcome checklist carries a "Payment method added" row derived from `payment_method_present`, same derived-from-record rule as all other checklist items; no separate wizard store/endpoint powers it.
- Out of scope / non-goals:
  - Charging (no charge, no authorization, no capture — SetupIntent only); plan carrier changes (does not exist here — billing page carries plan); webhooks (Stripe webhook endpoints belong to the Stripe Webhooks slice); SaaS subscription signup (its own slice); updating the B1 wizard's organization step or any existing step beyond the redirect order; `/settings/tenant`.

## Implementation details

1. Route files to create:
   - `apps/admin/src/app/tenant-onboard/payment/page.tsx` — `'use client'`, first-admin audience only (non-`first_admin` audiences are redirected to `/settings/tenant` on mount); Stripe Payment Element area mounts `elements.create` target div `id="card-element"`; single `<form>` with `<button type="button" disabled>` Save card (mirror Integrations stripe page's disabled-stub posture).
   - `apps/admin/src/app/tenant-onboard/payment/store.ts` — instance-scoped store for the mask-only `payment_method_present` projection read from the admin API client (NOT from a next-route guess; the projection arrives through `tenantJourneyApi` — this slice ADDS it; see step 5 tuple below).
2. Ops anchor paths: `POST /v1/tenants/{slug}/payment/setup-intent`; `POST /v1/tenants/{slug}/payment/save-method`. Both token-authorized; mirror `/accept` posture with audience=first_admin and the same CSRF double-submit (`csprng.tenant.csrf`). Non-`first_admin` -> 403; unknown origin -> 401; the existing `/tenant-onboard/*` gate in `middleware.ts` covers routing already (no new middleware logic).
3. Core RPC additions (`proto/csprng/tenant/v1/tenant.proto`): additive `CreatePaymentSetupIntent` and `SavePaymentMethod` methods on `TenantJourneyService`; `GetTenantResponse.tenant.TenantDetail` gains additive `bool payment_method_present` field (new optional field id, e.g. `payment_method_present = 15`).
4. Bun model change (`apps/core/internal/models/public.go`): additive `PaymentMethodID *string bun:"payment_method_id,nullzero,type:text"`.
5. Admin client (`src/lib/tenant-journey/api.ts` + sibling module under `lib/payments/`): pure additions — `createSetupIntent(): Promise<SetupIntentSecret>` tokenized through the same `opsBase` seam, `getAdminInviteContext` parallels: no changes to `acceptAdminInvite` signatures.
6. Test-mode fixtures: ops emits a `setup_intent` response of shape `{ client_secret: "seti_test_..._secret_test" }` when `STRIPE_TEST_MODE=1` or when `OPENBAO_TRANSIT...` is set to `test`; admin spec must exercise both happy and declined-by-ops paths with stubs; zero live network on test.
7. Mask-only readout (the one place the pm id leaks is REGRESSION): `payment_method_present` surfaces ONLY as a boolean on `getTenant` output; `payment_method_id` must NEVER appear in any `getTenant` response body — assert explicitly on this in a new spec case (`api.spec.ts` round trip).
8. Save button: NOT disabled in the live build (unlike the other stubs) — this is the one page in the family with a true back-end mutation; failure is *invalid input* -> renders the generic art direction denial (same posture as accept); success -> navigates `/onboarding/organization`.
9. Suite target file list at `src/app/tenant-onboard/payment/page.spec.tsx`: audience non-first_admin -> renders redirect screen `testid="non-first-admin"`; first_admin -> renders the placeholder Stripe Payment Element `testid="payment-element"`; disabled submit on stub wire; save happy-path triggers fetch + `router.push('/onboarding/organization')`.
10. **Bundling rule:** this ticket pairs with TKT-316a impl (product pane pass-through) but owns its own test and page — DO NOT touch any `page.tsx` outside `payment/` and `accept/invite/page.tsx` (audience-first_admin leg only).

## Acceptance criteria (pins for implementers)

- [ ] AC1 — Migration + model + `TenantDetail::payment_method_present` all land in one commit; `.down.sql` rolls back cleanly on a scratch venue; `schema-erd.md` hunk ships in the same commit.
- [ ] AC2 — `go build ./cmd/core` exits 0; `go vet ./internal/...` exits 0; `buf generate` (or the repo's buf step) exits 0 with only the expected message-shape additions in the regenerated files.
- [ ] AC3 — Service unit suite green (`service_test.go` or sibling): first_admin audience can SetupIntent; non-first_admin audience → InvalidArgument on both RPCs; save overwrites cleanly; `payment_method_id` round-trips; mask-only projection (`payment_method_present`) toggles correctly; unknown-audience error collapses like plan errors.
- [ ] AC4 — Ops integration test (`dotnet test`): unauthenticated → 401; `b2.*` → 403; `first_admin` → 200 on setup-intent; save → 200 with ack; CSRF mismatch → 400; twice-mounted → idempotent ack.
- [ ] AC5 — Admin component test (jest): `first_admin` session renders the page and submits a fixture; non-first_admin session redirects to `/settings/tenant` without rendering (element).
- [ ] AC6 — Venue evidence filed on this ticket's `## Verification` (fresh `first_admin` probe invite via `cmd/admin b1 send-invite --audience first_admin` or the provisioner flag — verify the exact flag name at implementation; Playwright pass): accept → payment screen mounts → SetupIntent client_secret returned by ops → element mounts → save → redirect to `/onboarding/organization`; `payment_method_present == true` re-read via `/settings/tenant` checklist marker; network log + screenshot evidence filed.
- [ ] AC7 — Doc-integrity gate exits 0.

## Plan

1. Cut `draft`; pre-flight (security + backend-lead lanes; fix→ACCEPT; cap 10).
2. Schema + mock migration on a scratch venue; contract regen; service impl; tests; ops impl; admin page; gates; venue replay; QA review (backend-lead, A-floor); close; Index + parent map SHA rows in same pass.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | SetupIntent + Payment Element, no PAN server-side, first_admin-only audience, SetupIntent-only surface | Pin set: ADR-041 D9 :124/:147 — the payment step is credentialing, not billing; ADR-008 forbids PAN at this seam; the audience branch is already the accept-time audience; D9's step map governs the order accept → /tenant-onboard/payment → /onboarding/organization → … | Direct PAN form (rejected: ADR-008's PCI scope = never); all-audiences payment page (rejected: ADR pins first_admin-only; b2 may never charge cards); charged at SetupIntent time (rejected: no charge anywhere authority in this step); hosted Checkout page (rejected: user ruling :423 — hosted checkout rejected). |
| 2026-11-12 | `payment_method_id` on `public.tenants` as a reference, mask-only `payment_method_present` read on `getTenant` | Pin: ADR Deferred :332/:333 + `:83`/`:135` — the three pins must agree on ONE read face. A column on the tenant record satisfies all three without a new table; the pm never leaves the tenant's bank side; the mask collapses to a boolean. | Separate `tenants.payment` table (rejected: fragment adds join surface for a boolean read); pm in a vibe-field in a bag-of-strings (rejected: no query surface, no column discipline). |
| 2026-11-12 | `getOrCreateStripeCustomer(tenantId)` at the first-admin step | Pin :425 ruling (2026-11-11): a pm without an attached customer is unusable for future charges; per-tenant custody (each tenant its own Stripe customer; custody never spreads) | One platform-wide Stripe customer per tenant (rejected: ruling — customer graphs cannot merge across tenants). |
| 2026-11-12 | Audience guard at page edge AND at ops AND at core (three gates) | Audience branching rules are a cross-layer invariant; only one would be a single reversible place for an audience-authorization mistake | Audience check only at the UI (rejected: a crafted `b2.*` request would pass the edge). |
| 2026-11-12 | No webhook wiring in this ticket | Stripe Webhooks lane = its own slice (TKT-316i); one ticket per integration, the binding rule of the initial-5; SetupIntent succeeded webhook is not required to credential — save happens inline. | Webhook here (rejected: sequencing-by-speculation — the webhook slice is cut explicitly). |

## Files touched (plan)

`apps/core/internal/models/public.go` (Tenant), migration files under `apps/core/migrations/*.sql`, `docs/architecture/schema-erd.md`, `apps/core/internal/journey/service.go` (Validate; new RPCs), `apps/core/internal/journey/contracts_draft.go` + tests, `proto/csprng/tenant/v1/tenant.proto`, `apps/ops/TenantJourney/*.cs` (two new REST anchors + audience gate), `apps/admin/src/lib/tenant-journey/api.ts`, `apps/admin/src/lib/payments/` (or sibling), `apps/admin/src/app/tenant-onboard/payment/page.tsx` + spec, `apps/admin/src/middleware.ts` + spec, `docs/tickets/*`, `docs/sessions/2026-11-12.md`

## Verification

To be filled per AC6.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | Per ADR-041 Deferred row 332 — blocked open until pre-flight clears. |
