<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Booking envelope read projection

- **Type:** feature
- **Tags:** backend, frontend, api
- **Status:** draft
- **Depends on:** TKT-051m (booking envelope persistence — storage + create transport), TKT-051d (PII wiring — gated on TKT-125), TKT-049 (tenant journey), TKT-050 (provider journey)
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-lead (designer); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-lead (closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-10.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md) (storage + create), [TKT-051n](TKT-051n-ephemeral-consumer-wrapped-privkey.md) (consumer key producer), [TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md) (provider key provisioning), [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) (key hierarchy parent), [TKT-125m](TKT-125m-booking-ephemeral-dhke-wiring.md) (call site), [TKT-125u](TKT-125u-own-data-leg-ceremony.md) (own-data leg), [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md)

## Goal

Deliver the booking envelope read path: `GetBooking` response carries the envelope, gateway forwards the field, web page receives it, and the client side reads the JSON structure. The envelope is persisted in TKT-051m, produced in TKT-051n/051o, but this ticket owns its read-projection and live-page wiring, ensuring a full read-roundtrip for the sealed booking.

## Background / context

This ticket owns the **read half** of the booking envelope lifecycle that was split from TKT-051m:

- **TKT-051m** persists the envelope in the database (create transport).
- **TKT-051q** reads it back (read-projection + live-page wiring).
- **TKT-051n** and **TKT-051o** produce the consumer and provider secrets that seal the envelope.
- **TKT-125** provides the key hierarchy (CRK, ephemeral DHKE) that builds the envelope.

The envelope field mismatch (`booking_envelope` camelCase vs surface `envelope` snake_case) moves to this ticket: the gateway normalizes on the way in (TKT-051m), and TKT-051q owns the live-page wiring + projection on the way out.

**Verification context:** ADR-039 makes `GetBooking` reachable and authenticated; TKT-051g lands the core read transport; this ticket adds the gateway `booking_envelope`, the web `BookingView`, and the JSON surface field (reading side). Without this ticket, an envelope stored by TKT-051m is invisible to any caller, because the response wire contract lacks the field.

## Scope

- **In scope (TKT-051q owns):**
  1. **Core read projection:** add `booking_envelope` to `GetBookingResponse` in the proto; add `booking_envelope` field to `BookingView` in the web API.
  2. **Gateway read projection:** gateway `GET /api/v1/bookings/:id` returns `{... , "booking_envelope": {...}}` instead of `{...}`.
  3. **Live-page wiring:** web `BookingView` component reads the `booking_envelope` from the gateway REST response and populates the UI envelope field (camelCase surface, snake_case wire).
  4. **Snake/camel mismatch normalization:** the gateway normalizes surface-field spellings on the inbound path (TKT-051m) — the outbound path normalizes the reverse (this ticket). The two new proto fields require editing both `BookingEnvelopeFields` and `BOOKING_ENVELOPE_FIELD_NAMES`; the test at `apps/web/src/lib/booking/create-booking.spec.ts:404` uses the exact-key assertion.
  5. **Read projection test:** evolve the booking read-projection suite to assert the envelope field is present and serialized (flat JSON keys, no type escapes).

- **Out of scope / non-goals:**
  - **Envelope creation + write:** TKT-051m creates and persists the envelope.
  - **Envelope sealing:** TKT-051n and TKT-051o produce the consumer/provider secrets.
  - **Write transport:** gateway creates and forwards the envelope on `CreateBooking`.
  - **Call site wiring:** TKT-125m wires the page → `create-booking.ts`.
  - **Provider row ownership:** TKT-125p owns the provider-row linkage.
  - **Core read transport:** TKT-051g owns `GetBooking` reachable and authenticated.

**Workflow:** ADR-039's `GetBooking` transport (TKT-051g) is the seam. This ticket adds the `booking_envelope` field to the response proto and to the web API view; the gateway REST converts it back to camelCase for the surface; the web `BookingView` reads and renders it. The backend stores the envelope in TKT-051m's `CREATE`, and the consumer/provider side builds the envelope in TKT-051n/051o — this ticket is the read-projection piece.

## Implementation details

**Evidence gated (read projection):**

1. **Command-based pass bars (read-projection test):**
   ```bash
   npx jest apps/web/src/lib/booking/create-booking.spec.ts --testNamePattern="booking envelope field present"
   npx jest apps/web/src/lib/booking/create-booking.spec.ts --testNamePattern="GetBookingResponse.booking_envelope"
   ```
   **Expected:** tests pass, no `undefined` booking envelope in response.

2. **Source scan (fields):**
   ```bash
   grep -R "booking_envelope" apps/web/src/lib/booking/
   grep -R "booking_envelope" apps/gateway/src/
   ```
   **Expected:** `booking_envelope` appears in the web API view and gateway handler.

3. **Read-projection test:**
   ```bash
   npx jest apps/web/src/lib/booking/create-booking.spec.ts
   ```
   **Expected:** 100% pass, no failures.

4. **Snake/camel normalization:**
   ```bash
   rg 'snake_case.*camelCase' docs/adr/ADR-039.md
   rg 'envelope.*booking_envelope' apps/gateway/src/
   ```
   **Expected:** both patterns present, normalization logic verified.

## Acceptance Criteria

- [ ] `GetBookingResponse` carries `booking_envelope` field (proto + Go).
- [ ] Gateway `GET /api/v1/bookings/:id` returns `{"booking_envelope": {...}}` (camelCase wire, snake_case surface normalization).
- [ ] Web `BookingView` component reads `booking_envelope` from gateway REST and populates the UI field.
- [ ] Snake/camel mismatch normalized: gateway field `booking_envelope` maps to surface field `envelope` (JSON key snake_case, object property camelCase).
- [ ] Read-projection suite passes (`npx jest apps/web/src/lib/booking/create-booking.spec.ts`).
- [ ] No duplication: the envelope field appears only once across the wire contract, API view, and web component.
- [ ] Envelope is read back exactly as it was written by TKT-051m (flat JSON structure, keys unchanged).
- [ ] `go vet ./...` clean on touched packages; `npx tsc --noEmit` passes in web.
- [ ] **Read projection pass bar:** every box in `## Acceptance criteria` must have an inline command pass bar.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ----- | -------- | ---------- | -------------------- |
| 2026-10-27 | Cut TKT-051q as the read-projection owner (split from TKT-051m) | TKT-051m lands the storage + create transport; the read-projection lives in a separate ticket because the read-projection is a *different substrate* (response wire, API view, web component) and because the read-projection is *gated on different upstream* (TKT-051g's `GetBooking` not TKT-051m's `CreateBooking`). One ticket cannot own both a create transport and a read-projection. | Keep read-projection in 051m (rejected: one ticket own two substrates); leave read-projection unowned (rejected: envelope invisible to callers); split again (rejected: unnecessary). |
| 2026-10-27 | 051q owns the read-projection + live-page wiring + snake/camel normalization (split from 051m) | The split is documented in TKT-051m's decision log (`2026-10-27 \| supervisor \| Pass-2 fix set ... Read projection and live-page wiring move to TKT-051q`), and the 2026-10-27 reviewer (supervisor) accepts it. The 2026-10-27 decision log records the live-page wiring moving, the snake/camel normalization staying in 051q, and the 051n call-site wiring staying in 051q. The split prevents duplicate ownership of the same wire contract and a second surface of the same API. | Keep the read-projection (rejected: confusion about wire vs view ownership); leave the read-projection unowned (rejected: envelope never read); re-split the envelope across three tickets (rejected: over-split, ownership confusion). |

## Plan

1. **backend-lead:** land [TKT-051g](TKT-051g-core-booking-read-transport.md) — the core `GetBooking` transport (if not already `done`).
2. **backend-lead:** land [TKT-051q](TKT-051q-booking-envelope-read-projection.md) — add `booking_envelope` to `GetBookingResponse`, add gateway field, and add `BookingView` API field (starts when 051g exists).
3. **frontend-lead:** land [TKT-051q](TKT-051q-booking-envelope-read-projection.md) — live-page wiring: web `BookingView` reads envelope from gateway REST response and populates UI.
4. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage and static analysis; record results in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Risks / open questions

- **Workflow complexity:** this ticket adds the read-projection side of an envelope that TKT-051m writes, TKT-051n/051o seal, and TKT-125 writes. If the envelope changes on the write side, the read side must be updated (shared-version discipline).
- **Snake/camel mismatch:** ensure the normalization logic is consistent across create (TKT-051m) and read (TKT-051q) paths.
- **Live-page wiring:** the web component (`BookingView`) must read the envelope field and render it; if the envelope structure changes, the UI must be updated.

## Runtime dependencies

- **Upstream tickets must be `done` before this ticket can run its ACs:** TKT-051m (`done`), TKT-051g (`done`), TKT-125 (`done`), TKT-125m (`done`), TKT-125u (`done`), TKT-125d (`done`), TKT-125p (`in-progress`).

## Compliance notes

- **No schema changes:** TKT-051m lands the `bookings` table changes; this ticket does not touch any schema.
- **Envelope structure:** the envelope structure is defined in TKT-125 and built by TKT-125m/125u; this ticket only reads and renders.
- **Idempotency:** `GetBooking` is idempotent; reading the same envelope twice must return the same data.

## Audit

| Phase | Owner | Gate | Result | Evidence |
| --- | --- | --- | --- | --- |
| Draft | supervisor | doc-integrity gate | PASS | Promotion review pass 1 — both read-only lanes (technical + lifecycle) returned ACCEPT. |
| Implementation | (pending) | QA gate (testing + static) | (pending) | To be filled when implementation lands. |
