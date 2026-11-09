<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Anonymous SubmitEvidence — Core-side in-process slug resolution (no new RPC)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** backend, security, architecture
- **Status:** draft
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (PM, author/cutter); backend-lead (pending, implementer); backend-testing (pending, testing); devops-qa (pending, QA); backend-lead (pending, closer)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

`POST /api/v1/providers/join/evidence` succeeds for an anonymous applicant on a resolvable tenant slug: the gateway forwards the raw Host-derived slug as gRPC metadata on the existing `SubmitEvidence` call (no new public RPC), Core resolves slug → tenant id in-process inside its anonymous interceptor branch against `public.tenants`, and the evidence handler runs under the attached anonymous `TenantContext{UserID:"", Roles:[]}` — with unknown.slug failing closed to the generic denial, exactly as ADR-040 D1/D2 require.

## Background / context

ADR-040 (accepted, 2026-11-08) rules the intake anonymous end-to-end (D1) with gateway-origin-forced tenancy through the pinned `x-tenant-id` seam (D2). TKT-331b built the Core anonymous `x-tenant-id` branch and TKT-331c wired the gateway resolver — but the seam is unreachable in practice, because the gateway's `TENANT_RESOLVER` resolves slug → tenant UUID by calling Core TenantJourney `GetTenant`, which requires a bootstrap bearer (see Reproduction). Every anonymous submission therefore arrives at Core with no tenancy and is denied. This ticket fixes the resolver leg only: it supersedes ADR-040 D2(a)'s `x-tenant-id` producer seam with a slug-forwarding seam (ruling recorded in the Decision log); D1 (anonymous end-to-end), D2(c) (`TenantContext{UserID:"", Roles:[]}`), D2(d) (role-gate deletion), D3–D7 are untouched. Related: [ADR-040](../adr/ADR-040-unauthenticated-provider-intake.md) D1/D2, [TKT-331b](TKT-331b-core-anonymous-submit-evidence.md) (Core anonymous branch), [TKT-331c](TKT-331c-gateway-forced-tenancy-rename.md) (gateway resolver that cannot resolve).

## Scope

- In scope:
  - Gateway: forward the raw slug from `SubdomainMiddleware`'s `tenantSlug` as gRPC metadata on the `SubmitEvidence` call only; delete or repurpose the `TENANT_RESOLVER`/`GetTenant` resolution for this path; the evidence controller must no longer 403 solely because `tenantId` is undefined — it forwards the slug and lets Core fail closed.
  - Core: in the existing anonymous `SubmitEvidence` branch of `NewJWTClaimsTenantInterceptor` (`apps/core/internal/server/jwt_tenant_interceptor.go:271`), resolve `x-tenant-slug` → tenant id in-process against `public.tenants` (direct lookup via the existing `BunTenantStore.FindBySlug`, NOT the session-bound `journey.Service.GetTenant`), attach `TenantContext{UserID:"", TenantID:<resolved id>, Roles:[], RequestID:<x-request-id>}` on success, attach nothing on unknown/malformed slug.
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

**Reproduces on:** HEAD at cut time (2026-11-09), dev stack (gateway `apps/gateway/src/main.ts:80`, Core `journey_grpc.go:589`).

**Root cause (verified at cut time)**

- Gateway `TENANT_RESOLVER` (`apps/gateway/src/main.ts:80`) calls `tenantJourney.getTenant(slug, { caller: { bearerToken: undefined, … } })`.
- Core `GetTenant` (`apps/core/internal/server/journey_grpc.go:589`) requires the bootstrap bearer via `journeySession` (`:260`); with no bearer it returns `UNAUTHENTICATED` — always, for the anonymous path, by construction.
- `TenantContextMiddleware` leaves `tenantId` undefined on resolution failure, and `ProviderJoinEvidenceController` (`apps/gateway/src/provider-journey/provider-join-evidence.controller.ts:75`) throws `403 permission_denied` when `tenantId` is undefined. The anonymous path can never resolve, so it can never submit.

**The fix** — gateway forwards the raw slug; Core resolves it in-process (no new RPC):

- `apps/gateway/src/subdomain.middleware.ts` — already parses the raw slug from the Host header's first dot segment into `req.tenantSlug`; no change needed here (boundary: the slug source stays gateway-side).
- `apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` — read `tenantSlug` (not `tenantId`); pass it through `ProviderJourneyCallContext`; never 403 for a merely-unresolved slug (Core decides).
- `apps/gateway/src/provider-journey/backends.ts` (`metadataForProviderJourney`) — set `x-tenant-slug` metadata last, from the Host-derived slug only.
- `apps/gateway/src/tenant-context.middleware.ts` / `apps/gateway/src/main.ts` — delete the `TENANT_RESOLVER` `GetTenant` resolution for this path (or repurpose the middleware to slug-validation only); other routes keep their landed behavior.
- `apps/core/internal/server/jwt_tenant_interceptor.go` (anonymous branch, `:271`) — read `x-tenant-slug`, resolve via injected direct `public.tenants` lookup (new `TenantSlugResolver` func field on `JWTClaimsInterceptorConfig`, wired in `apps/core/internal/server/server.go:1266` from the existing `BunTenantStore`), attach `TenantContext{UserID:"", Roles:[]}` on success, nothing on failure.
- `apps/core/internal/providerjourney/evidence.go` — remove `x-tenant-slug` from `tenantSpoofMetadataKeys` (`:55`); the handler contract is unchanged (absent context → generic `NOT_FOUND`).

## Implementation details

- **Metadata key (committed): `x-tenant-slug`.** The gateway sets it on the `SubmitEvidence` call only, from `req.tenantSlug` (Host-derived), always last in `metadataForProviderJourney`. Ruling vs. carrying the slug inside the existing `x-tenant-id` key: rejected — `x-tenant-id` carries a UUID tenant id in every consumer (`anonymousTenantIDFromMetadata` UUID-parses it, `evidence.go` UUID-parses `tc.TenantID`, `tenantMetadataFor` UUID-guards it, and the TKT-331c spec suite pins the overwrite semantics). Overloading it with a slug breaks those type invariants and the spoof-detection surface; a distinct key keeps the slug→id resolution explicit and lets Core validate slug shape before lookup.
- **Caller-spoof guard (committed):** the gateway MUST ignore any caller-supplied `x-tenant-slug` header and set the metadata value solely from the Host-derived `tenantSlug` (same overwrite-last rule the `x-tenant-id` seam pins). On the Core side, `x-tenant-slug` is removed from `tenantSpoofMetadataKeys` in `evidence.go` — a deliberate consequence recorded in the Decision log: Core cannot distinguish gateway-set from caller-set values on the insecure mesh-internal channel, and ADR-040 D2 guardrail 2 already states tenancy is bound by deployment, not transport. The remaining spoof keys (`tenant_id`, `tenantid`, `tenant-slug`, `tenant_slug`, evidence-map keys) stay refused `INVALID_ARGUMENT`.
- **Core resolution seam (committed):** a `TenantSlugResolver func(ctx context.Context, slug string) (string, bool)` field added to `JWTClaimsInterceptorConfig` (`jwt_tenant_interceptor.go:72`), wired at `server.go:1266` to a direct `BunTenantStore.FindBySlug` against `public.tenants` (`apps/core/internal/journey/store_bun_adapter.go:84`, table `public.tenants`, `models.Tenant.Slug` `bun:"slug,unique,notnull"` at `apps/core/internal/models/public.go:58`). NOT `journey.Service.GetTenant` (`service.go:436`) — that goes through `authorizeRow(sess, …)` and requires a bootstrap session, which is exactly the unreachable leg. Fail-closed: absent/empty/invalid slug, unknown slug, or resolver error → no context attached → handler's generic `NOT_FOUND` "not found" (byte-identical to the no-tenancy miss, D6 no-oracle). Slug shape validation reuses the gateway's `isValidTenantSlug` shape (lowercase alnum + hyphens, ≤63) — enforced Core-side before lookup.
- **Boundary:** gateway owns the slug source (Host parse) and the metadata overwrite; Core owns slug→id resolution and the fail-closed attach; the `SubmitEvidence` proto and every other RPC are untouched. The `x-tenant-id` anonymous branch (`anonymousTenantIDFromMetadata`) is superseded for `SubmitEvidence` by the slug branch — if both keys arrive, the slug branch wins for this RPC (recorded so the implementer does not leave two tenancy sources live).

## Plan

1. Gateway: forward raw slug as `x-tenant-slug` on `SubmitEvidence`; delete/repurpose the `TENANT_RESOLVER` `GetTenant` leg for this path; controller stops 403-ing on undefined `tenantId`.
2. Core: add the slug resolver seam to `JWTClaimsInterceptorConfig`, wire it in `server.go`, resolve in the anonymous branch, remove `x-tenant-slug` from the spoof list.
3. Tests: gateway spec (caller-supplied `x-tenant-slug` never survives; Host slug forwarded) + Core interceptor/handler tests (known slug attaches, unknown slug generic miss, spoof keys still refused) + update the `evidence_test.go` spoof-surface case that names `x-tenant-slug`.
4. Full QA + lead close-out (per template; this fix touches authz/tenant isolation, so the full QA-stage code review applies regardless of line count).

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | Cut as TKT-332 (next free number) | `ls docs/tickets` at cut: highest numeric file is TKT-331 family (331g reparented, 332 no longer exists); `ls docs/tickets/TKT-332*` → no such file; no TKT-332 row in README | Lettered child of 331 (rejected: this is a bugfix on the landed 331b/331c seam with its own close bar, not a scoped phase of the intake parent) |
| 2026-11-09 | Priority P1 (PM may re-level with a dated row) | README band P1 = live-path correctness defect: a committed product path returns a wrong answer (403) to a real caller, with no security, data-integrity, or money consequence. P0 requires an active unmitigated breach — absent here (the failure is fail-closed). P2 is data-integrity risk in landed code — the path denies rather than corrupts, so P2 does not fit | P2 (rejected: nothing is lost, corrupted, or double-applied — the defect is a denial on the happy path); P0 (rejected: no exposure, no wrong-tenant write in progress) |
| 2026-11-09 | New metadata key `x-tenant-slug`, not the existing `x-tenant-id` | `x-tenant-id` is UUID-typed at every consumer (interceptor `anonymousTenantIDFromMetadata`, handler UUID parse, `tenantMetadataFor` guard); stuffing a slug into it breaks the type invariant and re-opens the exact confusion that made the seam ambiguous. A distinct key makes the slug→id step explicit and Core-validatable | Carry the slug inside `x-tenant-id` (rejected: breaks UUID invariants across interceptor, handler, and pinned specs) |
| 2026-11-09 | Core resolves slug→id in-process via direct `public.tenants` lookup, not via `GetTenant` RPC | `GetTenant` requires a bootstrap bearer (`journey_grpc.go:589`, `journeySession :260`) that the anonymous path definitionally lacks; routing through it is the defect. `public.tenants.slug` exists and is unique (`000002_tenant_slug.up.sql:45,73`, `models.Tenant.Slug`), so a direct lookup is available in-process with no new RPC | New public RPC for slug resolution (rejected: user-agreed fix shape is NO new public RPC); service-identity bearer for the gateway→Core `GetTenant` call (rejected: re-authenticates an anonymous hop, ADR-040 Alternative (i)) |
| 2026-11-09 | Remove `x-tenant-slug` from `tenantSpoofMetadataKeys` | The key becomes the legitimate gateway-set tenancy carrier; leaving it in the spoof list would make the handler refuse every fixed call with `INVALID_ARGUMENT`. The mesh channel is insecure mesh-internal by design (ADR-040 D2 guardrail 2): Core cannot distinguish gateway-set from caller-set, and the trust boundary stays the deployment edge — the gateway's overwrite-last rule is the spoof guard | Keep `x-tenant-slug` spoof-refused and reuse another key (rejected: no other key names the slug; inventing one is the same change with worse discoverability) |

## Acceptance criteria

- [ ] AC1 — Gateway forwards the Host slug: `cd apps/gateway && npx jest src/provider-journey --runInBand` exits 0 and the suite contains a case asserting a caller-supplied `x-tenant-slug` header never reaches the `SubmitEvidence` metadata while `req.tenantSlug` is forwarded (grep `x-tenant-slug` in the spec returns ≥1 hit).
- [ ] AC2 — No `GetTenant` dependency on the evidence path: `grep -rn "getTenant" apps/gateway/src/provider-journey apps/gateway/src/main.ts apps/gateway/src/tenant-context.middleware.ts` returns no hits on the `SubmitEvidence` wiring path (exit 1 or empty for those files).
- [ ] AC3 — Core anonymous attach on known slug: `cd apps/core && go test ./internal/server/ -run 'TestAnonymous|TestSubmitEvidence' -count=1` exits 0, with a named test asserting `x-tenant-slug` for a known slug attaches `TenantContext{UserID:"", Roles:[]}` and the handler reaches the pending-record write.
- [ ] AC4 — Fail-closed on unknown slug: the same `go test` run includes a named test asserting an unknown slug attaches no context and the handler returns the generic `NOT_FOUND` "not found" (no tenant-existence oracle).
- [ ] AC5 — Spoof keys still refused: `cd apps/core && go test ./internal/providerjourney/ -run TestSubmitEvidence -count=1` exits 0, with `tenant_id`/`tenantid`/evidence-map spoof keys still returning `INVALID_ARGUMENT` and `x-tenant-slug` no longer in the spoof list (`grep -n "x-tenant-slug" apps/core/internal/providerjourney/evidence.go` returns no hit inside `tenantSpoofMetadataKeys`).
- [ ] AC6 — End-to-end reproduction passes: a gateway+Core run against a tenant slug from `public.tenants` returns HTTP 200 with a `submission_id` for a valid evidence bundle, and the same request against an unknown slug returns the generic denial (no 403 `permission_denied` on the known-slug path). Evidence pasted in Verification with the exact commands.
- [ ] AC7 — Static gates: `cd apps/core && go vet ./...` exits 0; `cd apps/gateway && npx tsc --noEmit` exits 0; `node scripts/gate-doc-integrity.mjs --quiet` exits 0 with REGRESSION 0.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Risks / open questions

- ADR-040 D2(a) still pins `x-tenant-id` as the producer seam; this ticket deviates from it. An ADR-040 amendment (or a recorded supersession note) should follow in a separate ticket so the ADR does not read as governing a seam the tree no longer uses.
- Removing `x-tenant-slug` from the spoof list narrows D2's caller-spoof refusal on this one key: a direct mesh-internal caller can now set the slug. Mitigation is the deployment trust boundary (ADR-040 D2 guardrail 2) — stated, not new, but the security reviewer should confirm the residual is accepted.
- The slug branch and the legacy `x-tenant-id` branch coexisting briefly is a two-sources hazard; the ticket pins slug-wins for this RPC, but the implementer must delete (not merely shadow) the `x-tenant-id` read for `SubmitEvidence` or record why it stays.
- `evidence_test.go:381` currently asserts `x-tenant-slug` is a spoof surface; that case must be rewritten as part of this ticket, not deleted silently.

## Files touched (TKT-332)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-332-anonymous-submit-evidence-slug-resolution.md` | New draft ticket (this file) | pending (draft cut commit) |
