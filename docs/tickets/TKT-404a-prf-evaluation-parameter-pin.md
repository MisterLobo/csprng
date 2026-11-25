<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-404a — PRF-evaluation parameter pin (ADR-026 residual)

- **Type:** feature
- **Priority:** P3
- **Tags:** security, crypto
- **Status:** draft
- **Responsible agent:** architect
- **Agents (lifecycle):** project-manager (author/cutter); implementers (pending); testing (pending); QA (pending); closer (pending)
- **Created:** 2026-11-25
- **Linked sessions:** `docs/sessions/2026-11-25.md`

Parent: [TKT-404](../tickets/TKT-404-adr017a-passkey-prf-salt-family.md) (draft). This is its lettered child 404a. Sibling slices: TKT-404b (UI/UX mockups), TKT-404c (credential + capability metadata model), TKT-404d (capability transport contract), TKT-404e (WebAuthn enrollment probe), TKT-404f (WebAuthn login unlock branch), TKT-404g (negative-path verification). [ADR-017a-passkey-prf-salt-policy.md](../adr/ADR-017a-passkey-prf-salt-policy.md) is **accepted**; no byte of it is rewritten here.

## Goal

The ADR-026 PRF-evaluation residual named at `ADR-017a-passkey-prf-salt-policy.md:62` is resolved by one recorded, security-reviewed decision in this ticket's own Decision log: the PRF arm is **fail-closed-disabled** until a separately owned pin with a cited WebAuthn `hmac-secret` evaluation construction lands. No PRF-based key unlock is in force; every passkey login takes the explicit OPAQUE fallback under the same tenant-scoped `sub`. The decision gates TKT-404f's start and requires no ADR edit, no new design doc and no code.

## Requirements

- **R1 — Resolve the residual by one recorded alternative.** This ticket's Decision log MUST record exactly one resolution of the ADR-026 R5b PRF-evaluation residual, chosen from a security-reviewed parameter pin or a recorded fail-closed-disabled PRF arm; the recorded choice is the fail-closed-disabled PRF arm. `Supersedes: none`
- **R2 — Fail-closed posture.** While the PRF arm is disabled, no PRF-based key unlock is in force: the only key-unlock route is the explicit OPAQUE fallback under the same tenant-scoped `sub`, with no software-emulated salt, no server-known or server-stored PRF output, no excluded factor, no `sub` fork and no re-encryption. ADR-017a D2–D3 bind by reference and are not restated or narrowed. `Supersedes: none`
- **R3 — Design-only deliverable.** The only artifact of this child is this ticket file; no ADR, design doc, schema, proto, `apps/` path or session file is created or modified by this child. `Supersedes: none`
- **R4 — Gate and deferral discipline.** The pin MUST be recorded before TKT-404f starts (it gates TKT-404f's start), and this child decides no ADR-017 §6 OPEN value — `attestation expectations`, `UV posture values` and `fallback and linking` stay gated on TKT-242. `Supersedes: none`
- **R5 — Security verdict.** `security` MUST file an ACCEPT or REQUESTED-CHANGES design verdict in `## Audit` against the recorded pin; the child closes only on ACCEPT with the grade and reasoning recorded. `Supersedes: none`
- **R6 — Lineage is checkable.** This ticket MUST cite the accepted ADR-017a, name the parent TKT-404 as draft, and name all six sibling slices by ID. `Supersedes: none`

## Background / context

ADR-017a was accepted 2026-11-23 after dual reviewer ACCEPT (TKT-390 is `done`) and pins the PRF-salt branch, but its `Costs and limits accepted` paragraph (`ADR-017a-passkey-prf-salt-policy.md:62`) explicitly leaves the PRF-evaluation parameters as an unpinned ADR-026 residual. `ADR-026-recording-key-hierarchy.md`'s proposed delta, R5b, records that `key-hierarchy-auth.md:81` writes `PRF(passkey, "csprng-rootKEK")` as a bare sketch with no pinned eval-input encoding or result size, that the repo carries no citation to the WebAuthn PRF / `hmac-secret` evaluation construction, and that the eval input and result size therefore cannot be pinned from repo evidence. Its fail-closed guards `CRK_ROOTKEK_UNPINNED` and `CRK_WRAP_PURPOSE_UNPINNED` stay in force until a security acceptor rules.

The non-binding spec (`docs/architecture/key-hierarchy-auth.md:90`) cites `PRF(passkey, "csprng-rootKEK") → KEK → rootKEK` and TKT-388 reproduces that shape, but `docs/architecture/` binds nothing without an ADR or ticket. Cutting a pin out of that sketch would invent the very eval encoding and result size ADR-026 R5b says are unavailable. This design child therefore resolves the residual in the opposite, fail-closed direction: the PRF arm is disabled in the ruling carried by this family until a future security-owned pin supplies a cited construction; TKT-404f does not start before this decision is recorded and accepted.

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

**Interface boundaries (consumed):** this child consumes ADR-017a D2–D3 (accepted; first-class non-PRF-salt factor, explicit OPAQUE unlock, `no silent downgrade`), ADR-026 R5b (the unpinned PRF-evaluation residual), and TKT-388's non-binding `key-hierarchy-auth.md:90` sketch. The half owned here is the resolution recorded in this ticket's Decision log and its security verdict; the half owned by ADR-017a/ADR-026 is the underlying ruling and residual — cite, never rewrite. The design spec is shape-only evidence, never a source of binding eval parameters. TKT-404f consumes this decision as its start gate; TKT-404b owns the mockups and TKT-404c/404d own the storage and wire contracts.

## Implementation details

- The Decision log row carries the exact decision token `Pin: fail-closed-disabled PRF arm`, names `ADR-026 R5b`, states `no PRF-based key unlock in force`, names the `explicit OPAQUE fallback`, and states `gates TKT-404f`.
- The decision is one of the two alternatives named by the parent brief: (a) a security-reviewed parameter pin taken from a cited WebAuthn `hmac-secret` evaluation construction, or (b) a recorded fail-closed-disabled PRF arm. This child records (b); (a) is rejected in the same row with the reason that no repo-citable construction exists at this HEAD.
- The recorded state is: the PRF-evaluation input encoding and result size remain unpinned; the PRF arm contributes no key-unlock capability in this family; all key unlock rides the explicit OPAQUE fallback under the same tenant-scoped `sub`; no stored data is re-wrapped or re-encrypted.
- The `## Audit` row owned by `security` starts with the gate label `Design-review verdict (pending)` and is filled with an `ACCEPT` grade verdict by the reviewer at close; no ACCEPT is claimed at cut.
- The literal `decides no ADR-017 §6 OPEN value` is recorded in Requirement R4 and in the Decision log, so the deferral boundary is grep-visible.
- No code, ADR, architecture doc, sibling ticket, README, or session file is in this child's `## Files touched` table — only its own path.

## Plan

1. Record the fail-closed-disabled PRF-arm decision in this ticket's Decision log with reasoning and rejected alternatives; state the TKT-404f start gate and the no-OPEN-value boundary.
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

## Acceptance criteria

- [ ] **AC1 — The fail-closed PRF-arm pin is recorded. (R1)**
      Pass bar: `grep -Fq 'Pin: fail-closed-disabled PRF arm' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0.
- [ ] **AC2 — The ADR-026 residual is named. (R1)**
      Pass bar: `grep -Fq 'ADR-026 R5b' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0.
- [ ] **AC3 — No PRF-based unlock is in force. (R2)**
      Pass bar: `grep -Fq 'no PRF-based key unlock in force' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0.
- [ ] **AC4 — The sole unlock route is named. (R2)**
      Pass bar: `grep -Fq 'explicit OPAQUE fallback' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0.
- [ ] **AC5 — The TKT-404f start gate is recorded. (R4)**
      Pass bar: `grep -Fq 'gates TKT-404f' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0.
- [ ] **AC6 — Accepted ADR-017a is cited. (R6)**
      Pass bar: `grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0.
- [ ] **AC7 — All six sibling slices are named. (R6)**
      Pass bar: `test "$(grep -oE 'TKT-404[b-g]' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md | sort -u | wc -l)" -eq 6` → exit 0. (Distinct IDs, not matching lines.)
- [ ] **AC8 — No ADR-017 §6 OPEN value is decided. (R4)**
      Pass bar: `grep -Fq 'decides no ADR-017 §6 OPEN value' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0.
- [ ] **AC9 — The security design verdict is filed. (R5)**
      Pass bar: `grep -qE '^\| 20[0-9]{2}-[0-9]{2}-[0-9]{2} \| security \|.*ACCEPT' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md` → exit 0. This is a close bar: the reviewer files it; it is RED at cut and no ACCEPT is claimed in the ticket before that filing.
- [ ] **AC10 — The child touches only its own file. (R3)**
      Pass bar: `test "$(grep -cE '^\| docs/' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md)" -eq 1` → exit 0. (One Files-touched row: this ticket. No ADR, design doc or `apps/` artifact.)

## Verification

Cut-time pass bars over this ticket's own text. `grep -Fq` and `test` emit no stdout; exit code is the assertion. AC9 is a close bar filed by `security`, deliberately RED at cut (TKT-390 precedent for reviewer-gated verdicts).

```
AC1  grep -Fq 'Pin: fail-closed-disabled PRF arm' docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md       → PASS (exit 0)
AC2  grep -Fq 'ADR-026 R5b' …                                                                              → PASS (exit 0)
AC3  grep -Fq 'no PRF-based key unlock in force' …                                                         → PASS (exit 0)
AC4  grep -Fq 'explicit OPAQUE fallback' …                                                                 → PASS (exit 0)
AC5  grep -Fq 'gates TKT-404f' …                                                                           → PASS (exit 0)
AC6  grep -Fq 'ADR-017a-passkey-prf-salt-policy.md' …                                                      → PASS (exit 0)
AC7  distinct TKT-404[b-g] IDs | sort -u | wc -l                                                          → PASS (6)
AC8  grep -Fq 'decides no ADR-017 §6 OPEN value' …                                                         → PASS (exit 0)
AC9  security ACCEPT row grep                                                                              → RED at cut (close bar: reviewer verdict not filed)
AC10 Files-touched row count                                                                               → PASS (1)
```

No runtime command applies to a decision-only artifact; the brief requires grep bars over this ticket's text plus the recorded reviewer verdict. No cluster, venue or service was contacted.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-25 | security | Design-review verdict (pending) | Not filed at cut. The reviewer files its approval verdict with grade and reasoning, or REQUESTED-CHANGES with named blockers, before this child closes. |
| 2026-11-25 | project-manager (author/cutter) | Cut placeholder — remaining QA gates owed, not run | `Status: draft`; no verdict at cut. At close: the recorded security ACCEPT, team-lead code review `A` or `A+`, read-only doc-integrity gate, then lead close verdict with full commit SHAs. |

## Files touched (TKT-404a)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-404a-prf-evaluation-parameter-pin.md | 2026-11-25 | TBD (cut commit) |

## Risks / open questions

- A later security-owned pin could supply a cited WebAuthn eval construction and re-enable the PRF arm; that is a new accepted decision with its own review loop, not an in-place edit of ADR-026 R5b or of this row (decision logs are append-only).
- The disabled arm removes the PRF key-unlock route from this family. TKT-404f must not present a PRF unlock affordance until that pin lands; 404b's frozen mockups must match.
- ADR-017 §6's three OPEN values remain gated on TKT-242; this child's resolution must not be read as clearing that gate.
- TKT-404f's start gate is recorded here; the parent's wave plan sequences dispatch and remains the authority for start order.
