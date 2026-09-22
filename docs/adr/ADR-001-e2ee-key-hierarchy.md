# ADR-001: End-to-End Encryption Scope and Key Hierarchy

- **Status:** accepted
- **Tags:** security, crypto, backend
- **Date:** 2026-09-06

## Context

The platform handles sensitive data across multiple layers: live media, stored PII, booking records, session content, and infrastructure secrets. A four-layer crypto architecture was designed to separate concerns and limit blast radius. This ADR records the E2EE scope, key hierarchy, and lifecycle decisions.

## Scope of E2EE

E2EE applies only at the **device edge** — client-side encryption where the server never has access to plaintext. This covers:

- **L1:** Live media (SRTP/DTLS in peer-to-peer paths, media encrypted before leaving device)
- **L1:** Confidential document bodies (file content encrypted before upload, server stores ciphertext only)

E2EE does **not** cover:

- Session metadata (booking IDs, timestamps, provider IDs — needed for routing, billing, audit)
- Taxonomy/tokens used for search matching (necessary for the search pipeline to function)
- Platform secrets, service tokens, infrastructure credentials (handled by L3)

The server holds envelope keys (L2) and platform keys (L3), never client-held key material.

## Key Hierarchy

```
L1 — Client-held key material
  └─ Encrypts: live media, confidential doc bodies
  └─ Key management: client-side (WebCrypto, Secure Enclave, Knox)
  └─ Hard rule: server never requests unwrap of L1 key material

L2 — Tenant / org keys (KEK + DEK)
  ├─ KEK (Key Encryption Key): wraps per-envelope DEKs
  │   └─ Stored in OpenBao Transit (non-exportable)
  │   └─ Per-kid exact-prefix authorization
  │   └─ Rotation: ~90 days or on personnel/host compromise
  └─ DEK (Data Encryption Key): encrypts actual envelope data
      └─ Generated per envelope, wrapped by KEK
      └─ On rotation: DEK is rotated, ciphertext is re-encrypted under new DEK
      └─ Never stored unencrypted

L3 — Platform keys
  ├─ Symmetric keys: service tokens, inter-service auth
  ├─ Signing keys: workflow attestations, artifact signatures
  └─ Sealed with SOPS/age; ~90 day rotation

L4 — TDE (database files, filesystem volumes at rest)
  └─ Percona Server for PostgreSQL with pg_tde (production-ready)
  └─ LUKS/ZFS volume encryption (stolen-disk + compliance at rest)
  └─ Compliance-only: NOT a privacy control
```

## Non-Unwrap Rule

**No layer may request unwrap of a key it created.** Each layer's KEK is scoped to its own DEKs. This limits blast radius: compromise of L2 KEK does not expose L1 key material.

## OpenBao Transit Configuration

- KEKs stored as Transit keys (non-exportable, `convergent_encryption` disabled for DEKs)
- DEKs are generated outside Transit, imported wrapped
- Dual-control ceremony required for KEK rotation (two operators, two secrets)
- Audit log: every `decrypt` and `encrypt` operation logged with caller identity and `kid`

## Alternatives Rejected

| Alternative                       | Reason Rejected                                                  |
| --------------------------------- | ---------------------------------------------------------------- |
| Vault (HashiCorp BSL 1.1)         | 4-year conversion to MPL does not clear current BSL versions     |
| AWS KMS as KEK store              | Vendor lock-in; violates self-hosted constraint                  |
| Client-held keys for stored data  | Lost key = lost data; no recovery path; bad UX for consumer apps |
| Layered KMS (L2 + L3 same system) | Separate blast radii; different authorization models per layer   |
| Convergent encryption for DEKs    | Metadata leakage via deterministic ciphertext                    |

## Deferred

- Blind-index construction for searchable fields (ADR-001 follow-on)
- Hardware HSM vs SoftHSM for KEK master seed (production vs dev)

## References

- `docs/architecture/crypto-layers.md`
- `docs/architecture/key-hierarchy-lifecycle.md`
- TKT-004 (crypto layers doc)

## Accepted delta — TKT-124 L2 TRK refinement (2026-09-21, appendix; decision above unchanged)

This note records how TKT-124 refined the L2 hierarchy without altering the accepted decision:

- **TRK → per-purpose KEK → DEK.** The "KEK (Key Encryption Key)" in the hierarchy above is now one
  TRK per tenant (Transit key `<slug>`, aes256-gcm96, non-exportable, tenant-lifetime, generated at
  onboarding by Core) with per-purpose KEKs (`<slug>-<purpose>`, `derived=true`) for the canonical
  L2 purpose set `identity | storage | audit | booking` (`AllPurposes` in
  `apps/core/internal/openbao/kid.go`). Compromise of one purpose's KEK does not expose other
  purposes' DEKs — the isolation motive already stated in this ADR, now structural.
- **Per-(org, purpose) DEKs vs per-envelope.** "Generated per envelope, wrapped by KEK" is reconciled
  as: DEK **scope** is per (org, purpose) (`tenant/{tid}/org/{oid}/deks/{purpose}/v{n}`); the
  **envelope** stores the wrapped DEK plus its `kid` header, so each envelope instance carries the
  scoped DEK it was encrypted under. Rotation semantics are unchanged: DEK rotation re-encrypts
  ciphertext; TRK/KEK rotation only re-wraps.
- **KEK `kid` carries purpose.** KEK `kid` form is `tenant/{tid}/kek/{purpose}/v{n}` (not the
  purpose-less `kek/v{n}` sketch elsewhere); wrap/unwrap bind scope via the full `kid` string as
  Transit `context` (AAD).
- **Slug-vs-`tid`.** Transit routing uses the tenant slug (per-slug mount); `kid` uses the opaque
  `tid` (log-safe). Core resolves slug → `tenants.id` at the journey boundary.
- **Custody.** Core owns the TRK lifecycle (mounts, generates, rotates, destroys); Signal requests
  via Core gRPC. Offboard is escrow-then-destroy under dual control (≥2 distinct approvers; escrow
  failure aborts before `DestroyTRK`).

Full lifecycle, ceremonies, and policy templates: `docs/architecture/key-hierarchy-lifecycle.md`
(§1–§6, updated 2026-09-21).

## Accepted delta — TKT-125 wrapped-at-client L1 escrow (2026-09-22, appendix; decision above unchanged)

This note clarifies the escrow wording gap found in TKT-125 review without altering the accepted decision:

- **Non-unwrap rule reaffirmed (unchanged).** The hard non-unwrap rule stands — the server NEVER
  requests or performs unwrap of L1 key material; no server-side unwrap endpoint ever exists; wrap
  happens client-side before storage; the server stores opaque blobs only.
- **"Never escrowed" scoped.** The crypto-layers §3 L1 sentence "never escrowed server-side" is hereby
  scoped to pure ephemeral media/session keys (ratcheted per epoch) — those are never escrowed,
  wrapped or otherwise.
- **Explicit exception: wrapped-at-client escrow only.** Permitted for (a) long-lived L1 material —
  wrapped CRK (`users.wrapped_crk`), wrapped provider long-term privkey — and (b) ONE documented
  recovery exception — per-booking wrapped ephemeral consumer privkey stored alongside the booking,
  wrapped with the consumer long-term key, solely for consumer recovery (TKT-125 Flow 4). The server
  holds ciphertext only. Bound stated explicitly: compromise of the wrapping (consumer long-term) key
  exposes historic bookings — forward secrecy therefore holds against ephemeral-key compromise only
  while `ciphertext_lt` is retained.
- **Conditions on the exception.** Wrapping is committing AEAD with AAD binding
  `kid`/`purpose`/`version`/`booking_id` (construction pinned later per crypto-layers §7 open
  questions, same deferral rule as ADR-001 Deferred + ADR-017 properties-now/values-open pattern);
  unwrap failures are generic (no oracle); no plaintext/AAD PII in envelope headers; retention/deletion
  is owned by TKT-125 Phase 5 (destroy ephemeral on cancel/complete + `ciphertext_lt` retention bound).
- **Rejected alternatives.** Plaintext escrow (rejected: server sees key material). No escrow at all
  incl. wrapped (rejected: bricks Flow 4 recovery + provider device-loss path, contradicts TKT-125
  recovery requirement). Server-side unwrap endpoint (rejected: violates non-unwrap rule, creates
  standing decryption right).
- **Still OPEN per crypto-layers §7 (out of this delta).** KDF/AEAD/nonce choices,
  pubkey-authenticity construction, ratchet design.

## Accepted delta — ADR-026 per-session recording escrow exception (c) (2026-09-22, appendix; decision above unchanged)

This note extends the TKT-125 wrapped-at-client escrow permission to per-session recording
material without altering the accepted decision. Cited from ADR-026 §§3–6 (hierarchy, escrow,
placement, pins); ADR-001 is not renumbered.

- **Non-unwrap rule reaffirmed (unchanged).** The server NEVER requests or performs unwrap of
  L1 key material; no server-side unwrap endpoint ever exists; wrap happens client-side
  before storage; the server stores opaque blobs only.
- **Explicit exception (c): per-session recording escrow.** Permitted for `wrapped_srk`
  (SRK value random per session, wrapped per participant — fan-out — under each
  participant's CRK-derived `srkKEK_p`) and `wrapped_eph_priv` (per participant per
  session/artifact, wrapped with the participant's SRK-derived `user_KEK`), stored alongside
  the session/artifact in tenant-scoped tables (`tenant_{id}.recording_session_keys`,
  `tenant_{id}.recording_ephemeral_keys`), with recording ciphertext in SeaweedFS
  (`recordings/{tid}/{sid}/{artifact_id}`) and `object_ref` + IV + metadata in
  `tenant_{id}.recording_artifacts` (ADR-010; ADR-025 anchor doctrine). CRK scope is
  per-(person,tenant) with cross-tenant reuse forbidden (B1/ops shared exception per
  ADR-025 §1 only); the CRK wrapped copy lives at its identity-row scope
  (`tenant_{id}.users.wrapped_crk`).
- **Conditions on exception (c) — identical to (a)/(b).** Wrapping is committing AEAD with
  AAD binding `kid`/`purpose`/`version`/`session_id`+`artifact_id` (the recording analogue
  of `booking_id`; content IV + AAD additionally bind consent-scope per ADR-026 §6;
  constructions pinned later per crypto-layers §7 open questions, same deferral rule as
  ADR-001 Deferred + ADR-017 properties-now/values-open pattern); unwrap failures are
  generic (no oracle); no plaintext/AAD PII in envelope headers; `user_id` bindings use the
  tenant-local `sub` only; retention/deletion is owned by a named follow-up ticket with a
  24h default-deny interim (consent timeout → declined, withdrawn blocks playback).
  Forward secrecy holds against ephemeral-key compromise only while escrow is retained;
  already-distributed bytes are not revocable (ADR-026 §4 bounds).
- **Rejected alternatives.** Plaintext escrow (rejected: server sees key material). No escrow
  at all incl. wrapped (rejected: bricks cross-device re-derivation and legitimate
  recovery). Server-side unwrap endpoint (rejected: violates non-unwrap rule, creates
  standing decryption right). Raw-DH-as-key, unauthenticated `eph_pub`, bare DHKE-Combine
  groups (rejected per ADR-026 §§6, 8).
- **Still OPEN per crypto-layers §7 (out of this delta).** KDF/AEAD final primitives beyond
  ADR-026 §6 baselines, pairwise-or-MLS group follow-on with required properties, CRK
  rotation ceremony, ephemeral-destruction timing within retention bounds, retention-owner
  ticket, multi-party consent semantics.
