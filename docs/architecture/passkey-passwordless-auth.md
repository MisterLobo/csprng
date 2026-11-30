# Passkey-first passwordless authentication — design spec

> **Nature:** design/spec-only. This document collects and sequences decisions already
> ratified in [ADR-017 §6](../adr/ADR-017-auth-constructions.md),
> [auth.md §3](auth.md), [mfa.md](mfa.md),
> [key-hierarchy-auth.md](key-hierarchy-auth.md) and
> [privacy-ux.md §3/§9](../design/privacy-ux.md). It cites those sources rather than
> re-deriving them, adds no construction of its own, and binds nothing on implementation
> without an ADR or ticket. The values ADR-017 leaves OPEN stay OPEN here; see
> "Open ADR-017 items" below.

## Overview

The login path specified here is **passkey-first, OPAQUE fallback**: a WebAuthn passkey
is the preferred first factor wherever the endpoint can offer one, and the OPAQUE
password-blind record is the fallback on the same account. Both credentials sit under
one stable sub issued once at enrollment and never reassigned, so adding or using a
passkey requires no re-enrollment of the existing credential. This is the P1
dual-credential shape already framed in [auth.md §3](auth.md) and ratified in
[ADR-017 §6](../adr/ADR-017-auth-constructions.md).

Three boundaries are inherited, not re-decided:

- Verification and issuance: the core verifies assertions and is the sole JWT authority;
  the gateway proxies and mints nothing; Signal remains the PAKE server —
  [ADR-017 §0](../adr/ADR-017-auth-constructions.md) and [mfa.md §5](mfa.md).
- Factor class: asymmetric WebAuthn only — [mfa.md §1](mfa.md).
- Key unlock: the auth-to-KEK boundary is purpose-agnostic across auth methods —
  [key-hierarchy-auth.md §2](key-hierarchy-auth.md).

All externally visible outcomes use `generic errors`; no response distinguishes account
existence, credential type, or PRF-salt result —
[privacy-ux.md §9](../design/privacy-ux.md) and
[ADR-017 §6](../adr/ADR-017-auth-constructions.md).

The PRF-salt capability of a passkey is a first-class branch throughout: it is probed at
enrollment, carried as non-blocking metadata, and consulted again at login to select the
key-unlock path. A passkey that cannot supply the salt is not a degraded account — it is
still a phishing-resistant first factor; only the unlock path differs, and that path is
named explicitly rather than assumed (see "Enrollment and linking", "Login policy" and
"Key hierarchy and PRF").

## Credential model

One account carries two credentials side by side under one stable sub: the OPAQUE record
created at enrollment without the server ever seeing the passphrase, and one or more
WebAuthn passkey credentials. Neither replaces the other; the subject does not fork when
a passkey is added, when a passkey is used, or when the unlock path changes —
[auth.md §3](auth.md), [ADR-017 §6](../adr/ADR-017-auth-constructions.md).

**`rpId fixed day one`.** The relying-party identifier is the brand's canonical
authentication apex, recorded at tenant onboarding, one value per brand and immutable
across phases, because passkeys bind to it at creation and a change would orphan them
and force re-enrollment — [ADR-017 §6](../adr/ADR-017-auth-constructions.md),
[auth.md §1](auth.md), [mfa.md §5](mfa.md).

**Factor class.** WebAuthn is the only admitted phishing-resistant credential.
`No TOTP`, no email OTP, no SMS, no push approval: each is either phishable or factors
the same possession already required, and the exclusion is fixed in [mfa.md §1](mfa.md).
A `non-PRF-salt` passkey is still a full member of this class — the salt result
describes a key-unlock capability, not the credential's standing as a first factor.

**Capability metadata.** The PRF-salt capability result is recorded alongside the
credential as non-blocking metadata; it never promotes, demotes, or rejects a
credential. The recorded PRF flag in [mfa.md §2](mfa.md) is the narrow analogue; salt
capability is probed separately because a credential can assert while failing salt
derivation on a given device.

**Errors and disclosure.** Credential state — enrolled, absent, fallback used, salt
result — is never disclosed. All auth outcomes collapse to `generic errors` with the
timing discipline required by [privacy-ux.md §9](../design/privacy-ux.md) and
[ADR-017 §6](../adr/ADR-017-auth-constructions.md).

## Enrollment and linking

**Initial enrollment.** The account receives its stable sub; the OPAQUE record is
created server-blind; the `rpId` comes from tenant onboarding. Passkey enrollment is
optional and additive — [auth.md §3](auth.md),
[ADR-017 §6](../adr/ADR-017-auth-constructions.md).

**PRF-salt capability probe (first-class branch).** At passkey enrollment the client
probes `PRF-salt capability` distinctly from bare PRF support: the question is whether
this authenticator, on this device, can supply or derive the salt used for the
`rootKEK` derivation — not merely whether a PRF assertion can be produced. The result
is recorded as non-blocking metadata on the credential record. Both outcomes enroll:
a salt-capable passkey and a `non-PRF-salt` passkey are both first-class
phishing-resistant login credentials. No passkey is rejected for failing the probe.

**Authenticated linking.** Adding a passkey to a live account is an authenticated
ceremony: the caller must first prove control of the existing credential, and the link
is completed under `step-up` — [ADR-017 §6](../adr/ADR-017-auth-constructions.md),
[mfa.md §7](mfa.md). The same ceremony applies when a passkey already enrolled on one
device is recognized on another; the capability result may change, but the subject
does not fork and no re-enrollment is triggered.

**`no silent downgrade`.** The capability result selects an unlock path; it never
relaxes the factor class. Concretely: no software-emulated salt, no server-known or
server-stored PRF output, and no switch to an excluded factor (TOTP, email OTP, SMS,
push approval). Where the salt is unavailable, the path change is the explicit OPAQUE
fallback named below, not an implicit softening of the passkey assertion.

Enrollment outcomes — including a failed probe — surface only `generic errors`; a
probe failure is metadata, never an enumeration or failure signal to the caller —
[privacy-ux.md §9](../design/privacy-ux.md).

## Login policy

Login offers the passkey first. Where one is available the WebAuthn assertion is the
first factor; where none is available the OPAQUE proof is the fallback. Both resolve to
the same stable sub and the same account; the credential used is never exposed in the
response — [auth.md §3](auth.md),
[ADR-017 §6](../adr/ADR-017-auth-constructions.md).

**Capability-driven branch (first-class).** After a successful passkey assertion the
login path consults the recorded (or freshly probed) `PRF-salt capability`:

- **Salt-capable:** the passkey supplies or derives the salt and the PRF path unlocks
  the account key directly (see "Key hierarchy and PRF").
- **`non-PRF-salt`:** the assertion still authenticates the user as a phishing-resistant
  first factor; the key-unlock path is explicitly the OPAQUE fallback under the same
  stable sub. This is a deliberate, named route — the passkey is not discarded, and the
  account is not treated as a lesser class.

A single passkey observed on different devices with different capability results keeps
the same sub, triggers no re-enrollment, and causes **no re-encryption** of stored data;
only the in-memory unlock route differs — [key-hierarchy-auth.md §4](key-hierarchy-auth.md).

`no silent downgrade` governs the branch: no software-emulated salt, no server-known or
server-stored PRF output, and no switch to an excluded factor. Authentication failures
and lockout return `generic errors` with no account, factor, or capability hint —
[privacy-ux.md §9](../design/privacy-ux.md).

## Recovery

"Forgot" does not reset anything. It leads to `recovery-kit restoration` followed by
fresh credential re-enrollment, never to a password reset; `email-link reset is rejected`
as account-takeover-by-email — [ADR-017 §6](../adr/ADR-017-auth-constructions.md),
[privacy-ux.md §3](../design/privacy-ux.md), [mfa.md §8](mfa.md).

- The kit, not an emailed link, carries the recovery authority; the live sub is
  preserved and both the OPAQUE record and the passkey credential are re-enrolled.
- No factor secret is restored. The PRF-salt capability is probed anew on re-enrollment
  and recorded with the same non-blocking semantics; a `non-PRF-salt` result routes key
  unlock through the OPAQUE fallback under the preserved sub.
- Recovery emits an outcome-only audit event; responses remain `generic errors` and
  never reveal whether the account exists.
- Single-use recovery codes are not introduced; the recovery kit owns that authority
  ([mfa.md §8](mfa.md)). The kit's blast-radius question remains an open item in that
  document and is not settled here.

## Step-up and user verification

Sensitive actions — consent, payment, masked-name reveal and recovery — require an
action-bound `step-up` elevation: a fresh, user-verification-asserted WebAuthn
assertion yielding short-lived, single-action authority —
[ADR-017 §6](../adr/ADR-017-auth-constructions.md), [mfa.md §7](mfa.md),
[auth.md §2](auth.md). The linking ceremony in "Enrollment and linking" uses the same
elevation.

User verification (UV) is required for that elevation. A `non-PRF-salt` passkey is not
barred from elevation for that reason alone; whatever UV posture is ultimately pinned
applies to the admitted credential class uniformly. The concrete UV posture values are
OPEN in ADR-017 §6 and are not chosen here (see "Open ADR-017 items"). TOTP, email OTP,
SMS and push approval are not elevation paths — `No TOTP` and no excluded factor at any
assurance level — [mfa.md §1](mfa.md).

Elevation failures are `generic errors`; no detail of the assertion, the credential, or
its capability metadata is returned — [privacy-ux.md §9](../design/privacy-ux.md).

## Key hierarchy and PRF

The key hierarchy is auth-method agnostic: OPAQUE and passkey are two ways to unlock the
same account-scoped `rootKEK`, and swapping the method must not re-derive keys —
[key-hierarchy-auth.md §2](key-hierarchy-auth.md).

**PRF branch.** Where `PRF-salt capability` is present, the passkey and the derived salt
drive the PRF path: passkey → salt → KEK → `rootKEK`, after which the purpose-specific
KEKs and wrapped DEKs work unchanged ([key-hierarchy-auth.md §4](key-hierarchy-auth.md)).

**OPAQUE branch.** Where the passkey is `non-PRF-salt`, the key-unlock path is the OPAQUE
fallback under the same stable sub: OPAQUE proof → KEK → the same `rootKEK`. Both
branches terminate at the same `rootKEK`, so switching between them causes
**no re-encryption** of stored data — [key-hierarchy-auth.md §4](key-hierarchy-auth.md).

The probe is deliberately about salt capability, not just PRF presence. A passkey can
assert on a device yet be unable to supply the salt there; such a device takes the
OPAQUE unlock branch while retaining the passkey as its phishing-resistant login
factor. The capability result is metadata only, so roaming the same passkey to a
salt-capable device does not fork the sub, force re-enrollment, or re-encrypt data.

`no silent downgrade` is a hard rule on this boundary: no software-emulated salt, no
server-known or server-stored PRF output, and no switch to an excluded factor. Where
salt derivation is unavailable the fallback is the explicit OPAQUE path above — never a
fabricated salt or a weaker factor.

Layer separation, the purpose-KEK set, the recovery key and the L2 envelope discipline
belong to [key-hierarchy-auth.md](key-hierarchy-auth.md); this section only fixes which
unlock branch a given credential takes.

## Open ADR-017 items

These are the values [ADR-017 §6](../adr/ADR-017-auth-constructions.md) explicitly marks
OPEN. This spec names them and their evidence; it does not choose, narrow, or sequence a
value, and implementing any of them requires the owning ADR/ticket decision first.

- **attestation expectations** — the attestation expectation exists but its values are
  OPEN so enterprise attestation can be required later without re-enrollment. Evidence:
  the device-matrix test report (TKT-242).
- **UV posture values** — UV is required for sensitive-action elevation, but the posture
  values are OPEN. Evidence: the device-matrix test report (TKT-242).
- **fallback and linking** — the rule detail for fallback and linking remains OPEN; this
  spec fixes no linking or fallback rule values beyond the ratified properties already
  cited. Evidence: the recovery-kit flow review record (TKT-242).

Both named evidence artefacts — the device-matrix test report and the recovery-kit flow
review record — are owed by TKT-242 and are still draft. ADR-017 §6's review date has
passed; that fact is recorded here as an open dependency, not resolved by this document.
The `PRF-salt capability` branch described above is a structural property of credential
standing and key unlock, not a decision on any of these OPEN values.

## References

- [ADR-017 §6 and §0](../adr/ADR-017-auth-constructions.md) — ratified passkey policy,
  the OPEN-value list and its named evidence; the verify/mint/proxy boundary.
- [auth.md §§1–3](auth.md) — day-one invariants, the OPAQUE-first P0 path and the P1
  dual-credential framing.
- [mfa.md §§1–2, §5, §7–8](mfa.md) — factor class, recorded capability metadata,
  core-side verification, step-up elevation and the recovery-kit gate.
- [key-hierarchy-auth.md §§2, 4, 4.1](key-hierarchy-auth.md) — auth-method-agnostic
  `rootKEK`, the PRF/OPAQUE upgrade path and the recovery key.
- [privacy-ux.md §§3, 9](../design/privacy-ux.md) — recovery UX and generic,
  non-enumerating error states.
