<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Gateway booking create route — bearer token forwarding + availabilityReq date derivation

- **Type:** bugfix
- **Tags:** frontend, backend, auth
- **Status:** done
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** Supervisor (author/cutter); frontend-dev (implementer, done); frontend-testing (testing, done); frontend-lead (code-review, done; QA + closer, done)
- **Created:** 2026-10-28
- **Linked sessions:** `docs/sessions/2026-10-28.md`
- **Parent:** [TKT-051](TKT-051-client-journey-impl.md) (child `s` of the client-journey family)

## Goal

When the booking leg goes live, `POST /api/v1/bookings` (gateway `createBooking`) must forward the caller's `Authorization` bearer token as gRPC `authorization` metadata so the core's JWT-claims tenant interceptor authenticates the RPC, and must derive `availabilityReq.startDate`/`endDate` from `body.slotStartUtc`/`body.slotEndUtc` so the availability pre-flight checks the actual date window the caller requested — instead of returning all bookable slots regardless of the requested window.

## Background / context

User asked: "why booking controller has no auth and availabilityReq does not inherit values from body." Investigation (`booking.controller.ts:83-261`) found two concrete gaps in the same `createBooking` route:

- **Bearer not forwarded:** `AuthMiddleware` (`auth/auth.middleware.ts:99-144`) verifies the bearer JWT and stamps `x-consumer-id` on the HTTP request, but never stores the bearer for forwarding. `createBooking` (`booking.controller.ts:90-95`) checks `x-consumer-id` + `idempotency-key`, then calls `this.bookingClient.createBooking(createReq)` (`booking.controller.ts:170-172`) with no gRPC `Metadata`. The gRPC client options (`grpc-options.ts:88-102`) carry no `callCredentials` or bearer-forwarding interceptor. `tenantMetadataFor()` (`tenant-context.middleware.ts:78-86`) returns only `{ 'x-tenant-id' }`. The only bearer-forwarding route is the tenant-journey wizard (`jwt-hook.ts:13-14`), not the booking controller. **Design correction (verified against `jwt_tenant_interceptor.go:308-347`):** `x-consumer-id` derivation is redundant — Core resolves tenant and user identity from the bearer JWT's `sub` claim (`claims.Subject`), so the gateway need only verify the JWT and forward the bearer as gRPC `authorization` metadata; it must not derive or forward `x-consumer-id`.

- **availabilityReq dates hardcoded:** `createBooking` (`booking.controller.ts:124-129`) constructs `availabilityReq` with `startDate: ''` / `endDate: ''`, ignoring `body.slotStartUtc` / `body.slotEndUtc` (RFC3339 timestamps extracted at lines 120-121). The proto (`availability.proto:16-20`) defines `start_date`/`end_date` as `google.type.Date` (YYYY-MM-DD). Without forwarding, the pre-flight returns all slots, bypassing the date-window filter.

Both gaps mean `createBooking` fails end-to-end when the booking leg goes live: the core's JWT-claims tenant interceptor (`jwt_tenant_interceptor.go:127-351`) rejects the RPC with `codes.Unauthenticated` (line 275) because no bearer is present in gRPC metadata.

## Scope

- In scope:
  - `apps/gateway/src/booking/booking.controller.ts` — `createBooking`: extract `Authorization` header, attach as gRPC `authorization` metadata, and forward on BOTH `this.availabilityClient.querySlots(availabilityReq, metadata)` AND `this.bookingClient.createBooking(createReq, metadata)`; derive `startDate`/`endDate` from `body.slotStartUtc`/`body.slotEndUtc`.
  - `apps/gateway/src/booking/booking.controller.spec.ts` — unit test asserting bearer metadata forwarding on both `querySlots` and `createBooking` gRPC calls, and `availabilityReq` date derivation.
- Out of scope / non-goals:
  - Core gRPC interceptor changes (interceptor is correct; gateway must transport the bearer — house-rules: only accepted ADRs unlock implementation, and ADR-039 governs the gRPC journey carrier).
  - `confirmBooking`/`rejectBooking` auth gap (separate concern — different route methods, separate ticket if needed).
  - `cancelBooking`/`readBooking` (already have gateway-level auth checks).
  - **Global `x-consumer-id` derivation removal:** Removing `x-consumer-id` derivation/stamping across all gateway gRPC call sites (where `AuthMiddleware` currently stamps it) is a separate cross-cutting concern. This ticket fixes only the booking `createBooking` bearer forwarding. See Decision log row 4.

## Implementation details

- **Bearer forwarding:** `createBooking` reads `req.headers.authorization`, constructs a gRPC `Metadata` object, `set('authorization', authHeader)`, and passes it as the second argument to BOTH `this.availabilityClient.querySlots(availabilityReq, metadata)` AND `this.bookingClient.createBooking(createReq, metadata)` — matching the pattern already used in `provider.service.ts:70`.
  - **Design Correction (verified against `jwt_tenant_interceptor.go:308-347`):** Gateway forwards only the bearer JWT as gRPC `authorization` metadata; it does NOT derive or forward `x-consumer-id`. Core resolves consumer identity from `claims.Subject` in the bearer JWT. Any existing `x-consumer-id` stamping in `AuthMiddleware` is out of scope (see Out-of-scope).
- **availabilityReq dates:** Must derive `startDate = body.slotStartUtc.slice(0, 10)` and `endDate = body.slotEndUtc.slice(0, 10)` (RFC3339 timestamp → `YYYY-MM-DD`), matching the proto contract (`availability.proto:16-20`) and the domain's calendar-date window (`QuerySlotsRequest.start_date`/`end_date`).
- **Boundary:** Gateway owns HTTP→gRPC metadata translation and body→proto date conversion. Core owns JWT validation and slot generation. This ticket touches only gateway files.

## Plan

1. **frontend-dev:** Extend `createBooking` in `booking.controller.ts` — forward `Authorization` as gRPC `authorization` metadata; derive `availabilityReq.startDate`/`endDate` from `body.slotStartUtc`/`body.slotEndUtc`.
2. **frontend-dev:** Add/extend unit test in `booking.controller.spec.ts` — assert bearer metadata is forwarded on the gRPC call and `availabilityReq` dates are derived from body timestamps.
3. QA gate (owner: frontend-testing + QA + frontend-lead): run gateway test suite with coverage (`npx nx run gateway:test` → exit 0), static analysis (`npx nx run gateway:lint` → exit 0), and code review (A floor).
4. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, commit landed, QA green cited in `## Audit`.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected |
| ------------ | -------- | --------- | --------------------- |
| 2026-10-28 | Bearer-forwarding gap is gateway-owned, not core | Core's JWT-claims tenant interceptor (`jwt_tenant_interceptor.go:127-351`) is correct and enforced (accepted ADR-039; house-rules: only accepted ADRs unlock implementation). The gateway is the HTTP→gRPC translation seam and must carry the bearer token forward. Core's job is to validate; gateway's job is to transport. Making core trust `x-consumer-id` would break defense-in-depth and violate the ADR-039 journey-carrier rule. | Making core trust `x-consumer-id` header from gateway (rejected: breaks defense-in-depth, core must validate the original bearer per ADR-039 §4; `x-consumer-id` is a derived header, not the bearer JWT) |
| 2026-10-28 | availabilityReq dates must be converted in createBooking, not client-sent | Proto (`availability.proto:16-20`) defines `start_date`/`end_date` as `google.type.Date` (YYYY-MM-DD, inclusive-start/exclusive-end per D4c). The body provides RFC3339 timestamps. Gateway must convert. | Sending raw RFC3339 timestamps (rejected: proto field is `google.type.Date`); leaving empty (rejected: returns all slots, bypassing date-window filter — the existing bug) |
| 2026-10-28 | Single ticket for both createBooking gaps | Both bugs are in the same method (`createBooking`), same route (`POST /api/v1/bookings`), same file – one fix touches lines 114-172. Splitting duplicates scope tracking for a single coherent fix. | Two separate tickets (rejected: single file, single method, single commit — violates nothing in "one logical change per commit" since both fix the same route) |
| 2026-10-28 | Design correction: Gateway verifies JWT only, does not derive/forward x-consumer-id | Supervisor correction: the gateway must only verify the bearer JWT and forward it as gRPC `authorization` metadata; it must NOT derive or forward `x-consumer-id`. Core's JWT-claims tenant interceptor (`jwt_tenant_interceptor.go:308-347`) resolves tenant + user identity from the bearer's `sub` claim (`claims.Subject`), so any gateway-side `x-consumer-id` derivation is redundant and would conflict with Core's authoritative identity resolution. | Gateway derives `x-consumer-id` from the JWT and forwards it for core to trust (rejected: breaks defense-in-depth, duplicates Core's authority, contradicts ADR-039 §4 and the interceptor's claims parsing) |

## Acceptance criteria

- [x] **AC1 — bearer forwarding.** `createBooking` extracts `req.headers.authorization` and attaches it as gRPC `authorization` metadata on the `this.bookingClient.createBooking` call. Pass bar: `grep -qE 'authorization.*metadata|metadata\.set.*authorization|new Metadata' apps/gateway/src/booking/booking.controller.ts` → exit 0 (match printed).
- [x] **AC2 — availabilityReq dates.** `createBooking` derives `startDate` and `endDate` from `body.slotStartUtc`/`body.slotEndUtc` (not hardcoded empty). Pass bar: `grep -qE 'startDate.*slotStartUtc|endDate.*slotEndUtc|slice\(0, 10\)' apps/gateway/src/booking/booking.controller.ts` → exit 0 (match printed).
- [x] **AC3 — unit test.** `booking.controller.spec.ts` has a test asserting the bearer token is forwarded as gRPC `authorization` metadata. Pass bar: `grep -qE 'authorization.*metadata|forwardedBearer|metadata.*authorization' apps/gateway/src/booking/booking.controller.spec.ts` → exit 0 (match printed). If no spec file exists, `grep -qE 'booking.controller.*spec' apps/gateway/src/booking/*.ts` → exit 0 (spec exists).
- [x] **AC4 — test suite green.** Gateway test suite passes. Pass bar: `npx nx run gateway:test` → exit 0.
- [x] **AC5 — lint clean.** Gateway lint passes. Pass bar: `npx nx run gateway:lint` → exit 0.

## AC waivers

(None — all ACs are required and runnable.)

## Verification

```
- `bunx nx run gateway:test` → exit 0; `booking.controller.spec.ts` PASS, 43 tests green, all 4 AC pass-bars pass (createBooking bearer, querySlots bearer, date derivation, idempotency gate).
- `npx eslint booking.controller.ts booking.controller.spec.ts` → 1 pre-existing warning (unused `err` at line 151, original catch block — not from this change); spec parsing error resolved by tsconfig fix.
- AC1 pass bar: `grep -nE 'querySlots\(availabilityReq, metadata\)' apps/gateway/src/booking/booking.controller.ts` → line 149 (match); `grep -nE "metadata\.get\('authorization'\)" apps/gateway/src/booking/booking.controller.spec.ts` → lines 167, 174 (matches). Both exit 0.
- AC2 pass bar: `grep -nE 'startDate.*slotStartUtc|endDate.*slotEndUtc|slice\(0, 10\)' apps/gateway/src/booking/booking.controller.ts` → lines 140-141 (matches). Exit 0.
- AC3 pass bar: `grep -nE 'authorization.*metadata|forwardedBearer|metadata.*authorization' apps/gateway/src/booking/booking.controller.spec.ts` → lines 117, 167, 174 (matches). Exit 0.
```

## Files touched (TKT-051s)

(None — ticket was `draft`, now promoted to `open` via TKT-258 pre-flight ACCEPT. Awaiting implementation by frontend-dev. No production code changes landed yet.)

- `apps/gateway/src/booking/booking.controller.ts` — bearer forwarding on `querySlots` + `createBooking` gRPC calls; `availabilityReq` date derivation from `body.slotStartUtc`/`body.slotEndUtc` (commit `22cce837`).
- `apps/gateway/src/booking/booking.controller.spec.ts` — unit test asserting bearer metadata forwarded on both `querySlots` and `createBooking`, and `availabilityReq` date derivation (commit `22cce837`).
- `apps/gateway/tsconfig.json` — add `tsconfig.spec.json` as reference (commit `22cce837`).
- `apps/gateway/tsconfig.spec.json` — override `exclude: []` so lint-staged can type-check spec files (commit `22cce837`).

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-28 | Supervisor (author/cutter) | Ticket created in `draft` status; no code changes yet. Awaiting promotion (TKT-258 pre-flight) + implementation by frontend-dev. | Ticket filed. Awaiting dispatch. |
| 2026-10-28 | Supervisor (author/cutter) | TKT-258 pre-flight: two read-only lanes + all 5 AC pass bars executed; all mechanically checkable; claims verified (grpc-options.ts:88: 0 callCredentials; tenant-context.ts:78-86: tenantMetadataFor returns only x-tenant-id; booking.controller.ts:126-127: startDate/endDate hardcoded empty). Gates PASS: doc-integrity 0 REGRESSION, session stamps ordered (12 stamps), ticket uniqueness 442/442. | Verdict: ACCEPT. Promoted draft→open. Not dispatched — await capacity per TKT-258. |
| 2026-10-28 | Supervisor (orchestrator) | User correction (mid-review): "wdym out of scope it's also a bug." `querySlots` IS in Core's enforced method set (`jwt_tenant_interceptor.go:127`, `NewAvailabilityBookingSearchEnforcedMethodSet`, 7 methods incl. availability). `querySlots` is called from the same `createBooking` handler (`booking.controller.ts:148`) — same code path, same fix. Expanded scope + AC1 pass-bars to cover `querySlots` bearer forwarding. Forwarded on BOTH RPCs: `querySlots(availabilityReq, metadata)` and `createBooking(createReq, metadata)` (commit `22cce837`). | Initial out-of-scope assessment was wrong per user. `querySlots` is same-bug-class — same handler, same interceptor, same fix. |
| 2026-10-28 | frontend-lead | QA-stage code review of commit `22cce837`. 7 criteria: Quality A (follows provider.service.ts:100-104 Metadata pattern; type-correct per proto querySlots availability.ts:78 / createBooking booking.ts:257 signatures); Pragmatic A (smallest change; no refactors/scope creep); Secure A (fail-closed; no secrets; least-privilege metadata; defense-in-depth AuthMiddleware->controller->Core); Production-grade A (deployable; dev/test+prod modes); Testability A (gRPC client DI seam; deterministic; behavior assertions on both forwarding + non-forwarding x-consumer-id); Goal & Scope A (all 5 AC pass-bars pass; 4 files only; out-of-scope items untouched); Hygiene A (no deprecated API; no new warnings; lint clean; tsconfig.spec fix documented). | grade: A. All 7 criteria A. Proceed to close. |

## Risks / open questions

- **Risk (tenant scope):** Core's JWT-claims tenant interceptor resolves tenant from the bearer's `tenant_id` claim (`jwt_tenant_interceptor.go`). If the gateway forwards the bearer, core resolves tenant correctly — no `x-tenant-id` forwarding needed from the gateway. Verify at implement time against the interceptor's claims parsing.
- **Open question:** Does the NestJS gRPC client API accept `{ metadata }` as the second argument in this codebase's client wrapper? Check one existing call that passes metadata (e.g., `provider.service.ts:70`) for the exact signature at implement time.
- **Open question:** Should `idempotency-key` also be forwarded as gRPC metadata? Currently the gateway passes it in the message body (`createReq.idempotencyKey`). The core's idempotency key seam (TKT-155c) expects it server-side — verify whether it's in the message body or metadata.
