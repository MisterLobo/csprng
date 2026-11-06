<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051y — Core booking write transport (`ConfirmBooking` / `RejectBooking` / `CancelBooking` reachable)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`
- **Parent:** [TKT-051](TKT-051-client-journey-impl.md) (Client journey implementation — signup + discovery + first booking, open)
- **Linked tickets:** [TKT-051g](TKT-051g-core-booking-read-transport.md) (`done` — the read-transport precedent this ticket mirrors), [TKT-051h](TKT-051h-booking-caller-identity-seam.md) (`open` — concrete `CallerIdentityResolver`; this ticket consumes it), [TKT-051f](TKT-051f-booking-read-audit-emitter.md) (`qa` — signed `ReadAuditSink`; this ticket consumes it), [TKT-051i](TKT-051i-gateway-booking-read-leg.md) (`done` — the gateway read-leg precedent), [TKT-188c](TKT-188c-confirm-cancel-expiry.md) (`done` — domain transitions `Confirm`/`Reject`/`Cancel` + A3 authz; this ticket is the transport half), [TKT-188d](TKT-188d-adversarial-authz-hardening.md) (`done` — adversarial authz hardening), [TKT-188e](TKT-188e-booking-saga-temporal-worker-wiring.md) (`done` — creation-saga worker + gRPC production wiring; explicitly the *creation* saga, not these three handlers), [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) (D6/D9/D9a/D25/D30d — wire contract, enforced set, identity seam, audit)

## Goal

Make `csprng.booking.v1.BookingJourneyService.ConfirmBooking`, `RejectBooking`, and `CancelBooking` reachable on core's gRPC server, tenant-scoped through the JWT tenant interceptor, authenticated through the caller-identity seam, and routed to the already-landed domain transitions (`booking.Service.Confirm` / `Reject` / `Cancel` with A3 authz), so the gateway routes at `apps/gateway/src/booking/booking.controller.ts` (confirm:380, reject:411, cancel:442) stop returning `codes.Unavailable` and the browser-facing confirm/reject/cancel journey completes end to end.

## Background / context

The write transport is stubbed at HEAD, not merely unwired:

- `BookingGRPCServer.ConfirmBooking` (`apps/core/internal/server/booking_grpc.go:413`), `RejectBooking` (:427), and `CancelBooking` (:441) each guard on the saga/identity/audit seams and then return `status.Error(codes.Unavailable, "…: not yet wired")`. The `// TODO: wire through saga Cancel path` at `booking_grpc.go:445` marks the gap. There is no domain call, no response assembly, no error mapping.
- The domain substrate is done: [TKT-188c](TKT-188c-confirm-cancel-expiry.md) landed `(*Service).Confirm` (`apps/core/internal/booking/service.go:710`), `(*Service).Reject` (`service.go:734`), and `(*Service).Cancel` (`apps/core/internal/booking/cancel.go:101`), each `(ctx, Caller, bookingID, …) (View|TransitionOutcome, *APIError)`, with A3 authz `AuthorizeCancel` (`authz.go:389`) and the server-derived canceller `ServerDerivedCanceller` (`authz.go:440`) — the canceller is derived inside `Service.Cancel` from the authenticated caller, and the `CancelBookingRequest` proto carries only `booking_id` (no reason field), so no request field can supply an actor.
- JWT tenant interceptor: `NewAvailabilityBookingSearchEnforcedMethodSet` (`jwt_tenant_interceptor.go:138`) already includes `BookingJourneyService_ConfirmBooking_FullMethodName`, `_RejectBooking_…`, and `_CancelBooking_…` — the interceptor half is landed and consumed, not built. Production composition at `server.go:1592` already constructs the adapter with all seams (`NewBookingGRPCServerWithSeams`). **What remains is exactly the three handler bodies.**
- The read precedent: [TKT-051g](TKT-051g-core-booking-read-transport.md) wired `GetBooking` through the same adapter (tenant-scope resolution, `SelectRole`, identity resolution, D30e audit ordering, sentinel→gRPC error fold). This ticket is the same surgery on the write half of the same file, against the same seams and the same error-fold helper.
- Gateway routes exist and expect a `TransitionResponse` shape: `confirmBooking`/`rejectBooking` map `transition.booking.id`, translated status, `transitioned`, `slotReleased`, `refunded`; `cancelBooking` refuses fail-closed without consumer identity and returns the transition body on success. The gateway half is consumed, not modified, by this ticket.
- Dependencies not yet `done`: the concrete identity resolver is [TKT-051h](TKT-051h-booking-caller-identity-seam.md) (`open`) and the signed audit emitter is [TKT-051f](TKT-051f-booking-read-audit-emitter.md) (`qa`). Production wiring of those two seams belongs to their tickets; this ticket's tests drive the adapter with fakes, and its production-composition AC is gated on their close (see Blockers).

## Scope

- In scope:
  - **Three handler bodies.** Replace the `not yet wired` returns in `ConfirmBooking`, `RejectBooking`, `CancelBooking` (`booking_grpc.go:412-447`) with the full adapter flow: nil-seam guards (`codes.Unavailable`, never panic) → tenant-scope resolution from `authz.TenantContext` (parse UUID, `TenantIDDirectory.ResolveTenantByID`, fail closed) → role selection via `bookingconfig.SelectRole` → identity resolution via `booking.CallerIdentityResolver` (D25b, role-entitled ids only) → domain call (`Service.Confirm` / `Reject` / `Cancel`) → `TransitionResponse` assembly (`BookingView` from the domain `View`/`TransitionOutcome`, `transitioned`, `slot_released`, `refunded`) → domain `*APIError` mapped through the existing sentinel→gRPC code fold (NotFound→`codes.NotFound`, Forbidden→`codes.PermissionDenied`, Unprocessable→`codes.FailedPrecondition`, Internal→`codes.Internal`).
  - **A3 authz on the wire.** The domain layer authorizes; the adapter passes the server-derived `Caller` and never accepts an actor/id field from the request (the proto shape already forbids it — `booking_id` only). Cross-tenant calls surface as `PermissionDenied`, never as a leak of the row's existence.
  - **Adapter tests.** `booking_grpc_test.go` (or a new `booking_grpc_write_test.go`): per-RPC happy path against fakes (fake identity resolver, fake audit sink, fake store/service), A3 cross-tenant denial, nil-seam fail-closed, illegal-transition refusal, and error-code mapping for each sentinel.
  - **Production-composition verification.** Assert the existing `server.go:1592` construction serves all three RPCs with non-nil seams once [TKT-051h](TKT-051h-booking-caller-identity-seam.md)/[TKT-051f](TKT-051f-booking-read-audit-emitter.md) land; add a registration test that fails if any of the three methods regress to a nil seam.
- Out of scope / non-goals:
  - The domain transitions themselves and A3 policy — [TKT-188c](TKT-188c-confirm-cancel-expiry.md) / [TKT-188d](TKT-188d-adversarial-authz-hardening.md), both `done`. This ticket **calls** `Service.Confirm/Reject/Cancel`; it does not change them.
  - The concrete `CallerIdentityResolver` and `bookingconfig.SelectRole` — [TKT-051h](TKT-051h-booking-caller-identity-seam.md). This ticket **consumes** the seam; it does not implement it.
  - The concrete `ReadAuditSink` — [TKT-051f](TKT-051f-booking-read-audit-emitter.md). This ticket **constructs and calls** the sink; it does not implement it.
  - The JWT tenant interceptor enforced set — landed (all three methods present, `jwt_tenant_interceptor.go:138-160`); this ticket verifies and consumes it, and must not widen or narrow it.
  - Gateway controller changes — the HTTP mapping (`booking.controller.ts:380,411,442`) exists and renders the `TransitionResponse` it receives; this ticket proves the mapping by test, it does not rewrite the controller.
  - `ApplyPaymentSignal` — DELIBERATELY out of the enforced set and refuse-only by ADR-039 D21/D21a (`booking_grpc.go:449-463`). Not touched.
  - Any schema, migration, proto, or frontend change. Migration policy (`docs/architecture/migration-policy.md`): **not triggered** — this diff touches no model structs and no migration files (§0 binds only schema-touching tickets); AC9 guards the boundary mechanically.

## Scope boundary (consumed interfaces)

| Consumed interface | This ticket owns | Owning ticket owns |
|---|---|---|
| `booking.Service.Confirm/Reject/Cancel` (`service.go:710,734`, `cancel.go:101`) | The gRPC adapter call: build the `Caller`, pass through `booking_id`, assemble `TransitionResponse`, map `*APIError` | The transition semantics, A3 policy, refund-first order |
| `booking.CallerIdentityResolver` (`identity_port.go`) | `ResolveIdentity` call + nil-seam guard | The concrete resolver + `SelectRole` ([TKT-051h](TKT-051h-booking-caller-identity-seam.md)) |
| `booking.ReadAuditSink` | The audit-capability decision + call ordering | The signed emitter ([TKT-051f](TKT-051f-booking-read-audit-emitter.md)) |
| JWT tenant interceptor enforced set | Verify the three methods are present; consume the tenant context | The interceptor + set ([TKT-051g](TKT-051g-core-booking-read-transport.md) / ADR-039 D9) |
| Gateway `booking.controller.ts` routes | Verify the `TransitionResponse` renders through the existing mapping by test | The HTTP routes + status translation |

## Prerequisites

- **Test venue (required for venue-backed tests):** the sanctioned scratch Postgres — DSN `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`, env var `CSPRNG_RLS_TEST_DATABASE_URL`, Tilt resource `pgtest` (port-forward `15432`). Never port 5432 (the durable cluster; RLS is never evaluated for a superuser/BYPASSRLS role there).
  - Probe first: `nc -z localhost 15432` (or equivalent). **STOP LINE:** if the probe fails, record the probe output in `## Verification`, do not improvise a role/database/port, and run only the fake-backed adapter tests; the venue-backed AC is reported as blocked-on-venue, never as passed.
- **Temporal:** not required. `Service.Confirm/Reject/Cancel` are direct domain transitions ([TKT-188c](TKT-188c-confirm-cancel-expiry.md)); unlike the creation saga ([TKT-188e](TKT-188e-booking-saga-temporal-worker-wiring.md)) no workflow is started by these three RPCs.
- **Production seams:** the production-composition AC (AC7) additionally requires [TKT-051h](TKT-051h-booking-caller-identity-seam.md) and [TKT-051f](TKT-051f-booking-read-audit-emitter.md) at `done`. Until then AC7 is reported as blocked-on-dependency; it is never waived silently.

## Implementation details

- **Adapter flow per RPC** (mirrors the `GetBooking` shape at `booking_grpc.go:212`, same seam order):
  1. Reject nil `saga`, `s.identity`, `s.readAudit` with `codes.Unavailable` (existing guards stay; the final `not yet wired` return is deleted).
  2. Read `authz.TenantContext` from ctx; parse `TenantID` → `uuid.UUID`; `ResolveTenantByID` → `TenantResolution.Slug`; failure → fail closed (`codes.Unauthenticated`/`codes.Unavailable` per the `GetBooking` mapping). Never fall back to a slug from the request.
  3. `bookingconfig.SelectRole` on the claim roles (multi-role claim refused per D31a); `s.identity.ResolveIdentity(ctx, slug, tc.UserID, role)`; resolve only role-entitled ids (D25b).
  4. Confirm/Reject: `s.read.<Confirm|Reject>(ctx, caller, req.BookingId, <zero ConfirmInput/RejectInput>)` → domain `View` → `TransitionResponse{Booking: bookingViewFrom(view), Transitioned: true, SlotReleased: <derived>, Refunded: <derived>}`. Cancel: `s.read.Cancel(ctx, caller, req.BookingId, <zero CancelInput>)` → `TransitionOutcome` → `TransitionResponse` from the outcome fields (the canceller is server-derived inside the domain; the adapter never names it).
  5. Map the domain `*APIError` through the existing fold at `booking_grpc.go:380-395` (add `BookingJourneyService`-specific message prefixes only if the fold cannot carry them — no new error taxonomy).
- **Seam shape.** The read dependency is already the narrow `bookingReader` interface (`booking_grpc.go:43`); Confirm/Reject/Cancel need the same dependency to expose the three write methods. Pin the extension as a **separate narrow interface** (e.g. `bookingWriter` with `Confirm/Reject/Cancel`), NOT by growing `bookingReader` — the read seam and the write seam have different owners ([TKT-051g](TKT-051g-core-booking-read-transport.md) vs this ticket) and must not share a fate. `*booking.Service` satisfies both (`service.go:552,710,734`, `cancel.go:101`).
- **Response derivation.** `slot_released` and `refunded` come from the domain outcome (`TransitionOutcome` fields / `View.Status`), never computed in the adapter. `transitioned` is true exactly when the domain call returns a booking/outcome without an `*APIError`. The `BookingView` assembly reuses whatever view-builder `GetBooking` uses (`booking_grpc.go:285`) — factor a shared helper if duplication would result; do not fork a second builder.
- **A3 wiring.** The `Caller` carries `Kid: slug` (tenant resolution), `Role: <selected role>`, and the identity-resolved entity ids. No field of any of the three requests is read beyond `booking_id`. The `CancelBookingRequest` has no reason field by proto design (`booking.proto:96-98`) — the adapter must not add one.
- **Audit ordering.** The audit-capability decision (D30e) is taken **before** the domain call, mirroring `GetBooking`; a nil/unable sink answers `codes.Unavailable` and the domain transition is not attempted. This ticket decides and calls; the sink implementation is [TKT-051f](TKT-051f-booking-read-audit-emitter.md)'s.
- **Enforced set.** No change. AC6 pins the three entries by grep so a future narrowing cannot silently un-tenant these RPCs.

## Plan

1. Extend the write seam: add the narrow `bookingWriter` interface (`Confirm`/`Reject`/`Cancel`) in `internal/server`, satisfied by `*booking.Service`; extend `NewBookingGRPCServerWithSeams` to accept it (keep `NewBookingGRPCServer(saga)` for the mutation-only construction).
2. Wire `ConfirmBooking`: guards → tenant resolution → role + identity → `Service.Confirm` → `TransitionResponse` → error fold. Delete the `not yet wired` return.
3. Wire `RejectBooking`: same flow through `Service.Reject`.
4. Wire `CancelBooking`: guards → tenant resolution → role + identity → `Service.Cancel` → `TransitionResponse` from `TransitionOutcome`. Delete the `TODO` and the `not yet wired` return.
5. Tests: per-RPC happy path + A3 cross-tenant + nil-seam + illegal-transition + sentinel mapping (fakes; no infra), the enforced-set grep pin (AC6), and the production-composition registration test (AC7, gated on TKT-051h/051f close).
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./internal/server/ ./internal/booking/ -coverprofile=coverage.out -count=1`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-06 | Cut as **TKT-051y**, a lettered child of the open parent [TKT-051](TKT-051-client-journey-impl.md), not as a TKT-188f child — next free letter after `051x` (`ls docs/tickets/TKT-051y*` empty; `gate-ticket-uniqueness` PASS at cut time) | This is a **transport leg** in the same adapter file as [TKT-051g](TKT-051g-core-booking-read-transport.md)'s read leg and [TKT-051i](TKT-051i-gateway-booking-read-leg.md)'s gateway leg, following the 051 lettered-leg convention; the 188 family is closed (parent + a–e all `done`, and [TKT-188e](TKT-188e-booking-saga-temporal-worker-wiring.md) already closed its stated handoff — creation-saga worker + gRPC production wiring), so a 188f child would claim a closed parent's handoff. The domain half this ticket consumes is [TKT-188c](TKT-188c-confirm-cancel-expiry.md) (`done`), cited as a dependency, not a parent. | TKT-188f child of [TKT-188](TKT-188-booking-crud-saga.md) — rejected: parent is `done` and its last child already claimed the gRPC-production-wiring handoff for the creation saga; reopening that numbering would misattribute the cut and strand the ticket under a closed parent. A fresh top-level number — rejected: the work is a direct adapter extension of [TKT-051g](TKT-051g-core-booking-read-transport.md)/[TKT-051i](TKT-051i-gateway-booking-read-leg.md), and the lettered-child convention exists for exactly this shape. |
| 2026-11-06 | **Priority P3** (enabling work on an accepted decision) | ADR-039 is accepted, the gateway routes are built and committed, the domain transitions are `done` — nothing is currently *broken* (the `Unavailable` stubs are the documented baseline, not a regression); other work (the browser confirm/cancel journey) waits on this wiring. Matches the P3 of [TKT-051g](TKT-051g-core-booking-read-transport.md), [TKT-051i](TKT-051i-gateway-booking-read-leg.md), and [TKT-051h](TKT-051h-booking-caller-identity-seam.md), the three tickets in the same leg family. | P1 (live-path correctness defect) — rejected: the committed gateway path was built against a known-unwired RPC and renders the refusal deliberately (`refuse` allowlist); no committed contract returns a *wrong* answer today. P2 (data-integrity risk) — rejected: no data can be lost or corrupted through a stub that refuses. |
| 2026-11-06 | New narrow `bookingWriter` interface, separate from `bookingReader`; `*booking.Service` satisfies both | The read seam ([TKT-051g](TKT-051g-core-booking-read-transport.md)) and the write seam (this ticket) have different owners, different dependencies (051h identity for both, but different domain calls), and different close bars. One interface would share their fate: a write-side change would re-open the read ticket's surface and vice versa. | Growing `bookingReader` with the three write methods — rejected: couples two tickets' close bars into one interface, so neither can be graded independently. A second store dependency — rejected: `*booking.Service` is already constructed in production composition (`server.go:1425`); the adapter consuming it through a narrow interface is the established pattern. |
| 2026-11-06 | Production-composition AC (AC7) gated on TKT-051h / TKT-051f close; adapter ACs (AC1–AC6) runnable now on fakes | The nil-seam guards (`booking_grpc.go:417-422,431-436`) refuse production calls until the concrete identity resolver ([TKT-051h](TKT-051h-booking-caller-identity-seam.md), `open`) and signed sink ([TKT-051f](TKT-051f-booking-read-audit-emitter.md), `qa`) land. Making the whole ticket block on both would leave the adapter — the only unowned half — untested and unlandable; making production wiring unconditional would let the ticket close against fake seams. Split the bar: adapter correctness now, production composition when its owners close. | Single close bar over both halves — rejected: either the ticket waits on two other lanes (no landing order, ACs unmeetable from this lane) or it closes on fakes (production leg unverified). |

## Acceptance criteria

<!-- AC STANDARD (2xx+; user directive 2026-09-30, binding on new tickets):
  1. Direct to the point: each AC names ONE checkable outcome, no compound
     conditions. If an AC needs "and", split it.
  2. Runnable + agent-verifiable: every AC carries its own pass bar — the
     exact command (or probe) and the expected output/exit code — so any
     agent can run it and paste the result. No AC may require a manual
     check by the user, an eyeball test, or "confirm in the UI by hand".
  3. No recursive ticket dependencies: an AC must never be satisfiable only
     by opening another ticket. Cross-ticket coordination goes in Scope/
     Risks as a named handoff with an owner, never inside an AC box.
     (Pre-2xx tickets with chained ACs are grandfathered, not rewritten.)
  4. Decomposition: a big feature ticket MUST be broken into scoped
     dependent tickets first (parent keeps goal + map; children carry
     simple runnable ACs per rules 1–3), each independently landable and
     gateable. One ticket = one lane, one close bar.
-->

- [ ] AC1 — `ConfirmBooking` returns a `TransitionResponse` with `transitioned=true` and the domain `View` rendered through the existing view-builder, driving `Service.Confirm`. Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestConfirmBooking|TestBookingGRPC.*Confirm' -count=1 -v` → exit 0, the ConfirmBooking test(s) listed and `PASS` (happy path + illegal-transition refusal + error mapping, at least 3 subtests).
- [ ] AC2 — `RejectBooking` returns a `TransitionResponse` with `transitioned=true`, driving `Service.Reject` (refund-first order is the domain's; the adapter asserts only the response). Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestRejectBooking|TestBookingGRPC.*Reject' -count=1 -v` → exit 0, at least 3 subtests listed and `PASS` (happy path + refund-port-unavailable refusal + error mapping).
- [ ] AC3 — `CancelBooking` returns a `TransitionResponse` built from the domain `TransitionOutcome`, with the canceller server-derived (no request field carries an actor). Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestCancelBooking|TestBookingGRPC.*Cancel' -count=1 -v` → exit 0, at least 3 subtests listed and `PASS`, including one asserting the outcome's canceller equals the identity-resolved caller and one asserting the handler reads only `req.BookingId`.
- [ ] AC4 — A3 authz on the wire: a caller from another tenant confirming/rejecting/cancelling fails with `codes.PermissionDenied` (the domain `*APIError` Forbidden sentinel through the fold), never `codes.Unavailable` and never a not-found oracle. Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestBookingGRPC.*(CrossTenant|Authz|Forbidden)' -count=1 -v` → exit 0, at least 1 subtest per RPC (3 total) listed and `PASS`.
- [ ] AC5 — Nil-seam fail-closed: any of `saga`, `identity`, `readAudit` nil answers `codes.Unavailable` and the domain is never called (no panic). Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestBookingGRPC.*(NilSeam|FailClosed|Unavailable)' -count=1 -v` → exit 0, at least 1 subtest per RPC listed and `PASS`.
- [ ] AC6 — The JWT tenant interceptor enforced set still contains all three methods (no narrowing). Pass bar: `grep -c 'BookingJourneyService_\(Confirm\|Reject\|Cancel\)Booking_FullMethodName' apps/core/internal/server/jwt_tenant_interceptor.go` → output `3`, exit 0.
- [ ] AC7 — Production composition registers all three RPCs with non-nil seams (gated on [TKT-051h](TKT-051h-booking-caller-identity-seam.md) + [TKT-051f](TKT-051f-booking-read-audit-emitter.md) at `done`; until then reported blocked-on-dependency, never waived). Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestBookingGRPC.*(Registration|Composition)' -count=1 -v` → exit 0, at least 1 test listed and `PASS`, asserting non-nil `identity`/`readAudit`/write-seam on the production-constructed adapter.
- [ ] AC8 — Gateway HTTP mapping renders the `TransitionResponse` for confirm/reject/cancel (existing controller, existing spec). Pass bar: `cd apps/gateway && npx jest src/booking/booking.controller.spec.ts` → exit 0, all suites `PASS` (0 failures), with the confirm/reject/cancel cases exercised.
- [ ] AC9 — No schema change: the diff touches no model structs and no migration files (migration policy §0 stays untriggered). Pass bar: `test -z "$(git diff --name-only HEAD -- apps/core/internal/models/ apps/core/migrations/)"` → exit 0 (empty diff).
- [ ] AC10 — Static gate clean on the touched packages. Pass bar: `cd apps/core && go vet ./internal/server/ ./internal/booking/` → exit 0, no diagnostics.
- [ ] AC11 — Scoped suite coverage ≥60% on the touched packages. Pass bar: `cd apps/core && go test ./internal/server/ ./internal/booking/ -count=1 -coverprofile=coverage.out && go tool cover -func=coverage.out | tail -1` → exit 0, total coverage line shows `≥60.0%` (per-package totals in the pasted output); `coverage.out` deleted after reading.

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
<command 2>  → <exit 0 + summary>
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `<doc-integrity command>`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-051y)

| Date | File | Change | Commit SHA |
| ---- | ---- | ------ | ---------- |
| 2026-11-06 | `docs/tickets/TKT-051y-core-booking-write-transport.md` | Draft ticket cut (this file) | — |

## Risks / open questions

- **Blocked-on-dependency, not blocked-on-fact:** AC7 cannot pass until [TKT-051h](TKT-051h-booking-caller-identity-seam.md) (`open`) and [TKT-051f](TKT-051f-booking-read-audit-emitter.md) (`qa`) close. The handoff is one line per owner: 051h closes → this ticket's production-composition test activates; 051f closes → same. Neither owner owes this ticket a code change; both owe only their own close.
- **`Service.Confirm/Reject` return `View`, not `TransitionOutcome`:** the adapter must derive `slot_released`/`refunded` from `View.Status` for confirm/reject but from outcome fields for cancel. If the domain `View` does not carry enough to derive both flags honestly, the ticket stops and records the gap — it does not invent a derivation in the adapter. (Open question for the implementer; the domain is `done` and must not be changed under this ticket.)
- **Refund port:** `Service.Reject` refuses with 503 when no payment port is wired (`ErrRefundPortUnavailable`). The adapter maps it through the fold; the gateway allowlist renders it. Whether the port is wired in production is the payment lane's question, not this ticket's — AC2's fake-backed test pins the refusal path regardless.
- **Provider identity for confirm/reject:** confirm/reject are provider-driven (PENDING→HELD / HELD→RELEASED); the identity seam resolves the provider-side caller. The ADR-039 D32a membership gap (provider/org membership resolution) is [TKT-051h](TKT-051h-booking-caller-identity-seam.md)'s named external dependency — if it blocks provider-role resolution, AC1/AC2's production half reports it, and the adapter tests on the consumer-role half still land.
- **`ApplyPaymentSignal` stays refuse-only** (`booking_grpc.go:449-463`). If a reader walks this file and "completes" the fourth stub, the ticket has failed its scope — the gateway payment-intent leg is a different lane ([TKT-051l](TKT-051l-tenant-payment-webhook-secret.md)).
