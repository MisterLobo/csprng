<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Passkey-first passwordless auth — design spec

- **Type:** docs
- **Priority:** P3
- **Tags:** architecture, security, docs
- **Status:** done
- **Responsible agent:** architect
- **Agents (lifecycle):** supervisor (author/cutter); architect (spec author, pending); security (content review, pending); backend-lead (QA docs-class code review, pending); devops-qa (final gate, pending); architect (closer, pending)
- **Created:** 2026-11-23
- **Linked sessions:** `docs/sessions/2026-11-23.md`

## Goal

`docs/architecture/passkey-passwordless-auth.md` exists as a design/spec-only document that specifies the ratified passkey-first, passwordless login path: passkeys are the preferred credential, OPAQUE remains the fallback, and both sit under one stable `sub` with no re-enrollment. The spec is non-binding design material — it does not decide values ADR-017 §6 leaves OPEN, does not create an ADR, and does not authorize implementation.

## Requirements

- **R1 — ADR-017 conformance.** Every binding rule in accepted ADR-017 §6 (dual-credential under one `sub`, passkey-first with OPAQUE fallback, immutable per-brand `rpId`, recovery-kit gate, step-up linking, UV floor, attestation expectation) MUST be represented, and every value ADR-017 marks OPEN MUST remain marked OPEN with its named evidence — the spec MUST NOT silently decide or narrow an OPEN value. `Supersedes: none`
- **R2 — One account, two credentials.** The spec MUST state passkey-first with OPAQUE fallback under a single stable `sub`, with enrollment requiring no re-enrollment of existing credentials. `Supersedes: none`
- **R3 — `rpId` stability.** The spec MUST record `rpId` as the brand's canonical authentication apex chosen at tenant onboarding, one value per brand, immutable across phases, with the exact phrase `rpId fixed day one`. `Supersedes: none`
- **R4 — Recovery, not reset.** The spec MUST route "forgot" to recovery-kit restoration plus credential re-enrollment and MUST reject password reset and email-link reset (account-takeover-by-email), using the exact phrases `recovery-kit restoration` and `email-link reset is rejected`. `Supersedes: none`
- **R5 — Factor discipline.** The spec MUST require an authenticated linking ceremony with step-up, user verification for sensitive-action elevation, and an attestation expectation whose values stay OPEN; it MUST exclude TOTP, email OTP, SMS and push approval as factors. `Supersedes: none`
- **R6 — Key-hierarchy boundary.** The spec MUST explain the optional WebAuthn PRF path to `rootKEK`, accept passkeys that cannot drive it via the OPAQUE fallback, and state that switching paths never re-encrypts stored data. `Supersedes: none`
- **R7 — Document form and crossrefs.** The deliverable MUST be a single `docs/architecture/` design doc with no status/acceptance-gate headings, the nine specified `##` sections, plain-path crossrefs (not restatements) to ADR-017, `auth.md`, `mfa.md`, `key-hierarchy-auth.md` and `../design/privacy-ux.md` (the file lives under `docs/design/`, not `docs/architecture/`), and all cited anchors resolving. `Supersedes: none`
- **R8 — Privacy and error posture.** The spec MUST require generic, non-enumerating errors per `privacy-ux.md` §9 and MUST NOT introduce any password reset, secret recovery by email, or factor outside ADR-017's admitted class. `Supersedes: none`
- **R9 — Devices without PRF-salt capability.** The spec MUST treat `PRF-salt capability` as a distinct, probed capability (not merely PRF presence): a passkey that can assert but cannot supply/derive the PRF salt MUST still enroll as a first-class phishing-resistant login credential; its key-unlock path MUST be explicitly the OPAQUE fallback under the same stable `sub`; the capability result MUST be recorded as non-blocking metadata at enrollment; and the spec MUST forbid `no silent downgrade` — no software-emulated salt, no server-known PRF output, and no switch to a non-asymmetric factor. `Supersedes: none`

## Background / context

The user asked for "a design spec for the passwordless auth with PassKeys" and ruled (2026-11-23) that it means the **ratified passkey-first, OPAQUE-fallback model** and that it live in `docs/architecture/`. The user further ruled (2026-11-23) that the spec **must take into account devices without PRF-salt capability** — a passkey that can assert but cannot supply/derive the PRF salt must still work, with an explicit OPAQUE key-unlock path rather than a silent downgrade. Accepted **ADR-017** §6 ratifies: dual-credential under the same `sub`; `rpId` fixed day one as the brand's canonical authentication apex, one value per brand, immutable; prefer-passkey with OPAQUE fallback; generic errors; recovery-kit gate ("forgot" → recovery-kit restoration and re-enrollment, not password reset; email-link reset rejected); authenticated linking with step-up; UV required for sensitive-action elevation; attestation expectation with values OPEN. Its OPEN items are attestation expectations, UV posture values, and fallback/linking-rule detail, with named evidence (device-matrix test report, recovery-kit flow review record) — TKT-242 is the draft ticket owing that evidence.

`auth.md` §3 (TKT-009, done) already frames P1 as dual-credential side by side under one `sub` and explains why no re-enrollment is needed; `mfa.md` excludes every factor except WebAuthn and records that the core verifies assertions; `key-hierarchy-auth.md` §"PRF" describes the optional passkey→`rootKEK` derivation and the non-PRF fallback. `docs/architecture/` documents are design/spec-only: no status, no acceptance gate, and nothing binding on implementation without an ADR or ticket. This spec therefore collects and sequences those ratified decisions into one implementable design without re-deciding them.

## Scope

- In scope:
  - One new file: `docs/architecture/passkey-passwordless-auth.md`, with the nine sections pinned in Implementation details.
  - Plain-path crossrefs to the five named sources; a short "Open ADR-017 items" section that names the three OPEN values and their evidence without deciding them.
- Out of scope / non-goals:
  - Authoring or amending any ADR (ADR authorship belongs to the `architect` lane under its own ADR review loop; this ticket produces an architecture design doc only).
  - Deciding attestation values, UV posture values, fallback/linking rule detail, or any other value ADR-017 leaves OPEN.
  - Implementation, schema, migration, route or UI code; no `apps/*` path may be modified.
  - Conducting the device-matrix test or recovery-kit flow review (TKT-242 owns those evidence artefacts).
  - Changing ADR-017, `auth.md`, `mfa.md`, `key-hierarchy-auth.md`, `privacy-ux.md`, or any other existing document.

**Interface boundaries (consumed):** this ticket consumes ADR-017 §6's ratified rules and OPEN-value list, `auth.md` §3's dual-credential P1 framing, `mfa.md`'s factor class and verifier boundary, `key-hierarchy-auth.md`'s PRF/fallback boundary, and `privacy-ux.md` §3/§9's recovery and error rules. The half this ticket owns is the new design document's wording, structure and crossrefs; the half owned by those sources is the decisions themselves — this ticket must cite, never rewrite them. TKT-242 owns the evidence, not this spec.

## Prerequisites

None. The deliverable is a documentation file; all verification is static/offline. No cluster, venue, credential, or service is involved.

## Implementation details

- Create exactly one file: `docs/architecture/passkey-passwordless-auth.md`.
- It MUST contain exactly these nine level-2 headings, in this order (each counted once by AC2): `## Overview`, `## Credential model`, `## Enrollment and linking`, `## Login policy`, `## Recovery`, `## Step-up and user verification`, `## Key hierarchy and PRF`, `## Open ADR-017 items`, `## References`.
- Required literal phrases (each checked verbatim by an AC): `passkey-first, OPAQUE fallback`; `stable sub`; `rpId fixed day one`; `recovery-kit restoration`; `email-link reset is rejected`; `step-up`; `No TOTP`; `generic errors`; `PRF-salt capability`; `non-PRF-salt`; `no silent downgrade`. Required OPEN literals (AC11): `attestation expectations`, `UV posture values`, `fallback and linking`.
- Crossrefs MUST be plain paths (with optional anchors) to: `../adr/ADR-017-auth-constructions.md`, `auth.md`, `mfa.md`, `key-hierarchy-auth.md`, `../design/privacy-ux.md`. (`privacy-ux.md` lives at `docs/design/privacy-ux.md` — verified by `ls` — so the relative path from `docs/architecture/` is `../design/privacy-ux.md`, not `privacy-ux.md`.) Any `#anchor` cited MUST resolve (checked by `node scripts/check-doc-anchors.mjs`).
- The document MUST NOT carry a `- **Status:**` line, an acceptance-criteria section, or an audit table — architecture docs are design-only.
- The "Open ADR-017 items" section MUST name the three OPEN values and their named evidence without choosing a value; linking-rule detail and UV posture are explicitly deferred, not specified.
- Flow coverage: enrollment/linking (authenticated, step-up), login (prefer passkey, OPAQUE fallback, one `sub`), recovery (kit, re-enrollment, no reset), step-up (action-bound elevation, UV), key hierarchy (optional PRF → `rootKEK`, non-PRF fallback, no re-encryption).
- PRF-salt capability handling MUST be a first-class branch in both enrollment and login: probe salt derivation capability at enrollment (distinct from bare PRF support), record the result as non-blocking metadata; a `non-PRF-salt` passkey still enrolls and remains a phishing-resistant first factor, but its key-unlock path is explicitly the OPAQUE fallback under the same `sub`; the same passkey seen on different devices with different capability results must not fork the `sub` or force re-encryption. State the `no silent downgrade` rule verbatim: no software-emulated salt, no server-known or server-stored PRF output, and no switch to an excluded factor.

## Plan

1. Create `docs/architecture/passkey-passwordless-auth.md` per Implementation details, crossreferencing the five named sources and preserving ADR-017 §6's OPEN items as open.
2. Run every AC pass bar and paste command + exit + output into `## Verification`; run `node scripts/check-doc-anchors.mjs docs/architecture/passkey-passwordless-auth.md` and `node scripts/gate-doc-integrity.mjs` as additional static checks.
3. QA gate (owner: security content review + backend-lead docs-class code review + devops-qa final gate). **Gate class: documentation-only — no unit suite and no coverage tool exist for a design doc; verification is the 19 static AC bars plus the anchor and doc-integrity gates. A docs-class QA-stage code review of the delivered spec AND this ticket record against the seven criteria is STILL REQUIRED, graded by a `-lead` owner with the `A` floor at close (`B−` at pre-flight): `gate-doc-integrity.mjs` check L8 has no docs exemption for post-2026-10-26 tickets (TKT-207v, TKT-312 precedents).** The security lane reviews the spec against ADR-017 §6 and returns ACCEPT or REQUESTED-CHANGES with evidence.
4. Lead close-out (owner: architect): verify 100% ACs ticked, all commits landed, security ACCEPT and doc-integrity PASS cited; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-11-23 | **Spec the ratified passkey-first, OPAQUE-fallback model under one stable `sub`.** | The user explicitly chose this option over passkey-only or a phased new/legacy split. It matches accepted ADR-017 §6 and `auth.md` §3, so the spec can be implemented without an ADR amendment. | **Passkey-only** (rejected: contradicts accepted ADR-017 §6; would need an ADR amendment first). **Phased passkey-only for new accounts** (rejected: same ADR conflict plus an unratified phase rule). |
| 2026-11-23 | **Place the deliverable in `docs/architecture/` as a design/spec-only doc.** | The user chose the architecture location. Architecture docs carry no status or acceptance gate and bind nothing without an ADR or ticket, which is exactly the requested artifact; `docs/design/auth/` holds UX screens, not auth construction specs. | **`docs/design/auth/`** (rejected: UX screen home, not a construction spec). **Both docs** (rejected: larger scope than requested). |
| 2026-11-23 | **Do not decide ADR-017's OPEN values; record them with their named evidence.** | ADR-017 §6 explicitly leaves attestation expectations, UV posture values and fallback/linking detail OPEN with a named evidence gate (device matrix + recovery-kit flow review, TKT-242). A design doc that silently fixed them would preempt an accepted ADR's DRI and acceptor. | **Pick concrete values in the spec** (rejected: ADR-017 owns them, security is acceptor). **Omit the OPEN section** (rejected: would hide a known blocker from implementers). |
| 2026-11-23 | **Treat devices without PRF-salt capability as a first-class branch: enroll, keep the phishing-resistant login factor, and route key unlock through OPAQUE explicitly with `no silent downgrade`.** | The user explicitly added this constraint. `key-hierarchy-auth.md` already says any FIDO2 authenticator can enroll and non-PRF passkeys are not rejected, but capability there is described as PRF presence; salt capability is a narrower property that can fail independently on real devices. A silent software-emulated salt or server-known PRF output would defeat the purpose of an authenticator-bound derivation, and an excluded factor would break ADR-017's factor class. | **Reject non-PRF-salt passkeys at enrollment** (rejected: contradicts key-hierarchy-auth.md and locks out endpoints). **Emulate the salt in software / store PRF output server-side** (rejected: server-known key material; no authenticator binding). **Fall back to TOTP/email OTP** (rejected: ADR-017 §factor class and `mfa.md` admit WebAuthn only). |
| 2026-11-23 | **PASS-1 pre-flight rulings ADOPTED (technical HOLD 3 / lifecycle ACCEPT): add a `-lead` docs-class code-review row for L8; correct the privacy crossref to `../design/privacy-ux.md`; count distinct OPEN literals; harden AC2 with an end anchor + distinct headings; add AC17–AC19.** | All three blockers were re-verified with executed commands before adoption: `gate-doc-integrity.mjs:1488-1516` has no docs exemption and L8 blocks a post-2026-10-26 `done` ticket with no `-lead grade A` row (TKT-207v/TKT-312 precedent); `ls docs/architecture/privacy-ux.md` fails while `docs/design/privacy-ux.md` exists; `grep -cE` returned 3 on a fixture missing one literal while `grep -oiE … \| sort -u \| wc -l` returned 2, and AC2's old regex returned 9 on a nine-line fixture with a duplicate heading. | **Claim "no code review applies to docs"** (rejected: L8 has no docs exemption). **Cite `privacy-ux.md` as a sibling path** (rejected: nonexistent from `docs/architecture/`). **Keep `grep -c` line counting** (rejected: false-green and false-red both demonstrated). |
| 2026-11-23 | **PASS-2 pre-flight ruling ADOPTED (technical HOLD 1 / lifecycle ACCEPT): normalize case before dedup in AC11 (`grep -oiE … \| tr '[:upper:]' '[:lower:]' \| sort -u \| wc -l`).** | Re-verified with an in-memory fixture: `Attestation expectations` + `attestation expectations` + `UV posture values` yielded 3 distinct strings without `tr` (false-green — only two of three OPEN values present) and 2 with `tr`; a compliant three-literal fixture with mixed case yielded 3 with `tr`. `grep -oi` preserves source case while `sort -u` is case-sensitive; the case-normalization closes that gap. This supersedes the PASS-1 AC11 wording, not the PASS-1 decision itself. | **Keep the un-normalized distinct-literal count** (rejected: demonstrated false-green). **Return to `grep -c` line counting** (rejected: PASS-1 blocker). |
| 2026-11-23 | **PASS-3 promotion pre-flight: ACCEPT on both halves at the same HEAD (technical impl-details grade A−, lifecycle clean); ticket flips `draft → open` with the README index mirror in this same change.** | Three capped review passes were used (HOLD 3 → HOLD 1 → ACCEPT). Both final lanes executed all 19 AC bars: every red is solely "deliverable absent at HEAD" (§2a), AC18's green is a benign absent-file artifact that becomes meaningful once AC1 is met. No false tree claim, no unaccepted ADR dependency, no vacuous bar, no manual/live check. Per the standing auto-promotion ruling the flip needs no separate dispatch instruction; ACs stay unticked and implementation dispatch rests on the user's explicit "write a design spec" instruction plus the passkey-first / architecture-location / non-PRF-salt rulings. | **Promote without the loop** (rejected: standing pre-flight directive). **Promote on one lane's ACCEPT** (rejected: both halves must ACCEPT at one HEAD). **Tick ACs at promotion** (rejected: ACs are close gates on the built spec). |

## Acceptance criteria

- [x] **AC1 — The design document exists. (R7)**
      Pass bar: `test -f docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC2 — The nine required sections are present. (R7)**
      Pass bar: `test "$(grep -oE '^## (Overview|Credential model|Enrollment and linking|Login policy|Recovery|Step-up and user verification|Key hierarchy and PRF|Open ADR-017 items|References)$' docs/architecture/passkey-passwordless-auth.md | sort -u | wc -l)" -eq 9` → exit 0. (Distinct exact headings; a duplicate or a drifting heading cannot mask a missing one.)
- [x] **AC3 — ADR-017 is crossreferenced. (R1, R7)**
      Pass bar: `grep -Fq '../adr/ADR-017-auth-constructions.md' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC4 — The ratified credential model is stated. (R2)**
      Pass bar: `grep -Fq 'passkey-first, OPAQUE fallback' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC5 — One stable subject is stated. (R2)**
      Pass bar: `grep -Fq 'stable sub' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC6 — `rpId` immutability is stated. (R3)**
      Pass bar: `grep -Fq 'rpId fixed day one' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC7 — Recovery-kit restoration is specified. (R4)**
      Pass bar: `grep -Fq 'recovery-kit restoration' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC8 — Email-link reset is rejected. (R4, R8)**
      Pass bar: `grep -Fq 'email-link reset is rejected' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC9 — Step-up linking is specified. (R5)**
      Pass bar: `grep -Fq 'step-up' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC10 — Non-asymmetric factors are excluded. (R5, R8)**
      Pass bar: `grep -Fq 'No TOTP' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC11 — All three OPEN ADR values are named without being decided. (R1)**
      Pass bar: `test "$(grep -oiE 'attestation expectations|UV posture values|fallback and linking' docs/architecture/passkey-passwordless-auth.md | tr '[:upper:]' '[:lower:]' | sort -u | wc -l)" -eq 3` → exit 0. (Counts case-normalized distinct literals, not matching lines.)
- [x] **AC12 — The key-hierarchy boundary is stated. (R6)**
      Pass bar: `grep -Fq 'rootKEK' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC13 — Generic errors are required. (R8)**
      Pass bar: `grep -Fq 'generic errors' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC14 — PRF-salt capability is treated as a distinct probed capability. (R9)**
      Pass bar: `grep -Fq 'PRF-salt capability' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC15 — The non-PRF-salt class is named. (R9)**
      Pass bar: `grep -Fq 'non-PRF-salt' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC16 — Silent downgrade is forbidden. (R9)**
      Pass bar: `grep -Fq 'no silent downgrade' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC17 — The privacy document is crossreferenced by its real path. (R7)**
      Pass bar: `grep -Fq '../design/privacy-ux.md' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC18 — The spec carries no status line. (R7)**
      Pass bar: `! grep -q '^- \*\*Status:\*\*' docs/architecture/passkey-passwordless-auth.md` → exit 0.
- [x] **AC19 — No re-encryption on a path switch is stated. (R6)**
      Pass bar: `grep -Fq 'no re-encryption' docs/architecture/passkey-passwordless-auth.md` → exit 0.

## AC waivers

(none — leave the table out; no unticked boxes on a done ticket)

## Verification

Commands run by the implementer (static/offline; all bars executed against the delivered
spec at the same HEAD before commit). `grep -Fq` / `test` emit no stdout, so their output
is recorded as `(empty)`; exit code is the assertion.

```
=== AC1 ===
$ test -f docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC2 ===
$ test "$(grep -oE '^## (Overview|Credential model|Enrollment and linking|Login policy|Recovery|Step-up and user verification|Key hierarchy and PRF|Open ADR-017 items|References)$' docs/architecture/passkey-passwordless-auth.md | sort -u | wc -l)" -eq 9
exit: 0 · stdout: (empty)   # 9 distinct exact level-2 headings

=== AC3 ===
$ grep -Fq '../adr/ADR-017-auth-constructions.md' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC4 ===
$ grep -Fq 'passkey-first, OPAQUE fallback' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC5 ===
$ grep -Fq 'stable sub' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC6 ===
$ grep -Fq 'rpId fixed day one' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC7 ===
$ grep -Fq 'recovery-kit restoration' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC8 ===
$ grep -Fq 'email-link reset is rejected' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC9 ===
$ grep -Fq 'step-up' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC10 ===
$ grep -Fq 'No TOTP' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC11 ===
$ test "$(grep -oiE 'attestation expectations|UV posture values|fallback and linking' docs/architecture/passkey-passwordless-auth.md | tr '[:upper:]' '[:lower:]' | sort -u | wc -l)" -eq 3
exit: 0 · stdout: (empty)   # 3 case-normalized distinct OPEN literals

=== AC12 ===
$ grep -Fq 'rootKEK' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC13 ===
$ grep -Fq 'generic errors' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC14 ===
$ grep -Fq 'PRF-salt capability' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC15 ===
$ grep -Fq 'non-PRF-salt' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC16 ===
$ grep -Fq 'no silent downgrade' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC17 ===
$ grep -Fq '../design/privacy-ux.md' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC18 ===
$ ! grep -q '^- \*\*Status:\*\*' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== AC19 ===
$ grep -Fq 'no re-encryption' docs/architecture/passkey-passwordless-auth.md
exit: 0 · stdout: (empty)

=== ANCHOR GATE ===
$ node scripts/check-doc-anchors.mjs docs/architecture/passkey-passwordless-auth.md
ALL ANCHORS RESOLVE
exit: 0

=== DOC-INTEGRITY GATE (read-only; no --fix) ===
$ node scripts/gate-doc-integrity.mjs
Documentation-integrity gate — READ-ONLY (never writes docs/)
corpus root: <repo root — redacted for path-leak gate>  |  gate in force from: 2026-10-05  |  sessions: 81 files  |  tickets: 648 files
  L1     ticket-status-present-and-in-vocabulary (C2 C3)                 648 ticket headers       648      0           1           0         0        no
  L2     index-row-resolves-and-no-orphan-ticket (C4 C5 C6 C13 C15 C16)  648 index rows           1296     0           0           0         0        no
  L7     audit-section-present (C12)                                     648 tickets              648      0           0           0         0        no
  L8     (note) 257 pre-anchor done tickets grandfathered; no REGRESSION
REGRESSION findings — BLOCK (exit 1) — 0
  (none)
TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=302  PLACEHLD=1  UNDATED=1
VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.
exit: 0
```

`HISTORICAL-DISCLOSED=302` is the disclosed pre-existing baseline (the gate is green by
construction at adoption); no REGRESSION-class finding was introduced by this slice. All
19 ACs pass; the doc-integrity gate is the final read-only gate and was run without
`--fix`.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-23 | security (content reviewer) | QA gate: content review vs ADR-017 §6 | **ACCEPT** — 19/19 AC bars PASS; `node scripts/check-doc-anchors.mjs docs/architecture/passkey-passwordless-auth.md` → ALL ANCHORS RESOLVE (exit 0). ADR-017 §6's 8 ratified rules present with §0 verify/mint/proxy boundary intact (spec:14-29, 51-55, 89-94, 133-149, 151-168, 206-208); 3 OPEN values named with TKT-242 evidence, undecided/narrowed/sequenced nowhere (spec:200-219); PRF-salt branch complete — distinct probed capability, non-blocking metadata, `non-PRF-salt` still first-class phishing-resistant factor, explicit OPAQUE unlock under same sub, no sub fork/re-encryption, `no silent downgrade` forbidding emulated salt / server-known or stored PRF output / excluded factors (spec:63-67, 81-104, 114-131, 176-194); WebAuthn-only factor class, generic errors, no PII/secrets, no downgrade path (spec:27, 57-59, 102-104, 142); plain-path crossrefs only, no new construction, design-only form. |
| 2026-11-23 | backend-lead | **Code review (QA stage; docs class) — grade A+** | Independent docs-class QA review of delivered spec + ticket record. Preconditions all PASS: scoped `git status` empty; landing commits `3ce109b5f`, `3e1c2bd89`, `178c5ed3c`, `1d45050a0` all carry `Refs: TKT-388`; 19/19 AC bars re-run PASS, `check-doc-anchors.mjs` ALL ANCHORS RESOLVE exit 0, `gate-doc-integrity.mjs` REGRESSION=0 exit 0. **A Quality:** exact nine `##` headings in order (spec:12,43,74,106,133,151,170,200,221; `grep -cE '^## '` = 9), all five crossref targets exist and all anchors resolve, design-only form with no Status/AC/Audit heading (AC2/AC18 + anchor gate exit 0), no dead or contradictory prose on full read. **B Pragmatic:** one new file (spec:1-232); the four TKT-388 commits touch only spec + ticket + session + README index mirror, no `apps/*`, no ADR, no other existing doc; PRF/OPAQUE KEK paths cited from `key-hierarchy-auth.md` §2/§4, no invented construction. **C Secure:** fail-closed posture verified — `no silent downgrade` forbids software-emulated salt, server-known/server-stored PRF output and excluded factors (spec:96-100,128-129,191-194), recovery is kit-not-reset with `email-link reset is rejected` (spec:135-142), `generic errors` throughout (spec:31-34,69-72,102-104,145-146,167-168); targeted grep of every emulat/server-known/stored/fabricat/password-reset/email/TOTP/SMS/push/secret occurrence appears only in forbidding or excluding contexts; no PII or secret introduced. **D Production-grade:** N/A by design — design/spec-only doc with no runtime surface, no running modes and no infra to exercise; TKT-312 precedent; reasoning recorded, not graded down. **E Testability:** 19 deterministic static bars with exact exit assertions — negative case AC18 (`! grep` status line), distinct-literal cases AC2 (9 distinct exact headings) and AC11 (3 case-normalized distinct OPEN literals); all 19 re-run PASS; anchor + doc-integrity gates green. **F Goal & scope conformance:** Goal met — one design doc, nine sections, OPEN section, five plain-path crossrefs, non-binding form; no ADR authored; no OPEN value decided (spec:200-219 names attestation expectations / UV posture values / fallback and linking with TKT-242 evidence and decides, narrows or sequences nothing); R1-R9 all traced to ACs, all 19 ACs cite an R, no stub or contract drift. **G Hygiene & currency:** docs class — no compiler, lint or deprecation instrument applicable; doc-integrity REGRESSION=0 exit 0; decision-log table cells uniform (4 cells per row; D2 gate does not flag TKT-388). No REQUESTED-CHANGES. |
| 2026-11-23 | devops-qa | **Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs`** (no `--fix`, no report/write flag) | exit 0; `TOTALS  REGRESSION=0  HISTORICAL-DISCLOSED=302  PLACEHOLDER=1  UNDATED=1`; `VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified.` `REGRESSION findings — BLOCK (exit 1) — 0` / `(none)`; TKT-388 appears in no finding. L8 `codeReviewRecord()` returns `true` for the 2026-11-23 `backend-lead` row (all three conjuncts on one row: `code review` token, `-lead` owner, `grade A+` passing token), verified read-only with the gate's own three regexes (`/code review/i`, `/\b[a-z]+-lead\b/`, `/\bgrade\s*A(?:\+)?(?![−-])/i`). L8 binds only to `done` tickets — TKT-388 stays `open`, ACs unticked; the review row is pre-filed for the architect's close. |
| 2026-11-23 | architect | **Close verdict** — gate order: security content ACCEPT → docs-class QA code review grade A+ → final read-only doc-integrity PASS; six `Refs: TKT-388` commits | **PASS** — ACs 19/19 ticked, each with executed command + exit 0 in `## Verification`; closer re-ran all 19 bars (PASS=19 FAIL=0) and the anchor gate (ALL ANCHORS RESOLVE, exit 0). Status → `done`, README index row mirrored. Six SHAs: `3ce109b5f` (spec landing), `3e1c2bd89` (SHA record), `178c5ed3c` (promotion), `1d45050a0` (security ACCEPT), `088f1e1d71e9f64066a7e2b5fae05daa7b5e7d14` (code review grade A+), `9ef13d270f4bda1e956778b25e73b769153161d4` (final gate: exit 0, REGRESSION=0, HISTORICAL-DISCLOSED=302, PLACEHOLDER=1, UNDATED=1). No cluster contacted; no ADR authored. |

## Files touched (TKT-388)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/architecture/passkey-passwordless-auth.md | 2026-11-23 | 3ce109b5f |
| docs/tickets/TKT-388-passkey-passwordless-auth-design-spec.md | 2026-11-23 | 178c5ed3c (promotion), 3e1c2bd89 (SHA record), 1d45050a0 (security ACCEPT), 088f1e1d7 (code review A+), 9ef13d270 (final gate), this close commit |
| docs/tickets/README.md (index row) | 2026-11-23 | 178c5ed3c (promotion), this close commit |
| docs/sessions/2026-11-23.md | 2026-11-23 | 178c5ed3c, 3ce109b5f, 1d45050a0, 088f1e1d7, 9ef13d270, this close commit |

## Risks / open questions

- ADR-017 §6 has an expired review date (2026-10-12) and TKT-242's device-matrix and recovery-kit evidence is still draft. This spec deliberately carries those as open items; it does not resolve them.
- A design doc is non-binding. Implementation of passkeys still needs its own ticket(s) after ADR-017's OPEN values are decided and the evidence gates clear.
- No live login flow, device matrix, or authenticator behavior is verified here; those belong to TKT-242 and future implementation tickets.
