# Foundational Infrastructure — Platform Must-Haves Before Business Features

> **Purpose**: Document all foundational ADRs, architecture docs, and implementation tickets that **must be completed before any business-facing feature** (marketplace, booking, search, settlement) ships.
> **Created**: 2026-09-19
> **References**: `docs/architecture/crypto-layers.md`, `docs/architecture/key-hierarchy-lifecycle.md`, `docs/architecture/key-hierarchy-auth.md`, `docs/architecture/audit-trails.md`

---

## 1. Current state

The workspace has extensive architecture documentation defining the security model, but implementation is partial:

| Layer                | Status             | What exists                                  | What's missing                                        |
| -------------------- | ------------------ | -------------------------------------------- | ----------------------------------------------------- |
| **L4 TDE**           | ✅ Partial         | pg_tde configured                            | —                                                     |
| **L3 Platform keys** | ⚠️ Partial         | mTLS works, PKI certs                        | No real data encrypted                                |
| **L2 Tenant keys**   | ❌ Not implemented | OpenBao Transit path created at provisioning | TRK generation, KEK/DEK lifecycle, rotation, offboard |
| **L1 Client keys**   | ❌ Not implemented | `key-hierarchy-auth.md` defines CRK          | CRK wrapping, booking DHKE, PII blinding              |
| **Blind indexes**    | ❌ Not implemented | `crypto-layers.md` defines construction      | Actual implementation deferred to ADR-001             |
| **Audit trails**     | ❌ Not implemented | `audit-trails.md` defines schema + signing   | Schema deployment, Ed25519 signing, library, API      |

---

## 2. Foundational ADRs (must be accepted)

| ADR         | Topic                                                                         | Status       | Gates implementation                                |
| ----------- | ----------------------------------------------------------------------------- | ------------ | --------------------------------------------------- |
| **ADR-001** | E2EE key hierarchy (L1-L4), AEAD/ratchet, blind-index construction            | draft        | Blind-index construction for search (TKT-106c/106d) |
| **ADR-019** | Server semantic retrieval (pgvector ANN, embedding model, index construction) | **accepted** | Ready for TKT-106b                                  |
| **ADR-021** | Encrypted query transport (DHKE async handshake, key mailbox)                 | draft        | Deferred to prod hardening; not a blocker           |

---

## 3. Foundational docs (must be implemented)

| Doc                          | Section                                                       | Implementation status    |
| ---------------------------- | ------------------------------------------------------------- | ------------------------ |
| `crypto-layers.md`           | L1-L4 layer definitions                                       | L1, L2 not implemented   |
| `key-hierarchy-lifecycle.md` | L2 KEK/DEK lifecycle, rotation, offboard ceremonies           | Doc only, no code        |
| `key-hierarchy-auth.md`      | Auth-to-KEK boundary (OPAQUE/Passkey → KEK → rootKEK)         | Doc only, no code        |
| `tenancy-data.md`            | Data classification, blind-index usage, per-tenant encryption | Doc only, no enforcement |
| `audit-trails.md`            | Append-only signed audit log, Ed25519 signing, retention      | Doc only, no code        |
| `table-schemas.md`           | `audit_log` table schema                                      | Not deployed             |

---

## 4. Foundational tickets (implementation order)

| Order | Ticket      | Layer | Description                                                   | Owner                      | Status |
| ----- | ----------- | ----- | ------------------------------------------------------------- | -------------------------- | ------ |
| 1     | **TKT-126** | Audit | Audit trail implementation (schema + signing + library + API) | backend-dev                | draft  |
| 2     | **TKT-124** | L2    | Tenant Root Key infrastructure (OpenBao Transit)              | backend-dev                | draft  |
| 3     | **TKT-125** | L1    | Client Root Key + booking PII blinding                        | frontend-dev + backend-dev | draft  |

### 4.1 Dependencies between foundational tickets

```
TKT-126 (Audit) ──────────────────────────┐
                                          │
TKT-124 (L2 TRK) ─── no dependency ──────┼──► TKT-125 (L1 CRK + booking PII)
                                          │         │
                                          │         └── needs audit for unmask logging
                                          │
                                          └── TKT-125 can proceed once audit is ready
```

- **TKT-126** and **TKT-124** can run in parallel (different storage, different owners)
- **TKT-125** depends on TKT-126 (audit trail needed for booking unmask events)
- **TKT-125** can proceed concurrently with TKT-124 (different storage: Postgres vs OpenBao)

---

## 5. Storage architecture

### 5.1 L1 keys (individual/client)

| Data                       | Storage              | Owner | Why                                                                   |
| -------------------------- | -------------------- | ----- | --------------------------------------------------------------------- |
| `pubkey`                   | Postgres (Core-only) | Core  | Not secret, fast lookup                                               |
| `wrapped_privkey`          | Postgres (Core-only) | Core  | Core owns both DB and wrapping keys; no privilege boundary to enforce |
| `ciphertext` (booking PII) | Postgres (Core-only) | Core  | Already encrypted                                                     |
| `wrapped_crk`              | Postgres (Core-only) | Core  | CRK wrapped by auth KEK, never plaintext                              |

**Rationale:** Core owns Postgres access solely. L1 keys don't need Vault — they're wrapped client-side and stored as ciphertext in Core-owned DB. OpenBao is for platform-level secrets only.

### 5.2 L2 keys (tenant/org)

| Data                    | Storage                            | Owner            | Why                                  |
| ----------------------- | ---------------------------------- | ---------------- | ------------------------------------ |
| TRK (Tenant Root Key)   | OpenBao Transit                    | Platform secrets | Never leaves Transit; non-exportable |
| KEKs (per purpose)      | OpenBao Transit (derived from TRK) | Platform secrets | Key isolation by purpose             |
| DEKs (per org, purpose) | Wrapped by KEK, stored in envelope | Core             | Ciphertext only                      |

**Rationale:** TRK generated by OpenBao Transit engine at tenant onboarding. Transit handles rotation, re-wrapping KEKs transparently. Services never see TRK bytes.

### 5.3 Platform secrets

| Data                  | Storage       | Owner            |
| --------------------- | ------------- | ---------------- |
| Env vars              | OpenBao KVv2  | Platform secrets |
| PKI certs             | OpenBao KVv2  | Platform secrets |
| Service identity keys | OpenBao Transit (the KMS); sealed at rest with SOPS/age (L3) | Platform secrets |

---

## 6. Key lifecycle overview

### 6.1 CRK (Client Root Key) — L1

```
Onboarding:
1. OPAQUE/Passkey enrollment → export key / PRF
2. Derive KEK from auth event
3. Generate CRK (256-bit random, client-side)
4. Wrap CRK with KEK → ciphertext
5. INSERT INTO users (id, wrapped_crk) — Postgres

Session:
1. User authenticates → KEK derived
2. Unwrap CRK client-side
3. Derive purpose KEKs: identity, session, storage, audit
```

### 6.2 TRK (Tenant Root Key) — L2

```
Tenant onboarding (extends TKT-048 provision-slug):
1. provision-slug runs → creates OpenBao transit path
2. OpenBao Transit engine generates TRK (256-bit random, non-exportable)
3. TRK lives in Transit for tenant lifetime

Key derivation:
1. TRK derives per-purpose KEKs: identity, storage, audit, booking
2. KEKs derive DEKs per (org, purpose)
3. DEKs wrap data envelopes
```

### 6.3 Audit signing key — L3

```
Deployment:
1. Generate Ed25519 keypair for audit signing
2. Private key sealed in SOPS/age (L3)
3. Public key distributed to all runtimes

Per audit record:
1. Canonical JSON of audit fields
2. Sign with Ed25519 private key
3. Store signature in audit_log table
```

---

## 7. Blocked business features

These tickets depend on foundational infrastructure completion:

| Ticket   | Description               | Blocked by            | Why                                  |
| -------- | ------------------------- | --------------------- | ------------------------------------ |
| TKT-106b | Server semantic retrieval | TKT-124 (L2)          | Needs tenant-scoped pgvector ANN     |
| TKT-106c | Availability search       | ADR-001 (blind-index) | Needs searchable encryption          |
| TKT-106d | Graph/relation enrichment | ADR-001 (blind-index) | Needs searchable encryption          |
| TKT-049  | Tenant journey impl       | TKT-124 (L2)          | Needs tenant key provisioning        |
| TKT-050  | Provider journey impl     | TKT-125 (L1)          | Needs provider keypair, PII blinding |
| TKT-051  | Client journey impl       | TKT-125 (L1)          | Needs CRK, booking DHKE              |
| TKT-093  | Marketplace settlement    | TKT-124 (L2)          | Needs tenant-scoped settlement data  |
| TKT-106g | End-to-end integration    | All foundational      | Depends on entire pipeline           |
| TKT-106i | Benchmark spike           | TKT-125 (L1)          | Needs real booking data              |

---

## 8. Implementation order recommendation

### Phase 1: Audit + L2 (parallel, ~2-3 weeks)

- TKT-126: Audit trail implementation
- TKT-124: L2 TRK infrastructure

### Phase 2: L1 (depends on audit, ~1-2 weeks)

- TKT-125: CRK + booking PII blinding

### Phase 3: Business features (once foundational complete)

- TKT-106b-g: Search pipeline
- TKT-049/050/051: Journeys
- TKT-093: Marketplace

---

## 9. Open questions

1. **ADR-001**: Should blind-index construction be extracted to a separate ADR to unblock search? Current ADR-001 is broad (L1-L4 + AEAD + ratchet + blind-index).
2. **Multi-device**: TKT-114 raised multi-device session concerns. How do CRKs work across devices? (L1 derivation may need per-device keys.)
3. **Recovery**: Provider loses device → how to recover booking keys? (Recovery key wrapping? Shamir split?)
4. **Audit log volume**: Append-only audit_log table in every tenant schema — what's the archival strategy?

---

## 10. Decision log

| Date       | Decision                     | Reasoning                                                                                          | Alternatives rejected                                                       |
| ---------- | ---------------------------- | -------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------- |
| 2026-09-19 | Audit trails before L1       | Booking unmask must be audited; no point implementing L1 without audit logging                     | L1 first, add audit later (rejected: retrofitting audit is error-prone)     |
| 2026-09-19 | L1 keys in Postgres          | Core owns DB access solely; wrapped ciphertext at rest; no privilege boundary to enforce via Vault | OpenBao for L1 (rejected: adds Vault dependency, Core owns both)            |
| 2026-09-19 | L2 keys in OpenBao Transit   | Platform secrets already in Vault; per-service policies; audit trail; TRK never leaves Transit     | Postgres for L2 (rejected: KEK material should be in KMS, not app DB)       |
| 2026-09-19 | TKT-126 before TKT-125       | Audit needed for booking unmask events                                                             | Parallel (rejected: TKT-125 would ship without audit, violating compliance) |
| 2026-09-19 | TKT-124 and TKT-126 parallel | Different storage, different owners, no dependency                                                 | Sequential (rejected: unnecessarily slows delivery)                         |
