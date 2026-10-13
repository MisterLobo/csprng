# Ticket: per-suite venue isolation on the shared pgtest pod

- **Type:** feature
- **Priority:** P4
- **Tags:** database, backend, devops
- **Status:** open
  (`qa` = in QA/testing before close per the source-change gate; `closed` = canceled, superseded by another ticket, or merged — always record why)
- **Responsible agent:** database-qa
- **Agents (lifecycle):** project-manager (author/cutter); database-qa (implementer, pending); backend-testing (testing, pending); backend-qa (QA, pending); supervisor (closer)
- **Created:** 2026-10-13
- **Linked sessions:** `docs/sessions/2026-10-13.md`

## Goal

Venue-coupled Go suites stop sharing one `csprngtest` database on the shared pgtest pod (port 15432): each suite gets a fixed per-package database with extensions inherited from `template1`, derived DSN plus drop-at-start for determinism, and a per-DB poison latch — so a poisoned package blocks only that package and recovery is drop + recreate that DB, never a pod recycle.

## Background / context

- **Precedents (cited, not duplicated):** [TKT-251](TKT-251-pgtest-age-image.md) — the AGE ext-init.sql initdb-branch pattern (numbered init file + ConfigMap mount, bootstrap-superuser context, fail-loud), role-flags-untouchable boundary, and `f,f` assert shape. [TKT-266](TKT-266-pgtest-vector-ext-init.md) — the vector-install parity slice, file-content-only close bars, and the coordinated-recycle follow-up shape (including the post-recycle finding that AGE-installed venues trip `censusCatalogSQL`, owned by the suite owner).
- **Supervisor-decided design (context, not a decision of this ticket):** per-PACKAGE databases on the shared 15432 pod (fixed names per suite, e.g. one DB per suite); extensions inherited from `template1` — install vector+age into `template1` at initdb so `CREATEDB` inherits, with no privilege change to the NOSUPERUSER test role; creating DBs needs a provision step — either init-pre-created DBs owned by the test role via `ALTER DATABASE ... OWNER` (owner is not superuser, RLS posture intact) or a narrow `CREATEDB` grant — implementer decides with reasoning; suites derive DSN per package + drop-at-start for determinism; the poison latch becomes per-DB (a poisoned package DB blocks only that package; fix = drop + recreate that DB, never a pod recycle).
- **Current coupling (grounded, not re-probed):** `apps/core/internal/db/rls_integration_test.go:116`, `apps/core/internal/booking/bun_store_integration_test.go:44`, `apps/core/internal/s5split/venue_test.go:56`, `apps/core/internal/s5campaign/venue_test.go:59`, plus `apps/core/internal/graph/isolation_test.go:41` and `apps/core/internal/ranking/isolation_test.go:30` all read the single `CSPRNG_RLS_TEST_DATABASE_URL` naming `csprngtest` — one poisoned run blocks every suite and recovery today is a shared-state pod recycle.
- **Parent:** none — standalone test-infra ticket (no parent, no subticket axis; one lane, one close bar). Per-suite adoption beyond the pilot is a named handoff list (AC4), not subtickets of this ticket.

## Scope

- In scope:
  - Shared per-package venue helper (one package path, named funcs) deriving a per-package DSN from the venue base URL plus drop-at-start.
  - `template1` carrying vector+age via the initdb-branch mechanism (`infrastructure/kustomize/infra/pgtest/ext-init.sql` and/or its ConfigMap wiring), so `CREATEDB` inherits both extensions with no test-role privilege change.
  - DB-provision step (init-pre-created DBs owned by the test role via `ALTER DATABASE ... OWNER`, or a narrow `CREATEDB` grant) — implementer picks one with a dated Decision-log row naming the rejected alternative and why.
  - Pilot adoption: the `internal/db` RLS suite uses its per-package DB.
  - Named per-suite adoption follow-ups for booking / s5split / s5campaign / graph (handoff list only — not implemented here).
- Out of scope / non-goals:
  - Pod recycle discipline changes — REJECTED here: recycle stays separately coordinated shared-state work.
  - Durable cluster (5432) — scratch venue (15432) only; never fall back to 5432.
  - Test-role SUPERUSER / BYPASSRLS — untouchable (load-bearing for RLS evidence); AC5 re-asserts `f,f`.
  - Rewriting any suite's assertions — harness semantics unchanged; only the venue derivation moves.
  - Provisioner flip / percona parity — not this ticket.

## Prerequisites

WHAT infra: the sanctioned scratch venue — DSN `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` (role `csprngtest_app` NOSUPERUSER NOBYPASSRLS); Tilt resource `pgtest` (port-forward 15432); init mechanism `infrastructure/kustomize/infra/pgtest/` (ext-init.sql + ConfigMap mount, bootstrap-superuser context).
HOW to reach it: probe first — `pg_isready -h localhost -p 15432` (or `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -c 'select 1'`). A closed port normally means the `pgtest` pod is not scheduled, not that the venue does not exist.
WHO provisions it: database-qa owns the helper + pilot wiring (this ticket); the `pgtest` pod lifecycle stays separately coordinated (activation recycle, if needed for the `template1` change, is a follow-up with explicit user instruction, never inline).
STOP LINE: if 15432 is unreachable, record the missing path and STOP — never fall back to 5432 (durable cluster; isolation tests there assert nothing), never improvise a role, database, or port. Per hard rule 5, any kubectl/Tilt recycle runs ONLY on explicit user instruction — this ticket plans no recycle inline.

## Plan

1. Add the shared per-package venue helper (owner: database-qa): one new package `apps/core/internal/testvenue/venue.go` with `DSNForPackage` (derive per-package DSN from the venue base URL) + `MustDropAndRecreate` (drop-at-start for determinism); no suite rewrites in this step.
2. Carry vector+age on `template1` via the initdb-branch path (owner: database-qa): `CREATE EXTENSION IF NOT EXISTS vector;` + `CREATE EXTENSION IF NOT EXISTS age;` against `template1` in the initdb mechanism (ext-init.sql and/or its ConfigMap wiring, bootstrap-superuser context, fail-loud convention); role-init untouched; role flags untouched.
3. Provision the per-package DBs (owner: database-qa): implement ONE of — init-pre-created DBs owned by the test role via `ALTER DATABASE ... OWNER`, or a narrow `CREATEDB` grant — and record the pick with reasoning plus the rejected alternative in the Decision log.
4. Pilot the `internal/db` RLS suite on its per-package DB (owner: database-qa): wire the suite opener to the helper; suite assertions unchanged.
5. Record the per-suite adoption handoff list (owner: database-qa): booking / s5split / s5campaign / graph named in `## Verification` as follow-ups — listed, never implemented here.
6. QA gate (owner: testing + QA agents): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`) and static analysis (`go vet ./...`); record results in `## Audit`.
7. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit. Closer appends one marker line per suite in `## Verification` when its owner accepts the handoff.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-13 | Cut at Priority P4 with database-qa responsible and supervisor closer | P4: test-infra that unblocks currently-red venue gates (per-suite poisoning blocks every suite today) — urgency without a live-path defect. database-qa: the harness owner — it owns the venue-asserting suites and the RLS gate evidence, and this change is harness + venue wiring with no product-behavior change. Supervisor closes: cross-suite venue change needs a non-author close | backend-lead as responsible (rejected: no product API/contract work here — the slice is harness + init SQL, which is the QA-harness lane's home); P5 (rejected: the venue-gate reds are live blockers today, not routine enablement) |
| 2026-10-13 | Pilot on the `internal/db` RLS suite, not booking/s5split/s5campaign/graph | The db RLS suite is the smallest venue-coupled suite and owns the RLS gate evidence itself — piloting there proves the helper + template1 + provision chain on the suite whose green is the evidentiary bar, while the four heavier suites adopt via named follow-ups without gating this close | Pilot on booking or s5campaign first (rejected: larger suites with their own flakes would tangle venue proof with suite-internal coupling); adopt all suites inline (rejected: five suites, five reds — one ticket, one close bar) |
| 2026-10-13 | Fixed per-package DB names with a documented serial-per-package caveat | Fixed names keep DSN derivation mechanical (a pure function of package name, greppable in every AC bar); concurrent same-package runs collide by construction, so the ticket documents serial-per-package rather than building name-minting machinery no suite asked for | Random/UUID-suffixed DB names per run (rejected: ungreppable, accumulates stale DBs, and solves a parallelism pattern no suite runs today) |
| 2026-10-13 | Fix AC4 bar to section-scoped decidable count per pre-flight round 1 | Whole-file grep n counts lines so one line holding all four suite names yields one hit and the inside Verification scope was unenforced by the command | Whole-file grep count retained (rejected: unsatisfiable as written and unscoped to the Verification section) |
| 2026-10-13 | Fix AC4 bar to count close-time handoff acceptance markers per pre-flight round 2 | Old section-scoped suite-name count passed on draft text because the pending Verification sentence already names all four suites so the bar was non-discriminating and close-time markers that cannot exist yet restore fail-now | Suite-name count retained (rejected: passes pre-implementation so it cannot gate close) |
| 2026-10-13 | Provision pick: narrow `GRANT CREATEDB TO csprngtest_app` in ext-init.sql, riding the same initdb moment as the extension installs | CREATEDB is a role attribute (pg_authid.rolcreatedb), cluster-wide and database-independent — it is not SUPERUSER and does not touch rolsuper or rolbypassrls, so the NOSUPERUSER NOBYPASSRLS posture the RLS evidence depends on is untouched (AC5 re-asserts f,f). Database-granular drop-at-start requires CREATE DATABASE, which requires CREATEDB or superuser; superuser is untouchable. The grant rides the bootstrap-superuser context of ext-init.sql — the sole superuser moment this venue uses — same file, same initdb moment as the template1 seeding | Init-pre-created per-package DBs owned by the test role via ALTER DATABASE ... OWNER (rejected: the suite harness needs drop-at-start per run, which needs CREATE DATABASE — the owner cannot drop and recreate its own database without CREATEDB, so pre-creation alone does not remove the grant need); broader GRANTs (rejected: anything beyond CREATEDB widens the attack surface on a shared pod with no compensating need) |
| 2026-10-13 | Implement per-suite isolation build: testvenue helper package, template1 seeding, db RLS pilot | The helper derives a fixed per-package DSN (DSNForPackage) and drops/recreates from template1 at start (MustDropAndRecreate); template1 carries vector+age plus the ag_catalog USAGE grant so per-package DBs inherit the full venue posture; the db RLS pilot wires its opener to the helper with assertions unchanged. The ag_catalog grant MUST run on template1 (not just csprngtest): schema ACLs are per-database (pg_namespace.nspacl) and CREATE DATABASE ... TEMPLATE copies them, and TKT-251 established the grant is required (PUBLIC holds no USAGE on ag_catalog after the AGE install) — the hypothesis that the grant is moot on template1 holds for the CREATEDB role attribute but not for object ACLs | Skip the template1 ag_catalog grant (rejected: follow-up AGE suites cannot resolve ag_catalog objects on their per-package DBs); per-suite extension installs (rejected: duplicates the template1 inheritance the ticket exists to provide) |
| 2026-10-13 | Promote draft→open and implement after pre-flight ACCEPT (3 passes, Lane A ACCEPT, Lane B CONFIRMED) | Pre-flight loop cleared per the standing draft-ticket gate: both read-only lanes return ACCEPT, so the AC1-AC5 bars are fixed and the slice (testvenue package, ext-init.sql, db pilot, ticket) is reviewable as specified | Hold in draft past a cleared loop (rejected: the loop is the promotion gate; clearing it is the promotion condition) |
| 2026-10-14 | Live-half recycle EXECUTED (user-directed): post-init asserts green, then BLOCKED downstream on a latent migration defect — 000032 cannot apply on any venue. Recorded as blocking follow-up, not fixed here. | post-recycle probes on 15432 (fresh pod): template1 carries age 1.8.0 plus vector 0.8.6 (the committed init-file mechanism, not hand-runs); rolcreatedb=t (per-package DB creation now possible); rolsuper=f, rolbypassrls=f (AC5 posture intact). Pilot run then failed at migration 000032 with `column does not have dimensions (SQLSTATE 22023)`: reproduced read-only — pgvector 0.8.6 rejects EVERY HNSW index on an unconstrained `vector` column (`vector(1536)` + hnsw works). Root cause: 000032 (TKT-106b, Bun-transcribed from `Embedding []int32,type:vector` — no dimension) was NEVER successfully applied on this venue; the earlier permission error masked it. Fixing it is a dimension DECISION (bge-768 vs 1536 per table-schemas.md:380 vs ADR-018h open) plus a model/migration change in TKT-106b's scope — not this ticket's, and inventing a number would violate the evidence rule | Adding a hardcoded dimension to 000032 here (rejected: picks a dimension the 106b lane has not decided, and 000032's up is immutable once applied — although it never applied here, another venue could have it); skipping 000032 in the harness (rejected: hides a real chain defect, and the RLS census asserts the FULL chain); reverting to shared csprngtest (rejected: abandons the ticket's isolation purpose) |

## Acceptance criteria

- [ ] AC1 — shared per-package helper exists: `grep -n 'func DSNForPackage\|func MustDropAndRecreate' apps/core/internal/testvenue/venue.go` → at least two hits (both funcs), exit 0.
- [ ] AC2 — `template1` carries vector+age: `psql "postgres://csprngtest_app:csprng-dev@localhost:15432/template1?sslmode=disable" -c "SELECT extname FROM pg_extension WHERE extname IN ('vector','age');"` → two rows (`age`, `vector`), exit 0, AND `grep -n 'template1' infrastructure/kustomize/infra/pgtest/ext-init.sql` → at least one hit (init-file mechanism, not a hand-run), exit 0 (probe 15432 first per Prerequisites; closed port = pod unscheduled, record + stop).
- [ ] AC3 — pilot suite (`internal/db` RLS) uses its per-package DB: `grep -n 'DSNForPackage\|testvenue\.' apps/core/internal/db/rls_integration_test.go` → at least one hit, exit 0, AND `cd apps/core && CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable go test ./internal/db/ -count=1` → exit 0 (`ok` line, zero FAIL).
- [ ] AC4 — per-suite adoption follow-ups NAMED (handoff list, not implemented): `awk '/^## Verification/{f=1;next} /^## /{f=0} f' docs/tickets/TKT-267-per-suite-venue-isolation.md | grep -c ': handoff accepted ('` → 4, exit 0 (one marker line per suite in ## Verification, format `- <suite>: handoff accepted (<owner ticket or SHA>)` for booking / s5split / s5campaign / graph).
- [ ] AC5 — no privilege change: `psql "$CSPRNG_RLS_TEST_DATABASE_URL" -c "SELECT rolname, rolsuper, rolbypassrls FROM pg_roles WHERE rolname='csprngtest_app';"` → one row `csprngtest_app | f | f`, exit 0 (probe 15432 first per Prerequisites).

## AC waivers

| AC | Reason | Approver | Date |
| --- | ------ | -------- | ---- |

## Verification

Implementer runs (2026-10-13, database-qa):

- **AC1 (helper funcs) — DONE:** `grep -n 'func DSNForPackage\|func MustDropAndRecreate' apps/core/internal/testvenue/venue.go` → 2 hits (lines 88, 120), exit 0.
- **AC2 file-half (template1 in init file) — DONE:** `grep -n 'template1' infrastructure/kustomize/infra/pgtest/ext-init.sql` → 5 hits (lines 1, 54, 55, 56, 65), exit 0. Live-half (psql against template1) — DEFERRED to the coordinated-recycle follow-up: the template1 change activates only on empty-PGDATA initdb, and no recycle runs inline per the stop line.
- **AC3 file-half (pilot wiring) — DONE:** `grep -n 'DSNForPackage\|testvenue\.' apps/core/internal/db/rls_integration_test.go` → 1 hit (line 263), exit 0. Live-half (`go test ./internal/db/`) — DEFERRED: needs the 15432 venue plus the CREATEDB grant riding the coordinated recycle; the suite fails loudly until then by design.
- **AC4 file-half (handoff markers) — DEFERRED to close:** section-scoped grep → 0 markers, exit 1 — correct pre-close (closer owns the markers; 4 markers owed at close).
- **AC5 (no privilege change) — DEFERRED to post-recycle assert:** the CREATEDB grant rides initdb; AC5 re-asserts `f,f` on the unchanged flags.

Live-half runs (2026-10-14, supervisor-executed on user direction; coordinated recycle, no other lanes):

- **Live-half blockers found and cleared (both inside this ticket's mechanism):** (1) `GRANT CREATEDB TO` is invalid SQL — role attributes take `ALTER ROLE` (init log: `ERROR: role "createdb" does not exist`), fixed + ConfigMap re-applied + recycle, commit 233bc109. (2) The chain then died at migration 000032 `column does not have dimensions (SQLSTATE 22023)`: pgvector refuses every vector index on an unconstrained `vector` column, so 000032 had NEVER applied on any venue (a vector-less venue fails at the type, a vector-enabled venue fails at the index) — the earlier permission error had masked it. Fixed under TKT-106b (dimension pinned at `vector(1536)` per `table-schemas.md`, regenerated through the documented AutoMigrator recipe — NOT hand-written, drift-free in-place amendment disclosed in 000032's header), commit 547b0552.
- **AC2 live-half — DONE:** `psql "postgres://csprngtest_app:csprng-dev@localhost:15432/template1?sslmode=disable" -c "SELECT extname, extversion FROM pg_extension WHERE extname IN ('vector','age');"` → two rows, `age | 1.8.0` and `vector | 0.8.6`, exit 0 (mechanism = committed init file on a fresh pod, not a hand-run).
- **AC3 live-half — DONE:** `cd apps/core && CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1 go test ./internal/db/... -count=1` → `ok github.com/csprng/core/internal/db 2.588s`, exit 0. The pilot ran on ITS OWN per-package database (created from template1, chain applied end-to-end incl. the fixed 000032, isolation assertions green) — the shared-DB coupling this ticket exists to remove is gone for the pilot.
- **AC5 — DONE:** `psql "postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable" -c "SELECT rolname, rolsuper, rolbypassrls FROM pg_roles WHERE rolname='csprngtest_app';"` → `csprngtest_app | f | f`, exit 0 (rolcreatedb=t as designed; neither RLS-relevant flag moved).
- **AC4 — STILL DEFERRED to close:** the four suite markers are owed by each suite's owner (booking / s5split / s5campaign / graph) once they adopt the helper; the db pilot above is the proof-of-pattern the adopters follow.

Static gates: `go vet ./internal/testvenue/` exit 0; `go vet ./internal/db/` exit 0; `gofmt -l` on touched Go files prints nothing; `go test ./internal/testvenue/` exit 0 — 6 hermetic tests pass, the one live venue test skips loudly unless `CSPRNG_TESTVENUE_LIVE=1` is armed with the 15432 venue.

At close this section carries: the per-AC command outputs, the DB-provision pick evidence, and the handoff list naming the `internal/booking`, `internal/s5split`, `internal/s5campaign`, and `internal/graph` adoption follow-ups (listed, never implemented here). Close bar = helper (AC1) + template1 (AC2) + pilot green (AC3); other suites adopt via the follow-ups.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `go test ./... -coverprofile=coverage.out` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten; `(est.)` sections untouched> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-267)

- `docs/tickets/TKT-267-per-suite-venue-isolation.md` — new ticket (this file); cut commit lands with this section (SHA filed at close).
- `docs/tickets/README.md` — index row added (status draft); same cut commit as above.

## Risks / open questions

- Concurrent same-package runs collide (fixed names): two runners deriving the same per-package DB name share one database — drop-at-start in one runner wipes the other's state. Caveat is serial-per-package; parallel same-package execution is explicitly unsupported until a lane records otherwise.
- Stale-DB accumulation: per-package DBs persist on the shared pod across runs; drop-at-start bounds growth per run, but abandoned names (renamed suites) linger — bounded by the fixed-name set, no sweeper in this ticket.
- `template1` change needs a coordinated recycle to activate (empty PGDATA → initdb re-runs): shared emptyDir wipe, separately instructed follow-up, never inline — same shape as the TKT-266 recycle follow-up.
- Per-DB poison latch semantics are new harness behavior: a suite that previously failed-closed on shared poison must now fail-closed only on its own DB — the pilot proves the latch scope; each follow-up suite re-proves it on adoption.
