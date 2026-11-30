<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-381 — Propagate widened TenantStatus values through the wire contract

- **Type:** bugfix
- **Priority:** P0
- **Tags:** backend, architecture
- **Status:** open
- **Responsible agent:** backend-dev (dispatch pointer)
- **Agents (lifecycle):** Supervisor (author/cutter); (pending) backend-dev (implementation); (pending) backend-testing; (pending) backend-lead (QA review); (pending) backend-lead (closer)
- **Created:** 2026-11-21
- **Linked sessions:** `docs/sessions/2026-11-21.md`

## Goal

Every persisted `TenantStatus` value has a wire representation so `GET /v1/tenants/{slug}/status` returns 200 for a tenant at any legitimate Phase 1/2 state (specifically `pending_accept`), not a generic 404. The proto enum, generated stubs (core Go + gateway TS), core's status→proto map, the gateway's proto→REST map, and the admin's `TenantStatus` union are all updated consistently.

## Reproduction (expected vs actual, where)

- **Where:** live walk; after TKT-380, a successful `/complete` lands the row at `pending_accept`. `GET /v1/tenants/{slug}/status` then returns **404**.
- **Actual:** `pending_accept` (and `pending`/`waiting_for_payment`/`past_due`/`payment_failed`) are persisted tokens (`contracts_draft.go:73-86`, added TKT-368b/368b-widening) but absent from `proto/csprng/tenant/v1/tenant.proto:136-143` (7 values). Core `journeyStatusToProto` (`journey_grpc.go:730-731`) returns `TENANT_STATUS_UNSPECIFIED`; gateway `toRestStatus` (`backends.ts:210-230`) hits its `default` and throws `JourneyBackendError(INTERNAL)` → mapped to generic 404 at the edge.
- **Expected:** `/status` returns 200 with `status: "pending_accept"` and the step projection.

## Scope

- In scope:
  1. **Proto enum** (`proto/csprng/tenant/v1/tenant.proto:136-143`): add `TENANT_STATUS_PENDING = 8`, `TENANT_STATUS_PENDING_ACCEPT = 9`, `TENANT_STATUS_WAITING_FOR_PAYMENT = 10`, `TENANT_STATUS_PAST_DUE = 11`, `TENANT_STATUS_PAYMENT_FAILED = 12` — append only, never renumber existing values 0–7. (Confirm exact numeric assignment against any pinned value map; append after 7.)
  2. **Regenerate stubs**: core Go (`apps/core/internal/grpc/pb/csprng/tenant/v1/tenant.pb.go` via `nx proto-generate` / `make proto`, cwd `apps/core`) and gateway TS (`apps/gateway/src/proto/csprng/tenant/v1/tenant.ts` via gateway `proto:generate` / `proto-generate` nx target). Do not hand-edit generated files.
  3. **Core map** `journeyStatusToProto` (`journey_grpc.go:714-733`): add cases for the new statuses.
  4. **Gateway map** `toRestStatus` (`backends.ts:210-230`): add cases returning the exact REST strings (`pending`, `pending_accept`, `waiting_for_payment`, `past_due`, `payment_failed`).
  5. **Admin union** `TenantStatus` (`apps/admin/src/lib/tenant-journey/api.ts:31-38`): add the new string literals.
  6. Tests: unit tests over both maps for every status (including the new ones); the gateway `toRestStatus` no longer throws for any persisted status; core map round-trips each.
  7. **Live-venue AC (decisive):** `GET /v1/tenants/{slug}/status` on a `pending_accept` tenant returns 200 with `status: "pending_accept"`; record verbatim (HTTP status + body). If the full HTTP path can't be driven, use the smallest in-module seam that exercises core→gateway mapping and record honestly; 404 must be gone.
- Out of scope / non-goals:
  - No change to persisted status tokens, state machine, or ADR text (all pinned; this is wire propagation only).
  - No implementation of the gated transitions (rows 7–14) — TKT-380 landed Phase 1 terminal; Phase 2 is separate.
  - No change to ops payment-stage guard (TKT-316g) — it gates payment endpoints, not `/status`.
  - No hand-editing of generated files.

## Implementation details

- Append enum values after `TENANT_STATUS_ABANDONED = 7`; do not reorder 0–7 (wire compatibility).
- Check whether `TenantDetail`/`GetStatus` response messages carry the enum as a field type — they use `TenantStatus`, so regenerated stubs propagate automatically; only the hand-written maps need edits.
- Gateway/admin REST strings must exactly match the persisted `contracts_draft.go` string values (e.g. `pending_accept`, not `pendingAccept`).
- Verify `nx proto-generate` (core) and the gateway proto target are the canonical regen commands; check generated diffs are limited to the new enum values (no unrelated churn). If regen produces broad churn, stop and record.
- There may be other consumers of the enum (ops C# `TenantStatusResponse`, other TS maps). Grep the whole repo for the 7-value set and update every hand-written map; generated C# stubs regenerate too if present. Record the full grep evidence.

## Acceptance criteria

- [ ] **AC1 — enum complete.** `tenant.proto` carries all 12 persisted statuses (0–12, appends only). Bar: grep + proto diff.
- [ ] **AC2 — maps complete.** Core `journeyStatusToProto` + gateway `toRestStatus` + admin `TenantStatus` union each handle all 12; no `default` throw for any persisted status. Bar: map unit test PASS.
- [ ] **AC3 — stubs regenerated.** Go + TS generated files updated by canonical commands; diff limited to new enum values. Bar: regen command exit 0 + diff review recorded.
- [ ] **AC4 — `/status` 200 live.** A `pending_accept` tenant's `GET /status` returns 200 with `status: "pending_accept"` (404 gone). Bar: recorded verbatim HTTP evidence; honest deferral only if env constraints block, but this is a mandatory close bar.
- [ ] **AC5 — no regressions.** Proto contract tests + gateway/admin suites PASS; core build/vet/staticcheck/devfake exit 0; doc gates PASS.

## Verification

Record the live `/status` 200 body for a `pending_accept` tenant. Foreign dirty paths are NOT yours — do not stage/revert.

## Decision log (reasoning required)

| Date | Decision | Reasoning | Alternatives rejected |
| ---- | -------- | --------- | --------------------- |
| 2026-11-21 | Propagate all 5 widened tokens to the wire, append-only | TKT-368b persisted them and TKT-380 made `pending_accept` a live terminal; without wire values `/status` 404s on legitimate states. Appending preserves wire compatibility. | Leaving statuses out of scope (walk breaks at /status — the recurring gap); renumbering values (wire break); hand-editing generated stubs (drift). |
| 2026-11-21 | P0 | The wizard's own status poll 404s on the Phase 1 terminal — the walk cannot complete. | Lower priority. |

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| (pending) | backend-testing | QA gate: scoped tests + live `/status` evidence | (pending) |
| (pending) | QA | Static gate | (pending) |
| (pending) | backend-lead | Code review (QA stage) — grade A floor | (pending) |
| (pending) | devops-qa | Doc-integrity gate (FINAL, read-only) | (pending) |
| (pending) | backend-lead | Close verdict + commits | (pending) |
