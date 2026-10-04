# Ticket: Rewrite/lock budgets declared, enforced, resumable

- **Type:** bugfix
- **Priority:** P2 (provisional — `verify`, product DRI ratifies)
- **Tags:** devops, database
- **Status:** draft
- **Responsible agent:** devops-deploy
- **Agents (lifecycle):** devops-deploy (author/cutter)
- **Created:** 2026-10-04
- **Linked sessions:** `docs/sessions/2026-10-04.md`

## Goal

Every `ALTER ... TYPE`-style table rewrite runs under an explicit per-statement lock timeout inside a documented cumulative budget, and a timed-out rewrite aborts with a clean ledger plus a documented abort-and-resume path — so the nine rewrites cannot silently exceed a 5-minute cumulative hold or leave a half-applied migration.

## Background / context

Child of `docs/tickets/TKT-174-migration-runner-safety.md` (parent keeps goal + phase/scope map; this slice owns the budgeting lane). TKT-174:22: direct `ALTER ... TYPE UUID USING` rewrites tables and rebuilds indexes under `ACCESS EXCLUSIVE`; `lock_timeout` bounds waiting for the lock, not how long the rewrite holds it, and nine rewrites can exceed a 5-minute cumulative budget.

## Scope

- In scope:
  - Per-statement lock-timeout declaration on every rewrite migration (in-migration `lock_timeout` and/or a runner-enforced default — mechanism named in the Decision log).
  - Documented cumulative budget covering the rewrite set.
  - Abort-clean proof on a scratch database (timed-out rewrite exits non-zero, zero ledger rows).
  - Resume proof (post-abort re-run succeeds) with the abort-and-resume path documented at a named path.
- Out of scope / non-goals:
  - Mark-on-success (sibling TKT-174a; the abort-clean proof assumes its ledger semantics or records the assumption).
  - Comparator normalization (sibling TKT-174b).
  - Migration-content fixes (TKT-197) and tenant rollout (TKT-173).
  - `migrate diff` capability (TKT-026 owns; named handoff, never an AC box).
  - Any production migration run.

## Prerequisites

- WHAT: scratch PostgreSQL for the abort/resume proofs (exact host/role/database recorded in Verification at run time). Canonical scratch shape per 188b precedent: Tilt `pgtest` on `127.0.0.1:15432`; proofs run on a scratch database, never on a shared ledger.
- HOW: `CSPRNG_RLS_TEST_DATABASE_URL` + `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1` pair for armed runs; `psql "$SCRATCH_DSN"` for ledger reads.
- WHO: the lane creates its scratch database; the Tilt `pgtest` resource already exists — no new provisioning in this lane.
- STOP LINE: venue unreachable → record the missing path in Verification and stop; never improvise access, never touch the durable cluster (`5432`) or any shared ledger as fallback.

## Plan

1. Declare per-statement budgets (migration headers and/or runner default — mechanism in the Decision log).
2. Document the cumulative budget and the abort-and-resume path at a named path.
3. Abort-clean + resume proofs on a scratch database (AC2/AC3 bars).
4. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
5. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-04 | Cut as the budgeting-only child: operational envelope, distinct from ledger semantics and gate honesty | Declaring, enforcing, and resuming budgets is one lane with one close bar; folding it into 174a couples two unrelated close bars and re-creates the multi-lane ticket just split apart | Fold into 174a (rejected: couples the ledger flip to the operational envelope) |
| 2026-10-04 | Provisional priority P2 (`verify`; product DRI ratifies via append-only re-level row) | An unbounded `ACCESS EXCLUSIVE` rewrite hold risks availability and a half-applied migration risks data integrity — P2 band, not just wiring | P5 CI/venue enablement (rejected: this constrains migration runtime behavior, and P5 carries no product-behavior change) |
| 2026-10-04 | Prove abort/resume with an aggressive `statement_timeout` on scratch, not engineered lock contention | A tiny timeout is deterministic and hermetic; real contention depends on venue load and timing and flakes | Engineer real lock contention (rejected: venue-dependent, unrepeatable as a pass bar) |

## Acceptance criteria

- [ ] Every `ALTER ... TYPE` rewrite migration runs under a declared lock budget. Pass (repo root): `rg -l 'lock_timeout' apps/core/migrations/*.up.sql` exit 0 listing exactly the rewrite set (set enumerated in Verification; if the lane chooses a runner-enforced default instead, the enabling call site plus its probe are recorded there and this probe is superseded by dated row, not silently).
- [ ] A timed-out rewrite aborts with no ledger row on a scratch database. Pass (workdir `apps/core`): the timeout proof run exits non-zero, and `psql "$SCRATCH_DSN" -tAc "SELECT count(*) FROM schema_migrations WHERE name='<proof-name>'"` outputs `0`.
- [ ] The abort-and-resume path is documented and the post-abort re-run succeeds. Pass: `rg -n -i 'abort-and-resume|cumulative budget' <doc-path-named-in-Verification>` exit 0, and the re-run after the AC2 abort exits 0 with the ledger gaining exactly one row.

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

- The abort-clean proof assumes mark-on-success ledger semantics (sibling TKT-174a); if 174a has not landed when this lane proves, the assumption is recorded in Verification, not silently relied on.
- No CI (TKT-172 `open`): all bars above run manually until CI lands (close-qualifier, not start-blocker).
- `migrate diff` stays missing (`unknown command "diff"`): owned by TKT-026; the render-and-transcribe interim stands per TKT-154:41.
