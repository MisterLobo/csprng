<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Dev-only consumer RPC for booking payment simulation

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security, booking
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter only); security (pre-flight technical, from the `security` tag); backend-qa (pre-flight lifecycle, from the roster); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); backend-lead (closer, pending)
- **Created:** 2026-11-25
- **Linked sessions:** `docs/sessions/2026-11-25.md`

## Goal

An authenticated, dev-only Core RPC lets a consumer advance one of their own `PENDING` bookings by invoking the noop advance seam from [TKT-156e](TKT-156e-noop-booking-payment-advance.md) (now `done`). It is a member of the JWT-claims enforced set, derives tenant and consumer from validated claims, and is unreachable in production at both the handler and the wiring seam. No Stripe API call occurs.

## Requirements

- **R1 — New RPC, not the excluded stub.** Add `SimulateBookingPayment` to `BookingJourneyService`. Do **not** reuse `ApplyPaymentSignal`, which is deliberately OUT of the enforced set by [ADR-039 D9a(b)](../adr/ADR-039-client-journey-booking-slots-transport.md); its certified `require.False` assertion stays byte-unchanged. Supersedes: none
- **R2 — Enforced tenancy.** The new method is added to `NewAvailabilityBookingSearchEnforcedMethodSet`, so tenant and consumer come from validated JWT claims. Supersedes: ADR-039 D9a(b) ("exactly SEVEN entries" + closed five-method booking enumeration, `ADR-039:201,206`), via the user's 2026-11-25 ratifying ruling for the dev consumer-simulation entry point, recorded in this ticket's Decision log. The `ApplyPaymentSignal` half of D9a(b) is untouched (R1).
- **R3 — Consumer ownership, derived not hardcoded.** The handler derives the role from validated claims via `bookingconfig.SelectRole(tc.Roles)` (which returns `(Role, bool)`) and refuses when the boolean is false or the role is not `booking.RoleConsumer`. It builds the caller with the established `s.writeCaller(ctx, rpc)` method and reads the row through `s.read.Get(ctx, caller, bookingID)` — tenant scope is enforced by the `Caller` passed to `Get`, never a raw kid string. Only a server-derived `caller.ConsumerID` equal to `row.ConsumerID` is admitted; every other caller gets `codes.PermissionDenied` with a mask-only reason and no state change. Supersedes: none
- **R4 — Dev-only fail-closed.** The handler refuses in production before any read or write; the selector's orchestrator handle is installed only outside prod and stays nil in prod. Refusal is a controlled gRPC error with a mask-only reason. Supersedes: none
- **R5 — Delegates, does not reimplement.** The handler calls the TKT-156e orchestrator's `Advance` through a carrier field on `BookingGRPCServer`; it contains no copy of `ApplyPaymentSignal`, `Sign`, `Transition`, or timer logic. Supersedes: none
- **R6 — No wire data beyond the booking id.** The request declares `string booking_id = 1` only — no amount, currency, status, event id, role, consumer id, tenant id, user id, kid, or caller field. Supersedes: none
- **R7 — No schema surface.** No model, migration, or stored column. Supersedes: none

## Background / context

Sibling of [TKT-156e](TKT-156e-noop-booking-payment-advance.md) (core noop adapter + A1 signal minter + instant timers, `done`), cut on the user's 2026-11-25 ruling that a consumer clicks a bookings-page button to advance the booking as if payment happened, with no Stripe calls. [TKT-156g](TKT-156g-simulate-payment-gateway-web.md) owns the Gateway route and web button; this ticket owns the Core endpoint and its wiring carrier only.

Evidence for R1: [`booking_grpc.go:753-757`](../../apps/core/internal/server/booking_grpc.go#L753) is a refuse-only stub whose comment says it is "deliberately OUT of the JWT-claims interceptor's enforced set (D10/D10b/D9a(b))"; [`jwt_tenant_interceptor.go:165`](../../apps/core/internal/server/jwt_tenant_interceptor.go#L165) repeats the exclusion and [`jwt_tenant_interceptor_test.go:469`](../../apps/core/internal/server/jwt_tenant_interceptor_test.go#L469) asserts it with `require.False`. Reusing that method would reverse an ADR-039 pin and a certified test. The enforced-set count assertion at [`jwt_tenant_interceptor_test.go:437`](../../apps/core/internal/server/jwt_tenant_interceptor_test.go#L437) must move from 22 to 23 when this method joins.

## Scope

- In scope: the proto method and regenerated Go stubs; its enforced-set entry and the count-assertion update; the gRPC handler with claim-derived consumer ownership and prod refusal; the orchestrator carrier field on `BookingGRPCServer`, its setter in `booking_payment_advance.go`, and the non-prod-only install at `server.go:1847`; hermetic tests.
- Out of scope: the noop adapter/orchestrator internals (TKT-156e), the Gateway REST route and bookings-page button (TKT-156g), any Stripe call, any schema change, any change to the enforced set's existing entries, and any change to `ApplyPaymentSignal` or its OUT assertion.

### Interface boundaries consumed

- TKT-156e orchestrator ([`booking_payment_advance.go:150`](../../apps/core/internal/server/booking_payment_advance.go#L150)) — **owned by TKT-156e;** this ticket adds the carrier field/setter and calls `Advance`. It does not change the orchestrator's internals.
- `bookingIdentityResolver` ([`booking_wiring.go:23-115`](../../apps/core/internal/server/booking_wiring.go#L23)) — **owned by the server lane;** this ticket does not call it directly; `s.writeCaller` owns resolution.
- `s.writeCaller(ctx, rpc)` ([`booking_grpc.go:584`](../../apps/core/internal/server/booking_grpc.go#L584)) — **owned by the server lane;** reused unchanged. It internally derives the role, resolves identity and validates the tenant directory; this ticket does not duplicate those steps.
- `bookingReader.Get(ctx, booking.Caller, bookingID) (booking.View, *booking.APIError)` ([`booking_grpc.go:44-45`](../../apps/core/internal/server/booking_grpc.go#L44)) — **owned by the booking lane;** reused with a server-derived `Caller`; tenant scope is enforced there.
- `bookingconfig.SelectRole(roles []authz.Role) (Role, bool)` ([`select_role.go:16`](../../apps/core/internal/bookingconfig/select_role.go#L16)) — **owned by the bookingconfig lane;** reused with the boolean honored.
- `booking.Caller` / `booking.CallerIdentity` ([`authz.go:39`](../../apps/core/internal/booking/authz.go#L39), [`identity_port.go:15`](../../apps/core/internal/booking/identity_port.go#L15)) — **owned by the booking lane;** only the consumed fields `Kid`, `UserID`, `ConsumerID`, `Authenticated` are used; this ticket does not declare an exhaustive field set.
- JWT enforced-set function — **owned by the server/security lane;** this ticket adds one entry, updates the count assertion, and does not alter existing entries or the interceptor's behavior.
- `booking.proto` — **owned by the booking lane;** additive method only; no field on existing messages.

## Implementation details

- `proto/csprng/booking/v1/booking.proto`: add `rpc SimulateBookingPayment(SimulateBookingPaymentRequest) returns (SimulateBookingPaymentResponse)` to `BookingJourneyService`. Declare exactly `message SimulateBookingPaymentRequest { string booking_id = 1; }`; no other field. Response mirrors the booking view shape already used by `ApplyPaymentSignalResponse`. Regenerate Go stubs into `apps/core/internal/grpc/pb/csprng/booking/v1/`. Gateway TS stub regeneration is TKT-156g's half.
- `apps/core/internal/server/jwt_tenant_interceptor.go`: add `bookingv1.BookingJourneyService_SimulateBookingPayment_FullMethodName` to `NewAvailabilityBookingSearchEnforcedMethodSet`. In `jwt_tenant_interceptor_test.go`, change `require.Len(t, set, 22)` at `:437` to `require.Len(t, set, 23)`; keep the `require.False(t, ok, "ApplyPaymentSignal must be OUT of enforced set")` line at `:469` byte-unchanged.
- **Orchestrator carrier** — `apps/core/internal/server/booking_payment_advance.go` / `booking_grpc.go` / `server.go`:
  - Add field `advance *noopBookingAdvance` to `BookingGRPCServer` alongside `timerADelay`/`timerBDelay`, and a setter `func (s *BookingGRPCServer) SetBookingPaymentAdvance(a *noopBookingAdvance)` declared in `booking_payment_advance.go` (mirror the `SetTimerOverride` placement precedent from TKT-156e).
  - At [`server.go:1847`](../../apps/core/internal/server/server.go#L1847), change `if _, err := selectBookingPaymentAdvance(...)` to capture `adv, err := ...` and call `srv.SetBookingPaymentAdvance(adv)` **only outside prod**; the selector already fails closed in prod, so prod leaves the field nil. No other production call site.
- `apps/core/internal/server/booking_simulate_grpc.go` (new) and `booking_simulate_grpc_test.go` (new): handler order, using reuses only —
  1. `checkBookingPaymentNoopGate()` (TKT-156e's env gate) — prod refusal **first**, before any read; log `refusalStateUnchanged=true` after a post-refusal store read proves the row is still `PENDING`, and `adapterConstructed=false` when no adapter was built.
  2. `role, ok := bookingconfig.SelectRole(tc.Roles)`; refuse with `codes.PermissionDenied` and `denial=role-denied` when `!ok` or `role != booking.RoleConsumer`. Do not hardcode the role into identity resolution.
  3. `caller, err := s.writeCaller(ctx, "/csprng.booking.v1.BookingJourneyService/SimulateBookingPayment")` — the established method internally selects the role, resolves the tenant directory and builds `booking.Caller` with `Kid`, `UserID`, `ConsumerID`, `Authenticated`; log `denial=tenant-mismatch` + `tenantMismatch=true` on error. No second `ResolveIdentity` call.
  4. `row, apiErr := s.read.Get(ctx, caller, bookingID)` — `Get` enforces tenant scope through the passed `Caller`; require `caller.ConsumerID != ""` and `caller.ConsumerID == row.ConsumerID`, else `codes.PermissionDenied` with `denial=not-owning-party` and `stateUnchanged=true`. No raw-kid store read.
  5. Require `s.advance != nil` (dev-only carrier), else `codes.Unavailable`; log `delegated=true`; call `view, _, err := s.advance.Advance(ctx, kid, bookingID)` and project the returned `booking.View` into the response — no second store read (the view is authoritative and avoids a stale re-read).

## Plan

1. Cut this ticket and run the two-lane draft pre-flight (`security` from tag; `backend-qa` from roster); record the verdict and flip `Status: draft → open` with the README row mirroring in the same change.
2. Implement the proto addition, enforced-set entry, carrier/wiring, handler and tests (owner: backend-dev); commit with `Refs: TKT-156f`.
3. QA gate: scoped tests with coverage, `go vet`, scoped `staticcheck`, and team-lead code review (`A` floor) recorded in `## Audit`.
4. Lead close-out: tick all ACs, cite commits and QA, flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | Add a new RPC instead of wiring the existing `ApplyPaymentSignal` stub | The stub is deliberately outside the JWT enforced set by ADR-039 D9a(b), with a certified `require.False` test; a consumer button requires validated claims. | Wiring the stub (rejected: reverses an ADR pin and a certified security test); unauthenticated dev route (rejected: bypass surface). |
| 2026-11-25 | Backend and UI split into sibling tickets | User ruling 2026-11-25 ("Split into TKT-156f and TKT-156g"). One ticket = one lane, one close bar; the authz-sensitive endpoint deserves its own review. | Combined ticket (rejected: multi-lane close bar). |
| 2026-11-25 | Applied both pre-flight fix sets: real handler APIs, carrier wiring, ADR supersession marker, enforced-set count, token bars and complete file list | `security` found the pinned `SelectRole`/`writeCaller`/`Get` call shapes did not compile and would skip tenant-directory and caller-based tenant enforcement; `backend-qa` found R2 widened ADR-039 D9a(b) without a marker and AC4b contradicted the 22-entry certification. Fixed by reusing the established seams, naming the ratifying ruling, pinning 22→23, and adding token/anchored bars. | Hardcoding `RoleConsumer` into the resolver (rejected: authz design error); a raw-kid store read (rejected: skips tenant enforcement); double identity resolution (rejected: redundant and divergent). |
| 2026-11-25 | Mark `booking_grpc.go`, `booking_payment_advance.go` and `server.go` as modified, and add `README.md` to Files touched | The carrier field/setter/install must live in those files for the handler to reach the orchestrator; the index row was swept into a foreign lane's commit under `Refs: TKT-316ab`, so this ticket's own landing must list its row. | A package-global orchestrator variable (rejected: ambient state and hidden tenant boundary). |
| 2026-11-25 | Split compound AC8c/8d/10/11 into single-outcome boxes | `backend-qa` found four bars chaining independent checks (delegation + no-money-logic; three carrier greps; file-existence + schema-log; build + vet + staticcheck). Split into AC8c/8d/8e/8f, AC10a/10b and AC11a/11b/11c so each box asserts exactly one checkable outcome; `test -s` guards the negative bar. | Keeping chained `&&` bars (rejected: AC standard rule 1 — one outcome per AC); deleting the checks (rejected: they carry R4/R5/R7 and hygiene). |
| 2026-11-25 | **SUPERSEDES the "one outcome per box" claim in the row above:** AC8f still carried two pass bars; split it into AC8f (setter) and AC8g (install) | Both pre-flight lanes re-read the tree and found the setter grep and the install grep fused in AC8f with two expected outputs. Split into two boxes; `identity_port.go` anchor corrected from `#L10` to `#L15` (`CallerIdentity` is declared at line 15). | Keeping the fused box (rejected: a half-green bar could pass); rewriting the earlier row (rejected: append-only decision log). |
| 2026-11-25 | Named the ratifying user ruling that widens ADR-039 D9a(b)'s closed enforced-set enumeration for this dev-only entry point | User ruling 2026-11-25 ("from the bookings page consumer clicks ... 'Simulate Payment'", then "Split into TKT-156f and TKT-156g") authorizes a consumer-reachable dev simulation; it requires one JWT-enforced RPC, which widens the "exactly SEVEN entries" enumeration. The `ApplyPaymentSignal` half of D9a(b) is preserved byte-for-byte (R1/AC4), so only the count-bearing enumeration changes. | Wiring the deliberately excluded `ApplyPaymentSignal` stub (rejected: reverses the pin and its certified `require.False` test); an unauthenticated dev route (rejected: bypass surface). |
| 2026-11-26 | Promoted TKT-156f from `draft` to `open` on dual pre-flight ACCEPT at HEAD `898b4be4788fbdd6ac0ce3de0bc124cd029dd2fa` | Both promotion-review lanes returned ACCEPT at the cited HEAD: the technical lane `security` (from the `security` tag) graded implementation details `A` with no fix set; the lifecycle lane `backend-qa` returned ACCEPT with no blocking defects. Per the draft→open auto-promotion rule, all-ACCEPT on both halves at one HEAD flips `Status: draft → open` with the README index row mirrored in the same change; ACs stay unticked, dispatch of the build remains the user's explicit ruling, and ADR `reviewed → accepted` stays user-only. | Leaving the ticket `draft` (rejected: contradicts the auto-promotion rule on all-ACCEPT); re-grading the two lanes (rejected: verdicts are ACCEPT and re-grade is outside the cutter's scope); flipping without the README mirror (rejected: the index status cell must flip in the same commit); opening on a mismatched HEAD (rejected: both halves must ACCEPT at the same HEAD). |

## Acceptance criteria

- [x] **AC1 — RPC declared in proto (R1).** Pass bar: `grep -q 'rpc SimulateBookingPayment' proto/csprng/booking/v1/booking.proto && echo OK` → exit 0, output `OK`.
- [x] **AC2 — Go stubs regenerated (R1).** Pass bar: `grep -rq 'SimulateBookingPayment' apps/core/internal/grpc/pb/csprng/booking/v1/ && echo OK` → exit 0, output `OK`.
- [x] **AC3 — Method is in the enforced set (R2).** Pass bar: `grep -q 'BookingJourneyService_SimulateBookingPayment_FullMethodName' apps/core/internal/server/jwt_tenant_interceptor.go && echo OK` → exit 0, output `OK`.
- [x] **AC4 — `ApplyPaymentSignal` OUT assertion is byte-unchanged (R1).** Pass bar: `grep -Fq 'require.False(t, ok, "ApplyPaymentSignal must be OUT of enforced set")' apps/core/internal/server/jwt_tenant_interceptor_test.go && echo OK` → exit 0, output `OK`.
- [x] **AC4b — Enforced-set certification still passes (R1, R2).** Pass bar: `cd apps/core && go test ./internal/server/... -run '^TestEnforcedSetCoversEachService$' -count=1 -v | grep -F -- '--- PASS: TestEnforcedSetCoversEachService'` → exit 0 with that PASS line; the ticket updates `require.Len(t, set, 22)` → `require.Len(t, set, 23)` at `jwt_tenant_interceptor_test.go:437`.
- [x] **AC4c — Count assertion updated (R2).** Pass bar: `grep -Fq 'require.Len(t, set, 23)' apps/core/internal/server/jwt_tenant_interceptor_test.go && echo OK` → exit 0, output `OK`; the OUT assertion of AC4 stays intact.
- [x] **AC5 — New enforced-set test passes (R2).** Pass bar: `cd apps/core && go test ./internal/server/... -run '^TestSimulateBookingPayment_EnforcedSet$' -count=1 -v | grep -F -- '--- PASS: TestSimulateBookingPayment_EnforcedSet'` → exit 0 with that PASS line.
- [x] **AC6 — Prod refusal (R4).** Pass bar: `cd apps/core && go test ./internal/server/... -run '^TestSimulateBookingPayment_ProdRefuses$' -count=1 -v | grep -F -- '--- PASS: TestSimulateBookingPayment_ProdRefuses'` → exit 0 with that PASS line.
- [x] **AC6b — Refusal changes no state and builds no adapter (R4).** Pass bar: `cd apps/core && go test ./internal/server/... -run '^TestSimulateBookingPayment_ProdRefuses$' -count=1 -v | grep -Ec 'refusalStateUnchanged=true|adapterConstructed=false'` → exit 0, output `2`; see AC6 for the test's PASS line.
- [x] **AC7 — Consumer ownership is enforced (R3).** Pass bar: `cd apps/core && go test ./internal/server/... -run '^TestSimulateBookingPayment_ConsumerOwnership$' -count=1 -v | grep -F -- '--- PASS: TestSimulateBookingPayment_ConsumerOwnership'` → exit 0 with that PASS line.
- [x] **AC7b — Denial reasons are token-enforced (R3).** Pass bar: `cd apps/core && go test ./internal/server/... -run '^TestSimulateBookingPayment_ConsumerOwnership$' -count=1 -v | grep -Ec 'denial=(role-denied|not-owning-party|tenant-mismatch)|tenantMismatch=true|stateUnchanged=true'` → exit 0, output `3`; see AC7 for the test's PASS line. The named test covers foreign consumer, provider caller and cross-tenant caller.
- [x] **AC8 — Dev advance delegation (R5).** Pass bar: `cd apps/core && go test ./internal/server/... -run '^TestSimulateBookingPayment_DevAdvances$' -count=1 -v | grep -F -- '--- PASS: TestSimulateBookingPayment_DevAdvances'` → exit 0 with that PASS line.
- [x] **AC8b — Delegation token is logged (R5).** Pass bar: `cd apps/core && go test ./internal/server/... -run '^TestSimulateBookingPayment_DevAdvances$' -count=1 -v | grep -Fq 'delegated=true'` → exit 0 with that token present.
- [x] **AC8c — Handler delegates through the carrier (R5).** Pass bar: `grep -Fq 's.advance.Advance(ctx, kid, bookingID)' apps/core/internal/server/booking_simulate_grpc.go && echo OK` → exit 0, output `OK`.
- [x] **AC8d — Carrier field exists (R4, R5).** Pass bar: `grep -Fq 'advance *noopBookingAdvance' apps/core/internal/server/booking_grpc.go && echo OK` → exit 0, output `OK`.
- [x] **AC8e — Handler copies no money logic (R5).** Pass bar: `test -s apps/core/internal/server/booking_simulate_grpc.go && ! grep -rEn 'ApplyPaymentSignal|\.Sign\(|\.Transition\(' apps/core/internal/server/booking_simulate_grpc.go && echo OK` → exit 0, output `OK`. The `test -s` guard prevents a vacuous green on a missing file.
- [x] **AC8f — Carrier setter exists (R4, R5).** Pass bar: `grep -Fq 'func (s *BookingGRPCServer) SetBookingPaymentAdvance' apps/core/internal/server/booking_payment_advance.go && echo OK` → exit 0, output `OK`.
- [x] **AC8g — Non-prod carrier install exists (R4, R5).** Pass bar: `grep -Fq 'SetBookingPaymentAdvance(adv)' apps/core/internal/server/server.go && echo OK` → exit 0, output `OK`. Prod nil is covered by AC6b.
- [x] **AC9a — Request message exists with the opaque id (R6).** Pass bar: `awk '/^message SimulateBookingPaymentRequest/{f=1} f{print} f&&/^}/{exit}' proto/csprng/booking/v1/booking.proto | grep -Fq 'string booking_id = 1;' && echo OK` → exit 0, output `OK`.
- [x] **AC9b — No money or identity fields in the request (R6).** Pass bar: `awk '/^message SimulateBookingPaymentRequest/{f=1;s=1} f&&/amount|currency|status|event_id|role|consumer_id|tenant_id|user_id|kid|caller/{b=1} f&&/^}/{f=0} END{exit (s&&!b)?0:1}' proto/csprng/booking/v1/booking.proto && echo OK` → exit 0, output `OK`.
- [x] **AC10a — Handler file exists (R5).** Pass bar: `test -f apps/core/internal/server/booking_simulate_grpc.go && echo OK` → exit 0, output `OK`.
- [x] **AC10b — No schema surface (R7).** Pass bar: `test -z "$(git log --format='%H' --grep='Refs: TKT-156f' -- apps/core/internal/models apps/core/migrations)" && echo OK` → exit 0, output `OK`.
- [x] **AC11a — Scoped build clean (R1-R7).** Pass bar: `cd apps/core && go build ./internal/server/... ./internal/grpc/...` → exit 0 with no findings.
- [x] **AC11b — Scoped vet clean (R1-R7).** Pass bar: `cd apps/core && go vet ./internal/server/...` → exit 0 with no findings.
- [x] **AC11c — Scoped deprecation check clean (R1-R7).** Pass bar: `cd apps/core && go tool staticcheck -checks SA1019 ./internal/server/...` → exit 0 with no findings.

## Verification

All 25 AC bars were re-run verbatim at the landed tree (code commit
`5a349fa14c549d327cddf56aa03112eb4f20c082`). Static greps were run from the
repo root; test/build/vet/staticcheck bars were run from `apps/core`.
Exact output, in AC order:

```
AC1   grep -q 'rpc SimulateBookingPayment' proto/csprng/booking/v1/booking.proto && echo OK
      → OK (exit 0)
AC2   grep -rq 'SimulateBookingPayment' apps/core/internal/grpc/pb/csprng/booking/v1/ && echo OK
      → OK (exit 0)
AC3   grep -q 'BookingJourneyService_SimulateBookingPayment_FullMethodName' apps/core/internal/server/jwt_tenant_interceptor.go && echo OK
      → OK (exit 0)
AC4   grep -Fq 'require.False(t, ok, "ApplyPaymentSignal must be OUT of enforced set")' apps/core/internal/server/jwt_tenant_interceptor_test.go && echo OK
      → OK (exit 0)
AC4b  go test ./internal/server/... -run '^TestEnforcedSetCoversEachService$' -count=1 -v | grep -F -- '--- PASS: TestEnforcedSetCoversEachService'
      → --- PASS: TestEnforcedSetCoversEachService (0.00s) (exit 0)
AC4c  grep -Fq 'require.Len(t, set, 23)' apps/core/internal/server/jwt_tenant_interceptor_test.go && echo OK
      → OK (exit 0)
AC5   go test ./internal/server/... -run '^TestSimulateBookingPayment_EnforcedSet$' -count=1 -v | grep -F -- '--- PASS: TestSimulateBookingPayment_EnforcedSet'
      → --- PASS: TestSimulateBookingPayment_EnforcedSet (0.00s) (exit 0)
AC6   go test ./internal/server/... -run '^TestSimulateBookingPayment_ProdRefuses$' -count=1 -v | grep -F -- '--- PASS: TestSimulateBookingPayment_ProdRefuses'
      → --- PASS: TestSimulateBookingPayment_ProdRefuses (0.00s) (exit 0)
AC6b  go test ./internal/server/... -run '^TestSimulateBookingPayment_ProdRefuses$' -count=1 -v | grep -Ec 'refusalStateUnchanged=true|adapterConstructed=false'
      → 2 (exit 0)
AC7   go test ./internal/server/... -run '^TestSimulateBookingPayment_ConsumerOwnership$' -count=1 -v | grep -F -- '--- PASS: TestSimulateBookingPayment_ConsumerOwnership'
      → --- PASS: TestSimulateBookingPayment_ConsumerOwnership (0.00s)
        --- PASS: TestSimulateBookingPayment_ConsumerOwnership/foreign-consumer (0.00s)
        --- PASS: TestSimulateBookingPayment_ConsumerOwnership/provider-caller (0.00s)
        --- PASS: TestSimulateBookingPayment_ConsumerOwnership/cross-tenant-caller (0.00s) (exit 0)
AC7b  go test ./internal/server/... -run '^TestSimulateBookingPayment_ConsumerOwnership$' -count=1 -v | grep -Ec 'denial=(role-denied|not-owning-party|tenant-mismatch)|tenantMismatch=true|stateUnchanged=true'
      → 3 (exit 0)
AC8   go test ./internal/server/... -run '^TestSimulateBookingPayment_DevAdvances$' -count=1 -v | grep -F -- '--- PASS: TestSimulateBookingPayment_DevAdvances'
      → --- PASS: TestSimulateBookingPayment_DevAdvances (0.00s) (exit 0)
AC8b  go test ./internal/server/... -run '^TestSimulateBookingPayment_DevAdvances$' -count=1 -v | grep -Fq 'delegated=true'
      → exit 0, token present (no stdout from grep -q)
AC8c  grep -Fq 's.advance.Advance(ctx, kid, bookingID)' apps/core/internal/server/booking_simulate_grpc.go && echo OK
      → OK (exit 0)
AC8d  grep -Fq 'advance *noopBookingAdvance' apps/core/internal/server/booking_grpc.go && echo OK
      → OK (exit 0)
AC8e  test -s apps/core/internal/server/booking_simulate_grpc.go && ! grep -rEn 'ApplyPaymentSignal|\.Sign\(|\.Transition\(' apps/core/internal/server/booking_simulate_grpc.go && echo OK
      → OK (exit 0)
AC8f  grep -Fq 'func (s *BookingGRPCServer) SetBookingPaymentAdvance' apps/core/internal/server/booking_payment_advance.go && echo OK
      → OK (exit 0)
AC8g  grep -Fq 'SetBookingPaymentAdvance(adv)' apps/core/internal/server/server.go && echo OK
      → OK (exit 0)
AC9a  awk '/^message SimulateBookingPaymentRequest/{f=1} f{print} f&&/^}/{exit}' proto/csprng/booking/v1/booking.proto | grep -Fq 'string booking_id = 1;' && echo OK
      → OK (exit 0)
AC9b  awk '/^message SimulateBookingPaymentRequest/{f=1;s=1} f&&/amount|currency|status|event_id|role|consumer_id|tenant_id|user_id|kid|caller/{b=1} f&&/^}/{f=0} END{exit (s&&!b)?0:1}' proto/csprng/booking/v1/booking.proto && echo OK
      → OK (exit 0)
AC10a test -f apps/core/internal/server/booking_simulate_grpc.go && echo OK
      → OK (exit 0)
AC10b test -z "$(git log --format='%H' --grep='Refs: TKT-156f' -- apps/core/internal/models apps/core/migrations)" && echo OK
      → OK (exit 0)
AC11a cd apps/core && go build ./internal/server/... ./internal/grpc/...
      → exit 0, no output/findings
AC11b cd apps/core && go vet ./internal/server/...
      → exit 0, no output/findings
AC11c cd apps/core && go tool staticcheck -checks SA1019 ./internal/server/...
      → exit 0, no output/findings
```

Additional hygiene (not an AC bar): `gofmt -l` over all nine touched Go paths
returned an empty list; the carrier field remains the literal
`advance *noopBookingAdvance` at `booking_grpc.go:102` (single space, own
alignment group). Repo-wide `go test ./internal/server/... -count=1` exits 1
on exactly four FAILs — `TestComposedSearchDenialWritesOneDenyPathAuditRecord`,
`TestComposedSearchWritesAuditRow`, `TestMintReadsResolvedIDMembershipsDigest`,
`TestNewJourneyServiceSettleTargetsServiceStore` — all in foreign-lane test
files, none in this ticket's paths. They were recorded, never rewritten.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-26 | backend-dev (implementer) | Implementation commit `5a349fa14c549d327cddf56aa03112eb4f20c082` (`feat(booking): dev-only simulate booking payment RPC`, 10 paths) | exit 0; additive proto RPC + regenerated Go stubs, one enforced-set entry with count 22→23, carrier field/setter/non-prod install, thin handler with prod-first gate and caller-scoped ownership, and four hermetic tests. `gofmt -l` empty on all nine touched Go paths; carrier literal preserved at `booking_grpc.go:102`. Gate-Override recorded for the proto+Core-scope-root atomicity of the wire addition. |
| 2026-11-26 | backend-dev (implementer) | Verification: all 25 AC bars re-run verbatim (see `## Verification`) | 25/25 exit 0: fourteen `OK` grep bars, five `--- PASS` test bars, AC6b `2`, AC7b `3`, AC8b token present, AC11a/b/c clean. Full `internal/server` suite exits 1 on exactly four documented foreign reds in unowned test files; none rewritten. Status stays `open` — lead owns the code review, close verdict and status flip. |
| 2026-11-26 | backend-lead (team lead, QA-stage reviewer) | **Code review (QA stage) — grade A** at HEAD `d202d4458` (code `5a349fa1`; evidence `1ca61ac7`; static `b29e20bd`; testing `0fc71989`) | **A Quality:** thin 87-line handler reuses the established seams (`booking_simulate_grpc.go:26-87`), with explicit error paths at `:30-33`, `:40-47`, `:53-62`, `:68-73`, `:78-85`; carrier field `booking_grpc.go:102` and setter `booking_payment_advance.go:90-95` mirror `SetTimerOverride`; `gofmt -l` empty on all nine touched Go paths. **B Pragmatic:** one logical RPC addition across 10 paths (`git show --stat 5a349fa1`: proto, two regenerated stubs, one enforced-set entry 22→23 in `jwt_tenant_interceptor.go:211-214` and `jwt_tenant_interceptor_test.go:436-439`, carrier field/setter/non-prod install, thin handler + hermetic test); Gate-Override reason "proto wire contract and regenerated Core stubs are one atomic RPC addition" holds — stubs are generated from that proto and are required for the handler to compile; no Gateway TS stub (TKT-156g), no drive-by. **C Secure:** wire request carries only `string booking_id = 1` (`booking.proto:135-139`, AC9b OK); role from validated claims (`:40-47`), server-derived caller via `writeCaller` (`:56`), caller-scoped read (`:67`) and server-side ownership equality with empty-id refusal (`:71`); prod gate first (`:30`) and nil-carrier refusal (`:78`); mask-only reasons (`:32,:42,:46,:72,:79,:84`), no client identity or money fields and no PII in logs; `require.False(...ApplyPaymentSignal must be OUT...)` byte-unchanged (AC4 OK). **D Production-grade:** two modes exercised — hermetic dev/test mode on in-memory store, fakes and noop adapter (`booking_simulate_grpc_test.go:16-20,81-103,240-283`; named suite exit 0), and prod refusal with `APP_ENV=prod` plus opt-in and key set (`:120-164`) asserting zero reads, no adapter/carrier/timers and a still-PENDING row; prod seam unchanged (`server.go:1852-1856` installs only when `!isProdBookingPaymentEnv() && adv != nil`; `booking_payment_advance.go:52-71,125-130` fails closed). Deliberate dev-only state is stated in the Goal and the 2026-11-25 user ruling: no Stripe call and no money logic, so prod intentionally refuses and adds no new datastore dependency. **E Testability:** deterministic fakes plus negative paths — prod refusal (`:120-164`), role-denied provider (`:202-217`), not-owning-party foreign consumer (`:177-200`), cross-tenant (`:219-234`), delegation with authoritative view and no second read (`:240-283`); named suite 5 PASS + 3 subtests, token counts 2 / 3 / delegated present; scoped `go tool cover -func` gives `SimulateBookingPayment 79.3%`, `SetBookingPaymentAdvance 66.7%`, `Advance 69.0%`, enforced-set 100%. **F Goal & Scope:** all 25 AC bars green at the landed tree (14 OK greps, 5 PASS tests, AC6b `2`, AC7b `3`, AC8b token, AC11a/b/c clean); no schema paths (AC10b), no stub, no Gateway work; pre-existing absent proto trailing newline retained (`7d` at parent and current EOF). **G Hygiene & currency:** `go build ./internal/server/... ./internal/grpc/...`, `go vet` and `go tool staticcheck -checks SA1019` each exit 0; `gofmt -l` empty; no deprecated API in touched paths; four foreign reds reproduced and left untouched (`deny_path_telemetry_test.go`, `pipeline_wiring_observability_test.go`, `tenant_identity_email_shafirst_test.go`, `journey_grpc_settle_test.go`). Implementation-details grade **A+**: proto shape, enforced-set entry and count, carrier placement, ordered handler steps and denial/delegation tokens are all pinned with true interface boundaries, and the ACs match the stated details. Grade A, floor met. Non-blocking note: `simulateBookingPaymentRPC` (`booking_simulate_grpc.go:18`) is the literal full-method name the ticket pins for the caller seam; routing and enforcement use the generated constant of identical value, so there is no second source of routing truth. |
| 2026-11-26 | devops-qa (doc-integrity gate) | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs`** run verbatim from repo root, plus `node scripts/gate-doc-integrity.mjs --quiet` | exit 0 on both runs; TOTALS REGRESSION 0 / HISTORICAL-DISCLOSED 305 / PLACEHOLDER 1 / UNDATED 1; VERDICT PASS — no REGRESSION-class finding. The 305 HISTORICAL-DISCLOSED findings are reported, never rewritten; no `(est.)` session section was touched and nothing under `docs/` was modified by the gate. | 
| 2026-11-26 | backend-testing (testing agent) | QA gate: scoped tests with coverage, AC reruns and full-suite reproduction at HEAD `1ca61ac767c9c291a36c9da7292655df6621196d` | All 25 AC bars re-run verbatim, 25/25 exit 0 (14 OK greps, 5 PASS bars, AC6b 2, AC7b 3, AC8b token present, AC11a/b/c clean). Scoped named suite over internal/server and internal/grpc with -run covering prefixes TestSimulateBookingPayment_, TestEnforcedSetCoversEachService, TestNoopAdvance_, TestNoopPort_ , -count=1, coverprofile written to a temp path outside the repo: exit 0; go tool cover -func on new funcs SimulateBookingPayment 79.3%, SetBookingPaymentAdvance 66.7%, NewAvailabilityBookingSearchEnforcedMethodSet 100.0%. Full go test ./internal/server/... -count=1 exit 1 on exactly four documented foreign reds (TestComposedSearchDenialWritesOneDenyPathAuditRecord, TestComposedSearchWritesAuditRow, TestMintReadsResolvedIDMembershipsDigest, TestNewJourneyServiceSettleTargetsServiceStore) in unowned test files; recorded, never rewritten. Status stays open; lead owns code review, grade row and close. |
| 2026-11-26 | backend-qa (static gate) | Static gate: `cd apps/core && go build ./internal/server/... ./internal/grpc/...`; `cd apps/core && go vet ./internal/server/... ./internal/grpc/...`; `cd apps/core && go tool staticcheck -checks SA1019 ./internal/server/... ./internal/grpc/...`; `gofmt -l` over all nine touched Go paths | exit 0 on all four, no findings: build clean, vet clean, staticcheck SA1019 clean, `gofmt -l` empty. `git status --short` empty for all 13 ticket paths; every in-scope path lands under `Refs: TKT-156f` (code `5a349fa14c549d327cddf56aa03112eb4f20c082`, ticket file + session `1ca61ac767c9c291a36c9da7292655df6621196d`, README `c80538decb8a`). Static gate only; no code review grade issued (team lead owns that). |
| 2026-11-26 | backend-lead (team lead, closer) | Close verdict + landing commits: `c80538decb8a0786963c063bb36e5d342a53fde3` (promotion), `5a349fa14c549d327cddf56aa03112eb4f20c082` (code; Gate-Override recorded for the proto+stub atomic pair), `1ca61ac767c9c291a36c9da7292655df6621196d` (verification/session evidence), `b29e20bde990a1d930def24dfe1940573aab4859` (static QA), `0fc71989b0bd818a6d0a6c6f59fed51c335133ae` (testing QA), `d202d44580bff28c5c1a4d5c62fedf1463068223` (testing session), `c609edf3f893b32be7adc96b65048df74fcc86bd` (code review grade A), `c908ede4ee90bec7f6628066d065249ab20d9675` (final doc gate) | All 8 landing commits verified in `git log` carrying `Refs: TKT-156f` (Gate-Override on the code commit covers the proto wire contract + regenerated Core stubs as one atomic RPC addition). 25/25 AC boxes ticked, 0 unticked, 0 waived. QA rows cited in pipeline order: testing gate (backend-testing, `0fc71989b0bd818a6d0a6c6f59fed51c335133ae`, 25/25 AC bars green with scoped coverage), static gate (backend-qa, `b29e20bde990a1d930def24dfe1940573aab4859`, build/vet/staticcheck/gofmt all exit 0), code review (backend-lead, `c609edf3f893b32be7adc96b65048df74fcc86bd`, **grade A**, seven criteria met, A floor passed), final doc-integrity gate (devops-qa, `c908ede4ee90bec7f6628066d065249ab20d9675`, exit 0 / REGRESSION=0 / VERDICT PASS). Close re-run `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, REGRESSION 0, HISTORICAL-DISCLOSED 305, PLACEHOLDER 1, UNDATED 1, VERDICT PASS. Status open → done; README index row mirrored in the same commit. |

## Files touched (TKT-156f)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-156f-dev-booking-payment-advance-rpc.md | 2026-11-25 | (cut, uncommitted) |
| docs/tickets/README.md | 2026-11-25 | (index row; previously swept under a foreign footer, re-landed here) |
| proto/csprng/booking/v1/booking.proto | 2026-11-26 | `5a349fa14c549d327cddf56aa03112eb4f20c082` |
| apps/core/internal/grpc/pb/csprng/booking/v1/booking.pb.go | 2026-11-26 | `5a349fa14c549d327cddf56aa03112eb4f20c082` |
| apps/core/internal/grpc/pb/csprng/booking/v1/booking_grpc.pb.go | 2026-11-26 | `5a349fa14c549d327cddf56aa03112eb4f20c082` |
| apps/core/internal/server/jwt_tenant_interceptor.go | 2026-11-26 | `5a349fa14c549d327cddf56aa03112eb4f20c082` |
| apps/core/internal/server/jwt_tenant_interceptor_test.go | 2026-11-26 | `5a349fa14c549d327cddf56aa03112eb4f20c082` |
| apps/core/internal/server/booking_grpc.go | 2026-11-26 | `5a349fa14c549d327cddf56aa03112eb4f20c082` |
| apps/core/internal/server/booking_payment_advance.go | 2026-11-26 | `5a349fa14c549d327cddf56aa03112eb4f20c082` |
| apps/core/internal/server/server.go | 2026-11-26 | `5a349fa14c549d327cddf56aa03112eb4f20c082` |
| apps/core/internal/server/booking_simulate_grpc.go | 2026-11-26 | `5a349fa14c549d327cddf56aa03112eb4f20c082` (new) |
| apps/core/internal/server/booking_simulate_grpc_test.go | 2026-11-26 | `5a349fa14c549d327cddf56aa03112eb4f20c082` (new) |
| docs/tickets/TKT-156f-dev-booking-payment-advance-rpc.md | 2026-11-26 | verification + 25/25 AC ticks land in this slice's docs commit; SHA recorded by the closer |
| docs/sessions/2026-11-26.md | 2026-11-26 | session section for this slice lands in the same docs commit; SHA recorded by the closer |

## Risks / open questions

- `ApplyPaymentSignal` stays OUT of the enforced set; this ticket must not "helpfully" add it.
- The orchestrator carrier is nil in prod; the handler must fail closed on nil even if the env gate is bypassed.
- Protos are regenerated in both Core and Gateway; the Gateway half belongs to TKT-156g and must not be swept into this commit.
- The tree carries foreign uncommitted work; stage by explicit pathspec only.
