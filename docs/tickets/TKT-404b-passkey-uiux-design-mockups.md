<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-404b — Passkey UI/UX design mockups (frozen for 404e/404f)

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, security
- **Status:** done
- **Responsible agent:** ui-ux-design
- **Agents (lifecycle):** project-manager (author/cutter); ui-ux-design (implementer — frozen mockup artifact, pending); security (no-enumeration review, pending); frontend-lead (artifact acceptance, pending); testing (n/a — design-only artifact); frontend-qa (QA, pending); devops-qa (doc-integrity, pending); frontend-lead (closer, pending)
- **Created:** 2026-11-25
- **Linked sessions:** `docs/sessions/2026-11-25.md`
- **Depends on:** ADR-017a (accepted). No sibling ticket dependency — wave 1 start.

Parent: [TKT-404](../tickets/TKT-404-adr017a-passkey-prf-salt-family.md) (open). This is its lettered child 404b. Sibling slices: TKT-404a (PRF-evaluation parameter pin), TKT-404c (credential + capability metadata model), TKT-404d (capability transport contract), TKT-404e (WebAuthn enrollment probe), TKT-404f (WebAuthn login unlock branch), TKT-404g (negative-path verification). [ADR-017a-passkey-prf-salt-policy.md](../adr/ADR-017a-passkey-prf-salt-policy.md) is **accepted**; this child renders its D1–D3 and decides none of its deferred values.

## Goal

A new design artifact, `docs/design/passkey-auth-mockups.md`, freezes the wireframes-in-words and interaction specification for passkey enrollment and login: the PRF-salt probe is non-blocking and capability-invisible, a salt-capable and a `non-PRF-salt` passkey render identically, login is passkey-first with the explicit OPAQUE unlock route, and no excluded factor is ever offered. The artifact is the frozen contract that TKT-404e and TKT-404f implement; this ticket is design-only and therefore carries no subtickets (`TEMPLATE.md:58-62`).

## Requirements

- **R1 — Single design artifact.** The deliverable MUST be exactly one new file, `docs/design/passkey-auth-mockups.md`, containing wireframes-in-words and an interaction specification; no `apps/` path, ADR, sibling ticket or other document is modified, and no subtickets are cut. `Supersedes: none`
- **R2 — Enrollment rendering.** The enrollment mockup MUST show the PRF-salt probe as non-blocking, MUST render salt-capable and `non-PRF-salt` outcomes identically, MUST carry no rejection, demotion or lesser-account state, and MUST surface a failed probe only as the generic error. `Supersedes: none`
- **R3 — Login rendering.** The login mockup MUST be passkey-first, MUST name the explicit OPAQUE unlock route for the `non-PRF-salt` case with no visible standing change, and MUST offer no TOTP, email OTP, SMS or push affordance. `Supersedes: none`
- **R4 — States and invariant.** Both flows MUST specify `loading`, `generic error` and `success` states and MUST state the `no-capability-signal invariant`: no copy, control, timing cue or state badge reveals the probe result. `Supersedes: none`
- **R5 — Deferral boundary.** The artifact MUST name ADR-017 §6's `attestation expectations`, `UV posture values` and `fallback and linking` only as out of scope and TKT-242-gated; step-up UX is out of scope; no value is decided or narrowed here. `Supersedes: none`
- **R6 — Review and acceptance.** `security` MUST return a no-enumeration review verdict and `frontend-lead` MUST accept the frozen mockups; both verdicts are filed in `## Audit` before close. `Supersedes: none`
- **R7 — Lineage is checkable.** This ticket MUST cite the accepted ADR-017a, name parent TKT-404 by ID as `open` (its current promoted status), and name all six sibling slices by ID. `Supersedes: none`

## Background / context

ADR-017a (accepted 2026-11-23; TKT-390 `done`) pins PRF-salt capability as a distinct probed capability recorded as non-blocking metadata (D1), a `non-PRF-salt` passkey as a first-class phishing-resistant factor with explicit OPAQUE key unlock under the same tenant-scoped `sub` (D2), and fail-closed `no silent downgrade` (D3). TKT-388's non-binding spec describes the same branch at `docs/architecture/passkey-passwordless-auth.md:36-41,81-87,96-100,114-131`, but the parent's R7 requires the frontend children to implement a frozen interaction contract, not re-derive one from prose. The parent's `## Subtickets` map places 404b in wave 1 ahead of both frontend consumers.

The no-enumeration exposure is the reason this is a separate design lane: an enrollment or login screen that treats the probe outcome as a visible standing change would leak a capability signal and could be read as a demotion, contradicting ADR-017a D1/D2. `security` reviews that posture; `frontend-lead` accepts the interaction shape. ADR-017 §6's three OPEN values are owned by `frontend-lead` with `security` as acceptor and gated on TKT-242's device-matrix and recovery-kit evidence; this child names them only to keep them out of scope.

## Scope

- In scope:
  - One new file `docs/design/passkey-auth-mockups.md`, listed in `## Files touched` as the expected artifact (not created by the cut).
  - Wireframes-in-words plus interaction spec for enrollment and login, their `loading` / `generic error` / `success` states, and the no-capability-signal invariant.
  - Review evidence: no-enumeration verdict from `security`, acceptance from `frontend-lead`, both in `## Audit`.
- Out of scope / non-goals:
  - Creating or editing any `apps/` file: no web components, routes, CSS, code or tests are written here.
  - Deciding or narrowing ADR-017 §6's `attestation expectations`, `UV posture values` or `fallback and linking` (TKT-242-gated), or designing step-up UX.
  - Editing ADR-017, ADR-017a, ADR-026, TKT-388, the parent ticket, any sibling ticket, the README or a session file.
  - Implementing the mockups (TKT-404e/404f consume them), running the device matrix, or composing the end-to-end proof (TKT-404g and the parent DRI).
  - Cutting subtickets: design-only tickets are already phase-sized (`TEMPLATE.md:58-62`).

**Interface boundaries (consumed):** this child consumes ADR-017a D1–D3 (accepted; non-blocking probe, first-class non-capable factor, fail-closed no silent downgrade), TKT-388's non-binding spec for flow shape only, and the parent's R7 (frozen mockups are the frontend contract). The half owned here is the artifact's copy, states and interaction rules; the half owned by ADR-017a is the ruling being rendered, and the half owned by TKT-242 is the three OPEN values this artifact only names. TKT-404e/404f consume the artifact verbatim; any divergence needs a dated decision row in this child and the parent before it lands.

## Implementation details

- Create exactly one file: `docs/design/passkey-auth-mockups.md`. Do not create it at cut — it is the expected artifact and its ACs are correctly RED until the lane delivers it.
- The artifact MUST contain these exact literals (each carries an AC): `PRF-salt probe`, `non-blocking`, `render identically`, `no rejection, no demotion, no lesser-account state`, `probe failure surfaces only the generic error`, `passkey-first`, `OPAQUE unlock`, `no visible standing change`, `No TOTP, no email OTP, no SMS, no push approval`, `loading`, `generic error`, `success`, `no-capability-signal invariant`.
- The enrollment wireframe-in-words MUST place the probe beside the passkey ceremony without gating submission: both outcomes continue to the same success view, the failed-probe branch goes to the same `generic error` view as any other enrollment failure, and there is no retry-only-for-capability path.
- The login wireframe-in-words MUST present the passkey entry first, route the `non-PRF-salt` case through `OPAQUE unlock` after the WebAuthn assertion, and show no different badge, standing label or account-tier copy for either probe outcome.
- The interaction spec MUST enumerate exactly three named states per flow — `loading`, `generic error`, `success` — and MUST state the no-capability-signal invariant in words covering copy, controls, timing cues and state badges.
- The artifact's out-of-scope section MUST name `attestation expectations`, `UV posture values`, `fallback and linking` as TKT-242-gated and `step-up UX` as excluded, deciding none of them.
- The `## Audit` rows owned by `security` and `frontend-lead` start with pending gate labels and are filled with dated verdicts at close; no verdict is claimed at cut.
- `## Files touched (TKT-404b)` lists only the design artifact and this ticket; no `apps/` row, no subticket list.

## Plan

1. Draft `docs/design/passkey-auth-mockups.md` with both wireframes-in-words, the interaction spec, the three named states and the no-capability-signal invariant; keep all TKT-242-gated values explicitly open.
2. Submit the artifact to `security` for the no-enumeration review and to `frontend-lead` for acceptance; file both verdicts in `## Audit`. Run every AC pass bar and paste command + exit into `## Verification`. Gate class: **design-only** — the artifact ACs are exact grep bars on the mockup path, which is absent at cut (RED is correct); no runtime suite applies.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | Freeze one design artifact ahead of both frontend children, with no subtickets. | The parent's R7 needs a single contract that TKT-404e and TKT-404f implement byte-for-byte; the template's design-only exception (`TEMPLATE.md:58-62`) makes the accepted artifact the close bar, so splitting a design phase into design children adds bureaucracy without a second deliverable. | **Split into mockup and review children** (rejected: design-only exception; one artifact, one close bar). **Fold the mockups into TKT-404e** (rejected: one file would both define and implement the contract, losing R7's frozen boundary). **Append as TKT-404h** (rejected: frontend children would start before their contract). |
| 2026-11-25 | Render salt-capable and `non-PRF-salt` outcomes identically, with no rejection, demotion or lesser-account state, and a `no-capability-signal invariant`. | ADR-017a D1 makes the probe non-blocking metadata and D2 keeps a non-capable passkey a first-class factor; any visible difference would leak a capability result and would read as a demotion, breaking the no-enumeration posture that `security` reviews. | **Show a capability badge or tier** (rejected: enumeration and demotion signal). **Block or reject the non-capable enrollment** (rejected: ADR-017a D1/D2). **Distinct error text for probe failure** (rejected: capability oracle; use the generic error). |
| 2026-11-25 | Login is `passkey-first` with `OPAQUE unlock` for the non-capable case and no TOTP, email OTP, SMS or push affordance. | ADR-017a D2 names the explicit OPAQUE fallback under the same `sub`, and D3 forbids switching to an excluded factor; the parent's wave plan puts this design ahead of TKT-404f's unlock branch. | **Offer an excluded factor when the salt is absent** (rejected: D3 `no silent downgrade`). **Present OPAQUE as the default login** (rejected: ADR-017 §6 passkey-first). **Offer both as equal visible choices** (rejected: reveals the unlock route and invites factor shopping). |
| 2026-11-25 | Name ADR-017 §6's three OPEN values only as out of scope and TKT-242-gated; exclude step-up UX. | The accepted ADR names them with DRI `frontend-lead`, acceptor `security` and TKT-242 evidence, and the parent's R6 forbids any child from deciding or inheriting one by implication. | **Pick attestation or UV values for the mockup** (rejected: wrong gate, no evidence). **Design step-up elevation screens here** (rejected: separate OPEN item). **Omit the boundary** (rejected: hides a known blocker). |
| 2026-11-25 | Reconcile the lineage status after the parent's promotion: line 14 and R7 now name parent TKT-404 by ID as `open` (its current promoted status), and new AC19 checks that header mechanically (pre-flight pass 1 F1, supersedes the earlier draft-state lineage wording). | Pre-flight pass 1 found line 14 and R7 stale: parent TKT-404 was promoted to `open` by commit `57ec77697` with its README index row mirrored, and sibling 404a is also `open`. A MUST that names a superseded status is a stale binding constraint that would force an implementer to record a false state. The reconciliation is in-place prose plus this append-only row and a new unticked AC; the parent, README and sibling bytes are untouched by this child. Sibling slices 404e and 404f still carry the same stale `draft` token in their own headers, but they belong to their own lanes and are NOT repaired here. | **Keep `draft` in R7 and line 14** (rejected: asserts a superseded state contradicting the parent header and index). **Edit the parent, README or siblings 404e/404f to restore `draft`** (rejected: out of scope, reverses a user-ruled promotion, violates this child's single-file boundary). **Drop R7's status clause** (rejected: removes a checkable lineage obligation instead of correcting it). **Tick AC19 at cut because it is green** (rejected: AC boxes are close bars and stay unticked until close). |
| 2026-11-25 | Tighten AC13/AC14 verdict bars from whole-ticket greps to `## Audit`-scoped compounds that also require a subject token (pre-flight pass 1 F2, supersedes the earlier bare whole-ticket `ACCEPT` greps). | Pre-flight pass 1 found the old bars grep the entire ticket, so any `ACCEPT` row anywhere (or the pass-bar text itself) could satisfy them regardless of section or subject. Each replacement first extracts only the `## Audit` section with awk, requires a dated row for the named owner carrying `ACCEPT`, and then requires the subject token (`no-enumeration` for security, `frozen mockups` for frontend-lead) in that same section. Non-vacuity was proved with scratch fixtures outside the repo: a correct section row exits 0, while ACCEPT outside `## Audit`, a whole-ticket row without the subject token, and no row at all each exit 1. Both ACs stay RED at cut and unticked until the reviewers file real verdicts. | **Keep the bare whole-ticket `ACCEPT` grep** (rejected: fail-open across sections and subjects). **Section-scope only, without a subject token** (rejected: an unrelated ACCEPT row in `## Audit` still passes). **Tick either AC on a synthetic fixture** (rejected: fixtures are outside the repo and are proof of the bar, not filed verdicts). |
| 2026-11-25 | Add a second exact grep for the literal `non-blocking` to AC2's pass bar (pre-flight pass 1 F3, lifecycle-lane advisory). | `Implementation details` claims every listed literal carries an AC, but `non-blocking` appeared only in AC2's title while its bar grepped `PRF-salt probe`, leaving the literal title-only and unenforced. The added grep is the same one-AC outcome (compound AND), stays runnable, and remains RED at cut because the artifact is absent. | **Leave it title-only and rely on the prose claim** (rejected: an uncheckable literal contradicting the `each carries an AC` statement). **Add a separate AC** (rejected: needless proliferation for one literal of the same R2 outcome). **Tick AC2 at cut** (rejected: artifact absent, AC is a close bar). |
| 2026-11-25 | Promote this child from `draft` to `open` on the TKT-258 pass-2 dual ACCEPT at HEAD `a6be3ccb` (technical/design A+ by `ui-ux-design`; lifecycle A+ by `devops-qa`), with no dispatch instruction and every AC box left unticked. | Pass 2 returned ACCEPT on both read-only halves at the same HEAD, so the standing draft-to-open auto-promotion rule applies: the status flip rides this same commit as its flip record, the README index cell mirrors it, and no separate dispatch instruction is required for the flip. Re-verification at that HEAD: `node scripts/gate-doc-integrity.mjs --quiet` EXIT 0 (REGRESSION=0, HISTORICAL-DISCLOSED=305, PLACEHOLDER=1, UNDATED=1; all pre-existing historical disclosures, zero findings naming TKT-404b); `node scripts/gate-ticket-uniqueness.mjs` EXIT 0 (673 files, 395 unique IDs, 0 duplicates); `node scripts/gate-ticket-required-sections.mjs` EXIT 0 (REGRESSION=0). The one REGRESSION seen at cut on `gate-ticket-scope-clarity.mjs` belongs to a foreign untracked lane file (`docs/tickets/TKT-353-readonly-preconfigured-fields.md`, missing Implementation details) and is not repaired here; no TKT-404 family file changed since the ACCEPT HEAD. AC1–AC14 stay RED by design at this cut (artifact absent; reviewer verdicts pending) and AC19 is GREEN but unticked, because AC boxes are close bars and the mockup artifact `docs/design/passkey-auth-mockups.md` is still to be produced by the eventual build lane; dispatch of that lane remains the user's explicit ruling and this flip does not authorise it. | **Promote on one half only** (rejected: TKT-258 pre-flight requires both halves ACCEPT at one HEAD). **Tick ACs at promotion** (rejected: AC boxes are close bars and stay unticked until close, including the GREEN AC19). **Dispatch the build lane without both ACCEPTs** (rejected: dispatch is the user's explicit ruling and cannot be implied by a status flip). |
| 2026-11-25 | Correct the `Agents (lifecycle)` roster to name the owning lanes for every lifecycle stage up front, with `(pending)` on stages not yet run. | At cut the roster read `project-manager (author/cutter); implementers (pending); testing (pending); QA (pending); closer (pending)` — a generic placeholder naming no owning lane, which is a cut-time defect. The replacement names the actual owning lane for each stage and matches this ticket's declared scope and lane plus the house precedent at `TKT-207w:10`, `TKT-316f:10`, `TKT-316k:10` and `TEMPLATE.md:15-31`. Only the placeholder roster text changed; no Status, AC box, index, scope or other header field was touched. | Leave the generic placeholders (rejected: no pre-commit ownership — the roster names no lane); fill the roster only after the work lands (rejected: the roster is the forward ownership record, not a retrospective log); rename roles that already happened (rejected: none did — only the placeholder text changed). |
| 2026-11-25 | Confirm the `Responsible agent` dispatch pointer is `ui-ux-design`, the implementing lane accountable for the next action. | The field already named the implementer of the frozen mockup artifact, so no in-place field change was needed; the user ruling 2026-11-25 makes this the dispatch pointer to the implementing lane or the lead, and this row records that confirmation. `architect` is excluded because it authors ADRs, not tickets. | Leave the PM pointer (rejected: names no owner of the next action); name `architect` (rejected: ADR-only DRI, not a ticket lane). |
| 2026-11-26 | Add a `Depends on` header naming this ticket's consumed interfaces and wave start gates. | The family recorded dependencies only in the parent wave map and each child's `Interface boundaries (consumed)`; a stale handoff such as TKT-404f consuming TKT-404a's `pinned parameters` that were never pinned was therefore invisible to a header-level planner. The header is additive documentation only, with no AC, Status, scope, sibling or ADR byte changed, and makes the dependency greppable. | **Omit it** (rejected: dependencies stay invisible in the field a planner checks). **Rewrite the wave map or Interface boundaries** (rejected: those are accurate; the defect is a missing summary, not wrong substance). **Add a `Blocks` header too** (rejected: the parent wave map already owns forward sequencing; a second forward index would drift). |

## Acceptance criteria

- [x] **AC1 — The mockup artifact exists. (R1)**
      Pass bar: `test -f docs/design/passkey-auth-mockups.md` → exit 0. RED at cut by design: the artifact does not exist until the design lane delivers it.
- [x] **AC2 — The enrollment probe is described as non-blocking. (R2)**
      Pass bar: `grep -Fq 'PRF-salt probe' docs/design/passkey-auth-mockups.md && grep -Fq 'non-blocking' docs/design/passkey-auth-mockups.md` → exit 0. Both literals are the same outcome of this one AC; the second grep makes the `non-blocking` literal named at `Implementation details` checkable instead of title-only.
- [x] **AC3 — Both probe outcomes render identically. (R2)**
      Pass bar: `grep -Fq 'render identically' docs/design/passkey-auth-mockups.md` → exit 0.
- [x] **AC4 — No demotion state is present. (R2)**
      Pass bar: `grep -Fq 'no rejection, no demotion, no lesser-account state' docs/design/passkey-auth-mockups.md` → exit 0.
- [x] **AC5 — Probe failure uses the generic error. (R2)**
      Pass bar: `grep -Fq 'probe failure surfaces only the generic error' docs/design/passkey-auth-mockups.md` → exit 0.
- [x] **AC6 — Login is passkey-first. (R3)**
      Pass bar: `grep -Fq 'passkey-first' docs/design/passkey-auth-mockups.md` → exit 0.
- [x] **AC7 — The OPAQUE unlock route is specified. (R3)**
      Pass bar: `grep -Fq 'OPAQUE unlock' docs/design/passkey-auth-mockups.md` → exit 0.
- [x] **AC8 — No standing change is visible. (R3)**
      Pass bar: `grep -Fq 'no visible standing change' docs/design/passkey-auth-mockups.md` → exit 0.
- [x] **AC9 — Excluded factors are named as absent. (R3)**
      Pass bar: `grep -Fq 'No TOTP, no email OTP, no SMS, no push approval' docs/design/passkey-auth-mockups.md` → exit 0.
- [x] **AC10 — All three named states are present. (R4)**
      Pass bar: `test "$(grep -oiE 'loading|generic error|success' docs/design/passkey-auth-mockups.md | tr '[:upper:]' '[:lower:]' | sort -u | wc -l)" -eq 3` → exit 0.
- [x] **AC11 — The no-capability-signal invariant is stated. (R4)**
      Pass bar: `grep -Fq 'no-capability-signal invariant' docs/design/passkey-auth-mockups.md` → exit 0.
- [x] **AC12 — The three OPEN values are named as out of scope. (R5)**
      Pass bar: `test "$(grep -oiE 'attestation expectations|UV posture values|fallback and linking' docs/design/passkey-auth-mockups.md | tr '[:upper:]' '[:lower:]' | sort -u | wc -l)" -eq 3` → exit 0.
- [x] **AC13 — Security filed the no-enumeration verdict. (R6)**
      Pass bar: `awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| security \|.*ACCEPT' && awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qi 'no-enumeration'` → exit 0. Close bar: RED at cut, filed by the reviewer. Section-scoped to `## Audit` and keyed to the no-enumeration subject token so an ACCEPT elsewhere or on an unrelated row cannot pass.
- [x] **AC14 — Frontend lead accepted the frozen mockups. (R6)**
      Pass bar: `awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| frontend-lead \|.*ACCEPT' && awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qi 'frozen mockups'` → exit 0. Close bar: RED at cut, filed by the acceptor. Section-scoped to `## Audit` and keyed to the frozen-mockups acceptance criterion so an ACCEPT elsewhere or on an unrelated row cannot pass.
- [x] **AC15 — No subtickets were cut. (R1)**
      Pass bar: `! grep -q '^## Subtickets' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md` → exit 0.
- [x] **AC16 — No application code is in scope. (R1)**
      Pass bar: `test "$(grep -cE '^\| apps/' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md)" -eq 0` → exit 0.
- [x] **AC17 — All seven family IDs are named. (R7)**
      Pass bar: `test "$(grep -oE 'TKT-404[a-g]' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | sort -u | wc -l)" -eq 7` → exit 0.
- [x] **AC18 — Accepted ADR-017a is cited. (R7)**
      Pass bar: `grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md` → exit 0.
- [x] **AC19 — The parent is named open in the lineage. (R7)**
      Pass bar: `rg '^- \*\*Status:\*\* open\b' docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md` → exit 0. GREEN at cut (parent promoted under `57ec7769`, README index row mirrored), but the box stays unticked until close per the AC-tick-at-close rule. Cites R7.

## Verification

Cut-time evidence (pre-flight pass 1 cure, every bar executed at this HEAD): AC1–AC12 are RED for the single reason "deliverable absent at cut" (template §2a); AC13/AC14 are RED because no verdict row is filed; AC19 is GREEN (parent promoted under `57ec7769`) but stays unticked per the AC-tick-at-close rule; AC15–AC18 are PASS. No runtime command or venue applies to a design-only artifact, and no service was started. Each entry below gives the exact command, exit code and captured output.

```
AC1   CMD: test -f docs/design/passkey-auth-mockups.md
      EXIT: 1  OUT: (empty)                         → RED (artifact absent)
AC2   CMD: grep -Fq 'PRF-salt probe' docs/design/passkey-auth-mockups.md && grep -Fq 'non-blocking' docs/design/passkey-auth-mockups.md
      EXIT: 2  OUT: grep: docs/design/passkey-auth-mockups.md: No such file or directory   → RED
AC3   CMD: grep -Fq 'render identically' docs/design/passkey-auth-mockups.md
      EXIT: 2  OUT: grep: docs/design/passkey-auth-mockups.md: No such file or directory   → RED
AC4   CMD: grep -Fq 'no rejection, no demotion, no lesser-account state' docs/design/passkey-auth-mockups.md
      EXIT: 2  OUT: grep: docs/design/passkey-auth-mockups.md: No such file or directory   → RED
AC5   CMD: grep -Fq 'probe failure surfaces only the generic error' docs/design/passkey-auth-mockups.md
      EXIT: 2  OUT: grep: docs/design/passkey-auth-mockups.md: No such file or directory   → RED
AC6   CMD: grep -Fq 'passkey-first' docs/design/passkey-auth-mockups.md
      EXIT: 2  OUT: grep: docs/design/passkey-auth-mockups.md: No such file or directory   → RED
AC7   CMD: grep -Fq 'OPAQUE unlock' docs/design/passkey-auth-mockups.md
      EXIT: 2  OUT: grep: docs/design/passkey-auth-mockups.md: No such file or directory   → RED
AC8   CMD: grep -Fq 'no visible standing change' docs/design/passkey-auth-mockups.md
      EXIT: 2  OUT: grep: docs/design/passkey-auth-mockups.md: No such file or directory   → RED
AC9   CMD: grep -Fq 'No TOTP, no email OTP, no SMS, no push approval' docs/design/passkey-auth-mockups.md
      EXIT: 2  OUT: grep: docs/design/passkey-auth-mockups.md: No such file or directory   → RED
AC10  CMD: test "$(grep -oiE 'loading|generic error|success' docs/design/passkey-auth-mockups.md | tr '[:upper:]' '[:lower:]' | sort -u | wc -l)" -eq 3
      EXIT: 1  OUT: grep: docs/design/passkey-auth-mockups.md: No such file or directory   → RED
AC11  CMD: grep -Fq 'no-capability-signal invariant' docs/design/passkey-auth-mockups.md
      EXIT: 2  OUT: grep: docs/design/passkey-auth-mockups.md: No such file or directory   → RED
AC12  CMD: test "$(grep -oiE 'attestation expectations|UV posture values|fallback and linking' docs/design/passkey-auth-mockups.md | tr '[:upper:]' '[:lower:]' | sort -u | wc -l)" -eq 3
      EXIT: 1  OUT: grep: docs/design/passkey-auth-mockups.md: No such file or directory   → RED
AC13  CMD: awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| security \|.*ACCEPT' && awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qi 'no-enumeration'
      EXIT: 1  OUT: (empty)                         → RED (no filed verdict)
AC14  CMD: awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| frontend-lead \|.*ACCEPT' && awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qi 'frozen mockups'
      EXIT: 1  OUT: (empty)                         → RED (no filed verdict)
AC15  CMD: ! grep -q '^## Subtickets' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md
      EXIT: 0  OUT: (empty)                         → PASS
AC16  CMD: test "$(grep -cE '^\| apps/' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md)" -eq 0
      EXIT: 0  OUT: (empty)                         → PASS
AC17  CMD: test "$(grep -oE 'TKT-404[a-g]' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | sort -u | wc -l)" -eq 7
      EXIT: 0  OUT: (empty)                         → PASS
AC18  CMD: grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md
      EXIT: 0  OUT: (empty)                         → PASS
AC19  CMD: rg '^- \*\*Status:\*\* open\b' docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md
      EXIT: 0  OUT: - **Status:** open              → GREEN at cut, box unticked
```

AC13/AC14 non-vacuity oracle — same compounds run against scratch copies in the harness scratch area (never in the repo); only the ticket-path argument was substituted:

```
AC13  sec-good.md      (dated security ACCEPT row inside ## Audit, with token)   → exit 0
AC13  sec-outside.md   (dated security ACCEPT row outside ## Audit)              → exit 1
AC13  sec-notoken.md   (dated security ACCEPT row in ## Audit, token absent)      → exit 1
AC13  sec-none.md      (no verdict row)                                           → exit 1
AC14  fe-good.md       (dated frontend-lead ACCEPT row inside ## Audit, token)    → exit 0
AC14  fe-outside.md    (dated frontend-lead ACCEPT row outside ## Audit)          → exit 1
AC14  fe-notoken.md    (dated frontend-lead ACCEPT row in ## Audit, token absent) → exit 1
AC14  fe-none.md       (no verdict row)                                           → exit 1
```

Gate results (run from the repo root at the same HEAD, read-only):

```
node scripts/gate-doc-integrity.mjs --quiet
      EXIT: 0  TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=305 PLACEHOLDER=1 UNDATED=1
      VERDICT: PASS — no REGRESSION-class finding; zero findings naming TKT-404b.
node scripts/gate-ticket-uniqueness.mjs
      EXIT: 0  PASS — 673 ticket files, 395 unique numeric IDs, 0 duplicates; zero findings naming TKT-404b.
node scripts/gate-ticket-scope-clarity.mjs
      EXIT: 1  TOTALS REGRESSION=1 HISTORICAL-DISCLOSED=366 — the single REGRESSION is
               [F4] docs/tickets/TKT-353-readonly-preconfigured-fields.md (no Implementation details section).
               It is an untracked foreign lane's file, NOT repaired here; zero findings naming TKT-404b.
node scripts/gate-ticket-required-sections.mjs
      EXIT: 0  TOTALS REGRESSION=0 — all post-rule tickets have required sections; zero findings naming TKT-404b.
```

### Delivery-time bars (2026-11-26)

The frozen mockup artifact `docs/design/passkey-auth-mockups.md` was delivered by
`ui-ux-design` under the user's "begin 404b" dispatch ruling. All 19 pass bars below were
re-executed verbatim from `## Acceptance criteria` at delivery time; the commands are
copied byte-for-byte and each exit was captured from the executed process. AC1–AC12 are
now GREEN because the artifact exists and carries every literal; AC13/AC14 stay RED
because the `security` no-enumeration verdict and the `frontend-lead` artifact acceptance
are reviewer-owned and have not been filed — RED is correct at delivery, not a defect.
AC15–AC19 remain GREEN. No AC box is ticked here: boxes are close bars and stay unticked
until close. No runtime suite or venue applies to a design-only artifact, and no service
was started.

```
AC1   CMD: test -f docs/design/passkey-auth-mockups.md
      EXIT: 0  OUT: (empty)                         → GREEN (artifact present)
AC2   CMD: grep -Fq 'PRF-salt probe' docs/design/passkey-auth-mockups.md && grep -Fq 'non-blocking' docs/design/passkey-auth-mockups.md
      EXIT: 0  OUT: (empty)                         → GREEN
AC3   CMD: grep -Fq 'render identically' docs/design/passkey-auth-mockups.md
      EXIT: 0  OUT: (empty)                         → GREEN
AC4   CMD: grep -Fq 'no rejection, no demotion, no lesser-account state' docs/design/passkey-auth-mockups.md
      EXIT: 0  OUT: (empty)                         → GREEN
AC5   CMD: grep -Fq 'probe failure surfaces only the generic error' docs/design/passkey-auth-mockups.md
      EXIT: 0  OUT: (empty)                         → GREEN
AC6   CMD: grep -Fq 'passkey-first' docs/design/passkey-auth-mockups.md
      EXIT: 0  OUT: (empty)                         → GREEN
AC7   CMD: grep -Fq 'OPAQUE unlock' docs/design/passkey-auth-mockups.md
      EXIT: 0  OUT: (empty)                         → GREEN
AC8   CMD: grep -Fq 'no visible standing change' docs/design/passkey-auth-mockups.md
      EXIT: 0  OUT: (empty)                         → GREEN
AC9   CMD: grep -Fq 'No TOTP, no email OTP, no SMS, no push approval' docs/design/passkey-auth-mockups.md
      EXIT: 0  OUT: (empty)                         → GREEN
AC10  CMD: test "$(grep -oiE 'loading|generic error|success' docs/design/passkey-auth-mockups.md | tr '[:upper:]' '[:lower:]' | sort -u | wc -l)" -eq 3
      EXIT: 0  OUT: (empty)                         → GREEN (unique states: generic error, loading, success)
AC11  CMD: grep -Fq 'no-capability-signal invariant' docs/design/passkey-auth-mockups.md
      EXIT: 0  OUT: (empty)                         → GREEN
AC12  CMD: test "$(grep -oiE 'attestation expectations|UV posture values|fallback and linking' docs/design/passkey-auth-mockups.md | tr '[:upper:]' '[:lower:]' | sort -u | wc -l)" -eq 3
      EXIT: 0  OUT: (empty)                         → GREEN (unique values: attestation expectations, fallback and linking, uv posture values)
AC13  CMD: awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| security \|.*ACCEPT' && awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qi 'no-enumeration'
      EXIT: 1  OUT: (empty)                         → RED (security verdict not yet filed; correct at delivery)
AC14  CMD: awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| frontend-lead \|.*ACCEPT' && awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qi 'frozen mockups'
      EXIT: 1  OUT: (empty)                         → RED (frontend-lead acceptance not yet filed; correct at delivery)
AC15  CMD: ! grep -q '^## Subtickets' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md
      EXIT: 0  OUT: (empty)                         → GREEN
AC16  CMD: test "$(grep -cE '^\| apps/' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md)" -eq 0
      EXIT: 0  OUT: (empty)                         → GREEN
AC17  CMD: test "$(grep -oE 'TKT-404[a-g]' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | sort -u | wc -l)" -eq 7
      EXIT: 0  OUT: (empty)                         → GREEN
AC18  CMD: grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md
      EXIT: 0  OUT: (empty)                         → GREEN
AC19  CMD: rg '^- \*\*Status:\*\* open\b' docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md
      EXIT: 0  OUT: - **Status:** open              → GREEN (parent still open; box unticked)
```

Literal spot-check (all 13 exact strings, `grep -Fq`): `PRF-salt probe`, `non-blocking`,
`render identically`, `no rejection, no demotion, no lesser-account state`,
`probe failure surfaces only the generic error`, `passkey-first`, `OPAQUE unlock`,
`no visible standing change`, `No TOTP, no email OTP, no SMS, no push approval`,
`loading`, `generic error`, `success`, `no-capability-signal invariant` — all present;
AC10 and AC12 unique-count bars both exit 0 (3 of 3 each).

### Close-time re-run (2026-11-26)

All 19 pass bars were re-executed verbatim from `## Acceptance criteria` at close HEAD `3995c5041` before the status flip and AC ticks, and again after them. Every bar exited 0, so AC1–AC19 are ticked below. AC13/AC14 are green from the filed `## Audit` verdicts. No runtime suite or venue applies to a design-only artifact, and no service was started.

```
AC1   CMD: test -f docs/design/passkey-auth-mockups.md → EXIT 0
AC2   CMD: grep -Fq 'PRF-salt probe' docs/design/passkey-auth-mockups.md && grep -Fq 'non-blocking' docs/design/passkey-auth-mockups.md → EXIT 0
AC3   CMD: grep -Fq 'render identically' docs/design/passkey-auth-mockups.md → EXIT 0
AC4   CMD: grep -Fq 'no rejection, no demotion, no lesser-account state' docs/design/passkey-auth-mockups.md → EXIT 0
AC5   CMD: grep -Fq 'probe failure surfaces only the generic error' docs/design/passkey-auth-mockups.md → EXIT 0
AC6   CMD: grep -Fq 'passkey-first' docs/design/passkey-auth-mockups.md → EXIT 0
AC7   CMD: grep -Fq 'OPAQUE unlock' docs/design/passkey-auth-mockups.md → EXIT 0
AC8   CMD: grep -Fq 'no visible standing change' docs/design/passkey-auth-mockups.md → EXIT 0
AC9   CMD: grep -Fq 'No TOTP, no email OTP, no SMS, no push approval' docs/design/passkey-auth-mockups.md → EXIT 0
AC10  CMD: test "$(grep -oiE 'loading|generic error|success' docs/design/passkey-auth-mockups.md | tr '[:upper:]' '[:lower:]' | sort -u | wc -l)" -eq 3 → EXIT 0
AC11  CMD: grep -Fq 'no-capability-signal invariant' docs/design/passkey-auth-mockups.md → EXIT 0
AC12  CMD: test "$(grep -oiE 'attestation expectations|UV posture values|fallback and linking' docs/design/passkey-auth-mockups.md | tr '[:upper:]' '[:lower:]' | sort -u | wc -l)" -eq 3 → EXIT 0
AC13  CMD: awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| security \|.*ACCEPT' && awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qi 'no-enumeration' → EXIT 0
AC14  CMD: awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| frontend-lead \|.*ACCEPT' && awk '/^## Audit/{v=1;next} /^## /{v=0} v' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | grep -qi 'frozen mockups' → EXIT 0
AC15  CMD: ! grep -q '^## Subtickets' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md → EXIT 0
AC16  CMD: test "$(grep -cE '^\| apps/' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md)" -eq 0 → EXIT 0
AC17  CMD: test "$(grep -oE 'TKT-404[a-g]' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | sort -u | wc -l)" -eq 7 → EXIT 0
AC18  CMD: grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md → EXIT 0
AC19  CMD: rg '^- \*\*Status:\*\* open\b' docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md → EXIT 0
```

GATES: artifact `954f1266e99923a3713a98dadd5bcc69f97e209c` (`Refs: TKT-404b`) EXIT 0; security no-enumeration ACCEPT grade A `db856c350a50239673282722d7403087d88d1cb5` EXIT 0; frontend-lead frozen-mockups acceptance `01b220b28786221a52d278d1db4f35a3026b5e94` EXIT 0; frontend-lead docs-class code review grade A `abe46c1d2649d91ae92847f4094ad29334cbcc83` EXIT 0; devops-qa final read-only doc-integrity PASS `3995c5041d85906d5e4b19d3fb6ac35b216b4e95` EXIT 0 REGRESSION=0. After close edits: `node scripts/gate-doc-integrity.mjs --quiet` EXIT 0 REGRESSION=0, `node scripts/gate-done-ac-ticked.mjs` EXIT 0 REGRESSION=0, `node scripts/gate-audit-placeholder.mjs` EXIT 0 REGRESSION=0, `node scripts/gate-ticket-uniqueness.mjs` EXIT 0, `node scripts/gate-session-stamp-order.mjs` EXIT 0, `node scripts/gate-session-stamp-future.mjs` EXIT 0.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-25 | security | No-enumeration review (pending) | Not filed at cut. Reviewer files a dated verdict on capability-invisible rendering, generic errors and the excluded-factor boundary before close. |
| 2026-11-25 | frontend-lead | Artifact acceptance (pending) | Not filed at cut. Acceptor files a dated verdict that the frozen mockups are implementable by TKT-404e/404f before close. |
| 2026-11-25 | project-manager (author/cutter) | Cut placeholder — remaining QA gates owed, not run | `Status: draft`; no verdict at cut. At close: both verdicts above, team-lead code review `A` or `A+`, read-only doc-integrity gate, then lead close verdict with full commit SHAs. |
| 2026-11-26 | security | No-enumeration review | ACCEPT — grade A. ADR-017a D1 (non-blocking probed capability, metadata only, generic-error-only failure) is rendered in §1:25-30 and §2.1:70-84 plus §2.2:95-99: probe beside the ceremony, submission ungated, both outcomes render identically with no rejection, demotion or lesser-account state, and a failed probe lands on the same generic error with no retry-only-for-capability path. D2 (first-class non-PRF-salt factor, explicit OPAQUE unlock under one tenant-scoped sub) is rendered in §1:31-33, §3.1:130-139 and §3.2:152-156: passkey-first, WebAuthn assertion first, identical post-login view, no badge, standing label or tier copy. D3 (no silent downgrade to an excluded factor) is rendered in §1:34-35 and §3.1:140-143: no TOTP, email OTP, SMS or push affordance in any state. The no-capability-signal invariant §5:181-204 and interaction rules §4:160-177 cover copy, controls, timing cues (§4.4:169-171; identical timing in §2.2:97-98 and no progress breakdown in §3.2:154-155) and state badges, satisfying the Risks timing-cue review bar at ticket line 221; the §3.1 OPAQUE parenthetical is a wireframe annotation shown to all users, not user-facing capability copy. §6:208-222 names attestation expectations, UV posture values and fallback and linking as TKT-242-gated and excludes step-up UX while deciding and narrowing none of them. |
| 2026-11-26 | frontend-lead | Artifact acceptance | ACCEPT — grade A. The frozen mockups are implementable verbatim by TKT-404e/404f: §2.1:45-84 places the PRF-salt probe beside the passkey ceremony without gating submit, joins both probe outcomes to the same success view, sends a failed probe to the same generic error, and forbids any retry-only-for-capability path; §3.1:107-143 is passkey-first with explicit OPAQUE unlock after the WebAuthn assertion, no visible standing change and no TOTP, email OTP, SMS or push affordance; §2.2:90-99 and §3.2:147-156 each enumerate exactly three named states (loading, generic error, success); §5:181-204 states the no-capability-signal invariant over copy, controls, timing cues and state badges; §6:208-222 names attestation expectations, UV posture values and fallback and linking as TKT-242-gated and excludes step-up UX while deciding and narrowing none of the three OPEN values. This matches accepted ADR-017a D1–D3, the parent's R7 frozen-contract boundary and the 404e/404f consumed boundaries, so both consumers can render and branch against it without inventing a contract decision. Non-blocking implementer guidance: the copy quoted inside the wireframes is illustrative view copy, so the consumers render their own pinned generic error literals while preserving the one-generic-error, no-capability-hint invariant; any substantive change still needs the dated decision rows required by parent R7. |
| 2026-11-26 | frontend-lead | Code review (QA stage; docs class) — grade A | Grade A — floor met on all seven criteria; A not A+ per the TKT-390:187 docs-class precedent and the TKT-404a:212 sibling row. Preconditions checked before grading: `git status --short` on both scope paths empty; all eight TKT-404b landing commits (`e3b3a7fe9` through `01b220b28`) carry `Refs: TKT-404b`, including the artifact `954f1266e`; toolchain re-run by me — 19/19 AC bars exit 0. **A Quality** — artifact follows repo design-doc patterns (structure comment :1, US-English style :18-19, seven sections with rules, invariant and handoff :23-233); ticket template spine intact (:1, :86-125, :262-270); no lint/type surface, no dead code, no debug leftovers; comparator TKT-404a:212. **B Pragmatic** — smallest change meeting Goal :18: one artifact file landed in `954f1266e`, no drive-by; AC15–AC19 exit 0 (no subtickets, no apps rows, all seven family IDs, ADR-017a cited, parent open); git log shows no ADR, apps, sibling or parent edit under this footer. **C Secure** — fail-closed rendering at artifact §2.1:81-84 and §2.2:98 (failed probe to same generic error, no capability retry), §3.1:140-143 (no TOTP, email OTP, SMS or push in any state), §3.2:155 (one generic error, no capability/factor/account-existence hint), §5:183-200 (invariant over copy, controls, timing cues and state badges), §6:208-222 (no OPEN value decided); no secret, credential, PII, authz or tenant-isolation surface; security ACCEPT grade A at ticket :269. **D Production-grade** — N/A-by-design with recorded reasoning, not a grade-down: design-only artifact, ticket Scope :42-47 forbids apps work and Plan :65 says no runtime suite applies; no running mode, seam, datastore, env value or infra exists to exercise, so two-mode parity and fail-closed-against-prod have no carrier (house rule :62; TKT-404a:212 precedent). **E Testability** — I re-ran all 19 bars verbatim from ticket :88-125: AC1–AC19 each exit 0 with deterministic grep/test/awk outcomes; AC10/AC12 unique-count bars return exactly 3; AC13/AC14 section-scoped compounds are non-vacuous — scratch fixtures outside the repo reproduced 0 for a correct row and 1 for ACCEPT outside the Audit section, token absent, and no row (ticket :172-183 oracle re-executed). **F Goal & Scope conformance** — every in-scope item delivered and verified at artifact §§2-7 and ticket :269-270; no out-of-scope edit (AC15–AC19 green, clean scope paths), no stub, TODO or unwired marker, no contract drift from accepted ADR-017a D1–D3; the non-binding spec is cited for shape only at §1:13-16. **G Hygiene & currency** — no deprecated API or compiler/lint instrument applies to a design-only file (house table :86-92 has no carrier here); `node scripts/gate-doc-integrity.mjs --quiet` exit 0 REGRESSION=0 and `node scripts/gate-ticket-uniqueness.mjs` exit 0; Audit table has header, separator and six contiguous data rows, each with exactly four escape-aware cells and no blank-line split; US English at artifact :18-19. Reviewer independence — I am frontend-lead, not the artifact author (`ui-ux-design`, commit `954f1266e`) and not the security verdict author (`db856c350a`); I authored none of the reviewed bytes. L8 conjuncts — owner matching `-lead` (frontend-lead), literal Code review, and a `grade A` token are all present in this row, satisfying gate-doc-integrity L8 for the later close. |
| 2026-11-26 | devops-qa | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs` | exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1; VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified. L8 precondition for close confirmed: the `## Audit` table carries the frontend-lead `Code review` row with `grade A` at :271, plus the security no-enumeration ACCEPT verdict at :269 and the frontend-lead frozen-mockups ACCEPT verdict at :270; zero findings naming TKT-404b; ACs stay unticked and Status stays open for the frontend-lead close. |
| 2026-11-26 | frontend-lead | Close verdict — TKT-404b `done`; primary gate commits all carry `Refs: TKT-404b` | ACs 19/19 ticked; all 19 bars re-run exit 0 at `3995c5041` and again after the status flip and ticks; Status `open → done` with README index + parent map mirrored in this same commit; artifact `954f1266e`, security ACCEPT grade A (`db856c350a`), artifact acceptance (`01b220b287`), docs-class code review grade A (`abe46c1d2`), final read-only doc-integrity PASS exit 0 REGRESSION=0 (`3995c5041`); no apps/ artifact or OPEN value decided; TKT-404e/404f implement the frozen contract verbatim. Mirroring reasoning: the house status-mirroring rule requires the README index row and any family-map status cell to flip in the same commit as the `Status` flip, and the parent's R7 needs the 404b handoff line updated; only one cell changed in each of README and the parent. |

## Files touched (TKT-404b)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/design/passkey-auth-mockups.md | 2026-11-25 | TBD (expected artifact; not created at cut) |
| docs/tickets/TKT-404b-passkey-uiux-design-mockups.md | 2026-11-25 | TBD (cut commit) |

## Risks / open questions

- The artifact is deliberately absent at cut; every artifact AC is RED until the design lane delivers it. A reviewer must not read those REDs as a defect in the cut.
- TKT-404e/404f may diverge from the frozen mockups under implementation pressure; the parent's R7 requires a dated decision row in this child and the parent before any divergence lands.
- ADR-017 §6's three OPEN values remain TKT-242-gated; naming them here as out of scope must not be read as deciding or sequencing them.
- The no-capability-signal invariant is a security review bar: timing cues are part of it, so the interaction spec must address them in words even though the mockups are wireframes-in-words.
