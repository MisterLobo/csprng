<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-316aa — tenant-schema sentinel-row backfill (operator CLI verifier for `tenant_{tid}.orgs` sentinel + `tenants.class` discriminant) — child of TKT-316

- **Type:** feature
- **Priority:** P2
- **Tags:** backend, database
- **Status:** draft
- **Responsible agent:** project-manager (cutter) — **dispatch owed to the user; nothing below dispatches at this HEAD**
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-19T17:23); (pending) backend-dev (command surface + convergence pass); (pending) backend-lead (the models-pass extension at `apps/core/internal/models/tenant_*.go`); (pending) backend-testing; (pending) QA-static + code review; (pending) team lead (close verdict)
- **Parent:** [TKT-316](TKT-316-tenant-admin-onboard-mockup-family.md)
- **Linked ADRs:** [ADR-038a](../adr/ADR-038a-vertical-policy-subject-review.md) — D7/D8 (orgs sentinel CHECK — `{NULL, uuid.Nil}` exhaustive mapping `{NULL, '00000000-0000-0000-0000-000000000000'}`, `OrgsChecks` single source) · [ADR-011b](../adr/ADR-011b-tenant-offboarding-journey.md) — D8 (lifecycle pin extends uniformly under the byte-frozen parent)
- **Linked tickets:** [TKT-316z](TKT-316z-saas-lane-admit-and-walk.md) — the consuming build that introduces `tenants.class` at consuming-build dispatch (column, CHECK, gradient is far beyond the one column add) · [TKT-262a](TKT-262a-tenant-schema-backfill-cli.md) — the CLI-shape precedent at HEAD ("one implementation, two callers") at `apps/core/cmd/admin/backfill.go` and `apps/core/internal/backfill/backfill.go`
- **Created:** 2026-11-19
- **Linked sessions:** `docs/sessions/2026-11-19.md`

## Goal

When this ticket closes, an operator running `admin tenant backfill-sentinel --slug <slug>` (or `--all`) gets a per-slug one-line verdict — `result=sentinel-ok | sentinel-violation | missing-orgs | class-absent | class-checked` — showing whether the tenant schema satisfies the sentinel pin and, when `tenants.class` exists on `public.tenants`, whether the class column's value ∈ `{1,2}`. The CLI never rewrites any value; it verifies, surfaces, exits cleanly or non-zero with a one-line failure mode per offending slug. The mis-boundary is named closed-world: this is a **backfill support** for the sentinel discipline, not a repair button; never an editor; never a mutation.

## Requirements (binding implementation rules)

- **R1 — Verb and help surface exists and exits `0` on a well-formed venue.** The command `admin tenant backfill-sentinel` registers on the `tenant` cobra group (`apps/core/cmd/admin/backfill*.go`); `--help` prints `--slug`, `--all`, `--dry-run`; on a venue with zero tenants (or an absent `--slug` binding) exits `0` with `tenants=0`; a well-formed slug prints `sentinel-ok` per slug. Supersedes: none.
- **R2 — Both sentinel branches land as `sentinel-ok`.** Any row in `"tenant_<slug>".orgs` whose `tenant_id ∈ {NULL, '00000000-0000-0000-0000-000000000000'}` passes the probe (the exhaustive `{NULL, uuid.Nil}` CHECK, `000042_orgs_schema_carrier.up.sql` verbatim); the probe reports `sentinel-ok`; both branches are exercised by the test setup (insert-then-restore at cleanup). Supersedes: none.
- **R3 — A third UUID refuses fail-closed at both the CHECK and the probe.** The probe never reports `sentinel-ok` for a row whose `tenant_id ∉ {NULL, uuid.Nil}`; the `000042` CHECK (`OrgsChecks` single source) is the ground of refusal; no code path in this ticket mints a third value and no path reports an interloper as ok. Supersedes: none.
- **R4 — `--dry-run` prints and reads nothing.** In `--dry-run` mode (the default) no SQL is issued against any tenant schema; `--all --dry-run` exits `0`; the mode performs print-only. Supersedes: none.
- **R5 — A missing schema is reported, never created.** `--slug absent-slug` exits `2` with a one-line `missing-schema`-class verdict pinned in `## Implementation details`; `information_schema.schemata` has no match ⇒ usage-class verdict; the schema is never created, the table never created. Supersedes: none.
- **R6 — The probe never rewrites any row.** Zero `INSERT`, zero `UPDATE`, zero `DELETE` against any `tenant_*.orgs`, `tenant_template.orgs`, `public.tenants`, or any carrier this ticket names; grep of this ticket's diff for write verbs is empty; the lane is verification-only end to end. Supersedes: none.
- **R7 — The class leg is dormant until `public.tenants.class` exists at dispatch.** The leg short-circuits behind an `information_schema.columns` existence probe; absent ⇒ the lane logs the pinned deferral line and emits no class-verdict and no audit row. Supersedes: none.
- **R8 — Exit codes are pinned and suffice.** `0` = every probed slug passes; `1` = any non-pass verdict (including probe timeout); `2` = usage (both flags set, unknown slug, verb error); `--dry-run` exits `0`; `--help` exits `0`. Supersedes: none.
- **R9 — Partial failure is reported, never smeared.** `failed=N ≥ 1` yields exit `1` with per-slug lines intact; a timeout slug carries the probe-timeout token, never a fallback pass; other slugs keep normal verdicts; strict per-slug binary results. Supersedes: none.
- **R10 — No shared-implementation boundary leaks.** `internal/backfill/` gains the sentinel probe only; `apps/core/internal/models/` has zero diff under this ticket; `go test ./internal/backfill/ -run Sentinel` is the pinned evidence. Supersedes: none.

## Background / context

Measured at HEAD (`git rev-parse HEAD` = the commit of this section), not asserted:

- **The sentinel pattern exists at HEAD at two binding sites only**: (i) the migration at `apps/core/migrations/000042_orgs_schema_carrier.up.sql:80` declaring `CONSTRAINT orgs_tenant_id_sentinel_chk CHECK (tenant_id IS NULL OR tenant_id = '00000000-0000-0000-0000-000000000000')` — exhaustive over `{NULL, uuid.Nil}`; (ii) the Go single source `apps/core/internal/models/orgs.go` carrying the same CHECK verbatim as `OrgsChecks`, consumed by `EnsureTenantSchema` via the `tenantExtraChecks()` registry. Both byte-frozen at this HEAD by ADR-038a D7/D8.
- **Rows form at `CreateTenant`** (`apps/core/internal/journey/service.go:530`) — the only transaction at HEAD that inserts into `public.tenants`; the consuming build of TKT-316z (Phase 1 admission seam) will insert into `tenant_{tid}.orgs` at the **same commit boundary** (`EnsureTenantSchema` then `CreateTenant` — never split).
- **`EnsureTenantSchema` already converges the schema** (the table exists with CHECK in every materialised tenant schema; `MakeMmutable`-style pins unnecessary). What this backfill verifies is missing rows: a tenant schema whose `orgs` table has zero rows at HEAD is **not a runtime defect today** (CreateTenant will mint one at dispatch-time), but it would be a defect at the consuming build's dispatch boundary — every existing tenant schema would lack an explicit `orgs` row, and the consuming build's `class` invariant would silently assume one exists.
- **`public.tenants.class` discriminant does not exist at HEAD.** No column, no CHECK, no consumer. Pinned at TKT-316z: `tenants.class ∈ {1=tenant-as-org, 2=tenant-market-operator}` closed two-value enum — a model declaration. A `backfill class-discriminant` half of this ticket is therefore **dormant until the consuming build's dispatch lands the migration** — at that point the same CLI grows a second midnight-half: it verifies every tenant row to have `class ∈ {1,2}` and pins the per-row verdict.
- **No backfill CLI for this pin exists at HEAD**; `grep -rn "backfill-sentinel\|backfill_class\|backfill-sentinel-rows" apps/core apps/ops docs/tickets docs/adr | head` returns zero at HEAD (verified this session). The backfill-columns command exists (`TKT-262a`, `apps/core/cmd/admin/backfill.go`) and is the shape precedent: thin cobra handler, `apps/core/internal/backfill/backfill.go` shared logic, the "one pass, two callers" rule.
- **No auto-converge-on-boot shape rides this lane** — never an env-gating here; never a CSPRNG_AUTO_BACKFILL-shaped dev hook; never a silent CI restart. This is operator-run; the dry-run is the default and the apply mode is explicit; existing `automigrate` is not affected.

## Scope

- In scope:
  1. New CLI command at `apps/core/cmd/admin/backfill.go` (or sibling `cmd/admin/backfill-sentinel.go`): `admin tenant backfill-sentinel [--slug|--all] [--dry-run]` registered on the `tenant` cobra group.
  2. New testable package at `apps/core/internal/backfill/sentinel.go`: `Probe(ctx, db, slug) Result`, `ProbeAll(ctx, db) []Result`, verdict closed set `{SentinelOK, SentinelViolation, MissingOrgs, ClassOK, ClassMissing, ClassViolation}`.
  3. Output shape: `slug=<slug> result=<verdict>` per line and `backfill-sentinel done: tenants=<n> ok=<a> violation=<b> missing-orgs=<m> violations-flagged=<k>` summary.
  4. Exit codes (pinned): `0 = ok` · `1 = runtime failure` · `2 = usage` (verb error, both flags set, unknown slug).
  5. The verifier **never rewrites a row**. The CHECK is the database's job to enforce; this ticket's only responsibilities are: probe, verdict, print, exit code. If `--all` and one slug fails, `0 ⇒ 0 failures; 1 ⇒ 1+` (partial failure handled the same way backfill-columns does).
  6. `--dry-run` mode (default in CI discussions) prints and reads nothing.
  7. `public.tenants.class` discriminant is **not** in scope at this cut; it is pinned for the consuming build's dispatch and this ticket does not cut its column/CHECK/migration; the `class-*` verdict values are accepted at the run boundary but are gated by an explicit `if class column present` branch — every code path it adds is pin-licensing new, never runtime load-bearing yet.
- Out of scope / non-goals:
  - **No mutation of any row.** Its primary contract. Never a `UPDATE tenant_xxx.orgs` form; never `UPDATE public.tenants SET class = ...`.
  - **No migration.** Zero columns, zero rows, zero tables are added at this cut.
  - **No row insertion at the consuming build's dispatch minute.** The schema-cut dispatch path stays inside `CreateTenant` at the consuming build only — never duplicated here.
  - **No bypass of the database CHECK.** If verification fails, the operator reads the result and the database refuses the row; this ticket adds no other gate.
  - **No auto-trigger on `provision-catalog`, `migrate`, `seed`, or `backfill-columns`.** This lane is operator-run only; never recursive.
  - **No tenant creation path.** Never mints a row.

## Implementation details

- **Command surface (exact).** `admin tenant backfill-sentinel` registered on the existing `tenantCmd` group. Flags mirror `backfill-columns`: `--slug` (one tenant), `--all` (list all slugs from `public.tenants` joined with all schema names via `pg_namespace.nspname = 'tenant_<slug>'`), `--dry-run` (default true at this cut; explicit `no` opt-in for live probe to skip `information_schema` queries if desired), `--help`. No env-flag mirror.
- **Exit codes (exact).** `0` = no slug failed verification. Any non-pass verdict on any queried slug = `1`. Usage errors / missing args / unknown slug = `2`.
- **Output shape (exact, one line per slug plus a summary line).** Probe mode: `slug=<slug> result=sentinel-ok|sentinel-violation|missing-orgs-table|class-ok|class-violation`. Summary line: `backfill-sentinel done: tenants=<n> sentinel-ok=<a> sentinel-violation=<b> missing-orgs-table=<c>` plus, when the class dispatch has landed at the venue: ` class-ok=<a> class-violation=<b> class-missing=<m>`.
- **The operation (exact calls, per slug).** `db.NewSelect().Columns("id","tenant_id").Model(&models.Orgs{}).ModelTableExpr("(\"tenant_"+slug+"\").orgs").Limit(1).Exec(ctx)` → check the row exists & `tenant_id` matches CHECK; then `ctx = context.WithTimeout(ctx, 5*time.Second)`, fail closed on timeout to `result=probe-timeout` (never a pass; otherwise the CLI lies).
- **Logic placement.** `apps/core/cmd/admin/backfill-sentinel.go` (cobra only); `apps/core/internal/backfill/sentinel.go` (testable logic); the `internal/backfill` package carries this verification and exports only what `cmd/admin` needs.
- **The class discriminant is INACTIVE at cut.** A `class column check` is gated by a single early-return `SELECT column_name FROM information_schema.columns WHERE table_schema='public' AND table_name='tenants' AND column_name='class'`. Until the consuming build dispatch lands `000058`; until then, class-verdicts are never printed.

## Plan

1. Cut under this ticket (parent TKT-316): "cut the three owner lanes + this command shell first; then the convergence probe; then exit codes; then dry-run smoke tests on pgtest."
2. After dispatch: backend-dev implements (cut sentinel verification first, then exit codes, then dry-run, then the class-gate pin).
3. After: testing runs the named venue tests below; qa static + lead-review at the A-floor; doc-integrity at the end; team lead close.

## Acceptance criteria

- [ ] **AC1 — `admin tenant backfill-sentinel` exists and exits 0 for any well-formed schema.** (R1) Help output includes the flags; running on the venue at pg-15432-with-no-rows lands `slug=<none> result=sentinel-ok` only for slugs that exist as schemas; running on a void venue lands `tenants=0` and exits 0.
- [ ] **AC2 — every sentinel \{NULL, uuid.Nil\}-pair row passes the CHECK and the probe reports `sentinel-ok`.** (R2) Probe a known-seeded tenant schema with both sentinel branches exercised: `INSERT INTO tenant_{slug}.orgs (id, tenant_id) VALUES ('orphan-test', NULL)` lands both verdicts; restore at cleanup.
- [ ] **AC3 — any third UUID is refused fail-closed at both the CHECK and at the probe.** (R3) `INSERT ... '11111111-1111-1111-1111-111111111111'` returns the CHECK refusal; the probe would emit `result=sentinel-violation` instead of `sentinel-ok` if an interloper present.
- [ ] **AC4 — `--dry-run` prints and reads nothing.** (R4) `admin tenant backfill-sentinel --all --dry-run` exits 0 without writing or reading any row.
- [ ] **AC5 — missing schema is reported, not created.** (R5) `admin tenant backfill-sentinel --slug absent-slug` returns exit 2 with `result=missing-schema`.
- [ ] **AC6 — no row is ever rewritten by the probe.** (R6) grep `application-write markers` from the diff: zero `INSERT INTO tenant_*.orgs` calls from this ticket; zero `UPDATE`; verification-only.
- [ ] **AC7 — `tenants.class` path gated** (if column exists at the venue dispatch check). (R7) Either class-verdict prints (when the column exists) or the lane logs `class-monitor-deferred: dispatch-hazard landed at the consuming build` and no audit row written yet.
- [ ] **AC8 — exit codes pinned exactly.** (R8) --dry-run may exit 0 always; apply (real) exits 0 if and only if every probed slug passes; non-pass 1; usage 2.
- [ ] **AC9 — partial failure resilient.** (R9) `--all --dry-run` reports `failed=N` for any probe-timeout slug; other slugs report normal; `failed≥1` yields exit 1.
- [ ] **AC10 — no shared-implementation boundary leaks.** (R10) `go test ./internal/backfill/ -run Sentinel` is the only file modified in `internal/backfill/`; `apps/core/internal/models/` has zero diff.

## Decision log

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-19 | **Cut as `TKT-316aa` under the TKT-316 family as a feature child of the SaaS-lane lane; `SentinelOK` is the lane's first verdict shape; draft at cut — dispatch owed** | User ruling 2026-11-19 (verbatim): "cut the ticket for this backfill support" and "this should be under 316 eg 316aa". Cut as a feature under TKT-316 for the same dispatch reason as TKT-316z; never dispatched now; in-out-scope pinned with full pinning so that when the consuming build dispatch happens this lane has its own close bar. | Tag as regression fix (rejected — not a regression fix; a capability gap at HEAD); cut it in a different ticket (rejected — 316aa is the exactly-pinned slot left) |
| 2026-11-19 | **The lane never rewrites any row — only verifies (R6)** | The sentinel pin exhausts at `{NULL, uuid.Nil}`; the database CHECK refuses third values; the consuming build's dispatch boundary is for `CreateTenant`-time writes; this ticket runs at ops-time and its ONLY outcome class is exit codes + printed verdicts — never shape changes. | Reuse of `EnsureTenantColumns`-shaped additive-fix (rejected — sentinel never adds a column); batch mode (rejected — operator-scope only, never automated) |
| 2026-11-19 | **`tenants.class` path stays dormant at cut** | The class discriminant lands at the consuming build's dispatch, not at this lane's cut; the column does not exist at HEAD; this ticket's AC4-7-10 reference it only after column existence at the consuming-build dispatch-boundary. The lane is cut such that three phases remain identical at HEAD and only one dispatch admits the class check. | Building against a column that never landed (rejected — speculative; admits no verification until actually dispatched); deferring the CLI to a sibling ticket (rejected — the command surface is useful now for verifying the 000042 sentinel pin) |
| 2026-11-19 | **Sentinel never `uuid.Nil → NULL` and never `NULL → uuid.Nil`** | Both sentinel values are valid at dispatch; the lane never mutates either — backfill is verification-only by construction; that's the only invariant a backfill of a CHECK-pinned column has authority to assert from outside the database. | Leveraging the probe to repair (rejected — repair invites corruption; the CHECK forces caller to go through dispatch) |
| 2026-11-19 | **F-OWNERSHIP — TKT-316aa owns the backfill for this build family (user ruling verbatim 2026-11-19: "316aa owns the backfill")** | Recorded at the moment of the ruling; verification-only at this cut is unchanged — never rewrites, never inserts, never widens at this cut by any reading of that sentence. The consuming build (TKT-316z) never grows a backfill of its own; any legacy-row remediation (class re-pin, sentinel verification) rides this ticket under operator-explicit pins. The paired attribution in the ruling ("...once it lands frozen web path will fail expectedly") is **void by addition** — superseded same-session by "A1 — This lane enforces; web untouched (Option A as ruled)" recorded at ADR-027a `40e8f8e2` D14 and at TKT-316z; the frozen web lane is untouched in effect. This ticket stays verification-only through the build; the mutation shape, if ever ruled, lands as its own dated ruling row here, never invented from this note. | Staying silent in-file (rejected — the next reader looks here for the owner); treating the one-line ruling as an implicit license to mutate (rejected — verification-only at this cut; mutation shape owes its own explicit ruling) |
| 2026-11-19 | **F-CORR-STRUCT — F-OWNERSHIP row was deleted in the same edit that added F-STRUCT (author's slip); restored by addition here; F-STRUCT retained** | The edit that added the F-STRUCT backfill row replaced the F-OWNERSHIP row instead of appending after it — a landed decision-log row was destroyed, violating the append-only rule. This row restores F-OWNERSHIP byte-verbatim by addition above and records the deletion event so the log never claims integrity it did not hold at that moment; F-STRUCT (Requirements backfill) stands as appended. Corrections are by addition, never by erasure. | Silently re-inserting F-OWNERSHIP with no correction row (rejected — hides the defect event; the log must carry its own scars); deleting F-STRUCT instead (rejected — the backfill was owed; both rows stand) |
| 2026-11-19 | **F-STRUCT — Requirements section backfilled at the user's direct flag ("316z has Requirements section as templated but not aa/ab"); R1–R10 defined to match the ACs verbatim; never renumbered** | Standing REQUIREMENTS RULE (2026-11-18): every ticket cut from the template carries the section; new tickets missing it are defective at cut. The cut's ACs cite `(R1..R10)` — the cited target did not exist; the cut was defective at cut time. This row backfills the section immediately after the user flag: R-rows defined so each verifies its cited AC exactly as written; zero ACs edited, renumbered, or retracted; every row carries `Supersedes: none`. The index discoverability pin holds (TKT-316aa committed at `09f9535c` with its index row this session). | Leaving the citations dangling (rejected — ACs citing non-existent Requirements are exactly the "no AC cites no Requirement ⇒ verifies nothing binding" failure the rule exists to kill); renumbering ACs to match R-rows (rejected — append-only; ACs never renumbered); authoring Requirements that don't bind the ACs as cut (rejected — decoration, never law) |

## AC waivers

None.

## Verification

```
<venue-state pinned at cut — never mutated; mutability filters marked>
psql 'postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' \
  -c "SELECT id, tenant_id FROM tenant_template.orgs ORDER BY id"   → 0 rows
```

## Audit (QA result + close-out)

To be written at dispatch. Template present.

## Files touched (TKT-316aa)

| File | Date | Commit |
| ---- | ---- | ------ |
| (cut commit — TBD) | | |

## Risks / open questions

- The class-discriminant pin (`tenants.class`) is landed at the consuming build only at its dispatch — never at cut; this ticket's class-gate AC7 admits only when the consuming build ships the column; until then every codepath short-circuits.
- `--all` at HEAD maps every `pg_namespace.nspname` prefixed `tenant_` — every schema that exists — including foreign-test schemas; no operator-lane hide-by-default mode exists at this cut; that's intentional ("if you don't want to look at foreign schemas, look at exactly one slug").
- No env-var override; never re-runs autonomously; never persistent state; never recorded on disk beyond the operator's console.
- The probe's coverage claim: "slugs-verified" is a strict-quorum probe — every verified slug is a binary verdict, never a sample — never partial at the slug level.
