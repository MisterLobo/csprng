# Ticket: S5.1/S5.2 successor pins — own-data KEK label + wrap purpose token

- **Type:** docs
- **Priority:** P3
- **Tags:** crypto, security, architecture
- **Status:** draft
- **Responsible agent:** security
- **Agents (lifecycle):** project-manager (author/cutter); security (implementer, pending); frontend-dev (implementer, pending); frontend-testing (testing, pending); frontend-qa (QA, pending); architect (closer, pending)
- **Created:** 2026-10-05
- **Linked sessions:** `docs/sessions/2026-10-05.md`
- **Parent / origin:** TKT-181 (`done`, registry precedent); pattern: TKT-204 (`done`, explicitly out of scope for these pins at TKT-204 scope lines)
- **Depends:** TKT-181 (done); TKT-224 (open, wave-2 bundle owner)
- **Blocks:** TKT-125 Phase 2 own-data wrap ACs

## Goal

The two ownerless S5 pins are pinned on the TKT-204 pattern: the CRK-to-own-data-KEK derivation label (S5.1, a new token disjoint from rows 1 through 4) and the own-data wrap purpose token (S5.2, distinct from the row 5 and row 6 tokens) each carry a proposed literal value, a vector spec, a green run with filled values, an acceptor verdict, and an Accepted-delta appendix landing — with the consumer code slice named as a follow-up, never part of this close.

## Background / context

ADR-026 S5 rows 1 and 2 name the CRK-to-own-data-KEK derivation label and the own-data wrap purpose token as undecided, owned by a further TKT-181 follow-on on the TKT-204 pattern, not yet cut. TKT-204 is `done` but its scope line is narrow — only the literal purpose token for `wrapped_crk`-under-`KEK_identity` — so both own-data pins are outside it and have no ticket. Until they pin, TKT-125 Phase 2 own-data wrap ACs stay blocked and the own-data leg stays ownerless-in-fact even though the pattern is named.

## Scope

- In scope:
  - S5.1: pin the CRK-to-own-data-KEK derivation label value plus salt plus info encoding, with the domain-separation argument against rows 1 through 4 and the recording-ephemeral label confusion class already stopped once.
  - S5.2: pin the own-data wrap purpose token plus `wrap_kid` plus exact AAD byte construction, with the domain-separation argument against the row 5 token, the row 6 token, the pinned label namespace, and the L2 canonical purpose set.
  - Vectors for both pins, written with expected values UNFILLED, then filled generator-produced (never transcribed) after a green run.
  - Acceptability ruling on the pins; landing as a new Accepted-delta appendix, never an in-place section 6 edit.
  - Slices: security drafts values plus vector spec; frontend-dev implements vector runs (both slices plus owners recorded in Plan).
- Out of scope / non-goals:
  - The consumer code slice that consumes these pins — named follow-up with its own test run and commit, not part of this close.
  - S5.3 nonce-enumeration extension (owner architect plus security acceptor — separate vehicle).
  - S5.4 direct-versus-derived decision and S5.5 gating trigger (separate owners; S5.4 sequencing recorded in the decision log, not decided here).
  - Any edit to TKT-181, TKT-204, or any accepted ADR-026 appendix (all frozen, append-only).
  - R5 length and identifier values — out (recorded non-goal).
  - ADR-026 items H (booking-leg mechanism) and I (rotation contradiction) — separate vehicles, not this ticket.

## Plan

1. security: pin the S5.1 label value plus salt plus info encoding, argue domain separation, write the vector with expected value UNFILLED.
2. security: pin the S5.2 token plus `wrap_kid` plus AAD construction, argue domain separation, write the vector with expected value UNFILLED.
3. frontend-dev: run the generators per the TKT-181 discipline, fill both expected values generator-produced, run the vectors green including the no-regression guard over all prior vectors; paste the run record for this ticket.
4. acceptor (architect): review both pins plus vectors against the registry and the section 6 grammar; record the verdict as a dated decision row on this ticket.
5. security: land both pins on ADR-026 as a new appendix, never an in-place section 6 edit; record the new blob hash on this ticket in the same commit.
6. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); for this docs ticket the doc-integrity gate is the gate — record results in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-05 | Type cut as `docs`, not `feature` | Deliverable is proposed pin values plus vectors plus an appendix landing — the TKT-204 shape, which was Type docs; no implementation bytes ship here | `feature` (rejected: no code, no migration, no behavior change; the consumer slice is the feature vehicle) |
| 2026-10-05 | Priority at the README P3 band, enabling work on an accepted decision | The charter is accepted (TKT-181 covers KDF info-labels; the TKT-204 pattern is accepted and landed) and TKT-125 Phase 2 waits on these pins; nothing is currently broken or exposed, so no higher band applies | Higher bands (rejected: no live exposure and no data at risk); lower bands (rejected: a downstream phase is blocked today) |
| 2026-10-05 | Two slices: security drafts values plus vector spec, frontend-dev runs the vectors | Values are crypto judgments (security lane); runs are web-suite execution with generator discipline (frontend lane); the proposer never grades its own bytes, so an unverifiable transcription cannot pass as a pin | Single-slice (rejected: collapses propose and prove into one lane, the exact failure mode the vectors-are-never-trusted rule exists to stop) |
| 2026-10-05 | Acceptor is architect, not security, superseding the S5-table acceptor cell for these two rows by addition | Security drafts the values on this ticket, and owner-reviewing-its-own-pin is not permitted (TKT-204 charter rule); architect carries the TKT-181 and TKT-204 acceptor precedent | Security self-accept (rejected: the reviewer would be the author; the re-review gate would be vacuous) |
| 2026-10-05 | S5.4 sequencing recorded, not decided: if direct use is pinned, the S5.1 slice closes as no-op by dated row | Minting a derivation label for a derivation that never ships is speculative pinning; the no-op row keeps the registry honest without inventing an unused token | Pinning S5.1 unconditionally (rejected: a token with no construction to bind is namespace noise) |

## Acceptance criteria

- [ ] **AC1** — S5.1 label proposed on this ticket with value plus salt plus info encoding. Pass bar: search for the S5.1 label line on this ticket exits 0 with a hit on the pins section.
- [ ] **AC2** — S5.2 token proposed on this ticket with `wrap_kid` plus AAD construction. Pass bar: search for the S5.2 token line on this ticket exits 0 with a hit on the pins section, distinct from the row 5 and row 6 tokens.
- [ ] **AC3** — acceptor review recorded as a dated decision row with an explicit verdict. Pass bar: a row dated on or after 2026-10-05 exists in the decision log above whose cell names ACCEPT or REQUEST-CHANGES.
- [ ] **AC4** — no pinned value altered. Pass bar: the row 5 token count, the W1 ciphertext count, the row 6 token, and the W2 ciphertext are byte-identical to the baselines recorded on this ticket, and the landing diff touches no line containing any guarded string.
- [ ] **AC5** — both vectors green including the no-regression guard. Pass bar: the crk-scope web test run exits 0 (confirm scoped form with `--help` first); prior vectors re-verified byte-exact in the same run; summary pasted into Verification.
- [ ] **AC6** — expected values recorded on this ticket and in the vectors spec, generator-produced not transcribed, appendix landed, consumer slice named as follow-up. Pass bar: each value appears in both files with the generator run in Verification; the ADR diff is one additive hunk with zero deletions outside the new appendix; a handoff line names the consumer follow-up ticket and owner, and no AC here depends on it.

## Verification

_(empty on cut — filled during implementation with commands and pasted outputs.)_

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| pending | pending | QA gate: doc-integrity gate (docs ticket, scoped suite irrelevant) | pending — cut 2026-10-05, no implementation yet |

## Risks / open questions

- Re-review is the gate: until the acceptor rules, both pins are proposals; no code may consume them.
- S5.4 may moot S5.1 (decision row above) — check before drafting the label, not after.
- TKT-181 and TKT-204 are `done` and frozen — cite, never edit; the appendix here is a new one, never an edit to either prior appendix.
- Index mirror rides this commit (PM-owned); if the README changed under this lane, stop and re-read before staging.
- Formatting: ticket files are prettier-ignored — never run formatters over this file; a reflowed decision table is a broken table.
