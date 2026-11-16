<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-368a — Temporal SDK swap & worker (child of TKT-368)

- **Type:** feature
- **Priority:** P3
- **Tags:** backend
- **Status:** draft
- **Responsible agent:** backend-lead (dispatch pointer moves at dispatch)
- **Agents (lifecycle):** project-manager (author/cutter, 2026-11-16); (pending) backend-dev (implementation); (pending) backend-testing; (pending) QA; (pending) backend-lead (code review, A floor); (pending) backend-lead (closer)
- **Created:** 2026-11-16
- **Parent:** [TKT-368 — Tenant grace-lifecycle Temporal family (ADR-011a)](TKT-368-tenant-grace-lifecycle-temporal-family.md) — family framing, DAG, not-decided rows live there
- **Linked sessions:** `docs/sessions/2026-11-16.md`
- **Linked ADRs:** [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) (accepted; the machine this worker serves) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) (accepted; §6 retry policy the SDK swap must preserve) · [ADR-002](../adr/ADR-002-temporal-workflows.md) (accepted; `:41` `csprng-onboarding` namespace row — the namespace this worker binds; `:26-29` history privacy — opaque envelopes only) · [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) (`:292` — the only Stripe webhook ingress; unchanged here)
- **Linked tickets:** TKT-049 (done — the durable-execution seam) · TKT-087 (in-progress — Temporal namespace-registration stall; **adjacent dependency, never widened into**) · TKT-316h (draft) · TKT-368b–368f (siblings)
- **Depends on:** nothing in-family (368a ∥ 368b). **No dispatch until the user rules it.**

> **Priority justification (P3).** Enabling work on accepted decisions (ADR-011 §6 named the Temporal swap; ADR-011a D7 makes the journey workflow the timer owner) — nothing is broken at HEAD (the in-process executor serves), but the lifecycle timers (368c), the reaper (368e) and the purge precondition read (368f) all bind to this wiring. Not P2: it gates siblings, not users directly; not P4+: it is ruled work with named consumers.

## Goal

The durable-execution seam cut at TKT-049 is completed: `ExecuteProvisioningWorkflow` runs as a real Temporal workflow in the shared `csprng-onboarding` namespace — worker + client wired, `ExecuteProvisioningWorkflow` registered as the workflow function, activities carrying the ADR-011 §6 retry policy, `tenant-provision-{tenants.id}` workflowID with `IDReusePolicy`, `InProcessExecutor.Start` replaced behind the invoke seam — with the Temporal test suite green and visibility-read compatibility (tenant-tagged workflow id prefix) for the 368f precondition read. **No lifecycle edge, timer, notice, reaper or purge behaviour is built here.**

## Background / context (measured at cut, 2026-11-16, HEAD `2db94b6c`)

- [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) is `accepted` at `:5` (user 2026-11-14). Its D7 pins all lifecycle timers to the journey workflow at `apps/core/internal/journey` in the `csprng-onboarding` namespace ([ADR-002](../adr/ADR-002-temporal-workflows.md) `:41`) — **not** the per-tenant namespace, **not** cron.
- **`go.temporal.io/sdk` v1.49.0 IS in `apps/core/go.mod` at HEAD** (`apps/core/go.mod:27`; `go.temporal.io/api` v1.63.6 at `:26`) — contrary to the file comment at `apps/core/internal/journey/provision_workflow.go:5` (verified 2026-09-13: "go.temporal.io/sdk is NOT in apps/core/go.mod"), which is **stale at HEAD** and must be re-measured at dispatch, never trusted. The SDK is used by the booking lane (worker at `apps/core/internal/server/server.go:1732`; `RegisterWorkflowWithOptions` in `apps/core/internal/booking/workflow.go:93`) — **never by the journey lane.**
- **`ExecuteProvisioningWorkflow` is not registered on any Temporal worker at HEAD.** `grep -rn 'RegisterWorkflow' --include='*.go' .` outside test files shows only the booking lane; the journey path runs `InProcessExecutor` in-process (`provision_workflow_executor.go:107`, `:253`). The provision_workflow.go header comment (`:28-31`) names this exact follow-up: add the SDK wiring, register the workflow, replace `InProcessExecutor.Start` with `client.ExecuteWorkflow(WorkflowID, IDReusePolicy)`. **No ticket owns this at HEAD — this ticket is it.**
- The seam itself (TKT-049, done): `ExecuteProvisioningWorkflow` (deterministic orchestration body), `WorkflowIDForTenant` (workflowID = `tenant-provision-{tenants.id}`), `RetryPolicy` (per-activity exponential backoff, max 3 attempts, ADR-011 §6), `InProcessExecutor.Start` (same workflowID dedup contract; idempotent activities; replays from first step).
- **TKT-087 (in-progress)** — Temporal namespace-registration stall on the `csprng-onboarding` namespace path. If the stall persists at this ticket's dispatch, the worker wiring must **fail closed** (do not register, do not serve) and this ticket records the block — it never widens scope to fix TKT-087, and it never routes around the stall (a different namespace is not "close enough"; `csprng-onboarding` is the ADR-002 `:41` pin).
- History privacy (ADR-002 `:26-29`): only opaque envelopes/bytes ride workflow arguments/results — never PII fields; the tenant id in the workflowID is the platform's opaque `tenants.id` UUID, not a slug/email/name.
- **Re-measured token absence at HEAD (2026-11-16):** `git grep -in -E 'pending_accept|invite_accepted|admin_wizard_in_progress|waiting_for_payment'` ⇒ zero hits; `past_due` appears only as Stripe subscription telemetry vocabulary (`apps/core/internal/payments/subscription_port.go:38`, `SubscriptionPastDue`) — never as a `tenants.status` value; `AllowedTransitions` (`contracts_draft.go:70-76`) carries none of them.

## Scope

- In scope:
  - `go.temporal.io/sdk` confirmed/pinned in `apps/core/go.mod` at the version measured at dispatch (bump only if required, recorded with reasoning); test-suite dependency wired for `apps/core/internal/journey`.
  - A Temporal **worker** bound to `csprng-onboarding` (ADR-002 `:41`), registering `ExecuteProvisioningWorkflow` as the workflow function; activity registrations carrying the ADR-011 §6 retry policy (`ActivityOptions` == `RetryPolicy` table).
  - A **client** wiring for starting workflows: `tenant-provision-{tenants.id}` workflowID; `IDReusePolicy` (measured choice at dispatch — never invented prematurely; recorded in the decision log); the completion path (`provision_workflow_complete.go` / `GET …/status`) keeps its 202/202-immediately contract unchanged.
  - Replace `InProcessExecutor.Start` behind the existing invoke seam (`InvokeFunc`) — `InProcessExecutor` may be **retained as a test/dev fixture only if explicitly ruled at dispatch**; never both live at once.
  - **Visibility-read compatibility** — the tenant-tagged workflow-id prefix read the 368f precondition ("zero Running/Open executions for the tenant") will consume; this ticket proves the read class works, it does not build 368f.
  - Tests with the Temporal test suite (`testsuite`/`testenv` as measured at dispatch): workflow replay/dedup determinism, retry-policy parity with `RetryPolicy`, dedup on re-start with the same workflowID.
  - **Build tag discipline** — the worker entrypoint follows the repo's existing pattern for Temporal worker mains (measured at dispatch; e.g. `cmd/…` + tag or default build — never a half-wired tag that silently never compiles).
- Out of scope / non-goals:
  - **No lifecycle edge, timer, notice, reaper, or purge logic** — those are 368c/368d/368e/368f; this ticket wires the execution substrate only.
  - **No machine widening, no migration** (368b); no `tenants.status` vocabulary change.
  - **No namespace provisioning change** — TKT-087's lane; if blocked, fail closed and record.
  - **No prod onboarding** — no deploy, no live namespace binding against prod; dev/test venue only until the user's deploy ruling.
  - **No edits to `apps/core/internal/journey/payment*.go`** — the untracked three-layer bypass is untouched, always.
  - **No app required for timers/notices beyond the ADRs' carriers** — Temporal is the carrier; nothing else is minted here.
  - **OUT OF CONTRACT to make the in-process path permanent** — if the SDK wiring lands, the in-process runtime is retired as the live path (fixture-only at best, by explicit ruling).
- Out of scope (restated boundary): banner rendering, notice bodies, authz, Stripe anything.

<!-- SCOPE BOUNDARY RULE satisfied: consumed — ADR-011 §6 retry policy (owner ADR-011; reused verbatim), ADR-002 namespace (owner ADR-002; bound, never re-ruled), TKT-049 seam (owner TKT-049; completed here). Produced — the Temporal substrate consumed by 368c/368e/368f. -->

## Implementation details

- **Registration (pinned shape):** `w.RegisterWorkflowWithOptions(ExecuteProvisioningWorkflow, workflow.RegisterWorkflowOptions{Name: WorkflowName})` — name `TenantProvisioning` (`provision_workflow.go:42`); activity registration per step name (`ActivityProvisionStep`, `ActivitySeedOrgAdmin`) with `ActivityOptions{ StartToCloseTimeout: …, RetryPolicy: <mirror RetryPolicy> }` — measured at dispatch; the orchestration body (`ExecuteProvisioningWorkflow`) does **not** change shape.
- **Invocation swap (pinned):** the `InvokeFunc` adapter becomes `workflow.ExecuteActivity(ctx, opts, …)` under the workflow function; the ID-reuse decision (AllowDuplicateFailedOnly vs AllowDuplicateOnly vs …) is a named not-decided row below — ruled at dispatch, never defaulted here.
- **`InProcessExecutor` disposition (pinned):** retained as test/dev fixture only under an explicit dispatch ruling recorded in the decision log; otherwise removed as the live path in the same change that wires the client. Both live at once is forbidden.
- **Visibility read (pinned):** expose (internal seam, not a public API) the tenant-tagged prefix read — `tenant-provision-{tenants.id}` — returning Running/Open execution count; 368f consumes it; this ticket ships the read + a fixture, never the purge gate.
- **Config (pinned):** worker binds `csprng-onboarding` from server config (env-named dev defaults; prod via the existing config seam); no hard-coded namespace strings outside the config import; no PII in any workflow argument (ADR-002 `:26-29`).
- **Failure posture (pinned):** any unreadable namespace/config/connection at worker start ⇒ fail closed (process refuses to serve), alert-able log, nonzero exit; **no fallback to the in-process executor in any build** (the fixture path compiles only under its explicit ruling/tag).

Specific values marked "at dispatch" are `verify`-tagged — never asserted here.

## Plan

1. Dispatch intake: record the TKT-087 status read (namespace stall), the SDK version measure, the `IDReusePolicy` decision, and the InProcessExecutor disposition — dated decision-log rows.
2. Worker + client wiring behind the config seam; `ExecuteProvisioningWorkflow` registration; activity options mirror `RetryPolicy`.
3. Client swap at the invoke seam; InProcessExecutor disposition per the ruling; completion path contract tests unchanged (202/202-immediately).
4. Visibility-read seam + fixture for the 368f precondition class.
5. Temporal test-suite tests: determinism/replay, retry parity, dedup-on-restart.
6. QA gate (owner: backend-testing + QA + backend-lead): scoped suite + coverage ≥60% new logic; `go vet ./...`; `go tool staticcheck -checks SA1019 ./internal/journey/...`; backend-lead code review — seven criteria, `A` floor; then devops-qa doc-integrity FINAL.
7. Lead close-out (owner: backend-lead): ACs ticked with pasted evidence; SHAs in `## Audit`; `Status` flip in the close commit; the parent map (`TKT-368`) row flips in the same commit or immediately after.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-16 | **Cut as TKT-368a under the TKT-368 family; draft only; no dispatch** | The user's 2026-11-16 instruction ("accept ADR-011a and cut the relevant ticket family") authorises the cut; ADR-011a accepted ≠ build authorised; this child carries the named follow-up its own predecessor file (`provision_workflow.go:28-31`) recorded at cut and no ticket owned at HEAD. | Leaving the seam in-process forever (rejected: ADR-011 §6/ADR-011a D7 require the journey workflow as timer owner; an in-process goroutine cannot hold a T+87 anchor through redeploys); widening this ticket into the timer work (rejected: 368c; one lane/one close bar); cutting against TKT-087's stall without failing closed (rejected: never route around a namespace stall). |
| 2026-11-16 | **No lifecycle edge or timer is built here; `InProcessExecutor` is never both live and fixture at once; the in-process path may never become permanent** | The seam's own follow-up names exactly this swap; making the stand-in permanent would silently defeat ADR-002 durability and 368c's crash/re-entry semantics. The fixture-only retention option exists so dev/test ergonomics survive the swap without a second runtime. | Keeping both paths live behind a flag (rejected: two truths, drift by construction); deleting InProcessExecutor outright at cut (rejected: disposition is a dispatch-time ruling, never pre-empted here). |
| 2026-11-16 | **The `provision_workflow.go` header's "SDK NOT in go.mod" note is stale at HEAD — `go.temporal.io/sdk` v1.49.0 is present (`go.mod:27`) and used by the booking lane — and is recorded as such, never silently trusted or silently "fixed" at cut** | Honest re-measurement at cut: the comment dates to 2026-09-13; the tree moved. The dispatching lane re-measures SDK version/wiring needs itself; no dependency bump is pinned by this ticket. | Trusting the comment (rejected: stale bytes); bumping the SDK "while we're here" (rejected: no evidence of need at cut; bump decisions belong to dispatch with a reason). |
| 2026-11-16 | **TKT-087 is named as an adjacent dependency and is out of scope — a stalled namespace fails this ticket closed, it never widens it** | TKT-087 is an in-progress lane with its own owner; absorbing it here would fork two lanes' work into one and destroy the fail-closed read this ticket needs. | Fixing the namespace stall inside 368a (rejected: scope theft; the stall may also justify blocking this ticket at dispatch, which is the honest outcome); waiting silently (rejected: the cut records the dependency explicitly). |
| 2026-11-16 | **AC2 pass-bar make-non-vacuous fold (Supervisor, 2026-11-16, disclosed): the `-run 'Retry|ActivityOptions'` selection could select zero tests (vacuous pass — the F3 class of the ADR-review-integrity gate flagged it the moment this ticket entered an ADR's mechanical scan set); the bar now requires both classes present in the -v output AND `go test -list` ≥1 match per class** | Two independent defects surfaced together; this fold fixes only the AC2 bar wording, adds no scope, re-rules nothing, ticks nothing. The fold is recorded in the same gate that blocks the ADR-049 cut; the finding and its repair are both on record; the ticket remains `draft`; dispatch remains the user's alone. | Leaving AC2 vacuous until the pre-flight (rejected — it would block every unrelated ADR-049-adjacent gate corpus-wide from this commit forward); re-cutting the ticket (rejected — one-cell additive wording fold); removing the ADR-049 reference to this ticket (rejected — hiding a real defect from the mechanical universe is the exact anti-pattern the gate exists to prevent). |
| 2026-11-16 | **AC2 fold superseded same-day, by addition — first attempt at the non-vacuous bar did not match the ADR-review-integrity gate's mechanical forms (the `-list` prose was not the `-list … | grep -cE '^Test(A|B)$'` idiom the gate parses); re-pinned to the byte-equal-idiom: -run tokens = -list tokens = grep alternation = the named fixture identities (`TestRetryPolicyParity`, `TestActivityOptionsParity`), threshold ≥ 2** | The gate's F3/F3b/F4/F5 machinery requires the unadmitted form to fail: the earlier wording left -list uncovered (exit still possible with zero matched tests); the superseding bar is the exact idiom the corpus gate recognizes; the DECISION-LOG row recording the first fold stands as record; acceptance bits remain unticked; Status stays `draft`; dispatch remains user-ruled. | Loosening the bar because the fixture names must be written by the consuming lane (rejected — the names are part of the AC, the lane writes exactly these); widening the -run regex to keep the old tokens (rejected — the gate hashes -run tokens against the alternation by direct substring; the old tokens can never carry an F3 pass now). |
| 2026-11-16 | **AC2 same-day second supersede, by addition — first re-pin left `-run` tokens bare (`RetryPolicyParity|ActivityOptionsParity`), which the gate's F3 code cannot see: `-list` tokens must equal the Test-prefixed grep alternation byte-for-byte (F3b), and `-run` must carry the same prefixed names to be covered (F3). The -run and -list sets are now `TestRetryPolicyParity|TestActivityOptionsParity`; the grep alternation remains `^Test(RetryPolicyParity|ActivityOptionsParity)$`; threshold ≥ 2 stands.** | The gate's mechanical forms are byte-bound: -list set ≡ Test-prefixed grep alternation set ≡ (by substring) the -run token set; anything else is an unreadable bar. The consuming lane writes exactly `TestRetryPolicyParity` and `TestActivityOptionsParity` in `apps/core/internal/journey/`; the names are the contract. The earlier two fold rows in this table stand as record; nothing else in the file moves; Status stays `draft`; dispatch remains user-ruled. | Going back to the gate one more time without changing the regex semantics (rejected — it fails identically); using `gofuzz` tricks or list-all-and-grep (rejected — the -list arg is character-class `A-Za-z0-9_|` only; the corpus idiom is the pin path). |

## Acceptance criteria

- [ ] **AC1 — Worker registers `ExecuteProvisioningWorkflow` in `csprng-onboarding`.** Pass bar: a test asserts the worker registration under namespace `csprng-onboarding` (test env); `grep -n 'csprng-onboarding' apps/core/internal/journey/*.go apps/core/cmd/**/*.go` at dispatch HEAD shows the binding sourced from config, not a literal outside the config import.
- [ ] **AC2 — Activity retry policy matches ADR-011 §6.** Pass bar: `go test ./internal/journey/ -run 'TestRetryPolicyParity|TestActivityOptionsParity' -count=1 -v` exits 0; `go test ./internal/journey/ -list 'TestRetryPolicyParity|TestActivityOptionsParity' | grep -cE '^Test(RetryPolicyParity|ActivityOptionsParity)$'` → exit 0, prints ≥ 2 (both named fixtures MUST exist — a vacuous pass is a FAIL; the bar is non-vacuous by mechanical assertion, never by regex hope); a fixture asserts attempts=3 with the exponential table byte-equal to `RetryPolicy` in `provision_workflow.go`. Pasted.
- [ ] **AC3 — `TenantProvisioning` workflowID dedup holds under the SDK path.** Pass bar: test-suite fixture executes the workflow twice with workflowID `tenant-provision-{id}` ⇒ second call returns the existing run (no duplicate execution); recorded output pasted.
- [ ] **AC4 — `InProcessExecutor.Start` is no longer the live path.** Pass bar: after the client-swap commit, the completion handler's seam injection path contains zero references to `InProcessExecutor` (grep exit 1) OR carries the explicit dispatch-ruled fixture tag — never both; the disposition ruling is quoted verbatim in `## Verification`.
- [ ] **AC5 — Visibility read for the tenant-tagged prefix exists and is proven.** Pass bar: a fixture starts a workflow with workflowID `tenant-provision-<uuid>` and the visibility seam reports Running/Open count=1 (test env); zero execution ⇒ count=0; the seam's refusal on unreadable visibility is asserted fail-closed.
- [ ] **AC6 — History privacy holds.** Pass bar: `grep -rnE 'slug|email|@|invite|name' apps/core/internal/journey/provision_workflow.go` at dispatch HEAD ⇒ zero argument-carrying hits beyond the opaque id (any hit is a defect); ADR-002 `:26-29` cited in the review.
- [ ] **AC7 — Temporal test suite green with coverage ≥60% new logic.** Pass bar: pasted `go test ./internal/journey/ -count=1 -coverprofile` output; the Temporal `testsuite` path used is named.
- [ ] **AC8 — `go vet ./...` and staticcheck SA1019 exit 0; `go build ./...` exit 0.** Pasted verbatim.
- [ ] **AC9 — No lifecycle behaviour leaked in.** Pass bar: `grep -inE 'past_due|waiting_for_payment|pending_accept|suspend|purge|notice' apps/core/internal/journey/provision_workflow.go apps/core/internal/journey/provision_workflow_executor.go` at dispatch HEAD ⇒ zero behavioural hits (comment citations acceptable only if they name the ADR and build nothing); `contracts_draft.go` byte-identical to cut HEAD for this ticket's commits.
- [ ] **AC10 — Gates exit 0** (doc-integrity; uniqueness; scope-clarity `--staged`); backend-lead code review `A`/`A+` filed in `## Audit`; `Status` flips only in the close commit.
- [ ] **AC11 — TKT-087 honesty.** Pass bar: the ticket records the namespace-stall read at dispatch (verbatim verdict + date); if blocked, Status decision recorded and no partial wiring lands.
- [ ] **AC12 — Nothing else moved.** Pass bar: `git diff --name-only <cut-sha>..HEAD` for this ticket's commits lists only `apps/core/internal/journey/*`, `apps/core/cmd/**`, `go.mod`/`go.sum`, and this ticket's docs — zero `apps/web`/`apps/admin`/`apps/ops`/`payment*.go` paths.

## AC waivers

None — draft ticket; no AC is ticked.

## Verify at dispatch (all `verify`-tagged)

1. **TKT-087 namespace-stall read** — verdict verbatim; blocked ⇒ this ticket fails closed, does not build.
2. `go.temporal.io/sdk` version at dispatch HEAD; whether a bump is required and why (recorded; never defaulted).
3. `IDReusePolicy` choice (`AllowDuplicateFailedOnly` vs alternatives) — ruled at dispatch with reasoning.
4. `InProcessExecutor` disposition — retained-as-fixture (explicit ruling) vs removed as live path.
5. The worker entrypoint's build-tag/CMD discipline against the repo's Temporal worker convention (measured at dispatch).
6. Visibility-read API surface (`client.CountWorkflow`/`ListWorkflow` as measured) and its test-env viability.
7. Confirmation that no other lane has landed the swap first (`git log --oneline --grep='temporal' -i` at dispatch HEAD).
8. Config seam names for namespace/address (dev/test defaults; prod via existing config; never hard-coded).

## Verification

Owed at close; nothing has been run yet (draft — no implementation exists). Commands owed in gate order: scoped suite with coverage ≥60%; `go vet ./...`; `go tool staticcheck -checks SA1019 ./internal/journey/...`; doc-integrity; uniqueness; scope-clarity `--staged`; backend-lead A-floor review. Evidence pastes here and in `## Audit`.

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | (pending) | QA gate: package suite + coverage | owed at dispatch |
| (pending) | (pending) | Static gate: `go vet ./...` + staticcheck SA1019 | owed at dispatch |
| (pending) | (pending) | **Code review (QA stage) — grade pending** | owed; `A` floor; backend-lead only |
| (pending) | (pending) | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs`** | owed; exit 0 |
| (pending) | (pending) | Close verdict + commits | owed; `Status` flips only in the close commit |

## Files touched (TKT-368a)

| File | Change | Commit |
| ---- | ------ | ------ |
| `apps/core/internal/journey/provision_workflow.go` | header comment re-trued (stale SDK note); orchestration body otherwise unchanged | pending |
| `apps/core/internal/journey/provision_workflow_executor.go` | InProcessExecutor disposition per dispatch ruling | pending |
| `apps/core/internal/journey/<worker/client wiring>.go` (NEW) | worker + client + invoke adapter + visibility seam | pending |
| `apps/core/internal/journey/*_test.go` | Temporal test-suite fixtures | pending |
| `apps/core/go.mod` / `go.sum` | only if the measured SDK bump is ruled at dispatch | pending (conditional) |
| this file + `docs/tickets/README.md` + `docs/sessions/2026-11-16.md` | lifecycle rows per gate | as landed |

## Risks / open questions

- **R1 — TKT-087 stall persists.** This ticket fails closed and defers; no partial registration ships.
- **R2 — SDK behaviour drift vs `RetryPolicy`.** The parity fixture (AC2) catches it; if Temporal's defaults diverge, the named options win explicitly, never silently.
- **R3 — Two runtimes live at once.** Forbidden; the disposition ruling + AC4 make it mechanically checkable.
- **R4 — Prod binding by accident.** Worker binds from the config seam only; prod requires the user's deploy ruling; dev/test venue only until then.
- **R5 — Visibility read in shared namespace leaks cross-tenant.** The read is prefix-scoped to `tenant-provision-{id}` and returns counts only; asserted in AC5; ADR-002 `:26-29` privacy upheld.

## Honesty constraints (restated from the cut — binding on this ticket)

- ADR-011a accepted ≠ build authorised; this ticket stays `draft` until its pre-flight ACCEPT plus the user's dispatch ruling.
- No AC is ticked at cut; ticks happen only in the dispatched QA/close sequence.
- Nothing is registered, wired, or made permanent at cut; the in-process path remains the only runtime at cut.
- No namespace change; TKT-087 is deferred-to, never absorbed.
- Every `verify`-tagged row is unproven until its owner/trigger discharges it.

## Refs

- [ADR-011a](../adr/ADR-011a-tenant-grace-lifecycle.md) · [ADR-011](../adr/ADR-011-tenant-provisioning.md) · [ADR-002](../adr/ADR-002-temporal-workflows.md) · [ADR-039](../adr/ADR-039-client-journey-booking-slots-transport.md) · [TKT-049](TKT-049-tenant-journey-impl.md) · [TKT-087](TKT-087-temporal-namespace-stall.md) · [TKT-368](TKT-368-tenant-grace-lifecycle-temporal-family.md) · `apps/core/internal/journey/provision_workflow.go` · `apps/core/internal/journey/provision_workflow_executor.go` · `apps/core/internal/journey/provision_seam.go` · `apps/core/go.mod:26-27` · `docs/sessions/2026-11-16.md` · `docs/tickets/README.md`
