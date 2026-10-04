# Ticket: Comparator stops normalizing the broken three-part spelling

- **Type:** bugfix
- **Priority:** P2 (provisional — `verify`, product DRI ratifies)
- **Tags:** devops, database
- **Status:** draft
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** devops-deploy (author/cutter)
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`

## Goal

`internal/testutil/ddlparity` no longer normalizes the non-executable `public.tenant_template.*` three-part spelling into apparent validity, so the `000001`/`000017` fresh-build blocker reads red in the gate until the content fix lands — never green-by-normalization.

## Background / context

Child of `docs/tickets/TKT-174-migration-runner-safety.md` (parent keeps goal + phase/scope map; this slice owns the comparator lane). TKT-174:21/:50 recorded the normalization as itself a defect (a known-execution failure converted into an apparently-passing gate). TKT-197 measured the mechanism: `internal/testutil/ddlparity/catalog.go:476-483` (`isTemplateTable`) splits a qualified name on `.` and matches any part, so the parity gate is deliberately blind to whether a spelling is executable. Binding ratified seam (TKT-197:259, 2026-09-28): TKT-197 owns migration content + fix shape; this lane owns the runner-side comparator only and touches no `*.sql` file.

## Scope

- In scope:
  - Remove or gate the masking normalization in `ddlparity` so a three-part spelling is reported as a defect, with the mechanism named in the Decision log.
  - Detector proof: every three-part occurrence in the committed chain is flagged, counted against the TKT-197-measured floor (14 + 8 `up`, 6 + 8 `down` statement occurrences, comments excluded).
  - Green proof on the executable bare form (hermetic fixture tree committed as testdata): the unmasked comparator still accepts good spellings.
- Out of scope / non-goals:
  - Editing `000001`/`000017` or any `*.up.sql` / `*.down.sql`: owned by TKT-197 (fix shape is its Plan step 1); this lane is Go-only per TKT-154:42's no-rewrite-without-plan rule.
  - Mark-on-success (sibling TKT-174a).
  - Rewrite/lock budgeting (sibling TKT-174c).
  - `migrate diff` capability (TKT-026 owns; named handoff, never an AC box).
  - Any production migration run.

## Prerequisites

- WHAT: no live venue needed — all three AC bars run hermetically against the committed tree plus a lane-committed fixture tree. (If the lane adds an armed-venue confirmation, it uses the Tilt `pgtest` scratch shape on `127.0.0.1:15432` and records it in Verification.)
- HOW: `go test` from `apps/core`; `rg` from the repo root.
- WHO: no provisioning in this lane.
- STOP LINE: if an armed confirmation is attempted and the venue is unreachable, record the missing path in Verification and stop; never improvise access, never touch the durable cluster (`5432`).

## Plan

1. Remove or gate the masking normalization in `ddlparity` (mechanism named in the Decision log).
2. Detector proof against the committed chain (AC1 bar).
3. Bare-form fixture proof: unmasked comparator accepts the executable spelling (AC3 bar).
4. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-04 | Cut as the comparator-only child per the ratified TKT-197 seam; Go-only, no `*.sql` touched | The seam (TKT-197:259, binding) splits content from runner consequences; two lanes editing the same committed migrations is the exact coordination cost TKT-194's ACs exist to prevent, and TKT-154:42 forbids rewriting applied history merely to satisfy a matcher | Fix the `000001`/`000017` content here too (rejected: races TKT-197 for the same lines and pre-empts its Plan-step-1 shape decision) |
| 2026-10-04 | Provisional priority P2 (`verify`; product DRI ratifies via append-only re-level row) | The normalization converts a total fresh-build blocker into an apparently-passing gate — a false-green on migration data-integrity, P2 band | P6 record correctness (rejected: understates a masked total blocker as bookkeeping) |
| 2026-10-04 | Prove with enumerate-then-reject-then-accept: floor count, normalization absence, bare-form green | Three independent runnable bars keep each AC to one checkable outcome and let this lane close on its own evidence while TKT-197 is still open — no close conditioned on another ticket's future state | One compound "gate is honest" AC (rejected: the exact compound-AC shape the 2026-10-04 review flagged) |

## Acceptance criteria

- [ ] The committed chain's three-part occurrences are enumerated at or above the measured floor. Pass (repo root): `rg -c 'public\.tenant_template' apps/core/migrations/000001_init.up.sql apps/core/migrations/000017_audit_template.up.sql apps/core/migrations/000001_init.down.sql apps/core/migrations/000017_audit_template.down.sql` exit 0, with the four counts pasted in Verification summing to >=36 (superset incl. comments; the comment-excluded statement floor is exactly 14 + 8 + 6 + 8 per TKT-197 — a smaller sum means the sweep was not chain-wide).
- [ ] The masking normalization is gone from `ddlparity`. Pass (repo root): `rg -n 'isTemplateTable' apps/core/internal/testutil/ddlparity/catalog.go` exit 1 (no hits), or the Decision-log-named gating equivalent with its own absence probe recorded in Verification.
- [ ] The unmasked comparator accepts the executable bare form. Pass: hermetic fixture run against a bare-`tenant_template`-only tree (fixture committed as testdata by the lane) exit 0, with the exact command and output pasted in Verification.

## Verification

Not yet run.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | testing + QA (pending) | QA gate: scoped suite + coverage | Not run |
| — | QA (pending) | Static gate: `go vet ./...` | Not run |
| — | devops-qa (pending) | Doc-integrity gate (FINAL gate, read-only) | Not run |
| — | team lead (pending) | Close verdict + commits | Not run — Status stays `draft` until this row lands |

## Risks / open questions

- Until TKT-197 lands its content fix, the unmasked gate reads red on the committed chain by design — recorded here, not waived, and not this lane's close blocker (this lane closes on its own three ACs alone).
- No CI (TKT-172 `open`): all bars above run manually until CI lands (close-qualifier, not start-blocker).
- `migrate diff` stays missing (`unknown command "diff"`): owned by TKT-026; the render-and-transcribe interim stands per TKT-154:41.
