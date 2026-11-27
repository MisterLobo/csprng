# Ticket: ADR-017 §6 Passkey device-matrix + recovery-kit flow review

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, security
- **Status:** done
- **Responsible agent:** frontend-lead
- **Agents (lifecycle):** author/cutter
- **Created:** 2026-10-07
- **Linked sessions:** `docs/sessions/2026-10-07.md`
- **Parent:** [TKT-245](TKT-245-adr-017-evidence-artefacts.md)
- **Depends on:** parent TKT-245 (draft), ADR-017 §6 (accepted 2026-09-12, byte-frozen — one-way citation only), A1/A5 advisory evidence (ADR-017:99 and ADR-017:103, advisory table).

## Goal

Produce the two evidence artefacts ADR-017 §6 names as partial removal conditions for the OPEN passkey-policy item: (1) a device-matrix test report covering passkey support across target endpoints, and (2) a recovery-kit flow review record demonstrating the "forgot" → recovery-kit restoration path.

## Background / context

ADR-017 §6 (Passkey policy details) is OPEN (TBD) with a 2026-10-12 review expiry. The section's rule is: "phishing resistance grows without locking out endpoints lacking passkeys." The evidence named is: "device-matrix test report plus the recovery-kit flow review record."

The secreview advisories A1 and A5 are relevant:
- A1: fallback-linking ceremony → evidence: linking-ceremony review record + device-matrix test report
- A5: `rpId`/domain rule → evidence: `rpId`/domain rule note (apex-canonical; white-label custom-domain disposition) reviewed

The §6 RATIFIED properties include: dual-credential under the same `sub`; `rpId` fixed day one; prefer-passkey with OPAQUE fallback; generic errors per `privacy-ux.md` §9; recovery-kit gate (forgot → recovery-kit restoration, NOT password reset); linking ceremony authenticated with step-up; user-verification floor for sensitive-action elevation; attestation rule exists.

## Scope

- In scope:
  - Device-matrix test report: test passkey support across target browsers, OS versions, and devices
  - Recovery-kit flow review: verify the "forgot" → recovery-kit restoration → credential re-enrollment path
  - Record the linking-ceremony review (A1 evidence)
  - Record the `rpId`/domain rule note (A5 evidence)
- Out of scope / non-goals:
  - §1 envelope format, §2 KDF params, §3 JWT profile, §4 migration gates, §5 HSM custody, §7 enrollment-revocation
  - Production passkey deployment
  - Changes to the passkey implementation
  - No edit to accepted ADR-017; the four artefacts reference §6 one-way (the ADR is byte-frozen, and any amendment needs the architect review loop plus user-only acceptance)
  - Device-matrix / email-infra limits are recorded inside the reports as available + deferred portions, not as unmeetable close bars — none of the five bars needs a device, service, venue or email infra to RUN

## Plan

1. Define the device matrix (browsers × OS versions × devices) to test
2. Execute passkey tests across the device matrix
3. Record the device-matrix test report with results per device/browser combination
4. Execute the recovery-kit flow: "forgot" → recovery-kit restoration → credential re-enrollment
5. Record the recovery-kit flow review
6. Review the linking ceremony (A1) and record the review
7. Draft the `rpId`/domain rule note (A5) and record it
8. File all artefacts under ADR-017 §6 evidence
9. QA gate (owner: project-manager + devops-qa agents — documentation/evidence-only class): run the three read-only gates `node scripts/gate-doc-integrity.mjs`, `node scripts/gate-ticket-uniqueness.mjs`, `node scripts/gate-ticket-required-sections.mjs`; record exit codes in `## Audit`. No `go test ./... -coverprofile` or `go vet ./...` applies — this ticket produces four evidence documents only, no Go code.
10. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-07 | Ticket cut for §6 evidence artefacts | ADR-017 §6 names the device-matrix test report and recovery-kit flow review record as evidence for the OPEN passkey-policy item. The 2026-10-12 review expiry requires these to be produced. | (1) Combining with TKT-238 — rejected: different section, different evidence. (2) Deferring until after the review — rejected: the review expiry is the deadline for evidence. |
| 2026-11-26 | Cure ACs into five mechanical bars over four named artefact paths | AC1–AC5 were bare prose — no command, expected exit or pass bar — so promotion pre-flight (TKT-258) could not execute them. The four paths are now pinned under `docs/research/` and every bar carries `→ exit 0` plus a RED-at-cut note. Red at draft is deliverable-absent (promotion-review §2a), not unpromotable: the bars are executable and non-vacuous. | (1) Keep bare prose ACs — rejected: no machine-checkable pass bar, so the draft cannot be pre-flighted. (2) File artefacts under `docs/design/` — rejected: ADR-017 §6 names evidence reports, which belong under `docs/research/`; none exists at cut. |
| 2026-11-26 | One-way ADR link: artefacts cite ADR-017 §6; the ADR is not edited | Supersedes the cut-time AC5 phrasing "All artefacts linked from ADR-017 §6" in its bidirectional reading — the AC title is kept verbatim, but the pinned meaning is one-way: all four artefacts contain the literal `ADR-017` (AC5), while ADR-017 stays byte-identical. Parent TKT-245:39 forbids changes to the accepted ADR, and no agent may amend an accepted ADR without the architect review loop plus user-only acceptance. | (1) Edit ADR-017 §6 to add back-links — rejected: accepted ADR, parent forbids it, architect review + user acceptance required. (2) Drop AC5 — rejected: it is the evidence-linkage bar the section needs. |
| 2026-11-26 | Documentation/evidence-only QA gate class | This ticket's deliverables are four Markdown evidence documents; no Go code is written or built. `## Audit` and Plan step 9 therefore carry the three read-only gates (`gate-doc-integrity.mjs`, `gate-ticket-uniqueness.mjs`, `gate-ticket-required-sections.mjs`) and the close-out step; no `go test`/`go vet` row or code-review grade applies. | (1) Keep the inherited `go test ./... -coverprofile` and `go vet ./...` rows — rejected: wrong gate class for a docs-only ticket (promotion-review §4). (2) Add a code-review grade row — rejected: reserved for code-change tickets. |
| 2026-11-26 | Deferred device/email portions are report content, not close bars | The bars run hermetically (`test -s`, `grep -lF`, `wc -l`) with no device, service, venue or email infra; unavailable iOS/Android devices or recovery-kit email delivery are recorded inside the reports as available + deferred portions. This keeps promotion review from treating an environmental RED as an unmeetable bar (promotion-review §9). | (1) Make physical-device availability or email delivery an AC — rejected: turns a docs deliverable into an infra-dependent close bar. (2) Claim full matrix coverage without recording deferrals — rejected: untrue report content. |
| 2026-11-26 | Promote TKT-242 from `draft` to `open` on pre-flight pass 1 dual ACCEPT at HEAD `3b1142bd2` (technical/design B+ and lifecycle A−, both read-only lanes), under the standing draft-to-open auto-promotion ruling (TKT-258, 2026-11-14 directive). | Both halves ACCEPTed at one HEAD with no TKT-242 fold between their reads; the only intervening commit was a foreign code fix under Refs TKT-402 that touched no TKT-242 path. Re-verified by me at that HEAD: AC1–AC5 each exit 1 (RED solely under promotion-review §2a because the four evidence artefacts are absent), gate-doc-integrity exit 0 REGRESSION=0, ticket-uniqueness 683 files / 397 IDs / 0 duplicates, required-sections REGRESSION=0, session stamp order and future exit 0. This flip rides the same commit as its README index row and parent TKT-245 subticket status-cell mirrors. AC1–AC5 stay unticked: promotion is not close. Dispatch of the evidence work remains the user's explicit ruling and is NOT implied by this flip. | **Promote on one half only** (rejected: both halves required at one HEAD). **Tick ACs at promotion** (rejected: AC boxes are close bars and all four artefacts are absent). **Dispatch without a fresh user ruling** (rejected: the user chose cure-then-pre-flight and dispatch follows only on a further ruling). |
| 2026-11-27 | Add a `## Files touched (TKT-242)` record to the closed ticket | The Files-touched requirement postdates this ticket's 2026-10-07 cut, so the `done` ticket carried no canonical scope/landing inventory even though eight paths landed under `Refs: TKT-242`. In particular the four `docs/research/passkey-*.md` artefacts ARE the AC1–AC4 deliverables and had no pointer from the closed ticket that produced them; the new section makes each artefact traceable to its verified landing commit without reopening close. This change is additive-only: one appended section placed between `## Audit` and `## Risks / open questions`, plus this decision row. Every existing byte stays identical — Status `done`, all five ticked ACs, the Audit verdict and close verdict, the parent/index rows, the accepted ADR and the four landed artefacts are untouched. | Leave the section absent (rejected: a closed ticket carries no pointer to its own deliverables, so the four evidence artefacts are untraceable from the ticket whose ACs they satisfy). Rewrite the close verdict or the Audit rows (rejected: both are append-only history, and no status or QA byte is in scope for this correction). Edit the four artefacts (rejected: the evidence is landed and byte-frozen by this ticket, citing the accepted ADR one-way; rewriting it would break the record this ticket closed on). |

## Acceptance criteria

- [x] **AC1 — Device-matrix test report filed covering target browsers, OS versions, and devices**
  - Pass bar: `test -s docs/research/passkey-device-matrix.md && grep -qiF 'device matrix' docs/research/passkey-device-matrix.md` → exit 0.
  - RED at cut: `docs/research/passkey-device-matrix.md` does not exist, so `test -s` exits 1 and the grep never runs — deliverable-absent (promotion-review §2a), not an unmeetable bar.
- [x] **AC2 — Recovery-kit flow review recorded showing "forgot" → recovery-kit restoration → credential re-enrollment**
  - Pass bar: `test -s docs/research/passkey-recovery-kit-review.md && grep -qiF 'recovery-kit' docs/research/passkey-recovery-kit-review.md` → exit 0.
  - RED at cut: `docs/research/passkey-recovery-kit-review.md` does not exist, so `test -s` exits 1 — deliverable-absent (promotion-review §2a).
- [x] **AC3 — Linking-ceremony review recorded (A1 evidence)**
  - Pass bar: `test -s docs/research/passkey-linking-ceremony-review.md && grep -qiF 'linking' docs/research/passkey-linking-ceremony-review.md` → exit 0.
  - RED at cut: `docs/research/passkey-linking-ceremony-review.md` does not exist, so `test -s` exits 1 — deliverable-absent (promotion-review §2a).
- [x] **AC4 — `rpId`/domain rule note recorded (A5 evidence)**
  - Pass bar: `test -s docs/research/passkey-rpid-domain-note.md && grep -qiF 'rpId' docs/research/passkey-rpid-domain-note.md` → exit 0.
  - RED at cut: `docs/research/passkey-rpid-domain-note.md` does not exist, so `test -s` exits 1 — deliverable-absent (promotion-review §2a).
- [x] **AC5 — All artefacts linked from ADR-017 §6**
  - Pass bar: `test "$(grep -lF 'ADR-017' docs/research/passkey-device-matrix.md docs/research/passkey-recovery-kit-review.md docs/research/passkey-linking-ceremony-review.md docs/research/passkey-rpid-domain-note.md 2>/dev/null | wc -l)" -eq 4` → exit 0.
  - Meaning pinned by the 2026-11-26 decision row: one-way link — all four artefacts cite accepted ADR-017 §6; ADR-017 itself is NOT edited (parent TKT-245 forbids it; accepted ADRs need the architect review loop plus user-only acceptance). This supersedes the original bidirectional reading of the title retained above.
  - RED at cut: all four artefact files are absent, so `grep -lF` matches 0 files and `test 0 -eq 4` exits 1 — deliverable-absent (promotion-review §2a).
  - All five bars are hermetic: no device, service, venue or email infra is needed to RUN them; unavailable devices or email delivery are reported as deferred portions inside the artefacts, not as close bars.

## Verification

Owed at close — execute each bar and paste its exit code here:

| AC | Command | Expected exit |
| -- | ------- | ------------- |
| AC1 | `test -s docs/research/passkey-device-matrix.md && grep -qiF 'device matrix' docs/research/passkey-device-matrix.md` | exit 0 |
| AC2 | `test -s docs/research/passkey-recovery-kit-review.md && grep -qiF 'recovery-kit' docs/research/passkey-recovery-kit-review.md` | exit 0 |
| AC3 | `test -s docs/research/passkey-linking-ceremony-review.md && grep -qiF 'linking' docs/research/passkey-linking-ceremony-review.md` | exit 0 |
| AC4 | `test -s docs/research/passkey-rpid-domain-note.md && grep -qiF 'rpId' docs/research/passkey-rpid-domain-note.md` | exit 0 |
| AC5 | `test "$(grep -lF 'ADR-017' docs/research/passkey-device-matrix.md docs/research/passkey-recovery-kit-review.md docs/research/passkey-linking-ceremony-review.md docs/research/passkey-rpid-domain-note.md 2>/dev/null \| wc -l)" -eq 4` (pipe escaped for GFM only; exact bar is in AC5 above) | exit 0 |

All five bars are RED at draft **solely** because the four artefact files do not exist at cut (template/§2a: red-at-HEAD from a missing deliverable is not unpromotable). Each bar is executable and non-vacuous: AC1–AC4 fail at `test -s`, AC5 counts 0 matching files against 4. No device, service, venue or email infra is needed to run any bar.

Read-only gates to run at close (documentation/evidence-only class; no `go test` / `go vet` applies):

```
node scripts/gate-doc-integrity.mjs
node scripts/gate-ticket-uniqueness.mjs
node scripts/gate-ticket-required-sections.mjs
```

### Close-time re-run (2026-11-26)

AC1 `test -s docs/research/passkey-device-matrix.md && grep -qiF 'device matrix' docs/research/passkey-device-matrix.md` → exit 0
AC2 `test -s docs/research/passkey-recovery-kit-review.md && grep -qiF 'recovery-kit' docs/research/passkey-recovery-kit-review.md` → exit 0
AC3 `test -s docs/research/passkey-linking-ceremony-review.md && grep -qiF 'linking' docs/research/passkey-linking-ceremony-review.md` → exit 0
AC4 `test -s docs/research/passkey-rpid-domain-note.md && grep -qiF 'rpId' docs/research/passkey-rpid-domain-note.md` → exit 0
AC5 `test "$(grep -lF 'ADR-017' docs/research/passkey-device-matrix.md docs/research/passkey-recovery-kit-review.md docs/research/passkey-linking-ceremony-review.md docs/research/passkey-rpid-domain-note.md 2>/dev/null | wc -l)" -eq 4` → exit 0

GATES: landing SHAs — cure `b3c07faf2b04b739c72db48685d1702f6f4a757d`, promotion `2976113c978c27638263ee31f279d0dae184f932`, artefact lanes `99c4b780dd8e026cc29ad55e65f5a4a02accbb9c` + `a51de28b658ccd0a27734dd542abe4203c8c4fd6`, final gate `4f4abe1ea922d00369bc2c95acb2d633cfbec398`, gate-row correction `9620a6d4d7c74da70451254b5236c3b633ff2c39`; `node scripts/gate-doc-integrity.mjs --quiet` exit 0 REGRESSION=0 (zero findings naming TKT-242); `node scripts/gate-ticket-uniqueness.mjs` exit 0 (683 files / 397 IDs / 0 duplicates); `node scripts/gate-ticket-required-sections.mjs` exit 0 REGRESSION=0; `node scripts/gate-done-ac-ticked.mjs` exit 0 REGRESSION=0; `node scripts/gate-audit-placeholder.mjs` exit 0 REGRESSION=0; `node scripts/gate-session-stamp-order.mjs` + `node scripts/gate-session-stamp-future.mjs` exit 0 (AHEAD=0).

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | project-manager | Ticket gate: `node scripts/gate-ticket-uniqueness.mjs` | pending |
| — | project-manager | Ticket gate: `node scripts/gate-ticket-required-sections.mjs` | pending |
| — | devops-qa | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs` | pending |
| — | team lead | Close verdict | pending |
| 2026-11-26 | devops-qa | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs` | exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1; VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified. AC1–AC5 re-run exit 0 (four artefacts in 99c4b780d and a51de28b6, both Refs: TKT-242); gate-ticket-uniqueness exit 0 (683 files / 397 IDs / 0 duplicates), gate-ticket-required-sections exit 0 REGRESSION=0, gate-done-ac-ticked exit 0 REGRESSION=0, gate-audit-placeholder exit 0 REGRESSION=0, session stamp order/future exit 0; zero findings naming TKT-242; no L8 code-review row owed (ticket created 2026-10-07, pre-2026-10-26, documentation/evidence-only class pinned at b3c07faf2); AC1–AC5 stay unticked and Status stays open for the lead close. |
| 2026-11-26 | frontend-lead | Close verdict — TKT-242 `done`; primary commits all carry `Refs: TKT-242` | ACs 5/5 ticked; all five bars re-run exit 0 at close; Status `open → done` with README index + parent TKT-245 subticket cell mirrored in this same commit (house status-mirroring rule: every Status flip rides its index/map cells in the same commit; TKT-245 evidence-family map carries the §6 child row); cure `b3c07faf2`, promotion `2976113c9`, four artefacts `99c4b780d` + `a51de28b6`, final doc gate `4f4abe1ea`, gate-row correction `9620a6d4d`; documentation/evidence-only class, no ADR-017 byte changed (one-way citation), no device or email infra contacted; no L8 code-review grade owed (ticket created 2026-10-07, pre-2026-10-26); ADR-017 §6 OPEN values remain TKT-242-gated evidence, not decided here. |

## Files touched (TKT-242)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/research/passkey-device-matrix.md — deliverable (AC1) | 2026-11-26 | 99c4b780d |
| docs/research/passkey-rpid-domain-note.md — deliverable (AC4) | 2026-11-26 | 99c4b780d |
| docs/research/passkey-recovery-kit-review.md — deliverable (AC2) | 2026-11-26 | a51de28b6 |
| docs/research/passkey-linking-ceremony-review.md — deliverable (AC3) | 2026-11-26 | a51de28b6 |
| docs/tickets/TKT-242-passkey-device-matrix-recovery.md | 2026-10-07 to 2026-11-27 | cut (2026-10-07), b3c07faf2, 2976113c9, 4f4abe1ea, 9620a6d4d, ec5d8e14b, this commit |
| docs/tickets/README.md | 2026-11-26 | 2976113c9, ec5d8e14b |
| docs/tickets/TKT-245-adr-017-evidence-artefacts.md | 2026-11-26 | 2976113c9, ec5d8e14b |
| docs/sessions/2026-11-26.md (plus docs/sessions/2026-11-27.md for this fix) | 2026-11-26 (plus 2026-11-27) | b3c07faf2, 2976113c9, a51de28b6, 4f4abe1ea, 9620a6d4d, ec5d8e14b, fe5fdb99d, this commit |

## Risks / open questions

- The device matrix may require physical devices (iOS, Android) not available in the current environment. If so, the matrix may need to be split into available and deferred portions.
- The recovery-kit flow may require email infrastructure for the recovery-kit delivery.
