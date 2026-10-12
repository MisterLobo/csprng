# Key hierarchy: auth-to-KEK design

> **Ownership**: security + architect — owns the auth-to-KEK boundary, purpose-specific KEK scope, and upgrade paths.
> **Crossrefs**: `auth.md` (OPAQUE/passkey enrollment), `key-hierarchy-lifecycle.md` (L2 KEK/DEK model, OpenBao Transit), `crypto-layers.md` (L1–L4 layer separation).
> **ADR**: ADR-001 — AEAD and ratchet constructions deferred to ADR; this doc covers the structural hierarchy and auth-method boundary.

---

## 1. Overview

The auth-to-KEK hierarchy unlocks purpose-specific keys from an authentication event. Every path through this hierarchy terminates in wrapped keys that feed the L2 envelope discipline documented in `key-hierarchy-lifecycle.md`.

```
┌─────────────────────────────────────────────────────┐
│  Auth method (OPAQUE or Passkey)                    │
│  Produces KEK (key encryption key)                  │
└──────────────────────┬──────────────────────────────┘
                       │
                       ▼
┌─────────────────────────────────────────────────────┐
│  rootKEK (account-scoped, account-lifetime)         │
│  Secure random bytes, created once at onboarding    │
│  Persists until account deletion                    │
└──────────────────────┬──────────────────────────────┘
                       │
         ┌─────────────┼─────────────┐
         ▼             ▼             ▼
┌──────────────┐ ┌──────────┐ ┌───────────┐
│  identity    │ │ session  │ │  storage  │
│  KEK         │ │ KEK      │ │  KEK      │
└──────┬───────┘ └────┬─────┘ └─────┬─────┘
       │              │             │
       ▼              ▼             ▼
┌──────────────┐ ┌──────────┐ ┌───────────┐
│  identity    │ │ session  │ │  storage  │
│  privkey     │ │ DEKs     │ │  DEKs     │
│  (3DH,       │ │ (at-rest │ │  (local   │
│  masked      │ │  session │ │   app     │
│  name        │ │ material)│ │   data)   │
│  reveals)    │ │          │ │           │
└──────────────┘ └──────────┘ └───────────┘
```

> **Struck 2026-10-12 (TKT-125t, security): audit signing is not a `rootKEK` purpose KEK.**
> TKT-029 (`done`) 2026-09-06 security ruling removed audit signing from the account `rootKEK` tree as platform/L3-held only (`TKT-029:44`); ADR-024 (`accepted`) homes it as a per-tenant Ed25519 key on the tenant Transit mount (L2) at `<slug>/keys/audit-signing` (`ADR-024:58`) with `signer_kid` `<slug>/audit-signing/v<N>` (`ADR-024:70`); the implementation lands under TKT-126 (`in-progress`).
> This diagram is a spec correction citing the accepted ADR, not an amendment of it (`AGENTS.md`: architecture docs are design-only). The two pins this ticket adds — the account-scoped session-purpose KEK and the storage-purpose KEK — are registry rows 9 and 10 on ADR-026.

The purpose-specific KEKs (identity, session, storage) wrap DEKs under L2 envelope discipline. The L2 KEK/DEK model from `key-hierarchy-lifecycle.md` applies unchanged; this doc defines how those KEKs are unlocked. Session-scoped L2 DEKs are at-rest session material; the ephemeral per-session live-media keys of §5.2 are a separate construction (see AC6 ruling, `docs/tickets/TKT-125t-purpose-kek-pinnings.md`).

---

## 2. Core properties

| Property                      | Implication                                                                                                                     |
| ----------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| **Auth-method agnostic**      | OPAQUE, Passkey, or future methods (biometric, hardware key) all unlock `rootKEK`. Swap the auth method; do not re-derive keys. |
| **rootKEK is per-(person,tenant)-scoped** | Created once per tenancy at enrollment, persists until tenancy deletion. Never exported in plaintext (2026-10-05 per-(person,tenant) ruling, ADR-026:404-411, PROPOSED pending acceptance). |
| **Key separation by purpose** | Each purpose has its own KEK. Compromise of one has limited blast radius; the others are unaffected.                            |
| **Forward secrecy for media** | Live media uses ephemeral session keys, not the persistent identity key. Past sessions are unreadable after key discard.        |

---

## 3. Key usage by data type

| Data                | Key path                                    | Forward secrecy | Async exchange      |
| ------------------- | ------------------------------------------- | --------------- | ------------------- |
| Stored masked names | `rootKEK` → identity KEK → identity privkey | No              | Yes (long-term key) |
| At-rest session material | `rootKEK` → session KEK → session DEK   | No              | N/A                 |
| Local app data      | `rootKEK` → storage KEK → storage DEK       | No              | N/A                 |
| Live media frames   | Ephemeral per-session key (§5.2), 3DH handshake — never derived from, wrapped by, or stored under the session KEK | Yes | No (real-time)      |
| Audit log signing   | Per-tenant Ed25519 on the tenant Transit mount (L2), `<slug>/keys/audit-signing` — ADR-024, no `rootKEK` leg | No | N/A                 |

**Struck 2026-10-12 (TKT-125t, security):** the pre-TKT-029 path that routed audit signing under `rootKEK` through its own purpose-level key is a stale artifact of the superseded design. Audit signing was removed from the `rootKEK` tree by the TKT-029 (`done`) 2026-09-06 security ruling (`TKT-029:44`) and re-homed by ADR-024 (`accepted`) as a per-tenant Ed25519 key on the tenant Transit mount at `<slug>/keys/audit-signing` (`ADR-024:58`) with `signer_kid` `<slug>/audit-signing/v<N>` (`ADR-024:70`); TKT-126 (`in-progress`) implements it. Spec correction citing the accepted ADR, not an amendment of it.

**The two session rows above are not the same key** (AC6 ruling, `docs/tickets/TKT-125t-purpose-kek-pinnings.md`). The session-purpose KEK is **account-scoped** — per-(person,tenant), long-lived, wrapping session-scoped L2 DEKs for at-rest session material — and carries no forward secrecy, exactly like the identity KEK. The **ephemeral** per-session live-media keys of §5.2 are fresh per session, minted by the 3DH handshake with the other participant, never derived from or wrapped by the session-purpose KEK, never stored, and discarded at session end. Forward secrecy comes from the ephemeral keys and only from them; routing an ephemeral media key under a persistent account-scoped KEK would both require storing a key §5.2 says is never stored and destroy the forward secrecy the row claims.

---

## 4. Auth upgrade path

```
Onboarding: Create account (password → OPAQUE → KEK → rootKEK)
            Optional: Enroll passkey (any FIDO2 authenticator)
                       Client notes PRF capability at enrollment

Login flow:
├── Check PRF capability of enrolled passkey
│
├── If PRF supported (mobile: Apple, Android, PRF-capable devices):
│   └── PRF(passkey, "csprng-rootKEK") → KEK → rootKEK
│   └── Full passwordless unlock
│
└── If no PRF (desktop browsers: Windows Hello, Safari, etc.):
    └── Fallback to OPAQUE
        └── OPAQUE → KEK → rootKEK
```

**PRF (Pseudorandom Function) extension:**

- WebAuthn extension that derives keys from the passkey authenticator
- Same passkey on different devices → same PRF output
- Enables passkey to directly unlock `rootKEK` without OPAQUE detour
- Supported on: Apple Secure Enclave, Android KEK, YubiKey 5+ with firmware 5.7+
- Desktop browsers: Windows Hello and Safari have limited PRF support; OPAQUE fallback used

**Enrollment rule:** Any FIDO2 authenticator can enroll. PRF capability is checked at enrollment and noted, but non-PRF passkeys are not rejected.

**Fallback behavior:**

- Mobile with PRF-capable passkey → passwordless (PRF path)
- Desktop or non-PRF passkey → OPAQUE fallback (same key hierarchy, different unlock path)
- Both paths terminate at the same `rootKEK`; no re-encryption needed

**Migration rule**: A user migrates from password to passkey without re-encryption of any stored data. The passkey PRF or OPAQUE path both unwrap the existing `rootKEK`; no key material changes.

The OPAQUE path derives a KEK from the password; that KEK unwraps `rootKEK`. The Passkey PRF path derives KEK directly via PRF. Both terminate at the same `rootKEK`, so the purpose-specific KEK tree and all wrapped DEKs remain valid.

---

## 4.1 Recovery key

A recovery key is a high-entropy random value (256 bits / 24 words) that serves as a fallback when normal auth methods are unavailable. It bypasses auth mechanisms entirely and directly unwraps `rootKEK`.

```
┌──────────────────────────────────────┐
│  Recovery key (secure random, 256b)  │
│  Generated once at onboarding         │
│  Stored wrapped, never in plaintext   │
└──────────────────┬───────────────────┘
                   │
                   ▼
┌──────────────────────────────────────┐
│  Wrapped by KEK (from OPAQUE)        │
│  Stored encrypted in cloud + physical │
└──────────────────┬───────────────────┘
                   │
                   ▼
           rootKEK (unwrapped)
```

### Recovery key properties

| Property                    | Description                                                            |
| --------------------------- | ---------------------------------------------------------------------- |
| **Direct rootKEK accessor** | Unwraps `rootKEK` without going through OPAQUE or passkey auth         |
| **Auth-method agnostic**    | Works even if OPAQUE server is down or passkey device is lost          |
| **Physical backup**         | Can be printed/stamped (paper, metal) for offline recovery             |
| **High entropy**            | Must be cryptographically random, user-generated or platform-generated |

### Generation and storage

```
Onboarding
├── Recovery key generated (24 words / 256 bits)
└── Recovery key wrapped with KEK derived from OPAQUE
    │
    ├── Encrypted copy stored in user's cloud backup
    └── Physical copy given to user (paper, metal)

Device lost
└── New device: enter recovery key
    └── Recovery key unwraps rootKEK
        └── Account restored
```

### Security considerations

| Concern                 | Mitigation                                                             |
| ----------------------- | ---------------------------------------------------------------------- |
| Brute force             | Rate-limit recovery attempts; enforce strong entropy                   |
| Physical theft          | Recommend user safeguards physical backup (safe, vault)                |
| Single point of failure | One-time-use option: regenerate recovery key after successful recovery |
| No audit of holder      | Recovery events are audited (who recovered, when, from where)          |

### Recovery flow

```
New device / lost auth
├── User enters recovery key (24 words)
├── Recovery key unwraps rootKEK
├── rootKEK unwraps purpose-specific KEKs
│   ├── identity KEK → identity privkey
│   ├── session KEK → session DEKs (at-rest session material)
│   └── storage KEK → storage DEKs
└── Account restored

Audit log entry
└── Event: account_recovery | actor:user:{id} | timestamp | success/failure

> **Struck 2026-10-12 (TKT-125t, security):** the pre-TKT-029 design also listed a `rootKEK` purpose leg for audit signing here. It is removed per the TKT-029 (`done`) 2026-09-06 security ruling (`TKT-029:44`); audit signing is a per-tenant Ed25519 key on the tenant Transit mount (L2) at `<slug>/keys/audit-signing` with `signer_kid` `<slug>/audit-signing/v<N>` per ADR-024 (`accepted`, `ADR-024:58` and `:70`), implemented by TKT-126 (`in-progress`). Spec correction citing the accepted ADR, not an amendment of it. Audit **records** of the recovery event itself are still logged (see below); the signing **key** is simply not part of this `rootKEK` tree.
```

The recovery key grants full account access. Unlike normal auth (which authenticates the user), the recovery key is a direct key accessor — whoever holds it has the keys. This is why physical security of the recovery key is the user's responsibility.

---

## 5. Privacy actions using this hierarchy

### 5.1 Masked name reveal

```
Onboarding
├── Identity keypair generated
└── Identity privkey wrapped by identity KEK

Booking confirmed
└── Consumer name encrypted with provider pubkey

Provider comes online
├── Identity KEK unwraps identity privkey
└── Identity privkey decrypts masked name

Click reveal
└── Name shown to provider

Audit log entry
└── Event logged (name never logged)
```

The identity privkey is long-lived and never leaves the provider's secure environment. Each reveal is an on-demand unwrap of the identity privkey, not a persistent unlock.

### 5.2 Live session (future)

```
Session start
├── Fresh ephemeral keypair generated
└── Not derived from identity key

3DH handshake
└── Derive session DEK with other participant

Session DEK
└── Encrypts/decrypts media frames in real-time

Session ends
├── Ephemeral keys discarded
└── Past session media unreadable (forward secrecy)
```

Session DEKs are ephemeral. They are never stored; they exist in memory for the duration of the session only.

---

## 6. Non-scope

The following are out of scope for this document:

| Item                            | Reason                                                                                                                                           |
| ------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ |
| E2EE for session media          | Separate design; deferred to future ADR. Live media forward secrecy is stated here as a property, not a construction.                            |
| Provider public keys in OpenBao | Provider pubkeys are held by the provider; OpenBao stores wrapped provider privkeys under the tenant namespace per `key-hierarchy-lifecycle.md`. |
| Key rotation ceremonies         | Rotation cadences and ceremonies live in `key-hierarchy-lifecycle.md`.                                                                           |
| L2 DEK envelope format          | Defined in `key-hierarchy-lifecycle.md`; this doc covers only the auth-to-KEK boundary.                                                          |
| AEAD and ratchet constructions  | Deferred to ADR-001.                                                                                                                             |

---

## 7. Summary

| Concern              | Decision                                                                                  |
| -------------------- | ----------------------------------------------------------------------------------------- |
| Auth-to-KEK boundary | Auth method (OPAQUE or Passkey) produces or unwraps `rootKEK`.                            |
| rootKEK scope        | Account-scoped, account-lifetime, created once at onboarding.                             |
| Purpose KEKs         | identity, session, storage — each isolated, each wraps L2 DEKs.                            |
| Auth upgrade         | Password → Passkey: no re-encryption; passkey directly unwraps existing `rootKEK`.        |
| Forward secrecy      | Live media uses ephemeral session keys; identity key is long-lived.                       |
| Session KEK scope    | The session-purpose KEK is account-scoped and long-lived, like the identity KEK, and wraps at-rest session DEKs only — it is never the ephemeral per-session live-media key. |
| Audit logging        | Events logged; plaintext names never logged.                                              |
| Audit log signing    | Per-tenant Ed25519 on the tenant Transit mount (L2), `<slug>/keys/audit-signing` (ADR-024, accepted) — no `rootKEK` purpose leg. |
| Recovery key         | 256-bit secure random wrapped with OPAQUE KEK; bypasses auth, directly unwraps `rootKEK`. |

> **Struck 2026-10-12 (TKT-125t, security):** audit is struck from the purpose-KEK set above. The TKT-029 (`done`) 2026-09-06 security ruling (`TKT-029:44`) removed audit signing from the account `rootKEK` tree as platform/L3-held only; ADR-024 (`accepted`) re-homed it as a per-tenant Ed25519 key on the tenant Transit mount at `<slug>/keys/audit-signing` (`ADR-024:58`) with `signer_kid` `<slug>/audit-signing/v<N>` (`ADR-024:70`); TKT-126 (`in-progress`) implements it. Spec correction citing the accepted ADR, not an amendment of it.

The session-purpose and storage-purpose KEKs are pinned as ADR-026 registry rows 9 and 10 (`docs/adr/ADR-026-recording-key-hierarchy.md`, `Accepted delta — TKT-125t` appendix): both are `AES-256-GCM` wraps under `rootKEK` with purpose tokens `wrapped-session-key` and `wrapped-storage-key` respectively, per TKT-125t (`docs/tickets/TKT-125t-purpose-kek-pinnings.md`).

---

_Last updated: 2026-10-12 (TKT-125t audit-strike + session/storage purpose-KEK cross-reference; prior body 2026-09-06)_
