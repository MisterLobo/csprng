# Recovery-kit flow review — ADR-017 §6 evidence (TKT-242)

- **Date:** 2026-11-26
- **Ticket:** [TKT-242](../tickets/TKT-242-passkey-device-matrix-recovery.md) (AC2 evidence artefact)
- **Rule source:** [ADR-017 §6](../adr/ADR-017-auth-constructions.md) (accepted 2026-09-12, byte-frozen — cited one-way only; this review does not amend it)
- **Document class:** evidence review of repository text. No live service, email delivery, authenticator, device or recovery-key material was contacted or exercised.

## 1. The rule under review

ADR-017 §6 RATIFIED states the recovery-kit gate: _"forgot" leads to recovery-kit restoration and credential re-enrollment, NOT a password reset — email-link reset is rejected as account-takeover-by-email_ (`docs/adr/ADR-017-auth-constructions.md:65`). The same section keeps the detail OPEN — attestation expectations, user-verification posture values, and fallback and linking-rule detail — with the device-matrix test report plus the recovery-kit flow review record named as evidence, and the rule "phishing resistance grows without locking out endpoints lacking passkeys" (`:66`). This document supplies only the named evidence; it pins no OPEN value and makes no ruling on the expired 2026-10-12 review.

The design source behind that rule is `docs/design/privacy-ux.md` §3 (ADR-017:120 cites it as `docs/design/privacy-ux.md` §3 and §9; there is no `docs/architecture/privacy-ux.md` in this tree). Its recovery decision is explicit:

- UX decision table: _"No 'email sent' on forgot password"_ — rationale, _"Would reveal if account exists"_ (`docs/design/privacy-ux.md:177`). This is an anti-enumeration constraint, not a delivery mechanism.
- Recovery flow: traditional _"Email link → New password → Old data accessible"_ is contrasted with _"Restore your identity → Recovery Kit required → Re-enroll credentials"_, with the data consequence _"DECRYPTED with new key (if E2EE keys involved)"_ and _"User choice: which data to re-link"_ (`:200-212`).
- The gate itself: _"The 'Forgot passphrase?' link leads to recovery kit restoration, NOT password reset. This is intentional — it prevents account takeover via email."_ (`:214`).

So the reviewed gate is a key-possession restoration, not an identity assertion delivered by email. An email-link password reset is rejected because possession of a mailbox would be enough to take over the account; the recovery kit is the carrier of key material, and credential re-enrollment follows from it. No email-delivery design is implied or approved here — the design says no "email sent" surface, so a delivery step would itself have to avoid enumeration (`docs/design/privacy-ux.md:177`), and no such surface was exercised.

## 2. Recovery-key unwrap path as documented in the tree

`docs/architecture/key-hierarchy-auth.md` §4.1 (`:120-193`) is the mechanism the restoration relies on. It is repo evidence of a designed path, not evidence that a flow was run:

| Step                                                                                                                                                                                                             | Repository evidence                                                   |
| ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------- |
| Recovery key is a high-entropy random value (256 bits / 24 words), generated once at onboarding, stored wrapped, never in plaintext                                                                              | `docs/architecture/key-hierarchy-auth.md:122`, `:124-139`, `:154-158` |
| It is a direct `rootKEK` accessor: it bypasses OPAQUE/passkey auth and unwraps `rootKEK` without going through either ceremony                                                                                   | `:122`, `:141-148`                                                    |
| At onboarding the recovery key is wrapped with a KEK derived from OPAQUE, with an encrypted copy in cloud backup and a physical copy given to the user                                                           | `:150-158`                                                            |
| Device-loss path: new device → enter recovery key → recovery key unwraps `rootKEK` → account restored                                                                                                            | `:160-164`, `:178-185`                                                |
| After the unwrap, `rootKEK` unwraps purpose-specific KEKs (identity → identity privkey, session → session DEKs, storage → storage DEKs)                                                                          | `:181-185`                                                            |
| Safeguards named in the design: rate-limit recovery attempts and enforce entropy; recommend physical safeguarding; one-time-use option that regenerates the key after successful recovery; audit recovery events | `:166-173`                                                            |
| Recovery event is logged (`account_recovery`, actor, timestamp, success/failure)                                                                                                                                 | `:187-190`                                                            |
| Blast radius is stated, not softened: the recovery key grants full account access; whoever holds it has the keys                                                                                                 | `:193`                                                                |

Two consequences matter to the recovery-kit review. First, the restoration is key-derived, so credential re-enrollment after restoration is consistent with "both paths terminate at the same `rootKEK`" (`:112-116`): the wrapped DEK tree remains valid and no re-encryption is required by the documented migration rule. Second, the recovery key is an auth-method-agnostic fallback (`:146`), which is what makes it the gate for endpoints lacking a passkey; that is the same rationale ADR-017 §6 records as its OPEN item rule (ADR-017:66).

## 3. Verified from repository evidence

All statements above are verified by reading the cited files at the 2026-11-26 HEAD. Specifically verified:

1. ADR-017 §6 carries the recovery-kit rule verbatim and rejects email-link reset (ADR-017:65), and names this review record as evidence (ADR-017:66, ADR-017:99 advisory table context).
2. `docs/design/privacy-ux.md` §3 carries the "no email sent on forgot password" decision (`:177`) and the restoration-not-reset flow (`:200-214`).
3. `docs/architecture/key-hierarchy-auth.md` §4.1 documents the 24-word/256-bit key, the direct `rootKEK` unwrap, the device-loss path, the purpose-specific KEK fan-out, the safeguards, and the recovery audit entry (`:120-193`).
4. `docs/design/passkey-auth-mockups.md` §6 names attestation expectations, UV posture values, and "fallback and linking" as TKT-242-gated OPEN values and states that the artifact decides or narrows none of them (`:208-222`); its frozen enrollment/login contract decides no §6 OPEN value (`:16`).

Nothing in this review claims the flow was executed end to end. The phrase "flow review" here means a review of the documented gate and its documented key path against the cited sources.

## 4. Deferred — live steps not performed

| Deferred item                                                                               | Reason                                                                                                                                                                                                                    | Status                                       |
| ------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------- |
| Delivery of a real recovery kit to a mailbox or any other channel                           | No email delivery infrastructure was contacted, and no live service may be started from this lane; the UX rule also forbids an "email sent" surface that would reveal account existence (`docs/design/privacy-ux.md:177`) | `deferred` — no delivery venue in scope      |
| Generation, storage, or entry of a real 24-word recovery key                                | No physical or synthetic recovery-key material and no authenticator were available in this environment; the path is documented only (`docs/architecture/key-hierarchy-auth.md:120-193`)                                   | `deferred` — no key material / authenticator |
| End-to-end "forgot" → restoration → credential re-enrollment exercise against a running app | Would require a live auth service and a real device; prohibited for this lane and absent from its scope                                                                                                                   | `deferred` — no live service or device       |
| Verification of the `account_recovery` audit entry and recovery rate limiting at runtime    | The cited document is a design/spec source; no venue or running service was used                                                                                                                                          | `deferred` — design-only evidence            |
| Exact UI copy for a future recovery-kit screen                                              | No such copy is fixed in the cited sources and inventing copy would create a decision this ticket does not own                                                                                                            | `deferred` — no decided copy to cite         |

## 5. Items tagged `verify`

- `verify` — whether a recovery-kit delivery mechanism exists anywhere in the code as of this HEAD was not searched as part of this lane; this document asserts only the design rule and does not claim implementation status.
- `verify` — whether the one-time-use regeneration option (`:172`) is implemented or only designed; the source phrases it as an option, so no implemented behavior is asserted.
- `verify` — whether the "user choice: which data to re-link" step (`docs/design/privacy-ux.md:211`) has a specified interaction surface; none was found in the cited sources, and none is specified here.

## 6. Boundary

This review records evidence for TKT-242 AC2 only. It does not implement a recovery-kit flow, does not change production passkey or auth behavior (parent TKT-245 excludes production changes of any kind), does not amend accepted ADR-017, and does not tick an acceptance criterion or close the ticket. AC ticking and close-out remain with the team lead.
