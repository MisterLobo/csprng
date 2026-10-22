<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->

# ADR-039: Client-journey booking and slots transport — a gRPC contract on core, REST on the gateway, and the retirement of the Fiber availability routes

- **Status:** draft
- **Tags:** architecture, backend, security
- **Date:** 2026-10-22
- **Linked ticket:** `docs/tickets/TKT-051a-backend-apis.md` (this ADR must be `accepted` before that ticket implements it)
- **Author:** architect · **Reviewers:** backend-lead, security — the `backend` tag routes the buildability half to `backend-lead`, the `security` tag routes the tenant-scope, opacity and fail-closed half to `security`. The `architecture` tag would normally route to `architect`, and because the authoring agent **is** the architect, that side is carried by `backend-lead`'s structural review plus the user's acceptance. **The authoring agent may not be the sole reviewer of its own ADR** (`docs/adr/README.md:9`).

## Purpose

The client journey's browser-facing booking and slots contracts have no carrier, and the two obvious carriers are both closed. The browser contract is already settled and must not be re-litigated — the browser calls the **gateway** over REST with an `Idempotency-Key` header carrying a 32-CSPRNG-byte base64url token (`apps/web/src/lib/booking/contract.md`, TKT-155c, `done`). But the gateway proxies **no** availability route and **no** booking route today, and core's HTTP face is frozen to probes and metrics only (`docs/architecture/architecture.md:50-63`; ADR-005; `docs/architecture/mfa.md:349-355` says browser-facing flows are "**Never** on the core's public HTTP surface"). So the missing piece is exactly the **gateway-to-core carrier**, and it has to be decided before an implementer can write a line: which proto package, which service, which RPCs, which error vocabulary, where the tenant scope comes from, and what happens to the Fiber availability routes that were landed on the frozen port as an unratified exception.

Two further facts force the decision rather than follow it. First, the booking engine substrate is complete but has **no transport** (`apps/core/internal/booking/`, ~46 files; `apps/core/internal/booking/doc.go` pins a set of HTTP REST routes that the freeze forbids). Second, the **slots** half of the journey cannot be served by the search contract that already exists: `RankedCandidate.slots` is capped at 5 entries by its producer and its window is server-composed, so it cannot drive a consumer-chosen date picker. This ADR settles the carrier, the contract shape, and the disposition of the landed exception — none of which any existing ticket decides.

## Audience

- **architect:** owns this ADR — the carrier decision, the proto placement and naming, the RPC surface, the tenant-injection mechanism, the error-vocabulary rule, the disposition of the Fiber availability routes, and the ticket consequences below; author.
- **backend-lead:** reviews the `backend` half — buildability of the two proto packages and their generated code, the core gRPC adapters over the landed `availability.QueryService` and `booking.Service`, the widening of the JWT-claims interceptor's enforced method set, the gateway proxy (registry entry, thin controllers, backend seams), and the retirement of the Fiber routes.
- **security:** reviews the `security` half — the tenant-scope injection (claim-derived for the browser leg, explicitly carried for the signature-authenticated payment leg), the fail-closed rules, the idempotency-token opacity and never-echo rule, the signature-over-raw-bytes rule on the payment signal, the taken-slot non-disclosure rule, and the gateway's machine-code allowlist.
- **backend-dev (implementer of TKT-051a):** implements the two proto packages, the core gRPC adapters, the interceptor widening, the gateway proxy and the route retirement, in the order the Consequences section sets out.
- **frontend-dev (TKT-051b / TKT-155b):** consumes the gateway REST contract this ADR pins; owns no part of the carrier.
- **project-manager:** owns the ticket index, the ADR index row in `docs/adr/README.md`, and the follow-up ticket cuts named under Deferred.

## Context

**Core's HTTP face is frozen, and one route set on it is an unratified exception.** ADR-005 (`accepted`) pins `:8080` to `/healthz`, `/readyz`, `/metrics` and `:50051` to internal service-to-service calls; its "External (k8s ingress)" row refers to the **probes**. `docs/architecture/architecture.md:50-63` repeats the split. `docs/architecture/mfa.md:349-355` states the rule this ADR applies: browser-facing flows are "**Never** on the core's public HTTP surface", and an addition to a frozen port surface "requires a ticket plus an ADR amendment using the same expand/contract mechanism ADR-028 used on the cache counter". `apps/core/internal/server/availability_handler.go:14-18` declares `GET /api/v1/availability`, `GET /api/v1/availability/slots`, `GET /api/v1/availability/overrides/:id`, `GET /api/v1/availability/blocks/:id`, and `apps/core/internal/server/server.go:877` registers them on the **same Fiber app** as `/healthz` (`:877` is the `RegisterAvailabilityRoutes` call site; `/metrics` is registered at `:902`). The routes landed as TKT-147/153 work (commit `9a871c5`, "verdict A on the 206b coordination request" — TKT-153's decision log row of 2026-10-02). **No ADR amendment ever ratified that addition**, so it is drift on a frozen surface, not a precedent.

**The exception is dead.** `grep -rn "api/v1/availability" apps infrastructure` returns exactly two non-doc hits: the handler's own constant block (`availability_handler.go:14-17`) and `availability_handler_test.go`. No gateway route proxies it, no `apps/web/src` path references it (TKT-051b's risk line records the same measurement), and no `infrastructure/` manifest names it. The only other reference is in the untracked `apps/core/internal/server/discovery_handler_test.go`, which is another lane's in-flight work (see the conflict note below).

**The browser contract is settled and must not move.** `apps/web/src/lib/booking/contract.md` (TKT-155c, `done`) pins the key shape (32 CSPRNG bytes, base64url, no padding, 43 chars, `/^[A-Za-z0-9_-]{43}$/`), the header placement (`Idempotency-Key` on create requests), the retry semantics (one mint per user intent, stable across retries, fresh per intent) and the UTC-storage discipline. `apps/web/src/lib/booking/api.ts` pins the origin ("The gateway is the ONLY backend origin: every path is served under `/api/v1/*`") and the create surface's own field set (`provider_id`, `slot_start`, `slot_end`, plus optional opaque envelope fields). `apps/core/internal/booking/ids.go:58` (`NewIdempotencyToken`) is the engine's matching mint, and `ValidateIdempotencyToken` / `looksLikeUUID` (`ids.go:80`, `:129`) reject UUID-shaped tokens. **Only the gateway-to-core carrier changes.**

**The booking engine has no transport, and its pinned "Route contract" is a contract for a surface that must not exist.** `apps/core/internal/booking/doc.go:17-36` pins `POST /api/v1/bookings` (Idempotency-Key header, opaque token), `GET /api/v1/bookings/:id`, `POST /api/v1/bookings/:id/confirm`, `POST /api/v1/bookings/:id/reject`, `POST /api/v1/bookings/payment-signal`, and states that "The transport (fiber routes in internal/server) is NOT part of this slice". Those are core `:8080` routes. Under the freeze they cannot be the browser-facing path, and the doc's transport block is now a false contract.

**The search contract cannot serve the slot picker.** `proto/csprng/search/v1/search.proto:347-376` gives `RankedCandidate` a `repeated TimeSlot slots` (field 6) that the producer **caps at five** ("At most 5 entries (the producer caps; the cap is a wire bound, not a claim that no further slot exists)") over a **server-composed** window (the gateway composes it — `apps/gateway/src/discovery/dto.ts:260-265`). A picker needs every bookable slot in a **consumer-chosen** window. `TimeSlot`'s own format rule (`search.proto:303-317`) is pinned to the core consumer availability emitter (`apps/core/internal/availability/query.go:1068-1069`), so the *format* is shared while the *contents* are not.

**The slots domain seam already exists and is correct.** `apps/core/internal/availability/query.go:356` (`QueryService.Query`) validates the window in the provider's timezone, generates slots (`GenerateSlots`, `query.go:463`), drops non-bookable ones (`ShapeBookableSlots`, `apps/core/internal/availability/ports.go:415-433`), pages them (`DefaultPageSize` 50, `MaxPageSize` 100) and reports `WindowAdjusted`. `MaxWindowDays = 30` is at `ports.go:36`. The consumer view carries **two instants and nothing else** — no hold id, no name, no status, no blocking flag — deliberately, because "a booked slot's instants would expose another consumer's booking" (`ports.go:389-399`). `TestConsumerViewFiltersHeldAndBookedSlots` covers the taken-exclusion.

**The booking domain seam already exists and is correct.** `apps/core/internal/booking/service.go:405` (`Create`), `:509` (`Get`), `:648` (`Confirm`), `:672` (`Reject`), `apps/core/internal/booking/payment.go:305` (`ApplyPaymentSignal(ctx, kid, sig)`). `CreateInput` (`service.go:24-43`) is `IdempotencyToken`, `ProviderID`, `SlotStart`, `SlotEnd`, `MaxSlotDuration` — **no money field**, and the deposit expectation is a server-side seam (`BunStore.ExpectedDeposit` refuses with `ErrDepositUnknown` unless a `DepositResolver` is injected). `View` (`service.go:96-124`) is the only shape that leaves the package, and it carries no amount either.

**The carrier precedents are landed and named.** The tenant journey: `proto/csprng/tenant/v1/tenant.proto` (`service TenantJourneyService`) consumed by a thin controller (`apps/gateway/src/tenant-journey/tenant-journey.controller.ts`) registered through `GATEWAY_GRPC_PACKAGES.tenantJourney` (`apps/gateway/src/grpc/grpc-options.ts:38-46`). The search path: `GATEWAY_GRPC_PACKAGES.search`, `SEARCH_GRPC_URL || CORE_GRPC_URL || localhost:50051` (`apps/gateway/src/discovery/discovery.module.ts:36-38`, `apps/gateway/src/discovery/backends.ts:49`), a per-call deadline, and `UNAVAILABLE` on an unreachable backend with no fabricated result (`apps/gateway/src/discovery/backends.ts:100-120`). The core-side error convention: `journeyGRPCError` (`apps/core/internal/server/journey_grpc.go:396-421`) builds `msg := je.Code + ": " + je.Message` and maps by machine code, with a `default` of `status.Error(codes.Internal, "internal error")` — a generic message that never echoes the detail.

**The tenant-injection mechanism exists and is enforced per method.** TKT-106s's `NewJWTClaimsTenantInterceptor` (`apps/core/internal/server/jwt_tenant_interceptor.go`) reads the bearer from the `authorization` metadata key, validates it with `authz.ValidateClaims`, resolves roles claim-only, and attaches `authz.WithTenantContext` **then** `db.WithTenantContext`. Its enforced set is a `map[string]struct{}` keyed by the **generated** constant `searchv1.SemanticRetrieval_Search_FullMethodName` (`jwt_tenant_interceptor.go:119-123`), because "a hand-concatenated service/method string matches ZERO methods, so the interceptor would enforce nothing — a total fail-open that still reads as correct on inspection".

## Decision

**D1 — The browser-facing surface is the gateway's REST; core serves the journey over gRPC on `:50051`.** No new route is added to core's `:8080`. The gateway exposes REST under its existing global `api` prefix (so `/api/v1/*`), and translates REST to gRPC. This is the tenant-journey shape (`tenant.proto`'s header: "browser-facing `/v1/*` REST lives on apps/gateway (NestJS :3001). Core serves these domain ops mesh-internally on :50051") and it is what ADR-005 already implies for every non-probe call.

**D2 — Two proto packages, mirroring the two core domains.**

| Package | File | Service |
| --- | --- | --- |
| `csprng.availability.v1` | `proto/csprng/availability/v1/availability.proto` | `AvailabilityService` |
| `csprng.booking.v1` | `proto/csprng/booking/v1/booking.proto` | `BookingJourneyService` |

The proto tree is the cross-team contract map and it already mirrors the domain tree one-for-one (`tenant.v1` = tenant, `search.v1` = retrieval, `audit.v1`, `auth.v1`, `signal.v1`, `rtc.v1`). `internal/availability` and `internal/booking` are distinct domains with a one-way rule between them: `internal/booking` must not import `internal/availability` — it depends on a `SlotChecker` **port** (`apps/core/internal/booking/saga.go`). Two packages keep the contract-evolution unit per domain (a booking-contract change must not force a re-review of the availability contract) and let a non-booking caller reach the availability contract without a booking dependency. `BookingJourneyService` takes the journey-scoped name from `TenantJourneyService`; `AvailabilityService` takes no journey suffix because availability is a domain read, consumed by the provider console and the discovery fallback as well as by the picker.

**D3 — The search contract is NOT extended.** Three independent reasons: the search slots list is capped at five entries and its window is server-composed, so it cannot serve a consumer-chosen picker window; folding a booking-grade contract into the retrieval proto puts the booking path inside the search contract's blast radius, and `Search` is one of the two methods under the JWT-claims interceptor's enforced set, so booking would inherit a discovery-scoped authz rule; and the search proto's ownership sits with the TKT-106 family, whose surface TKT-051a's 2026-10-22 decision row explicitly refuses to duplicate.

**D4 — `csprng.availability.v1.AvailabilityService` carries exactly one RPC: the slots query.** The provider direct-row reads (`/overrides/:id`, `/blocks/:id`) are a provider-console concern owned by TKT-155a and are **not** carried over (see Deferred).

```proto
service AvailabilityService {
  rpc QuerySlots(QuerySlotsRequest) returns (QuerySlotsResponse);
}

message QuerySlotsRequest {
  string provider_id = 1;  // opaque provider id; exactly one, required
  string start_date = 2;   // YYYY-MM-DD, PROVIDER-LOCAL
  string end_date = 3;     // YYYY-MM-DD, PROVIDER-LOCAL, exclusive
  string cursor = 4;       // opaque pagination cursor
  int32 page_size = 5;    // default 50, max 100
}

message QuerySlotsResponse {
  string provider_id = 1;
  repeated TimeSlot slots = 2;  // bookable only; taken/held DROPPED, never marked
  string next_cursor = 3;
  bool window_adjusted = 4;
}

message TimeSlot {          // csprng.availability.v1.TimeSlot
  string start_utc = 1;     // RFC 3339, UTC (time.RFC3339Nano)
  string end_utc = 2;       // RFC 3339, UTC, half-open [start_utc, end_utc)
}
```

The RPC is a **transport change over the landed domain seam, not a domain change**: it calls `availability.QueryService.Query` with the same `availability.QueryRequest` and returns the same `availability.QueryResponse` fields. `MaxWindowDays = 30` (`ports.go:36`), the provider-timezone window validation, the cursor pagination, the rate limiter, the audit emission and the consumer projection (`ShapeBookableSlots`, `ports.go:415`) are all reused verbatim. The window is **provider-local calendar dates**, matching `availability.ValidatedQuery` — the picker's day grid is the provider's calendar and the browser converts the returned instants to consumer-locale display (TKT-155c's `toUtcIso`). It is deliberately **not** the `search.v1.TimeWindow` (UTC-instant) shape: mixing two window semantics inside one journey is the ambiguity this ADR removes. `csprng.availability.v1.TimeSlot` is a **separate type** from `csprng.search.v1.TimeSlot` — a cross-domain import would make the availability contract depend on the discovery-ranking contract — but it is wire-identical, and its format rule cites the same core emitter (`query.go:1068-1069`), so the two cannot drift semantically.

**D5 — The slots wire carries NO taken-state.** The response carries only bookable slots. There is no `taken`, `unavailable` or `booked` field, because the availability package's own rule is that the leak is the slot's existence and its time (`ports.go:389-399`), and marking a non-bookable slot still ships those instants. A client that must show a taken affordance gets it from the **booking-create race** (`SLOT_UNAVAILABLE`), not from the slots read.

**D6 — `csprng.booking.v1.BookingJourneyService` carries five RPCs.**

```proto
service BookingJourneyService {
  rpc CreateBooking(CreateBookingRequest) returns (CreateBookingResponse);
  rpc GetBooking(GetBookingRequest) returns (GetBookingResponse);
  rpc ConfirmBooking(ConfirmBookingRequest) returns (ConfirmBookingResponse);
  rpc RejectBooking(RejectBookingRequest) returns (RejectBookingResponse);
  rpc ApplyPaymentSignal(ApplyPaymentSignalRequest) returns (ApplyPaymentSignalResponse);
}

message CreateBookingRequest {
  string provider_id = 1;     // opaque counterparty id
  string slot_start_utc = 2;  // RFC 3339, UTC
  string slot_end_utc = 3;    // RFC 3339, UTC, exclusive
  string idempotency_key = 4; // the browser's Idempotency-Key header value, verbatim
}

message BookingView {
  string id = 1;
  string provider_id = 2;
  string consumer_id = 3;
  string org_id = 4;         // present ONLY for an entitled caller; OMITTED, not nulled
  string created_by = 5;     // present ONLY for an entitled caller; OMITTED, not nulled
  string slot_start_utc = 6;
  string slot_end_utc = 7;
  BookingStatus status = 8;
  string created_at = 9;     // RFC 3339, UTC
  string confirmed_at = 10;  // optional
  string cancelled_at = 11;  // optional
  string cancel_reason = 12; // optional
  bool slot_occupied = 13;   // derived, never stored
}

enum BookingStatus {
  BOOKING_STATUS_UNSPECIFIED = 0;
  BOOKING_STATUS_PENDING = 1;
  BOOKING_STATUS_HELD = 2;
  BOOKING_STATUS_CONFIRMED = 3;
  BOOKING_STATUS_EXPIRED = 4;
  BOOKING_STATUS_CANCELLED = 5;
  BOOKING_STATUS_RELEASED = 6;
  BOOKING_STATUS_COMPLETED = 7;
  BOOKING_STATUS_NO_SHOW = 8;
}
```

`ConfirmBookingRequest`, `RejectBookingRequest`, `GetBookingRequest` carry **only** `booking_id`; the confirm and reject request types stay empty of content beyond the path value, mirroring `booking.ConfirmInput` / `RejectInput`, which are deliberately empty (`service.go:45-56`) because the actor is server-derived (ADR-007 A3). `BookingStatus` mirrors the domain's canonical UPPER_SNAKE vocabulary (`apps/core/internal/booking/status.go:23-30`) — the same eight states, with `UNSPECIFIED` as the zero value. `BookingView` is a **proto projection of `booking.View`**, not a re-serialization of the record: the other-party keys `org_id` and `created_by` are **omitted** for an unentitled caller, per the domain's own rule (`service.go:85-95`) — in proto3 that is a message with the field left unset, and the gateway maps an unset optional field to an absent JSON key rather than a null.

**D7 — No money crosses the create RPC, in either direction.** `CreateBookingRequest` has no amount and no currency, and `BookingView` has neither, because `booking.CreateInput` has none and `booking.View` has none. The deposit expectation is a **server-side** seam (`DepositResolver`; `BunStore.ExpectedDeposit` refuses with `ErrDepositUnknown` without one). The browser's deposit step therefore has **no server-sourced amount in Phase 0**; that gap is a Deferred item with a named owner, not a field this ADR invents.

**D8 — The idempotency token travels in the request body as `idempotency_key`, not as a gRPC metadata key.** Three reasons: the sibling journey already made exactly this call (`proto/csprng/tenant/v1/tenant.proto`, transport notes: "`idempotency_key` carries the gateway's `Idempotency-Key` header verbatim into mutating RPCs; core dedupes on it"); the domain seam takes it as a field (`booking.CreateInput.IdempotencyToken`), so a metadata carrier would add a transport hop for no gain; and gRPC has **no standard idempotency metadata key**, so a hand-named one would be an invention the rest of the mesh could not find. The browser-visible contract is unchanged: the header `Idempotency-Key` on the browser-to-gateway REST call, carrying the 43-char base64url token, with UUID-shaped tokens refused as `IDEMPOTENCY_KEY_NOT_OPAQUE`. The token is namespaced server-side as `booking:create:{kid}:{token}` on the opaque tenant id (`apps/core/internal/booking/ids.go:167-178`), and it is never echoed in an error, a log, a trace or an audit payload.

**D9 — Tenant injection: the TKT-106s interceptor, widened by a descriptor-derived set; never a request field.** Every method of `AvailabilityService` and every method of `BookingJourneyService` **except** `ApplyPaymentSignal` is added to the JWT-claims interceptor's enforced set, keyed by the **generated** `FullMethodName` constants (`availabilityv1.AvailabilityService_QuerySlots_FullMethodName`, `bookingv1.BookingJourneyService_{CreateBooking,GetBooking,ConfirmBooking,RejectBooking}_FullMethodName`). The set must be a **new constructor that unions** the new methods with the existing search method (`searchv1.SemanticRetrieval_Search_FullMethodName`), because replacing the search set would silently drop `Search`'s enforcement. The hand-typed-string defect TKT-106s's review ruling R1 eliminated must not return: the set is built from the compiled service descriptors, and a certification test asserts every new method is in the set and that the set contains no string the descriptors do not produce. A request body field **never** carries the tenant for the browser leg; the claim-derived `authz.TenantContext` is the only tenant source.

**D10 — `ApplyPaymentSignal` is the one RPC that is NOT JWT-authenticated, and it carries its tenant scope explicitly.** It is authenticated by the **payment provider's signature** (ADR-007 A1), not by a session JWT: the provider presents no Core JWT, so putting the method in the JWT-enforced set would make it permanently unreachable. It therefore carries `tenant_id` — the **opaque** tenant id (ADR-007 A6: never the slug, never a human-readable key) — as a request field, and the core handler resolves the tenant scope through the **same `scopeResolver` seam** the availability surface uses (the TKT-291 tenant-scope resolver wired at `apps/core/internal/server/server.go`) before the signature check runs. The rules that make this safe are: the signature is verified over the **forwarded raw body bytes**, never over a re-serialization of the parsed message (`apps/core/internal/booking/payment.go:80-84`); the booking row is only findable inside its own tenant's schema, so a wrong tenant id is a **refusal**, never a cross-tenant search; and the A1 assertion checks the signal's amount and currency against the booking's own deposit expectation before any mutation. The gateway's webhook endpoint is **tenant-addressed** (`POST /api/v1/webhooks/payment/{tenant_id}`), forwards the raw body and the signature header verbatim, and never parses the payload to learn the tenant. This is a security claim and is routed to the `security` reviewer.

**D11 — The error vocabulary is REUSED, not invented, and the machine code leads the gRPC message.** The core side copies `journeyGRPCError` (`journey_grpc.go:396-421`) exactly: the status message is `"<MACHINE_CODE>: <caller-safe message>"`, and the canonical code is chosen by machine code, with `default → status.Error(codes.Internal, "internal error")` so an unmapped code never leaks its detail. The machine codes are the ones already in `apps/core/internal/booking/errors.go:55-98` and `apps/core/internal/availability/ports.go:447-455` — nothing is added:

| Domain code (existing) | HTTP class (existing) | gRPC canonical code |
| --- | --- | --- |
| `AUTH_REQUIRED` | 401 | `Unauthenticated` |
| `FORBIDDEN_*` (five codes) | 403 | `PermissionDenied` |
| `BOOKING_NOT_FOUND` | 404 | `NotFound` |
| `IDEMPOTENCY_KEY_CONFLICT`, `IDEMPOTENCY_KEY_NOT_OPAQUE`, `ILLEGAL_TRANSITION`, `SLOT_UNAVAILABLE` | 409 | `FailedPrecondition` |
| `VALIDATION_FAILED`, `PROVIDER_INACTIVE`, `DEPOSIT_EXPECTATION_UNKNOWN`, `PAYMENT_*` | 422 | `InvalidArgument` |
| `BOOKING_STORE_UNAVAILABLE` | 503 | `Unavailable` |
| anything else | 5xx | `Internal` ("internal error") |

`SLOT_UNAVAILABLE` is a **distinct code inside the existing 409**, not a reuse of `IDEMPOTENCY_KEY_CONFLICT`, because the two need different remedies and the domain says so explicitly (`errors.go:69-83`): one means "pick another window, your token is fine", the other means "stop reusing this token, the slot is not the problem". The four 409s share one canonical gRPC code and are told apart by the machine code in the message — the client branches on the **machine code**, never on the canonical code. ADR-007's own line (`:1020`) already records the reuse: the `23P01` exclusion-constraint violation folds into "the existing 409 vocabulary (`errors.go:91`) with no new code and no new HTTP contract".

**D12 — The gateway maps the machine code into the browser envelope through a closed allowlist.** The tenant-journey gateway precedent deliberately maps downstream failures to a **generic** envelope (`tenant-journey.service.ts:148-202`: `invalid_or_expired`, `invalid_argument`, `upstream_unavailable`, `upstream_error`), because the journey has no browser-visible branch on the downstream code. The booking leg **does** branch — the browser must tell "slot taken, pick another" (`SLOT_UNAVAILABLE`) from "your token collided" (`IDEMPOTENCY_KEY_CONFLICT`) from "network failure" (TKT-155b's error state; `apps/web/src/lib/booking/api.ts`'s `JourneyApiError`). So the booking seam maps the downstream machine code into `ErrorEnvelope.code` for a **closed allowlist** — the codes in the table above, plus `PROVIDER_NOT_FOUND` — and **every code outside the allowlist maps to a generic `upstream_error` / 502**. The raw downstream detail is never echoed into the HTTP body; it rides in the `cause` for logs only, exactly as the tenant precedent does. The safety condition: none of the allowlisted codes reveals an existence oracle — `BOOKING_NOT_FOUND` is deliberately indistinguishable from a cross-tenant row (`errors.go:126-137`), and `SLOT_UNAVAILABLE` says "not bookable", never "someone else booked it".

**D13 — The Fiber availability routes are RETIRED, and the retirement lands in the same change as the gRPC surface.** The four routes and `RegisterAvailabilityRoutes` are removed from the Fiber app; `availability_handler.go` and its test go with them. The reasons: the routes are an addition to a **frozen** port surface that no ADR amendment ever ratified (`docs/architecture/mfa.md:349-355`; ADR-028's expand/contract mechanism was not used); they have **zero non-test consumers**; and leaving them alive would keep **two carriers** for one query (Fiber JSON and gRPC) whose shapes can drift. The **domain is untouched** — `internal/availability` stays, and the gRPC adapter calls the same `QueryService`. The provider direct-row reads are **not** re-created on the gRPC surface (Deferred). The cost is low: one registration call, one handler file, one test file, and no consumer to migrate. **No separate ticket**: the retirement must land in the same change as the gRPC surface, because the two carriers must never both be live.

**D14 — `apps/core/internal/booking/doc.go`'s "Route contract" block is SUPERSEDED, and the change is a contract correction in the same commit as the gRPC adapter.** That block is source code and it currently states a false contract (core `:8080` REST routes the freeze forbids). The follow-up change must, in the same commit that lands the gRPC adapter: replace the route table with a pointer to the gRPC contract (`csprng.booking.v1.BookingJourneyService`, this ADR) and a statement that the browser-facing REST lives on the gateway; keep the block's **normative, non-transport** content (the state-machine basis, the A1/A2/A3 obligations, and the 401/403/404/409/422/503 status discipline) because that vocabulary is the domain's, not a transport's; and leave the package's "no fiber route is registered here" addenda standing, which remain true. The block's "Status discipline" list stays accurate as the **error vocabulary** the gRPC layer maps from (D11). The change belongs to **TKT-051a's implementer lane**, because TKT-051a is the slice that lands the transport over this package; it is a paragraph-level correction, not a redesign.

**D15 — The gateway proxy is IN TKT-051a's scope.** Without it the slice delivers a surface no browser can reach, and TKT-051b's C3 page depends on the reachable surface. The precedent to copy is named end to end: the `GATEWAY_GRPC_PACKAGES` registry (`apps/gateway/src/grpc/grpc-options.ts:38-46`) gains `availability` and `booking` entries sourced from the generated stubs; each package gets one `ClientGrpc` client registered through `ClientsModule.registerAsync` with `gatewayGrpcClientOptions(pkg, protoRel, url)`; the URL resolves as `process.env.AVAILABILITY_GRPC_URL || process.env.CORE_GRPC_URL || 'localhost:50051'` and `process.env.BOOKING_GRPC_URL || process.env.CORE_GRPC_URL || 'localhost:50051'` (the `SEARCH_GRPC_URL || CORE_GRPC_URL || localhost:50051` shape, `apps/gateway/src/discovery/discovery.module.ts:36-38`); each backend seam carries a **per-call deadline** and answers `UNAVAILABLE` on an unreachable backend, **never fabricating a result** (`apps/gateway/src/discovery/backends.ts:100-120`); and the REST layer is a **thin controller** in the `tenant-journey.controller.ts` shape — validate at the boundary (400/409/422), resolve the caller context, delegate everything else.

**D16 — The gateway's REST paths.** The booking paths are the ones `apps/web/src/lib/booking/api.ts` already assumes: `POST /api/v1/bookings`, `GET /api/v1/bookings/{id}`, `POST /api/v1/bookings/{id}/confirm`, `POST /api/v1/bookings/{id}/reject` (create is **201** on first create and **200** on replay, per ADR-007 §6.1 and the domain's replay rule; confirm and reject are **200**). The slots path is `GET /api/v1/availability/slots` — the same path the retired core route used, now served by the gateway, so a client that learned it still works and the gateway's surface stays shaped like its existing `/api/v1/discovery/*` routes. The payment webhook is `POST /api/v1/webhooks/payment/{tenant_id}` (D10). The `Idempotency-Key` header is read by the gateway and carried into the RPC's `idempotency_key` field (D8).

**D17 — The Phase-0 create RPC carries no envelope, and the gateway refuses one rather than dropping it.** The web client's `BookingEnvelopeFields` (`apps/web/src/lib/booking/api.ts`) are all optional, and the booking domain has **no** envelope seam and **no** column home for one (`apps/core/internal/booking/doc.go:74-78`, `:139-140`). A non-empty envelope that the gateway cannot carry must be **refused** (`422`, code `BOOKING_ENVELOPE_UNSUPPORTED`) — signed bytes are never dropped silently. The envelope is added later as a **new optional field** when the domain gains its seam; an existing field number is never reinterpreted.

## Alternatives rejected

| Alternative | Why rejected |
| --- | --- |
| Add the booking and slots REST routes to core's `:8080` | The port surface is frozen (ADR-005, `architecture.md:50-63`) and `mfa.md:349-355` requires a ticket plus an ADR amendment (expand/contract, ADR-028) for any addition. It is also the one thing `docs/architecture/mfa.md` says browser-facing flows must **never** do. |
| Extend `csprng.search.v1` with a slots or booking RPC | The search slots list is capped at 5 and its window is server-composed, so it cannot serve a consumer-chosen picker; folding booking into the retrieval proto puts the booking path inside the search contract's blast radius and under a discovery-scoped authz rule; and the search proto is owned by the TKT-106 family, whose surface TKT-051a's 2026-10-22 row refuses to duplicate. |
| One proto package `csprng.booking.v1` carrying both slots and booking | Couples two domains' contract lifecycles in one versioned unit, and forces the provider console and the discovery-fallback follow-up to depend on the booking contract to read availability. |
| One service in one package, over one Go adapter | Same coupling objection, and it puts the `internal/booking` -> `internal/availability` one-way rule at the mercy of a single adapter file. |
| Keep the Fiber availability routes, add gRPC beside them | Two live carriers for one query, whose shapes can drift; and it leaves an unratified addition to a frozen port standing as if it were a precedent. |
| Keep the Fiber availability routes, mesh-internal only, "for growth" | They have zero consumers; "for growth" is a promise with no caller, and the growth they would invite is the exact growth the freeze forbids. |
| Migrate the provider direct-row reads (`/overrides/:id`, `/blocks/:id`) onto the gRPC surface | They are a provider-console concern owned by TKT-155a, which is `draft` and does not name those paths; carrying them here would make the client journey's contract carry the provider console's contract. |
| Carry the idempotency token in a gRPC metadata key | The tenant-journey proto already carries it in the request body; the domain seam takes it as a field; and gRPC has no standard idempotency metadata key, so a hand-named one is an invention. |
| Put `tenant_id` in every request body | The TKT-106s review found that a body-supplied tenant beside a claim-derived one creates "a second, contradicting tenant source". For the browser leg the claim is the only source. |
| Put `ApplyPaymentSignal` in the JWT-enforced method set | The payment provider presents a signature, not a Core session JWT; the method would be permanently unreachable. Its scope is explicit and re-checked against the row instead. |
| Surface the raw downstream detail in the browser's error body | The tenant-journey precedent keeps the HTTP body generic for a no-oracle reason. The booking seam keeps the generic default and adds only an **allowlist** of non-existence-revealing machine codes. |
| Retire the Fiber availability routes in a separate later ticket | The two carriers must never both be live; a follow-up ticket leaves a window in which a duplicate contract is reachable. The retirement has no consumer to migrate, so the cost of doing it now is the cost of doing it later. |
| Keep `doc.go`'s route contract and let the implementer discover the freeze | The block would be a false contract in the source of truth for the package, and a package doc that lies is worse than one that is corrected. |

## Consequences

**What becomes true.** The browser reaches a real slots and booking surface over one carrier, and the core's frozen port carries only probes and metrics. The gateway holds the browser-facing REST contract and the browser's existing client contract (`apps/web/src/lib/booking/contract.md`) is unchanged — only the gateway-to-core carrier changes. The two core domains keep their own contract versions and their one-way dependency rule. The slots query is a transport change over a landed, tested domain seam, so the 30-day cap, the provider-timezone window, the taken-exclusion, the pagination and the rate limit are all inherited rather than re-implemented.

**What becomes harder.** Two proto packages, two generated stubs (Go under `apps/core/internal/grpc/pb/csprng/{availability,booking}/v1/`, TypeScript under `apps/gateway/src/proto/csprng/{availability,booking}/v1/`), two gateway clients, two thin controllers and one webhook route. The JWT-claims interceptor's enforced set grows and must stay descriptor-derived. The payment leg's explicit tenant scope is a new shape in this tree and is the one place where a tenant id is not claim-derived — it carries its own fail-closed rules (D10) and a security review.

**Enforcement surfaces.** The proto contracts are enforced by `buf lint` and by the generated stubs both sides compile against. The enforced method set is enforced by TKT-106s's certification test, which must be extended to assert the new methods are in the set and that the set contains no hand-typed string. The core's error mapping is enforced by a unit test over the domain code table (D11). The gateway's error allowlist is enforced by a test that asserts an unlisted downstream code produces the generic `upstream_error` envelope. The surface freeze is enforced by the removal itself: after D13 there is no route on core's `:8080` other than `/healthz`, `/readyz` and `/metrics`, and the JWT boundary on the Fiber app is the only auth middleware left on it.

**Conflict found in the shared tree, not resolved here.** `apps/core/internal/server/booking_handler.go` (199 lines) and `apps/core/internal/server/discovery_handler.go` (494 lines) exist **untracked** in the working tree at 2026-10-22, and `booking_handler.go` registers `/api/v1/bookings` on the **same Fiber app as `/healthz`** — the exact shape this ADR retires. No ticket in `docs/tickets/` claims either file, and no session log records an owner. They are **not** this lane's work and this ADR does not touch them. Their owner must reconcile them with D13: the Fiber booking handler is superseded by the gRPC contract and the gateway proxy, and the discovery handler is outside TKT-051a's scope (withdrawn by its 2026-10-22 decision row). Until that reconciliation happens, TKT-051a's AC that names `apps/core/internal/server/booking_handler.go` as an implementer-created file is satisfiable by an untracked foreign file, and that AC must be re-pinned by its owner.

**Trust assumptions.** The mesh is trusted to carry gRPC (ADR-005 delegates transport security to the mesh mTLS). The gateway is trusted to have validated the browser's session and to forward the bearer verbatim, and core re-validates it independently on the gRPC path (TKT-106s). The payment provider's signature is trusted for the payment leg only, and only over raw bytes.

## Deferred

| Item | Owner | What it blocks | Trigger to revisit |
| --- | --- | --- | --- |
| Provider-console availability writes (blocks/overrides CRUD) and the direct-row reads | TKT-155a's lane | The provider console's engine-API surface | When TKT-155a is dispatched; it must land its own gRPC surface or an explicitly re-ratified amendment to a frozen port |
| The DHKE booking envelope on the create RPC, and its column home | The booking-domain lane (TKT-125m's server half) | End-to-end encrypted booking creation | When the booking domain gains an envelope seam; the field is then added as a **new** optional field |
| A server-sourced deposit amount for the browser's deposit step | The payment-port lane | The deposit step showing a real amount | When a `DepositResolver` is wired; until then the create RPC carries no money (D7) |
| The `GET /v1/discovery/providers` stub replacement (a provider-listing RPC) | The follow-up ticket TKT-051a names | The direct-supply fallback | It should use `csprng.availability.v1`, not the booking contract (D2) |
| The booking package's `doc.go` route block | TKT-051a's implementer | Nothing — it lands with the adapter | Same commit as the gRPC adapter (D14) |
| A `csprng.common.v1` shared-types package | architect, on request | Nothing today | Only if a third domain needs the same wire types; until then the duplication is two two-field messages with a pinned format rule |

## Ticket consequences

| Ticket / file | Change | Owner |
| --- | --- | --- |
| `docs/tickets/TKT-051a-backend-apis.md` | Goal, Scope, Plan, ACs and Verification re-pinned onto this contract: the AC that names `apps/core/internal/server/booking_handler.go` is **withdrawn** (the Fiber booking handler is retired by D13/D14); new ACs for the two proto packages, the core gRPC adapters, the interceptor widening, the gateway proxy, the route retirement and the `doc.go` correction | TKT-051a's owner (the requester of this ruling) |
| `docs/tickets/TKT-051b-c-pages.md` | Its Depends line and its C3 risk text assume the core-side HTTP surface is the target; they must consume the **gateway** REST contract (D16) | frontend-lead |
| `docs/tickets/TKT-155b-consumer-booking-ux.md` | Its "booked/held slots excluded with taken-state copy" requirement is satisfiable only by the create-race outcome `SLOT_UNAVAILABLE`, because the slots read carries no taken flag (D5) | frontend-lead |
| `apps/web/src/lib/booking/contract.md` (TKT-155c) | **No client-visible change** — the browser-to-gateway contract (header name, key shape, retry semantics, UTC discipline) is unchanged. The file records the client contract only, so it needs no edit | frontend-dev, on change only |
| `docs/tickets/TKT-051-client-journey-impl.md` (parent) | The lane map gains the two proto packages and the gateway leg, and the parent AC's "first-booking end-to-end" now has a named carrier | project-manager |
| `apps/core/internal/booking/doc.go` | The "# Route contract" block is superseded (D14) | TKT-051a's implementer |
| `apps/core/internal/server/availability_handler.go` (+ its test) | Retired (D13) | TKT-051a's implementer |
| `apps/core/internal/server/server.go` | `RegisterAvailabilityRoutes` call removed; the two new gRPC services registered; the interceptor's enforced set widened | TKT-051a's implementer |
| `apps/core/internal/server/jwt_tenant_interceptor.go` (+ its test) | A new unioning enforced-set constructor (D9) | TKT-051a's implementer |
| `apps/gateway/src/grpc/grpc-options.ts` + a new gateway module | The registry entries, the two clients, the two thin controllers, the backend seams, the webhook route | TKT-051a's implementer |
| `proto/csprng/availability/v1/availability.proto`, `proto/csprng/booking/v1/booking.proto` | New | TKT-051a's implementer |
| `docs/adr/README.md` | The ADR-039 index row | project-manager |

## References

- [ADR-005](../adr/ADR-005-http-grpc-dual-server.md) — the HTTP/gRPC dual-server split this ADR upholds; its "External" row refers to the probes
- [ADR-007](../adr/ADR-007-booking-scheduling-engine.md) — §1.2 slot generation and the 30-day window; §2.3 the state machine; §6 the idempotency contract; A1 the payment-signal contract; A3 the authorization basis; A6 the opaque-`tid` rule
- [ADR-028](../adr/ADR-028-rate-limit-counter-dimensions.md) — the expand/contract mechanism a frozen-surface change must use
- [docs/architecture/architecture.md](../architecture/architecture.md) — the HTTP/gRPC communication table
- [docs/architecture/mfa.md](../architecture/mfa.md) — "**Never** on the core's public HTTP surface", and the ticket-plus-ADR-amendment rule for a frozen port
- `proto/csprng/tenant/v1/tenant.proto` — the journey-service precedent: REST on the gateway, gRPC on core, `idempotency_key` in the body
- `proto/csprng/search/v1/search.proto` — `TimeSlot`, `RankedCandidate` and the five-slot cap this ADR does not extend
- `apps/core/internal/server/journey_grpc.go:396-421` — `journeyGRPCError`, the machine-code-leads-the-message convention
- `apps/core/internal/server/jwt_tenant_interceptor.go` — the TKT-106s JWT-claims interceptor and its descriptor-derived enforced set
- `apps/core/internal/booking/errors.go` — the machine-code vocabulary, including `SLOT_UNAVAILABLE` inside the existing 409
- `apps/core/internal/booking/doc.go` — the pinned route contract this ADR supersedes
- `apps/core/internal/availability/ports.go` — `MaxWindowDays`, the consumer view, and the two-instants rule
- `apps/web/src/lib/booking/contract.md` — the settled client contract
- `docs/tickets/TKT-051a-backend-apis.md` — the ticket this ADR binds

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-10-22 | backend-lead, security | PENDING — draft submitted for review | Summoned; the authoring agent is not a reviewer of its own ADR (`docs/adr/README.md:9`). Not yet reviewed. |
| 2026-10-22 | backend-lead | REQUEST-CHANGES — implementation-detail grade C+ (house floor B−) | **Buildability half only** (the `backend` tag); the `security` half is the security reviewer's. **VERIFIED TRUE OF THE TREE, so these objections do not stand:** the sketched proto names PASS `buf lint` STANDARD — `csprng.availability.v1.AvailabilityService` and `csprng.booking.v1.BookingJourneyService` with the sketched message and enum names lint clean (buf 1.68.1, `buf lint` exit 0 over a scratch module carrying this repo's `proto/buf.yaml`; a negative control dropping the `Service` suffix fires `SERVICE_SUFFIX`, exit 100), so SERVICE_SUFFIX, RPC_REQUEST_STANDARD_NAME, RPC_RESPONSE_STANDARD_NAME, ENUM_VALUE_PREFIX and ENUM_ZERO_VALUE_SUFFIX are all satisfied; D9's generated-constant names match the `FullMethodName` convention; the unioning enforced-set constructor is feasible over the existing `JWTClaimsInterceptorConfig.Enforced` seam and the certification test `TestEnforcedSetCoversSearchService` (`jwt_tenant_interceptor_test.go:347`) is directly extendable; **D13's retirement is SAFE** — `grep -rn "api/v1/availability" apps infrastructure` outside `docs/` hits only `availability_handler.go:14-17` and its own test, and NO consumer exists in `apps/web-e2e`, `apps/gateway`, `apps/signal`, `apps/ops` or `apps/ai`; **D15's `CORE_GRPC_URL` is NOT an invention** (it exists at `apps/gateway/src/tenant-journey/backends.ts:304`, `tenant-journey.module.ts:41`, `audit/audit.module.ts:35`); the ts-proto output path `apps/gateway/src/proto/csprng/{availability,booking}/v1/` is correct for the existing `out: src/proto` layout, and the stubs are gitignored (`apps/gateway/.gitignore:3-4`); no existing proto duplicates a slots or booking read (`csprng.audit.v1` is `AuditService` only, `csprng.search.v1` is `SemanticRetrieval` plus `EmbeddingService`); the availability leg IS a transport change over the landed seam (the adapter can build `availability.Caller` from the interceptor's `authz.TenantContext` exactly as `availability_handler.go:141-166` does, and the store resolves privileged ownership itself). **REQUEST-CHANGES on twelve numbered findings; the three blocking ones:** (1) **the booking leg has NO named seam for the caller's own entity ids** — `booking.Caller` carries `ConsumerID`/`ProviderID`/`OrgID` (`booking/authz.go:39-57`), `AuthorizeCreate` refuses a consumer whose `ConsumerID` is empty (`authz.go:277-280`), and the read/confirm cells compare `ConsumerID`/`ProviderID`/`OrgID` (`authz.go:305`, `:311`, `:317`), but the interceptor's `authz.TenantContext` carries only `UserID`/`TenantID`/`Roles`/`RequestID` (`authz/context.go:17-41`), the booking `Store` port has no identity method (`booking/store.go:134-165`), and `tenant_template.consumers` has no subject link (`migrations/000001_init.up.sql:152-158`) — four of the five RPCs answer 403 forever as specified; (2) **the tenant-scope id FORM is unassigned** — the booking store derives its schema from the kid via `models.SchemaName(kid)` = `tenant_` + kid (`booking/bun_store.go:294-298`, `models/tenant.go:371-396`, slug-shaped only) and the provisioned schema is derived from the SLUG (`provision/provisioner.go:431-436`), while the interceptor parses the claim's `tenant_id` as a UUID (`jwt_tenant_interceptor.go:312`); D10 says the webhook carries "the opaque tenant id, never the slug" and resolves through the availability `scopeResolver`, a seam the booking store never consults; (3) **`ApplyPaymentSignalRequest`/`Response` are unspecified and the "who parses the provider payload" decision is unassigned**, while the domain verifies the signature over `PaymentSignal.RawBody` (`booking/payment.go:66-88`, `:305`). **Nine further actionable findings:** D4's claim that the consumer projection `ShapeBookableSlots` (`ports.go:415`) is "reused verbatim" is FALSE — `Query` shapes with `shapeSlots` (`query.go:479`, `:1054-1103`), `ShapeBookableSlots` has one non-test caller (`schedule/engine.go`), and the privileged view emits non-bookable slots carrying `status`/`hold_id`/`name`, so the adapter needs an explicit bookable-only rule; D11 mis-sources the availability codes (`ports.go:447-455` is the `APIError` struct, not a code list), would map the availability 422 set and both 429s (`RATE_LIMITED`, `RATE_LIMIT_UNAVAILABLE`, `query.go:239-256`) to `Internal`, and files `PAYMENT_SIGNATURE_INVALID` and `PAYMENT_TIMESTAMP_OUT_OF_TOLERANCE` as 422 where the tree returns 403 (`payment.go:220`, `:227`, `:240`); D6's `created_by` contradicts the domain's UNCONDITIONAL omission (`service.go:91-95`, `:141-159`) and `View.ReadAudit`'s transport audit obligation (`service.go:119-123`) is unstated; the create RPC's substrate entry point (`booking.Service.Create` versus the Temporal `BookingCreationWorkflow`) is unassigned (`saga.go:838`, `:888`, `:950`; `workflow.go:333`); `Cancel` (`cancel.go:101`) and `ApplyPaymentFailure` (`payment.go:484`) are omitted without a statement; `apps/core/buf.gen.yaml`'s two `go_package` managed-mode overrides are missing from the file list; `page_size` needs proto3 explicit presence to preserve the domain's `PageSizeSet`/`PageSizeError` tri-state (`ports.go:350-359`, `query.go:833-849`); the Context's "untracked `booking_handler.go` / `discovery_handler.go`" paragraph is stale (both absent at review time) and D13 leaves two doc references to the retired routes (`docs/architecture/b2-tenant-analytics.md:303`, `docs/tickets/TKT-293-provider-journey-transport.md:87`). **Per-criterion grade audit and the full numbered findings are in the session-log section of `docs/sessions/2026-10-22.md`.** `Status` stays `draft` (user-only acceptance); the decision text is the architect's and was NOT edited. |

## Decision log (append-only)

Record each material decision as a new dated row; never rewrite, reorder, or delete an existing row — supersede with a new row naming what it replaces.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-22 | The client journey's booking and slots contracts ride **gRPC on core `:50051`**, with the browser-facing REST on the **gateway**; two new proto packages (`csprng.availability.v1.AvailabilityService`, `csprng.booking.v1.BookingJourneyService`) mirror the two core domains; the Fiber availability routes are **retired** in the same change; the gateway proxy is **in TKT-051a's scope**. | The core HTTP face is frozen to probes and metrics (ADR-005, `architecture.md:50-63`), the browser contract is settled on the gateway (TKT-155c), the booking domain has no transport, and the search contract's slots list is capped at five over a server-composed window so it cannot serve a consumer-chosen picker. The only open question was therefore the carrier, and the tenant-journey precedent (REST on the gateway, gRPC on core, `idempotency_key` in the body) already answers it. | Adding REST to core's `:8080` (frozen port; `mfa.md` forbids it); extending `search.v1` (wrong capability, wrong blast radius, wrong owner); one package for both domains (couples two contract lifecycles); keeping the Fiber routes beside gRPC (two live carriers, one drift); retiring them in a later ticket (two carriers live in the window); a metadata-carried idempotency key (no standard key, and the sibling journey already chose the body field). |
