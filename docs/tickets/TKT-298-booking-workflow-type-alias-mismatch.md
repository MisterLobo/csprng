<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: Fix "unable to find workflow type: BookingCreationWorkflow" — production start-by-function fails under DisableRegistrationAliasing

- **Type:** bugfix
- **Priority:** P2
- **Tags:** backend, workflow, booking
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** author/cutter: project-manager (research-backed cut); implementer(s): (pending); testing: (pending); QA: (pending); closer: (pending)
- **Created:** 2026-10-29
- **Linked sessions:** `docs/sessions/2026-10-29.md`
- **Related:** TKT-188/TKT-188e (the booking saga + Temporal production wiring this defect ships with); TKT-125 family (the booking crypto this saga persists PENDING rows for)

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
3. **The production start call passes the FUNCTION symbol** — `apps/core/internal/server/booking_grpc.go:164-167`:
   `s.workflowClient.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: workflowID, TaskQueue: booking.WorkflowTypeCreate}, booking.BookingCreationWorkflow, creationArgs)`.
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
  - **The production start path in `CreateBooking`** (`apps/core/internal/server/booking_grpc.go:164-167`): start the workflow under the registered type `"BookingCreation"` — e.g. pass the string `booking.WorkflowTypeCreate` instead of the function symbol (SDK `GetWorkflowFunctionName` handles `reflect.String` verbatim, `internal_worker.go:2827-2829`). The chosen fix direction may be adjusted by the implementer (e.g. register the fn alias in production) but MUST keep `DisableRegistrationAliasing: true` on the worker unless its recorded rule (`workflow.go:75-108`) is formally revised in the same change.
  - **A test that reproduces the mismatch**: with `DisableRegistrationAliasing` set, a start-by-function MUST fail/type to `BookingCreationWorkflow` while a start-by-type-string resolves to `BookingCreation` — i.e. the e2e fake client asserts the exact workflow type the start would carry (not just the workflow ID).
  - **The e2e fake client bridge** (`booking_workflow_e2e_test.go:28-43`) aligned so it no longer diverges from the production start-call signature (string vs function symbol is asserted), and the stale comment at `:128-130` is corrected.
  - **Toolchain green for the touched paths** and the disposition of the existing zombie run recorded in the decision log.
- Out of scope / non-goals:
  - **The workflow/activity registration rule itself** (`workflow.go:75-108`, `DisableRegistrationAliasing`) — it stays, unless it is formally revised in the same change with its own reasoning (one-way-door; see Risks).
  - **The saga's workflow code, activities, and PENDING-row persistence** (`booking.SagaService`, `CreationActivities`) — untouched; they are correct and were never executed.
  - **Other Temporal workflow types and their start sites** — the diagnosis and fix are scoped to the booking-creation creation path.
  - **Temporal server/CLI operational tooling** beyond the one terminate disposition of run `51d7a547`.
  - **The other lane's uncommitted work** in `booking_grpc.go` / `booking_wiring.go` (see Risks).

**Interface boundary.** This ticket CONSUMES the Temporal Go SDK's start-time type-resolution rules
(`GetWorkflowFunctionName` / the `disableAliasing` registry) and its own registered type contract.
The SDK half is fixed upstream behaviour (cited, not modified — SDK v1.49.0); this ticket's half is
the start-call argument shape in Core and the test bridge's fidelity to it.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. Deploy core in production mode (Temporal worker wired per `server.go:1385-1399` with `DisableRegistrationAliasing: true`) and call `CreateBooking` gRPC → the handler reaches `booking_grpc.go:164-167` and calls `s.workflowClient.ExecuteWorkflow(...)` passing the **function symbol** `booking.BookingCreationWorkflow`.
2. The SDK records the start request with workflow type `BookingCreationWorkflow` (start-by-function fallback name; no alias exists under `disableAliasing`).
3. The worker polls the task, looks up `BookingCreationWorkflow` among its registered types (`[BookingCreation]`), and fails with `unable to find workflow type: BookingCreationWorkflow` (`internal_worker.go:1047`), logging the observed WARN.
4. Temporal retries the unstartable task with backoff indefinitely (observed at Attempt 9); the run never executes and never terminates on its own.

**Expected:** the start request records workflow type `BookingCreation` and the worker executes the saga (activities run, PENDING row written).
**Actual:** workflow task fails `unable to find workflow type: BookingCreationWorkflow. Supported types: [BookingCreation]`, retried indefinitely; no activity runs, no PENDING row written, worker poll slots consumed by a zombie run.
**Reproduces on:** production wiring at the observed 2026-10-29 03:30:03 log (namespace `csprng-saga`, TaskQueue `BookingCreation`, RunID `51d7a547-f8cb-40cb-8280-3de21a261090`, Attempt 9). Environment: the local dev worker host (worker-host token redacted under gate-path-leak P3/P4). Does NOT reproduce under the testsuite environment (aliasing enabled), which is why the e2e suite is green.

**The fix** — start-by-type-string direction (implementer may adjust per AC1): at `apps/core/internal/server/booking_grpc.go:167`, pass `booking.WorkflowTypeCreate` (`"BookingCreation"`) instead of the function symbol `booking.BookingCreationWorkflow`, so `GetWorkflowFunctionName` returns the string verbatim (`internal_worker.go:2827-2829`) and the start records the registered type. Exact snippet and final `file:line` recorded here at close.

## Implementation details

- **The registered type contract (consumed, not changed):** `booking.WorkflowTypeCreate = "BookingCreation"` (`workflow.go:104`), registered via `RegisterWorkflowWithOptions(BookingCreationWorkflow, workflow.RegisterOptions{Name: WorkflowTypeCreate})` (`workflow.go:90-91`). The wire name in history today is `BookingCreation`; the fix preserves it.
- **The start-site detail this ticket commits to:** the `ExecuteWorkflow` call in `CreateBooking` carries either the string `booking.WorkflowTypeCreate` (preferred) or a production-registered fn alias — never a bare function symbol with `DisableRegistrationAliasing: true`. Whatever the implementer chooses, the start request's workflow type MUST equal the worker's registered type `"BookingCreation"`, asserted by test.
- **Worker options are invariant:** `worker.New(deps.WorkflowClient, booking.WorkflowTypeCreate, worker.Options{DisableRegistrationAliasing: true})` (`server.go:1393-1396`) is unchanged unless `workflow.go:75-108`'s rule is formally revised in the same change.
- **Test-bridge contract:** the e2e fake `workflowStarter` asserts the **workflow type the start request would carry** on the wire — with a `DisableRegistrationAliasing`-equivalent environment it must decree `BookingCreationWorkflow` (mismatch reproduction) and under the fixed start it must decree `BookingCreation` — not merely record the workflow ID. The stale `:128-130` comment is corrected in the same change.
- **Try-time / result handling:** `run.Get(ctx, &result)` (`booking_grpc.go:171-172`) and the `CreationResult` shape are unchanged.
- **Zombie disposition:** run `51d7a547-f8cb-40cb-8280-3de21a261090` is terminated *after* the fix lands, only after verifying no booking row exists for `97729d10-e97a-4253-bf65-ba8342455677` (see Plan step 4 and decision log).

## Plan

1. Record the fix-direction decision in the decision log (if not start-by-type-string, state it with reasoning and the `workflow.go:75-108` interaction).
2. Implement the fix in `CreateBooking` (`booking_grpc.go:164-167`) per the recorded decision; keep `DisableRegistrationAliasing: true` standing.
3. Write the reproducing assertion in the e2e bridge: the fake client records and asserts the exact workflow type the start carries; add the disable-aliasing mismatch case (start-by-function types `BookingCreationWorkflow`) and the start-by-type-string case (types `BookingCreation`); align the bridge to the production start-call signature and fix the stale `:128-130` comment.
4. Disposition of the existing zombie run: verify no booking row exists for `97729d10-e97a-4253-bf65-ba8342455677`, then terminate run `51d7a547-f8cb-40cb-8280-3de21a261090` (WorkflowID `2320e7fc-1140-4be2-af6e-6640d76a3f2d:booking:create:97729d10-e97a-4253-bf65-ba8342455677`, namespace `csprng-saga`) via temporal CLI; record the outcome in the decision log.
5. Respect the interleave rule: `booking_grpc.go` / `booking_wiring.go` carry another lane's UNCOMMITTED changes (see Risks). Do not stage or revert them; if the fix must edit the same lines, stop and escalate.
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

## Acceptance criteria

- [ ] AC1: **The production start path in `CreateBooking` starts the workflow under the registered type `"BookingCreation"`.** Pass bar: **Condition 1:** `rg -n "ExecuteWorkflow" apps/core/internal/server/booking_grpc.go` shows the start call passes the string `booking.WorkflowTypeCreate` as the workflow (or the implementer's recorded alternative); **Condition 2:** the worker option `DisableRegistrationAliasing: true` still stands at `apps/core/internal/server/server.go:1393-1396`, or `workflow.go:75-108`'s rule is formally revised in the same change; **Condition 3:** the build/test gates in AC4 are exit 0. Chosen fix direction may be adjusted by the implementer (e.g. register the fn alias in production) but MUST keep `DisableRegistrationAliasing: true` on the worker unless its recorded rule (`workflow.go:75-108`) is formally revised in the same change.
- [ ] AC2: **A test reproduces the mismatch.** Pass bar: with `DisableRegistrationAliasing` set (replicated in the test environment), a start-by-function types the request to `BookingCreationWorkflow` (the mismatch reproduction) while a start-by-type-string resolves to `BookingCreation` — i.e. the e2e fake client asserts the exact workflow type the start would carry (not just the workflow ID). The test command + the two asserted type strings are pinned in `## Verification`.
- [ ] AC3: **The e2e fake client bridge no longer diverges from the production start-call signature** (string vs function symbol is asserted). Pass bar: `rg -n "lastWorkflowID|options.TaskQueue|workflowType" apps/core/internal/server/booking_workflow_e2e_test.go` shows the bridge records/asserts the workflow type from the start options; the stale `:128-130` comment referencing the removed `SetDisableRegistrationAliasing` call is gone or corrected.
- [ ] AC4: **The toolchain is green for the touched paths.** Pass bar: `go vet ./apps/core/...` → exit 0; `go build ./apps/core/...` → exit 0; `go test ./apps/core/internal/server/... ./apps/core/internal/booking/...` → pass.
- [ ] AC5: **Disposition of the existing zombie run recorded in the decision log.** Pass bar: a decision-log row names run `51d7a547-f8cb-40cb-8280-3de21a261090` (WorkflowID `2320e7fc-1140-4be2-af6e-6640d76a3f2d:booking:create:97729d10-e97a-4253-bf65-ba8342455677`, namespace `csprng-saga`), records that it executed nothing, verifies no booking row exists for `97729d10-e97a-4253-bf65-ba8342455677` before terminating, and reports the termination (or the recorded reason it is deferred with an owner).

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
<command 1>  → <exit 0 + summary>
```

### Cut-time bar runs — 2026-10-29 (the bars are proven RUNNABLE; a red bar here is red because the work has not been done)

```
AC1  rg -n "ExecuteWorkflow" apps/core/internal/server/booking_grpc.go              → :167 still passes booking.BookingCreationWorkflow (RED BY DESIGN: start-by-function stands)
AC1  rg -n "DisableRegistrationAliasing" apps/core/internal/server/server.go       → :1395 present (GREEN: the rule is in place)
AC2  (e2e type assertion)                                                          → DOES NOT EXIST (RED BY DESIGN): the bridge discards options.TaskQueue at booking_workflow_e2e_test.go:37 and asserts no type
AC3  rg -n "lastWorkflowID|TaskQueue" apps/core/internal/server/booking_workflow_e2e_test.go → :36/:37 — only workflowID recorded; TaskQueue assigned to _ (RED BY DESIGN); stale comment at :128-130 present
AC4  go vet ./apps/core/... / go build ./apps/core/... / go test ...               → NOT RUN AT CUT TIME (implementer's gate; run at close per AC4)
AC5  (zombie disposition)                                                          → NOT DONE AT CUT TIME (post-fix operational step per Plan step 4)
```

## Files touched (TKT-298)

One row per file, with the commit that introduced it. The section is append-only: a superseding row is added, never a rewrite. The cut commit's SHA is filled in by a follow-up appended row once it lands.

| File | Change | Commit |
| ---- | ------ | ------ |
| `docs/tickets/TKT-298-booking-workflow-type-alias-mismatch.md` | The cut — the research-backed fix ticket for the booking workflow type mismatch | `pending` |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-10-29 | project-manager (cutter) | The cut — research-backed fix ticket | **No code was written and no test suite was run** for this slice — a `draft` ticket whose AC bars are RED BY DESIGN until the implementer lands them; the cut-time bar runs are recorded in `## Verification`. The diagnosis is fully evidence-backed (all file:line anchors verified against the tree at cut). The cut's own gates (ticket uniqueness, doc integrity) are recorded in the cutter's report. |

## Risks / open questions

- **The fix direction is a two-way-door choice; the worker rule is (mostly) a one-way door.** Start-by-type-string vs a production fn alias is reversible and left to the implementer with reasoning. Touching the `DisableRegistrationAliasing` rule (`workflow.go:75-108`) is effectively one-way — it governs activity-binding safety in deployment — so it stays standing unless formally revised in the same change.
- **Wire-history courtesy:** every existing run for this TaskQueue was started by function and carries `BookingCreationWorkflow` in its history; the fix does not touch those histories, and zombies from before the fix remain unexecutable by design (terminate per AC5).
- **Working-tree interleave note for the implementer:** `apps/core/internal/server/booking_grpc.go` and `booking_wiring.go` currently carry UNCOMMITTED changes from another lane (debug `fmt.Println` in `CreateBooking` at ~:142/:148/:156, and a `bookingIdentityResolver` query change). Those belong to that lane, not this fix — the implementer may not stage or revert them; if the fix must edit the same function/lines, stop and escalate to the Supervisor.
- **The Try-time zombie count is not enumerated.** Attempt 9 was observed for one run; other booking-create attempts before 2026-10-29 03:30:03 may have left additional zombie runs. AC5's disposition step should sweep the namespace for `BookingCreationWorkflow`-typed runs in flight and record each disposition.
