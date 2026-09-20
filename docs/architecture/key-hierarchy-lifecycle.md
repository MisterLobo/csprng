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

L2 (tenant keys)  ←── TRK + KEKs live in OpenBao Transit (non-exportable)
├── TRK (Tenant Root Key, per tenant, tenant-lifetime)
│   └── Transit key `<slug>` (aes256-gcm96, non-exportable); never wraps data directly
├── KEK per purpose (identity/storage/audit/booking, derived from TRK)
│   └── Transit keys `<slug>-<purpose>` (derived=true); wrap DEKs, never wrap data directly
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

| Type                          | Layer | Storage                              | Exportable           | Rotation                                                   |
| ----------------------------- | ----- | ------------------------------------ | -------------------- | ---------------------------------------------------------- |
| **Session key** (Ephemeral)   | L1    | Client memory only                   | Never                | Per-session or per-epoch                                   |
| **TRK** (Tenant Root Key)     | L2    | OpenBao Transit (non-exportable)     | Never                | Rotate (Transit `rotate`); destroy on tenant offboard only |
| **KEK** (per purpose)         | L2    | OpenBao Transit (non-exportable)     | Never                | Yearly + on offboard (re-wraps DEKs, no ciphertext change) |
| **DEK** (Data Encryption Key) | L2    | Encrypted by KEK, stored in envelope | Never (wrapped only) | Per-purpose policy (30–365 days)                           |
| **Blind-index key**           | L2    | OpenBao Transit (non-exportable)     | Never                | Per-field, yearly                                          |
| **Platform key**              | L3    | SOPS/age encrypted files             | Never (sealed)       | 90 days + on incident                                      |
| **TDE key**                   | L4    | LUKS/host keyring                    | Host-only            | Per compliance schedule                                    |

**Purpose set (L2, canonical):** `identity`, `storage`, `audit`, `booking` — one KEK per purpose per
tenant (`apps/core/internal/openbao/kid.go` `AllPurposes`). `booking` (not `session`) is the fourth L2
purpose: booking fields are server-held operational PII wrapped under L2; `session` appears only in the
L1 CRK-derivation context (`foundational-infrastructure.md` §6.1) for client-held keys and is never an
L2 Transit purpose.

### 2.2 Key ID convention

```
kid format:

L2 TRK:       transit mount `<slug>`, key `<slug>` (routable; NOT a kid — see slug-vs-tid below)
L2 KEK:       tenant/{tid}/kek/{purpose}/v{n}
L2 DEK:        tenant/{tid}/org/{oid}/deks/{purpose}/v{n}
L2 blind-idx:  tenant/{tid}/org/{oid}/blind/{field}/{purpose}/v{n}
L3 platform:   platform/{service}/{keytype}/v{n}
```

Rules:

- `tid`, `oid` are opaque random IDs (e.g. `t_9f3k`, `o_7q2m`) — never slugs or names
- `/v{n}` is the version segment; absent means latest
- `kid` values are log-safe; key bytes never are
- Old versions remain decryptable during rotation; destroyed after ceremony completes

Slug-vs-`tid` mapping: OpenBao Transit is addressed by tenant **slug** (per-slug mount `<slug>/`,
key `<slug>`, per-purpose keys `<slug>-<purpose>` — the TKT-089 provisioner convention), while `kid`
carries the opaque **`tid`**. Core resolves `{slug} → tenants.id` at the journey boundary
(`apps/core/internal/journey/service.go`: "every method resolves {slug} → tenants.id at the boundary")
and calls `TransitClient.GenerateTRK(slug)` / `WrapDEKForPurpose(slug, kid, …)` with the slug for
routing and the `tid`-based `kid` string as the Transit `context` (AAD) binding the wrap to one
(org, purpose) scope. The ticket plan's `transit/generate/{tenant_slug}` therefore maps to the
implemented `PUT /v1/<slug>/keys/<slug>` create (`GenerateTRK`) — there is no literal
`transit/generate/` endpoint. `tid`/`oid` segments are ASCII `[A-Za-z0-9_-]`, max 64 chars
(`validateOpaqueID`).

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

### 3.1 TRK lifecycle

```
                     ┌─────────────┐
                     │  PRE-ACTIVE │  (mount enabled, key not yet created)
                     └──────┬──────┘
                            │ GenerateTRK(): mount <slug>/ + create key <slug> (aes256-gcm96)
                            ▼
                     ┌─────────────┐
               ┌─────│   ACTIVE    │──┐  (tenant-lifetime; wraps nothing directly)
               │     └─────────────┘  │
               │                      │ RotateTRK() (Transit rotate → new version) or offboard()
               │                      │
               ▼                      ▼
        ┌──────────────┐      ┌─────────────┐
        │  SUPERSEDED  │      │  DESTROYING  │
        │  (old ver.)  │      │  (offboard)  │
        └──────┬───────┘      └──────┬──────┘
               │                     │
               │ old versions stay  │ dual-control
               │ decryptable for    │ ceremony (≥2 distinct
               │ old DEK unwraps    │ approvers) + escrow first
               ▼                     ▼
        ┌──────────────┐      ┌─────────────┐
        │   ROTATED    │      │  DESTROYED  │
        │ (new ver.    │      │ (DestroyTRK +
        │  active)     │      │  DestroyMount;
        └──────────────┘      │  tenant gone)│
                              └─────────────┘
```

**States**:
| State | Can decrypt | Can wrap DEK | Notes |
|-------|-----------|-------------|-------|
| `pre-active` | No | No | Mount enabled, TRK not yet created (onboarding in flight) |
| `active` | Yes | Yes (via per-purpose KEKs) | In production use for tenant lifetime |
| `superseded` (old version) | Yes (old DEKs) | No | Post-`rotate`; kept until re-wrap completes |
| `destroying` | Yes | No | Offboard ceremony in progress (escrow done, destroy pending) |
| `rotated` (new version) | Yes | Yes | Post-rotation steady state |
| `destroyed` | No | No | `DestroyTRK` + `DestroyMount`; no key material remains |

**TRK vs KEK rotation (distinct):** TRK rotation (`TransitClient.RotateTRK` → `POST
<v1>/<slug>/keys/<slug>/rotate`) creates a new TRK **version** and re-wraps DEKs (ciphertext
unchanged); the old version stays decryptable during retention. KEK rotation
(`RotatePerPurposeKeys` → `<slug>/keys/<slug>-<purpose>/rotate`) rotates the per-purpose derived
keys so wraps bind to the latest TRK version. `RotationService.RotateTRK` runs the Transit rotate
then invokes the storage-layer `rewrapFunc(ctx, slug, fromVersion, toVersion)` callback (nil-safe for
freshly provisioned tenants with no DEKs yet). DEK rotation is separate again: it re-encrypts
ciphertext under a new app-side DEK (§3.3).

**Storage:** TRK lives as a non-exportable Transit key for the tenant lifetime; Core mounts the
per-slug engine and generates it at onboarding (`provisionOpenBaoTransitWithClient` →
`GenerateTRK` + `EnsurePerPurposeKeys`); idempotent on `key already exists`. No key material is ever
returned. Implemented: `apps/core/internal/openbao/transit.go`, `kek.go`, `rotation.go`.

### 3.2 KEK lifecycle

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

**States** (per-purpose KEK `<slug>-<purpose>`, `derived=true`; app-side domain separation
`KEK(purpose) = HMAC-SHA256(trk, "csprng|l2|kek|{purpose}")` in `DeriveKEK`):
| State | Can decrypt | Can wrap DEK | Notes |
|-------|-----------|-------------|-------|
| `pre-active` | No | No | Not yet authorized |
| `active` | Yes | Yes | In production use |
| `superseded` | Yes (old DEKs) | No | Rotation complete; kept for decryption |
| `destroying` | Yes | No | Dual-control ceremony in progress |
| `archived` | Yes (old DEKs) | No | Retention period met |
| `destroyed` | No | No | Key material wiped |

### 3.3 DEK lifecycle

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

**Rotation rule**: A DEK rotation re-encrypts the ciphertext (not just re-wrapped). This is the key difference from TRK/KEK rotation, which only re-wraps DEKs without touching ciphertext. Wrap/unwrap bind the DEK to its scope: `WrapDEKForPurpose(slug, kid, dek)` / `UnwrapDEKForPurpose(slug, kid, ct)` use the full `kid` string (`tenant/{tid}/org/{oid}/deks/{purpose}/v{n}`) as the Transit `context` (AAD); a mismatched (org, purpose) fails unwrap. The legacy tenant-only `WrapDEK(slug, dek, context)` / `VaultAgent.WrapDEK(plaintext, tenantID)` path passes empty context and MUST NOT be used for scoped envelopes — thread org/purpose/kid through every call.

### 3.4 Blind-index key lifecycle

Same as DEK lifecycle, with additional constraint:

- Blind-index keys are **purpose-scoped** to one field + one purpose
- A breach of one blind-index key exposes only that field's search capability, not other fields

---

## 4. Rotation cadences

| Key type                      | Cadence                                                      | Trigger                                                  |
| ----------------------------- | ------------------------------------------------------------ | -------------------------------------------------------- |
| L1 session key                | Per session or per epoch                                     | Session start / epoch boundary                           |
| L2 TRK                        | Rotate on schedule/incident; destroy on tenant offboard only | Calendar + incident (rotate) / tenant offboard (destroy) |
| L2 DEK                        | 30–365 days (per purpose)                                    | Calendar + purpose policy                                |
| L2 KEK (per purpose)          | 365 days                                                     | Calendar                                                 |
| L2 KEK (on offboard)          | Immediate                                                    | Org or provider offboard                                 |
| L2 blind-index key            | 365 days                                                     | Calendar                                                 |
| L3 platform key               | 90 days                                                      | Calendar                                                 |
| L3 platform key (on incident) | Immediate                                                    | Personnel/host compromise                                |
| L4 TDE key                    | Per compliance                                               | Compliance schedule                                      |

---

## 5. Key ceremonies

### 5.1 TRK rotation ceremony

```
1. Dual-control approval verified by the coordinator (admin CLI / temporal workflow) BEFORE any step
2. Rotate TRK: POST /v1/<slug>/keys/<slug>/rotate (TransitClient.RotateTRK)
3. Rotate per-purpose KEKs: POST /v1/<slug>/keys/<slug>-<purpose>/rotate each (RotatePerPurposeKeys)
4. Re-wrap all DEKs under the new version via storage-layer rewrapFunc(ctx, slug, from, to)
   (RotationService.RotateTRK; nil-safe when the tenant has no DEKs yet; ciphertext unchanged)
5. Old TRK version stays decryptable for not-yet-re-wrapped DEKs during retention
6. Audit log: slug, both versions, DEK re-wrap count, approver identities
7. After retention period: old version retired (never destroyed while referenced)
```

### 5.2 KEK rotation ceremony (per purpose)

```
1. Generate/rotate per-purpose KEK <slug>-<purpose> in OpenBao Transit (non-exportable, derived=true)
2. Authorize new KEK version for wrap operation
3. Re-wrap all DEKs of that purpose with new KEK (ciphertext unchanged)
4. Mark old KEK version as superseded
5. Dual-control approval required to proceed past step 3
6. Audit log: KEK key name, both versions, DEK re-wrap count, approver identities
7. After retention period: retire old KEK version (dual-control)
```

### 5.3 Org/provider offboard ceremony

```
1. Coordinator verifies dual-control FIRST: ≥2 DISTINCT non-empty approver identities
   (NewOffboardCeremony rejects <2, empty, or duplicate approvers) — before any destructive step
2. Freeze all active DEKs for the org/provider (mark destroying)
3. Escrow: storage-layer escrowFn(ctx, slug) re-wraps DEKs under a recovery KEK — MUST succeed first
   (escrow failure ABORTS the ceremony; TRK is NOT destroyed — atomic-ish ordering)
4. Destroy TRK (all versions): POST /v1/<slug>/keys/<slug>/destroy (DestroyTRK)
5. Destroy per-purpose KEKs: POST /v1/<slug>/keys/<slug>-<purpose>/destroy each (DestroyPerPurposeKeys)
6. Destroy the transit mount (DestroyMount) — wipes all residual key material
7. Audit log: offboarded identity (slug), approver identities, ceremony start time, key count destroyed
8. Confirm no residual key material (ReadTRK returns nil)
```

Escrow-vs-destroy reconciled: **escrow precedes destroy, always.** "Re-wrap under a recovery KEK
(escrowed)" and "destroy KEKs and DEKs" are not alternatives — escrow is the precondition gate for
destruction (`OffboardCeremony.Execute`: escrow → `DestroyTRK` → `DestroyMount`). Tenant offboard
destroys the whole mount (TRK + per-purpose KEKs); org/provider offboard within a live tenant
freezes/destroys only that org's DEKs and never the TRK.

### 5.4 DEK rotation ceremony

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

Transit (routable, by slug — per-slug mount `<slug>/`, TKT-089 convention):

```
<slug>/keys/<slug>                        # TRK (aes256-gcm96, non-exportable)
<slug>/keys/<slug>-<purpose>              # per-purpose KEKs (derived=true), purpose ∈ identity|storage|audit|booking
<slug>/keys/<slug>/rotate                 # TRK rotation endpoint
<slug>/keys/<slug>/destroy                # TRK destruction endpoint (admin/quorum only)
<slug>/wrap/<slug>-<purpose>              # wrap under per-purpose KEK, kid-bound context
<slug>/unwrap/<slug>-<purpose>            # unwrap under per-purpose KEK, kid-bound context
<slug>/hmac/<slug>  <slug>/verify/<slug>  # blind-index HMAC datum ops
<slug>/encrypt/<slug>  <slug>/decrypt/<slug>
```

KV / logical naming (by opaque tid — log-safe, never slugs):

```
secret/csprng/tenant/{tid}/kek/{purpose}          # per-purpose KEK logical names
secret/csprng/tenant/{tid}/org/{oid}/deks         # DEKs per (org, purpose), kid-bound
secret/csprng/tenant/{tid}/org/{oid}/blind        # Blind-index keys
secret/csprng/tenant/{tid}/org/provider:{pid}/deks  # Independent provider DEKs
secret/csprng/platform/service/{service}          # Platform keys
```

### 6.2 Policy template (per tenant)

TRK-scoped, per-purpose. The tenant policy (`PolicyTemplate{Slug}.Render()` in
`apps/core/internal/openbao/agent.go` — paths are `<slug>`-relative because the Transit engine is
mounted AT `<slug>/`, so the `transit/` prefix is the mount name on a shared engine, not part of the
per-slug route) grants datum ops on the tenant's own keys only and DENIES lifecycle ops; rotate /
destroy / unmount live in the admin policy gated by dual-control quorum:

```hcl
# Per-tenant policy for <slug> — datum ops only (TRK-scoped, per-purpose)
path "transit/keys/<slug>" {
  capabilities = ["read", "list"]
}
path "transit/wrap/<slug>" {
  capabilities = ["update"]
}
path "transit/unwrap/<slug>" {
  capabilities = ["update"]
}
path "transit/hmac/<slug>" {
  capabilities = ["update"]
}
path "transit/verify/<slug>" {
  capabilities = ["update"]
}
path "transit/encrypt/<slug>" {
  capabilities = ["update"]
}
path "transit/decrypt/<slug>" {
  capabilities = ["update"]
}
path "secret/data/csprng/tenant/<slug>/*" {
  capabilities = ["read", "list"]
}
# Lifecycle ops explicitly denied to tenant identities — admin/quorum only:
path "transit/keys/<slug>/rotate" {
  capabilities = ["deny"]
}
path "transit/keys/<slug>/destroy" {
  capabilities = ["deny"]
}
```

```hcl
# Platform-admin policy for L2 key ceremonies — dual-control (M-of-N) quorum required
path "transit/keys/*/rotate" {
  capabilities = ["update"]
}
path "transit/keys/*/destroy" {
  capabilities = ["update"]
}
path "sys/mounts/*" {
  capabilities = ["delete"]
}
```

Wiring: per-purpose scoping is enforced by the `kid` Transit `context` (AAD) on
`wrap/<slug>-<purpose>` / `unwrap/<slug>-<purpose>` — policy grants the route, the kid-bound context
grants the scope. The old global `transit/unwrap` (no key, no scope) MUST NOT be granted. Wrap/unwrap
callers thread org/purpose/kid (`WrapDEKForPurpose`/`UnwrapDEKForPurpose`); the tenant-only
`VaultAgent` adapter (empty context) is unscoped and not for envelopes.

### 6.3 Dual-control requirement

For destructive/lifecycle operations (`rotate`, `destroy`, `sys/mounts` unmount):

- `NewOffboardCeremony` requires **≥2 distinct non-empty** approver identities before anything runs
- The coordinator (admin CLI / temporal workflow) verifies quorum; `RotationService` /
  `OffboardCeremony` assume approval already verified
- Escrow precedes destroy (escrow failure aborts before `DestroyTRK`); then `DestroyTRK` →
  `DestroyPerPurposeKeys` → `DestroyMount`
- Audit log records slug, approvers, start time, versions, re-wrap/escrow counts
- Implemented via OpenBao's controlled quorum (M of N) key shares at the sealing layer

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

| Concern               | Decision                                                                 |
| --------------------- | ------------------------------------------------------------------------ |
| TRK storage           | OpenBao Transit per-slug mount, non-exportable, tenant-lifetime          |
| KEK storage           | Per-purpose Transit keys `<slug>-<purpose>`, non-exportable              |
| DEK storage           | Wrapped by per-purpose KEK (kid-bound context), stored in data envelope  |
| Independent providers | `provider:{id}` namespace, same envelope discipline                      |
| Rotation: TRK         | Rotate via Transit `rotate` + rewrap callback; versions stay decryptable |
| Rotation: KEK         | Yearly + on offboard; re-wraps DEKs, no ciphertext change                |
| Rotation: DEK         | Per-purpose policy; re-encrypts ciphertext                               |
| Rotation: L3          | 90 days + on incident                                                    |
| Cache                 | Memory only, short TTL, encrypted in Valkey if cached                    |
| Destruction           | Escrow-first dual-control ceremony + audit log + approver identities     |

---

_Last updated: 2026-09-21_
