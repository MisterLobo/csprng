# Ticket: CRK rotation ceremony

- **Type:** feature
- **Tags:** backend, security
- **Status:** draft
- **Responsible agent:** backend-lead (owner pro tem — confirm at first row)
- **Created:** 2026-09-26
- **Linked sessions:** `docs/sessions/2026-09-26.md`
- **ADR:** `docs/adr/ADR-026-recording-key-hierarchy.md` §11 (ceremony on auth-method change or compromise + per-tenant re-enrollment interaction, verifiers never ported per ADR-025 §5)
- **Related:** TKT-179 (box 3 homes here); TKT-141 (per-tenant re-enrollment); ADR-025 §5 (verifiers never ported)

## Goal

CRK rotation is a defined ceremony: ordered re-wrap within the tenancy only, `kid` versioning, failure atomicity, old-key retirement — interacting with per-tenant re-enrollment without ever porting verifiers.

## Background / context

Homed from ADR-026 §11 by the TKT-179 pass. Rotation re-wraps within the tenancy only; verifiers are never ported across tenants (ADR-025 §5). Resolves the auth-doc tension (re-wrap vs new-CRK) with a stated ceremony.

## Scope

- In scope: ceremony order (new CRK → re-wrap provider privkey, consumer LT key, live escrowed privs), `kid` versioning, atomicity/rollback, retirement, per-tenancy (N ceremonies per human) semantics.
- In scope (2026-10-27 amendment): the identity row's `wrapped_own_data_key` + `wrapped_own_data_key_nonce` + `own_data_kek_salt` re-wrap, and the booking recovery columns `ciphertext_lt`/`ciphertext_lt_nonce` and `ephemeral_consumer_wrapped_privkey`/`ephemeral_consumer_wrapped_privkey_nonce` — the columns produced and persisted by [TKT-051p](TKT-051p-ciphertext-lt-producer.md) and [TKT-051n](TKT-051n-ephemeral-consumer-wrapped-privkey.md), stored by [TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md). `ciphertext_ephemeral`/`ciphertext_ephemeral_nonce` are NOT in this class: their key is the per-booking `booking_key`, not a CRK descendant.
- Out of scope: implementation (follows the ceremony); TKT-125 Phase 5 consumes it.

## Plan

1. Confirm owner at first row; define ceremony with reasoning.
2. Security reviews atomicity/versioning; record back into ADR references.

## Decision log (reasoning required)

| Date       | Decision                                             | Reasoning                                                                                  | Alternatives rejected (and why)                   |
| ---------- | ---------------------------------------------------- | ------------------------------------------------------------------------------------------ | ------------------------------------------------- |
| 2026-09-26 | Cut as TKT-179 box-3 home (proposed owner)           | Ceremony needs a ticket with a named owner or rotation ships ad hoc                        | Leave in §11 homeless (rejected: silent death)    |
| 2026-09-26 | Owner pro tem backend-lead, confirm-or-replace first | Mirrors TKT-180 pattern: ownerlessness is what the ticket ends, not what blocks opening it | Wait for volunteer (rejected: re-creates the gap) |
| 2026-10-27 | Rotation MUST cover `wrapped_own_data_key` and the booking recovery columns, and it is REWRAP-not-REMINT for the own-data key | ADR-026:347 already requires REWRAP-not-REMINT for `wrapped_own_data_key` on CRK rotation. The own-data key is the wrapping key for `ciphertext_lt` (TKT-051p) and `ephemeral_consumer_wrapped_privkey` (TKT-051n), so re-wrapping the SAME own-data key under the new CRK leaves both readable, while re-minting the own-data key strands every one of them and needs a per-row re-encryption pass with a plaintext window. `ciphertext_ephemeral` is sealed under the per-booking `booking_key` (X25519 DH), not under a CRK descendant, so it is unaffected by CRK rotation and MUST NOT be re-encrypted here. | Re-mint the own-data key (rejected: strands every `ciphertext_lt` and the wrapped ephemeral private key, requires re-encrypting every booking row, and contradicts ADR-026:347; ADR-026:63's re-mint text is about the CRK, not the own-data key); leave the booking columns out of the ceremony (rejected: a rotation that re-wraps the own-data key but does not verify the dependent recovery blobs leaves a split where the own-data key opens but the ephemeral pair is unreadable); re-encrypt `ciphertext_ephemeral` (rejected: it is not CRK-derived, and re-encrypting it would need the ephemeral private key and the provider LT private key, neither of which rotation holds) |

## Acceptance criteria

- [ ] Ceremony defined (order, versioning, atomicity, retirement, per-tenancy semantics).
- [ ] ADR reference updated; TKT-125 Phase 5 unblocked on ceremony.

## Verification

Not yet run (draft; no edits).

## Risks / open questions

- Re-wrap vs new-CRK tension with key-hierarchy-auth (password → passkey: no key-material change) must be resolved in the ceremony, not deferred.
- `wrapped_own_data_key` is the load-bearing rewrap: if the ceremony re-mints it instead of re-wrapping the same key, every `ciphertext_lt` ([TKT-051p](TKT-051p-ciphertext-lt-producer.md)) and `ephemeral_consumer_wrapped_privkey` ([TKT-051n](TKT-051n-ephemeral-consumer-wrapped-privkey.md)) becomes unreadable. A re-mint is a separate destructive migration with a per-row re-encryption plan, not a rotation step.
- The booking crypto columns are not one rotation class. `ciphertext_lt`/nonce and the wrapped ephemeral pair follow the own-data key and must be verified after the re-wrap; `ciphertext_ephemeral`/nonce follow the per-booking `booking_key` and must not be re-encrypted on CRK rotation ([TKT-051m](TKT-051m-booking-crypto-envelope-persistence.md) stores them; [TKT-051p](TKT-051p-ciphertext-lt-producer.md) and [TKT-051n](TKT-051n-ephemeral-consumer-wrapped-privkey.md) produce them).
