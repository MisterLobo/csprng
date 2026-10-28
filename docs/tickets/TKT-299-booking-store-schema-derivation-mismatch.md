<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Booking saga targets schema `tenant_<kid-uuid>`; the authoritative mapping is `tenants.schema_name` (`tenant_<slug>`) — every saga activity fails 42P01 and retries forever

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, database, booking
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: project-manager (research-backed cut); implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-10-29
- **Linked sessions:** `docs/sessions/2026-10-29.md`
- **Related:** TKT-298 (the booking workflow type mismatch — fixed in the locally running binary that surfaced THIS failure mode); TKT-291 (the tenant-slug resolution seam the sibling store already uses); TKT-090/TKT-196 (the provision/tenant-schema custody of `schema_name`); TKT-188b/TKT-188e (the saga and its production wiring); ADR-039 (the opaque-ids wire rule the fix must not break)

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
locally running binary, so a NEW failure mode surfaced. TKT-298's zombie run `51d7a547` can be
terminated alongside this run `5d796baf` once fixed.)

*(WorkerID worker-host token redacted under `scripts/gate-path-leak.mjs` P3/P4 — machine identity
is not committable in this repo. Every bug-relevant field above is verbatim: Namespace, TaskQueue,
WorkflowID, RunID, ActivityType, Attempt, and the exact Error string.)*

**Root cause (diagnosed, evidence-backed):**

1. **Booking BunStore derives the tenant schema from the kid** — `apps/core/internal/booking/bun_store.go:284-310 withTenant` → `models.SchemaName(kid)` at `bun_store.go:294` = `"tenant_" + kid` (`models/tenant.go:371-376`), then `SET LOCAL search_path TO` that quoted schema (`bun_store.go:298`, `:305`).
2. **The kid here is the TENANT UUID.** `CreateBooking` puts `claims.TenantID` (a uuid) in `TenantScope` (`booking_grpc.go:151`; `jwt_tenant_interceptor.go:311 TenantID: claims.TenantID`; the interceptor parses it as a uuid at `:331-337`). So the store targets `tenant_2320e7fc-1140-4be2-af6e-6640d76a3f2d`.
3. **But the authoritative schema mapping is `tenants.schema_name` and it is `tenant_<slug>`.** The tenants table carries a `schema_name` column; for the observed tenant (id `2320e7fc-1140-4be2-af6e-6640d76a3f2d`, slug `ggwp`, active) `schema_name = tenant_ggwp` — VERIFIED against the local durable cluster (psql): `SELECT id, slug, schema_name FROM tenants WHERE id='2320e7fc-1140-4be2-af6e-6640d76a3f2d'` → `{2320e7fc…, ggwp, tenant_ggwp}`; `information_schema` shows `tenant_ggwp` exists AND contains `bookings`, `payment_events`, `ident`, etc.; the namespace list contains NO `tenant_2320e7fc-…` schema (only slug-named: `tenant_template`, `tenant_ggwp`, `tenant_ab`, …).
4. **Provision-side writes `schema_name` as `SchemaName(slug)`:** `apps/core/internal/seed/store.go:85` (`models.SchemaName(slug)`) and `apps/core/internal/provision/provisioner.go:433` (`tenantSchemaName(slug)` — called from `:409` and `:469`). EVERY other `SchemaName` caller passes a SLUG — verified at cut: seed (`store.go:85`, `:101`), provision (`provisioner.go:409,433,469,520`), the models convergent helpers whose own doc says "tenantID is the slug" (`models/tenant.go:452 NewTenantDB`, `:543 EnsureTenantSchema`, `models/tenant_column_convergence.go:174`), and the authz directory API (`ChannelSchemaName` keyed by slug, asserted equal to `models.SchemaName(slug)`). The one CLI-bound caller, `cmd/sync/main.go:387,561,659`, passes the operator's `--tenant` argument validated by `ValidateTenantID` — slug-shaped in practice (`:218`, `:251`), never a row id. **`booking/bun_store.go:294` is the ONLY caller that programmatically feeds a row id (kid).**
5. **Because `SET LOCAL search_path` does not validate existence**, the first query (`loadBookingByKey` on unqualified `bookings`) fails `42P01 undefined_table`; `mapStoreError` folds unmapped SQLSTATEs into `ErrSagaUnavailable` with the code (`bun_store.go:369-376`), the workflow's `activityError` marks `ErrSagaUnavailable` retryable (`workflow.go:688`, the activity-side entry `:734`), and Temporal retries the activity indefinitely (Attempt 3 in the log) — another zombie run that never completes.

**Why the captured telem is inconsistent with "wait it out":** the sibling seam does it RIGHT —
`apps/core/internal/server/booking_wiring.go:46-77 bookingIdentityResolver.ResolveIdentity` resolves
kid → `availability.ScopeResolver(ctx, kid)` (`:52-57`) → uses `scope.SchemaName` (row/directory-backed,
TKT-291 seam, asserted non-empty at `:59`) — and it SUCCEEDED (the run reached `CheckIdempotency`).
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
  - **`cmd/sync`'s operator-supplied `--tenant` argument** — separate CLI surface; not this defect path.
  - **The other lane's uncommitted work** in `booking_grpc.go` / `booking_wiring.go` (see Risks).

**Interface boundary.** This ticket CONSUMES the `tenants` directory row (schema owner: TKT-090/TKT-196 +
seed/provision writers — `schema_name` is theirs, written `SchemaName(slug)`) and the
`availability.ScopeResolver`/directory seam (TKT-291). This ticket's half is the booking store's
READ side: how `BunStore` maps its kid to that authoritative `schema_name`. The writer half is not
this ticket's work.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. Deploy core with the Temporal booking worker and a live Temporal server, with a provisioned tenant (uuid kid `K`, slug `S`, `schema_name = tenant_<S>` — created by the provision path, never `tenant_<K>`).
2. Call `CreateBooking` authenticated as tenant `K`: the handler sets `creationArgs.TenantScope = tc.TenantID` (the uuid, `booking_grpc.go:151`, telem via `jwt_tenant_interceptor.go:311`) and starts the saga.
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
5. Disposition of the zombies: verify the observed run `5d796baf-b55a-4dcd-9fff-bdbb56a505e4` (WorkflowID `2320e7fc-1140-4be2-af6e-6640d76a3f2d:booking:create:4a8196a2-27eb-4d5a-ae88-c2970e356491`, namespace `csprng-saga`) executed only `CheckIdempotency` reads that found nothing (42P01 before any write → no booking row was written for `4a8196a2-27eb-4d5a-ae88-c2970e356491` in any schema), then terminate it AFTER the fix lands — and terminate TKT-298's zombie run `51d7a547-f8cb-40cb-8280-3de21a261090` in the same sweep. Record both outcomes in the decision log.
6. Respect the interleave rule: `booking_wiring.go` carries another lane's UNCOMMITTED changes (see Risks). Do not stage or revert them; if the fix must edit uncommitted lines, stop and escalate.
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

## Acceptance criteria

- [ ] AC1: **The `BunStore` no longer derives the schema from kid; it resolves the authoritative schema (`tenants.schema_name` keyed by the tenant uuid row), per the backend-lead's recorded ruling.** Pass bar: **Condition 1:** `rg -n "models.SchemaName\(kid\)" apps/core/internal/booking/bun_store.go` → no match (the derivation is gone from `withTenant`); **Condition 2:** the fix shape recorded in the decision log matches the implementation file:line (resolver seam wired from the row/directory-backed source, or `SELECT schema_name FROM tenants WHERE id` inside the tx before `SET LOCAL search_path`); **Condition 3:** `rg -n "ValidateTenantScope|ErrInvalidTenantScope" apps/core/internal/booking/bun_store.go` shows both preserved; **Condition 4:** the Temporal creation args carry no schema/slug string — assertions in the test suite (opaque ids only, ADR-039).
- [ ] AC2: **A test proves the fix on the mismatch setup: a tenant row whose `schema_name != "tenant_" + kid` still resolves the correct schema and reaches the bookings table.** Pass bar: a test runs that setup (tenant row seeded with `schema_name = tenant_<slug>`, kid = uuid distinct from slug), asserts the resolved schema equals the row value, and reaches a `bookings` query/write without 42P01. The test command + asserted strings are pinned in `## Verification`. The RED condition is documented at cut: the same setup on HEAD fails 42P01 → `ErrSagaUnavailable` (that is the defect).
- [ ] AC3: **No regression in the existing tenant-isolation assertions.** Pass bar: `go test ./apps/core/internal/booking/...` with venue — `bun_store_integration_test.go`'s existing suite (fixtures may be updated per the recorded landing plan) and the RLS/tenant-isolation assertions (kid A cannot read kid B's rows) pass.
- [ ] AC4: **The toolchain is green for the touched paths.** Pass bar: `go vet ./apps/core/...` → exit 0; `go build ./apps/core/...` → exit 0; `go test ./apps/core/internal/booking/... ./apps/core/internal/server/...` → pass.
- [ ] AC5: **Zombie disposition recorded (this run + TKT-298's).** Pass bar: a decision-log row names run `5d796baf-b55a-4dcd-9fff-bdbb56a505e4` (WorkflowID `2320e7fc-1140-4be2-af6e-6640d76a3f2d:booking:create:4a8196a2-27eb-4d5a-ae88-c2970e356491`, namespace `csprng-saga`), records that it executed only `CheckIdempotency` reads that found nothing and wrote no booking row (`4a8196a2` absent from every schema before termination), terminates it AFTER the fix lands, AND terminates TKT-298's zombie `51d7a547-f8cb-40cb-8280-3de21a261090` in the same sweep — or records the deferred reason with an owner.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
```

### Cut-time bar runs — 2026-10-29 (the bars are proven RUNNABLE; a red bar here is red because the work has not been done)

```
AC1  rg -n "models.SchemaName\(kid\)" apps/core/internal/booking/bun_store.go     → :294 match (RED BY DESIGN: the derivation stands)
AC1  rg -n "ValidateTenantScope|ErrInvalidTenantScope" apps/core/internal/booking/bun_store.go → :288,:292,:296,:316,:335-present (GREEN: the guards exist and are preserved by any shape; AC1 keeps them asserted at close)
AC1  caller inventory rg "SchemaName\(" apps/core/internal apps/core/cmd -g '!*_test.go'    → :294 is the ONLY row-id caller; slug callers at seed/store.go:85, provisioner.go:433, models/tenant.go:452,543, models/tenant_column_convergence.go:174 (verified at cut)
AC2  (mismatch-resolves test)                                                    → DOES NOT EXIST (RED BY DESIGN); the remaining 42P01 is the defect it will turn green
AC3  go test ./apps/core/internal/booking/... (venue)                            → NOT RUN AT CUT TIME (implementer's gate)
AC4  go vet / go build / go test compartment                                     → NOT RUN AT CUT TIME (implementer's gate per AC4)
AC5  (zombie disposition)                                                        → NOT DONE AT CUT TIME (post-fix operational step per Plan step 5)
```

## Files touched (TKT-299)

One row per file, with the commit that introduced it. The section is append-only: a superseding row is added, never a rewrite. The cut commit's SHA is filled in by a follow-up appended row once it lands.

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-299-booking-store-schema-derivation-mismatch.md` | The cut — the research-backed fix ticket for the booking store's schema-derivation mismatch | `pending` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-29 | project-manager (cutter) | The cut — research-backed fix ticket | **No code was written and no test suite was run** for this slice — a `draft` ticket whose AC bars are RED BY DESIGN until the implementer lands them; the cut-time bar runs are recorded in `## Verification`. The diagnosis is evidence-backed; every file:line anchor was verified against the tree at cut, and the psql `schema_name` evidence is recorded as the cutting Supervisor's verification against the local durable cluster at 2026-10-29 ~03:46-03:52 +08:00. The cut's own gates (ticket uniqueness, doc integrity, path leak) are recorded in the cutter's session log. |

## Risks / open questions

- **The fix shape is a two-way-door choice, but its blast radius differs.** Shape (a) (injected resolver) touches the composition root and keeps every existing fixture green by injection; shape (b) (in-tx lookup) is the smaller seam but converts a silent mis-derivation into a lookup fail — which is correct — and requires tenants-row seeds in `bun_store_integration_test.go` fixtures (and any other live-suite fixture that fabricates a tenant). **Owner of the ruling: backend-lead**; the shapes are compared in the seeded decision row.
- **The `ErrSagaUnavailable`-retryable loop is the correct default for transient IO — not for a permanently unaddressable schema.** While this ticket kills the number, consider (implementer's discretion, no scope commitment): a fail-fast classification for a non-resolvable kid, since Temporal retries an unaddressable schema forever either way. Any such added classification needs the lead's sign-off in review.
- **A uuid kid that is NOT in the tenants table** (a stale/bogus tenant_id claim) currently dies the same silent 42P01 way; after the row-lookup mapping it should be `ErrInvalidTenantScope` (caller-side, fail fast) — the fix makes that behavior change a property to assert, not a hazard. The lead's ruling records it.
- **Working-tree interleave note for the implementer:** `booking_wiring.go` currently carries UNCOMMITTED changes from another lane (an `ident` query using `.Where("user_id = ?")` and `booking_grpc.go` debug `fmt.Println` blocks near :146-:156). Those belong to that lane, not this fix — the implementer may not stage or revert them; if the fix must edit the same function/lines, stop and escalate to the Supervisor.
- **The zombie sweep is not enumerated as a namespace-wide query.** Attempt 3 was observed for one run; other booking-create attempts before 2026-10-29 03:46:36 may have left additional zombies in either failure mode. AC5's disposition step should sweep the namespace for open runs and record each disposition.
