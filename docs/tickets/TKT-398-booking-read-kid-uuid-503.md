<!-- Structure: docs/tickets/TEMPLATE.md — read before cutting, editing, or implementing -->

# Ticket: TKT-398 — Booking read RPCs 503: `caller.Kid` carries a slug where the store resolver wants a tenant UUID

- **Type:** bugfix
- **Priority:** P0
- **Tags:** backend, booking, security
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** project-manager (author/cutter); (pending) implementer; (pending) testing; (pending) QA; (pending) closer
- **Created:** 2026-11-24
- **Linked sessions:** `docs/sessions/2026-11-24.md`

## Goal

Booking read RPCs (`GetBooking`, `ListBookings`) and the terminal-transition read paths (`Confirm`/`Reject`/`Cancel`) stop returning 503 `BOOKING_STORE_UNAVAILABLE` in production: all three handlers pass the authenticated tenant UUID (`tc.TenantID`, already parsed from the validated JWT claim) as `caller.Kid` instead of the tenant slug, so the consumed store schema resolver can parse the scope and the store resolves the tenant schema; reads then return 200 with the tenant's rows (or an empty list). In the same narrow fix, a 503-shaped `booking.APIError` maps through a named `StatusUnavailable = 503` constant to an explicit `codes.Unavailable` case in `mapAPIErrorToGRPC`, so the failure no longer falls into the closed `other` cause class with the empty-hash fingerprint. Store-facing and authorization-facing uses of `Kid` remain consistent (both UUID), with `AuthorizeRead` semantics unchanged and no cross-tenant read widening.

## Requirements

- **R1 — Every booking `caller.Kid` is the authenticated tenant UUID.** All three `caller.Kid` assignments in `booking_grpc.go` (GetBooking, ListBookings, writeCaller for Confirm/Reject/Cancel) carry `tc.TenantID`; no `resolution.Slug` kid assignment remains in that file. The value is server-derived from the validated `TenantContext` claim — never client-supplied — and no new plumbing is introduced (each handler already parses `tc.TenantID`). `Supersedes: none` (TKT-394 R2, which froze slug-as-kid, is superseded BY ADDITION in this ticket's Decision log; no accepted ADR pins slug-as-kid — ADR-001:105 and ADR-039 D18a at :317 both say `kid` is the opaque tenant id). Traced by AC1, AC2, AC3.
- **R2 — Store and authorization kid stay consistent; no widening.** The same `caller.Kid` value is used for the store scope and the read-authorization comparison; `rec.Kid` assigned by the store equals `caller.Kid`; `AuthorizeRead` comparison semantics (`c.Kid != r.Kid`) stay byte-identical; no cross-tenant read is permitted. `Supersedes: none`. Traced by AC2, AC3.
- **R3 — 503 is a named constant.** A `StatusUnavailable = 503` constant joins the six named status constants in `booking/errors.go`, and `unavailable()` constructs its `APIError` with that constant — no bare 503 literal in that constructor. `Supersedes: none`. Traced by AC4.
- **R4 — 503 maps to a closed gRPC cause, not `other`.** `mapAPIErrorToGRPC` gains `case booking.StatusUnavailable:` returning `codes.Unavailable` with `apiErr.Message` preserved; the `default` branch and its closed taxonomy stay byte-identical, and no raw prose, tenant UUID, or PII reaches the log. `Supersedes: none`. Traced by AC4, AC5.
- **R5 — Fail-closed posture is unchanged.** Nil seams, missing tenant, and unparseable `tenant_id` still return their existing generic codes before `caller` is built; no new fallthrough, no silent default to a different tenant. `Supersedes: none`. Traced by AC5.
- **R6 — Narrow fix, no schema or cross-layer drift.** Production-code change is confined to the defective booking paths; no models, migrations, schema DDL, gateway, web, web-e2e, or proto paths are touched. `Supersedes: none`. Traced by AC6, AC7.

## Background / context

The /bookings read flow drives three booking gRPC read paths with a real bearer. At HEAD `7a29a168e`, `apps/core/internal/server/booking_grpc.go` sets `Kid: resolution.Slug` at `:293` (GetBooking), `:402` (ListBookings), and `:589` (writeCaller for Confirm/Reject/Cancel). `resolution` is the result of `s.tenantDir.ResolveTenantByID(ctx, tenantID)` with `tenantID = uuid.Parse(tc.TenantID)` (`:266/:374/:572`); `tc.TenantID` is already in scope in every handler.

That slug flows into the store as the tenant scope: `Service.List` (`apps/core/internal/booking/list.go:113-161`) calls `s.store.ListByProvider(ctx, c.Kid, …)` at `:141` → `BunStore.ListByProvider` (`list.go:383`) → `withTenant(ctx, kid, …)` (`apps/core/internal/booking/bun_store.go:382`) → `s.schemaResolver(ctx, kid)`. The production resolver (`apps/core/internal/server/server.go:1770-1779`) calls `deps.AvailabilityScopeResolver(ctx, kid)`, whose default closure (`server.go:1233-1248`) does `uuid.Parse(tenantID)` at `:1241` before `ResolveTenantByID`. The wiring comment at `server.go:1761` says verbatim: "The kid here is a tenant UUID". Passing a slug such as `ggwp` fails `uuid.Parse` → `ErrSagaUnavailable` → `mapStoreError` → `storeError` default (`apps/core/internal/booking/service.go:1142-1172`) → `unavailable()` (`booking/errors.go:149-154`) → 503.

The 503 is a bare literal (`errors.go:151`), not one of the six named constants (`errors.go:103-110`: 401/403/404/409/422/500). `mapAPIErrorToGRPC` (`booking_grpc.go:514-535`) has cases only for those six, so 503 falls to the `default` branch, logs `logBookingFailure("booking.mapAPIErrorToGRPC", bookingCauseOther, "")` → `cause_class=other` with the empty-hash fingerprint `e3b0c442…`. Live evidence (2026-11-24): `ListBookings: [] booking: 503 BOOKING_STORE_UNAVAILABLE` alongside `WARN {"rpc":"booking.mapAPIErrorToGRPC","cause_class":"other","fingerprint":"e3b0c442…"}`. TKT-397 (closed) mapped 401/409 but did not cover the bare 503.

`caller.Kid` is also the read-authorization key (`AuthorizeRead` compares `c.Kid != r.Kid`, `booking/authz.go:305`) and the store sets `rec.Kid = kid` from the same value (`list.go:327/:412`), so rewriting all three sites to `tc.TenantID` keeps caller and rows consistent (both UUID). `ValidateTenantScope` (`booking/saga.go:245`) accepts hyphens, so a UUID passes.

TKT-394's R2 froze `caller.Kid = resolution.Slug` byte-identically with the rationale "the BunStore schema resolver and RLS expect the slug-derived tenant_<slug> schema". That rationale is contradicted by the current production resolver (`uuid.Parse` at `server.go:1241`). This ticket SUPERSEDES that decision BY ADDITION; TKT-394 is not rewritten. See the Decision log.

USER RULING (2026-11-24, binding, answered via Supervisor question): `caller.Kid` must be `tc.TenantID` — the row's own authenticated tenant UUID, already parsed in each handler — NOT `resolution.ID.String()` (equivalent, but `tc.TenantID` is claim-preferred for consistency with the TKT-394 `ResolveIdentity` fix). Both the kid rewrite and the 503 mapper case land in this one ticket.

## Scope

- In scope:
  - Three `caller.Kid` rewrites in `apps/core/internal/server/booking_grpc.go`: `:293` (GetBooking), `:402` (ListBookings), `:589` (writeCaller for Confirm/Reject/Cancel), from `resolution.Slug` to `tc.TenantID`.
  - Existing test assertions that pin the old kid value, updated to `testTenantUUID` as a direct consequence: `booking_grpc_write_test.go:139/:214/:301` (`require.Equal(t, testWriteKid, w.caller.Kid)`) and `booking_list_cside_grpc_test.go:104` (`require.Equal(t, "kid-TKT-188e-0001", reader.caller.Kid)`). The seeded record `Kid` values and direct store lookups in those same two test files keyed on the old slug literals move to `testTenantUUID` in the same change so the lookups address the same kid the handler now passes. `writeCtx`/`csideListContext` already set `TenantID: testTenantUUID` and the fake directory already returns the slug `testWriteKid`; no new helper, fixture type, or plumbing is added.
  - New hermetic fixture `TestBookingCallerKidIsTenantUUID` in `apps/core/internal/server/` (single top-level function, no `t.Run`), driving GetBooking, ListBookings, and one write RPC through the real handlers with a fake reader/writer that captures `caller.Kid`, asserting `require.Equal(t, tc.TenantID, capturedKid)` three times.
  - `StatusUnavailable = 503` added to the constant block in `apps/core/internal/booking/errors.go` and used by `unavailable()`; `case booking.StatusUnavailable: → codes.Unavailable` added to `mapAPIErrorToGRPC`; existing `TestMapAPIErrorToGRPCStatusCoverage` extended with the 503 row.
  - This ticket file and the single `docs/tickets/README.md` index row.

- Out of scope / non-goals:
  - The `ResolveIdentity` first argument (fixed in TKT-394, byte-identical — do not touch).
  - Store and schemaResolver contracts: `AvailabilityScopeResolver`, `BunStore.ListByProvider`, `withTenant`, `models.SchemaName`, RLS policy — consumed, not changed; owned by their own lanes.
  - `AuthorizeRead` implementation and `ValidateTenantScope` implementation — consumed unchanged.
  - Gateway, web, web-e2e, proto, models, migrations, schema DDL, any other service.
  - Migration policy §0 is explicitly OUT OF SCOPE: this is a pure read/write path code fix with no new table, column, constraint, index, default, RLS policy, seed/backfill, or stored-shape change; no path under `apps/core/internal/models/`, `apps/core/migrations/`, or tenant-schema DDL is touched, so the Go-first chain (§1) does not bind and no policy citation AC is required (§0's pure-read ticket carve-out).

- Explicit interface boundaries (per interface, which half is this ticket's work):
  - `authz.TenantContext` — read-only consumed interface. This ticket reads `tc.TenantID` (already validated by the JWT tenant interceptor); it does not change the claim shape, parsing, or the interceptor. Owning lane: backend-auth.
  - `booking.APIError` — read-only in `mapAPIErrorToGRPC` (this ticket adds a switch case only). The one constant plus one literal changed in `booking/errors.go` are inside `booking`'s own package and are this ticket's work; no field, constructor signature, or error envelope shape changes. Owning lane: backend (booking).
  - `booking.Caller` / store scope — the three assignment VALUES in `booking_grpc.go` are this ticket's work; the `Caller` struct, `withTenant`, `schemaResolver`, and `ListByProvider` implementations belong to the booking store lane and stay byte-identical.
  - `booking.AuthorizeRead` — consumed unchanged; this ticket changes only the kid value flowing into the comparison, never the comparison itself.
  - gRPC `status` / `codes` — select-only; this ticket references `codes.Unavailable`, it does not change the proto or generated code.
  - Directory `ResolveTenantByID` — consumed unchanged; `resolution.Slug` remains available to the handler but is no longer used as the kid.

## Reproduction (bugfix tickets — REQUIRED)

**Steps to reproduce**

1. At commit `7a29a168e` (production wiring, `server.go:1761-1779`), issue a valid authenticated `ListBookings` gRPC call carrying a JWT whose `tenant_id` claim is a real tenant UUID (tenant slug `ggwp`). Reproduces identically for `GetBooking` and for `Confirm`/`Reject`/`Cancel` through `writeCaller`.
2. Observe the handler build `caller.Kid = resolution.Slug` = `"ggwp"` (`booking_grpc.go:402`; `:293` and `:589` for the others), even though `tc.TenantID` is in scope.
3. The store path `Service.List` → `ListByProvider` → `withTenant` → `schemaResolver` calls `deps.AvailabilityScopeResolver(ctx, "ggwp")`; the default closure executes `uuid.Parse("ggwp")` at `server.go:1241` and fails.
4. The failure maps through `ErrSagaUnavailable` → `storeError` default → `unavailable()` (503), then through `mapAPIErrorToGRPC` (no 503 case) → `default` → WARN with `cause_class=other`, fingerprint `e3b0c442…`.
5. Hermetic equivalent used by AC2: the new `TestBookingCallerKidIsTenantUUID` captures `caller.Kid` at each handler and asserts it equals `tc.TenantID`; without the fix it captures the slug `"ggwp"` / `testWriteKid` and fails.

**Expected:** 200 with the tenant's bookings (or an empty list), no `BOOKING_STORE_UNAVAILABLE`, and no `cause_class=other` WARN for a legitimate request.

**Actual:** `503 BOOKING_STORE_UNAVAILABLE` with `WARN {"rpc":"booking.mapAPIErrorToGRPC","cause_class":"other","fingerprint":"e3b0c442…"}` (live evidence 2026-11-24); hermetic fixture captures a slug instead of the tenant UUID.

**Reproduces on:** commit `7a29a168e785d1a319a9ffaad36378e65c819e55` (HEAD at cut), production gRPC wiring; hermetic equivalent under `cd apps/core && go test ./internal/server`.

**The fix** — narrow, cause-level, no symptom patch:
- `apps/core/internal/server/booking_grpc.go:293` — `Kid:           resolution.Slug,` → `Kid:           tc.TenantID,` (GetBooking).
- `apps/core/internal/server/booking_grpc.go:402` — same rewrite (ListBookings).
- `apps/core/internal/server/booking_grpc.go:589` — same rewrite (`writeCaller` for Confirm/Reject/Cancel).
- `apps/core/internal/booking/errors.go:103-110` — add `StatusUnavailable = 503` to the named status constant block; at `:151` replace the bare `Status:  503,` in `unavailable()` with `Status:  StatusUnavailable,`.
- `apps/core/internal/server/booking_grpc.go:518-531` — add `case booking.StatusUnavailable: return status.Error(codes.Unavailable, apiErr.Message)` after the `StatusInternal` case, immediately before `default`; the `default` branch (including `logBookingFailure("booking.mapAPIErrorToGRPC", bookingCauseOther, "")` and its `codes.Unavailable` return) stays byte-identical.
- Update the existing test assertions and seeded kid values in `booking_grpc_write_test.go` and `booking_list_cside_grpc_test.go` to `testTenantUUID`, and extend `booking_map_identity_test.go` with the 503 row. (Line numbers above are HEAD line numbers; they shift after the constant/case insertions.)

Why this is the cause, not a symptom: the resolver's `uuid.Parse` requires a UUID; the handler was supplying a slug. Supplying the already-parsed claim UUID makes the parse succeed and the resolver return the correct tenant row, so the 503 is never constructed. The mapper case addresses the error-classification half of the same live incident without altering any envelope or code path for the six named statuses.

## Implementation details

- The three assignment values are exactly `tc.TenantID` (not `resolution.ID.String()`, not `resolution.Slug`, not a new variable); whitespace stays aligned with the surrounding struct literal so the AC's whitespace-tolerant grep is the bar.
- `StatusUnavailable = 503` is added to the existing `const` block in `errors.go` that already holds `StatusUnauthorized`..`StatusInternal`; no new file, no `iota`, no type alias, no other constant reordered.
- `mapAPIErrorToGRPC` keeps its existing shape: `if apiErr == nil { return nil }`, the switch, then `default`. The new case returns `status.Error(codes.Unavailable, apiErr.Message)`; `apiErr.Message` is preserved verbatim in the gRPC status message. The `default` branch's `logBookingFailure(...)` line and `codes.Unavailable` return are not edited.
- New fixture: one file under `apps/core/internal/server/` ending in `_test.go`, defining exactly `func TestBookingCallerKidIsTenantUUID(t *testing.T)` with no `t.Run` subtests. It uses `tc := testTenantContext(t, testTenantUUID)`, a directory double via `testTenantDirWithSlug(...)` returning a non-UUID slug, and a recording reader/writer that captures `caller.Kid` into a variable named `capturedKid`. It drives GetBooking, ListBookings, and one write RPC, and contains exactly three literal assertions `require.Equal(t, tc.TenantID, capturedKid)` (whitespace as written). No live infra, no DB, no network.
- `TestMapAPIErrorToGRPCStatusCoverage` in `booking_map_identity_test.go` stays a single table-driven function with no `t.Run`; add one row `{"unavailable 503", booking.StatusUnavailable, codes.Unavailable}` to its `cases` slice. Its existing message-preservation assertion `require.Equal(t, apiErr.Message, status.Convert(err).Message())` remains and covers the new row.
- Test-file kid literals: in `booking_grpc_write_test.go`, replace every `testWriteKid` used as a kid value (assertions, seeded `Kid:` fields, and direct `store.Get(...)` kid arguments) with `testTenantUUID`; keep the constant declaration itself byte-identical. In `booking_list_cside_grpc_test.go`, replace the `"kid-TKT-188e-0001"` kid literals (assertion, seeded rows, directory double) with `testTenantUUID`. No new helper functions or fixture types.
- Consumed-interface boundaries are as stated in `## Scope`; this ticket changes values and one package-local constant/case only. No interface signature, struct field, proto, envelope, or schema changes.

## Plan

1. Rewrite the three `caller.Kid` values in `booking_grpc.go` to `tc.TenantID`; leave `ResolveIdentity` arguments, `resolution`, and all other lines byte-identical.
2. Add `StatusUnavailable = 503` and use it in `unavailable()`; add the explicit `case booking.StatusUnavailable:` to `mapAPIErrorToGRPC` with the default branch byte-identical.
3. Update the two existing test files' kid literals; land the new `TestBookingCallerKidIsTenantUUID` fixture; extend `TestMapAPIErrorToGRPCStatusCoverage` with the 503 row.
4. Run AC1–AC7 exactly as written (repo-root `tmp/` capture, fail-closed guards), paste evidence into `## Verification`.
5. QA gate (owner: testing + QA agents + team lead): run the ticket's scoped suite with coverage (`go test ./... -coverprofile=coverage.out`, `go tool cover -func=coverage.out`), run static analysis (`go vet ./...`), and **have the team lead perform the code review** — seven criteria, `A` floor, grade + per-criterion findings recorded in `## Audit`. (This fix touches the tenant-scope/authz key path, so it takes the full review regardless of the production line count.)
6. Lead close-out (owner: team lead): verify 100% ACs ticked, all commits landed under `Refs: TKT-398`, QA green cited from `## Audit`; record the close verdict + commit SHAs in `## Audit` and flip `Status` in the same commit.

## Decision log (reasoning required)

The responsible agent must record every material decision here WITH its reasoning. Rows are append-only: new dated rows supersede, never rewrite.

| Date | Decision | Reasoning | Alternatives rejected (and why) |
| ---- | -------- | --------- | ------------------------------- |
| 2026-11-24 | Cut one P0 bugfix ticket for both the kid rewrite and the 503 mapper case; status `draft`, ACs unticked | The live incident has two halves in the same failure chain — the resolver rejects a slug (503) and the mapper misclassifies the 503 as `other`. Splitting them would leave a 503-with-correct-log or a slug-with-correct-class, neither of which restores reads. The user ruling 2026-11-24 explicitly requires both in one ticket. | Two tickets (rejected: split a single live blocker, double the pre-flight/QA surface); mapper-only (rejected: symptom patch — reads stay 503); kid-only (rejected: any future 503 still logs `other`/`e3b0c442…`). |
| 2026-11-24 | `caller.Kid = tc.TenantID`, NOT `resolution.ID.String()` | `tc.TenantID` is the row's own authenticated tenant UUID, already parsed by the interceptor and in scope in all three handlers (`booking_grpc.go:266/:374/:572`); using it is consistent with the TKT-394 `ResolveIdentity` fix and adds no plumbing. This is the user's binding 2026-11-24 ruling. | `resolution.ID.String()` — equivalent value but a second derivation from the directory row; rejected by the user ruling. `resolution.Slug` — the current defect; fails `uuid.Parse` at `server.go:1241`. Client-supplied id — rejected: must be server-derived from the validated claim. |
| 2026-11-24 | SUPERSEDE TKT-394 R2 ("slug stays as the schema/RLS scope", `caller.Kid = resolution.Slug` byte-identical) BY ADDITION; do not edit TKT-394 | TKT-394 R2's rationale — "the BunStore schema resolver and RLS expect the slug-derived `tenant_<slug>` schema" — is contradicted by the current production resolver: `server.go:1761` says "The kid here is a tenant UUID" and the default scopeResolver does `uuid.Parse(tenantID)` at `server.go:1241` before `ResolveTenantByID`. The code changed under that frozen decision; keeping it would preserve the live 503. Append-only: the old decision stays in TKT-394 byte-identically and this row supersedes it. | Rewriting TKT-394 R2 in place (rejected: decision logs are append-only); silently ignoring it (rejected: an unnamed supersession is a blocking pre-flight defect). |
| 2026-11-24 | No accepted ADR is superseded; Requirements carry `Supersedes: none` | Checked every accepted ADR that speaks to booking kid form: ADR-001:105 says "`kid` uses the opaque `tid`" and ADR-039 D18a (:317) says "the adapter supplies `booking.Caller.Kid` = the **opaque tid**, unchanged". Both SUPPORT the UUID fix. ADR-039:45's prose describes an earlier store contract that derived the schema from the slug; it is context, not a pin of `caller.Kid`, and the current production resolver has since moved to the UUID-based availability seam. No ADR pin is contradicted, so no amendment marker is owed. | Naming an ADR supersession (rejected: no pin exists — would invent one); using `Supersedes: none` while leaving the TKT-394 R2 conflict unrecorded (rejected: handled by the row above). |
| 2026-11-24 | Add a named `StatusUnavailable = 503` constant rather than a local literal in the mapper | The bare `503` at `errors.go:151` is why TKT-397's six-case mapper missed it. A named constant makes the mapper switch exhaustive over the package's own status set and gives the AC a byte-checkable pin; `unavailable()` keeps its existing 503 behavior. | Comparing `apiErr.Status == 503` in the mapper (rejected: reintroduces the magic number and leaves the constructor's bare literal); changing `unavailable()` to 500 (rejected: changes the fail-closed envelope and hides a dependency failure as an internal error). |
| 2026-11-24 | Keep the mapper `default` branch byte-identical and 503 → `codes.Unavailable` (same wire code, explicit case) | The wire code is unchanged for clients; only the log class changes from `other` to a correctly classified case (in fact no WARN is emitted for the explicit case). Preserving the default keeps the closed taxonomy and its negative fixtures (`booking_log_identity_test.go`) green. | Reusing `default` and adding a special-case log (rejected: leaves the taxonomy open to drift and breaks the "default stays byte-identical" guard); changing 503 to `codes.Internal` (rejected: wire/contract change outside this fix). |
| 2026-11-24 | Full QA-stage code review required regardless of line count | The fix touches the tenant-scope / read-authorization key (`caller.Kid`) and changes an error-classification wire path — both on the house rules' risk-escalation list (auth/authz, tenant isolation). The ≤5-line narrow path does not apply. | Narrow path (rejected: risk escalation overrides the line count). |
| 2026-11-24 | Migration policy §0 declared out of scope; no ADR authored | Pure code fix: no schema, model, migration, RLS, seed/backfill, or stored-shape change; the §0 Go-first chain does not bind. ADR authorship belongs to the `architect` lane and no architecture decision is being made — we are correcting a contradicted implementation fact. | Adding a migration or ADR (rejected: out of scope; no decision to record beyond this ticket's log). |
| 2026-11-24 | Ticket stays `draft`; draft-ticket pre-flight is a separate later Supervisor step | Per the standing pre-flight rule, a draft is promoted only after the two read-only lanes ACCEPT every mechanically checkable AC at one HEAD. This slice cuts the ticket and index row only — no dispatch, no AC ticks, no status flip beyond `draft`. | Running pre-flight here (rejected: explicitly a separate Supervisor step in the brief); flipping to `open` now (rejected: no ACCEPT yet). |

## Acceptance criteria

All AC shell blocks below assume `set -euo pipefail` and run from the repository root (the path printed by `git rev-parse --show-toplevel`) unless a `cd` is shown. Every `grep -c`/count is captured with `|| true` and compared to an exact integer so a zero count cannot be mistaken for a pass by grep's exit 1; a missing file is failed explicitly with `test -f`; every test run writes a nonempty log under repo-root `tmp/` and is guarded by a `=== RUN` line plus an exact top-level `--- PASS` count, so "0 tests ran, exit 0" fails the bar.

- [ ] **AC1 — All three kid assignments use `tc.TenantID` and none uses the slug (R1).** Pass bar:
  ```
  test -f apps/core/internal/server/booking_grpc.go
  n=$(grep -cE 'Kid:[[:space:]]+tc\.TenantID' apps/core/internal/server/booking_grpc.go || true); test "$n" -eq 3
  s=$(grep -cE 'Kid:[[:space:]]+resolution\.Slug' apps/core/internal/server/booking_grpc.go || true); test "$s" -eq 0
  ```
  Output evidence: the two counts printed as `3` and `0`; any other pair fails.

- [ ] **AC2 — Hermetic fixture proves all three handlers capture the tenant UUID as kid (R1, R2).** Pass bar:
  ```
  mkdir -p tmp
  (cd apps/core && go test ./internal/server -run '^TestBookingCallerKidIsTenantUUID$' -count=1 -v 2>&1 | tee ../../tmp/tkt398-ac2.out)
  test -s tmp/tkt398-ac2.out
  grep -qF '=== RUN   TestBookingCallerKidIsTenantUUID' tmp/tkt398-ac2.out
  p=$(grep -cE '^--- PASS: TestBookingCallerKidIsTenantUUID' tmp/tkt398-ac2.out || true); test "$p" -eq 1
  sub=$(grep -cE '^[[:space:]]+--- PASS: TestBookingCallerKidIsTenantUUID/' tmp/tkt398-ac2.out || true); test "$sub" -eq 0
  src=$(grep -rlF 'func TestBookingCallerKidIsTenantUUID' apps/core/internal/server --include='*_test.go' | wc -l); test "$src" -eq 1
  eq=$(grep -rhoF 'require.Equal(t, tc.TenantID, capturedKid)' apps/core/internal/server --include='*_test.go' | wc -l); test "$eq" -ge 3
  ```
  The fixture is a single top-level function with no `t.Run` (hence one top-level PASS line and zero subtest PASS lines); the `=== RUN` guard fails the "no tests matched, exit 0" case; the source guard fails if the fixture is missing.

- [ ] **AC3 — Existing write/list/read fixtures are updated and green (R1, R2).** Pass bar (actual test names verified at HEAD):
  ```
  mkdir -p tmp
  (cd apps/core && go test ./internal/server -run '^(TestConfirmBookingWritePath|TestListBookings_CSideRoleDerivation|TestGetBookingReadPath)$' -count=1 -v 2>&1 | tee ../../tmp/tkt398-ac3.out)
  test -s tmp/tkt398-ac3.out
  for t in TestConfirmBookingWritePath TestListBookings_CSideRoleDerivation TestGetBookingReadPath; do
    grep -qF "=== RUN   $t" tmp/tkt398-ac3.out
    c=$(grep -cE "^--- PASS: $t" tmp/tkt398-ac3.out || true); test "$c" -eq 1
  done
  test -f apps/core/internal/server/booking_grpc_write_test.go
  test -f apps/core/internal/server/booking_list_cside_grpc_test.go
  grep -qF 'require.Equal(t, testTenantUUID, w.caller.Kid)' apps/core/internal/server/booking_grpc_write_test.go
  grep -qF 'require.Equal(t, testTenantUUID, reader.caller.Kid' apps/core/internal/server/booking_list_cside_grpc_test.go
  old=$(grep -cF 'require.Equal(t, testWriteKid, w.caller.Kid)' apps/core/internal/server/booking_grpc_write_test.go || true); test "$old" -eq 0
  old2=$(grep -cF 'require.Equal(t, "kid-TKT-188e-0001", reader.caller.Kid' apps/core/internal/server/booking_list_cside_grpc_test.go || true); test "$old2" -eq 0
  ```
  All three `=== RUN` + PASS guards must fire; a missing/renamed test fails the bar.

- [ ] **AC4 — 503 constant, constructor use, exhaustive mapper, and extended mapper fixture (R3, R4).** Pass bar:
  ```
  test -f apps/core/internal/booking/errors.go
  test -f apps/core/internal/server/booking_grpc.go
  test -f apps/core/internal/server/booking_map_identity_test.go
  grep -qF 'StatusUnavailable = 503' apps/core/internal/booking/errors.go
  c=$(grep -cE 'Status:[[:space:]]+StatusUnavailable' apps/core/internal/booking/errors.go || true); test "$c" -eq 1
  bare=$(grep -cE 'Status:[[:space:]]+503' apps/core/internal/booking/errors.go || true); test "$bare" -eq 0
  cases=$(sed -n '/^func mapAPIErrorToGRPC(/,/^}/p' apps/core/internal/server/booking_grpc.go | grep -c 'case booking.Status' || true); test "$cases" -eq 7
  grep -qF 'case booking.StatusUnavailable:' apps/core/internal/server/booking_grpc.go
  grep -qF 'logBookingFailure("booking.mapAPIErrorToGRPC", bookingCauseOther, "")' apps/core/internal/server/booking_grpc.go
  grep -qF 'booking.StatusUnavailable, codes.Unavailable' apps/core/internal/server/booking_map_identity_test.go
  grep -qF 'require.Equal(t, apiErr.Message, status.Convert(err).Message())' apps/core/internal/server/booking_map_identity_test.go
  mkdir -p tmp
  (cd apps/core && go test ./internal/server -run '^TestMapAPIErrorToGRPCStatusCoverage$' -count=1 -v 2>&1 | tee ../../tmp/tkt398-ac4.out)
  test -s tmp/tkt398-ac4.out
  grep -qF '=== RUN   TestMapAPIErrorToGRPCStatusCoverage' tmp/tkt398-ac4.out
  p=$(grep -cE '^--- PASS: TestMapAPIErrorToGRPCStatusCoverage' tmp/tkt398-ac4.out || true); test "$p" -eq 1
  sub=$(grep -cE '^[[:space:]]+--- PASS: TestMapAPIErrorToGRPCStatusCoverage/' tmp/tkt398-ac4.out || true); test "$sub" -eq 0
  ```
  `Status:` alignment is checked with the whitespace-tolerant ERE because gofmt realigns the struct literal when the constant name is longer; the bare-literal guard and the seven-case count are exact.

- [ ] **AC5 — Log hygiene and fail-closed taxonomy unchanged; response envelopes unchanged (R4, R5).** Pass bar:
  ```
  mkdir -p tmp
  (cd apps/core && go test ./internal/server -run '^(TestBookingFailureSeamLogHygiene|TestBookingTaxonomyUnknownMapsToOther)$' -count=1 -v 2>&1 | tee ../../tmp/tkt398-ac5.out)
  test -s tmp/tkt398-ac5.out
  for t in TestBookingFailureSeamLogHygiene TestBookingTaxonomyUnknownMapsToOther; do
    grep -qF "=== RUN   $t" tmp/tkt398-ac5.out
    c=$(grep -cE "^--- PASS: $t" tmp/tkt398-ac5.out || true); test "$c" -eq 1
  done
  test -f apps/core/internal/server/booking_grpc.go
  d=$(sed -n '/^func mapAPIErrorToGRPC(/,/^}/p' apps/core/internal/server/booking_grpc.go | grep -c 'logBookingFailure("booking.mapAPIErrorToGRPC", bookingCauseOther, "")' || true); test "$d" -eq 1
  ```
  These fixtures assert no raw prose/tenant value in logs and that unrecognized causes still map to the closed `other` class. Response envelopes: no gateway/web fixture is in this ticket's scope, so `git diff --exit-code` on gateway fixtures is **N/A**; the mechanical substitute is AC6's path-set guard (zero gateway/web/web-e2e/proto paths) plus AC4's byte-identical `default` branch and message-preservation assertion.

- [ ] **AC6 — Commit path set is the narrow allowlist (R6).** Pass bar (run after this ticket's commits exist; no ADDED greps used):
  ```
  paths=$(git log --format='%H' --grep='Refs: TKT-398' | while read s; do git show --pretty=format: --name-only "$s"; done | sed '/^$/d' | sort -u)
  printf '%s\n' "$paths" | grep -qF 'apps/core/internal/server/booking_grpc.go'
  printf '%s\n' "$paths" | grep -qF 'apps/core/internal/booking/errors.go'
  bad=$(printf '%s\n' "$paths" | grep -cE '(^|/)apps/(web|web-e2e|gateway)/|\.proto$|apps/core/internal/models/|apps/core/migrations/|tenant-schema' || true); test "$bad" -eq 0
  ```
  The two `grep -qF` guards make an empty path set fail closed; the forbidden-path count must be 0. Every commit with a `Refs: TKT-398` footer must carry only paths under `apps/core/internal/server/`, `apps/core/internal/booking/errors.go`, this ticket file, `docs/tickets/README.md`, and session docs.

- [ ] **AC7 — Toolchain and documentation gates are green (R1, R3, R6).** Pass bar:
  ```
  (cd apps/core && go build ./... && go vet ./...)
  test -z "$(gofmt -l apps/core/internal/server/booking_grpc.go apps/core/internal/booking/errors.go apps/core/internal/server/booking_grpc_write_test.go apps/core/internal/server/booking_list_cside_grpc_test.go apps/core/internal/server/booking_map_identity_test.go)"
  bash scripts/gate-go-deprecated.sh
  node scripts/gate-doc-integrity.mjs --quiet
  node scripts/gate-session-stamp-order.mjs
  node scripts/gate-session-stamp-future.mjs
  ```
  All commands must exit 0; the doc-integrity run must report REGRESSION 0 (HISTORICAL-DISCLOSED findings are reported, never rewritten). If the new fixture lands in a differently named file, add that file to the `gofmt -l` list.

## Verification

Commands run and their evidence (implementer pastes outputs at close):

```
AC1  grep -cE 'Kid:[[:space:]]+tc\.TenantID' booking_grpc.go            → 3
AC1  grep -cE 'Kid:[[:space:]]+resolution\.Slug' booking_grpc.go        → 0
AC2  go test ./internal/server -run '^TestBookingCallerKidIsTenantUUID$' -count=1 -v  → tmp/tkt398-ac2.out, 1 PASS, 3 kid asserts
AC3  go test ./internal/server -run '^(TestConfirmBookingWritePath|TestListBookings_CSideRoleDerivation|TestGetBookingReadPath)$' -count=1 -v  → tmp/tkt398-ac3.out, 3 PASS
AC4  mapper case count = 7; 503 constant present; bare 503 = 0; TestMapAPIErrorToGRPCStatusCoverage 1 PASS
AC5  log hygiene fixtures 2 PASS; default-branch log line count = 1
AC6  Refs: TKT-398 path set = allowlist only; forbidden count = 0
AC7  go build/vet, gofmt, gate-go-deprecated, gate-doc-integrity (REGRESSION 0), stamp order/future → exit 0
```

## Audit (QA result + close-out, binding on new tickets per user directive 2026-10-04)

| Date | Owner | Gate / commit | Result + refs |
| ---- | ----- | ------------- | ------------- |
| <YYYY-MM-DD> | <testing/qa agent> | QA gate: `<command>` | <exit 0 + summary, coverage %> |
| <YYYY-MM-DD> | <qa agent> | Static gate: `go vet ./...` | <exit 0, no findings> |
| <YYYY-MM-DD> | <team lead> | **Code review (QA stage) — grade <A\|A+>** | <per-criterion findings, each with its evidence> |
| <YYYY-MM-DD> | <devops-qa agent> | **Doc-integrity gate (FINAL gate, read-only): `node scripts/gate-doc-integrity.mjs --quiet`** | <exit 0; REGRESSION 0; HISTORICAL-DISCLOSED N reported, never rewritten> |
| <YYYY-MM-DD> | <team lead> | Close verdict + commits: `<full SHA> <subject>` | <ACs x/y ticked, QA + doc integrity cited, Status → done> |

## Files touched (TKT-398)

| File | Date | Commit |
| ---- | ---- | ------ |
| docs/tickets/TKT-398-booking-read-kid-uuid-503.md | 2026-11-24 | <short SHA at cut> |
| docs/tickets/README.md | 2026-11-24 | <short SHA at cut> |

## Risks / open questions

- **Pre-flight is separate.** This ticket is `draft` with every AC unticked. The Supervisor runs the two-lane promotion review loop (max 10 passes); no implementation lane is dispatched before ACCEPT, and the acceptance does not tick ACs or flip status by itself.
- **ADR-039:45 context vs current resolver.** ADR-039 (accepted) describes an earlier booking-store contract that derived the schema from the slug; its own D18a (:317) and ADR-001:105 pin the kid as the opaque tenant id, and the production resolver now parses the kid as a UUID (`server.go:1241`). Pre-flight should verify the store/schemaResolver lane has not reverted to the slug-derived contract; if it has, escalate to the Supervisor before dispatch rather than widening this ticket.
- **Linked session file.** `docs/sessions/2026-11-24.md` does not exist at cut time; the Supervisor creates it at close, and no session log is written by this ticket-cutting slice.
- **No code, no DB, no services.** Ticket docs only at cut; no restart, no credential, no DB mutation, no push.
