<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051m — Booking crypto envelope persistence (transport + storage)

- **Type:** feature
- **Priority:** P3
- **Tags:** crypto, backend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-051a](TKT-051a-backend-apis.md) (proto + handler owner), [TKT-051g](TKT-051g-core-booking-read-transport.md) (production create/read path), [TKT-051i](TKT-051i-gateway-booking-read-leg.md) (gateway read projection), [TKT-051n](TKT-051n-ephemeral-consumer-wrapped-privkey.md) (wrapped-privkey producer), [TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md) (provider LT keys), [TKT-051p](TKT-051p-ciphertext-lt-producer.md) (own-data producer), [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) (key hierarchy parent), [TKT-125m](TKT-125m-booking-ephemeral-dhke-wiring.md) (client call-site), [TKT-125u](TKT-125u-own-data-leg-ceremony.md) (own-data leg), [TKT-183](TKT-183-crk-rotation-ceremony.md) (rotation), [ADR-026](../adr/ADR-026-recording-key-hierarchy.md), [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md)

## Goal

Make the `BookingEnvelope` a persisted, retrievable part of a booking instead of a field core silently drops. After this ticket: a supported envelope sent on `CreateBooking` is written to the eight crypto columns on the `bookings` row and read back through the store; the gateway stops hardcoding `bookingEnvelope: undefined` and forwards the client's envelope; the proto carries the two fields the wire is missing; the snake_case/camelCase mismatch that makes the live page's surface fields arrive as empty strings is fixed at the gateway boundary. An envelope core cannot support is refused fail-closed with `BOOKING_ENVELOPE_UNSUPPORTED` (422), never dropped and never persisted half-way. Key generation, wrap formats, provider LT keys, and rotation stay out of this slice.

## Background / context

- **The columns exist and are unused.** `models.Booking` carries all eight nullable `bytea` fields (`apps/core/internal/models/tenant.go:159-166`), created by `apps/core/migrations/000031_l1_ciphertext_columns.up.sql:140-147`. No production Go reader or writer touches any of them.
- **The insert writes eleven non-crypto columns only.** `insertBookingQuery` lists `id, org_id, provider_id, consumer_id, session_id, status, idempotency_key, slot_start, slot_end, created_by, created_at` (`apps/core/internal/booking/bun_store.go:208-215`); `booking.Record` has no crypto fields at all (`apps/core/internal/booking/store.go:54-81`).
- **The gateway throws the envelope away.** `booking.controller.ts:166` builds `CreateBookingRequest` with `bookingEnvelope: undefined` and a comment saying the envelope is unsupported (D17).
- **Core never reads the request envelope.** `CreateBooking` maps the surface fields and calls the service (`apps/core/internal/server/booking_grpc.go:43-70`); `req.BookingEnvelope` is not referenced.
- **The proto documents a refusal that does not exist.** `booking.proto:20-27` says a non-empty envelope is refused with `BOOKING_ENVELOPE_UNSUPPORTED` (422) and `:29-33` repeats it on the message. No core code produces that code.
- **The wire is two fields short.** `BookingEnvelope` has nine fields (`booking.proto:34-53`): alg, version, booking_id, ciphertext_ephemeral_b64, ciphertext_ephemeral_nonce_b64, ciphertext_lt_b64, ciphertext_lt_nonce_b64, dh_salt_b64, ephemeral_consumer_pubkey_b64. It has **no field** for `ephemeral_consumer_wrapped_privkey` or its nonce, although both columns exist (`tenant.go:163-164`) and ADR-026 §6 puts the wrap under the own-data key (`ADR-026:276-277,295`).
- **The live page's body never reaches the gateway fields.** The page posts `provider_id`, `slot_start`, `slot_end` (`apps/web/src/app/booking/page.tsx:361-367`; type at `apps/web/src/lib/booking/api.ts:59-72`), while the gateway reads `body.providerId`, `body.slotStartUtc`, `body.slotEndUtc` (`booking.controller.ts:118-119`). There is no interceptor normalising the names, so every live create currently sends empty provider and window values to availability.
- **Key mapping is already pinned elsewhere.** `ciphertext_lt`/nonce belong to the own-data key (TKT-125u, `done`; ADR-026 §6); `dh_salt` is a non-secret 32 B HKDF salt; `ephemeral_consumer_pubkey` is a non-secret 32 B X25519 public key; `ciphertext_ephemeral`/nonce are sealed under `booking_key = HKDF-SHA256(raw X25519 DH, salt = dh_salt)` (`apps/web/src/lib/crk/booking-leg.ts:208-212,322-345`; ADR-026:217). `ephemeral_consumer_wrapped_privkey`/nonce are the **orphan** pair: no producer, no proto field, no writer, no format/AAD pin, no ticket until this cut ([TKT-051n](TKT-051n-ephemeral-consumer-wrapped-privkey.md)).
- **The live page does not use the ceremony module.** It imports `@/lib/booking/api` directly, not `create-booking.ts`; `create-booking.ts` is imported only by its own spec (`apps/web/src/lib/booking/create-booking.spec.ts:38`). This ticket makes the transport honest and testable; it does not claim the live page sends an envelope until [TKT-051p](TKT-051p-ciphertext-lt-producer.md)/[TKT-051n](TKT-051n-ephemeral-consumer-wrapped-privkey.md) and the TKT-125m call-site wiring land.
- **ADR-039 owns the transport contract.** D17 is the envelope-refusal decision; this ticket narrows it (see Decision log) because a refusal-only contract cannot persist anything.

## Scope

- In scope:
  - **Store fields.** Add the eight crypto fields to `booking.Record` and the insert/select paths in `bun_store.go`. Insert writes all eight; read scans them; a NULL column reads as nil.
  - **Proto.** Add `ephemeral_consumer_wrapped_privkey_b64 = 10` and `ephemeral_consumer_wrapped_privkey_nonce_b64 = 11` to `BookingEnvelope`; update the message and request comments from "refused, never persisted" to the narrowed contract (supported envelope persisted, unsupported refused).
  - **Create transport.** Gateway forwards the client envelope instead of `undefined`; core validates it and persists it in the same insert as the row.
  - **D17 refusal.** A non-empty envelope that is not supported is refused with `BOOKING_ENVELOPE_UNSUPPORTED` (422) before any row is written. Supported means: `alg` absent or `"AES-256-GCM"`, `version` absent or `1`, every present base64 field decodes, `ciphertext_ephemeral_nonce`/`ciphertext_lt_nonce` are 12 B when present, `dh_salt`/`ephemeral_consumer_pubkey` are 32 B when present, and `booking_id` is either empty or equals the request's booking id. The own-data and wrapped-privkey fields are optional until 051n/051p land; their absence is a partial envelope, not an error.
  - **Read transport.** `booking.View` gains an optional `Envelope`, populated **only** when the caller is the booking's owning consumer; the gRPC `GetBookingResponse` carries it in a new `optional BookingEnvelope booking_envelope = 2`. Providers, org admins, and platform admins get no envelope from this field (the provider's decrypt path reads `ciphertext_ephemeral` through its own projection, not this one).
  - **Surface-field fix.** The gateway normalises `provider_id`/`slot_start`/`slot_end` and their camelCase aliases in one place, so the live page's body yields the right provider and window. The wire spelling stays snake_case (the API layer owns it); the gateway accepts both.
- Out of scope:
  - Generating any key, salt, nonce, or ciphertext. `ciphertext_lt` production is [TKT-051p](TKT-051p-ciphertext-lt-producer.md); the wrapped ephemeral private key is [TKT-051n](TKT-051n-ephemeral-consumer-wrapped-privkey.md); provider LT keypairs are [TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md).
  - Rotation, re-wrap, or CRK changes ([TKT-183](TKT-183-crk-rotation-ceremony.md)).
  - The gateway read projection to HTTP and the web `BookingView` type; [TKT-051i](TKT-051i-gateway-booking-read-leg.md) owns the read leg. This ticket returns the envelope from core and pins the consumer-only rule.
  - The TKT-125m call-site wiring (page → `create-booking.ts`). The gateway forwarding is proven by a controller test, not by claiming the live page already sends an envelope.

## Implementation details

- **`booking.Record`** (`apps/core/internal/booking/store.go`): add `CiphertextLT`, `CiphertextLTNonce`, `DHSalt`, `EphemeralConsumerPubkey`, `EphemeralConsumerWrappedPrivkey`, `EphemeralConsumerWrappedPrivkeyNonce`, `CiphertextEphemeral`, `CiphertextEphemeralNonce` as `[]byte`. Keep them out of every error string and log line.
- **`bun_store.go`**: add the eight columns to `insertBookingQuery` after `created_at` (or in column order that matches the arg list — the arg order is the contract); add them to the `bunBookingRow` struct and to the read `SELECT`/scan. The insert must stay one statement: a row with an unsupported envelope never reaches it because validation runs first.
- **Proto** (`proto/csprng/booking/v1/booking.proto`): fields 10/11 as above. Keep every field `optional`; do not add a required field. Regenerate with the repo's proto target, not by hand.
- **Core validation** (`apps/core/internal/server/booking_grpc.go` or a small `booking/envelope.go`): one pure function `validateEnvelope(req *bookingv1.BookingEnvelope, bookingID string) (*booking.Envelope, *APIError)` returning the decoded bytes or a 422. Decode base64url (accept padded and unpadded, reject other alphabets); length-check nonces (12 B) and salts/public keys (32 B); `alg`/`version` are checked only when present. The function is table-tested with every refusal shape and every accepted partial shape.
- **Persistence path**: `CreateBooking` passes the validated envelope into the service/store; the insert writes the bytes. `Service.Get` populates `View.Envelope` from the record and `viewOf` applies the consumer-only rule: `c.Role == RoleConsumer && c.ConsumerID == r.ConsumerID` (the same predicate `AuthorizeRead` uses at `authz.go:304-309`). No envelope for any other role, including platform admin.
- **gRPC read mapping**: encode bytes to base64url in `GetBooking` only when `View.Envelope != nil`; leave the field unset otherwise. `BookingView` itself is unchanged.
- **Gateway create** (`apps/gateway/src/booking/booking.controller.ts`): `bookingEnvelope: body.bookingEnvelope` (the proto type already uses camelCase; the web `BookingEnvelopeFields` uses the same names, so no envelope renaming is needed). Surface fields: `const providerId = body.provider_id ?? body.providerId ?? ''`, and the same for the two slot fields; keep the existing availability query and saga flow unchanged.
- **Tests**:
  - `apps/core/internal/booking/bun_store_test.go` (or the existing store test file): round-trip all eight fields through insert + get, and a nil-envelope row.
  - `apps/core/internal/server/booking_grpc_test.go`: supported envelope persists; unsupported envelope returns 422 and writes no row; partial envelope (ephemeral fields only) is accepted.
  - `apps/core/internal/booking/service_test.go`: `View.Envelope` present for the owning consumer, absent for provider/org-admin/platform-admin.
  - `apps/gateway/src/booking/booking.controller.spec.ts`: forwards `bookingEnvelope`; accepts the page's snake_case body and produces the right `providerId`/`slotStartUtc`/`slotEndUtc`.
  - Proto field presence is a grep, not a test.

## Plan

1. Add the eight fields to `Record` and the store insert/read; write the store round-trip test. No transport change yet.
2. Add the two proto fields and regenerate; update the D17 comments.
3. Add `validateEnvelope` + the create-path persistence; table-test every refusal and the partial-envelope acceptance.
4. Add `View.Envelope` + the consumer-only `viewOf` rule + `GetBookingResponse.booking_envelope`; test the role matrix.
5. Gateway: forward the envelope and normalise the surface fields; test both.
6. Run the scoped Go and gateway suites, `go vet ./...`, and the doc-integrity gate; hand to backend-lead for the QA-stage review (A floor). Close with commit SHAs.

## Decision log (reasoning required)

| Date       | Decision                                                                                              | Reasoning                                                                                                                                                                                                 | Alternatives rejected (and why)                                                                                                                       |
| ---------- | ----------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-10-27 | Cut as the transport + storage slice, not as a key-production slice                                   | The columns and the wire exist; the missing link is that no code carries bytes across the boundary. Splitting production into 051n/051o/051p keeps each ticket's acceptance bar mechanically testable. | One large "booking crypto" ticket (rejected: mixes client ceremony, provider keys, and storage; no single owner can gate it)                          |
| 2026-10-27 | Narrow D17 from "any non-empty envelope is refused" to "an unsupported envelope is refused"            | A refusal-only contract makes persistence impossible by definition. The narrowed rule keeps the fail-closed property for anything core cannot store, while allowing the supported shape to land.          | Keep refusal-only (rejected: the ticket's goal would be unimplementable); accept anything (rejected: silent persistence of unvalidated bytes)          |
| 2026-10-27 | Envelope is returned only to the owning consumer                                                      | The wrapped ephemeral private key and the own-data ciphertext are recovery material for the consumer; the provider's decrypt path uses `ciphertext_ephemeral` and its own LT key, not this blob.            | Return to every reader (rejected: leaks the wrapped private key to the counterparty and admins); return to consumer + platform admin (rejected: no need) |
| 2026-10-27 | Accept a partial envelope (ephemeral fields only)                                                     | 051n and 051p have not landed; requiring the own-data and wrapped-privkey fields would make every create fail until both land. Absence is truthful, not a malformed request.                              | Require all eight fields (rejected: blocks the live create path on two unlanded tickets)                                                               |
| 2026-10-27 | Normalise the surface-field mismatch at the gateway, not in the web page                              | The gateway is the boundary that reads the body; accepting both spellings fixes the live page without a coordinated web release. The API layer's snake_case contract stays intact.                          | Change the page to camelCase (rejected: a second wire vocabulary for one endpoint); add an interceptor (rejected: more surface than the bug needs)     |

## Acceptance criteria

- [ ] **AC1 — Record carries all eight fields.** `grep -cE 'CiphertextLT|DHSalt|EphemeralConsumerPubkey|EphemeralConsumerWrappedPrivkey|CiphertextEphemeral' apps/core/internal/booking/store.go` returns at least 8 (each field declared once). Evidence: command output.
- [ ] **AC2 — The insert names all eight columns.** `grep -nE 'ciphertext_lt|ciphertext_lt_nonce|dh_salt|ephemeral_consumer_pubkey|ephemeral_consumer_wrapped_privkey|ephemeral_consumer_wrapped_privkey_nonce|ciphertext_ephemeral|ciphertext_ephemeral_nonce' apps/core/internal/booking/bun_store.go` exits 0 and each of the eight appears in the `insertBookingQuery` block. Evidence: the grep plus the block.
- [ ] **AC3 — Store round-trip.** `cd apps/core && go test ./internal/booking/ -run 'TestBookingCryptoEnvelopeRoundTrip' -count=1` passes; the test writes all eight non-nil values, reads them back byte-equal, and reads a nil-envelope row as nil. Evidence: test output.
- [ ] **AC4 — Supported envelope persists.** `cd apps/core && go test ./internal/server/ -run 'TestCreateBookingPersistsEnvelope' -count=1` passes; the test asserts the stored row carries the decoded bytes.
- [ ] **AC5 — Unsupported envelope is refused 422, no row.** `cd apps/core && go test ./internal/server/ -run 'TestCreateBookingRefusesUnsupportedEnvelope' -count=1` passes; the table covers unknown `alg`, unknown `version`, bad base64, wrong nonce length, wrong salt/public-key length, and a `booking_id` mismatch, each asserting `BOOKING_ENVELOPE_UNSUPPORTED` (422) and zero inserts.
- [ ] **AC6 — Envelope is consumer-only.** `cd apps/core && go test ./internal/booking/ -run 'TestViewEnvelopeVisibility' -count=1` passes; the matrix asserts present for the owning consumer, absent for the provider, org admin, and platform admin.
- [ ] **AC7 — Proto has the two missing fields.** `grep -nE 'ephemeral_consumer_wrapped_privkey(_nonce)?_b64' proto/csprng/booking/v1/booking.proto` returns exactly two lines, numbered 10 and 11. Evidence: output.
- [ ] **AC8 — Gateway forwards the envelope.** `npx nx test gateway --testPathPattern=booking.controller.spec --testNamePattern='forwards the booking envelope'` passes; the test sends a body with `bookingEnvelope` and asserts the `createBooking` call carries the same object.
- [ ] **AC9 — Live page's surface fields reach the gateway.** `npx nx test gateway --testPathPattern=booking.controller.spec --testNamePattern='accepts the page snake_case body'` passes; the test sends `{provider_id, slot_start, slot_end}` and asserts the availability query and `createBooking` call carry those values.
- [ ] **AC10 — Static and scoped gates.** `cd apps/core && go vet ./...` exits 0; the scoped suites in AC3-AC6 plus the gateway suite in AC8-AC9 pass. Evidence: command output.
- [ ] **AC11 — No key production in this slice.** `git log --format= --name-only --grep='Refs: TKT-051m' | grep -qE '^apps/web/src/lib/crk/(ceremony|booking-leg)\.ts$'` exits 1 (no such path in the ticket's commits). Evidence: command output.

## AC waivers

None.

## Verification

Not yet run (draft; no edits).

## Audit

| Date       | Agent         | Grade | Verdict | Notes |
| ---------- | ------------- | ----- | ------- | ----- |
| (pending)  | backend-lead  |       |         |       |

## Files touched

- `docs/tickets/TKT-051m-booking-crypto-envelope-persistence.md` (this cut only).
- Implementation paths named in Scope; no file is changed by the cut.

## Risks / open questions

- **The live page still sends no envelope.** Until TKT-125m's call-site wiring plus 051p/051n land, the gateway forwarding path is exercised only by the controller test. This ticket does not claim an end-to-end encrypted create.
- **Provider read projection.** The provider needs `ciphertext_ephemeral` to decrypt; this ticket deliberately does not expose the consumer envelope to the provider. Whether the provider read returns the ephemeral blob from `BookingView` or a separate field is 051i's decision; do not widen `View.Envelope` to solve it.
- **Column order is the insert's arg order.** Adding columns without updating the arg list is the classic silent-corruption bug; the round-trip test (AC3) is the guard, and the implementer must not rely on struct order.
- **D17 comment drift.** If the proto comments are not updated with the fields, the next reader will implement the old refusal and undo this ticket. AC7 checks the fields; the comments are a review item.
- **Priority tension.** The family is P3, but this ticket unblocks live-path correctness for the encrypted create. If 051g/051i land first and the page starts sending an envelope, re-grade to P1 on the evidence of a live broken create.
