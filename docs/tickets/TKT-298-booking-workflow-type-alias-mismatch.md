<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Fix "unable to find workflow type: BookingCreationWorkflow" — production start-by-function fails under DisableRegistrationAliasing

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, workflow, booking
- **Status:** done
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: project-manager (research-backed cut); implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-10-29
- **Linked sessions:** `docs/sessions/2026-10-29.md`
- **Related:** [TKT-188](TKT-188-booking-crud-saga.md) / [TKT-188e](TKT-188e-booking-saga-temporal-worker-wiring.md) (the booking saga + Temporal production wiring this defect ships with); [TKT-125](TKT-125-l1-client-root-key-booking-pii.md) family (the booking crypto this saga persists PENDING rows for)

## Goal

Production `CreateBooking` starts the booking-creation workflow under the typed name its worker actually registers: after this ticket, the start request records workflow type `BookingCreation` (the registered type string `booking.WorkflowTypeCreate`), the workflow task is picked up and executes, a PENDING booking row is written, and the `unable to find workflow type: BookingCreationWorkflow` failure — with its indefinite retry zombie — no longer occurs. The e2e test that exists today asserts the start's exact workflow type, so this failure mode can never regress silently.

## Background / context

**Observed (2026-10-29 03:30:03, worker warn log):**

```
WARN Failed to process workflow task. Namespace csprng-saga TaskQueue BookingCreation
WorkerID 2986116@<worker-host>@ WorkflowType BookingCreationWorkflow
WorkflowID 2320e7fc-1140-4be2-af6e-6640d76a3f2d:booking:create:97729d10-e97a-4253-bf65-ba8342455677
RunID 51d7a547-f8cb-40cb-8280-3de21a261090 Attempt 9
Error unable to find workflow type: BookingCreationWorkflow. Supported types: [BookingCreation]
```

(Note: the observed log's WorkerID worker-host token is redacted under
`scripts/gate-path-leak.mjs` P3/P4 — machine identity is not committable in this
repo. Every bug-relevant field above is verbatim: Namespace, TaskQueue,
WorkflowType, WorkflowID, RunID, Attempt, and the exact Error string.)

**Root cause (fully diagnosed, evidence-backed):**

1. **Production disables registration aliasing** — `apps/core/internal/server/server.go:1393-1396`:
   `worker.New(deps.WorkflowClient, booking.WorkflowTypeCreate, worker.Options{DisableRegistrationAliasing: true})`.
   This is **deliberate and documented** (`apps/core/internal/booking/workflow.go:75-108`): string-name
   registrations must resolve without function-name aliases, because with aliasing on the string
   name and the function reference are both registered and a deployed worker can answer an
   activity call with the wrong binding (workflow.go:96-100).
2. **The only registered workflow type is `BookingCreation`** — `booking.WorkflowTypeCreate = "BookingCreation"`
   (workflow.go:90-91 registration with `Name: WorkflowTypeCreate`, `:104` the constant).
3. **The production start call passes the FUNCTION symbol** — `apps/core/internal/server/booking_grpc.go:159-162`:
   `s.workflowClient.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: workflowID, TaskQueue: booking.WorkflowTypeCreate}, booking.BookingCreationWorkflow, creationArgs)`,
   the function-symbol argument on line `:162`.
4. **SDK start-time resolution** (go.temporal.io/sdk v1.49.0, `internal_worker.go:2823 GetWorkflowFunctionName`):
   a `reflect.Func` argument falls back to `getFunctionName()` = the runtime name `BookingCreationWorkflow`;
   it maps through `r.getWorkflowAlias(...)` only, and with the `disableAliasing` registry
   (`internal_worker.go:2547`) no alias is ever created for it. So the start request records
   workflow type `BookingCreationWorkflow`.
5. **The worker finds no such type** — `internal_worker.go:1047` emits the exact observed error.
   The workflow task fails and Temporal retries it with backoff indefinitely (Attempt 9 at the
   time of the log). The run is a **zombie**: it never executes one line of workflow code, no
   activity runs, no PENDING row is written, and it keeps consuming worker poll slots until
   terminated or patched.

**Why the e2e test did not catch it:**

`apps/core/internal/server/booking_workflow_e2e_test.go:133-157` bridges a `fakeTemporalClient` to
`env.ExecuteWorkflow(booking.BookingCreationWorkflow, args)` on the testsuite environment, whose
registry has **aliasing ENABLED (default)** — so the fn→`"BookingCreation"` alias resolves and the
workflow runs. The fake bridge (`booking_workflow_e2e_test.go:28-43`) records only
`lastWorkflowID` (`:36`), **discards `options.TaskQueue`** (`:37`, `_ = options.TaskQueue`), and passes
the raw symbol through (`:38`) — the exact workflow type the start request would carry is never
asserted. Production's `DisableRegistrationAliasing: true` was never replicated in the test, so the
reproduction of the AC-covering intent exists but is **vacuous for this failure mode**. Note the
stale comment at `booking_workflow_e2e_test.go:128-130` referencing a removed
`SetDisableRegistrationAliasing` call.

## Scope

- In scope:
  - **The production start path in `CreateBooking`** (`apps/core/internal/server/booking_grpc.go:159-162`): start the workflow under the registered type `"BookingCreation"` — e.g. pass the string `booking.WorkflowTypeCreate` instead of the function symbol (SDK `GetWorkflowFunctionName` handles `reflect.String` verbatim, `internal_worker.go:2827-2829`). The chosen fix direction may be adjusted by the implementer (e.g. register the fn alias in production) but MUST keep `DisableRegistrationAliasing: true` on the worker unless its recorded rule (`workflow.go:75-108`) is formally revised in the same change.
  - **A test that reproduces the mismatch**: with `DisableRegistrationAliasing` set, a start-by-function MUST fail/type to `BookingCreationWorkflow` while a start-by-type-string resolves to `BookingCreation` — i.e. the e2e fake client asserts the exact workflow type the start would carry (not just the workflow ID).
  - **The e2e fake client bridge** (`booking_workflow_e2e_test.go:28-43`) aligned so it no longer diverges from the production start-call signature (string vs function symbol is asserted), and the stale comment at `:128-130` is corrected.
  - **Toolchain green for the touched paths** and the disposition of the existing zombie run recorded in the decision log.
- Out of scope / non-goals:
  - **The workflow/activity registration rule itself** (`workflow.go:75-108`, `DisableRegistrationAliasing`) — it stays, unless it is formally revised in the same change with its own reasoning (one-way-door; see Risks).
  - **The saga's workflow code, activities, and PENDING-row persistence** (`booking.SagaService`, `CreationActivities`) — untouched; they are correct and were never executed.
  - **Other Temporal workflow types and their start sites** — the diagnosis and fix are scoped to the booking-creation creation path.
  - **Temporal server/CLI operational tooling** beyond the one terminate disposition of run `51d7a547`.
  - **The other lane's uncommitted work** in `booking_wiring.go` (see Risks — only that file is dirty as of the 2026-10-29 pass-1 write-time verification; `booking_grpc.go` is clean).

**Interface boundary.** This ticket CONSUMES the Temporal Go SDK's start-time type-resolution rules
(`GetWorkflowFunctionName` / the `disableAliasing` registry) and its own registered type contract.
The SDK half is fixed upstream behaviour (cited, not modified — SDK v1.49.0); this ticket's half is
the start-call argument shape in Core and the test bridge's fidelity to it.

## Prerequisites

- **Go toolchain** for AC4 (build + vet + test; added at the 2026-10-29 pass-1 review).
- **`CSPRNG_RLS_TEST_DATABASE_URL` must be set to the sanctioned scratch venue** —
  `postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable` — for `go test ./apps/core/internal/server/...`. The
  venue-arming harness is `apps/core/scripts/test.sh:71-83`; without the env, the server suite's
  `deny_path_telemetry_test.go:69-71` and `pipeline_wiring_observability_test.go:122-124` each
  `t.Fatal` ("CSPRNG_RLS_TEST_DATABASE_URL is not set"), so unset-env is a hard failure, not a skip
  (`tenant_db_opener_test.go:65` / `provider_embeddings_writer_test.go:318` additionally resolve their
  row-backed handles against a venue with the `:15432` port assert).
- **AC5 reachability:** the `temporal` CLI must reach the dev Temporal server at `localhost:7233`
  (Tilt port-forwards the `temporal` resource there — Tiltfile:140-141; the in-cluster
  `temporal` service is ClusterIP), namespace `csprng-saga`, for the zombie-run lookup/terminate of
  AC5; `psql` access to the dev Postgres backing dev core — Tilt port-forwards the `postgres`
  resource at `localhost:5432` (Tiltfile:59-60) — for the booking-row existence check of AC5/Plan step 4.
- **STOP LINE:** if the dev Temporal server is unreachable, AC5 records the disposition as
  "deferred with owner" (owner: backend-lead) and the ticket still closes on AC1-AC4; the
  unreachable dev server does not block the ticket.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. Deploy core in production mode (Temporal worker wired per `server.go:1385-1399` with `DisableRegistrationAliasing: true`) and call `CreateBooking` gRPC → the handler reaches `booking_grpc.go:159-162` and calls `s.workflowClient.ExecuteWorkflow(...)` passing the **function symbol** `booking.BookingCreationWorkflow` (on the `:162` argument line).
2. The SDK records the start request with workflow type `BookingCreationWorkflow` (start-by-function fallback name; no alias exists under `disableAliasing`).
3. The worker polls the task, looks up `BookingCreationWorkflow` among its registered types (`[BookingCreation]`), and fails with `unable to find workflow type: BookingCreationWorkflow` (`internal_worker.go:1047`), logging the observed WARN.
4. Temporal retries the unstartable task with backoff indefinitely (observed at Attempt 9); the run never executes and never terminates on its own.

**Expected:** the start request records workflow type `BookingCreation` and the worker executes the saga (activities run, PENDING row written).
**Actual:** workflow task fails `unable to find workflow type: BookingCreationWorkflow. Supported types: [BookingCreation]`, retried indefinitely; no activity runs, no PENDING row written, worker poll slots consumed by a zombie run.
**Reproduces on:** production wiring at the observed 2026-10-29 03:30:03 log (namespace `csprng-saga`, TaskQueue `BookingCreation`, RunID `51d7a547-f8cb-40cb-8280-3de21a261090`, Attempt 9). Environment: the local dev worker host (worker-host token redacted under gate-path-leak P3/P4). Does NOT reproduce under the testsuite environment (aliasing enabled), which is why the e2e suite is green.

**The fix** — start-by-type-string direction (implementer may adjust per AC1): in `apps/core/internal/server/booking_grpc.go:159-162`, pass `booking.WorkflowTypeCreate` (`"BookingCreation"`) instead of the function symbol `booking.BookingCreationWorkflow` (the fn symbol sits on the `:162` argument line), so `GetWorkflowFunctionName` returns the string verbatim (`internal_worker.go:2827-2829`) and the start records the registered type. Exact snippet and final `file:line` recorded here at close.

**The fix as landed** (2026-10-29, commit fc4039527d9e996800918292c87947fb8fade584) — start-by-type-string adopted: `apps/core/internal/server/booking_grpc.go:160-164`, the argument line being :163:

```go
		run, err := s.workflowClient.ExecuteWorkflow(ctx, client.StartWorkflowOptions{
			ID:        workflowID,
			TaskQueue: booking.WorkflowTypeCreate,
		}, booking.WorkflowTypeCreate, creationArgs)
```

The workflow argument is the string constant `booking.WorkflowTypeCreate` (`"BookingCreation"`); the adjacent `CreateBooking` doc comment was updated in the same change to name the registered type (previously it referenced the `BookingCreationWorkflow` function symbol). `run.Get(ctx, &result)` and everything else in the handler are byte-unchanged.

## Implementation details

- **The registered type contract (consumed, not changed):** `booking.WorkflowTypeCreate = "BookingCreation"` (`workflow.go:104`), registered via `RegisterWorkflowWithOptions(BookingCreationWorkflow, workflow.RegisterOptions{Name: WorkflowTypeCreate})` (`workflow.go:90-91`). The wire name in history today is `BookingCreation`; the fix preserves it.
- **The start-site detail this ticket commits to:** the `ExecuteWorkflow` call in `CreateBooking` carries either the string `booking.WorkflowTypeCreate` (preferred) or a production-registered fn alias — never a bare function symbol with `DisableRegistrationAliasing: true`. Whatever the implementer chooses, the start request's workflow type MUST equal the worker's registered type `"BookingCreation"`, asserted by test.
- **Worker options are invariant:** `worker.New(deps.WorkflowClient, booking.WorkflowTypeCreate, worker.Options{DisableRegistrationAliasing: true})` (`server.go:1393-1396`) is unchanged unless `workflow.go:75-108`'s rule is formally revised in the same change.
- **Test-bridge contract:** the e2e fake `workflowStarter` asserts the **workflow type the start request would carry** on the wire — with a `DisableRegistrationAliasing`-equivalent environment it must decree `BookingCreationWorkflow` (mismatch reproduction) and under the fixed start it must decree `BookingCreation` — not merely record the workflow ID. The stale `:128-130` comment is corrected in the same change.
- **Try-time / result handling:** `run.Get(ctx, &result)` (`booking_grpc.go:167-168`) and the `CreationResult` shape are unchanged.
- **Zombie disposition:** run `51d7a547-f8cb-40cb-8280-3de21a261090` is terminated *after* the fix lands, only after verifying no booking row exists for `97729d10-e97a-4253-bf65-ba8342455677` (see Plan step 4 and decision log).

## Plan

1. Record the fix-direction decision in the decision log (if not start-by-type-string, state it with reasoning and the `workflow.go:75-108` interaction).
2. Implement the fix in `CreateBooking` (`booking_grpc.go:159-162`) per the recorded decision; keep `DisableRegistrationAliasing: true` standing.
3. Write the reproducing assertion in the e2e bridge: the fake client records and asserts the exact workflow type the start carries; add the disable-aliasing mismatch case (start-by-function types `BookingCreationWorkflow`) and the start-by-type-string case (types `BookingCreation`); align the bridge to the production start-call signature and fix the stale `:128-130` comment.
4. Disposition of the existing zombie run: verify no booking row exists for `97729d10-e97a-4253-bf65-ba8342455677`, then terminate run `51d7a547-f8cb-40cb-8280-3de21a261090` (WorkflowID `2320e7fc-1140-4be2-af6e-6640d76a3f2d:booking:create:97729d10-e97a-4253-bf65-ba8342455677`, namespace `csprng-saga`) via temporal CLI; record the outcome in the decision log.
5. Respect the interleave rule (re-verified at the 2026-10-29 pass-1 write time): `booking_grpc.go` is CLEAN at both HEAD and the worktree — the implementer stages it whole by explicit pathspec. `booking_wiring.go` alone still carries uncommitted foreign work (see Risks) — untouchable; if the fix must edit the same lines, stop and escalate.
6. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. (Fix is expected under 5 production lines, but the wire-type/serialization surface makes the full review the safe default; the lead rules on the narrow path per the 2026-10-26 directive.)
7. Doc-integrity gate (owner: devops-qa — the FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs` → exit 0 with REGRESSION 0; record in `## Audit`.
8. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning.
A decision without reasoning is incomplete — explain the why, not just the what.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-10-29 | Preferred fix is **start-by-type-string**: pass `booking.WorkflowTypeCreate` (`"BookingCreation"`) in `CreateBooking` instead of the function symbol. | A minimal single call-site change (`booking_grpc.go:167`); preserves the documented `DisableRegistrationAliasing` rule (`workflow.go:75-108`) and the wire name `BookingCreation` already in history; SDK `GetWorkflowFunctionName` handles `reflect.String` verbatim (`internal_worker.go:2827-2829`), so the start request records exactly the registered type. | Dropping `DisableRegistrationAliasing` (REJECTED: contradicts the workflow.go:75-108 recorded rule and re-exposes the wrong-binding alias risk it exists to prevent); renaming `WorkflowTypeCreate` to `"BookingCreationWorkflow"` (REJECTED: wire-history name churn for no benefit). |
| 2026-10-29 | Old **zombie runs can never execute** and are terminated after the fix lands. | The recorded start type is immutable in a workflow run's history (`BookingCreationWorkflow`), and no worker ever registered that type — the run can never be picked up even after the fix; terminate run `51d7a547-f8cb-40cb-8280-3de21a261090` (namespace `csprng-saga`) via temporal CLI after verifying no booking row exists for `97729d10-e97a-4253-bf65-ba8342455677`. | Leaving the zombie retrying indefinitely (REJECTED: it consumes worker poll slots forever); deleting/compacting the namespace (REJECTED: disproportionate and destroys unrelated history). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **Pass-1 promotion review verdicts recorded:** TECHNICAL lane HOLD (2 blockers, impl-detail grade B− — acceptable, rises to A− after the fix set) + LIFECYCLE lane HOLD (4 blockers). All blockers are fixed in this pass-1→2 fix set; the `Status` promotion (draft → open) rides the SAME commit as the fixes. | The two read-only lanes converged: the ticket is technically and lifecycle-sound after the numbered fixes; promotion is not a separate act from the fixes because the fixes make the ticket committable and the gate runs on the commit. | Promoting before the fixes (REJECTED: the index and header would promise an implementable ticket the pre-flight has not cleared); retagging instead of fixing the taxonomy (REJECTED: adopted ruling below, R4). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **Anchor correction (superseding row for the anchors in decision row 1 above:** `booking_grpc.go:167`)** — the production start call is `apps/core/internal/server/booking_grpc.go:159-162`, with the function-symbol argument on the `:162` line (`}, booking.BookingCreationWorkflow, creationArgs)`), and `run.Get(ctx, &result)` sits at `:167-168`. All `:164-167` / `:167` (fix target) / `:171-172` occurrences in Background item 3, Reproduction step 1, Implementation details, Plan step 2 and the cut-time bar table are corrected in place to `:159-162` / `:162` / `:167-168`. | Byte-verified at the pass-1 write time against `git show HEAD:apps/core/internal/server/booking_grpc.go` and the worktree (identical): the cut-time anchors were taken against a tree that then still carried the other lane's debug block, which has since vanished; anchors drift under concurrent lanes, so every edit is re-verified byte-level immediately before writing. | Keeping the cut-time anchors as-is (REJECTED: stale anchors send the implementer to the wrong lines — the exact failure class this ticket exists to prevent). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **Interleave ruling settled (supersedes the cut-time interleave note):** `booking_grpc.go` is CLEAN at both HEAD and the worktree; only `booking_wiring.go` carries uncommitted foreign work (`bookingIdentityResolver` query change). The fix site is stageable whole by explicit pathspec; `booking_wiring.go` is untouchable. | Re-verified with `git status --short` + `git diff` at write time: `booking_grpc.go` shows no modifications; `booking_wiring.go` shows 1 file / 1 insertion / 1 deletion. The cut-time note named both files dirty — half-stale, because the debug block it described has landed or vanished elsewhere. | Treating both files as foreign (REJECTED: it would forbid staging the fix's own site in a clean file without cause); staging `booking_wiring.go` to "keep the tree consistent" (REJECTED: classic swept-index hazard under the concurrency rule). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **`## Prerequisites` added** (R3, lifecycle): (a) Go toolchain for AC4; (b) `CSPRNG_RLS_TEST_DATABASE_URL` pinned to the sanctioned venue (test.sh:71-83 arming; deny-path/observability tests hard-fail when unset); (c) AC5 needs the temporal CLI at `localhost:7233` (Tilt `temporal` resource port-forward, namespace `csprng-saga`) plus psql to the dev Postgres (`localhost:5432`, Tilt `postgres` resource) for the row check; (d) STOP LINE — unreachable dev Temporal server ⇒ AC5 records "deferred with owner", it does not block the ticket. | Lifecycle lane found the ticket lacking environment prerequisites a dispatching lane cannot guess; each item cites its verified carrier (test files, test.sh, Tiltfile), and the STOP LINE keeps an operational dependency from converting a code fix into a blocked ticket. | Leaving reachability implicit (REJECTED: the implementer would improvise the venue and the CLI target); making AC5 blocking on infra (REJECTED: one-way-door coupling of a code fix to environment availability). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **Tag-taxonomy ruling adopted (R4):** `docs/tickets/README.md`’s tag vocabulary line is AMENDED to include `booking` and `workflow` — the ticket is NOT retagged; its `backend, workflow, booking` header stays. | README:5’s vocabulary did not list them, but 3 corpus tickets already carry `booking` and 2 carry `workflow`; amending the taxonomy documents existing practice (sanctioned precedent: TKT-051f’s retag ruling showed amendment is the sanctioned alternative). | Retagging TKT-298 to fit the old vocabulary (REJECTED: it would strip specificity from a two-domain ticket); forbidding the tags (REJECTED: contradicts corpus reality already on the index). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **Housekeeping batch adopted (R5, non-blocking):** Related tokens converted to repository links (exact filenames globbed: TKT-188-booking-crud-saga.md, TKT-188e-booking-saga-temporal-worker-wiring.md, TKT-125-l1-client-root-key-booking-pii.md); Files-touched follow-up row appended naming cut commit `c14c965450ef97f18ef4ab9a8c2fbd73e3f28988`; AC1 Condition 3 deduped to "Condition 3 = AC4 green". | All three are readability/dedupe fixes with zero contract impact; they ride the same commit because the review loop already blessed the batch. | Landing housekeeping in a separate commit (REJECTED: review-loop overhead for no isolation benefit). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **Red-by-design classification confirmed by BOTH lanes:** AC1-Condition 1, AC2, AC3, AC5 are deliverable-absent bars red purely because the work has not been done; the §2a override applies (cut tickets may close cut-time bar runs without stabilisation helpers). | Both lanes checked each red bar against the tree and found no stabilisation helper required — the bars are self-executing `rg`/test commands with the deliverable simply missing yet; recorded so the implementer does not mistake a cut-time red for a blocker. | Treating any red bar as a gate failure at cut (REJECTED: the cut-time bar section exists precisely to prove runnability, not greenness). |
| 2026-10-29 pass-1 review, rulings settled/adopted | **Venue-on-AC4 clause adopted (R6, technical advisory):** AC4's pass bar now REQUIRES `CSPRNG_RLS_TEST_DATABASE_URL` set to the sanctioned venue; the Verification commands block cites the venue, and the authoritative arming harness is `apps/core/scripts/test.sh:71-83`. | Without the env, 2 unrelated venue tests hard-fail (`deny_path_telemetry_test.go:69-71` and `pipeline_wiring_observability_test.go:122-124` each `t.Fatal` at unset) — so an otherwise-clean `go vet`/build is not "toolchain green" while the server suite is red; the venue pin belongs inside AC4's bar, not in prose. | Leaving the venue requirement implicit (REJECTED: a passing vet/build would mask 2 failing venue tests in the same suite invocation); moving it to `## Prerequisites` only (REJECTED: the done-bar must carry what the implementer must execute, prerequisites only note what must exist). |
| 2026-10-29 (backend-dev lane, commit fc4039527d9e996800918292c87947fb8fade584) | **start-by-type-string adopted** — `CreateBooking` now passes `booking.WorkflowTypeCreate` (`"BookingCreation"`) as the `ExecuteWorkflow` workflow argument (`booking_grpc.go:160-163`), replacing the function symbol; `DisableRegistrationAliasing: true` stands unchanged. | Mirrors the ticket's pre-settled preferred direction: a minimal single-argument change, the wire name `BookingCreation` already in history is preserved, the recorded aliasing rule (`workflow.go:75-108`) is untouched, and the SDK's `GetWorkflowFunctionName` returns a `reflect.String` argument verbatim (`internal_worker.go:2827-2829`) so the start records exactly the registered type — the only type a disable-aliased worker can resolve. | Passing the function symbol (REJECTED: under `disableAliasing` it decrees the runtime fallback name `BookingCreationWorkflow`, unregistered — the bug itself); registering a production fn alias (REJECTED: creates the double-binding surface the aliasing ban exists to prevent, and churns the contract `workflow.go:75-108` protects). |
| 2026-10-29 (backend-dev lane, same commit) | **SDK-API findings for the test environment (verified against v1.49.0):** (a) the aliasing knob is `(*testsuite.WorkflowTestSuite).SetDisableRegistrationAliasing(bool)` (`internal/workflow_testsuite.go:189`; `testsuite.WorkflowTestSuite` is a public type alias of `internal.WorkflowTestSuite`) and MUST be set before `NewTestWorkflowEnvironment()` (registry built with `disableAliasing` at `internal_workflow_testsuite.go:297`); `TestWorkflowEnvironment.SetWorkerOptions` is NOT a carrier for it. (b) The testsuite auto-registers function arguments at execution time (`internal_workflow_testsuite.go:611`), so an in-process by-func start does NOT reproduce the worker-side failure directly; the repro executes the decreed failure-mode type string `"BookingCreationWorkflow"` (a string argument skips auto-register) through the env's registry lookup (`internal_workflow_testsuite.go:697-702`) and panics with the observed error verbatim — the same lookup the real worker performs at `internal_worker.go:1047`. (c) The fix kernel is mirrored in the fake bridge as `workflowTypeArg` (string → verbatim; func → runtime name's last `.` segment, `-fm` trimmed), which the bridge applies to the exact `workflow any` the production call passes. | Empirical verification beats assumption: the brief's suggested "TestWorkflowEnvironment executing BY FUNC fails with unable to find workflow type" turned out NOT to hold in-process because of (b); the repro was re-shaped around the decreed type string, which exercises the same registry path and reproduces the error byte-for-byte. Both decreed type strings are pinned by tests either way (`"BookingCreation"` fixed / `"BookingCreationWorkflow"` failure mode). | Asserting the failure via the function symbol directly on the testsuite env (REJECTED: contradicted by (b) — it auto-registers the fn and runs under the fallback type, i.e. it would assert nothing); skipping the SetDisableRegistrationAliasing knob because "the suite default is good enough" (REJECTED: aliasing-enabled is precisely the vacuous-green mode the bug escaped through). |
| 2026-10-29 (close-out, Supervisor-verified probes ~04:41 local) | **AC5 disposition — decision row 2 SUPERSEDED: both runs reached terminal FAILED on their own; termination moot.** Facts (all probe-executed): psql on the durable dev cluster (localhost:5432, db csprng) returned `count(*) = 0` for booking id `97729d10…` in schema `tenant_ggwp` (and `0` for sibling `4a8196a2…`) — no booking row was ever written; `temporal workflow describe` (CLI against localhost:7233, namespace csprng-saga) shows run `51d7a547…` Status **FAILED** (terminal; RunTime 19m50.57s, StateTransitionCount 33, failure chain "activity error → booking saga store is unavailable → database error 42P01") and sibling `5d796baf…`/`4a8196a2…` FAILED with the same chain; `temporal workflow terminate` on both WorkflowIDs was rejected "workflow execution already completed". The zombie premise (never-executable run) expired once the locally shipped binary carried this ticket's type fix: the start resolved, the tasks were picked up, the workflow actually executed (StateTransitionCount 33), the saga's activity retries ran to exhaustion against the TKT-299 schema-derivation defect, and the run failed terminally — nothing consumes worker poll slots and no booking row exists to purge. The namespace sweep (Supervisor-verified) confirmed only these two runs ever existed for this TaskQueue (`97729d10…`, `4a8196a2…`), both closed — the Risks bullet's "other zombies" concern is empty. | A terminate bar written against a run that later executed and failed terminally is moot: a `describe`-verified FAILED-with-close run cannot be terminated (temporal rejects it) and by definition re-leases nothing; the AC5 bar's alternative branch ("recorded reason") is satisfied by verified-probe facts rather than a STOP-LINE deferral, which is the stronger of the two. | Terminating anyway (REJECTED: impossible — both rejects returned "workflow execution already completed"); leaving AC5 open for a fresh zombie (REJECTED: the sweep returned only these two runs, both terminal); marking AC5 deferred (REJECTED: nothing was unreachable — every probe executed and succeeded). |

## Acceptance criteria

- [x] AC1: **The production start path in `CreateBooking` starts the workflow under the registered type `"BookingCreation"`.** Pass bar: **Condition 1:** `rg -n "ExecuteWorkflow" apps/core/internal/server/booking_grpc.go` shows the start call passes the string `booking.WorkflowTypeCreate` as the workflow (or the implementer's recorded alternative); **Condition 2:** the worker option `DisableRegistrationAliasing: true` still stands at `apps/core/internal/server/server.go:1393-1396`, or `workflow.go:75-108`'s rule is formally revised in the same change; **Condition 3 = AC4 green** (deduped at the 2026-10-29 pass-1 review — it restated AC4's bars verbatim). Chosen fix direction may be adjusted by the implementer (e.g. register the fn alias in production) but MUST keep `DisableRegistrationAliasing: true` on the worker unless its recorded rule (`workflow.go:75-108`) is formally revised in the same change.
- [x] AC2: **A test reproduces the mismatch.** Pass bar: with `DisableRegistrationAliasing` set (replicated in the test environment), a start-by-function types the request to `BookingCreationWorkflow` (the mismatch reproduction) while a start-by-type-string resolves to `BookingCreation` — i.e. the e2e fake client asserts the exact workflow type the start would carry (not just the workflow ID). The test command + the two asserted type strings are pinned in `## Verification`.
- [x] AC3: **The e2e fake client bridge no longer diverges from the production start-call signature** (string vs function symbol is asserted). Pass bar: `rg -n "lastWorkflowID|options.TaskQueue|workflowType" apps/core/internal/server/booking_workflow_e2e_test.go` shows the bridge records/asserts the workflow type from the start options; the stale `:128-130` comment referencing the removed `SetDisableRegistrationAliasing` call is gone or corrected.
- [x] AC4: **The toolchain is green for the touched paths.** Pass bar: `go vet ./apps/core/...` → exit 0; `go build ./apps/core/...` → exit 0; `go test ./apps/core/internal/server/... ./apps/core/internal/booking/...` → pass — **the run REQUIRES `CSPRNG_RLS_TEST_DATABASE_URL` set to the sanctioned venue** (added at the 2026-10-29 pass-1 review): without it, 2 unrelated venue tests fail — `deny_path_telemetry_test.go:69-71` and `pipeline_wiring_observability_test.go:122-124` each `t.Fatal` when the env is unset — so the venue clause is part of this AC's bar, not incidental.
- [x] AC5: **Disposition of the existing zombie run recorded in the decision log.** Pass bar: a decision-log row names run `51d7a547-f8cb-40cb-8280-3de21a261090` (WorkflowID `2320e7fc-1140-4be2-af6e-6640d76a3f2d:booking:create:97729d10-e97a-4253-bf65-ba8342455677`, namespace `csprng-saga`), records that it executed nothing, verifies no booking row exists for `97729d10-e97a-4253-bf65-ba8342455677` before terminating, and reports the termination (or the recorded reason it is deferred with an owner). *(Ticked at close-out 2026-10-29: the disposition row supersedes decision row 2 — both runs verified terminal FAILED, no-row verified `count(*) = 0`, terminate rejected by Temporal ("workflow execution already completed"); the bar's "recorded reason" branch is satisfied by the probe evidence in `## Verification` and the close-out decision row.)*

## Verification

Commands run and their evidence (implementer pastes outputs at close):
The AC4 test command runs with the sanctioned venue exported first —
`CSPRNG_RLS_TEST_DATABASE_URL=postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable`
(the venue is armed by `apps/core/scripts/test.sh:71-83`):

```
<command 1>  → <exit 0 + summary>
```

### Cut-time bar runs — 2026-10-29 (the bars are proven RUNNABLE; a red bar here is red because the work has not been done)

```
AC1  rg -n "ExecuteWorkflow" apps/core/internal/server/booking_grpc.go              → :162 still passes booking.BookingCreationWorkflow (RED BY DESIGN: start-by-function stands)
AC1  rg -n "DisableRegistrationAliasing" apps/core/internal/server/server.go       → :1395 present (GREEN: the rule is in place)
AC2  (e2e type assertion)                                                          → DOES NOT EXIST (RED BY DESIGN): the bridge discards options.TaskQueue at booking_workflow_e2e_test.go:37 and asserts no type
AC3  rg -n "lastWorkflowID|TaskQueue" apps/core/internal/server/booking_workflow_e2e_test.go → :36/:37 — only workflowID recorded; TaskQueue assigned to _ (RED BY DESIGN); stale comment at :128-130 present
AC4  go vet ./apps/core/... / go build ./apps/core/... / go test ...               → NOT RUN AT CUT TIME (implementer's gate; run at close per AC4)
AC5  (zombie disposition)                                                          → NOT DONE AT CUT TIME (post-fix operational step per Plan step 4)
```

### Implementation runs — 2026-10-29 (backend-dev lane, commit fc4039527d9e996800918292c87947fb8fade584)

```
AC1  rg -n "ExecuteWorkflow" apps/core/internal/server/booking_grpc.go                                    → :160-162 passes booking.WorkflowTypeCreate as the workflow argument; :162 `}, booking.WorkflowTypeCreate, creationArgs)` (GREEN)
AC1  rg -n "DisableRegistrationAliasing" apps/core/internal/server/server.go                              → :1395 `worker.Options{DisableRegistrationAliasing: true},` stands UNCHANGED (GREEN — invariant respected)
AC2  go test (TestWorkflowTypeArg_Decree + TestCreationWorkflow_DisableRegistrationAliasing)              → 3/3 subtests PASS: string executes the saga; failure-mode type string "BookingCreationWorkflow" fails the registry lookup verbatim ("unable to find workflow type: BookingCreationWorkflow. Supported types: [BookingCreation]"); aliasing-enabled fn start resolves (the old vacuous-green contrast). Asserted type strings pinned: "BookingCreation" (fixed) / "BookingCreationWorkflow" (failure mode) (GREEN)
AC3  rg -n "lastWorkflowID|options.TaskQueue|workflowType" apps/core/internal/server/booking_workflow_e2e_test.go → the bridge records lastWorkflowID AND lastWorkflowType (decree: string→verbatim, func→runtime name last '.' segment, "-fm" trimmed — mirrors SDK GetWorkflowFunctionName); `_ = options.TaskQueue` placeholder REMOVED; stale :128-130 comment replaced by a real suite.SetDisableRegistrationAliasing(true) call + accurate comment (GREEN)
AC4  cd apps/core && go vet ./...                                                                         → exit 0
AC4  cd apps/core && go build ./...                                                                       → exit 0
AC4  gofmt -l (booking_grpc.go, booking_workflow_e2e_test.go, booking_workflow_alias_test.go)             → empty (exit 0)
AC4  cd apps/core && CSPRNG_RLS_TEST_DATABASE_URL='postgres://csprngtest_app:csprng-dev@localhost:15432/csprngtest?sslmode=disable' go test ./internal/server/... ./internal/booking/... → exit 0 — "ok github.com/csprng/core/internal/server 15.123s", "ok github.com/csprng/core/internal/booking" (venue localhost:15432 REACHABLE; the full suites, not just the touched tests, are green)
```

SDK-API findings (empirically verified against go.temporal.io/sdk v1.49.0):

- The aliasing knob is `(*testsuite.WorkflowTestSuite).SetDisableRegistrationAliasing(bool)` — `testsuite.WorkflowTestSuite = internal.WorkflowTestSuite` (a type alias), defined at `internal/workflow_testsuite.go:189`. It MUST be set **before** `NewTestWorkflowEnvironment()`: the env's registry is built with `disableAliasing: s.disableRegistrationAliasing` at env creation (`internal_workflow_testsuite.go:297`). `TestWorkflowEnvironment.SetWorkerOptions` is NOT the carrier — its docs state only BackgroundActivityContext / MaxConcurrentSessionExecutionSize / InterceptorChainFactories are honoured.
- The testsuite **auto-registers function arguments** at execution time (`internal_workflow_testsuite.go:611`, `RegisterWorkflowWithOptions(fn, {DisableAlreadyRegisteredCheck: true})`), so an in-process by-func start does NOT reproduce the worker-side "unable to find workflow type" failure directly — it runs under the func's fallback type instead. The failure is reproduced on the decreed failure-mode type string itself: executing `"BookingCreationWorkflow"` (string argument skips auto-register) on the disable-aliased registry goes straight through the env's registry lookup (`internal_workflow_testsuite.go:697-702`) and panics with the observed error VERBATIM — the same lookup the real worker performs (`internal_worker.go:1047`). That is why the AC2 reproduction executes the decreed type string rather than the function symbol.

### AC5 disposition runs — 2026-10-29 (Supervisor-executed probes, ~04:41 local; prose drafted by the closer from the observed outputs — no lead-review wording claimed for these rows)

```
AC5  psql (durable dev cluster localhost:5432, db csprng)
     SELECT count(*) FROM tenant_ggwp.bookings WHERE id='97729d10-e97a-4253-bf65-ba8342455677'
     → 0 — no booking row was ever written; sibling id 4a8196a2-27eb-4d5a-ae88-c2970e356491 → 0
       (GREEN: the no-row-before disposition bar is met)
AC5  temporal workflow describe --address localhost:7233 --namespace csprng-saga \
     --workflow-id 2320e7fc-1140-4be2-af6e-6640d76a3f2d:booking:create:97729d10-e97a-4253-bf65-ba8342455677
     → Run 51d7a547-f8cb-40cb-8280-3de21a261090, Status FAILED (terminal):
       RunTime 19m50.57s, StateTransitionCount 33, CloseTime ~54 min before the probe,
       failure chain "activity error → booking saga store is unavailable → booking: saga store is not
       configured: database error 42P01" (supersession evidence — the run executed and died on the
       TKT-299 schema defect, it is not a live zombie)
AC5  temporal workflow describe (sibling, --workflow-id ...:booking:create:4a8196a2-27eb-4d5a-ae88-c2970e356491... run 5d796baf…)
     → also Status FAILED, same 42P01 failure chain
AC5  temporal workflow terminate (both WorkflowIDs, same address/namespace)
     → rejected "workflow execution already completed" (terminal already) — termination unnecessary;
       completed runs consume no worker poll slots
     Namespace sweep (Supervisor-verified): only these two runs ever existed for TaskQueue
     BookingCreation (97729d10…, 4a8196a2…), both closed — no other zombies to dispose.
```

## Files touched (TKT-298)

One row per file, with the commit that introduced it. The section is append-only: a superseding row is added, never a rewrite. The cut commit's SHA is filled in by a follow-up appended row once it lands.

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-298-booking-workflow-type-alias-mismatch.md` | The cut — the research-backed fix ticket for the booking workflow type mismatch | `pending` |
| `docs/tickets/TKT-298-booking-workflow-type-alias-mismatch.md` | Supersedes the `pending` row above — the cut commit's landed SHA | `c14c965450ef97f18ef4ab9a8c2fbd73e3f28988` |
| `apps/core/internal/server/booking_grpc.go` | The fix — start-by-type-string: the `ExecuteWorkflow` workflow argument becomes `booking.WorkflowTypeCreate`; adjacent doc comment names the registered type | `fc4039527d9e996800918292c87947fb8fade584` |
| `apps/core/internal/server/booking_workflow_e2e_test.go` | The bridge records `lastWorkflowType` (via `workflowTypeArg`, SDK `GetWorkflowFunctionName` mirror); `_ = options.TaskQueue` placeholder removed; production-parity `suite.SetDisableRegistrationAliasing(true)` replaces the stale comment; e2e asserts the start type equals `booking.WorkflowTypeCreate` | `fc4039527d9e996800918292c87947fb8fade584` |
| `apps/core/internal/server/booking_workflow_alias_test.go` | New — the AC2 mismatch reproduction: decree pin (`TestWorkflowTypeArg_Decree`) + disable-aliased reproduction subtests (`TestCreationWorkflow_DisableRegistrationAliasing`: by-string executes, failure-mode type string fails the registry lookup with the observed error verbatim, aliasing-enabled contrast) | `fc4039527d9e996800918292c87947fb8fade584` |
| `docs/tickets/TKT-298-booking-workflow-type-alias-mismatch.md` | Implementation results — AC1-AC4 ticked with evidence, start-by-type-string decision row, SDK-API findings, reproduction snippet, commit SHAs (this commit's own SHA recorded as `pending`, filled by a follow-up row) | `pending` |
| `docs/tickets/TKT-298-booking-workflow-type-alias-mismatch.md` | Pass-1→2 review fix set + promotion to `open` — anchors corrected to `:159-162`/`:162`/`:167-168`, `## Prerequisites` added, tag-taxonomy and housekeeping batches | `2ce0a4228ae0e18d0a7640e1987f457966c0fe2a` |
| `docs/tickets/README.md` | TKT-298 index row promoted `draft → open`; shared tag vocabulary line amended (adds `booking`, `workflow`) | `2ce0a4228ae0e18d0a7640e1987f457966c0fe2a` |
| `docs/sessions/2026-10-29.md` | The backend-dev implementation slice logged (recorded by the dev lane's own commit; named here for traceability, not touched by the close-out) | `2376627b26ecdb3c68ef05ac4f0bcfe375335da3` |
| `docs/tickets/TKT-298-booking-workflow-type-alias-mismatch.md` | Supersedes the `pending` implementation-results row above — its landed SHA | `2376627b26ecdb3c68ef05ac4f0bcfe375335da3` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-29 | project-manager (cutter) | The cut — research-backed fix ticket | **No code was written and no test suite was run** for this slice — a `draft` ticket whose AC bars are RED BY DESIGN until the implementer lands them; the cut-time bar runs are recorded in `## Verification`. The diagnosis is fully evidence-backed (all file:line anchors verified against the tree at cut). The cut's own gates (ticket uniqueness, doc integrity) are recorded in the cutter's report. |
| 2026-10-29 | backend-lead (team lead — code review; reviewer is not the implementer, never the dev agent) | QA-stage code review of `fc4039527d9e996800918292c87947fb8fade584` (code+tests) + `2376627b` (docs) | **grade A — ACCEPT (A floor met).** Reproduction & fix verified: `booking_grpc.go:160-163` passes `booking.WorkflowTypeCreate` ("BookingCreation"); SDK v1.49.0 `GetWorkflowFunctionName` String branch verbatim (internal_worker.go:2827-2829, module source verified); `workflowTypeArg` (`booking_workflow_e2e_test.go:93-107`) byte-faithful to `getFunctionName` (:2794-2811) for the func branch, documented no-alias divergence semantically correct under disable-aliasing. Worker invariant standing server.go:1393-1395. Run personally: `go build`/`go vet` OK, gofmt clean, SA1019 scoped → only TKT-297a pinned-baseline findings (bun_store.go:758, provider_embeddings_writer.go:187; gate `NEW=0`, VERDICT PASS — pre-existing debt, removal trigger = TKT-297a-recorded burn-down follow-up), tests re-ran green on venue `:15432` (decree pin 2/2, repro subtests 3/3 incl. verbatim "unable to find workflow type: BookingCreationWorkflow / Supported types: [BookingCreation]", e2e asserts start type `booking.WorkflowTypeCreate`; coverage: `booking_grpc.go:160-164` count 1). Preconditions clean (paths committed, `Refs: TKT-298` on both commits). AC1-AC4 verified green; AC5 (zombie disposition) remains open — not a code-review blocker, but the closer MUST NOT close the ticket until AC5 or its STOP-LINE deferral with owner is recorded. Minor non-blocking notes: `///` comment typo e2e_test.go:42-44; loose English-name refs e2e_test.go:110/:195; `workflowTypeArg` default branch untested. |

## Risks / open questions

- **The fix direction is a two-way-door choice; the worker rule is (mostly) a one-way door.** Start-by-type-string vs a production fn alias is reversible and left to the implementer with reasoning. Touching the `DisableRegistrationAliasing` rule (`workflow.go:75-108`) is effectively one-way — it governs activity-binding safety in deployment — so it stays standing unless formally revised in the same change.
- **Wire-history courtesy:** every existing run for this TaskQueue was started by function and carries `BookingCreationWorkflow` in its history; the fix does not touch those histories, and zombies from before the fix remain unexecutable by design (terminate per AC5).
- **Working-tree interleave note for the implementer (corrected at the 2026-10-29 pass-1 review; supersedes the cut-time note):** `booking_grpc.go` was re-verified CLEAN at both HEAD and the worktree — the cut-time debug `fmt.Println` observation no longer holds, so the fix site is stageable whole (still by explicit pathspec). `booking_wiring.go` alone still carries UNCOMMITTED foreign work (a `bookingIdentityResolver` query change) belonging to another lane: the implementer may not stage or revert it; if the fix must edit the same function/lines, stop and escalate to the Supervisor.
- **The Try-time zombie count is not enumerated.** Attempt 9 was observed for one run; other booking-create attempts before 2026-10-29 03:30:03 may have left additional zombie runs. AC5's disposition step should sweep the namespace for `BookingCreationWorkflow`-typed runs in flight and record each disposition.
