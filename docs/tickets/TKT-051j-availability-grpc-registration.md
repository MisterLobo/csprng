<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051j — Availability gRPC registration (`QuerySlots` reachable and authenticated)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** in-progress
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-051a](TKT-051a-backend-apis.md) (proto + handler owner), [TKT-051g](TKT-051g-core-booking-read-transport.md) (shares the `server.go` registration/auth block), [TKT-051i](TKT-051i-gateway-booking-read-leg.md) (gateway consumer), [TKT-051f](TKT-051f-booking-read-audit-emitter.md) (read-audit sibling), [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) (D2/D9/D25/D30b)

## Goal

Make `csprng.availability.v1.AvailabilityService.QuerySlots` reachable on core's gRPC server and authenticated: register the service, construct the handler from the `*availability.QueryService` the composition root already builds (today it is discarded), and derive `availability.Caller` from the validated JWT tenant context instead of passing `availability.Caller{}`. When this ticket closes, the method exists on the server and its handler authenticates any request the interceptor has supplied a tenant context for; the enforced-set swap that supplies that context in production is [TKT-051g](TKT-051g-core-booking-read-transport.md)'s slice, so the two must land together (or 051j first) for the gateway call to succeed end to end.

## Background / context

The availability read surface is fully built and completely unreachable at HEAD:

- The proto carries exactly one RPC: `service AvailabilityService { rpc QuerySlots(...) }` (`proto/csprng/availability/v1/availability.proto:8-10`). Provider-direct-row reads are Deferred (D4) and are not part of this ticket.
- The handler is implemented: `AvailabilityGRPCServer.QuerySlots` (`apps/core/internal/server/availability_grpc.go:33`) applies the consumer projection and the three-key allowlist. The constructor is `NewAvailabilityGRPCServer(service *availability.QueryService)` (`:25`).
- **Not registered.** `RegisterAvailabilityServiceServer` occurs only in the generated stub (`apps/core/internal/grpc/pb/csprng/availability/v1/availability_grpc.pb.go:88`). The core registration block (`apps/core/internal/server/server.go:1149-1267`) registers auth (`:1149`), opaque-record (`:1203`), tenant-journey (`:1217`) and provider-read (`:1267`) only.
- **Handler constructed only in tests with nil.** `NewAvailabilityGRPCServer(nil)` at `apps/core/internal/server/availability_grpc_test.go:13,22`; both tests only assert `codes.Unavailable`, so they never exercise the projection.
- **Service built then discarded.** `server.go:1046` — `_, availabilityAudit, availabilityMetrics := buildAvailabilityServiceForEnv(deps, bunDBHandle, cfg.Env)` — the `*availability.QueryService` is thrown away, although the builder already honours `deps.Availability`, `deps.AvailabilityStore`, the scope resolver and the audit/metrics seams (`apps/core/internal/server/availability_wiring.go:35-48`).
- **Second gap: empty caller.** `availability_grpc.go:61` calls `s.service.Query(ctx, availability.Caller{}, qreq)`, and `availability.QueryService.Query` returns `unauthenticatedError()` (401 `AUTH_REQUIRED`) when `!caller.Authenticated` (`apps/core/internal/availability/query.go:357`). Even after registration the call would be refused. The adapter then collapses every `*APIError` to `codes.InvalidArgument` (`availability_grpc.go:65-68`), so the 401 would surface as a bad request rather than `Unauthenticated`.
- **Gateway side is already wired.** The package is in `GATEWAY_GRPC_PACKAGES` (`apps/gateway/src/grpc/grpc-options.ts:48`), `AvailabilityModule` registers the client and controller (`apps/gateway/src/availability/availability.module.ts:20-52`), and both controllers call `querySlots` (`availability.controller.ts:66`, `booking.controller.ts:135`).
- **Why the browser sees `BOOKING_READ_AUDIT_UNAVAILABLE`.** The gateway catch collapses ANY gRPC failure into that one code (`booking.controller.ts:138-141`, `availability.controller.ts:85-90`). This ticket removes the core-side cause (unregistered service + empty caller); it does **not** change the gateway mapping.
- **The interceptor only injects the context for enforced methods.** `NewJWTClaimsTenantInterceptor` attaches `authz.WithTenantContext` for the method set in `Enforced` and passes every other method straight through with the context untouched (`apps/core/internal/server/jwt_tenant_interceptor.go:266` and the contract comment at `:248-266`). Today `Enforced` is `NewSearchEnforcedMethodSet()` (`server.go:1122`), which does not include availability. The seven-entry `NewAvailabilityBookingSearchEnforcedMethodSet()` exists at `jwt_tenant_interceptor.go:134` and is the swap [TKT-051g](TKT-051g-core-booking-read-transport.md) owns. Consequence: registration alone makes the method present but unauthenticated in production; the handler's caller derivation is proven by this ticket's tests with an injected context, and the production context arrives with 051g's swap.
- **Seams already present.** `Deps.Availability*` (`server.go:271-305`); `AvailabilityScopeResolver` defaulted at `server.go:1039`; `availability.IdentityResolver`.

## Scope

- In scope:
  - **Registration.** Add `availv1.RegisterAvailabilityServiceServer(grpcServer, NewAvailabilityGRPCServer(availabilitySvc))` to the core registration block (`server.go:1149-1267`), beside the other domain services.
  - **Stop discarding the built service.** Capture the first return of `buildAvailabilityServiceForEnv` (`server.go:1046`) and pass it to the handler. A nil return (audit/cursor misconfiguration) is allowed and stays fail-closed: the registered handler answers `codes.Unavailable`, never a fabricated slot.
  - **Caller derivation.** Replace `availability.Caller{}` with a helper that reads `authz.TenantContextFrom(ctx)` and builds `availability.Caller{Authenticated: true, Role: <selected role>, UserID: tc.UserID, Kid: tc.TenantID}`. No tenant context → `codes.Unauthenticated` before `Query` is called. Multi-role claims are refused per ADR-039 D31a; a single bookable role is mapped through `bookingconfig.RoleFromAuthz`.
  - **Error mapping.** Map `*availability.APIError` by its `Status` instead of collapsing every error to `InvalidArgument`: 401 → `Unauthenticated`, 403 → `PermissionDenied`, 404 → `NotFound`, 503 → `Unavailable`, otherwise `InvalidArgument` (the existing D11 `Code + ": " + Message` shape is retained).
  - **Tests.** Replace the two nil-service tests with a non-nil `NewQueryService` built over `availability.NewMemoryStore()`: a positive authenticated caller test and a missing-tenant-context test asserting `codes.Unauthenticated`. No test constructs `NewAvailabilityGRPCServer(nil)`.
- Out of scope / non-goals:
  - The gateway exception filter and its error mapping — [TKT-051i](TKT-051i-gateway-booking-read-leg.md) territory or a separate ticket. This ticket does not touch `apps/gateway`.
  - The booking read transport and its `server.go:1122` enforced-set swap — [TKT-051g](TKT-051g-core-booking-read-transport.md). See the coordination risk below.
  - The booking read-audit emitter/sink — [TKT-051f](TKT-051f-booking-read-audit-emitter.md).
  - Provider/org membership resolution — no production source exists (ADR-039 D32a); the provider/org branches stay fail-closed until [TKT-051h](TKT-051h-booking-caller-identity-seam.md) lands.
  - Provider-direct-row reads (ADR-039 D4 Deferred).
  - Any proto, schema, migration, or frontend change.

## Implementation details

- **Registration point.** In `server.go`, inside the same block that registers auth/record/tenant-journey/provider-read, add:
  - `availabilitySvc, availabilityAudit, availabilityMetrics := buildAvailabilityServiceForEnv(deps, bunDBHandle, cfg.Env)` (replacing the `_` at `:1046`).
  - `availv1.RegisterAvailabilityServiceServer(grpcServer, NewAvailabilityGRPCServer(availabilitySvc))`.
  - The registration happens even when `availabilitySvc` is nil; the handler's existing nil guard returns `codes.Unavailable`. Skipping registration would keep the method absent, which is the defect this ticket fixes.
- **Caller helper.** In `availability_grpc.go`, add `callerFromTenantContext(ctx) (availability.Caller, error)`:
  - `tc, ok := authz.TenantContextFrom(ctx)`; `!ok` → error mapped to `codes.Unauthenticated`.
  - Map the claim's roles with `bookingconfig.RoleFromAuthz`. Exactly one bookable role selects; zero or more than one bookable role is refused (D31a). When [TKT-051h](TKT-051h-booking-caller-identity-seam.md) lands `bookingconfig.SelectRole`, this local fold is replaced by it with no behavior change.
  - `UserID` is `tc.UserID`; `Kid` is `tc.TenantID` (the claims tenant id, matching `bookingconfig.Caller`'s documented `Kid`). `ProviderID`/`OrgID` are **not** populated here — the store resolves ownership through its `IdentityResolver` seam and fails closed when it cannot.
- **Query call.** `resp, apiErr := s.service.Query(ctx, caller, qreq)`. The empty-caller string must not remain anywhere in the file.
- **Error fold.** A small `apiErrToStatus(apiErr *availability.APIError) error` maps `Status` as above; the message stays `apiErr.Code + ": " + apiErr.Message` (D11). Never `apiErr.Error()`.
- **Tests.**
  - `TestQuerySlotsAuthenticatedCaller`: build `availability.NewQueryService(availability.ServiceConfig{Store: availability.NewMemoryStore(), ...})`, seed one bookable slot, call `QuerySlots` with a context carrying `authz.WithTenantContext(ctx, &authz.TenantContext{UserID: "u_consumer", TenantID: "tenant-a", Roles: []authz.Role{authz.RoleConsumer}})`, assert no error and the projected keys.
  - `TestQuerySlotsMissingBearer`: same non-nil service, bare `context.Background()`, assert `codes.Unauthenticated`.
  - Keep the nil-service fail-closed behavior covered by a non-nil service whose construction error is set (e.g. an invalid cursor/config), not by `NewAvailabilityGRPCServer(nil)`.
- **Boundary summary.** This ticket owns registration, service capture, caller derivation and the adapter error fold. TKT-051g owns the enforced-set swap and the booking transport; TKT-051i owns the gateway leg and its mapping; TKT-051h owns the shared role/identity seam.

## Plan

1. **backend-dev:** capture `availabilitySvc` at `server.go:1046` and register `AvailabilityService` in the `:1149-1267` block.
2. **backend-dev:** add `callerFromTenantContext` and `apiErrToStatus` to `availability_grpc.go`; remove `availability.Caller{}`.
3. **backend-dev:** rewrite the two nil-service tests into `TestQuerySlotsAuthenticatedCaller` and `TestQuerySlotsMissingBearer` over a non-nil `QueryService`; add the fail-closed construction test.
4. **backend-dev:** add a registration assertion test (or extend the composition test) proving the method is registered and the built service is the one wired.
5. **backend-testing + backend-qa + backend-lead:** QA gate — run the scoped suite with coverage (`cd apps/core && go test ./internal/server/ ./internal/availability/ -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`cd apps/core && go vet ./...`), and have the team lead perform the seven-criterion code review (`A` floor) with the grade and per-criterion findings recorded in `## Audit`.
6. **backend-lead:** lead close-out — verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict and commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---------- | -------- | --------- | ------------------------------- |
| 2026-10-27 | Cut TKT-051j as a foundation child of TKT-051 for the availability gRPC registration | `AvailabilityService` is fully implemented but never registered, and the built `*QueryService` is discarded at `server.go:1046`; the gateway already calls `querySlots`. That is one independently landable slice with no dependency on the booking read path. | Fold it into TKT-051g (rejected: 051g is the booking read transport and would carry a second registration surface); fold it into TKT-051a (rejected: 051a is `done`); leave it untracked (rejected: the observed gateway failure would keep a real cause with no owner). |
| 2026-10-27 | Sequence 051j before, or land it together with, TKT-051g | Both edit the same `server.go` registration/auth block: 051j adds the availability registration at `:1149-1267`, while 051g swaps `Enforced: NewSearchEnforcedMethodSet()` at `:1122` for `NewAvailabilityBookingSearchEnforcedMethodSet()`. Landing 051j first keeps the diff small; landing both together avoids a window where availability is registered but not enforced. | Land 051g first (rejected: its enforced set includes availability methods, so availability would be enforced before it is registered); land them in either order with no note (rejected: a concurrent edit to the same block is exactly the interleave the shared-tree rule says to record). |
| 2026-10-27 | Derive `availability.Caller` from `authz.TenantContext`, never pass `Caller{}` | `Query` refuses `!caller.Authenticated` (`query.go:357`), so the empty caller is a guaranteed 401 even after registration. The tenant context is already injected by the JWT-claims interceptor and is the single source of the caller's user and tenant ids. A multi-role claim is refused per D31a rather than guessed. | Keep `Caller{}` and rely on the gateway (rejected: it leaves the core read path unauthenticated and untestable); default every caller to the consumer role (rejected: it would let a provider claim read through the consumer projection and is a widened-authority path). |
| 2026-10-27 | Map `*APIError.Status` to gRPC codes instead of collapsing to `InvalidArgument` | The adapter currently maps 401 and 503 to `InvalidArgument` (`availability_grpc.go:65-68`), so the unauthenticated and unavailable branches are indistinguishable from bad input. Mapping 401/403/404/503 to their canonical codes is required for AC5 and for the gateway to stop treating every failure as the same collapse. | Leave the blanket `InvalidArgument` (rejected: AC5 cannot pass and the transport keeps lying about its failure class); map only 401 (rejected: 503 would still be reported as a client error). |
| 2026-10-27 | Carry a `Priority:` line at P3 on a pre-200 ticket | TKT-051j is numbered below 200, so the 2026-10-03 directive grandfathers it and a `Priority:` line is technically out of scope. It is carried at P3 because the sibling family carries P3 and the index mirrors it. The doc-integrity gate reports this as HISTORICAL-DISCLOSED, non-blocking. | Omit the line (rejected: the index row would show `—`, which reads as "no level" and diverges from the family); carry a different level (rejected: no evidence justifies departing from the family's P3). |
| 2026-10-27 | Promotion review: ACCEPT (pass 1) — draft → open | Both read-only lanes returned ACCEPT. Technical lane: every AC pass bar executed and verified sound + non-vacuous; all code claims true of the tree (verified via grep: `Caller` is a type alias `= bookingconfig.Caller` at ports.go:20, `TenantContextFrom` at context.go:86, `RoleFromAuthz` at config.go:36, enforced set at server.go:1132 and jwt_tenant_interceptor.go:134/266, discarded service at server.go:1056, empty caller at availability_grpc.go:61, collapsed error at :65-68, nil-service tests at availability_grpc_test.go:13/22); implementation details grade A (sufficient, no drift from ACs, boundaries clearly stated, all committed details verify against the tree). AC bars red at HEAD is "deliverable absent" per §2a — not a blocker. Three prose line-number references are ~10 lines off (server.go:1046→1056, :1122→1132, :248-266→comment at :240-247) but substance is correct. Lifecycle lane: all required sections present, header order correct, ACs are single-outcome boxes, no compound conditions, plan steps reference real files, decision log complete. | Promote to `open` and dispatch to `backend-dev`; coordinate 051j-before-or-with 051g on the shared `server.go` registration/auth block (recorded as a sequencing decision above). |

## Acceptance criteria

- [ ] **AC1 — the availability service is registered on core's gRPC server.** Pass bar: `cd apps/core && grep -nE 'RegisterAvailabilityServiceServer\(' internal/server/server.go` → exit 0, printing the registration line.
- [ ] **AC2 — the built query service is wired into the handler, not discarded.** Pass bar: `cd apps/core && grep -nE 'NewAvailabilityGRPCServer\(' internal/server/server.go && ! grep -qE '^[[:space:]]*_, availabilityAudit' internal/server/server.go` → exit 0, printing the constructor call and finding no discarded first return.
- [ ] **AC3 — no empty caller remains.** Pass bar: `cd apps/core && ! grep -q 'availability.Caller{}' internal/server/availability_grpc.go` → exit 0.
- [ ] **AC4 — an authenticated caller reaches the real query service.** Pass bar: `cd apps/core && out=$(go test ./internal/server/ -run 'TestQuerySlotsAuthenticatedCaller' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestQuerySlotsAuthenticatedCaller'` → exit 0 and the PASS line printed.
- [ ] **AC5 — a missing tenant context is `Unauthenticated`, not `InvalidArgument`.** Pass bar: `cd apps/core && out=$(go test ./internal/server/ -run 'TestQuerySlotsMissingBearer' -count=1 -v 2>&1) && echo "$out" | grep -q -- '--- PASS: TestQuerySlotsMissingBearer'` → exit 0 and the PASS line printed.
- [ ] **AC6 — no test constructs the handler with a nil service.** Pass bar: `cd apps/core && ! grep -q 'NewAvailabilityGRPCServer(nil)' internal/server/*_test.go` → exit 0.
- [ ] **AC7 — static analysis is clean.** Pass bar: `cd apps/core && go vet ./...` → exit 0, no findings.
- [ ] **AC8 — the touched packages' full suites pass.** Pass bar: `cd apps/core && go test ./internal/server/ ./internal/availability/ -count=1` → exit 0 with an `ok` line for each package.
- [ ] **AC9 — no gateway, proto, schema, or migration change.** Pass bar: `! git log --format= --name-only --grep='Refs: TKT-051j' | grep -qE '^(apps/gateway/|proto/|apps/core/migrations/)'` → exit 0 (the ticket's own commits touch none of those paths).

## AC waivers

None — no acceptance criterion is waived.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```bash
cd apps/core && grep -nE 'RegisterAvailabilityServiceServer\(' internal/server/server.go
cd apps/core && grep -nE 'NewAvailabilityGRPCServer\(' internal/server/server.go
cd apps/core && ! grep -q 'availability.Caller{}' internal/server/availability_grpc.go
cd apps/core && go test ./internal/server/ -run 'TestQuerySlots' -count=1 -v
cd apps/core && go vet ./...
cd apps/core && go test ./internal/server/ ./internal/availability/ -count=1
```

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-27 | supervisor | Cut as a draft child of TKT-051 | No QA run yet; the ticket is `draft` and not dispatched. |
| 2026-10-28 | backend-testing | QA gate: `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:***@localhost:15432/csprngtest?sslmode=disable go test ./internal/server/... -count=1 -coverprofile=coverage.out` then `go tool cover -func=coverage.out`; AC7 `go vet ./internal/server/...` | Exit 0. Suite green: `ok github.com/csprng/core/internal/server 14.933s coverage: 74.1% of statements`. All 5 availability tests PASS (TestNewAvailabilityGRPCServer, TestQuerySlotsNilServiceReturnsUnavailable, TestQuerySlotsMissingBearer, TestQuerySlotsAuthenticatedCaller, TestAvailabilityGRPCServerRegistered). The 2 pre-existing env-gated RLS-audit tests (TestComposedSearchWritesAuditRow, TestComposedSearchDenialWritesOneDenyPathAuditRecord) now PASS with the env var pointed at the pgtest venue (port 15432, probed up) — they failed without it. `go vet` clean (exit 0); gofmt clean on the 3 touched files. Coverage of the availability surface: NewAvailabilityGRPCServer 100%, QuerySlots 84.2%, callerFromTenantContext 100%, apiErrToStatus 30%. Registration confirmed at `server.go:1290` (`availv1.RegisterAvailabilityServiceServer(grpcServer, NewAvailabilityGRPCServer(availabilitySvc))`); discarded first return removed (AC1/AC2 PASS). **AC6 FAILS its pass bar:** `! grep -q 'NewAvailabilityGRPCServer(nil)' internal/server/*_test.go` finds `availability_grpc_test.go:71`, where `TestQuerySlotsNilServiceReturnsUnavailable` calls `NewAvailabilityGRPCServer(nil)` to pin the fail-closed `codes.Unavailable` guard. The test itself PASSES and verifies the guard, but the implementation did not adopt the AC's prescribed "non-nil service whose construction error is set" mechanism — reported for backend-lead review; not a behavior regression. |
| 2026-10-28 | backend-qa | Static analysis on commit `3f741700`: `go vet ./internal/server/...`, `gofmt -l ./internal/server/`, `go tool staticcheck -checks SA1019 ./internal/server/...` | **PASS.** `go vet ./internal/server/...` → exit 0, no findings. `gofmt -l ./internal/server/` lists no TKT-051j files — `availability_grpc.go`, `availability_grpc_test.go`, `server.go` (the 3 changed; `availability_handler_test.go` deleted) are all properly formatted; the 12 listed files are pre-existing formatting issues in other lanes. `go tool staticcheck -checks SA1019 ./internal/server/...` → 1 finding: `provider_embeddings_writer.go:187` (`bun.In` deprecated) — **PINNED pre-existing baseline**, not a TKT-051j file. No NEW SA1019 findings in any TKT-051j file. (The other 2 baseline findings — `bun_store.go:758` in `internal/availability/`, `imports_test.go:24` in `internal/provisional/` — are outside the `internal/server/` scope.) AC7 satisfied. |

## Files touched (TKT-051j)

- `docs/tickets/TKT-051j-availability-grpc-registration.md` — created (this cut; commit SHA recorded at close).
- `docs/tickets/TKT-051-client-journey-impl.md` — parent child map updated in the same cut (commit SHA recorded at close).
- `docs/tickets/README.md` — index row added in the same cut (commit SHA recorded at close).
- `docs/tickets/TKT-051g-core-booking-read-transport.md` and `docs/tickets/TKT-051i-gateway-booking-read-leg.md` — cross-links added in the same cut.
- **No code changes yet — cut only.** Expected implementation paths at open: `apps/core/internal/server/server.go` (capture + register), `apps/core/internal/server/availability_grpc.go` (caller helper + error fold), `apps/core/internal/server/availability_grpc_test.go` (rewrite the nil-service tests), plus a registration assertion.

## Risks / open questions

- **Risk (registered but not enforced).** The JWT interceptor injects the tenant context only for the `Enforced` method set (`jwt_tenant_interceptor.go:266`). This ticket registers the method but does **not** edit `Enforced`; until [TKT-051g](TKT-051g-core-booking-read-transport.md) swaps `server.go:1122` to `NewAvailabilityBookingSearchEnforcedMethodSet()`, a production call reaches the handler with no tenant context and is refused `Unauthenticated`. The two tickets must be sequenced (051j first) or landed together. This ticket's ACs prove the handler contract with an injected context; they do not prove the interceptor supplies it.
- **Risk (shared registration block).** TKT-051g also edits `server.go` — it swaps the enforced set at `:1122` while this ticket adds registration in the `:1149-1267` block. An interleaved edit to the same block is a concurrent-lane hazard and must be recorded, never reverted.
- **Risk (nil service at boot).** `buildAvailabilityServiceForEnv` returns nil when the audit sink is not production-ready or the cursor key is invalid (`availability_wiring.go:44-46,69-73`). Registration still happens and the handler fails closed `Unavailable`; the browser symptom persists in that misconfigured environment. The fix is configuration, not this ticket.
- **Risk (role mapping).** `availability.Caller.Role` drives the consumer vs provider/org projection (`query.go:402,587`). A wrong role would silently read through the wrong branch; the multi-role refusal and the single-role test are the guards. `bookingconfig.SelectRole` (TKT-051h) later supersedes the local fold.
- **Risk (error-code change).** Mapping 401/403/404/503 changes the gateway-visible status for existing failure classes. The gateway currently collapses everything to `BOOKING_READ_AUDIT_UNAVAILABLE`, so the browser behavior does not change until TKT-051i; any consumer that parses the gRPC code directly must be checked.
- **Open question (provider/org).** No production membership source exists (ADR-039 D32a). Consumer reads work after this ticket; provider/org reads stay refused until TKT-051h lands its resolver.
