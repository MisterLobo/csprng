<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051n — Ephemeral consumer wrapped private key (orphan pair)

- **Type:** feature
- **Priority:** P3
- **Tags:** crypto, frontend
- **Status:** draft
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** supervisor (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); security (crypto vector acceptor, pending); devops-qa (doc-integrity, pending); frontend-lead (closer, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md) (storage + proto fields), [TKT-051p](TKT-051p-ciphertext-lt-producer.md) (own-data key consumer), [TKT-125u](TKT-125u-own-data-leg-ceremony.md) (own-data key), [TKT-125b](TKT-125b-l1-booking-dhke-crypto.md) (booking-leg crypto), [TKT-125d](TKT-125d-l1-provider-privkey-wrap.md) (wrap construction precedent), [TKT-183](TKT-183-crk-rotation-ceremony.md) (rotation), [ADR-001](../adr/ADR-001-e2ee-key-hierarchy.md), [ADR-026](../adr/ADR-026-recording-key-hierarchy.md)

## Goal

Close the orphan pair. `bookings.ephemeral_consumer_wrapped_privkey` and its nonce exist as columns (`apps/core/internal/models/tenant.go:163-164`), the ADR puts them under the own-data key (`ADR-026:295`), and nothing produces them: no producer, no proto field until [TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md), no format pin, no AAD, no test vector, no ticket. This ticket pins the construction and produces the pair in the client ceremony, so a consumer can recover a booking's ephemeral private key from their own wrapped own-data key on a later device, without the provider or the server ever holding it. Persistence rides 051m's columns; the own-data key is consumed as an input, not re-derived here.

## Background / context

- **The columns and the ADR already agree.** `EphemeralConsumerWrappedPrivkey` / `EphemeralConsumerWrappedPrivkeyNonce` are nullable `bytea` on `bookings` (`tenant.go:163-164`; migration `000031_l1_ciphertext_columns.up.sql:140-147`). ADR-026 S3 draws the wrap as `own-data key └──AES-256-GCM──> bookings.ephemeral_consumer_wrapped_privkey` (`ADR-026:295`), and ADR-001 exception (b) is the recovery purpose: "wrapped with the consumer long-term key, solely for consumer recovery" (`ADR-001:127-128`).
- **The keypair and the wrap precedent exist.** `generateEphemeralConsumerKeypair` mints the per-booking X25519 keypair (`apps/web/src/lib/crk/booking-leg.ts:201-205`); `wrapProviderLongTermPrivkey` is the already-landed wrap shape for registry row 7 (HKDF-SHA256 provider KEK, AES-256-GCM, fresh 96-bit nonce, `LP(wrap_kid) || LP(purpose) || LP("v1") || LP(tenant) || LP(sub)` AAD; `booking-leg.ts:237-250`; TKT-125d `done`). This ticket reuses the construction, not the key: the wrapping key is the own-data key, used directly per TKT-125u's S5.4 ruling.
- **The private half is reachable.** `BookingEphemeralKey.privateHalfForDerivation()` is the one accessor and it refuses after destruction (`booking-leg.ts:359-363`; the lifecycle comment at `:731-760`). The wrap must run while the handle is active, before any cancel marking.
- **The wire has no fields for the pair today.** `BookingEnvelope` ends at field 9 (`booking.proto:34-53`); 051m adds fields 10/11. Until that lands, this ticket's producer output has nowhere to go on the wire; the unit tests can still pin the bytes.
- **The own-data key is not this ticket's to produce.** `deriveOwnDataKek` / `wrapOwnDataKey` / `unwrapOwnDataKey` are landed (`apps/web/src/lib/crk/ceremony.ts:960,1005,1035`); the fetch triplet is served (`auth.proto:266-268`). Opening it is [TKT-051p](TKT-051p-ciphertext-lt-producer.md)'s read-path work; this ticket takes the 32 B key as an input.
- **Rotation interaction.** The wrapped ephemeral key is under the own-data key, so a CRK rotation that re-wraps the own-data key leaves it readable; a rotation that re-mints the own-data key strands it. That consequence is recorded in [TKT-183](TKT-183-crk-rotation-ceremony.md); this ticket does not decide rotation.

## Scope

- In scope:
  - **Construction pin.** `wrapEphemeralConsumerPrivkey(backend, { ownDataKey, ephemeralPrivkey, tenantId, sub, bookingId })`: AES-256-GCM, 32 B own-data key, 32 B X25519 private key, fresh 96-bit CSPRNG nonce per wrap, AAD `LP("ephemeral-consumer-privkey-wrap") || LP("v1") || LP(tenant) || LP(sub) || LP(booking_id)`, output `{ ct, nonce }` with `ct` = 48 B (32 B plaintext + 16 B tag). Failures are generic; a wrong key or AAD is a decrypt error, never a distinguishing oracle.
  - **Client production.** Call it in the booking ceremony while the ephemeral handle is active; carry the result on `BookingHandoff` as optional `ephemeralConsumerWrappedPrivkeyB64` / `...NonceB64`; `create-booking.ts` passes it into the request body. Persistence is 051m's fields.
  - **Test vectors.** A known-answer vector (below) byte-equal through the real WASM backend, a round-trip unwrap, a wrong-AAD case, a wrong-booking-id case, and a cross-tenant case. The vector is the acceptance anchor; the test must not derive it from the implementation under test.
- Out of scope:
  - The two proto fields and the server writer ([TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md)).
  - Opening the own-data key / fetching the triplet ([TKT-051p](TKT-051p-ciphertext-lt-producer.md)).
  - `ciphertext_lt` production ([TKT-051p](TKT-051p-ciphertext-lt-producer.md)).
  - Provider LT keypairs ([TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md)).
  - Rotation / re-wrap ([TKT-183](TKT-183-crk-rotation-ceremony.md)).
  - Any server-side unwrap. The server stores opaque bytes and never holds the own-data key (ADR-001 non-unwrap rule).

## Implementation details

- **AAD encoding.** `LP(x) = u32be(len(x)) || x` (ADR-026 §6). The field order is purpose, version, tenant, sub, booking_id — the four ADR-026:336 bindings plus `sub`. `sub` is included because the own-data key is per-(person,tenant); binding it prevents a wrap transplanted between two people in the same tenant. No `wrap_kid`: the wrapping key is the own-data key, identified by the consumer's `wrapped_own_data_key` row, not a KEK id.
- **Why the own-data key, not the booking key.** The booking key is derived from the ephemeral private key and is destroyed with the booking; it cannot recover the private key later. The own-data key survives the booking and is the ADR's named recovery key (`ADR-026:295`). The wrap is the recovery copy, not a second encryption of the PII.
- **Function shape.** Put it in `apps/web/src/lib/crk/booking-leg.ts` beside `wrapProviderLongTermPrivkey`. It takes bytes, not the handle, so the caller decides the lifecycle point; `create-booking.ts` calls `privateHalfForDerivation()` inside the seal path and passes the bytes. Assert 32 B inputs and a 12 B nonce; throw the module's generic `booking: ...` errors.
- **Handoff.** `BookingHandoff` gains two optional base64url fields; `toBookingHandoff(record, wrapped?)` includes them only when present. `create-booking.ts`'s request body maps them field by field (no spread), so a Phase-0 create still omits them.
- **Vector (known answer).** own-data key `seq(0x01, 32)`; ephemeral privkey `seq(0x21, 32)`; nonce `seq(0xa0, 12)`; tenant `t_9f3k`; sub `sub-test-01`; booking `book-01`; AAD hex `0000001f657068656d6572616c2d636f6e73756d65722d707269766b65792d7772617000000002763100000006745f3966336b0000000b7375622d746573742d303100000007626f6f6b2d3031` (77 B); CT+tag hex `98f31e42d8937d2c56248947dcab0fb466e5832d6d5e57bc1e61eec16f70e775e64dc901c46263d33705674b298800c7` (48 B). Cross-checked against Python `cryptography` AESGCM; the implementation test must reproduce it byte-equal.
- **Unwrap test helper.** Use `unwrapEphemeralConsumerPrivkey` (the counterpart, same AAD) in tests; it is test/recovery scaffolding, not a production read path. If a production recovery path is built later, it belongs to the view-decrypt consumer's follow-up, not here.
- **No server unwrap.** Do not add a Go unwrap function, an RPC, or a log line carrying the key. The only Go change in this ticket is none; 051m carries the bytes.

## Plan

1. Add `wrapEphemeralConsumerPrivkey` + `unwrapEphemeralConsumerPrivkey` to `booking-leg.ts`; pin the AAD builder in one function.
2. Add the known-answer vector test (real WASM backend) and the negative cases (wrong AAD, wrong booking id, cross-tenant, wrong key length).
3. Extend `BookingHandoff` + `toBookingHandoff(record, wrapped?)` and the `create-booking.ts` request mapping; test that a Phase-0 create omits both fields and a sealed create includes them byte-equal.
4. Wire the call while the ephemeral handle is active; assert a destroyed handle refuses before any wrap.
5. Run the web suite, the type check, and the doc-integrity gate; hand to security for the vector acceptor and frontend-lead for the QA-stage review (A floor). Close with commit SHAs.

## Decision log (reasoning required)

| Date       | Decision                                                                                          | Reasoning                                                                                                                                                                                                 | Alternatives rejected (and why)                                                                                                                       |
| ---------- | ------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-10-27 | Pin the wrap under the own-data key, not the booking key or the provider KEK                       | ADR-026 S3 draws exactly this edge (`:295`), and the own-data key is the only key that survives the booking, which is what recovery requires. The booking key dies with the ephemeral and cannot recover it. | Booking key (rejected: circular — the booking key is derived from the private key being wrapped); provider KEK (rejected: the provider must not be able to recover the consumer's ephemeral private key)              |
| 2026-10-27 | AAD = purpose, version, tenant, sub, booking_id; no `wrap_kid`                                    | Binds the four ADR-026:336 fields plus the person, so a blob transplanted across bookings, tenants, or people fails closed. The own-data key has no KEK id to name; its identity is the consumer's row.    | AAD with `wrap_kid` (rejected: there is no KEK in this edge; a fabricated kid would be a false identifier); booking_id only (rejected: misses tenant/person binding)                                                   |
| 2026-10-27 | Produce the pair in the ceremony, but keep the proto/storage in 051m                               | The construction is client crypto and the storage is transport; splitting them lets each be tested and gated independently, and 051m can land first without waiting for the ceremony.                     | One ticket (rejected: mixes a client crypto pin with a proto/schema change; two owners, one close bar); server-side production (rejected: the server never holds the private key)                                      |
| 2026-10-27 | Accept the own-data key as an input; do not open it here                                          | 051p owns the fetch/unwrap path; duplicating it here would create two unwrap implementations and two AAD interpretations. The unit test can use a fixed key until 051p lands.                              | Derive the own-data key from the CRK in this ticket (rejected: duplicates 051p; the KEK salt and CRK are 051p's inputs)                                                                                                |
| 2026-10-27 | Pin a known-answer vector computed independently                                                   | A round-trip test alone passes for any self-consistent (even wrong) construction; the vector pins the bytes and catches an AAD/field-order drift that round-trip hides.                                   | Round-trip only (rejected: it cannot distinguish two implementations that agree with themselves but not with the ADR); vector generated by the implementation (rejected: self-fulfilling)                                |
| 2026-10-27 | **Pre-flight pass 1 of max 10: HOLD** (two read-only lanes + Supervisor re-verification). Impl-details graded **C+**, below the B− floor. Fix dispatch is deferred pending the user's go-ahead; `Status` stays `draft`. | Promotion would dispatch a lane whose AC2/AC5 use a removed jest flag, three ACs have no executable command, and the AAD pin conflicts with accepted ADR-001. Every blocker was re-verified by the Supervisor with executed commands (`npx jest --version`, `npx nx show project @csprng/web --json`, `grep`). | Promote anyway (rejected: bars unsound); fix in-lane (rejected: the fix lane owns it and the user has not authorised dispatch); silently drop the `kid` question (rejected: an accepted ADR binds the AAD). |
| 2026-10-27 | **Blockers B1–B8 (each Supervisor-re-verified):** B1 AC2/AC5 use the removed `--testPathPattern` — jest 30.2.0; the flag is `--testPathPatterns`. B2 AC8 names a target that does not exist — `npx nx show project @csprng/web --json` targets = `build, build-deps, dev, lint, serve-static, start, test, watch-deps`; there is no `typecheck`. B3 AC3, AC4 and AC6 have no executable command ("the same suite's …", "the test asserts …"). B4 Risks:104 says to thread `sub` from `BookingKeyContext`, but that context has no `sub` and no `tenantId` — `booking-leg.ts:295-304` = `bookingId, dhSalt, consumerEphemeralPubkey, providerLongtermPubkey` only; widening it is a contract decision the ticket disclaims. B5 the pinned AAD omits `kid`; ADR-001:131-132 (accepted) requires the wrap AAD to bind `kid`/`purpose`/`version`/`booking_id`, while the ticket cites ADR-026:336 (the `ciphertext_lt` direct-use AAD); needs a security/architect ruling or `kid`. B6 `api.ts` is not in Scope and AC5's grep excludes it; AC8's typecheck cannot pass without the `api.ts` edit (the same exact-key assertion as 051m B7). B7 `## Plan` merges QA and close-out. B8 sequencing with 051p is undeclared — both edit `booking-leg.ts`, `create-booking.ts`, `create-booking.spec.ts` and `BookingHandoff`. | Each blocker names the bar or premise it falsifies. The `kid` and `api.ts` classes are the ones that would produce a non-compiling or ADR-inconsistent implementation; the sequencing class would collide with 051p in the shared tree. | Leave any blocker unaddressed (rejected: the pass-1 HOLD stands); widen `BookingKeyContext` without a ruling (rejected: contract change the ticket disclaims); drop `kid` without a security ruling (rejected: accepted ADR-001 binds it). |

## Acceptance criteria

- [ ] **AC1 — Producer exists with the pinned shape.** `rg -n 'function wrapEphemeralConsumerPrivkey' apps/web/src/lib/crk/booking-leg.ts` exits 0; the function asserts 32 B own-data key and private key, draws a 12 B nonce, and uses AES-256-GCM. Evidence: source + the test output.
- [ ] **AC2 — Known-answer vector.** `npx nx test web --testPathPattern=booking-leg.spec --testNamePattern='wrapped ephemeral consumer privkey vector'` passes and asserts the 77 B AAD and 48 B CT+tag from the vector above byte-equal. Evidence: test output.
- [ ] **AC3 — Round-trip.** The same suite's round-trip case unwraps the CT with the own-data key and the same AAD and gets the original 32 B private key; a single-bit-flipped CT fails. Evidence: test output.
- [ ] **AC4 — AAD binds the context.** Cases with a wrong booking id, a wrong tenant, and a wrong sub each fail to unwrap; the test asserts the error is the module's generic failure, not a distinguishable oracle. Evidence: test output.
- [ ] **AC5 — Handoff carries the pair.** `rg -n 'ephemeralConsumerWrappedPrivkeyB64|ephemeralConsumerWrappedPrivkeyNonceB64' apps/web/src/lib/crk/booking-leg.ts apps/web/src/lib/booking/create-booking.ts` exits 0; the call-site test asserts a sealed create's body contains both base64 values and a Phase-0 create's body contains neither key. Evidence: grep + test output.
- [ ] **AC6 — Lifecycle guard.** The test asserts a destroyed ephemeral handle refuses before the wrap is attempted (no bytes produced). Evidence: test output.
- [ ] **AC7 — No server unwrap.** `git log --format= --name-only --grep='Refs: TKT-051n' | grep -qE '^(apps/core/|proto/)'` exits 1 (no core or proto path in this ticket's commits). Evidence: command output.
- [ ] **AC8 — Static and scoped gates.** `npx nx run web:typecheck` (or the repo's equivalent target) exits 0; the scoped suite in AC2-AC6 passes. Evidence: command output.

## AC waivers

None.

## Verification

Not yet run (draft; no edits).

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-27 | supervisor | Pre-flight pass 1 (promotion review): HOLD | Impl-details graded C+; blockers B1–B8 recorded in the decision log; fix dispatch deferred pending the user's go-ahead; `Status` stays `draft`. Not a QA gate. |

## Files touched

- `docs/tickets/TKT-051n-ephemeral-consumer-wrapped-privkey.md` (this cut only).
- Implementation paths named in Scope; no file is changed by the cut.

## Risks / open questions

- **The pair is recoverable only by the consumer.** That is the point, but it means a lost own-data key loses the ephemeral recovery copy. The booking itself is still decryptable by the provider's LT key for the provider-side copy; the consumer's `ciphertext_lt` recovery is 051p's. State this in the ceremony docs rather than implying the pair is a backup for the provider.
- **Vector drift.** If the AAD field order changes, the vector changes and the test fails loudly; that is the guard. Do not "fix" the vector to match a changed implementation without a decision-log row.
- **`sub` availability.** The ceremony needs the consumer's tenant-local `sub`; if the call site does not carry it, the wrap cannot bind the person. The implementer must thread it from the same context `sealBookingPiiForProvider` already receives (`BookingKeyContext`), not invent a new source.
- **Rotation.** A CRK rotation that re-mints the own-data key strands this pair; TKT-183 must rule REWRAP-not-REMINT. This ticket records the dependency, not the ruling.
- **Priority tension.** P3 while the pair has no producer and no reader; if a recovery flow ships before this lands, the pair is unreadable and the priority rises.
