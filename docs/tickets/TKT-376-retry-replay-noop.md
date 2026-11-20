<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-376 — Fix retry idempotency replay pinning stuck rows to a no-op

- **Type:** bugfix
- **Priority:** P0
- **Tags:** backend, dx
- **Status:** open
- **Responsible agent:** backend-dev (dispatch pointer)
- **Agents (lifecycle):** Supervisor (author/cutter); (pending) backend-dev (implementation); (pending) backend-testing; (pending) backend-lead (QA review); (pending) backend-lead (closer)
- **Created:** 2026-11-21
- **Linked sessions:** `docs/sessions/2026-11-21.md`

## Goal

A `/retry` on a `provisioning_failed` tenant actually re-drives provisioning, even when the client reuses the same idempotency key from a previous failed attempt. The exactly-once guarantee (no double provisioning) is preserved by the Temporal workflow-ID dedup, not defeated by a stale replayed `202`.

## Reproduction (expected vs actual, where)

- **Where:** live walk, `POST /v1/tenants/{slug}/retry` with the stable key from `apps/admin/src/lib/tenant-journey/wizard-state.ts:69` (`stableIdempotencyKey(slug,'retry')`), against tenant `c03f9bc3-c24d-4e90-bf89-5bc6766baac4` (slug `eeeeeeeeeeee`, status `provisioning_failed`).
- **Steps:** (1) tenant reaches `provisioning_failed`; (2) user clicks Retry (stable key reused); (3) observe row + workflows.
- **Expected:** row transitions `provisioning_failed → provisioning`, a fresh `TenantProvisioning` workflow starts, row settles `active`.
- **Actual:** row stays `provisioning_failed`; no new provisioning workflow; the stored `retry:` idempotency record (`op=retry:c03f9bc3-… key=bb8e3dbd-… status=202`, created 17:50:01Z) is replayed as a cached `200` on every subsequent click.

## Root cause (verified)

- `RetryTenant` (`apps/core/internal/journey/service.go:881`) calls `replay(ctx, op, idemKey, &replayed)` at `:899` and, on a hit, returns the cached body at `:901` **before the status switch, the lifecycle transition, or `StartProvisioning`**.
- On the *first* retry (17:50) the lifecycle edge `provisioning_failed → provisioning` did apply (workflow `tenant-lifecycle-c03f9bc3-…` result confirmed), but provisioning could not start (the then-live core predated TKT-375's ID fix), so the compensation returned the row to `provisioning_failed` and `RetryTenant` still stored a `202` outcome at `:929`.
- The admin page reuses the same key (`stableIdempotencyKey` returns an existing key for slug+operation, `wizard-state.ts:69-86`), so every later retry replays that stale `202` → no-op. The row is permanently pinned to `provisioning_failed` through the UI.
- Exactly-once is already carried by the Temporal workflow-ID dedup (TKT-375: `tenant-provision-<id>` with `ALLOW_DUPLICATE_FAILED_ONLY`); the request-level idempotency record is a second guard whose stale `202` actively blocks recovery.

## Scope

- In scope:
  - Decide and implement the retry-idempotency semantics so a stale `202` from a failed attempt cannot pin a `provisioning_failed` row. Verify the fix against the exactly-once contract (TKT-080, TKT-049) — do not invent a new contract silently; if the ruling is ambiguous, record it in the decision log and prefer the smallest change that preserves exactly-once.
  - The same stale-`202` analysis applies to `CompleteTenant` (`:836`) and the `202` branch at `:875` — evaluate symmetry and fix consistently if the same no-op can strand a `wizard_in_progress`/`provisioning` row.
  - Unit tests for the replay-after-failure case (negative path): a stored `202` must not short-circuit a `RetryTenant` when the row is `provisioning_failed` and no provisioning run is active.
- Out of scope / non-goals:
  - No change to the Temporal workflow-ID scheme (TKT-375) or the D2 transition table.
  - No change to the wire vocabulary / HTTP statuses (still 202 on accepted retry, 409 on invalid-from status).
  - No live-state mutation (clearing `c03f9bc3`'s idempotency record or row) — operator action, recorded separately.
  - No change to the client's stable-key helper unless the ruling requires it (server-side fix preferred so the invariant lives in one place).

## Implementation details

- Candidate fix shapes (choose with reasoning; record the ruling):
  1. **Server, status-aware replay:** in `RetryTenant`, before honoring a replay hit, check whether a provisioning workflow is actually active for the tenant (via the same visibility/seam used elsewhere) — if none and the row is `provisioning_failed`, treat the cached `202` as stale and re-drive (delete/ignore that outcome). Most correct; needs a visibility seam call.
  2. **Server, don't store a terminal replayable 202 on retry start:** store the retry outcome only when provisioning settles (or not at all — Temporal ID dedup is the exactly-once carrier). Smallest; verify double-submit can't double-provision (Temporal dedup covers it) and that the admin's double-submit guard still behaves.
  3. **Client, rotate the retry key after a failed attempt:** clear/rotate the `retry` key in `wizard-state.ts` when a failure is observed. Fragile if the server still replays; prefer a server-side fix.
- Wherever the fix lands, add a test that reproduces the exact sequence: store a `202` for `retry:<id>`, put the row at `provisioning_failed`, call `RetryTenant` with the same key, assert the transition + `StartProvisioning` are invoked (not replayed). Use the existing idem fake in the journey test fixtures.
- Do NOT change `replay()`'s behavior for genuinely idempotent replays (double-submit of an in-flight request must still return the cached body).

## Acceptance criteria

- [ ] **AC1 — stale 202 does not pin retry.** New negative-path test PASS: stored `retry:` `202` + row `provisioning_failed` + same key ⇒ `RetryTenant` re-drives (lifecycle edge + `StartProvisioning` invoked), not cached replay. Bar: `go test ./internal/journey/ -run '^TestRetryReplaysStale202$' -count=1 -v` → PASS (or the implemented test name, recorded here).
- [ ] **AC2 — genuine double-submit still replayed.** Test PASS: two `RetryTenant` calls with same key while the first is in-flight ⇒ second returns cached body, no second provisioning start (exactly-once preserved).
- [ ] **AC3 — no double provisioning.** Temporal workflow-ID dedup still prevents two live `TenantProvisioning` runs for one tenant (existing dedup tests PASS).
- [ ] **AC4 — complete symmetry resolved.** Record whether `CompleteTenant`'s `202` has the same problem and either fix it or record why it cannot strand a row.
- [ ] **AC5 — no regressions.** 13/13 368a + 11/11 368g named fixtures PASS; journey + authz scoped tests PASS; `go build ./...`, `go vet ./...`, `go tool staticcheck -checks SA1019 ./internal/journey/...`, `go build -tags devfake ./...` exit 0; gofmt clean.
- [ ] **AC6 — doc integrity.** `node scripts/gate-doc-integrity.mjs` REGRESSION=0; stamp gates PASS.

## Verification

Observe that a fresh `RetryTenant` with a previously-used key transitions a `provisioning_failed` row (test fixture, not live state). Record the exactly-once contract ruling with evidence from TKT-080/TKT-049 in the decision log. Foreign dirty paths (`service.go:442` diagnostic, `payment.go`, `plan_confirm_saas.go`) are NOT yours — do not stage or revert them; note: this ticket's production fix may legitimately touch `service.go` (where `RetryTenant`/`replay` live) — if so, stage ONLY your hunks with `git add -p`, excluding the `:442` diagnostic.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-21 | Cut as a server-side idempotency-semantics bugfix | The replayed 202 is a stale accepted-start receipt; exactly-once is already carried by Temporal workflow-ID dedup, so the replay record is a redundant guard that blocks recovery. A server fix keeps the invariant in one place. | Client-only key rotation (fragile; server still replays); clearing the record via operator SQL (one-off, doesn't fix the product); reverting idempotency entirely (breaks double-submit protection). |
| 2026-11-21 | P0 — walk blocker | The live walk cannot be completed: the stuck row is unrecoverable through the UI because every retry replays a no-op. | Lower priority (the user's end-to-end walk is blocked). |
| 2026-11-21 | Fix shape 1: server-side, visibility-aware retry replay (gate replay on a live provisioning run) | Evidence: TKT-049:64 froze that replay returns the original body with 200 AND that complete/retry replays are additionally state-guarded so a stale key cannot drive a wrong side effect; TKT-049:63 pins complete replay 202-while-provisioning / 200-active / 409-use_retry-failed; ADR-011 §6 and TKT-375 make workflowID dedup the exactly-once carrier for provisioning; TKT-080 D4 establishes that replay-state is a separate guard, never the authority. RetryTenant's replay fires only while the row is provisioning_failed (status guard precedes it), so a cached 202 whose run is terminal/absent is stale by construction. RetryTenant now replays only when Exec.Snapshot(WorkflowIDForTenant(id)) shows a non-terminal run; terminal, absent, or nil-Exec fails closed to re-drive. Re-driving cannot double-provision because the Temporal start is governed by workflowID dedup (ALLOW_DUPLICATE_FAILED_ONLY, TKT-375). Genuine in-flight double-submits still replay the cached 200, preserving the frozen contract and AC2. | Shape 2 (never store a replayable 202 on retry) rejected: breaks the frozen replay-to-200 contract and AC2's cached-body requirement; shape 3 (client key rotation) rejected: the server would still replay the stale 202 and the invariant would leave one place; deleting/overwriting the idempotency record rejected: changes first-write-wins storage semantics, out of scope and unnecessary because visibility makes the stale record harmless. |
| 2026-11-21 | CompleteTenant symmetry (AC4): record, do not change — its 202 cannot strand a row | CompleteTenant stores 202 only after the wizard_in_progress → provisioning edge applies (service.go:836 and :875); there is no provisioning → wizard_in_progress edge, so a stored complete 202 can never leave a row at wizard_in_progress. Its replay is a no-op (never re-drives), so it cannot double-provision. From provisioning_failed the correct answer is 409 use_retry and the recovery path is /retry (now fixed), not /complete; a stale complete 202 merely returns a cached 200 where 409 would be more precise, and the UI drives retry from its /status poll, not from the complete response. Gating CompleteTenant's replay would regress the frozen replay-to-200 contract and the existing TestCompleteRetryMachine replay test for no real stranding fix. | Apply the same visibility gate to CompleteTenant (rejected: contract regression plus scope creep, no stranding to fix); leave AC4 unrecorded (rejected: the AC requires a recorded ruling). |
| 2026-11-21 | Implementation + verification record (dev slice) | Production: service.go adds Service.provisioningRunActive (placed after storeOutcome) and gates RetryTenant's replay hit on it; the foreign uncommitted hunk at service.go:486 is excluded from staging. Tests: service_test.go adds TestRetryReplaysStale202 with subtests for no-run re-drive (AC1), terminal-run re-drive, and in-flight cached replay (AC2). Gates run: go build ./..., go vet ./..., staticcheck SA1019 ./internal/journey/..., go build -tags devfake ./..., gofmt, and the AC1 bar go test -run '^TestRetryReplaysStale202$'. Full QA ladder (testing/QA/code review/doc-integrity/close) remains owed by its owners. | none |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| 2026-11-21 | backend-testing | QA gate: scoped `go test` + coverage (fix `d697d4fc`; clean detached worktree at dispatch HEAD `bab0f1db3`) | PASS — named AC bars: `go test ./internal/journey/ -count=1 -v -run '^TestRetryReplaysStale202$'` → 3/3 `--- PASS` subtests (stale-202 no-run re-drive = AC1, terminal-run re-drive, in-flight cached replay = AC2), RC=0; idempotency/dedup family `-run 'TestIdempotencyReplay\|TestDedupOnRestart\|TestCompleteRetryMachine\|TestExecutorTerminalFailureAllowsRetryReentry'` PASS, RC=0; 13/13 368a + 11/11 368g named fixtures PASS (24/24 `--- PASS`, non-vacuous `-list` count 24), RC=0. Coverage: `go test ./internal/journey/ -coverprofile=cover.out -count=1` (foreign panic family skipped so the binary completes) → package `total 77.0%`; changed funcs `provisioningRunActive` 100.0% (`service.go:541`), `RetryTenant` 83.9% (`:898`), `replay` 87.5% (`:503`), `storeOutcome` 83.3% (`:522`) — all >= 60% (honest scope: package total diluted by the large package + venue-gated/foreign tests; the >=60% gate is met by the changed logic this ticket lands). Pre-existing/foreign failures disclosed, NOT attributed to `d697d4fc`: payment `codeOf(nil)` panic family (`TestCreatePaymentSetupIntentBackendAbsent503` at `service_test.go:122` via `payment_test.go:250`, plus `TestSavePaymentMethodBackendAbsentStillStoresNothing`), TKT-316o/316m drift `TestJourneyDiscriminantRoleStageOnly`, venue-gated `TestBunAdapterIntegration` — all reproduced in the clean worktree, none touch retry replay. No NEW failure attributable to `d697d4fc`; ACs/status/close untouched. |
| 2026-11-21 | QA | Static gate: `go vet` + staticcheck SA1019 (fix `d697d4fc`; real working tree) | PASS — all RC=0 from `apps/core`: `go build ./...` BUILD_OK; `go vet ./...` VET_OK; `go tool staticcheck -checks SA1019 ./internal/journey/...` STATICCHECK_OK; `go build -tags devfake ./...` DEVFAKE_BUILD_OK; `gofmt -l` on `service.go` + `service_test.go` empty. ACs/status/close untouched. |
| 2026-11-21 | backend-lead | Code review (QA stage) — fix SHA d697d4fc | PASS — grade A; seven criteria each A; 3/3 preconditions hold (fix hunks `provisioningRunActive` ~`:540` and replay guard `:916` committed under `d697d4fc` with `Refs: TKT-376`; the foreign uncommitted `@@ -486` `[DEBUG] adopt err` hunk is excluded and ungraded; toolchain green). Evidence: `TestRetryReplaysStale202` 3/3 PASS, 368g 11/11 + 368a fixtures + dedup 2/2 + `TestCompleteRetryMachine` 6/6 PASS; prod wiring verified same `temporalExec` for `Service.Exec` and `WorkflowProvisionStarter.Exec` (`server.go:1875`, `journey_grpc.go:277/295`); AC4 symmetry ruling verified against `transition_d2.go` (no `provisioning → wizard_in_progress` edge). ACs, status, and close untouched. |
| (pending) | devops-qa | Doc-integrity gate (FINAL, read-only) | (pending) |
| (pending) | backend-lead | Close verdict + commits | (pending) |
