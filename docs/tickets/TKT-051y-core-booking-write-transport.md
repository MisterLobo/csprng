<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051y — Core booking write transport (`ConfirmBooking` / `RejectBooking` / `CancelBooking` reachable)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, security
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-11-06
- **Linked sessions:** `docs/sessions/2026-11-06.md`
- **Parent:** [TKT-051](TKT-051-client-journey-impl.md) (Client journey implementation — signup + discovery + first booking, open)
- **Linked tickets:** [TKT-051g](TKT-051g-core-booking-read-transport.md) (`done` — the read-transport precedent this ticket mirrors), [TKT-051h](TKT-051h-booking-caller-identity-seam.md) (`open` — concrete `CallerIdentityResolver`; this ticket consumes it), [TKT-051f](TKT-051f-booking-read-audit-emitter.md) (`qa` — signed `ReadAuditSink`; this ticket consumes it), [TKT-051i](TKT-051i-gateway-booking-read-leg.md) (`done` — the gateway read-leg precedent), [TKT-188c](TKT-188c-confirm-cancel-expiry.md) (`done` — domain transitions `Confirm`/`Reject`/`Cancel` + A3 authz; this ticket is the transport half), [TKT-188d](TKT-188d-adversarial-authz-hardening.md) (`done` — adversarial authz hardening), [TKT-188e](TKT-188e-booking-saga-temporal-worker-wiring.md) (`done` — creation-saga worker + gRPC production wiring; explicitly the *creation* saga, not these three handlers), [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) (D6/D9/D9a/D25/D30d — wire contract, enforced set, identity seam, audit)

## Goal

Make `csprng.booking.v1.BookingJourneyService.ConfirmBooking`, `RejectBooking`, and `CancelBooking` reachable on core's gRPC server, tenant-scoped through the JWT tenant interceptor, authenticated through the caller-identity seam, and routed to the already-landed domain transitions (`(*booking.Service).Confirm` / `Reject` / `Cancel` with A3 authz), so the gateway routes at `apps/gateway/src/booking/booking.controller.ts` (`confirmBooking` :446, `rejectBooking` :477, `cancelBooking` :508) stop returning `codes.Unavailable` and the browser-facing confirm/reject/cancel journey completes end to end. Line numbers are HEAD-anchored parentheticals after commit `a1a08487d`; the symbol names plus file paths are the durable anchor.

## Background / context

The write transport is stubbed at HEAD, not merely unwired:

- `(*BookingGRPCServer).ConfirmBooking` (`apps/core/internal/server/booking_grpc.go:512`, refusal at :522), `RejectBooking` (:526, refusal at :536), and `CancelBooking` (:540, refusal at :545) each guard on the saga/identity/audit seams and then return `status.Error(codes.Unavailable, "…: not yet wired")`. The `// TODO: wire through saga Cancel path` at `booking_grpc.go:544` marks the gap. There is no domain call, no response assembly, no error mapping.
- The domain substrate is done: [TKT-188c](TKT-188c-confirm-cancel-expiry.md) landed `(*Service).Confirm` (`apps/core/internal/booking/service.go:710`), `(*Service).Reject` (`service.go:734`), and `(*Service).Cancel` (`apps/core/internal/booking/cancel.go:101`), each `(ctx, Caller, bookingID, …) (View|TransitionOutcome, *APIError)`, with A3 authz `AuthorizeCancel` (`authz.go:389`) and the server-derived canceller `ServerDerivedCanceller` (`authz.go:440`) — the canceller is derived inside `Service.Cancel` from the authenticated caller, and the `CancelBookingRequest` proto carries only `booking_id` (no reason field), so no request field can supply an actor.
- JWT tenant interceptor: `NewAvailabilityBookingSearchEnforcedMethodSet` (`jwt_tenant_interceptor.go:172`, the three entries at :180-182) already includes `BookingJourneyService_ConfirmBooking_FullMethodName`, `_RejectBooking_…`, and `_CancelBooking_…` — the interceptor half is landed and consumed, not built. Production composition at `server.go:1830` already constructs the adapter with all seams (`NewBookingGRPCServerWithSeams`). **What remains is exactly the three handler bodies.**
- The read precedent: [TKT-051g](TKT-051g-core-booking-read-transport.md) wired `GetBooking` through the same adapter (tenant-scope resolution, `SelectRole`, identity resolution, D30e audit ordering, sentinel→gRPC error fold). This ticket is the same surgery on the write half of the same file, against the same seams and the same error-fold helper.
- Gateway routes exist and expect a `TransitionResponse` shape: `confirmBooking` (`booking.controller.ts:446`) and `rejectBooking` (:477) map `transition.booking.id`, translated status, `transitioned`, `slotReleased`, `refunded`; `cancelBooking` (:508) refuses fail-closed without consumer identity but **returns an empty `{}` body on success** — it does not render a `TransitionResponse` today (the pre-existing `booking.controller.spec.ts` case "returns {} on a successful cancel" pins that). Rendering a cancel transition body is a **gateway-lane change, out of scope here**, handed off to the gateway booking-controller owner (recorded by addition in the Decision log); this ticket proves only that core returns the transition on the wire. The gateway half is consumed, not modified, by this ticket.
- Dependencies not yet `done`: the concrete identity resolver is [TKT-051h](TKT-051h-booking-caller-identity-seam.md) (`open`) and the signed audit emitter is [TKT-051f](TKT-051f-booking-read-audit-emitter.md) (`qa`). Production wiring of those two seams belongs to their tickets; this ticket's tests drive the adapter with fakes, and its production-composition AC is gated on their close (see Blockers).

## Scope

- In scope:
  - **Three handler bodies.** Replace the `not yet wired` returns in `ConfirmBooking`, `RejectBooking`, `CancelBooking` (`(*BookingGRPCServer).ConfirmBooking/RejectBooking/CancelBooking`, `booking_grpc.go:512-545`) with the full adapter flow: nil-seam guards (`codes.Unavailable`, never panic) → tenant-scope resolution from `authz.TenantContext` (parse UUID, `TenantIDDirectory.ResolveTenantByID`, fail closed) → role selection via `bookingconfig.SelectRole` → identity resolution via `booking.CallerIdentityResolver` (D25b, role-entitled ids only) → domain call (`Service.Confirm` / `Reject` / `Cancel`) → `TransitionResponse` assembly (`BookingView` from the domain `View`/`TransitionOutcome`, `transitioned`, `slot_released`, `refunded`) → domain `*APIError` mapped through the existing sentinel→gRPC code fold (NotFound→`codes.NotFound`, Forbidden→`codes.PermissionDenied`, Unprocessable→`codes.FailedPrecondition`, Internal→`codes.Internal`).
  - **A3 authz on the wire.** The domain layer authorizes; the adapter passes the server-derived `Caller` and never accepts an actor/id field from the request (the proto shape already forbids it — `booking_id` only). Cross-tenant calls surface as `PermissionDenied`, never as a leak of the row's existence.
  - **Adapter tests.** `booking_grpc_test.go` (or a new `booking_grpc_write_test.go`): per-RPC happy path against fakes (fake identity resolver, fake audit sink, fake store/service), A3 cross-tenant denial, nil-seam fail-closed, illegal-transition refusal, and error-code mapping for each sentinel.
  - **Production-composition verification.** Assert the existing `server.go:1830` construction serves all three RPCs with non-nil seams once [TKT-051h](TKT-051h-booking-caller-identity-seam.md)/[TKT-051f](TKT-051f-booking-read-audit-emitter.md) land; add a registration test that fails if any of the three methods regress to a nil seam.
- Out of scope / non-goals:
  - The domain transitions themselves and A3 policy — [TKT-188c](TKT-188c-confirm-cancel-expiry.md) / [TKT-188d](TKT-188d-adversarial-authz-hardening.md), both `done`. This ticket **calls** `Service.Confirm/Reject/Cancel`; it does not change them.
  - The concrete `CallerIdentityResolver` and `bookingconfig.SelectRole` — [TKT-051h](TKT-051h-booking-caller-identity-seam.md). This ticket **consumes** the seam; it does not implement it.
  - The concrete `ReadAuditSink` — [TKT-051f](TKT-051f-booking-read-audit-emitter.md). This ticket **constructs and calls** the sink; it does not implement it.
  - The JWT tenant interceptor enforced set — landed (all three methods present in `NewAvailabilityBookingSearchEnforcedMethodSet`, `jwt_tenant_interceptor.go:172-183`); this ticket verifies and consumes it, and must not widen or narrow it.
  - Gateway controller changes — the HTTP mapping (`confirmBooking`/`rejectBooking`/`cancelBooking`, `booking.controller.ts:446,477,508`) exists and renders the `TransitionResponse` it receives for confirm/reject (cancel still returns `{}` — see Background and the Decision-log handoff); this ticket proves the mapping by test, it does not rewrite the controller.
  - `ApplyPaymentSignal` — DELIBERATELY out of the enforced set and refuse-only by ADR-039 D21/D21a (`(*BookingGRPCServer).ApplyPaymentSignal`, `booking_grpc.go:552-565`). Not touched.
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
  - Probe first — **IPv4 only** (`localhost` can resolve to `::1`; `nc` is absent on this image, so `nc -z localhost 15432` exits 127 = command-not-found, which must not be read as port-closed):
    ```
    # No external tool: /dev/tcp is a bash builtin, so "tool unavailable" cannot be misread as "port closed".
    if (exec 3<>/dev/tcp/127.0.0.1/15432) 2>/dev/null; then echo VENUE-PORT-OPEN; exec 3<&-; exec 3>&-; else echo VENUE-PORT-CLOSED; fi
    # Optional deeper check: DSN comes from the env var, is rewritten to IPv4, and is never echoed.
    if command -v psql >/dev/null 2>&1; then
      psql "${CSPRNG_RLS_TEST_DATABASE_URL/localhost/127.0.0.1}" -c 'select 1' >/dev/null 2>&1 && echo VENUE-REACHABLE || echo VENUE-NOT-REACHABLE-OR-AUTH
    else
      echo 'PROBE-TOOL-UNAVAILABLE (psql) — trust the /dev/tcp result'
    fi
    ```
    Exit-code reading: `/dev/tcp` failure ⇒ `VENUE-PORT-CLOSED` (pod not scheduled); `psql` absent or exit 127 ⇒ `PROBE-TOOL-UNAVAILABLE`, which is **not** venue-down — trust the `/dev/tcp` result instead; `psql` non-zero with an open port ⇒ DSN/auth problem, still never a license to improvise a role/database/port.
  - **STOP LINE:** if the probe reports `VENUE-PORT-CLOSED` or `VENUE-NOT-REACHABLE-OR-AUTH`, record the probe result (never the DSN) in `## Verification`, do not improvise a role/database/port, and run only the fake-backed adapter tests; the venue-backed AC is reported as blocked-on-venue, never as passed. If only `psql` is unavailable, the `/dev/tcp` result is authoritative; if both probes are indeterminate, report blocked-on-probe, never venue-down.
- **Temporal:** not required. `Service.Confirm/Reject/Cancel` are direct domain transitions ([TKT-188c](TKT-188c-confirm-cancel-expiry.md)); unlike the creation saga ([TKT-188e](TKT-188e-booking-saga-temporal-worker-wiring.md)) no workflow is started by these three RPCs.
- **Production seams:** the production-composition AC (AC7) additionally requires [TKT-051h](TKT-051h-booking-caller-identity-seam.md) and [TKT-051f](TKT-051f-booking-read-audit-emitter.md) at `done`. Until then AC7 is reported as blocked-on-dependency; it is never waived silently.

## Implementation details

- **Adapter flow per RPC** (mirrors the `GetBooking` shape at `booking_grpc.go:215` (`(*BookingGRPCServer).GetBooking`), same seam order):
  1. Reject nil `saga`, `s.identity`, `s.readAudit` with `codes.Unavailable` (existing guards stay; the final `not yet wired` return is deleted).
  2. Read `authz.TenantContext` from ctx; parse `TenantID` → `uuid.UUID`; `ResolveTenantByID` → `TenantResolution.Slug`; failure → fail closed (`codes.Unauthenticated`/`codes.Unavailable` per the `GetBooking` mapping). Never fall back to a slug from the request.
  3. `bookingconfig.SelectRole` on the claim roles (multi-role claim refused per D31a); `s.identity.ResolveIdentity(ctx, slug, tc.UserID, role)`; resolve only role-entitled ids (D25b).
  4. Confirm/Reject: `s.read.<Confirm|Reject>(ctx, caller, req.BookingId, <zero ConfirmInput/RejectInput>)` → domain `View` → `TransitionResponse{Booking: bookingViewFrom(view), Transitioned: true, SlotReleased: <derived>, Refunded: <derived>}`. Cancel: `s.read.Cancel(ctx, caller, req.BookingId, <zero CancelInput>)` → `TransitionOutcome` → `TransitionResponse` from the outcome fields (the canceller is server-derived inside the domain; the adapter never names it).
  5. Map the domain `*APIError` through the existing fold `mapAPIErrorToGRPC` (`booking_grpc.go:478`) (add `BookingJourneyService`-specific message prefixes only if the fold cannot carry them — no new error taxonomy).
- **Seam shape.** The read dependency is already the narrow `bookingReader` interface (`booking_grpc.go:44`); Confirm/Reject/Cancel need the same dependency to expose the three write methods. Pin the extension as a **separate narrow interface** (e.g. `bookingWriter` with `Confirm/Reject/Cancel`), NOT by growing `bookingReader` — the read seam and the write seam have different owners ([TKT-051g](TKT-051g-core-booking-read-transport.md) vs this ticket) and must not share a fate. `*booking.Service` satisfies both (`(*Service).Confirm` `service.go:710`, `(*Service).Reject` `service.go:734`, `(*Service).Cancel` `cancel.go:101`).
- **Response derivation.** `slot_released` and `refunded` come from the domain outcome (`TransitionOutcome` fields / `View.Status`), never computed in the adapter. `transitioned` is true exactly when the domain call returns a booking/outcome without an `*APIError`. The `BookingView` assembly reuses whatever view-builder `GetBooking` uses (`toProtoBookingView`, `booking_grpc.go:293`) — factor a shared helper if duplication would result; do not fork a second builder.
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
| 2026-11-23 | Merged **pass-1 fix set** from both roster lanes (both returned HOLD) — **text only**, Status stays `draft`: re-anchor every stale code citation to HEAD by **symbol name + file path** with parenthetical HEAD line numbers; re-scope AC8 to a ticket-created spec with positive write-path assertions; correct the false "cancel returns the transition body" sentence and hand the gateway rendering change to its owner; re-scope AC9 to this ticket's own `Refs:` commits; replace the STOP-LINE probe with an IPv4 fail-closed form that separates tool-unavailable from port-closed; make the `-run` zero-match failure explicit; record AC11's environmental RED | Cause of citation rot: same-day commit `a1a08487d` (TKT-307a) shifted lines by roughly 99 in `booking_grpc.go` and neighbors, so bare line numbers went stale again; symbol names plus file paths are the durable anchor and HEAD numbers are only parenthetical. This row supersedes the stale `server.go:1425` and `booking_grpc.go:417-422,431-436` parentheticals in the two 2026-11-06 rows above; those rows stay byte-identical because decision logs are append-only. AC8's old command proved nothing: the 12 pre-existing create/cancel/expiry cases contain zero confirm/reject cases and the cancel case asserts `{}`, so a green run was vacuous and the false claim had to be corrected. AC9's old `git diff HEAD` measured foreign uncommitted work, not this ticket. `nc` is absent and `localhost` may resolve to `::1`, so `nc -z localhost 15432` failed as command-not-found while the port may be open. `go test -run` can exit 0 on zero matches. AC11 is RED on foreign/pre-existing failures plus a transient `ListByProvider` break; recording it honestly beats rewriting another lane's tests. | Keep bare line numbers — rejected: they rot on the next same-day commit and already caused this rework. Accept the 12 pre-existing cases as AC8 proof — rejected: vacuous green with no confirm/reject coverage. Keep `git diff HEAD` for AC9 — rejected: it fails on other lanes' hunks such as `000062` and would make an honest bar unsatisfiable. Keep `nc -z localhost` — rejected: tool-absent and IPv6 ambiguity misreads venue-down. Tick AC11 or rewrite the foreign tests — rejected: dishonest and out of scope. Rewrite the two earlier decision-log rows in place — rejected: append-only; supersession is by addition. |
| 2026-11-23 | Merged **pass-2 technical-lane HOLD fix** — **text only**, Status stays `draft`, no AC ticks, no status/index change: AC8's jest pass bar `-v` → `--verbose`; AC9's SHA iteration rewritten to a portable `printf`-into-`while read -r sha` pipe | Pass-2 technical lane returned HOLD on a single defect: AC8's `npx jest ... -v` is rejected by Jest 30.3.0 (`Unrecognized option "v"`); `npx jest --help` lists only `--verbose`. With `--verbose` the bar parses and still fails closed on the absent `booking-write.controller.spec.ts` through `--passWithNoTests=false` — the correct fail-closed result for a draft whose spec is created by the implementer. AC9's `for sha in $commits` relied on shell word-splitting that zsh does not perform, collapsing to one iteration and risking a vacuous pass; feeding the SHAs through `while read -r sha` iterates portably, and the retained `test -n "$commits"` guard keeps the zero-commits case fail-closed. Prior rows stay byte-identical (decision logs are append-only). | Widen AC8 to a broad glob or `--passWithNoTests=true` — rejected: lets the absent spec pass vacuously, the exact defect AC8 was re-scoped to prevent. Pin an older Jest to keep `-v` — rejected: downgrades a dependency for a one-token text fix outside this ticket's scope. Drop AC9's `test -n "$commits"` guard — rejected: zero landing commits would make the schema bar pass vacuously. Rewrite an earlier decision row — rejected: append-only; supersede by addition instead. |
| 2026-11-23 | **Auto-promoted draft → open** — pre-flight pass-3 dual-lane re-review returned ACCEPT at HEAD `d9bf5956` (ticket-doc only: no dispatch instruction, no AC ticks) | Promotion review-loop history, all re-read at the single HEAD `d9bf5956`: pass 1 — both roster lanes (backend-qa technical + project-manager lifecycle) returned HOLD and a merged text-only fix set landed in `f1b8f641`; pass 2 — technical lane returned HOLD on AC8's jest `-v` flag (rejected by Jest 30.3.0) and a text-only fix (`-v` → `--verbose`) landed in `d9bf5956`; pass 3 — both lanes re-read `d9bf5956` and returned ACCEPT: the technical lane confirmed every AC pass bar sound and non-vacuous with implementation-detail grade A−, the lifecycle lane confirmed no DEFECT and metadata fresh. Under the standing **2026-11-14 auto-promotion ruling**, all-ACCEPT at one HEAD flips `Status: draft → open` in the same commit as its record, with the README index row mirrored and no separate dispatch instruction required. ACs stay unticked (11 boxes), dispatch of the build remains the user's explicit ruling, and ADR acceptance stays user-only; `## Requirements` is absent (pre-2026-11-18 ticket) and is owed at dispatch, not in this flip commit. Prior decision rows remain byte-identical (append-only). | Hold at `draft` pending a separate flip instruction — rejected: the 2026-11-14 ruling makes the flip automatic on all-ACCEPT at one HEAD. Tick ACs or dispatch implementation in this commit — rejected: ACs stay unticked until close and dispatch is the user's separate ruling; neither belongs to a promotion flip. Rewrite earlier decision rows — rejected: decision logs are append-only; supersede by addition only. |
| 2026-11-23 | Implement the three write handlers behind a **separate narrow `bookingWriter`** seam, derived from the existing `read` dependency by type assertion inside `NewBookingGRPCServerWithSeams` (constructor signature and `server.go:1830` production composition unchanged); assemble confirm/reject responses from `View.Status`/`SlotOccupied` and cancel from `TransitionOutcome`; take the D30e audit-capability decision before the domain call **without** emitting a `ReadAuditRecord` on writes | The 2026-11-06 Decision log already rejected growing `bookingReader` (it would couple two tickets' close bars); the dispatch brief's paraphrase "extend `bookingReader`" conflicts with that explicit, reasoned rule and with the brief's own "follow the ticket's Implementation details exactly", so the ticket governs. Deriving the writer from `read` (production supplies `*booking.Service`, which satisfies both narrow interfaces) gives the adapter a narrow, independently fakeable write seam with **zero production-composition diff**: adding a constructor parameter would force edits at eight call sites including the one the brief forbids to change, and a reader that is not a writer simply leaves the seam nil so all three RPCs fail closed. `Service.Confirm/Reject` return only `View`: `slot_released = !SlotOccupied` and `refunded = (Status == RELEASED)` are honest facts of the reached state (a reject whose refund failed never returns a View — it leaves the row HELD and 503s), so no adapter-side derivation is invented. The audit-capability decision mirrors `GetBooking`'s ordering; no `ReadAuditRecord` is emitted for a write because `ReadAuditSink` accepts only the `booking.read` action (ADR-039 D30c) and transition audits are domain-owned (TKT-188d). | Growing `bookingReader` — rejected: reverses a recorded decision and reopens the read leg's close bar. Adding a `write` constructor parameter — rejected: eight call-site edits including production composition, which the brief forbids; type assertion yields the same narrow seam with no production diff. A new adapter flag for `refunded` — rejected: `View` carries no such flag and inventing one would be contract drift. Emitting `booking.read` after a write — rejected: wrong sink action plus duplication of the domain's transition audit. |
| 2026-11-23 | Verification posture: run every AC bar verbatim; report **AC7 BLOCKED** with dependency statuses and **AC11 RED** on pre-existing foreign failures, with no status flip and no AC ticks by the implementer | AC7's registration test would require faking the very TKT-051h identity / TKT-051f audit seams it is meant to gate — fabricating it would violate "never fabricate" — so it is deliberately not written; the bar is run and yields `no tests to run` (zero-match FAIL) and is reported BLOCKED on TKT-051h (`open`) + TKT-051f (`qa`). AC11's scoped suite is RED on three pre-existing unrelated failures (two venue-env-gated composed-search tests and one journey settle-hook test), not on booking-write code; the coverage line is 71.6% total (server 69.4%, booking 75.9%), which meets the ≥60% bar, but the AC stays unticked because the bar's exit is non-zero. Rewriting those foreign tests to force green is out of scope and forbidden. | Writing a fake registration test to make AC7 pass — rejected: fabricates the gated seams. Waiving AC7 — rejected: the ticket says report BLOCKED, never waive. Rewriting the three foreign failures — rejected: another lane's scope and a dishonest green. Ticking any AC at implementation time — rejected: QA owns ticks and no status flip is authorized here. |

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

**Zero-match guard (binding on AC1–AC5 and AC7, every `-run`-based bar):** `go test -run` exits 0 with `testing: warning: no tests to run` when its regex matches nothing — exit 0 alone is therefore not a pass. For each such AC the pasted `-v` output MUST list at least the number of named cases/subtests its bar states, each with a `--- PASS:` line; `no tests to run`, zero `--- PASS:` lines, or a count below the stated minimum ⇒ **FAIL regardless of exit code**.

- [ ] AC1 — `ConfirmBooking` returns a `TransitionResponse` with `transitioned=true` and the domain `View` rendered through the existing view-builder, driving `Service.Confirm`. Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestConfirmBooking|TestBookingGRPC.*Confirm' -count=1 -v` → exit 0, the ConfirmBooking test(s) listed and `PASS` (happy path + illegal-transition refusal + error mapping, at least 3 subtests).
- [ ] AC2 — `RejectBooking` returns a `TransitionResponse` with `transitioned=true`, driving `Service.Reject` (refund-first order is the domain's; the adapter asserts only the response). Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestRejectBooking|TestBookingGRPC.*Reject' -count=1 -v` → exit 0, at least 3 subtests listed and `PASS` (happy path + refund-port-unavailable refusal + error mapping).
- [ ] AC3 — `CancelBooking` returns a `TransitionResponse` built from the domain `TransitionOutcome`, with the canceller server-derived (no request field carries an actor). Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestCancelBooking|TestBookingGRPC.*Cancel' -count=1 -v` → exit 0, at least 3 subtests listed and `PASS`, including one asserting the outcome's canceller equals the identity-resolved caller and one asserting the handler reads only `req.BookingId`.
- [ ] AC4 — A3 authz on the wire: a caller from another tenant confirming/rejecting/cancelling fails with `codes.PermissionDenied` (the domain `*APIError` Forbidden sentinel through the fold), never `codes.Unavailable` and never a not-found oracle. Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestBookingGRPC.*(CrossTenant|Authz|Forbidden)' -count=1 -v` → exit 0, at least 1 subtest per RPC (3 total) listed and `PASS`.
- [ ] AC5 — Nil-seam fail-closed: any of `saga`, `identity`, `readAudit` nil answers `codes.Unavailable` and the domain is never called (no panic). Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestBookingGRPC.*(NilSeam|FailClosed|Unavailable)' -count=1 -v` → exit 0, at least 1 subtest per RPC listed and `PASS`.
- [ ] AC6 — The JWT tenant interceptor enforced set still contains all three methods (no narrowing). Pass bar: `grep -c 'BookingJourneyService_\(Confirm\|Reject\|Cancel\)Booking_FullMethodName' apps/core/internal/server/jwt_tenant_interceptor.go` → output `3`, exit 0.
- [ ] AC7 — Production composition registers all three RPCs with non-nil seams (gated on [TKT-051h](TKT-051h-booking-caller-identity-seam.md) + [TKT-051f](TKT-051f-booking-read-audit-emitter.md) at `done`; until then reported blocked-on-dependency, never waived). Pass bar: `cd apps/core && go test ./internal/server/ -run 'TestBookingGRPC.*(Registration|Composition)' -count=1 -v` → exit 0, at least 1 test listed and `PASS`, asserting non-nil `identity`/`readAudit`/write-seam on the production-constructed adapter.
- [ ] AC8 — Gateway mapping is proven by a **ticket-created** spec, not by the vacuous pre-existing one. Pass bar: `cd apps/gateway && npx jest src/booking/booking-write.controller.spec.ts --runTestsByPath --passWithNoTests=false --verbose` → exit 0, with at least three named cases listed and `PASS` — one positive case each driving `confirmBooking`, `rejectBooking`, and `cancelBooking` against a fake gRPC client that returns a `TransitionResponse`, asserting the controller's success path consumes it (confirm/reject: `transition.booking.id`, translated status, `transitioned`, `slotReleased`, `refunded` rendered; cancel: the `TransitionResponse` is consumed and a 200 returned — the current `{}` body is pinned by the existing case, and rendering a cancel transition body is the gateway owner's handoff, out of scope here). The spec file `src/booking/booking-write.controller.spec.ts` is **created by this ticket's implementer**; the 12 pre-existing create/cancel/expiry cases in `booking.controller.spec.ts` contain zero confirm/reject cases and are **not** accepted as proof. `--passWithNoTests=false` makes a missing or empty spec fail closed.
- [ ] AC9 — No schema change: **this ticket's own landing commits** touch no model structs and no migration files (migration policy §0 stays untriggered). Pass bar (from repo root): `commits=$(git log --format='%H' --grep='Refs: TKT-051y'); test -n "$commits" && test -z "$(printf '%s\n' "$commits" | while read -r sha; do git diff-tree --no-commit-id --name-only -r "$sha"; done | grep -E '^apps/core/(internal/models/|migrations/)')"` → exit 0. The bar inspects only commits carrying this ticket's `Refs:` footer; foreign uncommitted hunks (e.g. `apps/core/migrations/000062_booking_fee.up.sql` and foreign `apps/core/internal/models/` edits) are explicitly excluded and are not this ticket's to fix.
- [ ] AC10 — Static gate clean on the touched packages. Pass bar: `cd apps/core && go vet ./internal/server/ ./internal/booking/` → exit 0, no diagnostics.
- [ ] AC11 — Scoped suite coverage ≥60% on the touched packages. Pass bar: `cd apps/core && go test ./internal/server/ ./internal/booking/ -count=1 -coverprofile=coverage.out && go tool cover -func=coverage.out | tail -1` → exit 0, total coverage line shows `≥60.0%` (per-package totals in the pasted output); `coverage.out` deleted after reading.

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |

## Verification

Implementer record. Every AC bar was run verbatim; outputs are summarized with
the exact command, exit code, and the `--- PASS:` evidence the zero-match guard
requires. Base HEAD at kickoff: `a2fc536a5`. Code landed in `73f7d516` (core)
and `04c5243d` (gateway). AC ticks and the close verdict remain with QA / team
lead; this section changes no AC box and no `Status`.

```
AC1  cd apps/core && go test ./internal/server/ -run 'TestConfirmBooking|TestBookingGRPC.*Confirm' -count=1 -v
     === RUN   TestConfirmBookingWritePath
     === RUN   TestConfirmBookingWritePath/happy_path_renders_the_domain_view_through_the_shared_builder
     === RUN   TestConfirmBookingWritePath/illegal_transition_refusal_folds_through_the_existing_sentinel_map
     === RUN   TestConfirmBookingWritePath/domain_sentinels_map_to_their_gRPC_codes
     === RUN   TestConfirmBookingWritePath/domain_sentinels_map_to_their_gRPC_codes/not_found
     === RUN   TestConfirmBookingWritePath/domain_sentinels_map_to_their_gRPC_codes/forbidden
     === RUN   TestConfirmBookingWritePath/domain_sentinels_map_to_their_gRPC_codes/unprocessable
     === RUN   TestConfirmBookingWritePath/domain_sentinels_map_to_their_gRPC_codes/internal
     === RUN   TestConfirmBookingWritePath/drives_a_real_Service.Confirm_over_an_in-memory_store
     --- PASS: TestConfirmBookingWritePath (0.00s)
     PASS  ok  github.com/csprng/core/internal/server  → exit 0, 9 --- PASS: lines (≥3)

AC2  cd apps/core && go test ./internal/server/ -run 'TestRejectBooking|TestBookingGRPC.*Reject' -count=1 -v
     === RUN   TestRejectBookingWritePath/{happy_path_RELEASED,refund-port-unavailable_refusal,domain_sentinels/{4}}
     --- PASS: TestRejectBookingWritePath (0.00s)
     PASS  ok  github.com/csprng/core/internal/server  → exit 0, 8 --- PASS: lines (≥3)
     (refund-port case uses a real *Service with PutDeposit seeded; refusal is 503 → Unavailable, row stays HELD)

AC3  cd apps/core && go test ./internal/server/ -run 'TestCancelBooking|TestBookingGRPC.*Cancel' -count=1 -v
     === RUN   TestCancelBookingWritePath/happy_path_builds_the_response_from_the_domain_outcome
     === RUN   TestCancelBookingWritePath/canceller_is_server-derived_from_the_identity-resolved_caller
     === RUN   TestCancelBookingWritePath/handler_reads_only_req.BookingId
     === RUN   TestCancelBookingWritePath/drives_a_real_Service.Cancel_from_PENDING
     --- PASS: TestCancelBookingWritePath (0.00s)
     PASS  ok  github.com/csprng/core/internal/server  → exit 0, 5 --- PASS: lines (≥3)
     (canceller assertion: ServerDerivedCanceller(caller) == "user-alpha" == JWT sub; only booking_id read from the request)

AC4  cd apps/core && go test ./internal/server/ -run 'TestBookingGRPC.*(CrossTenant|Authz|Forbidden)' -count=1 -v
     === RUN   TestBookingGRPCCrossTenantDenial/{confirm,reject,cancel}
     --- PASS: TestBookingGRPCCrossTenantDenial (0.00s)
     PASS  ok  github.com/csprng/core/internal/server  → exit 0, 4 --- PASS: lines (≥1 per RPC)
     (each asserts codes.PermissionDenied from the Forbidden sentinel fold and that the error message omits the booking id)

AC5  cd apps/core && go test ./internal/server/ -run 'TestBookingGRPC.*(NilSeam|FailClosed|Unavailable)' -count=1 -v
     === RUN   TestBookingGRPCNilSeamFailClosed/{confirm,reject,cancel} × {nil saga, nil identity, nil read audit, nil write seam}
     === RUN   TestBookingGRPCNilSeamFailClosed/a_non-writer_read_double_leaves_the_write_seam_nil
     --- PASS: TestBookingGRPCNilSeamFailClosed (0.00s)
     PASS  ok  github.com/csprng/core/internal/server  → exit 0, 14 --- PASS: lines (≥1 per RPC); zero domain calls on every refused path

AC6  grep -c 'BookingJourneyService_\(Confirm\|Reject\|Cancel\)Booking_FullMethodName' apps/core/internal/server/jwt_tenant_interceptor.go
     3  → exit 0

AC7  cd apps/core && go test ./internal/server/ -run 'TestBookingGRPC.*(Registration|Composition)' -count=1 -v
     testing: warning: no tests to run
     PASS  ok  github.com/csprng/core/internal/server  [no tests to run]
     → exit 0 BUT ZERO --- PASS: lines ⇒ FAIL by the binding zero-match guard.
     BLOCKED ON DEPENDENCY, NOT WAIVED: TKT-051h Status: open; TKT-051f Status: qa
     (checked at a2fc536a5). No registration test was fabricated against fake
     051h/051f seams; it lands when both owners close.

AC8  cd apps/gateway && npx jest src/booking/booking-write.controller.spec.ts --runTestsByPath --passWithNoTests=false --verbose
     PASS gateway src/booking/booking-write.controller.spec.ts
       BookingController write legs (TKT-051y AC8)
         ✓ confirmBooking renders the confirm TransitionResponse
         ✓ rejectBooking renders the reject TransitionResponse
         ✓ cancelBooking consumes the TransitionResponse and returns 200
     Test Suites: 1 passed, 1 total · Tests: 3 passed, 3 total → exit 0

AC9  commits=$(git log --format='%H' --grep='Refs: TKT-051y'); test -n "$commits" && test -z "$(printf '%s\n' "$commits" | while read -r sha; do git diff-tree --no-commit-id --name-only -r "$sha"; done | grep -E '^apps/core/(internal/models/|migrations/)')"
     → exit 0. Seven TKT-051y commits inspected (cut/pre-flight/promotion + 73f7d516 + 04c5243d);
       landing paths are booking_grpc.go, booking_grpc_write_test.go, booking-write.controller.spec.ts and docs only — no model or migration file.

AC10 cd apps/core && go vet ./internal/server/ ./internal/booking/  → exit 0, no diagnostics

AC11 cd apps/core && go test ./internal/server/ ./internal/booking/ -count=1 -coverprofile=coverage.out && go tool cover -func=coverage.out | tail -1
     coverage: 69.4% of statements  (internal/server)
     ok  github.com/csprng/core/internal/booking  75.9% of statements
     FAIL github.com/csprng/core/internal/server (exit 1) — 3 pre-existing, unrelated failures:
       --- FAIL: TestComposedSearchDenialWritesOneDenyPathAuditRecord — CSPRNG_RLS_TEST_DATABASE_URL is not set
       --- FAIL: TestComposedSearchWritesAuditRow — CSPRNG_RLS_TEST_DATABASE_URL is not set
       --- FAIL: TestNewJourneyServiceSettleTargetsServiceStore — journey settle hook targets wrong store
     go tool cover -func=coverage.out | tail -1 → total: (statements) 71.6%  (≥60.0% met)
     coverage.out deleted after reading. No foreign test was rewritten. AC11 stays
     unticked at implementer stage: the bar's exit is non-zero on foreign failures;
     the pass-1 "four failures" note below recorded an earlier transient state.
```

**Pass-1 review — AC11 environmental RED (recorded 2026-11-23, not an AC result):** the scoped AC11 suite (`cd apps/core && go test ./internal/server/ ./internal/booking/ -count=1 -coverprofile=coverage.out`) is currently RED for reasons outside this ticket: **four pre-existing failures on foreign uncommitted work** plus a **transient `ListByProvider` build break**. These are recorded, not repaired — this text-only pass touches no test and no production file, and no foreign test is rewritten to make AC11 green. At close the implementer re-runs the AC11 bar verbatim on a clean tree (all foreign hunks committed or reverted by their owners) and pastes the fresh output above; AC11 stays unticked until that run shows total coverage ≥60.0%.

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
| 2026-11-23 | `apps/core/internal/server/booking_grpc.go` | Three write handlers wired; narrow `bookingWriter` seam + shared caller/response helpers | `73f7d516abbb2bd47be1e21c5fadc8d2d1bc5ffe` |
| 2026-11-23 | `apps/core/internal/server/booking_grpc_write_test.go` | New adapter tests for AC1–AC5 | `73f7d516abbb2bd47be1e21c5fadc8d2d1bc5ffe` |
| 2026-11-23 | `apps/gateway/src/booking/booking-write.controller.spec.ts` | New ticket-created AC8 spec | `04c5243d814124445e64727b5b03cbd3a8e5aba6` |

## Risks / open questions

- **Blocked-on-dependency, not blocked-on-fact:** AC7 cannot pass until [TKT-051h](TKT-051h-booking-caller-identity-seam.md) (`open`) and [TKT-051f](TKT-051f-booking-read-audit-emitter.md) (`qa`) close. The handoff is one line per owner: 051h closes → this ticket's production-composition test activates; 051f closes → same. Neither owner owes this ticket a code change; both owe only their own close.
- **`Service.Confirm/Reject` return `View`, not `TransitionOutcome`:** the adapter must derive `slot_released`/`refunded` from `View.Status` for confirm/reject but from outcome fields for cancel. If the domain `View` does not carry enough to derive both flags honestly, the ticket stops and records the gap — it does not invent a derivation in the adapter. (Open question for the implementer; the domain is `done` and must not be changed under this ticket.)
- **Refund port:** `Service.Reject` refuses with 503 when no payment port is wired (`ErrRefundPortUnavailable`). The adapter maps it through the fold; the gateway allowlist renders it. Whether the port is wired in production is the payment lane's question, not this ticket's — AC2's fake-backed test pins the refusal path regardless.
- **Provider identity for confirm/reject:** confirm/reject are provider-driven (PENDING→HELD / HELD→RELEASED); the identity seam resolves the provider-side caller. The ADR-039 D32a membership gap (provider/org membership resolution) is [TKT-051h](TKT-051h-booking-caller-identity-seam.md)'s named external dependency — if it blocks provider-role resolution, AC1/AC2's production half reports it, and the adapter tests on the consumer-role half still land.
- **`ApplyPaymentSignal` stays refuse-only** (`(*BookingGRPCServer).ApplyPaymentSignal`, `booking_grpc.go:552-565`). If a reader walks this file and "completes" the fourth stub, the ticket has failed its scope — the gateway payment-intent leg is a different lane ([TKT-051l](TKT-051l-tenant-payment-webhook-secret.md)).
