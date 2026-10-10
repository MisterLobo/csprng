# Ticket: TKT-125p — provider-leg row ownership on the fetch path

- **Type:** feature
- **Priority:** P4
- **Tags:** backend
- **Status:** draft
- **Responsible agent:** backend-lead
- **Agents (lifecycle):** supervisor (author/cutter); backend-dev (implementation); backend-qa (verification); backend-lead (close)
- **Created:** 2026-10-11
- **Linked sessions:** `docs/sessions/2026-10-11.md`
- **Parent:** `docs/tickets/TKT-125-l1-client-root-key-booking-pii.md`
- **Refs:** TKT-125o (the exactly-one heuristic this replaces), TKT-208b (the gate — `providers.user_id` linkage), ADR-026 (party-row doctrine)

## Goal

A provider-role caller's wrapped-key fetch resolves **that caller's own provider row**
from the forwarded claims — never a row named in the request, never a row guessed by a
tenant-wide count. Concretely: once TKT-208b lands `providers.user_id`, the provider-leg
handler resolves the row by `claims.Subject` → `providers.user_id`, the TKT-125o
exactly-one heuristic is deleted, and `provider_id` disappears from the
`FetchWrappedKeysRequest` proto. The name-any-row hole closes: today any provider-role
caller can name any provider row id in the tenant and receive its wrapped private key.

## Out of scope

- Landing `providers.user_id` itself — TKT-208b (plus its shared atomic commit with
  TKT-208c). This ticket is **gated on that landing** and does not duplicate one byte of it.
- The consumer leg — TKT-125o already serves it via a guard-skip; consumers never read a
  provider row.
- Party-row PII columns and their writers — TKT-208b/208c.

## Background

TKT-125o (closed) ruled the provider-leg row resolution as: explicit `provider_id` resolves
that row exactly; absent id resolves only when the tenant holds exactly one provider row,
else the generic miss. That heuristic exists because no users→providers linkage exists —
ADR-026:309-310 records the absence as fact. Two dated rulings in TKT-125o's decision log
frame this ticket:

- The ruling-ownership supersession (2026-10-11): a person holds **at most one** provider
  row per tenant — TKT-208a:78/208b:24's `providers.user_id UUID NULL UNIQUE` shape,
  corroborated by ADR-026's singular framing. The heuristic's justification was
  re-grounded from multiplicity to **ownership**: the reason a first-row pick is wrong is
  that any row named or counted may belong to a different caller.
- Ruling 1 (2026-10-11, TKT-208 umbrella): 208b owns the PII columns and its migration
  lands in one shared atomic commit with 208c — the linkage is part of that same delta.

So when 208b lands, `claims.Subject` → `providers.user_id` uniquely determines the
caller's row, and the heuristic becomes unnecessary: the exactly-one count, the
`provider_id` request field, and the name-any-row read all go away together.

## Plan

1. **Gate:** do not start before TKT-208b's migration lands (the shared 208b+208c commit).
2. **Rewrite the provider-leg resolution** in `apps/core/internal/server/auth_grpc.go`
   (`FetchWrappedKeys`): resolve the provider row by joining the caller's `claims.Subject`
   against `providers.user_id`; a caller with no provider row gets the same generic miss
   contract the heuristic returns today (no row-shaped error leakage).
3. **Delete the heuristic**: the exactly-one count branch, the `provider_id` parse and
   validation, and the malformed-id INVALID_ARGUMENT path.
4. **Remove `provider_id` from the proto** (`proto/csprng/auth/v1/auth.proto`) and
   regenerate the Go pb.go. The gateway TS side is regenerated but gitignored (TKT-058);
   the gateway's call-site literal already carries no `provider_id` key (TKT-125o's
   reopen proved the optionality is wire-level), so no gateway behavior changes.
5. **RED/GREEN the hole closure**: a test where a provider-role caller names a *different*
   provider row id fails before the fix and is structurally impossible after.
6. **Hand off**: close with the gates green; the fetch path's party resolution is then
   fully claims-derived (party from `roles[]`, row from `sub`), matching the handler's own
   tenant rule ("the request carries no tenancy").

## Acceptance criteria

- [ ] **AC1** — the provider-leg fetch resolves the caller's provider row from the
  forwarded claims (`claims.Subject` → `providers.user_id`); a caller with no provider
  row receives the same generic miss contract as today's heuristic. Pass bar: a test with
  a provider-role caller whose linked row exists returns that row's bundle, and a
  provider-role caller with no row gets the generic miss.
- [ ] **AC2** — the name-any-row hole is closed: a provider-role caller can no longer fetch
  a provider row they do not own, by construction (the request cannot name a row). Pass
  bar: RED/GREEN — the cross-owner read fails before this change (TKT-125o's subject-binding
  fix bound `user_id`, but never bound `provider_id`) and is structurally impossible after;
  `go test ./internal/server/ -count=1` exit 0 with the new test.
- [ ] **AC3** — the TKT-125o exactly-one heuristic is deleted: no count-based resolution
  remains in `FetchWrappedKeys`. Pass bar: `grep` for the heuristic's count branch in
  `auth_grpc.go` returns 0, and the live venue test (`TestFetchWrappedKeysLiveVenue`) still
  passes against the scratch venue.
- [ ] **AC4** — `provider_id` is removed from the `FetchWrappedKeysRequest` proto and the
  regenerated Go types; the gateway regenerates cleanly and its suite stays green (the
  call-site literal already omits the field). Pass bar: `go build ./...` exit 0, the
  gateway jest suite unchanged (52 baseline passes plus the known-foreign 3).
- [ ] **AC5** — gates green: `go test ./internal/server/ -count=1`, `go vet ./...`,
  `node scripts/gate-doc-integrity.mjs --quiet` exit 0.

## AC waivers

| AC | Reason | Approver | Date |
| -- | ------ | -------- | ---- |

## Verification

<Commands run and their outcomes — filled by the implementing lanes.>

## Audit

| # | Role | Date | Finding | Disposition |
| - | ---- | ---- | ------- | ----------- |

## Decision log

| Date | Decision | Reasoning | Rejected alternatives |
| ---- | -------- | --------- | --------------------- |
| 2026-10-11 | TICKET CUT by the Supervisor on the user's direction, after the 208 family review recorded the 125p handoff in TKT-208b (commit 11a2d529) and the ruling chain fully specified the ownership resolution | The TKT-125o decision log's ruling-ownership supersession (2026-10-11) established that after TKT-208b lands, the caller's provider row is uniquely determined by `claims.Subject` → `providers.user_id` (at most one row per person per tenant, TKT-208a:78/208b:24's UNIQUE shape), so `provider_id` and the exactly-one heuristic both become unnecessary — this ticket owns that replacement. The name-any-row hole is live today: TKT-125o's subject-binding fix bound `user_id` to `claims.Subject` but never bound `provider_id`, so any provider-role caller naming any provider row id receives its wrapped private key. Cut rather than parked because the handoff is now recorded in three places (125o's log, 125q's Out-of-scope, 208b's Plan step 6) and the family review's recommended next actions named the cut explicitly | Park it in the decision rows only (rejected: it died unparked once — proposed in 125o's close row, referenced by 125q, gated by 208b, and cut only after the 208 family review surfaced it as an unrecorded dependency; a follow-up with a live security hole and three recorded dependents does not survive as prose). Fold it into 125o's reopen (rejected: 125o is closed and its scope is the claims-derived party determination; the ownership resolution is a distinct change gated on a schema that does not exist yet). Cut it before 208b lands with an unstartable Plan (rejected: the Plan's gate is explicit and the ACs are written against the post-linkage shape; the ticket is reviewable now and implementable the day 208b commits). |
