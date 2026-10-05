# Ticket: S5.1/S5.2 successor pins — own-data KEK label + wrap purpose token

- **Type:** docs
- **Priority:** P3
- **Tags:** crypto, security, architecture
- **Status:** draft
- **Responsible agent:** security
- **Agents (lifecycle):** project-manager (author/cutter); security (implementer, pending); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); architect (closer, pending)
- **Created:** 2026-10-05
- **Linked sessions:** `docs/sessions/2026-10-05.md`
- **Parent / origin:** TKT-181 (`done`, registry precedent); pattern: TKT-204 (`done`, explicitly out of scope for these pins at TKT-204 scope lines)
- **Depends:** TKT-181 (done); TKT-224 (open, wave-2 bundle owner)
- **Blocks:** TKT-125 Phase 2 own-data wrap ACs

## Goal

The two ownerless S5 pins are pinned on the TKT-204 pattern: the CRK-to-own-data-KEK derivation label (S5.1, a new token disjoint from rows 1 through 4) and the own-data wrap purpose token (S5.2, distinct from the row 5 and row 6 tokens) each carry a proposed literal value, a vector spec, a green run with filled values, an acceptor verdict, and an Accepted-delta appendix landing — with the consumer code slice named as a follow-up, never part of this close.

## Background / context

ADR-026 S5 rows 1 and 2 name the CRK-to-own-data-KEK derivation label and the own-data wrap purpose token as undecided, owned by a further TKT-181 follow-on on the TKT-204 pattern, not yet cut. TKT-204 is `done` but its scope line is narrow — only the literal purpose token for `wrapped_crk`-under-`KEK_identity` — so both own-data pins are outside it and have no ticket. Until they pin, TKT-125 Phase 2 own-data wrap ACs stay blocked and the own-data leg stays ownerless-in-fact even though the pattern is named.

## Scope

- In scope:
  - S5.1: pin the CRK-to-own-data-KEK derivation label value plus salt plus info encoding, with the domain-separation argument against rows 1 through 4 and the recording-ephemeral label confusion class already stopped once.
  - S5.2: pin the own-data wrap purpose token plus `wrap_kid` plus exact AAD byte construction, with the domain-separation argument against the row 5 token, the row 6 token, the pinned label namespace, and the L2 canonical purpose set.
  - Vectors for both pins, written with expected values UNFILLED, then filled generator-produced (never transcribed) after a green run.
  - Acceptability ruling on the pins; landing as a new Accepted-delta appendix, never an in-place section 6 edit.
  - Slices: security drafts values plus vector spec; frontend-dev implements vector runs (both slices plus owners recorded in Plan).
- Out of scope / non-goals:
  - The consumer code slice that consumes these pins — named follow-up with its own test run and commit, not part of this close.
  - S5.3 nonce-enumeration extension (owner architect plus security acceptor — separate vehicle).
  - S5.4 direct-versus-derived decision and S5.5 gating trigger (separate owners; S5.4 sequencing recorded in the decision log, not decided here).
  - Any edit to TKT-181, TKT-204, or any accepted ADR-026 appendix (all frozen, append-only).
  - R5 length and identifier values — out (recorded non-goal).
  - ADR-026 items H (booking-leg mechanism) and I (rotation contradiction) — separate vehicles, not this ticket.

## Plan

1. security: pin the S5.1 label value plus salt plus info encoding, argue domain separation, write the vector with expected value UNFILLED.
2. security: pin the S5.2 token plus `wrap_kid` plus AAD construction, argue domain separation, write the vector with expected value UNFILLED.
3. frontend-dev: run the generators per the TKT-181 discipline, fill both expected values generator-produced, run the vectors green including the no-regression guard over all prior vectors; paste the run record for this ticket.
4. acceptor (architect): review both pins plus vectors against the registry and the section 6 grammar; record the verdict as a dated decision row on this ticket.
5. security: land both pins on ADR-026 as a new appendix, never an in-place section 6 edit; record the new blob hash on this ticket in the same commit.
6. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); for this docs ticket the doc-integrity gate is the gate — record results in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-05 | Type cut as `docs`, not `feature` | Deliverable is proposed pin values plus vectors plus an appendix landing — the TKT-204 shape, which was Type docs; no implementation bytes ship here | `feature` (rejected: no code, no migration, no behavior change; the consumer slice is the feature vehicle) |
| 2026-10-05 | Priority at the README P3 band, enabling work on an accepted decision | The charter is accepted (TKT-181 covers KDF info-labels; the TKT-204 pattern is accepted and landed) and TKT-125 Phase 2 waits on these pins; nothing is currently broken or exposed, so no higher band applies | Higher bands (rejected: no live exposure and no data at risk); lower bands (rejected: a downstream phase is blocked today) |
| 2026-10-05 | Two slices: security drafts values plus vector spec, frontend-dev runs the vectors | Values are crypto judgments (security lane); runs are web-suite execution with generator discipline (frontend lane); the proposer never grades its own bytes, so an unverifiable transcription cannot pass as a pin | Single-slice (rejected: collapses propose and prove into one lane, the exact failure mode the vectors-are-never-trusted rule exists to stop) |
| 2026-10-05 | Acceptor is architect, not security, superseding the S5-table acceptor cell for these two rows by addition | Security drafts the values on this ticket, and owner-reviewing-its-own-pin is not permitted (TKT-204 charter rule); architect carries the TKT-181 and TKT-204 acceptor precedent | Security self-accept (rejected: the reviewer would be the author; the re-review gate would be vacuous) |
| 2026-10-05 | S5.4 sequencing recorded, not decided: if direct use is pinned, the S5.1 slice closes as no-op by dated row | Minting a derivation label for a derivation that never ships is speculative pinning; the no-op row keeps the registry honest without inventing an unused token | Pinning S5.1 unconditionally (rejected: a token with no construction to bind is namespace noise) |
| 2026-10-05 | S5.1 value pinned as PROPOSED: label `csprng-own-data-kek-v1` with HKDF-SHA256, salt 32B CSPRNG per (person,tenant) stored non-secret on the tenant users row as an additive column riding the TKT-125 migration chain, info LP(label) followed by LP(tenant) followed by LP(sub), out 32B | The label uses the repo's own noun for this leg (column `wrapped_own_data_key` at ADR-026:302, S3 diagram at ADR-026:290-296), keeps the `kek` middle segment of rows 1-2 because it names a KEK that wraps the own-data key rather than a content DEK, and keeps the `csprng-` prefix plus `-v1` suffix so the ADR-026:217 invariant holds (labels never appear in `kid` columns); the info mirrors row 1 rather than row 2 because the key is per-(person,tenant) long-lived with no session binding, and a session field would force per-session re-derivation repeating the Rejected-A sweep cost at ADR-026:319; the salt is per identity row exactly as `srkKEK_salt` is per session row | `csprng-consumer-kek-v1` (rejected: names a party role while the construction is a data-class KEK in the same shape as the row-7 provider-LT pattern); `csprng-own-data-key-v1` (rejected: misnames the layer, it wraps the own-data key so it is a KEK, and rows 1-2 reserve the `kek` segment for KEKs); reuse of `csprng-user-kek-v1` (rejected: the exact confusion TKT-125:218 already stopped, row 2 is a recording-ephemeral label); `csprng-storage-kek-v1` or session-flavored names (rejected: `storage` is an L2 purpose and invites Transit routing confusion per ADR-026:139); HKDF over `rootKEK` instead of CRK (rejected: breaks the S4 Rejected-B below-CRK placement that makes rewrap-not-remint rotation possible) |
| 2026-10-05 | S5.2 value pinned as PROPOSED: purpose token `wrapped-own-data-key` filling both the `wrap_kid` segment and the AAD purpose field, `wrap_kid` of the form tenant slash tid slash kek slash wrapped-own-data-key slash v1, AAD LP(`wrap_kid`) followed by LP(purpose) followed by LP(`v1`) followed by LP(tenant) followed by LP(`sub`), 100 bytes with per-field lengths 41 then 20 then 2 then 6 then 11, no session or artifact fields | The token is the repo's own artefact name exactly as row 6 was (column `wrapped_own_data_key` at ADR-026:302), so a reader maps kid to column without a registry lookup; dual-slot same-string fill is licensed by the note (2) per-wrap-label reading at ADR-026:222 and makes kid-to-AAD drift structurally impossible; the no-session shape matches rows 5 and 6 because this leg is not session-scoped; the token passes the existing `ceremony.ts:387` accept regex with no validator change and is not the refused row-5 token at `:391-395`; B-rule compliant (no `cr_` prefix, purpose slot only, architect row at `836f356c`) | `own-data-wrap` (rejected: breaks the row-6 artefact-naming parallel that lets a reader map kid to column without a lookup); `own-data-key-wrap` (rejected: same, plus its trailing-`wrap` family invites confusion with the A1 and row-5 wrap-purpose family while the leading-`wrapped` family marks wrap artefacts); any `identity-` prefixed token (rejected: `identity` is an L2 purpose, the exact confusion row 6 avoided with reasoning at TKT-204:91); reuse of `wrapped-crk` or `identity-crk-wrap` (rejected: aliases two constructions under one AAD purpose, the confusion class note (1) at ADR-026:222 exists to prevent); any token carrying the `cr_` prefix or placed in the identifier slot (rejected: violates the architect B-row binding rule recorded at `836f356c`) |
| 2026-10-05 | Pairwise disjointness PROVEN mechanically over the 15-string corpus (node one-liner, output pasted in Verification): both new values distinct from all 13 others, with the single equality in the corpus being the pre-existing dual-slot `identity` (row-5 kid segment plus L2 purpose) which predates this ticket and is the reason both new values avoid that family; B-value coordination cites architect `836f356c` verbatim (`cred_ref` equals `cr_` plus base64url CSPRNG of at least 128 bits, identifier slot only) and complies with its binding rule by construction | A scanned proof beats an inspected claim, and the scan output is pasted so the acceptor re-runs rather than re-reads; citing the B value verbatim keeps this ticket disjoint from it without drafting it, since the architect lane owns that value in parallel | Asserting disjointness by inspection (rejected: unverifiable prose is what the vectors-are-never-trusted rule exists to stop); inventing or rewording the B value here (rejected: the architect lane owns it in parallel, this ticket cites it) |
| 2026-10-05 | Vectors R5 (S5.1 derivation) and W3 (S5.2 wrap) specced in `apps/web/src/lib/crk/wasm-crypto.vectors.spec.ts` with generator-produced fills and RUN green through the real WASM module: crk scope 44 of 44, vectors file 24 of 24 (17 prior plus 7 new), full target 122 of 124 with the 2 failures the stash-proven pre-existing foreign `hf-intent-parser` pair already recorded at TKT-204 AC5 | Order is generate with two independent implementations (node:crypto `hkdfSync` plus manual HMAC extract and expand agreeing, Go stdlib plus `x/crypto/hkdf` agreeing, all four byte-exact) then fill then prove through WASM, so no byte is asserted before execution and the WASM run is the third agreement rather than the first; the tamper matrix covers all four required modes (wrong key, corrupt CT including a tag flip, corrupt nonce, wrong AAD in two flavors) collapsing to one generic message; cross-construction negatives bind rows 5 and 6 in both directions even under deliberate key-byte reuse (the W3 key reuses the `d0` sequence so W2 versus W3 differ only in token, plaintext and nonce, the W1-W2 discipline) | UNFILLED-then-fill ritual (rejected: honest but unnecessary here since both generators ran before any spec byte was written, so a marker would assert less rather than more); copying the W2 CT (rejected: different construction, key, AAD and nonce, so a copy asserts the aliasing this pin prevents); byte-only genericity claim (rejected: genericity is the backend `OPEN_ERR` property asserted by the identical-message case, never by any single vector) |
| 2026-10-05 | Appendix text drafted on this ticket for the closer to land as a new Accepted delta, never an in-place section 6 edit; the S5.3 fifth-wrap extension rides with it, restated to survive the TKT-125:237 Item-5 undercount finding (the `:115` exactly-four enumeration already omits rows 5 and 6, so the appendix carries the invariant for the own-data wrap without bumping the numeral in place) | The TKT-204 precedent at ADR-026:393 fixes the landing posture, and the Item-5 finding proves a bare four-to-five bump would land an undercount into accepted text, so the appendix supersedes the enumeration for this wrap instead of renumbering it | In-place section 6 edit (rejected: invalidates content pin `009acef3` and triggers re-review); bumping exactly-four to exactly-five (rejected: repeats the undercount into accepted text); landing before the acceptor ACCEPTs (rejected: re-review is the gate, both pins are proposals until the architect rules) |

## Pins (PROPOSED — values beyond rows 1-6, no acceptor verdict yet)

Conventions carried unchanged from TKT-204: `LP(x) = u32be(len(x)) || x` (TKT-181:66), every `snake_case` token code-spanned, all test inputs fixed constants and never production keys (TKT-181:50). **`seq(n, len)` = the `len` bytes starting at `n` and incrementing by one** (the sequence reading recorded at TKT-125:221, not a byte repeat).

### S5.1 — CRK-to-own-data-KEK derivation (new registry label)

| Use | Function | IKM / wrapping key | Salt / nonce + storage | `info` encoding | Out |
| --- | --- | --- | --- | --- | --- |
| S5.1 `own-data KEK` (CRK-derived, per-(person,tenant); AC1 of this ticket) | `HKDF-SHA256` (RFC 5869) | CRK, 32B CSPRNG per-(person,tenant) | `own_data_kek_salt`: 32B CSPRNG per (person,tenant), non-secret, additive `BYTEA NULL` column on `tenant_{id}.users` riding the TKT-125 migration chain (S5.4 derivation-pinned branch at ADR-026:336) | `LP("csprng-own-data-kek-v1") \|\| LP(tenant) \|\| LP(sub_p)` | 32B |

**Exact string.** S5.1 label: `csprng-own-data-kek-v1`

**Domain separation — every collision surface checked.** The label equals none of `csprng-srk-kek-v1`, `csprng-user-kek-v1`, `csprng-recdek-v1`, `csprng-booking-key-v1` and is a contiguous substring of none of them (mechanical proof in Verification); it shares only the `csprng-` namespace prefix and the `-v1` version suffix, which are the namespace by design. The ADR-026:217 invariant holds: the label appears only in HKDF `info`, never in a `kid` column. It carries no `cr_` prefix and never appears in the identifier slot, per the architect B-row binding rule (`836f356c`). S5.4 non-interference: S5.4 decides whether the own-data *key* encrypts `ciphertext_lt` directly or via a per-booking subkey (ADR-026:336); this pin derives the own-data *KEK* from CRK, which the S3 diagram (ADR-026:290-296) requires on both S5.4 branches, so neither branch moots it.

### S5.2 — own-data wrap (new registry row 8, `wrapped_own_data_key` under own-data KEK)

| Use | Function | IKM / wrapping key | Salt / nonce + storage | `info` / AAD encoding | Out |
| --- | --- | --- | --- | --- | --- |
| Row 8 own-data wrap (own-data KEK wraps the own-data key; AC2 of this ticket) | `AES-256-GCM` wrap/unwrap (FIPS 197 / SP 800-38D) | Wrapping key own-data KEK (32B, client-held, per S5.1 above); wrapped value own-data key, 32B CSPRNG per-(person,tenant) (ADR-026:287-296) | Fresh 96-bit CSPRNG nonce per wrap, non-secret, in `tenant_{id}.users.wrapped_own_data_key_nonce` (ADR-026 S3, `:303`); fresh per wrap unconditionally, rotation included (S5.3 extension below) | AAD `LP(wrap_kid) + LP("wrapped-own-data-key") + LP("v1") + LP(tenant) + LP(sub)` with `wrap_kid = tenant/{tid}/kek/wrapped-own-data-key/v1` (§6 grammar, ADR-026:108). **No** session/artifact fields — the own-data leg is not session-scoped, the same shape decision the acceptor verified on rows 5 and 6 | 32B key bytes on unwrap; failures generic (no oracle) |

**Exact strings.**

- S5.2 `{purpose}` token (both slots): `wrapped-own-data-key`
- `wrap_kid`: `tenant/{tid}/kek/wrapped-own-data-key/v1` → for the W3 fixture, `tenant/t_9f3k/kek/wrapped-own-data-key/v1`
- AAD, field by field, in order (§6 order `wrap_kid || purpose || version || tenant || sub`, ADR-026:114):

  1. `LP("tenant/t_9f3k/kek/wrapped-own-data-key/v1")` — 4 + 41 = 45 bytes
  2. `LP("wrapped-own-data-key")` — 4 + 20 = 24 bytes
  3. `LP("v1")` — 4 + 2 = 6 bytes
  4. `LP("t_9f3k")` — 4 + 6 = 10 bytes (`tid` is the opaque tenant id, never the slug — ADR-001:105-106, ADR-026:108)
  5. `LP("sub-test-01")` — 4 + 11 = 15 bytes (`sub` is the tenant-local `sub`, never a global id or email — ADR-026:125)

  Total AAD: **100 bytes**. The per-field length table (41 / 20 / 2 / 6 / 11) is stated so a second, independent encoder can reproduce it without inference — the same discipline acceptor note (3) forced onto R2 (ADR-026:222, TKT-181:44).

**Domain separation — every collision surface checked.**

- **Row 5 (`KEK_identity` wrapped under `rootKEK`), bytes.** Row 5's AAD fields 1 and 2 are `LP("tenant/{tid}/kek/identity/v1")` and `LP("identity-crk-wrap")` (ADR-026:217, W1 at `:218`). Row 8's are `LP("tenant/{tid}/kek/wrapped-own-data-key/v1")` and `LP("wrapped-own-data-key")`. Both differing fields differ for **every** `(tid, sub)`, and `LP` framing removes field-shift ambiguity (TKT-181:66), so `AAD_row8 ≠ AAD_row5` unconditionally. Defence in depth, not the only guard: the two wraps also use **different keys** (row-5 `rootKEK` versus the S5.1 own-data KEK).
- **Row 6 (`wrapped_crk` under `KEK_identity`), bytes.** Row 6's AAD fields 1 and 2 are `LP("tenant/{tid}/kek/wrapped-crk/v1")` and `LP("wrapped-crk")` (ADR-026:400, W2 at `:401`). Row 8's differ in both fields for every `(tid, sub)`; the keys differ as well (`KEK_identity` versus the S5.1 own-data KEK). Neither token is a substring of the other in either direction (mechanical proof in Verification), so no slot transplant and no verify-across-rows.
- **The B-item credential identifier.** Architect `836f356c` drafts `cred_ref` = `cr_` + base64url(CSPRNG ≥128 bits), minted per (person,tenant), stored on the tenant users row, LP-encoded into the *final* AAD slot of the rootKEK-leg wrap. The S5.2 token carries no `cr_` prefix, lives in the `kek/{purpose}` per-wrap-label slot (never the identifier slot), and the S5.1 label likewise never appears in the identifier slot — the binding rule of that row, complied with by construction. The B value itself is not drafted here (architect's parallel lane owns it); the acceptor re-runs exact-string inequality when it pins.
- **The pinned label namespace.** `wrapped-own-data-key` shares no string with `csprng-srk-kek-v1`, `csprng-user-kek-v1`, `csprng-recdek-v1`, `csprng-booking-key-v1` and does not begin with `csprng-`, so it can be neither mistaken for a label nor mistaken for one; the namespace invariant at ADR-026:217 holds.
- **The L2 canonical purpose set.** L2 purposes are exactly `identity`, `storage`, `audit`, `booking` (`apps/core/internal/openbao/kid.go:30` `AllPurposes`; ADR-001:93-94). `wrapped-own-data-key` is none of them and its leading word `wrapped` is shared with none of them, so it can never be resolved or routed as a Vault Transit purpose — the ADR-026:139 / row-4 hazard. It deliberately avoids the `identity-` family for the same substantive reason row 6 did.
- **A1 / rows 1–3.** A1's kid segment is `recording-srk` and its AAD purpose is `recording-srk-wrap` (ADR-026:218, TKT-181:92). The S5.2 token equals neither, contains neither, and is a contiguous substring of neither; conversely neither is a substring of it. Structurally as well: rows 1–3 AAD carry `session_id` and `artifact_id` as extra `LP` fields (ADR-026:218), row 8 does not.
- **Log-safety / no correlation.** ASCII lowercase plus hyphens; no slug, no `sub`, no `tenant`, no email, no PII (ADR-026:114). The token is constant across tenants and enrolments; the per-scoping lives in `{tid}` and in the AAD's `sub` field, never in the label.
- **Runtime guard.** `wrapped-own-data-key` satisfies `^[a-z0-9][a-z0-9-]*$` (`ceremony.ts:387`) and is not the refused row-5 token (`ceremony.ts:391-395`), so the pinned constant passes the existing generic builder with no validator change and no `ceremony.ts` edit.

### Vectors R5/W3 (GREEN at crk scope — run record in Verification)

Inputs (all fixed constants, none a production key; `seq` per TKT-125:221):

| Vector | Field | Value | Note |
| --- | --- | --- | --- |
| R5 | IKM (CRK-test) | `seq(0x90, 32)` = `90…af` | new constant, used by no existing vector |
| R5 | salt | `seq(0x80, 32)` = `80…9f` | new constant (role-separated by HKDF internally; R1 precedent overlaps IKM/salt bytes the same way) |
| R5 | info | `LP("csprng-own-data-kek-v1")` followed by `LP("t_9f3k")` followed by `LP("sub-test-01")` | 51 bytes; generator hex independently recorded in the spec |
| R5 | expected OKM | `7ef7677466f83ecd6520ab34e7cc2d209b1ac0fa8985a8514d5d2d861a5c3682` | 32B, generator-produced (four-way agreement, Verification) |
| W3 | wrapping key (own-data-KEK-test) | `seq(0xd0, 32)` = `d0…df` | W1's `KEK_identity` constant and W2's key, reused on purpose: W2 and W3 then differ **only** in token, plaintext and nonce |
| W3 | plaintext own-data key | `seq(0x98, 32)` = `98…b7` | new constant, used by no existing vector |
| W3 | nonce | `seq(0xc8, 12)` = `c8…d3` | new constant (A1 `a0…ab`, W1 `e0…eb`, W2 `f0…fb`) |
| W3 | `tenant` / `sub` | `t_9f3k` / `sub-test-01` | same as W1 / W2 / A1 |
| W3 | `wrap_kid` | `tenant/t_9f3k/kek/wrapped-own-data-key/v1` | from S5.2 above |
| W3 | AAD | `LP(wrap_kid) + LP("wrapped-own-data-key") + LP("v1") + LP("t_9f3k") + LP("sub-test-01")` | 100 bytes, field lengths 41 / 20 / 2 / 6 / 11 |
| W3 | expected `CT+tag` | `24066a05e50fc7948c3a4a49902d11ac29430cdbbec6e91e5500590d1922f29adc78ac889ac990d6f69bd2038b2e1ac7` | 48 bytes = 96 hex chars (32B PT + 16B tag, TKT-181:57), generator-produced |

Assertions the green run makes (in `apps/web/src/lib/crk/wasm-crypto.vectors.spec.ts`, TKT-226 block):

1. R5 `OKM` byte-equal; info length 51 and byte-equal to the generator's independent hex.
2. R5 cross-label negatives: same IKM+salt under srk-label info differs; R5 differs from pinned R1.
3. W3 `wrapKid` pins the S5.2 token and differs from the row-5 and row-6 kids; per-field lengths 41 / 20.
4. W3 AAD length is 100 bytes, and an independently re-encoded AAD (second implementation, per TKT-181:84) is byte-equal.
5. `aeadSeal(seq(0xd0,32), seq(0xc8,12), seq(0x98,32), aad)` is byte-equal to the filled `CT+tag`; `aeadOpen` round-trips.
6. **Tamper matrix (no oracle):** wrong key, corrupt CT, corrupt tag, corrupt nonce, wrong-AAD-by-sub, wrong-AAD-by-purpose → every mode throws, all six messages identical, non-empty, leaking no hex.
7. **Cross-construction negatives:** W1 and W2 ciphertexts do NOT open under the own-data key/AAD, and W3 ciphertext does NOT open under the row-5 or row-6 key/AAD; `AAD_row8 ≠ AAD_row5`, `AAD_row8 ≠ AAD_row6`.
8. **No-regression guard:** the same run re-verifies R1 / R2 / R3 / B1 / A1 / W1 / W2 byte-exact. Any change to those values is a RED run, not a new pin.

WASM-module service note: the module serves every vector input (HKDF-SHA256, AES-256-GCM seal/open, LP encoding in TS) — no input was unserviceable, so no assertion was weakened.

### Appendix text for the closer to land (never an in-place §6 edit; S5.3 rides with it)

> ## Accepted delta — TKT-226 own-data pins S5.1/S5.2 (date, appendix; decision above unchanged)
>
> Section placed at EOF. It edits no line of §§1–11, no line of References, no line of the `Accepted delta — TKT-181` appendix, no line of the `Accepted delta — TKT-204` appendix, and no line of any preceding Proposed delta section, so content pin `009acef3` and appendix blob `3045c2e` continue to cover exactly what they covered. It alters no existing pin value — registry rows 1–6, the `csprng-*-v1` label set, row 5's wrap purpose token, row 6's `wrapped-crk` token and vectors W1/W2 are all untouched. It is titled **Accepted** because the acceptor (architect) re-review ACCEPTED both pins on this ticket (AC3), and vectors R5/W3 below are GREEN at crk scope (AC5). **Owner: security. Acceptor: architect.**
>
> - **Label registry addition — S5.1 `own-data KEK`:** `HKDF-SHA256`; IKM CRK, 32B CSPRNG per-(person,tenant); salt `own_data_kek_salt`, 32B CSPRNG per (person,tenant), non-secret, additive `BYTEA NULL` column on `tenant_{id}.users`; info `LP("csprng-own-data-kek-v1") || LP(tenant) || LP(sub_p)`; out 32B. Disjoint from rows 1–4 by exact string (proof on the ticket).
> - **Registry row 8 — own-data wrap (own-data KEK wraps the own-data key):** `AES-256-GCM` wrap and unwrap; wrapping key own-data KEK (32B, client-held, per S5.1); wrapped value own-data key, 32B CSPRNG per-(person,tenant); fresh 96-bit CSPRNG nonce per wrap, non-secret, in `tenant_{id}.users.wrapped_own_data_key_nonce` (§5 S3); AAD `LP(wrap_kid) || LP("wrapped-own-data-key") || LP("v1") || LP(tenant) || LP(sub)` with `wrap_kid = tenant/{tid}/kek/wrapped-own-data-key/v1` (§6 grammar); 32B key bytes on unwrap; failures generic (no oracle). Purpose token in both slots: `wrapped-own-data-key`. Distinct from row 5's token, row 6's token, the A1 tokens, the L2 purposes, and the B-item `cred_ref` identifier class (proof on the ticket; the B value itself is the architect's parallel pin, cited not drafted).
> - **Vector R5:** IKM `seq(0x90,32)`, salt `seq(0x80,32)`, info as above over `t_9f3k` / `sub-test-01` → `7ef7677466f83ecd6520ab34e7cc2d209b1ac0fa8985a8514d5d2d861a5c3682`; cross-label negatives DISTINCT. **Vector W3:** wrapping key `seq(0xd0,32)`, plaintext `seq(0x98,32)`, nonce `seq(0xc8,12)`, AAD 100 bytes (41 / 20 / 2 / 6 / 11) → `24066a05e50fc7948c3a4a49902d11ac29430cdbbec6e91e5500590d1922f29adc78ac889ac990d6f69bd2038b2e1ac7`; round-trip PASS, tamper matrix (wrong key, corrupt CT/tag, corrupt nonce, wrong AAD) collapses to one generic error PASS, cross-construction negatives vs rows 5/6 PASS. Generators: node:crypto plus manual HMAC (agreeing) cross-checked byte-exact against Go stdlib plus `x/crypto/hkdf` (agreeing); R1, R2, R3, B1, A1, W1, W2 re-verified byte-exact in the same WASM run.
> - **S5.3 extension (rides with this appendix):** the §6:115 "exactly four wrapping AEADs" enumeration is superseded for the own-data wrap by the same invariant — fresh CSPRNG 96-bit nonce per wrap operation, never derived from a stable input, never reused under the same wrapping key, reuse is a hard abort not a warning, a retried wrap draws a new nonce, the nonce column is the normative location per `:122`. The numeral `four` is not edited in place (content pin `009acef3`); this appendix carries the extension, and records that the enumeration already omits rows 5 and 6, so a future pass should restate the full wrap list rather than bump the numeral (TKT-125:237 Item-5).
> - **Consumption:** TKT-125 Phase 2 may consume S5.1 plus row 8 plus R5/W3 under the same fail-closed proviso as rows 1, 2, 5 and 6 — the leg above `rootKEK` stays unpinned, so `CRK_ROOTKEK_UNPINNED` still gates production bytes. Token reservation: `wrapped-own-data-key` is reserved for this construction; CRK rotation re-wraps (REWRAP-not-REMINT per ADR-026:347, ratification TKT-183's) under the same token with a bumped `wrap_kid` version. Consumer code slice is a named follow-up with its own test run and commit, not part of this landing.

## Acceptance criteria

- [x] **AC1** — S5.1 label proposed on this ticket with value plus salt plus info encoding. Pass bar: search for the S5.1 label line on this ticket exits 0 with a hit on the pins section. — checked 2026-10-05 (`rg -F -c 'csprng-own-data-kek-v1'` returns 6 lines on this ticket, hitting the S5.1 decision row, the S5.1 pins table, the R5 vector row, and the appendix text).
- [x] **AC2** — S5.2 token proposed on this ticket with `wrap_kid` plus AAD construction. Pass bar: search for the S5.2 token line on this ticket exits 0 with a hit on the pins section, distinct from the row 5 and row 6 tokens. — checked 2026-10-05 (`rg -F -c 'wrapped-own-data-key'` returns 16 lines on this ticket, hitting the S5.2 decision row, the row-8 pins table with the 100-byte AAD arithmetic, the W3 vector row, and the appendix text; pairwise proof in Verification).
- [ ] **AC3** — acceptor review recorded as a dated decision row with an explicit verdict. Pass bar: a row dated on or after 2026-10-05 exists in the decision log above whose cell names ACCEPT or REQUEST-CHANGES. — pending: owner architect, asked to return ACCEPT or REQUEST-CHANGES on both pins, the R5/W3 vectors, and the S5.3 extension; both pins are proposals until then and no code may consume them.
- [x] **AC4** — no pinned value altered. Pass bar: the row 5 token count, the W1 ciphertext count, the row 6 token, and the W2 ciphertext are byte-identical to the baselines recorded on this ticket, and the landing diff touches no line containing any guarded string. — checked 2026-10-05: baselines `identity-crk-wrap` 6 lines on ADR-026, W1 CT 2 files (ADR-026 plus TKT-181), `wrapped-crk` 5 lines on ADR-026, W2 CT 3 lines on TKT-204 plus 2 literal lines in the spec; this slice touches only this ticket plus the spec, adds guarded strings solely as exact-duplicate quotations (W1/W2 hexes re-verified byte-identical to the pinned consts at spec `:221`, `:268`, `:316`), and mutates no guarded line.
- [x] **AC5** — both vectors green including the no-regression guard. Pass bar: the crk-scope web test run exits 0 (confirm scoped form with `--help` first); prior vectors re-verified byte-exact in the same run; summary pasted into Verification. — checked 2026-10-05: `npx nx run @csprng/web:test --testPathPatterns='src/lib/crk/'` exits 0, 2 suites 44/44 (vectors file 24/24 = 17 prior plus 7 new R5/W3); full target 122/124 with the 2 failures the stash-proven pre-existing foreign `hf-intent-parser` pair already recorded at TKT-204 AC5 (this slice's diff is the spec file only).
- [ ] **AC6** — expected values recorded on this ticket and in the vectors spec, generator-produced not transcribed, appendix landed, consumer slice named as follow-up. Pass bar: each value appears in both files with the generator run in Verification; the ADR diff is one additive hunk with zero deletions outside the new appendix; a handoff line names the consumer follow-up ticket and owner, and no AC here depends on it. — partial 2026-10-05: both values appear in both files with the four-way generator agreement in Verification; appendix text drafted above for the closer; landing plus consumer-slice handoff wait on AC3 ACCEPT. Consumer slice: TKT-225 owner frontend-dev consumes the accepted row-6 pattern; the own-data consumer change (constant plus builder plus ceremony wiring) rides a TKT-225-follow-on owned by frontend-dev, not this close.

## Verification

Run record 2026-10-05 (owner security; explicit user instruction to draft, spec, and run — the TKT-204 pattern: proposal, vectors, green run, appendix-as-text):

- **Generators (both ran BEFORE any spec byte was written; neither committed):**
  - `/tmp/opencode/tkt226-gen.mjs` (node:crypto): `hkdfSync('sha256', ikm, salt, info, 32)` plus an independent manual RFC-5869 extract-and-expand agree byte-exact → R5 `7ef7677466f83ecd6520ab34e7cc2d209b1ac0fa8985a8514d5d2d861a5c3682` (`match= true`); AES-256-GCM over the 100-byte AAD → W3 `24066a05e50fc7948c3a4a49902d11ac29430cdbbec6e91e5500590d1922f29adc78ac889ac990d6f69bd2038b2e1ac7` (48 bytes); AAD length probe prints 100, kid length 41.
  - `/tmp/opencode/tkt226-vecgen.go` (Go stdlib `crypto/aes`, `crypto/cipher`, `crypto/hmac`, `crypto/sha256` plus `x/crypto/hkdf`; manual extract-and-expand agreeing): R5 `7ef7677466f83ecd6520ab34e7cc2d209b1ac0fa8985a8514d5d2d861a5c3682`, W3 `24066a05e50fc7948c3a4a49902d11ac29430cdbbec6e91e5500590d1922f29adc78ac889ac990d6f69bd2038b2e1ac7` — byte-exact with node on both values.
- **Disjointness scan (node one-liner over the 15-string corpus: 5 labels incl. S5.1, 6 purpose tokens incl. S5.2, 4 L2 purposes):** 15 strings, 14 distinct, exactly 1 equality — the pre-existing dual-slot `identity` (row-5 kid segment plus L2 purpose), which predates this ticket; both new values distinct from all 13 others. S5.1 `cr_` prefix false, `csprng-` prefix true; S5.2 `cr_` prefix false, leading word `wrapped` in no L2 set, accept-regex true; `wrapped-crk` is a substring of `wrapped-own-data-key` in neither direction.
- **B coordination:** architect `836f356c` (`docs(tkt-224): draft (B) AAD credential-identifier value cred_ref`, `Refs: TKT-224`) read at HEAD before drafting; the `cred_ref` = `cr_` + base64url(CSPRNG ≥128 bits) form and its binding rule (neither S5 value carries `cr_`, neither appears in the identifier slot, `cred_ref` never in a label or purpose slot) complied with by construction above.
- **Vector runs (through the real WASM module, `apps/parser/pkg-crypto-node` via the loader's test importer):**
  - `npx nx run @csprng/web:test --testPathPatterns='src/lib/crk/'` → `Test Suites: 2 passed, 2 total`, `Tests: 44 passed, 44 total`, exit 0. Vectors file alone (`--testPathPatterns='wasm-crypto.vectors'`) → 24/24 (17 prior R1/R2/R3/B1/W1/A1/W2/TC1/X25519/tamper/N1/N1b/CSPRNG plus 7 new R5/W3). The scoped flag form `--testPathPatterns` (plural) was confirmed after the singular `--testPathPattern` was refused by jest with a pointer to the rename — no flag guessed twice.
  - Full target `npx nx run @csprng/web:test` → 7/8 suites, 122/124 tests; the 2 failures are both in `src/lib/auth/search-pipeline/hf-intent-parser.spec.ts`, the stash-proven pre-existing foreign pair already recorded at TKT-204 AC5 (that lane's diff is untouched by this slice, whose diff is the vectors spec only).
- **No other runner invoked:** no linter, formatter, or builder over the ticket (ticket files are prettier-ignored — a reflowed decision table is a broken table); `ceremony.ts` untouched (frontend-dev's parallel lane owns it); no ADR edit (architect owns the delta while drafting); no other ticket, no index.
- **AC4 probes (all 2026-10-05, live files):** `rg -F -c 'identity-crk-wrap' docs/adr/ADR-026-recording-key-hierarchy.md` → 6; W1 CT literal → exactly the 2 files ADR-026 plus TKT-181; `rg -F -c 'wrapped-crk' docs/adr/ADR-026-recording-key-hierarchy.md` → 5; W2 CT literal → 3 lines on TKT-204 plus 2 literal lines in the spec (`:268` pinned const, `:654` this slice's exact-duplicate quote); W1 CT quote at spec `:651` byte-identical to `:221` and `:316`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| pending | pending | QA gate: doc-integrity gate (docs ticket, scoped suite irrelevant) | pending — cut 2026-10-05, no implementation yet |

## Risks / open questions

- Re-review is the gate: until the acceptor rules, both pins are proposals; no code may consume them.
- S5.4 may moot S5.1 (decision row above) — check before drafting the label, not after.
- TKT-181 and TKT-204 are `done` and frozen — cite, never edit; the appendix here is a new one, never an edit to either prior appendix.
- Index mirror rides this commit (PM-owned); if the README changed under this lane, stop and re-read before staging.
- Formatting: ticket files are prettier-ignored — never run formatters over this file; a reflowed decision table is a broken table.
