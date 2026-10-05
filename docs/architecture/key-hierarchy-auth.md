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
         ┌─────────────┼─────────────┬──────────────┐
         ▼             ▼             ▼              ▼
┌──────────────┐ ┌──────────┐ ┌───────────┐ ┌───────────┐
│  identity    │ │ session  │ │  storage  │ │  audit    │
│  KEK         │ │ KEK      │ │  KEK      │ │  KEK      │
└──────┬───────┘ └────┬─────┘ └─────┬─────┘ └─────┬─────┘
       │              │             │             │
       ▼              ▼             ▼             ▼
┌──────────────┐ ┌──────────┐ ┌───────────┐ ┌───────────┐
│  identity    │ │ session  │ │  storage  │ │  audit    │
│  privkey     │ │ DEKs     │ │  DEKs     │ │  signing  │
│  (3DH,       │ │ (live    │ │  (local   │ │  key      │
│  masked      │ │  media,  │ │   app     │ │           │
│  name        │ │  fwd     │ │   data)   │ │           │
│  reveals)    │ │  secrecy)│ │           │ │           │
└──────────────┘ └──────────┘ └───────────┘ └───────────┘
```

The purpose-specific KEKs (identity, session, storage, audit) wrap DEKs under L2 envelope discipline. The L2 KEK/DEK model from `key-hierarchy-lifecycle.md` applies unchanged; this doc defines how those KEKs are unlocked.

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
| Live media frames   | `rootKEK` → session KEK → ephemeral DEK     | Yes             | No (real-time)      |
| Local app data      | `rootKEK` → storage KEK → storage DEK       | No              | N/A                 |
| Audit log signing   | `rootKEK` → audit KEK → audit signing key   | No              | N/A                 |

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
│   ├── session KEK → session DEKs
│   ├── storage KEK → storage DEKs
│   └── audit KEK → audit signing key
└── Account restored

Audit log entry
└── Event: account_recovery | actor:user:{id} | timestamp | success/failure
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
| Purpose KEKs         | identity, session, storage, audit — each isolated, each wraps L2 DEKs.                    |
| Auth upgrade         | Password → Passkey: no re-encryption; passkey directly unwraps existing `rootKEK`.        |
| Forward secrecy      | Live media uses ephemeral session keys; identity key is long-lived.                       |
| Audit logging        | Events logged; plaintext names never logged.                                              |
| Recovery key         | 256-bit secure random wrapped with OPAQUE KEK; bypasses auth, directly unwraps `rootKEK`. |

---

_Last updated: 2026-09-06_
