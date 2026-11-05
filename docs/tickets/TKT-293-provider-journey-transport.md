<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293 — Provider-journey transport: the 16 client contracts, the route set, and the gRPC seam behind them

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, frontend, architecture
- **Status:** open
- **Responsible agent:** supervisor
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending — TKT-293a); backend-dev (implementer, open — TKT-293b); frontend-dev (implementer, pending — TKT-293c); backend-dev (implementer, pending — TKT-293d); backend-dev (implementer, pending — TKT-293e); frontend-dev (implementer, pending — TKT-293f); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-10-22
- **Linked sessions:** `docs/sessions/2026-10-22.md`
- **Build:** children — [TKT-293a](TKT-293a-gateway-provider-journey-transport.md) (the gateway's provider-journey module), [TKT-293b](TKT-293b-core-provider-journey-grpc-service.md) (Core's `csprng.provider.v1` gRPC service and the availability writers), [TKT-293c](TKT-293c-web-provider-journey-transport.md) (the web's provider-journey transport); deferred evidence contract 16 — [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) (Core `SubmitEvidence` RPC), [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) (gateway `POST /api/v1/providers/join/evidence`), [TKT-293f](TKT-293f-web-submit-evidence-transport.md) (web evidence transport)
- **Blocks:** [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md), [TKT-103f](TKT-103f-requirement-driven-intake-form.md), [TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md) — the transport is the ROUTE these three carry their handlers on, and none of them can be reached until it lands
- **Blocked on:** the **promotion review-loop** (TKT-258 — two read-only lanes, max 10 passes) and the **two named open questions** in `## Risks / open questions` (both are POLICY questions this family must not answer for itself; **they scope wave 2 only — wave-1 promotion is unblocked, per the 2026-11-05 superseding row and the 293b R3 precedent**)

## Goal

The provider journey's web client calls **16 distinct (method, path) contracts** and **not one of them is served by any server in this repository** — no gateway route, no core route, no proxy of any kind. When this family is done, **every contract the family claims to serve maps to a route, and every route the family registers has a server behind it** — the gateway serves the provider-journey routes, the gateway reaches Core over a **new gRPC service** (`csprng.provider.v1`), Core serves the availability/settings writes that today exist only as tables, and the web client's calls survive a hard refresh. The contracts that CANNOT be served yet — because the ceremony that decides them is undecided and the schema that stores them does not exist — are **named as deferred in the web client itself**, so the gap is visible in code rather than silent.

## Background / context

Three separate tickets name this slice as an uncut, unowned gap. This is the cut.

- **[TKT-103d:46](TKT-103d-non-regulated-entry-vertical-resolution.md#L46)** — *"The HTTP transport (the gateway controller, the core route registration, the proxying) — owned by a provider-journey transport ticket that is **not yet cut**; named as an open follow-up in Risks."*
- **[TKT-103d:256](TKT-103d-non-regulated-entry-vertical-resolution.md#L256)** — *"The transport is unowned and uncut (measured 2026-10-22). No gateway controller serves `/api/v1/invitations/*`, `/api/v1/provider/*` or `/api/v1/providers/join/evidence`; the core HTTP surface registers only read-only `/api/v1/availability*`; the gateway proxies no availability route; `authz.AcceptInvite`/`DeclineInvite` and `authz.ProfileStore` have zero non-test consumers; the availability write surface has no HTTP or gRPC route at all."*
- **[TKT-103g:43](TKT-103g-vertical-vocabulary-tenancy-input.md#L43)** — *"The provider-journey transport (gateway controller, core routes, the `x-enroll-audience` plumb-through) — named and uncut, owned by the Supervisor."*
- **[TKT-103g:226](TKT-103g-vertical-vocabulary-tenancy-input.md#L226)** — *"The catalogue endpoint's route is the transport's. The handler and its payload are this slice; the route and the gateway wiring are the uncut provider-journey transport slice."*

### The gap, measured

`apps/web/src/lib/provider-journey/api.ts` is the provider journey's HTTP client. It makes **16 distinct (method, path) calls**, and **no server serves any of them**:

```
grep -rn "'provider\|\"provider\|/provider/\|/providers/\|join/evidence" apps/gateway/src --include='*.ts' \
  | grep -v '\.spec\.ts' | grep -v '/proto/'
→ apps/gateway/src/discovery/discovery.controller.ts:122:  @Get('providers')
```

That one hit is a **hard-coded stub** — its own comment at [`discovery.controller.ts:111-121`](../../apps/gateway/src/discovery/discovery.controller.ts#L111) says *"DEV-ONLY STUB (TKT-106p): the proto has no `ListProviders` RPC, so there is no server-side read to call. This returns an empty list"* — and the route it guards is `/api/v1/discovery/providers`, a **different route family** from the provider journey's `/api/v1/provider/*`.

**The count is 16, not 17.** Measured by extracting every `request<T>(path, { method: '…' })` call site in the client:

```
python3 - <<'EOF'
import re
src = open('apps/web/src/lib/provider-journey/api.ts').read()
pat = re.compile(r"request(?:<[^>]*>)?\(\s*[`']([^`']+)[`']\s*,?\s*\{?\s*method:\s*'(\w+)'", re.S)
for p, m in pat.findall(src): print(f"  {m:6} {p}")
EOF
→ 16 call sites (listed in the surface map below)
```

The seventeenth entry in the surface map below — `GET /provider/availability/overrides/{id}` — **has no client caller**: the client has `createOverride` / `updateOverride` / `deleteOverride` and **no** `getOverride` (the overrides are read through `GET /provider/availability`, whose response carries `overrides[]`). It is therefore **not** in the route set, and the reasoning is recorded in the Decision log.

### The surface map — the 16 client contracts

Every contract, its shape, and its consumer, measured 2026-10-22 from the client and the pages that call it.

| # | method + path (after `/api/v1`) | request | response | auth | consumed by | wave |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | GET `/invitations/{token}` | — | `InviteContext{tenant_name, role, expires_at?}` ([`api.ts:110-114`](../../apps/web/src/lib/provider-journey/api.ts#L110)) | none | [`auth/provider-invite-accept/page.tsx:29`](../../apps/web/src/app/auth/provider-invite-accept/page.tsx#L29) | **2 — deferred** |
| 2 | POST `/invitations/{token}/accept` | `{}` | `{accepted: boolean}` | bearer | [`…/provider-invite-accept/page.tsx:54`](../../apps/web/src/app/auth/provider-invite-accept/page.tsx#L54) | **2 — deferred** |
| 3 | POST `/invitations/{token}/decline` | `{}` | `{declined: boolean}` | bearer | [`…/provider-invite-accept/page.tsx:67`](../../apps/web/src/app/auth/provider-invite-accept/page.tsx#L67) | **2 — deferred** |
| 4 | GET `/provider/profile` | — | `ProviderProfile{display_name, bio, avatar_url, service_types, timezone}` ([`api.ts:116-122`](../../apps/web/src/lib/provider-journey/api.ts#L116)) | bearer | [`provider/profile/page.tsx:39`](../../apps/web/src/app/provider/profile/page.tsx#L39) | **2 — deferred** |
| 5 | PUT `/provider/profile` | `ProviderProfile` | `ProviderProfile` | bearer | [`provider/profile/page.tsx:73`](../../apps/web/src/app/provider/profile/page.tsx#L73) | **2 — deferred** |
| 6 | GET `/provider/availability` | — | `AvailabilityList{blocks[], overrides[], settings?}` ([`api.ts:154-158`](../../apps/web/src/lib/provider-journey/api.ts#L154)) | bearer | called internally by #11 | **1** |
| 7 | GET `/provider/settings` | — | `ProviderSettings{provider_id?, slot_duration_minutes, booking_pending_timeout_minutes?, confirmation_timeout_hours?, timezone}` ([`api.ts:146-152`](../../apps/web/src/lib/provider-journey/api.ts#L146)) | bearer | no caller | **1** |
| 8 | PUT `/provider/settings` | `ProviderSettings` | `ProviderSettings` | bearer | no caller | **1** |
| 9 | POST `/provider/availability/blocks` | `AvailabilityBlock` ([`api.ts:124-133`](../../apps/web/src/lib/provider-journey/api.ts#L124)) | `AvailabilityBlock` | bearer | [`provider/availability/page.tsx:75`](../../apps/web/src/app/provider/availability/page.tsx#L75); [`mobile-editor.tsx:62`](../../apps/web/src/app/provider/availability/mobile-editor.tsx#L62) | **1** |
| 10 | GET `/provider/availability/blocks/{id}` | — | `AvailabilityBlock` | bearer | no caller | **1** |
| 11 | PATCH `/provider/availability/blocks/{id}` | `AvailabilityBlock` | `AvailabilityBlock` | bearer | [`provider/availability/page.tsx:73`](../../apps/web/src/app/provider/availability/page.tsx#L73); [`mobile-editor.tsx:60`](../../apps/web/src/app/provider/availability/mobile-editor.tsx#L60) | **1** |
| 12 | DELETE `/provider/availability/blocks/{id}` | — | `{deleted: boolean}` | bearer | [`provider/availability/page.tsx:98`](../../apps/web/src/app/provider/availability/page.tsx#L98); [`mobile-editor.tsx:76`](../../apps/web/src/app/provider/availability/mobile-editor.tsx#L76) | **1** |
| 13 | POST `/provider/availability/overrides` | `AvailabilityOverride` ([`api.ts:135-144`](../../apps/web/src/lib/provider-journey/api.ts#L135)) | `AvailabilityOverride` | bearer | no caller | **1** |
| 14 | PATCH `/provider/availability/overrides/{id}` | `AvailabilityOverride` | `AvailabilityOverride` | bearer | no caller | **1** |
| 15 | DELETE `/provider/availability/overrides/{id}` | — | `{deleted: boolean}` | bearer | no caller | **1** |
| 16 | POST `/providers/join/evidence` | `{licenseNumber, certificationBody, expiryDate}` (camelCase) ([`api.ts:378-382`](../../apps/web/src/lib/provider-journey/api.ts#L378)) | `{membershipId: string}` | none | [`provider/join/page.tsx:23`](../../apps/web/src/app/provider/join/page.tsx#L23) | **2 — deferred** |

*(The surface map's row numbering shifts by one against the cut brief, which listed a seventeenth row — `GET /provider/availability/overrides/{id}` — that the client does not contain. The contract set is the 16 above.)*

### The transport facts, measured

- **The client's base URL is same-origin in production and cross-origin in dev.** [`api.ts:62`](../../apps/web/src/lib/provider-journey/api.ts#L62) builds `${gatewayBase()}/api/v1${path}`; `gatewayBase()` is `process.env['NEXT_PUBLIC_GATEWAY_URL'] ?? ''` ([`api.ts:43-45`](../../apps/web/src/lib/provider-journey/api.ts#L43)) — **empty means same-origin (web :3000), not the gateway**. The var is set only by [`apps/web/scripts/dev.sh:37,54`](../../apps/web/scripts/dev.sh#L37) to `http://localhost:3001`.
- **The client sends `Content-Type` only when there is a body** ([`api.ts:57`](../../apps/web/src/lib/provider-journey/api.ts#L57)) and **`Authorization` only when `opts.bearer` is truthy** ([`api.ts:58`](../../apps/web/src/lib/provider-journey/api.ts#L58)). It sends **no `x-request-id`** and **no `Idempotency-Key`** — the sibling wizard client does send `Idempotency-Key` ([`tenant-journey/api.ts:189-193`](../../apps/web/src/lib/tenant-journey/api.ts#L189)).
- **The bearer comes from an in-memory cache.** `getCachedToken()` ([`api.ts:160-164`](../../apps/web/src/lib/provider-journey/api.ts#L160)) reads [`token-store.ts:11-21`](../../apps/web/src/lib/token-store.ts#L11), a module-level `let cachedToken: string | null = null` — **lost on a hard refresh**. The durable `csprng_auth_token` cookie is `HttpOnly` and therefore unreadable by this client.
- **THERE IS NO HTTP-TO-CORE PROXY IN THE GATEWAY.** The gateway's only outbound `fetch` calls are to OpenBao ([`openbao-vault-agent.service.ts:53,78,109,125,141`](../../apps/gateway/src/openbao/openbao-vault-agent.service.ts#L53)). Every gateway→Core hop is **gRPC**: tenant-journey ([`tenant-journey/backends.ts:75,302-306`](../../apps/gateway/src/tenant-journey/backends.ts#L302)), discovery ([`discovery/backends.ts:43,138`](../../apps/gateway/src/discovery/backends.ts#L138)), auth ([`auth/backends.ts:49,498`](../../apps/gateway/src/auth/backends.ts#L498)), audit ([`audit/backends.ts:125`](../../apps/gateway/src/audit/backends.ts#L125)). **There is no `CORE_HTTP_URL` env var — only `CORE_GRPC_URL`.** The transport must therefore be built from scratch; there is no existing HTTP proxy to copy.
- **Core's entire HTTP surface is GET-only.** The only Fiber `app.Get` literals in the whole core tree are [`server.go:946,947,1112,1176`](../../apps/core/internal/server/server.go#L946) (`/healthz`, `/readyz`, `/readyz/admin`, `/metrics`) — **every one of them `app.Get`**. The availability surface is gRPC (`availability_grpc.go` / `availability_wiring.go`), not HTTP. There is **no POST, PUT, PATCH or DELETE on Core's HTTP surface**. Its read-only availability gRPC (`QueryResponse{provider_id, slots[], next_cursor?, window_adjusted}` at [`availability/ports.go:437-444`](../../apps/core/internal/availability/ports.go#L437)) has **no in-repo caller** and a **different path and shape** from the client's.
- **Core's gRPC services**: registrations at [`server.go:1235-1478`](../../apps/core/internal/server/server.go#L1235) (count 8 — `grpc_health_v1` health, `AuthService`, `OpaqueRecordService` (the enrollment ceremony lives here), `TenantJourneyService`, `SemanticRetrieval`, `ProviderReadService`, `AvailabilityService` (`availability_grpc.go`/`availability_wiring.go`), `BookingJourneyService`). **No availability or profile RPC exists in any proto** — measured over every `rpc` declaration in `proto/` (57 RPCs across 14 services, re-verified 2026-11-05), the only two that name availability are `FilterByAvailability` (read, [`search.proto:41`](../../proto/csprng/search/v1/search.proto#L41)) and `StoreEmbeddings` ([`search.proto:46`](../../proto/csprng/search/v1/search.proto#L46)); **neither is a provider-journey surface**.
- **The gateway's existing modules and prefixes**: auth `v1/auth/*` ([`auth.controller.ts:41`](../../apps/gateway/src/auth/auth.controller.ts#L41)), discovery `v1/discovery/*`, audit `v1/audit/*`, tenant-journey `v1/tenants/*` + `v1/slugs/*` (the FROZEN oracle), health, root. The module list is [`app/app.module.ts:11-21`](../../apps/gateway/src/app/app.module.ts#L11). The global prefix is `api` ([`main.ts:22-25`](../../apps/gateway/src/main.ts#L22)), excluding `healthz`/`readyz`/`metrics`.
- **The frozen oracle is NOT to be edited.** `apps/gateway/src/tenant-journey/` is under a commit-time freeze. Its deprecation responder matches `/(?:^|\/)v1\/(?:tenants|slugs)(?:\/|$)/` ([`oracle-deprecation.middleware.ts:87`](../../apps/gateway/src/oracle-deprecation/oracle-deprecation.middleware.ts#L87)) — a new `/api/v1/provider/…` or `/api/v1/invitations/…` route is **NOT** caught by it.
- **CORS drops PUT and DELETE**: [`main.ts:46`](../../apps/gateway/src/main.ts#L46) — `methods: 'GET,HEAD,POST,PATCH,OPTIONS'`. `allowedHeaders` ([`main.ts:47`](../../apps/gateway/src/main.ts#L47)) lists `Idempotency-Key` and `x-request-id`, but the provider-journey client sends neither.
- **The gateway's own error envelope is `{code, message, request_id?}`** ([`tenant-journey/dto.ts:31-35`](../../apps/gateway/src/tenant-journey/dto.ts#L31), `discovery/dto.ts:52-56`, `auth/dto.ts:16-20`) — **the same shape the client parses** ([`api.ts:8-12`](../../apps/web/src/lib/provider-journey/api.ts#L8), parsed at [`:84-104`](../../apps/web/src/lib/provider-journey/api.ts#L84)).
- **Core's HTTP error bodies do NOT match that envelope** — and are not on this family's path (the family is gRPC). For the record, Core emits a DIVERGENT body: `authError{status, code, error}` ([`middleware.go:104-108`](../../apps/core/internal/server/middleware.go#L104), key `error`, not `message`, no `request_id`). **If any Core HTTP body were ever relayed verbatim, the client would read `undefined` and fall back to `'unexpected_error'`.**
- **The gateway's error-mapping precedent** ([`tenant-journey.service.ts:148-202`](../../apps/gateway/src/tenant-journey/tenant-journey.service.ts#L148)): `UNAUTHENTICATED`→401 `invalid_or_expired`; `INVALID_ARGUMENT`→400 `invalid_argument`; `UNAVAILABLE`/`DEADLINE_EXCEEDED`→503 `upstream_unavailable`; default→502 `upstream_error`; a missing backend ⇒ 503 `upstream_unavailable`, **never a fabricated entity** ([`:119-128`](../../apps/gateway/src/tenant-journey/tenant-journey.service.ts#L119)). The client's `isBackendAbsent` recognises exactly these ([`api.ts:32-40`](../../apps/web/src/lib/provider-journey/api.ts#L32)).
- **Request id**: the gateway resolves it as `requestIdHeader?.trim() || randomUUID()` ([`tenant-journey.controller.ts:57`](../../apps/gateway/src/tenant-journey/tenant-journey.controller.ts#L57), `auth.controller.ts:77`, `audit.controller.ts:62`, `discovery.controller.ts:82`) and forwards it as gRPC metadata `x-request-id` ([`tenant-journey/backends.ts:123`](../../apps/gateway/src/tenant-journey/backends.ts#L123)). Core reads it for audit metadata only ([`journey_grpc.go:268-278`](../../apps/core/internal/server/journey_grpc.go#L268)); its HTTP path never reads it.
- **Auth propagation**: the gateway **extracts, never verifies** — `extractBearerToken` ([`jwt-hook.ts:28-42`](../../apps/gateway/src/tenant-journey/jwt-hook.ts#L28)) and `readCallerSubject` ([`:66-83`](../../apps/gateway/src/tenant-journey/jwt-hook.ts#L66), base64url-decodes the `sub` claim); the gateway holds **no signing key** ([`jwt-hook.ts:6-14`](../../apps/gateway/src/tenant-journey/jwt-hook.ts#L6)). It forwards `authorization: Bearer <token>` + `x-request-id` as gRPC metadata. The journey backend **base64-decodes the bearer at the edge** (`edgeDecode`, [`tenant-journey/backends.ts:131-149`](../../apps/gateway/src/tenant-journey/backends.ts#L131)) because HTTP carries it base64-framed while Core wants a raw JWT. The tenant id reaches Core through the **JWT's `tenant_id` claim**, not through `x-tenant-id` — [`tenant-context.middleware.ts:78-86`](../../apps/gateway/src/tenant-context.middleware.ts#L78) defines `tenantMetadataFor` but **no backend ever calls it**, and no `TENANT_RESOLVER` is wired in production ([`main.ts:36`](../../apps/gateway/src/main.ts#L36) constructs the middleware with `undefined`), so the middleware runs in slug-forwarding mode.
- **The domain write surfaces do not exist.** [`availability/ports.go:164-168`](../../apps/core/internal/availability/ports.go#L164) (`Store`) and `:152-154` (`BlockReader`) are READ-only; `BunStore` ([`availability/bun_store.go`](../../apps/core/internal/availability/bun_store.go)) has **no** `Insert`/`Update`/`Delete` (its only `ExecContext` calls set `statement_timeout` and `search_path`, `:539,542`). The write validators exist but have **ZERO non-test callers**: `ValidateBlock` ([`validation.go:285`](../../apps/core/internal/availability/validation.go#L285)), `ValidateAvailabilityBlock` (`:316`), `CheckWriteScope` (`:338`). **The tables exist**: `models.AvailabilityBlock` ([`models/availability.go:49-63`](../../apps/core/internal/models/availability.go#L49)), `AvailabilityOverride` (`:73-86`), `ProviderSettings` (`:95-105`), all registered in `TenantModels()` ([`models/tenant.go:347-349`](../../apps/core/internal/models/tenant.go#L347)). **So the schema is ready and the writer is not.**
- **`authz.ProfileStore` has no durable backing.** [`authz/profile.go:25-28`](../../apps/core/internal/authz/profile.go#L25) declares the seam; the only implementation is in-memory ([`NewInMemoryProfileStore`, `:36`](../../apps/core/internal/authz/profile.go#L36)). **There is no `provider_profile` table** (measured: `grep -rn "provider_profile" apps/core` → zero hits); `models.Provider` ([`models/tenant.go:201-237`](../../apps/core/internal/models/tenant.go#L201)) has `DisplayName` but **no bio/avatar/service_types columns**, and `Bio`/`Avatar`/`ServiceTypes` appear **only** in [`authz/profile.go`](../../apps/core/internal/authz/profile.go). The 2026-10-14 TKT-050 decision row records the choice: *"profile persistence uses the in-memory tenant-scoped ProfileStore seam pending the Go-first migration decision, so no schema churn lands in this commit."*
- **`authz.AcceptInvite` ([`tenant_invite.go:133`](../../apps/core/internal/authz/tenant_invite.go#L133)) and `authz.DeclineInvite` (`:286`) have ZERO non-test callers**, and `DeclineInvite`'s body is a **no-op** (it validates and returns `nil`, `:286-299`).
- **`authz.AcceptInvite` and `Enroll`'s org branch are NOT wired to each other.** `authz.Enroll` ([`authz/enrollment.go`](../../apps/core/internal/authz/enrollment.go)) switches on the audience: `AudienceConsumer` (`:1128-1136`), `AudienceIndependent` (`:1159-1185`, derives the `ind_` scope via `scopeForAnchor` `:269-279`), `AudienceOrgProvider` (`:1137-1158`, token mandatory `:1141-1144`, channel via `ResolveTenantChannel` `:1154`, role deliberately left ZERO `:1146-1153`, approval hook SKIPPED `:1190`). `AcceptInvite` has its own two-branch logic (tenant-bound `:168-195`, B1 first-admin `:197-237`) and its own `EnrollmentDeps`. **Which ceremony is authoritative is a POLICY question — the ADR-038 family does not decide it, and the transport must not silently pick one. (Superseded in part 2026-11-05: ADR-038 is `accepted` since 2026-11-01 (user decision); the invitation routes remain wave-2 deferred on the ceremony ruling Q1, but the ADR-038 gate itself is cleared — see the 2026-11-05 superseding row.)**
- **`x-enroll-audience` EXISTS and is a gRPC metadata key**, not an HTTP header: `enrollMetaAudience = "x-enroll-audience"` ([`enrollment_wiring.go:55`](../../apps/core/internal/server/enrollment_wiring.go#L55)), read at `:383`, with an **unknown value falling back to `authz.AudienceConsumer`** (`:384-389`). Its companions are `x-app-slug` (`:54`), `x-invite-token` (`:56`), `x-idempotency-key` (`:57`). **No peer in the gateway or the web app populates any of them** (measured: `grep -rn "x-enroll-audience\|x-app-slug\|x-invite-token\|x-idempotency-key" apps/gateway apps/web` → empty). `x-app-slug` is **required** for `org_provider` and `consumer` (both call `ResolveTenantChannel(ctx, deps.Tenants, req.AppSlug)`), and **production REFUSES the `CSPRNG_DEFAULT_APP_SLUG` fallback** ([`enrollment_wiring.go:114-121`](../../apps/core/internal/server/enrollment_wiring.go#L114)).
- **The enrollment ceremony is reached ONLY over gRPC `PutRecord`** ([`server.go:1034`](../../apps/core/internal/server/server.go#L1034)) — there is no HTTP route to it, and the gateway's `/api/v1/auth/enroll` ([`auth.controller.ts:111`](../../apps/gateway/src/auth/auth.controller.ts#L111)) is the only path that reaches it.

### The caller's provider row — subject-binding on the `FetchWrappedKeys` surface (settled in TKT-293b R2)

The availability tables key on `provider_id uuid`, and the **client never sends a provider id**. The resolution is **subject-binding** (`claims.Subject` → `providers.user_id`), on the shipped `FetchWrappedKeys` surface: the check at [`auth_grpc.go:491`](../../apps/core/internal/server/auth_grpc.go#L491) (`userID.String() != strings.TrimSpace(claims.Subject)` — subject mismatch is the generic denial), the binding comment at [`auth_grpc.go:548`](../../apps/core/internal/server/auth_grpc.go#L548) (*"the caller's own row is keyed on claims.Subject == providers.user_id"*), and the select at [`auth_grpc.go:550`](../../apps/core/internal/server/auth_grpc.go#L550) (`WHERE "user_id = ?"`, tenant handle only). A provider-side grant picks the provider leg; an unknown/mismatched subject is **the generic miss** — never *the first row, never an error*.

`bookingconfig.Caller.ProviderID` is documented the same way — *"the caller's own provider_id (provider role only, **server-derived from the authenticated caller**)"* ([`bookingconfig/config.go:118-120`](../../apps/core/internal/bookingconfig/config.go#L118)). The linkage `providers.user_id` **is landed** — TKT-208b is `done` and migration `000040` adds `providers.user_id` / `consumers.user_id` (supersedes the cut-time *"not landed"* claim). **The transport inherits this rule; it does not invent one, and it never accepts a provider id from a request body or query.**

## Scope

### In scope

- **The route set.** The 16 client contracts above, mapped onto gateway routes, and onto a new Core gRPC service. **Wave 1 = 10 routes** (availability + settings); **wave 2 = 6 routes** (invitations ×3, profile ×2, evidence ×1), each with a measured reason and an owner.
- **The gateway's provider-journey module** — the controller, the service, the backend seam + the gRPC adapter, the DTOs, the envelope normalization, the auth/request-id/metadata propagation, the CORS method set, and the module registration (child [TKT-293a](TKT-293a-gateway-provider-journey-transport.md)).
- **Core's `csprng.provider.v1` gRPC service** — the proto, the service implementation, and **the availability write ports' implementations** (the tables and validators already exist; the writer does not) (child [TKT-293b](TKT-293b-core-provider-journey-grpc-service.md)).
- **The web's provider-journey transport** — the same-origin server-side proxy that carries the bearer across a hard refresh, the client's request-id, the client's envelope alignment, and **the named not-yet-served contracts** (child [TKT-293c](TKT-293c-web-provider-journey-transport.md)).
- **The parent's composed proof** — the three layers' own suites green together, plus the cross-layer field-name agreement check, plus the deferred-contract check.

### Out of scope / non-goals

- **The POLICY behind every write.** Which role an invite binds, whether a membership starts active or pending, whether an unknown slug is served or denied, whether an evidence bundle satisfies a vertical, and whether a provider is bookable — **none of these is a transport decision**, and this family decides none of them. The transport owns the path set, the method set, the shapes, the metadata propagation, the envelope, and the status mapping; the policy stays with [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103e](TKT-103e-verification-columns.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md) / [TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md).
- **The durable provider-profile store.** No table exists, no column exists, and the Go-first migration decision is owned by database-lead. It is a **named deferred dependency** in [TKT-293b](TKT-293b-core-provider-journey-grpc-service.md)'s Risks and in this ticket's Risks below.
- **The catalogue endpoint's handler and payload** — [TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md) owns those. This family owns **the route** the handler lands on, and that route is gated on TKT-103g's landing.
- **The intake form and the intake's requirement-list validation** — [TKT-103f](TKT-103f-requirement-driven-intake-form.md).
- **The verification columns on `public.memberships`** — [TKT-103e](TKT-103e-verification-columns.md).
- **The frozen oracle** (`apps/gateway/src/tenant-journey/`) — not edited by any child.
- **Evidence storage.** No upload, no object storage, no per-object key wrapping, no retention, no revocation-on-rejection.
- **The in-memory `token-store` on OTHER surfaces** — the dashboard, `NavMenu`, `lib/auth/api.ts`, `lib/tenant-journey/api.ts` keep it. It is simply **off the provider journey's path**.

### Boundary rule for every interface this ticket consumes

| Interface | This family's half | The owning ticket's half |
| --------- | ------------------ | -------------------------- |
| The web client's 16 contracts ([`apps/web/src/lib/provider-journey/api.ts`](../../apps/web/src/lib/provider-journey/api.ts)) | serves all 16 — 10 in wave 1, 6 named deferred | [TKT-293c](TKT-293c-web-provider-journey-transport.md) owns the client's rewrite and the not-yet-served markers; this family owns the server side |
| The gateway's provider-journey module | owns it wholly (controller, service, seam, DTOs) | [TKT-293a](TKT-293a-gateway-provider-journey-transport.md) |
| Core's `csprng.provider.v1` service | owns it wholly (proto, service, writers) | [TKT-293b](TKT-293b-core-provider-journey-grpc-service.md) |
| `authz.Enroll`'s `org_provider` branch and `authz.AcceptInvite` | **consumes neither** — the invitation routes are DEFERRED until the ceremony is ruled | the ceremony ruling is the **named open question #1**; the ceremony code is `authz`'s |
| `authz.ProfileStore` | **consumes neither** — the profile routes are DEFERRED until a durable store exists | the schema decision is database-lead's; the store is `authz`'s |
| `availability.ValidateAvailabilityBlock` / `CheckWriteScope` | **calls** them from the new writer (they exist, with zero callers today) | the `availability` package owns the validators; this family does not change them |
| `models.AvailabilityBlock` / `AvailabilityOverride` / `ProviderSettings` | **writes through** them; **changes no model, no column, no migration** | the `models` package + database-lead own the schema |
| The caller's provider row | **inherits** the subject-binding rule (`claims.Subject` → `providers.user_id`; provider leg by `roles[]`; mismatch ⇒ the generic miss) | the linkage `providers.user_id` is **TKT-208b**'s (done/landed, migration `000040`) |
| `policy.RequirementSet` / the vertical catalogue | **consumes neither** — the transport does not implement the policy | [TKT-103a](TKT-103a-policy-core.md) (`done`), [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md), [TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md) |
| The `csprng_auth_token` HttpOnly cookie | **reads** it server-side in the web proxy (the TKT-290a pattern) | [TKT-115](TKT-115-dashboard-refresh-session.md) / [TKT-112](TKT-112-login-redirect-dashboard.md) own the cookie's attributes — **this family changes none of them** |

## Implementation details

### 1. The route set — 16 client contracts, 16 routes, 16 RPCs, 10 of them in wave 1

The family rule, stated once: **a route the family registers has a server behind it, and a client contract the family claims to serve maps to a route.** A slice that opens client contracts without server contracts reproduces the exact gap this ticket exists to close.

| wave | # | gateway route (after the `api` global prefix) | Core RPC (`csprng.provider.v1`) | server behind it |
| --- | --- | --- | --- | --- |
| 1 | 6 | `GET /api/v1/provider/availability` | `ListAvailability` | 293b — the tenant-scoped availability reader |
| 1 | 7 | `GET /api/v1/provider/settings` | `GetProviderSettings` | 293b — the tenant-scoped settings reader |
| 1 | 8 | `PUT /api/v1/provider/settings` | `PutProviderSettings` | 293b — the settings writer |
| 1 | 9 | `POST /api/v1/provider/availability/blocks` | `CreateAvailabilityBlock` | 293b — the block writer |
| 1 | 10 | `GET /api/v1/provider/availability/blocks/{id}` | `GetAvailabilityBlock` | 293b — the block reader |
| 1 | 11 | `PATCH /api/v1/provider/availability/blocks/{id}` | `UpdateAvailabilityBlock` | 293b — the block writer |
| 1 | 12 | `DELETE /api/v1/provider/availability/blocks/{id}` | `DeleteAvailabilityBlock` | 293b — the block writer |
| 1 | 13 | `POST /api/v1/provider/availability/overrides` | `CreateAvailabilityOverride` | 293b — the override writer |
| 1 | 14 | `PATCH /api/v1/provider/availability/overrides/{id}` | `UpdateAvailabilityOverride` | 293b — the override writer |
| 1 | 15 | `DELETE /api/v1/provider/availability/overrides/{id}` | `DeleteAvailabilityOverride` | 293b — the override writer |
| 2 | 1 | `GET /api/v1/invitations/{token}` | `GetInviteContext` | **deferred** — ceremony ruling + `x-app-slug` |
| 2 | 2 | `POST /api/v1/invitations/{token}/accept` | `AcceptInvite` | **deferred** — ceremony ruling + `x-app-slug` |
| 2 | 3 | `POST /api/v1/invitations/{token}/decline` | `DeclineInvite` | **deferred** — ceremony ruling + `x-app-slug`; **`DeclineInvite` is a no-op today** |
| 2 | 4 | `GET /api/v1/provider/profile` | `GetProviderProfile` | **deferred** — no durable profile store |
| 2 | 5 | `PUT /api/v1/provider/profile` | `PutProviderProfile` | **deferred** — no durable profile store |
| 2 | 16 | `POST /api/v1/providers/join/evidence` | `SubmitEvidence` | **deferred** — no evidence column + the intake's policy is 103d/103f's |

**`GET /provider/availability/overrides/{id}` is NOT in the route set.** The client has no `getOverride`; the overrides are read through `GET /provider/availability`. Registering a route no client calls would break the "no more than the contracts" half of the family rule; it is recorded in the Decision log with its reasoning.

### 2. The transport is gRPC — extend the existing `csprng.provider.v1` service

The gateway reaches Core **only** over gRPC; there is no `CORE_HTTP_URL`, no HTTP client to Core, and no precedent to copy. So the family **extends the existing `csprng.provider.v1` service** — `ProviderReadService` already exists at [`provider.proto:14`](../../proto/csprng/provider/v1/provider.proto#L14) and is registered at [`server.go:1375`](../../apps/core/internal/server/server.go#L1375) — adding the provider-journey RPCs to that service beside the other registrations (`server.go:1235-1478`, count 8). The gateway's backend seam follows the existing injection-token pattern (`TENANT_JOURNEY_BACKEND`, `SEARCH_BACKEND`, `CORE_AUTH_BACKEND`) with the same stub-injection test harness ([`discovery.controller.spec.ts:118-144`](../../apps/gateway/src/discovery/discovery.controller.spec.ts#L118)).

**The proto is owned by backend-lead** ([`proto/README.md`](../../proto/README.md): *"Owner: **backend-lead** (contracts + version policy)"*), so **TKT-293b cuts the proto and the backend-lead reviews it** — the family does not re-decide the wire.

### 3. The boundary between transport and policy is exact

**The transport owns:** the path set · the method set · the request/response shapes · the auth-header and metadata propagation (bearer, `x-request-id`, `x-app-slug`, `x-enroll-audience`, `x-invite-token`, `x-idempotency-key`) · the request-id resolution · the **envelope normalization** to `{code, message, request_id}` · the **fail-closed status mapping** · the caller→provider-row resolution (inherited from `FetchWrappedKeys`, not invented).

**The transport does NOT own:** which role an invite binds · whether a membership starts active or pending · whether an unknown slug is served or denied · whether an evidence bundle satisfies a vertical · whether a provider is bookable · which verticals exist · which requirements a tenancy demands.

### 4. The envelope normalization is a TRANSPORT obligation

The client parses `{code, message, request_id?}` ([`api.ts:8-12`](../../apps/web/src/lib/provider-journey/api.ts#L8)). The gateway's own envelope is exactly that shape. Core's HTTP bodies are **not** that shape — but they are also **not on this family's path**, because the family is gRPC. The obligation therefore lands where it can be met: **the gateway's service layer normalizes every failure into the gateway's own envelope** and never relays a downstream body verbatim — the existing `mapError` precedent ([`tenant-journey.service.ts:148-202`](../../apps/gateway/src/tenant-journey/tenant-journey.service.ts#L148)). A downstream body relayed verbatim would make the client read `undefined` and fall back to `'unexpected_error'` — a silent wrong-code, which is why the rule is stated.

### 5. The status mapping — fail-closed, eight statuses

The mapping is fixed here so no implementer decides it:

| Core gRPC status | gateway HTTP | envelope `code` |
| --- | --- | --- |
| `UNAUTHENTICATED` | 401 | `invalid_or_expired` |
| `PERMISSION_DENIED` | 403 | `permission_denied` |
| `INVALID_ARGUMENT` | 400 | `invalid_argument` |
| `NOT_FOUND` | 404 | `not_found` |
| `ALREADY_EXISTS` / `ABORTED` | 409 | `already_exists` / `conflict` |
| `FAILED_PRECONDITION` | 422 | `unprocessable` |
| `UNAVAILABLE` / `DEADLINE_EXCEEDED` | 503 | `upstream_unavailable` |
| anything else | 502 | `upstream_error` |
| **no backend wired** | 503 | `upstream_unavailable` |

Two rules ride the table: **a missing backend is 503, never a fabricated entity** ([`:119-128`](../../apps/gateway/src/tenant-journey/tenant-journey.service.ts#L119)); and **the four codes the client's `isBackendAbsent` recognises** ([`api.ts:32-40`](../../apps/web/src/lib/provider-journey/api.ts#L32)) — `upstream_unavailable`, `gateway_unreachable`, `upstream_error`, and status 502/503 — are exactly the ones the mapping produces, so the client's existing "the backend is absent" signal keeps working without a client change.

### 6. The bearer must survive a hard refresh

The client's bearer is an **in-memory** cache ([`token-store.ts:11-21`](../../apps/web/src/lib/token-store.ts#L11)), so the authed provider calls send **no** `Authorization` header after a refresh. The **same-origin server-side proxy** pattern already exists in this repo: [`apps/web/src/app/api/discovery/ranked/route.ts`](../../apps/web/src/app/api/discovery/ranked/route.ts) and [`apps/web/src/app/api/auth/session/route.ts:116`](../../apps/web/src/app/api/auth/session/route.ts#L116) read the `HttpOnly` `csprng_auth_token` cookie **server-side** and attach the bearer. That is the pattern, and it is the reason the provider journey's client can be reachable at all. The cookie's attributes are **not** changed by this family.

### 7. CORS must carry PUT and DELETE

[`main.ts:46`](../../apps/gateway/src/main.ts#L46) — `methods: 'GET,HEAD,POST,PATCH,OPTIONS'`. The family's route set includes `PUT` (settings, profile) and `DELETE` (blocks, overrides). The dev topology is genuinely cross-origin (web :3000, gateway :3001), so a browser client that calls the gateway directly is preflight-blocked on those two methods. The honest framing of what this change *is*: **the family's own browser traffic goes through the same-origin proxy (§6), so the CORS widening is not what unblocks the provider journey — it is the gateway's CORS policy catching up with the gateway's own route set**, so that no direct browser client is blocked on a method the gateway serves. The reasoning is recorded in the Decision log with the alternative rejected.

### 8. `DeclineInvite` is a no-op today

[`authz/tenant_invite.go:286-299`](../../apps/core/internal/authz/tenant_invite.go#L286) validates and returns `nil` — it **declines nothing**. The transport must not present a decline that declines nothing: the decline route is **deferred with the other two invitation routes**, and when it lands it must either reach a real decline or answer honestly. Which one is part of the ceremony ruling (open question #1).

### 9. The evidence route is deferred — and the client's own docstring names a column that does not exist

[`api.ts:374-377`](../../apps/web/src/lib/provider-journey/api.ts#L374) says: *"The backend stores the reference (URL-string) in the membership's `evidence_ref` column"*. **There is no `evidence_ref` column** — measured: `grep -rn "evidence_ref\|EvidenceRef" apps/core --include='*.go' --include='*.sql'` → **zero hits**; neither [`public.memberships`](../../apps/core/internal/models/membership.go#L119) nor the tenant-scoped [`tenant.memberships`](../../apps/core/internal/models/tenant_identity.go#L356) carries an evidence column. The intake's **storage home** is therefore a schema decision (database-lead, Go-first), and the intake's **policy** — which requirements, whether the bundle satisfies them, whether it releases — is [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md)'s and [TKT-103f](TKT-103f-requirement-driven-intake-form.md)'s, gated on ADR-038's acceptance. The route is in the route set (it is a client contract) and its **server side is deferred**; the client names it as not-yet-served.

## Prerequisites

- **No live infrastructure is required by any bar in this family.** Every bar is a scoped Go test, a scoped jest run, a `tsc --noEmit`, a `go vet`, or a grep on a file's own bytes.
- **The Core Go stubs are COMMITTED** — `apps/core/internal/grpc/pb/**` is tracked (18 files), reversing the TKT-058 never-commit rule per the 2026-10-07 user directive ([`apps/core/buf.gen.yaml`](../../apps/core/buf.gen.yaml)). The **gateway's** TS stubs are **generated, not committed** ([`apps/gateway/.gitignore:3`](../../apps/gateway/.gitignore#L3) — `src/proto/`), so **no two lanes collide on a generated file**: the proto-owning lane (293b) commits the proto and the Go stubs; the gateway lane (293a) regenerates its own TS stubs locally with `npx nx run gateway:proto-generate` (`buf` + `ts-proto`, both local plugins).
- **`buf`, `protoc`, `protoc-gen-go`, `protoc-gen-go-grpc` are on PATH** (measured 2026-10-22: all four resolve). The codegen commands are `cd apps/core && buf generate --template buf.gen.yaml` and `npx nx run gateway:proto-generate`.
- **The STOP LINE** — if a codegen tool is missing, the lane **records the missing path and stops**; it never hand-writes a `.pb.go`, never hand-edits a generated stub, and never commits a generated gateway stub.

## Plan

1. **The two named open questions are answered** — architect with backend-lead (question #1), backend-lead with architect (question #2). **They gate wave 2's invitation routes only; wave-1 promotion and dispatch are unblocked** (293b R3 precedent: promotion does not itself dispatch implementation). The answers change the shape of wave 2, not wave 1; wave 1's 10 routes proceed without either ruling.
2. **The promotion review-loop (TKT-258) runs on all four tickets** — two read-only lanes, every AC pass bar executed, fix → re-review until ACCEPT, **max 10 passes**. A draft whose bars cannot be run mechanically is not dispatched at all. **This family is `draft` and undispatchable until that loop returns ACCEPT.**
3. **TKT-293b lands** — the proto, the Core service, the availability writers. It is the deepest child (the writers do not exist) and the other two code against its contract.
4. **TKT-293a lands** — the gateway module, the seam, the envelope, the status mapping, the CORS method set.
5. **TKT-293c lands** — the web proxy, the client rewrite, the not-yet-served markers.
6. **Parent-owned composed proof** — the three layers' suites green together (AC13, AC14, AC15), the cross-layer field-name agreement check (AC16, AC17), the deferred-contract check + route-table ≤16 (AC18, AC19).
7. QA gate (template, owner: backend-testing + backend-qa): run each child's **scoped test suite** with `go test -coverprofile` **≥60%** and **`go vet`** clean, then a **team-lead code review graded on the A+…F scale with the A floor** recorded in `## Audit` (per-criterion findings with evidence); record the **B− implementation-detail grade as an additional row** in the same `## Audit`; record all results in `## Audit`.
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Child map

| Child | Scope | Owner | Status | Landing commit SHA |
| --- | --- | --- | --- | --- |
| [TKT-293a](TKT-293a-gateway-provider-journey-transport.md) | The gateway's provider-journey module — the controller, the service, the backend seam + gRPC adapter, the DTOs, the envelope, the status mapping, the CORS method set | backend-dev | draft | — |
| [TKT-293b](TKT-293b-core-provider-journey-grpc-service.md) | Core's `csprng.provider.v1` gRPC service — the proto, the service, the availability write ports' implementations | backend-dev | open | — |
| [TKT-293c](TKT-293c-web-provider-journey-transport.md) | The web's provider-journey transport — the same-origin bearer proxy, the client rewrite, the not-yet-served markers | frontend-dev | draft | — |
| [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) | Deferred contract 16, Core layer — the `SubmitEvidence` RPC on `ProviderJourneyService`, delegating to the TKT-050a seam, state write-through, no `evidence_ref` | backend-dev | draft | — |
| [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) | Deferred contract 16, gateway layer — `POST /api/v1/providers/join/evidence`, no bearer, `{evidence}` DTO, seam + adapter, envelope + status mapping | backend-dev | draft | — |
| [TKT-293f](TKT-293f-web-submit-evidence-transport.md) | Deferred contract 16, web layer — the proxy's no-cookie exception, `submitEvidence` → `{evidence}`, the evidence `NOT_YET_SERVED` marker removed only | frontend-dev | draft | — |

**Sequencing.** 293b lands first (the proto is the contract the other two code against). 293a and 293c are independent of each other and may run in parallel once 293b's proto is merged. Wave 2 (the six deferred routes) is **not** in this family's close bar — each deferred route lands with the ticket that owns its blocker.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-22 | Cut as `TKT-293` with three children (293a gateway, 293b core gRPC service, 293c web transport), all `draft`, at **P1**. | The gap is the largest remaining hole in the provider journey: **16 client contracts, zero servers** — every provider-side page in the app (profile, availability, invite-accept, self-join) is wired to a route that does not exist. The work spans three apps, three languages, and three runtimes (TypeScript/NestJS, Go/gRPC, TypeScript/Next.js), so one ticket would be three close bars. P1 is the README's band for *"a live-path correctness defect — a committed product path returns a wrong answer to a real caller"* (the caller exists today; the answer is a 404/connection error), with no security, data-integrity, or money consequence — the surface is read-mostly, the writes are provider-scoped, and no credential is exposed by the absence. | **P0** (rejected: P0 is "data is exposed, destroyed, or moved incorrectly right now, with no mitigating control standing between it and a real party" — nothing is exposed; the routes are absent, not leaky, and the absent routes fail closed); **P2** (rejected: no landed code can lose or corrupt data — there is no writer at all); **P3** (rejected: P3 is "enabling work on an accepted decision … nothing is currently broken" — the caller exists today and gets a wrong answer today, which is P1's own wording); **one ticket** (rejected: three apps, three runtimes, one close bar); **four tickets** (rejected: a separate "cut the ticket" ticket is bureaucracy — the cut IS this ticket). |
| 2026-10-22 | **The route set is EXACTLY the client's contracts — 16, measured — and the family's rule is symmetric: a route the family registers has a server behind it, and a client contract the family claims to serve maps to a route.** | The cut brief's table listed **17** contracts; measured over every `request<T>(path, {method})` call site in the client, there are **16**. The seventeenth — `GET /provider/availability/overrides/{id}` — **has no client caller**: the client has `createOverride`/`updateOverride`/`deleteOverride` and no `getOverride`, and the overrides are read through `GET /provider/availability`'s `overrides[]`. A route with no client is exactly the "more than the contracts" the rule forbids, and a contract with no route is the gap the family exists to close — so the count is corrected to the measured 16 and the phantom route is **not** registered. | **Register 17 routes including the per-override GET** (rejected: it opens a route no client calls, which the family's own rule forbids, and it would need a server behind it for no consumer); **drop the read of overrides from `GET /provider/availability`** (rejected: that contract IS the client's read path — changing it is a client-contract change this family does not make). |
| 2026-10-22 | **The transport is gRPC, not HTTP-to-Core, and the Core service is NEW (`csprng.provider.v1`).** | The gateway has **no** HTTP-to-Core mechanism: its only outbound `fetch` calls are to OpenBao, there is no `CORE_HTTP_URL`, and every one of its four Core hops is gRPC. Building an HTTP client to Core would be a **second transport policy** in one repo — a new base URL, a new bearer story, a new error-mapping seam — for no capability the gRPC path lacks. The gateway already owns the REST↔gRPC translation duty for four surfaces; this is a fifth, not a new architecture. | **A gateway→core HTTP proxy** (rejected: a second transport policy, a new env var, a new bearer/base-URL story, and no capability gain — plus Core's HTTP surface is GET-only, so the writes would need Core HTTP routes *as well as* gRPC, i.e. two new Core surfaces); **have the web call Core directly** (rejected: ADR-005 — Web never dials Core directly, and the gateway is the only backend origin); **reuse `SemanticRetrieval`** (rejected: it is the search pipeline's contract; a provider-journey write surface in it would couple two unrelated domains and break the pipeline's shape). |
| 2026-10-22 | **The transport/policy boundary is exact, and the transport owns the envelope and the status mapping.** | Every failure mode this family could get wrong is a **transport** failure mode: a wrong status, a wrong code, a lost request id, a dropped bearer. The policy questions — which role an invite binds, whether a membership starts active, whether an evidence bundle satisfies a vertical — are **owned by tickets that already exist** ([TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md), [TKT-103f](TKT-103f-requirement-driven-intake-form.md), [TKT-103g](TKT-103g-vertical-vocabulary-tenancy-input.md)) and are **gated on ADR-038's acceptance**. Letting the transport answer them would put a policy decision in a diff, unowned and unrecorded. | **Let the transport decide the policy where it is cheap** (rejected: an unowned platform-wide decision in a diff is the failure the whole decision-log rule exists to prevent — and ADR-038 is still `draft`); **leave the envelope to the client** (rejected: the client already parses a specific shape and the gateway already owns that shape — a second envelope shape would need a client rewrite and a second mapper); **skip the status mapping and relay Core's codes** (rejected: Core's gRPC codes are not HTTP statuses, and a code with no status is the "silently wrong answer" this family must not ship). |
| 2026-10-22 | **The envelope normalization lands in the GATEWAY's service layer, and Core's divergent HTTP error bodies are simply not on this path.** | The cut brief framed this as *"Core's two divergent HTTP bodies do not match what the client parses"*. Measured, that is true but **not the operative fact**: the family is gRPC, so Core's HTTP bodies (`authError{status,code,error}` at [`middleware.go:104-108`](../../apps/core/internal/server/middleware.go#L104) and the nested `{"error":{…}}` at [`availability_handler.go:204-209`](../../apps/core/internal/server/availability_handler.go#L204)) are **never produced on this route set**. The obligation that DOES bind is: **the gateway never relays a downstream body verbatim** — it normalizes every failure into its own `{code, message, request_id?}` envelope, following the existing `mapError` precedent. A relayed body would make the client read `undefined` and fall back to `'unexpected_error'` — a silently wrong code, which is worse than a wrong status because it is invisible. | **Have Core emit the client's envelope on its HTTP surface** (rejected: the family's Core surface is gRPC — there is no HTTP body to emit, and changing Core's HTTP error shape would break the availability read surface's own consumers); **let the client parse both shapes** (rejected: the client would carry a compatibility branch for a body this family never produces — a second contract to keep alive for no caller); **relay the downstream body with an added `code`** (rejected: still a relayed body — the downstream's wording and any internal detail leak into a user-facing message). |
| 2026-10-22 | **The bearer survives a hard refresh through the SAME-ORIGIN server-side proxy, not through a JS-readable token.** | The client's bearer is an in-memory cache ([`token-store.ts:11-21`](../../apps/web/src/lib/token-store.ts#L11)); a hard refresh clears it, so every authed provider call goes out header-less and the gateway's fail-closed 401 fires. The `csprng_auth_token` cookie is `HttpOnly` and **survives** the refresh — but is invisible to JS by construction. The repo already has the pattern, twice ([`api/discovery/ranked/route.ts`](../../apps/web/src/app/api/discovery/ranked/route.ts), [`api/auth/session/route.ts:116`](../../apps/web/src/app/api/auth/session/route.ts#L116)), and [TKT-115](TKT-115-dashboard-refresh-session.md) already **rejected** making the token JS-readable. The provider journey is the fourth surface that needs it. | **Rehydrate the in-memory cache from an endpoint that returns the token** (rejected: it undoes the HttpOnly property, by TKT-115's own recorded reasoning); **`localStorage` / `sessionStorage`** (rejected: same, and it widens the XSS exposure); **make the gateway accept the cookie directly** (rejected: the gateway is a separate origin, and cookie auth across origins is a CORS-with-credentials change — a larger risk change than a same-origin proxy); **leave the refresh gap and let the page re-login** (rejected: the provider journey's pages are behind a session today; a refresh that logs the provider out of their own availability page is the defect TKT-290a fixed for discovery). |
| 2026-10-22 | **CORS carries PUT and DELETE — and the honest framing is that this is the gateway's POLICY catching up with its own ROUTE SET, not the thing that unblocks this family.** | The cut brief said the CORS gap *"preflight-blocks the profile/availability writes in the dev topology"*. Measured, that is true **for a browser client that calls the gateway directly** — the dev topology is cross-origin (web :3000, gateway :3001) and [`main.ts:54`](../../apps/gateway/src/main.ts#L54) omits PUT and DELETE. But this family's **own** browser traffic goes through the same-origin proxy (the row above), and a server-side fetch is not subject to CORS at all. So the widening is **not** what makes the provider journey work; it is what stops the gateway from serving a method it will not let a browser call. That is still worth landing — the gateway's route set will include PUT and DELETE, and a gateway whose CORS policy omits a method it serves is internally inconsistent — but it is recorded as a **policy-consistency fix**, not as the family's unblocking mechanism. | **Skip the CORS change because the proxy makes it unnecessary** (rejected: the gateway would then serve PUT/DELETE routes that no browser client may call — the inconsistency the change removes; and the web app's own direct calls at `lib/auth/api.ts` and `lib/tenant-journey/api.ts` are cross-origin today, so a future PUT there is blocked); **widen CORS to `*`** (rejected: it discards the origin allowlist for no gain — the widening needed is two method tokens); **add `credentials: true`** (rejected: the gateway's auth travels as a bearer header, never as a cookie — credentials would create a cross-origin credential surface for nothing). |
| 2026-10-22 | **SIX contracts are deferred from wave 1, in THREE groups — not two.** | The cut brief named two deferrals (the three invitation routes, the two profile routes). Measured, a third is forced: **the evidence route has no storage home at all**. The client's own docstring says the backend *"stores the reference (URL-string) in the membership's `evidence_ref` column"* ([`api.ts:374-377`](../../apps/web/src/lib/provider-journey/api.ts#L374)) and **no `evidence_ref` column exists** — `grep -rn "evidence_ref\|EvidenceRef" apps/core --include='*.go' --include='*.sql'` → **zero hits**; neither membership table carries an evidence column, and the policy that would decide the bundle (`policy.RequirementSet`) is [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md)'s and is gated on ADR-038. Shipping a route that accepts a bundle and drops it would be a **lie in the response**, which is worse than the present 404. The two named deferrals keep their measured reasons: the invitation routes need the ceremony ruling + a populable `x-app-slug`; the profile routes need a durable store (no table, no column, a database-lead schema decision). | **Land the evidence route in wave 1 with a shape-only handler** (rejected: it would accept a bundle, store nothing, and answer `membershipId` — a false success; and the intake's own requirement-list validation is 103f's); **land the evidence route and add the column in this family** (rejected: a schema decision in a transport ticket, against the Go-first policy's owner separation — database-lead owns the model + migration); **defer everything except the availability surface** (rejected: the settings routes are in wave 1 — they have a table, a model, and a validator, and dropping them would leave the route set thinner than the client's own contracts require). |
| 2026-10-22 | **The caller's provider row is resolved by the rule `FetchWrappedKeys` already uses — the transport inherits it and invents nothing.** | The availability tables key on `provider_id uuid` and the client never sends a provider id, so the resolution must be server-derived. The tree already carries the rule on a shipped surface: the provider leg is decided from the bearer's forwarded `roles[]` claim, an explicit well-formed id resolves that row, and an **absent** id resolves **only when the tenant holds exactly one `providers` row** — *"never the first row, never an error"* ([`auth_grpc.go:477-540`](../../apps/core/internal/server/auth_grpc.go#L477)). `bookingconfig.Caller.ProviderID` documents the same intent (*"server-derived from the authenticated caller"*, [`bookingconfig/config.go:118-120`](../../apps/core/internal/bookingconfig/config.go#L118)). Reusing it keeps one rule for one concept, and the "never the first row, never an error" clause is a **no-oracle** guarantee this family must not weaken. | **Accept a provider id from the request body or query** (rejected: that is client-asserted ownership — the exact class the `availability.Identity` doc forbids: *"server-derived ownership context for a caller. It is intentionally not accepted from query parameters or request bodies"*); **resolve the tenant's single provider row with no roles check** (rejected: it would let a consumer-role caller in a one-provider tenancy reach the provider's availability); **add a `provider_id` claim to the JWT** (rejected: it is a mint-side change to the auth claim envelope — `authz.Claims` is frozen around `sub`/`tenant_id`/`roles`/`aud`/`iss`/`exp`/`iat`/`kid` ([`authz/claims.go:20-70`](../../apps/core/internal/authz/claims.go#L20)) — a different lane's surface, and the linkage `providers.user_id` is TKT-208b's, not landed). |
| 2026-10-22 | **The deferred contracts are named IN THE WEB CLIENT as not-yet-served, so the gap is visible in code.** | The present failure mode is **silence**: the client calls a route that does not exist, the fetch fails, and the page shows a generic error. A named marker (`NOT_YET_SERVED` + the ticket that owns the blocker) turns an invisible 404 into a visible, greppable fact, and it is what makes the six deferrals auditable instead of forgotten. | **Leave the client calling the missing routes** (rejected: that is the gap this family exists to close, in the one place a reader would look for it); **delete the deferred client methods** (rejected: it removes the contract the pages are written against and hides the work from the backlog); **document the deferral only in the ticket** (rejected: the ticket is not where a developer meets the failure). |
| 2026-10-22 | **The family is `draft` and undispatchable until the TKT-258 promotion pre-flight returns ACCEPT; the two named questions are BLOCKING, not decisions.** | The questions — which ceremony is authoritative, and which audience/slug the onboarding write carries — decide the shape of wave 2, and **no agent may answer them by picking one**. ADR-038 does not decide them, and the ADR-038 family remains gated on ADR-038's acceptance. A draft dispatched without the pre-flight would ship a contract decision made by an implementer, which is the class of defect the pre-flight exists to catch. | **Answer the questions inside this ticket** (rejected: it is not the transport's call, and both questions have named owners); **dispatch wave 1 now and answer the questions later** (rejected: wave 1 is independent of both, so this is *possible* — but the ticket's own close bar is the family's, and the questions are the family's blockers; the Supervisor may dispatch wave 1 early if it chooses, and that choice is recorded in the Plan); **defer the whole family until ADR-038 is accepted** (rejected: wave 1 touches no policy at all — gating ten implementable routes on an unrelated ADR's acceptance would stall the largest gap in the provider journey for nothing). |
| 2026-11-05 | **Cut the deferred evidence contract 16 as its own three-layer family — [TKT-317](TKT-317-core-submit-evidence-rpc.md) (Core `SubmitEvidence` RPC), [TKT-318](TKT-318-gateway-submit-evidence-route.md) (gateway route), [TKT-319](TKT-319-web-submit-evidence-transport.md) (web transport) — all `draft`, at **P3**, as children of this parent.** Numbers 317–319 verified as the next free sequential numbers (`node scripts/gate-ticket-uniqueness.mjs` → PASS before creating; max existing numeric ID 316). The deferred contract is no longer an unnamed route-set row: it has a Core backend slice, a gateway wiring slice, and a web transport slice mirroring 293a/293b/293c, each blocked on the named prerequisites — [TKT-103e](TKT-103e-verification-columns.md) (the six verification columns), [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md) (the intake policy), [ADR-038](../adr/ADR-038-vertical-policy-subject.md) status as recorded in those tickets (`draft`, not `accepted`) — and on the [TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md) promotion review-loop. Each slice consumes the [TKT-050a](TKT-050a-solo-provider-self-join-intake.md) (`done`) seam and re-decides none of its rulings: no `evidence_ref` column, evidence carried as `policy.VerificationState`, no applicant-declared vertical. | The parent's §9 deferral named the blockers but cut no tickets for them, so contract 16 had no owner, no close bar, and no dispatch path — the same unowned-gap shape this parent was itself cut to close for the 16 contracts. P3 because the route is absent and policy-blocked (not a live wrong answer on these slices' surfaces), so it must not outrank landable wave-1 work. | **Leaving contract 16 as a deferred row with no tickets** (rejected: an ownerless contract stays unowned; the parent was cut precisely to end that shape); **folding evidence into 293a/293b/293c** (rejected: those tickets expressly exclude evidence — reopening them would rewrite their scope, and one ticket = one lane, one close bar); **lettered children 293d–293f** (rejected: the cut instruction requires the next free sequential numbers, verified against the uniqueness gate); **P1** (rejected: P1 is a live-path wrong answer with a real caller today; this contract is absent and policy-blocked). |
| 2026-11-05 | Renumbered the deferred evidence slices TKT-317 / TKT-318 / TKT-319 to lettered children TKT-293d (Core SubmitEvidence RPC), TKT-293e (gateway route), TKT-293f (web transport) — supersedes the numbering rationale in the 2026-11-05 cut row above, which is left intact as append-only history | Lettered children share the parent numeric ID per AGENTS.md, following the existing TKT-293a / 293b / 293c pattern, so the evidence family reads as one family under 293; sequential top-level numbers would orphan the family and waste the 317-319 numbers | Keeping sequential numbers TKT-317 / TKT-318 / TKT-319 (rejected: a top-level number misstates the family the slices belong to and orphans them from their parent) |
| 2026-11-05 | **PASS 1 PROMOTION VERDICT — HOLD (both lanes: technical + lifecycle; impl-detail grade C+). Technical blockers B1-B6, lifecycle blockers B1-B8. Fix set P1-P7 below discharges them in one commit; promotion (Status draft → open + index mirror) rides in the same commit per §6.** | Both lanes independently found satisfiability and truth-of-tree defects: stale byte claims (HTTP surface, gRPC census, provider-row rule, CORS line), compound ACs, child-close scope gaps, and stale ADR-038 / TKT-208b facts. C+ is below the B− floor, so the ticket is not promotable until this fix set lands. | Promoting draft as-is (rejected: dispatching on wrong byte claims and compound ACs would commission the wrong service); recording the verdict only in the cache transcript (rejected: verdicts must land in the ticket decision log). |
| 2026-11-05 | **Settled P1 (children + close bar): family close = all six children closed; ACs added for TKT-293d/e/f (closed + SHA recorded, same form as AC1-3); Files touched updated to parent + 293a–f + README seven rows; lifecycle roster updated (293a/c/d/e/f pending as-is, 293b open implementer, 293d/e/f implementers added by domain; the undefined `doc-integrity` role label dropped, `devops-qa (QA)` only); child map 293b status `draft` → `open`.** | The deferred evidence family (293d/e/f) is inside the close bar, so the close bar must name it; 293b is `open` in the tree (header + README), so the parent's child map was false of the tree; the roster must name actual implementers or it is not a lifecycle the gate can check. | Waiver/scope-out for 293d/e/f (rejected: the contract is inside the family, so the close bar must name it); keeping the `doc-integrity` label (rejected: it names no agent that exists). |
| 2026-11-05 | **Settled P2 (blocked-on / plan): superseding — the two open questions scope WAVE 2 ONLY; wave-1 promotion and dispatch are unblocked (293b R3 precedent). ADR-038 corrected to `accepted` since 2026-11-01 (user decision) and TKT-208b / `providers.user_id` corrected to done/landed (migration `000040`) in Risks, Verification, and Background where stale; Plan step 1 re-worded accordingly. Supersedes the cut-time rows that still describe ADR-038 as `draft` and the linkage as not landed.** | Q1/Q2 decide the INVITATION ceremony and slug threading — wave 2's shape — not wave 1's 10 availability/settings routes, which need no policy. ADR-038's acceptance clears the ADR gate for the TKT-103 family (their own implementation gates still stand on their tickets). | Keeping both questions family-blocking (rejected: it stalls 10 implementable routes on two wave-2 policy questions); editing the dated 2026-10-22 rows in place (rejected: decision logs are append-only — a superseding row is the repair). |
| 2026-11-05 | **Settled P3 (provider-row rule): the exactly-one row rule text is replaced by the subject-binding rule (`claims.Subject` → `providers.user_id`; `auth_grpc.go:548` comment, `:550` select, `:491` check) as settled in TKT-293b R2 — in Background and in the Boundary rule.** Supersedes the cut-time rows that describe the resolution as *absent id ⇒ the tenant's single provider row*. | The landed `FetchWrappedKeys` code binds the caller's own row on `claims.Subject == providers.user_id`; the exactly-one gloss was never in the tree. One rule, one concept — the transport inherits the subject-binding, it does not invent or re-decide it. | Keeping the exactly-one gloss (rejected: it is false of the tree and would commission the wrong resolution); editing old decision rows (rejected: append-only). |
| 2026-11-05 | **Settled P4 (proto): Impl §2 conformed to EXTEND `csprng.provider.v1` — `ProviderReadService` exists at `provider.proto:14` and is registered at `server.go:1375`; census corrected to 57 RPCs / 14 services (re-verified by grep 2026-11-05: `grep -rn '^\\s*rpc ' proto/ --include='*.proto' | wc -l` → 57, `grep -rn '^service ' proto/ --include='*.proto' | wc -l` → 14). Supersedes the cut-time *"new service beside the five existing ones (server.go:958-1065)"* and *"36 RPCs / 11 services"* claims.** | The file and service already exist in the tree; a *new* service would fork the provider wire. The census numbers are byte-measurable, so they are re-measured, not re-asserted. | Cutting a new `provider.proto` beside the existing one (rejected: it would duplicate the wire and break the registered service); keeping the cut-time census (rejected: it is false of the tree). |
| 2026-11-05 | **Settled P5 (AC6): re-scoped to wave-1 close — AC18 names the six deferred contracts AS DEFERRED in this ticket's Scope / route table (not a client `NOT_YET_SERVED` marker count), plus AC19 adds the route-table ≤16 bar (`awk` count of the route-table rows = 16, measured 2026-11-05).** | The wave-1 close bar is about THIS ticket's own deferred-set naming; a client marker count would grade 293c's file, not the parent's close. The ≤16 bar is the family's own rule (*no more than the contracts*) made mechanical. | Grading on `NOT_YET_SERVED` ≥6 in the client (rejected: it ties the parent close to a client-file token and is false of the parent's responsibility); letting the route table grow silently (rejected: that re-opens the exact gap of contract 17). |
| 2026-11-05 | **Settled P6 (byte claims): `server.go` registrations `1235–1478` (count 8); HTTP surface cited as `app.Get` `946/947/1112/1176` + `availability_grpc`/`availability_wiring` (every `availability_handler.go` citation deleted); CORS `main.ts:46`. Every other pinned `file:line` in Background/Impl re-verified by grep/sed against HEAD before writing; the global-prefix citation corrected to `main.ts:22-25` on re-verification.** | Each corrected citation was verified with an executed command against HEAD (`sed`/`grep` before writing), not re-asserted — a byte claim that fails `sed` is a HOLD blocker on the technical lane. | Keeping cut-time line numbers that fail the tree (rejected: they are false of the tree and burn a re-review pass); hand-fixing unverified (rejected: verification before writing is the point). |
| 2026-11-05 | **Settled P7 (AC shape): compound ACs split into single-outcome boxes (AC1-3 closed vs SHA → AC1-AC6 pairs; AC4 per-suite → AC13/AC14/AC15; AC5 files vs field greps → AC16/AC17; AC7 per-gate → AC20-AC24); AC4 bars scoped to implementer-created filenames with a positive test-name/count marker; Plan step 7 replaced by the template QA step (scoped suite + coverprofile ≥60% + `go vet` + team-lead code-review A floor in Audit, with the B− impl-detail grade kept as an additional row).** | A compound box ticks when only one branch is true, which is exactly how a family can close on live wrong routes; per-suite / per-gate boxes make each bar run mechanically. The template QA step is the shape the QA-stage review will actually run. | Leaving compound ACs with a prose note (rejected: the bar stays unmechanizable); applying the QA step without the template shape (rejected: the B− detail grade and the A floor grade different things and both must be recorded). |

## Acceptance criteria

- [ ] **AC1 — child [TKT-293a](TKT-293a-gateway-provider-journey-transport.md) is closed.**
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-293a-gateway-provider-journey-transport.md` = 1 → exit 0.
  - **RED today** (measured 2026-10-22): the child's header carries `- **Status:** draft`, so the bar prints **0** and exits **1**.
- [ ] **AC2 — child TKT-293a's landing commit SHA is recorded in this ticket's child map.**
  - Bar: `grep -E '^\| \[TKT-293a\]' docs/tickets/TKT-293-provider-journey-transport.md | grep -cE '[0-9a-f]{40}'` = 1 → exit 0.
  - **RED today**: the child-map row carries `—` in place of a SHA → **0**, exit **1**.
- [ ] **AC3 — child [TKT-293b](TKT-293b-core-provider-journey-grpc-service.md) is closed.**
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-293b-core-provider-journey-grpc-service.md` = 1 → exit 0.
  - **RED today**: the child is `open`, not `done` → **0**, exit **1**.
- [ ] **AC4 — child TKT-293b's landing commit SHA is recorded in this ticket's child map.**
  - Bar: `grep -E '^\| \[TKT-293b\]' docs/tickets/TKT-293-provider-journey-transport.md | grep -cE '[0-9a-f]{40}'` = 1 → exit 0.
  - **RED today**: the child-map row carries `—` → **0**, exit **1**.
- [ ] **AC5 — child [TKT-293c](TKT-293c-web-provider-journey-transport.md) is closed.**
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-293c-web-provider-journey-transport.md` = 1 → exit 0.
  - **RED today**: the child is `draft` → **0**, exit **1**.
- [ ] **AC6 — child TKT-293c's landing commit SHA is recorded in this ticket's child map.**
  - Bar: `grep -E '^\| \[TKT-293c\]' docs/tickets/TKT-293-provider-journey-transport.md | grep -cE '[0-9a-f]{40}'` = 1 → exit 0.
  - **RED today**: the child-map row carries `—` → **0**, exit **1**.
- [ ] **AC7 — child [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) is closed.**
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-293d-core-submit-evidence-rpc.md` = 1 → exit 0.
  - **RED today**: the child is `draft` → **0**, exit **1**.
- [ ] **AC8 — child TKT-293d's landing commit SHA is recorded in this ticket's child map.**
  - Bar: `grep -E '^\| \[TKT-293d\]' docs/tickets/TKT-293-provider-journey-transport.md | grep -cE '[0-9a-f]{40}'` = 1 → exit 0.
  - **RED today**: the child-map row carries `—` → **0**, exit **1**.
- [ ] **AC9 — child [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) is closed.**
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-293e-gateway-submit-evidence-route.md` = 1 → exit 0.
  - **RED today**: the child is `draft` → **0**, exit **1**.
- [ ] **AC10 — child TKT-293e's landing commit SHA is recorded in this ticket's child map.**
  - Bar: `grep -E '^\| \[TKT-293e\]' docs/tickets/TKT-293-provider-journey-transport.md | grep -cE '[0-9a-f]{40}'` = 1 → exit 0.
  - **RED today**: the child-map row carries `—` → **0**, exit **1**.
- [ ] **AC11 — child [TKT-293f](TKT-293f-web-submit-evidence-transport.md) is closed.**
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-293f-web-submit-evidence-transport.md` = 1 → exit 0.
  - **RED today**: the child is `draft` → **0**, exit **1**.
- [ ] **AC12 — child TKT-293f's landing commit SHA is recorded in this ticket's child map.**
  - Bar: `grep -E '^\| \[TKT-293f\]' docs/tickets/TKT-293-provider-journey-transport.md | grep -cE '[0-9a-f]{40}'` = 1 → exit 0.
  - **RED today**: the child-map row carries `—` → **0**, exit **1**.
- [ ] **AC13 — the gateway's provider-journey suite is green on the committed tree.**
  - Bar: `npx nx run gateway:test -- --testPathPatterns=provider-journey --silent` → exit 0, with the provider-journey spec files present (implementer-created filenames, positive count marker in the jest summary).
  - **RED today** (measured 2026-10-22, real output): exit **1**, `Pattern: provider-journey - 0 matches`.
- [ ] **AC14 — the web's provider-journey suite is green on the committed tree.**
  - Bar: `npx nx run @csprng/web:test -- --testPathPatterns='lib/provider-journey|api/provider-journey' --silent` → exit 0, with the web spec files present (implementer-created filenames, positive count marker).
  - **RED today** (measured 2026-10-22): exit **1**, `No tests found, exiting with code 1`.
- [ ] **AC15 — the Core provider-journey suite is green on the committed tree.**
  - Bar: `(cd apps/core && go test ./internal/providerjourney/ -count=1)` → exit 0.
  - **RED today** (measured 2026-10-22): exit **1**, `# ./internal/providerjourney … directory not found`.
- [ ] **AC16 — the two wave-1 files exist.**
  - Bar: `test -f apps/gateway/src/provider-journey/dto.ts && test -f apps/core/internal/providerjourney/service.go` → exit 0.
  - **RED today** (measured 2026-10-22): neither file exists → exit non-zero.
- [ ] **AC17 — the three layers agree on the EXACT wave-1 field names (`slot_duration_minutes`, `day_of_week`, `buffer_minutes`).**
  - Bar: `grep -c 'slot_duration_minutes' apps/gateway/src/provider-journey/dto.ts` ≥ 1; `grep -c 'day_of_week' apps/gateway/src/provider-journey/dto.ts` ≥ 1; `grep -c 'buffer_minutes' apps/gateway/src/provider-journey/dto.ts` ≥ 1; `grep -c 'slot_duration_minutes' apps/core/internal/providerjourney/service.go` ≥ 1; `grep -c 'day_of_week' apps/core/internal/providerjourney/service.go` ≥ 1; `grep -c 'slot_duration_minutes' apps/web/src/lib/provider-journey/api.ts` ≥ 1 → exit 0.
  - **RED today**: the gateway and core files do not exist; the web half (`slot_duration_minutes` in `api.ts`) is already green.
- [ ] **AC18 — the six deferred contracts are NAMED as deferred in this ticket's Scope / route table (not a client marker count).**
  - Bar: `awk '/^### 1\. The route set/,/^### 2\./' docs/tickets/TKT-293-provider-journey-transport.md | grep -c '\*\*deferred\*\*'` = 6 → exit 0.
  - **GREEN today** (measured 2026-11-05): the wave-2 rows (invitations ×3, profile ×2, evidence ×1) each carry `**deferred**` → **6**, exit **0**; the bar stays on this ticket's deferred-set naming, not on any `NOT_YET_SERVED` count in the client.
- [ ] **AC19 — the route table carries no route outside the 16 client contracts (≤16).**
  - Bar: `awk '/^### 1\. The route set/,/^### 2\./' docs/tickets/TKT-293-provider-journey-transport.md | grep -cE '^\| [12] \|'` = 16 (assert ≤16) → exit 0.
  - **GREEN today** (measured 2026-11-05): **16**, exit **0** — wave 1 (10) + wave 2 (6); `GET /provider/availability/overrides/{id}` is correctly absent (no client caller, see the Decision log).
- [ ] **AC20 — the doc-integrity gate is green on the committed tree.**
  - Bar: `node scripts/gate-doc-integrity.mjs` → exit 0.
- [ ] **AC21 — the ticket-uniqueness gate is green.**
  - Bar: `node scripts/gate-ticket-uniqueness.mjs` → exit 0.
- [ ] **AC22 — the ticket-scope-clarity gate is green.**
  - Bar: `node scripts/gate-ticket-scope-clarity.mjs` → exit 0.
- [ ] **AC23 — the session-stamp-order gate is green.**
  - Bar: `node scripts/gate-session-stamp-order.mjs` → exit 0.
- [ ] **AC24 — the session-stamp-future gate is green.**
  - Bar: `node scripts/gate-session-stamp-future.mjs` → exit 0.
- [ ] **AC25 — this ticket's `Status` is `done`, with the children's commit SHAs and the QA + doc-integrity rows cited in `## Audit`.**
  - Bar: `grep -c 'Status:\*\* done' docs/tickets/TKT-293-provider-journey-transport.md` = 1 → exit 0.
  - **RED today**: the header carries `- **Status:** open` → **0**, exit **1**.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

**The cut-time RED evidence — every AC bar above was executed on 2026-10-22, against this tree:**

```bash
# AC4 — the composed proof (all three legs red, for the right reason)
npx nx run gateway:test -- --testPathPatterns=provider-journey --silent
→ exit 1;  "Pattern: provider-journey - 0 matches"  (56 files checked, 10 testMatch matches)

npx nx run @csprng/web:test -- --testPathPatterns=lib/provider-journey --silent
→ exit 1;  "No tests found, exiting with code 1"  "Pattern: lib/provider-journey - 0 matches"

npx nx run @csprng/web:test -- --testPathPatterns=api/provider-journey --silent
→ exit 1;  "No tests found, exiting with code 1"  "Pattern: api/provider-journey - 0 matches"

(cd apps/core && go test ./internal/providerjourney/ -count=1)
→ exit 1;  "# ./internal/providerjourney"  "stat …/apps/core/internal/providerjourney: directory not found"

# AC5 — the three wave-1 files
test -f apps/gateway/src/provider-journey/dto.ts ; echo $?
→ exit 1  (no such file)
test -f apps/core/internal/providerjourney/service.go ; echo $?
→ exit 1  (no such file)
grep -c 'slot_duration_minutes' apps/web/src/lib/provider-journey/api.ts
→ exit 0, output 1   (the web half is already green — the bar is red on the two missing files)

# AC6 — the deferred markers
grep -c 'NOT_YET_SERVED' apps/web/src/lib/provider-journey/api.ts
→ exit 1, output 0

# AC1/AC2/AC3/AC8 — the statuses
grep -c 'Status:\*\* done' docs/tickets/TKT-293a-gateway-provider-journey-transport.md
→ exit 1, output 0
```

**The measurements behind the surface map and the transport facts** (each is reproducible with the command in its citation):

```bash
# the 16 contracts, extracted from the client's own call sites
python3 - <<'EOF'
import re
src = open('apps/web/src/lib/provider-journey/api.ts').read()
pat = re.compile(r"request(?:<[^>]*>)?\(\s*[`']([^`']+)[`']\s*,?\s*\{?\s*method:\s*'(\w+)'", re.S)
hits = pat.findall(src); print(len(hits))
for p, m in hits: print(f"  {m:6} {p}")
EOF
→ 16

# no server serves any of them
grep -rn "'provider\|\"provider\|/provider/\|/providers/\|join/evidence" apps/gateway/src --include='*.ts' \
  | grep -v '\.spec\.ts' | grep -v '/proto/'
→ apps/gateway/src/discovery/discovery.controller.ts:122:  @Get('providers')      (the dev-only stub, a different route family)

# the gateway's only outbound HTTP is OpenBao; there is no CORE_HTTP_URL
grep -rn "fetch(\|axios" apps/gateway/src --include='*.ts' | grep -v spec
→ apps/gateway/src/openbao/openbao-vault-agent.service.ts:53,78,109,125,141
grep -rn "CORE_HTTP_URL" apps/gateway/src
→ (no hits)

# Core's HTTP surface is GET-only
grep -rnE "\.(Get|Post|Put|Patch|Delete)\(" apps/core/internal/server/ --include='*.go' | grep -v _test
→ server.go:667,668,833,899 (all .Get) and availability_handler.go:31,35,36,39 (all .Get) — no .Post/.Put/.Patch/.Delete

# no availability or profile RPC in any proto
grep -rn "^\s*rpc " proto/ --include='*.proto'
→ 36 RPCs across 11 services; the only availability-named ones are
  search.proto:41 FilterByAvailability and search.proto:46 StoreEmbeddings

# the availability write surface has no writer
grep -n "func (s \*BunStore)" apps/core/internal/availability/bun_store.go
→ ResolveProvider, LoadSchedule, LoadScheduleWithCaller, loadScheduleTx, ReadBlock,
  ReadBlockWithCaller, readBlockTx, ReadOverride, ReadOverrideWithCaller, readOverrideTx, withTenant
  — no Insert / Update / Delete
grep -rn "ValidateBlock\|ValidateAvailabilityBlock\|CheckWriteScope" apps/core --include='*.go' | grep -v _test
→ validation.go:285 / :316 / :338 — the definitions only; zero non-test callers

# no durable profile store, and no provider_profile table
grep -rn "ProfileStore\|InMemoryProfileStore" apps/core --include='*.go' | grep -v _test
→ authz/profile.go only (the seam + the in-memory implementation)
grep -rn "provider_profile" apps/core --include='*.go' --include='*.sql'
→ (no hits)

# the invitation ceremony has no caller, and DeclineInvite is a no-op
grep -rn "AcceptInvite\|DeclineInvite" apps/core --include='*.go' | grep -v _test
→ tenant_invite.go:133 (AcceptInvite), tenant_invite.go:286 (DeclineInvite) — the definitions only

# no peer populates the enrollment metadata
grep -rn "x-enroll-audience\|x-app-slug\|x-invite-token\|x-idempotency-key" apps/gateway apps/web
→ (no hits)

# the evidence column the client's docstring names does not exist
grep -rn "evidence_ref\|EvidenceRef" apps/core --include='*.go' --include='*.sql'
→ (no hits)

# the provider row is not derivable from the bearer today
grep -rn "AvailabilityIdentityResolver" apps/core --include='*.go' | grep -v _test
→ server.go:280 (the field) and availability_wiring.go:110 (the read) — nobody SETS it
grep -rn "func .*Resolve(ctx context.Context, kid, sub string)" apps/core --include='*.go' | grep -v _test
→ availability/ports.go:226 (MapIdentityResolver — the hermetic map) only
grep -n "CREATE TABLE IF NOT EXISTS tenant_template.providers" -A 9 apps/core/migrations/000001_init.up.sql
→ (2026-10-22 cut-time: NO user_id — superseded 2026-11-05; migration 000040_party_row_linkage.up.sql:86 adds `tenant_template.providers.user_id`; re-verified: `grep -n user_id apps/core/migrations/000040_party_row_linkage.up.sql` → 000040 adds `consumers.user_id` / `providers.user_id`)
```

## Files touched (TKT-293)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-293-provider-journey-transport.md` | The parent ticket — the surface map, the evidence, the scope map, the decision log, the deferred-contract list, the two named open questions, the family's close bar | (filled at close, with the 40-char SHAs) |
| `docs/tickets/TKT-293a-gateway-provider-journey-transport.md` | The gateway child ticket | (filled at close, with the 40-char SHAs) |
| `docs/tickets/TKT-293b-core-provider-journey-grpc-service.md` | The Core child ticket | (filled at close, with the 40-char SHAs) |
| `docs/tickets/TKT-293c-web-provider-journey-transport.md` | The web child ticket | (filled at close, with the 40-char SHAs) |
| `docs/tickets/TKT-293d-core-submit-evidence-rpc.md` | The deferred-evidence Core child ticket | (filled at close, with the 40-char SHAs) |
| `docs/tickets/TKT-293e-gateway-submit-evidence-route.md` | The deferred-evidence gateway child ticket | (filled at close, with the 40-char SHAs) |
| `docs/tickets/TKT-293f-web-submit-evidence-transport.md` | The deferred-evidence web child ticket | (filled at close, with the 40-char SHAs) |
| `docs/tickets/README.md` | The seven index rows for the family (parent + 293a–f) | (filled at close, with the 40-char SHAs) |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (QA rows in gate order: test → static → doc integrity → close) | | | |

## Risks / open questions

- **OPEN QUESTION #1 — BLOCKING (wave 2 only). Which invite ceremony is authoritative: `authz.Enroll`'s `org_provider` branch, or `authz.AcceptInvite`?** The two are **not wired to each other** and both are unreachable from an HTTP route today. `authz.Enroll` ([`authz/enrollment.go:1137-1158`](../../apps/core/internal/authz/enrollment.go#L1137)) reaches the org path only when the request carries `x-enroll-audience` + `x-invite-token`; it requires a token (`:1141-1144`), resolves the channel via `ResolveTenantChannel(ctx, deps.Tenants, req.AppSlug)` (`:1154`), **deliberately leaves the role ZERO** (`:1146-1153`, the invite row is the only authority for the role) and **skips the approval hook** (`:1190`). `authz.AcceptInvite` ([`authz/tenant_invite.go:133-238`](../../apps/core/internal/authz/tenant_invite.go#L133)) has its own two-branch logic (tenant-bound `:168-195`, B1 first-admin `:197-237`) and its own `EnrollmentDeps`; it has **zero non-test callers** and is **not** reachable from `Enroll`. **The transport must not pick one**: the accept route's server behaviour IS the answer, and the answer decides whether the route calls `Enroll`'s org branch, calls `AcceptInvite`, or calls both in sequence. **Owner: architect with backend-lead.** A third option the ruling must consider explicitly: `DeclineInvite` is a **no-op** today ([`:286-299`](../../apps/core/internal/authz/tenant_invite.go#L286) — it validates and returns `nil`), so the decline route must either reach a real decline or say honestly that it declines nothing.
- **OPEN QUESTION #2 — BLOCKING (wave 2 only). Which audience and slug does the onboarding write carry, and how is `x-app-slug` threaded?** `x-app-slug` is **required** for `org_provider` and `consumer` (both call `ResolveTenantChannel(ctx, deps.Tenants, req.AppSlug)`), and **production refuses the `CSPRNG_DEFAULT_APP_SLUG` fallback** ([`enrollment_wiring.go:114-121`](../../apps/core/internal/server/enrollment_wiring.go#L114): *"it is a single-app development convenience and it is refused here rather than silently routing credentials into one tenant. Unset it and thread x-app-slug per request"*). The options the ruling must choose between: (a) the gateway threads `x-app-slug` per request from the route's own tenant context; (b) the gateway resolves the slug from the caller's tenant and threads the resolved value; (c) a different mechanism that does not use the metadata key at all. **Owner: backend-lead with architect.** The transport's part is fixed either way: it owns the propagation of the key and never synthesises a value the ruling has not authorised.
- **The durable provider-profile store does not exist, and it is a database-lead schema decision.** No `provider_profile` table, no `bio`/`avatar_url`/`service_types` columns on `models.Provider` (which has `DisplayName` only), and the only `ProfileStore` implementation is in-memory. The 2026-10-14 TKT-050 decision row already recorded the choice (*"pending the Go-first migration decision"*), so the deferral is **recorded policy**, not an oversight. **Owner: database-lead, with backend-lead.** Until it lands, the two profile routes are deferred and the client names them as not-yet-served.
- **The evidence route's storage home does not exist.** The client's docstring names `evidence_ref`; no such column exists on either membership table. **Owner: database-lead** (the column, the model, the migration under the Go-first chain), with **backend-lead** for whether the intake's bundle is a typed key/value map (as [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) rules) or a URL reference (as the client's docstring says). The two descriptions disagree, and the disagreement is worth settling before the column is written.
- **The caller's provider row is not derivable from the bearer today.** The availability tables key on `provider_id uuid`; the JWT carries no provider claim ([`authz/claims.go`](../../apps/core/internal/authz/claims.go#L20) — `sub`/`tenant_id`/`roles`/`aud`/`iss`/`exp`/`iat`/`kid`), `tenant_template.providers` carries **`user_id`** (TKT-208b, migration `000040` — supersedes the cut-time *"no `user_id` column"* claim; see the Verification census below), and the only `IdentityResolver` implementation is the hermetic `MapIdentityResolver` — production's `AvailabilityIdentityResolver` is **nil**. **The family inherits the subject-binding rule** (`claims.Subject` → `providers.user_id`, per TKT-293b R2) so the rule is one rule for one concept — and the *linkage* (a provider row pointing at a caller) is **TKT-208b**'s, which is **done/landed** (migration `000040` adds `providers.user_id`). **Owner: backend-lead with architect**, and it is named as a dependency in [TKT-293b](TKT-293b-core-provider-journey-grpc-service.md)'s Risks.
- **The catalogue route is gated on TKT-103g, and the family does not implement the policy behind it.** [TKT-103g:226](TKT-103g-vertical-vocabulary-tenancy-input.md#L226) says the route is the transport's and the handler is that slice's. The route is therefore registered by this family when TKT-103g's handler lands; until then the route has no server, so it is **not** in the route set. **Owner: TKT-103g's lane (backend-auth + database-lead).**
- **TKT-103d / TKT-103e / TKT-103f remain gated on their own landing, and this family does not unblock them.** The transport gives them a route to land on; it does not decide the policy they carry. ADR-038 is **`accepted` since 2026-11-01** (user decision, revision round 15 — `Status: accepted` at `docs/adr/ADR-038-vertical-policy-subject.md`); supersedes the cut-time *"ADR-038 is `draft`"* claim — the ADR gate is cleared, but the TKT-103 family's own implementation gates stand on their own tickets.
- **The workspace is dirty with other lanes' work; stage only owned files** (path-scoped `git add`, never a swept index). Four files are this family's: the three child tickets and the index — the parent ticket is the file the cut commit writes.
- **Two doc-drift items found while cutting, neither in this family's scope.** (1) [`apps/core/Makefile:10`](../../apps/core/Makefile#L10) says the Go stubs are *"per-runtime-local and gitignored (TKT-058)"*, but `apps/core/internal/grpc/pb/**` is **committed** (18 tracked files) per the 2026-10-07 user directive recorded in [`apps/core/buf.gen.yaml`](../../apps/core/buf.gen.yaml) — the Makefile's comment is stale and will mislead the 293b implementer. (2) The `grep` the cut brief quoted for the proto (`grep -rn "availability\|provider" proto/ --include='*.proto'`) returns **many** hits beyond the two named RPCs — comments, `provider_id` fields and `Slug availability` prose — so the *form* of that measurement is wrong even though its **conclusion** (no availability or profile RPC exists in any proto) is right and was re-measured here over every `rpc` declaration.
- **Deferred contract 16 now has owners — [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) (Core), [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) (gateway), [TKT-293f](TKT-293f-web-submit-evidence-transport.md) (web), all `draft` at P3** — cut 2026-11-05 (see the Decision-log row of that date). The contract stays deferred until the named prerequisites land: [TKT-103e](TKT-103e-verification-columns.md)'s six verification columns, [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) / [TKT-103f](TKT-103f-requirement-driven-intake-form.md)'s intake policy, [ADR-038](../adr/ADR-038-vertical-policy-subject.md) `accepted` (the user's decision), and the [TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md) promotion review-loop on each of the three slices. Until then the route has no server and the client's `NOT_YET_SERVED` marker for evidence stays.
