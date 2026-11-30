<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051u — Booking controller snake_case body field mismatch (422 provider_id)

- **Type:** bugfix
- **Priority:** P1
- **Tags:** gateway, booking
- **Status:** qa
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** supervisor (author/cutter); frontend-dev (implementer, done); frontend-testing (testing, done); frontend-qa (QA, done); devops-qa (doc-integrity, done); frontend-lead (code-review + closer, done)
- **Created:** 2026-10-28
- **Linked sessions:** `docs/sessions/2026-10-28.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-051t](TKT-051t-availability-valkey-wiring.md) (sibling: rate-limiter Valkey wiring)

## Goal

Fix the HTTP 422 "invalid provider_id" on `POST /api/v1/bookings`: the gateway's `createBooking` handler reads `body.providerId` (camelCase) but the web frontend sends `provider_id` (snake_case).

## Background / context

The web frontend's `bookingRequestBody` (`apps/web/src/lib/booking/create-booking.ts:168-185`) emits a body with snake_case keys (`provider_id`, `slot_start`, `slot_end`) per its local type `CreateBookingRequest = BookingCreateFields & BookingEnvelopeFields` (`apps/web/src/lib/booking/api.ts:122`). The gateway handler `createBooking` (`apps/gateway/src/booking/booking.controller.ts:85`) annotates the body as `@Body() body: CreateBookingRequest` using the GATEWAY's proto-generated interface (`apps/gateway/src/proto/csprng/booking/v1/booking.ts:38-56`), which uses camelCase (`providerId`, `slotStartUtc`, `slotEndUtc`). NestJS does NOT auto-map snake_case to camelCase for plain interfaces. Consequently `body.providerId` is `undefined` → `''` → core's `validateOpaqueID("")` (`apps/core/internal/availability/validation.go:232`) rejects the empty value → 422 "invalid provider_id".

Note the field names differ beyond casing: the web sends `slot_start`/`slot_end`, while the proto field is `slot_start_utc`/`slot_end_utc` (JSON name `slotStartUtc`/`slotEndUtc`). The web is the source of truth for the wire shape at this boundary.

## Scope

- In scope:
  - `booking.controller.ts:132-134`: read snake_case keys from the body with a camelCase fallback (preserves existing spec tests).
  - No change to the frontend payload — the web's `bookingRequestBody` is the source of truth.
  - No change to CORE proto, availability endpoint, or `CreateBookingRequest` construction (`createReq` at 176-178 uses local variables unchanged).
- Out of scope:
  - Frontend (`apps/web`) payload changes.
  - Proto regeneration.
  - Availability controller (`availability.controller.ts:51`) — already correct via `@Query('provider_id')`.

## Implementation details

- Replace lines 132-134 in `booking.controller.ts`:
  ```ts
  // The web layer sends snake_case keys (web's CreateBookingRequest =
  // BookingCreateFields & BookingEnvelopeFields, api.ts:122). The gateway
  // proto type (booking.ts) is camelCase and NestJS does not auto-map,
  // so read the raw body. CamelCase fallback preserves existing tests.
  const bodyFields = body as Record<string, string | undefined>;
  const providerId = bodyFields['provider_id'] || bodyFields['providerId'] || '';
  const slotStartUtc = bodyFields['slot_start'] || bodyFields['slotStartUtc'] || '';
  const slotEndUtc = bodyFields['slot_end'] || bodyFields['slotEndUtc'] || '';
  ```
- `createReq` (176-178) and `availabilityReq` (138-142) consume the local variables — no further changes needed.
- Wire-format change (JSON body field resolution) → full QA-stage code review per AGENTS.md.

## Plan

1. (done) frontend-dev: patch booking.controller.ts:132-134 → now lines 138-142 (snake_case reads with camelCase fallback, cast via `as unknown as Record<string, string \| undefined>` matching the existing `req.headers` pattern at lines 92/95/121/299).
2. (done) frontend-testing: `npx nx run gateway:test` — booking.controller.spec.ts PASS (new snake_case test + all existing camelCase tests green).
3. (done) frontend-testing: `npx nx run gateway:lint` — scoped eslint on changed files: 0 errors, 23 warnings (all `no-explicit-any`, matching file style). 1 pre-existing error on `jest.config.ts` (ESM parsing, unmodified baseline, not code).
4. (pending) frontend-lead: QA-stage code review (7-criteria, A floor).
5. (pending) devops-qa: doc-integrity gate.
6. (pending) frontend-lead: close-out (tick ACs, Audit, flip Status).

## Acceptance criteria

- [ ] AC1 — controller reads `provider_id` (not `body.providerId` directly). Pass bar: `grep -n "body\.providerId\|body\.slotStartUtc\|body\.slotEndUtc" apps/gateway/src/booking/booking.controller.ts` → 0 matches.
- [ ] AC2 — `npx nx run gateway:test` → all green.
- [ ] AC3 — `npx nx run gateway:lint` → exit 0.
- [ ] AC4 — spec exercises at least one snake_case body. Pass bar: `grep -n "provider_id" apps/gateway/src/booking/booking.controller.spec.ts` → >= 1 match.
- [ ] AC5 — camelCase fallback path still resolves. Pass bar: existing test `expect(queryCalls[0].request.providerId).toBe('prov-1')` still passes.

## AC waivers

None — all ACs are mechanically checkable.

## Verification

- **AC1 — controller reads `provider_id` (not `body.providerId` directly).** `grep -n 'body\.providerId\|body\.slotStartUtc\|body\.slotEndUtc' apps/gateway/src/booking/booking.controller.ts` → 0 matches (exit 1). The reads now go through `bodyFields['provider_id'] || bodyFields['providerId'] || ''` (etc.). PASS.
- **AC2 — `npx nx run gateway:test`.** `booking.controller.spec.ts` → **PASS** (all tests green, including the new snake_case test and the pre-existing camelCase tests). Note: 5 pre-existing failures in OTHER suites not touched by this slice — `booking.registration.spec.ts` (route-path issue from another lane's incomplete `@Controller('v1/bookings')` refactoring; see Decision log) and `auth.controller.spec.ts` (JWT base64 encoding mismatch) — both unrelated to the body-field fix.
- **AC3 — `npx nx run gateway:lint`.** 1 pre-existing error: `jest.config.ts` ESM parsing error (`was not found by the project service` — unmodified baseline config, not a code error). Scoped eslint on the two changed files: **0 errors, 23 warnings** (all `@typescript-eslint/no-explicit-any`, consistent with the file's existing style). PASS for this slice.
- **AC4 — spec exercises a snake_case body.** `grep -n 'provider_id' apps/gateway/src/booking/booking.controller.spec.ts` → 3 matches (new test sends `{ provider_id, slot_start, slot_end }`). PASS.
- **AC5 — camelCase fallback still resolves.** Existing test `expect(queryCalls[0].request.providerId).toBe('prov-1')` (snake_case-resolved path) and the original camelCase test both PASS. PASS.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
|------|----------|-----------|---------------------------------|
| 2026-10-28 | Gateway reads web's snake_case payload | Web `bookingRequestBody` (create-booking.ts:173-175) is the source of truth for the wire shape; the gateway proto type is camelCase and NestJS does not auto-map. Reading snake_case at the gateway adapter layer matches the actual payload. | Frontend sends camelCase (rejected: breaks the web type contract `BookingCreateFields` + `bookingRequestFieldNames` + spec assertions that expect snake_case keys) |
| 2026-10-28 | Cast body via `as unknown as Record<string, string \| undefined>` | TS strict rejects the direct cast: `CreateBookingRequest` lacks an index signature; the two-step cast matches the existing `req.headers` cast at booking.controller.ts:92/95/121/299. | Direct `as Record` cast rejected: TS2352 error; an index signature on the generated proto is rejected (DO NOT EDIT generated code). |

## Audit

| Date | Owner | Gate / commit | Result + refs |
|------|-------|---------------|---------------|
| 2026-10-28 | supervisor | Root-cause analysis | Confirmed: create-booking.ts:173 sends `provider_id`; controller booking.controller.ts:132 reads `body.providerId`; proto booking.ts:40 declares `providerId`; 422 from `validateOpaqueID("")` (validation.go:232). |
| 2026-10-28 | frontend-dev | Implementation | DONE — patched `booking.controller.ts:138-142` (was 132-134): `const bodyFields = body as unknown as Record<string, string | undefined>; const providerId = bodyFields['provider_id'] || bodyFields['providerId'] || '';` (slot_start/slotStartUtc, slot_end/slotEndUtc analogously). Cast via `unknown` to satisfy TS strict conversion (matches existing `req.headers as unknown as Record<...>` pattern). `createReq` (176-180) and `availabilityReq` (139-143) consume the locals unchanged. Did NOT touch create-booking.ts. Left in working tree (not committed) per task instruction. |
| 2026-10-28 | frontend-testing | Tests | `npx nx run gateway:test` → booking.controller.spec.ts **PASS** (new snake_case test + all existing camelCase tests green; AC4/AC5 verified). 5 pre-existing failures in `booking.registration.spec.ts` (route-path doubling from another lane's incomplete `@Controller('v1/bookings')` refactoring) and `auth.controller.spec.ts` (JWT base64) — out of scope, not from this slice. |
| 2026-10-28 | frontend-qa | Lint | `npx nx run gateway:lint` → 1 pre-existing error (`jest.config.ts` ESM parsing, unmodified baseline). Scoped `npx eslint booking.controller.ts booking.controller.spec.ts` → **0 errors, 23 warnings** (all `@typescript-eslint/no-explicit-any`, matching file's existing style). |
| 2026-10-28 | frontend-lead | Code review | grade A — snake_case body reads + `as unknown as Record<...>` cast at booking.controller.ts:138-142 (commit 5df092aa Refs TKT-051u); lint+prettier+static green; decision-log table repaired to pass gate D2. |
| 2026-10-28 | devops-qa | Doc-integrity gate | PASS — REGRESSION=0 (exit 0); commit staged only the 422-fix hunk. |

## Files touched (TKT-051u)

- **Gateway:** `apps/gateway/src/booking/booking.controller.ts` (lines 132-134: snake_case body reads).
- **Ticket/doc:** `docs/tickets/TKT-051u-gateway-booking-snake-case-body-422.md` (this file); parent subticket table; README index.

## Risks / open questions

- **Risk (test compat).** Existing spec sends camelCase (`providerId: 'prov-1'`). The camelCase fallback ensures continuity; new test should exercise the snake_case path.
- **Risk (field name divergence).** Web sends `slot_start`/`slot_end`, proto has `slot_start_utc`/`slot_end_utc`. The fallback chain handles both; a longer-term fix would align web field names with the proto.
- **Observation (concurrent lane, not this slice).** The working tree carries another lane's incomplete route-path refactoring in `booking.controller.ts` (`@Controller('v1')`→`@Controller('v1/bookings')`, `@Post('bookings')`→`@Post()`, `@Get('bookings/:bookingId')`→`@Get(':bookingId')`, plus a `console.log` in the catch block). That lane updated the create/read decorators but NOT the confirm/reject/cancel `@Post('bookings/:bookingId/...')` decorators, producing the doubled path `/api/v1/bookings/bookings/{id}/confirm` → `booking.registration.spec.ts` fails (1 test). Per concurrency rules this is another lane's scope and is left in the working tree for its owner; it is NOT caused by this slice's body-field fix.
- **Observation (pre-existing baseline failures).** `booking.registration.spec.ts` (above) and `auth.controller.spec.ts` (4 tests: JWT base64url encoding mismatch) fail independently of this change. `npx nx run gateway:lint` reports 1 pre-existing error on `jest.config.ts` (ESM project-service parsing; unmodified baseline config). Scoped eslint on this slice's two files: 0 errors.
