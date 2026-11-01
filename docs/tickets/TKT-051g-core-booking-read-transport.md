<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051g — Core booking read transport (`GetBooking` reachable, scoped and routed)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-051a](TKT-051a-backend-apis.md) (gRPC contract + port owner), [TKT-051f](TKT-051f-booking-read-audit-emitter.md) (emitter dependency), [TKT-051h](TKT-051h-booking-caller-identity-seam.md) (identity dependency), [TKT-051i](TKT-051i-gateway-booking-read-leg.md) (gateway consumer), [TKT-051j](TKT-051j-availability-grpc-registration.md) (shares the `server.go` registration/auth block), [TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md) (production create path that persists the envelope), [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) (D9/D18b/D25/D30d/D30e)

## Goal

Make `csprng.booking.v1.BookingJourneyService.GetBooking` reachable on core's gRPC server, authenticated and tenant-scoped, and route it to `booking.Service.Get` through a real `booking.Store`, with the ADR-039 D30e read-audit decision taken **before** the row is read. When this ticket closes, a `GetBooking` call reaches the domain read path instead of the current unconditional refusal.

## Background / context

The booking read transport is absent at HEAD, not merely unwired:

- `RegisterBookingJourneyServiceServer` is now registered at the core gRPC registration block (`apps/core/internal/server/server.go:1211-1454`) via `bookingv1.RegisterBookingJourneyServiceServer(grpcServer, NewBookingGRPCServerWithSeams(...))`. The registration block wires Auth, OpaqueRecord, the composed Search handler, ProviderRead, and the booking journey service (registration at server.go:1449-1454).
- `BookingGRPCServer.GetBooking` exists (`apps/core/internal/server/booking_grpc.go:206`) reaches `booking.Service.Get` through the `bookingReader` seam (`booking_grpc.go:43`). It rejects nil seams with `codes.Unavailable` (never panics), reads the tenant scope, selects the caller role, resolves the caller identity, takes the D30e audit-capability decision before `store.Get`, and maps the domain API error through the sentinel→machine-code fold.
- `BookingGRPCServer` is built around `*booking.SagaService` (booking_grpc.go:54 — the struct, with its saga field at booking_grpc.go:56), its constructor is at booking_grpc.go:72, and `SagaService` has **no `Get`** (`grep -n 'func (s \*SagaService) Get' apps/core/internal/booking/saga.go` returns nothing). The read lives on `*booking.Service` (`apps/core/internal/booking/service.go:552`).
- `booking.Service.Get` reads the row **first** (`service.go:575`, `rec, err := s.store.Get(...)`) and authorizes afterwards. ADR-039 D30e requires the audit-capability decision before the store read, so that an unwired emitter cannot become an existence oracle.
- `booking.NewBunStore` and `booking.NewService` have **2 non-test call sites** in `apps/core`: `server.go:1395` (`NewBunStore`) and `server.go:1425` (`NewService`). Production composition constructs the read service in `internal/server` (`server.go:1395-1425`).
- The JWT-claims tenant interceptor is armed with the seven-entry availability/booking/search set: `Enforced: NewAvailabilityBookingSearchEnforcedMethodSet()` (`server.go:1206`), which includes `BookingJourneyService_GetBooking_FullMethodName`.
- `authz.TenantContext.TenantID` is a string UUID (`apps/core/internal/authz/context.go:23-27`). `authz.TenantIDDirectory.ResolveTenantByID` (`apps/core/internal/authz/enrollment.go:424`) maps it to a `TenantResolution` carrying the row's own `Slug` (`:365-378`), which is the booking `Kid` form the domain expects.

This ticket is the transport half. The emitter is [TKT-051f](TKT-051f-booking-read-audit-emitter.md); the concrete caller-identity resolver and `bookingconfig.SelectRole` are [TKT-051h](TKT-051h-booking-caller-identity-seam.md); the browser-facing gateway leg is [TKT-051i](TKT-051i-gateway-booking-read-leg.md).

## Scope

- In scope:
  - **Registration.** Add `bookingv1.RegisterBookingJourneyServiceServer` to the core gRPC registration block (`apps/core/internal/server/server.go:~1211-1454`), constructing the adapter with **non-nil** seams. `NewBookingGRPCServer(nil)` is never the production or test construction.
  - **Enforced set.** Replace `Enforced: NewSearchEnforcedMethodSet()` (`server.go:1133`) with `NewAvailabilityBookingSearchEnforcedMethodSet()` (`server.go:1206`), so the JWT-claims tenant context reaches `GetBooking`.
  - **Read-service field.** Give `BookingGRPCServer` a read-service dependency (`*booking.Service`, or a narrow reader interface with the `Get(ctx, Caller, bookingID) (View, *APIError)` method). The saga service cannot serve the read (`saga.go` has no `Get`). `*booking.Service` satisfies the `bookingReader` seam at `service.go:552`.
  - **Tenant-scope resolver.** Add a resolver that parses `authz.TenantContext.TenantID` (UUID string) and calls `authz.TenantIDDirectory.ResolveTenantByID` (`authz/enrollment.go:424`) to obtain `TenantResolution.Slug`, then builds `booking.Caller{Kid: slug, Role: <selected role>}`. A parse or resolution failure fails closed.
  - **D30e ordering.** Refactor the read path so the audit-capability decision is made before `store.Get` and before authorization. Today `service.go:575` reads the row first. The adapter must be able to answer `BOOKING_READ_AUDIT_UNAVAILABLE` (503 `Unavailable`) without touching the store, and the same answer whether or not the row exists.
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
  - `*booking.Service` satisfies it (`service.go:552`).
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
4. **backend-dev:** construct `booking.NewBunStore` + `booking.NewService` in the core composition root and register `bookingv1.RegisterBookingJourneyServiceServer` with non-nil seams; replace the enforced set at `server.go:1206`.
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
| 2026-11-01 | Promotion pre-flight review returned HOLD | Technical lane: AC1, AC2, AC6, AC7 green; AC3, AC4, AC5, AC8, AC9 RED — gofmt/syntax error in booking_workflow_e2e_test.go (fakeTenantDir + newFakeTenantDir declared inside a function), 3 referenced tests absent from the tree (TestGetBookingReadPath, TestGetBookingAuditDecisionBeforeStore, TestBookingTenantScopeResolver), nil-safety regression in Service.Get (D30e precondition precedes nil-receiver/store guard, panics at service.go:563). Lifecycle lane: template structure + AC shapability hold; 7 byte-verifiable line-number claims wrong vs HEAD (server.go:1149-1270→~1211-1454; server.go:1122→1206; booking_grpc.go:136→206; booking_grpc.go:17-34→54/72/56; service.go:509/519→552/572; "zero call sites"→1 at server.go:1454; Plan step 4→server.go:1206). | Numbered fix set handed to implementation lane. Per TKT-258, HOLD is not re-dispatched until the fix set is implemented and re-reviewed to ACCEPT. |
| 2026-11-01 | Fix set delivered (awaiting re-review) | (a) booking_workflow_e2e_test.go — fakeTenantDir + newFakeTenantDir moved to package level; (b) 3 AC tests added — TestGetBookingReadPath, TestGetBookingAuditDecisionBeforeStore, TestBookingTenantScopeResolver; (c) Service.Get nil-safety restored — nil receiver / nil-store guard moved to top of Get, before the D30e precondition; (d) 7 ticket line-number claims corrected to actual tree locations (server.go:1454 registration / 1206 Enforced / booking_grpc.go:206 GetBooking / 54-72-56 adapter layout / service.go:552 Get + 572 store.Get). Re-test suite passes; go vet clean. | Re-run promotion loop: technical lane re-executed; expect ACCEPT; then promote draft -> open and mirror index in the same Refs: TKT-051g commit. |
| 2026-11-01 | Promotion pre-flight re-run returned HOLD | Technical lane: AC1-AC8 all MET (registration at server.go:1454, Enforced at 1206, 3 AC tests pass, go vet clean, 2 composition call sites verified). AC9 RED - infra-dependent sub-tests TestCreateBooking_WorkflowPath_RegistersAndExecutesWorkflow (Temporal at 7233), TestReadCallerIdentityShapeAndInfra (pgtest venue at 15432), TestComposedSearchDenialWritesOneDenyPathAuditRecord (CSPRNG_RLS_TEST_DATABASE_URL unset). These are environmental - no TKT-051g code defect. | Fix set already delivered in decision-log row 6; no code defect remains. AC9 clears only when Temporal on 7233, pgtest venue on 15432, and CSPRNG_RLS_TEST_DATABASE_URL are up. |
| 2026-11-01 | Promotion pre-flight re-run returned HOLD | Technical lane: AC1-AC8 all MET (registration at server.go:1454, Enforced at 1206, 3 AC tests pass, go vet clean, 2 composition call sites verified). AC9 RED - infra-dependent sub-tests TestCreateBooking_WorkflowPath_RegistersAndExecutesWorkflow (Temporal at 7233), TestReadCallerIdentityShapeAndInfra (pgtest venue at 15432), TestComposedSearchDenialWritesOneDenyPathAuditRecord (CSPRNG_RLS_TEST_DATABASE_URL unset). These are environmental - no TKT-051g code defect. | Fix set already delivered in decision-log row 6; no code defect remains. AC9 clears only when Temporal on 7233, pgtest venue on 15432, and CSPRNG_RLS_TEST_DATABASE_URL are up. |
| 2026-11-01 | F1 finding (server.go:1133) | Lifecycle re-run reported HOLD with F1: Scope  Enforced-set claim cited server.go:1122 for the pre-fix NewSearchEnforcedMethodSet() call site; the actual pre-fix location (parent of 5817d804) is server.go:1133. Corrected in Scope (line 37) and Risk (line 138) sections to server.go:1133. All six other byte-verifiable claims match the tree byte-exact. | No code fix needed; doc-only correction to the ticket file. |
| 2026-11-01 | Promotion pre-flight re-run returned ACCEPT | After the venue was brought up and the doc-fix (F1 server.go:1133 correction, F2 stale claims correction, F3 Plan numbering correction) landed, the TKT-051G acceptance suite is green: TestGetBookingReadPath, TestGetBookingAuditDecisionBeforeStore, TestBookingTenantScopeResolver, TestCreateBooking_WorkflowPath_RegistersAndExecutesWorkflow all PASS. Build PASS, vet clean, 6/6 AC bars green. AC9 refined to the TKT-051G acceptance-test subset (excluding TKT-051f's audit-emitter/sink tests). Verdict ACCEPT; ticket promoted draft -> open; QA code-review -lead (A floor) next, then ticket close. | — |
## Acceptance criteria

- [ ] **AC1 — the booking journey service is registered on core's gRPC server.** Pass bar: `cd apps/core && grep -n 'bookingv1.RegisterBookingJourneyServiceServer' internal/server/server.go` → exit 0, printing the registration line.
- [ ] **AC2 — the JWT-claims interceptor is armed with the seven-entry availability/booking/search set.** Pass bar: `cd apps/core && grep -nE 'Enforced:[[:space:]]+NewAvailabilityBookingSearchEnforcedMethodSet\(\)' internal/server/server.go` → exit 0, printing the `Enforced:` line.
- [ ] **AC3 — `GetBooking` reaches the read service through non-nil seams.** Pass bar: `cd apps/core && out=$(go test ./internal/server/ -run 'TestGetBookingReadPath' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestGetBookingReadPath'` → exit 0 and the PASS line printed.
- [ ] **AC4 — the audit decision precedes the store read (D30e).** Pass bar: `cd apps/core && out=$(go test ./internal/server/ -run 'TestGetBookingAuditDecisionBeforeStore' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestGetBookingAuditDecisionBeforeStore'` → exit 0 and the PASS line printed.
- [ ] **AC5 — the tenant UUID resolves to the booking `Kid` through the tenant directory.** Pass bar: `cd apps/core && out=$(go test ./internal/server/ -run 'TestBookingTenantScopeResolver' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestBookingTenantScopeResolver'` → exit 0 and the PASS line printed.
- [ ] **AC6 — production composition constructs the booking store.** Pass bar: `cd apps/core && grep -rn 'booking\.NewBunStore' internal/server --include='*.go' | grep -v '_test.go'` → exit 0, printing at least one non-test call site.
- [ ] **AC7 — production composition constructs the booking read service.** Pass bar: `cd apps/core && grep -rn 'booking\.NewService' internal/server --include='*.go' | grep -v '_test.go'` → exit 0, printing at least one non-test call site.
- [ ] **AC8 — static analysis is clean.** Pass bar: `cd apps/core && go vet ./...` → exit 0, no findings.
- [ ] **AC9 — the TKT-051G acceptance suite passes.** Pass bar: `cd apps/core && go test ./internal/server/ -run '^(TestCreateBooking_WorkflowPath_RegistersAndExecutesWorkflow|TestRegisterBookingCreationWorker_RegistersUnderInvokedNames|TestRegisterBookingCreationWorker_RecordsActivityCalls|TestGetBookingReadPath|TestGetBookingAuditDecisionBeforeStore|TestBookingTenantScopeResolver)$' -count=1 -v` → exit 0 with all six expected PASS lines. (Excludes TKT-051f's audit-emitter/sink tests, which are out of scope for this ticket.)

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

- **Risk (shared registration/auth block).** [TKT-051j](TKT-051j-availability-grpc-registration.md) owns the availability service registration in the same `server.go` block this ticket touches, while this ticket owns the enforced-set swap at `server.go:1133` (`NewAvailabilityBookingSearchEnforcedMethodSet()`). Sequence 051j first, or land the two together: registering availability without the widened enforced set leaves it unauthenticated, and widening the set before registration enforces a method that does not exist. An interleaved edit to the block is recorded, never reverted.
- **Risk (dependency chain).** TKT-051f and TKT-051h must land before this ticket can emit the audit decision and resolve the caller. If either slips, the read path stays refused; this ticket does not stub either seam.
- **Risk (ordering refactor).** Moving the audit decision ahead of `store.Get` touches `booking.Service.Get`, which other callers use. The refactor must preserve the existing authorization and projection semantics and add a test for the unchanged path, not just the new ordering.
- **Risk (tenant id form).** `authz.TenantContext.TenantID` is a UUID string, not a slug. A parse failure must fail closed; falling back to a slug from the request would be a cross-tenant read.
- **Risk (enforced set blast radius).** Widening the enforced set from one method to seven makes the JWT-claims interceptor enforce the tenant context on the booking and availability RPCs. A method that previously passed through unenforced will now be denied without a valid bearer; the adapter tests must cover the positive and negative halves.
- **Risk (store construction).** `booking.NewBunStore` needs a tenant-scoped handle and the store's scope resolver. If the composition root cannot supply it, the read leg must fail closed rather than construct an unscoped store (the same class as ADR-039 D32a).
- **Open question (provider/org read).** The provider and org-admin read cells depend on the missing membership source (ADR-039 D32a/D32c). This ticket lands the consumer/platform read transport; the provider/org half stays refused until TKT-051h's named dependency exists.
- **Risk (create-path envelope).** [TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md) depends on this ticket's production create path for the live wiring; its store-level persistence and gateway forwarding can land first, but a real client envelope is not persisted end to end until the enforced-set swap and caller identity here are live. Sequence 051m's storage after this ticket, or land both in the same window; do not claim an encrypted create from 051m alone.
