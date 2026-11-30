# Passkey device matrix — ADR-017 §6 evidence (TKT-242)

- **Date:** 2026-11-26
- **Ticket:** [TKT-242](../tickets/TKT-242-passkey-device-matrix-recovery.md) (AC1; one of four §6 evidence artefacts)
- **Evidence for:** [ADR-017](../adr/ADR-017-auth-constructions.md) §6 OPEN item (`:63-66`) and advisory A1 (`:99`)
- **Link direction:** one-way. Accepted ADR-017 is byte-frozen and is **not** edited by this report.
- **Nature:** repository-evidence **device matrix**, not a physical test report. Every cell that needs a real authenticator is `deferred` with a named reason.

## 1. Provenance and limits

This report defines the browser × OS × device matrix for WebAuthn passkey and PRF-salt capability **from repository evidence only**. No physical device was contacted, no WebAuthn ceremony was executed, no browser was launched, and no live service, venue or email infrastructure was used. **No test result is claimed anywhere in this document.**

Evidence used (all material claims carry a source):

| Source                                                                                                             | What it supplies                                                                      |
| ------------------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------- |
| `ADR-017-auth-constructions.md:65-66`                                                                              | Ratified §6 passkey properties; the OPEN list, its named evidence and its rule        |
| `ADR-017-auth-constructions.md:99`                                                                                 | Advisory A1 — linking ceremony + device-matrix report                                 |
| `docs/architecture/key-hierarchy-auth.md:82-116`                                                                   | Enrollment, PRF capability by platform, enrollment rule, fallback and migration rules |
| `ADR-017a-passkey-prf-salt-policy.md:35-39`                                                                        | D1–D3: probed capability, first-class non-PRF passkey, `no silent downgrade`          |
| `docs/architecture/passkey-passwordless-auth.md:51-67,106-131`                                                     | Non-binding design/spec-only shape; cited for flow shape, binds nothing               |
| `docs/design/passkey-auth-mockups.md:23-37,181-222`                                                                | Frozen wireframes-in-words (TKT-404b) and the no-capability-signal invariant          |
| `docs/tickets/TKT-404e-webauthn-enrollment-probe.md:19,23,71` and `TKT-404f-webauthn-login-unlock-branch.md:23,73` | Fake-based implementation specs consuming the frozen artifact                         |
| `docs/tickets/TKT-242-passkey-device-matrix-recovery.md:14-16,28-41,66-84`                                         | Ticket scope and the available/deferred disposition rule                              |

## 2. The §6 rule, quoted verbatim

> "phishing resistance grows without locking out endpoints lacking passkeys"

Source: `ADR-017-auth-constructions.md:66` (`Rule:` of the §6 OPEN item). This is the constraint on every row below: an endpoint that lacks a passkey, or whose passkey cannot supply the PRF salt, keeps a phishing-resistant factor where it has one and an OPAQUE fallback where it does not. No endpoint is removed from the account on capability grounds.

**Non-PRF passkeys stay first-class.** ADR-017 §6 ratifies prefer-passkey with OPAQUE fallback under the same `sub` (`:65`); ADR-017a D2 pins that a `non-PRF-salt` passkey still authenticates as a WebAuthn first factor, with the explicit OPAQUE unlock under the same tenant-scoped `sub`, **no `sub` fork** and **no re-encryption**, and that roaming the passkey to a device with a different result changes only the in-memory unlock route (`ADR-017a-passkey-prf-salt-policy.md:37`). The repo's key-hierarchy notes state the same enrollment rule — any FIDO2 authenticator may enroll, PRF capability is checked and noted, and non-PRF passkeys are **not rejected** (`docs/architecture/key-hierarchy-auth.md:106`) — and that both paths terminate at the same `rootKEK` with no re-encryption (`:110-116`).

## 3. Matrix axes

- **Browser / API axis:** WebAuthn `navigator.credentials.create` (`TKT-404e:71`) and `navigator.credentials.get` (`TKT-404f:73`); the PRF extension is requested as `extensions: { prf: {} }` at enrollment (`TKT-404e:71`).
- **OS axis:** Apple, Android, Windows and macOS platform surfaces, named by `docs/architecture/key-hierarchy-auth.md:89,93-94,103-104`.
- **Authenticator / device axis:** Apple Secure Enclave, Android KEK, YubiKey 5+ firmware 5.7+, Windows Hello, Safari platform authenticator, and the generic FIDO2 class (`key-hierarchy-auth.md:103,106`).
- **Version axis:** **no** browser version or OS version string is pinned in any cited source. Version cells are therefore tagged `verify` and are deferred in full; no version is invented here.

## 4. Surface matrix — repo-backed posture and disposition

"Available" means the posture is recorded in repository evidence and can be reported without hardware. It does **not** mean a live test was run. "Deferred" means a real authenticator or a missing ruling is required.

| Surface (browser × OS × authenticator class)     | Repo evidence                                      | Capability posture from that evidence                                                                                                               | Portion                                                                                                                              |
| ------------------------------------------------ | -------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Mobile — Apple platform surface / Secure Enclave | `key-hierarchy-auth.md:89,103,110`                 | Listed as PRF-capable class; PRF path gives full passwordless unlock; mobile + PRF-capable passkey → passwordless                                   | **available** (posture); **deferred**: real iOS device + Secure Enclave ceremony — no physical device contacted                      |
| Mobile — Android platform surface / Android KEK  | `key-hierarchy-auth.md:89,103,110`                 | Listed as PRF-capable class; mobile + PRF-capable passkey → passwordless                                                                            | **available** (posture); **deferred**: real Android device or emulator with a genuine authenticator — none contacted                 |
| Hardware key — YubiKey 5+ firmware 5.7+          | `key-hierarchy-auth.md:103`                        | Listed as PRF-capable class                                                                                                                         | **deferred**: physical token and firmware level must be confirmed (`verify`); no token present                                       |
| Desktop — Windows Hello on a Windows browser     | `key-hierarchy-auth.md:93-94,104`                  | "limited PRF support"; OPAQUE fallback used                                                                                                         | **available** (documented limited posture); **deferred**: real Windows Hello ceremony to resolve the per-build PRF result (`verify`) |
| Desktop — Safari on macOS                        | `key-hierarchy-auth.md:93-94,104`                  | "limited PRF support"; OPAQUE fallback used                                                                                                         | **available** (documented limited posture); **deferred**: real macOS/Safari ceremony to resolve the per-build PRF result (`verify`)  |
| Generic — any FIDO2 authenticator                | `key-hierarchy-auth.md:106`; `ADR-017a:37`         | Enrollment allowed; capability noted at enrollment; non-PRF passkey is a first-class factor with explicit OPAQUE unlock                             | **available** (rule); **deferred**: any specific device's actual result                                                              |
| Roaming — same passkey observed on two devices   | `key-hierarchy-auth.md:101,111-114`; `ADR-017a:37` | Same passkey should yield the same PRF output where supported; a changed result changes only the unlock route, not `sub`, enrollment or stored keys | **available** (invariant); **deferred**: cross-device live verification — no two physical endpoints contacted                        |
| Browser / OS **version** inventory               | none in cited evidence                             | Not recorded in the repo                                                                                                                            | **deferred** in full (`verify`) — no version string invented                                                                         |

## 5. Available portion — what this document delivers

1. The matrix axes and the named surfaces, each with its repository source.
2. The classification rule: PRF-capable mobile/authenticator class vs. limited-support desktop class vs. generic FIDO2, with OPAQUE fallback as the named path for the latter two (`key-hierarchy-auth.md:89-112`).
3. The first-class-status invariant for non-PRF passkeys from ADR-017 §6 and ADR-017a D2.
4. The explicit version gap: version cells are unverified, not guessed.
5. The one-way evidence link to ADR-017 §6; no ADR byte is changed.

## 6. Deferred portion — named, not tested

| Deferred item                              | Named reason                                                                                          | What would clear it                                                                                |
| ------------------------------------------ | ----------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------- |
| iOS / Secure Enclave ceremony              | No physical iOS device contacted                                                                      | A real device, browser and enrolled passkey; out of scope for this docs-only ticket (`TKT-242:40`) |
| Android / Android KEK ceremony             | No physical Android device contacted                                                                  | A real device (or emulator with a genuine authenticator)                                           |
| YubiKey 5+ firmware 5.7+                   | Token not present; firmware level `verify`                                                            | Physical token with confirmed firmware                                                             |
| Windows Hello PRF determination per build  | No Windows host contacted; limited support is documented, not resolved (`key-hierarchy-auth.md:104`)  | Real Windows Hello ceremony on named builds                                                        |
| Safari (macOS) PRF determination per build | No macOS host contacted; limited support is documented, not resolved (`:104`)                         | Real Safari ceremony on named builds                                                               |
| Browser/OS version inventory               | No version string in the cited evidence (`verify`)                                                    | A user/DRI ruling or measured inventory; none invented here                                        |
| `attestation expectations`                 | ADR-017 §6 OPEN, TKT-242-gated; no value pinned at `ADR-017:66`                                       | DRI `frontend-lead`, acceptor `security` (`ADR-017a:72`)                                           |
| `UV posture values`                        | ADR-017 §6 OPEN, TKT-242-gated; no value pinned at `ADR-017:66`                                       | DRI `frontend-lead`, acceptor `security` (`ADR-017a:73`)                                           |
| `fallback and linking` detail              | ADR-017 §6 OPEN, TKT-242-gated; the other lane's recovery-kit/linking evidence is a separate artefact | DRI `frontend-lead`, acceptor `security` (`ADR-017a:74`)                                           |

## 7. Relation to the frozen mockups and the fake-based specs

- TKT-404b froze the wireframes-in-words and interaction specification (`docs/design/passkey-auth-mockups.md:1-8`). Its contract: the PRF-salt probe is non-blocking; salt-capable and `non-PRF-salt` passkeys render identically with no rejection, demotion or lesser-account state; login is passkey-first with the explicit OPAQUE unlock route after the WebAuthn assertion; no TOTP, email OTP, SMS or push affordance exists (`:23-37`). Its §5 **no-capability-signal invariant** forbids any observable surface from revealing a PRF-salt result (`:181-204`). This matrix supplies the surface inventory that those frozen flows assume; it changes no wireframe.
- TKT-404e and TKT-404f implement that artifact verbatim with **fake-based** enrollment-probe and login-unlock specs (`docs/design/passkey-auth-mockups.md:226-233`; `TKT-404e:19`, `TKT-404f:23`). Their tests do not require physical authenticators, so this report's deferred hardware cells do not block them.
- §6 of the frozen mockups explicitly leaves attestation expectations, UV posture values and fallback/linking as TKT-242-gated OPEN values and decides none of them (`docs/design/passkey-auth-mockups.md:208-222`). This report keeps the same boundary.
- The `rpId` fixed-day-one rule consumed by TKT-404e/404f is recorded in the companion evidence note [`passkey-rpid-domain-note.md`](passkey-rpid-domain-note.md); no domain value is introduced by either note.

## 8. No fabricated results

No row above reports an executed ceremony, a measured PRF output, a device response, a firmware observation, an attestation value or a UV posture. Uncertain items are tagged `verify`; hardware-dependent items are `deferred` with a named reason. This is the device-matrix **evidence** artefact named by ADR-017 §6 and TKT-242 AC1, not a passed test suite.

## References

- [ADR-017-auth-constructions.md](../adr/ADR-017-auth-constructions.md) §6 (`:63-66`) and advisory A1 (`:99`) — cited one-way; accepted and byte-frozen.
- [ADR-017a-passkey-prf-salt-policy.md](../adr/ADR-017a-passkey-prf-salt-policy.md) D1–D3 (`:35-39`), deferred table (`:66-76`).
- [key-hierarchy-auth.md](../architecture/key-hierarchy-auth.md) §4 (`:82-116`).
- [passkey-passwordless-auth.md](../architecture/passkey-passwordless-auth.md) — design/spec-only; cited for shape, binds nothing.
- [passkey-auth-mockups.md](../design/passkey-auth-mockups.md) — frozen TKT-404b artifact; TKT-404e/404f handoff.
- [TKT-242](../tickets/TKT-242-passkey-device-matrix-recovery.md) — owning ticket.
