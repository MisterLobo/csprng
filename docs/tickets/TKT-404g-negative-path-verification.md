<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Negative-path verification suite for the PRF-salt ruling

- **Type:** feature
- **Priority:** P3
- **Tags:** security, backend
- **Status:** draft
- **Responsible agent:** backend-dev
- **Agents (lifecycle):** project-manager (author/cutter); backend-dev (implementer — hermetic evidence harness, pending); backend-testing (testing — suite execution, pending); backend-qa (QA, pending); backend-lead (QA code review + closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-25
- **Linked sessions:** `docs/sessions/2026-11-25.md`
- **Depends on:** TKT-404e and TKT-404f (scoped specs and fakes this lane runs), TKT-404c and TKT-404d (field and wire surfaces used by static greps), ADR-017a (accepted); START gated on TKT-404e and TKT-404f landing per parent Plan step 5.
- **Parent ticket:** `docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md` (TKT-404, draft)
- **ADR:** `docs/adr/ADR-017a-passkey-prf-salt-policy.md` (accepted 2026-11-23)

## Goal

**Test-ownership subticket:** this child RUNS and owns the negative-path suite and its evidence; the parent DRI checks the corresponding box. It proves all four ADR-017a Consequences cases plus the generic-error posture with exact, agent-runnable commands and pasted evidence — no production code and no manual or eyeball check.

## Requirements

- **R1 — Four consequence cases plus generic errors, each exit-coded.** The run MUST prove: (a) a `non-PRF-salt` passkey authenticates and unlocks via OPAQUE; (b) a roam changes no `sub` and re-encrypts nothing; (c) an absent salt admits no excluded factor (TOTP, email OTP, SMS, push approval); (d) no PRF output is persisted server-side; and (e) an enrollment probe failure yields generic errors only. Each case has one exact command with an expected exit code and printed value. Pin: ADR-017a Consequences:60, D2, D3. `Supersedes: none`
- **R2 — No feature code in this lane.** This ticket MUST NOT add or modify production code, fields, wire shapes or tests owned by another child; it consumes the surfaces built by 404c–404f and owns only the run and evidence. Pin: template subticket-execution rule (execution subticket, acceptance parent). `Supersedes: none`
- **R3 — Evidence is pasted and paths are asserted.** Every command output MUST be captured to a named path under `tmp/tkt-404g/`, the log files MUST be non-empty, and the summaries MUST be pasted into `## Verification` and `## Audit`. Pin: ADR-017a Consequences:60 enforcement surfaces. `Supersedes: none`
- **R4 — Hermetic venue discipline.** All bars MUST run without live infrastructure: web cases use the fakes in the 404e/404f specs; Go cases use the fake clock and in-memory store in `apps/core/internal/authz/sudo_test.go`. No database role, port 5432/15432 venue, service, port-forward or credential is created or contacted. `Supersedes: none`
- **R5 — Parent DRI owns the acceptance box.** This child's close proves the run; the parent's own end-to-end box remains the DRI's to check. No child AC may be satisfied by opening another ticket. `Supersedes: none`

## Background / context

Parent **TKT-404** (`docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md`, **draft**) implements accepted **ADR-017a** (`docs/adr/ADR-017a-passkey-prf-salt-policy.md`, **accepted 2026-11-23**). This is child **404g**, the test-ownership and evidence lane. Siblings are being cut in parallel and are cited by path here, never created or edited by this ticket: **TKT-404a** — PRF-eval pin, `docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md`; **TKT-404b** — frozen mockups, `docs/tickets/TKT-404b-passkey-uiux-design-mockups.md`; **TKT-404c** — capability metadata model, `docs/tickets/TKT-404c-credential-capability-metadata-model.md`; **TKT-404d** — transport contract, `docs/tickets/TKT-404d-capability-transport-contract.md`; **TKT-404e** — enrollment probe, `docs/tickets/TKT-404e-webauthn-enrollment-probe.md` (five specs); **TKT-404f** — login assertion and unlock branch, `docs/tickets/TKT-404f-webauthn-login-unlock-branch.md` (six specs).

ADR-017a `Consequences:60` names exactly four negative cases: a `non-PRF-salt` passkey authenticating and unlocking via OPAQUE; a roam changing no `sub` and re-encrypting nothing; an absent salt downgrading to no excluded factor; and no PRF output persisted server-side. The ADR also requires enrollment probe failure to surface only generic errors (`ADR-017a:35`). This ticket turns each into a scoped command with a measured printed value.

Command shape verified before cutting: `NX_CLOUD=false npx nx show projects --json` exits 0 and lists `@csprng/web`; Jest 30 uses `--testPathPatterns` and `-t` (test-name pattern), emits the summary on stderr and Nx injects ANSI color, so every output bar captures both streams with `2>&1`, tees a log and strips color with `sed 's/\x1b\[[0-9;]*m//g'`. Jest pads summary columns: the expected literal is `Tests:       1 passed, 5 skipped, 6 total`, not an unpadded form. `apps/core/internal/authz/sudo_test.go:25-263` already provides hermetic tests with fake clocks and in-memory stores (`TestSudoCeremonyArms`, `TestSudoRecordShapeAndBinding`, the `TestSudo*` family). Logs go under `tmp/tkt-404g/`, never under `docs/`.

## Scope

- In scope:
  - Running the 404e and 404f scoped suites with `-t` filters, plus the hermetic Go `TestSudo*` family and static greps for excluded factors and server-side PRF material.
  - Named evidence logs under `tmp/tkt-404g/` and pasted summaries in this ticket's `## Verification` / `## Audit`.
- Out of scope / non-goals:
  - No production code, no new implementation, no new spec file, no change to any 404c–404f surface.
  - No schema, migration, transport or server change; no live venue, service, port-forward or credential.
  - No decision on ADR-017 §6's OPEN values (still TKT-242-gated), no review verdict and no parent close: the parent DRI checks the acceptance box.
  - No parent ticket, README, ADR, design doc or session-log edit.

**Interface boundaries (consumed):**

- **TKT-404e (enrollment)** — owns the module and five specs; this ticket runs them and pastes evidence, never edits them.
- **TKT-404f (login branch)** — owns the module and six specs; this ticket runs them and pastes evidence, never edits them.
- **TKT-404c (field) / TKT-404d (wire)** — own the field and transport; this ticket reads no wire value and asserts only the absence of server-side PRF output via static grep.
- **`apps/core/internal/authz/sudo_test.go`** — owns the hermetic Go tests and their fakes; this ticket invokes them, never modifies them.
- **TKT-404 (parent)** — owns the end-to-end acceptance box; this child's run is the QA evidence the parent cites.

## Implementation details

Committed commands, log paths and expected printed values (no discretion at run time):

- Let `WEBRUN` be `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-login'` and `ENROLLRUN` the same with `--testPathPatterns='src/lib/auth/passkey-enroll'`.
- Every web bar is executed as `bash -o pipefail -c "<RUN> <filter> 2>&1 | tee tmp/tkt-404g/<log>.log | sed 's/\x1b\[[0-9;]*m//g' | grep -cE '<literal>'"`, so the printed count is the bar and a failed run cannot be averaged away by a later pipe stage.
- Case (a): `WEBRUN -t 'LOGIN_OPAQUE_BRANCH'` → `Tests:       1 passed, 5 skipped, 6 total`; log `tmp/tkt-404g/opaque-unlock.log`.
- Case (b): `WEBRUN -t 'LOGIN_SAME_ROOTKEK|LOGIN_NO_SUB_FORK'` → `Tests:       2 passed, 4 skipped, 6 total`; log `tmp/tkt-404g/roam-no-fork.log`.
- Case (c): `rg -ni 'totp|email.?otp|sms|push.?approv' apps/web/src/lib/auth/passkey-login.ts apps/web/src/lib/auth/passkey-enroll.ts | wc -l` → `0`, plus `(cd apps/core && go test ./internal/authz -run '^TestSudoCeremonyArms$' -count=1)` → exit 0 (only the two admitted arms); log `tmp/tkt-404g/no-excluded-factor.log`.
- Case (d): `rg -ni 'prf.?salt|prf_output|prf.?result' apps/core/internal/models apps/core/migrations | wc -l` → `0`, plus `(cd apps/core && go test ./internal/authz -run '^TestSudoRecordShapeAndBinding$' -count=1)` → exit 0; log `tmp/tkt-404g/no-server-prf.log`.
- Case (e): `ENROLLRUN -t 'ENROLL_GENERIC_ERROR'` → `Tests:       1 passed, 4 skipped, 5 total`; log `tmp/tkt-404g/enroll-generic.log`.
- Full scoped green: `WEBRUN` (no `-t`) → `Tests:      11 passed, 11 total`; log `tmp/tkt-404g/full-web-scope.log`. Go family: `(cd apps/core && go test ./internal/authz -run '^TestSudo' -count=1)` → exit 0; log `tmp/tkt-404g/full-go-scope.log`.
- No-feature-code bar: `git log --format='%H' --grep='^Refs: TKT-404g$' HEAD | wc -l` → `0` (this lane produces no implementation commit).
- `tmp/tkt-404g/` is an untracked scratch directory; logs are pasted into the ticket and never committed.

Boundary statement: the fakes inside the 404e/404f specs are their owners' work; this lane only invokes and records them. No local replacement fake is written here.

- Composed-evidence carrier for parent TKT-404 AC8: this child owns exactly five composed tokens, `COMPOSED_NON_PRF_UNLOCK_VIA_OPAQUE`, `COMPOSED_ROAM_NO_SUB_FORK_NO_REENCRYPT`, `COMPOSED_NO_EXCLUDED_FACTOR`, `COMPOSED_NO_SERVER_PRF_OUTPUT` and `COMPOSED_PROBE_FAILURE_GENERIC_ERRORS`, one per case bar in R1. When AC1–AC11 are green, this lane appends all five literals to `tmp/tkt-404g/composed-evidence.txt` and pastes them, the exact grep loop and its exit into this ticket's `## Verification` (new AC12). The evidence file is absent at cut and this pre-flight does not create it; the tokens are therefore not present in `## Verification` at draft (RED by design). The carrier stays hermetic: no venue, port, credential, browser or Playwright run is involved, and the parent DRI still owns the acceptance box (R5).

## Plan

1. Cut this ticket and cite parent/sibling paths; write no code and run no bar at cut.
2. After 404c–404f land their surfaces, run the five case bars and the two full-scope bars verbatim, teeing the named logs under `tmp/tkt-404g/`.
3. Paste every summary into `## Verification` and file the gate rows in `## Audit`; run the no-feature-code and log-existence bars.
4. If any case is red, report the exact command and output to the owning sibling lane and leave the AC unticked; do not repair production code here.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. This is a test-execution slice with no production diff: the scoped web/Go bars above are the test gate, and the team-lead review grades the evidence record, never a nonexistent code change.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit. The parent DRI checks the parent's own end-to-end box separately.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | Make this a test-ownership subticket rather than adding negative tests to 404e/404f. | The template's subticket-execution rule requires one file to run and another to accept; letting the implementers run their own negative proof would make them referee their own work. | Tests inside the build tickets (rejected: implementer would own the run); a single parent-owned run (rejected: parent DRI keeps acceptance, not execution). |
| 2026-11-25 | Use `-t` filters on the already-landed specs instead of writing a new suite. | The four cases and the generic-error posture already have marker-bearing tests in 404e/404f; filtering makes each case a single exit-coded outcome and keeps this lane free of production or test code. | New integration spec here (rejected: second owner of the same assertions); manual WebAuthn device run (rejected: not agent-verifiable and needs live hardware). |
| 2026-11-25 | Add static greps for absent server-side PRF material and excluded factors alongside the dynamic tests. | "No PRF output persisted server-side" and "no excluded factor admitted" are absence properties that a passing positive test cannot prove; a zero-count grep is the mechanical form of absence. | Eyeballing schema and code (rejected: no exit code, not reproducible). |
| 2026-11-25 | Keep all runs hermetic and logs under `tmp/tkt-404g/`. | The web specs use fakes and the Go suite uses a fake clock and in-memory store; any live venue would add collision risk and prove nothing extra. Logs under `docs/` would be committed artifacts. | Durable or scratch Postgres (rejected: unnecessary venue, and isolation tests against a superuser assert nothing). |
| 2026-11-25 | Verify Jest 30's padded summary form before writing the expected literals. | Earlier tickets record that Nx adds ANSI color and Jest pads `Tests:` columns, so an unpadded expected string would make a green run read as red. | Unpadded `Tests: 1 passed...` (rejected: mechanical false negative). |
| 2026-11-25 | Add AC12 and an Implementation-details carrier for the five `COMPOSED_*` tokens, written to `tmp/tkt-404g/composed-evidence.txt` and pasted into this child's `## Verification` at close. | Pre-flight pass 2 found that parent TKT-404 AC8 greps eight `COMPOSED_*` tokens from 404e/404f/404g `## Verification` but no child committed to producing them: this child could close all its ACs green with no token, leaving the parent's only end-to-end AC unsatisfiable. Making each case token an explicit close bar with a named evidence file gives the parent a real carrier while keeping the run hermetic under R4; existing rows are not rewritten. | **Add a `TKT-404h` Playwright child to mint the tokens** (rejected: expands the family without user authorization and contradicts R4's no-venue rule); **let the parent DRI supply the missing tokens** (rejected: the parent would play and referee its own proof, breaking R5 custody); **leave the tokens implicit in Implementation details** (rejected: parent AC8 reads only `## Verification`, so a mention elsewhere cannot satisfy it). |
| 2026-11-25 | Correct the `Agents (lifecycle)` roster to name the owning lanes for every lifecycle stage up front, with `(pending)` on stages not yet run. | At cut the roster read `project-manager (author/cutter); implementers (pending); testing (pending); QA (pending); closer (pending)` — a generic placeholder naming no owning lane, which is a cut-time defect. The replacement names the actual owning lane for each stage and matches this ticket's declared scope and lane plus the house precedent at `TKT-207w:10`, `TKT-316f:10`, `TKT-316k:10` and `TEMPLATE.md:15-31`. Only the placeholder roster text changed; no Status, AC box, index, scope or other header field was touched. | Leave the generic placeholders (rejected: no pre-commit ownership — the roster names no lane); fill the roster only after the work lands (rejected: the roster is the forward ownership record, not a retrospective log); rename roles that already happened (rejected: none did — only the placeholder text changed). |
| 2026-11-25 | Correct the `Responsible agent` dispatch pointer to `backend-dev` — the implementing lane accountable for the next action. | At cut the field was a generic `project-manager` pointer naming no owner of the next action; the user ruling 2026-11-25 makes it the dispatch pointer to the implementing lane or the lead, and this child's next action is the hermetic evidence harness owned by `backend-dev`. `architect` is excluded because it authors ADRs, not tickets. | Leave the PM pointer (rejected: names no owner of the next action); name `architect` (rejected: ADR-only DRI, not a ticket lane). |
| 2026-11-26 | Add a `Depends on` header naming this ticket's consumed interfaces and wave start gates. | The family recorded dependencies only in the parent wave map and each child's `Interface boundaries (consumed)`; a stale handoff such as TKT-404f consuming TKT-404a's `pinned parameters` that were never pinned was therefore invisible to a header-level planner. The header is additive documentation only, with no AC, Status, scope, sibling or ADR byte changed, and makes the dependency greppable. | **Omit it** (rejected: dependencies stay invisible in the field a planner checks). **Rewrite the wave map or Interface boundaries** (rejected: those are accurate; the defect is a missing summary, not wrong substance). **Add a `Blocks` header too** (rejected: the parent wave map already owns forward sequencing; a second forward index would drift). |

## Acceptance criteria

- [ ] **AC1 — A non-PRF-salt passkey authenticates and unlocks via OPAQUE. (R1, R3, R4)**
      Pass bar: `bash -o pipefail -c "NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-login' -t 'LOGIN_OPAQUE_BRANCH' 2>&1 | tee tmp/tkt-404g/opaque-unlock.log | sed 's/\x1b\[[0-9;]*m//g' | grep -cE 'Tests: +1 passed, 5 skipped, 6 total'"` PRINTS `1` and exits 0.
- [ ] **AC2 — A roam changes no sub and re-encrypts nothing. (R1, R3, R4)**
      Pass bar: `bash -o pipefail -c "NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-login' -t 'LOGIN_SAME_ROOTKEK|LOGIN_NO_SUB_FORK' 2>&1 | tee tmp/tkt-404g/roam-no-fork.log | sed 's/\x1b\[[0-9;]*m//g' | grep -cE 'Tests: +2 passed, 4 skipped, 6 total'"` PRINTS `1` and exits 0.
- [ ] **AC3 — An absent salt admits no excluded factor. (R1, R3, R4)**
      Pass bar: `rg -ni 'totp|email.?otp|sms|push.?approv' apps/web/src/lib/auth/passkey-login.ts apps/web/src/lib/auth/passkey-enroll.ts | wc -l` PRINTS `0`; evidence pasted into `tmp/tkt-404g/no-excluded-factor.log`.
- [ ] **AC4 — Only the two admitted step-up arms exist. (R1, R4)**
      Pass bar: `(cd apps/core && go test ./internal/authz -run '^TestSudoCeremonyArms$' -count=1)` exits 0; evidence pasted into `tmp/tkt-404g/no-excluded-factor.log`.
- [ ] **AC5 — No PRF output is persisted server-side. (R1, R3)**
      Pass bar: `rg -ni 'prf.?salt|prf_output|prf.?result' apps/core/internal/models apps/core/migrations | wc -l` PRINTS `0`; evidence pasted into `tmp/tkt-404g/no-server-prf.log`.
- [ ] **AC6 — The sudo record shape carries no PRF output. (R1, R4)**
      Pass bar: `(cd apps/core && go test ./internal/authz -run '^TestSudoRecordShapeAndBinding$' -count=1)` exits 0; evidence pasted into `tmp/tkt-404g/no-server-prf.log`.
- [ ] **AC7 — An enrollment probe failure yields generic errors only. (R1, R3, R4)**
      Pass bar: `bash -o pipefail -c "NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-enroll' -t 'ENROLL_GENERIC_ERROR' 2>&1 | tee tmp/tkt-404g/enroll-generic.log | sed 's/\x1b\[[0-9;]*m//g' | grep -cE 'Tests: +1 passed, 4 skipped, 5 total'"` PRINTS `1` and exits 0.
- [ ] **AC8 — The full scoped web suite is green. (R1, R4)**
      Pass bar: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/(passkey-enroll|passkey-login)' 2>&1 | tee tmp/tkt-404g/full-web-scope.log | sed 's/\x1b\[[0-9;]*m//g' | grep -cE 'Tests: +11 passed, 11 total'` PRINTS `1`; the run exits 0.
- [ ] **AC9 — The hermetic Go sudo family is green. (R1, R4)**
      Pass bar: `(cd apps/core && go test ./internal/authz -run '^TestSudo' -count=1) 2>&1 | tee tmp/tkt-404g/full-go-scope.log` exits 0.
- [ ] **AC10 — This lane adds no implementation commit. (R2)**
      Pass bar: `git log --format='%H' --grep='^Refs: TKT-404g$' HEAD | wc -l` PRINTS `0`.
- [ ] **AC11 — Every named evidence log is non-empty. (R3)**
      Pass bar: `test -s tmp/tkt-404g/opaque-unlock.log && test -s tmp/tkt-404g/roam-no-fork.log && test -s tmp/tkt-404g/no-excluded-factor.log && test -s tmp/tkt-404g/no-server-prf.log && test -s tmp/tkt-404g/enroll-generic.log && test -s tmp/tkt-404g/full-web-scope.log && test -s tmp/tkt-404g/full-go-scope.log` exits 0.
- [ ] **AC12 — Composed evidence tokens pasted into `## Verification`. (R3, R4)**
      Pass bar: after AC1–AC11 are green, append the five literals `COMPOSED_NON_PRF_UNLOCK_VIA_OPAQUE`, `COMPOSED_ROAM_NO_SUB_FORK_NO_REENCRYPT`, `COMPOSED_NO_EXCLUDED_FACTOR`, `COMPOSED_NO_SERVER_PRF_OUTPUT` and `COMPOSED_PROBE_FAILURE_GENERIC_ERRORS` to `tmp/tkt-404g/composed-evidence.txt` and to this ticket's `## Verification`, then run `for t in COMPOSED_NON_PRF_UNLOCK_VIA_OPAQUE COMPOSED_ROAM_NO_SUB_FORK_NO_REENCRYPT COMPOSED_NO_EXCLUDED_FACTOR COMPOSED_NO_SERVER_PRF_OUTPUT COMPOSED_PROBE_FAILURE_GENERIC_ERRORS; do grep -Fq "$t" tmp/tkt-404g/composed-evidence.txt || exit 1; done; echo "ALL COMPOSED TOKENS PRESENT"` → exit 0 with stdout `ALL COMPOSED TOKENS PRESENT` (a missing token exits 1). This is the hermetic carrier for parent TKT-404 AC8; no venue, browser, credential or manual check is involved. At cut and during the pre-flight that adds this AC the evidence file is absent (the loop exits 1) — RED by design; this pre-flight does not create the file and no box is ticked.

## Verification

Evidence template (execute verbatim at close; paste each summary here and cite it in `## Audit`):

```
AC1  opaque-unlock.log       → exit 0, "Tests:       1 passed, 5 skipped, 6 total"
AC2  roam-no-fork.log        → exit 0, "Tests:       2 passed, 4 skipped, 6 total"
AC3  no-excluded-factor.log  → "0" excluded-factor matches
AC4  no-excluded-factor.log  → go test ^TestSudoCeremonyArms$ exit 0
AC5  no-server-prf.log       → "0" server-side PRF markers
AC6  no-server-prf.log       → go test ^TestSudoRecordShapeAndBinding$ exit 0
AC7  enroll-generic.log      → exit 0, "Tests:       1 passed, 4 skipped, 5 total"
AC8  full-web-scope.log      → exit 0, "Tests:      11 passed, 11 total"
AC9  full-go-scope.log       → exit 0, ^TestSudo family
AC10 git log --grep Refs: TKT-404g | wc -l → 0
AC11 seven log files under tmp/tkt-404g/ exist and are non-empty
```

No bar is run at cut. AC boxes stay unticked until the test-owner lane executes them at the post-landing HEAD and pastes the outputs above.

AC12's composed-evidence file `tmp/tkt-404g/composed-evidence.txt` is absent at cut (RED by design) and is not created by the pre-flight that filed AC12; the test-owner lane pastes its five tokens here at close with no venue, port or credential.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/(passkey-enroll\|passkey-login)'` + `(cd apps/core && go test ./internal/authz -run '^TestSudo' -count=1)` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` + `npx tsc --noEmit -p apps/web/tsconfig.json` | <exit 0, no new findings> |
| <YYYY-MM-DD> | <frontend-lead / backend-lead> | **Code review (QA stage) — grade <A\|A+>** | <evidence-record findings, each with its pasted log path> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done; parent DRI box remains with TKT-404> |

## Files touched (TKT-404g)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-404g-negative-path-verification.md | 2026-11-25 | — (cut commit; SHA filled by landing lane) |
| tmp/tkt-404g/*.log (expected evidence; untracked, never committed) | 2026-11-25 (expected) | — (not a commit) |
| tmp/tkt-404g/composed-evidence.txt (expected; written at close by the test-owner lane, untracked) | 2026-11-25 (expected) | — (not a commit; landing lane fills) |

## Risks / open questions

- This is an execution subticket: nothing can be run until 404c–404f land their surfaces. The bars are forward-gated by start order only; no sibling's close is conditioned on this child's future state.
- A red case is a finding for the owning sibling lane, not a defect to patch here; the AC stays unticked and the exact command/output is handed back.
- The static absence greps depend on current model and migration paths (`apps/core/internal/models`, `apps/core/migrations`); if a later lane renames them, this ticket's bar must be amended with a dated decision row, not silently broadened.
- The parent DRI still owns the composed end-to-end acceptance box; seven green children do not close TKT-404.
- No database venue, service or credential is used; the Go bars are hermetic by construction (`sudo_test.go` fake clock and in-memory store).
