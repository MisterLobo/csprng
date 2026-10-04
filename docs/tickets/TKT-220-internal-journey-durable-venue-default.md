# Ticket: internal/journey tests default to the DURABLE cluster — arm the venue or refuse

- **Type:** bugfix
- **Priority:** P2
- **Tags:** database, backend
- **Status:** open
- **Responsible agent:** database-lead
- **Agents (lifecycle):** project-manager (author/cutter); database-lead (implementer, pending); testing (pending); QA (pending); closer (pending)
- **Created:** 2026-10-05
- **Linked sessions:** `docs/sessions/2026-10-05.md`

## Goal

`go test ./...` in `apps/core` — the module-wide command TKT-218b's AC9 names as its
pass bar and the repo's standard gate command — stops writing to the DURABLE
cluster at `localhost:5432`. `internal/journey`'s Bun adapter integration test
either runs against an explicitly armed venue (the disposable `pgtest` scratch on
**15432**, per house rules) or fails loud / skips with the arming instruction. It
never reaches 5432 by default, and it leaves no residue on whichever venue it does
use. The two orphaned `test-integ-%` tenants it already created on the durable
cluster are triaged by a named owner rather than left ambiguous.

## Background / context

Discovered and measured during the TKT-218b gates by `backend-testing`
(`docs/tickets/TKT-218b-split-procedure-build.md:141`, §7), who also corrected
their own earlier "never 5432" wording: that claim was true of the `s5split`
rehearsal bars but **not** of the module-wide `go test ./...`, which reaches 5432
through `internal/journey`. `database-qa` independently reached the same conclusion
and declined to run the module-wide suite for this reason.

The defect is one file —
`apps/core/internal/journey/store_bun_adapter_integration_test.go`:

- **line 21** hardcodes `postgres://csprng:csprng@localhost:5432/csprng?sslmode=require`
  — the DURABLE cluster. There is **no skip guard, no build tag, and no arming env**.
- **line 17**'s comment claims "Uses DATABASE_URL", which is **false**: line 21 does
  not read `DATABASE_URL` or any env var at all. A future agent trusting that comment
  would wrongly believe the venue is configurable.
- The test body **writes**: a tenant INSERT (`:48`), an invitation INSERT (`:86`),
  a tenant UPDATE (`:145`), an idempotency-record INSERT (`:119`) — and runs **DDL**:
  `CREATE TABLE IF NOT EXISTS public.idempotency_records` plus `CREATE INDEX IF NOT
  EXISTS idx_idempotency_op_key` (`:101-113`) against the durable cluster's `public`
  schema.
- There is **no teardown**: the `test-integ-<hex>` tenant (`:39`) is never deleted, so
  every run leaves a tenant, an invitation, and an idempotency row behind.

Measured side effect: the durable cluster holds 3 `test-integ-%` tenants. By
`created_at` correlation against run-log mtimes, **`test-integ-ff824bbd` (16:30:16
UTC)** and **`test-integ-2ad28007` (16:37:57 UTC)** were created by
`backend-testing`'s two `-count=1` module-wide runs;
`test-integ-9dd87a4b` (15:48:30 UTC) predates that gate. `backend-testing`
**deliberately did not delete** them — a delete is another write to a venue it was
told never to touch — and reported them for an owner instead. That restraint is
correct and this ticket preserves it: see AC5.

`internal/journey` is the **only** module package that opens a durable connection.
`internal/booking` and `internal/db` take the armed `CSPRNG_RLS_TEST_DATABASE_URL`
(15432); `cmd/admin`'s tests use deliberately unroutable hosts.

The fix precedent already exists in-repo and should be followed rather than
invented: `apps/core/internal/s5split/venue_test.go:65-85` (`s5VenueDSN`) refuses to
run unless `CSPRNG_RLS_TEST_DATABASE_URL` is set, `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1`
is set, and the DSN port is literally `15432` — `t.Fatalf` otherwise, including
`"venue DSN names port %q, want 15432 — refusing (never 5432, never dev data)"`.

Recurrence precedent: `docs/tickets/TKT-141-tenant-isolated-identity.md:450` already
records that the dev DB "carries ~69 `test-integ-<hex>` tenants left behind by
`internal/db`'s live suite". The accumulation is unbounded and long-standing, which
is why AC4 requires residue to be **zero**, not merely "not on 5432".

## Scope

- In scope:
  - `apps/core/internal/journey` — the venue default, the missing arming guard, the
    false `DATABASE_URL` comment, and the missing teardown.
  - Read-only census + triage disposition of the two `backend-testing`-reported
    tenants `test-integ-ff824bbd` and `test-integ-2ad28007`, plus a read-only count
    of the wider `test-integ-%` set on 5432 as the baseline for AC3.
- Out of scope / non-goals:
  - **Deleting anything from the durable cluster without a recorded owner decision.**
    AC5 is a triage AC with a named decider; it is not a cleanup licence, and this
    ticket does not authorise the write.
  - `internal/db`'s historical ~69 `test-integ-%` tenants (TKT-141 line 450). Separate
    precedent, separate census; recording it here so it is not lost.
  - A repo-wide sweep for other hardcoded-5432 test DSNs. This ticket is one lane,
    one close bar (`internal/journey`). A sweep is a follow-on if AC6's grep surfaces
    more than this package — recorded in Risks with the trigger named.
  - Any change to `internal/journey` **production** code (`store_bun_adapter.go`).
    Test-harness venue discipline only.
  - `sslmode=require` → `disable` as a general policy question; AC2 refuses 5432
    outright, which supersedes it for this file.

## Prerequisites

Per the template's live-infra rule — this ticket's proof needs two venues and a role.

- **Scratch venue (write target):** the existing disposable `pgtest` Postgres,
  `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`
  (role/database `csprngtest_app`/`csprngtest`, env `CSPRNG_RLS_TEST_DATABASE_URL`,
  Tilt resource `pgtest` port-forwarded on 15432). **Who provisions:** nobody —
  it already exists; `database-lead` asserts it before use
  (`pg_isready localhost:15432`), never creates a parallel venue. **Never 5432.**
  Note from AGENTS.md: `cmd/migrate` cannot apply the chain on this cluster (every
  database reports `SQL_ASCII`); the venue lane's own wiring is the route, and cluster
  encoding is not a side quest.
- **Durable venue (READ-ONLY probe only):** `localhost:5432/csprng`, the dev DSN the
  test hardcodes at `store_bun_adapter_integration_test.go:21`. Used **only** for
  `SELECT count(*)` style census queries to satisfy AC3. **STOP LINE:** if any AC
  appears to require a write, `DELETE`, or `TRUNCATE` on 5432, that is AC5's named
  owner's decision and it does **not** happen under this ticket's gates without that
  decision recorded first. If the durable cluster is unreachable, record the probe as
  unavailable and report — never substitute 15432's numbers as a proxy for 5432.

## Plan

1. Reproduce and pin the default: record the `test-integ-%` census on 5432 (read-only)
   and confirm `go test ./internal/journey/ -count=1` increments it. Confirms the
   defect is the default and not an artifact of one run.
2. Add the arming guard in `internal/journey`, modelled on the in-repo precedent
   `internal/s5split/venue_test.go:65-85`: refuse unless the DSN env is set, the arm
   env is `1`, and the port is `15432`; fail loud (or skip) with the arming
   instruction rather than falling back to a default DSN.
3. Correct the false `DATABASE_URL` comment at `:17` so it describes what the code
   actually does.
4. Add teardown so a successful armed run leaves zero `test-integ-%` residue
   (`t.Cleanup`, venue-scoped — never touching rows it did not create).
5. Triage the two reported tenants: read-only census of the full `test-integ-%` set,
   then a **named owner** records the disposition of `ff824bbd` and `2ad28007` in AC5.
   Reported, not cleaned, until that decision exists.
6. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage
   (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and
   static analysis (`go vet ./...`); record results in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA
   green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit`
   and flip `Status` in the same commit.

## Decision log (reasoning required)

| Date         | Decision | Reasoning | Alternatives rejected (and why) |
| ------------ | -------- | --------- | ------------------------------- |
| 2026-10-05 | **Filed as TKT-220, not TKT-219.** Number 219 was already taken. | `TKT-219-concurrent-atomic-commit-protocol.md` is a live `in-progress` parent with children `TKT-219a`, `TKT-219b`, `TKT-219c`, and `AGENTS.md` cites `TKT-219b` by name. Ticket numbers are a shared cross-referenced identity in this repo, so reusing one is a namespace collision, not a naming preference. Decisive: `scripts/gate-doc-integrity.mjs:1137-1152` raises **C16** (severity 1, REGRESSION, blocking) — "ticket number `TKT-219` is used by 2 files ... one index row cannot resolve two files" — so the requested filename would have failed the very gate this ticket must pass, and would have made `Refs: TKT-219` ambiguous against the other lane's commits. | `TKT-219-...` as instructed: fails the doc-integrity gate and corrupts a live parent's numbering. `TKT-219d` as a child of TKT-219: rejected — this defect has no parentage in the commit protocol; a `database`/`backend` venue bug filed under a `process`/`devops`/`architecture` parent would be a false structural claim and would corrupt that parent's subticket map. `TKT-220` (next free) keeps the slice independent and reversible. |
| 2026-10-05 | **Priority P2.** | Against the canonical band table (`docs/tickets/README.md:13-23`), the fit is P2 "Data-integrity risk in landed code — committed code can lose, corrupt, double-apply, or **fail to purge** data". Two clauses land squarely: the test **fails to purge** (a tenant + invitation + idempotency row per run, unbounded — TKT-141:450 already records ~69 such tenants from `internal/db`), and it runs **DDL against a durable schema** from `go test ./...` (`:101-113`). It is live now and unmitigated. **Sequencing urgency within P2 is high**, because it degrades a shared venue for every lane and because TKT-218b's AC9 bar is venue-unsafe until this lands. | **P0 rejected** — the P0 triggers are data exposed/destroyed/moved-incorrectly for a real party with no mitigating control. No P0 trigger fired: no cross-tenant read or write, no credential or key exposure, no tenant-isolation breach, no money moved. The writes are synthetic `test-integ-%` rows plus additive, idempotent `CREATE ... IF NOT EXISTS` DDL. P0 also says "Never for size or seniority", and a shared-venue hygiene breach is not a breach of a real party's data. **P1 rejected** — P1 is "a committed **product path** returns a wrong answer to a **real caller**"; this is test-harness code and there is no caller-facing contract wrong here. **P3 rejected** — P3 requires "nothing is currently broken", which is false: the durable cluster already carries measured residue and the standard gate command is unsafe to run today. **P1/P2 tension resolved toward P2 on the letter of the band, with urgency carried by sequencing** rather than by mislabelling the level — per the README, priority orders selection among open work and never overrides the ACs or the QA gate. |
| 2026-10-05 | **The two orphaned tenants are triaged, not cleaned, by this ticket.** | `backend-testing` correctly declined to delete them: a delete is a write to a venue it was told never to touch. Preserving that restraint matters more than closing the rows quickly, because a cleanup performed under a bugfix ticket's gates would launder an unauthorised write into a green check. So AC5 requires a **named decider** and a recorded disposition, and the gate order keeps the durable cluster read-only until that decision exists. | **Delete in this ticket** rejected — it would be an unauthorised write to the durable cluster performed by a QA gate, and it would set the precedent that venue residue may be cleaned by whoever notices it. **Leave both rows silently** rejected — an untriaged orphan is exactly the ambiguity that let this accumulate. **Fold the deletion into AC3** rejected — AC3 is a before/after count probe; mixing a write into it would make the pass bar unverifiable. |
| 2026-10-05 | **AC2 requires refusing 5432 even when explicitly armed**, not merely defaulting elsewhere. | A default-venue fix alone is defeatable: any future edit that reintroduces a fallback DSN would pass it. Refusing a 5432 DSN outright converts the venue rule from a convention into an enforced invariant, and it is directly runnable — the arming DSN can be pointed at 5432 and the refusal observed. This is the regression test that would have caught the original defect. | **Fix the default only** rejected — defeatable by a future fallback edit, and leaves the hardcoded credential string in place. **Assert only that the port is not 5432 by string inspection** rejected — greps do not fail loud at runtime, and the defect is a runtime connection. |
| 2026-10-05 | **Scope held to `internal/journey`; no repo-wide hardcoded-DSN sweep.** | One ticket = one lane = one close bar (template rule 4). A sweep would pull in `internal/db` and the TKT-141 residue, making the close bar unfalsifiable. The sweep is not dropped — AC6's grep is the **detector**, and its output is the named trigger for a follow-on ticket recorded in Risks. | **Sweep all packages now** rejected — unfalsifiable close bar and it would entangle TKT-141's separate historical census. **No sweep trigger recorded** rejected — that would lose the discovery permanently. |

## Acceptance criteria

<!-- AC STANDARD (2xx+; user directive 2026-09-30, binding on new tickets):
  1. Direct to the point: each AC names ONE checkable outcome, no compound
     conditions. If an AC needs "and", split it.
  2. Runnable + agent-verifiable: every AC carries its own pass bar — the
     exact command (or probe) and the expected output/exit code — so any
     agent can run it and paste the result. No AC may require a manual
     check by the user, an eyeball test, or "confirm in the UI by hand".
  3. No recursive ticket dependencies: an AC must never be satisfiable only
     by opening another ticket. Cross-ticket coordination goes in Scope/
     Risks as a named handoff with an owner, never inside an AC box.
  4. Decomposition: a big feature ticket MUST be broken into scoped
     dependent tickets first (parent keeps goal + map; children carry
     simple runnable ACs per rules 1–3), each independently landable and
     gateable. One ticket = one lane, one close bar.
-->

- [ ] **AC1 — with no venue armed, the test does not execute its body.** Bar:
  `cd apps/core && env -u CSPRNG_RLS_TEST_DATABASE_URL -u CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL go test ./internal/journey/ -run TestBunAdapterIntegration -count=1 -v`
  → the run reports `--- SKIP` (or a refusal naming the arm env) and prints **no**
  adapter-assertion output; no `psql` connection to 5432 is opened by the run.
- [ ] **AC2 — an explicitly armed 5432 DSN is refused, not honoured.** Bar:
  `cd apps/core && CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprng:csprng@localhost:5432/csprng?sslmode=disable' CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1 go test ./internal/journey/ -run TestBunAdapterIntegration -count=1 -v`
  → **non-zero exit** with a message naming port `5432` and refusing, mirroring
  `internal/s5split/venue_test.go:79-81`. The bar is a refusal, not a skip.
- [ ] **AC3 — a module-wide run leaves the durable `test-integ-%` count unchanged.**
  Bar: read-only census
  `psql 'postgres://csprng:csprng@localhost:5432/csprng?sslmode=disable' -tAc "SELECT count(*) FROM public.tenants WHERE slug LIKE 'test-integ-%'"`
  recorded before and after
  `cd apps/core && env -u CSPRNG_RLS_TEST_DATABASE_URL -u CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL go test ./... -count=1`
  → **the two counts are equal**, and both queries are `SELECT`-only. This is the AC
  that names the defect's measured side effect directly.
- [ ] **AC4 — an armed run leaves zero residue on the scratch venue.** Bar:
  `cd apps/core && CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1 go test ./internal/journey/ -run TestBunAdapterIntegration -count=1`
  followed by
  `psql 'postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' -tAc "SELECT count(*) FROM public.tenants WHERE slug LIKE 'test-integ-%'"`
  → **0**.
- [ ] **AC5 — the two reported tenants are triaged by a named owner; recorded as
  reported, NOT cleaned.** Bar: this AC carries a written disposition naming the
  deciding agent and the decision for each of `test-integ-ff824bbd` and
  `test-integ-2ad28007` (delete / retain / census-into-a-follow-on), appended to this
  ticket's `## Audit` with the date and the decider's name. Until that row exists the
  AC is **unticked and the rows stand untouched** — the durable cluster is not
  written to by this ticket's gates.
- [ ] **AC6 — no hardcoded 5432 DSN remains in the package.** Bar:
  `rg -n ':5432/' apps/core/internal/journey/` → **no matches**.
- [ ] **AC7 — the header comment no longer misstates the venue source.** Bar:
  `rg -n 'Uses DATABASE_URL' apps/core/internal/journey/` → **no matches**, and the
  comment at `store_bun_adapter_integration_test.go:17` describes the arming env that
  the code actually reads.

## Verification

_Gate evidence is recorded in `## Audit` as it is produced; this section carries the
reproduction baseline._

- **Defect reproduced from source, not inferred:** `store_bun_adapter_integration_test.go:21`
  hardcodes `postgres://csprng:csprng@localhost:5432/csprng?sslmode=require`; no
  `t.Skip`, no build tag, no `os.LookupEnv` anywhere in the file.
- **Writes confirmed present in the test body:** tenant INSERT `:48`, invitation
  INSERT `:86`, idempotency INSERT `:119`, tenant UPDATE `:145`, and DDL
  `CREATE TABLE IF NOT EXISTS public.idempotency_records` + `CREATE INDEX IF NOT
  EXISTS idx_idempotency_op_key` `:101-113`.
- **No teardown confirmed:** the `test-integ-<hex>` slug built at `:39` is never
  deleted or dropped anywhere in the 158-line file.
- **Measured durable residue** (as reported by `backend-testing`,
  `TKT-218b-split-procedure-build.md:141` §7, not re-measured by the cutter):
  `test-integ-ff824bbd` (16:30:16 UTC), `test-integ-2ad28007` (16:37:57 UTC) — both
  from its `-count=1` module-wide runs; `test-integ-9dd87a4b` (15:48:30 UTC) predates
  the gate. `database-qa` independently declined to run the module-wide suite for the
  same reason.
- **Precedent for the fix:** `internal/s5split/venue_test.go:56-57,65-85` — env
  `CSPRNG_RLS_TEST_DATABASE_URL`, arm env `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL`,
  literal port assertion on `15432`, `t.Fatalf` on every failure path.
- **Not done by the cutter, deliberately:** no connection to 5432 was opened, no
  tenant was created or deleted, and `test-integ-%` counts were not re-measured. The
  residue figures are quoted from the TKT-218b audit row, attributed as such.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

<!-- AUDIT RULE:
  - QA result MUST be logged here, not only in `## Verification`.
    Each gate row names the owner agent, the exact command, the exit
    code / output summary, and the date.
  - Row ORDER is the gate order: test → static → doc integrity → close.
    The doc-integrity gate is the FINAL gate and always sits immediately
    above the close-verdict row. It is READ-ONLY: it reports, it never
    edits, and every finding is classed REGRESSION (blocks) vs
    HISTORICAL-DISCLOSED (reported, never blocked, never rewritten) —
    a pre-existing finding is never a reason to rewrite history.
  - Every landing commit for this ticket MUST be listed here with its
    full SHA (`git log --format='%H %s'`) and one-line scope note.
    No SHA, no traceability; no traceability, no close.
  - The team-lead close verdict is a dated row citing the QA rows +
    the commit SHAs it closes on. Status flips to `done` only in the
    same commit that files this verdict.
-->

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |

## Risks / open questions

- **The AC9 bar is venue-unsafe until this lands.** TKT-218b's AC9 names
  `go test ./...` as its pass bar, and that command writes to 5432 through this test.
  Any lane running the module-wide gate before AC1–AC2 land adds another
  `test-integ-%` tenant per run. Sequencing note for the closer: this ticket does not
  gate TKT-218b's close, but TKT-218b's AC9 evidence should be read with AC3's finding
  in view. **Open question for the user:** whether lanes running the module-wide gate
  should be told to export the armed scratch venue (which makes the test skip cleanly
  today) rather than wait for the fix.
- **AC3's probe reads the durable cluster.** A `SELECT count(*)` is not a write, but it
  is a touch of a venue the house rules fence off. `database-qa` should own AC3's probe
  and record it as read-only explicitly, so the audit trail shows no write occurred.
- **AC5 has no decider yet — this is the ticket's one open dependency.** The
  disposition of `ff824bbd` / `2ad28007` needs a named owner; the candidates are
  `database-lead` (durable-cluster steward) or the TKT-218 brownfield lane's owner,
  since those rows sit in the same `public.tenants` the S5 census reads.
  **Question for the user:** who is the named decider? Until named, AC5 stays unticked
  by design — that is the intended behaviour, not an oversight.
- **Baseline contamination is broader than two rows.** TKT-141:450 records ~69
  `test-integ-%` tenants from `internal/db`'s suite, and 5432 currently holds at least
  3 from this test. Any lane that counts or diffs `public.tenants` on the durable
  cluster inherits a baseline it did not create. `internal/s5split` addresses tenants
  by explicit id or slug (not a blind sweep), so this is a census hazard, not a live
  mis-deletion hazard — stated precisely because the stronger claim is not supported.
- **Sweep trigger (named, so it is not lost).** If AC6's `rg` returns matches outside
  `internal/journey`, this ticket's scope is deliberately not widened; the finding is
  recorded as a follow-on for `database-lead` to cut. A single-ticket close bar is
  worth more than a sweep nobody can falsify.
- **Two orphan rows are not "two rows".** Each run also leaves an invitation and an
  idempotency record, so the durable cluster's contamination is wider than the
  `test-integ-%` tenant count AC3 measures. AC3's bar is deliberately scoped to the
  measured symptom; the wider residue census belongs to AC5's triage, not to AC3.
