<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-293i — GET intake transport (web proxy → gateway → Core read + marker removal) (child of TKT-293)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, backend
- **Status:** open
- **Parent:** [TKT-293](TKT-293-provider-journey-transport.md) (provider-journey transport)
- **Depends on:** [TKT-293f](TKT-293f-web-submit-evidence-transport.md) (the web proxy no-cookie/no-bearer exception pattern this ticket mirrors for GET; its POST marker removal is done); [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) (the gateway `POST /api/v1/providers/join/evidence` route and controller pattern the GET route mirrors); [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) (the Core `SubmitEvidence` RPC and its Engine/Resolve construction); [TKT-103f](TKT-103f-requirement-driven-intake-form.md) (the landed client contract `fetchIntakeRequirements` / `IntakeResponse`); [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) (the intake policy: `AssessIntake` / `ValidateEvidence` at `apps/core/internal/policy/intake.go`)
- **Blocked on:** none at HEAD — [TKT-293f](TKT-293f-web-submit-evidence-transport.md), [TKT-293e](TKT-293e-gateway-submit-evidence-route.md), [TKT-293d](TKT-293d-core-submit-evidence-rpc.md), [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md) and [TKT-103f](TKT-103f-requirement-driven-intake-form.md) are all `done` (README index verified 2026-11-07); the **promotion review-loop** ([TKT-258](TKT-258-draft-ticket-preflight-agent-clause.md)) — this ticket passed pre-flight and is now `open` for dispatch
- **Blocks:** [TKT-293](TKT-293-provider-journey-transport.md) provider-join intake render (the parent stays `open`; the join page cannot render live requirements until this child lands)
- **Refs:** [TKT-293h](TKT-293h-submit-evidence-response-shape-e2e.md) (the POST response-shape converter; its `vertical`/`requirements` are empty and do not depend on the GET); [TKT-293g](TKT-293g-core-submit-evidence-pjdeps-wiring.md) (Core `pjDeps` wiring + interceptor no-bearer fix — the POST chain's live-infra owner, cited by number, not edited by this ticket)
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** frontend-doc (author/cutter); frontend-dev (implementer, pending); backend-dev (Core read + gateway route, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); backend-qa (QA, pending); frontend-lead (closer, pending); backend-lead (closer, pending)
- **Created:** 2026-11-07
- **Linked sessions:** `docs/sessions/2026-11-07.md`

## Goal

Serve `fetchIntakeRequirements` live end to end — web GET → same-origin proxy (no-cookie / no-bearer exception mirroring TKT-293f's POST exception) → gateway `GET /api/v1/providers/join/evidence` → Core read returning the `IntakeResponse` wire fields — so the `provider/join` page renders the live requirement list on mount without a session cookie, and the `NOT_YET_SERVED` marker on `fetchIntakeRequirements` (`apps/web/src/lib/provider-journey/api.ts:426`) is removed as earned.

## Background / context

- **The page fails before it can render.** `apps/web/src/app/provider/join/page.tsx:23` calls `fetchIntakeRequirements()` in `useEffect` on mount; that call is the client's `request<IntakeResponse>(INTAKE_PATH, { method: 'GET' })` (`apps/web/src/lib/provider-journey/api.ts:428-430`, `INTAKE_PATH = '/providers/join/evidence'` at `api.ts:406`). Today the proxy's cookie gate answers 401 `invalid_or_expired` ("Authentication failed") for the cookieless caller, so `intake` stays `null`, `requirements` stays `[]`, and no live requirement field is ever rendered. The form's `requirements.map(...)` only matters once the GET returns.
- **The GET is unserved at HEAD, by construction.** [TKT-103f](TKT-103f-requirement-driven-intake-form.md) landed the client contract only — the endpoint does not exist and its bars were mocked-client. [TKT-293f](TKT-293f-web-submit-evidence-transport.md) deliberately removed only the POST marker and kept the GET marker. [TKT-293h](TKT-293h-submit-evidence-response-shape-e2e.md) names this as a future ticket and does not serve it. Verified by grep at cut (2026-11-07): no gateway GET route exists — `apps/gateway/src/provider-journey/provider-join-evidence.controller.ts:38` registers only `@Post('providers/join/evidence')`; and no intake-requirements RPC exists in the proto — `proto/csprng/provider/v1/provider.proto:73-101` registers `ProviderJourneyService` RPCs (availability + `SubmitEvidence` at `:101`) with no `GetIntakeRequirements`/`IntakeRequirements` message. The policy package owns `AssessIntake` / `ValidateEvidence` at `apps/core/internal/policy/intake.go` (via [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md), `done`), but no handler calls `AssessIntake` for a read.
- **The POST chain is done and untouched.** [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) (Core `SubmitEvidence` RPC), [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) (gateway POST route) and [TKT-293f](TKT-293f-web-submit-evidence-transport.md) (web proxy POST no-cookie exception) are all `done`. This ticket mirrors the POST exception's shape for GET; it does not modify the POST path, the POST marker (already removed), or the conversion [TKT-293h](TKT-293h-submit-evidence-response-shape-e2e.md) owns.
- **The tenancy problem is real and must be decided, not elided.** `SubmitEvidence` (`apps/core/internal/providerjourney/evidence.go:55-90`) resolves the requirement list from the interceptor tenancy: `authz.TenantContextFrom(ctx)` → `TenantID` → `policy.OverrideKey{TenantID: tenantID, Vertical: policy.DefaultVertical}` → `Engine.Resolve(...)`. The GET caller has no session, so there is no interceptor tenancy and no JWT `TenantID`. A GET read therefore cannot reuse the POST's tenancy construction — §Implementation details pins the actual construction, and §Risks records the oracle exposure that construction creates.

## Scope

- In scope:
  - The web proxy GET no-cookie/no-bearer exception: `apps/web/src/app/api/provider-journey/[...path]/route.ts` — a `GET /providers/join/evidence` exception mirroring [TKT-293f](TKT-293f-web-submit-evidence-transport.md)'s POST exception, bypassing **both** early gates (cookie 401 and deferred-path 404) for that exact path+method and forwarding with no `Authorization` header regardless of cookie presence (§Implementation details pins placement).
  - The gateway GET route: `apps/gateway/src/provider-journey/` — a `@Get('providers/join/evidence')` handler on the same `v1` controller surface as the POST route, delegating to `ProviderJourneyService` for a Core read and returning the `IntakeResponse` wire fields (§Implementation details pins the DTO/route shape).
  - The Core read: `apps/core/internal/providerjourney/` + `proto/csprng/provider/v1/provider.proto` — a new `GetIntakeRequirements` RPC whose handler resolves the requirement list without an interceptor tenancy and returns the wire fields the client parses (§Implementation details pins the construction). Proto regeneration included.
  - Removal of the `NOT_YET_SERVED` marker on `fetchIntakeRequirements` only (`api.ts:426`), replaced by a comment naming this ticket; the marker count drops from 6 to exactly 5 and no other marker changes.
  - Stub tests for the proxy exception, the gateway route, and the Core read (scoped jest + Go unit tests, mirroring the 293e/293f test posture).

- Out of scope / non-goals:
  - **The POST submit chain** — [TKT-293d](TKT-293d-core-submit-evidence-rpc.md) / [TKT-293e](TKT-293e-gateway-submit-evidence-route.md) / [TKT-293f](TKT-293f-web-submit-evidence-transport.md), all `done`. This ticket touches no POST path, no POST handler, and no POST marker.
  - **The POST response-shape conversion** — [TKT-293h](TKT-293h-submit-evidence-response-shape-e2e.md)'s slice. The gateway's POST `{membership_id}` and the client's POST `IntakeResponse` conversion stay 293h's; this ticket's `IntakeResponse` is the wire shape the *GET* returns (vertical, requirements, missing, attached), and 293h's converter carries empty `vertical`/`requirements` by design — no dependency, no shared code.
  - **Any policy decision** — which keys are required, whether a bundle satisfies them, assessor semantics. The GET returns the resolved list; it never narrows it, never evaluates evidence, and never calls `ValidateEvidence`/`SubmitEvidence`/`BeginReview`.
  - **A tenant-bound authenticated GET variant** — no session-carrying read of a caller's own tenancy override. Out of scope by the tenancy decision (§Decision log): the unauthenticated endpoint serves the platform-default list, and a tenancy-personalized read would need auth this ticket deliberately does not introduce.

### Boundary rule for every interface this ticket consumes

| Interface | This ticket's half | The owning ticket's half |
| --------- | ------------------ | ------------------------ |
| The web client `fetchIntakeRequirements` + `IntakeResponse` ([TKT-103f](TKT-103f-requirement-driven-intake-form.md), `api.ts:414/428`) | drives the landed GET unchanged through the proxy; removes only the `fetchIntakeRequirements` marker (`api.ts:426`); the interface shape and the page are consumed as fixed, with the exception added server-side | 103f owns the `IntakeResponse` shape, the requirement-driven form, and the page; this ticket changes neither |
| The same-origin proxy ([TKT-293f](TKT-293f-web-submit-evidence-transport.md), `route.ts`) | adds the GET exception for exactly `GET providers/join/evidence`, bypassing both gates and forwarding no bearer; the POST exception and all other paths stay byte-identical | 293f owns the proxy and the POST exception; this ticket does not modify the POST leg or re-key it |
| The gateway `ProviderJoinEvidenceController` + `ProviderJourneyService` ([TKT-293e](TKT-293e-gateway-submit-evidence-route.md)) | adds the `@Get` handler and the `getIntakeRequirements` service method; the POST handler, `SubmitEvidenceRequest/Response` DTOs, and `mapError` envelope stay 293e's | 293e owns the POST route and DTOs; this ticket adds the GET half only, following its controller/service pattern |
| The Core `ProviderJourneyService` RPCs + policy engine ([TKT-293d](TKT-293d-core-submit-evidence-rpc.md) / [TKT-103d](TKT-103d-non-regulated-entry-vertical-resolution.md)) | adds the `GetIntakeRequirements` RPC and a read-only handler that resolves via `Engine.Resolve` with a zero `TenantID`; `SubmitEvidence` and its validator stay 293d's; `AssessIntake`/`ValidateEvidence` stay 103d's pure policy | 293d owns `SubmitEvidence` and its state machine; 103d owns the policy package; this ticket adds a read that touches none of their writes |
| The proto `ProviderJourneyService` (`provider.proto:73-101`) | appends `GetIntakeRequirements` + its request/response messages; no existing RPC or message changes | the shared proto file; this ticket's append is additive |

## Prerequisites

- **Live infrastructure (exact):** the dev stack serving **gateway `:3001`** (`GET /api/v1/providers/join/evidence`, this ticket) and **Core gRPC** behind it, with the database venue Core needs, reached over the repo's Tilt/dev topology (web `:3000`, gateway `:3001` per the [TKT-293](TKT-293-provider-journey-transport.md) parent's transport facts). **Who provisions it:** the dev-stack operator — **not** this ticket; this ticket provisions no venue inline. Venue is asserted before use (probe the ports), never assumed.
- **The proto toolchain** (`buf generate` / the repo's `proto` make target) for regenerating `apps/core/internal/grpc/pb/csprng/provider/v1/` and the gateway's gRPC client stubs after the `GetIntakeRequirements` addition.
- **The web app's jest setup** (`@csprng/web:test`), the gateway's jest setup, and `npx tsc --noEmit -p apps/web` for the stub bars.
- **The STOP LINE:** if the live endpoints are unreachable, or the proto regeneration toolchain is unavailable, the lane **records the missing path and stops**. Stub-only evidence (scoped jest / Go unit green with no live call) does **not** close this ticket — the live AC is a close bar, not an optional extra.

## Implementation details

### 1. The proxy GET exception (frontend-dev, this ticket's web slice)

- **Owner and location (pinned):** `apps/web/src/app/api/provider-journey/[...path]/route.ts`, in the shared `forward` handler — the same place [TKT-293f](TKT-293f-web-submit-evidence-transport.md)'s POST exception lives.
- **Placement (pinned):** the exception check runs **before BOTH gates**, named explicitly: (1) the cookie gate (`token.length === 0` → 401 `invalid_or_expired`), and (2) the deferred-path gate (`isDeferredPath(clientPath)` → 404 `not_yet_served`). Compute `isIntakeGet = method === 'GET' && clientPath === EVIDENCE_PATH` (reusing the existing `EVIDENCE_POST_PATH` constant's path value — rename or alias it to a shared `EVIDENCE_PATH` so one constant names the path for both methods). When `isIntakeGet` holds: skip the cookie read for auth purposes (no 401 when absent), skip the `isDeferredPath` 404, and forward with **no `Authorization` header even if a cookie exists** (the GET's auth is `none`, exactly as the POST's; attaching a bearer would assert an authority the contract does not carry). Forward `x-request-id` (generated if absent) as today; return the gateway's status and body unchanged.
- **Every other path** (including `POST providers/join/evidence` and all wave-1 paths): byte-identical to current behaviour. The POST exception's keying (`method === 'POST'`) stays exactly as 293f landed it.
- **Keying discipline:** exact path + method, server-side. No client-set header, no query param, no cookie presence test may select the exception — a caller-asserted "anonymous" flag would let any caller opt an authed path out of auth.

### 2. The gateway GET route (backend-dev, this ticket's backend slice)

- **Owner and location (pinned):** `apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` (same `v1` controller as the POST route, so the served path is `/api/v1/providers/join/evidence` under the gateway's global `api` prefix) + `apps/gateway/src/provider-journey/dto.ts` (new DTOs) + `apps/gateway/src/provider-journey/provider-journey.service.ts` (new `getIntakeRequirements` method).
- **Route shape (pinned):** `@Get('providers/join/evidence')` with `@HttpCode(200)`. Auth: none, mirroring the POST — no bearer required, none verified, the `Authorization` header never consulted as authority; the forwarded context carries `bearerToken: undefined` so the adapter omits `authorization` metadata entirely. `x-request-id` resolved (`headers['x-request-id']?.trim() || randomUUID()`) and forwarded as gRPC metadata `x-request-id`, the existing controllers' rule. Thin-controller discipline: resolve request context, delegate to `ProviderJourneyService.getIntakeRequirements`; on failure the landed `mapError` envelope applies (no route-local table); a missing backend is 503 `upstream_unavailable`.
- **Wire DTO (pinned, snake_case REST matching `IntakeResponse`):**
  ```ts
  interface GetIntakeRequirementsResponse {
    vertical: string;
    requirements: Array<{ key: string; label: string; expires: boolean }>;
    missing: string[];
    attached: boolean;
  }
  ```
  The gateway forwards the Core response's fields verbatim (converting the generated proto field names to snake_case where the adapter already does so, e.g. `membershipId` → `membership_id` on the POST DTO) and never inspects, renames, or filters the requirement keys; extra top-level keys are never introduced. No request body on GET.
- **What is deliberately not done:** no query params on the GET (no `vertical`, `industry`, or `tenant_id` from the caller — the applicant names nothing; tenancy is the §3 construction's problem, not the caller's), no gateway-side policy, no second error parser.

### 3. The Core read (backend-dev, this ticket's Core slice)

- **Proto addition (pinned, append-only):** in `proto/csprng/provider/v1/provider.proto`, append to `ProviderJourneyService`:
  ```proto
  rpc GetIntakeRequirements(GetIntakeRequirementsRequest) returns (GetIntakeRequirementsResponse);
  ```
  with:
  ```proto
  message GetIntakeRequirementsRequest {
    // No caller-supplied tenancy or vertical: the read resolves the
    // platform-default set server-side (this ticket's §3 construction).
  }
  message EvidenceRequirement {
    string key = 1;
    string label = 2;
    bool expires = 3;
  }
  message GetIntakeRequirementsResponse {
    // The IntakeResponse wire fields, proto snake_case.
    string vertical = 1;
    repeated EvidenceRequirement requirements = 2;
    repeated string missing = 3;
    bool attached = 4;
  }
  ```
  No existing RPC or message is modified. Regenerate the Go stubs (`apps/core/internal/grpc/pb/csprng/provider/v1/`) and the gateway client stubs in the same commit.
- **Handler construction (pinned, not open):** a new read-only handler in `apps/core/internal/providerjourney/` (e.g. `intake.go`), `GetIntakeRequirements(ctx, req)`, which:
- **Handler imports (pinned):** `github.com/google/uuid` (already vendored: used at `apps/core/internal/providerjourney/evidence.go:22` and `bun_verification.go:11`), plus `policy` and codes/status.
  1. Resolves the set via the landed engine: `set, _ := s.deps.Engine.Resolve(policy.OverrideKey{TenantID: uuid.Nil, Vertical: policy.DefaultVertical}, "")` — a zero `TenantID` means **no tenant override applies**, so the set is the platform default for `DefaultVertical` (`general`). The `Resolve` bool (override-hit signal) is consumed the same way `SubmitEvidence` consumes it (`evidence.go:84-86`): false still carries a fully resolved set, so the set is used either way.
  2. Builds the response from `policy.AssessIntake(true, set, nil)` — the **attached** branch, with no evidence map — and maps `IntakeResult{Vertical, Requirements, Missing, Attached}` onto the proto fields. `Missing` for an unassessed read is the full required key list; `Attached` is `true` (the read is the platform-default onboarding state, not a provider's membership state — the comment must say so, because the two distributions are distinguishable by `Attached` and a future reader must not read this `true` as "the caller is attached").
  3. Fails closed: nil `s.deps.Engine` → `UNAVAILABLE` (`"intake unavailable"`), never an empty list rendered as an exemption; an empty resolved list is returned verbatim (it is the truthful default for that vertical), never fabricated.
- **Tenancy decision (explicit, recorded — see §Decision log):** the GET's tenancy source is **the platform default, resolved from a zero `TenantID` and `policy.DefaultVertical`**. The page is unauthenticated, so the requirement list must be derivable without a session; JWT tenancy is **not** the source (no token exists on this call), and no caller-supplied tenancy is accepted (an anonymous caller naming a tenancy would be an oracle over other tenancies' overrides — §Risks). The consequence: per-tenant `OverrideKey` overrides are **not** reflected on the anonymous GET. That is the stated limitation, not a bug this ticket hides: a tenant-honouring GET requires an authenticated caller and is out of scope.
- **Interceptor posture:** `GetIntakeRequirements` is **not** added to the JWT tenant interceptor's enforced set (`apps/core/internal/server/jwt_tenant_interceptor.go:177-179` lists `SubmitEvidence` only). The handler reads no tenancy from context, so adding it to the enforced set would deny every anonymous call — the exact 401 the page hits today — and the POST's service-identity exemption (`ServiceIdentityIssuers`, 293g) is not extended to this RPC. If any future RPC needs tenancy, that is a separate decision.
- **What is deliberately not done:** no evidence validation (`ValidateEvidence` is not called), no state transition (`SubmitEvidence`/`BeginReview` untouched), no `OpenTenant` handle, no verification store read, no tenant override read.

### 4. The marker removal (frontend-dev, with the proxy exception)

- `NOT_YET_SERVED` count goes from 6 to exactly 5. The removed marker is the one on `fetchIntakeRequirements` (`api.ts:426`); it is replaced by a comment naming this ticket (`TKT-293i`) and the landed Core read / gateway route behind it. The other five markers (wave-2, `api.ts:191/197/207/219/225`) stay byte-identical. The bar counts the marker on `fetchIntakeRequirements` only — never the POST marker 293f already removed.

### 5. Tests

- `TestProxyIntakeGetNeedsNoCookie` — `GET …/providers/join/evidence` with no cookie reaches the upstream (no 401, no 404 `not_yet_served`), with no `Authorization` header.
- `TestProxyIntakeGetForwardsRequestId` — the `x-request-id` reaches the upstream and the gateway body returns unchanged.
- `TestProxyAuthedPathsStill401WithoutCookie` — a wave-1 path with no cookie still returns 401 `invalid_or_expired` (the GET exception did not leak).
- `TestProxyEvidencePostNeedsNoCookie` — the POST exception still holds (no regression on 293f's leg); regression guard — already green at HEAD (landed at `route.spec.ts:326`).
- `TestIntakeMarkerRemovedOthersKept` — `NOT_YET_SERVED` count is exactly 5 after this ticket, no marker remains on `fetchIntakeRequirements`, and the five wave-2 markers are untouched.
- `TestGatewayIntakeGetRouteExists` — `GET /providers/join/evidence` on the gateway returns 200 with the four wire fields; a POST-shaped body check is not needed.
- `TestCoreGetIntakeRequirementsDefaultSet` — with a fake Engine seeded with a default set, the handler returns the `IntakeResponse` wire fields for that set and `Attached == true`.
- `TestCoreGetIntakeRequirementsNilEngine` — with a nil Engine, the handler fails closed with `UNAVAILABLE` (`"intake unavailable"`), never an empty list.

## Plan

1. Implement the proxy GET exception (§1) with its stub tests; remove the `fetchIntakeRequirements` marker (§4); run the scoped web jest suite and `npx tsc --noEmit -p apps/web`.
2. Append the `GetIntakeRequirements` RPC to `provider.proto`, regenerate Go + gateway stubs, and implement the Core read handler (§3) with its Go unit test; verify `SubmitEvidence` and its paths are untouched (no diff outside the new handler + proto + generated stubs).
3. Implement the gateway `@Get` route, `GetIntakeRequirementsResponse` DTO, and `getIntakeRequirements` service method (§2) with its scoped jest test.
4. Run the live e2e probe (AC10) against the running stack: `GET http://localhost:3000/api/provider-journey/providers/join/evidence` (or the gateway directly) with no cookie; paste the exact command output.
5. QA gate (owner: frontend-testing + backend-testing + frontend-qa + backend-qa + team leads): run the ticket's scoped suites with coverage (web jest `lib/provider-journey|api/provider-journey`, gateway jest `provider-journey`, Go `(cd apps/core && go test ./internal/providerjourney/... -coverprofile=coverage.out)` + `go tool cover -func=coverage.out`; all Go commands run with cwd `apps/core`), `npx tsc --noEmit -p apps/web`, `(cd apps/core && go vet ./...)`, eslint on the touched paths, then **have the team leads perform the code review** — seven criteria (A–G), `A` floor, grade + per-criterion findings recorded in `## Audit`.
6. Lead close-out (owner: frontend-lead + backend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-07 | Cut as `TKT-293i`, a lettered child of `TKT-293`, at P3, `draft`, with parent `TKT-293` staying `open`. | Lettered children share the parent numeric ID (AGENTS.md, the TKT-293a–h pattern), so the GET-transport slice reads as the same family as the POST slices it completes. P3 matches the 293d/e/f/g/h siblings: enabling work on an accepted-but-unserved contract — nothing is broken at the stub level, but the join page cannot render live requirements in production today. Next free letter after `h` is `i`; never reuse 327/328 or another family number. | Keeping any sequential top-level number (rejected: orphans the slice from `TKT-293`); P1 (rejected: no live wrong answer on a reachable path — the unserved GET fails closed, it does not silently serve wrong data); folding the GET into [TKT-293h](TKT-293h-submit-evidence-response-shape-e2e.md) (rejected: one ticket = one lane, one close bar — 293h's converter carries empty `vertical`/`requirements` and demonstrably does not depend on the GET, so the GET is a separate close bar); reopening [TKT-103f](TKT-103f-requirement-driven-intake-form.md) (rejected: it is `done` — the client contract is landed and this ticket serves it, not rewrites it). |
| 2026-11-07 | **Tenancy decision (explicit): the unauthenticated GET resolves the platform-default requirement set from a zero `TenantID` + `policy.DefaultVertical`; JWT tenancy and caller-supplied tenancy are both rejected.** | The page is unauthenticated, so the list must be derivable without a session. `Engine.Resolve(OverrideKey{TenantID: uuid.Nil, Vertical: DefaultVertical}, "")` yields the default set for `general` with no override applied — the same server-selected vertical `SubmitEvidence` uses (`evidence.go:84-86`) — and `policy.DefaultVertical` is by design a non-empty-list vertical (ADR-038 onboarding-default rule, `vertical.go` const comment), so the read cannot silently return an empty list. A caller-supplied tenancy would let an anonymous caller enumerate other tenancies' overrides (policy oracle, §Risks); JWT tenancy has no token to read on this call and demanding one re-creates the 401 the page hits today. | JWT tenancy with an optional bearer (rejected: the normal caller has no cookie — the GET would 401 exactly as today, and an optional-bearer read that ignores the bearer is indistinguishable from no auth); caller-supplied `tenant_id` query param (rejected: anonymous oracle over tenancy overrides — the override store becomes enumerable without auth); returning one hardcoded list in the gateway (rejected: bypasses the policy engine and drifts from the catalogue); a 401/404 "login to see requirements" (rejected: the join page's whole audience is unauthenticated — that is the 050a no-token intake). |
| 2026-11-07 | **Core read is a new `GetIntakeRequirements` RPC built on `policy.AssessIntake(true, set, nil)`, not a reuse of `SubmitEvidence` and not a direct `Engine.Resolve` passthrough.** | `AssessIntake` (103d, `done`) is the landed constructor of the `IntakeResult{Vertical, Requirements, Missing, Attached}` shape the client parses; reusing it keeps one definition of the response shape. The `attached=true` branch with `nil` evidence returns the full required list as `Missing` and performs no validation, which is exactly the read's semantics. The handler adds only the tenancy-free construction (§3) in front of it. | Reusing `SubmitEvidence` (rejected: it validates evidence, advances state, and writes — a read must do none of those); a direct `Resolve` passthrough (rejected: duplicates the `IntakeResult` construction 103d already owns); leaving the read as a policy query with no RPC (rejected: the gateway needs a gRPC method to call — there is no other Core surface the GET can reach). |
| 2026-11-07 | **The GET RPC is not added to the JWT tenant interceptor's enforced set, and the 293g service-identity exemption is not extended to it.** | The handler reads tenancy from nobody — it constructs a zero-`TenantID` resolve — so the interceptor's tenancy attach is both unneeded and harmful: enforcing the method would deny every anonymous call with `Unauthenticated`, re-creating the page's 401. The require-auth posture for reads of other people's data does not apply to a platform-public catalogue read. | Enforcing it with the service-identity exemption (rejected: needs a service JWT the anonymous page does not have — same 401 by another name); enforcing it with an allow-anonymous flag (rejected: a new interceptor mode for one read — bespoke machinery where a non-enforced read is the same shape). |
| 2026-11-07 | **The marker-removal bar counts `fetchIntakeRequirements` only (6 → 5); the POST marker is 293f's and is never counted or touched.** | The two intake markers were 103f-owned (`api.ts:426` GET, `:433` POST); 293f removed the POST one and the count is now 6 (five wave-2 + the GET). Counting the file total alone would let a lane remove a wave-2 marker to "pass"; scoping the bar to the GET function + the total makes the removal auditable and keeps the wave-2 deferrals honest. | A bare total-count bar (rejected: a wave-2 marker removal would satisfy it silently); a bar that also re-asserts the POST marker's absence (rejected: re-litigating 293f's done close bar inside this ticket). |
| 2026-11-07 | The live e2e proof is this ticket's **own close bar** (AC10), in the key-independent form: `GET` with no cookie → 200 + the four wire fields, not a 200 on a specific tenancy's list. | The deliverable is "the join page renders live requirements without a session" — a provider-agnostic, key-independent claim. Asserting a specific list would tie the bar to live-tenant data the ticket cannot pin (unmechanizable at promotion); asserting the wire shape on a cookieless call distinguishes "served" from "unwired" (unwired answers 401/404/503) deterministically. A 200 with a non-empty `requirements` list on the default vertical is stronger evidence and is recorded when available, but the AC bar is the shape. | A specific-list bar (rejected: depends on live default-set contents the ticket cannot pin — fails pre-flight); a bare "not 401" bar (rejected: a bare negative is not a pass bar — the 200 + wire-shape assertion is exact). |
| 2026-11-07 | **Commit hygiene (2026-11-07): the `5b62dbe7` commit swept two foreign items — the sibling [TKT-293j](TKT-293j-gateway-service-identity-presentation.md) row's 1-line README hunk (via lint-staged's restage at commit time) and, in the same commit, the sibling's untracked `TKT-293j-*.md` file. The file is returned to its lane by `53683ae0` (worktree copy intact, now untracked); the README row stays in `5b62dbe7` (removing it would require rewriting a non-HEAD commit, forbidden by the concurrency protocol — the row content is verified correct, gate L2 PASS). Recorded here so the 293j lane finds its row by attribution:** | The restage mechanism is not an alias for explicit pathspec staging; a lane must verify the `--stat` of its own commit and undo foreign items it swept, recording the sweep in its own ticket. | Leaving the row in place without a record (rejected: silent misattribution is how a lane later discovers its row "in history but not in any commit of its own"). |
| 2026-11-07 | **Fix pass 1 verdict — PROMOTION HOLD (both lanes: technical HOLD, impl-detail grade C+; lifecycle HOLD); fix set discharged in one commit `docs(tickets): fix TKT-293i pass-1 HOLD` under `Refs: TKT-293i`, Status stays `draft`.** | Both lanes held on mechanical defects (compound AC3/AC5, unmechanical AC4/AC5 presence bars, false REDs on AC5/AC12 and the POST test name, wrong-cwd Go paths on AC7/AC8/AC11 and Plan step 5, missing parent map for 293i, unpinned proto message). Each is fixed by the merged fix set above and verified against HEAD by execution (grep counts, route.spec.ts landed names, gate exit 0); regression guards (AC3b/AC5b/AC6/AC11/AC12) are green at HEAD by design and labelled as such, including the AC11 Plan step-5 go vet cwd fix and the Files-touched rows. | **Promoting draft as-is** (rejected: compound and unmechanical bars fail pre-flight, C+ is below the B- floor); **weakening any bar to green** (rejected: pre-flight requires the deliverable-absent RED bars to stay RED until implementation). |
| 2026-11-07 | **Promotion verdict (2026-11-07): pass 1 HOLD (technical grade C+, lifecycle HOLD), pass 2 ACCEPT both (technical grade A-, lifecycle ACCEPT); Status flipped draft to open in this commit. Fix SHA 3bab75e9663c27dcbd68a627d3e16955baf96b94.** | Pass 2 re-review after the fix set landed in 3bab75e9663c27dcbd68a627d3e16955baf96b94 returned ACCEPT from both lanes, clearing the draft pre-flight bar, so the ticket is promoted to open for dispatch. Doc-integrity gate run before commit: exit 0, REGRESSION=0. | Keeping Status draft (rejected: pass 2 ACCEPT discharges the promotion loop and the ticket is dispatchable); promoting on pass 1 alone (rejected: C+ is below the B- floor and both lanes held). |

## Acceptance criteria

- [ ] **AC1 — the gateway serves the GET route.** Bar: `grep -c "@Get('providers/join/evidence')" apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` → exit 0, output ≥ 1.
- [ ] **AC2 — the proto carries the `GetIntakeRequirements` RPC.** Bar: `grep -c 'rpc GetIntakeRequirements' proto/csprng/provider/v1/provider.proto` → exit 0, output = 1.
- [ ] **AC3a — the gateway GET route is added on the existing controller.** Bar: `grep -c "@Get('providers/join/evidence')" apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` → exit 0, output ≥ 1. **RED at HEAD:** exit 1, output 0 (only the POST at `provider-join-evidence.controller.ts:38` exists).
- [ ] **AC3b — the POST route is untouched.** Bar: `grep -c "@Post('providers/join/evidence')" apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` → exit 0, output = 1. **GREEN at HEAD — regression guard** (the POST at `:38` is landed by TKT-293e and must survive this ticket byte-identical).
- [ ] **AC4 — the proxy GET exception bypasses the cookie gate.** Bar: `npx nx run @csprng/web:test -- --testPathPatterns='api/provider-journey' 2>&1 | grep -c 'TestProxyIntakeGetNeedsNoCookie'` → exit 0, output ≥ 1. **RED at HEAD:** the test name is absent (`route.spec.ts` carries no `TestProxyIntakeGet*` test) and a cookieless GET is answered 401 `invalid_or_expired`.
- [ ] **AC5a — the proxy GET exception forwards no bearer and echoes `x-request-id`.** Bar: `npx nx run @csprng/web:test -- --testPathPatterns='api/provider-journey' 2>&1 | grep -c 'TestProxyIntakeGetForwardsRequestId'` → exit 0, output ≥ 1. **RED at HEAD:** the test name is absent; a cookieless `GET /providers/join/evidence` answers 401 `invalid_or_expired` (the cookie gate at `route.ts:133` fires before the deferred-path gate at `:139`).
- [ ] **AC5b — authed paths still 401 without a cookie.** Bar: `npx nx run @csprng/web:test -- --testPathPatterns='api/provider-journey' 2>&1 | grep -c 'TestProxyAuthedPathsStill401WithoutCookie'` → exit 0, output ≥ 1. **GREEN at HEAD — regression guard** (landed at `route.spec.ts:378`; the GET exception must not leak onto authed paths).
- [ ] **AC6 — the POST leg is unregressed.** Bar: `npx nx run @csprng/web:test -- --testPathPatterns='api/provider-journey' 2>&1 | grep -c 'TestProxyEvidencePostNeedsNoCookie'` → exit 0, output ≥ 1. **GREEN at HEAD — regression guard** (the POST exception is landed and green; the landed test is `TestProxyEvidencePostNeedsNoCookie` at `route.spec.ts:326`).
- [ ] **AC7 — the Core read returns the `IntakeResponse` wire fields for the default set.** Bar: `(cd apps/core && go test ./internal/providerjourney/ -v -run TestCoreGetIntakeRequirementsDefaultSet -count=1) 2>&1 | grep -c '=== RUN TestCoreGetIntakeRequirementsDefaultSet'` → exit 0, output ≥ 1. **RED at HEAD:** no `GetIntakeRequirements` handler exists in `apps/core/internal/providerjourney/` (only the `SubmitEvidence` handler at `evidence.go`), so the run targets no tests and the presence grep prints 0.
- [ ] **AC8 — the Core read fails closed on a nil Engine, never as an empty list.** Bar: `(cd apps/core && go test ./internal/providerjourney/ -v -run TestCoreGetIntakeRequirementsNilEngine -count=1) 2>&1 | grep -c '=== RUN TestCoreGetIntakeRequirementsNilEngine'` → exit 0, output ≥ 1. **RED at HEAD:** no nil-Engine read path or test exists.
- [ ] **AC9 — the GET marker is removed, the others kept.** Bar: `grep -c 'NOT_YET_SERVED' apps/web/src/lib/provider-journey/api.ts` → exit 0, output = 5; `sed -n '426p' apps/web/src/lib/provider-journey/api.ts` → exit 0, output contains no `NOT_YET_SERVED`; `grep -n 'NOT_YET_SERVED' apps/web/src/lib/provider-journey/api.ts` → exit 0, exactly lines 191, 197, 207, 219, 225. **RED at HEAD:** the count is 6 with the GET marker present at `api.ts:426`.
- [ ] **AC10 — the live chain serves a cookieless GET with the four wire fields.** Bar: `curl -s -o tmp/tkt293i-get.json -w '%{http_code}' http://localhost:3000/api/provider-journey/providers/join/evidence` → exit 0, output `200`, and `tmp/tkt293i-get.json` parses as JSON with the keys `vertical`, `requirements`, `missing`, `attached` (e.g. `python3 -c "import json; d=json.load(open('tmp/tkt293i-get.json')); print(sorted(d))"` → `['attached', 'missing', 'requirements', 'vertical']`). **RED at HEAD:** the call answers 401 `invalid_or_expired` (cookie gate) or 404 `not_yet_served` (deferred-path gate) — the page's exact failure today; a live 200 with a non-empty `requirements` list is stronger evidence and is recorded when available, but is not the bar.
- [ ] **AC11 — types and vet are clean.** Bar: `npx tsc --noEmit -p apps/web` → exit 0; `(cd apps/core && go vet ./internal/providerjourney/...)` → exit 0. **GREEN at HEAD — regression guard** (the clean tree passes both legs; the deliverable-absent RED is carried by AC1–AC10).
- [ ] **AC12 — the doc-integrity gate is green.** Bar: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `REGRESSION=0`. **GREEN at HEAD — post-edit guard** (the draft file and its index row both exist; executed this pass → PASS with `REGRESSION=0`. The earlier claim that neither existed is deleted as false of HEAD.)

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

<Commands run and their evidence, e.g. `npx nx run @csprng/web:test` — output summary.>

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-07 | frontend-doc | Cut: `docs/tickets/TKT-293i-provider-join-intake-get-transport.md` + `docs/tickets/README.md` row | draft filed, lettered child of TKT-293, P3 |
| 2026-11-07 | Supervisor | Promotion verdict: pass 1 HOLD (technical C+, lifecycle HOLD), pass 2 ACCEPT both (technical A-, lifecycle ACCEPT); fix SHA `3bab75e9663c27dcbd68a627d3e16955baf96b94`; Status draft to open | dispatchable; doc-integrity gate exit 0, REGRESSION=0 |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-293i)

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-293i-provider-join-intake-get-transport.md` | Draft ticket cut (this file) | <SHA / `Refs: TKT-293i`> |
| `docs/tickets/README.md` | Index row for TKT-293i adjacent to TKT-293h | <SHA / `Refs: TKT-293i`> |
| `apps/web/src/app/api/provider-journey/[...path]/route.ts` | The GET no-cookie/no-bearer exception (bypasses both gates, forwards no Authorization) | <SHA / `Refs: TKT-293i`> |
| `apps/web/src/app/api/provider-journey/[...path]/route.spec.ts` | `TestProxyIntakeGetNeedsNoCookie`, `TestProxyIntakeGetForwardsRequestId` | <SHA / `Refs: TKT-293i`> |
| `apps/web/src/lib/provider-journey/api.ts` | Remove the `fetchIntakeRequirements` marker (`api.ts:426`) only | <SHA / `Refs: TKT-293i`> |
| `apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` | `@Get('providers/join/evidence')` handler | <SHA / `Refs: TKT-293i`> |
| `apps/gateway/src/provider-journey/dto.ts` | `GetIntakeRequirementsResponse` DTO | <SHA / `Refs: TKT-293i`> |
| `apps/gateway/src/provider-journey/provider-journey.service.ts` | `getIntakeRequirements` method | <SHA / `Refs: TKT-293i`> |
| `apps/gateway/src/provider-journey/provider-journey.service.spec.ts` | Gateway GET route stub tests | <SHA / `Refs: TKT-293i`> |
| `proto/csprng/provider/v1/provider.proto` | `GetIntakeRequirements` RPC + pinned `EvidenceRequirement` message | <SHA / `Refs: TKT-293i`> |
| `apps/core/internal/grpc/pb/csprng/provider/v1/` | Regenerated Go stubs (gateway TS stubs regenerated locally, not committed) | <SHA / `Refs: TKT-293i`> |
| `apps/core/internal/providerjourney/intake.go` | New read-only handler (uuid import) | <SHA / `Refs: TKT-293i`> |
| `apps/core/internal/providerjourney/intake_test.go` | `TestCoreGetIntakeRequirementsDefaultSet`, `TestCoreGetIntakeRequirementsNilEngine` | <SHA / `Refs: TKT-293i`> |

## Risks / open questions

- **Tenancy on the unauthenticated GET.** The §3 decision serves the **platform-default** set (zero `TenantID` + `DefaultVertical`); per-tenant overrides are not reflected. If a tenancy's override tightens or relaxes its list, the anonymous page shows the default list while the POST validates against the tenant's — a provider could see fields the POST then calls surplus, or miss fields the POST demands. Mitigation recorded: the consequence is bounded to UX friction (the POST's `missing` is rendered, per the page's `res.missing` read), never to a silent policy bypass; a tenant-honouring GET requires an authenticated caller and is a separate, future decision — not this ticket's scope to smuggle in.
- **Policy oracle on listing requirements for an anonymous caller.** A cookieless GET that returns the requirement list lets anyone enumerate which keys the platform demands — a probe of the platform's regulated set. Mitigations pinned: the list returned is the **public catalogue default** (the shipped named lists at `apps/core/internal/policy/vertical.go` are already in the repo), the response carries no per-key regulated/unregulated distinction beyond the list itself, and error paths fail generically (nil Engine → `UNAVAILABLE "intake unavailable"`, never a message naming which keys exist or don't). Per [TKT-103f](TKT-103f-requirement-driven-intake-form.md)'s free-text decision — the form thinks in free-text fields keyed by requirement key, with no regulated-keys vocabulary in the client — the GET response must not introduce a regulated-keys field, a "this key is regulated" flag, or any client-visible distinction between keys. If the platform later decides even the default list is non-public, the mitigation is to gate the GET behind auth (a new decision, not this ticket).
- **Default-vertical drift.** If `DefaultVertical` or the catalogue changes, the anonymous GET changes with it — by design (it resolves, it does not pin). No AC asserts a specific list, so a catalogue change never breaks this ticket's bars; it does change what every new provider sees, which is the policy package's to govern (103d/103g).
- **The 293g live-infra dependency.** The live AC10 needs the running dev stack; if `pjDeps` wiring (293g) is what keeps Core reachable for the POST, the GET read's nil-Engine posture is independent (it needs only `Engine`), but a stack whose Core cannot boot at all fails AC10 regardless. The STOP LINE covers this: record and stop, never improvise a venue.
- **No schema change.** This ticket adds no table, column, or RLS policy (`docs/architecture/migration-policy.md` §0 out-of-scope: the diff touches no `models/`/`migrations/` path); the proto addition is generated-code, not schema. If an implementer finds a schema need, that is a separate ticket under the Go-first policy, not an inline addition.
