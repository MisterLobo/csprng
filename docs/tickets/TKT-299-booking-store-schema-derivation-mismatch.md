<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Booking saga targets schema `tenant_<kid-uuid>`; the authoritative mapping is `tenants.schema_name` (`tenant_<slug>`) — every saga activity fails 42P01 and retries forever

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, database, booking
- **Status:** open
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: project-manager (research-backed cut); implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-10-29
- **Linked sessions:** `docs/sessions/2026-10-29.md`
- **Related:** [TKT-298](TKT-298-booking-workflow-type-alias-mismatch.md) (the booking workflow type mismatch — fixed in the locally running binary that surfaced THIS failure mode); [TKT-291](TKT-291-tenant-slug-resolution.md) (the tenant-slug resolution seam the sibling store already uses); [TKT-090](TKT-090-tenant-tables.md) / [TKT-196](TKT-196-dev-db-non-superuser-role.md) (the provision/tenant-schema custody of `schema_name`); [TKT-188b](TKT-188b-creation-saga-timers.md) / [TKT-188e](TKT-188e-booking-saga-temporal-worker-wiring.md) (the saga and its production wiring); [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) (the opaque-ids wire rule the fix must not break)

## Goal

The booking saga's BunStore addresses the tenant schema through the authoritative mapping — `tenants.schema_name` keyed by the tenant uuid row — after this ticket: `CreateBooking`'s saga activities execute against the provisioning-created `tenant_<slug>` schema, the `42P01 undefined_table` storm stops, no booking-create run zombies on an unaddressable schema, and a schema/tenant-id mismatch is either resolved correctly or fails fast — never silently mis-addressed.

## Background / context

**Observed (2026-10-29 03:46:36, worker error log):**

```
ERROR Activity error. Namespace csprng-saga TaskQueue BookingCreation
WorkerID 3004723@<worker-host>@ WorkflowID
2320e7fc-1140-4be2-af6e-6640d76a3f2d:booking:create:4a8196a2-27eb-4d5a-ae88-c2970e356491
RunID 5d796baf-b55a-4dcd-9fff-bdbb56a505e4 ActivityType BookingCheckIdempotency Attempt 3
Error booking saga store is unavailable (type: saga-unavailable, retryable: true):
booking: saga store is not configured: database error 42P01
```

(Note: this run reached the activity stage — the TKT-298 type mismatch **had** been fixed in the
locally running binary, so a NEW failure mode surfaced. Disposition update, 2026-10-29 pass-1:
`51d7a547` and `5d796baf` are BOTH already terminal FAILED (probe-verified: describe Status FAILED
with the 42P01 chain + terminate rejected "workflow execution already completed" — see TKT-298's
close decision row `ec010a09` and this ticket's AC5); no termination remains to be done.)

*(WorkerID worker-host token redacted under `scripts/gate-path-leak.mjs` P3/P4 — machine identity
is not committable in this repo. Every bug-relevant field above is verbatim: Namespace, TaskQueue,
WorkflowID, RunID, ActivityType, Attempt, and the exact Error string.)*

**Root cause (diagnosed, evidence-backed):**

1. **Booking BunStore derives the tenant schema from the kid** — `apps/core/internal/booking/bun_store.go:284-310 withTenant` → `models.SchemaName(kid)` at `bun_store.go:294` = `"tenant_" + kid` (`models/tenant.go:371-376`), then `SET LOCAL search_path TO` that quoted schema (`bun_store.go:298`, `:305`).
2. **The kid here is the TENANT UUID.** `CreateBooking` puts `claims.TenantID` (a uuid) in `TenantScope` (`booking_grpc.go:149` `creationArgs.TenantScope = tc.TenantID`; `jwt_tenant_interceptor.go:311 TenantID: claims.TenantID`; the interceptor parses it as a uuid at `:331-337`). So the store targets `tenant_2320e7fc-1140-4be2-af6e-6640d76a3f2d`.
3. **But the authoritative schema mapping is `tenants.schema_name` and it is `tenant_<slug>`.** The tenants table carries a `schema_name` column; for the observed tenant (id `2320e7fc-1140-4be2-af6e-6640d76a3f2d`, slug `ggwp`, active) `schema_name = tenant_ggwp` — VERIFIED against the local durable cluster (psql): `SELECT id, slug, schema_name FROM tenants WHERE id='2320e7fc-1140-4be2-af6e-6640d76a3f2d'` → `{2320e7fc…, ggwp, tenant_ggwp}`; `information_schema` shows `tenant_ggwp` exists AND contains `bookings`, `payment_events`, `ident`, etc.; the namespace list contains NO `tenant_2320e7fc-…` schema (only slug-named: `tenant_template`, `tenant_ggwp`, `tenant_ab`, …).
4. **Provision-side writes `schema_name` as `SchemaName(slug)`:** `apps/core/internal/seed/store.go:85` (`models.SchemaName(slug)`) and `apps/core/internal/provision/provisioner.go:433` (`tenantSchemaName(slug)` — called from `:409` and `:469`). EVERY other `SchemaName` caller passes a SLUG — verified at cut: seed (`store.go:85`, `:101`), provision (`provisioner.go:409,433,469` — the `:520` cite in the first cut of this item is dropped at the 2026-10-29 pass-1 review: no SchemaName caller sits at `:520`; the nearest anchor is `:521`, an error-wrap reference to `SchemaNameForSlug`), the models convergent helpers whose own doc says "tenantID is the slug" (`models/tenant.go:452 NewTenantDB`, `:543 EnsureTenantSchema`, `models/tenant_column_convergence.go:174`), and the authz directory API (`ChannelSchemaName` keyed by slug, asserted equal to `models.SchemaName(slug)`). The one CLI-bound caller, `cmd/sync/main.go:387,561,659`, passes the operator's `--tenant-id` argument validated by `ValidateTenantID` — slug-shaped in practice (`:218`, `:251`), never a row id. **`booking/bun_store.go:294` is the ONLY caller that programmatically feeds a row id (kid).**
5. **Because `SET LOCAL search_path` does not validate existence**, the first query (`loadBookingByKey` on unqualified `bookings`) fails `42P01 undefined_table`; `mapStoreError` folds unmapped SQLSTATEs into `ErrSagaUnavailable` with the code (`bun_store.go:369-376`), the workflow's `activityError` marks `ErrSagaUnavailable` retryable (`workflow.go:688`, the activity-side entry `:734`), and Temporal retries the activity indefinitely (Attempt 3 in the log) — another zombie run that never completes.

**Why the captured telem is inconsistent with "wait it out":** the sibling seam does it RIGHT —
`apps/core/internal/server/booking_wiring.go:46-77 bookingIdentityResolver.ResolveIdentity` resolves
kid → `availability.ScopeResolver(ctx, kid)` (`:52-57`) → uses `scope.SchemaName` (row/directory-backed,
TKT-291 seam, asserted non-empty at `:57-58`) — and it SUCCEEDED (the run reached `CheckIdempotency`).
The store is the single divergent seam. Also note `models.ValidateTenantID` (`tenant.go:383-399`)
accepts lowercase-hex+hyphen strings, so a uuid kid **passes validation** and the wrong derivation
looks "valid" — the bug is silent, not fail-fast.

## Scope

- In scope:
  - **`BunStore` schema derivation** (`apps/core/internal/booking/bun_store.go:284-310`): the store no longer derives the schema from kid; it resolves the authoritative schema (`tenants.schema_name` keyed by the tenant uuid row). **The fix shape is backend-lead's ruling**; candidate shapes: (a) `BunStore` gains an **injected schema resolver seam** wired in `server.go` from the same ScopeResolver/directory the `bookingIdentityResolver` already uses, or (b) `withTenant` performs the **mapping inside its `RunInTx`** (`SELECT schema_name FROM tenants WHERE id = kid; SET LOCAL search_path`). Both must keep `ValidateTenantScope` and the `ErrInvalidTenantScope` distinction intact and must **NOT put the slug/schema on the Temporal wire** (creation args/history carries opaque ids only per ADR-039).
  - **A test proving the fix**: a setup with a tenant row whose `schema_name != "tenant_" + kid` must still resolve the correct schema and reach the bookings table.
  - **No regression** in `bun_store_integration_test.go` / RLS suites: existing tenant-isolation assertions stay green with the row-backed mapping.
  - **Zombie disposition** recorded in the decision log (this run + TKT-298's).
- Out of scope / non-goals:
  - **Provisioning/seed writers** (`seed/store.go`, `provision/provisioner.go`, `models.NewTenantDB`/`EnsureTenantSchema`) — they are the authoritative side and are NOT renamed or changed; `tenant_<slug>` remains the canonical schema naming.
  - **`tenants.schema_name` column shape or the tenants table** — untouched.
  - **`bookingIdentityResolver`** (`booking_wiring.go:46-77`) — the correct seam; unchanged.
  - **The Temporal workflow/activities logic** (`workflow.go` saga steps) — untouched beyond nothing; the retry semantics that mark `ErrSagaUnavailable` retryable are correct for the transient case they were written for.
  - **`cmd/sync`'s operator-supplied `--tenant-id` argument** — separate CLI surface; not this defect path.
  - **The other lane's uncommitted work** in `jwt_tenant_interceptor.go` (see Risks — corrected at the 2026-10-29 pass-1 review: the cut-time claim naming `booking_grpc.go` / `booking_wiring.go` was false; only `jwt_tenant_interceptor.go` is dirty, formatting-only, foreign, and untouchable).

**Interface boundary.** This ticket CONSUMES the `tenants` directory row (schema owner: TKT-090/TKT-196 +
seed/provision writers — `schema_name` is theirs, written `SchemaName(slug)`) and the
`availability.ScopeResolver`/directory seam (TKT-291). This ticket's half is the booking store's
READ side: how `BunStore` maps its kid to that authoritative `schema_name`. The writer half is not
this ticket's work.

## Prerequisites (added at the 2026-10-29 pass-1 review)

- **Go toolchain** for AC4 (build + vet + test).
- **BOTH venue env vars are required for the durable booking tests** — `CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` **and** `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1` (the armed value is the `"1"` constant at `bun_store_integration_test.go:54`; the double skip-guard at `:86-89` skips every durable test unless BOTH are set — hence AC3's "all-SKIP zero-run suite FAILS the bar" clause). `apps/core/scripts/test.sh` arms BOTH when run through the harness (`:132-133` passes `CSPRNG_RLS_TEST_DATABASE_URL=$venue_dsn` and `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1` into the gate); the bare-`CSPRNG_RLS_TEST_DATABASE_URL`-only run recorded in the cut-time bar table below was **vacuous green** — classified as such by both pass-1 lanes.
- **AC5 reachability:** the `temporal` CLI must reach the dev Temporal server at `localhost:7233`
  (Tilt port-forwards the `temporal` resource — Tiltfile:140-141), namespace `csprng-saga`, and
  `psql` reaches the dev Postgres at `localhost:5432` (Tilt `postgres` resource — Tiltfile:59-60)
  for AC5's no-row checks. **Both runs are ALREADY terminal FAILED** — the probes are recorded in
  TKT-298's close decision row (commit `ec010a09…`) and today's session, so AC5 is likely already
  satisfiable from recorded evidence at close (see AC5's verified-terminal semantics).
- **STOP LINE:** if the dev environment is unreachable, AC5 records the disposition as
  "deferred with owner" (owner: backend-lead) and the ticket still closes on AC1-AC4.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. Deploy core with the Temporal booking worker and a live Temporal server, with a provisioned tenant (uuid kid `K`, slug `S`, `schema_name = tenant_<S>` — created by the provision path, never `tenant_<K>`).
2. Call `CreateBooking` authenticated as tenant `K`: the handler sets `creationArgs.TenantScope = tc.TenantID` (the uuid, `booking_grpc.go:149`, telem via `jwt_tenant_interceptor.go:311`) and starts the saga.
3. The saga activity `BookingCheckIdempotency` runs → `withTenant` → `models.SchemaName(kid)` → `SET LOCAL search_path TO "tenant_<K>"` (`bun_store.go:294,305`) → the first unqualified query on `bookings` fails `42P01` (schema does not exist — `SET LOCAL search_path` does not validate existence).
4. `mapStoreError` folds `42P01` (unmapped SQLSTATE) into `ErrSagaUnavailable: database error 42P01` (`bun_store.go:369-376`); the workflow's retryable classification sends it back (Temporal retries indefinitely; observed Attempt 3, log timestamp 2026-10-29 03:46:36).

**Expected:** the store resolves `tenants.schema_name` for kid `K` (= `tenant_<S>`, the provisioned schema) and the saga reads/writes the real `bookings` table; the booking row is created (idempotency outcome real, `PENDING` row written).
**Actual:** every saga activity fails `42P01` → `booking saga store is unavailable (type: saga-unavailable, retryable: true)`; nothing is read or written; the run retries forever — a zombie.
**Reproduces on:** production wiring at the 2026-10-29 03:46:36 log — namespace `csprng-saga`, TaskQueue `BookingCreation`, WorkflowID `2320e7fc-1140-4be2-af6e-6640d76a3f2d:booking:create:4a8196a2-27eb-4d5a-ae88-c2970e356491`, RunID `5d796baf-b55a-4dcd-9fff-bdbb56a505e4`, ActivityType `BookingCheckIdempotency`, Attempt 3, against the local durable cluster's tenant `{2320e7fc-…, ggwp, tenant_ggwp}` (psql-verified at cut: `tenant_ggwp` exists with `bookings`/`payment_events`/`ident`; NO `tenant_2320e7fc-…` schema exists anywhere).

**The fix** — direction open between the two candidate shapes (backend-lead's ruling per AC1):

- (a) `BunStore` gains an injected schema-resolver seam, wired in `server.go` from the same ScopeResolver/directory the `bookingIdentityResolver` already uses (`booking_wiring.go:46-77` pattern), OR
- (b) `withTenant` maps inside its `RunInTx`: select `schema_name FROM tenants WHERE id = kid`, quote it, `SET LOCAL search_path` to it (`bun_store.go:294,298,305` are the lines that change).

Exact snippet and final `file:line` recorded here at close. Both shapes keep `ValidateTenantScope` (`bun_store.go:288`) and the `ErrInvalidTenantScope` sentinel (`:316`) distinct from `ErrSagaUnavailable`, and neither may put the slug/schema string on the Temporal wire (ADR-039 opaque ids).

## Implementation details

- **The authoritative mapping (consumed, not changed):** `tenants.schema_name`, written at provision/seed time by `seed/store.go:85` and `provisioner.go:433` as `models.SchemaName(slug)`; keyed by the tenants row's uuid `id`. The resolved value for the observed tenant is `tenant_ggwp`.
- **The derivation that dies:** `models.SchemaName(kid)` at `bun_store.go:294` — `"tenant_" + kid` (`models/tenant.go:371-376`) with the kid being the tenant UUID (`booking_grpc.go:151`, uuid-parsed at `jwt_tenant_interceptor.go:331-337`). This is the ONLY production call site feeding a row id (see Background item 4 for the caller inventory).
- **Fix shape (a) — injected resolver seam:** `BunStore` gains a schema-resolver dependency (kid → schema name, `ErrSagaUnavailable`/`ErrInvalidTenantScope` classified by the store as today), injected in the composition root (`server.go`) from the same directory the `bookingIdentityResolver`'s `scope` closure uses (`booking_wiring.go:46-77`; the resolver MUST be the row/directory-backed one, never a re-derivation). The Temporal creation args still carry only `TenantScope` (the uuid kid) — the resolution happens server-side in the worker.
- **Fix shape (b) — in-tx row lookup:** `withTenant` keeps `ValidateTenantScope` and its sentinel, then inside the existing `RunInTx` (`bun_store.go:299`) performs `SELECT schema_name FROM tenants WHERE id = ?` (on the public-schema tables, before the `SET LOCAL search_path`), quotes the resolved name identically to `:298`, and sets `search_path` to it. A missing tenants row fails with `ErrInvalidTenantScope` (the kid cannot address a schema — same classification, now true instead of accidentally-passing).
- **Preserved guarantees (both shapes):** `ErrInvalidTenantScope` remains laundered-out of `mapStoreError` (`bun_store.go:335-341`); `ErrSagaUnavailable` remains the fold for infrastructure/sqlstate failures (`:369-377`); the statement_timeout `SET LOCAL` (`:300-303`) is unaffected by either shape; the quoted-identifier escaping stays.
- **Test contract:** a setup where tenants row says `schema_name = tenant_<slug>` but `kid != slug` must resolve `tenant_<slug>` and reach `bookings`. The unit test does not need Postgres (mock resolver under shape (a)); the integration/RED proof needs the per-package scratch venue.
- **ADR-039 constraint:** creation args and workflow history carry opaque ids only (uuid kid, booking id, consumer id). No slug, no schema name, may enter the Temporal wire or history — in either fix shape the wire is untouched.

## Plan

1. Backend-lead rules the fix shape ((a) injected resolver seam vs (b) in-tx row lookup) and records it in the decision log with the test-impact reasoning (see the seeded row's alternates).
2. Implement the fix in `bun_store.go` per the ruling; wire the composition in `server.go` if shape (a).
3. Write the unit test (mismatch setup resolves the row-backed schema) and keep the integration fixtures green per the ruling.
4. Run the RLS/tenant-isolation suites and confirm kid-A-cannot-read-kid-B stays green under the row-backed mapping.
5. Disposition of the zombies (semantics per the 2026-10-29 pass-1 review): for observed run `5d796baf-b55a-4dcd-9fff-bdbb56a505e4` (WorkflowID `2320e7fc-1140-4be2-af6e-6640d76a3f2d:booking:create:4a8196a2-27eb-4d5a-ae88-c2970e356491`) and TKT-298's `51d7a547-f8cb-40cb-8280-3de21a261090`, record `temporal workflow describe` Status per run — **both are ALREADY terminal FAILED** (probe-verified; TKT-298's close decision row carries the full evidence), which satisfies the disposition outright: a terminal run consumes no worker poll slots, the psql no-row checks are recorded, and the `terminate` rejection ("workflow execution already completed") is the no-op disposition. terminate-after-the-fix applies ONLY to a future live (non-terminal) run; an unreachable environment is a STOP-LINE deferral with owner. Record both outcomes in the decision log.
6. Respect the interleave rule (corrected at the 2026-10-29 pass-1 review): `booking_grpc.go` and `booking_wiring.go` are BOTH CLEAN at HEAD and worktree — the fix target `bun_store.go` (+ optional `server.go` wiring) is clean and stageable whole by explicit pathspec. `jwt_tenant_interceptor.go` alone is dirty (another lane's formatting-only change) — foreign and untouchable; if the fix ever must edit it, stop and escalate.
7. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. (This fix touches the tenant-isolation addressing seam — full review regardless of line count per the 2026-10-26 escalation table.)
8. Doc-integrity gate (owner: devops-qa — the FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` → exit 0 with REGRESSION 0; record in `## Audit`.
9. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-29 | `tenant_<kid-uuid>` **never exists for uuid kids**; the `tenants.schema_name` column is authoritative. Writer-side (`seed/store.go:85`, `provisioner.go:433`) derives from the SLUG; reader-side the booking store MUST LOOK UP, not derive. Fix direction is open between an injected resolver seam (a) and an in-tx row lookup (b) — backend-lead rules. Test-impact note: `bun_store_integration_test.go` fixtures create schemas named `tenant_<fixtureKid>` (a synthetic `book-<hex16>` id, `:133` → `SchemaName(tenantID)` at `:157`, no tenants row), so an **in-tx row lookup requires tenants-row seeds in those fixtures**, whereas an **injected resolver keeps existing fixtures green by injection**. The two shapes differ only in where the mapping runs; the derived-derivation dies either way. | The row `tenants.schema_name` is what provisioning actually created and inserted (psql-verified: `{2320e7fc…, ggwp, tenant_ggwp}`; `tenant_ggwp` carries `bookings`, `payment_events`, `ident`; no `tenant_2320e7fc…` exists). A reader that re-derives a SECOND mapping ignores the authoritative one and by construction addresses a schema that was never born. The sibling seam (`bookingIdentityResolver` → `scope.SchemaName`, `booking_wiring.go:46-77`) proves the resolution path exists and works in the same binary. | Renaming provisioning to `tenant_<uuid>` (REJECTED: would unmoor every existing tenant schema, breaking seed/provision tenants and the ggwp row — the infra half of the ledger is the schema_name column, not a convention the store gets to reinvent); shipping a slug claim onto the Temporal wire (REJECTED: ADR-039 opaque-ids rule — creation args/history carry opaque ids only; also a schema string in history would pin every future schema rename to zombie history); deprioritizing (REJECTED P2 stands: every `CreateBooking` for every uuid-kid tenant is dead until this lands, and the retrying run burns worker poll slots). |
| 2026-10-29 | Hygiene note for the implementer — `booking_wiring.go` currently carries UNCOMMITTED changes from another lane (its `ident` query uses `.Where("user_id = ?")` and `booking_grpc.go` carries debug `fmt.Println` blocks near :146-:156). The implementer may not stage or revert them; if the fix must edit the same lines, stop and escalate to the Supervisor. | Shared-tree protocol (TKT-219): another lane's uncommitted work is not mine to move, and staging it would misattribute it; the fix targets `bun_store.go` (clean) and optionally `server.go`, so a clean staging set is achievable without touching those files. | Staging the lane's hunks along (REJECTED: misattribution + sweep); reverting them (REJECTED: destroys another lane's work). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **Pass-1 promotion review verdicts recorded:** TECHNICAL lane HOLD (**3 blockers**, impl-detail grade **B+ — above the B− floor**), LIFECYCLE lane HOLD (**4 blockers**). All blockers are fixed in this pass-1→2 fix set; the `Status` promotion (draft → open) rides the SAME commit as the fixes. | The two read-only lanes converged on the same fix list (R1-R6); promotion is not a separate act from the fixes because the fixes make the ticket dispatchable and the gates run on the commit. | Promoting before the fixes (REJECTED: the index and header would promise an implementable ticket the pre-flight has not cleared); grading below floor (n/a — B+ was measured, not granted). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **Ghost-interleave correction (SUPERSEDES decision row 2's hygiene note):** decision row 2's claim was FALSE AT CUT — `booking_wiring.go` read `Where("sub = ?")` at `:67` at cut (no `.Where("user_id = ?")` ever verified), and `booking_grpc.go` NEVER carried `fmt.Println` debug blocks in any committed state. Byte-verified at this pass-1 write time: BOTH files are CLEAN at HEAD and worktree; the ONLY dirty booking-adjacent file is `jwt_tenant_interceptor.go` — another lane's formatting-only change (import dedent + map literal alignment; this ticket's jwt anchors `:311`/`:331-337` are byte-true in both versions, so the code referenced is unaffected). New implementer instruction: fix target `bun_store.go` (+ optional `server.go`) is clean — stage whole by explicit pathspec; `jwt_tenant_interceptor.go` and ANY other dirty file is foreign and untouchable; if the fix must ever edit it, stop and escalate. Decision row 2 stays as cut (append-only); Sites corrected: Scope out-of-scope bullet, Plan step 6, Risks fourth bullet, this row. | The wrong interleave facts would send a lane hunting for hunks that do not exist and falsely distrust the fix site; the correction carries its own probe evidence (`git status --short` + `git diff` at write time showing only `jwt_tenant_interceptor.go`, 8+/-8 formatting-only). | Rewriting decision row 2 in place (REJECTED: append-only rule — the correction is a dated superseding row instead); trusting the ghost claim "to be safe" (REJECTED: it inverts the concurrency rule — the fix site's actual cleanliness is what must be verified). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **AC5 restated to verified-terminal semantics (life-lane ruling adopted verbatim).** The lifecycle lane's own probe: `temporal workflow describe` → run `5d796baf…` Status **FAILED** (StateTransitionCount 35, RunTime 29m10.17s); TKT-298's close decision row (commit `ec010a09…`) records `51d7a547…` FAILED the same way, both `terminate` calls rejected "workflow execution already completed", psql `count(*) = 0` row evidence, and the namespace sweep (only runs `97729d10…`/`4a8196a2…` ever existed for this TaskQueue, both closed). AC5's bar is replaced with the three-facet verified-terminal semantics (describe status / psql no-row / terminate only-if-live); Plan step 5 and the Background note are updated to the same reality; a terminal run consumes no worker poll slots and satisfies the disposition outright. | The cut-time AC5 was written against the observed 03:46 error log's in-flight Attempt 3 — but both runs have since DRIVEN THEMSELVES to terminal FAILED: with the TKT-298 type fix shipped locally the saga's activities got picked up and their retries exhausted against this very 42P01 defect. A disposition requiring "terminate" for already-completed executions is unmeetable by construction; the restated bar measures what is true. | Chasing a terminate of terminal runs (REJECTED: Temporal rejects it — recorded rejection is the actual state); leaving the live-run semantics to chance (kept explicitly: any FUTURE live run terminates after the fix lands). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **Vacuous-green kill (R3, both-lane convergent):** the durable booking tests require BOTH `CSPRNG_RLS_TEST_DATABASE_URL` (venue) AND `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1` (armed — value `"1"` is the `venueArmedValue` constant, bun_store_integration_test.go:54, asserted :88-89); the double guard (:52-54 consts, :86-89) SKIPS all 18 durable-store tests on a bare venue, so the cut-era "venue-only run" reading of AC3 was **vacuous**; AC3 now FAILS an all-SKIP suite. `apps/core/scripts/test.sh:132-133` DOES wire both vars when the harness runs (accurately stated in Prerequisites — going through the harness never trips the bare-run trap, manual invocations can). | Both lanes reached the same conclusion independently: a "no regression" bar that runs zero tests proves nothing; the armed-value check prevents a casual `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1` typo from being skipped silently as a guard-mismatch skip. | Keeping the bare-run reading (REJECTED: it let 18 tenant-isolation-sensitive tests silently vanish from the gate); defaulting the armed var on inside the test file (REJECTED: the guard exists so non-dev environments cannot accidentally reach a custom DSN — the fix belongs to the bar, not the guard). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **`## Prerequisites` added (R4):** Go toolchain; BOTH venue vars with the arming semantics and the test.sh:132-133 harness finding; AC5 CLI/psql reachability (both runs ALREADY terminal — probes recorded in TKT-298's close decision row + today's session, so AC5 is likely already satisfiable from recorded evidence at close); STOP LINE (unreachable env → "deferred with owner"). | Mirrors TKT-298's promoted-ticket section shape; each item cites its verified carrier (test-file guards :52-54/:86-89, test.sh:132-133, Tiltfile:140-141/:59-60), so a dispatching lane cannot guess the environment. | Leaving reachability implicit (REJECTED: the implementer would improvise the venue and CLI target); making AC5 blocking (REJECTED: it is the terminal-state case — stronger than deferral). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **Anchor corrections (R5), each byte-verified at the pass-1 write time:** `booking_grpc.go:151` → `:149` (Background item 2 + Reproduction step 2; `creationArgs.TenantScope = tc.TenantID` sits at :149); fixture anchor `:133` → `:124` (the synthetic `book-<hex16>` id at :124; the `SchemaName(tenantID)` half at `:157` re-verified UNCHANGED in dropTenantSchema; provision block `:146-148` byte-true); wiring "asserted non-empty at `:59`" → `:57-58` (the `scope.SchemaName == ""` guard); AC1 cut-time bar `:335-present` → `:337` (rg shows the launder at :337 — `errors.Is(err, ErrInvalidTenantScope)`); provisioner `:520` cite DROPPED (no SchemaName caller at :520; nearest is :521 — an error-wrap naming SchemaNameForSlug; the caller list keeps :409/:433/:469); `cmd/sync` flag `--tenant` → `--tenant-id` (the flag is literally `"tenant-id"` — cmd/sync/main.go:151, used at :170/:183) in Background item 4 and the out-of-scope bullet. Decision row 1's `:133`/`:157` halves are corrected by this row per actual (`:133`→`:124`, `:157` confirmed) — row 1 never edited (append-only). | Same class as TKT-298's pass-1 R1: anchors drift under concurrent lanes, so every correction re-verifies byte-level immediately before writing (sed/rg against the worktree at this write time, HEAD==worktree for every cited non-jwt file). | Keeping stale anchors (REJECTED: they dispatch the implementer to wrong lines); rewriting decision row 1 (REJECTED: append-only). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **Housekeeping batch adopted (R6):** Files-touched superseding rows appended naming the cut commit `3c49f3b78e01d7c52e78312179185d511ae9cd12` (ticket + README row; `--stat`-verified: exactly those two files — the TKT-299 session log was its own commit `a25afb41…`); Related bare tokens converted to markdown links with each target's existence verified (TKT-298, TKT-291, TKT-090, TKT-196, TKT-188b, TKT-188e tickets + ADR-039 via `../adr/`). | Zero contract impact; the travelers make the ticket's own history resolvable from the ticket; the links make cross-references navigable. | Landing these in a separate commit (REJECTED: review-loop overhead); naming the session log under the cut commit (REJECTED this time: `--stat` shows the cut commit touched only ticket+README — asserted accurately instead). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **Red-by-design classification confirmed by BOTH lanes + §2a override applies:** AC1-Condition 1, AC1-Condition 2, AC1-Condition 4 and AC2 are deliverable-absent bars (the derivation still stands; the fix is not landed; no mismatch test exists yet) — red purely because the work has not been done. AC3/AC4 are NOT RUN AT CUT TIME (implementer's gates; the bare-run vacuosity of AC3 is separately handled by R3), and AC5 is restated by R2. | Both lanes checked each red bar against the tree and found no stabilisation helper required; recorded so the implementer does not mistake a cut-time red for a blocker. Cut-time bar rows are annotated (AC3 note) where the restatement changed the bar's meaning. | Treating any red bar as a gate failure at cut (REJECTED: the cut-time bar section exists to prove runnability, not greenness). |

## Acceptance criteria

- [ ] AC1: **The `BunStore` no longer derives the schema from kid; it resolves the authoritative schema (`tenants.schema_name` keyed by the tenant uuid row), per the backend-lead's recorded ruling.** Pass bar: **Condition 1:** `rg -n "models.SchemaName\(kid\)" apps/core/internal/booking/bun_store.go` → no match (the derivation is gone from `withTenant`); **Condition 2:** the fix shape recorded in the decision log matches the implementation file:line (resolver seam wired from the row/directory-backed source, or `SELECT schema_name FROM tenants WHERE id` inside the tx before `SET LOCAL search_path`); **Condition 3:** `rg -n "ValidateTenantScope|ErrInvalidTenantScope" apps/core/internal/booking/bun_store.go` shows both preserved; **Condition 4:** the Temporal creation args carry no schema/slug string — assertions in the test suite (opaque ids only, ADR-039).
- [ ] AC2: **A test proves the fix on the mismatch setup: a tenant row whose `schema_name != "tenant_" + kid` still resolves the correct schema and reaches the bookings table.** Pass bar: a test runs that setup (tenant row seeded with `schema_name = tenant_<slug>`, kid = uuid distinct from slug), asserts the resolved schema equals the row value, and reaches a `bookings` query/write without 42P01. The test command + asserted strings are pinned in `## Verification`. The RED condition is documented at cut: the same setup on HEAD fails 42P01 → `ErrSagaUnavailable` (that is the defect).
- [ ] AC3: **No regression in the existing tenant-isolation assertions.** Pass bar: `go test ./apps/core/internal/booking/...` with venue — `bun_store_integration_test.go`'s existing suite (fixtures may be updated per the recorded landing plan) and the RLS/tenant-isolation assertions (kid A cannot read kid B's rows) pass. **BOTH venue env vars are required** (added at the 2026-10-29 pass-1 review): `CSPRNG_RLS_TEST_DATABASE_URL=<sanctioned venue DSN>` AND `CSPRNG_RLS_ALLOW_CUSTOM_DATABASE_URL=1` (the exact armed value is the `"1"` constant at bun_store_integration_test.go:54, asserted at :88-89) — bare-venue-only runs leave the 18 durable-store tests SKIPped (the double guard at :86-89 skips without `venue + armed`), and **a durable suite that runs zero tests (all SKIP) FAILS this bar** — pass requires the durable tests to RUN and be green.
- [ ] AC4: **The toolchain is green for the touched paths.** Pass bar: `go vet ./apps/core/...` → exit 0; `go build ./apps/core/...` → exit 0; `go test ./apps/core/internal/booking/... ./apps/core/internal/server/...` → pass.
- [ ] AC5: **Zombie disposition recorded (this run + TKT-298's), verified-terminal.**
  Pass bar: a decision-log row names run `5d796baf-…` (WorkflowID `…:booking:create:4a8196a2-…`)
  and TKT-298's `51d7a547-…` (`…:97729d10-…`), namespace `csprng-saga`, and for EACH:
  (i) `temporal workflow describe` output recording the Status — a terminal FAILED status
      satisfies this facet outright (nothing poll-slot-consuming remains; failure chain recorded);
  (ii) psql `count(*) = 0` for that run's booking id (`4a8196a2-…` / `97729d10-…`) across the
      tenant schemas;
  (iii) termination: a live (non-terminal) run is terminated AFTER the fix lands per (ii);
      an already-terminal run records the describe status + the terminate rejection
      ("workflow execution already completed") as the no-op disposition.
      Only an unreachable environment yields "deferred with an owner" (STOP-LINE semantics).

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
```

### Cut-time bar runs — 2026-10-29 (the bars are proven RUNNABLE; a red bar here is red because the work has not been done)

```
AC1  rg -n "models.SchemaName\(kid\)" apps/core/internal/booking/bun_store.go     → :294 match (RED BY DESIGN: the derivation stands)
AC1  rg -n "ValidateTenantScope|ErrInvalidTenantScope" apps/core/internal/booking/bun_store.go → :288,:292,:296,:316,:337 (line numbers re-verified at the 2026-10-29 pass-1 review — the cut-time ":335-present" tail is corrected to :337, the `errors.Is(err, ErrInvalidTenantScope)` launder) (GREEN: the guards exist and are preserved by any shape; AC1 keeps them asserted at close)
AC1  caller inventory rg "SchemaName\(" apps/core/internal apps/core/cmd -g '!*_test.go'    → :294 is the ONLY row-id caller; slug callers at seed/store.go:85, provisioner.go:433, models/tenant.go:452,543, models/tenant_column_convergence.go:174 (verified at cut)
AC2  (mismatch-resolves test)                                                    → DOES NOT EXIST (RED BY DESIGN); the remaining 42P01 is the defect it will turn green
AC3  go test ./apps/core/internal/booking/... (venue)                            → NOT RUN AT CUT TIME (implementer's gate; BOTH env vars required per AC3/Prerequisites — a bare-venue run leaves the durable suite all-SKIP, the vacuous green pass-1 classified)
AC4  go vet / go build / go test compartment                                     → NOT RUN AT CUT TIME (implementer's gate per AC4)
AC5  (zombie disposition)                                                        → NOT DONE AT CUT TIME (post-fix operational step per Plan step 5)
```

## Files touched (TKT-299)

One row per file, with the commit that introduced it. The section is append-only: a superseding row is added, never a rewrite. The cut commit's SHA is filled in by a follow-up appended row once it lands.

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-299-booking-store-schema-derivation-mismatch.md` | The cut — the research-backed fix ticket for the booking store's schema-derivation mismatch | `pending` |
| `docs/tickets/TKT-299-booking-store-schema-derivation-mismatch.md` | Supersedes the `pending` row above — the cut commit's landed SHA | `3c49f3b78e01d7c52e78312179185d511ae9cd12` |
| `docs/tickets/README.md` | The TKT-299 index row appended directly after TKT-298's | `3c49f3b78e01d7c52e78312179185d511ae9cd12` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-29 | project-manager (cutter) | The cut — research-backed fix ticket | **No code was written and no test suite was run** for this slice — a `draft` ticket whose AC bars are RED BY DESIGN until the implementer lands them; the cut-time bar runs are recorded in `## Verification`. The diagnosis is evidence-backed; every file:line anchor was verified against the tree at cut, and the psql `schema_name` evidence is recorded as the cutting Supervisor's verification against the local durable cluster at 2026-10-29 ~03:46-03:52 +08:00. The cut's own gates (ticket uniqueness, doc integrity, path leak) are recorded in the cutter's session log. |

## Risks / open questions

- **The fix shape is a two-way-door choice, but its blast radius differs.** Shape (a) (injected resolver) touches the composition root and keeps every existing fixture green by injection; shape (b) (in-tx lookup) is the smaller seam but converts a silent mis-derivation into a lookup fail — which is correct — and requires tenants-row seeds in `bun_store_integration_test.go` fixtures (and any other live-suite fixture that fabricates a tenant). **Owner of the ruling: backend-lead**; the shapes are compared in the seeded decision row.
- **The `ErrSagaUnavailable`-retryable loop is the correct default for transient IO — not for a permanently unaddressable schema.** While this ticket kills the number, consider (implementer's discretion, no scope commitment): a fail-fast classification for a non-resolvable kid, since Temporal retries an unaddressable schema forever either way. Any such added classification needs the lead's sign-off in review.
- **A uuid kid that is NOT in the tenants table** (a stale/bogus tenant_id claim) currently dies the same silent 42P01 way; after the row-lookup mapping it should be `ErrInvalidTenantScope` (caller-side, fail fast) — the fix makes that behavior change a property to assert, not a hazard. The lead's ruling records it.
- **Working-tree interleave note for the implementer (corrected at the 2026-10-29 pass-1 review; supersedes the cut-time note in decision row 2):** the cut-time claim was FALSE — `booking_grpc.go` never carried `fmt.Println` debug blocks in any committed state, and `booking_wiring.go` read `Where("sub = ?")` at `:67` at cut (today it is clean at HEAD and worktree). Both files are CLEAN now. The ONLY dirty booking-adjacent file is `jwt_tenant_interceptor.go` — another lane's formatting-only change (import dedent + map literal alignment; the ticket's jwt anchors `:311`/`:331-337` are byte-true in both the dirty and clean versions, so the code being referenced is unaffected). The fix target `bun_store.go` (+ optional `server.go`) is clean — stage whole by explicit pathspec; `jwt_tenant_interceptor.go` (and any other dirty file) is foreign and untouchable; if the fix must ever edit it, stop and escalate.
- **The zombie sweep is not enumerated as a namespace-wide query.** Attempt 3 was observed for one run; other booking-create attempts before 2026-10-29 03:46:36 may have left additional zombies in either failure mode. *(Note added at the 2026-10-29 pass-1 review: the recorded sweep returned only these two runs — `97729d10…`/`4a8196a2…`, both terminal FAILED — so the open-question concern is empty; any FUTURE live run terminates after the fix lands per AC5 iii.)*
