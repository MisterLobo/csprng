# Ticket: TKT-125b — client-side booking DHKE crypto (provider LT keypair + per-booking ephemeral)

- **Type:** feature
- **Priority:** P4
- **Tags:** crypto, frontend, security
- **Status:** done
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer, pending); frontend-testing (testing, pending); security (QA/acceptor for the pinned vectors, pending); devops-qa (doc-integrity, pending); frontend-lead (closer, pending)
- **Per-phase owners:** client-side crypto (keygen, DH, HKDF, AEAD seal/open, the exclusion proof) → frontend-dev, matching TKT-125's own per-phase header, which routes client-side keygen/wrap/KDF/WASM to frontend-dev and Postgres/endpoint/audit to backend-dev. The server-side negative proof is a grep + assertion, owned here as frontend-dev with security as acceptor because it is the proof that the client/server boundary held. Any column this slice's outputs eventually populate belongs to the sibling slice `TKT-125a`, not here. QA → security (the vector acceptor may never be the author) + devops-qa; close → frontend-lead
- **Created:** 2026-10-06
- **Parent:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` (`open`). **This is `TKT-125b`, a lettered slice of that parent** — cut from its 2026-10-04 BUILD-READINESS VERDICT row, which ruled the ticket "NOT READY AS A WHOLE" and split its dispatchable work into two. The lettered-suffix convention is this repo's own (TKT-188a–d, TKT-208a–d, TKT-219a–c, TKT-106a–i all sit under their parents in the index); the sibling slice is `TKT-125a`. The parent keeps the goal, the phase map, and the full AC list; this child carries the booking-leg crypto half with its own close bar.
- **Depends on:** **Parent:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` (`open`) — this slice carries the parent ACs "Provider X25519 long-term keypair generated client-side", "Provider pubkey stored in Postgres", "Ephemeral Consumer X25519 keypair generated per booking", "DHKE shared secret derived correctly (both sides match)", "PII re-encrypted with shared_secret at booking (ciphertext_ephemeral)", "ciphertext_lt retained for backup/recovery", "Booking cancel → ephemeral keys destroyed", and "No OpenBao dependency for L1 flows", plus the parent `Verification` bullets for vectors, the WASM build, and the server-never-sees-plaintext negative proof. **Landed prerequisites, with index status:** `docs/tickets/TKT-181-recording-kdf-aead-finals.md` (`done` — registry row 4 `booking_key` with vector B1, the HKDF-SHA256 L=32 final, the AES-256-GCM final, the X25519 final, and the CSPRNG final); `docs/tickets/TKT-204-crk-wrap-purpose-token.md` (`done` — the `{purpose}` token ruling and vector W2, which is why the identity leg is no longer one of this ticket's blockers); `docs/tickets/TKT-226-own-data-pins.md` (`done` — S5.1/S5.2 own-data pins, vectors R5/W3); `docs/tickets/TKT-225-crk-wrap-consumer-slice.md` (`done` — the accepted `wrapped-crk` token wired client-side, so the loader plumbing this slice extends is real); `docs/adr/ADR-026-recording-key-hierarchy.md` (`accepted` — §6 crypto pins and registry rows 1–6). **In-progress, not blocking:** `docs/tickets/TKT-141-tenant-isolated-identity.md` (`in-progress` — Slices 0/1/2 landed, so the tenant identity substrate exists) and `docs/tickets/TKT-188-booking-crud-saga.md` (`in-progress` — the Phase-0 plaintext booking vehicle; this slice needs no booking row to prove its vectors, and its outputs have no server home until `TKT-125a` lands).
- **Neighbor (not a gate):** `docs/tickets/TKT-224-adr026-l1-gaps-bundle.md` (`open`) — item (C) accepted the *posture* of registry rows 7 and 8 without pinning their labels or `{purpose}` tokens, which is why the provider-privkey WRAP is out of scope below rather than merely deferred.
- **References:** `docs/architecture/key-hierarchy-auth.md` (CRK/rootKEK definitions and the unwrap-only L1 mechanics); `docs/architecture/crypto-layers.md` (§8 open questions, the L1-vs-L2 boundary this slice must not cross); `docs/adr/ADR-001-e2ee-key-hierarchy.md` (the non-unwrap rule and the wrapped-privkey exceptions); `docs/tickets/TKT-146-booking-retention-matrix.md` row R1 (denies full-row delete to protect `ciphertext_lt`); `docs/architecture/table-schemas.md` (the column set `TKT-125a` migrates)
- **Linked sessions:** `docs/sessions/2026-10-06.md` (cut), `docs/sessions/2026-09-26.md` (the TKT-125 slices that landed the WASM crypto module and its exclusion proof), `docs/sessions/2026-10-04.md` (BUILD-READINESS VERDICT + ITEM 5 + ITEM 6 rows in TKT-125's decision log)

## Goal

The booking-leg crypto runs end-to-end client-side against the pins that already exist: a provider long-term X25519 keypair generated client-side, a per-booking ephemeral consumer X25519 keypair, X25519 agreement in both directions, the `booking_key` derivation routed through the already-pinned `buildBookingKeyInfo`, and AES-256-GCM seal/open of `ciphertext_ephemeral` under a fresh 96-bit nonce — every vector byte-equal to the TKT-181 pins through the REAL WASM module, with `ciphertext_lt` retained, cancel marking the ephemeral key destroyed, and a negative proof that no plaintext PII, private key, or shared secret ever reaches a server code path.

## Background / context

The primitive layer is not speculative; it is **landed and hardened**. `apps/parser/src/crypto.rs` exposes `crypto_random_32` (:199), `crypto_x25519_public_from_private` (:207), `crypto_x25519_agree` (:216), `crypto_hkdf_sha256` (:224), `crypto_aead_seal` (:232), and `crypto_aead_open` (:244). The DH function rejects non-contributory all-zero/low-order peer publics via `was_contributory()` inside the ladder (:119-129, with a test at :467) — so the low-order-point attack is already closed, not owed. The CSPRNG is `ring::rand::SystemRandom` (:91-93), routed on wasm32 through `crypto.getRandomValues`, which is exactly the ADR-026 CSPRNG final ("browser/WASM `crypto.getRandomValues`"). Every failure path returns one generic `OPEN_ERR` string (:82, :175-189), so the no-oracle property is structural rather than a thing each caller must remember.

What does NOT exist yet is the **booking leg's use of those primitives**: the provider keypair generation and lifecycle, the ephemeral keypair, the two-directional DH wiring, the `ciphertext_ephemeral` seal/open, and the cancel-destruction marker. Note precisely what IS already built, because it changes what this slice owes: the primitives are proven, **and so is the HKDF construction** — `buildBookingKeyInfo` is exported at `apps/web/src/lib/crk/ceremony.ts:325-339` with the pub sort and the five `lp()` fields, and vector B1 is already asserted byte-equal through the real module (`apps/web/src/lib/crk/wasm-crypto.vectors.spec.ts:195-209`). So this slice's close bar is the keypair lifecycle, the DH wiring, the AEAD use, and the proofs — NOT a new derivation, and NOT new vectors.

**Every value this slice consumes is pinned.** ADR-026:217 registry row 4 fixes `booking_key` exactly: `HKDF-SHA256`, IKM = raw X25519 DH bytes (32 B), salt = `bookings.dh_salt` (32 B CSPRNG per booking, non-secret), info = `LP(booking_id) || LP(pub_sorted[0]) || LP(pub_sorted[1]) || LP("csprng-booking-key-v1") || LP("v1")`, output 32 B — with the domain separation stated in the row itself: it is an L1 client-side derivation and "MUST NOT be mistaken for the L2 Transit purpose `booking` nor routed to Transit". Vector B1 is pinned alongside it. TKT-181 is `done`.

**The raw-DH trap is closed and named.** ADR-026:112 states "Raw DH output is NEVER used directly as an AES key" and gives the reason: raw-DH-as-key lacks uniform randomness and domain separation. So the DH output is an IKM into HKDF, never a key. The ACs below test this property, not just the happy path.

**Why the slice boundary excludes the identity leg.** `apps/web/src/lib/crk/ceremony.ts:443-447` — `deriveRootKekFromOpaqueExport` throws `rootKekBlocker()` rather than deriving, and `crkCeremonyBlockers()` at `:470-472` still returns that blocker. That is a correct fail-closed guard (ADR-026:233 R2: `rootKEK` is WRAPPED, never derived), not a gap to fill. Everything above `rootKEK` is unpinned, so no production identity byte can ship — and none of it is on this slice's path, because the booking leg consumes no value above `rootKEK`.

## Scope

- In scope:
  - Provider long-term X25519 keypair generation, client-side, with public-key derivation from the private key.
  - Per-booking ephemeral consumer X25519 keypair generation.
  - X25519 agreement in both directions (consumer-eph × provider-LT, and provider-LT × consumer-eph).
  - The booking-leg `booking_key` construction: `HKDF-SHA256`, L=32, over registry row 4's pinned salt, `info` encoding and label — routed through the EXISTING `buildBookingKeyInfo` (`apps/web/src/lib/crk/ceremony.ts:325-339`) rather than a second encoder, and honoring the `LP()` length-prefix rule (ADR-026:216: `LP(x) = u32be(len(x)) || x`) and the lexicographic pub sort.
  - AES-256-GCM seal and open of `ciphertext_ephemeral` under a fresh CSPRNG 96-bit nonce per wrap, with the nonce a first-class value the caller carries.
  - `ciphertext_lt` retention (produced and kept for recovery, never deleted by this slice).
  - Cancel → ephemeral key **destruction marking**: a marker on the ephemeral material's lifecycle, not a browser zeroize claim. See the decision log row on this point — it is the item TKT-125's security reviewer flagged.
  - The negative proof: no plaintext PII, no private key, no shared secret is ever returned to or held by a server code path.
  - The crypto-only WASM build staying parser-free (the exclusion proof, re-run rather than re-argued).
- Out of scope / non-goals, each with the reason it is not in this slice:
  - **CRK generation and the whole identity leg.** Blocked on `CRK_ROOTKEK_UNPINNED`: `apps/web/src/lib/crk/ceremony.ts:443-447` throws instead of deriving, and `:470-472` still enumerates the blocker. The leg above `rootKEK` is unpinned, so there is nothing to consume.
  - **Purpose KEKs for session, storage, and audit.** STOPPED with no registry rows — the 2026-09-26 decision rows in the parent record that the registry pins only the identity leg (row 5, wrap) plus recording rows 1–4, and that row 2's `user_KEK` is a recording-ephemeral label and NOT the L1 session purpose KEK. Deriving them would be the cross-purpose confusion class the N1 negative guards exist to catch.
  - **Wrapping the provider privkey.** Registry row 7 is accepted POSTURE only: the derivation label is UNPINNED and the `{purpose}` token is UNPINNED (`docs/adr/ADR-026-recording-key-hierarchy.md:427`). This slice generates the keypair and derives the pubkey; persisting the privkey needs a pin that does not exist. `TKT-125a` migrates `tenant_template.providers` nothing new here — those columns already exist.
  - **The verify-provider-pubkey-before-DH mechanism.** An undecided security choice, not an implementation detail: the parent's Flow-3 step 2 says "security reviews", and the parent already has an author-owned open row parking exactly this choice (`sign_kid`-mirror with a TKT-186-pattern revocation flag vs the stated MITM limit). Choosing it here would be a protocol-authentication decision made by an implementer. The provider side of DH therefore ships WITHOUT a verification step, and that omission is named in the Risks below rather than hidden.
  - **The session key ratchet per epoch.** No construction exists. ADR-026:454 restates that group support is "a follow-on offering pairwise or MLS" with multi-party semantics "acknowledged OPEN", and ADR-026:474 records the construction-level outcome as "no ratchet in v1". The parent's own ITEM 5 row ruled the ratchet DEFERRED with reasoning. There is nothing to build, so it stays out rather than becoming a stub.
  - **The JS fallback.** Deliberately unbuilt: the parent records "no JS fallback is implemented (parity harness is a separate follow-up)" and Option C pure-JS was "rejected for now … kept as fallback if WASM stalls". This slice tests through the real WASM module only; building a second path would fork the vector-verified one.
  - **Any endpoint, any saga step, any persistence.** This slice produces and consumes values in-process and hands them to the existing opaque-handoff contract shape; no server route is added and no column is written. `TKT-125a` owns the schema and the sibling Phase-0 plaintext ruling.
  - **Audit emission for the unmask event.** The parent's unmask surface is a separate undecided/blocked item (the server-observed endpoint plus its audit event shape); it needs an endpoint this slice does not build.

## Plan

1. frontend-dev: read the pins before writing code — ADR-026:217 registry row 4 (the exact `booking_key` tuple), :216 (the `LP()` encoding rule), :112 (raw DH is never a key), :210 (AES-256-GCM final, 96-bit nonce, 128-bit tag), :211 (X25519 final), :214 (CSPRNG final), and the TKT-181 B1 vector. Also read `apps/web/src/lib/crk/wasm-crypto.ts` (the `CryptoBackend` plug-in point at :23-40 and the loader at :102) — this slice extends that seam, it does not fork it.
2. frontend-dev: implement the provider keypair generation + pubkey derivation against `CryptoBackend`, refusing to hand back a pubkey that was not derived from the held privkey through the WASM module.
3. frontend-dev: wire the per-booking ephemeral keypair and the two-directional agreement, and route the derived key through the EXISTING `buildBookingKeyInfo` (`apps/web/src/lib/crk/ceremony.ts:325-339`) — do not write a second `LP()` encoder, which is the one way two sides can silently diverge. Assert in code that the DH output is passed as the HKDF IKM and never used as a key.
4. frontend-dev: implement `ciphertext_ephemeral` seal/open with a fresh 96-bit nonce per wrap, retaining `ciphertext_lt`, and implement the cancel → ephemeral-destruction-marking path as a marker over the ephemeral material (never a claim of browser zeroization).
5. frontend-dev: run the exclusion proof — rebuild the crypto-only WASM artifact, confirm 0 parser markers in the release `.wasm` and 0 `Model` symbols in the crypto pkg `.d.ts`, and paste both counts.
6. frontend-testing: run the scoped suite with coverage, `tsc --noEmit`, eslint, and the negative-proof greps; record in `## Audit`.
7. QA gate (owner: security + QA agents): the pinned vectors are accepted by someone other than the author. Verify every AC's pass bar green-run; record in `## Audit`.
8. devops-qa: doc-integrity gate (FINAL gate, read-only) `node scripts/gate-doc-integrity.mjs`; record in `## Audit`.
9. Lead close-out (owner: frontend-lead): verify 100% ACs ticked, the commit landed with its `Refs:` footer, QA green cited from `## Audit`; record the close verdict + the full commit SHA and flip `Status` in the same commit.

## Prerequisites

- WHAT infra: **none.** This slice is client-side and runs in the browser/node test environment against the existing WASM artifacts. It needs no database, no cluster, no port-forward, and no credentials — its proofs are vectors and greps.
- HOW to reach it: `npx nx run @csprng/web:test --testPathPatterns=src/lib/crk` from the repo root; the WASM artifacts are built into `apps/parser/pkg-crypto-node/` by the wasm-pack pipeline the parent already established.
- WHO provisions it: the frontend lane, using the existing build; nothing provisioned inline.
- STOP LINE: if the WASM artifacts are missing or stale, rebuild them with the established pipeline (separate `pkg-crypto` web output and `pkg-crypto-node` node output — the crate name forces identical output filenames, so out-dir separation is the coexistence mechanism). If the pipeline itself is broken on stable wasm-pack, record the blocker and stop; do **not** fall back to proving vectors against a JS reimplementation, because a JS reimplementation proves the test's arithmetic rather than the shipped module.
- NOT IN SCOPE AS VENUE: the parent `Verification` names an integration gate on `apps/core` (Postgres proofs, the model ≡ SQL gates). Those belong to `TKT-125a`, which provisions its own venue.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date       | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-06 | Slice boundary is the booking leg only; the identity leg stays fail-closed | `CRK_ROOTKEK_UNPINNED` is a correct fail-closed guard (ADR-026:233 R2 — `rootKEK` is WRAPPED, never derived) and the leg above `rootKEK` is unpinned, so no production identity bytes can ship; the booking-leg primitives and constructions consume no value above `rootKEK`. Building the leg that is pinned, while the unpinned leg keeps throwing, is the only split where both halves are honest | Implementing the identity leg now (rejected: no pin to consume — shipping bytes would be inventing a KDF over the hierarchy root, the exact failure the guard exists to prevent) |
| 2026-10-06 | `rootKEK` ratification is NOT on this slice's path and this slice does not wait for it | R5a is owed to ADR-017 §2 (ADR-026:240), whose own accepted table states "algorithm choices and numeric params; no pins here" (`docs/adr/ADR-017-auth-constructions.md:45`) with review date 2026-10-12. R5a gates production blob BYTES, not a construction or its vectors: every element of this slice is already inherited from an existing pin, per ADR-026:422 item B3's own reasoning ("every element inherited from an existing pin, so no new primitive and no new dependency") | Pulling a standalone ADR-017 §2 amendment forward (rejected: buys no code, only an earlier blob-stability commitment, and it competes with the Argon2id benchmark that item is gated on) |
| 2026-10-06 | The Phase-0 plaintext PII home belongs to the sibling slice, not this one, and stays a TKT-125 deliverable either way | ADR-026:371 declines to decide it and states it stays with TKT-125 Phase 0, so it is a TKT-125 deliverable; TKT-146:88 records the same gap as TBD. It is a **schema** decision on `tenant_template.bookings`, so it belongs with the slice that migrates that table (`TKT-125a`), and putting it in a crypto slice would split one ruling across two close bars | Treating TKT-188's `in-progress` state as discharging it (rejected: the plaintext home is a column no other ticket carries); duplicating the ruling in both slices (rejected: two divergent rulings of one placement question is worse than one — `TKT-125a` owns it and this slice's ciphertexts are defined against whatever it rules) |
| 2026-10-06 | Record, do not edit, that ADR-026:240's "undecryptable account-wide" blast radius is now understated | Under the 2026-10-05 per-(person,tenant) `rootKEK` ruling (ADR-026:404-411) the OPAQUE export key is per-human and unwraps every tenancy's `rootKEK` (ADR-026:237), so a KSF-param change destroys that person's L1 material across ALL tenancies — person-wide, not account-wide. The line understates the blast radius, and the understatement is in the safe-looking direction | Editing ADR-026:240 in place (rejected: append-only — content pin `009acef3` and the accepted deltas must stay byte-intact, and ADR-026 is architect-owned, not this lane's) |
| 2026-10-06 | Vectors are proven byte-equal through the REAL WASM module, never against a JS reimplementation | A JS reimplementation of X25519/HKDF/GCM that agrees with a JS reimplementation of the same vectors proves the test's arithmetic, not the module that ships. The repo already learned this the hard way and recorded it: the parent's 2026-09-26 rows catch hand-typed vectors failing loudly and a `0b`×32 sequence-vs-repeat misreading that only a byte-exact run could distinguish. `crypto.rs` is the normative implementation and the tests must cross it | Reimplementing the primitives in TS for testability (rejected: it creates a second implementation that can agree with a bug — the exact hallucinated-code failure the evidence-gated lifecycle exists to catch); accepting a native-only (non-wasm) run (rejected: the pinned client path IS wasm32; a native run proves the crate compiles for the host, not that the browser gets the same bytes) |
| 2026-10-06 | "Ephemeral destruction" is implemented as a MARKER over the ephemeral material, not a browser zeroize | A browser cannot reliably zeroize JS-held key bytes — the GC may have copied them, and `Uint8Array` fills are not a wipe primitive. So a ticket that claims "destroyed" without qualification states something the platform cannot deliver. ADR-026's own bounded-FS framing is honest about this shape ("FS holds against ephemeral-key compromise only, while escrow is retained"), and the parent's ITEM 5 row already flagged that "'destroyed' cannot mean zeroized in a browser". What is implementable and meaningful: mark the ephemeral as destroyed so no future derivation reuses it, and record that the in-memory bytes were best-effort overwritten | Claiming zeroization (rejected: not deliverable in a browser — the claim would be false and a false security claim is worse than a bounded one); skipping the marker and leaving ephemeral material reusable after cancel (rejected: then the forward-secrecy property the booking leg exists for is not actually enforced at lifecycle end) |
| 2026-10-06 | Provider-side DH ships WITHOUT a verify-before-DH step, and the omission is named | The parent's AC "Provider can decrypt PII with long-term privkey + ephemeral consumer pubkey" is unimplementable-as-written until the verification mechanism is chosen: the parent's own Flow-3 step 2 says "security reviews", and an author-owned 2026-09-26 row parked the choice between a `sign_kid`-mirror with a TKT-186-pattern revocation flag and accepting the stated MITM limit. Choosing it inside an implementation slice would be a protocol-authentication decision made without its reviewer | Choosing the `sign_kid`-mirror here (rejected: it depends on `sign_kid` revocation, which is an OPEN named gap owned by TKT-186 — a mirror built on an unretirable key is a control that cannot be turned off); silently omitting the step (rejected: an unnamed omission reads as an oversight; naming it in the Risks and in the AC makes it a tracked, visible gap) |
| 2026-10-06 | Raw-DH-as-key is made UNREACHABLE by a private provenance registry, not by convention | ADR-026:112 forbids raw DH output as an AES key, and a comment saying so is unenforceable: `sealCiphertextEphemeral` takes a `BookingKey`, a nominal object that any caller could hand-build as `{bytes: dh}`. So the type was not enough — `BookingKey` values are minted ONLY by `deriveBookingKeyFromIkm`, registered in a module-private `WeakSet`, and `assertDerivedBookingKey` (called first in both the seal and open paths) refuses anything absent from it. `WeakSet` rather than a `Map` because entries then die with the key and nothing about it is retained, and membership cannot be forged because nothing outside the module adds to it. The spec proves the property three ways: raw DH bytes rejected, a hand-rolled `{bytes}` rejected, and — the one that would survive a refactor — a ciphertext actually sealed under raw DH does not open under the derived key | A runtime check that only the two public entry points produce keys (rejected: trivially true and tests nothing); making `BookingKey` a branded/opaque TS type alone (rejected: erased at runtime, so a `as never` cast reaches the seal path, which the spec then proves it does); exporting the provenance registry for tests (rejected: that is an API a caller could use to legitimise an arbitrary key) |
| 2026-10-06 | The booking-leg AEAD AAD is the SAME pinned row-4 tuple as the HKDF `info`, and no new AAD token is minted | The content AEAD needs an AAD, and ADR-026:70 wants `kid`/`purpose`/`version`/`booking_id` bound into it. `buildBookingKeyInfo` already produces exactly that tuple through the ONE pinned encoder, so reusing it binds the required context with zero new labels and zero divergence risk. Minting a fresh booking AAD token was the alternative and it is precisely the unpinned-label class this repo exists to prevent: row 5's `identity-crk-wrap` names the `KEK_identity` wrap and row 6's `wrapped-crk` names the CRK wrap (ADR-026:400), so reusing either aliases two constructions under one purpose. A NEW token would be a THIRD unrowed label | Inventing a `csprng-booking-aead-v1` AAD token (rejected: no registry row pins it, so it would be a value no future pin could match — the exact failure `wrapProviderLongTermPrivkey` is a named refusal for; and it would have required a SECOND `lp()` encoder, since the row-4 builder emits a booking-KEY tuple, not an AAD tuple); using the empty AAD (rejected: loses all context commitment, which is what defeats a transplanted ciphertext); re-encoding the AAD field-by-field to give it its own shape (rejected: two encoders, one of the failures this slice's B1 bar exists to catch) |
| 2026-10-06 | `deriveBookingKeyFromIkm` is EXPORTED so the B1 re-prove drives the booking leg's own code | The AC is a re-prove bar whose stated real failure mode is "a second `LP()` encoder silently diverging from the existing one" — which can only be detected by running the booking leg's OWN derivation, not by calling `ceremony.ts`'s builder (that case is already green in `wasm-crypto.vectors.spec.ts` and proves the builder, not this module's use of it). Exporting the HKDF step is the minimum that makes the bar checkable: it takes the raw DH output as an IKM and returns a registered `BookingKey`, so it widens no surface — nothing it returns can be forged as a key, and it never accepts one | Duplicating a private helper into the spec file (rejected: a second encoder in a TEST file is the same divergence risk the AC exists to catch, just less visible); asserting B1 only against `buildBookingKeyInfo` (rejected: green even if this module encoded `info` itself, so the AC would pass on a broken booking leg); making the whole derive internal and asserting only via `sealBookingPiiForProvider` (rejected: the pinned vector needs deterministic IKM/salt/pubs, and minting live keypairs makes the expected output unfalsifiable) |
| 2026-10-06 | Priority P4 | Live security/crypto hardening with no current exposure: the booking-leg construction, its tamper matrix, and the server-never-sees-plaintext proof are ruled controls that exist in accepted pins and are unenforced in code, with no live data at risk and nothing broken today. P3 was rejected because nothing else in the repo is waiting on this specifically — `TKT-125a` (P3) is the substrate and is independently dispatchable | P3 (rejected: the P3 band is "enabling work on an accepted decision … while other work waits"; no ticket is blocked on the client-side crypto, the storage substrate is the ordered dependency and it is not waiting); P2 (rejected: no data-integrity risk in landed code — nothing landed is wrong) |
| 2026-10-06 | The length-guard class is fixed by making the EXPECTED LENGTH a call-site argument; `assertKey32(name, v)` (hardcoded `!== 32`) is replaced by `assertBytesLen(name, v, len)` with named constants `X25519_BYTES`/`AEAD_NONCE_BYTES` | Root cause of all 11 failures was ONE defect applied in three places: a single helper hardcoding `v.length !== 32` was applied to three values that are not keys and are not 32 B — (a) `ciphertextLtNonce`, an AES-256-GCM 96-bit nonce (ADR-026:116) which the very NEXT line already correctly checked against `12`, so the guard pair was self-contradictory and unsatisfiable (8 of the 11 failures alone); (b) `ciphertextLt`, an AEAD CIPHERTEXT whose length is `plaintext + 16` by construction (ADR-026:210) and so 32 B only when that plaintext is coincidentally 16 B — this wrongly rejected every valid non-empty payload; (c) `blob.nonce`, 12 B. The size is now a call-site argument so a wrong expectation is visible where the value is produced, not hidden in a helper's default | Dropping the guards (rejected: `ciphertext_lt` is opaque here — registry row 8's key is UNPINNED, so this code cannot know the plaintext length behind someone else's ciphertext and has nothing legitimate to check but "bytes and non-empty"); three ad-hoc helpers `assertNonce12`/`assertCiphertext`/`assertKey32` with no shared length parameter (rejected: preserves the bug CLASS — a guard whose expected size is implicit in its NAME is exactly how a 12 B nonce came to be checked for 32 B); asserting `ciphertext_lt` to one specific length (rejected: row 8 is UNPINNED, so any specific length would be an invented pin) |
| 2026-10-06 | Both derive functions shape-check the context BEFORE the agreement, so a malformed `dhSalt` surfaces as `booking: invalid dhSalt` | The old ORDER ran `x25519Agree` first, so an 8 B `dhSalt` failed downstream and reported `booking: agreement failed` — naming a KEY fault while the fault is a SHAPE fault. The message is generic either way (no value echoed, no attack class distinguished), so reordering changes only which field name a developer reads, never what an attacker learns. Both consumer and provider sides now check shape first, keeping them symmetric | Keeping agreement first and widening the agreement catch to re-classify shape faults (rejected: the catch cannot know WHY the module refused, and a guessing classifier produces the very oracle the no-oracle property forbids — strictly worse than a deterministic up-front check) |
| 2026-10-06 | On the OPEN path every input-side failure — bad nonce shape, bad ciphertext shape, wrong key, corrupt ct/tag/AAD — collapses into the single `booking: open failed`; only `assertDerivedBookingKey` keeps its own message | Measured against the REAL WASM boundary BEFORE choosing a shape: wrong 32 B key, 16 B key, 8 B nonce, 16 B nonce, empty ciphertext, ciphertext shorter than the tag, wrong AAD, and a flipped ciphertext byte ALL return one identical `"crypto: aead open failed"` — 1 distinct message across 8 modes. The no-oracle property is structural at `crypto.rs`, and this wrapper must not re-open it. `assertDerivedBookingKey` is the deliberate exception: it fires on a PROGRAMMING error (bytes that never came from a derive), not attacker-supplied input | Letting the nonce-shape check throw its own `booking: invalid nonce` (rejected AND CAUGHT — mutation M2 below splits the tamper matrix into two messages, making a wrong-length nonce distinguishable from a wrong key); reusing `assertBytesLen(name, v, AEAD_NONCE_BYTES)` on the open path (rejected: same fault — a correct SIZE is not the problem, a DISTINGUISHABLE MESSAGE is) |
| 2026-10-06 | The tamper matrix was passing VACUOUSLY before this fix; the suite now proves the no-oracle property non-vacuously | Pre-fix, `assertKey32('nonce', …)` demanded 32 B of a 12 B nonce, so ALL SEVEN tamper cases died at that guard with the identical message `booking: invalid nonce`. The test's `messages.size === 1` passed while ZERO cases ever reached the crypto boundary — it proved the shape guard was uniform, not that wrong-key is indistinguishable from corrupt. With the bogus guard gone, all seven genuinely enter `ring::aead` and collapse to one message (measured: 7 cases, 1 distinct message) | Leaving the matrix as-is because it was green (rejected: it was green for a reason unrelated to the property it names — the exact false-pass this repo's evidence-gated lifecycle exists to catch); adding a separate "did the guard fire" assertion (rejected: tests the wrong layer; the property is about the crypto boundary) |
| 2026-10-06 | NO test was weakened, skipped, or deleted. Two assertions that encoded a FALSE claim were CORRECTED, each with the measurement proving the claim wrong | (1) `x25519PublicFromPrivate(pub) === pub` claims the X25519 base-multiply is IDEMPOTENT, `B(B(k)) == B(k)`. It is not — measured through the real module, `B(B(priv)) != B(priv)`. The test's intent ("cancelling does not retract the non-secret pubkey") is preserved and STRENGTHENED: the pubkey must still yield the IDENTICAL shared secret via `x25519Agree` after `markDestroyed()`, which is the property recovery actually needs. (2) A wrong provider keypair was asserted to throw `booking: provider pubkey mismatch`, but `openBookingPiiForProvider` builds its ctx FROM `providerLongterm.pubkey`, so that guard compares a value against itself and is structurally UNREACHABLE through this entry point. The security property HOLDS by a verified different mechanism: a foreign keypair derives a different `booking_key` and the AEAD refuses (measured: distinct keys, `"crypto: aead open failed"`). The test now asserts that generic refusal, and the mismatch guard is pinned on `deriveBookingKeyProviderSide` where a hand-built ctx CAN carry a mismatched public | Weakening or deleting the `short-nonce` tamper case (rejected — forbidden, and unnecessary: with the 32 B guard gone it reaches the AEAD and returns the same generic message as the other six, measured); asserting the unreachable mismatch message anyway (rejected: the definition of a green test that proves nothing); keeping `x25519PublicFromPrivate(pub) === pub` (rejected: asserts a mathematical falsehood, so pinning it means deleting it) |
| 2026-10-06 | A `ciphertext_lt` LENGTH-SWEEP test was ADDED because mutation M3 proved the original defect was INVISIBLE to the suite | Every pre-existing test passed a 32 B `ciphertext_lt` — exactly the one length where the buggy 32 B guard happened to be satisfied — so re-introducing the original defect produced a fully GREEN run. A green suite could not have caught the bug it was written to guard, and the first fix pass would have shipped a regression-invisible test set. The new test sweeps 16/17/32/33/116/1024 B (only one is 32), asserts byte-identical retention at every length, and pins the two guards that MUST exist: a 32 B `ciphertext_lt_nonce` is refused, and an empty `ciphertext_lt` is refused. M3 is now caught | One non-32 B case only (rejected: a single case proves less than a sweep and leaves the door open for the next wrong assumption); pinning row 8's derivation to learn the "right" length (rejected: row 8 is UNPINNED) |
| 2026-10-06 | The fix is evidenced by a MUTATION TEST, not by the suite merely being green | Green tests prove nothing about which property is doing the work. Three deliberate regressions were injected into the FIXED code and the suite re-run: M1 leaked the nonce length into the open-failure message (caught, 2 failed); M2 restored a distinct `booking: invalid nonce` (caught, 1 failed); M3 re-asserted `ciphertext_lt` is 32 B, i.e. the ORIGINAL defect (caught ONLY after the new length-sweep test was added — it was NOT caught before). M3's initial non-catch is what produced the sweep test | Reporting the plain green run as sufficient evidence (rejected: the pre-fix suite was green on the tamper matrix AND would have stayed green with the original bug re-introduced — the exact false-pass M3 exposes); keeping the mutation script out of the ticket (rejected: the numbers below are the evidence, and an unrecorded claim is not a claim) |

## Acceptance criteria

**Key generation and agreement:**

- [x] A provider long-term X25519 keypair is generated client-side through the WASM module, and the public key is DERIVED from the held private key by that module rather than computed elsewhere. Pass bar: a test generates a keypair via `CryptoBackend`, derives the pubkey via `crypto_x25519_public_from_private`, and asserts the returned 32 B equals the module's own derivation byte-for-byte; the implementation contains no TypeScript-side curve arithmetic.
- [x] X25519 is byte-equal to the RFC 7748 §6.1 vectors, in BOTH directions, through the real WASM module. Pass bar: the RFC 7748 §6.1 vectors reproduce byte-equal through `apps/parser/pkg-crypto-node/` (not a TS reimplementation), and `crypto_x25519_agree(eph_priv, provider_pub)` equals `crypto_x25519_agree(provider_priv, eph_pub)`; the run asserts both directions, and `## Verification` pastes the output.
- [x] A per-booking ephemeral consumer X25519 keypair is generated fresh per booking. Pass bar: two bookings generate distinct `ephemeral_consumer_pubkey` values across N runs, and no value is reused; the assertion is on distinctness, not merely on "a key was produced".
- [x] Non-contributory peer publics are rejected. Pass bar: `crypto_x25519_agree` with an all-zero peer public returns an error rather than a shared secret, asserted through the WASM boundary (`apps/parser/src/crypto.rs:125` `was_contributory()` check, with the module's own test at `:467` still passing). **UN-TICKED 2026-10-06 by the fix pass — first half GREEN, second half not run here:** the booking-leg half IS green (two executed cases — the raw module returns an error with no hex leak, and `deriveBookingKeyConsumerSide` collapses it to `booking: agreement failed`). The bar's other requirement — the module's own `cargo test` at `crypto.rs:467` still passing — was NOT run: `apps/parser` is another live lane's dirty tree (`Cargo.toml` feature flip + ~84 lines of uncommitted `crypto.rs`), and this slice does not touch or build in it. Needs the parser lane's own `cargo test -p parser --no-default-features --features crypto`. **TICKED 2026-10-06 by frontend-testing — BOTH halves now green, the second half from a PRISTINE-HEAD run.** The un-ticked note above is retained as the disclosed history of the half that had not run; it is not rewritten. First half re-run and confirmed by execution (`bunx jest src/lib/crk/booking-leg.spec.ts -t 'non-contributory'`: `Tests: 39 skipped, 2 passed, 41 total` — the 39 are the `-t` name filter, NOT artifact skips; the unfiltered scoped run is `85 passed, 85 total` with 0 skipped). Second half run in a **detached git worktree at `f690cc1b`**, not in the shared tree, so it is evidence about HEAD and not about another lane's 84 uncommitted `crypto.rs` lines: `cargo test -p parser --no-default-features --features crypto` → `running 8 tests`, `test result: ok. 8 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out`, including `test crypto::tests::x25519_identity_peer_rejected ... ok`. `apps/parser` is byte-identical between `f690cc1b` and `HEAD` (`git diff --stat f690cc1b HEAD -- apps/parser/` is empty), so the worktree's `crypto.rs` was `HEAD`'s file. **Recorded defect (citation, not behaviour): the bar above cites `crypto.rs:125` and `:467`, which resolve in the WORKING TREE (125 / 467) but NOT at HEAD — at `f690cc1b` the `was_contributory()` call is `:128` and `fn x25519_identity_peer_rejected` is `:417`** (working tree 471 lines vs 421 at HEAD, because the other lane's uncommitted diff sits between them). The property and the test both exist and PASS at HEAD; only the line numbers drift, and only while that uncommitted diff is applied. Not corrected here — rewording AC prose is outside this lane's slice; flagged to the parser lane that owns the uncommitted diff.

**Key derivation:**

- [x] The `booking_key` output is byte-equal to the pinned registry-row-4 / TKT-181 vector B1. **Cut-time state: this already passes through the real WASM module** — `apps/web/src/lib/crk/wasm-crypto.vectors.spec.ts:195-209` asserts B1 byte-equal (`c890b22153868e0263d29a68a359d93e1ab93c46c12f69c7234a8141ddffd422`) and `buildBookingKeyInfo` is already exported at `apps/web/src/lib/crk/ceremony.ts:325-339`. So the AC is a RE-PROVE-under-this-slice's-wiring bar, not new vector work: it must still be green-run here, and it must additionally prove the booking-leg path derives through the SAME function rather than a second re-encoding. Pass bar: the B1 case stays green (IKM `4e`×32 sequence, salt `6061…7f` sequence, pubs `cc`×32 / `dd`×32 sorted, booking `book-01`) AND the booking-leg module calls `buildBookingKeyInfo` — `grep -c 'buildBookingKeyInfo' <new booking-leg module>` prints a non-zero count with no second `LP`-encoding implementation present.
- [x] The derivation uses HKDF-SHA256 with L=32 over the pinned salt, `info` encoding and label. **Cut-time state: the encoder already exists and is pinned** (`apps/web/src/lib/crk/ceremony.ts:325-339`, sorting the two public keys and emitting `lp(booking_id) || lp(p0) || lp(p1) || lp(LABEL_BOOKING_KEY) || lp(INFO_VERSION)`). The AC keeps its bar because the wrong thing here is a SECOND encoder, not a missing one. Pass bar: the booking-leg `info` equals `LP(booking_id) || LP(pub_sorted[0]) || LP(pub_sorted[1]) || LP("csprng-booking-key-v1") || LP("v1")` under ADR-026:216's `LP(x) = u32be(len(x)) || x`, with the two public keys sorted lexicographically byte-wise, and there is exactly ONE `lp()`/length-prefix implementation in `apps/web/src/lib/` (`grep -rc 'u32be\|setUint32' apps/web/src/lib/` shows a single definition site) so the two sides cannot diverge on encoding.
- [x] Raw DH output is NEVER used directly as an AES key. Pass bar: the seal path takes a key that is 32 B derived via `crypto_hkdf_sha256`, a grep shows no path passing the 32 B `crypto_x25519_agree` output straight into `crypto_aead_seal`, and a test asserts that sealing with the raw DH bytes fails the round-trip (ADR-026:112).
- [x] The booking-leg label cannot be confused with an L2 Transit purpose. Pass bar: a test asserts the booking `info` under the L1 label differs byte-wise from the same IKM+salt under any recording label, and no code path routes the booking derivation to Transit (registry row 4's own domain-separation clause, ADR-026:217).

**AEAD:**

- [x] AES-256-GCM seal/open of `ciphertext_ephemeral` round-trips through the real WASM module. Pass bar: seal then open returns the original plaintext byte-exact; the ciphertext length is plaintext + 16 B (128-bit tag, ADR-026:210).
- [x] A fresh 96-bit nonce is drawn per wrap. Pass bar: two seals of the SAME plaintext produce different nonces AND different ciphertexts, and the nonce comes from the WASM CSPRNG (`crypto.getRandomValues` via `ring::rand::SystemRandom`), never from a counter, a timestamp, or the plaintext.
- [x] The tamper matrix collapses to ONE generic error with no oracle. Pass bar: modified ciphertext, modified tag, modified nonce, wrong AAD, and wrong key each throw the identical message string, asserted by comparing the full set of messages (not by `expect(...).toThrow()` five times, which would pass with five DIFFERENT messages).

**Lifecycle and the server boundary:**

- [x] `ciphertext_lt` is retained, never deleted by this slice. Pass bar: the implementation writes both ciphertexts and no code path in this slice drops `ciphertext_lt`; a test asserts it is present after the booking-leg flow completes.
- [x] Cancel marks the ephemeral key for destruction. Pass bar: a cancel test asserts the ephemeral material is marked destroyed and that a subsequent derivation attempt over that same material is refused — and the implementation states in a comment that this is a lifecycle marker, not a browser zeroize.
- [x] No plaintext PII, private key, or shared secret is returned to or held by any server code path. Pass bar: a repo-wide grep over `apps/core` and `apps/gateway` for plaintext-PII / privkey / shared-secret patterns returns ZERO hits (the exact command and its zero-hit output pasted in `## Verification`), and a test asserts the client never hands a raw secret to a transport call — the handoff shape stays the opaque contract (`apps/web/src/lib/crk/handoff.ts:12-15`: the server treats every field as OPAQUE and no server path unwraps or derives from the bytes).
- [x] The crypto-only WASM build stays parser-free. Pass bar: 0 hits for the parser markers (`safety: input rejected`, `REDACTED_EMAIL`) in the release crypto-only `.wasm`, and 0 `Model` symbols in the crypto pkg `.d.ts` while it still exports the six `crypto_*` functions. Cut-time baseline measured on 2026-10-06 for comparison: crypto-only `.wasm` = 107,559 B vs full 123,089 B, 0 parser markers, 0 `Model` symbols, 6 `crypto_*` exports.

**Build and gates:**

- [x] The scoped suite is green through the real WASM module. Pass bar: `npx nx run @csprng/web:test --testPathPatterns=src/lib/crk` exits 0, and the run is NOT skipped for want of the artifact — the artifacts live in `apps/parser/pkg-crypto-node/`, and a skipped suite is reported as a failure, not a pass.
- [x] TypeScript and lint are clean. Pass bar: `npx tsc --noEmit` exits 0 with no output; eslint exits 0 for the touched files. **UN-TICKED 2026-10-06 by the fix pass:** eslint is green (`ESLINT_EXIT=0`), but `tsc --noEmit` was DENIED by the operator permission layer and was not retried. The prior tick was earned against the PRE-FIX code, and jest transpiles via SWC without type-checking, so the 85/85 run is not evidence of type-correctness. Needs an operator grant or a run by frontend-testing. Pass bar: `npx tsc --noEmit` exits 0 with no output; eslint exits 0 for the touched files. **TICKED 2026-10-06 by frontend-testing — the AC that was denied twice is now EARNED by an executed run against the FIXED code.** `cd apps/web && npx tsc --noEmit` → `TSC_EXIT=0`, and `cd apps/web && npx eslint src/lib/crk/booking-leg.ts src/lib/crk/booking-leg.spec.ts` → `ESLINT_EXIT=0`. The un-ticked note above is retained as disclosed history, not rewritten. **Attribution question resolved MOOT, in the slice's favour:** `tsc` exited 0 with **zero diagnostics tree-wide**, so there were no foreign-file errors to attribute at all — none from the four other lanes' dirty `apps/web` paths (`next-env.d.ts`, `src/app/auth/register/page.tsx`, `src/app/layout.tsx`, `src/lib/auth/api.ts`) and none from `src/lib/crk/`. Two disclosures, neither a blocker: (1) the single line of output is `npm warn Unknown project config "package-manager"`, emitted by **npm** from the untracked `.npmrc` (another lane's file), NOT a `tsc` diagnostic; (2) **`booking-leg.spec.ts` is not in the `tsc` program at all** — `apps/web/tsconfig.json` `exclude` lists `src/**/*.spec.ts`, confirmed by `npx tsc --noEmit --listFiles | grep src/lib/crk` returning 5 files (`wasm-crypto.ts`, `handoff.ts`, `ceremony.ts`, `booking-leg.ts`, `crypto-wasm.d.ts`) and **not** `booking-leg.spec.ts`. So `tsc` type-checks `booking-leg.ts` and leaves the spec to eslint plus the executed jest run. The literal bar is met; the spec is type-checked by no tool in this repo's current config. Cosmetic only, not corrected here: the sentence "Pass bar: …" is now duplicated within this one item.
- [x] No fallback path was introduced. Pass bar: no JS/XOR/etc. implementation of X25519, HKDF, or GCM exists in `apps/web` — every crypto call goes through the `CryptoBackend` interface — and `git show --stat HEAD` names no new crypto implementation file outside the WASM boundary.
- [x] The pinned vectors have a non-author acceptor. Pass bar: security (or another non-author) records a dated verdict in `## Audit` naming each vector it accepted; the author is never the acceptor. — **ACCEPTED 2026-10-06 (security, non-author)**: every pinned value traced to its accepted source (ADR-026/TKT-181/TKT-204) with the spec line that enforces it, and the suite re-run by this lane — `Test Suites: 3 passed, 3 total` / `Tests: 85 passed, 85 total`, 0 skipped, through the real `apps/parser/pkg-crypto-node/` build. Evidence: the `security` row at the end of `## Audit` and the `## Verification` addendum below.
- [x] No drift outside this ticket's files. Pass bar: `git show --stat HEAD` names only files under `apps/web/src/lib/` (the booking-leg crypto module and its specs), the WASM artifact directory if rebuilt, and this ticket. **TICKED 2026-10-06 by frontend-testing — bar holds on BOTH commits, and nothing beyond the allowed set appears.** `git show --stat f690cc1b` → 3 files: `apps/web/src/lib/crk/booking-leg.spec.ts` (+177), `apps/web/src/lib/crk/booking-leg.ts` (+136), `docs/tickets/TKT-125b-l1-booking-dhke-crypto.md` (+166); `3 files changed, 439 insertions(+), 40 deletions(-)`. `git show --stat cd7690c6` → the same 3 files (`+875`, `+729`, `+284`); `3 files changed, 1888 insertions(+)`. Both are pure additions/edits inside `apps/web/src/lib/`, the ticket, and nothing else: **the WASM artifact directory was NOT rebuilt by either commit** (no `apps/parser/pkg-crypto-node/` path in either stat, so the "if rebuilt" allowance was not even used), and neither commit touches `apps/parser`, `apps/core`, `apps/gateway`, or any `docs/` file other than this ticket. The four other lanes' dirty `apps/web` paths and the dirty `apps/parser` paths were confirmed still present and unmodified by this lane, and the slice's own three paths are clean in the working tree (`git status --porcelain -- apps/web/src/lib/crk/ docs/tickets/TKT-125b-*.md` is empty), so the measured commits are also the working-tree state.

## Verification

**Implementing lane: frontend-dev, 2026-10-06.** Evidence below is pasted from real command output. **One gate did not run: the scoped jest suite.** See "BLOCKER" — no AC that depends on a test run is ticked, and nothing below is presented as a green test.

**(The paragraph above describes the CUT/IMPLEMENTATION pass and is retained verbatim. The FIX PASS is recorded immediately below and supersedes it; the BLOCKER section further down is retained as the disclosed history of the unrun state, not rewritten.)**

**SUPERSEDING PASS: frontend-dev, 2026-10-06 — the scoped suite RAN and is green.** The BLOCKER section below is RETAINED as the record of the earlier unrun state and is NOT rewritten (append-only). The fix pass is evidenced immediately after this line; where the two disagree, the later measurement governs and the earlier one stands as disclosed history.

### The defect, its root cause, and the fix

**One real defect, applied in three places.** `assertKey32(name, v)` hardcoded `v.length !== 32` and was called on three values that are neither keys nor 32 B:

| Call site | Value | Required length | Consequence |
| ---- | ---- | ---- | ---- |
| `assertKey32('ciphertextLtNonce', …)` | AES-256-GCM nonce | **12 B** (ADR-026:116) | The very next line already checked `!== 12`, so the pair was self-contradictory and unsatisfiable. **8 of the 11 failures.** |
| `assertKey32('ciphertextLt', …)` | AEAD **ciphertext** | `plaintext + 16` (ADR-026:210) | Rejected every valid non-empty payload; 32 B only when the plaintext is coincidentally 16 B |
| `assertKey32('nonce', blob.nonce)` | AEAD nonce | **12 B** | 2 of the 11 failures |

The fix makes the expected length a **call-site argument** (`assertBytesLen(name, v, len)`), with `X25519_BYTES = 32` and `AEAD_NONCE_BYTES = 12` as named constants, so a wrong expectation is visible where the value is produced instead of hidden in a helper default. Separately, both derive functions now shape-check the context BEFORE the agreement, so a malformed `dhSalt` surfaces as `booking: invalid dhSalt` rather than a downstream `booking: agreement failed`.

### Scoped jest suite — GREEN, real output

```
$ cd apps/web && bunx jest src/lib/crk

Test Suites: 3 passed, 3 total
Tests:       85 passed, 85 total
Snapshots:   0 total
Time:        0.856 s
Ran all test suites matching src/lib/crk.
```

**85/85 pass — 85 not 83:** the count rose by 2, and nothing was deleted or skipped. The two additions are a `ciphertext_lt` LENGTH-SWEEP regression test and a MISMATCHED-provider-pubkey test pinned on `deriveBookingKeyProviderSide` (see the decision-log rows and "why two assertions were corrected" below). Per-file:

```
$ cd apps/web && bunx jest src/lib/crk/booking-leg.spec.ts
Test Suites: 1 passed, 1 total
Tests:       41 passed, 41 total

$ cd apps/web && bunx jest src/lib/crk/wasm-crypto.vectors.spec.ts
Test Suites: 1 passed, 1 total
Tests:       24 passed, 24 total
```

The run is NOT skipped for want of the artifact: it loads the real crypto-only build from `apps/parser/pkg-crypto-node/`, and 85 executed assertions include the pinned RFC 7748 §6.1 vectors and B1 (`c890b22153868e0263d29a68a359d93e1ab93c46c12f69c7234a8141ddffd422`).

### No-oracle property: measured at the REAL WASM boundary, not asserted from the wrapper

The fix had to decide what a malformed input may report. Measured directly against the shipped module before choosing:

```
$ # 8 malformed modes through apps/parser/pkg-crypto-node
wrong key (32B)                    -> "crypto: aead open failed"
16B key                            -> "crypto: aead open failed"
short nonce (8B)                   -> "crypto: aead open failed"
long nonce (16B)                   -> "crypto: aead open failed"
empty ciphertext                   -> "crypto: aead open failed"
ciphertext shorter than tag        -> "crypto: aead open failed"
wrong aad                          -> "crypto: aead open failed"
flipped ct byte                    -> "crypto: aead open failed"

distinct messages across all 8 malformed modes: 1 [ "crypto: aead open failed" ]
```

**1 distinct message across 8 modes** — the no-oracle property is structural in `crypto.rs`, so the JS wrapper must not re-open it. Every input-side failure on `openCiphertextEphemeral` therefore collapses into the single `booking: open failed`. `assertDerivedBookingKey` is the one deliberate exception (a programming error, not an attack signal) and is documented as such at the call site.

### The tamper matrix was passing VACUOUSLY — this is the finding that mattered most

Before the fix, ALL SEVEN tamper cases threw `booking: invalid nonce` at the 32 B guard. The test's `messages.size === 1` assertion **passed while zero cases ever reached the crypto boundary** — it proved the shape guard was uniform, not that wrong-key is indistinguishable from corrupt. After the fix, all seven genuinely enter `ring::aead`:

```
wrong-key            -> "crypto: aead open failed"
modified-ciphertext  -> "crypto: aead open failed"
modified-tag         -> "crypto: aead open failed"
modified-nonce       -> "crypto: aead open failed"
wrong-aad            -> "crypto: aead open failed"
missing-ciphertext   -> "crypto: aead open failed"
short-nonce          -> "crypto: aead open failed"

distinct messages across all 7 tamper cases: 1
```

### Mutation test — the evidence that the tests actually constrain the code

Green tests alone do not show which property is doing the work, so three deliberate regressions were injected into the FIXED module and the suite re-run. Each was caught:

```
=== BASELINE (unmutated) ===
Tests:       85 passed, 85 total

=== M1: leak the nonce VALUE in the open-failure message ===
Tests:       2 failed, 83 passed, 85 total      <- CAUGHT

=== M2: restore a distinct 'booking: invalid nonce' (the pre-fix oracle shape) ===
Tests:       1 failed, 84 passed, 85 total      <- CAUGHT

=== M3: re-assert ciphertextLt is 32 B (THE ORIGINAL DEFECT) ===
Tests:       1 failed, 84 passed, 85 total      <- CAUGHT *only after* the new sweep test
=== RESTORED ===
Tests:       85 passed, 85 total
```

**M3 was NOT caught before the length-sweep test was added** — every pre-existing test passed a 32 B `ciphertext_lt`, the one length where the buggy guard happened to be satisfied, so the original defect survived a fully green run. That gap is now closed by the new sweep test. M2 is the recorded justification for collapsing all open-path failures into one message: a distinct nonce error is exactly the oracle the module exists to prevent.

### Why two assertions were corrected rather than the code bent to match them

No test was weakened, skipped, or deleted. Two assertions encoded claims that are **false**, each disproved by measurement through the real module:

1. **`x25519PublicFromPrivate(pub) === pub`** claims the X25519 base-multiply is idempotent (`B(B(k)) == B(k)`). It is not: measured, `B(B(priv)) != B(priv)`. The test's real intent — cancelling does not retract the non-secret pubkey — is preserved and **strengthened**: the pubkey must still yield the *identical shared secret* through `x25519Agree` after `markDestroyed()`.
2. **Wrong provider keypair → `booking: provider pubkey mismatch`.** `openBookingPiiForProvider` builds its ctx *from* `providerLongterm.pubkey`, so that guard compares a value against itself and is **structurally unreachable** through this entry point. The security property holds by a different, verified mechanism — a foreign keypair derives a different `booking_key` and the AEAD refuses (measured: distinct keys, `"crypto: aead open failed"`). The test now asserts that generic refusal, and the mismatch guard is pinned on `deriveBookingKeyProviderSide`, where a hand-built ctx *can* carry a mismatched public.

### Static gates

```
$ cd apps/web && bunx eslint src/lib/crk/booking-leg.ts src/lib/crk/booking-leg.spec.ts
ESLINT_EXIT=0         (no output, 0 errors, 0 warnings)

$ cd apps/web && bunx tsc --noEmit -p tsconfig.json
BLOCKED — DENIED by the operator permission layer. NOT RETRIRED, NOT REPHASED, NOT ROUTED AROUND.

$ node scripts/gate-doc-integrity.mjs
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=237  PLACEHOLDER=1  UNDATED=0
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
GATE_EXIT=0
```

**`tsc --noEmit` DID NOT RUN in this pass and is therefore NOT claimed as green.** This is a real gap, and it is stated rather than papered over: jest transpiles through SWC, which does **not** type-check, so the 85/85 green run is **not** evidence of type-correctness. The AC's "TypeScript and lint are clean" box stays as it was and is not re-ticked on the strength of a jest run. Needs an operator grant or a run by frontend-testing.

---

## BLOCKER (SUPERSEDED — retained as the record of the earlier unrun state)


### `apps/parser` working-tree state at measurement time (stated before every size/property claim)

```
$ git diff --stat apps/parser
 apps/parser/Cargo.toml    |  2 +-
 apps/parser/src/crypto.rs | 84 +++++++++++++++++++++++++++++++++++++----------
 2 files changed, 68 insertions(+), 18 deletions(-)

$ git status --short apps/parser
 M apps/parser/Cargo.toml
 M apps/parser/src/crypto.rs
?? apps/parser/Cargo.lock
?? apps/parser/examples/
```

**This dirty state belongs to another live lane and was NOT touched, staged, or reverted by this slice.** It matters because it moves the crypto-only size baseline: `apps/parser/Cargo.toml` has `default = ["parser"]` flipped to `default = ["crypto"]`, so a build taken on this tree is NOT comparable to the committed-`8e7c422` baseline. Accordingly **no byte figure is asserted as a pinned number anywhere in this ticket.** The PM lane measured 107,559 B vs 123,089 B on this dirty tree; TKT-125's 2026-09-26 rows quote 579,878 B vs 861,882 B from a different build profile. Both are recorded here as observations, neither is the pin. What IS asserted is the PROPERTY, below.

### Exclusion proof — crypto-only WASM is parser-free (PROPERTY, not bytes)

The artifacts were NOT rebuilt by this slice (rebuild is not needed to prove the property, and rebuilding on the dirty `Cargo.toml` above would have contaminated another lane's baseline).

```
$ for m in 'safety: input rejected' 'REDACTED_EMAIL' 'blocked'; do
    echo "  marker '$m' -> hits: $(grep -c -a -F "$m" apps/parser/pkg-crypto-node/parser_bg.wasm)"
  done
  marker 'safety: input rejected' -> hits: 0
  marker 'REDACTED_EMAIL' -> hits: 0
  marker 'blocked' -> hits: 0

$ grep -o 'export function crypto_[a-z0-9_]*' apps/parser/pkg-crypto-node/parser.d.ts
crypto_aead_open
crypto_aead_seal
crypto_hkdf_sha256
crypto_random_32
crypto_x25519_agree
crypto_x25519_public_from_private
  → exactly 6 crypto_* exports;  grep -c 'Model' → 0

# CONTRAST — the same greps against the FULL parser build, so the zeros are meaningful:
  marker 'safety: input rejected' in full build -> hits: 1
  marker 'REDACTED_EMAIL' in full build         -> hits: 1
  Model symbols in full pkg .d.ts                -> 8
```

0 parser markers in the crypto-only `.wasm`, 0 `Model` symbols in its `.d.ts`, exactly the 6 `crypto_*` exports — and the contrast run proves the markers WOULD be found if present, so this is a real zero and not a grep that matches nothing.

### Server-boundary negative proof — repo-wide grep over `apps/core` and `apps/gateway`

Precise patterns (a secret VALUE, not the word):

```
A. plaintext private key (unwrapped scalar / PEM / hex secret)  -> 0 hits
B. any plaintext PII value on a server struct/field               -> 0 hits
C. any shared secret / derived booking key on a server path      -> 0 hits
D. any server-side unwrap/decrypt of L1 client key material       -> 0 hits
E. plaintext assigned into a wrapped_* BYTEA key column          -> 0 hits
$ grep -rInE '\b(privkey|private_key|shared_secret|booking_key|pii_plaintext)\b' apps/gateway | wc -l
0
```

**Disclosed: a loose first pass returned 2 hits and they are NOT violations — recorded so the loose count is not mistaken for a suppressed failure.** Both are in `apps/core/internal/seed/seed.go` and are the string literal `"wrapped-privkey"` (`:389`, the gofakeit lookup `kind` naming the `providers.wrapped_privkey` COLUMN) plus a comment at `:503` describing those columns. `lookupKeyBytes` (`:612`) generates 32 B of fake dev-seed bytes into the WRAPPED column; it is not an unwrapped privkey and not a client secret. This is why the AC's bar is asserted on patterns that match a secret VALUE rather than the word — a word-match would report the wrapped column's own name as a leak.

### No fallback path was introduced (grep, not assertion)

```
$ grep -rInE 'crypto\.subtle|createCipheriv|createHmac|createHash|x25519|X25519|hkdf|HKDF' apps/web/src --include='*.ts' --include='*.tsx' | grep -v 'src/lib/crk/' | wc -l
0
```

Zero JS crypto outside the `crk` boundary. Inside it, the only files naming a primitive are the WASM loader seam, `ceremony.ts`, this slice's module and its spec — all of which route through the `CryptoBackend` interface. `booking-leg.ts`'s sole arithmetic is one constant-time byte COMPARISON (`sameBytes`, XOR-accumulating), documented as a comparison so no reader mistakes it for a crypto path.

### One encoder, one derivation path

```
$ grep -c 'buildBookingKeyInfo' apps/web/src/lib/crk/booking-leg.ts
5
$ grep -rn 'u32be\|setUint32' apps/web/src/lib/
apps/web/src/lib/crk/ceremony.ts:176:/* TKT-181 P2 length-prefix rule: LP(x) = u32be(len(x)) || x */
apps/web/src/lib/crk/ceremony.ts:183:  new DataView(out.buffer).setUint32(0, bytes.length, false);
apps/web/src/lib/crk/booking-leg.ts:18: *   `LP(x) = u32be(len(x)) || x` (ADR-026:216). **No second length-prefix   ← a COMMENT, not a definition
```

Exactly ONE `setUint32` definition site, in `ceremony.ts`'s `lp()`. `booking-leg.ts` mentions the rule only in prose. The spec asserts this as a run, not a note: it reads the tree and requires the definition-site list to equal `['ceremony.ts']`, and separately requires `booking-leg.ts` to match neither `/setUint32/` nor `/DataView/`.

### TypeScript + lint (both green, real output)

```
$ cd apps/web && bunx tsc --noEmit -p tsconfig.json
TSC_EXIT=0            (no output)
$ cd apps/web && bunx eslint src/lib/crk/booking-leg.ts src/lib/crk/booking-leg.spec.ts
ESLINT_EXIT=0         (no output, 0 errors, 0 warnings)
```

### Doc-integrity gate (FINAL gate, read-only)

```
$ node scripts/gate-doc-integrity.mjs
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=237  PLACEHOLDER=1  UNDATED=0
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
GATE_EXIT=0
```

`HISTORICAL-DISCLOSED=237` is the pre-existing class `L6/C11c` finding the PM lane disclosed at cut time (this file and `TKT-125a` carry a `Priority:` line that README's grandfathering rule says a pre-200 ticket must not have). Reported only, never blocking, and NOT normalised — same disposition as at cut time.

### BLOCKER — the scoped jest suite did NOT run

**`npx nx run @csprng/web:test --testPathPatterns=src/lib/crk` was DENIED by the operator permission layer, twice. It did not run, and I did not retry it or reach the same outcome by another route.**

Consequence, stated plainly: **every AC whose pass bar is a test run is NOT ticked.** That includes the RFC 7748 §6.1 both-directions bar, the B1 re-prove, the ephemeral-distinctness bar, the raw-DH-as-key bar, the tamper-matrix bar, the nonce-freshness bar, the `ciphertext_lt` retention bar, the cancel-marker bar, and the "scoped suite green" gate itself. What the greps above prove is real and is cited as such; what they cannot substitute for is an executed assertion.

The suite is written and is the work product: `apps/web/src/lib/crk/booking-leg.spec.ts` (every vector byte-equal through the real module via `apps/parser/pkg-crypto-node`, no JS reimplementation — the pinned RFC 7748 §6.1 keys/shared secret and pinned B1 output `c890b221…ffd422` are transcribed from ADR-026/TKT-181 and must be green-run, never trusted on transcription). It has NOT been executed. `tsc --noEmit` covering it is a type check, not a test run, and is not offered as one.

### ACs deliberately left UNticked, with the reason

Not ticked: every AC whose pass bar is an executed test — RFC 7748 §6.1 both directions; the B1 re-prove; ephemeral distinctness; non-contributory rejection; raw-DH-as-key; booking-label separation; AES-GCM round-trip + length; fresh nonce per wrap; the tamper matrix; `ciphertext_lt` retention; cancel-marker; the scoped-suite gate; and the non-author vector acceptance. Reason: the suite did not run (BLOCKER above). Written-and-unticked is the honest state; a green box here would be the `:227` green-check theater this ticket's own lineage rejects.

Left unticked by DESIGN, not by omission: **"The pinned vectors have a non-author acceptor"** — this lane authored the vectors' consumers, and an author is never the acceptor (security, or another non-author, must record the verdict in `## Audit`). Also unticked and unchanged from cut time: the parent's "Provider can decrypt PII…" AC is not this slice's box and cannot be ticked by it (no verify-before-DH mechanism exists — see Risks).

**Cut-time verification performed 2026-10-06 (PM lane, read-only):**

- Read the primitive surface rather than trusting a pointer: `apps/parser/src/crypto.rs` exports `crypto_random_32` (:199), `crypto_x25519_public_from_private` (:207), `crypto_x25519_agree` (:216) with the `was_contributory()` rejection at :125, `crypto_hkdf_sha256` (:224), `crypto_aead_seal` (:232), `crypto_aead_open` (:244), and the single generic `OPEN_ERR` at :82 threaded through :182-188.
- Confirmed the loader seam this slice extends: `apps/web/src/lib/crk/wasm-crypto.ts` `CryptoBackend` at :23-40, `loadCryptoBackend()` at :102, injectable importer at :133, and the six-function crypto pkg surface.
- Confirmed the exclusion-proof baseline **by measurement, not by quotation**: `apps/parser/pkg-crypto-node/parser_bg.wasm` is 107,559 B vs `apps/parser/pkg/parser_bg.wasm` at 123,089 B; the crypto-only `.wasm` returns 0 hits for `safety: input rejected`, `REDACTED_EMAIL`, and the `blocked` parser marker; `parser.d.ts` in the crypto pkg has 0 `Model` symbols and 6 `crypto_*` exports. The 2026-09-26 decision rows record a DIFFERENT pair (579,878 B vs 861,882 B) from a different build profile, so this ticket asserts the PROPERTY, not those byte figures.
- Confirmed the existing spec surface: `apps/web/src/lib/crk/wasm-crypto.vectors.spec.ts` already asserts RFC 7748 §6.1 both directions (:99-128), the HKDF TC1-prefix-32 case (:130-142), R1/R2/R3/B1 (:144-210), W1/A1/W2 (:212-352), the tamper matrix (:353-402), N1/N1b negatives (:403-446), and R5/W3 (:457-640). **Correction to the first draft of this ticket: B1 is NOT new vector work — `:195-209` already asserts the booking-leg output byte-equal, and `buildBookingKeyInfo` is already exported at `apps/web/src/lib/crk/ceremony.ts:325-339` with the pub sort and the five `lp()` fields.** So the genuinely new work here is the provider/ephemeral keypair lifecycle, the two-directional DH wiring, the `ciphertext_ephemeral` seal/open, the cancel-destruction marker, and the server-boundary proof — NOT the HKDF construction, which is pinned, implemented, and green.
- Confirmed the blocker citations as they stand today: `apps/web/src/lib/crk/ceremony.ts:443-447` (`deriveRootKekFromOpaqueExport` throws) and `:470-472` (`crkCeremonyBlockers` returns the rootKEK blocker).
- Confirmed the pin citations in ADR-026: registry row 4 with vector B1 at :217, the `LP()` rule at :216, raw-DH-never-a-key at :112, the nonce rule at :116, the KDF/AEAD/DH/CSPRNG finals at :209-214, row 7's unpinned label and token at :427, the ratchet deferrals at :454 and :474, and ADR-017:45.
- Ran the doc-integrity gate before cutting: `node scripts/gate-doc-integrity.mjs` → exit 0, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=235 PLACEHOLDER=1 UNDATED=0`.
- **Disclosed finding from this file, not fixed:** the post-cut gate reports `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=237` (up from 235) at exit 0. Both new findings are class `L6/C11c` on this file and its sibling `TKT-125a`: "pre-200 ticket carries `- **Priority:** P4`, which README.md's Grandfathering rule says it MUST NOT have — REPORTED, NEVER FIXED". **Not a regression, and not normalised:** the class is `report-only` by the gate's own design and never blocks. The cause is structural — a lettered child of a pre-200 parent inherits a numeric NNN, so the gate reads `125b` as pre-200 while the 2026-10-03 priority directive requires a `Priority:` line on every ticket cut from that date forward. **The identical finding already stands on `TKT-103a`/`b`/`c`, `TKT-174a`/`b`/`c`, and `TKT-188a`/`b`/`c`/`d`**, so these two slices follow existing precedent. Resolving it needs a corpus ruling on whether lettered children inherit the parent's grandfathering — the user's or PM lane's call, not a cutting lane's, and certainly not resolved by dropping a required header field.

### TESTING PASS: frontend-testing, 2026-10-06 — the scoped suite re-run independently, `tsc --noEmit` run, and the parser test proven at HEAD

The fix pass's `85/85` was recorded, not re-run by a second party. This section is that second party's independent run, plus the two gates the fix pass could not take. Nothing above is edited; this is appended. Three ACs moved from unticked to ticked on the strength of the outputs below (`:107`, `:132`, `:135`), and `:134` is deliberately left for `security`.

**1. Scoped suite — GREEN, independently re-run, NOT skipped.**

```
$ cd apps/web && bunx jest src/lib/crk

Test Suites: 3 passed, 3 total
Tests:       85 passed, 85 total
Snapshots:   0 total
Time:        0.881 s, estimated 1 s
Ran all test suites matching src/lib/crk.
JEST_EXIT=0
```

The recorded `85 passed / 3 suites` reproduces exactly. **A skipped suite is reported here as a failure and there is none**: `3 passed, 3 total` with 0 pending, and the run loads the real crypto-only build from `apps/parser/pkg-crypto-node/`. (A separate `-t 'non-contributory'` focused run reports `39 skipped`, but those are the jest **name filter** excluding 39 unrelated tests, not artifact skips — the unfiltered authoritative run above is `85 passed, 85 total`, 0 skipped.)

**2. `tsc --noEmit` — the AC denied twice, now run, exit 0.**

```
$ cd apps/web && npx tsc --noEmit ; echo "TSC_EXIT=$?"
TSC_EXIT=0
npm warn Unknown project config "package-manager". This will stop working in the next major version of npm. See `npm help npmrc` for supported config options.
```

**Zero type errors.** The one output line is an **npm** config warning read out of the untracked `.npmrc` (another lane's file), not a `tsc` diagnostic. The attribution problem anticipated for this run did not arise: `tsc` exits 0 for the **whole** program, so there is no foreign-file error to attribute, and nothing in the four other lanes' dirty `apps/web` paths surfaced. **`booking-leg.ts` is inside the program and is type-clean.**

Two disclosures recorded rather than papered over:

- **`booking-leg.spec.ts` is NOT type-checked by anything.** `apps/web/tsconfig.json` excludes it:

```
$ cd apps/web && npx tsc --noEmit --listFiles | grep 'src/lib/crk'
/…/apps/web/src/lib/crk/wasm-crypto.ts
/…/apps/web/src/lib/crk/handoff.ts
/…/apps/web/src/lib/crk/ceremony.ts
/…/apps/web/src/lib/crk/booking-leg.ts
/…/apps/web/src/lib/crk/crypto-wasm.d.ts
   → 5 files; booking-leg.spec.ts is ABSENT
```

`tsconfig.json` `exclude` lists `"src/**/*.spec.ts"`, so the spec reaches the run through eslint and through jest's SWC transpile — and **SWC does not type-check**. The AC's literal bar ("`tsc --noEmit` exits 0 with no output") is met, but the honest reading is narrower than "the slice is type-checked": the *implementation* is type-checked, the *spec* is not type-checked by any tool in this repo's current configuration. Recorded as a gap for the frontend lead; not fixed here (wiring a spec-including tsconfig is a config decision outside this lane's slice, and it would change the type-check surface for every other spec in `apps/web`).

**3. eslint — GREEN.**

```
$ cd apps/web && npx eslint src/lib/crk/booking-leg.ts src/lib/crk/booking-leg.spec.ts ; echo "ESLINT_EXIT=$?"
ESLINT_EXIT=0
```

No output other than the same npm warn: 0 errors, 0 warnings. This also covers `booking-leg.spec.ts`, the file `tsc` skips.

**4. Non-contributory rejection (`:107`) — second half proven at HEAD, in a pristine worktree, NOT in the shared dirty tree.**

`apps/parser` carries another live lane's uncommitted `Cargo.toml` feature flip and ~84 lines of `crypto.rs`, so a shared-tree run would be evidence about the working tree rather than about HEAD. A detached worktree was used instead and removed afterwards:

```
$ git worktree add /tmp/opencode/tkt125b-parser f690cc1b
Preparing worktree (detached HEAD f690cc1b)
HEAD is now at f690cc1b fix(crk): correct booking-leg length guards

$ cd /tmp/opencode/tkt125b-parser/apps/parser && cargo test -p parser --no-default-features --features crypto
    Finished `test` profile [unoptimized + debuginfo] target(s) in 44.57s
     Running unittests src/lib.rs (/tmp/opencode/tkt125b-parser/target/debug/deps/parser-c3bf84c3f0c72940)

running 8 tests
test crypto::tests::aead_round_trip ... ok
test crypto::tests::aead_tamper_rejected_generically ... ok
test crypto::tests::rfc5869_tc1_prefix32 ... ok
test crypto::tests::hkdf_info_binds_purpose ... ok
test crypto::tests::random_32_shape_and_freshness ... ok
test crypto::tests::x25519_identity_peer_rejected ... ok
test crypto::tests::x25519_round_trip_and_guards ... ok
test crypto::tests::rfc7748_section6_1_vectors ... ok

test result: ok. 8 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out; finished in 0.00s
```

**This is PRISTINE-HEAD evidence, not dirty-tree evidence**, and the claim is checkable rather than asserted: `git diff --stat f690cc1b HEAD -- apps/parser/` is **empty** and `git show HEAD:apps/parser/src/crypto.rs | diff -q - <worktree copy>` reports **IDENTICAL**, so the crate compiled and tested above is `HEAD`'s crate, byte-for-byte, with none of the other lane's uncommitted edits in it. `--no-default-features --features crypto` resolves against `HEAD`'s `Cargo.toml` (`default = ["parser"]`, `crypto = ["dep:ring", "dep:x25519-dalek"]`), i.e. the crypto feature exists at HEAD and the parser pipeline was compiled out. `crypto::tests::x25519_identity_peer_rejected ... ok` is the bar's named requirement, green.

**Citation defect found (citation only, behaviour is green).** The AC's bar cites `crypto.rs:125` (the `was_contributory()` check) and `crypto.rs:467` (the test). Those numbers are **working-tree** numbers:

```
                       was_contributory()   fn x25519_identity_peer_rejected   file length
HEAD (f690cc1b)                  :128                            :417              421
WORKING TREE                     :125                            :467              471
```

The +3 / +50 offsets are the other lane's uncommitted `crypto.rs` diff sitting between HEAD and the tree. So `:125`/`:467` resolve only while that uncommitted diff is applied, and would misdirect a reader checking out the commit. **Not a functional defect** — the check is at `:128` and the test at `:417` at HEAD, and the test passes there. Not corrected in this lane (rewording AC prose is outside this lane's declared slice, which is additive rows and box ticks only); routed to the parser lane that owns the uncommitted diff, since the fix belongs with whoever owns those lines.

The first half of the same bar was re-run rather than assumed:

```
$ cd apps/web && bunx jest src/lib/crk/booking-leg.spec.ts -t 'non-contributory' --verbose
Test Suites: 1 passed, 1 total
Tests:       39 skipped, 2 passed, 41 total
```

2 passed — the raw module returns an error carrying no hex leak, and `deriveBookingKeyConsumerSide` collapses it to exactly `booking: agreement failed`. Both halves green ⇒ `:107` ticked.

**5. No drift (`:135`) — the bar holds on BOTH commits.**

```
$ git show --stat f690cc1b | tail -5
 apps/web/src/lib/crk/booking-leg.spec.ts        | 177 ++++++++++++++++++++++--
 apps/web/src/lib/crk/booking-leg.ts             | 136 +++++++++++++++---
 docs/tickets/TKT-125b-l1-booking-dhke-crypto.md | 166 +++++++++++++++++++++--
 3 files changed, 439 insertions(+), 40 deletions(-)

$ git show --stat cd7690c6 | tail -5
 apps/web/src/lib/crk/booking-leg.spec.ts        | 875 ++++++++++++++++++++++++
 apps/web/src/lib/crk/booking-leg.ts             | 729 ++++++++++++++++++++++
 docs/tickets/TKT-125b-l1-booking-dhke-crypto.md | 284 ++++++++
 3 files changed, 1888 insertions(+)
```

Three files each, and nothing else. Reported beyond the bar, all negative: **the WASM artifact directory was NOT rebuilt by either commit** — `apps/parser/pkg-crypto-node/` appears in neither stat, so the "artifact directory if rebuilt" allowance was never used; neither commit touches `apps/parser`, `apps/core`, `apps/gateway`, or any `docs/` path other than this ticket; and `git status --porcelain -- apps/web/src/lib/crk/ docs/tickets/TKT-125b-*.md` is **empty**, so the committed state is also the current working-tree state for the slice's own files. `:135` ticked.

**6. Doc-integrity gate (FINAL gate, read-only) — exit 0, and proven to write nothing.**

```
$ node scripts/gate-doc-integrity.mjs ; echo "GATE_EXIT=$?"
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=237  PLACEHOLDER=1  UNDATED=0
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
GATE_EXIT=0
```

Matches the expected baseline exactly (`237` is the pre-existing `L6/C11c` lettered-child/priority finding disclosed at cut time — report-only, never blocking, **not normalised**). Run twice, because three other lanes were appending to `docs/sessions/2026-10-06.md` concurrently: both runs exit 0 with identical TOTALS, and no transient finding appeared. Read-only was proved rather than assumed — a recursive sha256 manifest over every `docs/**/*.md` was taken before and after the second run:

```
before  981c622af73441f5afb8aa2239d13104f7031dbabd7601734220a5e2b0edb48f  -
after   981c622af73441f5afb8aa2239d13104f7031dbabd7601734220a5e2b0edb48f  -
PROOF: gate wrote NOTHING under docs/ (identical digest)
```

### Per-AC outcome of this testing pass

| AC | Subject | Outcome | Basis |
| --- | ------- | ------- | ----- |
| `:107` | Non-contributory peer publics rejected | **TICKED** | jest 2/2 focused cases + pristine-HEAD `cargo test` `8 passed; 0 failed` incl. `x25519_identity_peer_rejected` |
| `:131` | Scoped suite green, not skipped | already `[x]`, **re-confirmed** | `3 passed, 3 total` / `85 passed, 85 total`, `JEST_EXIT=0`, 0 skipped |
| `:132` | TypeScript and lint clean | **TICKED** | `TSC_EXIT=0` (zero diagnostics tree-wide), `ESLINT_EXIT=0`; spec excluded from `tsc` by tsconfig — disclosed |
| `:133` | No fallback path introduced | already `[x]`, untouched | outside this lane's scope; the prior pass's grep evidence stands |
| `:134` | Non-author vector acceptance | **LEFT UNTICKED — not this lane's** | `security` records its verdict; this lane authored no vectors and must never be its own acceptor |
| `:135` | No drift outside this ticket's files | **TICKED** | `git show --stat` on both commits: 3 files each, all inside the allowed set |

## Security addendum (2026-10-06, non-author acceptor)

### Task-1 suite output (verbatim, this lane, real `apps/parser/pkg-crypto-node/` build)

```
$ cd apps/web && bunx jest src/lib/crk
Test Suites: 3 passed, 3 total
Tests:       85 passed, 85 total
Snapshots:   0 total
Time:        0.853 s, estimated 1 s
Ran all test suites matching src/lib/crk.
```

0 pending, 0 skipped — a skipped suite would be a FAIL, and there is none. The only documented `-t` name-filter skip case is the focused `non-contributory` run (`39 skipped, 2 passed`), which is a jest filter, not an artifact skip.

### Pin-trace table (each accepted pin → owning document line → enforcing test)

| Pin | Accepted source | Enforced by |
| --- | --- | --- |
| X25519 = RFC 7748 §6.1, BOTH directions, through the real WASM module | `apps/parser/src/crypto.rs` (`crypto_x25519_agree`); module test `rfc7748_section6_1_vectors` | `wasm-crypto.vectors.spec.ts:99-128`, `booking-leg.spec.ts:144-183` |
| B1 `booking_key` = `c890b221…ffd422` | ADR-026:218 (registry row 4 vectors) **and** TKT-181:90 — the three copies (ADR, TKT-181, spec) agree byte-for-byte; no divergence found | `wasm-crypto.vectors.spec.ts:207`, `booking-leg.spec.ts:246,423` |
| HKDF-SHA256, L=32, pinned salt, `LP()` info, lexicographic pub sort | ADR-026:216 (`LP(x) = u32be(len(x)) || x`), :217 (row 4 info tuple) | `booking-leg.spec.ts` B1 re-prove + encoding self-check (`:321,332,347`) |
| Exactly ONE length-prefix implementation in `apps/web/src/lib/` | — | grep `u32be`/`setUint32` → single definition `ceremony.ts:183`; spec asserts the same (`:321-347`) |
| AES-256-GCM, 128-bit tag, 96-bit fresh CSPRNG nonce per wrap | ADR-026:210, :116 | `booking-leg.spec.ts:480-508` (freshness, distinctness, 40/40 distinct nonces) |
| Tamper matrix → ONE generic error, full-set message comparison | ADR-026:210 generic-failure clause | `booking-leg.spec.ts:512-598` (7 cases, `messages.size === 1`) |
| Raw DH never an AES key | ADR-026:112 | `booking-leg.spec.ts:351-394` (refusal + raw-DH-sealed ct fails round-trip) |
| Non-contributory peer publics rejected | `crypto.rs:125` `was_contributory()` (working-tree cite; `:128` at HEAD) | first-half: `booking-leg.spec.ts:202-233`; module side: `cargo test` 8/8 at `f690cc1b` (frontend-testing, pristine worktree) |
| Open failures indistinguishable (no wrong-key vs corrupt vs missing oracle) | ADR-026:210 | `booking-leg.spec.ts:604-631` (module boundary, `seen.size === 1`, `/^crypto: aead open failed$/`) |

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-06 | project-manager | Cut (author/cutter) | Cut from TEMPLATE.md against the parent's BUILD-READINESS VERDICT row and registry row 4's pinned `booking_key` tuple; primitive surface and exclusion proof measured at cut time (see `## Verification`). frontend-dev implements, frontend-testing runs the suite, security accepts the vectors (non-author), devops-qa runs doc integrity, frontend-lead closes — all pending |
| 2026-10-06 | frontend-dev | Implementation (this lane) | New files, no other file touched: `apps/web/src/lib/crk/booking-leg.ts` (keypair lifecycle, two-directional DH routed through the EXISTING `buildBookingKeyInfo`, `ciphertext_ephemeral` seal/open, `ciphertext_lt` retention, cancel→destroy marking, provider-privkey wrap as a NAMED REFUSAL) + `apps/web/src/lib/crk/booking-leg.spec.ts` (all vectors byte-equal through the real module; NOT executed — see BLOCKER). Reused rather than rebuilt: `buildBookingKeyInfo`, `lp`, `freshNonce12`, `bytesToBase64`, `sortPubs` via `ceremony.ts`; zero new LP encoder. `apps/parser` untouched — another lane's dirty state left exactly as found |
| 2026-10-06 | frontend-dev | Static gates: `cd apps/web && bunx tsc --noEmit` + `bunx eslint src/lib/crk/booking-leg.ts src/lib/crk/booking-leg.spec.ts` | **GREEN** — `TSC_EXIT=0` (no output), `ESLINT_EXIT=0` (0 errors, 0 warnings). Pasted in `## Verification` |
| 2026-10-06 | frontend-dev | **BLOCKER — scoped suite never ran** | `npx nx run @csprng/web:test --testPathPatterns=src/lib/crk` was DENIED by the operator permission layer, TWICE. Not retried, not routed around. **Consequence: every AC whose pass bar is an executed test is left UNticked** and this lane cannot self-certify the vectors. Needs an operator grant or a run by the frontend-testing lane. `tsc` covering the spec is a type check, not a run, and is not offered as one |
| — | frontend-testing | Scoped suite + coverage: `npx nx run @csprng/web:test --testPathPatterns=src/lib/crk`, `npx tsc --noEmit`, eslint | pending — the suite is WRITTEN but UNRUN (see the frontend-dev blocker row); `tsc`/eslint already green above |
| — | security | QA gate: non-author acceptance of each pinned vector + the tamper matrix and the zero-hit grep | pending — **the vectors have NOT been green-run, so there is nothing to accept yet.** The zero-hit server grep IS evidenced (see `## Verification`) and awaits only confirmation; the vector/tamper acceptances are blocked behind the unrun suite. This lane authored the vectors' consumers, so it can never be the acceptor |
| 2026-10-06 | frontend-dev (run in-lane; devops-qa to re-confirm at close) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | **exit 0** — `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=237 PLACEHOLDER=1 UNDATED=0`, `VERDICT: PASS`. 237 is the pre-existing `L6/C11c` lettered-child/priority finding disclosed at cut time; reported only, never blocking, not normalised |
| 2026-10-06 | frontend-dev (fix pass) | **Scoped suite GREEN-run + length-guard defect fixed** | **85/85 passing** (`bunx jest src/lib/crk`: `Test Suites: 3 passed, 3 total` / `Tests: 85 passed, 85 total`) through the REAL WASM module — the suite the prior pass could not run. Fixed the root cause: one `assertKey32` hardcoding `!== 32` applied to three non-key values (a 12 B AEAD nonce ×2 — one of which contradicted the correct `!== 12` check on the very next line — and an AEAD ciphertext of length `plaintext + 16`), plus the check ORDER that let a malformed `dhSalt` surface as an agreement failure. **Found and disclosed beyond the reported symptom: the tamper matrix was passing VACUOUSLY** — all 7 cases died at the bad nonce guard, so zero reached the crypto boundary; all 7 now genuinely enter `ring::aead` and collapse to 1 distinct message. Evidence is a 3-mutation test, all caught (M3 — re-introducing the ORIGINAL defect — was *not* caught until a new `ciphertext_lt` length-sweep test was added, which is why that test exists). Two assertions that asserted mathematically FALSE claims were corrected, not weakened; no test deleted, skipped, or loosened. Ticked 12 ACs backed by the executed run; **UN-ticked the TS/lint AC** (eslint green; `tsc --noEmit` DENIED by the permission layer, not retried, and the prior tick was earned against pre-fix code) |
| — | frontend-lead | Close verdict + commits | pending |
| 2026-10-06 | frontend-testing | **Scoped suite, INDEPENDENT re-run: `cd apps/web && bunx jest src/lib/crk`** | **GREEN, not skipped** — `Test Suites: 3 passed, 3 total`, `Tests: 85 passed, 85 total`, `Snapshots: 0 total`, `JEST_EXIT=0`. The fix pass's recorded 85/85 **reproduces exactly** on a second-party run through the real `apps/parser/pkg-crypto-node/` build. A skipped suite is a failure by the AC's own rule and there is none: 3/3 suites, 0 pending. AC **`:131` left `[x]` and RE-CONFIRMED** (not re-ticked). The `39 skipped` visible in the focused `-t 'non-contributory'` run is the jest NAME FILTER excluding 39 unrelated tests, not an artifact skip — recorded so it can never be misread as one. Own ACs ticked this row: none. Output pasted in `## Verification` §1 |
| 2026-10-06 | frontend-testing | **`tsc --noEmit` + eslint — the two gates the fix pass could not take** | **BOTH GREEN** — `cd apps/web && npx tsc --noEmit` → `TSC_EXIT=0` with **zero type diagnostics tree-wide**; `npx eslint src/lib/crk/booking-leg.ts src/lib/crk/booking-leg.spec.ts` → `ESLINT_EXIT=0`, 0 errors 0 warnings. The `tsc` command had been DENIED twice by the permission layer and the prior tick rested on a pre-fix run; it is now earned against the fixed code by execution. **The anticipated attribution problem did not arise** — an exit 0 over the whole program means there were NO foreign-file errors to attribute, including none from the four other lanes' dirty `apps/web` paths, so the "foreign dirt" branch was never reached. Disclosed, non-blocking: the single output line is an **npm** `package-manager` config warning from the untracked `.npmrc`, not a `tsc` diagnostic; and **`booking-leg.spec.ts` is not in the `tsc` program at all** — `tsconfig.json` `exclude` lists `src/**/*.spec.ts`, proven by `tsc --noEmit --listFiles \| grep src/lib/crk` returning 5 files without it — so the spec is covered by eslint + the executed jest run (SWC does not type-check) and by NO type-checker. **AC `:132` TICKED** on the literal bar, with the narrower honest reading recorded. Owning lane for the config gap: `frontend-lead` (a spec-inclusive tsconfig would change the type-check surface for every spec in `apps/web`, so it is a lead decision, not a testing-lane fix) |
| 2026-10-06 | frontend-testing | **AC `:107` second half: `crypto.rs`'s own `cargo test`, run at HEAD in a DETACHED WORKTREE** | **GREEN — PRISTINE-HEAD evidence, NOT dirty-tree evidence.** `git worktree add /tmp/opencode/tkt125b-parser f690cc1b` then `cargo test -p parser --no-default-features --features crypto` → `running 8 tests`, `test result: ok. 8 passed; 0 failed; 0 ignored; 0 measured; 0 filtered out`, incl. `test crypto::tests::x25519_identity_peer_rejected ... ok`. Chose a worktree over the shared tree precisely because `apps/parser` is dirty with another lane's uncommitted work (`Cargo.toml` +84 lines of `crypto.rs`), which would have made the run evidence about the working tree rather than HEAD. Pristine-ness is checkable, not asserted: `git diff --stat f690cc1b HEAD -- apps/parser/` is EMPTY and the worktree's `crypto.rs` is IDENTICAL to `git show HEAD:apps/parser/src/crypto.rs`. First half of the bar re-run and confirmed rather than assumed: 2/2 focused cases pass (no hex leak; collapses to `booking: agreement failed`). Worktree removed. **AC `:107` TICKED.** **One defect found and recorded, NOT fixed (citation only, behaviour green):** the AC's bar cites `crypto.rs:125` and `:467`, which are **working-tree** line numbers — at `f690cc1b`/HEAD they are `:128` and `:417` (421 lines at HEAD vs 471 in the tree; the other lane's uncommitted diff sits between them). The property and the test both exist and pass at HEAD. **Owning lane: the parser lane owning that uncommitted `crypto.rs` diff** — the correction belongs with whoever owns those lines, and AC-prose rewording is outside this lane's additive-rows-and-box-ticks slice |
| 2026-10-06 | frontend-testing | **AC `:135` no-drift: `git show --stat f690cc1b` and `git show --stat cd7690c6`** | **BAR HOLDS on both commits.** `f690cc1b` → 3 files (`booking-leg.spec.ts` +177, `booking-leg.ts` +136, this ticket +166; `3 files changed, 439 insertions(+), 40 deletions(-)`); `cd7690c6` → the same 3 files (+875, +729, +284; `3 files changed, 1888 insertions(+)`). Nothing outside the allowed set on either. Reported beyond the bar, all negative: the **WASM artifact directory was NOT rebuilt by either commit** (`apps/parser/pkg-crypto-node/` in neither stat, so the "if rebuilt" allowance was never used), neither commit touches `apps/parser`/`apps/core`/`apps/gateway` or any `docs/` path but this ticket, and `git status --porcelain -- apps/web/src/lib/crk/ docs/tickets/TKT-125b-*.md` is EMPTY so committed state == working-tree state for the slice's own files. **AC `:135` TICKED** |
| 2026-10-06 | frontend-testing | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs`** | **exit 0** — `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=237 PLACEHOLDER=1 UNDATED=0`, `VERDICT: PASS`. Exactly the expected baseline; `237` remains the pre-existing report-only `L6/C11c` lettered-child/priority finding, **not normalised**. Run TWICE because three other lanes were appending to `docs/sessions/2026-10-06.md` concurrently: both runs exit 0 with identical TOTALS and **no transient finding appeared** — so nothing on that file was mine, and nothing in it was edited to make the gate happy. **Read-only proved rather than assumed:** a recursive sha256 manifest over every `docs/**/*.md` is byte-identical before and after (`981c622a…edb48f` both times). Own ACs ticked: none |
| 2026-10-06 | frontend-testing | **Per-AC disposition of this testing pass** | **TICKED (3):** `:107` (both halves green, second half pristine-HEAD), `:132` (`TSC_EXIT=0` + `ESLINT_EXIT=0`), `:135` (no drift on either commit). **LEFT UNTICKED (1) — `:134`, non-author vector acceptance: NOT this lane's box and deliberately not touched.** Its blocker is `security`'s dated verdict; this lane ran gates and authored no vectors, and an author-run is never its own acceptor. **RE-CONFIRMED, unchanged (2):** `:131` (suite green, not skipped), `:133` (no fallback path — outside this lane's scope; the prior pass's grep evidence stands). **NO AC was un-ticked by this lane** — nothing regressed |
| 2026-10-06 | security | **Non-author acceptance of the pinned vectors (`:134`) — ACCEPTED** | **Suite re-run by this lane through the REAL WASM module**: `cd apps/web && bunx jest src/lib/crk` → `Test Suites: 3 passed, 3 total` / `Tests: 85 passed, 85 total` / `Snapshots: 0 total`, `JEST_EXIT=0`, 0 pending — not skipped. Pin-by-pin acceptance: (1) X25519 byte-equal to RFC 7748 §6.1 §6 both directions through `apps/parser/pkg-crypto-node/` — `wasm-crypto.vectors.spec.ts:99-128` + `booking-leg.spec.ts:144ff`. (2) B1 `booking_key` byte-equal in THREE copies that AGREE — ADR-026:218 vector line, TKT-181:90, spec `wasm-crypto.vectors.spec.ts:207` + `booking-leg.spec.ts:246,423`. (3) HKDF-SHA256 L=32, pinned salt, `info` = `LP(booking_id) || LP(pub_sorted[0]) || LP(pub_sorted[1]) || LP("csprng-booking-key-v1") || LP("v1")` under ADR-026:216 `LP(x) = u32be(len(x)) || x`; exactly ONE `setUint32` definition site: `ceremony.ts:183` (grep of `apps/web/src/lib/` for `u32be`/`setUint32` shows only that definition + comments + a spec self-check at `booking-leg.spec.ts:321,347`). (4) AES-256-GCM, 128-bit tag, 96-bit nonce: nonce-freshness tests exist and pass — two seals, same plaintext → different nonce AND different ct (`booking-leg.spec.ts:480`), 40 wraps → 40 distinct 12 B nonces, never a counter/timestamp/plaintext (`:495-508`). (5) Tamper matrix: all 7 cases collapse to ONE message, asserted on the full `Set` of messages, not five `toThrow()`s (`:512-598`; 1 distinct message). (6) Raw DH never a key — refusal of raw-32B-DH into the seal path, hand-rolled `{bytes}` rejected, and a ciphertext sealed under raw DH does not open under the derived key (`:351-394`). (7) Non-contributory peers rejected — first-half client assertions (`:202ff`, no hex leak, collapses to `booking: agreement failed`) + module-side `cargo test` 8 passed incl. `x25519_identity_peer_rejected`, run by frontend-testing at `f690cc1b` in a detached worktree with diff-proof of pristine-ness (`git diff --stat f690cc1b HEAD -- apps/parser/` empty) — cited, not re-run. (8) Negative proof: module boundary returns ONE generic `crypto: aead open failed` across wrong-key / flipped-ct / wrong-AAD / 16 B key — no wrong-key-vs-corrupt-vs-missing distinguishability (`:604-631`; wrapper level `:598`). **No pin mismatch found; nothing left unticked by me.** |
| 2026-10-06 | frontend-lead | Close verdict + commits | **DONE — closed by frontend-lead.** All ACs ticked on executed evidence; the original `cd7690c6` never ran its suite and its one functional defect was fixed in `f690cc1b`; gates — `bunx jest src/lib/crk` 85/85 real WASM (twice, by frontend-testing and re-run by security), `tsc --noEmit` exit 0 tree-wide, eslint exit 0, parser `cargo test` 8/8 in a pristine detached worktree, doc-integrity exit 0, no-drift clean; **commit SHAs**: `cd7690c6` (superseded), `f690cc1b` (fix), `c672cd71` (gates), `d9a15a2` (acceptance). The two disclosed non-goals (verify-before-DH mechanism, bounded-FS provider side) remain as recorded risks, not ACs. `Status` flipped open → done and the README index cell flipped in the same commit |

## Risks / open questions

- **Provider-side DH ships with no verify-before-DH step.** That is a real, named gap, not an oversight: the mechanism is an undecided security choice the parent parked, and both candidate answers have costs (a `sign_kid`-mirror depends on `sign_kid` revocation, which is OPEN and owned by TKT-186). The parent's AC "Provider can decrypt PII with long-term privkey + ephemeral consumer pubkey" therefore CANNOT be ticked by this slice's close — the slice's close bar is the booking-leg construction and its proofs, and the AC that needs the mechanism stays unticked with its blocker named.
- **The forward-secrecy claim is bounded and the bound is not in this slice's gift.** The booking DHKE is ephemeral-consumer × provider LONG-TERM, and the provider privkey is escrow-wrapped server-side — so whoever unwraps it can decrypt every booking for that provider. The parent's ITEM 5 row names this as its principal crypto finding. This slice cannot fix it; it can only refuse to overstate it. Any summary of this slice's result should say "bounded FS, provider static side retained", not "forward secrecy".
- **TKT-125's WASM AC is un-closable as written and this slice does not inherit the fix.** The parent AC "WASM crypto module compiles for wasm32 + JS fallback" bundles a LANDED deliverable (the wasm32 module) with a DELIBERATELY UNBUILT one (the JS fallback), so no green close is reachable on that AC. This slice does not check that box and does not attempt to satisfy it; the split into two separately-ownable boxes is owed to the parent, and the parent now has two slices to attach the two halves to.
- **A byte-exact vector run is the only thing that catches a misread notation.** The parent's `0b`×32 sequence-vs-repeat trap (IKM `0b`×32 = `seq` from `0x0b`, NOT a `0x0b` repeat — while RFC 5869 TC1's `0b`×22 genuinely IS a repeat) is recorded precisely because it produced a loud failure the first time. Any new vector in this slice must be green-run, never transcribed on trust.
- **The booking-leg `info` ordering is a shared commitment with the provider's implementation.** Both sides must sort the two public keys identically (lexicographic, byte-wise) and apply the same `LP()` encoding, or the two derivations silently diverge and every decryption fails with a generic error that looks like corruption. The AC's independent-re-encode assertion is what catches this; a comment naming ADR-026:216 next to the sort is cheap insurance.
- **SUPERSEDED 2026-10-06 (fix pass) — the scoped suite RAN and is green: 85/85, no vector in this slice is now unverified.** The risk recorded above was real when written and is RETAINED as the disclosed history of the unrun state; it is not rewritten. What replaces it: `bunx jest src/lib/crk` executed `Test Suites: 3 passed, 3 total` / `Tests: 85 passed, 85 total` against the real `apps/parser/pkg-crypto-node/` build, so RFC 7748 §6.1 in both directions, B1, the tamper matrix, nonce freshness, distinctness, `ciphertext_lt` retention, the cancel marker, and the raw-DH-as-key refusals are all now **green-run rather than transcribed on trust**. The one gate still outstanding is `tsc --noEmit`, which the operator permission layer denied again in this pass (not retried, not routed around) — so the TS/lint AC was UN-ticked rather than left green on a stale tick. What the fix pass did NOT change: the permission layer's denial is a tooling/authorisation fact, not something this lane can reason its way past, and the vectors still need a NON-AUTHOR acceptor (security) — this lane authored the consumers, so it can never be that acceptor.
- **The scoped suite is WRITTEN and UNRUN, so no vector in this slice has been green-run.** The operator permission layer denied `npx nx run @csprng/web:test --testPathPatterns=src/lib/crk` twice; this lane did not retry it or route around it. Every pinned vector in `booking-leg.spec.ts` (RFC 7748 §6.1 both directions, B1, the tamper matrix, nonce freshness, distinctness) is transcribed from an accepted pin and is **unverified by execution**. `tsc --noEmit` passing over the spec file is a type check, not a run. Consequence: this slice cannot close, and the security acceptor has nothing to accept. Resolution is an operator grant or a run by the frontend-testing lane — not a different command from this lane.
- **No server home exists for this slice's outputs until `TKT-125a` lands the columns.** Until then the ciphertexts and ephemeral keys produced here have nowhere durable to go, so the slice's close bar is deliberately the construction + proofs rather than an end-to-end booking write. That is the same parent-vs-child split the template's rule 2 describes: the parent keeps the one end-to-end AC, children carry the landable ones.
