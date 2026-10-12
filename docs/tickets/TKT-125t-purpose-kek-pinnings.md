# Ticket: TKT-125t — session + storage purpose-KEK pinnings (rows 9/10) + audit-KEK reconciliation strike

- **Type:** docs
- **Priority:** P2
- **Tags:** crypto, architecture
- **Status:** draft
- **Responsible agent:** security
- **Agents (lifecycle):** project-manager (author/cutter); security (implementer, pending); frontend-dev (implementer, pending); frontend-testing (testing, pending); architect (QA/acceptor, pending); team lead (closer, pending)
- **Created:** 2026-10-12
- **Linked sessions:** `docs/sessions/2026-10-12.md`
- **Parent / origin:** TKT-125 (`docs/tickets/TKT-125-l1-client-root-key-booking-pii.md`, `in-progress`)
- **Depends:** TKT-029 (`done` — the 2026-09-06 security ruling this ticket acts on); ADR-024 (`accepted` — the audit-signing relocation this ticket reconciles); TKT-181 / TKT-204 / TKT-226 (`done` — the pin pattern and the registry precedent)
- **Blocks:** TKT-125 Phase 2 session/storage wrap ACs; any future session/storage purpose-KEK consumer slice

## Goal

Two unpinned legs of the account `rootKEK` purpose-KEK set become pinned on the TKT-226 pattern, and one stale doc artifact is reconciled against a landed ruling: the **session** and **storage** purpose KEKs each carry a proposed construction, wrap purpose token, `wrap_kid`, exact AAD byte construction, direct-use ruling, generator-produced vector, and an ADR-026 registry row with an accepted-by field; and `docs/architecture/key-hierarchy-auth.md` stops drawing the **audit** KEK inside the `rootKEK` tree, recording the TKT-029 / ADR-024 / TKT-126 provenance for the strike. The forward-secrecy distinction — an account-scoped session-purpose KEK versus the ephemeral per-session live-media keys — is settled by explicit ruling, not left as the "sound-with-gaps" residual TKT-029 flagged.

## Background / context

ADR-026 §5's registry (`docs/adr/ADR-026-recording-key-hierarchy.md:91-98`) pins the RECORDING wraps. The purpose KEKs themselves live at `docs/architecture/key-hierarchy-auth.md:254` — "identity, session, storage, audit — each isolated, each wraps L2 DEKs". Coverage today:

| Leg | State | Evidence |
| --- | ----- | -------- |
| identity | **PINNED** | ADR-026 registry row 5 (`KEK_identity` wrap under `rootKEK`, purpose `identity-crk-wrap`, vector W1); storage/transport landed in TKT-125r (`done`) |
| audit | **COVERED BUT RELOCATED — needs no pins here** | TKT-029 (`done`) 2026-09-06 security ruling: "remove audit signing key from account rootKEK tree (platform/L3-held only)" (`TKT-029:44`). Acted on by ADR-024 (`accepted`): per-tenant Ed25519 keys on the tenant Transit mount (L2), `<slug>/keys/audit-signing` (`ADR-024:58`), `signer_kid` `<slug>/audit-signing/v<N>` (`ADR-024:70`). Implementation in TKT-126 (`in-progress`). The audit leg is therefore **not** a `rootKEK` purpose KEK |
| session | **THE BLANK** | No construction, no wrap token, no AAD binding, no direct-use-vs-subkey ruling, no vector, no ticket |
| storage | **THE BLANK** | Same |

TKT-029 called the shape "sound-with-gaps" (`TKT-029:43`) and routed the purpose registry to a `key-hierarchy-lifecycle.md` DOC clarification, not a ticket (`TKT-029:47`) — so nothing owns the session/storage pins. TKT-204's out-of-scope line named them explicitly: "the session/storage/audit purpose KEKs (no registry rows exist — TKT-125:218)" (`TKT-204:33`), and its scope-creep watch repeated it (`TKT-204:155`).

**The reconciliation is the first deliverable, not an afterthought.** `docs/architecture/key-hierarchy-auth.md` still draws audit inside the `rootKEK` tree at `:29` and `:35` (the two diagrams), `:66` ("Audit log signing | `rootKEK` → audit KEK → audit signing key"), and `:176` ("└── audit KEK → audit signing key") — all stale artifacts of the pre-TKT-029 design, contradicted by the landed ADR-024 ruling, and the staleness is undocumented. Per `AGENTS.md` architecture docs are design/spec-only, so the strike is a **spec correction citing the accepted ADR, not an ADR amendment**.

**Dependency state, verified live 2026-10-12 (the tree moves under concurrent lanes — TKT-125r and TKT-125s both landed today):**

- **R4-scope is DONE.** ADR-026:410-411 records "In force 2026-10-05 (R4-scope DONE: security ACCEPT + user sign-off)" — `rootKEK` is per-(person,tenant). That is the binding these wraps need, and the thing that made them undecidable at ADR-026:237-244 (R4, "BLOCKING: the AAD binding is undecidable because `rootKEK`'s scope ruling is open") is closed. The 2026-10-02 R4 owner line naming TKT-189 is superseded by addition (`ADR-026:411`): **TKT-189 (`draft`) is a downstream consumer of the ruling, not its owner, and does not gate these pins.**
- **The open ADR-017 §2 item is R5a's export-key/KSF params** (`ADR-026:240`), review expiry **2026-10-12 — which is today**. Verified: values still OPEN, no extension or narrowing row landed (the only dated row in ADR-017's decision log is the 2026-10-07 evidence-ticket cut, `ADR-017:129`). **R5a governs the leg ABOVE `rootKEK`; it does not gate the wraps BELOW `rootKEK` that this ticket pins.** Both constructions here reuse only already-pinned primitives, so nothing in this ticket waits on it.
- **TKT-029's remaining session-key rework items** are named out-of-scope-with-owner in Scope below, not silently dropped.

## Scope

- In scope:
  - **AC1 — the reconciliation strike.** Remove the audit KEK from the `rootKEK` tree in `docs/architecture/key-hierarchy-auth.md` (`:29`, `:35`, `:44`, `:64`, `:66`, `:176`, `:254`), keeping identity / session / storage, and record the strike with the TKT-029 / ADR-024 / TKT-126 provenance.
  - **AC2–AC5 — the session and storage pins**, each on the TKT-226 pattern: (a) construction; (b) the `{purpose}` wrap token filling both the `wrap_kid` segment and the AAD purpose field; (c) the exact AAD byte construction with per-field lengths; (d) the direct-use-vs-per-artifact-subkey ruling; (e) vectors W4/W5 in `apps/web/src/lib/crk/wasm-crypto.vectors.spec.ts`, generator-produced not transcribed, plus an appendix record; (f) ADR-026 registry rows 9 and 10 with the accepted-by field.
  - **AC6 — the forced forward-secrecy ruling** distinguishing the account-scoped session-purpose KEK from the ephemeral per-session live-media keys, recorded as an explicit decision.
  - **AC7 — the domain-separation argument** over every collision surface, including the L2 canonical purpose set and the `cred_ref` identifier class.
- Out of scope / non-goals:
  - **The own-data implementation slice** (uncut, ADR-026:391 "not yet cut") — NOT this ticket's scope; do not absorb it. TKT-226 (`done`) owns the own-data pins S5.1/S5.2.
  - **TKT-029's remaining session-key rework items, each named with its owner:**
    - DEK-cache/TTL discipline for unwrapped account material — TKT-029:45 routes it to the auth-ADR pins ("step-up/TTL params", `TKT-029:73`); **owner unowned, no ticket cut** — named here as an open handoff, not absorbed.
    - Step-up for masked-name reveal and recovery use — same routing (`TKT-029:45`, `TKT-029:73`); **owner unowned, no ticket cut**.
    - Recovery one-time-use + regeneration ceremony — **owner security, acceptor architect** (ADR-026 R5c, `ADR-026:244`); this ticket does not close it.
  - **R5a (ADR-017 §2 export-key/KSF params, expiry 2026-10-12) and R5b (PRF-eval pin)** — the leg above `rootKEK`; owners ADR-017 §2 / security respectively. Out of scope; recorded so the close is not read as waiting on them.
  - **The audit-signing implementation** — TKT-126's, `in-progress`. This ticket strikes the doc artifact only; it writes no audit code.
  - Any edit to `done` tickets TKT-029, TKT-181, TKT-204, TKT-226, or to any accepted ADR-026 appendix (all frozen, append-only).
  - The consumer code slice that consumes these pins — **named follow-up, owner `frontend-dev`**, with its own test run and commit, never part of this close.

## Plan

1. security: strike the audit KEK from the `rootKEK` tree in `docs/architecture/key-hierarchy-auth.md`, keep identity / session / storage, record the TKT-029 / ADR-024 / TKT-126 provenance at the strike site. Spec correction citing the accepted ADR — not an ADR amendment.
2. security: pin the session-purpose KEK (row 9) — construction, token, `wrap_kid`, AAD construction with per-field lengths, direct-use ruling, and the forward-secrecy distinction as an explicit decision row.
3. security: pin the storage-purpose KEK (row 10) — same shape.
4. security: write vectors W4/W5 with expected values **UNFILLED**, then run the generators per the TKT-181 discipline (Go stdlib + an independent `node:crypto` implementation agreeing byte-exact) and fill both expected values generator-produced. Never transcribed.
5. frontend-dev: land W4/W5 in `apps/web/src/lib/crk/wasm-crypto.vectors.spec.ts` and run the crk scope green, including the no-regression guard over R1/R2/R3/B1/A1/W1/W2/R5/W3.
6. acceptor (architect): re-review both pins plus W4/W5 against the registry and the §6 grammar; record the verdict as a dated decision row on this ticket.
7. security: land both pins on ADR-026 as a **new** appendix (`Accepted delta — TKT-125t …`), never an in-place §6 edit, so content pin `009acef3` and appendix blob `3045c2e` stay byte-frozen. Record the new blob hash on this ticket in the same commit.
8. QA gate (owner: testing + QA agents): for this docs ticket the doc-integrity gate is the gate — run `node scripts/gate-doc-integrity.mjs` and record results in `## Audit`.
9. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Pins (PROPOSED — no value is in force until the acceptor rules at Plan step 6)

Conventions carried unchanged from TKT-181 / TKT-204 / TKT-226: `LP(x) = u32be(len(x)) || x` (`ADR-026:216`), every `snake_case` token code-spanned, all test inputs fixed constants and never production keys, **`seq(n, len)` = the `len` bytes starting at `n` and incrementing by one** (the sequence reading recorded at TKT-125:221, not a byte repeat). `tid` is the opaque tenant id, never the slug (`ADR-001:105-106`); `sub` is the tenant-local `sub`, never a global id or email (`ADR-026:125`).

### Construction ruling — WRAP under `rootKEK`, not a KDF over it

Both pins take registry row 5's construction verbatim, one layer unchanged:

| Use | Function | IKM / wrapping key | Salt / nonce + storage | `info` / AAD encoding | Out |
| --- | -------- | ------------------ | --------------------- | -------------------- | --- |
| Row 9 session-purpose KEK (direct child of `rootKEK`; AC2) | `AES-256-GCM` wrap/unwrap (FIPS 197 / SP 800-38D) | Wrapping key `rootKEK` (client-held 256-bit); wrapped value session KEK, 32B CSPRNG per-(person,tenant) | Fresh 96-bit CSPRNG nonce per wrap, non-secret, stored alongside the blob (exact column placement is TKT-141's, the same residual row 5 carries at `ADR-026:376`) | AAD `LP(wrap_kid) + LP("wrapped-session-key") + LP("v1") + LP(tenant) + LP(sub)` with `wrap_kid = tenant/{tid}/kek/wrapped-session-key/v1` (§6 grammar, `ADR-026:108`). **No** session/artifact fields — this is an account-scoped wrap | 32B key bytes on unwrap; failures generic (no oracle) |
| Row 10 storage-purpose KEK (direct child of `rootKEK`; AC3) | `AES-256-GCM` wrap/unwrap | Wrapping key `rootKEK`; wrapped value storage KEK, 32B CSPRNG per-(person,tenant) | Fresh 96-bit CSPRNG nonce per wrap, non-secret, stored alongside the blob | AAD `LP(wrap_kid) + LP("wrapped-storage-key") + LP("v1") + LP(tenant) + LP(sub)` with `wrap_kid = tenant/{tid}/kek/wrapped-storage-key/v1` | 32B key bytes on unwrap; failures generic (no oracle) |

**No HKDF label is minted for either leg.** That is the point of the construction ruling: these are wraps, so no `csprng-*-v1` token, no salt column, and no new entry in the accepted label registry at `ADR-026:217`.

**Exact strings.**

- Session `{purpose}` token (both slots): `wrapped-session-key`
- Storage `{purpose}` token (both slots): `wrapped-storage-key`
- Session `wrap_kid`: `tenant/{tid}/kek/wrapped-session-key/v1` → for the W4 fixture, `tenant/t_9f3k/kek/wrapped-session-key/v1`
- Storage `wrap_kid`: `tenant/{tid}/kek/wrapped-storage-key/v1` → for the W5 fixture, `tenant/t_9f3k/kek/wrapped-storage-key/v1`

AAD, field by field, in §6 order `wrap_kid || purpose || version || tenant || sub` (`ADR-026:114`) — **identical arithmetic for both legs**, since both tokens are 19 bytes:

1. `LP("tenant/t_9f3k/kek/wrapped-session-key/v1")` — 4 + 40 = 44 bytes
2. `LP("wrapped-session-key")` — 4 + 19 = 23 bytes
3. `LP("v1")` — 4 + 2 = 6 bytes
4. `LP("t_9f3k")` — 4 + 6 = 10 bytes
5. `LP("sub-test-01")` — 4 + 11 = 15 bytes

Total AAD: **98 bytes**, per-field lengths **40 / 19 / 2 / 6 / 11** for both rows. The per-field length table is stated so a second, independent encoder can reproduce it without inference — the discipline acceptor note (3) forced onto R2 (`ADR-026:222`).

**Domain separation — every collision surface checked.**

- **Row 5 (`KEK_identity` under `rootKEK`), bytes.** Row 5's AAD fields 1 and 2 are `LP("tenant/{tid}/kek/identity/v1")` and `LP("identity-crk-wrap")` (`ADR-026:217`). Both differing fields differ for **every** `(tid, sub)`, and `LP` framing removes field-shift ambiguity, so `AAD_row9 ≠ AAD_row5` unconditionally. Defence in depth, not the only guard: the wrapped values differ (`KEK_identity` vs the session KEK) even though the wrapping key is the same `rootKEK`.
- **Row 6 / row 8, bytes.** `wrapped-crk` (11 bytes) and `wrapped-own-data-key` (20 bytes) differ from both new tokens by exact string and in either-direction substring relation; the `wrap_kid` segments differ likewise, so no slot transplant and no verify-across-rows.
- **The pinned label namespace.** The HKDF labels are `csprng-srk-kek-v1`, `csprng-user-kek-v1`, `csprng-recdek-v1`, `csprng-booking-key-v1` (`ADR-026:217`). Neither new token begins with `csprng-` and neither appears in an `info` field, so the `ADR-026:217` invariant ("labels never appear in `kid` columns and `kid`s never appear as HKDF labels") holds unchanged.
- **The L2 canonical purpose set.** L2 purposes are exactly `identity`, `storage`, `audit`, `booking` (`apps/core/internal/openbao/kid.go:30` `AllPurposes`; `ADR-001:93-94`). Routing is **exact-match** (`ValidatePurpose` iterates `AllPurposes` for equality), so a per-wrap label can never resolve as a Transit purpose — the `ADR-026:139` / row-4 hazard. **Stated explicitly, because it is the one surface a reader will stop on:** `storage` appears as an *interior* segment of `wrapped-storage-key`. That is not a routing hazard under exact-match resolution, and the leading word `wrapped` is the wrap-artefact family shared with rows 6 and 8 — but it is recorded rather than glossed, and the acceptor is asked to re-check it.
- **The `cred_ref` identifier class.** Architect `836f356c` / `TKT-224:68` (security ACCEPT 2026-10-05) pins `cred_ref` = `cr_` + base64url(CSPRNG ≥128 bits), LP-encoded into the **final AAD slot of the rootKEK-leg wrap** — the wrap *of* `rootKEK`. Rows 5, 6 and 8, which sit **below** `rootKEK`, all bind `sub` instead. Both new tokens carry no `cr_` prefix, live in the `kek/{purpose}` per-wrap-label slot (never the identifier slot), and bind `sub` per the row-5/6/8 precedent. The `cred_ref` value itself is not drafted here; TKT-224 owns it.
- **Log-safety / no correlation.** ASCII lowercase plus hyphens; no slug, no `sub`, no `tenant`, no email, no PII (`ADR-026:114`). Constant across tenants and enrolments; per-scoping lives in `{tid}` and the AAD's `sub` field.
- **Runtime guard.** Both tokens satisfy `^[a-z0-9][a-z0-9-]*$` (`ceremony.ts:387`) and neither is the refused row-5 token (`ceremony.ts:391-395`), so both pass the existing builder with no validator change.

### The forced forward-secrecy ruling (AC6)

**Two objects, never conflated:**

1. **The session-purpose KEK pinned here** is account-scoped (per-(person,tenant)), long-lived, and wraps **session-scoped L2 DEKs for at-rest session material**. It has **no forward secrecy** and claims none — it is a persistent key in exactly `KEK_identity`'s class.
2. **The ephemeral live-media session keys** of `key-hierarchy-auth.md:212-230` (§5.2) are fresh per session, minted by the 3DH handshake with the other participant, **never derived from the session-purpose KEK, never wrapped by it, never stored, and discarded at session end**. Forward secrecy comes from these, and only from these.

`key-hierarchy-auth.md:255` — "Live media uses ephemeral session keys; identity key is long-lived" — is therefore **correct and stands**; what it does not yet say, and what this ruling adds, is that the session-purpose KEK is on the *long-lived* side of that sentence. The correction at `:64` ("Live media frames | `rootKEK` → session KEK → ephemeral DEK | Yes") removes the session-KEK hop from the live-media path, because routing an ephemeral media DEK under a persistent account-scoped KEK would both require wrapping and storing a key §5.2 says is never stored, and destroy the forward secrecy the row itself claims — the exact finding TKT-029's backend-auth slice recorded: "persistent KEK over ephemeral DEKs contradicts §5.2" (`TKT-029:48`).

### Vectors W4/W5 (PROPOSED — expected values UNFILLED at cut; Plan step 4 fills them generator-produced)

Inputs (all fixed constants, none a production key; `seq` per TKT-125:221):

| Vector | Field | Value | Note |
| --- | --- | --- | --- |
| W4 | wrapping key `rootKEK`-test | `seq(0xc0, 32)` = `c0…df` | W1's `rootKEK` constant, reused on purpose: W1 and W4 then differ **only** in token, plaintext and nonce |
| W4 | plaintext session-KEK-test | `seq(0xe0, 32)` = `e0…ff` | new 32B constant; `e0…eb` is W1's 12B nonce, a different field and vector, so no confusion |
| W4 | nonce | `seq(0xb8, 12)` = `b8…c3` | new constant (A1 `a0…ab`, W1 `e0…eb`, W2 `f0…fb`, W3 `c8…d3`) |
| W4 | `tenant` / `sub` | `t_9f3k` / `sub-test-01` | same as W1 / W2 / W3 / A1 |
| W4 | `wrap_kid` | `tenant/t_9f3k/kek/wrapped-session-key/v1` | from row 9 above |
| W4 | AAD | `LP(wrap_kid) + LP("wrapped-session-key") + LP("v1") + LP("t_9f3k") + LP("sub-test-01")` | 98 bytes, field lengths 40 / 19 / 2 / 6 / 11 |
| W4 | expected `CT+tag` | **UNFILLED — UNRUN** | 48 bytes = 96 hex chars (32B PT + 16B tag); filled at Plan step 4, generator-produced |
| W5 | wrapping key `rootKEK`-test | `seq(0xc0, 32)` = `c0…df` | W1's constant, reused on purpose |
| W5 | plaintext storage-KEK-test | `seq(0xd0, 32)` = `d0…df` | W1's plaintext constant and W2/W3's key constant, reused **on purpose**: W4 and W5 then differ only in token, plaintext and nonce — the documented W2↔W3 discipline |
| W5 | nonce | `seq(0xd8, 12)` = `d8…e3` | new constant |
| W5 | `tenant` / `sub` | `t_9f3k` / `sub-test-01` | same as W1 / W2 / W3 / A1 |
| W5 | `wrap_kid` | `tenant/t_9f3k/kek/wrapped-storage-key/v1` | from row 10 above |
| W5 | AAD | `LP(wrap_kid) + LP("wrapped-storage-key") + LP("v1") + LP("t_9f3k") + LP("sub-test-01")` | 98 bytes, field lengths 40 / 19 / 2 / 6 / 11 |
| W5 | expected `CT+tag` | **UNFILLED — UNRUN** | 48 bytes = 96 hex chars; filled at Plan step 4, generator-produced |

> **STATUS: UNRUN.** Written 2026-10-12 with no generator executed (`docs/house-rules.md:76`, hard rule 5) and with both expected `CT+tag` values deliberately **not filled**. These vectors are not verified, not byte-equal to anything, and must not be reported as executed until the Plan step 4 run is green (`TKT-125:212` doctrine). An unfilled value the green run must fill is the honest artefact; a plausible-looking hex string nobody ran is worse than a blank.

Assertions the green run must make:

1. W4 `wrapKid === 'tenant/t_9f3k/kek/wrapped-session-key/v1'` and differs from the row-5, row-6 and row-8 kids; same for W5 against `wrapped-storage-key`.
2. Both AADs are 98 bytes, and an independently re-encoded AAD (second implementation) is byte-equal.
3. `aeadSeal(seq(0xc0,32), <nonce>, <PT>, aad)` is byte-equal to the filled `CT+tag` for each; `aeadOpen` round-trips.
4. **Tamper matrix (no oracle):** wrong key, corrupt CT, corrupt tag, corrupt nonce, wrong-AAD-by-`sub`, wrong-AAD-by-purpose → every mode throws, all six messages identical, non-empty, leaking no hex.
5. **Cross-construction negatives:** W1's ciphertext does NOT open under the session or storage key/AAD; W4 and W5 ciphertexts do NOT open under each other's or W1's key/AAD; `AAD_row9 ≠ AAD_row5`; `AAD_row10 ≠ AAD_row5`; `AAD_row9 ≠ AAD_row10`.
6. **No-regression guard:** the same run re-verifies R1 / R2 / R3 / B1 / A1 / W1 / W2 / R5 / W3 byte-exact. Any change to those values is a RED run, not a new pin.

Fill procedure: run the TKT-181 P4 generator discipline — Go stdlib `crypto/aes` + `crypto/cipher` only, cross-checked against an independent `node:crypto` implementation, both agreeing byte-exact — then paste the resulting hex into **both** this ticket and the vectors spec in the same commit, and record the run output in `## Verification`.

### Registry rows for the closer to land (new ADR-026 appendix, never an in-place §6 edit)

> **Registry row 9 — session-purpose KEK wrap (`rootKEK` wraps the session KEK):** `AES-256-GCM` wrap and unwrap; wrapping key `rootKEK` (client-held 256-bit); wrapped value session KEK, 32B CSPRNG per-(person,tenant); fresh 96-bit CSPRNG nonce per wrap, non-secret, stored alongside the blob (column placement TKT-141's, the row-5 residual); AAD `LP(wrap_kid) || LP("wrapped-session-key") || LP("v1") || LP(tenant) || LP(sub)` with `wrap_kid = tenant/{tid}/kek/wrapped-session-key/v1` (§6 grammar); 98 bytes, per-field 40 / 19 / 2 / 6 / 11; 32B key bytes on unwrap; failures generic (no oracle). Purpose token in both slots: `wrapped-session-key`. **Owner: security. Acceptor: architect (pending).** Account-scoped and long-lived: it carries no forward secrecy and wraps no ephemeral media key — the ephemeral live-media keys of §5.2 are a separate construction, never derived from, wrapped by, or stored under this KEK.
>
> **Registry row 10 — storage-purpose KEK wrap (`rootKEK` wraps the storage KEK):** identical construction with purpose token `wrapped-storage-key`, `wrap_kid = tenant/{tid}/kek/wrapped-storage-key/v1`, AAD 98 bytes per-field 40 / 19 / 2 / 6 / 11. **Owner: security. Acceptor: architect (pending).**
>
> **Vectors W4/W5:** W4 wrapping key `c0…df` (32B sequence), plaintext `e0…ff`, nonce `b8…c3` (12B sequence) → CT+tag filled at Plan step 4; W5 wrapping key `c0…df`, plaintext `d0…df`, nonce `d8…e3` → CT+tag filled at Plan step 4; both AADs 98 bytes (40 / 19 / 2 / 6 / 11); round-trip PASS, tamper matrix collapses to one generic error PASS, cross-construction negatives vs rows 5/6/8 and each other PASS. Generator: Go stdlib `crypto/aes` + `crypto/cipher` cross-checked byte-exact against an independent `node:crypto` implementation; R1, R2, R3, B1, A1, W1, W2, R5, W3 re-verified byte-exact in the same run.
>
> **Consumption:** TKT-125 may consume rows 9/10 plus W4/W5 under the same fail-closed proviso as rows 1, 2, 5, 6 and 8 — the leg above `rootKEK` stays unpinned, so `CRK_ROOTKEK_UNPINNED` still gates production bytes. Token reservation: `wrapped-session-key` and `wrapped-storage-key` are reserved for these constructions; rotation bumps the `{v{n}}` segment, it does not mint a new token. Consumer code slice is a named follow-up (owner `frontend-dev`) with its own test run and commit, not part of this landing.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-12 | Type cut as `docs`, not `feature` | Deliverable is proposed pin values plus vectors plus a doc reconciliation strike plus an appendix landing — the TKT-226 shape, which was Type docs; no implementation bytes ship here | `feature` (rejected: no code, no migration, no behavior change; the consumer slice is the feature vehicle) |
| 2026-10-12 | Priority P2 | These are two unpinned legs of an in-force accepted hierarchy with a live consumer blocked behind them (TKT-125 Phase 2), and the reconciliation corrects a doc that currently contradicts a landed ADR. That is above the P3 "enabling work on an accepted decision" band TKT-226 used, and below P0/P1 because nothing is currently broken or exposed — no session/storage KEK code exists to be wrong | P3 (rejected: TKT-226's own-data pins sat at P3 with the consumer equally blocked, but those pins were cut on a pattern already accepted and landed; here the doc simultaneously contradicts ADR-024, which is a correctness defect, not just a gap); P1 (rejected: no live exposure, no data at risk, no shipped bytes) |
| 2026-10-12 | Construction ruled **WRAP under `rootKEK`**, not HKDF-derive, for both legs | ADR-026:233 (accepted R2): "`rootKEK` is WRAPPED, never derived. There is no KDF over the hierarchy root." `key-hierarchy-auth.md:44` and `:172-176` draw the purpose KEKs as *unwrap* targets of `rootKEK` with zero KDF occurrences — the same evidence TKT-181 used to resolve row 5 as WRAP (`ADR-026:220`). Row 5 is the accepted precedent one layer up, so these take its construction verbatim: no new primitive, no new label, no salt column. R4-scope is DONE (`ADR-026:410-411`), so the per-(person,tenant) binding that made this undecidable at `ADR-026:237-244` is settled | HKDF-SHA256 over `rootKEK` (rejected: R2 forbids a KDF over the hierarchy root, and it would mint a `csprng-*-v1` label plus a salt column into an accepted registry for no gain); HKDF over CRK (rejected: CRK is itself wrapped under `KEK_identity`; deriving a purpose KEK from a key one level *further down* inverts the hierarchy the doc draws and would make session/storage unrecoverable without first unwrapping the identity leg, contradicting `:172`'s "rootKEK unwraps purpose-specific KEKs") |
| 2026-10-12 | Tokens pinned as `wrapped-session-key` / `wrapped-storage-key`, filling both the `wrap_kid` `{purpose}` segment and the AAD purpose field | The `wrapped-` leading-word family is established by rows 6 and 8 and names the wrapped artefact, so a reader maps kid to blob without a registry lookup. Dual-slot same-string fill is licensed by the note-(2) per-wrap-label reading (`ADR-026:222`) and makes kid-to-AAD drift structurally impossible while §6's mandate that AAD bind `purpose` as its own field (`ADR-026:114`) is still met literally — the token appears twice in the byte stream, once inside `wrap_kid` and once as a separate `LP` field, and `LP` framing keeps the occurrences unambiguous. Both pass the existing accept-regex with no validator change and neither is the refused row-5 token | `wrapped-session-kek` / `wrapped-storage-kek` (rejected: putting `kek` inside a `kid`/purpose segment erodes the visual invariant at `ADR-026:217` that labels and kids never cross namespaces, even though the prefixes differ; the `wrapped-`-plus-noun form of rows 6 and 8 already reads unambiguously); `session-kek-wrap` / `storage-kek-wrap` (rejected: the trailing-`wrap` family invites confusion with the A1 and row-5 wrap-purpose family while the leading-`wrapped` family marks wrap artefacts, the same reasoning TKT-226 recorded); any `identity-` prefixed token (rejected: `identity` is an L2 purpose, the exact confusion TKT-204:91 avoided); reuse of `wrapped-crk` or `wrapped-own-data-key` (rejected: aliases two constructions under one AAD purpose, the confusion class note (1) at `ADR-026:222` exists to prevent) |
| 2026-10-12 | AAD binds `tenant` + `sub`; `cred_ref` is **not** bound in these wraps | Rows 5, 6 and 8 — every wrap *below* `rootKEK` — bind `sub` in the final slot. `cred_ref` is pinned for the rootKEK-**leg** wrap, the wrap *of* `rootKEK` (`TKT-224:68`, security ACCEPT 2026-10-05), because that is the leg whose wrapping key is per-arm and credential-derived. These wraps sit below `rootKEK` under the same wrapping key as row 5, so the row-5/6/8 shape governs. Binding `cred_ref` here would fork the accepted row-5 shape for no binding gain | Binding `cred_ref` in these wraps too (rejected: forks the accepted row-5 shape with no threat-model gain, and would make rows 9/10 the only below-`rootKEK` wraps carrying it); binding `session_id` / `artifact_id` here (rejected: those are §6's requirement for **session-scoped** wraps at `ADR-026:70`, i.e. the DEK wraps *below* the KEK, not the account-scoped KEK wrap itself) |
| 2026-10-12 | Direct use ruled for both legs — no per-artifact derived subkey | The KEK wraps its L2 DEKs directly. The S5.4 recommendation at `ADR-026:336` is "direct use" for the own-data key with AAD binding `booking_id`, and the same reasoning applies: a per-artifact subkey adds a salt column and a derivation for no threat-model gain when the AEAD AAD already binds the artifact scope. The artifact-scoped binding (`session_id`, `artifact_id` per `ADR-026:70`) belongs on the DEK wraps below the KEK, which this ticket does not pin | Per-artifact derived subkey (rejected: adds a salt column and a KDF for no gain; the AAD already binds scope, and the recording legs already carry their own per-(session,participant) KEKs at rows 1–3, so the pattern is proven where it is actually needed) |
| 2026-10-12 | The forward-secrecy distinction is ruled explicitly, and `key-hierarchy-auth.md:64` is corrected with it | The tension is real and TKT-029's backend-auth slice already named it: "persistent KEK over ephemeral DEKs contradicts §5.2" (`TKT-029:48`), and "session KEK wraps nothing in §5.2 ceremony" (same row). Leaving `:64`'s `rootKEK → session KEK → ephemeral DEK` path in place would route a never-stored ephemeral key under a persistent account-scoped KEK, destroying the forward secrecy the row claims. The ruling separates the two objects and corrects the row | Papering the distinction over (rejected: it is exactly the "sound-with-gaps" residual TKT-029:43 flagged, and an unpinned session KEK read as the media key would either ship a persistent key over ephemeral DEKs or force a second, conflicting pin later); deleting the session-purpose KEK entirely (rejected: `:254` and `:172-176` both state it, and at-rest session material needs a key; the fix is the distinction, not the removal) |
| 2026-10-12 | The audit strike is a spec correction citing the accepted ADR, not an ADR amendment | `AGENTS.md` makes architecture docs design/spec-only. The audit relocation is already *decided* — TKT-029:44 (2026-09-06 security ruling) → ADR-024 (`accepted`, `<slug>/keys/audit-signing`, `signer_kid` `<slug>/audit-signing/v<N>`) → TKT-126 (`in-progress`). The doc drawing audit inside the `rootKEK` tree is a stale artifact of the pre-TKT-029 design, so striking it records a landed ruling; amending ADR-001 or ADR-026 would re-litigate a settled decision | Editing the ADRs (rejected: the ruling is landed and accepted; an amendment would re-open settled text for no new decision); leaving the doc stale with a note (rejected: a note beside a contradictory diagram leaves the contradiction readable, which is the failure mode the strike exists to remove) |
| 2026-10-12 | Rows numbered 9 and 10, and both pins carry `Owner: security. Acceptor: architect (pending)` | Row 7 is the provider-KEK wrap (TKT-125d, per TKT-125r's read of the migration header), so 9 and 10 are the next free numbers. The acceptor is architect because security drafts the values here and owner-reviewing-its-own-pin is not permitted — the TKT-204 charter rule and the TKT-226 precedent both | Security self-accept (rejected: the reviewer would be the author; the re-review gate would be vacuous); renumbering from row 5 (rejected: rows 6, 7 and 8 are landed and cited by number across TKT-204, TKT-125d and TKT-226; renumbering would break those citations) |
| 2026-10-12 | Dependencies verified live and recorded: TKT-189 does **not** gate these pins; R5a does **not** gate these pins | ADR-026:410-411 records R4-scope DONE 2026-10-05 (security ACCEPT + user sign-off), and `:411` supersedes the 2026-10-02 R4 owner line naming TKT-189 by addition — TKT-189 stays a downstream consumer of the ruling. The open ADR-017 §2 item is R5a's export-key/KSF params (`ADR-026:240`, expiry 2026-10-12 — today; verified still OPEN with no extension row), and that item governs the leg **above** `rootKEK`. Both pins here sit **below** `rootKEK` on row 5's construction using only already-pinned primitives, so neither dependency gates them | Gating the pins on R5a (rejected: R5a pins the OPAQUE-export→KEK step above `rootKEK`; these wraps never touch that step, and gating them would deadlock a below-`rootKEK` pin on an above-`rootKEK` ratification that is itself expiry-pending today); gating on TKT-189 (rejected: ADR-026:411 already supersedes that owner line) |
| 2026-10-12 | Vectors W4/W5 written with expected values **UNFILLED** at cut | `docs/house-rules.md:76` (hard rule 5) forbids invoking any CLI tool or process without explicit direct user instruction, which this cutting pass does not have, so no generator ran and no ciphertext could honestly be produced. `TKT-125:212`: "vectors are never trusted without a green run". `TKT-125:221` records that this repo's `seq` notation was misread once and caught only by a loud test failure — the exact failure mode a hand-transcribed expected value reproduces | Transcribing a CT from an unexecuted computation (rejected: unverifiable pinned bytes are what the vectors-are-never-trusted rule exists to stop); reusing W1's CT (rejected: different token, plaintext and nonce; a copy would assert the aliasing these pins prevent); skipping the vectors until a runner is available (rejected: an unspecced vector is how the session/storage legs stayed ownerless for a month) |
| 2026-10-12 | One ADR-026 appendix carries both rows, not one ADR per cryptoleg | TKT-224:72 proposed one-ADR-per-cryptoleg. Two rows in one tier, one acceptor, one grammar, one appendix: a second ADR would fork the registry a reader consults and double the review surface for no separation gain. TKT-204 and TKT-226 both landed as single appendices on the EOF-append posture, which is also what keeps content pin `009acef3` and appendix blob `3045c2e` byte-frozen | One ADR per cryptoleg (rejected per TKT-224:72's own proposal being superseded by the landed TKT-204/TKT-226 single-appendix precedent; two ADRs for two rows in one tier adds review surface without separation); an in-place §6 edit (rejected: invalidates content pin `009acef3` and triggers re-review) |
| 2026-10-12 | TKT-029's three remaining session-key rework items are named out-of-scope-with-owner, not absorbed | The TKT-226 "consumer slice named not cut" discipline: DEK-cache/TTL and step-up route to the auth-ADR pins (`TKT-029:73`) with **no ticket cut** — absorbing them here would silently give them an owner they never had; recovery one-time-use has a named owner already (security, acceptor architect, ADR-026 R5c `:244`). Naming each keeps the close from being read as waiting on them | Absorbing them (rejected: a pinning ticket absorbing lifecycle and step-up policy is scope creep, and the TTL/step-up items have no owner to absorb *to*); leaving them unmentioned (rejected: an unmentioned residual is how the session/storage legs stayed ownerless) |

## Acceptance criteria

- [ ] **AC1** — the audit KEK is struck from the `rootKEK` tree in `docs/architecture/key-hierarchy-auth.md`, identity / session / storage kept, provenance recorded. Pass bar: `rg -n 'audit KEK' docs/architecture/key-hierarchy-auth.md` exits **1** (no matches); `rg -c 'identity, session, storage' docs/architecture/key-hierarchy-auth.md` exits 0 with ≥ 1 hit; `rg -c 'identity, session, storage, audit' docs/architecture/key-hierarchy-auth.md` exits 1; `rg -n 'ADR-024' docs/architecture/key-hierarchy-auth.md` exits 0 with ≥ 1 hit carrying the strike provenance.
- [ ] **AC2** — the session-purpose KEK pin is recorded on this ticket with construction, token, `wrap_kid` and AAD construction. Pass bar: `rg -F -c 'wrapped-session-key' docs/tickets/TKT-125t-purpose-kek-pinnings.md` exits 0 with hits on the pins section, and `rg -F -c 'tenant/t_9f3k/kek/wrapped-session-key/v1' docs/tickets/TKT-125t-purpose-kek-pinnings.md` exits 0.
- [ ] **AC3** — the storage-purpose KEK pin is recorded on this ticket with construction, token, `wrap_kid` and AAD construction. Pass bar: `rg -F -c 'wrapped-storage-key' docs/tickets/TKT-125t-purpose-kek-pinnings.md` exits 0 with hits on the pins section, and `rg -F -c 'tenant/t_9f3k/kek/wrapped-storage-key/v1' docs/tickets/TKT-125t-purpose-kek-pinnings.md` exits 0.
- [ ] **AC4** — both tokens are pairwise disjoint from every existing registry string and from each other, and neither is an L2 canonical purpose under exact-match routing. Pass bar: a node one-liner over the corpus (rows 1–4 labels, `identity-crk-wrap`, `wrapped-crk`, `wrapped-own-data-key`, `rootkek-wrap`, `recording-srk`, `recording-srk-wrap`, `wrapped-session-key`, `wrapped-storage-key`, plus the four L2 purposes) reports zero exact collisions, zero either-direction substring relations involving either new token, and both new tokens absent from `AllPurposes`; the scan output is pasted into `## Verification` so the acceptor re-runs rather than re-reads.
- [ ] **AC5** — both vectors are green including the no-regression guard, and both expected values are generator-produced. Pass bar: `npx nx run @csprng/web:test --testPathPatterns='src/lib/crk/'` exits 0 (confirm the scoped flag form with `--help` first — no Jest flag is guessed twice); prior vectors re-verified byte-exact in the same run; each expected `CT+tag` appears in **both** this ticket and `apps/web/src/lib/crk/wasm-crypto.vectors.spec.ts`; the generator run output is pasted into `## Verification`.
- [ ] **AC6** — the forward-secrecy distinction is ruled explicitly on this ticket. Pass bar: a decision-log row dated on or after 2026-10-12 exists whose cell names both "account-scoped" and "ephemeral" and rules that the session-purpose KEK wraps no ephemeral media key; and the landed appendix text carries the same sentence.
- [ ] **AC7** — both pins land on ADR-026 as registry rows 9 and 10 with the accepted-by field, in a **new** appendix, never an in-place §6 edit. Pass bar: `git diff --exit-code <land-base> -- docs/adr/ADR-026-recording-key-hierarchy.md` shows an additive hunk after EOF with zero deletions; the §6 region and the TKT-181 / TKT-204 / rootKEK-scope / L1-gaps / TKT-226 appendices are byte-unchanged; `rg -c 'wrapped-session-key' docs/adr/ADR-026-recording-key-hierarchy.md` and `rg -c 'wrapped-storage-key' docs/adr/ADR-026-recording-key-hierarchy.md` each return ≥ 1, both inside the new appendix; the new blob hash is recorded on this ticket in the same commit.
- [ ] **AC8** — the doc-integrity gate passes. Pass bar: `node scripts/gate-doc-integrity.mjs` exits 0 with `REGRESSION=0`; every finding named by the gate is either none or HISTORICAL-DISCLOSED, and any REGRESSION finding is proven foreign and reported, never absorbed.

## Verification

_Pending — no runner, generator, or lint tool was invoked at cut (`docs/house-rules.md:76`, hard rule 5). Every "PASS"-shaped claim above is a required assertion, not an observation. Plan steps 4, 5 and 8 fill this section._

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| pending | pending | QA gate: doc-integrity gate (docs ticket, scoped suite irrelevant) | pending — cut 2026-10-12, no implementation yet |

## Risks / open questions

- **The purpose-confusion class TKT-029 flagged.** Deriving session/storage without pins would let two purposes share a derived key and void the "each isolated" guarantee at `key-hierarchy-auth.md:254`. Concretely: if a future lane minted a `csprng-session-kek-v1` label by HKDF over `rootKEK` while another used the raw `rootKEK` as the session wrapping key, both legs would unwrap under the same bytes — the exact aliasing rows 5/6/8 exist to prevent. The wrap ruling removes the derivation surface entirely, and the distinct tokens, distinct `wrap_kid`s and distinct AADs prevent verify-across-rows.
- **The `storage` interior-segment surface.** `wrapped-storage-key` contains the L2 canonical purpose `storage` as an interior segment. Exact-match routing (`kid.go` `ValidatePurpose`) cannot resolve it and the leading word `wrapped` is the established wrap-artefact family, but the acceptor is asked to re-check this rather than take it on the drafter's word.
- **Re-review is the gate.** Until the acceptor rules, both pins are proposals; no code may consume them. The fail-closed `CRK_ROOTKEK_UNPINNED` / `CRK_WRAP_PURPOSE_UNPINNED` guards stay in force.
- **The vectors are UNRUN at cut.** W4/W5 carry no expected value until the Plan step 4 generator run fills them. This ticket must not be read as carrying pinned ciphertext.
- **R5a's review expiry is today (2026-10-12).** It does not gate these pins (the leg above `rootKEK` is a different construction), but if ADR-017 §2 is extended or narrowed today, that row belongs in the next decision-log entry — not in this one.
- **TKT-029's TTL/step-up items have no owner.** Named in Scope with their `TKT-029:73` routing and no ticket. If they stay unowned past this close, that is a Supervisor-visible gap, not a closed one.
- **Index mirror rides this commit (PM-owned).** If `docs/tickets/README.md` changed under another lane between staging and commit, stop and re-read before staging.
- **Formatting hazard.** `docs/tickets/` is prettier-ignored, so this file is committed unformatted by design; a reflowed decision table is a broken table.
