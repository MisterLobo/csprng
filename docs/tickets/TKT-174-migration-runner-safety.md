# Ticket: Migration runner safety — mark-on-success, rewrite budgeting, executable chain

- **Type:** bugfix
- **Tags:** devops, database
- **Status:** draft
- **Responsible agent:** devops-deploy
- **Created:** 2026-09-25
- **Related:** TKT-154 (done 2026-09-25, 4/4, merged `05d20b0` — the false-applied-ledger hazard this ticket was cut to block is historical context now, not a live gate; demoted from `Blocks`, see 2026-10-04 row), TKT-149 (recorded the `migrate diff` tooling gap + non-executable `public.tenant_template` names), TKT-173 (per-tenant rollout), TKT-197 (owns the `000001`/`000017` content fix + fix shape per the ratified 2026-09-28 seam; this ticket keeps runner-side consequences only), TKT-026 (owns the `migrate diff` build; this ticket's diff half is a handoff, never an AC)
- **Depends on (close-qualifier, not start-blocker):** TKT-172 (`open` — no CI exists, so every gate bar below runs manually until CI lands; evidences close, never blocks start)
- **Linked sessions:** `docs/sessions/2026-09-25.md`, `docs/sessions/2026-10-04.md` (promotion review 2026-10-04T12:55:43+08:00, verdict NOT-YET + this rework)

## Goal

The migration runner records a migration applied only after its statements succeed, budgets lock/rewrite time explicitly, and can execute a fresh chain end to end — so a failed data migration can never leave a false "applied" ledger.

## Background / context

TKT-154's QA review found the runner is unsafe for data-converting migrations:

- The CLI does not enable mark-on-success (`cmd/migrate/migrate.go:134-137`), and Bun v1.2.18 marks a migration applied **before** `Up` runs (`migrate/migrator.go:211-233`). A conversion that fails partway can therefore leave a ledger claiming success.
- `000001`/`000017` still use non-executable `public.tenant_template.*` three-part names; TKT-149 confirmed PostgreSQL rejects them. The new `ddlparity` comparator normalizes those spellings, which **masks** the blocker instead of fixing it, so a fresh chain still cannot run.
- Direct `ALTER ... TYPE UUID USING` rewrites tables and rebuilds indexes under `ACCESS EXCLUSIVE`. `lock_timeout` bounds waiting for the lock, not how long the rewrite holds it, and nine rewrites can exceed a 5-minute cumulative budget.

None of this is caught today because there is no CI (TKT-172) and no `buf`/migration job runs anywhere.

## Scope

Delivered as three scoped children plus one parent-owned end-to-end proof (see `## Subtickets`); one lane, one close bar each. This ticket touches no committed migration file — content fix/quarantine is TKT-197's per the ratified seam.

- In scope:
  - TKT-174a: mark-on-success (or equivalent two-phase ledger) + pre-start ledger audit + failing-migration proof.
  - TKT-174b: runner-side comparator unmasking only (`ddlparity` stops normalizing the broken three-part spelling); Go-only, no `*.sql` touched.
  - TKT-174c: per-statement lock budgets, documented cumulative budget, abort-clean + resume proofs.
  - Parent-owned end-to-end proof: a fresh chain applies and rolls back on a scratch database with the 174a/174c runner behavior active (entry state: 174a–c closed + TKT-197 content resolved).
- Out of scope / non-goals:
  - Building `migrate diff` (TKT-026 owns its open `diff` AC; this ticket proceeds on the disclosed render-and-transcribe interim per TKT-154:41 — named handoff in Risks, never an AC box).
  - Fixing or quarantining `000001`/`000017` content (TKT-197 owns the fix shape; TKT-154:42's no-rewrite-without-plan rule binds every 174 lane).
  - Applying TKT-154's convergence to tenants (TKT-173 owns rollout).
  - Bun tag support for CHECK/index (a tooling workaround question, not a runner fix).
  - Any production migration run.

## Plan

1. Land TKT-174a (mark-on-success + pre-start ledger audit).
2. Land TKT-174b (comparator unmasking; Go-only — may run in parallel with 174a/174c, closes on its own ACs alone).
3. Land TKT-174c (rewrite/lock budgeting; may run in parallel, closes on its own ACs alone).
4. Parent-owned end-to-end proof on a scratch database: fresh chain applies + down/up round-trip with 174a/174c behavior active (entry state: 174a–c closed and TKT-197 content resolved; no out-of-repo patch).
5. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date       | Decision                                                              | Reasoning                                                                                                                                                | Alternatives rejected (and why)                                                                                           |
| ---------- | --------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| 2026-09-25 | Cut as a runner fix, blocking TKT-154                                 | A false "applied" ledger on a data conversion is unrecoverable without manual ledger surgery; this is runner behavior, independent of any one migration. | Fold into TKT-154 (rejected: a different owner and risk class; would let a patch ticket rewrite migration infrastructure) |
| 2026-09-25 | The comparator's normalization of broken spellings is itself a defect | It converts a known-execution failure into an apparently-passing gate — the exact class of false-green this repo keeps hitting.                          | Leave the normalization for compatibility (rejected: it hides a blocker rather than recording it)                         |
| 2026-10-04 | Split the 4-slice scope into three scoped children (174a/b/c) + one parent-owned e2e proof; no `diff` child | One ticket = one lane, one close bar (TEMPLATE.md): ledger semantics, gate honesty, and operational budgeting are different lanes with different close bars, and the 2026-10-04 review ruled the 4-slice scope unpromotable as-written. The `diff` build gets no child because TKT-026 already owns its open `diff` AC — a fourth child would duplicate it against the no-cross-ticket-AC rule. The parent keeps goal + map + exactly one e2e proof per SUBTICKET EXECUTION rule 2. | Narrow to sequential slices in this file (rejected: re-creates one ticket with four close bars — the shape just ruled out); four children incl. `diff` (rejected: duplicates TKT-026's AC) |
| 2026-10-04 | Rewrite every AC as one checkable outcome with its own pass bar; move the `diff` build half to a Scope/Risks handoff; correct the stale `core:test is nx:noop` note | All five as-written ACs fail the runnable-bar rules (AC2/AC3 compound, AC4 duplicates TKT-026's AC, AC5 conjoins gates plus a stale note). `core:test` is real since 2026-09-29 (TKT-172 increment 1: `npx nx run core:test` exit 0, 21/21) — the run-directly note is corrected, not carried. | Minimal AC touch-up in place (rejected: compound + cross-ticket boxes cannot be cured by rewording; they need re-cutting) |
| 2026-10-04 | Demote `Blocks: TKT-154` to `Related` historical context | TKT-154 closed `done` 2026-09-25 (4/4 ACs, merged `05d20b0`); a `Blocks` edge on a done ticket gates nothing and misreads as live. The hazard it named (false-applied ledger on a data conversion) remains this ticket's motivation, recorded as context. | Keep `Blocks` (rejected: asserts a live gate on closed work); delete all mention (rejected: loses why this ticket was cut) |
| 2026-10-04 | Type the TKT-172 dependency as close-qualifier, not start-blocker | TKT-172 is `open` and no CI exists — that changes HOW gates are evidenced (manual runs with pasted output), not WHETHER runner work can start. Blocking start on CI stalls the fix behind an unrelated lane; closing without any gate evidence repeats the false-green class this repo keeps hitting. | `Blocks: TKT-172` (rejected: stalls the fix on CI wiring); no 172 line at all (rejected: hides that every bar below is manual until CI lands) |
| 2026-10-04 | PRE-START (a): ledger audit before the mark-on-success flip — owner devops-deploy, trigger 174a Plan step 1, database-lead consulted on disposition | Flipping ledger semantics over an unaudited venue launders any prior false-applied row into a silently skipped migration. The implementing lane owns the audit because only it controls flip timing; the trigger precedes any flip commit so the guard cannot land after the guarded change. | Separate audit ticket (rejected: splits guard from guarded change across two closes); database-lead owns (rejected: consults on disposition, but timing belongs to the lane holding the flip commit) |
| 2026-10-04 | PRE-START (b): no history rewrite in any 174 lane — `000001`/`000017` content + fix shape owned by TKT-197; 174b is Go-only | Binding ratified seam (TKT-197:259, 2026-09-28) splits content from runner consequences. Two lanes editing the same committed migrations is the exact coordination cost TKT-194's ACs exist to prevent, and TKT-154:42 forbids rewriting applied history merely to satisfy a matcher while migration-policy stays silent on amendment. 174b removes masking without touching a single `*.sql` file. | Decide fix-vs-quarantine inside 174b (rejected: pre-empts TKT-197 Plan step 1 and voids the ratified seam); quarantine-by-default here (rejected: the shape decision is 197's to record, not this ticket's to assume) |

## Acceptance criteria

- [ ] TKT-174a closed: mark-on-success landed with pre-start audit + failing-migration proof. Pass: `rg -c '^- \[ \]' docs/tickets/TKT-174a-mark-on-success.md` outputs `0` and its Status reads `done`.
- [ ] TKT-174b closed: comparator unmasked, Go-only, no `*.sql` touched. Pass: `rg -c '^- \[ \]' docs/tickets/TKT-174b-comparator-unmask.md` outputs `0` and its Status reads `done`.
- [ ] TKT-174c closed: rewrite budgets declared + enforced with abort-clean and resume proofs. Pass: `rg -c '^- \[ \]' docs/tickets/TKT-174c-rewrite-budget.md` outputs `0` and its Status reads `done`.
- [ ] Parent-owned end-to-end proof: a fresh chain applies and rolls back on a scratch database with 174a/174c behavior active. Pass (workdir `apps/core`, entry state 174a–c closed + TKT-197 content resolved, no out-of-repo patch): `go run ./cmd/migrate fresh` exit 0 with `schema_migrations` holding exactly the HEAD chain count, then a down/up round-trip through the touched range exit 0 returning the ledger to its pre-down count.

## Verification

Not yet run — the 2026-10-04 rework is docs-only (no code touched, no gate run).

## Risks / open questions

- `migrate diff` handoff (owner: TKT-026 lane, `in-progress` with its `diff` AC unchecked): `go run ./cmd/migrate diff` still returns `unknown command "diff"`. Every 174 lane proceeds on the disclosed render-and-transcribe interim per TKT-154:41; no 174 AC asserts diff capability, and this ticket neither implements nor re-times TKT-026's build.
- Changing mark-on-success semantics may surface migrations previously recorded as applied without having succeeded — the pre-start ledger audit (owner devops-deploy, trigger 174a Plan step 1) exists for exactly this; no flip commit lands before it.
- Fixing `000001`/`000017` spelling changes migration history; tenants that already ran them under a different path may need reconciliation — owned by TKT-197's fix-shape decision, not assumed here.
- No CI until TKT-172 lands (close-qualifier, not start-blocker): every bar above runs manually with pasted output; nothing is reported green without a run.

## Subtickets

| Child | Status | Landing SHAs |
| ----- | ------ | ------------ |
| `docs/tickets/TKT-174a-mark-on-success.md` | draft (2026-10-04, 0/3) | — |
| `docs/tickets/TKT-174b-comparator-unmask.md` | draft (2026-10-04, 0/3) | — |
| `docs/tickets/TKT-174c-rewrite-budget.md` | draft (2026-10-04, 0/3) | — |

The child's own ticket carries the full close row; this table is a map, not the record.

## Audit (QA result + close-out)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| — | testing + QA (pending) | QA gate: scoped suite + coverage | Not run — parent rework 2026-10-04 is docs-only |
| — | QA (pending) | Static gate: `go vet ./...` | Not run |
| — | devops-qa (pending) | Doc-integrity gate (FINAL gate, read-only) | Not run |
| — | team lead (pending) | Close verdict + commits | Not run — Status stays `draft` until this row lands |
