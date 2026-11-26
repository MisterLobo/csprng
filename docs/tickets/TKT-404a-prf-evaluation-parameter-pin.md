<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-404a — PRF-evaluation parameter pin (ADR-026 residual)

- **Type:** feature
- **Priority:** P3
- **Tags:** security, crypto
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); project-manager (implementer — in-ticket design decision record, pending); security (design verdict, pending); testing (n/a — design-only artifact); backend-qa (QA, pending); devops-qa (doc-integrity, pending); backend-lead (closer, pending)
- **Created:** 2026-11-25
- **Linked sessions:** `docs/sessions/2026-11-25.md`
- **Depends on:** ADR-017a (accepted), ADR-026 R5b (unpinned PRF-evaluation residual). No sibling ticket dependency — wave 1 start.

Parent: [TKT-404](../tickets/TKT-404-adr017a-passkey-prf-salt-family.md) (open). This is its lettered child 404a. Sibling slices: TKT-404b (UI/UX mockups), TKT-404c (credential + capability metadata model), TKT-404d (capability transport contract), TKT-404e (WebAuthn enrollment probe), TKT-404f (WebAuthn login unlock branch), TKT-404g (negative-path verification). [ADR-017a-passkey-prf-salt-policy.md](../adr/ADR-017a-passkey-prf-salt-policy.md) is **accepted**; no byte of it is rewritten here.

## Goal

The ADR-026 PRF-evaluation residual named at `ADR-017a-passkey-prf-salt-policy.md:62` is resolved by one recorded, security-reviewed decision in this ticket's own Decision log: the PRF arm is **fail-closed-disabled** until a separately owned pin with a cited WebAuthn `hmac-secret` evaluation construction lands. No PRF-based key unlock is in force; every passkey login takes the explicit OPAQUE fallback under the same tenant-scoped `sub`. The decision is a named handoff to TKT-404f: 404a's security-accepted decision must exist before 404f starts, but the parent's wave plan owns that dispatch condition and this child records the handoff, it does not enforce it; the token `gates TKT-404f` names that recorded handoff. No ADR edit, new design doc or code is involved.

## Requirements

- **R1 — Resolve the residual by one recorded alternative.** This ticket's Decision log MUST record exactly one resolution of the ADR-026 R5b PRF-evaluation residual, chosen from a security-reviewed parameter pin or a recorded fail-closed-disabled PRF arm; the recorded choice is the fail-closed-disabled PRF arm. `Supersedes: none`
- **R2 — Fail-closed posture.** While the PRF arm is disabled, no PRF-based key unlock is in force: the only key-unlock route is the explicit OPAQUE fallback under the same tenant-scoped `sub`, with no software-emulated salt, no server-known or server-stored PRF output, no excluded factor, no `sub` fork and no re-encryption. ADR-017a D2–D3 bind by reference and are not restated or narrowed. `Supersedes: none`
- **R3 — Design-only deliverable.** The only artifact of this child is this ticket file; no ADR, design doc, schema, proto, `apps/` path or session file is created or modified by this child. `Supersedes: none`
- **R4 — Handoff and deferral discipline.** The pin MUST be recorded and security-accepted before TKT-404f starts as a named handoff (the token `gates TKT-404f` records the handoff; the parent's wave plan owns the dispatch condition and this child does not enforce it), and this child decides no ADR-017 §6 OPEN value — `attestation expectations`, `UV posture values` and `fallback and linking` stay gated on TKT-242. `Supersedes: none`
- **R5 — Security verdict.** `security` MUST file an ACCEPT or REQUESTED-CHANGES design verdict in `## Audit` against the recorded pin; the child closes only on ACCEPT with the grade and reasoning recorded. `Supersedes: none`
- **R6 — Lineage is checkable.** This ticket MUST cite the accepted ADR-017a, name the parent TKT-404 by ID as `open` (its current promoted status), and name all six sibling slices by ID. `Supersedes: none`

## Background / context

ADR-017a was accepted 2026-11-23 after dual reviewer ACCEPT (TKT-390 is `done`) and pins the PRF-salt branch, but its `Costs and limits accepted` paragraph (`ADR-017a-passkey-prf-salt-policy.md:62`) explicitly leaves the PRF-evaluation parameters as an unpinned ADR-026 residual. `ADR-026-recording-key-hierarchy.md`'s proposed delta, R5b, records that `key-hierarchy-auth.md:81` writes `PRF(passkey, "csprng-rootKEK")` as a bare sketch with no pinned eval-input encoding or result size, that the repo carries no citation to the WebAuthn PRF / `hmac-secret` evaluation construction, and that the eval input and result size therefore cannot be pinned from repo evidence. Its fail-closed guards `CRK_ROOTKEK_UNPINNED` and `CRK_WRAP_PURPOSE_UNPINNED` stay in force until a security acceptor rules.

The non-binding spec (`docs/architecture/key-hierarchy-auth.md:90`) cites `PRF(passkey, "csprng-rootKEK") → KEK → rootKEK` and TKT-388 reproduces that shape, but `docs/architecture/` binds nothing without an ADR or ticket. Cutting a pin out of that sketch would invent the very eval encoding and result size ADR-026 R5b says are unavailable. This design child therefore resolves the residual in the opposite, fail-closed direction: the PRF arm is disabled in the ruling carried by this family until a future security-owned pin supplies a cited construction; the parent's wave plan dispatches TKT-404f on its own conditions, and this child's recorded, accepted decision is the named handoff 404f consumes rather than a gate this child enforces.

## Scope

- In scope:
  - One decision in this ticket's Decision log resolving the ADR-026 R5b residual as a fail-closed-disabled PRF arm, with reasoning and rejected alternatives.
  - One `security` design-verdict row in this ticket's `## Audit`.
  - Runnable grep bars over this ticket's own text that make the pin and the verdict mechanically checkable.
- Out of scope / non-goals:
  - Authoring or amending any ADR; ADR-017, ADR-017a and ADR-026 stay byte-identical.
  - Authoring any new design or architecture document; `docs/architecture/key-hierarchy-auth.md` is cited, not edited.
  - Code, schema, migration, proto, route, UI or session-log work; no `apps/` path is touched.
  - Deciding, narrowing or inheriting ADR-017 §6's three OPEN values; TKT-242 owns their evidence.
  - Running the composed passkey proof (TKT-404g and the parent DRI own it) or starting TKT-404f.

**Interface boundaries (consumed):** this child consumes ADR-017a D2–D3 (accepted; first-class non-PRF-salt factor, explicit OPAQUE unlock, `no silent downgrade`), ADR-026 R5b (the unpinned PRF-evaluation residual), and TKT-388's non-binding `key-hierarchy-auth.md:90` sketch. The half owned here is the resolution recorded in this ticket's Decision log and its security verdict; the half owned by ADR-017a/ADR-026 is the underlying ruling and residual — cite, never rewrite. The design spec is shape-only evidence, never a source of binding eval parameters. TKT-404f consumes this decision as a named handoff it must record (the parent owns its dispatch condition); TKT-404b owns the mockups and TKT-404c/404d own the storage and wire contracts.

## Implementation details

- The Decision log row carries the exact decision token `Pin: fail-closed-disabled PRF arm`, names `ADR-026 R5b`, states `no PRF-based key unlock in force`, names the `explicit OPAQUE fallback`, and carries the handoff token `gates TKT-404f` (the parent owns the 404f dispatch condition; this child records the handoff, it does not enforce it).
- The decision is one of the two alternatives named by the parent brief: (a) a security-reviewed parameter pin taken from a cited WebAuthn `hmac-secret` evaluation construction, or (b) a recorded fail-closed-disabled PRF arm. This child records (b); (a) is rejected in the same row with the reason that no repo-citable construction exists at this HEAD.
- The recorded state is: the PRF-evaluation input encoding and result size remain unpinned; the PRF arm contributes no key-unlock capability in this family; all key unlock rides the explicit OPAQUE fallback under the same tenant-scoped `sub`; no stored data is re-wrapped or re-encrypted.
- The `## Audit` row owned by `security` starts with the gate label `Design-review verdict (pending)` and is filled with an `ACCEPT` grade verdict by the reviewer at close; no ACCEPT is claimed at cut.
- The literal `decides no ADR-017 §6 OPEN value` is recorded in Requirement R4 and in the Decision log, so the deferral boundary is grep-visible.
- No code, ADR, architecture doc, sibling ticket, README, or session file is in this child's `## Files touched` table — only its own path.

## Plan

1. Record the fail-closed-disabled PRF-arm decision in this ticket's Decision log with reasoning and rejected alternatives; state the TKT-404f named handoff (parent-owned dispatch condition) and the no-OPEN-value boundary.
2. Submit the recorded pin to `security` for the design verdict; file the verdict (grade + reasoning, or REQUESTED-CHANGES) in this ticket's `## Audit`. Run every grep pass bar and paste command + exit into `## Verification`. Gate class: **design/decision-only** — no unit suite, coverage tool or runtime command exists for a decision record; verification is the grep bars over this ticket's own text plus the reviewer verdict, as the brief requires.
3. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
4. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | **Pin: fail-closed-disabled PRF arm** for the `ADR-026 R5b` residual: `no PRF-based key unlock in force` until a security-owned pin cites a WebAuthn `hmac-secret` evaluation construction; the `explicit OPAQUE fallback` is the sole key-unlock route, and this pin `gates TKT-404f`. | ADR-017a:62 leaves the residual open; ADR-026 R5b records that `key-hierarchy-auth.md:81` is a bare sketch with no pinned eval-input encoding or result size and that the repo has no citation to the WebAuthn PRF evaluation construction. Pinning bytes from the non-binding `key-hierarchy-auth.md:90` sketch would invent values the accepted record says are unavailable, while leaving the residual open would let TKT-404f invent them at implementation time. Disabling the arm fail-closed resolves the residual without a fabricated construction, keeps ADR-017a D2/D3 intact, and is reversible by a later security-accepted pin. | **Security-reviewed parameter pin from the sketch** (rejected: no cited eval construction, no result-size evidence, invents the values ADR-026 R5b says cannot be pinned from repo evidence). **Leave the residual unpinned and let TKT-404f decide** (rejected: unpinned crypto at implementation time; no start gate). **Edit ADR-026 or ADR-017a** (rejected: accepted ADRs are byte-frozen; this is a design child, not an ADR authoring lane). **Enable a software-emulated or server-known PRF result** (rejected: ADR-017a D3 `no silent downgrade` forbids it). |
| 2026-11-25 | Keep this child design-only: one decision row in this ticket, no ADR, no design doc, no code. | The parent brief fixes the deliverable as the pin recorded in this ticket's own Decision log with a security ACCEPT row in `## Audit`; the template's design-only exception makes the accepted artifact the close bar, so no artifact outside this file is in scope. | **Author a new Accepted delta on ADR-017 §6** (rejected: ADR-026 R5b names that home, but ADR authoring belongs to the architect ADR loop with its own review, not this child; accepted ADRs stay byte-frozen). **Add a design doc under `docs/architecture/`** (rejected: design docs bind nothing and duplicate the decision). **Implement the branch in code** (rejected: belongs to TKT-404e/404f behind this gate). |
| 2026-11-25 | This child `decides no ADR-017 §6 OPEN value`; TKT-242 keeps its gate. | ADR-017a's Deferred table names `attestation expectations`, `UV posture values` and `fallback and linking` with DRI `frontend-lead`, acceptor `security` and TKT-242 evidence; the accepted sibling names but decides none of them, and the parent's R6 forbids any child from inheriting one by implication. The PRF-evaluation residual is a different, ADR-026-owned gap. | **Pin attestation or UV posture while resolving PRF eval** (rejected: wrong owner, wrong evidence, scope breach). **Treat the disabled PRF arm as a fallback-sequencing decision** (rejected: it disables an unlock arm, it does not sequence fallback or linking). **Omit the boundary statement** (rejected: would hide the distinction from implementers). |
| 2026-11-25 | Reconcile the lineage status: parent TKT-404 is `open`, not `draft`; R6 now requires naming it by ID as `open`, and AC11 greps the parent's `Status:` line. | Pre-flight pass 1 (both halves) found line 14 and R6 stale after promotion commit `57ec77697` flipped the parent to `open` with the README index row mirroring it. A MUST that names a superseded status is a stale binding constraint: it would force an implementer to record a false state. The reconciliation is in-place prose plus this append-only row and a checkable AC; no parent, README or sibling byte is touched by this child. | **Keep `draft` in R6 and line 14** (rejected: asserts a superseded state contradicting the parent header and index). **Edit the parent file or README to restore `draft`** (rejected: out of scope, reverses a user-ruled promotion, violates this child's single-file boundary). **Drop R6's status clause entirely** (rejected: removes a checkable lineage obligation instead of correcting it). |
| 2026-11-25 | Reframe `gates TKT-404f` from an enforced start gate to a NAMED HANDOFF: 404a's security-accepted decision must exist before 404f starts; the parent's wave plan owns that dispatch condition and this child records the handoff, it does not enforce it. This row supersedes the enforcement claim in the 2026-11-25 `Pin: fail-closed-disabled PRF arm` row; that row is not rewritten. | Pre-flight pass 1 found no carrier for a hard 404f start gate in this child: the parent's wave 3 dispatches 404f once 404b and 404d are `done`, with no 404a condition, and this ticket's own Risks line already names the parent's wave plan as authority for start order. A child cannot enforce a dispatch its parent owns. The token stays for AC5 grep, but its meaning is the recorded handoff, not a dispatch constraint this file controls. | **Edit the parent's wave 3 to add a 404a condition** (rejected: parent scope, not this child's file, contradicts the parent's accepted wave map). **Add a new child to own the gate** (rejected: no user authorization, expands the seven-child family, duplicates a handoff recordable here). **Delete the `gates TKT-404f` token** (rejected: breaks AC5 and loses the traceable handoff). **Leave the enforcement claim standing** (rejected: the PROPAGATE/EXPRESS finding, contradicted by the parent authority this ticket already cites). |
| 2026-11-25 | Tighten AC9's security-verdict bar to a polarity-safe, grade-bearing compound and remove the literal `REQUESTED-CHANGES` token from the pending `## Audit` row so the bar is satisfiable on a real ACCEPT. | Pre-flight pass 1 found the old bare `ACCEPT` grep fail-open: it matched text like "REQUESTED-CHANGES — cannot ACCEPT" and "No ACCEPT is claimed here". The replacement requires an ACCEPT row followed by an em-dash, comma or `grade `, requires no security row carrying REQUESTED-CHANGES, and requires a `grade A-F` token; non-vacuity is proved with synthetic rows in the harness scratch area outside the repo (ACCEPT with grade exits 0, the two negative forms exit 1). The bar stays RED at cut and unticked until the reviewer files it. | **Keep the bare `ACCEPT` grep** (rejected: fail-open, accepts a rejection as a verdict). **Add a `grade` grep without the polarity guard** (rejected: a REQUESTED-CHANGES row can still carry a grade token). **Tick AC9 at cut** (rejected: no verdict is filed; ACs stay unticked until close). |
| 2026-11-25 | Correct the `## Verification` provenance: the cut-time pass bars are now recorded as executed at pass-1 cure HEAD `3be886eb` (all 12 bars, AC1–AC12, were executed at that HEAD), replacing the stale pre-cure HEAD. | Pass-2 lifecycle review found line 108 attributed the executed bars to a HEAD that predates the AC11/AC12 additions and the reworded `named handoff` prose; the cured ticket text first exists at `3be886eb`. An evidence record must point at the HEAD whose text was actually tested. All 12 exits were re-run at this HEAD and match the pasted record, so only the one provenance line is corrected in place plus this append-only row: no Status flip, no AC tick, no other `## Verification` byte changed, no other file touched. | **Leave the stale pre-cure HEAD in place** (rejected: self-inconsistent evidence record — it names a HEAD whose text lacks AC11/AC12 and the named-handoff wording, so the pasted exits could not have been produced from it). **Rewrite the whole `## Verification` section** (rejected: unnecessary — the exits were re-run at the cure HEAD and match the pasted record; only the single provenance line was wrong, and a wholesale rewrite would disturb a byte-stable evidence block). |
| 2026-11-25 | Promote this child from `Status: draft` to `Status: open` on pass-3 dual pre-flight ACCEPT at HEAD `46cf6290` (technical/design **A+** by `security`, lifecycle **A** by `devops-qa`), under the standing draft-to-open auto-promotion act (TKT-258, 2026-11-14 directive). | TKT-258 pre-flight pass 3 returned BOTH halves ACCEPT at that HEAD with no fold in between. Gates re-verified at this HEAD: `node scripts/gate-doc-integrity.mjs --quiet` exit 0, TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=305 PLACEHOLDER=1 UNDATED=1, zero findings naming TKT-404a; a foreign `[L2/C13]` REGRESSION for TKT-316ab at README:586 (its index row still read `done` while the ticket header flipped to `in-progress`) was observed during the loop, is attributed to that lane's uncommitted reopen, and is NOT repaired here — it was not present in the final run and names no TKT-404 file. `node scripts/gate-ticket-uniqueness.mjs` PASS (673 files, 395 unique numeric IDs, 0 duplicates); `node scripts/gate-ticket-required-sections.mjs` PASS (REGRESSION=0). This flip is the standing auto-promotion act: the child header and its README index row flip in the same commit as this record, with NO separate dispatch instruction — dispatch remains the user's explicit ruling at this HEAD. AC1–AC12 stay UNTICKED: promotion is not close, and AC9 stays RED by design until `security` files the ACCEPT verdict in `## Audit`. The parent's stale Risks count line (expects 0, prints 1 — actually 2 after cut commit `3579b9a1` plus `ae9156e7`) and the child findings surfaced by the parent's pre-flight (404e AC2 rp-shape mismatch; 404g AC5 PRF-salt grep colliding with 404c's allowed column; 404g AC10 git-log count now 2) are named follow-ups for those other lanes and are NOT repaired by this child. | **Promote on one half only** (rejected: both halves must ACCEPT at one HEAD); **tick the ACs at promotion** (rejected: AC boxes are close bars and AC9 has no filed verdict yet); **dispatch without the pre-flight** (rejected: a draft must clear the dual review loop before any lane is dispatched). |
| 2026-11-25 | Correct the `Agents (lifecycle)` roster to name the owning lanes for every lifecycle stage up front, with `(pending)` on stages not yet run. | At cut the roster read `project-manager (author/cutter); implementers (pending); testing (pending); QA (pending); closer (pending)` — a generic placeholder naming no owning lane, which is a cut-time defect. The replacement names the actual owning lane for each stage and matches this ticket's declared scope and lane plus the house precedent at `TKT-207w:10`, `TKT-316f:10`, `TKT-316k:10` and `TEMPLATE.md:15-31`. `architect` is not named because it is the ADR authoring lane (user ruling 2026-11-25); this child authors no ADR and its decision record is owned by the ticket lane. Only the placeholder roster text changed; no Status, AC box, index, scope or other header field was touched. | Leave the generic placeholders (rejected: no pre-commit ownership — the roster names no lane); fill the roster only after the work lands (rejected: the roster is the forward ownership record, not a retrospective log); rename roles that already happened (rejected: none did — only the placeholder text changed). |
| 2026-11-25 | Correct the `Responsible agent` dispatch pointer to `backend-lead` — the lead/closer accountable for the next action. | At cut the field read `architect`, the ADR authoring lane, naming no ticket-lane owner of the next action; the user ruling 2026-11-25 makes it the dispatch pointer to the implementing lane or the lead. This child is design-only: the in-ticket decision record is authored by the ticket lane, `security` owns the verdict, and `backend-lead` is the lead/closer who owns the next action at dispatch — not `architect`, not project-manager. `architect` is excluded because it authors ADRs, not tickets. | Leave the ADR-lane pointer (rejected: names no ticket-lane owner of the next action); leave a PM pointer (rejected: names no owner of the next action); name `architect` (rejected: ADR-only DRI, not a ticket lane). |
| 2026-11-26 | Add a `Depends on` header naming this ticket's consumed interfaces and wave start gates. | The family recorded dependencies only in the parent wave map and each child's `Interface boundaries (consumed)`; a stale handoff such as TKT-404f consuming TKT-404a's `pinned parameters` that were never pinned was therefore invisible to a header-level planner. The header is additive documentation only, with no AC, Status, scope, sibling or ADR byte changed, and makes the dependency greppable. | **Omit it** (rejected: dependencies stay invisible in the field a planner checks). **Rewrite the wave map or Interface boundaries** (rejected: those are accurate; the defect is a missing summary, not wrong substance). **Add a `Blocks` header too** (rejected: the parent wave map already owns forward sequencing; a second forward index would drift). |

## Acceptance criteria

- [x] **AC1 — The fail-closed PRF-arm pin is recorded. (R1)**
      Pass bar: `grep -Fq 'Pin: fail-closed-disabled PRF arm' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0.
- [x] **AC2 — The ADR-026 residual is named. (R1)**
      Pass bar: `grep -Fq 'ADR-026 R5b' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0.
- [x] **AC3 — No PRF-based unlock is in force. (R2)**
      Pass bar: `grep -Fq 'no PRF-based key unlock in force' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0.
- [x] **AC4 — The sole unlock route is named. (R2)**
      Pass bar: `grep -Fq 'explicit OPAQUE fallback' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0.
- [x] **AC5 — The TKT-404f start gate is recorded. (R4)**
      Pass bar: `grep -Fq 'gates TKT-404f' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0.
- [x] **AC6 — Accepted ADR-017a is cited. (R6)**
      Pass bar: `grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0.
- [x] **AC7 — All six sibling slices are named. (R6)**
      Pass bar: `test "$(grep -oE 'TKT-404[b-g]' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md | sort -u | wc -l)" -eq 6` → exit 0. (Distinct IDs, not matching lines.)
- [x] **AC8 — No ADR-017 §6 OPEN value is decided. (R4)**
      Pass bar: `grep -Fq 'decides no ADR-017 §6 OPEN value' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0.
- [x] **AC9 — The security design verdict is filed. (R5)**
      Pass bar: `f=docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md; grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| security \|.*ACCEPT( —|,| grade )' "$f" && ! grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| security \|.*REQUESTED-CHANGES' "$f" && grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| security \|.*grade [A-F+−]+' "$f"` → exit 0 only on a filed ACCEPT with a grade; exit 1 at cut (no ACCEPT row). This is a close bar: the reviewer files it; no ACCEPT is claimed in the ticket before that filing. The polarity-safe, grade-bearing compound supersedes the old bare `ACCEPT` grep — see the Decision log tightening row.
- [x] **AC10 — The child touches only its own file. (R3)**
      Pass bar: `test "$(grep -cE '^\| docs/' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md)" -eq 1` → exit 0. (One Files-touched row: this ticket. No ADR, design doc or `apps/` artifact.)
- [x] **AC11 — The parent is named open in the lineage. (R6)**
      Pass bar: `grep -qF -- '- **Status:** open' docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md` → exit 0. GREEN at cut (parent promoted under `57ec77697`, README index row mirrored), but the box stays unticked until close per the AC-tick-at-close rule. Cites R6.
- [x] **AC12 — The TKT-404f handoff is recorded, not enforced. (R4)**
      Pass bar: `f=docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md; grep -qF 'named handoff' "$f" && grep -qF 'gates TKT-404f' "$f" && grep -qF 'does not enforce' "$f"` → exit 0. GREEN at cut: the handoff token and the parent-ownership disclaimer are both present in the body. The box stays unticked until close.

## Verification

Cut-time pass bars executed at pass-1 cure HEAD `3be886eb` (all 12 bars, AC1–AC12, were executed at that HEAD). AC1–AC10 and AC12 read this ticket's own text; AC11 reads the parent header. `grep -q*` and `test` emit no stdout, so each `OUTPUT:` is empty and the exit code is the assertion. AC11 is GREEN at cut but stays unticked until close, like every AC; AC9 is RED at cut because `security` has filed no verdict (TKT-390 precedent for reviewer-gated verdicts).

```
=== AC1 ===
CMD: grep -Fq 'Pin: fail-closed-disabled PRF arm' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md
EXIT: 0
OUTPUT: <empty>
=== AC2 ===
CMD: grep -Fq 'ADR-026 R5b' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md
EXIT: 0
OUTPUT: <empty>
=== AC3 ===
CMD: grep -Fq 'no PRF-based key unlock in force' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md
EXIT: 0
OUTPUT: <empty>
=== AC4 ===
CMD: grep -Fq 'explicit OPAQUE fallback' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md
EXIT: 0
OUTPUT: <empty>
=== AC5 ===
CMD: grep -Fq 'gates TKT-404f' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md
EXIT: 0
OUTPUT: <empty>
=== AC6 ===
CMD: grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md
EXIT: 0
OUTPUT: <empty>
=== AC7 ===
CMD: test "$(grep -oE 'TKT-404[b-g]' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md | sort -u | wc -l)" -eq 6
EXIT: 0
OUTPUT: <empty>
=== AC8 ===
CMD: grep -Fq 'decides no ADR-017 §6 OPEN value' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md
EXIT: 0
OUTPUT: <empty>
=== AC9 ===
CMD: f=docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md; grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| security \|.*ACCEPT( —|,| grade )' "$f" && ! grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| security \|.*REQUESTED-CHANGES' "$f" && grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| security \|.*grade [A-F+−]+' "$f"
EXIT: 1
OUTPUT: <empty>
=== AC10 ===
CMD: test "$(grep -cE '^\| docs/' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md)" -eq 1
EXIT: 0
OUTPUT: <empty>
=== AC11 ===
CMD: grep -qF -- '- **Status:** open' docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md
EXIT: 0
OUTPUT: <empty>
=== AC12 ===
CMD: f=docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md; grep -qF 'named handoff' "$f" && grep -qF 'gates TKT-404f' "$f" && grep -qF 'does not enforce' "$f"
EXIT: 0
OUTPUT: <empty>
```

AC9 non-vacuity: the same compound with `f=` pointed at three synthetic fixture files created in the harness scratch area outside the repo. Each synthetic row is prefixed `ROW:` here so the pasted text itself cannot satisfy the anchored grep.

```
=== ACCEPT with grade → must be GREEN ===
ROW: | 2026-11-26 | security | Design-review verdict | ACCEPT grade A+ — reasoning recorded |
EXIT: 0
OUTPUT: <empty>
=== REQUESTED-CHANGES mentioning ACCEPT → must be RED (polarity guard) ===
ROW: | 2026-11-26 | security | Design-review verdict | REQUESTED-CHANGES — cannot ACCEPT, blockers named |
EXIT: 1
OUTPUT: <empty>
=== "No ACCEPT is claimed here" → must be RED ===
ROW: | 2026-11-26 | security | Design-review verdict | No ACCEPT is claimed here |
EXIT: 1
OUTPUT: <empty>
```

Read-only gates run at the same HEAD: `node scripts/gate-doc-integrity.mjs --quiet` → exit 0, `TOTALS REGRESSION=0`, zero findings naming TKT-404a; `node scripts/gate-ticket-uniqueness.mjs` → exit 0, `PASS — 673 ticket files, 395 unique numeric IDs, 0 duplicates`; `node scripts/gate-ticket-required-sections.mjs` → exit 0, `TOTALS REGRESSION=0`; `node scripts/gate-ticket-scope-clarity.mjs` → exit 1 with one REGRESSION naming TKT-353 (a foreign lane's uncommitted file), zero findings naming TKT-404a. Decision log: the three pre-existing rows are byte-identical to HEAD; three dated rows appended; all rows uniform at 4 escape-aware cells with no blank line splitting the table.

No runtime command applies to a decision-only artifact; no cluster, venue or service was contacted.

### Close-time re-run (2026-11-26)

All 12 pass bars re-run verbatim from `## Acceptance criteria` at pre-close HEAD `e7a75dde57959dd90698acbbeb54ad2a4297cea5` and again after the status flip and AC ticks; every bar exits 0. `grep -q`/`test` emit no stdout, so OUTPUT is empty for each.

- AC1 → `grep -Fq 'Pin: fail-closed-disabled PRF arm' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → EXIT 0
- AC2 → `grep -Fq 'ADR-026 R5b' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → EXIT 0
- AC3 → `grep -Fq 'no PRF-based key unlock in force' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → EXIT 0
- AC4 → `grep -Fq 'explicit OPAQUE fallback' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → EXIT 0
- AC5 → `grep -Fq 'gates TKT-404f' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → EXIT 0
- AC6 → `grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → EXIT 0
- AC7 → `test "$(grep -oE 'TKT-404[b-g]' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md | sort -u | wc -l)" -eq 6` → EXIT 0
- AC8 → `grep -Fq 'decides no ADR-017 §6 OPEN value' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → EXIT 0
- AC9 → `f=docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md; grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| security \|.*ACCEPT( —|,| grade )' "$f" && ! grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| security \|.*REQUESTED-CHANGES' "$f" && grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| security \|.*grade [A-F+−]+' "$f"` → EXIT 0
- AC10 → `test "$(grep -cE '^\| docs/' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md)" -eq 1` → EXIT 0
- AC11 → `grep -qF -- '- **Status:** open' docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md` → EXIT 0
- AC12 → `f=docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md; grep -qF 'named handoff' "$f" && grep -qF 'gates TKT-404f' "$f" && grep -qF 'does not enforce' "$f"` → EXIT 0

GATES: security design verdict ACCEPT grade A+ (`9c5a556ddcf4b53c30b98503b9898af534c4620a`, filed exit 0); docs-class QA code review grade A (`1bb9f5de5227c040f5a21ca1813173f135faacb9`, filed exit 0); final read-only doc-integrity (`e7a75dde57959dd90698acbbeb54ad2a4297cea5`, `node scripts/gate-doc-integrity.mjs --quiet` exit 0, `REGRESSION=0`, `HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`, zero findings naming TKT-404a, L8 row matching). Close-time re-runs: `node scripts/gate-doc-integrity.mjs --quiet` exit 0 `REGRESSION=0`; `node scripts/gate-done-ac-ticked.mjs` exit 0 `REGRESSION=0`; `node scripts/gate-audit-placeholder.mjs` exit 0 `REGRESSION=0`; `node scripts/gate-ticket-uniqueness.mjs` exit 0 (`676 ticket files, 395 unique numeric IDs, 0 duplicates`); `node scripts/gate-session-stamp-order.mjs` exit 0 and `node scripts/gate-session-stamp-future.mjs` exit 0 (`AHEAD=0`). No cluster, venue or service contacted.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-25 | security | Design-review verdict (pending) | Not filed at cut. The reviewer files its approval verdict with grade and reasoning, or a rejection with named blockers, before this child closes. |
| 2026-11-25 | project-manager (author/cutter) | Cut placeholder — remaining QA gates owed, not run | `Status: draft`; no verdict at cut. At close: the recorded security ACCEPT, team-lead code review `A` or `A+`, read-only doc-integrity gate, then lead close verdict with full commit SHAs. |
| 2026-11-26 | security | Design-review verdict | ACCEPT — grade A+ — Zero blocking findings. ADR-017a:62 explicitly leaves the PRF-evaluation parameters as an unpinned ADR-026 residual, and ADR-026 R5b records that the repo carries no WebAuthn `hmac-secret` evaluation construction, so neither eval-input encoding nor result size can be pinned from repo evidence; cutting bytes from the non-binding `key-hierarchy-auth.md:90` sketch would fabricate values the accepted record says are unavailable. Fail-closed-disabled is therefore the only evidence-honest resolution: `no PRF-based key unlock in force`, the `explicit OPAQUE fallback` under the same tenant-scoped `sub` is the sole unlock route, and ADR-017a D2-D3 stay intact (no software-emulated salt, no server-known or server-stored PRF output, no excluded factor, no `sub` fork, no re-encryption). This decision `decides no ADR-017 §6 OPEN value` — TKT-242 retains attestation expectations, UV posture values and fallback and linking — and `gates TKT-404f` is correctly recorded as a named handoff whose dispatch condition the parent owns, not a gate this child enforces. Every R1-R5 constraint checks against the recorded decision row and its two superseding rows; no ADR, sibling, code or OPEN value is claimed. A+ because each criterion is met with cited evidence and the disabled state is reversible by a later security-accepted pin without rewriting an accepted ADR. |
| 2026-11-26 | backend-lead | Code review (QA stage; docs class) — grade A | Grade A — floor met, seven criteria graded on the delivered artifact at `9c5a556dd` (security verdict) with the cut/promotion history beneath it; `A` not `A+` per the TKT-390:187 docs-class precedent. **A Quality** — template spine intact (`:1` structure comment, `:83` AC block, `:186-192` Audit table); the security verdict appended at `:192` matches the sibling-row format at TKT-390:187, 4 escape-aware cells, no debug leftovers and no code/lint/type surface. **B Pragmatic** — smallest change meeting the Goal (`:18`): the security slice is one Audit row (commit `9c5a556dd`, `Refs: TKT-404a`); no drive-by — Status, all AC boxes, Decision log, README, parent TKT-404, six siblings, ADR-017a/ADR-026 and `apps/` are byte-unchanged; AC10 exit 0 with exactly one Files-touched row at `:198`. **C Secure** — fail-closed posture recorded at `:72` and independently accepted at `:192`: `no PRF-based key unlock in force`, sole route `explicit OPAQUE fallback` under the same tenant-scoped `sub`, no software-emulated salt, no server-known or server-stored PRF output, no excluded factor, no `sub` fork, no re-encryption; no secret or credential anywhere in the file; no authz or tenant-isolation bypass; reviewer is not the verdict author. **D Production-grade** — N/A-by-design, recorded reasoning not a grade-down: this is a decision-only artifact (`:24` R3, `:184` no runtime command applies, R3/Verification line 184); there is no running mode, seam, datastore or infra to boot or exercise, so the two-mode parity and fail-closed-against-prod bars have no carrier. **E Testability** — all 12 AC bars re-run verbatim from `:85-108`: AC1–AC8, AC10–AC12 exit 0 with empty stdout, AC9 now exit 0 after the filing (was exit 1 at cut, `:149`); AC9's grade-bearing polarity compound at `:102` requires an ACCEPT row followed by em-dash/comma/`grade `, forbids any security row carrying REQUESTED-CHANGES, and requires `grade A-F+−`; non-vacuity is proved by the three synthetic fixtures at `:169/:173/:177` with exits 0/1/1 — deterministic, infra-free, negative paths covered. **F Goal & Scope conformance** — every in-scope item delivered and verified (`:37-40`): one resolved decision at `:72`, one security verdict at `:192`, runnable grep bars at `:83-108`; no stub, no out-of-scope file (AC10 exit 0), no contract drift; no OPEN value decided (AC8 exit 0), handoff recorded not enforced (AC12 exit 0). **G Hygiene & currency** — `node scripts/gate-doc-integrity.mjs --quiet` exit 0, `TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1`; full-output grep for `TKT-404a` returned 0 lines; `node scripts/gate-ticket-uniqueness.mjs` exit 0 (`676 ticket files, 395 unique numeric IDs, 0 duplicates`); `node scripts/gate-ticket-required-sections.mjs` exit 0 (`REGRESSION=0`); Audit block `:188-192` re-checked post-review: 5 contiguous rows, every row 5 unescaped pipes / 4 escape-aware cells, no blank-line split; no code path touched, therefore zero deprecated API and zero compiler/lint findings in scope. **Reviewer independence** — filed by `backend-lead`, who did not author the decision record (`project-manager`) or the verdict (`security`) and wrote no code in this slice; author is never the acceptor. **L8 conjuncts** — owner `backend-lead` matches the required `-lead` owner, the literal `Code review` token is present in column 3, and the literal `grade A` token is present (not `A−` or `A-`), satisfying the three tokens `gate-doc-integrity.mjs` L8 requires at close. This review row is not a close verdict: AC boxes stay unticked, `Status` stays `open`, no close SHAs are filed here. |
| 2026-11-26 | devops-qa | Doc-integrity gate (FINAL, read-only): `node scripts/gate-doc-integrity.mjs` | exit 0; TOTALS REGRESSION=0 HISTORICAL-DISCLOSED=308 PLACEHOLDER=1 UNDATED=1; VERDICT: PASS — no REGRESSION-class finding. Historical findings are reported only; nothing under docs/ was modified. L8 precondition confirmed: the `## Audit` already carries a `backend-lead` row (commit `1bb9f5de5`) with `Code review` and `grade A` (owner `-lead`), so the later close has its required code-review row; zero REGRESSION findings name TKT-404a in either the full or `--quiet` run. This is the final read-only gate only: AC boxes stay unticked and `Status` stays `open` for the `backend-lead` close verdict. |
| 2026-11-26 | backend-lead | Close verdict — TKT-404a `done`; five commits all carry `Refs: TKT-404a` | ACs 12/12 ticked; all 12 bars re-run exit 0 at `e7a75dde5` (pre-close HEAD) and again after the status flip and ticks; Status `open → done` with README index + parent map mirrored in this same commit; security ACCEPT grade A+ (`9c5a556dd`), docs-class code review grade A (`1bb9f5de5`), final read-only doc-integrity PASS exit 0 REGRESSION=0 (`e7a75dde5`); no code, ADR or sibling artifact; TKT-242 still gates the three OPEN values; TKT-404f consumes the named handoff. Mirroring reasoning: the house rule requires the README index row and any family map row with a status cell to flip in the same commit as every `Status` flip, and the parent's Plan step 5 asks each closing lane to append its handoff line; only those two cells changed in those two files. Commit-footnote: the `five commits` phrase names the five primary gates (cut, promotion, security verdict, code review, final doc-integrity); `git log --grep='Refs: TKT-404a'` returns nine landing commits in total, every one carrying the footer. |

## Files touched (TKT-404a)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md | 2026-11-25 | TBD (cut commit) |

## Risks / open questions

- A later security-owned pin could supply a cited WebAuthn eval construction and re-enable the PRF arm; that is a new accepted decision with its own review loop, not an in-place edit of ADR-026 R5b or of this row (decision logs are append-only).
- The disabled arm removes the PRF key-unlock route from this family. TKT-404f must not present a PRF unlock affordance until that pin lands; 404b's frozen mockups must match.
- ADR-017 §6's three OPEN values remain gated on TKT-242; this child's resolution must not be read as clearing that gate.
- TKT-404f's named handoff is recorded here; the parent's wave plan sequences dispatch (404b and 404d `done`) and remains the authority for start order — this child records the handoff, it does not enforce it.
