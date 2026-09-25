# Ticket: L1 — Client Root Key (CRK) and booking PII blinding

- **Type:** feature
- **Tags:** frontend, security, backend
- **Status:** draft
- **Responsible agent:** frontend-dev, backend-dev (coordinated)
- **Created:** 2026-09-19
- **Depends on:** `docs/tickets/TKT-124-l2-tenant-root-key.md` (done), TKT-126 Phase-2 `AuditLogger.Log/Verify` surface only (live `30ca19a`; handlers/relay explicitly non-deps)
- **Neighbor (not a gate):** `docs/tickets/TKT-128-pii-at-rest-impl.md` — L3-steady-state deleted the re-wrap wait (TKT-128 tombstone: "no TKT-125 wait"); 125 consumes no 128 artifact (L3 `pii-email` vs L1 DHKE are disjoint purposes, no bridge without its own ADR)
- **ADR prerequisite:** `docs/adr/ADR-001-e2ee-key-hierarchy.md` (accepted; 2026-09-22 wrapped-at-client L1 escrow delta, `1809fec`) and `docs/adr/ADR-026-recording-key-hierarchy.md` (draft; recording CRK→SRK→recDEK hierarchy) — acceptance required before Phase 1+ implementation starts
- **Linked sessions:** `docs/sessions/2026-09-19.md`, `docs/sessions/2026-09-26.md` (readiness review 02:17 + polish framing)
- **References:** `docs/architecture/key-hierarchy-auth.md` (CRK definitions), `docs/architecture/crypto-layers.md`, `docs/architecture/key-hierarchy-lifecycle.md`, `docs/adr/ADR-001-e2ee-key-hierarchy.md` (E2EE scope + non-unwrap rule + escrow exception)

## Goal

Implement L1 client-side key infrastructure: Client Root Key (CRK) wrapped by auth mechanisms, per-booking **ephemeral DHKE** for PII blinding with **forward secrecy** and **audited access**.

**Storage principle:** L1 keys and secrets live in **Postgres only** (Core-owned). OpenBao is reserved for L2/TRK + platform secrets.

## Background / context

**Current state:** L1 is defined in `key-hierarchy-auth.md` but not implemented. CRK is wrapped by OPAQUE/Passkey and derives per-purpose KEKs. Booking PII (names, contact info) must be blinded at rest with provider able to unmask on-demand (audited).

**Pattern:**

- CRK = account-scoped, account-lifetime, wrapped by auth KEK (OPAQUE/Passkey)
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
5. Re-encrypt plaintext with shared_secret (AES-256-GCM) → ciphertext_ephemeral
6. INSERT booking (
     ciphertext_ephemeral,
     ephemeral_consumer_pubkey,
     ephemeral_consumer_wrapped_privkey,  ← wrapped with consumer long-term key
     ciphertext_lt  ← kept for backup
   )
```

### Flow 3: Provider views session (decrypt on-demand)

```
1. Fetch ephemeral_consumer_pubkey + ciphertext_ephemeral from booking
2. shared_secret = X25519(provider_longterm_privkey, ephemeral_consumer_pubkey)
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
| `public.providers.id`                                       | Provider UUID                                                                                                                                                             | Postgres |
| `public.providers.slug`                                     | Slug-shaped identifier (e.g. `p_4h8s`) for indexed search                                                                                                                 | Postgres |
| `public.providers.wrapped_privkey`                          | Provider long-term privkey                                                                                                                                                | Postgres |
| `public.providers.pubkey`                                   | Provider long-term pubkey                                                                                                                                                 | Postgres |
| `public.providers.default_schedule_id`                      | Default schedule UUID                                                                                                                                                     | Postgres |
| `tenant_{slug}.provider_schedules`                          | Multiple schedules per provider                                                                                                                                           | Postgres |
| `tenant_{slug}.bookings.ciphertext_ephemeral`               | DHKE encrypted PII                                                                                                                                                        | Postgres |
| `tenant_{slug}.bookings.ephemeral_consumer_pubkey`          | Ephemeral consumer pubkey                                                                                                                                                 | Postgres |
| `tenant_{slug}.bookings.ephemeral_consumer_wrapped_privkey` | Ephemeral consumer privkey (wrapped with consumer long-term key)                                                                                                          | Postgres |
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

> **Staleness note 2026-09-26:** items 1–2 below name TKT-106h/106c, cut 2026-09-19 before the ADR-007 engine decomposition (2026-09-22). Current equivalents: schema = TKT-142 (done) → TKT-149 (done) → TKT-154 (done); slot matching = TKT-147 (done) → TKT-153 (in-progress, unmerged). 106b exclusion rationale stands. Relationship is a mutual interface — **125 owns the key columns, the engine owns rows and flows** — not a one-way dependency. Booking CRUD endpoints + ADR-007 §2/§3 saga implementation have **no ticket yet**; Phase 0 testability ("booking flow works with plaintext PII") waits on that ticket plus 153 merge.

1. TKT-106h — scheduling engine schema (availability_blocks, provider schedules) [→ now TKT-142/149/154, landed]
2. TKT-106c — basic slot matching (time-window overlap, NO semantic search) [→ now TKT-147/153, 153 unmerged]
3. Booking state machine (ADR-007 core: PENDING → HELD → CONFIRMED) [spec accepted; code missing — needs CRUD/saga ticket]
4. Booking CRUD endpoints (basic flow without PII encryption) [missing — needs CRUD/saga ticket]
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

| Date       | Decision                                                                       | Reasoning                                                                                                                                                                                                    | Alternatives rejected                                                                                                      |
| ---------- | ------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-19 | CRK wrapped by OPAQUE export key                                               | Auth-method agnostic; Passkey PRF can also unwrap                                                                                                                                                            | Direct CRK storage (rejected: plaintext on server)                                                                         |
| 2026-09-19 | Own-data uses Consumer long-term key (symmetric)                               | Simple, no DHKE needed for own data                                                                                                                                                                          | DHKE for own data (rejected: unnecessary complexity)                                                                       |
| 2026-09-19 | Booking uses ephemeral DHKE (per-booking X25519)                               | Forward secrecy; compromise doesn't affect other bookings                                                                                                                                                    | Static DHKE (rejected: no forward secrecy), Double encryption (rejected: more storage, more compute)                       |
| 2026-09-19 | ciphertext_lt retained for backup                                              | Recovery if ephemeral key lost; long-term key always available                                                                                                                                               | Delete after booking (rejected: no recovery path)                                                                          |
| 2026-09-19 | L1 keys stored in Postgres only                                                | Core owns DB solely; no privilege boundary to enforce via Vault; simpler                                                                                                                                     | OpenBao KVv2 (rejected: adds Vault dependency for booking flows)                                                           |
| 2026-09-19 | AES-256-GCM for PII encryption                                                 | Standard AEAD; nonce uniqueness via random 96-bit                                                                                                                                                            | ChaCha20-Poly1305 (rejected: no hardware accel in all browsers)                                                            |
| 2026-09-19 | Pubkey in Postgres (not secret)                                                | Fast lookup, RLS-scoped, Core-owned                                                                                                                                                                          | OpenBao Transit (rejected: public data doesn't need KMS)                                                                   |
| 2026-09-22 | Phase 0 scope: no 106b dependency                                              | Catch-22: 125→106c→106b→125. Resolved: basic bookings don't need semantic search (106b). Phase 0 = availability schema + basic slot matching (time-window overlap only). PII encryption deferred to Phase 3. | Require 106b before bookings (rejected: blocks MVP), require PII encryption before bookings (rejected: breaks testability) |
| 2026-09-22 | Phase 3 (booking DHKE) requires scheduling engine                              | Booking PII blinding cannot be tested without a working booking flow. TKT-106h (scheduling schema) + TKT-106c (slot matching) must be complete before Phase 3 can be implemented or tested.                  | Test PII blinding in isolation (rejected: booking flow is the real consumer; integration test needs actual bookings)       |
| 2026-09-26 | De-stale deps: 128 to neighbor, 126 narrowed to Log surface                    | L3-steady-state deleted the re-wrap wait (TKT-128 tombstone: no 125 wait; disjoint purposes, no bridge); unmask needs only live `AuditLogger.Log/Verify` (`30ca19a`), not handlers/relay/B1                  | Keep 128/126 as blocking deps (rejected: gates work that 125 never consumes; contradicts the tombstone and the live pin)   |
| 2026-09-26 | CRK re-scoped to `tenant_{id}.users` per ADR-025 §6 / ADR-026:88               | `public.users` pattern correlates identity at rest incl. backups; anchor holds routing only (schema-test enforced)                                                                                           | Keep public scope (rejected: doctrine violation flagged at ADR-026:88)                                                     |
| 2026-09-26 | Phase 0 annotated stale; interface framed (125 owns columns, engine owns rows) | 106h/106c predate the ADR-007 decomposition and their content moved to 142/149/153/154; CRUD/sagas have no ticket yet so testability gating stays honest                                                     | Rewrite Phase 0 as already-satisfied (rejected: no CRUD/saga code exists; claiming readiness would be false)               |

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

Phased gates (concrete commands; e2e gated on Phase 0 engine, which is not ready):

- **Unit (vectors + build):** X25519 RFC 7748 §6.1 test vectors both directions; AES-256-GCM round-trip + tamper rejection; KDF/AEAD pins asserted once specified. WASM: `wasm32` build command + JS-fallback parity run on identical vectors (fallback must match, never weaken).
- **Integration (Go, per repo QA gate):** `go test ./... -coverprofile=coverage.out` + `go tool cover` (≥60% touched `internal/`), `go vet ./...` clean. Postgres proof: `tenant_{slug}.bookings` holds ciphertext-only columns (wrapped-only SELECT assertion, no plaintext column present); RLS scoping per `internal/db/rls.go`. Audit proof: unmask emits signed record, `Verify` true, tampered false (TKT-126 `30ca19a` pattern).
- **Negative proof for "server never sees plaintext" (AC):** repo-wide grep for plaintext/PII in server paths + test asserting decrypt failures are generic (no oracle), encrypt/DB failure aborts, empty ciphertext never persisted.
- **E2E (Playwright, Phase 0-gated):** booking flow with PII blinding per `apps/web-e2e` harness precedent (TKT-107/108, TKT-155:21); spec path pinned at build time. Not runnable until plaintext booking flow exists.

## Risks / open questions

- WASM bundle size impact of crypto library (X25519 + AES-256-GCM)
- Booking flow latency: decrypt → generate ephemeral → DHKE → re-encrypt → store
- Storage overhead: 2 ciphertexts per booking (ciphertext_lt + ciphertext_ephemeral)
- Online requirement: Consumer MUST be online at booking to re-encrypt
- Ephemeral key storage: Stored in Postgres alongside booking metadata (wrapped with consumer long-term key)
- Recovery: provider loses device → how to recover booking keys? (Need Provider key backup/recovery ceremony)
- Audit log schema for unmask events (separate ticket or inline?)
- Postgres backup security — wrapped keys in backups are ciphertext but still need protection
- Future hardening: OpenBao for L1 key storage (per-service policies, audit trail for unwrap attempts) — deferred
