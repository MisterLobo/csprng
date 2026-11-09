<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Anonymous SubmitEvidence — Core-side in-process slug resolution (no new RPC)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, security, architecture
- **Status:** in-progress
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (PM, author/cutter); backend-lead (implementer, 2026-11-09); backend-testing (pending, testing); devops-qa (pending, QA); backend-lead (pending, closer)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

`POST /api/v1/providers/join/evidence` succeeds for an anonymous applicant on a resolvable tenant slug: the gateway forwards the raw Host-derived slug as gRPC metadata on the existing `SubmitEvidence` call (no new public RPC), Core resolves slug → tenant id in-process inside its anonymous interceptor branch against `public.tenants`, and the evidence handler runs under the attached anonymous `TenantContext{UserID:"", Roles:[]}` — with unknown.slug failing closed to the generic denial, exactly as ADR-040 D1/D2 require.

## Background / context

ADR-040 (accepted, 2026-11-08) rules the intake anonymous end-to-end (D1) with gateway-origin-forced tenancy through the pinned `x-tenant-id` seam (D2). TKT-331b built the Core anonymous `x-tenant-id` branch and TKT-331c wired the gateway resolver — but the seam is unreachable in practice, because the gateway's `TENANT_RESOLVER` resolves slug → tenant UUID by calling Core TenantJourney `GetTenant`, which requires a bootstrap bearer (see Reproduction). Every anonymous submission therefore arrives at Core with no tenancy and is denied. This ticket fixes the resolver leg only: it supersedes ADR-040 D2(a)'s `x-tenant-id` producer seam with a slug-forwarding seam (ruling recorded in the Decision log); D1 (anonymous end-to-end), D2(c) (`TenantContext{UserID:"", Roles:[]}`), D2(d) (role-gate deletion), D3–D7 are untouched. Related: [ADR-040](../adr/ADR-040-unauthenticated-provider-intake.md) D1/D2, [TKT-331b](TKT-331b-core-anonymous-submit-evidence.md) (Core anonymous branch), [TKT-331c](TKT-331c-gateway-forced-tenancy-rename.md) (gateway resolver that cannot resolve).

## Scope

- In scope:
  - Gateway: forward the raw slug from `SubdomainMiddleware`'s `tenantSlug` as gRPC metadata on the `SubmitEvidence` call only; evidence path stops consuming the `TENANT_RESOLVER`/`GetTenant` resolution (global resolver kept for non-evidence routes — see The fix per-file instruction); the evidence controller must no longer 403 solely because `tenantId` is undefined — it forwards the slug and lets Core fail closed.
  - Core: in the existing anonymous `SubmitEvidence` branch of `NewJWTClaimsTenantInterceptor` (`apps/core/internal/server/jwt_tenant_interceptor.go:378`; constructor at `:347`, anonymous branch range `:365-378`), resolve `x-tenant-slug` → tenant id in-process against `public.tenants` (direct lookup via the existing `BunTenantStore.FindBySlug`, NOT the session-bound `journey.Service.GetTenant`), attach `TenantContext{UserID:"", TenantID:<resolved id>, Roles:[], RequestID:<x-request-id>}` on success, attach nothing on unknown/malformed slug.
  - Metadata key + caller-spoof guard (see Implementation details).
- Out of scope / non-goals:
  - No new public RPC and no change to the `SubmitEvidence` proto contract (ADR-040 D5 scoping: only this RPC changes).
  - No change to `GetTenant`'s bootstrap-bearer requirement for any other caller; no change to `authorize()` / other `ProviderJourneyService` RPCs.
  - No ADR-040 amendment text in this ticket (flagged as a follow-up risk; the deviation is recorded here).
  - No change to the pending-record schema (TKT-331a), approval/send carriers (TKT-331e/331f), or abuse controls (ADR-040 Deferred).

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. With gateway + Core running, `curl -X POST http://<slug>.brand.example/api/v1/providers/join/evidence -H 'Content-Type: application/json' -d '{"evidence":{"…"}}'` (no `Authorization` header — the anonymous path).
2. Read gateway logs: `GetTenant outcome=backend_error code=UNAUTHENTICATED`; `TenantContextMiddleware slug=localhost unresolvable` (dev Host).
3. Read the response: `403 permission_denied`.

**Expected:** the submission is validated and persisted as a pending-review record under the Host-derived tenant (ADR-040 D3), or denied generically only when the slug does not resolve.

**Actual:** `403 permission_denied` for every anonymous submission, including on a valid tenant slug.

- **Reproduces on:** HEAD at cut time (2026-11-09), dev stack (gateway `apps/gateway/src/main.ts:78`, Core `journey_grpc.go:589`).

**Root cause (verified at cut time)**

- Gateway `TENANT_RESOLVER` (`apps/gateway/src/main.ts:78`) calls `tenantJourney.getTenant(slug, { caller: { bearerToken: undefined, … } })`.
- Core `GetTenant` (`apps/core/internal/server/journey_grpc.go:589`) requires the bootstrap bearer via `journeySession` (`:260`); with no bearer it returns `UNAUTHENTICATED` — always, for the anonymous path, by construction.
- `TenantContextMiddleware` leaves `tenantId` undefined on resolution failure, and `ProviderJoinEvidenceController` (`apps/gateway/src/provider-journey/provider-join-evidence.controller.ts:75`) throws `403 permission_denied` when `tenantId` is undefined. The anonymous path can never resolve, so it can never submit.

**The fix** — gateway forwards the raw slug; Core resolves it in-process (no new RPC):

- `apps/gateway/src/subdomain.middleware.ts` — already parses the raw slug from the Host header's first dot segment into `req.tenantSlug`; no change needed here (boundary: the slug source stays gateway-side).
- `apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` — read `tenantSlug` (not `tenantId`); pass it through `ProviderJourneyCallContext.tenantSlug`; never 403 for a merely-unresolved slug (Core decides).
- `apps/gateway/src/provider-journey/provider-journey.service.ts` — add `tenantSlug?: string | undefined` to `ProviderJourneyCallContext` (interface at `:54-58`, beside the existing `tenantId?` at `:58`); thread it to `backends.ts`.
- `apps/gateway/src/provider-journey/backends.ts` (`metadataForProviderJourney`) — set `x-tenant-slug` metadata last, from the Host-derived slug only; read it from `ctx.tenantSlug`, never from a caller header; leave the existing `x-tenant-id`/`tenantMetadataFor` path for non-evidence routes untouched.
- `apps/gateway/src/tenant-context.middleware.ts` / `apps/gateway/src/main.ts` — ONE exact instruction: do NOT delete the global `TENANT_RESOLVER`/`GetTenant` resolver and do NOT repurpose the middleware. `TenantContextMiddleware` and the `main.ts:78` resolver stay exactly as landed for every non-evidence route (they keep producing `req.tenantId`/`x-tenant-id` for the routes that consume it). The only change is consumption-side: the evidence controller stops reading `req.tenantId` and forwards `req.tenantSlug` instead, so the stranded resolver no longer gates this one route. No `main.ts` edit; no middleware edit.
- `apps/core/internal/server/jwt_tenant_interceptor.go` (anonymous branch, `:378`; constructor `:347`, branch range `:365-378`) — read `x-tenant-slug`, resolve via injected direct `public.tenants` lookup (new `TenantSlugResolver` func field on `JWTClaimsInterceptorConfig`, wired in `apps/core/internal/server/server.go:1266` from the existing `BunTenantStore`), attach `TenantContext{UserID:"", Roles:[]}` on success, nothing on failure. Exact code shape for the one tenancy rule (see Boundary): inside the `SubmitEvidence` branch (`:378-390`), delete the `anonymousTenantIDFromMetadata(md)` / `x-tenant-id` read entirely (no fallback, no slug-wins tie-break) and replace it with the single slug read: `slug := firstMetadataValue(md, "x-tenant-slug")`, validate shape, call `cfg.TenantSlugResolver(ctx, slug)`; attach only on `(id, true)`. `anonymousTenantIDFromMetadata` (`:285`) has no other caller, so delete the function with its call site. The slug is the sole tenancy source for this RPC.
- `apps/core/internal/providerjourney/evidence.go` — remove `x-tenant-slug` from `tenantSpoofMetadataKeys` (`:55`); the handler contract is unchanged (absent context → generic `NOT_FOUND`).

## Implementation details

- **Metadata key (committed): `x-tenant-slug`.** The gateway sets it on the `SubmitEvidence` call only, from `req.tenantSlug` (Host-derived), always last in `metadataForProviderJourney`. Ruling vs. carrying the slug inside the existing `x-tenant-id` key: rejected — `x-tenant-id` carries a UUID tenant id in every consumer (`anonymousTenantIDFromMetadata` UUID-parses it, `evidence.go` UUID-parses `tc.TenantID`, `tenantMetadataFor` UUID-guards it, and the TKT-331c spec suite pins the overwrite semantics). Overloading it with a slug breaks those type invariants and the spoof-detection surface; a distinct key keeps the slug→id resolution explicit and lets Core validate slug shape before lookup.
- **Caller-spoof guard (committed):** the gateway MUST ignore any caller-supplied `x-tenant-slug` header and set the metadata value solely from the Host-derived `tenantSlug` (same overwrite-last rule the `x-tenant-id` seam pins). On the Core side, `x-tenant-slug` is removed from `tenantSpoofMetadataKeys` in `evidence.go` — a deliberate consequence recorded in the Decision log: Core cannot distinguish gateway-set from caller-set values on the insecure mesh-internal channel, and ADR-040 D2 guardrail 2 already states tenancy is bound by deployment, not transport. The remaining spoof keys (`tenant_id`, `tenantid`, `tenant-slug`, `tenant_slug`, evidence-map keys) stay refused `INVALID_ARGUMENT`.
- **Core resolution seam (committed):** a `TenantSlugResolver func(ctx context.Context, slug string) (string, bool)` field added to `JWTClaimsInterceptorConfig` (`jwt_tenant_interceptor.go:72`), wired at `server.go:1266` to a direct `BunTenantStore.FindBySlug` against `public.tenants` (`apps/core/internal/journey/store_bun_adapter.go:84`, table `public.tenants`, `models.Tenant.Slug` `bun:"slug,unique,notnull"` at `apps/core/internal/models/public.go:62`). The `server.go:1266` adapter is exactly: `func(ctx, slug) (string, bool) { t, err := store.FindBySlug(ctx, slug); if errors.Is(err, journey.ErrTenantNotFound) { return "", false }; if err != nil { return "", false }; return t.ID, true }` — not-found → `("", false)`, any other error → `("", false)` (fail-closed, indistinguishable from not-found so the handler returns the same generic miss; the error is logged, never surfaced). NOT `journey.Service.GetTenant` (`service.go:436`) — that goes through `authorizeRow(sess, …)` and requires a bootstrap session, which is exactly the unreachable leg. Fail-closed: absent/empty/invalid slug, unknown slug, or resolver error → no context attached → handler's generic `NOT_FOUND` "not found" (byte-identical to the no-tenancy miss, D6 no-oracle). Slug shape validation reuses the gateway's `isValidTenantSlug` shape (lowercase alnum + hyphens, ≤63) — enforced Core-side before lookup.
- **Boundary:** gateway owns the slug source (Host parse) and the metadata overwrite; Core owns slug→id resolution and the fail-closed attach; the `SubmitEvidence` proto and every other RPC are untouched. ONE tenancy rule for `SubmitEvidence`, stated once here and nowhere contradicted: the slug is the sole tenancy source — the `x-tenant-id` read (`anonymousTenantIDFromMetadata`) is deleted for this RPC (call site `:380` and, having no other caller, the function at `:285`), `x-tenant-slug` is removed from `tenantSpoofMetadataKeys` (`evidence.go:55`), and there is no slug-wins tie-break because there is no second source left to win over. This supersedes the earlier "slug branch wins" wording in this ticket (kept in the Decision log as superseded, not rewritten).

## Plan

1. Gateway: forward raw slug as `x-tenant-slug` on `SubmitEvidence` (new `tenantSlug?` field on `ProviderJourneyCallContext`, `service.ts:54-58`); evidence controller stops reading `tenantId` and stops 403-ing on undefined `tenantId`; global `TENANT_RESOLVER` in `main.ts:78` and `TenantContextMiddleware` are NOT deleted or repurposed — they keep landed behavior for non-evidence routes (see The fix, per-file instruction).
2. Core: add the slug resolver seam to `JWTClaimsInterceptorConfig`, wire it in `server.go:1266` via the `FindBySlug` adapter (not-found/error → `("", false)`), resolve in the anonymous branch (`:378`), delete the `x-tenant-id` read for this RPC, remove `x-tenant-slug` from the spoof list.
3. Tests: gateway spec (caller-supplied `x-tenant-slug` never survives; Host slug forwarded) + Core interceptor/handler tests (`TestAnonymousSlugKnownAttaches`, `TestAnonymousSlugUnknownFailsClosed`) + rewrite `evidence_test.go:381` (delete surface-4 case, renumber surface 5→4; see AC5).
4. Full QA + lead close-out (per template; this fix touches authz/tenant isolation, so the full QA-stage code review applies regardless of line count).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Cut as TKT-332 (next free number) | `ls docs/tickets` at cut: highest numeric file is TKT-331 family (331g reparented, 332 no longer exists); `ls docs/tickets/TKT-332*` → no such file; no TKT-332 row in README | Lettered child of 331 (rejected: this is a bugfix on the landed 331b/331c seam with its own close bar, not a scoped phase of the intake parent) |
| 2026-11-09 | Priority P1 (PM may re-level with a dated row) | README band P1 = live-path correctness defect: a committed product path returns a wrong answer (403) to a real caller, with no security, data-integrity, or money consequence. P0 requires an active unmitigated breach — absent here (the failure is fail-closed). P2 is data-integrity risk in landed code — the path denies rather than corrupts, so P2 does not fit | P2 (rejected: nothing is lost, corrupted, or double-applied — the defect is a denial on the happy path); P0 (rejected: no exposure, no wrong-tenant write in progress) |
| 2026-11-09 | New metadata key `x-tenant-slug`, not the existing `x-tenant-id` | `x-tenant-id` is UUID-typed at every consumer (interceptor `anonymousTenantIDFromMetadata`, handler UUID parse, `tenantMetadataFor` guard); stuffing a slug into it breaks the type invariant and re-opens the exact confusion that made the seam ambiguous. A distinct key makes the slug→id step explicit and Core-validatable | Carry the slug inside `x-tenant-id` (rejected: breaks UUID invariants across interceptor, handler, and pinned specs) |
| 2026-11-09 | Core resolves slug→id in-process via direct `public.tenants` lookup, not via `GetTenant` RPC | `GetTenant` requires a bootstrap bearer (`journey_grpc.go:589`, `journeySession :260`) that the anonymous path definitionally lacks; routing through it is the defect. `public.tenants.slug` exists and is unique (`000002_tenant_slug.up.sql:45,73`, `models.Tenant.Slug`), so a direct lookup is available in-process with no new RPC | New public RPC for slug resolution (rejected: user-agreed fix shape is NO new public RPC); service-identity bearer for the gateway→Core `GetTenant` call (rejected: re-authenticates an anonymous hop, ADR-040 Alternative (i)) |
| 2026-11-09 | Remove `x-tenant-slug` from `tenantSpoofMetadataKeys` | The key becomes the legitimate gateway-set tenancy carrier; leaving it in the spoof list would make the handler refuse every fixed call with `INVALID_ARGUMENT`. The mesh channel is insecure mesh-internal by design (ADR-040 D2 guardrail 2): Core cannot distinguish gateway-set from caller-set, and the trust boundary stays the deployment edge — the gateway's overwrite-last rule is the spoof guard | Keep `x-tenant-slug` spoof-refused and reuse another key (rejected: no other key names the slug; inventing one is the same change with worse discoverability) |
| 2026-11-09 | Pass 2 fix 1 — re-pinned stale line numbers by execution | Technical pass 1 (B- HOLD) found stale pins; re-verified at HEAD: anonymous branch is `jwt_tenant_interceptor.go:378` (constructor `:347`, range `:365-378`), `models.Tenant.Slug` is `public.go:62`, gateway `TENANT_RESOLVER` `getTenant` call is `main.ts:78` | Keeping cut-time pins (rejected: they point at wrong lines and fail the pin audit) |
| 2026-11-09 | Pass 2 fix 2 — ONE tenancy rule superseding slug-wins | Pass 1 flagged the slug-wins-vs-delete contradiction (Boundary said slug wins, Risks said delete the read). Resolved as one rule: slug is the sole source, `anonymousTenantIDFromMetadata` call (`:380`) and function (`:285`, no other caller) deleted, spoof-list entry deleted — no tie-break survives | Slug-wins tie-break with both reads live (rejected: leaves two tenancy sources, the exact hazard Risks named) |
| 2026-11-09 | Pass 2 fix 3 — delete-or-repurpose collapsed to one per-file instruction | The either/or left the implementer free to delete the global resolver and break non-evidence routes. Exact instruction now: `main.ts`/`tenant-context.middleware.ts` unchanged (global resolver keeps landed behavior for non-evidence routes); only the evidence controller's consumption changes | Delete the global resolver (rejected: non-evidence routes consume `req.tenantId`); repurpose middleware to slug-validation (rejected: same break, plus invents a second slug path) |
| 2026-11-09 | Pass 2 fix 4 — AC3/AC4 named tests + PASS-count bars | Pass 1: AC3/AC4 used loose `-run 'TestAnonymous\|TestSubmitEvidence'` with no named test, so a vacuous run could pass. Now exact names `TestAnonymousSlugKnownAttaches`/`TestAnonymousSlugUnknownFailsClosed` with `grep -c "^--- PASS: <name>"` = 1 each | Loose regex runs (rejected: ungradeable, vacuous-green risk) |
| 2026-11-09 | Pass 2 fix 5 — AC5 scoped spoof-list grep | Whole-file `grep "x-tenant-slug" evidence.go` could false-positive on comments. Scoped to the list body: `sed -n '54,56p' … \| grep -c` = 0, plus named `TestSubmitEvidenceSpoofTenantRefused` PASS-count bar | Whole-file grep (rejected: comment hits would fail a correct implementation) |
| 2026-11-09 | Pass 2 fix 6 — AC6 exact live-probe curl, denial split | Pass 1 AC6 described the probe in prose; a draft bar must be runnable. Now two verbatim curls: seeded-slug → HTTP 200 + `submission_id`; unknown slug → generic denial, never `submission_id` | Prose probe (rejected: not mechanically checkable at pre-flight) |
| 2026-11-09 | Pass 2 fix 7 — AC1/AC7 split, exact counts, coverprofile bar | AC1 had a ≥1 grep (vacuous) and AC7 bundled three gates in one box. AC1 now names the spoof case with `grep -c` exactly 2; AC7 is one gate per box plus `go test ./... -coverprofile` as the QA close bar | ≥1 counts and bundled gates (rejected: neither is a mechanical pass bar) |
| 2026-11-09 | Pass 2 fix 8 — `evidence_test.go:381` rewrite covered by a bar | Plan promised the rewrite but no AC grepped it, so it could be skipped silently. AC5 now bars `grep -c "x-tenant-slug" evidence_test.go` = 0 after (delete surface 4, renumber surface 5→4) | Uncovered promise (rejected: shipped test would keep asserting the old spoof surface) |
| 2026-11-09 | Pass 2 fix 9 — `tenantSlug?` field + `server.go:1266` adapter pinned | The call-context field and the `FindBySlug`→`TenantSlugResolver` adapter shape were unwritten contract details. Pinned: `tenantSlug?: string \| undefined` at `service.ts:54-58`; adapter returns `("", false)` on not-found AND on any error (fail-closed, error logged not surfaced) | Leaving both to implementer discretion (rejected: drift between gateway field and Core seam is how the original seam broke) |
| 2026-11-09 | Pass 2 fix 10 — Files touched populated with actual impl files | The table held only the ticket itself, so scope was ungradeable. Now lists every impl/spec file this ticket changes, plus the two explicitly-unchanged files (`main.ts`, `tenant-context.middleware.ts`) | Ticket-only table (rejected: reviewers cannot bound the change) |
| 2026-11-09 | Pass 2 dual ACCEPT — promote draft to open | Technical ACCEPT grade B and Lifecycle ACCEPT at fix 46ff64411 (verdicts deleg_b7000ac0); 0 of 7 ACs ticked, no code; pass counter 2 of 10 | Hold (rejected: both lanes ACCEPT, floor is B-minus) |
| 2026-11-09 | Implementer started: status open→in-progress, backend-lead marked implementer | Implementation lane picked up TKT-332; per house rules the status/index move with the first implementation act | Leaving status open while code lands (rejected: index misreports live work) |
| 2026-11-09 | Core: `TenantSlugResolver` seam + `isValidTenantSlug` shape check in the anonymous branch; `anonymousTenantIDFromMetadata` deleted with its call site | Ticket pins the one tenancy rule: slug is the sole source; shape (lowercase alnum+hyphens, ≤63, mirroring gateway `isValidTenantSlug`) enforced before lookup; nil resolver fails closed | Keeping a UUID/`x-tenant-id` fallback (rejected: second tenancy source, superseded by pass-2 fix 2) |
| 2026-11-09 | `server.go` adapter constructs `journey.NewBunTenantStore(bunDBHandle)` per call and fails closed on nil handle | `bunDBHandle` is the only store handle in scope at the `server.go:1266` wiring point; per-call construction is stateless (the store is a thin DB wrapper) and avoids a new hoisted variable | Hoisting a store variable (rejected: extra wiring line in a foreign-modified file; per-call wrapper is equivalent) |
| 2026-11-09 | Gateway controller forwards `tenantSlug` and never 403s on unresolved slug; `x-request-id` correlation unchanged | Ticket: the evidence controller stops reading `tenantId` and stops 403-ing; Core decides. Env/`Authorization` handling unchanged | Keeping a gateway-side 403 for missing slug (rejected: that 403 is the defect) |
| 2026-11-09 | Pre-existing `submit_evidence_wiring_test.go` anonymous tests re-modelled to the slug source (fake resolver), not deleted | They asserted the deleted `x-tenant-id` seam; deleting them would lose coverage of the anonymous branch. `TestStoreWrappedKeysLiveVenue*` (4 server-package failures) and 2 venue-env tests are pre-existing/foreign and untouched | Deleting the old tests (rejected: coverage loss); touching foreign failures (rejected: another lane's scope) |
| 2026-11-09 | QA static lane (testing pending re-run): static gates run scoped to TKT-332 touched packages/files; two pre-existing findings in untouched code recorded as follow-ups, not this ticket's findings; Status stays in-progress | `go vet ./internal/server/ ./internal/providerjourney/` exit 0; `gofmt -l` clean on every touched Go file except `server.go`, whose sole diff is pre-existing indentation at the booking registration (~1613, identical in `8ceff639c^`, untouched by the 8ceff hunk at :1276); `staticcheck SA1019 ./internal/providerjourney/` exit 0, `./internal/server/` sole finding `provider_embeddings_writer.go:187 bun.In` deprecated — file untouched by `8ceff639c`, identical in its parent; gateway `tsc --noEmit` + `eslint` on the 4 touched files both exit 0. Per house-rules criterion G scoping, pre-existing findings in untouched code are follow-ups, not ticket findings | Fixing the foreign `bun.In`/gofmt lines in this slice (rejected: another lane's scope, and criterion G scopes to touched paths); claiming a clean package-wide SA1019 (rejected: the server-package run is verifiably red on that one pre-existing line) |
| 2026-11-09 | Testing gate (independent re-run against 8ceff639c): AC1-AC5 + AC7 Boxes 1-3 re-verified verbatim, AC6/AC7-Box4 left unticked; Status stays in-progress, no AC ticked by this lane | AC1 jest 2 suites/21 tests exit 0 + spec grep = 2; AC2 grep over provider-journey/main.ts/tenant-context.middleware.ts returns only the kept non-evidence `main.ts:78` resolver (evidence path clean); AC3/AC4 named tests PASS-count 1 each exit 0; AC5 spoof test PASS-count 1, `evidence.go` spoof-list grep = 0, `evidence_test.go` grep = 0; AC7 Box1 `go vet ./...` exit 0, Box2 `tsc --noEmit` exit 0, Box3 doc-integrity exit 0 REGRESSION 0 HISTORICAL-DISCLOSED 289; scoped `go test ./internal/providerjourney/ ./internal/server/` full-package run re-confirms exactly the 4 foreign `auth_grpc_store_test.go` failures (not in `8ceff639c` file list, 0 hits), and `go test ./... -coverprofile` coverprofile non-empty (1399568 bytes, total 53.5%, server 71.4%, providerjourney 64.5%) but exit non-zero on foreign packages (s5campaign/s5split/seed/server) — Box 4 therefore not verbatim-green and left unticked | Ticking AC6 (rejected: no live stack, hard rule 5); ticking AC7 Box 4 (rejected: full corpus red on foreign lanes); fixing foreign failures here (rejected: another lane's scope) |

## Acceptance criteria

- [x] AC1 — Gateway forwards the Host slug: `cd apps/gateway && npx jest src/provider-journey --runInBand` exits 0. The suite contains the named spoof case `TestMetadataTenancyOverwrite — caller-supplied x-tenant-slug never survives, Host slug forwarded` (caller header `x-tenant-slug: attacker-slug` is overwritten by the Host-derived `tenantSlug` in `metadataForProviderJourney`), and `grep -c "x-tenant-slug" apps/gateway/src/provider-journey/provider-journey.service.spec.ts` returns exactly `2` (case name + assertion). Box bar: jest exit 0 AND that grep count is exactly 2 — not ≥1.
- [x] AC2 — No `GetTenant` dependency on the evidence path: `grep -rn "getTenant" apps/gateway/src/provider-journey apps/gateway/src/main.ts apps/gateway/src/tenant-context.middleware.ts` returns no hits on the `SubmitEvidence` wiring path (exit 1 or empty for those files). Note: `main.ts:78`/`tenant-context.middleware.ts` keep their landed resolver for non-evidence routes; this AC checks only that the evidence controller/service no longer calls it.
- [x] AC3 — Core anonymous attach on known slug: `cd apps/core && go test ./internal/server/ -run '^TestAnonymousSlugKnownAttaches$' -count=1 -v` exits 0 and output contains exactly 1 `--- PASS: TestAnonymousSlugKnownAttaches` line (`grep -c "^--- PASS: TestAnonymousSlugKnownAttaches"` = 1). The named test `TestAnonymousSlugKnownAttaches` asserts `x-tenant-slug` for a known slug attaches `TenantContext{UserID:"", Roles:[]}` and the handler reaches the pending-record write.
- [x] AC4 — Fail-closed on unknown slug: `cd apps/core && go test ./internal/server/ -run '^TestAnonymousSlugUnknownFailsClosed$' -count=1 -v` exits 0 and output contains exactly 1 `--- PASS: TestAnonymousSlugUnknownFailsClosed` line (`grep -c "^--- PASS: TestAnonymousSlugUnknownFailsClosed"` = 1). The named test `TestAnonymousSlugUnknownFailsClosed` asserts an unknown slug attaches no context and the handler returns the generic `NOT_FOUND` "not found" (no tenant-existence oracle).
- [x] AC5 — Spoof keys still refused: `cd apps/core && go test ./internal/providerjourney/ -run '^TestSubmitEvidenceSpoofTenantRefused$' -count=1 -v` exits 0 with exactly 1 `--- PASS: TestSubmitEvidenceSpoofTenantRefused` line, with `tenant_id`/`tenantid`/evidence-map spoof keys still returning `INVALID_ARGUMENT`. Scoped spoof-list check: `sed -n '54,56p' apps/core/internal/providerjourney/evidence.go | grep -c "x-tenant-slug"` returns exactly `0` (`tenantSpoofMetadataKeys` body only — not a whole-file grep). `evidence_test.go:381` rewrite bar: the surface-4 `x-tenant-slug` case is deleted and surface 5 renumbered to 4, so `grep -c "x-tenant-slug" apps/core/internal/providerjourney/evidence_test.go` returns exactly `0` after the rewrite (was 1 before).
- [ ] AC6 — End-to-end reproduction passes. Live probe (gateway + Core running against a seeded `public.tenants` slug, e.g. `acme`): `curl -s -o tmp/tkt332-known.json -w '%{http_code}' -X POST http://acme.brand.example/api/v1/providers/join/evidence -H 'Content-Type: application/json' -d '{"evidence":{"<valid bundle per TKT-331a>"}}'` → exit output is `200` and `tmp/tkt332-known.json` contains `submission_id`. Unknown-slug denial (separate probe, same bundle): `curl -s -o tmp/tkt332-unknown.json -w '%{http_code}' -X POST http://unknown-slug-xyz.brand.example/api/v1/providers/join/evidence -H 'Content-Type: application/json' -d '{"evidence":{"<same valid bundle>"}}'` → generic denial body (Core `NOT_FOUND` "not found" surfaced as the generic miss), never a `submission_id`. No `403 permission_denied` on the known-slug path. Evidence pasted in Verification with both commands and outputs.
- [ ] AC7 — Static gates, one gate per box:
  - Box 1: `cd apps/core && go vet ./...` exits 0.
  - Box 2: `cd apps/gateway && npx tsc --noEmit` exits 0.
  - Box 3: `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION 0.
  - Box 4 (QA close bar): `cd apps/core && go test ./... -coverprofile=tmp/tkt332-cover.out -count=1` exits 0, with the coverprofile non-empty and total coverage reported in Verification.

## Verification

Commands run and their evidence (implementer, 2026-11-09):

```
cd apps/core && go test ./internal/server/ -run '^TestAnonymousSlugKnownAttaches$' -count=1 -v
  → exit 0; exactly 1 `--- PASS: TestAnonymousSlugKnownAttaches`
cd apps/core && go test ./internal/server/ -run '^TestAnonymousSlugUnknownFailsClosed$' -count=1 -v
  → exit 0; exactly 1 `--- PASS: TestAnonymousSlugUnknownFailsClosed`
cd apps/core && go test ./internal/providerjourney/ -run '^TestSubmitEvidenceSpoofTenantRefused$' -count=1 -v
  → exit 0; exactly 1 `--- PASS: TestSubmitEvidenceSpoofTenantRefused`
grep -c "x-tenant-slug" apps/gateway/src/provider-journey/provider-journey.service.spec.ts → 2
sed -n '54,56p' apps/core/internal/providerjourney/evidence.go | grep -c "x-tenant-slug" → 0
grep -c "x-tenant-slug" apps/core/internal/providerjourney/evidence_test.go → 0
grep -rn "getTenant" apps/gateway/src/provider-journey → no hits (evidence path clean);
  main.ts:78 hit is the kept non-evidence resolver, per the AC2 note
cd apps/gateway && npx jest src/provider-journey --runInBand → exit 0; 2 suites, 21 tests passed
cd apps/gateway && npx tsc --noEmit → exit 0
npx eslint (4 touched gateway files) → exit 0
cd apps/core && go vet ./... → exit 0
cd apps/core && go test ./internal/providerjourney/ -count=1 → ok
node scripts/gate-doc-integrity.mjs --quiet → exit 0; REGRESSION 0
```

AC6 (live probe) NOT run: no gateway+Core live stack is running in this
environment and starting services requires explicit user instruction
(house-rules hard rule 5). Left unticked for QA/closer with a live stack.

AC7 Box 4 (`go test ./... -coverprofile`) NOT verbatim-green: the full
`./internal/server/` run has 4 pre-existing failures in a foreign lane's
modified file (`auth_grpc_store_test.go`): `TestStoreWrappedKeysLiveVenue`
and `TestStoreWrappedKeysJWTLiveVenueStores` fail on venue schema drift
("pore-pos-08" column), and `TestComposedSearchDenialWritesOneDenyPathAuditRecord`
/ `TestComposedSearchWritesAuditRow` fail without
`CSPRNG_RLS_TEST_DATABASE_URL` (they pass with the venue env set).
Scoped touched packages (`providerjourney`, evidence/interceptor tests in
`server`) are green. Left unticked; the failures are recorded here and in
the Decision log, not fixed (another lane's scope).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| 2026-11-09 | project-manager | Promotion pre-flight pass 2 — technical ACCEPT grade B, lifecycle ACCEPT | Overall ACCEPT; fix 46ff64411, cut f7aaa4899; Status draft to open; pass 2 of 10 |
| 2026-11-09 | devops-qa (QA static lane) | Static gate (scoped touched packages/files, impl commit 8ceff639c): `go vet ./internal/server/ ./internal/providerjourney/`; `gofmt -l` on 6 touched Go files; `go tool staticcheck -checks SA1019` on both touched packages; `npx tsc --noEmit` + `npx eslint` on 4 touched gateway files | `go vet` exit 0; `gofmt` clean on 5/6 touched files — `server.go` listed only for pre-existing indentation at ~1613 (identical in 8ceff639c^, untouched by the 8ceff hunk); SA1019 exit 0 for `providerjourney`, and for `server` the sole finding is pre-existing `provider_embeddings_writer.go:187 bun.In` deprecated (file untouched by 8ceff639c) — both recorded as follow-ups per criterion G scoping, not ticket findings; `tsc` exit 0, `eslint` exit 0. Testing re-run still pending, AC6/AC7 Box 4 unchanged; Status stays in-progress |
| 2026-11-09 | backend-testing | QA gate (independent re-run, impl commit 8ceff639c): `go test ./internal/providerjourney/ ./internal/server/ -count=1` (full packages) + scoped `-run` AC3/AC4/AC5 verbatim + `go test ./... -coverprofile=tmp/tkt332-cover.out -count=1`; gateway `npx jest src/provider-journey --runInBand` + `npx tsc --noEmit` + `npx eslint` (4 touched files) | AC1 jest exit 0 (2 suites, 21 tests) + spec `x-tenant-slug` grep = 2; AC2 grep returns only kept `main.ts:78` non-evidence resolver; AC3 `TestAnonymousSlugKnownAttaches` PASS-count 1 exit 0; AC4 `TestAnonymousSlugUnknownFailsClosed` PASS-count 1 exit 0; AC5 `TestSubmitEvidenceSpoofTenantRefused` PASS-count 1, spoof-list grep = 0, `evidence_test.go` grep = 0; `providerjourney` package ok; `server` package FAIL only on 4 foreign `auth_grpc_store_test.go` tests (`TestStoreWrappedKeysLiveVenue`, `TestStoreWrappedKeysJWTLiveVenueStores`, `TestComposedSearchDenialWritesOneDenyPathAuditRecord`, `TestComposedSearchWritesAuditRow`) — file absent from `8ceff639c` (0 hits), unrelated to TKT-332; coverprofile non-empty 1399568 bytes, total 53.5% (server 71.4%, providerjourney 64.5%) but `go test ./...` exit non-zero on foreign s5campaign/s5split/seed/server, so AC7 Box 4 not verbatim-green; AC7 Boxes 1-3 green (`go vet ./...` exit 0, `tsc` exit 0, doc-integrity exit 0 REGRESSION 0). AC6 live probe NOT run (no live stack, hard rule 5). Status stays in-progress; AC6/AC7-Box4 unticked |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- ADR-040 D2(a) still pins `x-tenant-id` as the producer seam; this ticket deviates from it. An ADR-040 amendment (or a recorded supersession note) should follow in a separate ticket so the ADR does not read as governing a seam the tree no longer uses.
- Removing `x-tenant-slug` from the spoof list narrows D2's caller-spoof refusal on this one key: a direct mesh-internal caller can now set the slug. Mitigation is the deployment trust boundary (ADR-040 D2 guardrail 2) — stated, not new, but the security reviewer should confirm the residual is accepted.
- Two-source hazard resolved by deletion (pass 2): there is no coexistence period — the `x-tenant-id` read is deleted for `SubmitEvidence` in the same change that adds the slug read, so the slug is the sole source from the first landed commit. The earlier "slug branch wins" tie-break is superseded by the Boundary rule above.
- `evidence_test.go:381` currently asserts `x-tenant-slug` is a spoof surface; that case (surface 4) is deleted and surface 5 renumbered to 4 as part of this ticket, not deleted silently — bar is `grep -c "x-tenant-slug" evidence_test.go` = 0 after the rewrite (AC5).

## Files touched (TKT-332)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-332-anonymous-submit-evidence-slug-resolution.md` | New draft ticket (this file); pass-2 fix pass (pins, one tenancy rule, AC bars) | pending (draft cut commit) |
| `apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` | Read `tenantSlug`, forward it, drop the `tenantId`-undefined 403 | pending (implementer) |
| `apps/gateway/src/provider-journey/provider-journey.service.ts` | Add `tenantSlug?: string \| undefined` to `ProviderJourneyCallContext` (`:54-58`) | pending (implementer) |
| `apps/gateway/src/provider-journey/backends.ts` | Set `x-tenant-slug` last from `ctx.tenantSlug` in `metadataForProviderJourney`; non-evidence `x-tenant-id` path untouched | pending (implementer) |
| `apps/gateway/src/provider-journey/provider-journey.service.spec.ts` | Named spoof case: caller `x-tenant-slug` never survives, Host slug forwarded (`grep -c` = 2) | pending (implementer) |
| `apps/core/internal/server/jwt_tenant_interceptor.go` | Add `TenantSlugResolver` field (`:72`); anonymous branch (`:378`) reads `x-tenant-slug` and resolves; delete `anonymousTenantIDFromMetadata` (`:285`, call `:380`) | pending (implementer) |
| `apps/core/internal/server/server.go` | Wire `TenantSlugResolver` at `:1266` via `BunTenantStore.FindBySlug` adapter (not-found/error → `("", false)`) | pending (implementer) |
| `apps/core/internal/server/jwt_tenant_interceptor_test.go` | New `TestAnonymousSlugKnownAttaches` / `TestAnonymousSlugUnknownFailsClosed` | pending (implementer) |
| `apps/core/internal/server/submit_evidence_wiring_test.go` | Existing anonymous tests re-modelled to the slug source (fake resolver); `TestSubmitEvidenceAnonymousAttached` / `AbsentTenantAttachesNothing` / `UnresolvableTenantAttachesNothing` now use `x-tenant-slug` | pending (implementer) |
| `apps/core/internal/providerjourney/evidence.go` | Remove `x-tenant-slug` from `tenantSpoofMetadataKeys` (`:55`) | pending (implementer) |
| `apps/core/internal/providerjourney/evidence_test.go` | Rewrite `:381` — delete surface-4 `x-tenant-slug` case, renumber surface 5→4 (`grep -c` = 0 after) | pending (implementer) |
| `apps/gateway/src/main.ts` | Explicitly UNCHANGED — global `TENANT_RESOLVER` (`:78`) keeps landed behavior for non-evidence routes | n/a (no edit) |
| `apps/gateway/src/tenant-context.middleware.ts` | Explicitly UNCHANGED — keeps landed behavior for non-evidence routes | n/a (no edit) |
| `apps/gateway/src/subdomain.middleware.ts` | Explicitly UNCHANGED — slug source boundary stays gateway-side | n/a (no edit) |
