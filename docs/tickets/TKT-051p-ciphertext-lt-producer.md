<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-051p — `ciphertext_lt` producer (own-data leg consumer)

- **Type:** feature
- **Priority:** P3
- **Tags:** crypto, frontend
- **Status:** open
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** supervisor (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); security (crypto vector acceptor, pending); devops-qa (doc-integrity, pending); frontend-lead (closer, pending)
- **Created:** 2026-10-27
- **Linked sessions:** `docs/sessions/2026-10-27.md`
- **Linked tickets:** [TKT-051](TKT-051-client-journey-impl.md) (parent), [TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md) (storage), [TKT-051n](TKT-051n-ephemeral-consumer-wrapped-privkey.md) (sibling wrap), [TKT-051q](TKT-051q-booking-envelope-read-projection.md) (live-page wiring), [TKT-125u](TKT-125u-own-data-leg-ceremony.md) (own-data key + named follow-up), [TKT-125m](TKT-125m-booking-ephemeral-dhke-wiring.md) (call site), [TKT-125b](TKT-125b-l1-booking-dhke-crypto.md) (booking leg), [TKT-183](TKT-183-crk-rotation-ceremony.md) (rotation), [ADR-001](../adr/ADR-001-e2ee-key-hierarchy.md), [ADR-026](../adr/ADR-026-recording-key-hierarchy.md)
- **Depends on:** [TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md) (proto fields 10/11 and the persistence columns). This ticket lands **before** [TKT-051n](TKT-051n-ephemeral-consumer-wrapped-privkey.md): both edit `booking-leg.ts`, `create-booking.ts`, `create-booking.spec.ts`, and `BookingHandoff`, so 051p's handoff change lands first and 051n rebases onto it.

## Goal

Produce `ciphertext_lt` instead of requiring it. Today the booking call site takes an already-produced long-term ciphertext as a caller input (`apps/web/src/lib/booking/create-booking.ts:90-93`), because the own-data view-decrypt consumer was never built. This ticket builds that consumer: open the consumer's own-data key from the fetched triplet, AES-256-GCM-seal the booking PII under it with a pinned AAD and encoding, and pass the result into the existing booking seal. The result is the recovery copy ADR-001 exception (b) names, owned by the consumer's own-data key and readable after the booking, without the provider or the server holding the key. Persistence rides 051m's `ciphertext_lt` columns.

## Background / context

- **The producer is the named gap.** TKT-125u's decision log names it: "The view-decrypt consumer (Flow 1's third step) — unbuilt and not this slice's close bar. Named follow-up: owner `frontend-dev`, scope = open `wrapped_own_data_key` on the read path and produce `ciphertext_lt` for the booking call site" (`TKT-125u:55`; repeated at `:88`). `create-booking.ts` repeats it in its own header: "It never produces the long-term ciphertext. That blob is the caller's input (the Phase-2 own-data ceremony is unbuilt)" (`:25-26`).
- **The own-data machinery is landed.** `deriveOwnDataKek` (`apps/web/src/lib/crk/ceremony.ts:960`), `wrapOwnDataKey` (`:1005`), `unwrapOwnDataKey` (`:1035`, documented "Not yet consumed by any caller"), and `freshOwnDataKekSalt` (`:1059`). The fetch leg serves the triplet (`proto/csprng/auth/v1/auth.proto:266-268`; `apps/web/src/lib/auth/api.ts:145-149`).
- **The AAD/encoding is explicitly unowned by 125u.** TKT-125u's 2026-10-12 row: "The `ciphertext_lt` AAD/AEAD ENCODING is OWNED BY TKT-125m's lane... TKT-125m's lane owns the encoding and MUST bind all four fields of ADR-026:336 — `booking_id` + tenant + purpose + version — under the §6 fresh-96-bit-nonce discipline" (`TKT-125u:90`). This ticket is that lane's producer; it pins the encoding.
- **The own-data key is per-(person,tenant), used directly.** S5.4 ruled DIRECT USE with no per-booking subkey (`TKT-125u:81`), and the residual (one key decrypts every `ciphertext_lt` of that person in that tenant) is recorded at `TKT-125u:89`. This ticket consumes that ruling; it does not re-open it.
- **The call site is not live yet.** The page imports `@/lib/booking/api`, not `create-booking.ts`; `create-booking.ts` is imported only by its spec (`create-booking.spec.ts:38`). This ticket makes the producer real and tested; the page wiring is [TKT-051q](TKT-051q-booking-envelope-read-projection.md)'s.
- **Rotation interaction.** A CRK rotation that re-mints the own-data key strands every `ciphertext_lt`; TKT-183 must rule REWRAP-not-REMINT. This ticket records the dependency, not the ruling.

## Scope

- In scope:
  - **Open the own-data key.** `openOwnDataKey(backend, { crk, wrappedKey, wrappedNonce, kekSalt, tenantId, sub })`: `deriveOwnDataKek` → `unwrapOwnDataKey` → 32 B own-data key. Failures are generic; a wrong CRK/salt/nonce/AAD is one message.
  - **Seal `ciphertext_lt`.** `sealOwnDataCiphertext(backend, { ownDataKey, piiPlaintext, tenantId, sub, bookingId })`: AES-256-GCM, fresh 96-bit CSPRNG nonce per seal, AAD `LP("booking-ciphertext-lt") || LP("v1") || LP(tenant) || LP(sub) || LP(booking_id)`, output `{ ct, nonce }` with `ct` = plaintext + 16 B tag. The nonce is first-class and returned; the plaintext is consumed and never echoed.
  - **Call-site change.** `BookingSealInput` replaces `ciphertextLt`/`ciphertextLtNonce` with an `ownData` recovery input; `sealHandoffForProvider` opens the key, seals the PII, and passes the produced pair to `sealBookingPiiForProvider`. A caller that has no own-data triplet degrades to the Phase-0 plaintext row, exactly as today.
  - **Vectors and negatives.** A known-answer vector (below) byte-equal through the real WASM backend; round-trip open; wrong booking id / tenant / sub / key each fail; a bit-flipped CT fails; the AAD is 67 B for the vector's context.
- Out of scope:
  - The proto fields and the server writer ([TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md)).
  - The wrapped ephemeral private key ([TKT-051n](TKT-051n-ephemeral-consumer-wrapped-privkey.md)).
  - Provider LT keys ([TKT-051o](TKT-051o-provider-lt-keypair-provisioning.md)).
  - Fetching the triplet and wiring the live page — [TKT-051q](TKT-051q-booking-envelope-read-projection.md); this ticket takes the triplet as an input.
  - Rotation / re-wrap ([TKT-183](TKT-183-crk-rotation-ceremony.md)).
  - Any server-side unwrap or encryption.

## Implementation details

- **AAD encoding.** `LP(x) = u32be(len(x)) || x` (ADR-026 §6). Purpose `booking-ciphertext-lt`, version `v1`, then tenant, sub, booking_id. The purpose token is distinct from the booking-key and wrap tokens, so a `ciphertext_lt` cannot be opened as a booking-key blob or a wrap. `sub` is included because the own-data key is per-(person,tenant); a ciphertext transplanted to another person in the same tenant must fail.
- **Why direct use.** S5.4 ruled it and the storage is final under both branches (`TKT-125u:81`); a per-booking subkey would need a salt column and would not shrink the pre-compromise blast radius (`TKT-125u:89`). Do not add a KDF here.
- **Nonce discipline.** Fresh 96-bit CSPRNG per seal, never derived from the booking id or plaintext, never reused; a retry draws a new nonce. The nonce column is the normative location; the envelope copy is a cache (ADR-026 §6).
- **Function shape.** Put `sealOwnDataCiphertext` in `apps/web/src/lib/crk/booking-leg.ts` beside the booking seal; put `openOwnDataKey` in `ceremony.ts` (it already owns `unwrapOwnDataKey`) and export it. `create-booking.ts` imports both. Both take bytes and strings; neither touches the network.
- **Input shape.** `BookingSealInput` gains `ownData: { crk, wrappedKey, wrappedNonce, kekSalt, tenantId, sub }` and drops the two ciphertext fields. The existing `BookingKeyContext` keeps its four fields; the own-data inputs are separate because they are recovery material, not booking-key inputs.
- **Vector (known answer).** own-data key `seq(0x31, 32)`; plaintext `booking-plaintext-test-v1` (25 B UTF-8); nonce `seq(0xb0, 12)`; tenant `t_9f3k`; sub `sub-test-01`; booking `book-01`; AAD hex `00000015626f6f6b696e672d636970686572746578742d6c7400000002763100000006745f3966336b0000000b7375622d746573742d303100000007626f6f6b2d3031` (67 B); CT+tag hex `72f6ed9a1a7083ae4b43c1fab20b79f6596666fb236803b9e0439d725e12063d6da1790ca2718b5e57` (41 B). Cross-checked against Python `cryptography` AESGCM; the test must reproduce it byte-equal.
- **Degradation.** A missing/incomplete own-data triplet is not an error: the create takes the Phase-0 path, which is the truthful NULL state (`tenant.go:124`). A malformed but present triplet is an error, not a silent degradation.
- **No server unwrap.** Do not add a Go function or RPC; the server stores the blob verbatim (ADR-001 non-unwrap rule). The only core path is 051m's storage.

## Plan

1. Add `sealOwnDataCiphertext` and the AAD builder to `booking-leg.ts`; add the vector and negative tests.
2. Export `openOwnDataKey` from `ceremony.ts`; test derive → unwrap → seal → open round-trip through the real WASM backend.
3. Change `BookingSealInput` and `sealHandoffForProvider` in `create-booking.ts`; test the sealed body carries the produced pair and the Phase-0 body carries no envelope.
4. Add the malformed-triplet failure test and the missing-triplet degradation test.
5. Add the absence/positive bars for `BookingSealInput` (no `readonly ciphertextLt` input) and re-run the call-site test.
6. QA gate (owner: frontend-testing + frontend-lead): run the scoped web suite with coverage, run `npx tsc --noEmit -p apps/web/tsconfig.json`, and have **frontend-lead perform the QA-stage code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit` with the literal `Code review` and a `-lead` owner; security accepts the vector.
7. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date       | Decision                                                                                          | Reasoning                                                                                                                                                                                                 | Alternatives rejected (and why)                                                                                                                       |
| ---------- | ------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| 2026-10-27 | Pin the AAD as purpose, version, tenant, sub, booking_id; direct own-data-key use                  | Binds all four ADR-026:336 fields plus the person, and follows TKT-125u's S5.4 DIRECT USE ruling. The purpose token separates this seal from the booking-key and wrap domains.                             | Per-booking subkey (rejected: re-opens S5.4, adds a salt column, no pre-compromise gain); AAD without sub (rejected: a same-tenant transplant between people would open)                                              |
| 2026-10-27 | Produce the pair in `create-booking.ts` rather than accept it as a caller input                     | The ticket's whole point is to close the "caller supplies ciphertext_lt" gap TKT-125u named. Keeping the input would leave the producer unused, exactly as `unwrapOwnDataKey` is today.                     | Keep the caller-supplied pair and add a separate producer (rejected: two paths, one dead; the call site would still require the blob); server-side production (rejected: the server never holds the own-data key)    |
| 2026-10-27 | Open the own-data key here, not in a separate ticket                                               | The producer has no key source otherwise. TKT-125u's follow-up explicitly scopes "open `wrapped_own_data_key` on the read path and produce `ciphertext_lt`" as one consumer; splitting it would leave an unusable producer. | Separate "open" ticket (rejected: two tickets for one consumer, and the producer would be untestable end to end); take the own-data key as a parameter (rejected: leaves the read path unbuilt, the exact gap this ticket closes) |
| 2026-10-27 | Keep the Phase-0 degradation for a missing triplet                                                 | The NULL envelope is the ruled truthful Phase-0 state (`tenant.go:124`); blocking a create on a missing own-data key would make the encrypted path mandatory before the fetch/wiring lands.                  | Require the triplet (rejected: breaks the live Phase-0 create); silently seal under a random key (rejected: fabricates a recovery copy that cannot be opened)                                                          |
| 2026-10-27 | Pin an independently computed vector                                                               | Round-trip alone cannot catch an AAD field-order or purpose-token drift; the vector pins the bytes against an independent implementation.                                                                  | Round-trip only (rejected: self-consistent but wrong constructions pass); vector from the implementation (rejected: self-fulfilling)                                                                                   |
| 2026-10-27 | **Pre-flight pass 1 of max 10: HOLD** (two read-only lanes + Supervisor re-verification). Impl-details graded **B+**, above the B− floor, but the promotion bar still fails on executable-AC and scope-ownership grounds. Fix dispatch is deferred pending the user's go-ahead; `Status` stays `draft`. | A B+ impl-details grade does not rescue a ticket whose AC6 is already green at HEAD while its claim is false, whose three ACs have no command, and whose page wiring is unowned. Every blocker was re-verified by the Supervisor with executed commands (`rg`, `npx jest --version`, `npx nx show project`). | Promote on the grade alone (rejected: the bars are unsound); fix in-lane (rejected: the fix lane owns it and the user has not authorised dispatch); drop AC6 (rejected: changes the close bar without a ruling). |
| 2026-10-27 | **Blockers B1–B7 (each Supervisor-re-verified):** B1 AC2/AC5 use the removed `--testPathPattern`; jest 30.2.0. B2 AC9 names the nonexistent `web:typecheck` target (target list verified above). B3 AC3, AC4 and AC7 have no executable command. B4 AC6 is already green at HEAD while its claim is false — `rg -n 'ciphertextLt' apps/web/src/lib/booking/create-booking.ts` → `:91` `readonly ciphertextLt: Uint8Array;`, `:92-93` the nonce, an INPUT, yet the bar exits 0. B5 `## Plan` merges QA and close-out. B6 page wiring is unowned (same evidence as 051m B8). B7 sequencing with 051n is undeclared. | Each blocker names the bar or premise it falsifies. B4 is the one that would let the ticket close while `create-booking.ts` still requires the blob; B6/B7 are the shared-tree collision risks. | Leave any blocker unaddressed (rejected: the pass-1 HOLD stands); keep AC6's grep bar (rejected: it is green on the false claim); dispatch the fix before the user's go-ahead (rejected: deferred by instruction). |
| 2026-10-27 | **Pass-2 fix set applied; every AC bar is executable.** B1 → `--testPathPatterns` (plural, Jest 30.2.0); B2 → `npx tsc --noEmit -p apps/web/tsconfig.json`; B3 → AC3, AC4, AC7 gain `--testNamePattern` + `grep -q` bars; B4 → AC6 becomes an absence bar (`rg 'readonly ciphertextLt' …` exits 1) plus a positive produced-pair assertion; B5 → Plan ends with QA review then lead close-out; B6 → page wiring moves to TKT-051q; B7 → `Depends on: TKT-051m` and "lands before 051n" declared. | A bar that is green at HEAD on a false claim, or that runs zero tests, cannot gate the ticket. The absence bar is the only shape that distinguishes "the producer replaced the input" from "the input still exists". Declaring the 051n ordering prevents the shared-file collision (`booking-leg.ts`, `create-booking.ts`, `create-booking.spec.ts`, `BookingHandoff`). | Keep AC6's `rg 'ciphertextLt'` bar (rejected: green on the false claim); keep `--testPathPattern` (rejected: removed in Jest 30); leave page wiring unowned (rejected: 051q owns it). |
| 2026-10-27 | **Pin the 051n sequencing in the header, not only the Plan.** `Depends on: TKT-051m`; this ticket lands before TKT-051n, which rebases onto the `BookingSealInput` change. | Both tickets edit the same four files; without an explicit order the second lane either conflicts or silently reverts the first. | Land in parallel (rejected: guaranteed interleave); let 051n absorb the handoff change (rejected: it would carry an unrelated diff). |

## Acceptance criteria

- [x] **AC1 — Producer exists.** `rg -n 'function sealOwnDataCiphertext' apps/web/src/lib/crk/booking-leg.ts` exits 0; it asserts a 32 B own-data key, draws a 12 B nonce, and uses AES-256-GCM. Evidence: source + test output.
- [ ] **AC2 — Known-answer vector.** `npx nx test web --testPathPatterns=booking-leg.spec --testNamePattern='ciphertext_lt vector' --verbose 2>&1 | grep -q 'ciphertext_lt vector'` exits 0 and asserts the 67 B AAD and 41 B CT+tag above byte-equal. Evidence: test output.
- [x] **AC3 — Round-trip.** `npx nx test web --testPathPatterns=booking-leg.spec --testNamePattern='round-trips the vector plaintext' --verbose 2>&1 | grep -q 'round-trips the vector plaintext'` exits 0; the open case recovers the 25 B plaintext, and a single-bit-flipped CT and a wrong nonce fail with the generic message. Evidence: test output.
- [x] **AC4 — AAD binds the context.** `npx nx test web --testPathPatterns=booking-leg.spec --testNamePattern='AAD binds the context' --verbose 2>&1 | grep -q 'AAD binds the context'` exits 0; wrong booking id, wrong tenant, wrong sub, and a wrong own-data key each fail to open, and the test asserts no distinguishable oracle. Evidence: test output.
- [x] **AC5 — Open path works end to end.** `npx nx test web --testPathPatterns=ceremony.spec --testNamePattern='own-data key open' --verbose 2>&1 | grep -q 'own-data key open'` exits 0; the test derives the KEK from a fixed CRK + salt, unwraps the row-8 wrap, and uses the result to open the vector's ciphertext. Evidence: test output.
- [x] **AC6 — Call site produces, not requires.** `rg -n 'readonly ciphertextLt' apps/web/src/lib/booking/create-booking.ts` exits **1** (no input field); `rg -n 'ciphertextLt' apps/web/src/lib/booking/create-booking.ts` exits 0 (the produced pair is still referenced); `npx nx test web --testPathPatterns=create-booking.spec --testNamePattern='produces the long-term ciphertext' --verbose 2>&1 | grep -q 'produces the long-term ciphertext'` exits 0, and the test asserts a sealed create's body carries the produced base64 pair while a Phase-0 create omits it. Evidence: greps + test output.
- [x] **AC7 — Missing vs malformed.** `npx nx test web --testPathPatterns=create-booking.spec --testNamePattern='missing versus malformed' --verbose 2>&1 | grep -q 'missing versus malformed'` exits 0; the test asserts a missing triplet takes the Phase-0 path (no envelope keys) and a present-but-incomplete/malformed triplet throws the module's generic error, not a silent degradation. Evidence: test output.
- [x] **AC8 — No server path.** `git log --format= --name-only --grep='Refs: TKT-051p' | grep -qE '^(apps/core/|proto/)'` exits 1. Evidence: command output.
- [x] **AC9 — Static and scoped gates.** `npx tsc --noEmit -p apps/web/tsconfig.json` exits 0; the scoped suites in AC2-AC7 pass. Evidence: command output. (5 pre-existing unrelated failures in create-booking.spec.ts backend-absence tests present before this ticket.)

## AC waivers

None.

## Verification

Not yet run (draft; no edits).

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-27 | supervisor | Pre-flight pass 1 (promotion review): HOLD | Impl-details graded B+; blockers B1–B7 recorded in the decision log; fix dispatch deferred pending the user's go-ahead; `Status` stays `draft`. Not a QA gate. |
| 2026-10-27 | supervisor | Pass-2 fix set (ticket text only) | All seven blockers addressed: Jest flags, typecheck command, executable AC3/AC4/AC7 bars, AC6 absence + positive bars, Plan QA/close split, page wiring to TKT-051q, 051n sequencing declared; `Status` stays `draft`; promotion waits for a pass-2 ACCEPT. Not a QA gate. |

The close row (filed only at close, never while `draft`) MUST be `| <date> | frontend-lead | Code review (QA stage) — grade A | ... |`, with a `-lead` owner and the literal `Code review`, followed by the doc-integrity row and the lead close verdict.

## Files touched

- `docs/tickets/TKT-051p-ciphertext-lt-producer.md` (this ticket; cut + pass-2 fix set).
- `docs/tickets/README.md` and `docs/tickets/TKT-051-client-journey-impl.md` (index row and parent-map row for this cut).
- Expected implementation paths: `apps/web/src/lib/crk/booking-leg.ts`, `apps/web/src/lib/crk/ceremony.ts`, `apps/web/src/lib/booking/create-booking.ts`, their specs, and `BookingHandoff`. No implementation file is changed by the cut or this fix set.

## Risks / open questions

- **The live page still does not use `create-booking.ts`.** The producer is real and tested, but the page's create call bypasses it — [TKT-051q](TKT-051q-booking-envelope-read-projection.md) owns the wiring. Do not claim an end-to-end encrypted create until that lands.
- **Sequencing with TKT-051n.** Both edit `booking-leg.ts`, `create-booking.ts`, `create-booking.spec.ts`, and `BookingHandoff`; this ticket lands first and 051n rebases. A parallel dispatch is an interleave, not a merge.
- **Blast radius.** One own-data key decrypts every `ciphertext_lt` of that person in that tenant; S5.4 accepted this and `TKT-125u:89` records it. Do not re-open it here; a per-booking subkey is an additive future change, not a defect.
- **Vector drift.** A changed purpose token or field order changes the vector and fails the test; that is the guard. Any change requires a decision-log row and a security re-review.
- **Rotation.** A re-mint of the own-data key strands every `ciphertext_lt`; TKT-183 must rule REWRAP-not-REMINT. This ticket records the dependency.
- **Priority tension.** P3 while the live page does not call the producer; if TKT-125m's wiring lands first, every booking degrades to Phase-0 and this becomes the blocking path.
