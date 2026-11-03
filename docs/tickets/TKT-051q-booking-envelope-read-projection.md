<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->
# Ticket: Booking envelope read projection

- **Type:** feature
- **Priority:** P3
- **Tags:** backend, frontend, booking
- **Status:** draft
- **Depends on:** TKT-051m (booking envelope persistence — storage + create transport, done), TKT-051g (core `GetBooking` transport, done), TKT-051i (gateway `GET /api/v1/bookings/:id` read leg, done)
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** backend-lead (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-lead (closer, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-11-04.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md) (storage + create), [TKT-051n](TKT-051n-ephemeral-consumer-wrapped-privkey.md) (consumer key producer), [TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md) (provider key provisioning), [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) (key hierarchy parent), [TKT-125m](TKT-125m-booking-ephemeral-dhke-wiring.md) (call site), [TKT-125u](TKT-125u-own-data-leg-ceremony.md) (own-data leg), [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md)

## Goal

Deliver the booking envelope read path: `GetBooking` response carries the envelope, gateway forwards the field, web page receives it, and the client side reads the JSON structure. The envelope is persisted in TKT-051m, produced in TKT-051n/051o, but this ticket owns its read-projection and live-page wiring, ensuring a full read-roundtrip for the sealed booking.

## Background / context

This ticket owns the **read half** of the booking envelope lifecycle that was split from TKT-051m:

- **TKT-051m** persists the envelope in the database (create transport).
- **TKT-051q** reads it back (read-projection + live-page wiring).
- **TKT-051n** and **TKT-051o** produce the consumer and provider secrets that seal the envelope.
- **TKT-125** provides the key hierarchy (CRK, ephemeral DHKE) that builds the envelope.

The envelope field mismatch (`booking_envelope` snake_case on the wire vs `bookingEnvelope` camelCase on the web surface) moves to this ticket: the gateway normalizes on the way in (TKT-051m), and TKT-051q owns the live-page wiring + projection on the way out.

**Verification context:** [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) makes `GetBooking` reachable and authenticated; TKT-051g lands the core read transport; this ticket adds the gateway `booking_envelope`, the web `BookingView`, and the JSON surface field (reading side). Without this ticket, an envelope stored by TKT-051m is invisible to any caller, because the response wire contract lacks the field.

**Dependency statuses (verified 2026-11-04 against `docs/tickets/README.md`):** TKT-125 `in-progress`, TKT-125p `open`, TKT-051d `draft` (gated on TKT-125 `done` per TKT-051 parent row). TKT-051d is **not** a hard dependency of this ticket: it wires per-tenant once-only PII collection for the signup/discovery surface, which this read projection neither consumes nor produces — the seam this ticket reads is TKT-051m's persisted envelope, served by TKT-051g's `GetBooking` transport and TKT-051i's gateway read leg (all three `done`). TKT-125 (`in-progress`) is the key-hierarchy parent defining the envelope structure; TKT-125p (`open`) owns provider-row linkage — both tracked as named handoffs (Risks), not as close gates.

## Scope

- **In scope (TKT-051q owns):**
  1. **Core read projection:** `proto/csprng/booking/v1/booking.proto` — `GetBookingResponse` (`:66-68`) carries only `booking = 1` and `booking_envelope` today sits only on `CreateBookingRequest` (`:27`, `= 5`); it does NOT exist on the view. This ticket adds `optional BookingEnvelope booking_envelope = 12;` to the **`BookingView`** proto message (`:136-158`; `12` is the next free field number — `1`–`11` are in use) so `GetBookingResponse.booking` carries the envelope; and adds the web field `bookingEnvelope?: BookingEnvelopeFields` to the `BookingView` interface at `apps/web/src/lib/booking/api.ts:149-164`.
  2. **Gateway read projection:** gateway `GET /api/v1/bookings/:id` returns `{... , "booking_envelope": {...}}` instead of `{...}`.
  3. **Live-page wiring:** the actual target is `apps/web/src/lib/booking/api.ts` — the `BookingView` interface at `:149` (today `id`, `provider_id`, `consumer_id`, … — there is no React component and no other view type) and `getBooking()` at `:300-307`. This ticket adds `bookingEnvelope` to that interface so `getBooking()` returns the envelope read from the gateway REST response and the (not-yet-built) page consumes the typed field (camelCase surface, snake_case wire on the way out). No component is claimed or faked.
  4. **Snake/camel mismatch normalization:** the gateway normalizes surface-field spellings on the inbound path (TKT-051m) — the outbound path normalizes the reverse (this ticket). Normalization applies **at the gateway projection boundary**: the proto/wire key is `booking_envelope` (snake_case) and the web surface property is `bookingEnvelope` (camelCase), per the browser's existing `BookingEnvelopeFields` (`api.ts:90-102`) and ADR-039 D17. On **read-back** the envelope is flat as written: keys unchanged, no type escapes, no nesting added. The two new proto fields require editing both `BookingEnvelopeFields` and `BOOKING_ENVELOPE_FIELD_NAMES`; the test at `apps/web/src/lib/booking/create-booking.spec.ts:416` uses the exact-key assertion ("the request keys are exactly the surface fields plus the envelope names").
  5. **Read projection test:** the gateway read suites (`apps/gateway/src/booking/booking.read.http.spec.ts`, `apps/gateway/src/booking/booking.controller.read.spec.ts`) and the core read tests (`apps/core/internal/booking/read_test.go`, `read_views_test.go`) assert the envelope field is present and serialized (flat JSON keys, no type escapes). `apps/web/src/lib/booking/create-booking.spec.ts` is create-only and is not the read bar.

- **Out of scope / non-goals:**
  - **Envelope creation + write:** TKT-051m creates and persists the envelope.
  - **Envelope sealing:** TKT-051n and TKT-051o produce the consumer/provider secrets.
  - **Write transport:** gateway creates and forwards the envelope on `CreateBooking`.
  - **Call site wiring:** TKT-125m wires the page → `create-booking.ts`.
  - **Provider row ownership:** TKT-125p owns the provider-row linkage.
  - **Core read transport:** TKT-051g owns `GetBooking` reachable and authenticated.

**Workflow:** ADR-039's `GetBooking` transport (TKT-051g) is the seam. This ticket adds `booking_envelope` (field `12`) to the `BookingView` proto message and to the web API view; the gateway REST converts it back to camelCase for the surface; the web `BookingView` reads and renders it. The backend stores the envelope in TKT-051m's `CREATE`, and the consumer/provider side builds the envelope in TKT-051n/051o — this ticket is the read-projection piece.

## Implementation details

**Evidence gated (read projection):**

1. **Command-based pass bars (read-projection tests — real titles in real suites):**
   ```bash
   npx jest --testPathPatterns="apps/gateway/src/booking/booking.read.http.spec.ts" --testNamePattern="returns the projected booking body"
   npx jest --testPathPatterns="apps/gateway/src/booking/booking.read.http.spec.ts" --testNamePattern="renders the documented 503"
   npx jest --testPathPatterns="apps/gateway/src/booking/booking.controller.read.spec.ts" --testNamePattern="calls getBooking with the booking id and projects the body"
   ```
   **Expected:** exit 0, each `--testNamePattern` matches the real `it(...)` title in its suite — `booking.read.http.spec.ts`: "returns the projected booking body", "renders the documented 503"; `booking.controller.read.spec.ts`: "calls getBooking with the booking id and projects the body" — and the summary shows `1 passed`, never a zero-match skip. Anchored to passing lines: the body projection at `booking.read.http.spec.ts` asserts the full projected body, and `renders the documented 503` covers the documented refusal.

2. **Source scan (fields — web camelCase, gateway exact key):**
   ```bash
   grep -rn "bookingEnvelope" apps/web/src/lib/booking/api.ts
   grep -rn '"booking_envelope"' apps/gateway/src/booking/booking.controller.ts
   ```
   **Expected:** the web envelope surface is camelCase — `bookingEnvelope` matches the browser's existing `BookingEnvelopeFields` (`api.ts:90-102`) and the `BookingView` field (`api.ts:149`); a snake_case grep on web would be the wrong convention and is not used. The gateway bar uses the **exact quoted key** `"booking_envelope"` in `booking.controller.ts` — never a substring of `booking_envelope_unsupported` (`booking-error-allowlist.ts:135-141`), which is the refusal code, not a body key.

3. **Correct read suite (create-booking.spec.ts is create-only):**
   ```bash
   npx jest --testPathPatterns="apps/gateway/src/booking/booking.read.http.spec.ts"
   ```
   **Expected:** exit 0, the whole read suite passes. `apps/web/src/lib/booking/create-booking.spec.ts` is create-only (its `describe`s run AC1 POSTs through AC9 backend-absence; the exact-key assertion is at `:416`, "the request keys are exactly the surface fields plus the envelope names") — that assertion is an input to this ticket, not its read bar.

4. **ADR-039 normalization patterns (real file, real patterns):**
   ```bash
   grep -n "message BookingView\|optional BookingEnvelope booking_envelope = 5\|rpc GetBooking" docs/adr/ADR-039-client-journey-booking-slots-transport.md
   grep -n "D17\|D12a\|D6 —" docs/adr/ADR-039-client-journey-booking-slots-transport.md
   ```
   **Expected:** exit 0; real patterns in `docs/adr/ADR-039-client-journey-booking-slots-transport.md`: `optional BookingEnvelope booking_envelope = 5` (`:124`, the create-side field D17 pins), `message BookingView` (`:147`), `rpc GetBooking(GetBookingRequest) returns (GetBookingResponse)` (`:112`), D6 (`:107`), D17, D12a (per-leg allowlist including `BOOKING_ENVELOPE_UNSUPPORTED`).

## Plan

1. **backend-lead:** [TKT-051g](TKT-051g-core-booking-read-transport.md) — the core `GetBooking` transport — is already `done` (verified against `README.md:489`, 2026-11-04); no work is owed, this is a confirmed precondition. Recorded here so the plan does not imply it is pending.
2. **backend-lead:** land [TKT-051q](TKT-051q-booking-envelope-read-projection.md) — add `booking_envelope = 12` to the `BookingView` proto message, populate it in core's `GetBooking` projection, add the gateway field, and add the web `BookingView` field (starts when 051g exists — it does).
3. **frontend-dev:** land [TKT-051q](TKT-051q-booking-envelope-read-projection.md) — live-page wiring: web `BookingView` (`api.ts:149`) and `getBooking()` (`api.ts:300-307`) read the envelope from the gateway REST response and expose it as the typed `bookingEnvelope` field.
4. QA gate (owners: frontend-testing + frontend-dev): run the ticket's scoped suites with coverage and static analysis; record results in `## Audit`.
5. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ----- | -------- | ---------- | -------------------- |
| 2026-10-27 | Cut TKT-051q as the read-projection owner (split from TKT-051m) | TKT-051m lands the storage + create transport; the read-projection lives in a separate ticket because the read-projection is a *different substrate* (response wire, API view, web component) and because the read-projection is *gated on different upstream* (TKT-051g's `GetBooking` not TKT-051m's `CreateBooking`). One ticket cannot own both a create transport and a read-projection. | Keep read-projection in 051m (rejected: one ticket own two substrates); leave read-projection unowned (rejected: envelope invisible to callers); split again (rejected: unnecessary). |
| 2026-10-27 | 051q owns the read-projection + live-page wiring + snake/camel normalization (split from 051m) | The split is documented in TKT-051m's decision log (`2026-10-27 \| supervisor \| Pass-2 fix set ... Read projection and live-page wiring move to TKT-051q`), and the 2026-10-27 reviewer (supervisor) accepts it. The 2026-10-27 decision log records the live-page wiring moving, the snake/camel normalization staying in 051q, and the 051n call-site wiring staying in 051q. The split prevents duplicate ownership of the same wire contract and a second surface of the same API. | Keep the read-projection (rejected: confusion about wire vs view ownership); leave the read-projection unowned (rejected: envelope never read); re-split the envelope across three tickets (rejected: over-split, ownership confusion). |
| 2026-11-04 | **Promotion pre-flight pass 1: HOLD from both lanes** (technical impl-details grade D, blockers B1–B7; lifecycle template compliance L1–L6) | Both read-only lanes returned HOLD on 2026-11-04. The premature `## Audit` "Promotion review pass 1 — both read-only lanes returned ACCEPT" claim is withdrawn and replaced with this truthful HOLD record. `Status` stays `draft`; promotion only after a re-review ACCEPT. | Promote now (rejected: a close bar that passes at zero work would reach `done` on paperwork); delete the premature Audit row silently (rejected: history is corrected by addition, not by erasure). |
| 2026-11-04 | **Pass-1 fix set applied (docs-only): B1–B7 + L1–L6 remediated** | Bar 1 anchors real `it` titles in `booking.read.http.spec.ts`/`booking.controller.read.spec.ts` (no zero-match vacuity); Bar 2 is camelCase-on-web (`bookingEnvelope`) plus the exact `"booking_envelope"` key on the gateway (no substring of the `booking_envelope_unsupported` allowlist code); Bar 3 names the gateway read suites because `create-booking.spec.ts` is create-only; Bar 4 cites the real `ADR-039-client-journey-booking-slots-transport.md` and its real patterns. CRITICAL proto correction: `booking_envelope` is on `CreateBookingRequest` (`= 5`), so Scope 1 adds it to the `BookingView` message as field `12` instead of claiming it already exists on `GetBookingResponse`. Lifecycle: header ordered Type→Priority→Tags→Status with the taxonomy tag `booking`; defined-role roster only; template section order restored; every AC carries its own inline pass bar (compound AC1/AC8 split, meta-AC deleted); `## AC waivers`, `## Verification`, and `## Files touched (TKT-051q)` added; Runtime/Compliance folded into Scope/Background. TKT-051d is dropped as a hard dependency (draft, gated on TKT-125 `done`): it wires per-tenant PII collection for the signup/discovery surface, which this read projection neither consumes nor produces — the seam read here is TKT-051m's persisted envelope, served by TKT-051g + TKT-051i (all `done`); TKT-125 stays `in-progress` and TKT-125p `open`, tracked as handoffs, not close gates. `Status` unchanged, no AC ticked. | Leave the bars as-is (rejected: zero-match/notes-only bars pass vacuously); split this into code tickets (rejected: the dispatch shape is a single docs-only fix lane); keep TKT-051d as a hard gate (rejected: it would hold this ticket's close hostage to a different surface's PII wiring). |

## Acceptance criteria

- [ ] **AC1 — Proto:** `BookingView` carries `booking_envelope`. Pass bar: `grep -n "booking_envelope = 12" proto/csprng/booking/v1/booking.proto` → exit 0, prints `optional BookingEnvelope booking_envelope = 12;` inside `message BookingView` (`:136-158`; `12` = next free field number, `1`–`11` in use).
- [ ] **AC2 — Go:** core `GetBooking` populates the view envelope (generated `booking.pb.go` exposes it and the handler sets it). Pass bar: `cd apps/core && go build ./...` → exit 0.
- [ ] **AC3 — Gateway:** `GET /api/v1/bookings/:id` returns a `booking_envelope` key in the body. Pass bar: `npx jest --testPathPatterns="apps/gateway/src/booking/booking.read.http.spec.ts" --testNamePattern="returns the projected booking body"` → exit 0, `1 passed`; the asserted body includes the `booking_envelope` key.
- [ ] **AC4 — Web:** `BookingView` (`api.ts:149`) exposes `bookingEnvelope` and `getBooking()` (`api.ts:300-307`) returns it. Pass bar: `grep -n "bookingEnvelope" apps/web/src/lib/booking/api.ts` → exit 0, matches in `BookingView` and `BookingEnvelopeFields` (`:90-102`).
- [ ] **AC5 — Normalization:** wire key `booking_envelope` (snake_case) maps to surface property `bookingEnvelope` (camelCase) at the gateway projection boundary. Pass bar: `grep -rn '"booking_envelope"' apps/gateway/src/booking/booking.controller.ts` → exit 0 AND `grep -n "bookingEnvelope" apps/web/src/lib/booking/api.ts` → exit 0.
- [ ] **AC6 — Read suite:** the gateway read-projection suite is green. Pass bar: `npx jest --testPathPatterns="apps/gateway/src/booking/booking.read.http.spec.ts"` → exit 0, all tests passed, `0 failed`.
- [ ] **AC7 — No duplication:** exactly one definition per legitimate surface — proto `BookingView.booking_envelope` (field `12`), gateway REST key `booking_envelope`, web `BookingView.bookingEnvelope`, core persisted columns (TKT-051m). Pass bar: `grep -n "booking_envelope" proto/csprng/booking/v1/booking.proto` → exit 0, exactly two hits — field `5` on `CreateBookingRequest` and field `12` on `BookingView` — and no field on `GetBookingResponse` itself.
- [ ] **AC8 — Flat read-back:** the envelope is read back exactly as written by TKT-051m (flat JSON keys, unchanged). Pass bar: `npx jest --testPathPatterns="apps/web/src/lib/booking/create-booking.spec.ts" --testNamePattern="the request keys are exactly the surface fields plus the envelope names"` → exit 0, `1 passed` (the real `it` at `create-booking.spec.ts:416`, asserting the exact key set).
- [ ] **AC9 — `go vet`:** run from `apps/core`. Pass bar: `cd apps/core && go vet ./...` → exit 0, no findings.
- [ ] **AC10 — `tsc`:** the web typecheck passes. Pass bar: `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0, no errors.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

No waivers: every box above is unticked on a `draft` ticket and will be ticked only against pasted gate evidence.

## Verification

Commands are pasted here at implementation; this section records no results while the ticket is `draft`:

```
npx jest --testPathPatterns="apps/gateway/src/booking/booking.read.http.spec.ts"  → exit 0 + summary (at close)
cd apps/core && go vet ./...                                                     → exit 0 (at close)
npx tsc --noEmit -p apps/web/tsconfig.json                                       → exit 0 (at close)
node scripts/gate-doc-integrity.mjs                                             → REGRESSION 0 (at close)
```

## Audit

| Phase | Owner | Gate | Result | Evidence |
| --- | --- | --- | --- | --- |
| Draft | backend-lead | promotion pre-flight pass 1 (2026-11-04) | HOLD | Both read-only lanes HOLD: technical B1–B7 (impl-details grade D) and lifecycle L1–L6 (template compliance). This record supersedes the earlier premature "Promotion review pass 1 ACCEPT" claim. `Status` stays `draft`; promotion only after a re-review ACCEPT. |
| Implementation | (pending) | QA gate (testing + static) | (pending) | To be filled when implementation lands. |

## Files touched (TKT-051q)

- `docs/tickets/TKT-051q-booking-envelope-read-projection.md` (this ticket; created + pass-1 fix set).
- `docs/tickets/README.md` (index row: tags `backend, frontend, api` → `backend, frontend, booking`).
- `docs/sessions/2026-11-04.md` (pass-1 verdict section — not this lane's edit).
- Git census 2026-11-04: two pre-existing commits mentioning TKT-051q — `c909848c28b1cb262e0e324be751cb1ec4299cba` (session append, no code paths) and `afc41db025a4338ae247e4bebabbbd4e9dd4cbc8` (ticket cut: this file + README row). No implementation commits landed. Expected implementation paths (not yet landed; listed honestly as pending): `proto/csprng/booking/v1/booking.proto` (`BookingView` field `12`), `apps/core/internal/server/booking_grpc.go` (core projection), `apps/gateway/src/booking/booking.controller.ts` (gateway key), `apps/web/src/lib/booking/api.ts` (`BookingView.bookingEnvelope`), `apps/gateway/src/booking/booking.read.http.spec.ts` + `booking.controller.read.spec.ts` (read projection tests), `apps/core/internal/booking/read_test.go` / `read_views_test.go`.

## Risks / open questions

- **Workflow complexity:** this ticket adds the read-projection side of an envelope that TKT-051m writes, TKT-051n/051o seal, and TKT-125 (`in-progress`) defines the key hierarchy for. If the envelope changes on the write side, the read side must be updated (shared-version discipline).
- **Snake/camel mismatch:** ensure the normalization boundary (snake wire `booking_envelope` ↔ camel surface `bookingEnvelope`) is consistent across create (TKT-051m) and read (TKT-051q) paths.
- **Live-page wiring:** the web target is `BookingView` (`api.ts:149`) + `getBooking()` (`api.ts:300-307`); there is no React component yet — if the envelope structure changes, the page that consumes `bookingEnvelope` must be updated in the same commit.
