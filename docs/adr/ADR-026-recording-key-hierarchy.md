# ADR-026: Recording Key Hierarchy (CRK + SRK + recDEK)

- **Status:** accepted (2026-09-26; §11 homed per TKT-179, security sign-off, user acceptance; frozen `35f995b1` pre-acceptance, see TKT-179 for accepted-blobs record)
- **Tags:** security, crypto, architecture
- **Date:** 2026-09-22 (revised 2026-09-22 per review)
- **Linked ticket:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` (requires this ADR reviewed + acceptance before implementation starts; TKT-125 itself is untracked and author-owned — read-only here, its `:90` `public.users.wrapped_crk` fix is flagged as follow-up, not edited)
- **Review basis:** `docs/sessions/2026-09-22.md` section "2026-09-22T19:40:00+08:00 (est.) — ADR-026 recording hierarchy review" (verdict REVISE-AND-RESUBMIT) + the 10-item acceptance checklist recorded there
- **References:** `docs/adr/ADR-001-e2ee-key-hierarchy.md` (E2EE scope, L1–L4, non-unwrap rule, TKT-125 escrow delta lines 114–141, new recording-escrow exception (c) appendix), `docs/adr/ADR-025-tenant-isolated-identity.md` (per-(person,tenant) identity, §§1, 5, 6 + birth inventory), `docs/adr/ADR-010-object-storage.md` (SeaweedFS universal object store, `recordings/{tid}/{sid}` + `object_ref` linkage), `docs/architecture/crypto-layers.md` (L1–L4, booking/session purpose split §3), `docs/architecture/key-hierarchy-auth.md` (auth-to-KEK boundary; grepped — no lt_keypair purpose beyond wrapping, see §2), `docs/architecture/session-recording.md` (recording architecture; contradictions at lines 138, 275/804, 279, 306–311, 638, 764–767 aligned in the same round)

## 1. Scope: per-(person,tenant) throughout

CRK, SRK derivations, wrapped blobs, and identity rows are scoped **per-(person,tenant)** throughout this ADR, per ADR-025 §1 (hybrid identity scope) and §§5–6 (provisioning lifecycle, birth inventory, shared anchor doctrine).

- Each C-side tenancy is a separate enrollment with its own identity row (future `tenant_{id}.users`), its own credential, and its own `sub`. The recording CRK attaches to that tenant-scoped identity row — never to a shared cross-tenant user.
- **Forbidden reuse:** the same CRK bytes MUST NOT be reused across tenants for the same human. Second tenant = second enrollment = second CRK. Password reuse across tenancies is human behavior, not structure (ADR-025 §4); CRK reuse across tenancies is forbidden structure.
- **B1/ops shared exception (ADR-025 §1 only):** shared identity is retained for B1 platform admins and ops only, whose job function is cross-tenant operation. That exception does not extend to C-side participants (providers, consumers, independents), B2 staff (enroll per tenant, invite-only door), or any recording key in this hierarchy.

## 2. Decision: collapsed hierarchy (lt-indirection removed)

Grep of the repo (`docs/architecture/session-recording.md`, `docs/architecture/key-hierarchy-auth.md`) for any stated purpose of `lt_keypair` beyond wrapping CRK found **none**: `session-recording.md:122–125, 240` and this ADR's prior draft use `lt` solely as a CRK-wrapping indirection; `key-hierarchy-auth.md` defines no `lt_keypair` at all (its long-lived keys are `rootKEK` → purpose KEKs → identity privkey / DEKs, §§1–3). Per supervisor direction, the indirection therefore **COLLAPSES** to direct wrap (`KEK_identity` → CRK). The Ed25519/X25519 conflation in the old `lt_keypair (Ed25519 or X25519)` row dies either way (see §6).

```
Identity enrollment, per-(person,tenant) (OPAQUE/PassKey, tenant_{id}.users + tenant ident)
  └─ KEK_identity = derived from identity credential (per-enrollment, per-tenant)
       └─ wrapped_crk = committing-AEAD(KEK_identity, CRK)   [direct wrap; no lt layer]
            └─ CRK (Client Root Key — random 256-bit, per-(person,tenant), never shared across tenants)

CRK (per-(person,tenant))
  └─ srkKEK_p = HKDF-SHA256(CRK, salt_p, info_p)            [per-participant p; §6 labels]
       └─ wrapped_srk_p = AEAD(srkKEK_p, SRK)               [per-participant fan-out, §5]
            └─ SRK (Session Root Key — random 256-bit, per session, escrowed wrapped only)
                 ├─ user_KEK_{p} = HKDF-SHA256(SRK, salt, info || tenant-local-sub_p)
                 │    └─ wrapped_eph_priv_{p} = AEAD(user_KEK_{p}, eph_priv_{p})
                 └─ eph_keypair_{p} = X25519 ephemeral (per participant per session)
                      ├─ eph_pub_{p} signed by participant signing key (§6), stored server-side
                      └─ DH bytes → HKDF-SHA256 → recDEK (1-1 only in v1; §8)
                           └─ recording ciphertext (SeaweedFS, §5)
```

### Key Types

| Key           | Type                                                                               | Lifetime                                 | Location                                                                   | Purpose                                                       |
| ------------- | ---------------------------------------------------------------------------------- | ---------------------------------------- | -------------------------------------------------------------------------- | ------------------------------------------------------------- |
| KEK_identity  | Symmetric (derived from OPAQUE/PassKey export)                                     | Per-enrollment, per-(person,tenant)      | Derived on-the-fly in client                                               | Directly wraps CRK (no lt layer)                              |
| CRK           | Symmetric (random 256-bit, CSPRNG)                                                 | Long-term per-(person,tenant)            | Client-held; wrapped copy server-side (§5)                                 | Root of trust for SRK derivation; never reused across tenants |
| srkKEK_p      | Symmetric (HKDF-SHA256 output)                                                     | Ephemeral (per session × participant)    | Derived on-the-fly from CRK                                                | Wraps SRK for participant p (fan-out)                         |
| SRK           | Symmetric (random 256-bit, CSPRNG)                                                 | Ephemeral (per session)                  | Wrapped at rest on server per participant; plaintext in client memory only | Root for per-participant user_KEKs                            |
| user_KEK_p    | Symmetric (HKDF-SHA256 output)                                                     | Ephemeral (per session × participant)    | Derived on-the-fly from SRK                                                | Wraps eph_priv_p                                              |
| eph_keypair_p | X25519 ephemeral                                                                   | Ephemeral (per session × participant)    | Private wrapped server-side; public server-side (signed, §6)               | DHKE input for recDEK                                         |
| sign_key_p    | Ed25519 signing (per-(person,tenant), long-lived; distinct key from X25519 DH key) | Long-term per-(person,tenant)            | Private client-held; public server-side kid-pinned                         | Signs eph_pub_p (verify-before-DH, session-bound)             |
| recDEK        | Symmetric (HKDF-SHA256 output, 256-bit)                                            | Ephemeral (per session/artifact, 1-1 v1) | Derived on-the-fly via DH+HKDF; never stored                               | Recording AEAD encryption                                     |

Deleted from the prior draft: `lt_keypair` / `lt_priv` / `lt_pub` rows and every "unwrap with lt_pub / lt_priv" slip. Login ceremony is now: authenticate → derive KEK_identity → unwrap CRK directly → derive downstream keys. Cross-device: same per-(person,tenant) CRK via its wrapped copy → same hierarchy within that tenancy; a second tenancy has a second CRK and derives nothing cross-tenant.

### Why CRK is Random (Not Derived)

- CRK is generated once per enrollment (random 256-bit, CSPRNG) — one CRK per (person, tenant).
- CRK is wrapped directly with KEK_identity (committing AEAD, §6 AAD).
- No derivation from identity state (a new device cannot reproduce derivation inputs without the same secret state; wrapped copy is the portability mechanism).
- CRK rotation = generate new random CRK, re-wrap SRK-era material per ceremony (rotation ceremony itself OPEN, §11); rotation never ports a CRK across tenants.

## 3. Server-side escrow is exception (c) under ADR-001 — not the rule

The server stores `wrapped_srk_p` and `wrapped_eph_priv_p` as **opaque wrapped blobs only** (committing AEAD, client-wrapped pre-storage; server never unwraps — non-unwrap rule stands). This per-session recording-ephemeral escrow has no cover in the ADR-001 TKT-125 delta exceptions (a)/(b) (long-lived L1 + one per-booking recovery, ADR-001:124–130), so it is recorded as **new ADR-001 appendix exception (c)** in the same round (separate atomic commit `docs(adr-001): add recording-escrow exception`, `Refs: TKT-125`; ADR-001 not renumbered):

- Exception (c): per-session recording escrow — `wrapped_srk` (per-participant fan-out) and `wrapped_eph_priv` (per participant per session), wrapped client-side, stored alongside the session/artifact.
- Identical conditions to (a)/(b): committing AEAD; AAD binds `kid` / `purpose` / `version` / `session_id` + `artifact_id` (recording's analogue of `booking_id`); unwrap failures generic (no oracle); no plaintext/AAD PII in envelope headers; retention/deletion owned with a named owner (§4 follow-up + 24h default-deny interim).
- Cited from here; the delta appendix is normative for the escrow permission, this ADR is normative for the constructions that use it.

Rejected: silent reliance on (a)/(b) (rejected: per-booking text does not cover per-session recording material); plaintext escrow (rejected: server sees key material); server-side unwrap endpoint (rejected: violates non-unwrap rule, creates standing decryption right).

## 4. Zero PLAINTEXT key material — bounded FS and revocation

The prior draft's "Zero key material at rest on the server — ever" (and `session-recording.md:138`) is **false as written** and is replaced everywhere with:

> **Zero PLAINTEXT key material at rest on the server — ever.** The server holds ciphertext only: wrapped key blobs (`wrapped_crk`, `wrapped_srk_p`, `wrapped_eph_priv_p`), signed public keys, recording ciphertext + IV, and metadata. Wrapped blobs persist (including in backups) — that is the escrow permission of §3, not a zero-bytes claim.

- **Forward secrecy (bounded):** FS holds against **ephemeral-key compromise only, while escrow is retained**. Compromise of a wrapping key (CRK, SRK) exposes the sessions it wraps; compromise of KEK_identity exposes its CRK. Ephemeral destruction does not retroactively protect sessions whose wrapped material was already collected. The old "ephemeral keys destroyed after session → FS" claim without the escrow qualifier is withdrawn.
- **Revocation (bounded):** revocation = withdraw consent/distribution (block pre-signed URLs) + delete the SeaweedFS object + delete wrapped keys per retention. **Already-distributed bytes are not revocable** — a recipient who derived recDEK and saved plaintext keeps it. `recDEK`-useless-without-ciphertext remains true but is not a revocation mechanism for distributed copies.
- **Retention owner (follow-up):** the retention/deletion owner (lifecycle deleter / tombstone / reconciler, consent `CHECK`/transitions, migration-policy Go-first compliance) is **not named in this draft** — recorded as a follow-up ticket. **Interim:** 24h default-deny applies (consent timeout → `declined`; `withdrawn` blocks playback; saga compensation per `session-recording.md` §5.7), pending the named owner and per-vertical bounds (default 90 days; regulated 7 years noted at `session-recording.md:764–767` as tenant-configurable input, not decided here).

## 5. Tenant-scoped storage placement (all seven store items)

Bare "stored in Postgres" (×7 in the prior draft) is replaced with tenant-scoped placement. Ciphertext blobs live in SeaweedFS per ADR-010; Postgres holds metadata + `object_ref` + wrapped/small fields. Anchor doctrine applies (ADR-025 §6: `public.users` is routing-only `{email_lookup, encrypted_email}`; any profile/verifier/`sub` accretion fails the schema test).

| #   | Item                                                                                     | Placement                                                                                                                               | Notes                                                                                                                                                                                                                                                                                                                  |
| --- | ---------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 1   | `wrapped_crk`                                                                            | `tenant_{id}.users.wrapped_crk` (identity-row scope)                                                                                    | CRK scope = identity-row scope: the wrapped copy lives on its own enrollment row. Prior `public.users.wrapped_crk` (TKT-125:90 pattern) is a doctrine violation — flagged as TKT-125-author follow-up, not edited here.                                                                                                |
| 2   | `wrapped_srk_p`                                                                          | `tenant_{id}.recording_session_keys(session_id, participant_sub, wrapped_srk, kid, version)` — **one row per participant (fan-out)**    | Single-SRK-value, per-participant wrap under each participant's `srkKEK_p`. Unstated fan-out in the prior draft is now explicit.                                                                                                                                                                                       |
| 3   | `wrapped_eph_priv_p`                                                                     | `tenant_{id}.recording_ephemeral_keys(session_id, artifact_id, participant_sub, wrapped_eph_priv, eph_pub, eph_pub_sig, kid, version)`  | Per participant per session/artifact.                                                                                                                                                                                                                                                                                  |
| 4   | `eph_pub_p` (+ signature)                                                                | Same row as (3); signature verified before DH (§6)                                                                                      | Public but authenticated — never raw unauthenticated DH input.                                                                                                                                                                                                                                                         |
| 5   | Recording ciphertext                                                                     | **SeaweedFS** `recordings/{tid}/{sid}/{artifact_id}` (ADR-010 storage model + namespace strategy); Postgres row holds `object_ref` only | Ciphertext-in-Postgres contradicts ADR-010 and `session-recording.md`'s own SeaweedFS flow — corrected here.                                                                                                                                                                                                           |
| 6   | IV                                                                                       | `tenant_{id}.recording_artifacts.iv` (single location, §6) alongside `object_ref`                                                       | Not duplicated across flows; RNG + AAD per §6.                                                                                                                                                                                                                                                                         |
| 7   | Metadata (`session_id`, `artifact_id`, `consent_status`, tier, format/codec, timestamps) | `tenant_{id}.recording_artifacts` (**not** `public.recording_artifacts`)                                                                | `public.recording_artifacts` (`session-recording.md:326, 638`) repeats the pre-ADR-025 pattern — corrected to tenant scope in the same round. `consent_status` writer / `CHECK` / transitions, lifecycle deleter/tombstone/reconciler owner, and Go-first migration-policy compliance are follow-up-ticket owned (§4). |

Schema-test gate: provision-time birth inventory follows ADR-025 §5 (tenant tables born at provision; `users`/`ident`/`memberships`/`invitations` tenant-scoped); the anchor schema test (fails if `public.users` gains profile/verifier/`sub` columns, ADR-025 §6) is cited as the enforcement gate for items 1–7.

## 6. Crypto pins (security-slice primaries, rationale recorded)

- **Asymmetric wrap (conditional):** no asymmetric CRK wrap remains after the §2 collapse, so no lt-wrap construction ships. If an asymmetric wrap is ever reintroduced, it MUST be **X25519 via HPKE-Base (RFC 9180)** with `info`/`aad` binding `kid || purpose || version || tenant || sub`; the recorded alternative is **libsodium sealed-box** (rejected as primary: weaker explicit context binding; accepted as fallback only with the same AAD bindings presealed inside the payload). Rationale: the prior draft's "Ed25519 wraps CRK" is a type error (signing keys do not wrap); HPKE-Base is the KEM construction; bindings prevent cross-tenant / cross-purpose / version-confusion replays.
- **eph_pub authenticity (mandatory):** each participant holds a distinct long-lived **Ed25519 signing key** per (person, tenant) (separate key from the X25519 DH key — the conflation dies here). `eph_pub_p` is signed over `(eph_pub || session_id || artifact_id || kid || version)`; recipients **verify-before-DH** with the kid-pinned public key and abort on failure (generic error). Rationale: unauthenticated `eph_pub` admits DH-MITM; session binding prevents cross-session transplant.
- **recDEK (mandatory):** `recDEK = HKDF-SHA256(salt = random-32B per session/artifact, IKM = raw DH bytes, info = length-prefixed (session_id || artifact_id || sorted participant eph_pubs || purpose || version))`, output 256-bit. Raw DH output is NEVER used directly as an AES key. Salt is stored alongside the artifact metadata (non-secret). Rationale: raw-DH-as-key lacks uniform randomness and domain separation; salt + length-prefixed info bind the session/artifact/participant set.
- **KDF labels (mandatory):** every HKDF use states function (`HKDF-SHA256`), salt (random-32B per scope, stored non-secret; `srkKEK`/`user_KEK` salts per session/participant), `info` encoding (length-prefixed concatenation, UTF-8, versioned labels e.g. `csprng-srk-kek-v1`, `csprng-user-kek-v1`), and output length (256-bit). Bare `HKDF(CRK, "label")` sketches are forbidden.
- **Wrapping AEAD (mandatory):** committing AEAD (AES-256-GCM as baseline; construction pinned per crypto-layers §7/ADR-017 pattern if superseded) with AAD binding `kid || purpose || version || tenant || sub` plus `session_id + artifact_id` for session-scoped wraps; unwrap failures generic (no oracle); no PII in headers/`kid`.
- **IV (single location):** the recording-content IV is generated once per artifact with a CSPRNG (96-bit for GCM), stored ONLY in `tenant_{id}.recording_artifacts.iv` (and prepended to the SeaweedFS byte layout per the one documented packing; the doc states which of the two is normative — table row, not both). AAD for the content AEAD binds `session_id || artifact_id || consent-scope || kid || version`. Prior `IV = random(12 bytes)` sketches without RNG/AAD/location are withdrawn.
- **`user_id` scope:** every `user_id` in KDF info / storage rows is the **tenant-local `sub`** (opaque per-enrollment identifier), never a global user id or email. Rationale: global/email identifiers correlate tenancies at rest (backups included) and violate ADR-025 unlinkability (§2).
- **Unwrap-slip fix:** all "unwrap CRK with lt_pub" / "unwrap with lt_priv" wordings are deleted; the ceremony is derive-KEK_identity → unwrap-CRK → derive-`srkKEK_p` → unwrap-SRK → derive-`user_KEK` → unwrap-`eph_priv` → DH + verify → HKDF → recDEK.

## 7. TKT-125 ↔ ADR-026 mapping (two DHKE instances, one CRK scope)

Booking DHKE (TKT-125 Flows 2–4: per-booking X25519 ephemeral consumer key × provider long-term key, `ciphertext_ephemeral` + `ciphertext_lt` backup) and recording DHKE (this ADR: per-session X25519 ephemerals × HKDF recDEK) are **two instances under one per-(person,tenant) CRK scope** — not forked hierarchies. Same nouns, different constructions, disjoint purposes:

|              | Booking (TKT-125)                                    | Recording (ADR-026)                                                |
| ------------ | ---------------------------------------------------- | ------------------------------------------------------------------ |
| Purpose      | Per-booking PII blinding for provider access         | Per-session recording confidentiality + consent-gated distribution |
| DH inputs    | Ephemeral consumer × long-term provider              | Ephemeral × ephemeral (1-1 v1; pairwise/MLS follow-on, §8)         |
| Backup       | `ciphertext_lt` retained (FS bounded, ADR-001 delta) | No `ciphertext_lt` analogue; retention per §4                      |
| Escrow cover | ADR-001 exceptions (a)/(b)                           | ADR-001 exception (c) (§3)                                         |

Cite `docs/architecture/crypto-layers.md` §3 purpose split: `booking` is the L2 purpose name; `session` belongs to **L1 CRK derivation only** — the recording `session` KEK label must never be mistaken for an L2 purpose or routed to Transit.

## 8. Consent is distribution gating (not cryptographic) + 1-1 scope

- **Consent-as-distribution-gating (stated):** host/participant consent gates **distribution** (pre-signed URL issuance, share approval, playback authorization, `consent_status` transitions) — not decryption mathematically. Any participant holding their `eph_priv` can re-derive recDEK independently once they hold the wrapped material; the server enforces _who receives URLs / whose wrapped rows are served_, it does not cryptographically withhold recDEK from a key holder. `session-recording.md:279` ("enforced at the server level, not the encryption level") is affirmed and cited.
- **Multi-party OPEN:** group consent semantics (all-party vs partial, per-track muting, dispute/revocation handling, `webrtc-group.md` §6 / `crypto-layers.md` §8 multi-party question) are acknowledged OPEN — not decided here.
- **Scope v1 = 1-1 only.** Bare `DHKE-Combine(my_eph_priv, [all_other_eph_pubs])` for groups is **forbidden** (undefined construction). Group support is a follow-on offering **pairwise or MLS**; the follow-on MUST state the required properties before any construction ships: participant-set agreement (who is in the info binding), transcript consistency, join/leave (forward/backward secrecy on membership change), per-recipient authentication (verify-before-DH for every pub), and consign/revoke semantics compatible with §4. Tree-based vs pairwise vs MLS is the follow-on's decision with rationale.

## 9. Alternatives (expanded — collapsed option recorded)

| Alternative                                                               | Reason (recorded with rationale)                                                                                                                                                                                                                                                                            |
| ------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| CRK derived from identity                                                 | Rejected: no cross-device portability without shared identity state; wrapped random CRK is the portability mechanism.                                                                                                                                                                                       |
| recDEK = HKDF(SRK, artifact_id)                                           | Rejected: no forward secrecy; SRK compromise exposes all recordings.                                                                                                                                                                                                                                        |
| recDEK wrapped under server key                                           | Rejected: server could decrypt; violates non-unwrap rule.                                                                                                                                                                                                                                                   |
| Static recDEK per user pair                                               | Rejected: no forward secrecy.                                                                                                                                                                                                                                                                               |
| recDEK = HKDF(CRK, session_id)                                            | Rejected: no forward secrecy; CRK compromise exposes all recordings.                                                                                                                                                                                                                                        |
| Keep lt_keypair indirection (KEK → lt → CRK)                              | Rejected (collapsed per §2): grep found no stated purpose beyond CRK wrapping; indirection adds ceremony, backup surface, and rotation coupling for zero threat-model gain. Direct KEK_identity → CRK wrap adopted.                                                                                         |
| Per-recipient wrap (recDEK wrapped per participant instead of DH-derived) | Rejected for v1: N-wrapped copies per artifact, distributor must be online, re-wrap on membership change; DH+HKDF gives independent re-derivation. Revisit if pairwise/MLS follow-on (§8) prefers explicit membership envelopes.                                                                            |
| L1+L2 escrow link (tenant-admin copy under L2 Transit)                    | Rejected for v1, OPEN as opt-in follow-on (cf. `session-recording.md:809, 815`): strict L1-only preserves the no-standing-decryption-right property; an L2 copy creates a standing admin decryption right requiring its own ADR, ceremony, and retention.                                                   |
| No escrow at all incl. wrapped (pure ephemeral, destroy at session end)   | Rejected: bricks cross-device re-derivation and legitimate recovery (re-download wrapped `eph_priv` → re-derive); cost exceeds the bounded-escrow risk given §3 conditions + §4 revocation/retention. Pure-ephemeral remains the L1 media-session rule (crypto-layers §3), not the recording-artifact rule. |
| Asymmetric CRK wrap under Ed25519 "lt_pub" (prior draft)                  | Rejected: type error — Ed25519 is signing, not KEM; unwrap-with-`lt_pub` wording is cryptographically incoherent. Conditional HPKE-Base pin (§6) is the only permitted asymmetric-wrap future.                                                                                                              |
| Raw DH output as AES key; unauthenticated eph_pub; bare DHKE-Combine      | Rejected: respectively non-uniform key material without domain separation; DH-MITM class; undefined group construction (§§6, 8).                                                                                                                                                                            |

## 10. Consequences

What this decision requires:

- Per-(person,tenant) CRK generation at enrollment (after OPAQUE/PassKey), wrapped directly with KEK*identity, stored at `tenant*{id}.users.wrapped_crk`.
- Per-session SRK (random) + per-participant `wrapped_srk_p` fan-out; per-participant X25519 ephemeral + signed `eph_pub`; per-participant `wrapped_eph_priv_p`; recDEK via DH+HKDF (§6) never stored; server never sees plaintext CRK, SRK, `eph_priv`, or recDEK.
- Ciphertext to SeaweedFS + `object_ref`; metadata/IV/wrapped rows to tenant tables (§5); committing-AEAD + AAD + generic-failure + no-PII-header discipline (§6); consent-gated distribution (§8); 24h default-deny interim + retention-owner follow-up (§4).
- ADR-001 exception-(c) appendix (separate commit) as the escrow permission; `session-recording.md` contradiction fixes in the same round (separate commit).

What is forbidden:

- Storing or reusing a CRK across tenants; `public.*` placement for recording rows; ciphertext blobs in Postgres.
- Storing CRK, SRK, `eph_priv`, or recDEK in plaintext on server; deriving recDEK from long-term keys only or from raw DH output; unauthenticated DH inputs; bare DHKE-Combine groups.
- Server-side unwrap endpoint for any L1 key material; consent-bypass distribution.

## 11. Deferred / OPEN

- KDF/AEAD final primitive selection beyond the §6 baselines (per crypto-layers §7 open questions; ADR-017 properties-now/values-open pattern). → NEW: TKT-181 recording KDF/AEAD finals (proposed owner security) — homes the §7 values-open finals TKT-004 (done) cannot own.
- Pairwise-or-MLS group follow-on with the §8 required properties stated. → NEW: TKT-182 recording pairwise-or-MLS follow-on (proposed owner architect) — states the §8 properties before any construction ships; TKT-157 explicitly excludes group behavior/DHKE-combine so it cannot home this.
- CRK rotation ceremony (on auth-method change or compromise) + per-tenant re-enrollment interaction (verifiers never ported, ADR-025 §5). → NEW: TKT-183 CRK rotation ceremony (proposed owner backend-lead) — interacts with TKT-141 per-tenant re-enrollment: rotation re-wraps within the tenancy only, verifiers never ported across tenants (ADR-025 §5).
- Ephemeral destruction timing within the §4 retention bounds (escrow-retained vs session-end-destroyed). → TKT-180 (backend-lead pro tem) — ephemeral when-to-destroy is the deleter's timing rule within the §4 bounds; TKT-146 explicitly excludes recording retention so it cannot home this.
- Retention/deletion owner ticket (lifecycle deleter, tombstone, reconciler, `consent_status` writer/`CHECK`/transitions, Go-first migration compliance). → TKT-180 (backend-lead pro tem) — mandated home; interim first (24h default-deny live before full lifecycle) per TKT-180 plan.
- Multi-party consent semantics; L1+L2 escrow opt-in; transcription as separate artifact. → NEW: TKT-184 recording multi-party consent semantics (proposed owner architect) + NEW: TKT-185 recording L1+L2 opt-in + transcription artifact (proposed owner architect, split at cut if heavy) — TKT-157 excludes multi-party consent/group behavior, TKT-180 excludes transcription, TKT-124 (done) cannot own a new L2-copy ceremony.

## References

- `docs/adr/ADR-001-e2ee-key-hierarchy.md` (E2EE scope, L1–L4, non-unwrap rule; TKT-125 delta 114–141; new exception (c))
- `docs/adr/ADR-025-tenant-isolated-identity.md` (§§1, 5, 6; birth inventory; anchor doctrine + schema-test gate)
- `docs/adr/ADR-010-object-storage.md` (SeaweedFS `recordings/{tid}/{sid}`, `object_ref` linkage, retention via envelope deletion)
- `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md` (booking DHKE instance; read-only here)
- `docs/architecture/crypto-layers.md` (L1–L4, booking/session purpose split §3, §7–§8 open questions)
- `docs/architecture/key-hierarchy-auth.md` (auth-to-KEK boundary; lt-indirection grep basis)
- `docs/architecture/key-hierarchy-lifecycle.md` (key lifecycle)
- `docs/architecture/session-recording.md` (recording architecture; aligned in same round)
