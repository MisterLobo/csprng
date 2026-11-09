<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-331c — Gateway forced tenancy + response rename ripple

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, frontend
- **Status:** open
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-09
- **Linked sessions:** `docs/sessions/2026-11-09.md`

## Goal

The gateway presents no service identity on `SubmitEvidence` and forces tenancy itself: `x-tenant-id` flows from the Host-derived slug through `tenantMetadataFor` into `metadataForProviderJourney`, and the `membership_id` response field is renamed to the pending-record id across proto, DTO, and adapter.

## Background / context

[ADR-040 D2(a)](../adr/ADR-040-unauthenticated-provider-intake.md#L45) pins the gateway metadata seam; Ticket consequences §2 pins the rename ripple. Verified at HEAD 2026-11-09: `metadataForProviderJourney` at `apps/gateway/src/provider-journey/backends.ts:94-114` sets only `x-request-id`/bearer/app/idempotency keys today (merge is a specified change, not a claim of fact); the evidence controller builds its ctx from `x-request-id` + service token only (`provider-join-evidence.controller.ts:55-58`), reading no `tenantSlug`/`tenantId`; rename targets: `proto/csprng/provider/v1/provider.proto:255` (`string membership_id = 1`), `apps/gateway/src/provider-journey/dto.ts:176`, `apps/gateway/src/provider-journey/backends.ts:574` (`return { membership_id: response.membershipId }`); `tenantMetadataFor` reads only `req.tenantId` (`apps/gateway/src/tenant-context.middleware.ts:78-85`). Parent: [TKT-331](TKT-331-adr040-unauthenticated-provider-intake-parent.md).

## Scope

- In scope:
  - Controller: take the middleware-resolved `tenantId` with `TENANT_RESOLVER` wired so `main.ts:61-63` (slug-forwarding mode, `new TenantContextMiddleware(undefined)`) is no longer slug-forwarding for this route. This is the one committed wiring option; the service-layer `GetTenant` alternative is rejected in the Decision log; pass it through `ProviderJourneyCallContext` to `metadataForProviderJourney`; drop the service-token acquisition on this controller path.
  - `metadataForProviderJourney`: merge `tenantMetadataFor(req)` so the call carries `x-tenant-id`; ignore any caller-supplied value before setting it.
  - Rename ripple (consequence §2): proto field `membership_id` → `submission_id` (committed name, no alternative), `dto.ts` response field, `backends.ts:574` adapter; regenerate client stubs.
- Out of scope / non-goals:
  - Core attach (TKT-331b — this ticket only produces the metadata).
  - Web transport rename (TKT-331d owns TKT-293f's surface).
  - Deleting `ServiceIdentityProvider`/env surface (TKT-331d owns the 293j removal; this ticket stops using it on this path only).
  - Config key name for the forced tenant id (ADR-040 Deferred, owner backend-lead — implementer proposes the name here in the Decision log, but landing it is not a condition of this ticket's gate).

### Scope boundary (interfaces consumed)

| Interface | This ticket owns | Other ticket owns |
|---|---|---|
| `x-tenant-id` metadata | Gateway producer (merge, ignore caller value) | TKT-331b owns the Core reader; no caller header is read end-to-end except via this producer |
| Proto response field | Rename + regenerated stubs | TKT-331d owns the web/293f consumer of the renamed field; the two land in either order, neither gates the other's close |
| `tenantMetadataFor` (`req.tenantId`) | Consumed read-only | TenantContextMiddleware owns setting `req.tenantId` |

## Implementation details

- **Controller (committed):** `ProviderJoinEvidenceController`'s call context gains `tenantId` from the middleware-resolved value; `bearerToken: await this.serviceIdentity.getToken()` is removed from this path (the field stays for other controllers). `x-request-id` handling unchanged.
- **Adapter (committed):** `metadataForProviderJourney` merges `tenantMetadataFor(req)` producing `x-tenant-id`; existing keys (`x-request-id`, `x-idempotency-key` at `backends.ts:111-112`) unchanged.
- **Rename (committed):** proto field at `:255` renamed; `dto.ts:176` and `backends.ts:574` updated in the same commit as the proto so `buf generate` output and gateway compile together; the rename is **not** a compatible alias — the old `membership_id` field is deleted, and the Decision log records the wire break.
- **Errors (committed):** gateway-side failures stay the existing envelope; a missing resolved tenant fails closed in the gateway (generic denial), never forwarding a caller value.

## Plan

1. Wire `tenantId` through the controller into `ProviderJourneyCallContext`; remove service-token acquisition on this path.
2. Merge `tenantMetadataFor` in `metadataForProviderJourney`; add a test that a caller-supplied `x-tenant-id` header is overwritten by the resolved value.
3. Rename proto field; regenerate; update DTO + adapter; gateway compile + tests.
4. QA gate (owner: testing + QA agents + team lead): scoped TS suites only — `npx tsc --noEmit` (apps/gateway), `npx jest src/provider-journey` (apps/gateway), `npx eslint apps/gateway/src/provider-journey`; plus the regenerated Go stubs compile check `go vet ./apps/core/internal/grpc/pb/csprng/provider/v1/` (proto generation touches Go stubs). **Have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-09 | `tenantId` taken from middleware resolution, `TENANT_RESOLVER` wiring fixed for this route | D2(a) names both options; taking the middleware value keeps one tenancy decision point (the Host→`GetTenant` seam) instead of resolving twice. The implementer's pick is recorded at landing. | Resolving via Core `GetTenant` in the service layer — viable fallback, kept open; rejected as first choice because it duplicates the middleware's resolution. |
| 2026-11-09 | Proto rename is a breaking rename, not a dual-field alias | A dual field keeps a grant-shaped name (`membership_id`) on a record that is definitionally not a membership — the exact confusion D6 warns about. A clean rename makes type-checking catch every consumer. | Keep `membership_id` as the wire name — rejected: names a membership row that cannot exist pre-approval. |
| 2026-11-09 | Service-token acquisition removed from this controller path only | Limits blast radius: other controllers keep landed behavior (D5). Full 293j deletion is TKT-331d's slice. | Removing all service-identity use in this ticket — rejected: widens scope into TKT-331d and risks unrelated RPCs. |
| 2026-11-09 | Pass-2 fix: one wiring option committed (middleware-resolved tenantId, TENANT_RESOLVER wired), service-layer GetTenant rejected; field committed as submission_id; generated stubs added; QA gate scoped TS | An either/or in Scope and AC2 lets the implementer pick the contract at landing, which is invented-if-built. One option plus one field name makes every bar executable as written. | Keeping the either/or — rejected: not mechanically checkable. Keeping the field-name escape — rejected: the wire name is a contract. |
| 2026-11-09 | Pass-3 fix (technical #3): supersedes the first Decision-log row above, which still reads service-layer GetTenant as a kept-open fallback — the committed wiring option is middleware-resolved tenantId with TENANT_RESOLVER wired, and GetTenant is rejected, not open. | The Scope bullet already commits the middleware option; leaving an earlier row describing GetTenant as "viable fallback, kept open" contradicts Scope and invites the implementer to pick the rejected option. Append-only rule: the old row stays, this row names it as superseded. | Leaving the contradiction — rejected: two live readings of the contract. Editing the old row — rejected: decision logs are append-only. |
| 2026-11-09 | Pass-3 promotion: dual ACCEPT (technical ACCEPT grade A-, lifecycle ACCEPT) at fix commit 7fa1a4b7; family promoted draft to open, pass 3 of max 10 | Both lanes accepted at HEAD after the pass-3 residual fixes landed (AC4 escape probe, Plan step 0 precondition, 331c superseding row); B-minus floor met, status flip is the promotion step itself and dev dispatch follows separately | Staying draft — rejected: dual ACCEPT is the promotion condition and draft blocks dispatch. Promoting on a single lane — rejected: worse lane governs, both lanes accepted. Promoting without the gate run — rejected: gates must be green before commit |

## Acceptance criteria

- [ ] AC1 — Gateway compile + tests after the rename: `npx tsc --noEmit` (apps/gateway) → exit 0; `npx jest src/provider-journey` (apps/gateway) → exit 0.
- [ ] AC2 — Rename ripple complete: `grep -rn 'membership_id' proto/csprng/provider/v1/provider.proto apps/gateway/src/provider-journey/dto.ts apps/gateway/src/provider-journey/backends.ts` → exit 1 (no matches); `grep -n 'submission_id' proto/csprng/provider/v1/provider.proto` → exit 0 with ≥1 match.
- [ ] AC3 — Metadata merge: `grep -n 'tenantMetadataFor' apps/gateway/src/provider-journey/backends.ts` → exit 0 with ≥1 match inside `metadataForProviderJourney`; `npx jest src/provider-journey/provider-journey.service.spec.ts -t 'TestMetadataTenancyOverwrite'` → exit 0 with exactly 1 passed test (the test asserts a caller-supplied `x-tenant-id` is overwritten by the resolved value).
- [ ] AC4 — No service token on this path: `grep -n 'getToken' apps/gateway/src/provider-journey/provider-join-evidence.controller.ts` → exit 1.
- [ ] AC5 — Lint: `npx eslint apps/gateway/src/provider-journey` → exit 0.

## Verification

```
AC1  npx tsc --noEmit (apps/gateway)  → exit 0;  npx jest src/provider-journey  → exit 0
AC2  grep membership_id (proto+dto+backends)  → exit 1;  grep submission_id proto  → ≥1 match
AC3  grep tenantMetadataFor backends.ts  → ≥1 match; npx jest provider-journey.service.spec.ts -t 'TestMetadataTenancyOverwrite'  → exit 0, exactly 1 passed
AC4  grep getToken controller  → exit 1
AC5  npx eslint apps/gateway/src/provider-journey  → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-09 | project-manager | Ticket cut: `docs/tickets/TKT-331c-gateway-forced-tenancy-rename.md` + index row | draft; commit SHA recorded at close |
| 2026-11-09 | project-manager | Promotion pass 3 (technical + lifecycle) at fix commit 7fa1a4b7, gates stamp-order, stamp-future, doc-integrity --quiet run before commit | Technical ACCEPT grade A-, lifecycle ACCEPT; cut de3b2cd0, pass-2 fix 4dbd2d68, pass-3 fix 7fa1a4b7; Status draft to open, README index mirrored, no AC ticked, no code |

## Risks / open questions

- The proto rename breaks any out-of-tree consumer of `membership_id`; TKT-331d's web surface is the known one. The Decision log records the break explicitly.
- Deferred config key name (ADR-040 Deferred row 2) is decided at this ticket's cut per that row's trigger; the implementer proposes the name here.

## Files touched (TKT-331c)

| File | Change | Commit |
| ---- | ------ | ------ |
| proto/csprng/provider/v1/provider.proto | Field rename at `:255` | this commit |
| apps/gateway/src/provider-journey/provider-join-evidence.controller.ts | `tenantId` ctx, token acquisition removed | this commit |
| apps/gateway/src/provider-journey/backends.ts | `tenantMetadataFor` merge + adapter rename | this commit |
| apps/gateway/src/provider-journey/dto.ts | Response field rename | this commit |
| apps/gateway/src/provider-journey/provider-journey.service.spec.ts | New `TestMetadataTenancyOverwrite` test + updated specs | this commit |
| apps/core/internal/grpc/pb/csprng/provider/v1/provider.pb.go | Regenerated proto stubs (buf generate) | this commit |
| apps/core/internal/grpc/pb/csprng/provider/v1/provider_grpc.pb.go | Regenerated proto stubs (buf generate) | this commit |
| docs/tickets/TKT-331c-gateway-forced-tenancy-rename.md | This ticket | this commit |
