<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: WebAuthn enrollment with a distinct PRF-salt capability probe

- **Type:** feature
- **Priority:** P3
- **Tags:** frontend, security
- **Status:** draft
- **Responsible agent:** frontend-dev
- **Agents (lifecycle):** project-manager (author/cutter); frontend-dev (implementer — WebAuthn enrollment + probe, pending); frontend-testing (testing, pending); security (QA static — no emulated salt / generic errors, pending); frontend-qa (QA, pending); frontend-lead (QA code review + closer, pending); devops-qa (doc-integrity, pending)
- **Created:** 2026-11-25
- **Linked sessions:** `docs/sessions/2026-11-25.md`
- **Depends on:** TKT-404b (frozen mockups), TKT-404d (recorder contract), TKT-404a (PRF-evaluation parameters; currently fail-closed-disabled), ADR-017a (accepted); START gated on TKT-404b and TKT-404d done per parent Plan step 4.
- **Parent ticket:** `docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md` (TKT-404, draft)
- **ADR:** `docs/adr/ADR-017a-passkey-prf-salt-policy.md` (accepted 2026-11-23)

## Goal

The Web client enrolls a passkey through `navigator.credentials.create` with the ratified fixed `rpId`, probes PRF-salt capability as a capability distinct from bare PRF support, and records the probe result as non-blocking metadata through TKT-404d's contract. Both a salt-capable passkey and a `non-PRF-salt` passkey enroll successfully; a probe failure produces only the same generic enrollment error as any other failure, with no enumeration or failure signal to the caller.

## Requirements

- **R1 — Fixed `rpId`, no attestation value selected.** The create call MUST take its relying-party id from one frozen tenant-onboarding value (`PASSKEY_RP_ID`); no concrete attestation expectation value may be introduced anywhere in this slice, because ADR-017 §6's `attestation expectations` OPEN value stays TKT-242-gated. Pin: ADR-017-auth-constructions.md §6 (`rpId fixed day one`, OPEN attestation). `Supersedes: none`
- **R2 — PRF-salt capability probed distinctly from bare PRF support.** The probe MUST resolve the question "can this authenticator, on this device, supply or derive the salt used for key unlock", not merely "can a PRF assertion be produced"; a credential with bare PRF presence but no salt derivation MUST resolve to `non-PRF-salt`. Pin: ADR-017a D1. `Supersedes: none`
- **R3 — Non-blocking metadata; both outcomes enroll.** The probe result MUST never promote, demote, reject or delay enrollment: `salt-capable` and `non-PRF-salt` both produce a successful enrollment result, and no probe outcome may branch to a different caller-visible result. Pin: ADR-017a D1. `Supersedes: none`
- **R4 — Generic errors only.** Every failure path in this slice, including a thrown or absent probe result, MUST surface the single generic enrollment error string `Enrollment failed. Please try again.`; no error, log, status, UI copy or timing side channel may name PRF, salt, capability, attestation or authenticator state. Pin: ADR-017a D1 and ADR-017 §6 generic errors. `Supersedes: none`
- **R5 — Metadata handoff boundary.** This lane MUST hand the capability result to TKT-404d's recorder function and MUST NOT define the credential field, wire name, transport or server shape; the field (TKT-404c) and the wire contract (TKT-404d) are owned by those siblings. Pin: ADR-017a D1 non-blocking metadata. `Supersedes: none`
- **R6 — No PRF output leaves the client.** No value derived from the probe, salt or PRF output may be sent to Gateway or any server endpoint by this slice; the only outbound data is the enrollment ceremony traffic itself. Pin: ADR-017a D3 (`no server-known` PRF output). `Supersedes: none`

## Background / context

Parent **TKT-404** (`docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md`, **draft**) splits the implementation of accepted **ADR-017a** (`docs/adr/ADR-017a-passkey-prf-salt-policy.md`, **accepted 2026-11-23**) into one-lane children. This is child **404e**, the enrollment-and-probe lane. Its siblings are all being cut in parallel (cited by path here, never created or edited by this ticket): **TKT-404a** — PRF-evaluation parameters pin, `docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md`; **TKT-404b** — frozen UI/UX mockups, `docs/tickets/TKT-404b-passkey-uiux-design-mockups.md`; **TKT-404c** — credential capability metadata model, `docs/tickets/TKT-404c-credential-capability-metadata-model.md`; **TKT-404d** — capability transport contract, `docs/tickets/TKT-404d-capability-transport-contract.md`; **TKT-404f** — WebAuthn login assertion and unlock branch, `docs/tickets/TKT-404f-webauthn-login-unlock-branch.md`; **TKT-404g** — negative-path verification suite, `docs/tickets/TKT-404g-negative-path-verification.md`.

ADR-017 §6 ratifies passkey-first with OPAQUE fallback, one `sub`, `rpId fixed day one` and generic errors, but leaves `attestation expectations`, `UV posture values` and `fallback and linking` OPEN behind TKT-242. ADR-017a adds the missing PRF-*salt* ruling (D1–D3) without narrowing any OPEN value. `docs/architecture/passkey-passwordless-auth.md` describes the same enrollment shape at `:81-104` but is design/spec-only and binds nothing; the binding source is ADR-017a and this ticket.

Verified seams: `apps/web/src/lib/opaque-client.ts` owns the OPAQUE client wrapper and its generic-error posture (`Authentication failed.`); `apps/web/src/app/auth/login/page.tsx` is the current OPAQUE-only login page and is not edited by this child; `apps/web/src/lib/crk/` owns the client key-unlock ceremony (`loginUnwrap`) that 404f will route; `apps/core/internal/authz/sudo.go:123-199` already owns the two step-up arms (`ArmPasskeyPRF`, `ArmOpaqueReLogin`) and is reused by 404f, not by this child.

Nx project name verified before cutting: `NX_CLOUD=false npx nx show projects --json` exits 0 and lists `@csprng/web` (Jest 30 `test` target, `nx:run-commands` with `command: jest`, `cwd: apps/web`). No typecheck Nx target exists; typecheck is `npx tsc --noEmit -p apps/web/tsconfig.json`. Jest 30 takes `--testPathPatterns`, emits its summary on stderr, and Nx injects ANSI color, so every output bar below captures both streams with `2>&1` and strips color with `sed 's/\x1b\[[0-9;]*m//g'`.

## Scope

- In scope:
  - One new client module `apps/web/src/lib/auth/passkey-enroll.ts` implementing `enrollPasskey` and `probePrfSaltCapability`.
  - One new spec `apps/web/src/lib/auth/passkey-enroll.spec.ts` with the five tests named in Implementation details.
  - The in-memory capability value handed to TKT-404d's recorder; no field, wire or server shape.
- Out of scope / non-goals:
  - No login assertion, unlock-branch or step-up work (TKT-404f).
  - No credential metadata field definition (TKT-404c) and no wire/transport or server change (TKT-404d), no schema or migration of any kind.
  - No frozen-mockup content or visual design decisions (TKT-404b), no UI page wiring beyond what the spec needs to call the module.
  - No ADR-017 §6 OPEN value decision — `attestation expectations`, `UV posture values` and `fallback and linking` remain TKT-242-gated.
  - No negative-suite execution (TKT-404g), no parent ticket, README, ADR, design doc or session-log edit.
  - At cut no `apps/` code is written; the paths above are expected landing paths only.

**Interface boundaries (consumed):**

- **TKT-404b (frozen mockups)** — owns the visual surface and copy of enrollment; this ticket owns only the client ceremony call and its non-blocking metadata hook. It consumes no mockup asset at cut and makes no visual decision.
- **TKT-404c (capability field)** — owns the credential field name, storage shape and its non-blocking semantics on the record. This ticket produces the in-memory value only; it never names or writes that field.
- **TKT-404d (metadata transport/wire)** — owns the recorder function signature, transport and server acceptance of the metadata. This ticket calls the recorder once with the probe result; it does not define, serialize or send the wire value.
- **TKT-404a (PRF-eval pin)** — owns the PRF evaluation parameters used by 404f's unlock branch; this enrollment probe does not select or pin those parameters.
- **ADR-017 §6** — owns `rpId fixed day one` and the generic-error rule; this ticket consumes them and decides no OPEN value.
- **ADR-017a D1/D3** — owns the distinct, non-blocking probe and the `no silent downgrade` fail-closed rule; this ticket implements that half only.

## Implementation details

Committed names and shapes (no discretion left to the implementer):

- New module `apps/web/src/lib/auth/passkey-enroll.ts`.
- `export type PrfSaltCapability = 'salt-capable' | 'non-PRF-salt';`
- `export interface EnrollPasskeyInput { rpId: string; userId: Uint8Array; userName: string; userDisplayName: string; challenge: Uint8Array; }`
- `export interface EnrollPasskeyResult { enrolled: true; credentialId: string; capability: PrfSaltCapability; }`
- `export async function enrollPasskey(input: EnrollPasskeyInput): Promise<EnrollPasskeyResult>` — calls `navigator.credentials.create({ publicKey: { rp: { id: input.rpId }, user: { id, name, displayName }, challenge, pubKeyCredParams: [{ type: 'public-key', alg: -7 }], authenticatorSelection: { userVerification: 'required' }, extensions: { prf: {} } } })` with `input.rpId` sourced from the single `PASSKEY_RP_ID` constant. No `attestation` member is present in that options object.
- `export async function probePrfSaltCapability(credential: PublicKeyCredential, challenge: Uint8Array): Promise<PrfSaltCapability>` — reads `credential.getClientExtensionResults()`, treats bare PRF presence (`prf.enabled` or a `prf.results` object) as **necessary but not sufficient**, and resolves `salt-capable` only when a salt-derivation result is actually obtainable from `prf.results.first` under TKT-404a's pinned evaluation parameters; any throw, absence or unusable result resolves `non-PRF-salt`. The probe runs after the create ceremony resolves and never gates that resolution.
- `recordPrfSaltCapability(credentialId, result)` — imported from TKT-404d's recorder (expected path `apps/web/src/lib/auth/passkey-capability.ts`); called exactly once per successful enrollment. The recorder's signature, field name and wire shape belong to 404d.
- Single error literal `Enrollment failed. Please try again.` for all failures (`throw new Error(...)`); `enrollPasskey` never rethrows a platform `DOMException` message.
- New spec `apps/web/src/lib/auth/passkey-enroll.spec.ts` with exactly five tests, named so their printed marker is a literal: `enrolls a salt-capable passkey (ENROLL_SALT_CAPABLE)`, `enrolls a non-PRF-salt passkey (ENROLL_NON_PRF_SALT)`, `probes salt capability distinctly from bare PRF support (ENROLL_PROBE_DISTINCT)`, `enrolls both capability outcomes without a rejection branch (ENROLL_BOTH_OUTCOMES)`, `surfaces only the generic enrollment error when the probe throws (ENROLL_GENERIC_ERROR)`. Each spec stubs `navigator.credentials.create` and `getClientExtensionResults` with a recording fake; no real authenticator, network or WASM artifact is required. Assertions print their marker with `console.log` **after** the assertions, so a failing test prints no marker.

Boundary statement: the spec drives only `enrollPasskey`/`probePrfSaltCapability`; the fake recorder is a local stub standing in for 404d, never a second implementation of the wire.

- Composed-evidence carrier for parent TKT-404 AC8: this child owns exactly one composed token, `COMPOSED_BOTH_OUTCOMES_ENROLL_GENERIC`. When AC1–AC11 are green, the implementation lane appends that literal to `tmp/tkt-404e/composed-evidence.txt` and pastes the same literal, the exact grep command and its exit into this ticket's `## Verification` (new AC12). The evidence file is absent at cut and this pre-flight does not create it; the token is therefore not present in `## Verification` at draft (RED by design). No venue, port, credential, browser or Playwright run is involved in this carrier.

## Plan

1. Cut this ticket and cite the parent/sibling paths; write no `apps/` code at cut.
2. Land `apps/web/src/lib/auth/passkey-enroll.ts` per the committed shapes, importing the recorder from 404d (if 404d has not landed, keep the import behind the named stub and do not invent a wire field).
3. Land `apps/web/src/lib/auth/passkey-enroll.spec.ts` with the five named tests and marker printing.
4. Run the scoped suite AC bars and the static greps; commit the slice with `Refs: TKT-404e` once green, never sweeping foreign paths.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. For this frontend slice, the scoped web suites AC10 and the TS instruments `npx tsc --noEmit -p apps/web/tsconfig.json` and `cd apps/web && npx eslint src/lib/auth/passkey-enroll.ts src/lib/auth/passkey-enroll.spec.ts --max-warnings=0` substitute for the Go commands; the team-lead review is not waived.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | Cut enrollment and login branch as two children (404e and 404f) rather than one "passkey auth" ticket. | ADR-017a D1 and D2 are separate close bars: a probe that lands the credential and a post-assertion unlock route. One lane per close bar keeps a failing probe from hiding a broken unlock branch. | One combined frontend ticket (rejected: two close bars under one QA verdict); splitting by build vs test (rejected: 404g already owns the test run). |
| 2026-11-25 | Probe salt capability after `create` resolves, as non-blocking metadata, with a two-value result. | ADR-017a D1 requires both outcomes to enroll and a probe failure to be indistinguishable from any other enrollment outcome; a two-value result with all failure/throw paths collapsing to `non-PRF-salt` satisfies that without a third caller-visible state. | Third `probe-failed` caller state (rejected: enumeration/failure signal); blocking probe before `create` (rejected: rejects a valid phishing-resistant factor). |
| 2026-11-25 | Do not select or write an attestation expectation value; use one frozen `PASSKEY_RP_ID`. | ADR-017 §6 ratifies `rpId fixed day one` and leaves `attestation expectations` OPEN under TKT-242; choosing a value here would silently decide a deferral and could force re-enrollment later. | Hardcoding a concrete attestation value (rejected: decides a TKT-242 value); deriving `rpId` from `window.location` (rejected: not one frozen value per brand). |
| 2026-11-25 | Hand the result to 404d's recorder instead of defining a field or wire shape here. | The field and transport belong to 404c/404d; defining them here would duplicate a contract and let an enrollment-only lane decide the server wire. | Local field/wire definition (rejected: contract drift and duplicate ownership). |
| 2026-11-25 | Verify the Nx project name from the workspace instead of guessing it in ACs. | `NX_CLOUD=false npx nx show projects --json` lists `@csprng/web`; every AC uses that exact name and Jest 30's `--testPathPatterns`, so the bars are runnable by any agent. | `npx nx run web:test` (rejected: project name not in the workspace list). |
| 2026-11-25 | Record an ownership-repair commit with this ticket's own footer after a parallel lane swept the cut file into its commit. | The shared index carried this staged file when commit `3dda3a675` (`docs(tickets): cut TKT-404a PRF-evaluation parameter pin`, `Refs: TKT-404a`) landed; the cut was thereby attributed to the wrong footer. History is not rewritten: this append-only decision row and a `git commit --only` on this path give the ticket its own `Refs: TKT-404e` landing without touching the other lane's commit. | Amending or reverting the foreign commit (rejected: destroys another lane's work and rewrites history); leaving the misattributed footer (rejected: no traceable link between ticket and its own slice). |
| 2026-11-25 | Add AC12 and an Implementation-details carrier for `COMPOSED_BOTH_OUTCOMES_ENROLL_GENERIC`, written to `tmp/tkt-404e/composed-evidence.txt` and pasted into this child's `## Verification` at close. | Pre-flight pass 2 found that parent TKT-404 AC8 greps eight `COMPOSED_*` tokens from 404e/404f/404g `## Verification` but no child committed to producing them: this child could close all its ACs green with no token, leaving the parent's only end-to-end AC unsatisfiable. Making the token an explicit close bar with a named evidence file gives the parent a real carrier; existing rows are not rewritten. | **Add a `TKT-404h` Playwright child to mint the tokens** (rejected: expands the family without user authorization and contradicts 404g's hermetic R4); **let the parent DRI supply the missing tokens** (rejected: the parent would play and referee its own proof, breaking R8 custody); **leave the token implicit in Implementation details** (rejected: parent AC8 reads only `## Verification`, so a mention elsewhere cannot satisfy it). |
| 2026-11-25 | Correct the `Agents (lifecycle)` roster to name the owning lanes for every lifecycle stage up front, with `(pending)` on stages not yet run. | At cut the roster read `project-manager (author/cutter); implementers (pending); testing (pending); QA (pending); closer (pending)` — a generic placeholder naming no owning lane, which is a cut-time defect. The replacement names the actual owning lane for each stage and matches this ticket's declared scope and lane plus the house precedent at `TKT-207w:10`, `TKT-316f:10`, `TKT-316k:10` and `TEMPLATE.md:15-31`. Only the placeholder roster text changed; no Status, AC box, index, scope or other header field was touched. | Leave the generic placeholders (rejected: no pre-commit ownership — the roster names no lane); fill the roster only after the work lands (rejected: the roster is the forward ownership record, not a retrospective log); rename roles that already happened (rejected: none did — only the placeholder text changed). |
| 2026-11-25 | Correct the `Responsible agent` dispatch pointer to `frontend-dev` — the implementing lane accountable for the next action. | At cut the field was a generic `project-manager` pointer naming no owner of the next action; the user ruling 2026-11-25 makes it the dispatch pointer to the implementing lane or the lead, and this child's next action is the WebAuthn enrollment module plus probe owned by `frontend-dev`. `architect` is excluded because it authors ADRs, not tickets. | Leave the PM pointer (rejected: names no owner of the next action); name `architect` (rejected: ADR-only DRI, not a ticket lane). |
| 2026-11-26 | Add a `Depends on` header naming this ticket's consumed interfaces and wave start gates. | The family recorded dependencies only in the parent wave map and each child's `Interface boundaries (consumed)`; a stale handoff such as TKT-404f consuming TKT-404a's `pinned parameters` that were never pinned was therefore invisible to a header-level planner. The header is additive documentation only, with no AC, Status, scope, sibling or ADR byte changed, and makes the dependency greppable. | **Omit it** (rejected: dependencies stay invisible in the field a planner checks). **Rewrite the wave map or Interface boundaries** (rejected: those are accurate; the defect is a missing summary, not wrong substance). **Add a `Blocks` header too** (rejected: the parent wave map already owns forward sequencing; a second forward index would drift). |

## Acceptance criteria

- [ ] **AC1 — The enrollment ceremony calls WebAuthn create. (R1)**
      Pass bar: `rg -c 'navigator\.credentials\.create\(' apps/web/src/lib/auth/passkey-enroll.ts` PRINTS `1` and exits 0; pre-work the file is absent and the command exits 2.
- [ ] **AC2 — The create options take `rp.id` from the frozen constant. (R1)**
      Pass bar: `rg -c 'rp: \{ id: PASSKEY_RP_ID' apps/web/src/lib/auth/passkey-enroll.ts` PRINTS `1` and exits 0.
- [ ] **AC3 — No attestation value is introduced. (R1)**
      Pass bar: `rg -n 'attestation' apps/web/src/lib/auth/passkey-enroll.ts | wc -l` PRINTS `0` (the pipeline exits 0).
- [ ] **AC4 — The distinct salt-capability probe seam is present. (R2)**
      Pass bar: `rg -c 'getClientExtensionResults\(' apps/web/src/lib/auth/passkey-enroll.ts` PRINTS `1` and exits 0.
- [ ] **AC5 — Bare PRF support does not imply salt capability. (R2)**
      Pass bar: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-enroll' 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -c 'ENROLL_PROBE_DISTINCT'` PRINTS `1`; the underlying run exits 0.
- [ ] **AC6 — Both capability outcomes enroll. (R3)**
      Pass bar: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-enroll' 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -c 'ENROLL_BOTH_OUTCOMES'` PRINTS `1`; the underlying run exits 0.
- [ ] **AC7 — No error string discloses capability state. (R4)**
      Pass bar: `rg -ni 'throw new Error\(.{0,160}(prf|salt|capab|attest|authenticator)' apps/web/src/lib/auth/passkey-enroll.ts | wc -l` PRINTS `0`.
- [ ] **AC8 — A thrown probe yields only the generic error. (R4)**
      Pass bar: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-enroll' 2>&1 | sed 's/\x1b\[[0-9;]*m//g' | grep -c 'ENROLL_GENERIC_ERROR'` PRINTS `1`; the underlying run exits 0.
- [ ] **AC9 — The result is handed to 404d's recorder exactly once. (R5)**
      Pass bar: `rg -c 'recordPrfSaltCapability\(' apps/web/src/lib/auth/passkey-enroll.ts` PRINTS `1` and exits 0.
- [ ] **AC10 — No PRF material is sent to a server by this module. (R6)**
      Pass bar: `rg -ni 'fetch\(|authApi\.' apps/web/src/lib/auth/passkey-enroll.ts | wc -l` PRINTS `0`.
- [ ] **AC11 — The scoped web suite is green with all five tests. (R2, R3, R4)**
      Pass bar: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-enroll'` exits 0 and its ANSI-stripped output contains `Tests:       5 passed, 5 total` (zero skipped, zero failed).
- [ ] **AC12 — Composed evidence token pasted into `## Verification`. (R3, R4)**
      Pass bar: after AC1–AC11 are green, append the literal `COMPOSED_BOTH_OUTCOMES_ENROLL_GENERIC` to `tmp/tkt-404e/composed-evidence.txt` and to this ticket's `## Verification`, then run `grep -Fq 'COMPOSED_BOTH_OUTCOMES_ENROLL_GENERIC' tmp/tkt-404e/composed-evidence.txt` → exit 0, stdout empty (an absent token exits 1). This is the carrier for parent TKT-404 AC8 and needs no venue, browser or manual check. At cut and during the pre-flight that adds this AC the evidence file is absent (the command exits 2) — RED by design; this pre-flight does not create the file and no box is ticked.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1   rg -c 'navigator\.credentials\.create\(' apps/web/src/lib/auth/passkey-enroll.ts          → 1, exit 0
AC2   rg -c 'rp: \{ id: PASSKEY_RP_ID' apps/web/src/lib/auth/passkey-enroll.ts                  → 1, exit 0
AC3   rg -n 'attestation' apps/web/src/lib/auth/passkey-enroll.ts | wc -l                       → 0
AC4   rg -c 'getClientExtensionResults\(' apps/web/src/lib/auth/passkey-enroll.ts               → 1, exit 0
AC5   scoped run | grep -c 'ENROLL_PROBE_DISTINCT'                                              → 1
AC6   scoped run | grep -c 'ENROLL_BOTH_OUTCOMES'                                               → 1
AC7   rg -ni 'throw new Error\(.{0,160}(prf|salt|capab|attest|authenticator)' ... | wc -l       → 0
AC8   scoped run | grep -c 'ENROLL_GENERIC_ERROR'                                               → 1
AC9   rg -c 'recordPrfSaltCapability\(' apps/web/src/lib/auth/passkey-enroll.ts                 → 1, exit 0
AC10  rg -ni 'fetch\(|authApi\.' apps/web/src/lib/auth/passkey-enroll.ts | wc -l                → 0
AC11  NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-enroll' → exit 0, 5 passed / 5 total, 0 skipped
```

`scoped run` above abbreviates `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-enroll' 2>&1 | sed 's/\x1b\[[0-9;]*m//g'`. No bar is run at cut: the AC boxes stay unticked until the implementation lane lands the module and spec.

AC12's composed-evidence file `tmp/tkt-404e/composed-evidence.txt` is absent at cut (RED by design) and is not created by the pre-flight that filed AC12; the implementation lane pastes its evidence here at close.

## Audit

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing agent> | QA gate: `NX_CLOUD=false npx nx run @csprng/web:test --skip-nx-cache --testPathPatterns='src/lib/auth/passkey-enroll'` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `npx tsc --noEmit -p apps/web/tsconfig.json` + scoped eslint | <exit 0, no new findings> |
| <YYYY-MM-DD> | <frontend-lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-404e)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-404e-webauthn-enrollment-probe.md | 2026-11-25 | — (cut commit; SHA filled by landing lane) |
| apps/web/src/lib/auth/passkey-enroll.ts (expected; not created at cut) | 2026-11-25 (expected) | — (landing lane fills) |
| apps/web/src/lib/auth/passkey-enroll.spec.ts (expected; not created at cut) | 2026-11-25 (expected) | — (landing lane fills) |
| tmp/tkt-404e/composed-evidence.txt (expected; written at close by the implementation lane, untracked) | 2026-11-25 (expected) | — (not a commit; landing lane fills) |

## Risks / open questions

- TKT-404a (PRF-eval pin) and TKT-404d (recorder contract) are being cut in parallel. If 404a's pinned parameters differ from the probe's assumption, the probe's salt-derivation check must follow 404a, not invent parameters.
- TKT-404b's frozen mockups may add copy that mentions the passkey factor; no visual or textual decision is made here, and any copy change belongs to 404b.
- ADR-017 §6's three OPEN values remain TKT-242-gated; this ticket's `userVerification: 'required'` is the existing ratified UV floor, not a new UV posture value.
- `apps/web/src/app/auth/login/page.tsx` is deliberately untouched; 404f owns the login surface.
- The web project's full suite and project-wide lint have known foreign reds recorded in earlier tickets; this ticket's bars are scoped and must not be widened to hide them.
