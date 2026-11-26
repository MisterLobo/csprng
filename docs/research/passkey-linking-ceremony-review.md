# Linking-ceremony review — ADR-017 §6 / advisory A1 evidence (TKT-242)

- **Date:** 2026-11-26
- **Ticket:** [TKT-242](../tickets/TKT-242-passkey-device-matrix-recovery.md) (AC3 evidence artefact)
- **Rule source:** [ADR-017 §6](../adr/ADR-017-auth-constructions.md) (accepted 2026-09-12, byte-frozen — cited one-way only; this review does not amend it)
- **Document class:** EVIDENCE only. This review neither implements nor specifies a device-enrollment page, a linking endpoint, or any production passkey change.

## 1. The ratified rule and its advisory

ADR-017 §6 RATIFIED: _"Linking ceremony: adding a passkey to a live account is authenticated (proves control of the existing credential) with step-up"_ (`docs/adr/ADR-017-auth-constructions.md:65`). The requirement has two halves: the ceremony must prove control of the credential already on the account, and that proof must be a step-up — not a bare session cookie or a claim that the account exists.

The same ADR keeps _"fallback and linking-rule detail"_ OPEN in §6, with the device-matrix test report plus the recovery-kit flow review record as named evidence and the rule "phishing resistance grows without locking out endpoints lacking passkeys" (`:66`). The secreview advisory table carries A1 explicitly: _"A1 fallback-linking ceremony | §6 | frontend-lead | Linking-ceremony review record + device-matrix test report"_ (`docs/adr/ADR-017-auth-constructions.md:99`). This document is that linking-ceremony review record half; it does not decide the OPEN detail and does not substitute for the device-matrix report.

## 2. Step-up arms present in the tree

The step-up mechanism the rule refers to has two decided arms in the repository, both in `apps/core/internal/authz/sudo.go`:

| Evidence                                                                                                                                                                                                                       | What it establishes                                                                                                     |
| ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------- |
| `SudoArm` with `ArmOpaqueReLogin = "opaque-relogin"` and `ArmPasskeyPRF = "passkey-prf"`; `validArm` admits only those two (`apps/core/internal/authz/sudo.go:123-136`)                                                        | Two named ceremony arms, not an open-ended factor list; unknown arms are not admitted                                   |
| `SudoRecord` is bound to the rotating session id (Core JWT `jti`), never a stable user id (`:152-162`)                                                                                                                         | The grant is session-bound; it is not a standing account attribute                                                      |
| `ErrSudoDenied` is the single generic denial for expired, wrong-credential, tampered, missing, session-mismatch, and consumed grants — explicitly "one error, no cause" (`:164-168`)                                           | Step-up failures do not distinguish cause, consistent with the no-enumeration posture in `docs/design/privacy-ux.md` §9 |
| `StepUpOpaque(sessionID, tenant, sub, proofOK, now)` mints a Tier-2 window grant on the server-side OPAQUE proof verdict (`:170-176`)                                                                                          | Existing-credential control can be proven through OPAQUE re-login                                                       |
| `StepUpPasskey(sessionID, tenant, sub, prfOK, now)` mints the same Tier-2 window grant on local PRF verification (`:178-184`)                                                                                                  | Existing-credential control can be proven through a passkey PRF evaluation                                              |
| `StepUpTier3(arm, ..., opID, ceremonyOK, now)` requires a valid arm and a non-empty `opID`, producing one single-operation grant with no carryover (`:186-199`); `stepUp` is the shared mint with an absolute TTL (`:201-205`) | Both arms converge on the same record shape and a bounded grant                                                         |

The significance for A1 is that the tree already contains fail-closed, session-bound step-up primitives on both arms — so the ratified "with step-up" half has a carrier in code. That is evidence about the _mechanism_, not evidence that a linking ceremony was performed or that a linking UI exists. These are sudo-elevation primitives; this review does not claim they are wired to a device-enrollment surface.

## 3. Verified from repository evidence

1. ADR-017 §6 ratifies the authenticated-with-step-up linking rule verbatim (ADR-017:65) and leaves linking-rule detail OPEN (`:66`).
2. Advisory A1 is owned by §6 and its removal artefacts are the linking-ceremony review record plus the device-matrix test report (`docs/adr/ADR-017-auth-constructions.md:99`).
3. The two step-up arms, the generic denial, the session-bound record, and the single-use Tier-3 grant exist as recorded in §2 (`apps/core/internal/authz/sudo.go:123-205`).
4. The frozen passkey mockups explicitly place "fallback and linking" among the TKT-242-gated OPEN values and decide or narrow none of them (`docs/design/passkey-auth-mockups.md:208-222`); step-up UX is excluded from that artifact (`:218`), and its enrollment/login contract decides no §6 OPEN value (`:16`).

No linking ceremony was executed, no device was enrolled, and no step-up grant was minted as part of this review. "Review" here means a review of the ratified rule and its step-up carrier in the tree.

## 4. Boundary — evidence, not a device-linking implementation

- This document does **not** implement or specify a device-enrollment page, a linking endpoint, an attestation policy, a UV posture, or a fallback/linking rule. Those are §6 OPEN values whose DRI is `frontend-lead` and acceptor is `security` (ADR-017:66); this review records no decision about them.
- Parent [TKT-245](../tickets/TKT-245-adr-017-evidence-artefacts.md) excludes "production changes of any kind" and changes to ADR-017 from its scope (`docs/tickets/TKT-245-adr-017-evidence-artefacts.md:37-40`). TKT-242's own scope excludes passkey implementation changes (`docs/tickets/TKT-242-passkey-device-matrix-recovery.md:35-40`).
- The device-linking UI is a separate ruling: the §6 OPEN "fallback and linking" value remains the designated place for it (ADR-017:66; `docs/design/passkey-auth-mockups.md:216`), and [TKT-189](../tickets/TKT-189-account-device-continuity.md) is a `draft` research ticket whose reconnaissance records that the data model has no device entity and that "no ticket owns a device-add ceremony" (`docs/tickets/TKT-189-account-device-continuity.md:76-82`, `:128-130`). This review neither advances nor decides that work.

## 5. Deferred — live steps not performed

| Deferred item                                                 | Reason                                                                                                    | Status                                  |
| ------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------- | --------------------------------------- |
| Executing a linking ceremony on a live account                | No live service, device, or authenticator is in scope for this lane; the rule is reviewed as text only    | `deferred` — no live service or device  |
| Observing a `StepUpOpaque` / `StepUpPasskey` grant at runtime | The cited arms were read in source, not invoked; no venue was contacted                                   | `deferred` — source-level evidence only |
| Specifying a device-enrollment or linking page                | Owned by the §6 OPEN "fallback and linking" value / separate TKT-189 ruling, not by TKT-242 evidence work | `deferred` — separate ruling required   |
| Pinning attestation expectations or UV posture values         | Both are §6 OPEN and this document is evidence, not a value decision                                      | `deferred` — OPEN value, not this slice |
| Device-matrix results                                         | Device matrix is a separate artefact under the same parent; none are claimed here                         | `deferred` — separate artefact          |

## 6. Items tagged `verify`

- `verify` — whether the two sudo arms are wired to any production linking surface was not established by this review; only their definitions in `apps/core/internal/authz/sudo.go:123-205` were verified.
- `verify` — whether a linking-ceremony endpoint exists elsewhere in the tree was not searched by this lane; no such endpoint is asserted here.
- `verify` — whether TKT-189 will own the future device-add ceremony remains a scope question in that draft ticket (`docs/tickets/TKT-189-account-device-continuity.md:128-130`); no ownership is decided here.

## 7. Boundary recap

This review supplies the linking-ceremony review record named by ADR-017 §6 / A1 for TKT-242 AC3. It does not tick an acceptance criterion, change ticket status, amend ADR-017, or close anything. AC ticking and close-out remain with the team lead.
