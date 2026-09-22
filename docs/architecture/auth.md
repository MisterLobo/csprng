# Authentication design

## Purpose

This doc designs the authentication trajectory the ticket directs:
OPAQUE-first password-blind auth now, passkeys second, JWTs minted by the
Go authority initially, and migration to Keycloak later once operating it is
sustained. It states day-one invariants that survive all phases, then phases
P0, P1, and P2. It is design-only: no implementation, no schemas-as-final,
no key material. Open constructions are deferred, not decided.

## Audience

- **architect**: owns phase boundaries and approves ADR-017 constructions.
- **backend-lead**: enforces OPAQUE lifecycle, token checks, and migration safety.
- **frontend-lead**: owns enrollment, login, passkey, and step-up UX flows.
- **security**: reviews invariants, revocation, binding, and migration ceremonies.

## 0. Actors, runtimes, and ground rules

Actors follow ADR-025 §1 (supersedes `read.txt` actor lines):

```text
B1 = Platform owner/vendor (staff operate cross-tenant; shared identity)
B2 = Tenant (customer business owning the marketplace instance)
C = Providers + Consumers, both per-tenant isolated identity
```

Runtimes follow `read.txt`:

```text
CS = C Sharp: Platform Ops
P = Python: Own AI authority, inference, intelligence, assistance
R = Rust: RT Control Plane
N = NestJS: API Gateway
G = Go: Owns data, authority, business logic, payments
```

Disclosure holds in every phase: session content discloses only by
per-artifact explicit consent of the authorized client; no standing
decryption right; no break-glass. Storage follows layers, not any other
grouping: L1 artifacts are opt-in only with owner-set scope and retention,
while L2 operational data is stored by necessity under tenant keys.

## 1. Day-one invariants (MUSTs)

These MUSTs survive all phases, including the Keycloak migration:

- Stable opaque `sub`: every account receives one opaque subject value at
  enrollment; it is never reassigned and never recycled after offboard.
- Stable `rpId`: the relying-party identifier is fixed at enrollment from the
  pattern below and never changes across phases, because passkey credentials
  bind to `rpId` at creation and a change would orphan them and force
  re-enrollment. Pattern: the brand's canonical authentication apex recorded
  at tenant onboarding; one value per brand, chosen once.
- Issuer allowlist plus `kid` rotation: validators MUST accept a configured
  issuer allowlist and select verification material by `kid`, so new issuers
  and rotated minting material need configuration only, never code changes.
- Short access lifetime with aud scoping: access tokens carry a short
  lifetime and an audience scope checked on every call.
- Refresh rotation with reuse detection: each refresh mints a new pair and
  single-uses the presented one; presenting an already-used refresh revokes
  its chain as suspected theft.
- Revocation at exchange time: enablement and org-membership checks run at
  exchange/validation time, backed by a TTL-bound denylist whose entries live
  at most as long as the access lifetime they cancel.
- No break-glass and unchanged disclosure: no party gains a standing
  decryption or impersonation right in any phase, and the disclosure rule in
  §0 applies unchanged to every phase.

## 2. P0 — OPAQUE-first with core-minted JWTs

Passwords never reach the server: enrollment creates an OPAQUE record the
server stores without ever seeing the password, scoped to the stable `sub`.
Login runs the PAKE to session success and the Go authority then mints the
JWT profile v1: short access lifetime, audience scoping, opaque tenant/org
claims, the stable opaque `sub`, and `kid`-keyed verification. Refresh
follows §1 rotation with reuse detection. Revocation combines exchange-time
enabled/disabled plus org-membership checks with the TTL-bound denylist.
Tokens are sender-bound (DPoP proof or mutual-TLS client binding, checked by
validators), and consent or payment actions require step-up: a fresh OPAQUE
or later passkey assertion yielding short-lived elevation for that action.

## 3. P1 — Passkeys second

Accounts become dual-credential: the OPAQUE record and passkey credentials
sit side by side under the same stable `sub`, neither replacing the other.
Login policy prefers passkeys where available and falls back to OPAQUE
otherwise, so phishing resistance grows without locking out endpoints that
cannot offer passkeys yet. This works without re-enrollment exactly because
§1 fixed `rpId` on day one: credentials created in P1 bind to the same
identifier P0 chose, keeping one account across both mechanisms.

## 4. P2 — Keycloak migration

Keycloak lands only when measured triggers are met, one per dimension:
B2 org-SSO demand counts requesting orgs over a window; admin-console need
counts delegated-administration operations that want a console; operating
capacity proves sustained staffing plus rehearsed runbooks. Numbers stay
open (see §6); the dimensions are fixed here so progress is measured.
The strangler offers two options: assertion-exchange federation, where the
OPAQUE verifier issues short-lived assertions the new issuer exchanges for
its tokens (the retained prior shape); or dual-issuance cutover, where both
issuers mint during a window and validators allowlist both until the core
issuer retires. Envelope portability is a ceremony rule, not a copy: the
migration moves issuance, never recoverable credential secrets, and any
ceremony that would expose passwords or private credential material is
rejected — otherwise migration becomes the backdoor. Subject continuity
holds: the stable `sub` maps unchanged across issuers and is never
reassigned. Validators migrate by configuration: add the new issuer to the
allowlist, shift traffic, then remove the retired issuer; `kid` rotation
carries verification material across with no code changes.

## 5. Boundaries

- Envelopes and mechanisms live in [crypto-layers](./crypto-layers.md); this
  doc adds no crypto construction.
- Tenancy claims and tuple scope live in [tenancy-data](./tenancy-data.md);
  tokens carry opaque references only.
- Mirror and deployment shape live in [operations](./operations.md); auth
  ceremonies run inside that mirror.
- SDK and stack choices live in [tech-stacks](./tech-stacks.md); this doc
  fixes no library or version.

## 6. Open constructions

- **Deferred to auth ADR (suggested ADR-003):** OPAQUE envelope format —
  record shape and storage scoping for the verifier.
- **Deferred to auth ADR (suggested ADR-003):** KDF/AEAD params — property
  targets and parameter selection for any derived or wrapped material.
- **Deferred to auth ADR (suggested ADR-003):** JWT profile ratification —
  claim names, lifetimes, audience values, and rotation windows as final.
- **Deferred to auth ADR (suggested ADR-003):** migration trigger thresholds
  — numeric gates for the three dimensions fixed in §4.
- **Deferred to auth ADR (suggested ADR-003):** HSM custody for minting keys
  — custodians, ceremonies, and rotation for token-minting material.
- **Deferred to auth ADR (suggested ADR-003):** passkey policy details —
  attestation expectations, user-verification posture, and fallback rules.
- **Deferred to auth ADR (suggested ADR-003):** enrollment-revocation
  mechanics — lifecycle states, offboard sequencing, and denylist sizing.
