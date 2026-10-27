<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051g — Core booking read transport (`GetBooking` reachable, scoped and routed)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-051a](TKT-051a-backend-apis.md) (gRPC contract + port owner), [TKT-051f](TKT-051f-booking-read-audit-emitter.md) (emitter dependency), [TKT-051h](TKT-051h-booking-caller-identity-seam.md) (identity dependency), [TKT-051i](TKT-051i-gateway-booking-read-leg.md) (gateway consumer), [TKT-051j](TKT-051j-availability-grpc-registration.md) (shares the `server.go` registration/auth block), [TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md) (production create path that persists the envelope), [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) (D9/D18b/D25/D30d/D30e)

## Goal

Make `csprng.booking.v1.BookingJourneyService.GetBooking` reachable on core's gRPC server, authenticated and tenant-scoped, and route it to `booking.Service.Get` through a real `booking.Store`, with the ADR-039 D30e read-audit decision taken **before** the row is read. When this ticket closes, a `GetBooking` call reaches the domain read path instead of the current unconditional refusal.

## Background / context

The booking read transport is absent at HEAD, not merely unwired:

- `RegisterBookingJourneyServiceServer` has **zero** call sites in `apps/core`; the only occurrence is the generated stub at `apps/core/internal/grpc/pb/csprng/booking/v1/booking_grpc.pb.go:194`. The core gRPC registration block (`apps/core/internal/server/server.go:1149-1270`) registers Auth, OpaqueRecord, the composed Search handler, and ProviderRead — not the booking journey service.
- `BookingGRPCServer.GetBooking` exists (`apps/core/internal/server/booking_grpc.go:136`) but refuses immediately when the saga service, identity resolver or read-audit sink is nil, and ends with `codes.Unavailable, "get booking: tenant scope resolver not wired"`. It never calls `booking.Service.Get`.
- `BookingGRPCServer` is built around `*booking.SagaService` (`booking_grpc.go:17-34`), and `SagaService` has **no `Get`** (`grep -n 'func (s \*SagaService) Get' apps/core/internal/booking/saga.go` returns nothing). The read lives on `*booking.Service` (`apps/core/internal/booking/service.go:509`).
- `booking.Service.Get` reads the row **first** (`service.go:519`, `rec, err := s.store.Get(...)`) and authorizes afterwards. ADR-039 D30e requires the audit-capability decision before the store read, so that an unwired emitter cannot become an existence oracle.
- `booking.NewBunStore` and `booking.NewService` have **zero non-test callers** in `apps/core` (the only call sites are `_test.go` files and `internal/pipeline/full_pipeline_test.go`). No production composition constructs the read service.
- The JWT-claims tenant interceptor is armed with the one-entry search set: `Enforced: NewSearchEnforcedMethodSet()` (`server.go:1122`). The seven-entry `NewAvailabilityBookingSearchEnforcedMethodSet()` exists at `apps/core/internal/server/jwt_tenant_interceptor.go:134` and includes `BookingJourneyService_GetBooking_FullMethodName`.
- `authz.TenantContext.TenantID` is a string UUID (`apps/core/internal/authz/context.go:23-27`). `authz.TenantIDDirectory.ResolveTenantByID` (`apps/core/internal/authz/enrollment.go:424`) maps it to a `TenantResolution` carrying the row's own `Slug` (`:365-378`), which is the booking `Kid` form the domain expects.

This ticket is the transport half. The emitter is [TKT-051f](TKT-051f-booking-read-audit-emitter.md); the concrete caller-identity resolver and `bookingconfig.SelectRole` are [TKT-051h](TKT-051h-booking-caller-identity-seam.md); the browser-facing gateway leg is [TKT-051i](TKT-051i-gateway-booking-read-leg.md).

## Scope

- In scope:
  - **Registration.** Add `bookingv1.RegisterBookingJourneyServiceServer` to the core gRPC registration block (`apps/core/internal/server/server.go:1149-1270`), constructing the adapter with **non-nil** seams. `NewBookingGRPCServer(nil)` is never the production or test construction.
  - **Enforced set.** Replace `Enforced: NewSearchEnforcedMethodSet()` (`server.go:1122`) with `NewAvailabilityBookingSearchEnforcedMethodSet()` (`jwt_tenant_interceptor.go:134`), so the JWT-claims tenant context reaches `GetBooking`.
  - **Read-service field.** Give `BookingGRPCServer` a read-service dependency (`*booking.Service`, or a narrow reader interface with the `Get(ctx, Caller, bookingID) (View, *APIError)` method). The saga service cannot serve the read (`saga.go` has no `Get`).
  - **Tenant-scope resolver.** Add a resolver that parses `authz.TenantContext.TenantID` (UUID string) and calls `authz.TenantIDDirectory.ResolveTenantByID` (`authz/enrollment.go:424`) to obtain `TenantResolution.Slug`, then builds `booking.Caller{Kid: slug, Role: <selected role>}`. A parse or resolution failure fails closed.
  - **D30e ordering.** Refactor the read path so the audit-capability decision is made before `store.Get` and before authorization. Today `service.go:519` reads the row first. The adapter must be able to answer `BOOKING_READ_AUDIT_UNAVAILABLE` (503 `Unavailable`) without touching the store, and the same answer whether or not the row exists.
  - **Production composition.** Construct `booking.NewBunStore` and `booking.NewService` in production wiring, with the tenant-scoped store handle the composition root already owns.
  - **Tests.** A real adapter test using `NewBookingGRPCServerWithSeams` with non-nil seams; a D30e ordering test; a tenant-scope resolver test; and a composition test that the production path builds the store and service.
- Out of scope / non-goals:
  - A concrete `booking.CallerIdentityResolver` and `bookingconfig.SelectRole` — [TKT-051h](TKT-051h-booking-caller-identity-seam.md). This ticket **consumes** the resolver; it does not implement it.
  - `EmitBookingRead`, `ActionBookingRead` and the concrete `ReadAuditSink` — [TKT-051f](TKT-051f-booking-read-audit-emitter.md). This ticket **constructs and calls** the sink; it does not implement it.
  - The gateway `GET /api/v1/bookings/:id` leg and its HTTP error mapping — [TKT-051i](TKT-051i-gateway-booking-read-leg.md).
  - Provider/org membership resolution — blocked on the missing membership source (ADR-039 D32a); the provider/org half of the identity seam is TKT-051h's named external dependency.
  - Any schema, migration, proto, or frontend change.

## Implementation details

- **Adapter shape.** `BookingGRPCServer` gains a read dependency. Pin it as a narrow interface in `internal/server` so the adapter does not grow a second store dependency:
  - `type bookingReader interface { Get(ctx context.Context, c booking.Caller, bookingID string) (booking.View, *booking.APIError) }`
  - `*booking.Service` satisfies it (`service.go:509`).
  - Constructor: `NewBookingGRPCServerWithSeams(saga *booking.SagaService, read bookingReader, identity booking.CallerIdentityResolver, readAudit booking.ReadAuditSink)`. The existing three-argument constructor is retained for the mutation RPCs and is not used for the read path.
- **`GetBooking` flow (D30e order):**
  1. Reject nil seams with `codes.Unavailable` (never panic).
  2. Read the `authz.TenantContext` from the incoming context; parse `TenantID` to `uuid.UUID`; resolve through `authz.TenantIDDirectory.ResolveTenantByID` to `TenantResolution.Slug`. Failure → `codes.Unauthenticated`/`codes.Unavailable` as appropriate; never fall back to a slug from the request.
  3. Select the caller role via `bookingconfig.SelectRole` (TKT-051h) from the claim's roles; a multi-role claim is refused per D31a.
  4. Resolve the caller identity via `booking.CallerIdentityResolver.ResolveIdentity` (TKT-051h) **only** for the ids the selected role is entitled to (D25b).
  5. **Audit-capability decision:** assert the read-audit sink is non-nil and able to accept a record (a non-nil `SignedReadAuditSink` with a non-nil logger). If it cannot, return `codes.Unavailable` with the `BOOKING_READ_AUDIT_UNAVAILABLE` machine code **before** `store.Get` and **before** authorization.
  6. Call `read.Get(ctx, caller, req.BookingId)`.
  7. Map the returned `*booking.APIError` through the existing sentinel→machine-code fold; on success, emit the read-audit record through the sink (the sink's `Record` is the emitter half from TKT-051f).
- **Ordering proof.** The D30e test uses a store double that records whether `Get` was called. With a nil read-audit sink, `GetBooking` must return `Unavailable` and the store double must report **zero** `Get` calls. With a non-nil sink, the store is called exactly once.
- **Tenant-scope resolver.** `authz.TenantContext.TenantID` is a UUID string, not a slug. Do **not** pass it to `booking.Caller.Kid` directly; resolve it through `TenantIDDirectory` and use `TenantResolution.Slug`. A malformed UUID, a missing directory, or an inactive tenant fails closed. This is the same directory the RLS interceptor and the search scope resolver already use, so the read path has one tenant source of truth.
- **Composition.** In the core composition root, build the tenant-scoped Bun handle already used by the tenant-scoped consumers, then `store := booking.NewBunStore(db)` and `svc := booking.NewService(store, booking.ProductionServiceAudit(logger)...)`. Pass `svc` to the adapter. If the handle is unavailable, the adapter must not be registered with a nil reader; the read leg fails closed with `Unavailable`.
- **Boundary summary:** this ticket owns the transport, registration, enforced set, read-service field, tenant-scope resolver, D30e ordering and production composition. TKT-051f owns the emitter/sink implementation; TKT-051h owns the identity resolver and role selection; TKT-051i owns the gateway.

## Plan

1. **backend-dev:** add the `bookingReader` seam and extend `BookingGRPCServer` with the read dependency; keep the mutation constructors unchanged.
2. **backend-dev:** implement the tenant-scope resolver (UUID → `TenantIDDirectory.ResolveTenantByID` → slug) and wire `bookingconfig.SelectRole` + `CallerIdentityResolver` (from TKT-051h) into `GetBooking`.
3. **backend-dev:** implement the D30e order in `GetBooking` and, if the audit decision must move ahead of `store.Get` inside `booking.Service`, refactor `Service.Get` so the audit-capability check is a caller-supplied precondition rather than a post-read flag. Preserve the existing read semantics for other callers.
4. **backend-dev:** construct `booking.NewBunStore` + `booking.NewService` in the core composition root and register `bookingv1.RegisterBookingJourneyServiceServer` with non-nil seams; replace the enforced set at `server.go:1122`.
5. **backend-dev:** add `TestGetBookingReadPath`, `TestGetBookingAuditDecisionBeforeStore`, `TestBookingTenantScopeResolver`, and a composition test that asserts the production path builds the store and service. Every adapter test uses `NewBookingGRPCServerWithSeams` with non-nil seams; `NewBookingGRPCServer(nil)` is never the construction.
6. **backend-testing + backend-qa + backend-lead:** QA gate — run the scoped suite with coverage (`cd apps/core && go test ./internal/server/ ./internal/booking/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`cd apps/core && go vet ./...`), and have the team lead perform the seven-criterion code review (`A` floor) with the grade and per-criterion findings recorded in `## Audit`.
7. **backend-lead:** lead close-out — verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict and commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-10-27 | Cut TKT-051g as a draft child of TKT-051 for the core booking read transport | The read path needs four things that do not exist at HEAD — registration, the widened enforced set, a read-service dependency on the adapter, and a tenant-scope resolver — plus the D30e ordering and a production composition. That is one lane (core transport), independently landable once TKT-051f and TKT-051h exist. | Fold it into TKT-051f (rejected: 051f is audit-only by user ruling); fold it into TKT-051a (rejected: 051a is `done` and its transport contract is closed); leave it untracked (rejected: the read leg would stay absent with no owner). |
| 2026-10-27 | `Depends: TKT-051f, TKT-051h` | `GetBooking` cannot emit the D30e audit decision without TKT-051f's sink, and cannot resolve the caller role/identity without TKT-051h's resolver and `SelectRole`. Starting before either lands would force a stub, which the fail-closed rule forbids. | Start now against stubs (rejected: a stub sink or resolver would pass the ACs while the read stays unusable); wait for both to close before cutting (rejected: the ticket is dispatchable as soon as its bars are green, and the draft record is useful now). |
| 2026-10-27 | Pin the read dependency as a narrow `bookingReader` interface rather than adding `*booking.Store` to the adapter | The adapter already depends on `*booking.SagaService`; adding the store would duplicate the composition root's ownership of the store and let the adapter bypass the service's authorization. A narrow reader keeps the read on `booking.Service.Get`, where the authz and view projection live. | Add `*booking.Store` to the adapter (rejected: bypasses `Service.Get`, duplicates the composition, and splits the read's authz from its projection); add `Get` to `SagaService` (rejected: the saga is the mutation workflow; a read on it would blur the two service roles). |
| 2026-10-27 | Carry a `Priority:` line at P3 on a pre-200 ticket | TKT-051g is numbered below 200, so the 2026-10-03 directive grandfathers it and a `Priority:` line is technically out of scope. It is carried at P3 because the sibling family carries P3 and the index mirrors it. The doc-integrity gate reports this as HISTORICAL-DISCLOSED, non-blocking. | Omit the line (rejected: the index row would show `—`, which reads as "no level" and diverges from the family); carry a different level (rejected: no evidence justifies departing from the family's P3). |

## Acceptance criteria

- [ ] **AC1 — the booking journey service is registered on core's gRPC server.** Pass bar: `cd apps/core && grep -n 'bookingv1.RegisterBookingJourneyServiceServer' internal/server/server.go` → exit 0, printing the registration line.
- [ ] **AC2 — the JWT-claims interceptor is armed with the seven-entry availability/booking/search set.** Pass bar: `cd apps/core && grep -nE 'Enforced:[[:space:]]+NewAvailabilityBookingSearchEnforcedMethodSet\(\)' internal/server/server.go` → exit 0, printing the `Enforced:` line.
- [ ] **AC3 — `GetBooking` reaches the read service through non-nil seams.** Pass bar: `cd apps/core && out=$(go test ./internal/server/ -run 'TestGetBookingReadPath' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestGetBookingReadPath'` → exit 0 and the PASS line printed.
- [ ] **AC4 — the audit decision precedes the store read (D30e).** Pass bar: `cd apps/core && out=$(go test ./internal/server/ -run 'TestGetBookingAuditDecisionBeforeStore' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestGetBookingAuditDecisionBeforeStore'` → exit 0 and the PASS line printed.
- [ ] **AC5 — the tenant UUID resolves to the booking `Kid` through the tenant directory.** Pass bar: `cd apps/core && out=$(go test ./internal/server/ -run 'TestBookingTenantScopeResolver' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestBookingTenantScopeResolver'` → exit 0 and the PASS line printed.
- [ ] **AC6 — production composition constructs the booking store.** Pass bar: `cd apps/core && grep -rn 'booking\.NewBunStore' internal/server --include='*.go' | grep -v '_test.go'` → exit 0, printing at least one non-test call site.
- [ ] **AC7 — production composition constructs the booking read service.** Pass bar: `cd apps/core && grep -rn 'booking\.NewService' internal/server --include='*.go' | grep -v '_test.go'` → exit 0, printing at least one non-test call site.
- [ ] **AC8 — static analysis is clean.** Pass bar: `cd apps/core && go vet ./...` → exit 0, no findings.
- [ ] **AC9 — the touched packages' full suites pass.** Pass bar: `cd apps/core && go test ./internal/server/ ./internal/booking/ -count=1` → exit 0 with an `ok` line for each package.

## AC waivers

None — no acceptance criterion is waived.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```bash
cd apps/core && grep -n 'bookingv1.RegisterBookingJourneyServiceServer' internal/server/server.go
cd apps/core && grep -nE 'Enforced:[[:space:]]+NewAvailabilityBookingSearchEnforcedMethodSet\(\)' internal/server/server.go
cd apps/core && go test ./internal/server/ -run 'TestGetBooking|TestBookingTenantScopeResolver' -count=1 -v
cd apps/core && grep -rn 'booking\.NewBunStore\|booking\.NewService' internal/server --include='*.go' | grep -v '_test.go'
cd apps/core && go vet ./...
cd apps/core && go test ./internal/server/ ./internal/booking/ -count=1
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-27 | supervisor | Cut as a draft child of TKT-051 | No QA run yet; the ticket is `draft` and not dispatched. |

## Files touched (TKT-051g)

- `docs/tickets/TKT-051g-core-booking-read-transport.md` — created (this cut; commit SHA recorded at close).
- `docs/tickets/TKT-051-client-journey-impl.md` — parent map updated in the same cut (commit SHA recorded at close).
- `docs/tickets/README.md` — index row added in the same cut (commit SHA recorded at close).
- **No code changes yet — cut only.** Expected implementation paths at open: `apps/core/internal/server/server.go`, `apps/core/internal/server/booking_grpc.go`, `apps/core/internal/server/jwt_tenant_interceptor.go` (consumed, not changed), `apps/core/internal/booking/service.go` (ordering), and their tests.

## Risks / open questions

- **Risk (shared registration/auth block).** [TKT-051j](TKT-051j-availability-grpc-registration.md) owns the availability service registration in the same `server.go` block this ticket touches, while this ticket owns the enforced-set swap at `server.go:1122` (`NewAvailabilityBookingSearchEnforcedMethodSet()`). Sequence 051j first, or land the two together: registering availability without the widened enforced set leaves it unauthenticated, and widening the set before registration enforces a method that does not exist. An interleaved edit to the block is recorded, never reverted.
- **Risk (dependency chain).** TKT-051f and TKT-051h must land before this ticket can emit the audit decision and resolve the caller. If either slips, the read path stays refused; this ticket does not stub either seam.
- **Risk (ordering refactor).** Moving the audit decision ahead of `store.Get` touches `booking.Service.Get`, which other callers use. The refactor must preserve the existing authorization and projection semantics and add a test for the unchanged path, not just the new ordering.
- **Risk (tenant id form).** `authz.TenantContext.TenantID` is a UUID string, not a slug. A parse failure must fail closed; falling back to a slug from the request would be a cross-tenant read.
- **Risk (enforced set blast radius).** Widening the enforced set from one method to seven makes the JWT-claims interceptor enforce the tenant context on the booking and availability RPCs. A method that previously passed through unenforced will now be denied without a valid bearer; the adapter tests must cover the positive and negative halves.
- **Risk (store construction).** `booking.NewBunStore` needs a tenant-scoped handle and the store's scope resolver. If the composition root cannot supply it, the read leg must fail closed rather than construct an unscoped store (the same class as ADR-039 D32a).
- **Open question (provider/org read).** The provider and org-admin read cells depend on the missing membership source (ADR-039 D32a/D32c). This ticket lands the consumer/platform read transport; the provider/org half stays refused until TKT-051h's named dependency exists.
- **Risk (create-path envelope).** [TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md) depends on this ticket's production create path for the live wiring; its store-level persistence and gateway forwarding can land first, but a real client envelope is not persisted end to end until the enforced-set swap and caller identity here are live. Sequence 051m's storage after this ticket, or land both in the same window; do not claim an encrypted create from 051m alone.
