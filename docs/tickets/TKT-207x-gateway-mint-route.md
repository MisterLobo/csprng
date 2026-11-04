<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-207x — Gateway mint route + `CoreAuthGrpcBackend` method

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** project-manager (next action: dispatch)
- **Agents (lifecycle):** supervisor (author/cutter, 2026-11-04); backend-dev (implementer lane, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-11-04
- **Linked sessions:** `docs/sessions/2026-11-04.md`
- **Parent:** [TKT-207](TKT-207-live-session-connect.md)
- **Depends:** [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) `accepted` 2026-10-22 (Deferred row 11); [TKT-207t](TKT-207t-core-join-ticket-rpc.md) (the RPC this route calls); [ADR-022b](../adr/ADR-022b-join-ticket-mint-authority.md) Deferred row 4 carrier contract (the encoding that must land before the DTO); TKT-129 Deferred row 13 (the resolved `x-tenant-id`)

## Goal

A browser-facing mint edge at the gateway calls Core's `IssueSessionTicket` RPC and returns the join ticket to the caller — one new route on the gateway's Core-auth surface plus one new method on the existing `CoreAuthGrpcBackend`, forwarding the bearer opaquely, holding no join-ticket key, and verifying nothing locally — so the prod mint path's gateway half exists under the decided M2.

## Background / context

Deferred row 11: "The gateway's mint route + one new method on the existing `CoreAuthGrpcBackend`" — one new route on the gateway's auth surface (the shape `apps/gateway/src/auth/auth.controller.ts:41` already models: `POST /api/v1/auth/identity` → Core `ReadCallerIdentity` → `{user_id}`) and one new method on `CoreAuthGrpcBackend` (`apps/gateway/src/auth/backends.ts:488-503`) "which calls the row-1 surface and returns the ticket to the client. The bearer is forwarded opaquely (`:283-287` — `authorization: Bearer ***`)". Under M2 the edge does not verify locally — "giving it one (a join-ticket key) would make it a third mint-capable holder". Row 4's four carrier properties are this row's acceptance criteria: (1) non-cookie carrier, (2) fail-closed `Origin` allowlist (missing or non-allowlisted dropped; the only legitimate caller — TKT-207y's app route — sets an explicit `Origin` naming the web app's origin, D1's RC-2 mechanism), (3) no `CorsLayer::permissive()`, (4) the carrier's wire encoding (the one row-4 element this ADR does not decide — it must land before the route DTO is written).

## Scope

- In scope:
  - One new route on `apps/gateway/src/auth/auth.controller.ts` (POST, following the `v1/auth` surface shape): accepts room id + peer handle, forwards to the new backend method, returns the RPC's `{ticket, expires_at}` to the caller unchanged in shape.
  - One new method on `CoreAuthGrpcBackend` calling `IssueSessionTicket` (TKT-207t) via the existing `CORE_AUTH_GRPC_CLIENT` (`apps/gateway/src/auth/auth.module.ts:42-47`).
  - Outgoing gRPC metadata: `authorization` (opaque bearer forward via `metadataFor`, `backends.ts:283-287`) + `x-tenant-id` from `tenantMetadataFor` + `x-request-id`. The bearer is forwarded, never interpreted; the auth JWT never appears in any log or response.
  - The four row-4 carrier properties as acceptance criteria (above), including the explicit-`Origin` mechanism (row 12's app route sets the header; the allowlist admits the web app's origin).
  - Tests: route shape (ticket returned), bearer opaque (never echoed), absent `Origin` dropped, non-allowlisted `Origin` dropped, absent `x-tenant-id` → Core refuses (the absent-operand rule fires downstream — asserted as the no-mint outcome, never a pass).
- Out of scope / non-goals:
  - The RPC itself (TKT-207t), the tenant resolution producing `x-tenant-id` (TKT-129, Deferred row 13), the browser-facing app route (TKT-207y — the caller that sets the explicit `Origin`), signal's room keying (TKT-207w), key provisioning (TKT-207u).
  - Row 4's carrier-encoding decision itself (a named handoff — someone must land the encoding before the DTO; if it has not landed, this ticket stops at the DTO stub and records the missing path, never invents the encoding).
  - Any gateway-side JWT verification or client-identity assertion — the gateway holds no join-ticket key and asserts no identity (J1's standing rule).
- Boundary statements:
  - `CoreAuthGrpcBackend` — this ticket owns the one new mint method; `metadataFor`'s opaque bearer forwarding is consumed unchanged (never widened into interpretation).
  - `tenantMetadataFor` / `x-tenant-id` — this ticket owns assembling the metadata on the mint call; the resolution that populates it is TKT-129's (Deferred row 13). Until it resolves, every mint fails closed at Core — the gateway does not synthesize, cache, or guess a tenant.
  - Gateway proto client — regenerated via `npm run proto:generate` (the repo-root module: `apps/gateway/buf.gen.yaml` declares `inputs: - directory: ../../proto`); no new proto-dependency build. The regeneration is this ticket's; the RPC's design is TKT-207t's.
  - The browser-facing hop (TKT-207y) and the handshake allowlist (Deferred row 15, signal's) — neither discharges this route's allowlist nor is discharged by it; three surfaces, three owners.

## Implementation details

- Route shape (pinned): `POST /api/v1/auth/join-ticket` on the existing `v1/auth` controller surface (the `POST /api/v1/auth/identity` precedent). Request body: `{ room_id: string, peer_id: string }` — echoing the RPC's three-field request minus the tenant (the tenant arrives as `x-tenant-id` metadata, never in the body). Response: `{ ticket: string, expires_at: number }` — exactly the RPC's two fields.
- Backend method shape (pinned): `issueSessionTicket` (or the repo's existing naming convention for `CoreAuthGrpcBackend` methods) — takes `{ room_id, peer_id }`, attaches `authorization` + `x-tenant-id` + `x-request-id` metadata, returns `{ ticket, expires_at }`.
- Carrier (pinned per row 4): the caller's bearer arrives on the non-cookie carrier and is forwarded as `authorization: Bearer *** exactly; missing or non-allowlisted `Origin` → dropped (the route's own check, before any Core call); no permissive CORS anywhere on the path.
- Pass-through (pinned): the route returns the RPC's `ticket` and `expires_at` to the caller; it does not verify the ticket, does not parse its claims, and does not hold any join-ticket key. The auth JWT never appears in the response, in logs, or in any persisted store.
- Errors (pinned): any Core refusal or hop failure → the route errors, no ticket is returned, the caller is not admitted (D1 step 6, fail-closed).

## Reproduction

**Steps to reproduce**

1. `rg -n 'join-ticket|issueSessionTicket' apps/gateway/src/auth/` → exit 1 (no route, no method).
2. `POST /api/v1/auth/join-ticket` against the gateway → 404 (no route registered).

**Expected:** after this ticket, the route exists and forwards the bearer opaquely to Core's RPC; the probes find the route and method.

**Actual:** the gateway's only Core-auth HTTP surface is `POST /api/v1/auth/identity`; there is no mint edge, so even with TKT-207t's RPC landed no caller can reach it through this surface.

**Reproduces on:** HEAD at cut (2026-11-04).

**The build** — the route + backend method described above, with `Refs: TKT-207x` on the landing commit.

## Plan

1. Regenerate gateway proto clients (`npm run proto:generate`); confirm `IssueSessionTicket` is in the generated `AuthService` client.
2. Land the row-4 encoding handoff first if not landed (record the named owner + trigger; if missing, stop at the DTO stub and record the missing path — never invent the encoding).
3. Add the one new `CoreAuthGrpcBackend` method and the one new route; apply the four carrier properties (non-cookie, Origin allowlist + explicit caller header, no permissive CORS, named encoding).
4. Tests: opaque bearer, absent/non-allowlisted `Origin` dropped, no-mint-on-absent-tenant.
5. QA gate (owner: testing + QA agents + team lead): `npx tsc --noEmit` + `npx eslint <touched paths>` + the gateway test suite, and the team-lead code review (seven criteria, `A` floor, grade + per-criterion findings in `## Audit`).
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-04 | **Cut as TKT-207x under TKT-207: ADR-022b Deferred row 11 (gateway mint route + one backend method).** | M2 puts the mint edge on the gateway's existing Core-auth seam; the route is the build that lands the decided shape (D1's trigger). One route + one method, not a new edge. Lettered child per the family convention. | Number it 313 (rejected: the family's children are lettered) / merge into TKT-207y (rejected: the gateway route and the app route are two hops with three-owner boundaries; merging would collapse the CSRF boundary this ticket's Origin allowlist shares) |

## Acceptance criteria

- [ ] **AC1** — Route exists on the gateway's auth surface. Pass bar: `rg -n 'join-ticket' apps/gateway/src/auth/auth.controller.ts` → exit 0, one match.
- [ ] **AC2** — One new backend method, existing class. Pass bar: `rg -n 'issueSessionTicket|IssueSessionTicket' apps/gateway/src/auth/backends.ts` → exit 0 with a match inside `CoreAuthGrpcBackend`.
- [ ] **AC3** — Bearer forwarded opaquely. Pass bar: `rg -n -i 'jwt.*log|log.*jwt|console.*[Tt]oken' apps/gateway/src/auth/` → exit 1 (no credential-logging line on the auth surface); plus the route never returns the bearer (covered by the AC5 test).
- [ ] **AC4** — Missing/non-allowlisted `Origin` dropped. Pass bar: `npx tsc --noEmit && npx eslint apps/gateway/src/auth/` → exit 0 (types/lint clean); the Origin-drop test asserts no Core call is made when the header is absent or foreign.
- [ ] **AC5** — Response is ticket + expires_at only. Pass bar: the route test asserts the response body has exactly two keys (`ticket`, `expires_at`) and the bearer is not among them.
- [ ] **AC6** — No join-ticket key held: the gateway still has no JWT verification. Pass bar: `rg -n -i 'jwt.*verify|verify.*jwt' apps/gateway/src/` → exit 1 (no verify-shaped code on the gateway's mint path).

## AC waivers

## Verification

Cut-time baseline (2026-11-04), run by the cutter:

```
rg -n 'join-ticket|issueSessionTicket' apps/gateway/src/auth/ → exit 1 (absent, as expected)
```

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-04 | supervisor (author/cutter) | Cut: ticket filed, no code landed | Status `draft`; QA gates pending (`pending` roster) |

## Files touched (TKT-207x)

| File | Change | Commit SHA |
| ---- | ------ | ---------- |
| docs/tickets/TKT-207x-gateway-mint-route.md | cut (this file) | this commit |
| docs/tickets/README.md | index rows (PM-owned; mirrored in the same pass) | this commit |
| docs/tickets/TKT-207-live-session-connect.md | parent subticket-map rows | this commit |

## Risks / open questions

- **Row 4's encoding handoff may be unlanded.** The DTO cannot be written without it; this ticket stops at the stub and records the missing path rather than inventing the encoding.
- **Absent `x-tenant-id` fails every mint until TKT-129 lands.** Named handoff only (AC STANDARD rule 3) — the gateway must never synthesize a tenant.
- **Gateway compromise now carries a Core credential.** Under M2 the gateway edge sits on the Core-bearer transit path; bearer handling (opaque, no log, no persistence) is load-bearing — the encoding handoff and the Origin backstop bound it.
