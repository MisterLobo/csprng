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

The envelope field mismatch moves to this ticket: the gateway normalizes on the way in (TKT-051m, create side), and TKT-051q owns the live-page wiring + projection on the way out. **Read-path mapping rule (decided, pass-2 B3): no case conversion on read** — proto field `booking_envelope` → gateway JSON key `booking_envelope` → web `BookingView.booking_envelope`, verbatim snake_case at every hop (gateway REST and web `BookingView` are snake_case as today). The camelCase spelling `bookingEnvelope` exists only on the web→gateway create request, which is already landed and is not this ticket's read bar.

**Verification context:** [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) makes `GetBooking` reachable and authenticated; TKT-051g lands the core read transport; this ticket adds the gateway `booking_envelope`, the web `BookingView`, and the JSON surface field (reading side). Without this ticket, an envelope stored by TKT-051m is invisible to any caller, because the response wire contract lacks the field.

**Dependency statuses (verified 2026-11-04 against `docs/tickets/README.md`):** TKT-125 `in-progress`, TKT-125p `open`, TKT-051d `draft` (gated on TKT-125 `done` per TKT-051 parent row). TKT-051d is **not** a hard dependency of this ticket: it wires per-tenant once-only PII collection for the signup/discovery surface, which this read projection neither consumes nor produces — the seam this ticket reads is TKT-051m's persisted envelope, served by TKT-051g's `GetBooking` transport and TKT-051i's gateway read leg (all three `done`). TKT-125 (`in-progress`) is the key-hierarchy parent defining the envelope structure; TKT-125p (`open`) owns provider-row linkage — both tracked as named handoffs (Risks), not as close gates.

## Scope

- **In scope (TKT-051q owns):**
  1. **Core read projection:** `proto/csprng/booking/v1/booking.proto` — `GetBookingResponse` (`:66-68`) carries only `booking = 1` and `booking_envelope` today sits only on `CreateBookingRequest` (`:27`, `= 5`); it does NOT exist on the view. This ticket adds `optional BookingEnvelope booking_envelope = 12;` to the **`BookingView`** proto message (`:136-158`; `12` is the next free field number — `1`–`11` are in use) so `GetBookingResponse.booking` carries the envelope; and adds the web field `booking_envelope?: BookingEnvelopeFields` to the `BookingView` interface at `apps/web/src/lib/booking/api.ts:149-164` (snake_case, verbatim with the gateway JSON — `BookingView`'s existing fields are all snake_case).
  2. **Gateway read projection:** gateway `GET /api/v1/bookings/:id` returns `{... , "booking_envelope": {...}}` instead of `{...}` (snake_case key, verbatim with the proto field name, matching the gateway's existing `booking_id` / `created_at` emit style).
  3. **Live-page wiring:** the actual target is `apps/web/src/lib/booking/api.ts` — the `BookingView` interface at `:149` (today `id`, `provider_id`, `consumer_id`, … — there is no React component and no other view type) and `getBooking()` at `:300-307`. This ticket adds `booking_envelope` to that interface so `getBooking()` returns the envelope read verbatim from the gateway REST response and the (not-yet-built) page consumes the typed field (snake_case verbatim on the way out — `bookingRequest()` performs no case conversion). No component is claimed or faked.
  4. **Snake/camel mapping rule (decided, pass-2 B3): no case conversion on the read path.** Proto field `booking_envelope` → gateway JSON key `booking_envelope` → web `BookingView.booking_envelope`, verbatim snake_case at every hop. The camelCase spelling exists only on the web→gateway create request (`BookingEnvelopeFields` inner keys at `api.ts:90-102` and the gateway's `body.bookingEnvelope` read at `booking.controller.ts:201`), already landed by TKT-051m. On **read-back** the envelope is flat as written: keys unchanged, no type escapes, no nesting added. **Exactly one new proto field:** `booking_envelope = 12` on `BookingView`. `BookingEnvelopeFields` and `BOOKING_ENVELOPE_FIELD_NAMES` need **no edit** — they already list every inner envelope key and serve as the type of `BookingView.booking_envelope`. The test at `apps/web/src/lib/booking/create-booking.spec.ts:416` ("the request keys are exactly the surface fields plus the envelope names") is **create-side only** — it pins the create request key set and is an input to this ticket, not its read bar.
  5. **Read projection test:** the gateway read suites (`apps/gateway/src/booking/booking.read.http.spec.ts`, `apps/gateway/src/booking/booking.controller.read.spec.ts`), the core read tests (`apps/core/internal/booking/read_test.go`, `read_views_test.go`), and a new web read spec (`apps/web/src/lib/booking/get-booking.spec.ts`, created by this ticket's implementation — no web `getBooking` spec exists today) assert the envelope field is present and serialized (flat JSON keys, no type escapes). `apps/web/src/lib/booking/create-booking.spec.ts` is create-only and is not the read bar.

- **Out of scope / non-goals:**
  - **Envelope creation + write:** TKT-051m creates and persists the envelope.
  - **Envelope sealing:** TKT-051n and TKT-051o produce the consumer/provider secrets.
  - **Write transport:** gateway creates and forwards the envelope on `CreateBooking`.
  - **Call site wiring:** TKT-125m wires the page → `create-booking.ts`.
  - **Provider row ownership:** TKT-125p owns the provider-row linkage.
  - **Core read transport:** TKT-051g owns `GetBooking` reachable and authenticated.

**Workflow:** ADR-039's `GetBooking` transport (TKT-051g) is the seam. This ticket adds `booking_envelope` (field `12`) to the `BookingView` proto message and to the web API view; the gateway REST emits the proto field name verbatim (`booking_envelope`, snake_case, matching its existing `booking_id` / `created_at` style) and the web `BookingView` carries it verbatim — **no case conversion on the read path** (Scope 4 mapping rule). The backend stores the envelope in TKT-051m's `CREATE`, and the consumer/provider side builds the envelope in TKT-051n/051o — this ticket is the read-projection piece.

## Implementation details

**Evidence gated (read projection):**

1. **Command-based pass bars (read-projection tests — real titles in real suites; jest configs live at `apps/gateway/jest.config.ts` and `apps/web/jest.config.cts`, so every jest bar `cd`s into the package and uses package-relative patterns):**
   ```bash
   cd apps/gateway && npx jest --testPathPatterns="src/booking/booking.read.http.spec.ts" --testNamePattern="returns the projected booking body"
   cd apps/gateway && npx jest --testPathPatterns="src/booking/booking.read.http.spec.ts" --testNamePattern="renders the documented 503"
   cd apps/gateway && npx jest --testPathPatterns="src/booking/booking.controller.read.spec.ts" --testNamePattern="calls getBooking with the booking id and projects the body"
   cd apps/web && npx jest --testPathPatterns="src/lib/booking/get-booking.spec.ts" --testNamePattern="returns the booking with its envelope"
   ```
   **Expected:** exit 0, each `--testNamePattern` matches the real `it(...)` title in its suite — `booking.read.http.spec.ts`: "returns the projected booking body", "renders the documented 503"; `booking.controller.read.spec.ts`: "calls getBooking with the booking id and projects the body" — and the summary shows `1 passed`, never a zero-match skip. Anchored to passing lines: the body projection at `booking.read.http.spec.ts` asserts the full projected body, and `renders the documented 503` covers the documented refusal.

2. **Source scan (fields — web snake_case verbatim, gateway exact key):**
   ```bash
   grep -n "booking_envelope" apps/web/src/lib/booking/api.ts
   grep -rn '"booking_envelope"' apps/gateway/src/booking/booking.controller.ts
   ```
   **Expected:** the web envelope surface is snake_case verbatim (decided mapping rule, Scope 4) — the lowercase `booking_envelope` grep hits the new `BookingView.booking_envelope` field (`api.ts:149`) exactly once; it cannot hit `BookingEnvelopeFields` (`:90`) or `BOOKING_ENVELOPE_FIELD_NAMES` (`:105`), which differ in case. The gateway bar uses the **exact quoted key** `"booking_envelope"` in `booking.controller.ts` — never a substring of `booking_envelope_unsupported` (`booking-error-allowlist.ts:135-141`), which is the refusal code, not a body key.

3. **Correct read suite (create-booking.spec.ts is create-only):**
   ```bash
   cd apps/gateway && npx jest --testPathPatterns="src/booking/booking.read.http.spec.ts"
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
3. **frontend-dev:** land [TKT-051q](TKT-051q-booking-envelope-read-projection.md) — live-page wiring: web `BookingView` (`api.ts:149`) and `getBooking()` (`api.ts:300-307`) read the envelope verbatim from the gateway REST response and expose it as the typed `booking_envelope` field.
4. QA gate (owners: frontend-testing + frontend-dev): run the ticket's scoped suites with coverage and static analysis; record results in `## Audit`.
5. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ----- | -------- | ---------- | -------------------- |
| 2026-10-27 | Cut TKT-051q as the read-projection owner (split from TKT-051m) | TKT-051m lands the storage + create transport; the read-projection lives in a separate ticket because the read-projection is a *different substrate* (response wire, API view, web component) and because the read-projection is *gated on different upstream* (TKT-051g's `GetBooking` not TKT-051m's `CreateBooking`). One ticket cannot own both a create transport and a read-projection. | Keep read-projection in 051m (rejected: one ticket own two substrates); leave read-projection unowned (rejected: envelope invisible to callers); split again (rejected: unnecessary). |
| 2026-10-27 | 051q owns the read-projection + live-page wiring + snake/camel normalization (split from 051m) | The split is documented in TKT-051m's decision log (`2026-10-27 \| supervisor \| Pass-2 fix set ... Read projection and live-page wiring move to TKT-051q`), and the 2026-10-27 reviewer (supervisor) accepts it. The 2026-10-27 decision log records the live-page wiring moving, the snake/camel normalization staying in 051q, and the 051n call-site wiring staying in 051q. The split prevents duplicate ownership of the same wire contract and a second surface of the same API. | Keep the read-projection (rejected: confusion about wire vs view ownership); leave the read-projection unowned (rejected: envelope never read); re-split the envelope across three tickets (rejected: over-split, ownership confusion). |
| 2026-11-04 | **Promotion pre-flight pass 1: HOLD from both lanes** (technical impl-details grade D, blockers B1–B7; lifecycle template compliance L1–L6) | Both read-only lanes returned HOLD on 2026-11-04. The premature `## Audit` "Promotion review pass 1 — both read-only lanes returned ACCEPT" claim is withdrawn and replaced with this truthful HOLD record. `Status` stays `draft`; promotion only after a re-review ACCEPT. | Promote now (rejected: a close bar that passes at zero work would reach `done` on paperwork); delete the premature Audit row silently (rejected: history is corrected by addition, not by erasure). |
| 2026-11-04 | **Pass-1 fix set applied (docs-only): B1–B7 + L1–L6 remediated** | Bar 1 anchors real `it` titles in `booking.read.http.spec.ts`/`booking.controller.read.spec.ts` (no zero-match vacuity); Bar 2 is camelCase-on-web (`bookingEnvelope`) plus the exact `"booking_envelope"` key on the gateway (no substring of the `booking_envelope_unsupported` allowlist code); Bar 3 names the gateway read suites because `create-booking.spec.ts` is create-only; Bar 4 cites the real `ADR-039-client-journey-booking-slots-transport.md` and its real patterns. CRITICAL proto correction: `booking_envelope` is on `CreateBookingRequest` (`= 5`), so Scope 1 adds it to the `BookingView` message as field `12` instead of claiming it already exists on `GetBookingResponse`. Lifecycle: header ordered Type→Priority→Tags→Status with the taxonomy tag `booking`; defined-role roster only; template section order restored; every AC carries its own inline pass bar (compound AC1/AC8 split, meta-AC deleted); `## AC waivers`, `## Verification`, and `## Files touched (TKT-051q)` added; Runtime/Compliance folded into Scope/Background. TKT-051d is dropped as a hard dependency (draft, gated on TKT-125 `done`): it wires per-tenant PII collection for the signup/discovery surface, which this read projection neither consumes nor produces — the seam read here is TKT-051m's persisted envelope, served by TKT-051g + TKT-051i (all `done`); TKT-125 stays `in-progress` and TKT-125p `open`, tracked as handoffs, not close gates. `Status` unchanged, no AC ticked. | Leave the bars as-is (rejected: zero-match/notes-only bars pass vacuously); split this into code tickets (rejected: the dispatch shape is a single docs-only fix lane); keep TKT-051d as a hard gate (rejected: it would hold this ticket's close hostage to a different surface's PII wiring). |
| 2026-11-04 | **Promotion pre-flight pass 2: HOLD from both lanes** (technical B1–B6, impl-details grade C+; lifecycle F1–F4) | Both read-only lanes returned HOLD on 2026-11-04. Technical: B1 jest bars unrunnable from repo root (jest configs are package-level); B2 AC8 runs a create-path test for a read-back claim, contradicting Scope 5; B3 wire/surface contradiction (Workflow says gateway converts to camelCase, AC5 requires the snake key); B4 AC2 `go build` bar is vacuous-green; B5 AC4 expected text false about `BookingEnvelopeFields`; B6 Scope "two new proto fields" false. Lifecycle: F1 AC4 compound; F2 AC5 AND-joined bar; F3 AC7 four surfaces under one bar; F4 AC2 compound and vacuous. `Status` stays `draft`; promotion only after a re-review ACCEPT. | Promote now (rejected: the bars still cannot be executed mechanically as written); silently rewrite the pass-1 Audit claim (rejected: history is corrected by addition — the pass-2 HOLD is a new Audit row). |
| 2026-11-04 | **Pass-2 fix set applied (docs-only, single lane): B1–B6 + F1–F4 remediated** | B1: every jest bar is now `cd apps/gateway && …` or `cd apps/web && …` with package-relative patterns (AC3, AC4b, AC6, AC8, Implementation details bars 1 and 3, Verification) — jest configs live at `apps/gateway/jest.config.ts` and `apps/web/jest.config.cts`. B2: AC8 is re-scoped to a real read-back bar (gateway read suites asserting the exact flat body); Scope 4 now states `create-booking.spec.ts:416` is create-side only (input, not the read bar), removing the self-contradiction with Scope 5. B3: the mapping rule is DECIDED as snake_case verbatim on the read path — gateway REST emits `booking_envelope` as today (verified: gateway read suites and controller emit `booking_id` / `created_at`) and web `BookingView` is snake_case as today (verified: `provider_id`, `slot_start`, …; `bookingRequest()` performs no case conversion), so the camelCase pin stays only on the web→gateway create request where it exists (`api.ts:90-102`, controller `:201`, already landed by TKT-051m). Scope, Workflow, Bar 2, AC4a/AC4b/AC5b state the rule consistently, and AC4b pins an executable round-trip bar (new web `get-booking.spec.ts`: gateway body → `BookingView` carries `booking_envelope`). B4/F4: AC2 split into AC2a (grep on generated `booking.pb.go` for the `bytes,12,opt,name=booking_envelope` tag) + AC2b (core read test `TestGet_OwnBooking` in `read_test.go` asserting envelope non-nil — both `read_test.go` and `read_views_test.go` exist, verified). B5: AC4a expected text fixed — one hit in `BookingView`, not `BookingEnvelopeFields` (case-sensitive grep cannot hit either of those spellings). F1: AC4 split into AC4a (interface field grep) + AC4b (`getBooking` round-trip jest). F2: AC5 split into AC5a (gateway exact-key grep) + AC5b (web key grep, targeting the decided snake surface per B3). F3: AC7 narrowed to the proto surface (bar = exactly two proto hits). B6: "two new proto fields" corrected to exactly one (`booking_envelope = 12` on `BookingView`); `BookingEnvelopeFields` and `BOOKING_ENVELOPE_FIELD_NAMES` need no edit. Renumbered AC1–AC10 (AC2a/AC2b, AC4a/AC4b, AC5a/AC5b); every AC keeps its own inline pass bar. Byte-claims verified by read/grep this session (proto `BookingView` `:136-158` fields `1`–`11`, api.ts `BookingView` `:149-164`, create-booking.spec.ts `:416`, read-test files, gateway read-spec `it` titles). `Status` unchanged, no AC ticked. | Keep the camelCase surface pin (rejected: it contradicts the gateway's snake emit style and would require inventing a web-side rename that exists nowhere today); pin a create-only test as the read bar (rejected: self-contradiction with Scope 5); leave one bar covering four surfaces (rejected: F3 — each surface now has its own bar). |

## Acceptance criteria

- [ ] **AC1 — Proto:** `BookingView` carries `booking_envelope`. Pass bar: `grep -n "booking_envelope = 12" proto/csprng/booking/v1/booking.proto` → exit 0, prints `optional BookingEnvelope booking_envelope = 12;` inside `message BookingView` (`:136-158`; `12` = next free field number, `1`–`11` in use).
- [ ] **AC2a — Go generated field:** the generated `booking.pb.go` exposes the new field on `BookingView`. Pass bar: `grep -n "bytes,12,opt,name=booking_envelope" apps/core/internal/grpc/pb/csprng/booking/v1/booking.pb.go` → exit 0, exactly one hit, inside `type BookingView struct` (protobuf tag `bytes,12,opt,name=booking_envelope,json=bookingEnvelope,proto3,oneof`).
- [ ] **AC2b — Go handler sets it:** core `GetBooking` populates the view envelope (real core read test, not a build-only bar). Pass bar: `cd apps/core && go test ./internal/booking/ -run 'TestGet_OwnBooking' -v` → exit 0, `PASS`; the extended `TestGet_OwnBooking` in `apps/core/internal/booking/read_test.go` asserts `GetBookingEnvelope()` is non-nil on the returned view.
- [ ] **AC3 — Gateway:** `GET /api/v1/bookings/:id` returns a `booking_envelope` key in the body. Pass bar: `cd apps/gateway && npx jest --testPathPatterns="src/booking/booking.read.http.spec.ts" --testNamePattern="returns the projected booking body"` → exit 0, `1 passed`; the asserted body includes the `booking_envelope` key.
- [ ] **AC4a — Web interface field:** `BookingView` (`api.ts:149`) exposes `booking_envelope`. Pass bar: `grep -n "booking_envelope" apps/web/src/lib/booking/api.ts` → exit 0, exactly one hit — the `BookingView.booking_envelope` field line (`api.ts:149-164`); it does not hit `BookingEnvelopeFields` (`:90-102`) or `BOOKING_ENVELOPE_FIELD_NAMES` (`:105`), whose spellings differ in case.
- [ ] **AC4b — Web getBooking returns it:** `getBooking()` (`api.ts:300-307`) returns the envelope read verbatim from the gateway REST response (round-trip: gateway body shape → `BookingView` carries `booking_envelope`; this is the executable form of the Scope 4 identity mapping rule, since `bookingRequest()` performs no case conversion). Pass bar: `cd apps/web && npx jest --testPathPatterns="src/lib/booking/get-booking.spec.ts" --testNamePattern="returns the booking with its envelope"` → exit 0, `1 passed`; the mocked gateway body carries `booking_envelope` and the `getBooking()` result carries it typed as `BookingEnvelopeFields`. (New spec, created by this ticket's implementation — no web `getBooking` spec exists today.)
- [ ] **AC5a — Normalization, gateway side:** the gateway emits the exact key `"booking_envelope"` (snake_case, verbatim with the proto field name). Pass bar: `grep -rn '"booking_envelope"' apps/gateway/src/booking/booking.controller.ts` → exit 0.
- [ ] **AC5b — Normalization, web side:** the web surface key is the same snake_case `booking_envelope` (decided mapping rule: no case conversion on read; the camelCase `bookingEnvelope` pin stays only where the mapping actually exists — the web→gateway create request, already landed). Pass bar: `grep -n "booking_envelope" apps/web/src/lib/booking/api.ts` → exit 0, the `BookingView` field hit (see AC4a).
- [ ] **AC6 — Read suite:** the gateway read-projection suite is green. Pass bar: `cd apps/gateway && npx jest --testPathPatterns="src/booking/booking.read.http.spec.ts"` → exit 0, all tests passed, `0 failed`.
- [ ] **AC7 — Proto surface (narrowed, pass-2 F3):** exactly one new proto field — `booking_envelope = 12` on `BookingView`; no field on `GetBookingResponse` itself. Pass bar: `grep -n "booking_envelope" proto/csprng/booking/v1/booking.proto` → exit 0, exactly two hits — field `5` on `CreateBookingRequest` and field `12` on `BookingView`. (Gateway, web, and core surfaces are covered by AC3, AC4a, and AC2a respectively, each with its own bar — this AC claims the proto surface only.)
- [ ] **AC8 — Flat read-back (re-scoped, pass-2 B2):** the envelope is read back exactly as written by TKT-051m (flat JSON keys, unchanged, no type escapes, no nesting). Pass bar: `cd apps/gateway && npx jest --testPathPatterns="src/booking/booking.controller.read.spec.ts"` → exit 0, `1 passed`, with `toEqual` asserting the exact flat body including `booking_envelope` (the read http suite's exact-body assertion covers the same flatness over real HTTP). The `create-booking.spec.ts:416` exact-key assertion is create-side only and is **not** this AC's bar (Scope 4).
- [ ] **AC9 — `go vet`:** run from `apps/core`. Pass bar: `cd apps/core && go vet ./...` → exit 0, no findings.
- [ ] **AC10 — `tsc`:** the web typecheck passes. Pass bar: `npx tsc --noEmit -p apps/web/tsconfig.json` → exit 0, no errors.

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

No waivers: every box above is unticked on a `draft` ticket and will be ticked only against pasted gate evidence.

## Verification

Commands are pasted here at implementation; this section records no results while the ticket is `draft`:

```
cd apps/gateway && npx jest --testPathPatterns="src/booking/booking.read.http.spec.ts"  → exit 0 + summary (at close)
cd apps/web && npx jest --testPathPatterns="src/lib/booking/get-booking.spec.ts"         → exit 0 + summary (at close)
cd apps/core && go test ./internal/booking/ -run 'TestGet_OwnBooking' -v                  → PASS (at close)
cd apps/core && go vet ./...                                                     → exit 0 (at close)
npx tsc --noEmit -p apps/web/tsconfig.json                                       → exit 0 (at close)
node scripts/gate-doc-integrity.mjs                                             → REGRESSION 0 (at close)
```

## Audit

| Phase | Owner | Gate | Result | Evidence |
| --- | --- | --- | --- | --- |
| Draft | backend-lead | promotion pre-flight pass 1 (2026-11-04) | HOLD | Both read-only lanes HOLD: technical B1–B7 (impl-details grade D) and lifecycle L1–L6 (template compliance). This record supersedes the earlier premature "Promotion review pass 1 ACCEPT" claim. `Status` stays `draft`; promotion only after a re-review ACCEPT. |
| Draft | backend-lead | promotion pre-flight pass 2 (2026-11-04) | HOLD | Both lanes HOLD again: technical B1–B6 (impl-details grade C+) and lifecycle F1–F4 (compound ACs). The pass-2 fix set (docs-only, single lane) is recorded in the Decision log below. `Status` stays `draft`; promotion only after a re-review ACCEPT. |
| Implementation | (pending) | QA gate (testing + static) | (pending) | To be filled when implementation lands. |

## Files touched (TKT-051q)

- `docs/tickets/TKT-051q-booking-envelope-read-projection.md` (this ticket; created + pass-1 fix set + pass-2 fix set).
- `docs/tickets/README.md` (index row: tags `backend, frontend, api` → `backend, frontend, booking`).
- `docs/sessions/2026-11-04.md` (pass-1 verdict section — not this lane's edit).
- Git census 2026-11-04: two pre-existing commits mentioning TKT-051q — `c909848c28b1cb262e0e324be751cb1ec4299cba` (session append, no code paths) and `afc41db025a4338ae247e4bebabbbd4e9dd4cbc8` (ticket cut: this file + README row). No implementation commits landed. Expected implementation paths (not yet landed; listed honestly as pending): `proto/csprng/booking/v1/booking.proto` (`BookingView` field `12`), `apps/core/internal/server/booking_grpc.go` (core projection), `apps/gateway/src/booking/booking.controller.ts` (gateway key), `apps/web/src/lib/booking/api.ts` (`BookingView.booking_envelope`), `apps/web/src/lib/booking/get-booking.spec.ts` (new web read spec, created by the implementation), `apps/gateway/src/booking/booking.read.http.spec.ts` + `booking.controller.read.spec.ts` (read projection tests), `apps/core/internal/booking/read_test.go` / `read_views_test.go`.

## Risks / open questions

- **Workflow complexity:** this ticket adds the read-projection side of an envelope that TKT-051m writes, TKT-051n/051o seal, and TKT-125 (`in-progress`) defines the key hierarchy for. If the envelope changes on the write side, the read side must be updated (shared-version discipline).
- **Snake/camel mismatch:** the decided mapping rule (Scope 4) is snake_case verbatim on the read path (`booking_envelope` at every hop) — ensure that rule stays consistent across create (TKT-051m, camelCase request side, already landed) and read (TKT-051q) paths.
- **Live-page wiring:** the web target is `BookingView` (`api.ts:149`) + `getBooking()` (`api.ts:300-307`); there is no React component yet — if the envelope structure changes, the page that consumes `booking_envelope` must be updated in the same commit.
