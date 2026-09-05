# Key hierarchy and lifecycle

> **Ownership**: security + architect — owns key hierarchy, rotation cadences, and ceremony workflows.
> **Crossrefs**: `crypto-layers.md` (L1-L4 layer definitions), `module-subsystem.md` (OpenBao sidecar), `license-policy.md` (OpenBao MPL-2.0 cleared).
> **ADR**: ADR-001 — AEAD and ratchet constructions deferred to ADR; this doc covers the structural hierarchy and lifecycle.

---

## 1. Overview

```
L1 (session keys)
└── Ephemeral per-session, ratcheted per epoch
    └── Held by session endpoints only; platform never sees them

L2 (tenant keys)  ←── KEKs live in OpenBao Transit (non-exportable)
├── Tenant KEK (master wrapping key per tenant)
│   └── Wraps DEKs, never wraps data directly
├── DEK per (org, purpose)  ←── services handle wrapped DEKs only
│   └── encrypts data; re-encrypted on rotation, ciphertext untouched
└── Blind-index keys per (field, purpose)
    └── keyed hash for searchable encrypted fields

L3 (platform keys)  ←── sealed with SOPS/age
├── Service identity keys (mTLS)
├── Signing keys (audit log signatures)
└── Infra credentials (cross-service)

L4 (TDE)  ←── host/storage subsystem
├── Postgres TDE (data-at-rest)
└── LUKS volume encryption
```

The hard non-unwrap rule holds: **L4 never yields L3, L3 never yields L2, L2 never yields L1**.

---

## 2. Key hierarchy

### 2.1 Key types

| Type                          | Layer | Storage                              | Exportable           | Rotation                         |
| ----------------------------- | ----- | ------------------------------------ | -------------------- | -------------------------------- |
| **Session key** (Ephemeral)   | L1    | Client memory only                   | Never                | Per-session or per-epoch         |
| **DEK** (Data Encryption Key) | L2    | Encrypted by KEK, stored in envelope | Never (wrapped only) | Per-purpose policy (30–365 days) |
| **KEK** (Key Encryption Key)  | L2    | OpenBao Transit (non-exportable)     | Never                | Yearly + on offboard             |
| **Blind-index key**           | L2    | OpenBao Transit (non-exportable)     | Never                | Per-field, yearly                |
| **Platform key**              | L3    | SOPS/age encrypted files             | Never (sealed)       | 90 days + on incident            |
| **TDE key**                   | L4    | LUKS/host keyring                    | Host-only            | Per compliance schedule          |

### 2.2 Key ID convention

```
kid format:

L2 KEK:       tenant/{tid}/kek/v{n}
L2 DEK:        tenant/{tid}/org/{oid}/deks/{purpose}/v{n}
L2 blind-idx:  tenant/{tid}/org/{oid}/blind/{field}/{purpose}/v{n}
L3 platform:   platform/{service}/{keytype}/v{n}
```

Rules:

- `tid`, `oid` are opaque random IDs (e.g. `t_9f3k`, `o_7q2m`) — never slugs or names
- `/v{n}` is the version segment; absent means latest
- `kid` values are log-safe; key bytes never are
- Old versions remain decryptable during rotation; destroyed after ceremony completes

### 2.3 Independent provider namespace

Independent providers share the DEK path structure but under a disjoint namespace:

```
tenant/{tid}/org/provider:{provider_id}/deks/{purpose}/v{n}
```

- Solo provider gets equivalent envelope scoping as an org
- `provider:` prefix prevents collision with org IDs
- OpenBao policy authorizes exact `kid` prefix for the provider's scope only

---

## 3. Key lifecycle

### 3.1 KEK lifecycle

```
                    ┌─────────────┐
                    │  PRE-ACTIVE │  (created, not yet in use)
                    └──────┬──────┘
                           │ activate()
                           ▼
                    ┌─────────────┐
              ┌─────│   ACTIVE    │──┐
              │     └─────────────┘  │
              │                      │ rotate() or offboard()
              │                      │
              ▼                      ▼
       ┌──────────────┐      ┌─────────────┐
       │  SUPERSEDED  │      │  DESTROYING  │
       └──────┬───────┘      └──────┬──────┘
              │                     │
              │ keep for           │ dual-control
              │ decryption of      │ ceremony
              │ old DEKs          │ + audit
              ▼                     ▼
       ┌──────────────┐      ┌─────────────┐
       │   ARCHIVED   │      │  DESTROYED  │
       └──────────────┘      └─────────────┘
```

**States**:
| State | Can decrypt | Can wrap DEK | Notes |
|-------|-----------|-------------|-------|
| `pre-active` | No | No | Not yet authorized |
| `active` | Yes | Yes | In production use |
| `superseded` | Yes (old DEKs) | No | Rotation complete; kept for decryption |
| `destroying` | Yes | No | Dual-control ceremony in progress |
| `archived` | Yes (old DEKs) | No | Retention period met |
| `destroyed` | No | No | Key material wiped |

### 3.2 DEK lifecycle

```
              ┌─────────────┐
              │  GENERATED  │  (new key material created)
              └──────┬──────┘
                     │ wrap() with current KEK
                     ▼
              ┌─────────────┐
              │   ACTIVE    │  (in use for encryption)
              └──────┬──────┘
                     │ rotate() or offboard()
                     ▼
              ┌─────────────┐
              │SUPERSEDED (r)│  (re-encrypted by new DEK)
              └──────┬──────┘
                     │ ciphertext re-encrypted
                     │ old DEK destroyed
                     ▼
              ┌─────────────┐
              │  DESTROYED  │  (key material wiped)
              └─────────────┘
```

**Rotation rule**: A DEK rotation re-encrypts the ciphertext (not just re-wrapped). This is the key difference from KEK rotation, which only re-wraps DEKs without touching ciphertext.

### 3.3 Blind-index key lifecycle

Same as DEK lifecycle, with additional constraint:

- Blind-index keys are **purpose-scoped** to one field + one purpose
- A breach of one blind-index key exposes only that field's search capability, not other fields

---

## 4. Rotation cadences

| Key type                      | Cadence                   | Trigger                        |
| ----------------------------- | ------------------------- | ------------------------------ |
| L1 session key                | Per session or per epoch  | Session start / epoch boundary |
| L2 DEK                        | 30–365 days (per purpose) | Calendar + purpose policy      |
| L2 KEK                        | 365 days                  | Calendar                       |
| L2 KEK (on offboard)          | Immediate                 | Org or provider offboard       |
| L2 blind-index key            | 365 days                  | Calendar                       |
| L3 platform key               | 90 days                   | Calendar                       |
| L3 platform key (on incident) | Immediate                 | Personnel/host compromise      |
| L4 TDE key                    | Per compliance            | Compliance schedule            |

---

## 5. Key ceremonies

### 5.1 KEK rotation ceremony

```
1. Generate new KEK in OpenBao Transit (non-exportable)
2. Authorize new KEK for wrap operation
3. Re-wrap all DEKs with new KEK (ciphertext unchanged)
4. Mark old KEK as superseded
5. Dual-control approval required to proceed past step 3
6. Audit log: both KEK versions, DEK re-wrap count, approver identities
7. After retention period: destroy old KEK (dual-control)
```

### 5.2 Org/provider offboard ceremony

```
1. Freeze all active DEKs for the org/provider
2. Re-wrap all DEKs under a recovery KEK (escrowed)
3. Mark all KEKs as destroying
4. Dual-control ceremony to destroy KEKs and DEKs
5. Audit log: offboarded identity, key count destroyed, approver identities
6. Confirm no residual key material in OpenBao Transit
```

### 5.3 DEK rotation ceremony

```
1. Generate new DEK
2. Re-encrypt all ciphertext under new DEK
3. Wrap new DEK with current KEK
4. Store new envelope
5. Mark old DEK as superseded
6. After re-encryption complete: destroy old DEK
```

---

## 6. OpenBao Transit configuration

### 6.1 Key paths

```
secret/csprng/tenant/{tid}/kek                # Tenant KEKs
secret/csprng/tenant/{tid}/org/{oid}/deks     # DEKs per org
secret/csprng/tenant/{tid}/org/{oid}/blind    # Blind-index keys
secret/csprng/tenant/{tid}/org/provider:{pid}/deks  # Independent provider DEKs
secret/csprng/platform/service/{service}       # Platform keys
```

### 6.2 Policy template (per tenant)

```hcl
# Allow wrap/unwrap for exact kid prefix only
path "transit/keys/tenant/t_9f3k/*" {
  capabilities = ["read", "list"]
}

path "transit/wrap/tenant/t_9f3k/*" {
  capabilities = ["update"]
}

path "transit/unwrap" {
  capabilities = ["update"]
}
```

### 6.3 Dual-control requirement

For destructive operations:

- `destroy` capability requires **two** Approver identities
- Audit log records both approvers
- Implemented via OpenBao's controlled Quorum (M of N) key shares

---

## 7. DEK cache discipline

| Cache location | Allowed            | TTL        | Eviction                          |
| -------------- | ------------------ | ---------- | --------------------------------- |
| Service memory | Yes (short-lived)  | Max 5 min  | On rotation, offboard, TTL expiry |
| Redis/Valkey   | Encrypted DEK only | Max 1 hour | On rotation, offboard, TTL expiry |
| Disk           | Never              | —          | —                                 |
| Logs           | Never              | —          | —                                 |

**Rule**: Unwrapped DEKs live in service process memory only, never persisted, never logged, evicted immediately on rotation or offboard.

---

## 8. Summary

| Concern               | Decision                                                  |
| --------------------- | --------------------------------------------------------- |
| KEK storage           | OpenBao Transit, non-exportable                           |
| DEK storage           | Wrapped by KEK, stored in data envelope                   |
| Independent providers | `provider:{id}` namespace, same envelope discipline       |
| Rotation: KEK         | Yearly + on offboard; re-wraps DEKs, no ciphertext change |
| Rotation: DEK         | Per-purpose policy; re-encrypts ciphertext                |
| Rotation: L3          | 90 days + on incident                                     |
| Cache                 | Memory only, short TTL, encrypted in Valkey if cached     |
| Destruction           | Dual-control ceremony + audit log + approver identities   |

---

_Last updated: 2026-09-06_
