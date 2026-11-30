<!-- Structure: docs/adr/TEMPLATE.md — read before cutting, editing, or implementing -->
# ADR-017a: Passkey PRF-salt policy — probed capability, first-class non-PRF-salt login, and no silent downgrade (lettered sibling of ADR-017)

- **Status:** accepted
- **Tags:** security, crypto, backend
- **Date:** 2026-11-23
- **Accepted:** 2026-11-23 by the user's explicit acceptance ruling ("Accept ADR-017a") after security ACCEPT A− and backend-lead ACCEPT A in review round 1 (dual ACCEPT, no REQUEST-CHANGES); no agent set this status.
- **Linked ticket:** `docs/tickets/TKT-390-adr017a-passkey-prf-salt-ruling.md`
- **Author:** architect · **Reviewers:** `security`, `backend-lead` — the author is not a reviewer. Tags name only these two external reviewers; no `architecture` tag, so the author is not routed as reviewer of its own ADR.
- **Parent ADRs (cited by reference, never rewritten):** `ADR-017-auth-constructions.md` (accepted; §0 owns the verify/mint/proxy boundary, §6 owns passkey policy and its OPEN list), `ADR-025-tenant-isolated-identity.md` (§§1–2 own per-tenant identity and observational unlinkability), `ADR-026-recording-key-hierarchy.md` (owns the non-PRF passkey leg).
- **Supersedes:** none

## Purpose

ADR-017 §6 ratified passkey-first-with-OPAQUE-fallback under one `sub`, but it pins no distinction between a passkey that can supply the PRF *salt* and one that cannot. The only place that distinction is written down is the non-binding design spec `docs/architecture/passkey-passwordless-auth.md`, which binds nothing on implementation without an ADR or ticket (`docs/architecture/passkey-passwordless-auth.md:3-10`). The forcing function is the user's own ruling during that design work that devices without PRF-salt capability must be taken into account — a capability result must never lock a phishing-resistant credential out of the account. This ADR pins that branch as a binding decision while leaving ADR-017 §6's three OPEN values open and gated on TKT-242.

## Audience

- **`security`:** owns the fail-closed `no silent downgrade` exposure and the rule that no PRF output is `server-known` or server-stored; acceptor of the TKT-242 evidence that will close the deferred values.
- **`backend-lead`:** owns buildability — the enrollment probe as non-blocking metadata, the login-path branch, and the single-`sub` / `no re-encryption` invariant — against the credential and key-unlock seams.
- **`frontend-lead`:** DRI of the three deferred ADR-017 §6 OPEN values; owns their evidence production under TKT-242. This ADR narrows none of them.
- **`architect` (author):** owns this sibling ADR and the single byte-frozen-parent acceptance pointer; not a reviewer of this ADR.

## Context

- **ADR-017 §0 — the boundary is inherited, not re-decided.** `ADR-017-auth-constructions.md:19-25` ratifies: Signal is the OPAQUE PAKE server and issues no JWTs; Core is the sole JWT authority and derives `tenant_id`/`roles` server-side from the validated `sub`; Gateway is proxy-only and the sole public runtime; Web talks to Gateway only. This ADR sits entirely on the client/authentication side of that boundary and changes none of it.
- **ADR-017 §6 — the parent rule, and the gap.** `ADR-017-auth-constructions.md:62-65` ratifies dual-credential under one `sub`, `rpId` fixed day one, prefer-passkey with OPAQUE fallback, generic errors, the recovery-kit gate, step-up linking, a UV floor and an attestation expectation; its OPEN list is `attestation expectations`, `UV posture values`, and `fallback and linking`, with DRI `frontend-lead`, acceptor `security`, evidence the device-matrix test report plus the recovery-kit flow review record, and a 2026-10-12 review expiry (now passed, `ADR-017-auth-constructions.md:8`). It contains **zero** mentions of PRF-salt capability.
- **ADR-025 §§1–2 — identity and unlinkability are inherited.** `ADR-025-tenant-isolated-identity.md:25-38` pins per-tenant identity for C-side participants (each tenancy is a separate enrollment with its own identity row, credential and `sub`; no `users` rows shared across tenants) and observational unlinkability (no surface reveals a second tenancy). Any branch introduced here must preserve both properties.
- **ADR-026 — the passkey leg is inherited.** `ADR-026-recording-key-hierarchy.md:14`, `:23`, `:168` place the passkey/OPAQUE enrollment at the per-(person,tenant) identity row under its own tenant-scoped `sub`; `:233` rules that `rootKEK` is wrapped, never derived, and `:241` records that the passkey-PRF evaluation parameters are an unpinned residual. A non-PRF assertion alone never unwraps L1 material; the OPAQUE fallback is the named path.
- **The design spec carries the branch but binds nothing.** `docs/architecture/passkey-passwordless-auth.md:36-41`, `:81-87`, `:96-100`, `:114-131`, `:170-194` describe `PRF-salt capability` as a first-class, non-blocking probe; a `non-PRF-salt` passkey as a full member of the phishing-resistant class with explicit OPAQUE key unlock; and `no silent downgrade` as a hard rule. Its own header (`:3-10`) declares design/spec-only and non-binding, and `:200-219` names the three OPEN values and their TKT-242 evidence. ADR-017's index requires a verdict-level amendment to an accepted ADR to take a lettered suffix with the parent byte-frozen except one acceptance pointer (`docs/adr/README.md:3`); `ADR-017a` was free at the cut.
- **User ruling.** The user asked for "an ADR for pinned rulings and bindings" and confirmed "yes" (session `docs/sessions/2026-11-23.md`, section `2026-11-23T14:21:27+08:00`); the rulings pinned below are the user's own decisions from that work — passkey-first with OPAQUE fallback, the design spec's location, and explicitly that devices without PRF-salt capability must be accounted for. TKT-390 records the 4-pass pre-flight and auto-promotion.

## Decision

D1 — **PRF-salt capability is a distinct, non-blocking probed capability.** At passkey enrollment the client probes `PRF-salt capability` separately from bare PRF support: the question is whether this authenticator, on this device, can supply or derive the salt used for key unlock, not merely whether a PRF assertion can be produced. The result is recorded alongside the credential as **non-blocking metadata**; it never promotes, demotes, or rejects a credential, and both outcomes enroll. Failure of the probe surfaces only the same generic errors as any enrollment outcome — no enumeration or failure signal to the caller. This is a new ruling; the ratified generic-error, `rpId` and dual-credential properties it rides on are ADR-017 §6's, cited by reference and not restated here.

D2 — **A non-PRF-salt passkey remains a first-class phishing-resistant login factor.** A `non-PRF-salt` passkey still authenticates as a WebAuthn first factor; the key-unlock path is the **explicit OPAQUE fallback under the same tenant-scoped `sub`**. There is **no `sub` fork** and `no re-encryption`: changing capability result, or roaming the same passkey to a device with a different result, changes only the in-memory unlock route — no re-enrollment, no key material change, no re-wrap of stored data. The credential's standing as a phishing-resistant factor does not depend on the salt result; the class definition and the OPAQUE fallback construction are ADR-026's passkey leg and ADR-017 §6, bound by reference, not duplicated here.

D3 — **`no silent downgrade` is fail-closed.** The capability result selects an unlock path and never relaxes the factor class. Concretely and without exception: **no software-emulated salt**; **no `server-known` or server-stored PRF output**; **no switch to an excluded factor** (TOTP, email OTP, SMS, push approval). Where the salt is unavailable, the only permitted path change is the explicit OPAQUE fallback named in D2 — never a fabricated salt, a server-held PRF result, or an implicit softening of the passkey assertion. Absent or invalid unlock preconditions fail closed to the fallback or to rejection, never to a weaker admitted factor.

D4 — **Bindings by reference.** This ADR decides none of: the verify/mint/proxy boundary (owned by `ADR-017-auth-constructions.md` §0), tenant isolation and observational unlinkability (owned by `ADR-025-tenant-isolated-identity.md` §§1–2), or the non-PRF passkey key-unlock construction and PRF-eval pin (owned by `ADR-026-recording-key-hierarchy.md`'s passkey leg). The non-binding design spec `docs/architecture/passkey-passwordless-auth.md` is cited for shape only; it is not a source of binding rules. A reader discovers those rules at their owners, never as copies here (the `STALE` class is avoided by construction).

D5 — **Amendment mechanism and lifecycle.** This is a lettered sibling of the accepted parent; `ADR-017-auth-constructions.md` stays byte-frozen except for one added acceptance-pointer line naming `ADR-017a`. This ADR ends at `reviewed` on dual reviewer ACCEPT; `accepted` is the user's decision alone and no agent sets it.

## Alternatives rejected

- **Passkey-only, dropping the OPAQUE fallback** — rejected: devices without passkey support or PRF-salt capability would be locked out, contradicting ADR-017 §6 and the user's ruling that such devices be accounted for.
- **Treat a `non-PRF-salt` passkey as degraded, rejected, or a lesser account class** — rejected: it remains a phishing-resistant WebAuthn first factor; the salt result describes an unlock capability, not credential standing (D2).
- **Software-emulated salt / `server-known` or server-stored PRF output** — rejected: it breaks the client-held key model and makes a `server-known` value the unlock secret, the exact failure `no silent downgrade` forbids (D3).
- **Fall back to an excluded factor when salt is absent** — rejected: TOTP, email OTP, SMS and push approval are phishable or re-factor the same possession; the admitted class is asymmetric WebAuthn plus the OPAQUE fallback (D3).
- **Fork the `sub`, re-enroll, or re-encrypt on an unlock-path change** — rejected: ADR-025 §§1–2's per-tenant identity and unlinkability and ADR-026's per-(person,tenant) tenant-scoped `sub` and wrap-not-derived rule forbid it; stored data stays under the same `rootKEK`.
- **Bundle the capability probe with bare PRF support, or make it blocking** — rejected: a credential can assert on a device yet fail salt derivation there; a bundled or blocking probe would reject a valid first factor.
- **Edit ADR-017 §6 in place, or cut a new top-level ADR** — rejected: the parent is accepted and byte-frozen; a top-level number would fragment one passkey policy across numbers.
- **Restate the bound ADRs' ratified rules inside this sibling** — rejected: duplicates create drift (`STALE`); bind by reference instead (D4).

## Consequences

What becomes true: enrollment records a distinct capability result as non-blocking metadata; both salt-capable and `non-PRF-salt` passkeys enroll as first-class login factors; login selects the PRF or explicit OPAQUE unlock path from that metadata; the account keeps one tenant-scoped `sub` and its stored data is never re-encrypted when the path changes; and a missing salt can never widen the factor class.

Enforcement surfaces (carried by the owning implementation tickets and gates, not created by this ADR): the enrollment probe and metadata field and the login branch belong to the auth implementation lanes; negative cases must show a `non-PRF-salt` passkey authenticating and unlocking via OPAQUE, a roam that changes no `sub` and re-encrypts nothing, an absent salt that downgrades to no excluded factor, and no PRF output persisted server-side. Architecturally, the `no silent downgrade` rule rides the existing generic-error/timing and factor-class controls of ADR-017 §6 and the tenant boundary of ADR-025 §§1–2. This ADR's own review loop (`security` + `backend-lead`), the doc-integrity gate and the ADR review-integrity gate are the document-level carriers.

Costs and limits accepted: one extra probe at enrollment, a metadata field on the credential, and two unlock paths to maintain. The PRF-evaluation parameters remain an unpinned ADR-026 residual. The three deferrals below still block their owning values.

Trust assumptions: the client holds the salt/PRF output and the server never receives or stores it; the ADR-017 §0 boundary, ADR-025 §§1–2 tenancy/unlinkability and ADR-026's passkey leg all hold as inherited; the probe result is advisory to path selection only.

## Deferred

All three are ADR-017 §6 OPEN values. This ADR **names** them and their gate; it **decides and narrows none of them**.

| OPEN item | Owner / acceptor | What it blocks | Revisit trigger |
| --------- | ---------------- | -------------- | --------------- |
| `attestation expectations` | DRI `frontend-lead`, acceptor `security` | Selecting an enterprise-attestation requirement without forcing re-enrollment; no value is pinned here. | TKT-242 device-matrix test report |
| `UV posture values` | DRI `frontend-lead`, acceptor `security` | Concrete UV posture for sensitive-action step-up elevation; no value is pinned here. | TKT-242 device-matrix test report |
| `fallback and linking` | DRI `frontend-lead`, acceptor `security` | Fallback sequencing and authenticated-linking rule detail; no value is pinned here. | TKT-242 recovery-kit flow review record |

Both named evidence artefacts are owed by TKT-242 and remain draft. ADR-017 §6's 2026-10-12 review expiry has passed; this sibling does not extend or close it — it only pins the PRF-salt branch.

## References

- [ADR-017-auth-constructions.md](ADR-017-auth-constructions.md) — §0 owns the verify/mint/proxy boundary; §6 owns passkey policy, the generic-error rule and the three OPEN values. Cited, never rewritten.
- [ADR-025-tenant-isolated-identity.md](ADR-025-tenant-isolated-identity.md) — §§1–2 own per-tenant C-side identity and observational unlinkability.
- [ADR-026-recording-key-hierarchy.md](ADR-026-recording-key-hierarchy.md) — owns the passkey leg: non-PRF enrollment, OPAQUE fallback, tenant-scoped `sub`, wrap-not-derived `rootKEK`.
- [passkey-passwordless-auth.md](../architecture/passkey-passwordless-auth.md) — non-binding design spec that first described the PRF-salt branch; cited for shape only (from TKT-388).
- [TKT-242](../tickets/TKT-242-passkey-device-matrix-recovery.md) — owns the device-matrix report and recovery-kit flow review that gate the three deferrals.
- [TKT-390](../tickets/TKT-390-adr017a-passkey-prf-salt-ruling.md) — authoring ticket; pre-flight, promotion and close evidence.

## Review rubric

| Criterion | Grade | The finding that sets it |
| --------- | ----- | ------------------------ |
| **A — Context** | A | Every tree-state reason cited with `file:line` and verified: ADR-017 §0/§6 (`ADR-017-auth-constructions.md:20-26,63-66`), ADR-025 §§1–2 (`:25-38`), ADR-026 passkey leg (`:14,23,56,168,233,241`), design spec (`docs/architecture/passkey-passwordless-auth.md:3-10,36-41,81-87,96-100,114-131,170-194,200-219`), user ruling (`docs/sessions/2026-11-23.md:443,447`); forcing problem concrete — §6 pins no PRF-salt distinction and only the non-binding spec carried it. |
| **B — Goal** | A | D1–D5 state shape (non-blocking metadata + two unlock paths), invariant (one tenant-scoped `sub`, `no re-encryption`, `no silent downgrade`) and boundary (reference-only bindings, three named deferrals); done-condition carried by TKT-390 AC6–AC10, AC14–AC15 and the review-close bars AC2/AC16/AC17/AC24. |
| **C — Substance** | A− | Rules correct and non-contradictory against ADR-026 `:56`; reachable via real TKT-390 bars AC6–AC10/AC14 (each can fail), behavior gated on TKT-242; expressible via the WebAuthn PRF-salt probe / credential metadata field / login unlock branch / OPAQUE-to-same-`rootKEK` seams. Inherited rules carry in TKT-070/TKT-125/TKT-141; new rules assigned to named auth implementation lanes downstream of acceptance. `REACH ×0`, `EXPRESS ×0`. |
| **D — Alternatives** | A | Eight rejections each carry a reason (`ADR-017a:46-53`), including the expected passkey-only/OPAQUE-drop argument and the emulated-`server-known`-salt pole. |
| **E — Deferred** | A | Three ADR-017 §6 OPEN values (`attestation expectations`, `UV posture values`, `fallback and linking`) each carry DRI `frontend-lead` / acceptor `security`, what it blocks, and a TKT-242 revisit trigger (`:69-75`); "no value pinned here"; the expired 2026-10-12 review is recorded, not extended. |
| **F — Exposure** | A | D3 fails closed on software-emulated salt, `server-known`/stored PRF output and excluded factors (`:38`); generic-error posture inherited from ADR-017 §6; whole-decision exposure and trust assumptions stated at Consequences `:55-63`; no rule fails open. |

**Halves and the overall grade:** `security` — security / exposure / crypto — A−; `backend-lead` — buildability — A. **Overall: A−** (lowest half grade; the floor is `B−`).

## Review record

| Date | Reviewer | Verdict | Items raised / disposition |
| ---- | -------- | ------- | -------------------------- |
| 2026-11-23 | `security` | ACCEPT — security / exposure / crypto half, grade A− (house floor B−) | NONE ×0 — all six security criteria at A or A−. Verified: user ruling at session `2026-11-23T14:21:27+08:00`; §6 OPEN list at `ADR-017-auth-constructions.md:66`; three OPEN values left open with DRI `frontend-lead` / acceptor `security` / TKT-242 trigger; no agent set `accepted`; no failure mode fails open; `gate-adr-review-integrity.mjs` has no finding against this ADR. Non-blocking: §6 cite range `:62-65` stops one line short of `:66`; new implementation carriers are downstream of acceptance. |
| 2026-11-23 | `backend-lead` | ACCEPT — buildability half, grade A (house floor B−) | NONE ×0 — all six buildability criteria at A; parent byte-frozen (1 added / 0 removed vs base `bff3ebf974fa27f36502ca31fcdd38b1156ae358`); index mirrors ADR status; no ADR-017 §6 OPEN value silently decided; rules reachable via TKT-390 AC6–AC10/AC14–AC15 and expressible in real auth seams; `REACH`/`EXPRESS`/`PROPAGATE`/`MECHANIC`/`STALE` ×0. |

Review round 1 only — both halves ACCEPT, no REQUEST-CHANGES. The author (`architect`) was not a reviewer. Hard cap: 10 rounds; not reached.

## Decision log (append-only)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-23 | Pin the PRF-salt ruling in a lettered sibling (`ADR-017a`), leaving the accepted parent byte-frozen except one acceptance pointer. | `docs/adr/README.md:3` requires verdict-level amendments to an accepted ADR to take a lettered suffix; ADR-017 §6 owns passkey policy but has no PRF-salt language, and an in-place edit would rewrite an accepted, byte-frozen record. | **New top-level ADR** (rejected: fragments one passkey policy). **In-place §6 edit** (rejected: byte-frozen accepted ADR). **Design spec only** (rejected: `docs/architecture/` binds nothing without an ADR or ticket). |
| 2026-11-23 | Probe `PRF-salt capability` distinctly from bare PRF, as non-blocking metadata; a `non-PRF-salt` passkey stays a first-class phishing-resistant factor with explicit OPAQUE unlock under the same tenant-scoped `sub`; `no silent downgrade` forbids software-emulated salt, `server-known`/stored PRF output and excluded factors; no `sub` fork and `no re-encryption`. | These are the user's own rulings recorded in `docs/sessions/2026-11-23.md` (`14:21:27`) and TKT-390's background; the non-binding spec describes them but cannot bind. They are the minimum that accounts for devices without PRF-salt capability without weakening the factor class. | **Passkey-only / reject non-capable credentials** (rejected: locks out valid phishing-resistant factors). **Emulated or `server-known` salt** (rejected: breaks the client-held key model). **Excluded-factor fallback** (rejected: phishable). **Fork/re-encrypt** (rejected: violates ADR-025 §§1–2 and ADR-026). |
| 2026-11-23 | Bind the ruling by reference to ADR-017 §0/§6, ADR-025 §§1–2 and ADR-026's passkey leg; name but decide none of ADR-017 §6's OPEN values, gated on TKT-242. | Those accepted ADRs own the boundary, identity/unlinkability and non-PRF passkey leg; copying their rules would create stale duplicates (`STALE`), while the OPEN values have a named DRI (`frontend-lead`), acceptor (`security`) and evidence (device-matrix + recovery-kit review) under TKT-242. | **Copy the ratified rules here** (rejected: drift). **Decide the OPEN values now** (rejected: no evidence, wrong DRI/acceptor). **Omit the deferrals** (rejected: hides a known blocker). |
| 2026-11-23 | End this ADR at `reviewed` on dual ACCEPT; `accepted` remains user-only. | `docs/adr/README.md:13` and the house rule give acceptance to the user alone; `reviewed` is reached only on ACCEPT verdicts from the two named reviewers. | **Set `accepted` on dual ACCEPT** (rejected: user-only). **Close at `draft`** (rejected: review loop required). |
| 2026-11-23 | **User acceptance recorded: `Status: reviewed → accepted` after the user's explicit "Accept ADR-017a" ruling.** | The user alone decides `accepted` (`docs/adr/README.md:13`, house rules); both named reviewers had already returned ACCEPT (security A−, backend-lead A, round 1) and the ticket closed with all 26 ACs green. No agent set this status; the ruling is recorded in the header above and in the ADR index row. TKT-242 still gates ADR-017 §6's OPEN values, which this ADR deliberately did not decide. | **Promote on dual reviewer ACCEPT without a user ruling** (rejected: user-only). **Leave the ADR at `reviewed` after the user's acceptance** (rejected: would contradict the recorded ruling). |
