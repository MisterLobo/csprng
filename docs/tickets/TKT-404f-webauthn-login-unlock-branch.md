<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: WebAuthn login assertion and the post-assertion key-unlock branch

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, security, crypto
- **Status:** draft
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer — login assertion + unlock branch, pending); security (QA static — key handling / no silent downgrade, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); frontend-lead (QA code review + closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-25
- **Linked sessions:** `docs/sessions/2026-11-25.md`
- **Depends on:** TKT-404a (PRF-evaluation parameters — currently fail-closed-disabled, so no eval construction is available), TKT-404c (capability model), TKT-404d (wire/accessor), TKT-404e (capability type), TKT-404b (frozen mockups), ADR-017a (accepted); START gated on TKT-404b and TKT-404d done per parent Plan step 4.
- **Parent ticket:** `docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md` (TKT-404, draft)
- **ADR:** `docs/adr/ADR-017a-passkey-prf-salt-policy.md` (accepted 2026-11-23)

## Goal

After a successful WebAuthn assertion, the Web client consults the capability recorded at enrollment and selects exactly one of two key-unlock routes: `passkey → salt → KEK → rootKEK` for a salt-capable passkey, or `OPAQUE proof → KEK → the same rootKEK` for a `non-PRF-salt` passkey. The two routes resolve to the same tenant-scoped `sub` and the same `rootKEK`; there is no `sub` fork, no re-enrollment and no re-encryption. The step-up uses the existing core `ArmPasskeyPRF` seam, and no ADR-017 §6 OPEN value is decided.

## Requirements

- **R1 — WebAuthn assertion with generic errors.** The first factor MUST be `navigator.credentials.get` against the same frozen `rpId`; every assertion failure MUST surface only the existing generic authentication error, with no factor, credential or capability hint. Pin: ADR-017 §6 passkey-first and generic errors. `Supersedes: none`
- **R2 — Capability consulted after assertion.** The unlock route MUST be chosen from the recorded PRF-salt capability read through TKT-404d's contract, after the assertion succeeds; `salt-capable` selects the PRF route and `non-PRF-salt` selects the explicit OPAQUE route. Pin: ADR-017a D2. `Supersedes: none`
- **R3 — One `sub`, one `rootKEK`, no re-encryption.** Both routes MUST terminate at byte-identical `rootKEK` material under the same tenant-scoped `sub`; a changed capability result or a roam to another device MUST change only the in-memory route — no `sub` fork, no re-enrollment, no key material change, no re-wrap of stored data. Pin: ADR-017a D2, ADR-026's wrap-not-derived `rootKEK`, ADR-025 §§1–2. `Supersedes: none`
- **R4 — Reuse the existing step-up authority.** The PRF route MUST reuse the core `ArmPasskeyPRF` step-up arm (`apps/core/internal/authz/sudo.go:123-199`, `StepUpPasskey`) and the OPAQUE arm the same file already defines; no new `SudoArm` value, grant shape or server authority may be minted. Pin: ADR-017 §6 step-up, `sudo.go:127-130`. `Supersedes: none`
- **R5 — No silent downgrade.** The route selection MUST NOT relax the factor class: no software-emulated salt, no server-known or server-stored PRF output, and no switch to TOTP, email OTP, SMS or push approval. Pin: ADR-017a D3. `Supersedes: none`
- **R6 — OPEN `fallback and linking` values stay open.** This ticket decides the *post-assertion key-unlock route* pinned by ADR-017a D2; it MUST NOT decide or encode fallback sequencing or authenticated-linking rule detail, which remain OPEN in ADR-017 §6 and are TKT-242-gated. Pin: ADR-017a D4/Deferred and ADR-017 §6 OPEN list. `Supersedes: none`
- **R7 — OPAQUE route reuses the existing ceremony.** The OPAQUE route MUST call the existing `finishOpaqueLogin`/`loginUnwrap` path with the same tenant context and export key as the PRF route's destination, never a second identity or alternate key derivation. Pin: ADR-026 passkey leg; `apps/web/src/lib/opaque-client.ts`, `apps/web/src/lib/crk/ceremony.ts`. `Supersedes: none`

## Background / context

Parent **TKT-404** (`docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md`, **draft**) cuts accepted **ADR-017a** (`docs/adr/ADR-017a-passkey-prf-salt-policy.md`, **accepted 2026-11-23**) into one-lane children. This is child **404f**, the login assertion and unlock-branch lane. Siblings are being cut in parallel and are cited by path here, never created or edited by this ticket: **TKT-404a** — PRF-evaluation parameters pin, `docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md`; **TKT-404b** — frozen UI/UX mockups, `docs/tickets/TKT-404b-passkey-uiux-design-mockups.md`; **TKT-404c** — credential capability metadata model, `docs/tickets/TKT-404c-credential-capability-metadata-model.md`; **TKT-404d** — capability transport contract, `docs/tickets/TKT-404d-capability-transport-contract.md`; **TKT-404e** — enrollment and probe, `docs/tickets/TKT-404e-webauthn-enrollment-probe.md` (owns `navigator.credentials.create`); **TKT-404g** — negative-path suite, `docs/tickets/TKT-404g-negative-path-verification.md` (owns the run and evidence).

**Critical scope distinction.** The route selected here is the *post-assertion key-unlock route* decided by **ADR-017a D2** and pictured in the non-binding spec at `docs/architecture/passkey-passwordless-auth.md:114-131,170-194`. It is **not** the OPEN ADR-017 §6 value named `fallback and linking` — that value covers fallback sequencing and authenticated-linking rule detail, has DRI `frontend-lead` and acceptor `security`, and is gated on TKT-242's recovery-kit flow review (`ADR-017a:74`, `ADR-017a:66-76`). This ticket names that boundary and decides none of it.

Verified seams: `apps/web/src/lib/opaque-client.ts` already exposes `startOpaqueLogin`/`finishOpaqueLogin` with the `Authentication failed.` generic error and the `exportKey` used by the login unwrap; `apps/web/src/app/auth/login/page.tsx:97-232` is the current OPAQUE-only flow and its protocol steps are not rewritten here; `apps/web/src/lib/crk/ceremony.ts` owns `loginUnwrap` and the R5a rootKEK wrapping step; `apps/core/internal/authz/sudo.go:123-199` owns both step-up arms, `StepUpOpaque` and `StepUpPasskey`, terminating at the same record shape and the same rootKEK re-obtain.

Nx project verified before cutting: `NX_CLOUD=false npx nx show projects --json` exits 0 and lists `@csprng/web`; Jest 30 uses `--testPathPatterns`, emits the summary on stderr and Nx adds ANSI color, so output bars use `2>&1` and `sed 's/\x1b\[[0-9;]*m//g'`.

## Scope

- In scope:
  - One new client module `apps/web/src/lib/auth/passkey-login.ts` implementing the assertion, capability lookup and two-route unlock selection.
  - One new spec `apps/web/src/lib/auth/passkey-login.spec.ts` with the six tests named in Implementation details.
  - The `passkey-prf` / `opaque-relogin` arm literals passed to the existing step-up seam.
- Out of scope / non-goals:
  - No enrollment ceremony or probe (TKT-404e), no field definition (TKT-404c) and no wire/transport or server change (TKT-404d).
  - No new step-up arm, grant type, schema, migration or server authority; `apps/core/internal/authz/sudo.go` is read, never edited.
  - No ADR-017 §6 `fallback and linking` sequencing or authenticated-linking rule detail; that stays TKT-242-gated. No `attestation expectations` or `UV posture values` decision.
  - No negative-suite execution (TKT-404g), no parent ticket, README, ADR, design doc or session-log edit.
  - At cut no `apps/` code is written; paths are expected landing paths only.

**Interface boundaries (consumed):**

- **TKT-404e (enrollment)** — owns `navigator.credentials.create` and the probe; this ticket owns `navigator.credentials.get` and the route after it. It never re-runs enrollment or changes the probe result.
- **TKT-404c (field)** — owns the credential field that carries the capability; this ticket only reads the value through 404d's accessor, never names or writes the field.
- **TKT-404d (transport/wire)** — owns the recorder/accessor and its wire contract; this ticket calls the accessor once after assertion and consumes the returned capability value. It adds no second transport.
- **TKT-404a (PRF-eval pin)** — owns the PRF evaluation parameters; this ticket's PRF route consumes those parameters and pins none of its own.
- **TKT-404g (negative suite)** — owns running and evidencing the five cases; this ticket supplies the surfaces the suite drives, not the run.
- **`apps/core/internal/authz/sudo.go:123-199`** — owns the two arms and the grant; this ticket selects an existing arm literal and never mints an authority.

## Implementation details

Committed names and shapes:

- New module `apps/web/src/lib/auth/passkey-login.ts`.
- `export type UnlockBranch = 'passkey-prf' | 'opaque-fallback';`
- `export interface PasskeyLoginInput { challenge: Uint8Array; rpId: string; tenantId: string; sub: string; }`
- `export interface LoginUnlockResult { sub: string; rootKEK: Uint8Array; branch: UnlockBranch; }`
- `export function selectUnlockBranch(capability: PrfSaltCapability): UnlockBranch` — `'salt-capable'` maps to `'passkey-prf'`, `'non-PRF-salt'` maps to `'opaque-fallback'`; the input type is imported from TKT-404e's module and no third branch exists.
- `export async function loginWithPasskey(input: PasskeyLoginInput): Promise<LoginUnlockResult>`:
  1. calls `navigator.credentials.get({ publicKey: { challenge: input.challenge, rpId: input.rpId, userVerification: 'required' } })`; a failure throws the one generic error `Authentication failed. Please check your credentials and try again.`;
  2. reads the recorded capability through TKT-404d's accessor `readPrfSaltCapability(credentialId)` (expected path `apps/web/src/lib/auth/passkey-capability.ts`);
  3. calls `selectUnlockBranch` and then `requestStepUp({ arm, sessionId, tenant: input.tenantId, sub: input.sub })`, where `arm` is exactly `'passkey-prf'` on the PRF route and must be `'opaque-relogin'` on the OPAQUE route — both are the literals already defined in `apps/core/internal/authz/sudo.go:127-130`;
  4. PRF route: evaluates the salt under TKT-404a's pinned parameters, derives KEK and re-obtains `rootKEK` via the existing `loginUnwrap` ceremony; OPAQUE route: runs `startOpaqueLogin`/`finishOpaqueLogin` and feeds the same `loginUnwrap` ceremony with the same `tenantId`/`sub` context. Both routes return the same `sub` from `input` and byte-identical `rootKEK` bytes.
- No wrap, re-wrap, re-enrollment or new identity call is made in either route; the only new server interaction is the existing step-up request with an existing arm value.
- New spec `apps/web/src/lib/auth/passkey-login.spec.ts` with exactly six tests, named so their marker is a literal: `asserts a passkey through WebAuthn get (LOGIN_ASSERTION)`, `routes a salt-capable passkey through PRF to rootKEK (LOGIN_PRF_BRANCH)`, `routes a non-PRF-salt passkey through OPAQUE to the same rootKEK (LOGIN_OPAQUE_BRANCH)`, `unwraps both branches to byte-identical rootKEK with no re-encryption (LOGIN_SAME_ROOTKEK)`, `keeps the same sub across a roam with a changed capability result (LOGIN_NO_SUB_FORK)`, `collapses assertion and unlock failures to one generic error (LOGIN_GENERIC_ERROR)`. Tests use a recording fake for `navigator.credentials.get`, the capability accessor and the step-up request; no real authenticator, server or TKT-242 linking rule is involved. Assertions print their marker with `console.log` after they pass.

Boundary statement: the spec drives only `loginWithPasskey`/`selectUnlockBranch`; the fake step-up client stands in for the existing core arm and is not a second authority implementation.

- Composed-evidence carrier for parent TKT-404 AC8: this child owns exactly two composed tokens, `COMPOSED_SAME_SUB_BOTH_ROUTES` and `COMPOSED_SAME_ROOTKEK_BOTH_ROUTES`. When AC1–AC12 are green, the implementation lane appends both literals to `tmp/tkt-404f/composed-evidence.txt` and pastes them, the exact grep commands and their exits into this ticket's `## Verification` (new AC13). The evidence file is absent at cut and this pre-flight does not create it; the tokens are therefore not present in `## Verification` at draft (RED by design). No venue, port, credential, browser or Playwright run is involved in this carrier.

## Plan

1. Cut this ticket and cite the parent/sibling paths; write no `apps/` code at cut.
2. Land `apps/web/src/lib/auth/passkey-login.ts` per the committed shapes, consuming 404a/404c/404d/404e surfaces by their named seams and reusing the existing arm literals.
3. Land `apps/web/src/lib/auth/passkey-login.spec.ts` with the six named tests and marker printing.
4. Run the scoped suite bars and static greps; commit the slice with `Refs: TKT-404f` once green, staging only this ticket's paths.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. For this frontend slice the scoped web suite AC12 and the TS instruments `npx tsc --noEmit -p apps/web/tsconfig.json` plus `cd apps/web && npx eslint src/lib/auth/passkey-login.ts src/lib/auth/passkey-login.spec.ts --max-warnings=0` substitute for the Go commands; the team-lead review is not waived.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | Treat the unlock route as ADR-017a D2 and keep ADR-017 §6 `fallback and linking` entirely out of scope. | D2 pins a key-unlock route from a probed capability; the OPEN value covers sequencing and authenticated-link rule detail with DRI `frontend-lead`, acceptor `security`, TKT-242 evidence. Conflating them would silently decide a deferral. | Implementing fallback sequencing here (rejected: TKT-242-gated OPEN value); omitting the route (rejected: D2 would have no carrier). |
| 2026-11-25 | Reuse `ArmPasskeyPRF` / `ArmOpaqueReLogin` from `sudo.go:123-199` instead of a new authority. | Both arms already terminate at the same grant shape and the same rootKEK re-obtain; a new arm would fork authority and invite a second `sub`. | New `SudoArm` value or client-minted grant (rejected: duplicate authority, drift from accepted step-up). |
| 2026-11-25 | Route both branches into the same `loginUnwrap` ceremony with the same tenant context. | ADR-026 wraps rather than derives `rootKEK`; terminating both routes at one ceremony makes byte-identical `rootKEK` a testable invariant and makes re-encryption impossible by construction. | Two separate key hierarchies (rejected: `sub` fork and re-encryption). |
| 2026-11-25 | Six single-outcome specs with printed markers rather than one broad integration test. | Each ADR-017a D2/D3 property gets its own exit-coded bar, so a failing negative case cannot be averaged away by other passing tests. | One combined test (rejected: hides which invariant failed); manual browser check (rejected: not agent-verifiable). |
| 2026-11-25 | Verify the Nx project name from `nx show projects` before writing ACs. | `@csprng/web` is the real project name; `web:test` would be a guessed target and a vacuous AC. | Guessed project name (rejected: bar would not run). |
| 2026-11-25 | Record an ownership-repair commit with this ticket's own footer after a parallel lane swept the cut file into its commit. | The shared index carried this staged file when commit `b30fd2fad` (`docs(tickets): cut TKT-404a PRF-evaluation parameter pin`, `Refs: TKT-404a`) landed; the cut was thereby attributed to the wrong footer. History is not rewritten: this append-only decision row and a `git commit --only` on this path give the ticket its own `Refs: TKT-404f` landing without touching the other lane's commit. | Amending or reverting the foreign commit (rejected: destroys another lane's work and rewrites history); leaving the misattributed footer (rejected: no traceable link between ticket and its own slice). |
| 2026-11-25 | Add AC13 and an Implementation-details carrier for `COMPOSED_SAME_SUB_BOTH_ROUTES` and `COMPOSED_SAME_ROOTKEK_BOTH_ROUTES`, written to `tmp/tkt-404f/composed-evidence.txt` and pasted into this child's `## Verification` at close. | Pre-flight pass 2 found that parent TKT-404 AC8 greps eight `COMPOSED_*` tokens from 404e/404f/404g `## Verification` but no child committed to producing them: this child could close all its ACs green with no token, leaving the parent's only end-to-end AC unsatisfiable. Making both tokens explicit close bars with a named evidence file gives the parent a real carrier; existing rows are not rewritten. | **Add a `TKT-404h` Playwright child to mint the tokens** (rejected: expands the family without user authorization and contradicts 404g's hermetic R4); **let the parent DRI supply the missing tokens** (rejected: the parent would play and referee its own proof, breaking R8 custody); **leave the tokens implicit in Implementation details** (rejected: parent AC8 reads only `## Verification`, so a mention elsewhere cannot satisfy it). |
| 2026-11-25 | Correct the `Agents (lifecycle)` roster to name the owning lanes for every lifecycle stage up front, with `(pending)` on stages not yet run. | At cut the roster read `project-manager (author/cutter); implementers (pending); testing (pending); QA (pending); closer (pending)` — a generic placeholder naming no owning lane, which is a cut-time defect. The replacement names the actual owning lane for each stage and matches this ticket's declared scope and lane plus the house precedent at `TKT-207w:10`, `TKT-316f:10`, `TKT-316k:10` and `TEMPLATE.md:15-31`. Only the placeholder roster text changed; no Status, AC box, index, scope or other header field was touched. | Leave the generic placeholders (rejected: no pre-commit ownership — the roster names no lane); fill the roster only after the work lands (rejected: the roster is the forward ownership record, not a retrospective log); rename roles that already happened (rejected: none did — only the placeholder text changed). |
| 2026-11-25 | Correct the `Responsible agent` dispatch pointer to `frontend-dev` — the implementing lane accountable for the next action. | At cut the field was a generic `project-manager` pointer naming no owner of the next action; the user ruling 2026-11-25 makes it the dispatch pointer to the implementing lane or the lead, and this child's next action is the WebAuthn login assertion plus unlock branch owned by `frontend-dev`. `architect` is excluded because it authors ADRs, not tickets. | Leave the PM pointer (rejected: names no owner of the next action); name `architect` (rejected: ADR-only DRI, not a ticket lane). |
| 2026-11-26 | Add a `Depends on` header naming this ticket's consumed interfaces and wave start gates. | The family recorded dependencies only in the parent wave map and each child's `Interface boundaries (consumed)`; a stale handoff such as TKT-404f consuming TKT-404a's `pinned parameters` that were never pinned was therefore invisible to a header-level planner. The header is additive documentation only, with no AC, Status, scope, sibling or ADR byte changed, and makes the dependency greppable. | **Omit it** (rejected: dependencies stay invisible in the field a planner checks). **Rewrite the wave map or Interface boundaries** (rejected: those are accurate; the defect is a missing summary, not wrong substance). **Add a `Blocks` header too** (rejected: the parent wave map already owns forward sequencing; a second forward index would drift). |

## Acceptance criteria

- [ ] **AC1 — The login assertion uses WebAuthn get. (R1)**
      Pass bar: `rg -c 'navigator\.credentials\.get\(' apps/web/src/lib/auth/passkey-login.ts` PRINTS `1` and exits 0; pre-work the file is absent and the command exits 2.
- [ ] **AC2 — A single selector maps capability to route. (R2)**
      Pass bar: `rg -c 'selectUnlockBranch\(' apps/web/src/lib/auth/passkey-login.ts` PRINTS `2` (one definition, one call) and exits 0.
- [ ] **AC3 — The salt-capable PRF route is exercised. (R2)**
      Pass bar: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-login' 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -c 'LOGIN_PRF_BRANCH'` PRINTS `1`; the underlying run exits 0.
- [ ] **AC4 — The non-PRF-salt OPAQUE route is exercised. (R2, R7)**
      Pass bar: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-login' 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -c 'LOGIN_OPAQUE_BRANCH'` PRINTS `1`; the underlying run exits 0.
- [ ] **AC5 — Both routes reach the same rootKEK. (R3)**
      Pass bar: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-login' 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -c 'LOGIN_SAME_ROOTKEK'` PRINTS `1`; the underlying run exits 0.
- [ ] **AC6 — A roam keeps the same sub. (R3)**
      Pass bar: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-login' 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -c 'LOGIN_NO_SUB_FORK'` PRINTS `1`; the underlying run exits 0.
- [ ] **AC7 — Only the two existing step-up arms are used. (R4)**
      Pass bar: `rg -o "'(passkey-prf|opaque-relogin)'" apps/web/src/lib/auth/passkey-login.ts | sort -u | wc -l` PRINTS `2`.
- [ ] **AC8 — No new arm or grant authority is minted. (R4)**
      Pass bar: `rg -ni 'new.?arm|sudoarm|grant.?type|new.?authority' apps/web/src/lib/auth/passkey-login.ts | wc -l` PRINTS `0`.
- [ ] **AC9 — No error string discloses factor or capability state. (R1, R5)**
      Pass bar: `rg -ni 'throw new Error\(.{0,160}(prf|salt|capab|fallback|authenticator|totp|sms)' apps/web/src/lib/auth/passkey-login.ts | wc -l` PRINTS `0`.
- [ ] **AC10 — Failures collapse to one generic error. (R1, R5)**
      Pass bar: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-login' 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -c 'LOGIN_GENERIC_ERROR'` PRINTS `1`; the underlying run exits 0.
- [ ] **AC11 — No OPEN fallback/linking rule is encoded. (R6)**
      Pass bar: `rg -ni 'fallback.?sequenc|link(ing)?.?rule|re-?enroll' apps/web/src/lib/auth/passkey-login.ts | wc -l` PRINTS `0`.
- [ ] **AC12 — The scoped web suite is green with all six tests. (R2, R3, R4)**
      Pass bar: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-login'` exits 0 and its ANSI-stripped output contains `Tests:       6 passed, 6 total` (zero skipped, zero failed).
- [ ] **AC13 — Composed evidence tokens pasted into `## Verification`. (R3)**
      Pass bar: after AC1–AC12 are green, append the literals `COMPOSED_SAME_SUB_BOTH_ROUTES` and `COMPOSED_SAME_ROOTKEK_BOTH_ROUTES` to `tmp/tkt-404f/composed-evidence.txt` and to this ticket's `## Verification`, then run `grep -Fq 'COMPOSED_SAME_SUB_BOTH_ROUTES' tmp/tkt-404f/composed-evidence.txt && grep -Fq 'COMPOSED_SAME_ROOTKEK_BOTH_ROUTES' tmp/tkt-404f/composed-evidence.txt` → exit 0, stdout empty (either token absent exits 1). This is the carrier for parent TKT-404 AC8 and needs no venue, browser or manual check. At cut and during the pre-flight that adds this AC the evidence file is absent (the command exits 2) — RED by design; this pre-flight does not create the file and no box is ticked.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1   rg -c 'navigator\.credentials\.get\(' apps/web/src/lib/auth/passkey-login.ts        → 1, exit 0
AC2   rg -c 'selectUnlockBranch\(' apps/web/src/lib/auth/passkey-login.ts                 → 2, exit 0
AC3   scoped run | grep -c 'LOGIN_PRF_BRANCH'                                             → 1
AC4   scoped run | grep -c 'LOGIN_OPAQUE_BRANCH'                                          → 1
AC5   scoped run | grep -c 'LOGIN_SAME_ROOTKEK'                                           → 1
AC6   scoped run | grep -c 'LOGIN_NO_SUB_FORK'                                            → 1
AC7   rg -o "'(passkey-prf|opaque-relogin)'" ... | sort -u | wc -l                        → 2
AC8   rg -ni 'new.?arm|sudoarm|grant.?type|new.?authority' ... | wc -l                   → 0
AC9   rg -ni 'throw new Error\(.{0,160}(prf|salt|capab|fallback|authenticator|totp|sms)' ... | wc -l → 0
AC10  scoped run | grep -c 'LOGIN_GENERIC_ERROR'                                          → 1
AC11  rg -ni 'fallback.?sequenc|link(ing)?.?rule|re-?enroll' ... | wc -l                  → 0
AC12  NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-login' → exit 0, 6 passed / 6 total, 0 skipped
```

`scoped run` above abbreviates `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-login' 2>&1 | sed 's/\x1b\[[0-9;]*m//g'`. No bar is run at cut; AC boxes stay unticked until the implementation lane lands the module and spec.

AC13's composed-evidence file `tmp/tkt-404f/composed-evidence.txt` is absent at cut (RED by design) and is not created by the pre-flight that filed AC13; the implementation lane pastes its evidence here at close.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-login'` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `npx tsc --noEmit -p apps/web/tsconfig.json` + scoped eslint | <exit 0, no new findings> |
| <YYYY-MM-DD> | <frontend-lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-404f)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-404f-webauthn-login-unlock-branch.md | 2026-11-25 | — (cut commit; SHA filled by landing lane) |
| apps/web/src/lib/auth/passkey-login.ts (expected; not created at cut) | 2026-11-25 (expected) | — (landing lane fills) |
| apps/web/src/lib/auth/passkey-login.spec.ts (expected; not created at cut) | 2026-11-25 (expected) | — (landing lane fills) |
| tmp/tkt-404f/composed-evidence.txt (expected; written at close by the implementation lane, untracked) | 2026-11-25 (expected) | — (not a commit; landing lane fills) |

## Risks / open questions

- TKT-404a's PRF-evaluation parameters and TKT-404d's accessor are being cut in parallel; the PRF route must consume the pinned parameters and the named accessor rather than invent either.
- ADR-026's PRF-evaluation parameters remain an unpinned residual until 404a lands; no PRF derivation constant is chosen here.
- ADR-017 §6's `fallback and linking` value stays TKT-242-gated. Any future fallback-sequencing or authenticated-linking rule is a separate, evidence-backed change and must not be folded into this ticket at review.
- The existing `apps/web/src/app/auth/login/page.tsx` OPAQUE protocol flow is untouched by design; wiring this module into the page is a follow-on integration decision, not this lane's close bar.
- The web project's full suite and project-wide lint carry known foreign reds in older tickets; this ticket keeps its bars scoped.
