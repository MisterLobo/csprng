# `rpId` / domain rule note — ADR-017 §6 advisory A5 evidence (TKT-242)

- **Date:** 2026-11-26
- **Ticket:** [TKT-242](../tickets/TKT-242-passkey-device-matrix-recovery.md) (AC4; one of four §6 evidence artefacts)
- **Evidence for:** [ADR-017](../adr/ADR-017-auth-constructions.md) §6 (`:65`) and advisory **A5** at `ADR-017-auth-constructions.md:103`
- **Link direction:** one-way. Accepted ADR-017 is byte-frozen and is **not** edited by this note.
- **Disposition:** the apex-canonical fixed-`rpId` rule is **RATIFIED** and recorded below; the white-label custom-domain disposition is **OPEN / deferred** and is not decided here.

## 1. The ratified rule, quoted verbatim

> "`rpId` fixed day one — the brand's canonical authentication apex recorded at tenant onboarding, one value per brand, immutable, so P1 needs no re-enrollment (moved here from §3; §3 cross-refs)."

Source: `ADR-017-auth-constructions.md:65` (§6, RATIFIED line). The rule's four properties, all from that line, are:

| Property                                 | Source       |
| ---------------------------------------- | ------------ |
| One value per brand                      | `ADR-017:65` |
| Fixed day one                            | `ADR-017:65` |
| Immutable (so P1 needs no re-enrollment) | `ADR-017:65` |
| Recorded at tenant onboarding            | `ADR-017:65` |

The reason the immutability matters is already in the repo: passkeys bind to the relying-party id at creation, so a change would orphan them and force re-enrollment (`docs/architecture/passkey-passwordless-auth.md:51-55`). That design spec is **design/spec-only** and binds nothing on its own (`:3-10`); the binding source is ADR-017 §6 as cited above.

**No domain string is introduced by this note.** None of the cited sources supplies a concrete domain, and none is invented here.

## 2. Advisory A5 — source and scope

A5 at `ADR-017-auth-constructions.md:103` names: `rpId`/domain rule, owning section §6, owner `frontend-lead`, and removal artefact "`rpId`/domain rule note (apex-canonical; white-label custom-domain disposition) reviewed".

This note supplies that artefact, split by disposition:

- **Reviewed portion (apex-canonical, fixed `rpId`):** recorded from the RATIFIED text at `ADR-017:65`, with its consequence from `passkey-passwordless-auth.md:51-55` and its consumption by the fake-based implementation specs (§3 below). This is evidence about a rule the ADR already owns; it does not re-ratify, amend or re-decide it.
- **Unreviewed portion (white-label custom-domain disposition):** OPEN and deferred — see §4.

## 3. Consumption by the frozen mockups' implementation specs

The ratified fixed `rpId` is consumed downstream, not redefined:

- `docs/tickets/TKT-404e-webauthn-enrollment-probe.md:23` (R1): the `navigator.credentials.create` call MUST take its relying-party id from **one frozen tenant-onboarding value** (`PASSKEY_RP_ID`), with no attestation expectation value selected; `TKT-404e:71` passes `rp: { id: input.rpId }` from that single constant and adds no `attestation` member.
- `docs/tickets/TKT-404f-webauthn-login-unlock-branch.md:23` (R1): the assertion MUST run `navigator.credentials.get` against the **same frozen `rpId`**, with generic errors only.
- `docs/design/passkey-auth-mockups.md:226-233`: TKT-404e/404f implement the frozen TKT-404b artifact verbatim; that artifact decides no ADR-017 §6 OPEN value (`:208-222`).

`PASSKEY_RP_ID` is the name of a single constant, **not** a domain value; no concrete domain appears in those tickets or in this note. Deriving `rpId` from `window.location` was explicitly rejected in `TKT-404e:96` because it would not be one frozen value per brand.

## 4. OPEN / deferred — white-label custom-domain disposition

- **Status:** OPEN / deferred. **No ruling is made here.**
- **Owner:** `frontend-lead` (A5 owner, `ADR-017:103`; also the §6 OPEN DRI, `ADR-017:66`). **Acceptor:** `security` (§6 OPEN acceptor, `ADR-017:66`).
- **`verify` tag:** no cited source states whether a white-label tenant may use a custom domain as its `rpId`, may register an additional `rpId`, or must use the brand canonical apex in every case. Those questions are recorded as unverified, not answered.
- **What would clear it:** a DRI/acceptor ruling (and, if it would change the accepted §6 posture, the ADR amendment path — architect review loop plus user-only acceptance). ADR-017 §6 itself stays byte-frozen in the meantime.
- **No domain string** is proposed for the white-label case, for the brand apex or for any tenant.

This deferral is distinct from the three ADR-017 §6 OPEN values gated by TKT-242 (`attestation expectations`, `UV posture values`, `fallback and linking`, `ADR-017:66`; `ADR-017a:66-76`). This note pins none of them and selects no attestation or UV posture.

## 5. Boundaries of this note

- It is one-way evidence: it cites accepted ADR-017; it does not edit, supersede or amend it.
- It records a RATIFIED rule and an OPEN disposition; it creates no new rule and sets no value.
- It changes no ticket status, ticks no AC, and changes no `apps/` path.
- The companion device-matrix evidence is [`passkey-device-matrix.md`](passkey-device-matrix.md).

## References

- [ADR-017-auth-constructions.md](../adr/ADR-017-auth-constructions.md) §6 (`:65-66`) and advisory A5 (`:103`) — cited one-way; accepted and byte-frozen.
- [ADR-017a-passkey-prf-salt-policy.md](../adr/ADR-017a-passkey-prf-salt-policy.md) — first-class non-PRF passkey (D2, `:37`); deferral table (`:66-76`).
- [passkey-passwordless-auth.md](../architecture/passkey-passwordless-auth.md) `:3-10,51-55` — design/spec-only; cited for the binding rationale, binds nothing.
- [passkey-auth-mockups.md](../design/passkey-auth-mockups.md) `:208-233` — frozen TKT-404b artifact and TKT-404e/404f handoff.
- [TKT-404e-webauthn-enrollment-probe.md](../tickets/TKT-404e-webauthn-enrollment-probe.md) `:19,23,71,96` and [TKT-404f-webauthn-login-unlock-branch.md](../tickets/TKT-404f-webauthn-login-unlock-branch.md) `:23` — fake-based implementation specs consuming the fixed `rpId`.
- [TKT-242](../tickets/TKT-242-passkey-device-matrix-recovery.md) — owning ticket.
