# Ticket: L1 — Client Root Key (CRK) and booking PII blinding

- **Type:** feature
- **Tags:** frontend, security, backend
- **Status:** draft
- **Responsible agent:** frontend-dev, backend-dev (coordinated)
- **Per-phase owners:** Phase 0 → backend-dev (vehicle TKT-188, owner backend-lead); Phase 1 + 2 → frontend-dev lead (client-side keygen/wrap/KDF/WASM), backend-dev for the `wrapped_crk` column only; Phase 3 → frontend-dev lead (ephemeral keygen/DHKE/re-encrypt), gated on Phase 0 done; Phase 4 → frontend-dev lead + unmask endpoint per unmask-owner row; Phase 5 → backend-dev for destruction/retention semantics (coordinates TKT-180 deleter), rotation defers to TKT-183, ratchet keep-vs-defer needs an explicit row before build (owner frontend-dev + security)
- **Created:** 2026-09-19
- **Depends on:** `docs/tickets/TKT-124-l2-tenant-root-key.md` (done), TKT-126 Phase-2 `AuditLogger.Log/Verify` surface only (live `30ca19a`; handlers/relay explicitly non-deps). Phase-0 vehicle: `docs/tickets/TKT-188-booking-crud-saga.md` (draft, cut 2026-09-26). Phase-1 crypto pins: `docs/tickets/TKT-181-recording-kdf-aead-finals.md` (done 2026-09-26: HKDF-SHA256/AES-256-GCM/label registry + vectors, identity-leg WRAP, booking-leg EXTEND; landed as `Accepted delta — TKT-181` appendix on ADR-026, blob `3045c2e`).
- **Neighbor (not a gate):** `docs/tickets/TKT-128-pii-at-rest-impl.md` — L3-steady-state deleted the re-wrap wait (TKT-128 tombstone: "no TKT-125 wait"); 125 consumes no 128 artifact (L3 `pii-email` vs L1 DHKE are disjoint purposes, no bridge without its own ADR)
- **ADR prerequisite:** `docs/adr/ADR-001-e2ee-key-hierarchy.md` (accepted; 2026-09-22 wrapped-at-client L1 escrow delta, `1809fec`) and `docs/adr/ADR-026-recording-key-hierarchy.md` (accepted 2026-09-26, user call on security conditional-accept; content pin `009acef3`; TKT-179 done) — acceptance (now satisfied) was required before Phase 1+ implementation starts
- **Linked sessions:** `docs/sessions/2026-09-19.md`, `docs/sessions/2026-09-22.md` (16:53 TKT-125 review `:48` NEEDS-CHANGES; 17:05 ADR-001 escrow delta + prereq link `:80`; 19:20 readiness re-review, `public.users` doctrine-violation `:132`), `docs/sessions/2026-09-26.md` (readiness review 02:17 + de-stale 02:40 + ADR-026 acceptance 18:27). (`docs/sessions/2026-09-25.md` grepped 2026-09-26: zero TKT-125 mentions — no 09-25 ref exists.)
- **References:** `docs/architecture/key-hierarchy-auth.md` (CRK definitions), `docs/architecture/crypto-layers.md`, `docs/architecture/key-hierarchy-lifecycle.md`, `docs/adr/ADR-001-e2ee-key-hierarchy.md` (E2EE scope + non-unwrap rule + escrow exception)

## Goal

Implement L1 client-side key infrastructure: Client Root Key (CRK) wrapped by auth mechanisms, per-booking **ephemeral DHKE** for PII blinding with **bounded forward secrecy** (ephemeral-key compromise only, while escrow is retained; `ciphertext_lt` backup bounds apply — ADR-026:81 pattern) and **audited access**.

**Storage principle:** L1 keys and secrets live in **Postgres only** (Core-owned). OpenBao is reserved for L2/TRK + platform secrets.

## Background / context

**Current state:** L1 is defined in `key-hierarchy-auth.md` but not implemented. CRK is wrapped by OPAQUE/Passkey and derives per-purpose KEKs. Booking PII (names, contact info) must be blinded at rest with provider able to unmask on-demand (audited).

**Pattern:**

- CRK = per-(person,tenant), tenant-lifetime, wrapped by auth KEK (OPAQUE/Passkey) — never reused across tenants (ADR-025 §1, ADR-026 §§1–2; the prior "account-scoped" wording is withdrawn)
- Own-data encryption: Consumer PII encrypted with Consumer long-term key
- Shared-data encryption: per-booking ephemeral DHKE (forward secrecy)
- Provider's long-term keypair = generated client-side, wrapped with KEK derived from their CRK, stored in Postgres
- Consumer's ephemeral keypair = generated per-booking (X25519, forward secrecy)
- Server NEVER sees plaintext PII, private keys, or shared secrets

## Storage architecture

| Layer                                                       | Storage                  | Owner            |
| ----------------------------------------------------------- | ------------------------ | ---------------- |
| **L1** (CRK, wrapped privkeys, pubkeys, booking ciphertext) | **Postgres** (Core-only) | Core             |
| **L2** (TRK, KEKs, DEKs)                                    | **OpenBao Transit**      | Platform secrets |
| **Platform** (env vars, PKI certs)                          | **OpenBao KVv2**         | Platform secrets |

**Rationale:** Core owns Postgres access solely. L1 keys don't need Vault — they're wrapped client-side and stored as ciphertext in Core-owned DB. OpenBao is for platform-level secrets only.

## Core flows

### Flow 1: Consumer views own profile/data

```
1. Fetch ciphertext_lt from server
2. Decrypt with Consumer long-term key → plaintext
3. Display (no DHKE needed)
```

### Flow 2: Booking (PII re-encryption for Provider access)

```
Pre-condition: Consumer PII encrypted with Consumer long-term key (ciphertext_lt)

1. Consumer decrypts ciphertext_lt with long-term Consumer key → plaintext
2. Fetch provider_pubkey from server (Provider long-term, always available)
3. Generate ephemeral Consumer keypair (per-booking, X25519)
4. shared_secret = X25519(ephemeral_consumer_privkey, provider_pubkey)
5. booking_key = HKDF-SHA256(salt = fresh random-32B per booking, stored non-secret in `bookings.dh_salt`, IKM = raw DH bytes, info = length-prefixed (booking_id || participant pubs || purpose || version)) → 256-bit (raw DH output is NEVER used directly as an AES key — ADR-026:112; salt/info/label values gated on TKT-181)
6. Re-encrypt plaintext with booking_key (AES-256-GCM) → ciphertext_ephemeral
6. INSERT booking (
     ciphertext_ephemeral,
     dh_salt,
     ephemeral_consumer_pubkey,
     ephemeral_consumer_wrapped_privkey,  ← wrapped with consumer long-term key
     ciphertext_lt  ← kept for backup
   )
```

### Flow 3: Provider views session (decrypt on-demand)

```
1. Fetch ephemeral_consumer_pubkey + ciphertext_ephemeral + dh_salt from booking
2. shared_secret = X25519(provider_longterm_privkey, ephemeral_consumer_pubkey); re-derive booking_key via the Flow-2 HKDF (same salt + info); verify provider_pubkey before DH per the authentication rule (unmask-owner row — `sign_kid`-mirror vs stated MITM limit, security reviews)
3. Decrypt ciphertext_ephemeral → plaintext
4. Display plaintext in UI
5. Log audit event locally → async send to server
```

### Flow 4: Recovery (ephemeral key recovery from DB)

```
1. Fetch ephemeral_consumer_wrapped_privkey from booking
2. Unwrap with Consumer long-term key → ephemeral_consumer_privkey
3. Re-run Flow 3 (derive shared_secret, decrypt)
4. If unwrapping fails (CRK rotation), fallback to ciphertext_lt → regenerate ephemeral → Flow 2
```

| Storage                                                     | Key                                                                                                                                                                       | Location |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- |
| `public.users.wrapped_crk`                                  | CRK — **MOVED to `tenant_{id}.users.wrapped_crk` per ADR-025 §6 / ADR-026:88** (prior `public.users` pattern is a doctrine violation: correlatable at rest incl. backups) | Postgres |
| `tenant_{id}.providers.id`                                  | Provider UUID                                                                                                                                                             | Postgres |
| `tenant_{id}.providers.slug`                                | Slug-shaped identifier (e.g. `p_4h8s`) for indexed search                                                                                                                 | Postgres |
| `tenant_{id}.providers.wrapped_privkey`                     | Provider long-term privkey                                                                                                                                                | Postgres |
| `tenant_{id}.providers.pubkey`                              | Provider long-term pubkey                                                                                                                                                 | Postgres |
| `tenant_{id}.providers.default_schedule_id`                 | Default schedule UUID                                                                                                                                                     | Postgres |
| `tenant_{slug}.provider_schedules`                          | Multiple schedules per provider                                                                                                                                           | Postgres |
| `tenant_{slug}.bookings.ciphertext_ephemeral`               | DHKE encrypted PII                                                                                                                                                        | Postgres |
| `tenant_{slug}.bookings.ephemeral_consumer_pubkey`          | Ephemeral consumer pubkey                                                                                                                                                 | Postgres |
| `tenant_{slug}.bookings.ephemeral_consumer_wrapped_privkey` | Ephemeral consumer privkey (wrapped with consumer long-term key)                                                                                                          | Postgres |
| `tenant_{slug}.bookings.dh_salt`                            | Fresh random-32B per booking for the Flow-2 HKDF (non-secret; TKT-181 pins exact label/encoding)                                                                          | Postgres |
| `tenant_{slug}.bookings.ciphertext_lt`                      | Consumer encrypted PII (backup)                                                                                                                                           | Postgres |

### Client-side (frontend-dev owns)

- In scope:
  - CRK generation at onboarding (after OPAQUE enrollment)
  - Purpose-specific KEK derivation (identity, session, storage, audit)
  - Booking DHKE: generate ephemeral keypair, derive shared secret
  - PII encryption with shared secret before sending to server
  - Session key ratcheting per epoch
  - WASM crypto module (ring/WebCrypto)
- Out of scope:
  - Server-side key storage (backend-dev owns)
  - L2/TRK integration (separate ticket)
  - OpenBao integration (L1 doesn't use Vault)

### Server-side (backend-dev owns)

- In scope:
  - Postgres schema for wrapped keys (`providers.pubkey`, `providers.wrapped_privkey`)
  - Booking ciphertext storage
  - Audited unmask endpoint (provider-initiated, logs to audit trail)
  - Booking key lifecycle (create on booking, destroy on cancel/complete)
- Out of scope:
  - CRK wrapping ceremony (client-side only)
  - L2 key management (separate ticket)
  - OpenBao integration

## Plan

### Phase 0: Scheduling engine foundation (prerequisite for booking flow)

> **Status note 2026-09-26 (promotion-prep):** items 1–2 below named TKT-106h/106c, cut 2026-09-19 before the ADR-007 engine decomposition (2026-09-22). Current equivalents: schema = TKT-142 (done) → TKT-149 (done) → TKT-154 (done); slot matching = TKT-147 (done) → TKT-153 (in-progress, unmerged, owner backend-api). 106b exclusion rationale stands. Relationship is a mutual interface — **125 owns the key columns, the engine owns rows and flows** — not a one-way dependency. Booking CRUD endpoints + ADR-007 §2/§3 saga implementation are owned by `docs/tickets/TKT-188-booking-crud-saga.md` (draft, cut 2026-09-26; TKT-051 draft owns a journey-embedded PENDING→HELD→CONFIRMED first-booking slice only, blocked on draft TKT-050 — converge scopes, do not duplicate). Phase 0 testability ("booking flow works with plaintext PII") waits on TKT-188 plus 153 merge. L1 column score: 2/8 exist (`tenant_{id}.providers.pubkey`, `.wrapped_privkey` — models `tenant.go:119-120`, migration `000021`, spec `table-schemas.md:162-163`); 6/8 absent (4 booking ciphertext cols + `dh_salt`, `wrapped_crk` — zero hits repo-wide, no tenant users table exists — and consumer-LT storage, home undecided). Provider pubkey fetch endpoint is TKT-188 AC-C6 (assumed at Flow 2 step 2, owned nowhere else).

1. TKT-106h — scheduling engine schema (availability_blocks, provider schedules) [→ now TKT-142/149/154, landed]
2. TKT-106c — basic slot matching (time-window overlap, NO semantic search) [→ now TKT-147 (done) / TKT-153 (in-progress, unmerged)]
3. Booking state machine (ADR-007 §2 core: PENDING → HELD → CONFIRMED, full 8-state set :124-133) [spec accepted; code missing — TKT-188 AC-C1; includes status-enum convergence: model/DDL/seed `slot|hold|confirm|cancel|no-show` (`tenant.go:38,66`, `table-schemas.md:111`, `seed.go:302-305`) vs ADR-007 UPPER_SNAKE — owner backend-lead, acceptor architect, migration database-lead]
4. Booking CRUD endpoints (basic flow without PII encryption) [TKT-188 AC-C2–C7; includes provider-pubkey fetch + Phase-0 plaintext PII home (TKT-146:88: no PII columns exist yet — row side TKT-188, columns side here)]
   **Scope: booking flow works with plaintext PII. PII encryption layered on in Phase 3.**
   **Breaks cycle: 125→106c→106b→125 — 106b (semantic search) is NOT needed for basic bookings.**

### Phase 1: CRK + auth integration

1. After OPAQUE enrollment, generate CRK (256-bit random)
2. Wrap CRK with KEK derived from OPAQUE export key
3. INSERT INTO `tenant_{id}.users` (id, wrapped_crk) — Postgres (Core-only, tenant-scoped per ADR-025 §6, never `public.users`)
4. Derive purpose-specific KEKs (identity, session, storage, audit)

### Phase 2: Own-data encryption

1. Consumer encrypts PII with long-term key → ciphertext_lt
2. Store ciphertext_lt in Postgres
3. Consumer views own data: decrypt with long-term key

### Phase 3: Booking ephemeral DHKE (requires Phase 0 + Phase 1 complete)

1. Consumer decrypts ciphertext_lt → plaintext
2. Fetch provider_pubkey from server
3. Generate ephemeral Consumer keypair
4. DHKE → shared_secret
5. Re-encrypt PII → ciphertext_ephemeral
6. INSERT booking (ciphertext_ephemeral, ephemeral_consumer_pubkey, ciphertext_lt)
   **Testable because Phase 0 provides working booking flow.**

### Phase 4: Provider decryption

1. Provider fetches ephemeral_consumer_pubkey + ciphertext_ephemeral
2. DHKE → shared_secret (using provider long-term privkey)
3. Decrypt → plaintext → display
4. Log audit event

### Phase 5: Key lifecycle

1. Booking completion → mark ephemeral keys for destruction
2. Cancel → immediate ephemeral key destruction
3. Session key ratchet per epoch (booking session lifecycle)
4. CRK rotation on auth-method change
5. Recovery flow (ciphertext_lt fallback)

## Decision log (reasoning required)

| Date       | Decision                                                                                                                    | Reasoning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | Alternatives rejected                                                                                                                                                          |
| ---------- | --------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| 2026-09-19 | CRK wrapped by OPAQUE export key                                                                                            | Auth-method agnostic; Passkey PRF can also unwrap                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                | Direct CRK storage (rejected: plaintext on server)                                                                                                                             |
| 2026-09-19 | Own-data uses Consumer long-term key (symmetric)                                                                            | Simple, no DHKE needed for own data                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | DHKE for own data (rejected: unnecessary complexity)                                                                                                                           |
| 2026-09-19 | Booking uses ephemeral DHKE (per-booking X25519)                                                                            | Forward secrecy; compromise doesn't affect other bookings                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                        | Static DHKE (rejected: no forward secrecy), Double encryption (rejected: more storage, more compute)                                                                           |
| 2026-09-19 | ciphertext_lt retained for backup                                                                                           | Recovery if ephemeral key lost; long-term key always available                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | Delete after booking (rejected: no recovery path)                                                                                                                              |
| 2026-09-19 | L1 keys stored in Postgres only                                                                                             | Core owns DB solely; no privilege boundary to enforce via Vault; simpler                                                                                                                                                                                                                                                                                                                                                                                                                                                                                         | OpenBao KVv2 (rejected: adds Vault dependency for booking flows)                                                                                                               |
| 2026-09-19 | AES-256-GCM for PII encryption                                                                                              | Standard AEAD; nonce uniqueness via random 96-bit                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                | ChaCha20-Poly1305 (rejected: no hardware accel in all browsers)                                                                                                                |
| 2026-09-19 | Pubkey in Postgres (not secret)                                                                                             | Fast lookup, RLS-scoped, Core-owned                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                              | OpenBao Transit (rejected: public data doesn't need KMS)                                                                                                                       |
| 2026-09-22 | Phase 0 scope: no 106b dependency                                                                                           | Catch-22: 125→106c→106b→125. Resolved: basic bookings don't need semantic search (106b). Phase 0 = availability schema + basic slot matching (time-window overlap only). PII encryption deferred to Phase 3.                                                                                                                                                                                                                                                                                                                                                     | Require 106b before bookings (rejected: blocks MVP), require PII encryption before bookings (rejected: breaks testability)                                                     |
| 2026-09-22 | Phase 3 (booking DHKE) requires scheduling engine                                                                           | Booking PII blinding cannot be tested without a working booking flow. TKT-106h (scheduling schema) + TKT-106c (slot matching) must be complete before Phase 3 can be implemented or tested.                                                                                                                                                                                                                                                                                                                                                                      | Test PII blinding in isolation (rejected: booking flow is the real consumer; integration test needs actual bookings)                                                           |
| 2026-09-26 | De-stale deps: 128 to neighbor, 126 narrowed to Log surface                                                                 | L3-steady-state deleted the re-wrap wait (TKT-128 tombstone: no 125 wait; disjoint purposes, no bridge); unmask needs only live `AuditLogger.Log/Verify` (`30ca19a`), not handlers/relay/B1                                                                                                                                                                                                                                                                                                                                                                      | Keep 128/126 as blocking deps (rejected: gates work that 125 never consumes; contradicts the tombstone and the live pin)                                                       |
| 2026-09-26 | CRK re-scoped to `tenant_{id}.users` per ADR-025 §6 / ADR-026:88                                                            | `public.users` pattern correlates identity at rest incl. backups; anchor holds routing only (schema-test enforced)                                                                                                                                                                                                                                                                                                                                                                                                                                               | Keep public scope (rejected: doctrine violation flagged at ADR-026:88)                                                                                                         |
| 2026-09-26 | Phase 0 annotated stale; interface framed (125 owns columns, engine owns rows)                                              | 106h/106c predate the ADR-007 decomposition and their content moved to 142/149/153/154; CRUD/sagas have no ticket yet so testability gating stays honest                                                                                                                                                                                                                                                                                                                                                                                                         | Rewrite Phase 0 as already-satisfied (rejected: no CRUD/saga code exists; claiming readiness would be false)                                                                   |
| 2026-09-26 | 02:17 decision-row findings closed: table well-formed, 12 rows recounted                                                    | PM slice verified the live table parses to exactly 4 cells per row (malformation cited at old-line 174 predates de-stale `60989d8` and is gone); recount = 12 rows (7×09-19 + 2×09-22 + 3×09-26 — the de-stale added three, explaining the 9-vs-10 confusion)                                                                                                                                                                                                                                                                                                    | Leave the 02:17 finding dangling (rejected: closed-on-record beats silent)                                                                                                     |
| 2026-09-26 | Unmask event: 125-self-spec (author confirms at promotion)                                                                  | Security recommendation + existing pointer `TKT-126:260` (owner TKT-125, open): self-spec follows the repo's own routing; TKT-143 cannot take it without scope violence (transition-matrix source ADR-007 §2.3, zero unmask rows, parked lane); TKT-150 is the wrong layer (build-ticket inversion, HOLD); TKT-126 correctly refuses domain emitters. Constraints: TKT-143:100-104 conventions, `AuditLogger.Log` surface, server-observed endpoint (resolves the Flow-3:78 vs :123/:223 contradiction — client-local log alone does not satisfy audited access) | TKT-143 slice (rejected: source mismatch + parked), TKT-150 slice (rejected: inversion + HOLD), leaving ownerless (rejected: Phase 4 ungateable)                               |
| 2026-09-26 | Per-phase owners recorded in header                                                                                         | Ownership follows where secret material lives — client-side crypto to frontend-dev, Postgres/endpoint/audit to backend-dev — matching the ticket's own client/server split; ratchet keep-vs-defer stays an explicit pre-build row                                                                                                                                                                                                                                                                                                                                | Third owner (rejected: no material lives outside the two lanes)                                                                                                                |
| 2026-09-26 | Flow-2/3 raw-DH-as-key fixed to HKDF construction; `dh_salt` column added; values gated on TKT-181                          | Direct-DH-as-AES-key is the exact construction ADR-026:112 forbids and :162 rejects; construction lives in this ticket's flows so the fix lands here (HKDF/salt/info on the :112 pattern), primitive values come from TKT-181 (`:22` charter); booking-leg label coverage in TKT-181 is `verify` (first-row extension or separate booking pin)                                                                                                                                                                                                                   | Leaving raw-DH (rejected: ships a forbidden construction), pinning values here (rejected: TKT-181's charter, no fork)                                                          |
| 2026-09-26 | Forward-secrecy claim bounded; provider rows tenant-scoped                                                                  | Goal now states bounded FS (ADR-026:81 pattern) since `ciphertext_lt` backup is retained; `public.providers.*` rows moved to `tenant_{id}.*` — same doctrine-violation class as the already-fixed CRK row (ADR-025 §6; code `tenant.go:109`, spec `table-schemas.md:154`)                                                                                                                                                                                                                                                                                        | Unbounded FS claim next to a backup (rejected: false), leaving provider rows public-scoped (rejected: same violation, fixed for CRK already)                                   |
| 2026-09-26 | Open: unauthenticated-X25519 mechanism + `:216`-vs-`:29` wrap inconsistency — author-owned                                  | Verify-before-DH mechanism choice (`sign_kid`-mirror with TKT-186-pattern revocation flag vs stated MITM limit) needs the author + security review, not a prep edit; `:216` "session KEK" vs `:29` "KEK derived from CRK" likewise. Both recorded here with owners so Phase 3 cannot ship silently                                                                                                                                                                                                                                                               | Deciding the mechanism in prep (rejected: protocol-authentication choice needs author + reviewer, not supervisor synthesis)                                                    |
| 2026-09-26 | License verdicts: ring + pre-existing deps GREEN, no waiver                                                                 | ring 0.17.14 Apache-2.0 AND ISC (LICENSE, LICENSE-BoringSSL, LICENSE-other-bits in registry src); wasm-bindgen 0.2 MIT OR Apache-2.0 pre-existing (not newly added); getrandom 0.2.17/0.3.4 MIT OR Apache-2.0 pre-existing optional + ring transitive (no new direct dep). All GREEN tier, unmodified use, attributions kept — no waiver needed.                                                                                                                                                                                                                 | STOP on non-OSS-friendly dep (rule untriggered — every candidate GREEN)                                                                                                        |
| 2026-09-26 | License verdict: x25519-dalek =2.0.1 BSD-3-Clause GREEN, no waiver                                                          | LICENSE file + manifest agree (BSD-3-Clause); .crate sha256 c7e46832 matches Cargo.lock; transitives unify with already-locked versions (curve25519-dalek 4.1.3 BSD-3-Clause, rand_core 0.6.4 MIT/Apache, zeroize 1.9.0 Apache/MIT, serde pre-existing). GREEN tier, unmodified use — no waiver needed.                                                                                                                                                                                                                                                          | Hand-rolled X25519 (rejected: novel construction, forbidden); ring-only static DH (impossible — next row)                                                                      |
| 2026-09-26 | ring X25519 is ephemeral-only: static DH needs x25519-dalek (deviation)                                                     | Registry-src verified: EphemeralPrivateKey generate-from-RNG only, no from-bytes import; bytes() is #[cfg(test)] (downstream-unavailable); SecureRandom needs a pub(crate) sealed trait (no replay). TKT-125 stores private keys (provider wrapped_privkey, booking ephemeral wrapped priv, priv→pub), so pure ring cannot serve Flows 2–4. x25519-dalek static_secrets (clamping + ladder inside, was_contributory check) + ring (CSPRNG/HKDF/AEAD): standard primitives only.                                                                                  | Ephemeral-only ring DH (rejected: keys unpersistable, flows unservable); raw scalar mult (rejected: novel construction)                                                        |
| 2026-09-26 | Feature shape: default=[parser], parser gate, crypto gate, llm→parser                                                       | default=[parser] keeps default cargo build/test identical (proven: 45 lib + 1 integration tests pass before and after, baseline via path-scoped stash); parser gate (modules + serde/serde_json/tracing/tsify optional) lets --no-default-features --features crypto exclude all parser code and deps; llm implies parser so every historical feature combo compiles the same modules as before.                                                                                                                                                                 | Separate crypto crate (rejected: Option A decided — same crate); parser deps non-optional (rejected: they would bloat the crypto bundle)                                       |
| 2026-09-26 | Exclusion proof: crypto-only WASM ships zero parser code                                                                    | Structural: parser/deterministic modules behind #[cfg(feature=parser)] (lib.rs); crypto pkg parser.d.ts exports only the 6 crypto*\* fns (0 Model hits), default pkg the inverse (Model, 0 crypto* hits). Quantitative (release wasm32 .wasm): crypto-only 579878 B vs full 861882 B. Content: crypto-only binary has 0 hits for parser markers (safety string, REDACTED_EMAIL, blocked term) present in full.                                                                                                                                                   | Size-only argument (rejected: consistent-but-not-proof; markers + d.ts symbols carry the proof)                                                                                |
| 2026-09-26 | Vectors: RFC 7748 §6.1 + RFC 5869 TC1-prefix-32 green; transcription caught                                                 | DH both directions byte-equal to RFC K on native AND on-wasm (node smoke: ring JS-random path works); HKDF L=32 output equals first 32B of TC1 OKM (prefix-consistent Expand); tamper matrix asserts identical generic errors (no oracle). First draft hand-typed truncated X25519 vectors — the test failed loudly; corrected from rfc-editor.org text. Vectors are never trusted without a green run.                                                                                                                                                          | Trusting transcribed vectors (rejected: proven fallible above); L=42 HKDF surface (rejected: TKT-181 pins L=32 for all L1 derivations)                                         |
| 2026-09-26 | Non-scope held: no AC boxes checked; TS loader + JS fallback follow-ups                                                     | Zero TS touched (tsc trivially clean); no TS crypto loader wired — crypto pkg shares the parser crate-name outputs and wasm-pack 0.14 --out-dir/--release are broken on stable, so coexisting pkgs need a follow-up (rename or toolchain fix). JS fallback lib UNDECIDED; fallback-parity harness pending; testing/QA gates + phase-gate claims belong to their owners.                                                                                                                                                                                          | Loader against clobber-prone pkg/ (rejected: breaks parser path); AC boxes here (rejected: testing/QA + follow-ups own gates)                                                  |
| 2026-09-26 | (User directive) Client-side WASM crypto = Option A: parser crate, `ring` + `x25519-dalek`, feature-gated crypto-only build | Existing wasm-pack pipeline (parser precedent, TKT-108) + small binary + audited libs; ring alone proven insufficient for stored-key X25519 (ephemeral-only API), hence x25519-dalek (BSD-3, GREEN). Slice landed `8e7c422` (crypto-only 579,878 B vs full 861,882 B, 0 parser markers; 8/8 vectors; clippy clean) with gates GREEN (fmt RED proven toolchain drift, not slice-caused). Fallback lib + parity harness + TS loader remain follow-ups                                                                                                              | Option B Go-WASM (rejected: runtime size + new interop); Option C pure-JS (rejected for now: two-path parity burden + dep clearance pending — kept as fallback if WASM stalls) |
| 2026-09-26 | Phase-1 reconciliation: identity leg is WRAP not KDF — ticket "derive" wording superseded (frontend-dev) | TKT-181 identity-leg row resolves `verify`-which as WRAP (KDF rejected: `key-hierarchy-auth.md` states only unwrap mechanics for the L1 leg with zero KDF occurrences) and ADR-026 §§2/6 collapse to direct `KEK_identity`→CRK wrap (no `lt` layer). Where ticket Phase-1 items 2/4 ("wrap CRK with KEK derived from OPAQUE export key", "derive purpose-specific KEKs (identity, …)") conflict with these pins, the pins govern. Shipped: `KEK_identity` random-256 wrapped under `rootKEK` per P3 row 5 (vector W1 byte-tested through the TS loader + WASM) | Keep ticket wording (rejected: contradicts the accepted pins; HKDF over account-scoped `rootKEK` has no repo precedent and would need tenant-bound info that does not exist) |
| 2026-09-26 | Loader + pkg-coexistence choice: separate out-dirs + separate import path, `CryptoBackend` plug-in point, no JS fallback shipped (frontend-dev) | The crate name forces identical output filenames (`parser.js` / `parser_bg.wasm`), so out-dir separation — not a rename — is the coexistence mechanism: browser `--target web` build in `pkg-crypto/` aliased as `@csprng/crypto-wasm` (next.config webpack + turbopack), Jest `--target nodejs` build in `pkg-crypto-node/` loaded via the loader's injectable importer. wasm-pack 0.14 `--out-dir` is broken on stable (nightly-only `--artifact-dir`), so the build-then-move dance is the minimal solve (verified twice, 2026-09-26 takeover review: crypto-only web pkg exports exactly the 6 `crypto_*` fns, 0 `Model` symbols, 0 parser markers — the `safety: input rejected` string present in the full `.wasm` is absent from the crypto-only one; parser `pkg/` restored byte-identical after each build, sha256-compared). Callers depend on the `CryptoBackend` interface, so a future fallback (or WebCrypto backend) plugs in without touching ceremony code; no JS fallback is implemented (parity harness is a separate follow-up) | Rename crate/outputs (rejected: forks the established wasm-pack pipeline); loader against shared `pkg/` (rejected: clobbers the parser path); shipping a JS fallback now (rejected: two-path parity burden + dep clearance pending) |
| 2026-09-26 | Server-handoff contract DEFINED, not implemented — `tenant_{id}.users.wrapped_crk` opaque payload for TKT-141 S2 (frontend-dev) | Contract (`apps/web/src/lib/crk/handoff.ts`): `WrappedBlobHandoff` (`alg` AES-256-GCM, `version` 1, `wrap_kid` per §6 grammar, base64 nonce 12B + ct+tag) plus `PendingPinHandoff` markers for unpinned slots; server stores BYTEA/TEXT verbatim and never unwraps/derives (ADR-001 non-unwrap rule, ADR-026 §3). Staged in-memory only (no localStorage/indexedDB, least privilege) via `stageCrkHandoff`; zero fetch calls wired because no endpoint exists and the API surface belongs to TKT-141 S2 / TKT-188, not this slice | Wiring fetch now (rejected: invents API surface outside its owners); persisting staged blobs client-side (rejected: at-rest exposure with no transport to justify it) |
| 2026-09-26 | STOPPED: session / storage / audit purpose KEKs — no registry rows (owner security, via TKT-181 follow-on) (frontend-dev) | The registry pins only the identity leg (row 5, wrap) plus recording rows 1–4. Row-2 `user_KEK` is a recording-ephemeral label, NOT the L1 session purpose KEK — deriving L1 purpose KEKs from recording labels, or inventing fresh labels, is the exact cross-purpose confusion class the N1 negative guards. Nothing in this slice derives session/storage/audit KEKs | Invent labels now (rejected: forbidden confusion class); reuse recording labels for L1 purposes (rejected: same class, aliased constructions) |
| 2026-09-26 | STOPPED (partial): `wrapped_crk`-under-`KEK_identity` AAD purpose token AND `wrap_kid` `{purpose}` segment unpinned (owner security, via TKT-181 follow-on); mechanism ships, bytes do not (frontend-dev) | Acceptor note (1) requires a distinct purpose token for this construction when specified — row-5 `identity-crk-wrap` names the KEK_identity wrap and can never be reused here; note (2) makes the `{purpose}` kid segment a per-wrap label, so it is unpinned here too. Both slots therefore take ONE explicit caller token (`wrapCrkUnderKekIdentity`/`buildCrkWrapAad`, no default) and `buildCrkWrapAad` REFUSES the row-5 token in code; the enrollment entrypoint stages a pending-pin marker instead of bytes. Mechanism is vector-tested with an explicitly TEST-ONLY token (round-trip + tamper shape) | Reuse the row-5 token (rejected: aliases two constructions under one AAD purpose); invent a canonical token (rejected: confusion class — test-only tokens never leave tests) |
| 2026-09-26 | STOPPED: OPAQUE-export→`rootKEK` unpinned (owners TKT-070 / ADR-017, TKT-181 P5 residual (a)) — named `CrkBlockedError`, hook defers with zero seals (frontend-dev) | Pins start at `rootKEK` down; the hook must never invent a KDF over the hierarchy root. `deriveRootKekFromOpaqueExport` throws `CRK_ROOTKEK_UNPINNED` instead of deriving; `runPostEnrollmentCeremony` (called from `register/page.tsx` only AFTER `authEnrollFinish` succeeds) throws the first entry of `crkCeremonyBlockers()` — the enumeration covers BOTH unpinned steps so a half-pinned state cannot mint a key it could neither wrap nor recover — the page degrades to a `role=status` deferred note, and registration still redirects to login. Proven: hook rejects before any seal call (no partial writes), staged handoff stays null, both blocker codes asserted. OPAQUE protocol flow itself untouched | Ad-hoc export→KEK KDF now (rejected: unpinned construction over the hierarchy root); failing registration on ceremony deferral (rejected: enrollment already succeeded server-side — ceremony must never brick it) |
| 2026-09-26 | Vector-notation sharp edge: P4 "`0b`×32" means seq-from-`0x0b` (generator `seq`), NOT a repeat — caught by a loud test failure (frontend-dev) | First TS run read `0b`×32 as a `0x0b` repeat → R1/R2/B1 failed; the seq reading reproduces R1/R2/R3/B1/W1/A1 byte-exact through the real WASM module (TC1's `0b`×22 genuinely IS `rep`). R3 inputs (sess-01/art-01 + seq pubs) come from `/tmp/opencode/vecgen.go` (ground truth for the pinned output 92aeaa…) under the row-3 registry shape — the output asserted is the ticket-pinned value. TKT-125:212 discipline holds: vectors are never trusted without a green run | Leaving the notation ambiguous (rejected: the next worker trips identically — the reading is now recorded here and in the spec) |
| 2026-09-26 | Non-scope held: no AC boxes checked; `register/page.tsx` hook hunk left UNCOMMITTED (frontend-dev) | Gates belong to testing/security follow-ups (their owners check boxes). The page file carries the TKT-070 lane's uncommitted 509-line OPAQUE rewrite — staging it would commit another scope — so the hook hunk (post-`authEnrollFinish` ceremony call + deferred note) stays in-worktree, verified by the passing suite + clean `tsc`, with its location recorded here for co-staging. The `extractEnrollmentExportKey` seam in `opaque-client.ts` carries no other lane's dirt, so it IS committed with this slice and the page calls it when the hook lands. Least-privilege drive-by: removed a `console.log('finishResult:')` echoing the OPAQUE export key; the remaining `console.log(startResult)` (public protocol message) is the owning lane's to clear | Staging the whole file (rejected: commits another lane's scope); skipping the hook (rejected: scope item 1 requires the hook point wired) |
| 2026-09-26 | Review pass on the staged Phase-1 slice: two construction defects + one guard fixed before commit (frontend-dev) | Takeover review (rate-limit cutoff) re-checked the staged work against TKT-181 P1–P6 + ADR-026 §§2/6 and fixed three real defects. (1) `buildCrkWrapAad` hardcoded row 5's `…/kek/identity/v1` as the `wrapped_crk` kid, so two blobs needing DIFFERENT unwrap keys (rootKEK for row 5, KEK_identity here) would carry ONE kid — §6 requires the kid to select the derivation and reconstruct the AAD, and TKT-181 P5's REUSE recommendation ("bumped `wrap_kid` version") would name an ambiguous label; the kid now derives from the caller's token, so the two constructions cannot alias (a test asserts the kids differ). (2) The production hook gated on ONE unpinned step: had only the export→rootKEK pin landed, it would mint a `KEK_identity`/CRK pair that could neither be wrapped nor recovered (the export key is gone by then) while reporting success — `crkCeremonyBlockers()` now enumerates every unpinned step (`CRK_ROOTKEK_UNPINNED` + `CRK_WRAP_PURPOSE_UNPINNED`) and the hook fails closed on the first, both codes asserted. (3) `runCrkCeremony` handed the CSPRNG-truncated nonce to the AEAD unchecked; `freshNonce12` now fails closed unless the RNG yields 32 fresh bytes. Also added `keyMaterialBase64ToBytes` for the OPAQUE boundary (base64url, padded or not — the deferred page hunk's own `base64ToBytes(s.replace(/-/g,'+')…)` throws on an unpadded 43-char export key and would defer forever), corrected a doc contradiction in the vectors spec (header claimed R3 excluded while the case IS asserted, with generator-derived inputs), and fixed the "12 `crypto_` exports" miscount in the loader row above. Gates re-run green: 32 crk tests through the real WASM (R1/R2/R3/B1/W1/A1 byte-equal, tamper matrix single generic error, N1/N1b distinct), `tsc --noEmit` clean, eslint clean for the slice | Keeping the hardcoded `identity` kid (rejected: one kid for two unwrap keys); single-gate hook (rejected: a half-pinned state would report success having achieved nothing); unchecked nonce length (rejected: a degraded RNG must not yield a short nonce) |

## Acceptance criteria

**Migration policy compliance (Go-first):**

- [ ] New tables/columns defined as Bun model structs in `internal/models/*.go`
- [ ] Models registered in `PublicModels()` or `TenantModels()` (as appropriate)
- [ ] Migration `.sql` files autogenerated via `migrate diff` (NOT handwritten)
- [ ] Bun model and SQL files are in-sync (model fields ≡ SQL columns)
- [ ] Migration files committed alongside the model code in the same commit
- [ ] RLS policies written in Go code (`internal/db/rls.go`), not hand-written SQL

**Functional:**

- [ ] CRK generated at onboarding, wrapped by OPAQUE KEK
- [ ] Purpose KEKs derived (identity, session, storage, audit)
- [ ] Consumer PII encrypted with long-term key (ciphertext_lt)
- [ ] Consumer can decrypt own data with long-term key
- [ ] Provider X25519 long-term keypair generated client-side
- [ ] Provider privkey wrapped with session KEK, stored in Postgres
- [ ] Provider pubkey stored in Postgres
- [ ] Ephemeral Consumer X25519 keypair generated per booking
- [ ] DHKE shared secret derived correctly (both sides match)
- [ ] PII re-encrypted with shared_secret at booking (ciphertext_ephemeral)
- [ ] ciphertext_lt retained for backup/recovery
- [ ] Provider can decrypt PII with long-term privkey + ephemeral consumer pubkey
- [ ] Unmask event logged to audit trail
- [ ] Booking cancel → ephemeral keys destroyed
- [ ] Session key ratchet per epoch (live media)
- [ ] WASM crypto module compiles for wasm32 + JS fallback
- [ ] CRK rotation on auth-method change (password → passkey)
- [ ] No OpenBao dependency for L1 flows
- [ ] Server never sees plaintext PII, private keys, or shared secrets

## Verification

Per-phase gates. No phase's gate may be satisfied by a `verify` item; `verify` items name owners, never assertions.

- **Unit (vectors + build, Phases 1–4):** X25519 RFC 7748 §6.1 test vectors, both DH directions byte-equal; AES-256-GCM round-trip + tamper rejection (modified ciphertext/tag/nonce → generic error, no oracle). KDF/AEAD/label/AAD vectors are **gated on TKT-181 pins** (`verify`, owner security) — until TKT-181 lands, unit tests pin X25519/GCM only and assert no HKDF/label construction ships.
- **WASM (Phases 1–4):** `wasm32` build + JS-fallback parity run on identical vectors (fallback must match, never weaken). Exact toolchain command is `verify` (owner frontend-dev) — no command is asserted here until pinned.
- **Integration (Go, all phases, repo QA gate, workdir `apps/core`):** `go test ./... -coverprofile=coverage.out` + `go tool cover -func=coverage.out` (≥60% on touched `internal/` packages) + `go vet ./...` clean, per AGENTS.md QA gate. Postgres proof: `tenant_{slug}.bookings` holds ciphertext-only columns — wrapped-only SELECT assertion (ciphertext columns present, no plaintext-PII column present); Bun model ≡ SQL columns, same-commit migration (`migrate diff`, never handwritten). Tenant-table scoping is proven by `TenantModels()` registration + the three existing gates (`models_test.go:72`, `:95`, `tenant_tables_test.go:193`) — **RLS is correctly NOT required for schema-per-tenant tables** (ADR-004:26; ADR-026:100); RLS-in-Go applies to anchor/public tables only (owner TKT-141 guard), never to L1 tenant tables.
- **Audit proof (Phase 4):** unmask emits a signed record via `AuditLogger.Log`, `Verify` true, at-rest tamper → `Verify` false — TKT-126 `30ca19a` live pattern (incl. `TEST_LIVE_TRANSIT=1` + live OpenBao + tenant-DB env precedent). Event shape follows the unmask-owner row (TKT-143:100-104 conventions).
- **Negative proof for "server never sees plaintext" (AC):** (1) repo-wide grep over server paths (`apps/core`, `apps/gateway`) for PII/plaintext/privkey/shared-secret patterns → zero hits, CI-gated; (2) test asserting decrypt/unwrap failures are generic (no oracle distinguishing wrong-key vs corrupt vs missing); (3) encrypt-or-DB-failure aborts with no partial write; empty ciphertext never persisted; (4) server test role SELECTs booking rows and asserts inability to derive plaintext (no key material in row, no unwrap endpoint exists — cf. ADR-026:73-74 rejected server-side unwrap).
- **E2E (Playwright, Phase-gated, NOT runnable yet):** harness exists (`apps/web-e2e/playwright.config.mts`, `src/auth/*.spec.ts` precedent; TKT-107 auth-flow browser tests, TKT-108 WASM integration, TKT-155d e2e). Booking-PII e2e spec path pinned at build time (`verify`, owner frontend-dev — assert the path only when the file exists). **Gate:** not runnable until the Phase 0 plaintext booking flow exists (TKT-188 + TKT-153 merge).

## Risks / open questions

- WASM bundle size impact of crypto library (X25519 + AES-256-GCM)
- Booking flow latency: decrypt → generate ephemeral → DHKE → re-encrypt → store
- Storage overhead: 2 ciphertexts per booking (ciphertext_lt + ciphertext_ephemeral)
- Online requirement: Consumer MUST be online at booking to re-encrypt
- Ephemeral key storage: Stored in Postgres alongside booking metadata (wrapped with consumer long-term key)
- Recovery: provider loses device → how to recover booking keys? (Need Provider key backup/recovery ceremony)
- Audit log schema for unmask events — decided: 125-self-spec per the unmask-owner decision row (event shape under TKT-143:100-104 conventions, `AuditLogger.Log` surface, server-observed endpoint)
- Postgres backup security — wrapped keys in backups are ciphertext but still need protection
- Future hardening: OpenBao for L1 key storage (per-service policies, audit trail for unwrap attempts) — deferred
- Owned open items (prep-owned, `verify` — none gate promotion-prep, all gate their phase): WASM normative choice (owner frontend-dev, acceptor security); KDF/label/identity-leg values (TKT-181, draft — Phase 1–2 gate); `tenant_{id}.users` substrate (TKT-141, open owner TBD — Phase 1 has no table until it lands); TKT-128:9 reciprocal "Depends on TKT-125" pointer (flagged for TKT-128 owners — tombstone says informational); provider-recovery ceremony for device loss (open — Flow 4 assumes consumer-LT availability); TKT-051:32/62 forward-references `ciphertext_lt` (converges under TKT-188 AC-C7 — sequence contracts before TKT-051 build)
