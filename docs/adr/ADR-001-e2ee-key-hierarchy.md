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

## Recorded delta — key material is not personal data; erasure ≠ key destruction (2026-10-02, architect; appendix; decision above unchanged)

Section placed at EOF, after the ADR-026 exception (c) delta above. It edits no line of Context, Scope of E2EE, Key Hierarchy, Non-Unwrap Rule, OpenBao Transit Configuration, Alternatives Rejected, Deferred, or References, and no line of any of the three prior appendix deltas — so every existing content pin and blob continues to cover exactly what it covered. **No pinned value is altered**: no AEAD, KDF, ratchet, `kid` grammar, label, nonce, or vector is touched, and no construction is chosen here.

**Provenance, stated plainly because it is the one place this file departs from the house pattern.** This delta was decided by a **user directive given in conversation on 2026-10-02**. It did **not** route through a ticket, and **no ticket number is invented for it** — a ticket is **owed**. The governing vocabulary it depends on lives in `docs/architecture/crypto-layers.md` §9 ("Handling classes", added the same day, `:126-352`), which is the layer-boundary file this ADR's own architecture section defers to; §9 carries the same provenance note and the same owed ticket.

**Verdict.** Key material — the CRK, `KEK_identity`, DEKs, and ephemeral private keys — is **not personal data**. It is governed by **custody rules**, not by a data-subject rights regime. And **erasure of data and destruction of keys are not the same operation**; a system that conflates them will destroy ciphertext it was asked to protect. This delta changes no accepted decision: it records the distinction the accepted decisions already imply, and it is the distinction that makes exception (b) and exception (c) survivable.

- **R1 — Key material is out of the personal-data regime, because it is not data about a person.** A key is an instrument for reading and writing other things; it is not a characteristic, a statement, or a record of anyone. Reading, not assertion: every accepted decision in this ADR treats client-held material as something the platform must be *unable* to use — the server "holds envelope keys (L2) and platform keys (L3), **never client-held key material**" (`:24`), L1 keys are client-side with a hard rule that "server never requests unwrap of L1 key material" (`:32`), and the Non-Unwrap Rule states the isolation motive in exactly these terms: "compromise of L2 KEK does not expose L1 key material" (`:57`). A field the platform is forbidden to read, and whose loss is unrecoverable rather than merely sad, is not a record of processing. Consequences that follow, and are the reason this is worth writing down: (i) no DSAR, export, rectification, or basis obligation attaches to key bytes; (ii) the RoPA-equivalent owed at `docs/research/compliance-readiness.md:89` ("compile from PII inventory") must not enumerate key material as an inventory line, or the inventory acquires a false entry; (iii) a privacy notice derived from a PII inventory will not mention keys, which is correct — keys are not disclosed to a data subject as their data.
  Rejected: classifying key material as personal data (rejected: it would make a per-person secret a subject-accessible record, and would import a deletion right onto an object whose deletion is unrecoverable — see R3). Rejected: leaving the question unstated (rejected: the gap is already load-bearing — it is the whole content of the R3 hazard, and an unstated classification gets resolved by accident, by whoever first writes the erasure endpoint).

- **R2 — The custody rules that govern key material instead.** These are already accepted text; this delta names them as the governing set so the absence of a data-subject regime is not read as an absence of controls. (i) **Non-exportable.** L2 KEKs are non-exportable Transit keys (`docs/architecture/crypto-layers.md:45-46`, this ADR `:36`, `:61`). (ii) **Never server-read, at any layer.** The Non-Unwrap Rule (`:57`, `crypto-layers.md:32-33`) plus the server-reads-nothing assertion at `:24`; the recording escrow repeats it as a condition of exception (c) — "the server never unwraps — non-unwrap rule stands" (`docs/adr/ADR-026-recording-key-hierarchy.md:67`). (iii) **Opaque on the wire and in storage.** The server holds wrapped blobs only, under conditions already fixed for exceptions (a)/(b)/(c): committing AEAD, AAD binding `kid`/`purpose`/`version`/artifact, generic unwrap failures with no oracle, and no plaintext or AAD PII in envelope headers (`:131-134`, `:163-168`). (iv) **References are loggable, material is not.** "Key IDs are log-safe references, never material" (`crypto-layers.md:72-73`); key bytes, wrapped DEKs, blind-index keys and values, and plaintext PII never appear in logs, metrics, traces, or spans (`:86-87`, `tenancy-data.md:103-104`). (v) **Lifecycle is a ceremony, not an event.** Dual-control approval with escrow before destroy, audit-logged (`crypto-layers.md:50-51`, `:56-57`); rotation is **re-wrap, never re-mint** (`ADR-026:347`). Rule (v) is the operational form of R3.

- **R3 — Erasure of data and destruction of keys are different operations, and the CRK is the worked example.** This is the concrete consequence, not a semantic quibble. The CRK is scoped **per-(person,tenant) with cross-tenant reuse forbidden**, and its wrapped copy lives at its identity-row scope (`ADR-001:160-162`; `ADR-026:12`, `:27`, `:46`). It is the root of trust from which `srkKEK_p`, `user_KEK_p`, and `recDEK` are derived (`ADR-026:46`, `:217` registry rows 1-3). Therefore:
  - If a CRK counted as personal data, a DSAR erasure demand could reach it, and **deleting one person's CRK in one tenant destroys every recording, every `wrapped_srk`, and every `wrapped_eph_priv` ever derived from it** — for that person, in that tenancy, permanently. The erasure obligation would be satisfied by an act of total data destruction, and the compliance artifact would be a green check on a catastrophic outcome.
  - The correct behaviour is the one the repo already reaches by different routes, and this delta names it: **erase the data, retain the key under its own rule.** `TKT-146` row R1 already erases "PII **columns only (full-row delete DENIED)**" precisely to protect `ciphertext_lt` recovery under exception (b) (`docs/tickets/TKT-146-booking-retention-matrix.md:88`), and its F-10 carve-out already excludes per-booking wrapped privkey copies from the R1/R4 retention matrix because "they follow the exception's retention, not this matrix" (`:135`). The separation is **already load-bearing in one ticket and absent everywhere else**; this delta makes it the rule rather than a local decision.
  - The same blast radius is **already reachable without any erasure request**, which is why this is not theoretical. The client ceremony mints a *fresh* CRK on every run and has no unwrap path, against a single `wrapped_crk` row — so a second device would overwrite the row and orphan every `wrapped_srk_p` / `wrapped_eph_priv_p` / recording derived from the old CRK (`docs/tickets/TKT-189-account-device-continuity.md:36-44`, its Finding 5 blocker 1, recorded there as the highest-severity finding and currently unowned, with the unowned-blocker AC unchecked at `TKT-189:206`). A rotation that re-mints instead of re-wraps produces the identical outcome by a different route (`ADR-026:347`). Custody rule (v) exists to prevent it in both.
  - Operational form, stated so it can be tested: **an erasure path must never be able to reach a key-destroy operation.** They are separate operations, separate authorizations, separate audit events, and separate owners — TKT-125 Phase 5 for booking key material (`:134-135`), TKT-180 for recording consent/retention (`ADR-026:83`, `:185`), TKT-146 for booking data columns. Retention of the *record* is not retention of the *means*.

- **R4 — Pointer to the field taxonomy this delta depends on, and the drift found while writing it.** The three handling classes (**1 Opaque** / **2 Tenant-private** / **3 Shared**), their testable assertions, and the three classification questions are in `docs/architecture/crypto-layers.md` §9 (`:126-352`). Two reconciliations that matter for this ADR's own text, recorded here so neither side drifts: (i) §9.5 maps the classes onto this ADR's L1/L2 axis — L1 for Class 1 and Class 3 content, L2 for Class 2 and for the index/metadata/consent rows of Class 1 and Class 3 artifacts — and states that L3/L4 are **orthogonal** to the taxonomy, which is the same position as this ADR's L4 "Compliance-only: NOT a privacy control" (`:52`); (ii) the layer-table conflict `ADR-026:372` flagged and assigned to architect is resolved **by the booking split, not by an edit**: the booking row is Class 2 (server must read it, `:20` excludes session metadata from E2EE for exactly that reason) while booking *content* ciphertext is Class 1 (L1 client-side only, `TKT-125:19`, `:38`, `:42`). No line of `crypto-layers.md:23-27` was changed.
  **Stale cross-reference found, recorded and not edited (append-only):** the four `crypto-layers §7 open questions` pointers in this file (`:132`, `:140`, `:166`, `:178`) name §7, which is *Non-goals*; the open questions are **§8** at `crypto-layers.md:114-124`. Content unaffected — the deferral intent is identical — but the pointer is wrong and this delta does not rewrite accepted appendix text to fix it. Owner of the correction: architect, on the next non-append pass, or in the owed ticket.

- **Acceptor condition / what would change this.** **Owner: architect. Acceptor: security** — architect owns layer boundaries (`crypto-layers.md:11`, the ownership this delta's file-level amendment rests on) and cannot accept their own security claim. Nothing here is a construction, so **no build is gated by the acceptor call**: no ticket is blocked from starting on account of this section, and the classes in `crypto-layers.md` §9 are usable now. What a security read would confirm is the custody set in R2 and the separation in R3. If security rules that some key artifact *is* in scope for a subject right, the correction lands as a further EOF delta naming the artifact, never as an edit here.
- **Evidence-status disclosure, appended after the commit that introduced this section.** Three sources cited above are **untracked** in the working tree as of 2026-10-02 and are therefore not committed state: `docs/research/compliance-readiness.md` (R1's RoPA consequence), `docs/tickets/TKT-189-account-device-continuity.md` (R3's reachable-blast-radius finding), and `docs/tickets/TKT-132-compliance-readiness-research.md` (referenced via R1's owner). R1 and R2 do not depend on them — `:24`, `:32`, `:36`, `:57`, `:61`, `:131-134`, `:160-171`, `crypto-layers.md:32-33`/`:45-51`/`:72-73`/`:86-87`, and `ADR-026:67`/`:83`/`:347` are all tracked — but the disclosure is recorded rather than left implicit, on the same rule `docs/architecture/content-moderation.md:8` states and ADR-026 R8 applies to its own evidence. **Owed:** tracking those three files or re-citing from tracked homes. Owner: PM, with the ticket owed above.
