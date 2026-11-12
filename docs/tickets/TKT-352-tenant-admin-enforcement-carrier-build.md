<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: ADR-041 Tier-1 enforcement carrier — parent

- **Type:** feature
- **Priority:** P1
- **Tags:** backend, frontend, security
- **Status:** open
- **Responsible agent:** architect
- **Agents (lifecycle):** architect (author/cutter, 2026-11-12); backend-lead (implementer, 352a/352b); (pending) frontend-lead (implementer, 352c); (pending) backend-testing (testing); (pending) security (QA static); (pending) backend-lead (closer); (pending) architect (updater)
- **Created:** 2026-11-12
- **Linked sessions:** `docs/sessions/2026-11-12.md`
- **Linked ADR:** [ADR-041 — Tenant-admin journey transport](../adr/ADR-041-tenant-admin-journey-transport.md), `Status: accepted` (2026-11-12 user instruction).
- **Linked tickets:** TKT-328 (gate ticket; holds the ADR acceptance trail), TKT-316a (dispatch-gated on this carrier), TKT-351 (interim page; correct until this lands), TKT-350, TKT-330 (superseded), TKT-352a, TKT-352b, TKT-352c (this parent's children — see `## Child map`).

## Title

Tenant-admin journey enforcement carrier (ADR-041): ops predicate split + session binding, core assertion verifier, admin client contract, D13 carrier — one sprint, parent-tracked.

## Goal

An invited `b2.org_admin` or `b2.org_member` on a valid tenant session calls the tenant-admin REST surface and receives the real response end-to-end on the dev venue: `GET /v1/tenants/ggwp` returns 200 with the tenant detail, the landing at `/settings/tenant?slug=ggwp` renders live data, the carrier enforces ADR-041's tenant-authority rule (session-bound assertion + membership check) at core, per the ADR's `D3`/`D4`/`D13` pins. The close bar of this parent is verified end-to-end venue evidence — which is the gating scenario for the ADR's own "journey proceeds smoothly" acceptance criterion (at HEAD: `POST /accept` 200 → `GET /v1/tenants/ggwp` 401 `MapError(invalid_or_expired)`).

## Background / context

ADR-041 (`Status: accepted` 2026-11-12) pins the carrier: tenant-admin operations after accept ride ops → core gRPC only; core confirms the authenticated identity belongs to the addressed tenant before any domain operation. At HEAD no such path exists (`journey_grpc.go:270-288` — journey RPCs authorize `ValidateBootstrapCredential` only). The ADR pins three Deferred rows blocking every tenant-admin build slice including TKT-316a: the ops predicates-split (origin+family), the structured-`tenant_id` session entry + slug↔tenant compare, and the core-half journey-RPC authorization path. D13 additionally retired the accept-ceremony gateway dependency (`/api/v1/auth/enroll`) — the enroll ceremony moves to ops as a thin OPAQUE relay, one network leg (`startRegistration` only; WASM finish stays client-local). The user's 2026-11-11/12 rulings (recorded in the ADR's Review record) consolidate Tier 1 into one numbered carrier with a lettered-child decomposition (see `docs/tickets/TEMPLATE.md` "New features split into TWO child axes: (2) SCOPED children").

TKT-351 is the interim honest page — the sibling UI artifact this carrier retires as obsolete to the circuit once the acceptance path is retaken to the real page. It is correct and stays put.

## Scope

- In scope — **tracks the children**; this parent owns the close bar and the verification:
  - `TKT-352a` — ops predicates-split, session binding, slug compare, the `MapError` envelope, the enroll relay. Lane: backend (ops).
  - `TKT-352b` — core-side assertion validator + membership check. Lane: backend (core).
  - `TKT-352c` — admin client contract (auto-minting keys, outbound request id, bearer quarantine, `isUnauthorized` recovery affordance) and the D13 client splice + `next.config.js` cut. Lane: frontend.
- Out of scope / non-goals:
  - Durable session/audit/rate-limit persistence (Deferred; own tickets).
  - `TKT-316a` build (sits on this carrier's shoulders); no page-family edits outside `(c)`.
  - Payment/credentialing/integrations/D10/D11 — unchanged Deferred.
  - `apps/web` edits.

## Child map

| ID | Scope | Lane | Close bar | Status | Landing SHA |
| --- | --- | --- | --- | --- | --- |
| [TKT-352a](TKT-352a-tenant-admin-ops-enforcement-seam.md) | Ops: predicates split, session binding + slug compare, `MapError`, denial-path audit, enroll-relay | backend (ops) | xunit green: `BootstrapOriginScopedTests.*`, `TenantJourneyContract.GetSlug_BoundSessionMismatch_404` (or its shipped equivalent), `OpaqueRelay`, `EnrollRelay` cases | `draft` | — |
| [TKT-352b](TKT-352b-core-assertion-auth.md) | Core: `ValidateTenantSession` + membership check + `journeySession` path preference | backend (core) | xunit green: membership/assertion/mint/denial matrix | `draft` | — |
| [TKT-352c](TKT-352c-admin-client-contract.md) | Admin client contract: Idempotency-Key on every state-changing method, outbound request-id, bearer quarantine, `isUnauthorized`-aware recovery, D13 splice + `admin-surface-never-calls-gateway` test | frontend | jest green: `tenant-admin-calls-never-send-authorization`, `tenant-admin-retries-reuse-idempotency-key`, `admin-surface-never-calls-gateway` | `done` | see 352c close-out |
| [TKT-352d](TKT-352d-ops-enroll-wire-gateway-parity.md) | Ops enroll relay wire reconciliation — gateway-parity JSON envelope + base64url decode; base64url JSON response; fixes the 352a-vs-352c contract contradiction proven at the venue (503 `Grpc.Core.RpcException Unauthenticated`) | backend (ops) | `dotnet test apps/ops` green (rewritten + new parity cases); venue replay filed under this parent's `## Verification`; full QA review (wire format); SHA 7bb27d2f | `done` | — |
| [TKT-352e](TKT-352e-core-assertion-composition-wiring.md) | Core composition-root wiring — production registers JourneyGRPCServer with the four TenantAssertion* seams (tenantDir / enrollWire.BlindIndex / BunMembershipRepository via guarded type-assert / BunTenantIdentityStore) | backend (core) | `go build ./cmd/core` exit 0; `go test ./internal/server -count=1` — no new failures; venue replay `GET /v1/tenants/ggwp` → 200 TenantDetail; full QA review (tenant-isolation wiring) | `draft` | — |

## Goal (close bar for this parent)

The dev venue hands an invited-and-accepted `b2.org_admin` a working surface: `GET /v1/tenants/{slug}` returns 200 + tenant detail rendered live at `/settings/tenant?slug=ggwp` (Playwright evidence: network log, screenshot, no 401s on journey endpoints after accept). Byte-stability proven: mismatched `{slug}` → byte-identical generic 404 body. The ADR-041 D3/D4 pins pass their client-side test suite. Gates: `dotnet test`, `npx jest`, `npx tsc --noEmit`, `npx eslint <touched>`, `node scripts/gate-doc-integrity.mjs` exits 0, `node scripts/gate-adr-review-integrity.mjs` exits 0.

## Acceptance criteria

- [ ] AC1 — `TKT-352a` is `done` and its close bar is green on the venue (xunit suite, targeted cases logged in `## Verification` of that ticket). Pass bar: `grep -c '^- \*\*Status:\*\* done' docs/tickets/TKT-352a-tenant-admin-ops-enforcement-seam.md` prints `1`.
- [ ] AC2 — `TKT-352b` is `done` and its core authorization matrix is green (mint/verify/denial/membership cases). Pass bar: same pattern.
- [ ] AC3 — `TKT-352c` is `done` and its quarantine/ACs are green across jest + tsc + eslint. Pass bar: same pattern.
- [ ] AC4 — Venue verification at `/settings/tenant?slug=ggwp` for an accepted non-first-admin invite: `GET /v1/tenants/{slug}` returns 200 with `TenantDetail` JSON; renders live-editable fields per the page contract (standard form visible, save path exercised). Pass bar: filed evidence in this ticket's `## Verification` (Playwright screenshot, console log showing zero 401s on journey endpoints, network log).
- [ ] AC5 — Mismatched slug → byte-identical `404` (no-oracle): venue mismatch case captured with the byte-diff proof against the unknown-slug fixture. Pass bar: filed evidence.
- [ ] AC6 — Gates green at closure: `node scripts/gate-doc-integrity.mjs` exits `0`, `node scripts/gate-adr-review-integrity.mjs` exits `0`, full `dotnet test` green, `npx jest` green.

## Implementation details

- Children cut: a, b, c, files named per ADR-041's paths (`apps/ops/AdminEdge/*`, `TenantJourney/*`, `apps/core/internal/authz/*`, `server/journey_grpc.go`, `admin/src/lib/tenant-journey/*`, `lib/admin-accept/*`, `next.config.js`).
- Parent session: none directly — this parent runs only on children green.
- Verification venue: the dev venue at `ggwp.csprng.io:3002`; Playwright; mint a fresh invite per run via `cmd/admin b1 send-invite --tenant-slug ggwp --email journey-probe@example.com --app-base-url http://ggwp.csprng.io:3002`.

## Plan

1. Cut the parent + the three children `draft`. Dispatch promotion pre-flight per child (two read-only lanes each; fix→ re-review until ACCEPT per the house rule; max 10 passes; acceptance stays reviewers' business per child).
2. Promote each child to `open` on dual ACCEPT.
3. Dispatch backend-lead (352a, 352b — serialized by the mint-site plumbing) and frontend-lead (352c); parallel hand-offs at ACs green per lane.
4. Venue verification at HEAD (this parent's acceptance): Playwright run; evidence to `## Verification`.
5. Close: parent → `qa` → `done` on child greens + venue verification; children land in order (`a → b` concurrent; `c` after `a` lands its wire format) with commits under `Refs: TKT-352a/b/c`.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-12 | One numbered parent + three lettered scoped children, not four flat siblings | Cheap to keep coherent: the ADR's dispatch gate is a shared gate; the children are one carrier. The close bar is one scenario, not three | Four flat tickets (surrounded: one close-bar verification cannot close them individually; the walking-joint evidence lives in the venue, not in one ticket's AC alone) |
| 2026-11-12 | Scoping axis per child = lane × close bar; children land independently | The parent pattern above is the house rule for exactly this shape; each child's ACs can be pinned with file:line and stay independently testable | One fat child with three lanes (rejected: two-lane children are out-of-pattern; split here would push back into the same coordination problem as siblings) |
| 2026-11-12 | Priority P1 | Journey is dead at HEAD and degrades every invited tenant-admin today — the same class as TKT-351 (which this shipped first) | P2 (rejected: journey is unusable for its primary actor); P0 (rejected: the failure denies; it does not leak, corrupt, or repurpose) |
| 2026-11-12 | Venue origin of the 503: TKT-352a ops relay forwards the raw JSON envelope bytes as the OPAQUE frame; TKT-352c admin posts the JSON envelope — the two grade-A lanes landed incompatible contracts; fixed as TKT-352d (ops conforms to gateway parity per user ruling 2026-11-12 "must be same way how gateway does it"); admin 352c contract stands ratified | Cross-child seam never checked at either close; the parent close bar"s venue proof caught it exactly as designed. Gateway parity (dto.ts/backends.ts/auth.controller.ts) is the only in-tree production reference for the browser WASM envelope; ADR-041 D13.1 "frames verbatim / never parses" is carried as "never parses the OPAQUE frame bytes"; the JSON envelope decode is the gateway edge-decode class. 352d dispatch follows the draft pre-flight loop | Admin re-expressed as octet-stream (rejected by the ruling); 352c reopened (rejected: the contract is the gateway"s own shape); ADR amendment first (rejected: D13.1 is reachable under the envelope-read of the pin — ruling selects the interpretation, recorded here) |
| 2026-11-12 | TKT-352d promoted draft → open on dual ACCEPT (security: B+ → ACCEPT at `a0d4bc18`; backend-lead: B+ → ACCEPT at `192a0523`+`a0d4bc18`); dispatch queued with the foreign-hunk pin binding (`git add -p` only) | House rule: draft promotes only on dual ACCEPT. Both lanes returned bounded REQUEST-CHANGES first; the fix loop was applied and ratified by the lanes themselves | Promote on single ACCEPT (rejected: governance rule) |
| 2026-11-12 | Venue replay at ~12:44: accept ceremony PASSED end-to-end (GET invite 200 pending; `enroll/start` 200 base64url; `/accept` 200 `{status:accepted, tenant_slug:ggwp}`; invite consumed; landing at `/settings/tenant?slug=ggwp`) — TKT-352d closed `done` on grade A with this evidence; TKT-352 stays OPEN because the AC4/AC5 close bar (`GET /v1/tenants/ggwp` → 200 + TenantDetail rendered) was NOT met: `503 upstream_unavailable` at the ops→core hop (request_id 1794458495368-176873270), all paths current (watch mode; `x-tenant-assertion` branch verified live at :50051), failure class undetermined pending the venv core log line (verifier-unavailable / membership-lookup failure / missing composition-root wiring) | Grade-A code review cannot certify a venue hop it never saw; parent evidence is honest only with the 503 recorded | Claiming the parent closed on the accept-ceremony pass alone (rejected: the parent’s gate is the post-accept journey, not the ceremony) |

## Files touched

(filled on landing: `apps/ops/AdminEdge/*`, `apps/ops/TenantJourney/*`, `apps/core/internal/authz/{tenant_session.go}`, `apps/core/internal/server/journey_grpc.go`, `apps/admin/src/{lib/tenant-journey/api.ts, lib/bootstrap-tenant-journey/api.ts, lib/admin-accept/api.ts, app/accept/invite/page.tsx, app/settings/tenant/page.tsx}`, `apps/admin/next.config.js`, `docs/tickets/TKT-352{,a,b,c}-*.md`, `docs/tickets/README.md`, `docs/sessions/2026-11-12.md`)

## Verification

To be filled on closure — Playwright venue pass + network log + screenshot per the ACs.

## Audit

| Date | Phase | Reviewer | Verdict | Commits | Notes |
| ---- | ----- | -------- | ------- | ------- | ----- |
| 2026-11-12 | Cut | architect | n/a (draft) | — | Parent of a lettered decomposition; the parent gates combined landing on children ACs + venue evidence; children promote independently. |
