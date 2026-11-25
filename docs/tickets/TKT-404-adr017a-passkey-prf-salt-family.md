<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: ADR-017a passkey PRF-salt family (parent)

- **Type:** feature
- **Priority:** P3
- **Tags:** security, backend, frontend
- **Status:** draft
- **Responsible agent:** project-manager
- **Agents (lifecycle):** project-manager (author/cutter); implementers (pending); testing (pending); QA (pending); closer (pending)
- **Created:** 2026-11-25
- **Linked sessions:** `docs/sessions/2026-11-25.md`

## Goal

Implement the accepted [ADR-017a passkey PRF-salt ruling](../adr/ADR-017a-passkey-prf-salt-policy.md#L33) end to end: passkey enrollment probes `PRF-salt capability` as distinct, non-blocking metadata; a `non-PRF-salt` passkey stays a first-class phishing-resistant WebAuthn first factor whose key unlock takes the explicit OPAQUE route under the same tenant-scoped `sub`; a roam or capability change never forks the `sub`, re-enrolls, re-wraps or re-encrypts stored data; and no absent salt can widen the factor class. When this parent closes, all seven children have closed (or been explicitly deferred with named follow-ups) and the parent DRI has pasted a composed real-venue proof of the whole path, with the UI matching the mockups frozen at 404b.

## Requirements

- **R1 — One `sub`, no re-encryption.** Any change of PRF-salt capability result, including roaming the same passkey to a device with a different probe outcome, MUST NOT change or fork the tenant-scoped `sub`, re-enroll, re-wrap key material or re-encrypt stored data; only the in-memory key-unlock route may change. Supersedes: none
- **R2 — Non-blocking capability probe.** Enrollment MUST probe `PRF-salt capability` separately from bare PRF support; both outcomes MUST enroll as first-class phishing-resistant credentials; the result is recorded as non-blocking metadata that never promotes, demotes or rejects a credential; a probe failure MUST surface only the generic enrollment errors. Supersedes: none
- **R3 — No silent downgrade.** Where the salt is unavailable, the only permitted path change is the explicit OPAQUE fallback under the same `sub`: no software-emulated salt, no `server-known` or server-stored PRF output, no switch to an excluded factor (TOTP, email OTP, SMS, push approval), and absent or invalid unlock preconditions fail closed to that fallback or to rejection. Supersedes: none
- **R4 — Generic errors only.** Every new enrollment, probe and login surface MUST emit only the generic error vocabulary inherited from [ADR-017 §6](../adr/ADR-017-auth-constructions.md#L63): no credential enumeration, no capability-result disclosure, no distinct external failure signal for a probe outcome. Supersedes: none
- **R5 — Go-first model discipline for 404c.** Credential and capability metadata model changes MUST follow [the migration policy](../architecture/migration-policy.md): Bun model, registration in `PublicModels()` or `TenantModels()`, `migrate diff` SQL, model and SQL in the same commit, RLS policies in Go, and no hand-written dev SQL. Supersedes: none
- **R6 — Three OPEN values stay gated.** ADR-017 §6's `attestation expectations`, `UV posture values` and `fallback and linking` detail MUST remain open and gated on [TKT-242](TKT-242-passkey-device-matrix-recovery.md); no child may pin, narrow, decide or inherit-by-implication any of them, and completion of this family MUST NOT be represented as clearing that gate. Supersedes: none
- **R7 — Frozen mockups are the frontend contract.** Children 404e and 404f MUST implement the interaction, copy and state shape frozen by 404b's mockups; any divergence requires a dated decision-log row in 404b and in this parent before it lands. Supersedes: none
- **R8 — Test ownership and composed proof custody.** Child 404g owns running the family negative-path suite (venue, exact command, pasted output); the parent DRI owns checking the composed end-to-end proof box; one file never plays and referees the same proof. Supersedes: none

## Background / context

[ADR-017a](../adr/ADR-017a-passkey-prf-salt-policy.md#L33) was accepted 2026-11-23 after dual reviewer ACCEPT, and [TKT-390](TKT-390-adr017a-passkey-prf-salt-ruling.md) is `done`. Its D1–D3 pin a distinct, non-blocking PRF-salt capability probe, a first-class non-PRF-salt passkey with explicit OPAQUE key unlock, and fail-closed `no silent downgrade`. The accepted sibling deliberately left three ADR-017 §6 values open under TKT-242 and left the PRF-evaluation parameters as an [ADR-026 residual](../adr/ADR-017a-passkey-prf-salt-policy.md#L62). [TKT-388](TKT-388-passkey-passwordless-auth-design-spec.md) is the non-binding design spec that first described the branch; [TKT-316ab](TKT-316ab-fa-lane-phase-2-steps.md#L66) carries only an inert FA-lane stub claiming none of these values. This family is the implementation carrier the accepted ruling needs, decomposed per [the index decomposition rule](README.md#L3) and [the template's child structure](TEMPLATE.md#L46).

## Scope

- In scope:
  - The seven lettered children in the `## Subtickets` map, each with its own scope, ACs, lane and close bar.
  - Parent-owned composition: wave sequencing, handoff lines, roll-up of child closes, and the single end-to-end composed proof under AC8 (R1–R4, R7).
  - Parent-owned custody of the decision log, requirement traceability and this index row set.
  - Interface boundaries consumed by this parent:
    - **ADR-017a (accepted).** Boundary: the ADR owns the binding rulings D1–D5; this family owns their implementation and verification. No ADR byte is rewritten by any child.
    - **ADR-017 §0 (verify/mint/proxy) and §6 OPEN values.** Boundary: Signal remains the OPAQUE PAKE server, Core the sole JWT authority, Gateway proxy-only and the sole public runtime, Web talks to Gateway only; this family changes none of that. The three §6 OPEN values and TKT-242's device-matrix and recovery-kit evidence belong wholly to TKT-242 (R6).
    - **ADR-026 passkey leg.** Boundary: ADR-026 owns the per-(person,tenant) `sub`, wrap-not-derived `rootKEK` and the OPAQUE construction; 404a pins only the PRF-evaluation residual ADR-017a names, and 404c/404f consume the inherited key-unlock seam without re-deriving it.
    - **404b mockups.** Boundary: 404b freezes UI/UX; 404e and 404f implement exactly that frozen shape (R7); the parent verifies consistency, not redesigns it.
    - **404c metadata model and 404d transport contract.** Boundary: 404c fixes the stored metadata contract under Go-first discipline (R5); 404d fixes the wire shape and generic error envelope (R4); 404e/404f are consumers, never re-definers, of both.
    - **404g negative-path run.** Boundary: 404g executes the suite and pastes output (R8); the parent DRI checks AC8 and files the composed verdict.
- Out of scope / non-goals:
  - Deciding, narrowing or inheriting ADR-017 §6's three OPEN values; producing TKT-242's device-matrix report or recovery-kit review record; recovery-kit flow or full passkey rollout mechanics (R6).
  - Any excluded factor fallback (TOTP, email OTP, SMS, push approval), software-emulated salt, server-known or server-stored PRF output, `sub` fork or re-encryption (R1, R3).
  - Provider-journey or FA-lane stub work owned by [TKT-316ab](TKT-316ab-fa-lane-phase-2-steps.md#L136); edits to [TKT-388](TKT-388-passkey-passwordless-auth-design-spec.md), ADR-017, ADR-017a or ADR-026.
  - Production code written by this parent file: the parent is the decomposition, custody and composed-proof record; implementation lives in the children.
  - Starting or stopping services from this parent; the composed proof runs against a venue reached by the named test command and stops on an unreachable venue.

## Implementation details

- Parent commits to the family map, the wave sequencing below, the eight requirements, the seven roll-up pass bars and the composed-proof command in AC8. It invents no child message shape, field name, rpId value, attestation value, UV value or PRF-evaluation parameter: each child's `## Implementation details` fixes its own contract, and the parent consumes those contracts by reference.
- Child boundary 404a: fixes the PRF-evaluation parameter pin inside ADR-026's named residual; it decides no ADR-017 §6 OPEN value and writes no ADR byte.
- Child boundary 404b: fixes the frozen mockups (enrollment probe states, login states, unlock-branch states and the generic-error view) that 404e and 404f implement; design artifact only, no subtickets.
- Child boundary 404c: fixes the Bun model, model registration, `migrate diff` SQL and RLS policy in Go for the capability metadata field; no stored PRF output, no `sub` change.
- Child boundary 404d: fixes the transport message shape and generic error envelope for the probe result and login unlock route; Gateway-only, no capability disclosure.
- Child boundary 404e: fixes the client WebAuthn enrollment ceremony and non-blocking probe against 404c's model and 404d's contract, rendered per 404b.
- Child boundary 404f: fixes the client login assertion and post-assertion unlock branch (PRF-salt or explicit OPAQUE) against the same seams, rendered per 404b, with no excluded factor.
- Child boundary 404g: fixes and runs the negative-path suite, producing the output the parent DRI checks under AC8.
- Composed-proof seam: `apps/web-e2e/src/passkey-prf-salt-composed.spec.mts` (created by 404g), run by the exact command in AC8 on the real WebAuthn venue; its six named assertions are the parent's only end-to-end acceptance surface.

## Subtickets

| Child | Scope | Lane | Status | Landing commit SHA |
| ----- | ----- | ---- | ------ | ------------------ |
| [TKT-404a](TKT-404a-prf-evaluation-parameter-pin.md) | PRF-evaluation parameter pin (design; ADR-026 residual) | architect + security | draft | TBD |
| [TKT-404b](TKT-404b-passkey-uiux-design-mockups.md) | Passkey UI/UX design mockups (frozen for 404e/404f) | ui-ux-design | draft | TBD |
| [TKT-404c](TKT-404c-credential-capability-metadata-model.md) | Credential and capability metadata model (Go-first) | database | draft | TBD |
| [TKT-404d](TKT-404d-capability-transport-contract.md) | Capability transport contract and generic error envelope | backend | draft | TBD |
| [TKT-404e](TKT-404e-webauthn-enrollment-probe.md) | WebAuthn enrollment and non-blocking capability probe | frontend | draft | TBD |
| [TKT-404f](TKT-404f-webauthn-login-unlock-branch.md) | WebAuthn login and PRF-salt or OPAQUE unlock branch | frontend | draft | TBD |
| [TKT-404g](TKT-404g-negative-path-verification.md) | Negative-path verification suite execution | testing/QA | draft | TBD |

## Plan

1. Cut this parent and the seven lettered children from the template; run the draft pre-flight promotion review loop (TKT-258) on each child, with every AC pass bar executed, before any dispatch; on dual ACCEPT at one HEAD flip that child to `open` with its README row in the same commit.
2. Wave 1 (two tickets, parallel): dispatch 404a and 404b. 404a closes the PRF-evaluation residual; 404b freezes the mockups that gate both frontend children.
3. Wave 2 (two tickets): on the first wave-1 close, dispatch 404c and 404d in parallel; both consume the accepted ADR-017a ruling, not the three open §6 values.
4. Wave 3 (two tickets): once 404b and 404d are `done`, dispatch 404e and 404f in parallel; 404f also consumes 404c's model. Wave gating constrains START only — no child close waits on a sibling's future state (TEMPLATE subticket execution rule 3).
5. Wave 4 (one ticket): once 404e and 404f have landed, dispatch 404g to run the family negative-path suite on the named venue; each closing lane appends its handoff line to the `## Subtickets` map in the same commit as its last checked box.
6. Parent composed proof: the parent DRI runs AC8's exact command, pastes the six named assertions' output into `## Verification`, checks the seven roll-up boxes only on a mechanical `done` status match, and records the close reasoning; this parent never plays and referees its own proof (R8).
7. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`.
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-25 | Cut one parent TKT-404 with seven lettered children, not eight fresh sequential numbers. | The index decomposition rule (`README.md#L3`) and the template (`TEMPLATE.md#L46-L70`) require multi-slice, multi-agent work to sit under a parent number with children `TKT-NNN` plus one letter; the parent carries goal, map and sequencing and each child its own lane, ACs and close bar. Eight fresh numbers would fragment one accepted ruling across eight unrelated index rows and lose the roll-up. | **Eight independent tickets** (rejected: no parent proof, no mechanical roll-up, drift risk); **one monolithic ticket** (rejected: one lane, one close bar rule violated); **double-letter children such as `TKT-404aa`** (rejected: single optional letter only). |
| 2026-11-25 | Insert the mockups as 404b, not append them at the end of the family. | Letters encode START order (`TEMPLATE.md#L339-L363`); design must be frozen before the frontend children that implement it can be dispatched, so the mockups sit at 404b ahead of 404c–404g. Appending them last would put implementation ahead of its own contract. | **Append mockups as TKT-404h** (rejected: frontend children would start with no frozen UI contract); **no mockups** (rejected: R7 would have nothing to pin); **merge mockups into 404e** (rejected: one file would design and implement the same shape). |
| 2026-11-25 | 404b is design-only and therefore carries no subtickets of its own. | The template's design-only exception (`TEMPLATE.md#L58-L62`) makes the accepted artifact the close bar; a design ticket is already phase-sized and splitting it further is bureaucracy. | **Split 404b into mockup and review children** (rejected: design-only exception); **fold 404b into 404e** (rejected: loses the frozen-contract boundary R7 needs). |
| 2026-11-25 | 404a is a design-phase child because ADR-017a:62 leaves PRF-evaluation parameters as an ADR-026 residual. | The accepted sibling explicitly records that residual and does not pin it; a design child is the right place to resolve the parameters without editing ADR-026 or silently deciding one of ADR-017 §6's OPEN values (R6). | **Skip 404a and let 404e invent parameters** (rejected: unpinned crypto values at implementation time); **put the pin in ADR-017a** (rejected: accepted ADR is byte-frozen); **treat it as a build child** (rejected: no contract exists to build against yet). |
| 2026-11-25 | TKT-242 is NOT a start gate for this family; it gates only ADR-017 §6's three OPEN values and the later recovery/full-rollout work. | Contrary signals are named and resolved, not ignored. TKT-388:258 says implementation of passkeys still needs its own ticket(s) after ADR-017's OPEN values are decided; TKT-316ab-fa-lane-phase-2-steps.md:66,136 says real enrollment needs a future dispatched sibling plus TKT-242's device-matrix/recovery-kit evidence and TKT-388. Both concern FULL passkey deployment (attestation, UV posture, fallback sequencing and authenticated-linking detail, recovery) and both predate ADR-017a. The later accepted ruling pins only the PRF-salt branch (ADR-017a:76) and states that the three deferrals still block their own values (ADR-017a:62); its Deferred table names the TKT-242 evidence for exactly those three values (ADR-017a:70-L75). 404f's OPAQUE route is the post-assertion key-unlock route of ADR-017a D2, not the OPEN `fallback sequencing and authenticated-linking rule detail` of ADR-017a:74. Starting the PRF-salt branch is therefore lawful under the accepted ADR while R6 keeps every OPEN value untouched. | **Treat TKT-242 as a gate for all seven children** (rejected: contradicts the accepted sibling's narrow scope and stalls a ratified branch); **ignore the contrary signals** (rejected: they are real constraints on the full rollout and must be scoped, not denied); **let 404f decide fallback sequencing** (rejected: that is an OPEN value owned by frontend-lead with security as acceptor under TKT-242). |
| 2026-11-25 | Run children in waves of at most two; order constrains START, never CLOSE. | The template's subticket execution rules (`TEMPLATE.md#L339-L363`) require forward-only gates, no backward hostage-taking, a wider front in waves of two, and handoff lines that fire the next wave. Two-at-a-time respects WIP limits across four teams while design contracts lead the consumers. | **All seven in parallel** (rejected: WIP breach and consumers starting before contracts); **strict one-at-a-time chain** (rejected: ignores independent design and model/contract lanes); **a later child holding an earlier child's close** (rejected: backward gate forbidden). |
| 2026-11-25 | The parent closes only when all seven children are `done` or explicitly deferred with a named follow-up, plus its own composed end-to-end proof. | Children-closed boxes make the roll-up mechanical; the parent-owned composed proof is what stops seven green parts from passing as a working whole (template subticket execution rule 2). An explicit deferral is allowed only with a named follow-up so no accepted requirement silently disappears. | **Close on first seven green statuses** (rejected: no composed proof); **auto-close the parent when the last child closes** (rejected: template requires the parent DRI's own verdict); **allow silent child deferral** (rejected: breaks requirement traceability). |
| 2026-11-25 | **Concurrency disclosure — this parent's two paths were once swept into a sibling's commit `3dda3a675` (footer `Refs: TKT-404a`); that lane later reset it, and the content is landed here under this ticket's own commit.** | This lane staged exactly the two owned paths and attempted the intended commit; the pre-commit doc-integrity gate refused it while seven sibling child files were still uncut. A parallel lane then staged its own files into the shared index and committed four paths, including both of this lane's paths, before this lane re-attempted. That lane then reset its own commit twice (`git reflog`: `reset: moving to HEAD^`) while re-cutting its children, so the misattributed commit is no longer in HEAD history. No amend, rebase, reset or revert of another lane's work is attempted by this lane; this record exists so the swept-index event is not invisible. | **Amend or rebase `3dda3a675` to re-foot the slice** (rejected: not HEAD-and-yours, and already reset by its owner); **revert another lane's work** (rejected: destroys the sibling's slices); **leave the event unrecorded** (rejected: a clean tree hides a swept index, the exact failure the footer exists to catch). |

## Acceptance criteria

- [ ] **AC1 — TKT-404a is `done`. (R2, R3, R6)** Pass bar: `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` exits 0 and prints the `Status:` line; the child's ACs record a parameter pin inside the ADR-026 residual with no ADR-017 §6 OPEN value decided.
- [ ] **AC2 — TKT-404b is `done`. (R7)** Pass bar: `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-404b-passkey-uiux-design-mockups.md` exits 0 and prints the `Status:` line; the frozen mockup artifact and its SHA are named in that child's `## Files touched`.
- [ ] **AC3 — TKT-404c is `done`. (R5)** Pass bar: `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-404c-credential-capability-metadata-model.md` exits 0 and prints the `Status:` line; the model and its `migrate diff` SQL land in one commit carrying `Refs: TKT-404c`.
- [ ] **AC4 — TKT-404d is `done`. (R4)** Pass bar: `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-404d-capability-transport-contract.md` exits 0 and prints the `Status:` line; the contract's error envelope admits only the inherited generic vocabulary.
- [ ] **AC5 — TKT-404e is `done`. (R2, R7)** Pass bar: `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-404e-webauthn-enrollment-probe.md` exits 0 and prints the `Status:` line; both probe outcomes enroll and the rendered states match 404b.
- [ ] **AC6 — TKT-404f is `done`. (R1, R3, R6, R7)** Pass bar: `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-404f-webauthn-login-unlock-branch.md` exits 0 and prints the `Status:` line; the post-assertion OPAQUE unlock is present with no `sub` fork and no OPEN §6 value pinned.
- [ ] **AC7 — TKT-404g is `done`. (R8)** Pass bar: `rg '^- \*\*Status:\*\* done\b' docs/tickets/TKT-404g-negative-path-verification.md` exits 0 and prints the `Status:` line; that child's `## Verification` carries the pasted suite output, and this parent DRI, not 404g, checks AC8.
- [ ] **AC8 — Parent-owned composed end-to-end proof on a real venue. (R1, R2, R3, R4, R7)** Pass bar: `cd apps/web-e2e && npx playwright test src/passkey-prf-salt-composed.spec.mts --project=chromium` exits 0 with all six named tests passing: `same-sub-salt-capable-and-non-prf`, `same-rootKEK-both-probe-outcomes`, `non-prf-unlocks-via-opaque`, `ui-matches-404b-frozen-mockups`, `no-capability-or-downgrade-signal`, `no-excluded-factor`. A real WebAuthn login under both probe outcomes therefore yields the same `sub` and the same `rootKEK`, the non-PRF-salt case unlocks via OPAQUE, the UI matches 404b's frozen mockups, and neither a capability/downgrade signal nor an excluded factor appears. 404g runs the suite; the parent DRI pastes the output into `## Verification` and checks this box (R8).

## Verification

Commands run and their evidence (cut-time pre-flight; close-time evidence is appended by the parent DRI at AC8 and by the QA lanes in `## Audit`):

```
node scripts/gate-ticket-uniqueness.mjs              → cut baseline PASS, 662 files / 394 ids / 0 duplicates; re-run after the cut below
node scripts/gate-ticket-scope-clarity.mjs           → foreign REGRESSION in TKT-353 only; no finding against TKT-404 or its children
node scripts/gate-doc-integrity.mjs --quiet          → PASS, REGRESSION=0, HISTORICAL-DISCLOSED=302, PLACEHOLDER=1, UNDATED=1
cd apps/web-e2e && npx playwright test src/passkey-prf-salt-composed.spec.mts --project=chromium → owed at close: exit 0, six named tests passed, pasted here by the parent DRI
```

The cut pre-flight confirms no `TKT-404` file existed before this cut (`docs/tickets/TKT-404*` matched nothing). The scope-clarity gate's single REGRESSION is the pre-existing missing `## Implementation details` section in [TKT-353](TKT-353-readonly-preconfigured-fields.md), owned by another lane; it is reported, never repaired here.

Final gate re-run immediately before the cut commit, after all seven sibling files existed: `node scripts/gate-ticket-uniqueness.mjs` → PASS, 670 files / 395 ids / 0 duplicates; `node scripts/gate-doc-integrity.mjs --quiet` → PASS, REGRESSION=0, HISTORICAL-DISCLOSED=302, PLACEHOLDER=1, UNDATED=1; `node scripts/gate-ticket-scope-clarity.mjs` → REGRESSION=1, the same foreign TKT-353 finding only, no TKT-404 or child finding.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-25 | project-manager (author/cutter) | Cut placeholder — QA gates owed, not run | `Status: draft`; no verdict at cut. At close: testing suite with coverage, static gate, team-lead code review `A` or `A+`, doc-integrity gate (final, read-only), then lead close verdict with full commit SHAs. |

## Files touched (TKT-404)

| File | Date | Commit |
| ---- | ---- | ------ |
| `docs/tickets/TKT-404-adr017a-passkey-prf-salt-family.md` | 2026-11-25 | TBD (cut commit) |
| `docs/tickets/README.md` (eight new index rows for TKT-404 and TKT-404a–404g) | 2026-11-25 | TBD (cut commit) |

## Risks / open questions

- **Contrary-signal scoping risk (owned here, resolved by decision row 5):** TKT-388:258 and TKT-316ab:66,136 can be misread as a TKT-242 start gate for the whole family. R6 and the decision row confine them to full rollout; any child that starts pinning attestation, UV posture or fallback sequencing is a scope breach, not progress.
- **PRF-evaluation residual:** ADR-017a:62 leaves the values open as an ADR-026 residual; 404a must pin them without editing an accepted ADR or inventing an unverifiable value. Name the pin's owner and evidence in that child before dispatch.
- **Venue availability:** the composed proof needs a real WebAuthn authenticator venue; an unreachable venue is a STOP line (record the error, no improvised venue, no service start by this parent).
- **Mockup drift (R7):** 404e/404f may diverge from 404b under implementation pressure; any change needs a dated row in 404b and here before landing.
- **Foreign gate finding:** the scope-clarity gate currently reports one REGRESSION in TKT-353, outside this family; this ticket does not repair it and the finding must not be mistaken for a TKT-404 defect.
- **Session coverage:** this parent writes no session file; the Supervisor owns the `docs/sessions/2026-11-25.md` section for the cut and each sibling slice owes its own section.
